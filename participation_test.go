package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func localParticipant(t *testing.T, name string) *model {
	t.Helper()
	site := os.Getenv("JH_TEST_PEER_SITE")
	if !strings.HasPrefix(site, "http://127.0.0.1:") || site != os.Getenv("JH_TEST_NATIVE_SITE") {
		t.Skip("requires disposable two-user fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	c := passwordLogin(ctx, site, name, "demo-local-pass")
	if c.err != nil {
		t.Fatal(c.err)
	}
	t.Cleanup(c.s.close)
	m := newModel(ctx, site, "chat")
	m.g = 8
	m.groups = c.groups
	m.s = c.s
	m.w = 78
	m.h = 18
	return m
}
func fieldClick(t *testing.T, m *model, value string) {
	t.Helper()
	if m.page == nil || m.page.field == nil {
		t.Fatal("no field")
	}
	m.page.field.Reset()
	if value != "" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(value), Paste: true})
	}
	if !strings.Contains(m.View(), "[确认]") {
		t.Fatal("missing submit")
	}
	for _, a := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
		_, cmd := m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: a, X: 3, Y: m.panelTop() + m.panelHeight(m.page) - 1})
		runCmd(t, m, cmd)
	}
}
func panelContains(t *testing.T, m *model, want ...string) {
	t.Helper()
	for _, text := range want {
		v := m.View()
		p := m.page
		if p != nil && p.grid == nil && p.pack == nil && p.field == nil {
			// A short terminal shows only part of the menu. Look through its
			// visible rows using the same wheel events as the terminal.
			pick, top := p.pick, p.top
			for !strings.Contains(v, text) && p.top+m.listHeight(p) < len(p.rows) {
				before, oldTop := p.pick, p.top
				m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Y: m.panelTop() + 2})
				if p.pick == before && oldTop == p.top {
					break
				}
				v = m.View()
			}
			p.pick, p.top = pick, top
		}
		if !strings.Contains(v, text) {
			t.Fatalf("missing %q in %s", text, v)
		}
	}
}
func clickMessage(t *testing.T, m *model, kind string, id int) {
	t.Helper()
	h, e := m.s.read(8, 0, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	m.page = nil
	m.room().merge(h.Items)
	m.room().selected = id
	if kind == "menu" {
		rightMessage(t, m, id)
		return
	}
	m.View()
	runCmd(t, m, clickAt(m, findButton(t, m, kind, id, 0)))
}
func TestGroupParticipation(t *testing.T) {

	owner, peer := localParticipant(t, "testpeer"), localParticipant(t, "testuser")
	fresh := func(existing *model) *model {
		m := newModel(existing.ctx, existing.site, "chat")
		m.s, m.g, m.groups = existing.s, existing.g, existing.groups
		return m
	}
	for _, scenario := range []struct {
		name  string
		check func(*testing.T, *model, *model)
	}{{"ClipboardClicks", checkClipboard}, {"EmojiClicks", checkEmoji}, {"BotClicks", checkBot}, {"GuessClicks", checkGuess}, {"VideoClicks", checkMovie}, {"RedactionClicks", checkRedaction}} {
		t.Run(scenario.name, func(t *testing.T) { scenario.check(t, fresh(owner), fresh(peer)) })
	}
	owner.activities()
	choose(t, owner, "发起投票")
	fieldClick(t, owner, "几点集合|上午|下午")
	choose(t, owner, "投票方式")
	choose(t, owner, "截止时间")
	fieldClick(t, owner, "30")
	panelContains(t, owner, "实名投票", "30 分钟")
	choose(t, owner, "确认发布")
	panelContains(t, owner, "实名投票", "进行中")
	var list activitiesResponse
	if e := peer.s.call("GET", peer.groupPath("activities?kind=polls"), nil, &list); e != nil || len(list.Items) == 0 {
		t.Fatal(e)
	}
	poll := list.Items[0].ID
	clickMessage(t, peer, "polls", poll)
	choose(t, peer, "上午")
	choose(t, peer, "确认")
	panelContains(t, peer, "上午  1 票 ✓", "@fixture-702", "共 1 票")
	choose(t, peer, "下午")
	choose(t, peer, "确认")
	panelContains(t, peer, "下午  1 票 ✓", "上午  0 票")
	if strings.Contains(peer.View(), "可改票") {
		t.Fatal("second revision offered")
	}
	choose(t, owner, "结束活动")
	choose(t, owner, "确认")
	choose(t, peer, "刷新结果")
	panelContains(t, peer, "已提前结束", "下午  1 票")
	t.Log("named poll, vote, revise once, end and refresh")
	owner.activities()
	choose(t, owner, "发起接龙")
	fieldClick(t, owner, "周末活动")
	choose(t, owner, "人数上限")
	fieldClick(t, owner, "1")
	choose(t, owner, "截止时间")
	fieldClick(t, owner, "0")
	choose(t, owner, "确认发布")
	if e := peer.s.call("GET", peer.groupPath("activities?kind=rollcalls"), nil, &list); e != nil || len(list.Items) == 0 {
		t.Fatal(e)
	}
	clickMessage(t, peer, "rollcalls", list.Items[0].ID)
	choose(t, peer, "填写备注")
	fieldClick(t, peer, "自带相机")
	choose(t, peer, "确认")
	panelContains(t, peer, "自带相机", "你是第 1 位", "无截止时间")
	choose(t, owner, "刷新结果")
	panelContains(t, owner, "人数已满", "自带相机")
	choose(t, peer, "退出接龙")
	choose(t, peer, "确认")
	panelContains(t, peer, "0 / 1 人")
	choose(t, owner, "结束活动")
	choose(t, owner, "确认")
	panelContains(t, owner, "已结束")
	t.Log("rollcall capacity, note, full, leave, close")
}
func walletBalance(t *testing.T, m *model) int {
	t.Helper()
	var state struct{ Balance int }
	if e := m.s.call("GET", "/api/instant-cards", nil, &state); e != nil {
		t.Fatal(e)
	}
	return state.Balance
}
func TestPacketClicks(t *testing.T) {
	owner, peer := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	a, b := walletBalance(t, owner), walletBalance(t, peer)
	owner.mainMenu()
	choose(t, owner, "发红包")
	choose(t, owner, "等额")
	fieldClick(t, owner, "12|1|15|周末快乐")
	if walletBalance(t, owner) != a {
		t.Fatal("deducted before confirmation")
	}
	choose(t, owner, "确认发送")
	panelContains(t, owner, "自己发出的红包", "周末快乐")
	if walletBalance(t, owner) != a-12 {
		t.Fatal("sender balance")
	}
	id := owner.room().messages[0].ID
	clickMessage(t, peer, "packet", id)
	choose(t, peer, "领取 D币")
	choose(t, peer, "确认")
	panelContains(t, peer, "已领取 12 D币")
	choose(t, peer, "刷新状态")
	if walletBalance(t, peer) != b+12 {
		t.Fatal("reader balance")
	}
	choose(t, owner, "刷新状态")
	panelContains(t, owner, "已领完", "fixture-703")
	owner.packets()
	choose(t, owner, "我发的")
	choose(t, owner, fmt.Sprintf("#%d", id))
	panelContains(t, owner, "已领完")
	for _, label := range []string{"待拆", "待确认", "猜谜", "我发的", "历史"} {
		owner.packets()
		choose(t, owner, label)
		panelContains(t, owner, label)
	}
	owner.packets()
	choose(t, owner, "发包榜")
	choose(t, owner, "今日 · 发包次数")
	panelContains(t, owner, "我 · ")
	t.Log("confirmed delivery and balance changes in both test wallets")
	owner.createPacket()
	choose(t, owner, "文字红包 · 直接拆")
	fieldClick(t, owner, "周末一起去看海|周末计划")
	choose(t, owner, "确认发送")
	msgs := owner.room().messages
	clickMessage(t, peer, "packet", msgs[len(msgs)-1].ID)
	choose(t, peer, "拆开红包")
	panelContains(t, peer, "已拆开", "周末一起去看海")
	t.Run("RewardClicks", func(t *testing.T) { checkReward(t, owner, peer) })
}

func TestCardClicks(t *testing.T) {
	m := localParticipant(t, "testpeer")
	m.mainMenu()
	choose(t, m, "抽卡")
	choose(t, m, "常驻星匣")
	if len(m.page.rows) == 0 || m.page.rows[0].run == nil {
		t.Fatal(m.View())
	}
	pool := m.page.rows[0].label
	choose(t, m, pool)
	balance := walletBalance(t, m)
	choose(t, m, "抽 1 张")
	choose(t, m, "取消")
	if walletBalance(t, m) != balance {
		t.Fatal("charged on cancel")
	}
	choose(t, m, "抽 1 张")
	m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: 3, Y: m.panelTop() + 3, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: 3, Y: m.panelTop() + 4, Action: tea.MouseActionRelease})
	if walletBalance(t, m) != balance {
		t.Fatal("charged on drag")
	}
	confirm := m.page
	choose(t, m, "确认")
	panelContains(t, m, "结算完成", "已支付 100 D币")
	after := walletBalance(t, m)
	if after >= balance || after < balance-100 {
		t.Fatal(balance, after)
	}
	m.page = confirm
	choose(t, m, "确认")
	if walletBalance(t, m) != after {
		t.Fatal("duplicate charge")
	}
	choose(t, m, "我的记录")
	if len(m.page.rows) != 1 {
		t.Fatal("duplicate receipt", m.View())
	}
	choose(t, m, m.page.rows[0].label)
	panelContains(t, m, "100 D币")
	m.page = nil
	runCmd(t, m, m.cards())
	choose(t, m, "常驻星匣")
	choose(t, m, strings.Split(pool, " · ")[0])
	choose(t, m, "升级金手指")
	choose(t, m, "确认")
	panelContains(t, m, "金手指 Lv1")
	if walletBalance(t, m) != after-1000 {
		t.Fatal("upgrade cost")
	}
	t.Log("cancel, drag away, single draw, replay, receipt and level upgrade")
}

func TestLimitedPool(t *testing.T) {
	m := localParticipant(t, "testuser")
	runCmd(t, m, m.cards())
	choose(t, m, "我的体验卡")
	panelContains(t, m, "我的体验卡")
	m.key(letter("q"))
	choose(t, m, "限定气泡")
	before := walletBalance(t, m)
	choose(t, m, "抽 60 次")
	choose(t, m, "确认")
	panelContains(t, m, "已支付 6000 D币")
	if len(m.page.rows) != 63 {
		t.Fatal("missing receipts")
	}
	if walletBalance(t, m) >= before {
		t.Fatal("no charge")
	}
	choose(t, m, "角色卡收藏")
	panelContains(t, m, "角色卡收藏", "52B")
	if len(m.page.rows) < 2 {
		t.Fatal("no collection")
	}
	choose(t, m, m.page.rows[1].label)
	if len(m.page.rows) == 0 {
		t.Fatal("no description")
	}
	t.Log("limited pool batch, all 60 receipts and card collection")
}
