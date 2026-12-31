package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	cd "github.com/chromedp/chromedp"
)

func sampleMovie(t *testing.T, ctx context.Context) []byte {
	t.Helper()
	d := newDecoder(ctx)
	defer d.close()
	encoded, e := cd.Run(d.ctx, cd.Evaluate[string](`(async()=>{
 const c=document.createElement("canvas"),g=c.getContext("2d")
 c.width=160;c.height=90
 const recorder=new MediaRecorder(c.captureStream(12),{mimeType:"video/webm;codecs=vp8"})
 const done=new Promise(resolve=>recorder.ondataavailable=e=>resolve(e.data))
 recorder.start()
 for(let i=0;i<36;i++){
 g.fillStyle=i%2?'#215bb1':'#e78033'
 g.fillRect(0,0,160,90)
 g.fillStyle='white';g.fillRect(i*4,20,10,40)
 await new Promise(r=>setTimeout(r,90))
 }
 recorder.stop()
 const reader=new FileReader()
 return new Promise(async resolve=>{reader.onload=()=>resolve(reader.result.split(',')[1]);reader.readAsDataURL(await done)})
 })()`, cd.EvalAwaitPromise))
	if e != nil {
		t.Fatal(e)
	}
	clip, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || clipType(clip) != "video/webm" {
		t.Fatalf("recording %d bytes %v", len(clip), e)
	}
	return clip
}
func pasteFiles(t *testing.T, m *model, names ...string) {
	t.Helper()
	raw := "\"" + strings.Join(names, "\" \"") + "\""
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(raw)})
	runCmd(t, m, cmd)
	if strings.Contains(m.input.Value(), names[0]) {
		t.Fatal("path in draft")
	}
}
func TestDraftThumbClicks(t *testing.T) {
	for _, cell := range []cellSize{{}, {10, 20}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.w, m.h, m.cell = 98, 32, cell
		m.input.SetValue("配文")
		r := m.room()
		r.beginReply(r.messages[0])
		reply := r.reply
		for _, data := range [][]byte{dusk, moon, morning} {
			a, err := preparePaste(data)
			if err != nil {
				t.Fatal(err)
			}
			m.finishPaste(pasteResult{file: a})
		}
		files := r.file.items()
		frame := m.View()
		first := findButton(t, m, "draftThumb", 0, 0)
		middle := findButton(t, m, "draftThumb", 0, 1)
		last := findButton(t, m, "draftThumb", 0, 2)
		if first.Y != middle.Y || middle.Y != last.Y || first.X >= middle.X || middle.X >= last.X {
			t.Fatal(first, middle, last)
		}
		if cell.w > 0 && strings.Count(frame, "\x1bP") < 3 {
			t.Fatal("missing Sixel thumbnails")
		}
		runCmd(t, m, clickAt(m, middle))
		if m.page == nil || m.page.image != &files[1].thumb {
			t.Fatal("wrong attachment opened")
		}
		m.page = nil
		m.View()
		remove := func(index int) {
			m.View()
			p := findButton(t, m, "draftThumb", 0, index)
			for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				_, cmd := m.Update(tea.MouseMsg{Action: action, Button: tea.MouseButtonRight, X: p.X, Y: p.Y})
				runCmd(t, m, cmd)
				m.View()
			}
		}
		m.sending = true
		remove(1)
		m.sending = false
		if len(r.file.items()) != 3 {
			t.Fatal("changed during send")
		}
		remove(1)
		if r.file != files[0] || r.file.next != files[2] || files[2].next != nil || m.input.Value() != "配文" || !m.typing || r.reply != reply || m.page != nil {
			t.Fatal("wrong removal or lost draft")
		}
		clickControl(t, m, "send", 0)
		sent := r.messages[r.current()]
		if len(sent.Media) != 2 || sent.Body != "配文" || sent.Reply == nil || sent.Reply.ID != reply {
			t.Fatal(sent)
		}
		for i, original := range [][]byte{dusk, morning} {
			im, _, err := decodePreview(original)
			if err != nil || m.cache[sent.Media[i].U].img.At(0, 0) != im.At(0, 0) {
				t.Fatal("wrong order", i)
			}
		}
		m.finishPaste(pasteResult{file: files[0]})
		m.input.SetValue("继续写")
		remove(0)
		if r.file != files[2] {
			t.Fatal("first removal")
		}
		remove(0)
		if r.file != nil || m.input.Value() != "继续写" {
			t.Fatal("last removal")
		}
	}
}

