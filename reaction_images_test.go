package main

import (
	"fmt"
	"image"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestReactionArtwork(t *testing.T) {
	testLocalDir(t)
	var requests, clicks atomic.Int32
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stickers/ld/bili_057.png", "/stickers/paiju/cheers.webp", "/emoji/heart.png":
			requests.Add(1)
			w.Write(dusk)
		case "/api/chat/messages/20/reactions":
			if r.Method != "POST" {
				t.Errorf("unexpected %s", r.Method)
			}
			clicks.Add(1)
			fmt.Fprint(w, `{"message":{"id":20,"body":"收到"}}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	m.s.account = "test"
	m.openPositions()
	m.w, m.h = 75, 23
	m.blocks = false
	m.cell = cellSize{11, 22}
	msg := message{ID: 20, Body: "收到", Reactions: []reaction{
		{Emoji: "ld:bili_057", Count: 1, Mine: true, Who: []user{{Name: "麦麦"}}},
		{Emoji: "paiju:cheers", Count: 1, Who: []user{{Name: "Earthcat"}}},
		{Emoji: "❤️", Count: 1, Who: []user{{Name: "小夏"}}},
	}}
	m.room().merge([]message{msg})
	m.masked = true
	runCmd(t, m, m.images())
	if requests.Load() != 0 {
		t.Fatal("fetched behind mask")
	}
	m.masked = false
	runCmd(t, m, m.images())
	if requests.Load() != 3 {
		t.Fatal(requests.Load())
	}
	for _, mine := range []bool{true, false} {
		m.room().messages[0].Mine = mine
		for _, w := range []int{38, 75} {
			m.w = w
			frame := m.View()
			if strings.Count(frame, "\x1bP") != 3 || !strings.Contains(frame, "Earthcat") || strings.Contains(frame, "干杯") || strings.ContainsRune(frame, 0) {
				t.Fatal(frame)
			}
			for _, rx := range msg.Reactions {
				pt := findButton(t, m, "rx:"+rx.Emoji, 20, 0)
				if pt.X >= w-1 || m.hit(pt.X, pt.Y).action != "rx:"+rx.Emoji {
					t.Fatal(pt)
				}
			}
		}
	}
	m.masked = true
	if frame := m.View(); strings.Contains(frame, "\x1bP") || !strings.Contains(frame, "干杯") {
		t.Fatal(frame)
	}
	m.masked = false
	m.blocks = true
	if frame := m.View(); !strings.Contains(frame, "干杯") || !strings.Contains(frame, "38;2;") {
		t.Fatal(frame)
	}
	m.blocks = false
	clear(m.cache)
	runCmd(t, m, m.images())
	if requests.Load() != 3 {
		t.Fatal("warm requests", requests.Load())
	}
	m.View()
	pt := findButton(t, m, "rx:paiju:cheers", 20, 0)
	runCmd(t, m, clickAt(m, image.Pt(pt.X, pt.Y)))
	if clicks.Load() != 1 {
		t.Fatal("missed reaction click")
	}
}

func TestLocalReactionArtwork(t *testing.T) {
	m := localParticipant(t, "testuser")
	m.blocks = false
	m.cell = cellSize{10, 22}
	msg := message{ID: 207, Body: "碰杯", Reactions: []reaction{{Emoji: "paiju:cheers", Count: 1, Who: []user{{Name: "小夏"}}}, {Emoji: "👍", Count: 1, Who: []user{{Name: "白鸟"}}}}}
	m.room().messages = []message{msg}
	runCmd(t, m, m.images())
	frame := m.View()
	if strings.Count(frame, "\x1bP") != 2 {
		t.Fatal(ansi.Strip(frame), m.cache)
	}
}

func TestParallelStickerCache(t *testing.T) {
	testLocalDir(t)
	var requests, active, peak atomic.Int32
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); old < n; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(65 * time.Millisecond)
		w.Write(moon)
	})
	m.s.account = "test"
	m.openPositions()
	keys := []string{"bb:a", "bb:b", "bb:c", "bb:d", "bb:e", "bb:f", "bb:g", "bb:h"}
	m.preload = &packDownload{keys: keys, automatic: true}
	start := time.Now()
	runCmd(t, m, m.nextSticker())
	t.Log("first load", time.Since(start), "peak", peak.Load(), m.cacheReport)
	if requests.Load() != 8 || peak.Load() < 2 || peak.Load() > 4 {
		t.Fatal(requests.Load(), peak.Load())
	}
	start = time.Now()
	cmd := m.showPack(message{}, "缓存测试", keys)
	if cmd != nil || len(m.packCache.data) != len(keys) {
		t.Fatal("preloaded page should render synchronously")
	}
	m.packCache = packPictures{}
	cmd = m.showPack(message{}, "磁盘缓存", keys)
	page, ok := cmd().(packDiskPage)
	if !ok || len(page.hits) != len(keys) {
		t.Fatal("warm batch", len(page.hits))
	}
	runCmd(t, m, m.applyPackDisk(page))
	t.Log("warm page", time.Since(start), "extra requests", requests.Load()-8)
	if requests.Load() != 8 || m.packImage("bb:a") == nil {
		t.Fatal("cache miss")
	}
}
