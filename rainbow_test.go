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
