package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestLinkParsing(t *testing.T) {
	parse := func(body string) []linkCard { return parseLinks(message{ID: 81, Body: body}, defaultSite) }
	for _, raw := range []string{"https://127.0.0.1/img.png", "https://name@fake.com/test", "https://safe.org:9090/", "https://localhost/test.jpg", "https://www.52dmeme.com/page", "file:///private.png", "https://example.org/\u202e.jpg"} {
		if len(parse(raw)) != 0 {
			t.Fatal(raw)
		}
	}
	for _, ip := range []string{"127.0.0.1", "::1", "10.0.0.3", "::ffff:192.168.1.1", "169.254.169.254", "fe80::1", "fd00::1", "100.64.0.1", "64:ff9b::a00:1"} {
		if publicMediaIP(netip.MustParseAddr(ip)) {
			t.Fatal(ip)
		}
	}
	if !publicMediaIP(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public ip")
	}
	cards := parse("看图 https://img.example.com/foo.PNG?size=3，https://img.example.com/foo.PNG?size=3 和 https://example.org/news。")
	if len(cards) != 2 || len(cards[0].pictures) != 1 || cards[1].endpoint != "/api/chat/messages/81/preview/link?index=1" {
		t.Fatal(cards)
	}
	cards = parse("https://cdn.example.org/m.mp4?key=3 https://images.example.org/c.gif")
	if !cards[0].pictures[0].video() || !cards[1].pictures[0].animated() {
		t.Fatal(cards)
	}
	for _, raw := range []string{"https://twitter.com/news/status/12345678", "https://v.douyin.com/abcdef/", "https://www.instagram.com/reel/abcdefgh/", "https://weibo.com/123456/Abcdef"} {
		cards = parse(raw + " https://example.org")
		if len(cards) != 2 || cards[0].endpoint != "/api/chat/messages/81/preview?index=0" || !strings.HasSuffix(cards[1].endpoint, "link?index=0") {
			t.Fatal(cards)
		}
	}
}
func newPreviewTest(t *testing.T, h http.HandlerFunc) *model {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	m := newModel(context.Background(), server.URL, "chat")
	m.w, m.h = 96, 56
	m.g = 8
	m.s = &session{ctx: m.ctx, origin: server.URL, native: &nativeClient{client: server.Client()}}
	return m
}
func TestLinkCards(t *testing.T) {
	const base = "/api/chat/messages/42/preview"
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case base + "/link?index=0":
			json.NewEncoder(w).Encode(dict{"title": "拍摄日落", "description": "最佳时间\n和取景技巧", "cover": base + "/link/cover?index=0"})
		case base + "?index=0":
			json.NewEncoder(w).Encode(dict{"title": "旅行视频", "description": "日落时分", "media": []dict{{"kind": "image", "url": "https://ignored.invalid/"}, {"kind": "video", "poster": "https://ignored.invalid/"}}})
		case "/img/first", base + "/media/0?index=0", base + "/media/1?index=0&poster=1":
			w.Write(dusk)
		default:
			t.Errorf("unexpected path %s", r.RequestURI)
			w.WriteHeader(404)
		}
	})
	r := m.room()
	msg := message{ID: 42, Body: "https://example.org/news https://x.com/example/status/123456", Media: []media{{U: "/img/first"}}}
	r.merge([]message{msg})
	runCmd(t, m, m.images())
	frame := ansi.Strip(m.View())
	for _, label := range []string{"拍摄日落", "日落时分", "播放视频"} {
		if !strings.Contains(frame, label) {
			t.Fatal(label, frame)
		}
	}
	if len(r.messages[0].pics()) != 3 || m.active != 0 {
		t.Fatal(r.messages[0].pics(), m.active)
	}
	findButton(t, m, "inlineFrame", 42, 2)
	runCmd(t, m, clickAt(m, findButton(t, m, "linkInfo", 42, 0)))
	if len(m.page.rows) != 2 || m.panelHeight(m.page) != 4 || len(m.panelRows()) != 4 || strings.Contains(frame, "最佳时间") {
		t.Fatal(frame, m.panelRows())
	}
	choose(t, m, "浏览器打开原链接")
	if !strings.Contains(m.page.title, "https://example.org/news") {
		t.Fatal(m.page.title)
	}
	choose(t, m, "取消")
	m.page = nil
	m.View()
	runCmd(t, m, clickAt(m, findButton(t, m, "photo", 42, 1)))
	if !m.zoom || m.index != 1 {
		t.Fatal(m.View())
	}
	m.closePhoto()
	runCmd(t, m, m.toggleMask())
	m.View()
	for _, button := range m.targets {
		if button.action == "inlineFrame" {
			t.Fatal("covered video exposed")
		}
	}
	runCmd(t, m, clickAt(m, findButton(t, m, "photo", 42, 2)))
	m.View()
	findButton(t, m, "inlineFrame", 42, 2)
	runCmd(t, m, m.toggleMask())
	r.merge([]message{msg})
	if len(r.messages[0].pics()) != 3 {
		t.Fatal("lost preview on update")
	}
	m.openSlash("/links")
	runCmd(t, m, m.slashKey(tea.KeyMsg{Type: tea.KeyEnter}))
	if len(r.messages[0].pics()) != 1 || !m.book.NoLinks || m.previewLinks() != nil {
		t.Fatal(m.View())
	}
	m.book.NoLinks = false
	cmd := m.previewLinks()
	msg.Body = "编辑后"
	r.merge([]message{msg})
	runCmd(t, m, cmd)
	if len(r.messages[0].links) > 0 {
		t.Fatal("stale result after edit")
	}
}

