package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestLocalPeerFavorite(t *testing.T) {
	a, peer := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	body := strings.Repeat("收藏长消息", 110) + "结尾"
	msg, err := peer.s.post(8, body, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.input.SetValue("草稿")
	clickMessage(t, a, "menu", msg.ID)
	choose(t, a, "收藏消息")
	if !a.favoriteIDs[msg.ID] || a.input.Value() != "草稿" {
		t.Fatal(a.status)
	}
	a.input.Reset()
	a.favoriteIDs = nil
	runCmd(t, a, a.s.readFavoriteIndex)
	if !a.favoriteIDs[msg.ID] {
		t.Fatal("missing on reconnect")
	}
	open := func() {
		runCmd(t, a, a.savedList(""))
		if !a.favoriteIDs[msg.ID] {
			t.Fatal("missing favorite on server")
		}
		choose(t, a, fmt.Sprintf("#%d ", msg.ID))
	}
	open()
	choose(t, a, "预览全文")
	var full string
	for _, r := range a.page.rows {
		full += r.label
	}
	if full != body {
		t.Fatal("truncated", len(full))
	}
	a.key(tea.KeyMsg{Type: tea.KeyEsc})
	choose(t, a, "填入正文")
	if a.input.Value() != body || a.sending || a.page != nil {
		t.Fatal("draft")
	}
	open()
	choose(t, a, "取消收藏")
	choose(t, a, "确认")
	runCmd(t, a, a.savedList(""))
	if a.favoriteIDs[msg.ID] {
		t.Fatal("not removed")
	}
	h, e := a.s.read(8, 0, 0, 0)
	if e != nil || h.Items[len(h.Items)-1].ID != msg.ID {
		t.Fatal("unexpected post", e)
	}
}

func TestTerminalPathWithoutClipboardText(t *testing.T) {
	const win = `C:\Users\测试\AppData\Local\PixPin\Temp\PixPin_2026-12-30_16-35-34.png`
	for _, s := range []string{win, "\"" + win + "\" ", win + " "} {
		if mediaSuffix("配文"+s) != s {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"https://site.org/abc.png", "/img " + win, win + " 文字", "abc.png"} {
		if mediaSuffix(s) != "" {
			t.Fatal(s)
		}
	}
	m := newModel(context.Background(), defaultSite, "demo")
	path := filepath.Join(t.TempDir(), "PixPin_2026-12-30_16-35-34.png")
	if err := os.WriteFile(path, dusk, 0600); err != nil {
		t.Fatal(err)
	}
	m.typing = true
	var cmd tea.Cmd
	for _, r := range path {
		cmd = m.key(letter(string(r)))
	}
	runCmd(t, m, cmd)
	if m.room().file == nil || m.input.Value() != "" || len(m.room().messages) != 4 {
		t.Fatal(m.status, m.input.Value())
	}
}

func TestMessageStrip(t *testing.T) {
	for _, cell := range []cellSize{{8, 16}, {}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.cell = cell
		m.w, m.h = 100, 45
		msg := m.room().messages[2]
		m.room().messages = []message{msg}
		frame := m.View()
		if cell.w != 0 && strings.Count(frame, "\x1bP0;1q") != 3 {
			t.Fatal("missing Sixel images")
		}
		a, b, c := findButton(t, m, "photo", msg.ID, 0), findButton(t, m, "photo", msg.ID, 1), findButton(t, m, "photo", msg.ID, 2)
		if a.X >= b.X || b.X >= c.X || a.Y != b.Y || b.Y != c.Y {
			t.Fatal(a, b, c)
		}
		clickAt(m, c)
		if !m.zoom || m.index != 2 {
			t.Fatal("wrong photo")
		}
		m.key(letter("v"))
		m.w = 38
		m.room().messages[0].Created = time.Date(2020, 1, 2, 11, 27, 0, 0, time.Local).Unix()
		frame = ansi.Strip(m.View())
		if !strings.Contains(frame, "2020-01-02 11:27") || strings.Contains(frame, "[1]") {
			t.Fatal(frame)
		}
		if findButton(t, m, "photo", msg.ID, 2).Y <= findButton(t, m, "photo", msg.ID, 0).Y {
			t.Fatal("wrap")
		}
		rightMessage(t, m, msg.ID)
		panelContains(t, m, "+1 复读", "回复", "表情回应", "短句回应", "收藏消息")
	}
}

func TestAutoStickerPreload(t *testing.T) {
	testLocalDir(t)
	var count atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/me", "/emoji-search.json", "/stickers/dupes.json":
			fmt.Fprint(w, "{}")
		case "/stickers/packs.json":
			fmt.Fprint(w, `[{"key":"bb","label":"测试","ext":"png","items":["a","b"]}]`)
		case "/stickers/extra-packs.json":
			fmt.Fprint(w, `[{"key":"bm","label":"另一个","ext":"png","items":["c"]}]`)
		case "/api/chat/stickers":
			fmt.Fprint(w, `{"items":[{"message_id":5,"url":"/img/test"},{"message_id":6,"url":"/img/no","unavailable":true}]}`)
		default:
			count.Add(1)
			w.Write(dusk)
		}
	}))
	defer site.Close()
	m := newModel(context.Background(), site.URL, "chat")
	m.s = &session{account: "a", ctx: m.ctx, origin: site.URL, native: &nativeClient{client: site.Client()}}
	m.openPositions()
	m.book.Pinned = []string{"bb:a"}
	m.input.SetValue("草稿")
	m.status = "聊天中"
	for range 2 {
		runCmd(t, m, m.preloadStickers())
		if m.preload != nil || m.pending || m.input.Value() != "草稿" || m.status != "聊天中" || count.Load() != 4 {
			t.Fatal(count.Load(), m.status)
		}
		for _, k := range []string{"bb:a", "bb:b", "bm:c", "saved:/img/test"} {
			raw, e := os.ReadFile(m.s.disk.path(k, "png"))
			if e != nil || len(raw) == 0 || bytes.HasPrefix(raw, []byte("\x89PNG")) {
				t.Fatal(k, e)
			}
		}
	}
	private := newModel(context.Background(), site.URL, "chat")
	private.s = &session{account: "a", ctx: private.ctx, origin: site.URL, native: &nativeClient{client: site.Client()}}
	private.memoryOnly = true
	private.openPositions()
	runCmd(t, private, private.preloadStickers())
	if private.s.disk != nil || len(private.packCache.data) != 4 || count.Load() != 8 {
		t.Fatal("memory preload", private.cacheReport, count.Load())
	}
	if cmd := private.showPack(message{}, "测试", []string{"bb:a", "bb:b", "bm:c"}); cmd != nil || strings.Contains(private.View(), "加载中") {
		t.Fatal("warm memory page queued work")
	}
	if cmd := private.fillStickers(private.show("收藏"), private.stickers); cmd != nil || private.page.grid.thumbs[0] == nil {
		t.Fatal("saved thumbnail was not ready")
	}
	runCmd(t, private, private.preloadStickers())
	if count.Load() != 8 {
		t.Fatal("repeated download", count.Load())
	}
	st := private.stickers[0]
	key := "saved:" + st.URL
	late := savedThumbnail{private.s, packReady{key, private.packCache.data[key]}}
	private.updateSticker(st, false)
	private.Update(late)
	if private.packCache.data[key] != nil {
		t.Fatal("removed favorite restored by late thumbnail")
	}
	private.updateSticker(st, true)
	private.Update(late)
	if private.packCache.data[key] == nil {
		t.Fatal("new favorite not cached")
	}
}
