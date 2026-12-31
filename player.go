package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	cd "github.com/chromedp/chromedp"
)

//go:embed player.js
var clipScript string

func (v media) originalURL() string {
	if safeImage(v.O) {
		return v.O
	}
	return v.U
}
func (v media) video() bool { return safeImage(v.V) || v.linked && v.V != "" }
func (v media) kindLabel() string {
	if v.animated() {
		return "动图"
	}
	if v.video() {
		if v.K == "l" {
			return "实况"
		}
		return "视频"
	}
	return "图片"
}
func clipType(data []byte) string {
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{26, 69, 223, 163}) {
		return "video/webm"
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		switch string(data[8:12]) {
		case "heic", "heix", "hevc", "mif1", "msf1", "avif":
			return ""
		case "qt  ":
			return "video/quicktime"
		}
		return "video/mp4"
	}
	return ""
}

type clipSample struct {
	W, H           int
	Time, Duration float64
	Ended          bool
	Frame          []byte
}
type clipDecoder struct {
	ctx   context.Context
	close func()
}

func newDecoder(parent context.Context) *clipDecoder {
	alloc, stop := browserAllocator(parent, cd.NoFirstRun, cd.NoDefaultBrowserCheck, cd.Headless, cd.Flag("mute-audio", false), cd.Flag("disable-sync", true), cd.Flag("autoplay-policy", "no-user-gesture-required"))
	tab, cancel := cd.NewContext(alloc, cd.WithErrorf(func(string, ...any) {}))
	return &clipDecoder{tab, func() { cancel(); stop() }}
}
func (d *clipDecoder) load(data []byte) error {
	mime := clipType(data)
	if mime == "" {
		return errors.New("请选择 MP4、WebM 或 MOV 视频")
	}
	if e := cd.Do(d.ctx, cd.Navigate("about:blank")); e != nil {
		return errors.New("视频解码需要本机 Edge 或 Chromium")
	}
	ctx, cancel := context.WithTimeout(d.ctx, 20*time.Second)
	defer cancel()
	if _, e := cd.Run(ctx, cd.Evaluate[bool](fmt.Sprintf("(%s)(%q,%q)", clipScript, base64.StdEncoding.EncodeToString(data), mime), cd.EvalAwaitPromise)); e != nil {
		return errors.New("当前浏览器无法解码视频，请换用 MP4 或 WebM")
	}
	return nil
}
func (d *clipDecoder) sample(play, mute bool, seek, w, h int, replay bool) (clipSample, error) {
	ctx, cancel := context.WithTimeout(d.ctx, 6*time.Second)
	defer cancel()
	x, err := cd.Run(ctx, cd.Evaluate[clipSample](fmt.Sprintf("sampleClip(%t,%t,%d,%d,%d,%t)", play, mute, seek, w, h, replay), cd.EvalAwaitPromise))
	if err != nil || len(x.Frame) == 0 {
		return x, errors.New("视频读取失败，可以重试或保存文件")
	}
	return x, nil
}

func (v media) animated() bool {
	return !v.video() && (safeImage(v.U) || v.linked) && (v.K == "g" || strings.HasSuffix(strings.ToLower(v.U), ".gif"))
}
func (v media) playURL() string {
	if v.animated() {
		return v.U
	}
	if v.video() {
		return v.V
	}
	return ""
}

type player struct {
	inline                                     *target
	gif                                        *gifPlayer
	generation                                 int
	decoder                                    *clipDecoder
	cancel                                     context.CancelFunc
	url                                        string
	ready, busy, paused, muted, ended, changed bool
	seek                                       int
	picture                                    *picture
	time, duration                             float64
}
type clipTick struct {
	p          *player
	generation int
}
type clipResult struct {
	gif    *gifPlayer
	p      *player
	sample clipSample
	pic    *picture
	err    error
}