func TestDraftThumbResize(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.room().beginReply(m.room().messages[0])
	for range maxAttachments {
		a, err := preparePaste(dusk)
		if err != nil {
			t.Fatal(err)
		}
		m.finishPaste(pasteResult{file: a})
	}
	for _, cell := range []cellSize{{}, {10, 20}} {
		m.cell = cell
		for _, size := range [][2]int{{38, 10}, {38, 16}, {38, 32}, {54, 24}, {112, 40}} {
			m.w, m.h = size[0], size[1]
			for _, masked := range []bool{false, true} {
				m.masked = masked
				frame := m.View()
				if strings.Count(frame, "\n") != m.h-1 || strings.Contains(frame, "\x00") {
					t.Fatal(size)
				}
				for i := range maxAttachments {
					p := findButton(t, m, "draftThumb", 0, i)
					if p.X >= m.w-1 || p.Y >= m.inputRow()-1 || m.hit(p.X, p.Y).index != i {
						t.Fatal(size, i, p)
					}
				}
				if m.w == 38 && m.h == 32 && findButton(t, m, "draftThumb", 0, 11).Y <= findButton(t, m, "draftThumb", 0, 0).Y {
					t.Fatal("did not wrap")
				}
			}
		}
	}
	runCmd(t, m, clickAt(m, findButton(t, m, "draftThumb", 0, 4)))
	if m.draftShown != m.room().file.items()[4] || m.page != nil {
		t.Fatal("wrong reveal")
	}
}

func TestLocalDraftRemoval(t *testing.T) {
	a, b := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	dir := t.TempDir()
	var paths []string
	for i, data := range [][]byte{dusk, moon, morning} {
		p := filepath.Join(dir, fmt.Sprintf("图片 %d.png", i))
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	a.input.SetValue("待发多图测试")
	pasteFiles(t, a, paths...)
	a.View()
	p := findButton(t, a, "draftThumb", 0, 1)
	_, cmd := a.Update(tea.MouseMsg{Button: tea.MouseButtonRight, X: p.X, Y: p.Y})
	runCmd(t, a, cmd)
	clickControl(t, a, "send", 0)
	if len(a.room().messages) == 0 {
		t.Fatal(a.status)
	}
	id := a.room().messages[a.room().current()].ID
	runCmd(t, b, b.refresh(0))
	msg, ok := b.room().replySource(id)
	if !ok || msg.Body != "待发多图测试" || len(msg.pics()) != 2 {
		t.Fatal(msg, b.status)
	}
	for i, want := range [][]byte{dusk, morning} {
		got, err := b.s.mediaBytes(msg.pics()[i].U)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("attachment %d differs: got %d bytes, want %d, %v", i, len(got), len(want), err)
		}
	}
}

