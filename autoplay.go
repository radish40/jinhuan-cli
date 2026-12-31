package main

import (
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Only the cropped viewport owns decoders. The thumbnail cache keeps the
// immutable first frame so copies, sticker sheets and manual playback are safe.
const maxAutoGIFs = 3

type autoGIF struct {
	player
	poster *picture
}
type gifReady struct {
	slot   *autoGIF
	frames *gifPlayer
}
type gifPulse struct {
	slot       *autoGIF
	generation int
}

func (m *model) watchGIF(p *picture) {
	if p == nil || p.img == nil || p.gifFailed || m.sendUI == nil || m.page != nil || m.menu || m.slash != nil || m.hidden || m.player != nil && m.player.url == p.url {
		return
	}
	if !p.isGIF && len(p.gifData) == 0 && !(reactionImageKey(p.url) && m.stickerExt(p.url) == "gif") {
		return
	}
	if len(m.gifViewport) < maxAutoGIFs && !slices.Contains(m.gifViewport, p) {
		m.gifViewport = append(m.gifViewport, p)
	}
}

func (m *model) startGIF(p *picture) {
	if m.autoplay == nil {
		m.autoplay = make(map[*picture]*autoGIF)
	}
	a := &autoGIF{poster: p, player: player{url: p.url, muted: true}}
	m.autoplay[p] = a
	m.gifLoading++
	data, s, send, url := p.gifData, m.s, m.sendUI, p.url
	go func() {
		if len(data) == 0 && s != nil {
			if reactionImageKey(url) {
				pack, name, _ := strings.Cut(url, ":")
				data = s.gifSticker("/stickers/" + pack + "/" + name + ".gif")
			} else {
				data, _ = s.mediaBytes(url)
			}
		}
		g, _ := openGIF(data)
		send(gifReady{a, g})
	}()
}

func (m *model) syncGIFs() {
	clear(m.gifTargets)
	for p, a := range m.autoplay {
		if !slices.Contains(m.gifViewport, p) {
			delete(m.autoplay, p)
			a.picture = nil
			a.gif = nil
			a.poster = nil
		}
	}
	for _, p := range m.gifViewport {
		if m.autoplay[p] == nil && m.gifLoading < maxAutoGIFs {
			m.startGIF(p)
		}
	}
	clear(m.gifViewport)
	m.gifViewport = m.gifViewport[:0]
}

func (m *model) nextGIF(a *autoGIF) tea.Cmd {
	if a.poster == nil || a.paused || a.gif == nil {
		return nil
	}
	frame, delay, ended := a.gif.advance()
	if ended {
		a.paused = true
		a.ended = true
		return nil
	}
	a.picture = frame
	tick := gifPulse{a, a.generation}
	return tea.Tick(max(delay, 65*time.Millisecond), func(time.Time) tea.Msg { return tick })
}

func (m *model) autoPlayer(pic media) *player {
	if a := m.autoplay[m.cache[pic.U]]; a != nil && a.ready {
		return &a.player
	}
	return nil
}
func (m *model) controlGIF(a *autoGIF, stop bool) tea.Cmd {
	a.generation++
	if stop || a.ended {
		a.gif.index, a.gif.loops = 0, 0
		a.ended = false
		a.paused = stop
		a.picture = nil
	} else {
		a.paused = !a.paused
	}
	return m.nextGIF(a)
}

// Older sticker caches contain PNG thumbnails only. Retrieve the original
// once on demand and keep it in the existing bounded media cache.
func (s *session) gifSticker(path string) []byte {
	if data := s.disk.read(path, "media", 30*24*time.Hour); len(data) > 0 {
		return data
	}
	var data []byte
	if s.stickerResource("raw", path, &data) != nil {
		return nil
	}
	if gifWithinBudget(data) {
		s.disk.write(path, "media", data)
	}
	return data
}

// Proxy URLs and older messages may omit both the extension and the media kind.
func (m *model) detectGIF(pic media) media {
	if p := m.cache[pic.U]; p != nil && p.isGIF && !pic.video() {
		pic.K = "g"
	}
	return pic
}