func TestLinkIsolation(t *testing.T) {
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(dict{"sensitive": true, "title": "hidden", "cover": "https://other.example.org/img.jpg", "media": []dict{{"kind": "image"}}})
	})
	msg := message{ID: 9, Body: "https://x.com/name/status/123456"}
	m.dm = &dmThread{ID: 1, PeerID: 2}
	m.room().messages = []message{msg}
	if m.previewLinks() != nil {
		t.Fatal("DM queried group endpoint")
	}
	m.dm = nil
	m.room().messages = []message{msg}
	runCmd(t, m, m.images())
	if len(m.room().messages[0].pics()) != 0 || strings.Contains(m.View(), "hidden") {
		t.Fatal(m.View())
	}
}
func TestLocalLinkMovie(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("JH_TEST_NATIVE_SITE"), "http://127.0.0.1:") {
		t.Skip("local decoder fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	clip := sampleMovie(t, ctx)
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/api/chat/messages/19/preview?index=0":
			json.NewEncoder(w).Encode(dict{"title": "测试分享", "media": []dict{{"kind": "video"}}})
		case "/api/chat/messages/19/preview/media/0?index=0":
			w.Write(clip)
		default:
			t.Error(r.RequestURI)
			w.WriteHeader(404)
		}
	})
	m.room().messages = []message{{ID: 19, Body: "https://v.douyin.com/abcd/"}}
	runCmd(t, m, m.images())
	m.View()
	pic := m.room().messages[0].pics()[0]
	if m.cache[pic.U].img == nil {
		t.Fatal(m.cache[pic.U].err)
	}
	defer m.stopPlayback()
	cmd := clickAt(m, findButton(t, m, "inlineFrame", 19, 0))
	if cmd == nil {
		t.Fatal(m.View())
	}
	m.Update(cmd())
	if m.zoom || m.player == nil || !m.player.ready || m.player.picture == nil {
		t.Fatal(m.status, m.View())
	}
}