func TestAttachmentTray(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 102, 32
	dir := t.TempDir()
	a, b := filepath.Join(dir, "文件 一.png"), filepath.Join(dir, "文件 二.png")
	if os.WriteFile(a, dusk, 0600) != nil || os.WriteFile(b, moon, 0600) != nil {
		t.Fatal("fixtures")
	}
	m.input.SetValue("配文")
	pasteFiles(t, m, a, b)
	panelContains(t, m, "待发送 2 个附件", "配文")
	clickControl(t, m, "draftMenu", 0)
	choose(t, m, "2 ·")
	choose(t, m, "向前移动")
	if !bytes.Equal(m.room().file.data, moon) {
		t.Fatal("order")
	}
	choose(t, m, "2 ·")
	choose(t, m, "移除附件")
	choose(t, m, "继续输入")
	pasteFiles(t, m, a)
	pasteFiles(t, m, b, filepath.Join(dir, "missing.png"))
	if len(m.room().file.items()) != 2 || m.input.Value() != "配文" {
		t.Fatal("partial append")
	}
	clickControl(t, m, "send", 0)
	sent := m.room().messages[m.room().current()]
	if len(sent.pics()) != 2 || sent.Body != "配文" {
		t.Fatal(sent)
	}
	pasteFiles(t, m, a, a, a, a, a, a, a, a, a, a, a, a)
	pasteFiles(t, m, b)
	if len(m.room().file.items()) != 12 || !strings.Contains(m.status, "12") {
		t.Fatal(m.status)
	}
}
func checkMovie(t *testing.T, a, b *model) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	clip := sampleMovie(t, a.ctx)
	path := filepath.Join(dir, "测试 视频.webm")
	still := filepath.Join(dir, "测试 图片.png")
	if os.WriteFile(path, clip, 0600) != nil || os.WriteFile(still, moon, 0600) != nil {
		t.Fatal("fixtures")
	}
	for _, m := range []*model{a, b} {
		m.w, m.h = 118, 40
		m.page = nil
		m.input.Reset()
		m.rooms = map[int]*room{}
		m.bot = false
	}
	a.input.SetValue("视频配文")
	pasteFiles(t, a, path, still)
	if a.room().file == nil || a.room().file.poster == nil {
		t.Fatal(a.status)
	}
	clickControl(t, a, "send", 0)
	if len(a.room().messages) == 0 {
		t.Fatal(a.status)
	}
	sent := a.room().messages[a.room().current()]
	if sent.Body != "视频配文" || len(sent.pics()) != 2 || !sent.pics()[0].video() {
		t.Fatal(sent)
	}
	runCmd(t, b, b.refresh(0))
	b.room().selected = sent.ID
	b.View()
	defer b.stopPlayback()
	b.input.SetValue("保留视频草稿")
	inlineClick := func(key string) {
		t.Helper()
		b.View()
		cmd := clickAt(b, findButton(t, b, key, sent.ID, 0))
		if cmd != nil {
			b.Update(cmd())
		}
		frame := b.View()
		if b.zoom || b.room().selected != sent.ID || b.input.Value() != "保留视频草稿" || !strings.Contains(frame, "视频配文") {
			t.Fatal("left chat", frame)
		}
	}
	inlineClick("inlineFrame")
	if b.player == nil || !b.player.ready || b.player.picture == nil || !b.player.muted {
		t.Fatal("inline start", b.status)
	}
	initial := b.player.time
	time.Sleep(200 * time.Millisecond)
	inlineClick("play")
	if !b.player.paused || b.player.time <= initial {
		t.Fatal("inline pause")
	}
	inlineClick("inlineMute")
	if b.player.muted {
		t.Fatal("inline unmute")
	}
	inlineClick("inlineForward")
	if b.player.time < 1 {
		t.Fatal("inline seek")
	}
	inlineClick("inlineBack")
	if b.player.time > 0.2 {
		t.Fatal("inline rewind")
	}
	inlineClick("inlineStop")
	if b.player != nil {
		t.Fatal("inline stop")
	}
	inlineClick("play")
	runCmd(t, b, clickAt(b, findButton(t, b, "inlineZoom", sent.ID, 0)))
	panelContains(t, b, "视频预览", "T 播放")
	press := func(key string) {
		t.Helper()
		b.View()
		cmd := clickAt(b, findButton(t, b, key, 0, 0))
		if cmd != nil {
			v := cmd()
			if _, ok := v.(clipResult); ok {
				b.Update(v)
			} else {
				runCmd(t, b, func() tea.Msg { return v })
			}
		}
	}
	press("t")
	if b.player == nil || !b.player.ready || b.player.picture == nil {
		t.Fatal("start", b.status)
	}
	b.Update(tea.WindowSizeMsg{Width: 38, Height: 12})
	b.View()
	for _, key := range []string{"t", "v", "k", "j", "n", "y"} {
		findButton(t, b, key, 0, 0)
	}
	b.Update(tea.WindowSizeMsg{Width: 118, Height: 40})
	first := b.player.time
	time.Sleep(300 * time.Millisecond)
	press("t")
	if !b.player.paused || b.player.time <= first {
		t.Fatal("pause", b.player.time)
	}
	press("n")
	if b.player.muted {
		t.Fatal("unmute")
	}
	press("h")
	if b.player == nil || b.player.time > 0.2 {
		t.Fatal("seek", b.status)
	}
	press("l")
	if b.player == nil || b.player.time < 1 {
		t.Fatal("forward", b.status)
	}
	press("h")
	press("y")
	saved, e := filepath.Glob(filepath.Join(dir, "Downloads", "*"))
	if e != nil || len(saved) != 1 {
		t.Fatal("save", e, b.status)
	}
	raw, e := os.ReadFile(saved[0])
	if e != nil || !bytes.Equal(raw, clip) {
		t.Fatal("saved wrong content", e)
	}
	press("j")
	if b.player != nil || b.index != 1 {
		t.Fatal("playing off-screen")
	}
	press("v")
	if b.zoom {
		t.Fatal("close")
	}
	runCmd(t, b, b.toggleMask())
	b.View()
	for _, r := range b.targets {
		if r.id == sent.ID && r.action == "play" {
			t.Fatal("cover bypass")
		}
	}
	runCmd(t, b, b.toggleMask())
	t.Log("video and picture shared one message", sent.ID, fmt.Sprint(len(clip))+" bytes")
}

