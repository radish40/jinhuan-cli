package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func beginAuto(t *testing.T, m *model) tea.Cmd {
	t.Helper()
	ch := make(chan tea.Msg, 4)
	m.sendUI = func(v tea.Msg) { ch <- v }
	m.View()
	select {
	case v := <-ch:
		_, tick := m.Update(v)
		if tick == nil {
			t.Fatalf("GIF did not start: %T", v)
		}
		return tick
	case <-time.After(2 * time.Second):
		t.Fatal("no GIF decoder")
	}
	return nil
}
func TestAutoplayGIF(t *testing.T) {
	for _, cell := range []cellSize{{}, {8, 16}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.w, m.h, m.cell = 88, 32, cell
		data := gifFixture(t)
		img, _, _ := decodePreview(data)
		const url = "/img/no-extension"
		pic := media{U: url}
		msg := message{ID: 1, Media: []media{pic}}
		m.room().messages = []message{msg}
		p := &picture{img: img, url: url, gifData: data, isGIF: true}
		m.cache[url] = p
		tick := beginAuto(t, m)
		first := m.View()
		_, next := m.Update(tick())
		second := m.View()
		a := m.autoplay[p]
		if a == nil || a.gif.index != 2 || first == second || !strings.Contains(second, "暂停") {
			t.Fatal("inline playback")
		}
		m.inlineControl(target{1, 0, "inlineFrame"})
		if !a.paused {
			t.Fatal("pause")
		}
		m.Update(next())
		if a.gif.index != 2 {
			t.Fatal("stale tick advanced paused GIF")
		}
		m.inlineControl(target{1, 0, "play"})
		m.openPhoto(1, 0)
		if !strings.Contains(m.View(), "T 暂停") || m.autoPlayer(pic) == nil {
			t.Fatal("preview playback")
		}
		m.playControl("t")
		if !a.paused {
			t.Fatal("preview pause")
		}
		m.playControl("t")
		m.masked = true
		m.View()
		if len(m.autoplay) > 0 || a.gif != nil {
			t.Fatal("masked GIF retained")
		}
		m.masked = false
		tick = beginAuto(t, m)
		m.hidden = true
		m.View()
		if _, cmd := m.Update(tick()); cmd != nil || len(m.autoplay) > 0 {
			t.Fatal("hidden GIF still playing")
		}
	}
}
func TestLocalGIFPlayback(t *testing.T) {
	sender, receiver := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	a, err := preparePaste(gifFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := sender.s.postAttachments(8, "动图", 0, a, false)
	if err != nil {
		t.Fatal(err)
	}
	history, err := receiver.s.read(8, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range history.Items {
		if v.ID == msg.ID {
			receiver.room().messages = []message{v}
		}
	}
	if len(receiver.room().messages) != 1 {
		t.Fatal("no peer message")
	}
	pic := receiver.room().messages[0].pics()[0]
	verify := func(s *session) {
		p := loadPicture(s, pic.U)().(picture)
		if p.err != nil || !p.isGIF || !gifWithinBudget(p.gifData) {
			t.Fatalf("lost animation %v %s", p.err, p.info)
		}
		receiver.cache[pic.U] = &p
		tick := beginAuto(t, receiver)
		receiver.Update(tick())
		if a := receiver.autoPlayer(pic); a == nil || a.gif.index != 2 {
			t.Fatal("peer GIF did not advance")
		}
	}
	verify(receiver.s)
	site := os.Getenv("JH_TEST_LOCAL_SITE")
	if strings.HasPrefix(site, "http://127.0.0.1:") {
		s, _, err := login(receiver.ctx, site, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		verify(s)
	}
}

func TestGIFStickerCache(t *testing.T) {
	dir := testLocalDir(t)
	key, e := localCipher(dir)
	if e != nil {
		t.Fatal(e)
	}
	d := &stickerDisk{dir: filepath.Join(dir, stickerFolder), aead: key}
	data := gifFixture(t)
	img, _, _ := decodePreview(data)
	d.write("/stickers/qq/1.gif", "media", data)
	if len(d.read("/stickers/qq/1.gif", "media", time.Hour)) == 0 {
		t.Fatal("missing GIF cache")
	}
	m := newModel(context.Background(), defaultSite, "demo")
	m.s = &session{disk: d}
	m.room().messages = []message{{ID: 1, Body: "[qq:1]"}}
	m.cache["qq:1"] = &picture{url: "qq:1", img: img}
	tick := beginAuto(t, m)
	first := m.View()
	m.Update(tick())
	if first == m.View() {
		t.Fatal("cached sticker still static")
	}
	m.room().messages = append(m.room().messages, message{ID: 2, Body: strings.Repeat("下一条\n", 50)})
	m.View()
	if len(m.autoplay) != 0 {
		t.Fatal("offscreen sticker still playing")
	}
}

func TestGIFViewportLimit(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.cell = cellSize{10, 20}
	m.w, m.h = 100, 90
	data := gifFixture(t)
	img, _, _ := decodePreview(data)
	msg := message{ID: 1}
	for _, url := range []string{"/img/a", "/img/b", "/img/c", "/img/d"} {
		msg.Media = append(msg.Media, media{U: url, K: "g"})
		m.cache[url] = &picture{url: url, img: img, isGIF: true, gifData: data}
	}
	m.room().messages = []message{msg}
	ready := make(chan tea.Msg, 5)
	m.sendUI = func(v tea.Msg) { ready <- v }
	m.View()
	if len(m.autoplay) != maxAutoGIFs {
		t.Fatal(len(m.autoplay))
	}
	for range maxAutoGIFs {
		select {
		case v := <-ready:
			_, tick := m.Update(v)
			if tick == nil {
				t.Fatal("missing tick")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timeout")
		}
	}
	m.openPhoto(1, 3)
	m.View()
	if len(m.autoplay) != 1 || m.autoplay[m.cache["/img/d"]] == nil {
		t.Fatal("preview did not replace inline players")
	}
}
