package main

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestRainbowDraft(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 38, 20
	m.sendUI = func(tea.Msg) {}
	m.typing = true
	if m.animateInput() {
		t.Fatal("empty draft animated")
	}
	const text = "一起看彩虹👩‍💻 e\u0301\n第二行文本有点长需要正常自动换行"
	m.input.SetValue(text)
	m.input.SetCursor(5)
	_, cmd := m.Update(rainbowTick{})
	if cmd == nil || !m.rainbow.pending {
		t.Fatal("timer not started")
	}
	first := strings.Join(m.draftRows(), "\n")
	_, cmd = m.Update(rainbowTick{})
	second := strings.Join(m.draftRows(), "\n")
	if first == second || !strings.Contains(first, "\x1b[38;2;") || !strings.Contains(first, "👩‍💻") || !strings.Contains(first, "e\u0301") {
		t.Fatalf("%q", first)
	}
	if m.input.Value() != text || m.input.Position() != 5 {
		t.Fatal(m.input.Value())
	}
	plain := strings.Join(m.input.render(m.w-7, m.draftHeight(), true), "\n")
	if ansi.Strip(first) != ansi.Strip(plain) || ansi.Strip(second) != ansi.Strip(plain) {
		t.Fatal(first, plain)
	}
	m.themeMenu()
	if _, cmd = m.Update(rainbowTick{}); cmd != nil || m.rainbow.pending {
		t.Fatal("timer behind menu")
	}
	choose(t, m, "输入彩虹动效 · 开")
	if !m.book.NoRainbow || m.animateInput() {
		t.Fatal("switch failed")
	}
	m.book.NoRainbow = false
	for _, mode := range []string{"start", "login", "password", "name"} {
		m.mode = mode
		if m.animateInput() {
			t.Fatal("non-chat animation", mode)
		}
	}
	m.mode = "chat"
	m.input.Reset()
	if _, cmd = m.Update(rainbowTick{}); cmd != nil || m.rainbow.pending {
		t.Fatal("timer after clear")
	}
}

func TestRainbowNamesOptIn(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	testLocalDir(t)
	fresh := func() *model {
		m := newModel(context.Background(), defaultSite, "demo")
		m.s = &session{account: "nickname"}
		m.openPositions()
		return m
	}
	m := fresh()
	if m.book.RainbowNames || m.animateNames() {
		t.Fatal("nicknames animated by default")
	}
	m.book.NoRainbow = true
	m.themeMenu()
	choose(t, m, "昵称彩虹动效 · 关")
	if !m.animateNames() || !m.book.NoRainbow {
		t.Fatal("controls coupled")
	}
	restored := fresh()
	if !restored.book.RainbowNames || !restored.book.NoRainbow {
		t.Fatal("switch not saved")
	}
	restored.themeMenu()
	choose(t, restored, "昵称彩虹动效 · 开")
	if fresh().book.RainbowNames {
		t.Fatal("switch did not turn off")
	}
	m.sendUI = func(tea.Msg) {}
	m.Update(rainbowTick{})
	if !m.rainbow.pending {
		t.Fatal("no nickname timer with empty input")
	}
	m.Update(tea.WindowSizeMsg{Width: 46, Height: 20})
	m.View()
	m.themeMenu()
	if _, cmd := m.Update(rainbowTick{}); cmd != nil || m.rainbow.pending {
		t.Fatal("menu kept timer running")
	}
	m.page = nil
	m.dm = &dmThread{PeerID: 88}
	if m.animateNames() {
		t.Fatal("empty DM animated")
	}
	m.room().messages = []message{{ID: 1, User: user{Name: "彩虹", Username: "rain"}}}
	if !m.animateNames() {
		t.Fatal("DM not animated")
	}
	t.Setenv("NO_COLOR", "1")
	if m.animateNames() {
		t.Fatal("NO_COLOR ignored")
	}
}

func TestRainbowFrameMatchesFullView(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	for _, names := range []bool{false, true} {
		for _, draft := range []bool{false, true} {
			if !names && !draft {
				continue
			}
			m := newModel(context.Background(), defaultSite, "demo")
			m.w, m.h = 100, 40
			m.sendUI = func(tea.Msg) {}
			m.cell = cellSize{10, 20}
			m.blocks = false
			m.book.RainbowNames = names
			m.typing = draft
			m.input.SetValue("彩虹👩‍💻\n第二行草稿")
			m.input.SetCursor(3)
			m.room().messages[3].User.Name = "晴川👩‍💻"
			m.Update(rainbowTick{})
			before := m.View()
			pt := findButton(t, m, "mention", 119449, 0)
			for range 4 {
				m.Update(rainbowTick{})
				if !m.rainbow.repaint {
					t.Fatal("missed frame reuse")
				}
				got := m.View()
				if got == before || got != m.View() || ansi.Strip(got) != ansi.Strip(before) || findButton(t, m, "mention", 119449, 0) != pt {
					t.Fatalf("stale animation names=%v draft=%v", names, draft)
				}
				before = got
			}
			m.Update(tea.WindowSizeMsg{Width: 38, Height: 13})
			if m.rainbow.frame != nil || m.rainbow.repaint {
				t.Fatal("resize did not invalidate frame")
			}
			if rows := strings.Split(m.View(), "\n"); len(rows) != 13 {
				t.Fatal("wrong shape")
			}
		}
	}
}
