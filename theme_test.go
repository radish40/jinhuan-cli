package main

import (
	"context"
	"image"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestTerminalTheme(t *testing.T) {
	for _, tc := range []struct {
		reply, colors string
		dark          bool
	}{
		{"\x1b]11;rgb:1111/2020/3030\x1b\\", "0;15", true},
		{"\x1b]11;rgb:ff/fc/fe\a", "15;0", false},
		{"", "0;7", false}, {"", "15;0", true},
	} {
		if darkBackground(tc.reply, tc.colors) != tc.dark {
			t.Fatal(tc)
		}
	}
	old := lipgloss.HasDarkBackground()
	t.Cleanup(func() { lipgloss.SetHasDarkBackground(old) })
	m := newModel(context.Background(), defaultSite, "demo")
	m.terminalDark = true
	m.mainMenu()
	choose(t, m, "界面配色")
	choose(t, m, "浅色背景")
	if lipgloss.HasDarkBackground() || m.book.Theme != "light" {
		t.Fatal("light override")
	}
	m.themeMenu()
	choose(t, m, "跟随终端")
	if !lipgloss.HasDarkBackground() || m.book.Theme != "" {
		t.Fatal("automatic theme")
	}
}

func TestMessageFocus(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 100, 40
	frame := ansi.Strip(m.View())
	if strings.Contains(frame, "+1") {
		t.Fatal(frame)
	}
	original := findButton(t, m, "focus", 119447, 0)
	clickAt(m, original)
	m.View()
	if findButton(t, m, "focus", 119447, 0).Y != original.Y || m.readingHistory() {
		t.Fatal("focus moved message")
	}
	m.key(letter("r"))
	if m.room().reply != 119447 {
		t.Fatal("keyboard reply targeted another message")
	}
	m.View()
	// The reply preview reserves two rows. Incoming traffic must not move the new layout.
	original = findButton(t, m, "focus", 119447, 0)
	m.Update(update{read: true, h: history{Items: []message{{ID: 119450, Body: "新消息"}}}})
	m.View()
	if !m.readingHistory() || findButton(t, m, "focus", 119447, 0).Y != original.Y {
		t.Fatal("incoming message shifted focus")
	}
	clickAt(m, findButton(t, m, "latest", 0, 0))
	m.View()
	if m.focusID != 0 || m.readingHistory() {
		t.Fatal("focus stuck")
	}
}

func TestRepeatedTextClicks(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.room().messages = []message{{ID: 1, Body: "开始 Codex_15，测试中文。"}}
	m.View()
	for _, tc := range []struct {
		x    int
		want string
	}{{12, "Codex_15"}, {21, "测试中文"}} {
		pt := image.Pt(tc.x, m.feedTop()+len(m.bodyRows)-1)
		for i := 1; i <= 3; i++ {
			mouseAt(t, m, pt, tea.MouseActionPress, tea.MouseButtonLeft)
			mouseAt(t, m, pt, tea.MouseActionRelease, tea.MouseButtonLeft)
			m.View()
			if i == 2 && (m.selection == nil || m.selection.text != tc.want) {
				t.Fatalf("word: %+v", m.selection)
			}
			if i == 3 && (m.selection == nil || m.selection.text != m.room().messages[0].Body) {
				t.Fatal("line")
			}
		}
	}
}

func TestResizeKeepsReadingText(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	r := m.room()
	r.messages = []message{{ID: 1, Body: strings.Repeat("窗口调整🙂 ABC ", 110)}}
	r.selected = 1
	m.scroll = 6
	m.View()
	last := m.bodyRows[len(m.bodyRows)-1]
	end := last.offset + len(last.text) - 1
	for _, w := range []int{40, 100, 5, 60, 90} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 25})
		m.View()
		if w < 38 {
			continue
		}
		row := m.bodyRows[len(m.bodyRows)-1]
		if row.offset > end || row.offset+len(row.text) <= end {
			t.Fatalf("lost byte %d at %d cols: %+v", end, w, row)
		}
	}
}

