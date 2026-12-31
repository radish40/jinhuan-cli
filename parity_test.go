package main

import (
	"context"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runCmd(t *testing.T, m *model, c tea.Cmd) {
	t.Helper()
	for c != nil {
		v := c()
		if result, ok := v.(complete); ok && result.err != nil {
			t.Fatal(result.err)
		}
		if result, ok := v.(posted); ok && result.err != nil {
			t.Fatal(result.err)
		}
		if batch, ok := v.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				runCmd(t, m, cmd)
			}
			return
		}
		_, c = m.Update(v)
	}
}
func choose(t *testing.T, m *model, label string) {
	t.Helper()
	if m.page == nil {
		t.Fatal("missing menu", label, m.status)
	}
	for i, x := range m.page.rows {
		if (x.label == label || strings.HasPrefix(x.label, label) && label != "填入正文") && x.run != nil {
			m.View()
			for i >= m.page.top+m.listHeight(m.page) {
				m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, Y: m.panelTop() + 2})
				m.View()
			}
			for m.page.inbox == nil && i < m.page.top || m.page.inbox != nil && i >= m.page.inbox.first && i < m.page.top+m.page.inbox.first {
				m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, Y: m.panelTop() + 2})
				m.View()
			}
			y := m.panelTop() + i - m.page.top + m.listStart(m.page)
			if m.page.inbox != nil {
				y = m.panelTop() + m.page.inbox.row(m.page, i)
			}
			for _, a := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				_, cmd := m.Update(tea.MouseMsg{Action: a, Button: tea.MouseButtonLeft, X: 3, Y: y})
				runCmd(t, m, cmd)
			}
			return
		}
	}
	t.Fatal("missing", label, m.page.title, m.page.rows)
}
func TestPastePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "群聊 截图.png")
	if e := os.WriteFile(path, dusk, 0600); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{path, "\"" + path + "\"", (&url.URL{Scheme: "file", Path: path}).String()} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.input.SetValue("配文")
		runCmd(t, m, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(raw), Paste: true}))
		if m.room().file == nil || m.input.Value() != "配文" {
			t.Fatal(m.status, m.input.Value())
		}
		runCmd(t, m, m.submit())
		if msg := m.room().messages[4]; msg.Body != "配文" || len(msg.Media) != 1 {
			t.Fatal(msg)
		}
	}
	m := newModel(context.Background(), defaultSite, "demo")
	m.input.SetValue(path)
	runCmd(t, m, m.submit())
	if m.room().file == nil || m.input.Value() != "" || m.sending {
		t.Fatal("path not staged")
	}
	m.room().file = nil
	m.input.SetValue(`"C:\Users\名字\Desktop\私密 图片.jpg"`)
	runCmd(t, m, m.submit())
	if len(m.room().messages) > 4 || m.status == "" {
		t.Fatal("sent private path")
	}
}
func TestMasksAndEscape(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.cell = cellSize{8, 16}
	m.key(letter("B"))
	v := m.View()
	if !strings.Contains(v, "图片已遮罩") || strings.Contains(v, "\x1bP") {
		t.Fatal("leak")
	}
	clickAt(m, findButton(t, m, "photo", 119448, 0))
	if !strings.Contains(m.View(), "\x1bP") {
		t.Fatal("reveal")
	}
	clickAt(m, findButton(t, m, "photo", 119448, 0))
	m.key(letter("d"))
	if !m.zoom || strings.Contains(m.View(), "\x1bP") {
		t.Fatal("next image exposed")
	}
	m.key(letter("v"))
	m.room().file, _ = preparePaste(dusk)
	m.typing = true
	m.input.SetValue("private")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.hidden || m.room().file == nil || strings.TrimSpace(m.View()) != "" {
		t.Fatal("privacy")
	}
	m.Update(resumed(""))
	if m.input.Value() != "private" {
		t.Fatal("draft")
	}
}
func TestLocalMenus(t *testing.T) {
	site := os.Getenv("JH_TEST_NATIVE_SITE")
	if !strings.HasPrefix(site, "http://127.0.0.1:") {
		t.Skip("local fixture only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c := passwordLogin(ctx, site, "testuser", "demo-local-pass")
	if c.err != nil {
		t.Fatal(c.err)
	}
	defer c.s.close()
	m := newModel(ctx, site, "chat")
	m.g = 8
	m.groups = c.groups
	m.s = c.s
	path := filepath.Join(t.TempDir(), "本地 图片.png")
	if err := os.WriteFile(path, dusk, 0600); err != nil {
		t.Fatal(err)
	}
	m.input.SetValue("菜单测试")
	runCmd(t, m, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(path), Paste: true}))
	runCmd(t, m, m.submit())
	r := m.room()
	msg := r.messages[0]
	if len(msg.pics()) != 1 || msg.Body != "菜单测试" {
		t.Fatal(msg)
	}
	t.Log("image uploaded as attachment", msg.ID)
	m.lastRead = time.Now()
	m.View()
	runCmd(t, m, m.syncGroups())
	if r.receipt != msg.ID || !r.seen[msg.ID] {
		t.Fatal("receipt failed")
	}
	open := func() { m.page = nil; m.messageMenu(r.messages[0], 0) }
	open()
	choose(t, m, "收藏消息")
	runCmd(t, m, m.savedList(""))
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "预览全文")
	if m.page.rows[0].label != "菜单测试" {
		t.Fatal(m.page)
	}
	m.page = m.page.back
	choose(t, m, "填入正文")
	if m.input.Value() != "菜单测试" {
		t.Fatal("favorite")
	}
	m.input.Reset()
	runCmd(t, m, m.savedList(""))
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "填入正文和全部附件")
	m.View()
	caption := "改过的配文"
	if r.file.source.fixedCaption {
		if _, e := c.s.postSaved(8, caption, 0, *r.file.source); e == nil {
			t.Fatal("expected original caption guard")
		}
		caption = msg.Body
	}
	m.input.SetValue(caption)
	runCmd(t, m, m.submit())
	if len(r.messages) != 2 || r.messages[1].Body != caption || len(r.messages[1].pics()) != 1 {
		t.Fatal("saved attachment")
	}
	open()
	choose(t, m, "添加表情")
	runCmd(t, m, m.stickerList())
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "放入输入框")
	runCmd(t, m, m.stickerList())
	if m.page.grid == nil || m.page.grid.thumbs[0] == nil {
		t.Fatal("thumbnail missing")
	}
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "放入输入框")
	if m.room().file == nil {
		t.Fatal("no sticker")
	}
	runCmd(t, m, m.submit())
	if len(r.messages) != 3 || len(r.messages[2].pics()) != 2 {
		t.Fatal("sticker not sent")
	}
	t.Log("favorites and stickers")
	runCmd(t, m, m.stickerList())
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "移除")
	choose(t, m, "确认")
	runCmd(t, m, m.savedList(""))
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	choose(t, m, "取消收藏")
	choose(t, m, "确认")
	for _, op := range []string{"reactions", "boosts", "edit"} {
		val := map[string]string{"reactions": "👍", "boosts": "好看", "edit": "更新菜单测试"}[op]
		runCmd(t, m, m.mutate(r.messages[0], op, val))
		t.Log(op, m.status)
	}
	if len(r.messages[0].Reactions) == 0 || len(r.messages[0].Boosts) == 0 || r.messages[0].Body != "更新菜单测试" {
		t.Fatal(r.messages[0])
	}
	runCmd(t, m, m.showReplies(msg.ID, false))
	runCmd(t, m, m.search("更新菜单测试", false, 0))
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	for _, label := range []string{"群文件", "群成员", "红包记录", "@我和回复我", "图片记录", "群设置", "水群榜", "群活动"} {
		m.page = nil
		m.mainMenu()
		choose(t, m, label)
		m.View()
		switch label {
		case "群设置":
			choose(t, m, "完全静音")
			m.settings()
			if strings.HasPrefix(m.page.rows[0].label, "取消") {
				choose(t, m, "取消置顶")
			} else {
				choose(t, m, "置顶本群")
			}
		case "水群榜":
			choose(t, m, "今日 · 消息")
		case "群活动":
			choose(t, m, "投票列表")
		}
		t.Log(label)
	}
	m.page = nil
	fp := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(fp, []byte("group upload test"), 0600); err != nil {
		t.Fatal(err)
	}
	m.sendFile()
	m.page.submit(fp)
	choose(t, m, "确认")
	if r.messages[len(r.messages)-1].Media[0].K != "f" {
		t.Fatal("missing file")
	}
	t.Log("file upload")
	for _, kind := range []string{"投票", "接龙"} {
		m.activities()
		choose(t, m, "发起"+kind)
		m.page.submit("测试|选项一|选项二")
		choose(t, m, "确认")
		m.activities()
		choose(t, m, kind+"列表")
		choose(t, m, "#")
		t.Log(kind, m.page.title)
		if kind == "投票" {
			choose(t, m, "选项一")
		} else {
			choose(t, m, "参加接龙")
		}
		choose(t, m, "确认")
		m.activities()
		choose(t, m, kind+"列表")
		choose(t, m, "#")
		choose(t, m, "结束活动")
		choose(t, m, "确认")
	}
	runCmd(t, m, m.mutate(r.messages[0], "delete", ""))
	if !r.messages[0].Deleted {
		t.Fatal("delete failed")
	}
}

