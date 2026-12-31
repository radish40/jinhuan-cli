package main

import (
	"context"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestConfirmationHeader(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 52, 15
	m.startExile("🍌 @52D", 41, 0, nil)
	p := m.page
	frame := ansi.Strip(strings.Join(m.panelRows(), "\n"))
	t.Log(frame)
	if len(p.rows) != 2 || strings.Count(frame, "放逐投票") != 1 || !strings.Contains(frame, "分钟") || p.rows[0].label != "取消" || p.rows[1].label != "确认" {
		t.Fatal(frame)
	}
	for range 4 {
		m.panelKey(tea.KeyMsg{Type: tea.KeyDown})
	}
	if p.pick != 1 {
		t.Fatal("selected prompt")
	}
	choose(t, m, "取消")
	if m.page != nil {
		t.Fatal("cancel missed")
	}
	ran := false
	m.w, m.h = 38, 10
	m.confirm(strings.Repeat("网址", 150)+"末尾", func() tea.Cmd { ran = true; return nil })
	for range 6 {
		m.panelKey(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if !strings.Contains(m.View(), "末尾") || ran {
		t.Fatal(m.View())
	}
	m.w, m.h = 100, 32
	if !strings.Contains(m.View(), "末尾") {
		t.Fatal(m.View())
	}
	choose(t, m, "确认")
	if !ran {
		t.Fatal("confirm after resize")
	}
}
func TestReadOnlyMenuContent(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.w, m.h = 56, 22
	p := m.show("测试")
	run := func() tea.Cmd { return nil }
	p.add("余额", nil)
	p.add("取消", run)
	m.detailRows(p, "提示一\n提示二")
	p.add("继续", run)
	m.View()
	if p.pick != 1 {
		t.Fatal(p.pick)
	}
	for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
		m.panelMouse(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: 3, Y: 4})
	}
	if p.pick != 1 {
		t.Fatal("clicked a hint")
	}
	m.panelKey(tea.KeyMsg{Type: tea.KeyDown})
	if p.pick != 4 {
		t.Fatal(p.pick)
	}
	m.panelKey(tea.KeyMsg{Type: tea.KeyUp})
	if p.pick != 1 {
		t.Fatal(p.pick)
	}
	p = m.showText("公告", strings.Repeat("说明\n", 20)+"最后一行")
	for range 30 {
		frame := ansi.Strip(strings.Join(m.panelRows(), "\n"))
		if strings.Contains(frame, "> ") || strings.Contains(frame, "Enter") || p.pick != -1 {
			t.Fatal(frame)
		}
		m.panelMouse(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Y: 3})
	}
	if !strings.Contains(m.View(), "最后一行") {
		t.Fatal(m.View())
	}
	m.panelKey(tea.KeyMsg{Type: tea.KeyHome})
	if p.top != 0 || p.pick != -1 {
		t.Fatal(p)
	}
}