func TestFooterClickAndFocusedSend(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 100, 40
	m.View()
	clickAt(m, findButton(t, m, "hint:i", 0, 0))
	if !m.typing {
		t.Fatal("input hint")
	}
	m.View()
	clickAt(m, findButton(t, m, "hint:Esc", 0, 0))
	if m.typing {
		t.Fatal("escape hint")
	}
	m.View()
	p := findButton(t, m, "focus", 119447, 0)
	clickAt(m, p)
	m.View()
	clickAt(m, findButton(t, m, "hint:r", 0, 0))
	if m.room().reply != 119447 {
		t.Fatal("reply hint")
	}
	m.Update(posted{m: message{ID: 119450, Body: "新回复"}})
	m.View()
	if !m.readingHistory() || findButton(t, m, "focus", 119447, 0).Y != p.Y {
		t.Fatal("send shifted history")
	}
}

func TestOwnLeftAndClassicColors(t *testing.T) {
	testLocalDir(t)
	old := lipgloss.HasDarkBackground()
	t.Cleanup(func() { lipgloss.SetHasDarkBackground(old) })
	m := newModel(context.Background(), defaultSite, "demo")
	m.s = &session{account: "appearance"}
	m.openPositions()
	m.w, m.h = 38, 42
	m.input.SetValue("草稿")
	m.openSlash("/theme")
	m.slashKey(tea.KeyMsg{Type: tea.KeyEnter})
	choose(t, m, "自己的消息靠左")
	m.themeMenu()
	choose(t, m, "经典亮色")
	m.themeMenu()
	choose(t, m, "浅色背景")
	if !m.book.OwnLeft || !m.book.ClassicColors || m.book.Theme != "light" || m.input.Value() != "草稿" {
		t.Fatal(m.View())
	}
	for _, w := range []int{38, 52, 100} {
		m.w = w
		m.View()
		for _, id := range []int{119448, 119449} {
			if findButton(t, m, "mention", id, 0).X != 2 {
				t.Fatal(m.View())
			}
		}
		y := len(m.bodyRows) - 1
		l := m.bodyRows[y]
		if l.left != ansi.StringWidth(bodyIndent) {
			t.Fatal(l)
		}
		for i, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionMotion, tea.MouseActionRelease} {
			m.mouse(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: l.left + []int{0, 7, 7}[i], Y: m.feedTop() + y})
		}
		if m.selection == nil || m.selection.text != "这张我想" {
			t.Fatal(m.selection)
		}
		m.selection = nil
	}
	rightMessage(t, m, 119449)
	if !strings.Contains(ansi.Strip(m.View()), "编辑消息") {
		t.Fatal(m.View())
	}
	m.page = nil
	m.cell = cellSize{8, 16}
	m.room().messages[2].Mine = true
	m.View()
	clickAt(m, findButton(t, m, "photo", 119448, 1))
	if !m.zoom || m.index != 1 {
		t.Fatal("left album")
	}
	restored := newModel(context.Background(), defaultSite, "demo")
	restored.s = &session{account: "appearance"}
	restored.openPositions()
	if !restored.book.ClassicColors || !restored.book.OwnLeft || restored.book.Theme != "light" {
		t.Fatal("appearance not restored")
	}
	restored.themeMenu()
	choose(t, restored, "自己的消息靠右")
	if restored.book.OwnLeft || !restored.book.ClassicColors {
		t.Fatal("alignment changed palette")
	}
	restored.themeMenu()
	choose(t, restored, "柔和配色")
	if restored.book.ClassicColors || restored.book.Theme != "light" {
		t.Fatal("palette changed background")
	}
}

func TestPaletteKeepsHandleMuted(t *testing.T) {
	m := &model{}
	for _, classic := range []bool{true, false} {
		m.book.ClassicColors = classic
		for _, tc := range []struct {
			mine, warm     bool
			normal, bright func(...string) string
		}{
			{true, false, authorSelf, mint}, {false, true, authorGold, classicGold}, {false, false, authorBlue, sky},
		} {
			style := tc.normal
			if classic {
				style = tc.bright
			}
			for _, handle := range []string{" @account", ""} {
				want := style("昵称")
				if handle != "" {
					want += authorID(handle)
				}
				if got := m.authorLabel("昵称", handle, tc.mine, tc.warm, false); got != want {
					t.Fatalf("got %q, want %q", got, want)
				}
			}
		}
	}
}