func TestMenusOffline(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.View()
	clickAt(m, findButton(t, m, "more", 0, 0))
	if m.page == nil {
		t.Fatal("menu not opened")
	}
	for _, wh := range [][2]int{{38, 10}, {120, 40}} {
		m.Update(tea.WindowSizeMsg{Width: wh[0], Height: wh[1]})
		for range len(m.page.rows) {
			m.key(tea.KeyMsg{Type: tea.KeyDown})
			if len(strings.Split(m.View(), "\n")) != wh[1] {
				t.Fatal("layout")
			}
		}
	}
	m.page = nil
	m.key(letter("v"))
	m.key(letter("s"))
	m.key(letter("v"))
	m.key(letter("s"))
	choose(t, m, "#119448")
	if m.page.image == nil {
		t.Fatal("no preview")
	}
	choose(t, m, "放入输入框")
	if m.room().file == nil {
		t.Fatal("not staged")
	}
}
func TestPathDeliveredInPieces(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	path := filepath.Join(t.TempDir(), "测试 图片.png")
	if e := os.WriteFile(path, moon, 0600); e != nil {
		t.Fatal(e)
	}
	raw := "\"" + path + "\""
	for _, ch := range "配文" + raw {
		m.key(letter(string(ch)))
	}
	runCmd(t, m, m.acceptCandidate(pathCandidate{m.input.Value(), raw, m.serial}))
	if m.input.Value() != "配文" || m.room().file == nil {
		t.Fatal(m.input.Value())
	}
}