func (m *model) stopPlayback() {
	if p := m.player; p != nil {
		m.player = nil
		if p.cancel != nil {
			p.cancel()
			go p.decoder.close()
		}
	}
}
func (m *model) currentPlaybackURL() string {
	if !m.zoom {
		if m.player != nil && m.player.inline != nil {
			if pic, ok := m.inlineMedia(*m.player.inline); ok {
				return pic.playURL()
			}
		}
		return ""
	}
	i := m.photoMessage()
	if i < 0 {
		return ""
	}
	msg := m.room().messages[i]
	pics := msg.pics()
	if m.index >= len(pics) || m.covered(msg.ID, m.index) {
		return ""
	}
	pic := pics[m.index]
	if m.rawPhoto {
		pic.U = pic.originalURL()
	}
	return m.detectGIF(pic).playURL()
}
func (m *model) playControl(key string) tea.Cmd {
	url := m.currentPlaybackURL()
	if a := m.autoplay[m.cache[url]]; key == "t" && a != nil && a.ready {
		return m.controlGIF(a, false)
	}
	if url == "" || m.s == nil {
		return nil
	}
	p := m.player
	if p == nil || p.url != url {
		if key != "t" {
			return nil
		}
		pic := m.room().messages[m.photoMessage()].pics()[m.index]
		if m.rawPhoto {
			pic.U = pic.originalURL()
		}
		return m.startPlayback(m.detectGIF(pic), nil)
	} else {
		if p.decoder == nil && key != "t" {
			return nil
		}
		switch key {
		case "t":
			p.paused = !p.paused
			if p.ended && p.gif != nil {
				p.gif.index = 0
				p.gif.loops = 0
				p.ended = false
			}
		case "n":
			p.muted = !p.muted
		case "h":
			p.seek -= 5
		case "l":
			p.seek += 5
		}
	}
	p.generation++
	if p.gif != nil && p.paused {
		return nil
	}
	p.changed = true
	return m.sampleVideo()
}
func (m *model) sampleVideo() tea.Cmd {
	p := m.player
	if p == nil || p.busy {
		return nil
	}
	if m.currentPlaybackURL() != p.url || m.hidden {
		m.stopPlayback()
		return nil
	}
	if p.gif != nil {
		pic, delay, ended := p.gif.advance()
		if ended {
			p.ended, p.paused = true, true
			return nil
		}
		p.picture = pic
		return p.schedule(delay)
	}
	s, ready, play, mute, seek := m.s, p.ready, !p.paused, p.muted, p.seek
	var local []byte
	if cached := m.cache[p.url]; cached != nil {
		local = cached.dropData
	}
	replay := p.ended && play
	p.changed = false
	p.busy = true
	p.seek = 0
	w, h := min(960, max(80, (m.w-10)*max(2, m.cell.w))), min(640, max(60, (m.h-7)*max(2, m.cell.h)))
	if m.blocks || m.cell.w == 0 {
		w, h = min(640, max(80, m.w*3)), min(480, max(60, m.h*6))
	}
	if p.inline != nil {
		cols, rows := m.previewBounds(m.w-4, m.h)
		if m.cell.w > 0 && !m.blocks {
			w, h = min(w, cols*m.cell.w), min(h, rows*m.cell.h)
		} else {
			w, h = cols*2, rows*2
		}
	}
	return func() tea.Msg {
		result := clipResult{p: p}
		if !ready {
			b := local
			if len(b) == 0 {
				b, result.err = s.mediaBytes(p.url)
			}
			if result.err == nil && p.decoder == nil {
				result.gif, result.err = openGIF(b)
				return result
			}
			if result.err == nil {
				result.err = p.decoder.load(b)
			}
			if result.err != nil {
				return result
			}
		}
		x, e := p.decoder.sample(play, mute, seek, w, h, replay)
		if e != nil {
			result.err = e
			return result
		}
		im, _, e := image.Decode(bytes.NewReader(x.Frame))
		result.sample = x
		result.err = e
		result.pic = &picture{img: im}
		return result
	}
}
func (m *model) videoReady(v clipResult) tea.Cmd {
	p := v.p
	if m.player != p {
		return nil
	}
	p.busy = false
	if v.err != nil || m.hidden || m.currentPlaybackURL() != p.url {
		m.stopPlayback()
		if v.err != nil {
			m.status = v.err.Error()
		}
		return nil
	}
	p.ready = true
	if v.gif != nil {
		p.gif = v.gif
		if p.paused {
			return nil
		}
		return m.sampleVideo()
	}
	p.time, p.duration = v.sample.Time, v.sample.Duration
	p.picture = v.pic
	if p.changed {
		return m.sampleVideo()
	}
	if v.sample.Ended {
		p.ended = true
		p.paused = true
	} else {
		p.ended = false
	}
	if p.paused {
		return nil
	}
	return p.schedule(65 * time.Millisecond)
}
func (p *player) schedule(delay time.Duration) tea.Cmd {
	generation := p.generation
	return tea.Tick(delay, func(time.Time) tea.Msg { return clipTick{p, generation} })
}
func timeLabel(s float64) string { return fmt.Sprintf("%02d:%02d", int(s)/60, int(s)%60) }
func (p *player) label() string {
	if !p.ready {
		return "正在加载…"
	}
	state := "播放中"
	if p.paused {
		state = "暂停"
	}
	if p.ended {
		state = "已结束"
	}
	if p.gif != nil {
		return fmt.Sprintf("%s · GIF %d/%d", state, p.gif.index, len(p.gif.frames.Image))
	}
	total := ""
	if p.duration > 0 {
		total = " / " + timeLabel(p.duration)
	}
	return strings.Join([]string{state, timeLabel(p.time) + total}, "  ")
}
func (m *model) displayPicture(pic media) *picture {
	if p := m.player; p != nil && p.inline == nil && p.url == pic.playURL() && p.picture != nil {
		return p.picture
	}
	if p := m.autoPlayer(pic); p != nil && p.picture != nil {
		return p.picture
	}
	return m.cache[pic.U]
}
