package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/zalando/go-keyring"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testLocalDir(t *testing.T) string {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	dir := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(k, dir)
	}
	base, e := os.UserConfigDir()
	if e != nil {
		t.Fatal(e)
	}
	return filepath.Join(base, "jinhuan-cli")
}

func TestMaintenanceButtons(t *testing.T) {
	testLocalDir(t)
	m := newModel(context.Background(), defaultSite, "start")
	for _, w := range []int{38, 62, 80, 140} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
		m.View()
		clickAt(m, findButton(t, m, "6", 0, 0))
		if !m.memoryOnly {
			t.Fatal("no memory mode", w)
		}
		clickAt(m, findButton(t, m, "6", 0, 0))
		clickAt(m, findButton(t, m, "5", 0, 0))
		if m.page == nil || m.clearOnExit {
			t.Fatal("no confirmation")
		}
		choose(t, m, "取消")
		if m.page != nil || m.clearOnExit {
			t.Fatal("clear cancelled")
		}
	}
	m.autoDownload = autoEnabled()
	if !m.autoDownload {
		t.Fatal("background downloads disabled by default")
	}
	m.checking = true
	m.View()
	clickAt(m, findButton(t, m, "4", 0, 0))
	m.Update(releaseCheck{})
	choose(t, m, "关闭自动下载")
	choose(t, m, "确认")
	if autoEnabled() {
		t.Fatal("disable updates")
	}
	choose(t, m, "开启自动下载")
	choose(t, m, "确认")
	if !autoEnabled() {
		t.Fatal("update choice not saved")
	}
	m.page = nil
	m.demo()
	for _, w := range []int{38, 62, 80, 140} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 25})
		m.input.SetValue("配文")
		m.typing = true
		m.View()
		runCmd(t, m, clickAt(m, findButton(t, m, "emojiPicker", 0, 0)))
		if m.page == nil || m.page.pack == nil {
			t.Fatal("no emoji panel", w)
		}
		m.page = nil
		m.View()
		runCmd(t, m, clickAt(m, findButton(t, m, "stickerList", 0, 0)))
		if m.page == nil || !strings.HasPrefix(m.page.title, "收藏的表情") {
			t.Fatal("no sticker panel", w)
		}
		m.page = nil
		if w >= 80 {
			m.View()
			runCmd(t, m, clickAt(m, findButton(t, m, "savedEmoji", 0, 0)))
			if m.page == nil || m.page.title != "我的表情" {
				t.Fatal("missing saved panel")
			}
			m.page = nil
		}
		if m.input.Value() != "配文" {
			t.Fatal("lost text")
		}
	}
}