func TestInlineVideoVisibility(t *testing.T) {
	for _, cell := range []cellSize{{}, {8, 16}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.cell = cell
		m.s = &session{}
		r := m.room()
		pic := media{U: "/img/demo", V: "/img/clip", K: "v"}
		r.messages = []message{{ID: 1, Media: []media{{U: "/img/moon"}, pic}}, {ID: 2, Media: []media{pic}}}
		m.w, m.h = 110, 45
		m.View()
		cmd := clickAt(m, findButton(t, m, "inlineFrame", 1, 1))
		if cmd == nil || m.zoom || m.player == nil || m.player.inline.index != 1 {
			t.Fatal("second video")
		}
		p := m.player
		p.ready = true
		p.picture = m.cache["/img/morning"]
		frame := m.View()
		if strings.Count(frame, "[暂停]") != 1 || strings.Count(frame, "[播放视频]") != 1 {
			t.Fatal("duplicate video", frame)
		}
		m.Update(tea.WindowSizeMsg{Width: 38, Height: 10})
		m.View()
		if m.player != nil {
			t.Fatal("offscreen audio")
		}
		m.Update(clipResult{p: p, pic: m.cache["/img/morning"]})
		if m.player != nil {
			t.Fatal("stale frame")
		}
		m.View()
		clickAt(m, findButton(t, m, "play", 2, 0))
		if m.player == nil || m.zoom {
			t.Fatal("play button")
		}
		m.toggleMask()
		if m.player != nil || strings.Contains(m.View(), "[暂停]") {
			t.Fatal("mask leak")
		}
	}
}

func TestInlineVideoThumbnailSize(t *testing.T) {
	for _, cell := range []cellSize{{}, {8, 16}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.cell = cell
		for _, size := range []int{0, 1, 2} {
			m.size = size
			for _, w := range []int{38, 110} {
				photo := media{U: "/img/demo"}
				video := media{U: photo.U, K: "v", V: "/img/clip"}
				bounds := func(pic media, action string) [2]int {
					links := map[int][]region{}
					m.mediaRows(42, []media{pic}, w, 40, nil, links)
					var dims [2]int
					for _, row := range links {
						for _, r := range row {
							if r.action == action {
								dims[0] = max(dims[0], r.Dx())
								dims[1]++
							}
						}
					}
					return dims
				}
				want := bounds(photo, "photo")
				m.book.VideoPercent = 50
				small := bounds(video, "inlineFrame")
				m.book.VideoPercent = 200
				large := bounds(video, "inlineFrame")
				if small[0] >= want[0] || large[0] <= want[0] || bounds(photo, "photo") != want {
					t.Fatal(small, want, large)
				}
				m.book.VideoPercent = 0
				cover := bounds(video, "inlineFrame")
				m.player = &player{inline: &target{id: 42}, url: video.V, picture: m.cache[photo.U], ready: true}
				playing := bounds(video, "inlineFrame")
				m.player = nil
				if want[0] == 0 || want[1] == 0 || cover != want || playing != want {
					t.Fatalf("cell=%v size=%d width=%d image=%v cover=%v playing=%v", cell, size, w, want, cover, playing)
				}
			}
		}
	}
}

func TestVideoScaleSettings(t *testing.T) {
	testLocalDir(t)
	open := func() *model {
		m := newModel(context.Background(), defaultSite, "demo")
		m.w, m.h = 38, 32
		m.s = &session{account: "video-scale"}
		m.openPositions()
		return m
	}
	m := open()
	m.input.SetValue("保留草稿")
	m.openSlash("/video")
	m.slashKey(tea.KeyMsg{Type: tea.KeyEnter})
	choose(t, m, "75%")
	if m.videoPercent() != 75 || m.input.Value() != "保留草稿" {
		t.Fatal(m.View())
	}
	m.themeMenu()
	choose(t, m, "视频缩放")
	choose(t, m, "自定义")
	for _, v := range []string{"24", "201", "abc"} {
		fieldClick(t, m, v)
		if m.page == nil || m.videoPercent() != 75 {
			t.Fatal(v, m.View())
		}
	}
	fieldClick(t, m, "137%")
	if m.videoPercent() != 137 || open().videoPercent() != 137 {
		t.Fatal(m.View())
	}
	m.videoMenu()
	choose(t, m, "100%")
	if open().videoPercent() != 100 {
		t.Fatal("reset")
	}
}