func TestLinkCompactRetry(t *testing.T) {
	const address = "https://github.com/kourou25/jinhuan/pull/138"
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	})
	m.w, m.h = 38, 16
	msg := message{ID: 53, Body: address + "\n这个功能不错", User: user{Name: "lafish"}}
	m.room().merge([]message{msg})
	runCmd(t, m, m.images())
	if !m.room().messages[0].links[0].failed {
		t.Fatal(m.View())
	}
	m.linkInfo(53, 0)
	if len(m.page.rows) != 3 || m.panelHeight(m.page) != 5 {
		t.Fatal(m.View())
	}
	ok := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(dict{"title": "群聊里的寄存柜文件可以点开预览 · GitHub", "description": "冗余摘要", "cover": "/api/chat/messages/53/preview/link/cover?index=0"})
	})
	m.s = ok.s
	choose(t, m, "重新读取预览")
	msg = m.room().messages[0]
	rows, _, texts := m.messageLines(msg, 38, 16, false)
	frame := ansi.Strip(strings.Join(rows, "\n"))
	t.Log(frame)
	if !strings.Contains(frame, "这个功能不错\n\n     │ 群聊") || strings.Contains(frame, "https://") || strings.Contains(frame, "冗余摘要") || strings.Count(frame, "github.com") != 1 || len(msg.pics()) != 0 || len(texts) != 1 || !strings.HasPrefix(msg.Body, address) {
		t.Fatal(frame)
	}
	for _, line := range rows {
		if ansi.StringWidth(line) > 38 {
			t.Fatal(line)
		}
	}
	m.linkInfo(53, 0)
	if len(m.page.rows) != 2 || len(m.panelRows()) != 4 {
		t.Fatal(m.View())
	}
	choose(t, m, "浏览器打开原链接")
	if !strings.Contains(m.page.title, address) {
		t.Fatal(m.page.title)
	}
	choose(t, m, "取消")
	if msg.foldedLink("看这里 " + address) {
		t.Fatal("lost inline link")
	}
}

func TestLinkNoPreviewHosts(t *testing.T) {
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.RequestURI)
		w.WriteHeader(404)
	})
	for i, address := range []string{"https://linux.do/t/topic/12", "http://LINUX.DO./post", "https://www.linux.do:443/t/1", "https://img.linux.do/a.jpg", "https://linux.do/video.mp4", "https://cdn.ldstatic.com/original/blob", "https://ldstatic.com/a.gif"} {
		msg := message{ID: i + 1, Body: address}
		m.room().messages = []message{msg}
		if cmd := m.previewLinks(); cmd != nil || m.linkJobs != 0 {
			t.Fatalf("queued %s", address)
		}
		msg = m.room().messages[0]
		if len(msg.links) != 1 || msg.links[0].endpoint != "" || len(msg.pics()) != 0 || msg.foldedLink(address) {
			t.Fatalf("%+v", msg.links)
		}
		rows, _, _ := m.messageLines(msg, 96, 28, false)
		frame := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(frame, address) || strings.Contains(frame, "│") || strings.Contains(frame, "预览") {
			t.Fatal(frame)
		}
		m.linkInfo(msg.ID, 0)
		if m.page == nil || len(m.page.rows) != 2 {
			t.Fatal("manual actions missing")
		}
		m.page = nil
	}
	if skipPreview("notlinux.do") || skipPreview("linux.do.example.org") {
		t.Fatal("unrelated domain blocked")
	}
}

func TestLinkSkipKeepsServerIndex(t *testing.T) {
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/api/chat/messages/9/preview/link?index=1" {
			t.Errorf("wrong link requested %s", r.RequestURI)
		}
		json.NewEncoder(w).Encode(dict{"title": "另一个网站"})
	})
	m.room().merge([]message{{ID: 9, Body: "https://linux.do:443/t/123\nhttps://example.org/other"}})
	runCmd(t, m, m.images())
	frame := ansi.Strip(m.View())
	if !strings.Contains(frame, "另一个网站") || !strings.Contains(frame, "https://linux.do:443/t/123") || strings.Count(frame, "linux.do") != 1 {
		t.Fatal(frame)
	}
}