func TestStickerPersistenceAndCleanup(t *testing.T) {
	root := testLocalDir(t)
	var calls atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/me", "/emoji-search.json", "/stickers/dupes.json":
			fmt.Fprint(w, "{}")
		case "/stickers/packs.json":
			fmt.Fprint(w, `[{"key":"bb","label":"测试","ext":"png","items":["a","b","c"]}]`)
		case "/stickers/extra-packs.json":
			fmt.Fprint(w, "[]")
		default:
			w.Write(dusk)
		}
	}))
	defer site.Close()
	open := func(account string, private bool) *model {
		m := newModel(context.Background(), site.URL, "chat")
		m.s = &session{account: account, ctx: m.ctx, origin: site.URL, native: &nativeClient{client: site.Client()}}
		m.g = 1
		m.memoryOnly = private
		m.openPositions()
		return m
	}
	a := open("a", false)
	a.remember()
	keys := []string{"bb:a", "bb:b", "bb:c"}
	a.emojis = a.s.catalog(false)
	a.w, a.h = 38, 10
	runCmd(t, a, a.showPack(message{}, "测试", keys))
	if !strings.Contains(a.View(), "[缓存整包]") {
		t.Fatal(a.View())
	}
	for _, b := range a.page.pack.buttons {
		if b.action == "cache" {
			packClick(t, a, b.Min.X, b.Min.Y, tea.MouseButtonLeft)
		}
	}
	if !strings.Contains(a.page.info, "已缓存 3 张") {
		t.Fatal(a.page.info)
	}
	if a.s.savedThumb("/img/test") == nil {
		t.Fatal("missing saved thumbnail")
	}
	before := calls.Load()
	b := open("a", false)
	if b.s.savedThumb("/img/test") == nil || len(b.s.catalog(false).Groups) < 2 {
		t.Fatal("cached data missing")
	}
	for _, k := range keys {
		if b.s.platformPicture(k, "png").img == nil {
			t.Fatal(k)
		}
	}
	if calls.Load() != before {
		t.Fatal("cache hit made network request", before, calls.Load())
	}
	other := open("other", false)
	other.remember()
	if other.s.disk.image(keys[0]) != nil {
		t.Fatal("cross-account cache")
	}
	private := open("a", true)
	if private.s.disk != nil || private.book.path != "" {
		t.Fatal("persistence in memory mode")
	}
	if e := setAuto(true); e != nil {
		t.Fatal(e)
	}
	unknown := filepath.Join(root, "notes.txt")
	if e := os.WriteFile(unknown, []byte("personal"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := clearLocal(root); e != nil {
		t.Fatal(e)
	}
	entries, e := os.ReadDir(root)
	if e != nil || len(entries) != 1 || entries[0].Name() != "notes.txt" || !autoEnabled() {
		t.Fatal(entries, e)
	}
	t.Log("warm catalog, platform stickers and saved thumbnail made zero HTTP requests")
}

func TestUpdateChecks(t *testing.T) {
	if !newer("v0.10.0", "0.9.9") || newer("v0.10.0", "0.10.0") || newer("v0.10.0", "1.0.0") || newer("v1.0.1-rc", "0.9.0") {
		t.Fatal("version ordering")
	}
	path := filepath.Join(t.TempDir(), binaryName())
	err := os.WriteFile(path, []byte("original"), 0700)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("new version")
	asset := releaseAsset{Name: binaryName(), Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	for _, bad := range []string{"new versio", "new version!", "NEW VERSION"} {
		if replaceBinary(path, strings.NewReader(bad), asset) == nil {
			t.Fatal("accepted invalid release")
		}
		if b, _ := os.ReadFile(path); string(b) != "original" {
			t.Fatal("changed old version")
		}
	}
	if err := replaceBinary(path, bytes.NewReader(data), asset); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, data) {
		t.Fatal("wrong installed binary")
	}
}
func TestPublishedUpdate(t *testing.T) {
	if os.Getenv("JH_VERIFY_RELEASE") != "1" {
		t.Skip("explicit GitHub release verification")
	}
	v := checkRelease(context.Background(), "0.0.0")
	if v.err != nil || v.release == nil {
		t.Fatal(v.err)
	}
	d := v.release.download(context.Background(), "0.0.0")
	if d.err != nil {
		t.Fatal(d.err)
	}
	path := filepath.Join(t.TempDir(), binaryName())
	if err := os.WriteFile(path, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := replaceBinary(path, bytes.NewReader(d.data), d.asset); err != nil {
		t.Fatal(err)
	}
	t.Log(v.release.Tag, d.asset.Name, d.asset.Digest)
}

func TestLocalMemoryPackPreload(t *testing.T) {
	testLocalDir(t)
	m := localParticipant(t, "testuser")
	m.memoryOnly = true
	m.openPositions()
	m.w, m.h, m.cell = 52, 32, cellSize{10, 20}
	c := m.s.catalog(false)
	var keys, all []string
	for _, group := range c.Groups {
		for _, key := range group.Items {
			if strings.HasPrefix(key, "paiju:") {
				keys = append(keys, key)
			}
			if strings.HasPrefix(key, "paiju:") || strings.HasPrefix(key, "paijuka:") {
				all = append(all, key)
			}
		}
	}
	c.Groups = []emojiGroup{{Items: all}}
	start := time.Now()
	runCmd(t, m, m.startPreload(stickerInventory{session: m.s, catalog: c}))
	t.Logf("preloaded %s in %v, %.1f MiB pixels", m.cacheReport, time.Since(start), float64(m.packCache.bytes)/(1<<20))
	if m.s.disk != nil || len(keys) < 161 || len(m.packCache.data) <= 256 {
		t.Fatal("expected both packs in memory", len(keys), len(all))
	}
	for _, key := range all {
		if m.packImage(key) == nil {
			t.Fatal("missing", key)
		}
	}
	if m.showPack(message{}, "表情包 · 牌局小人", keys) != nil {
		t.Fatal("cold first page")
	}
	g := m.page.pack
	if len(g.pages) != 17 {
		t.Fatal("pages", len(g.pages))
	}
	for i := 0; i <= len(g.pages); i++ {
		page := i % len(g.pages)
		if m.packPage(m.page, g.rows[g.pages[page]].first) != nil || strings.Contains(m.View(), "加载中") {
			t.Fatal("cold page", page+1)
		}
	}
}

func TestLocalPackDownload(t *testing.T) {
	testLocalDir(t)
	m := localParticipant(t, "testuser")
	m.openPositions()
	if m.s.disk == nil {
		t.Fatal("missing account scope")
	}
	runCmd(t, m, m.emojiMenu(message{}))
	packButton(t, m, "g")
	choose(t, m, "表情包 · 牌局小人")
	keys := m.page.pack.keys
	if len(keys) < 161 {
		t.Fatal("missing pack")
	}
	m.View()
	for _, b := range m.page.pack.buttons {
		if b.action == "cache" {
			packClick(t, m, b.Min.X, b.Min.Y, tea.MouseButtonLeft)
			break
		}
	}
	if m.preload != nil || !strings.Contains(m.page.info, "失败 0 张") {
		t.Fatal(m.page.info)
	}
	recovered := &stickerDisk{aead: m.s.disk.aead, scope: m.s.disk.scope, dir: m.s.disk.dir}
	for _, k := range keys {
		if recovered.image(k) == nil {
			t.Fatal("not cached", k)
		}
	}
	t.Log("read cached stickers from disk", len(keys))
}
