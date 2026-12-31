package main

import (
	"context"
	"fmt"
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

func TestMyRainbowOptIn(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	testLocalDir(t)
	fresh := func() *model {
		m := newModel(context.Background(), defaultSite, "demo")
		m.s = &session{account: "nickname"}
		m.openPositions()
		return m
	}
	m := fresh()
	if m.book.MyRainbow || m.animateNames() {
		t.Fatal("nicknames animated by default")
	}
	m.book.NoRainbow = true
	m.themeMenu()
	choose(t, m, "我的彩虹昵称 · 关")
	if !m.animateNames() || !m.book.NoRainbow {
		t.Fatal("controls coupled")
	}
	restored := fresh()
	if !restored.book.MyRainbow || !restored.book.NoRainbow {
		t.Fatal("switch not saved")
	}
	restored.themeMenu()
	choose(t, restored, "我的彩虹昵称 · 开")
	if fresh().book.MyRainbow {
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
	if m.animateNames() {
		t.Fatal("DM should not share a group style")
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
			m.book.MyRainbow = names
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

func TestDefaultSourcePreference(t *testing.T) {
	testLocalDir(t)
	fresh := func(account string) *model {
		m := newModel(context.Background(), defaultSite, "demo")
		m.s = &session{account: account}
		m.openPositions()
		return m
	}
	m := fresh("one")
	if m.s.hideSource.Load() || m.s.publishRainbow.Load() {
		t.Fatal("unexpected initial settings")
	}
	m.themeMenu()
	choose(t, m, "公开来源 (Love from CLI) · 开")
	if !m.s.hideSource.Load() || !fresh("one").s.hideSource.Load() || fresh("two").s.hideSource.Load() {
		t.Fatal("setting should persist per account")
	}
	m = fresh("one")
	m.themeMenu()
	choose(t, m, "公开来源 (Love from CLI) · 关")
	if fresh("one").s.hideSource.Load() {
		t.Fatal("source not re-enabled")
	}
}

func TestLocalRainbowDelivery(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	a, b := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	defaultMsg, err := a.s.post(8, "默认公开来源", 0, nil)
	if err != nil || defaultMsg.ClientSource != "cli" || defaultMsg.CLIStyle != "" {
		t.Fatalf("default source %q, %v", defaultMsg.ClientSource, err)
	}
	for _, m := range []*model{a, b} {
		m.themeMenu()
		choose(t, m, "公开来源 (Love from CLI) · 开")
	}
	a.themeMenu()
	choose(t, a, "我的彩虹昵称 · 关")
	msg, e := a.s.post(8, "我的新装扮", 0, nil)
	if e != nil {
		t.Fatal(e)
	}
	if msg.ClientSource != "" || msg.CLIStyle != "rainbow" {
		t.Fatal("rainbow alone must not publish source")
	}
	if !a.hasRainbow(&msg) || msg.Body != "我的新装扮" {
		t.Fatal("sender style missing")
	}
	h, e := b.s.read(8, 0, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	var peer message
	for _, v := range h.Items {
		if v.ID == msg.ID {
			peer = v
		}
	}
	if peer.Mine || !b.hasRainbow(&peer) || peer.Body != msg.Body {
		t.Fatalf("peer missing %d %s %s", peer.ID, peer.ClientSource, peer.CLIStyle)
	}
	b.room().messages = []message{peer}
	b.sendUI = func(tea.Msg) {}
	b.Update(rainbowTick{})
	first := b.View()
	b.Update(rainbowTick{})
	if next := b.View(); next == first || ansi.Strip(next) != ansi.Strip(first) {
		t.Fatal("peer animation")
	}
	b.book.HidePeerRainbow = true
	if b.hasRainbow(&peer) {
		t.Fatal("ignored peer setting")
	}
	a.themeMenu()
	choose(t, a, "我的彩虹昵称 · 开")
	plain, e := a.s.post(8, "关闭后", 0, nil)
	if e != nil || plain.ClientSource != "" || plain.CLIStyle != "" {
		t.Fatalf("plain %v", e)
	}
	a.themeMenu()
	choose(t, a, "公开来源 (Love from CLI) · 关")
	tagged, e := a.s.post(8, "公开来源", 0, nil)
	if e != nil || tagged.ClientSource != "cli" || tagged.CLIStyle != "" {
		t.Fatalf("source only %v", e)
	}
	a.themeMenu()
	choose(t, a, "我的彩虹昵称 · 关")
	both, e := a.s.post(8, "两者开启", 0, nil)
	if e != nil || both.ClientSource != "cli" || both.CLIStyle != "rainbow" {
		t.Fatalf("both %v", e)
	}
	for _, tc := range []struct {
		g            int
		source, want string
	}{{8, "web", "web"}, {8, "app", "app"}, {8, "other", ""}, {1, "cli", ""}} {
		var out struct{ Message message }
		err := a.s.call("POST", fmt.Sprintf("/api/chat/groups/%d/messages", tc.g), dict{"body": "来源 " + tc.source, "client_source": tc.source, "cli_style": "rainbow"}, &out)
		if err != nil || out.Message.ClientSource != tc.want || out.Message.CLIStyle != "" {
			t.Fatalf("%s source=%s err=%v", tc.source, out.Message.ClientSource, err)
		}
	}
	// Receiving a label does not require sharing one's own source.
	h, e = b.s.read(8, 0, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	found := map[string]int{}
	for _, received := range h.Items {
		if received.ID < msg.ID {
			continue
		}
		lines, _, _ := b.block(received, 100, 20, false)
		head := ansi.Strip(lines[0])
		for _, source := range []string{"CLI", "WEB", "APP"} {
			if strings.Contains(head, "(Love from "+source+")") {
				found[source]++
			}
		}
	}
	if !b.book.HideSource || found["CLI"] != 2 || found["WEB"] != 1 || found["APP"] != 1 {
		t.Fatalf("peer labels: %v", found)
	}

}

func TestOnlyOptedInPeerAnimates(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := newModel(context.Background(), defaultSite, "demo")
	m.sendUI = func(tea.Msg) {}
	m.h = 16
	r := m.room()
	r.messages[0].ClientSource = "cli"
	r.messages[0].CLIStyle = "rainbow"
	m.Update(rainbowTick{})
	m.View()
	m.Update(rainbowTick{})
	if m.rainbow.pending {
		t.Fatal("offscreen timer")
	}
	r.messages = r.messages[:1]
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 22})
	m.View()
	if len(m.rainbow.rows) != 1 || !m.rainbow.pending {
		t.Fatal("no visible rainbow")
	}
	m.book.HidePeerRainbow = true
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 22})
	m.View()
	m.Update(rainbowTick{})
	if m.rainbow.pending {
		t.Fatal("hidden rainbow timer")
	}
}
