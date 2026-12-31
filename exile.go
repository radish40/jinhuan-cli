package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type exileGrant struct {
	ID        string
	Remaining int
	Expires   int64 `json:"expires_at"`
}
type exileVote struct {
	State   string
	Yes, No int
	Mine    *int  `json:"my_vote"`
	Expires int64 `json:"expires_at"`
}

func (v exileVote) open() bool { return v.State == "open" && v.Expires > time.Now().Unix() }
func (v exileVote) status() string {
	state := "已结束"
	if v.State == "approved" {
		state = "已通过 · 禁言 10 分钟"
	} else if v.open() {
		state = time.Unix(v.Expires, 0).Format("15:04") + " 截止"
	}
	if v.Mine != nil {
		state += " · 已投" + voteLabel(*v.Mine == 1)
	}
	return state
}
func voteLabel(yes bool) string {
	if yes {
		return "同意"
	}
	return "不同意"
}

func (m *model) exileGroup() *group {
	if m.s != nil && !m.bot && m.dm == nil {
		for i := range m.groups {
			g := &m.groups[i]
			if g.ID == m.g && g.Abyss == nil {
				return g
			}
		}
	}
	return nil
}
func (m *model) activeGrant() *exileGrant {
	if g := m.exileGroup(); g != nil && g.Grant != nil && g.Grant.Remaining > 0 && g.Grant.Expires > time.Now().Unix() {
		return g.Grant
	}
	return nil
}
func (m *model) exileActions(p *panel, msg message) {
	if m.exileGroup() == nil || msg.ID <= 0 || msg.Deleted || msg.BotSpace {
		return
	}
	if msg.System == "chat_exile" && msg.Exile != nil {
		v := msg.Exile
		if v.open() && v.Mine == nil {
			for _, yes := range []bool{true, false} {
				p.add("放逐投票 · "+voteLabel(yes), func() tea.Cmd { return m.voteExile(msg.ID, yes) })
			}
		}
		return
	}
	if msg.Mine || msg.System != "" {
		return
	}
	name := msg.User.label()
	if name != msg.User.Username && msg.User.Username != "" {
		name += " @" + msg.User.Username
	}
	if m.s.manage || m.s.self.Owner {
		p.add("发起放逐投票", func() tea.Cmd { return m.startExile(name, msg.ID, 0, nil) })
	}
	if grant := m.activeGrant(); grant != nil {
		p.add(fmt.Sprintf("狱印 · 直接放逐 10 分钟（剩 %d）", grant.Remaining), func() tea.Cmd { return m.startExile(name, msg.ID, 0, grant) })
	}
}
func (m *model) exileMembers() tea.Cmd {
	grant := m.activeGrant()
	if grant == nil {
		return m.finish("本群狱印已用完或已过期")
	}
	var data struct {
		Members []struct {
			user
			ID   int
			Anon *struct{ Self bool }
		}
	}
	return m.request("GET", m.groupPath("members"), nil, &data, func() tea.Cmd {
		p := m.show(fmt.Sprintf("狱印放逐 · 剩 %d 次", grant.Remaining))
		for _, u := range data.Members {
			if u.ID == 0 || u.Username != "" && u.Username == m.s.account || u.Anon != nil && u.Anon.Self {
				continue
			}
			name := u.label()
			if name != u.Username && u.Username != "" {
				name += " @" + u.Username
			}
			p.add(name, func() tea.Cmd { return m.startExile(name, 0, u.ID, grant) })
		}
		return nil
	})
}
func (m *model) startExile(name string, mid, member int, grant *exileGrant) tea.Cmd {
	gid := m.g
	title := fmt.Sprintf("对 %s 发起放逐投票？\n4 票同意后本群禁言 10 分钟", name)
	payload := dict{"message_id": mid}
	if grant != nil {
		title = fmt.Sprintf("消耗 1 道狱印放逐 %s？\n本群禁言追加 10 分钟", name)
		if member != 0 {
			payload = dict{"member_id": member}
		}
		var id [16]byte
		rand.Read(id[:])
		payload["direct"], payload["grant"], payload["command_id"] = true, grant.ID, hex.EncodeToString(id[:])
	}
	return m.confirm(title, func() tea.Cmd {
		if m.g != gid || m.exileGroup() == nil {
			return m.finish("群聊已切换，请重新选择")
		}
		if grant != nil {
			if current := m.activeGrant(); current == nil || current.ID != grant.ID {
				return m.finish("狱印已变更，请重新选择")
			}
		} else if !m.s.manage && !m.s.self.Owner {
			return m.finish("需要管理员权限")
		}
		return m.request("POST", m.groupPath("exile"), payload, nil, func() tea.Cmd {
			m.finish("已发起放逐投票")
			if grant != nil {
				if current := m.activeGrant(); current != nil && current.ID == grant.ID {
					current.Remaining--
				}
				m.lastGroups = time.Time{}
				m.status = "已放逐，本群禁言追加 10 分钟"
			}
			m.lastRead = time.Time{}
			return m.refresh(0)
		})
	})
}
func (m *model) voteExile(id int, yes bool) tea.Cmd {
	if m.exileGroup() == nil || m.pending {
		return nil
	}
	for _, msg := range m.room().messages {
		if msg.ID != id || msg.Deleted || msg.System != "chat_exile" || msg.Exile == nil {
			continue
		}
		if !msg.Exile.open() || msg.Exile.Mine != nil {
			return m.finish(msg.Exile.status())
		}
		var result exileVote
		return m.request("POST", m.groupPath(fmt.Sprintf("exile/%d/vote", id)), dict{"agree": yes}, &result, func() tea.Cmd {
			for i := range m.room().messages {
				item := &m.room().messages[i]
				if item.ID == id && !item.Deleted {
					item.Exile = &result
					break
				}
			}
			return m.finish("已投" + voteLabel(yes))
		})
	}
	return m.finish("放逐投票已失效")
}
