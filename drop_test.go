package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const sampleDrop = "https://drop.lafi.sh/f/abcd1234"

func TestDropParsing(t *testing.T) {
	parse := func(body string) []linkCard { return parseLinks(message{ID: 19, Body: body}, defaultSite) }
	c := parse(sampleDrop + "?a=2 " + sampleDrop + " https://drop.lafi.sh/f/test_2")
	if len(c) != 2 || c[0].dropID != "abcd1234" || c[1].endpoint != "/api/chat/messages/19/preview/drop?index=1&file=test_2" {
		t.Fatal(c)
	}
	c = parse(sampleDrop + " https://example.org/test")
	if !strings.HasSuffix(c[1].endpoint, "link?index=0") {
		t.Fatal(c)
	}
	for _, raw := range []string{"http://drop.lafi.sh/f/abcd", "https://drop.lafi.sh/f/a.jpg", "https://drop.lafi.sh/f/foo/bar", "https://drop.lafi.sh/f/abc%64", "https://drop.lafi.sh./f/abcd"} {
		if len(parse(raw)) > 0 {
			t.Fatal(raw)
		}
	}
	c = parse("https://52dmeme.com/yearbook-2026.html?secret=123#name https://example.org/path")
	if len(c) != 2 || c[0].sitePage != defaultSite+"/yearbook-2026.html" || c[0].title != "2026 年度报告" || !strings.HasSuffix(c[1].endpoint, "link?index=0") {
		t.Fatal(c)
	}
	c[0].readSiteHead([]byte(`<head><title>默认</title><meta property="og:title" content="年度 &amp; 回忆"><meta name="description" content="这一年"><meta property="og:image" content="/cover.png"></head>`))
	if c[0].title != "年度 & 回忆" || c[0].detail != "这一年" || len(c[0].pictures) != 1 || c[0].pictures[0].U != defaultSite+"/cover.png" {
		t.Fatal(c)
	}
}
func TestDropChunks(t *testing.T) {
	b, _ := base64.StdEncoding.DecodeString("WpocOdij5SDGhXgL7M/ltLoN5BlKrHnMJzwGADqf2sSMBNYCyug1kYe0CrGjbnzmGE4x0bBK5FaaiAexnwdqRG/ImTo5")
	d := dropMeta{DEK: bytes.Repeat([]byte{1}, 32), Size: 21, Chunk: 8}
	if data, e := d.decode(b); e != nil || string(data) != "寄存柜文档测试" {
		t.Fatal(string(data), e)
	}
	b[2] ^= 1
	if _, e := d.decode(b); e == nil {
		t.Fatal("accepted altered file")
	}
}
func dropFixture(t *testing.T, name string, size int) *model {
	t.Helper()
	m := newPreviewTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/api/chat/messages/19/preview/drop?index=0&file=abcd1234&check=1":
			json.NewEncoder(w).Encode(dict{"file": "abcd1234"})
		case "/api/chat/messages/19/preview/drop?index=0&file=abcd1234":
			json.NewEncoder(w).Encode(dict{"file": "abcd1234", "token": "short"})
		default:
			t.Errorf("unexpected site request %s", r.RequestURI)
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var grant struct{ Token string }
		if r.Method != "POST" || r.Host != "drop.lafi.sh" || r.RequestURI != "/api/embed/abcd1234/open" || r.Header.Get("Cookie") != "" || json.NewDecoder(r.Body).Decode(&grant) != nil || grant.Token != "short" {
			t.Error("unexpected embed request")
		}
		json.NewEncoder(w).Encode(dict{"name": name, "size": size})
	}))
	t.Cleanup(srv.Close)
	tr := &http.Transport{DisableKeepAlives: true, DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}
	m.s.ctx = context.WithValue(m.s.ctx, routeKey{}, &cliRoute{transport: tr})
	m.room().merge([]message{{ID: 19, Body: sampleDrop}})
	runCmd(t, m, m.images())
	return m
}
func TestDropAutomatic(t *testing.T) {
	m := dropFixture(t, "大文件.zip", 30<<20)
	events := make(chan tea.Msg, 2)
	m.sendUI = func(v tea.Msg) { events <- v }
	m.masked = true
	m.View()
	if len(m.dropJobs) > 0 {
		t.Fatal("masked request")
	}
	m.masked = false
	m.View()
	m.View()
	if len(m.dropJobs) != 1 {
		t.Fatal("expected one automatic job", m.View())
	}
	select {
	case v := <-events:
		m.Update(v)
	case <-time.After(4 * time.Second):
		t.Fatal("timeout")
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, "大文件.zip") || strings.Contains(frame, "点开预览") || len(m.dropJobs) > 0 {
		t.Fatal(frame)
	}
}
func loadFixture(t *testing.T, name string, b []byte) *model {
	t.Helper()
	m := dropFixture(t, name, len(b))
	c := m.dropCard(19, 0)
	j := &dropJob{id: 19, card: *c, body: sampleDrop}
	m.dropJobs = map[string]*dropJob{c.endpoint: j}
	result := j.load(m.s.ctx, m.s, func(context.Context, dropMeta) ([]byte, error) { return b, nil })
	m.Update(result)
	if c.failed {
		t.Fatal(c.detail)
	}
	m.View()
	return m
}
func TestDropImageAndDocument(t *testing.T) {
	var doc bytes.Buffer
	archive := zip.NewWriter(&doc)
	w, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`<document><p><t>文件正文</t></p></document>`))
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	word := loadFixture(t, "笔记.docx", doc.Bytes())
	if !strings.Contains(word.View(), "文件正文") {
		t.Fatal(word.View())
	}
	m := loadFixture(t, "图片.png", dusk)
	runCmd(t, m, clickAt(m, findButton(t, m, "photo", 19, 0)))
	if !m.zoom {
		t.Fatal(m.View())
	}
	m.key(letter("o"))
	if m.page == nil || !strings.Contains(m.page.title, sampleDrop) {
		t.Fatal("missing original file link")
	}
	m = loadFixture(t, "笔记.md", []byte(strings.Repeat("这是很长的文档\n", 150)))
	if frame := ansi.Strip(m.View()); strings.Count(frame, "这是很长") != 8 {
		t.Fatal(frame)
	}
	runCmd(t, m, clickAt(m, findButton(t, m, "dropPreview", 19, 0)))
	if m.page == nil || m.panelHeight(m.page) > m.h/2 {
		t.Fatal(m.View())
	}
	m.page = nil
	c := m.dropCard(19, 0)
	j := &dropJob{id: 19, card: *c, body: sampleDrop}
	m.dropJobs = map[string]*dropJob{c.endpoint: j}
	m.room().merge([]message{{ID: 19, Deleted: true}})
	m.Update(dropResult{job: j, card: *c})
	if strings.Contains(m.View(), "笔记") {
		t.Fatal("revived deleted document")
	}
}
func TestLocalDropMovie(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("JH_TEST_NATIVE_SITE"), "http://127.0.0.1:") {
		t.Skip("local decoder fixture")
	}
	m := loadFixture(t, "视频.webm", sampleMovie(t, context.Background()))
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