func TestBrowserMenus(t *testing.T) {
	site := os.Getenv("JH_TEST_LOCAL_SITE")
	if !strings.HasPrefix(site, "http://127.0.0.1:") {
		t.Skip("local fixture only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	s, groups, e := login(ctx, site, true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	msg, e := s.post(8, "独立窗口测试", 0, moon)
	if e != nil {
		t.Fatal(e)
	}
	m := newModel(ctx, site, "chat")
	m.s = s
	m.groups = groups
	m.g = 8
	m.room().merge([]message{msg})
	runCmd(t, m, m.addSticker(msg.ID, 0, msg.pics()[0].U))
	runCmd(t, m, m.stickerList())
	choose(t, m, fmt.Sprintf("#%d ", msg.ID))
	if m.page.image == nil {
		t.Fatal("missing image")
	}
	choose(t, m, "移除")
	choose(t, m, "确认")
	runCmd(t, m, m.mutate(msg, "edit", "已编辑"))
	if m.room().messages[0].Body != "已编辑" {
		t.Fatal("edit")
	}
	m.settings()
	choose(t, m, "仅和我有关")
	runCmd(t, m, m.mutate(msg, "delete", ""))
}

func TestImageLinksAreText(t *testing.T) {
	for _, s := range []string{"https://example.org/hello.png", "图片 https://example.org/hi.jpg"} {
		if embeddedPath.MatchString(s) {
			t.Fatal("URL blocked as path", s)
		}
	}
}
