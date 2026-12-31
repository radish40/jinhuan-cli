package main

import (
	"context"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"
)

func checkEmoji(t *testing.T, a, b *model) {
	a.mainMenu()
	choose(t, a, "插入表情")
	if len(a.emojis.Groups) < 4 || len(a.emojis.Words) < 50 {
		t.Fatalf("groups %d words %d", len(a.emojis.Groups), len(a.emojis.Words))
	}
	testBuiltInPack(t, a)
	packButton(t, a, "/")
	fieldClick(t, a, "paiju:great")
	packPick(t, a, "paiju:great", tea.MouseButtonRight)
	if a.page.image == nil {
		t.Fatal("no sticker preview", a.page.info)
	}
	choose(t, a, "插入输入框")
	if a.input.Value() != "[paiju:great]" {
		t.Fatal(a.input.Value())
	}
	msg, err := a.s.post(8, a.input.Value()+" @fixture-702 ", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.room().merge([]message{msg})
	a.input.Reset()
	runCmd(t, a, a.images())
	if frame := a.View(); strings.Contains(frame, "[paiju:great]") || !strings.Contains(frame, "@fixture-702") {
		t.Fatal("bad inline rendering")
	}
	runCmd(t, a, clickAt(a, findButton(t, a, "sticker:paiju:great", msg.ID, 0)))
	if a.page == nil || a.page.image == nil {
		t.Fatal("missing inline sticker preview")
	}
	a.page = nil
	a.messageMenu(msg, 0)
	choose(t, a, "@ 已读情况")
	panelContains(t, a, "fixture-702", "未读")
	clickMessage(t, b, "menu", msg.ID)
	choose(t, b, "表情回应")
	packButton(t, b, "/")
	fieldClick(t, b, "笑哭")
	packPick(t, b, "😂", tea.MouseButtonLeft)
	check := func(m *model, n int, mine bool) {
		t.Helper()
		got := m.room().messages[m.room().current()]
		if len(got.Reactions) != 1 || got.Reactions[0].Emoji != "😂" || got.Reactions[0].Count != n || got.Reactions[0].Mine != mine {
			t.Fatal(got.Reactions, m.status)
		}
	}
	check(b, 1, true)
	clickMessage(t, a, "rx:😂", msg.ID)
	check(a, 2, true)
	frame := a.View()
	rx := a.room().messages[a.room().current()].Reactions[0]
	if len(rx.Who) != 2 {
		t.Fatal("expected two inline names", rx)
	}
	for _, u := range []user{a.s.self, b.s.self} {
		if u.label() == "" || !strings.Contains(frame, u.label()) || strings.Contains(frame, "谁回应了") {
			t.Fatal(frame)
		}
	}
	clickMessage(t, a, "rx:😂", msg.ID)
	check(a, 1, false)
	clickMessage(t, b, "menu", msg.ID)
	choose(t, b, "短句回应")
	fieldClick(t, b, "测试短句")
	panelContains(t, b, "测试短句")
	b.View()
	for _, r := range b.targets {
		if r.id == msg.ID && r.action == "boost" && r.Min.X == 5 {
			runCmd(t, b, clickAt(b, r.Min))
			break
		}
	}
	if b.page == nil || b.page.field.Value() != "测试短句" {
		t.Fatal("edit short reply")
	}
	fieldClick(t, b, "")
	if strings.Contains(b.View(), "测试短句") {
		t.Fatal("failed to clear")
	}
}
func TestEmojiTargets(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.emojiMenu(message{})
	packButton(t, m, "tab:精选")
	packPick(t, m, "❤️", tea.MouseButtonRight)
	choose(t, m, "置顶到常用")
	panelContains(t, m, "★")
	packPick(t, m, "❤️", tea.MouseButtonLeft)
	if m.input.Value() != "❤️" || len(m.book.Recent) != 1 {
		t.Fatal(m.input.Value())
	}
	m.typing = false
	m.emojiMenu(message{})
	packButton(t, m, "g")
	choose(t, m, "已置顶")
	packPick(t, m, "❤️", tea.MouseButtonRight)
	choose(t, m, "取消置顶")
	if len(m.page.pack.keys) != 0 {
		t.Fatal(m.book)
	}
	m.page = nil
	m.w = 38
	m.h = 22
	msg := message{ID: 333, Body: "hello"}
	for _, k := range strings.Fields("🔥 😂 🤔 👍 👏 😆 😍 👀") {
		msg.Reactions = append(msg.Reactions, reaction{Emoji: k, Count: 1})
	}
	m.room().messages = []message{msg}
	m.View()
	p := findButton(t, m, "rx:👀", 333, 0)
	if p.Y <= findButton(t, m, "rx:🔥", 333, 0).Y {
		t.Fatal("no wrap")
	}
	m.mouse(tea.MouseMsg{Button: tea.MouseButtonLeft, X: p.X, Y: p.Y})
	m.room().messages[0].Reactions[7].Emoji = "😅"
	m.View()
	m.mouse(tea.MouseMsg{Button: tea.MouseButtonLeft, X: p.X, Y: p.Y, Action: tea.MouseActionRelease})
	if m.room().messages[0].Reactions[7].Mine {
		t.Fatal("stale click")
	}
	clickAt(m, p)
	if m.room().messages[0].Reactions[7].Count != 2 {
		t.Fatal("lost peer")
	}
	m.View()
	clickAt(m, findButton(t, m, "rx:😅", 333, 0))
	if m.room().messages[0].Reactions[7].Count != 1 {
		t.Fatal("cancel removed peer")
	}
}

func TestStickerGridClicks(t *testing.T) {
	for _, c := range []cellSize{{}, {7, 14}} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.cell = c
		capacity := m.gridCapacity()
		for i := range maxStickerPage + 1 {
			m.stickers = append(m.stickers, sticker{ID: 100 + i, URL: "/img/demo"})
		}
		runCmd(t, m, m.stickerList())
		press := func(x, y int) {
			t.Helper()
			m.View()
			for _, a := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				_, cmd := m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: x, Y: m.panelTop() + y, Action: a})
				runCmd(t, m, cmd)
			}
		}
		press(12, 1)
		if m.page.pick != capacity {
			t.Fatal("next page")
		}
		press(3, 2)
		panelContains(t, m, fmt.Sprintf("#%d", 100+capacity), "放入输入框")
		m.panelKey(tea.KeyMsg{Type: tea.KeyEsc})
		press(3, 1)
		if m.page.pick != 0 {
			t.Fatal("previous page")
		}
		for _, dims := range [][2]int{{38, 10}, {78, 18}, {111, 40}} {
			m.Update(tea.WindowSizeMsg{Width: dims[0], Height: dims[1]})
			sz := m.gridSize()
			press(1+(m.gridCols()-1)*sz.X, 2+2*sz.Y)
			panelContains(t, m, fmt.Sprintf("#%d", 99+m.gridCapacity()))
			m.panelKey(tea.KeyMsg{Type: tea.KeyEsc})
		}
		runCmd(t, m, m.gridKey("b"))
		panelContains(t, m, "遮罩")
		if strings.Contains(m.View(), "\x1bP") || m.page.grid.thumbs[0] != nil {
			t.Fatal("masked grid")
		}
		press(3, 2)
		panelContains(t, m, "点击揭开")
		press(3, 4)
		if !m.page.reveal {
			t.Fatal("reveal")
		}
		m.panelKey(tea.KeyMsg{Type: tea.KeyEsc})
		press(21, 1)
		if !m.page.grid.list {
			t.Fatal("list")
		}
		m.Update(tea.MouseMsg{Button: tea.MouseButtonRight, X: 3, Y: m.panelTop() + 2})
		panelContains(t, m, "移除 #100")
		choose(t, m, "取消")
		if len(m.stickers) != maxStickerPage+1 {
			t.Fatal("removed without confirmation")
		}
	}
}
