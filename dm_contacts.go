package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) contactThread(u user) dmThread {
	for _, d := range m.inbox {
		if d.PeerID == u.ID {
			return d
		}
	}
	return dmThread{PeerID: u.ID, Name: u.Name, Username: u.Username}
}

// Prefer the immutable sender ID. Older messages with no ID can only
// resolve through an exact username, never a nickname or partial match.
func (m *model) dmFromSender(sender user) tea.Cmd {
	if sender.Anon != nil || sender.ID < 0 || sender.Username == "" || m.s == nil || sender.Username == m.s.account {
		return m.report(errors.New("无法私信此用户"))
	}
	if sender.ID > 0 {
		if d := m.contactThread(sender); d.ID > 0 {
			return m.openDM(d)
		}
		var result struct{ User user }
		return m.request("GET", fmt.Sprintf("/api/dm/users/%d", sender.ID), nil, &result, func() tea.Cmd {
			if result.User.ID != sender.ID || result.User.Anon != nil {
				return m.report(errors.New("私信联系人不可用"))
			}
			return m.openDM(m.contactThread(result.User))
		})
	}
	var list dmUsers
	return m.request("GET", "/api/dm/users?q="+url.QueryEscape(sender.Username), nil, &list, func() tea.Cmd {
		for _, u := range list.Users {
			if u.ID > 0 && u.Anon == nil && u.Username == sender.Username {
				return m.openDM(m.contactThread(u))
			}
		}
		return m.report(errors.New("未找到该账号，无法发起私信"))
	})
}

type dmPicker struct{ revision int }
type dmSearchTick struct {
	page     *panel
	revision int
	query    string
}
type dmUsers struct{ Users []user }
type dmSearchResult struct {
	dmSearchTick
	dmUsers
	err error
}
type dmPaste struct {
	page     *panel
	revision int
	text     string
	err      error
}

const dmPrompt = "输入昵称或 @账号，实时搜索"

func (m *model) newDMSearch() tea.Cmd {
	m.ask("新私信 · 选择联系人", "", nil)
	p := m.page
	p.search = &dmPicker{}
	p.field.Prompt = ""
	p.field.CharLimit = 31
	p.info = dmPrompt
	return nil
}
func (m *model) contactKey(k tea.KeyMsg) tea.Cmd {
	p := m.page
	switch k.String() {
	case "up", "down", "pgup", "pgdown":
		delta := 1
		if k.String() == "pgup" || k.String() == "pgdown" {
			delta = m.panelHeight(p) - 4
		}
		if k.String() == "up" || k.String() == "pgup" {
			delta = -delta
		}
		p.pick = max(0, min(len(p.rows)-1, p.pick+delta))
		return nil
	case "enter", "tab":
		if p.pick < len(p.rows) {
			return p.rows[p.pick].run()
		}
		return nil
	case "ctrl+v":
		rev := p.search.revision
		return func() tea.Msg { text, err := clipboard.ReadAll(); return dmPaste{p, rev, text, err} }
	}
	before := p.field.Value()
	cmd := p.field.edit(k, m.w-8)
	if before == p.field.Value() {
		return cmd
	}
	p.search.revision++
	p.rows, p.pick, p.top = nil, 0, 0
	q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p.field.Value()), "@"))
	if q == "" {
		p.info = dmPrompt
		return cmd
	}
	p.info = "搜索中…"
	tick := dmSearchTick{p, p.search.revision, q}
	return tea.Batch(cmd, tea.Tick(160*time.Millisecond, func(time.Time) tea.Msg { return tick }))
}
func (m *model) currentSearch(v dmSearchTick) bool {
	return m.page == v.page && m.page != nil && m.page.search != nil && m.page.search.revision == v.revision && m.s != nil
}
func (m *model) findDMContacts(v dmSearchTick) tea.Cmd {
	if !m.currentSearch(v) {
		return nil
	}
	s := m.s
	return func() tea.Msg {
		result := dmSearchResult{dmSearchTick: v}
		result.err = s.call("GET", "/api/dm/users?q="+url.QueryEscape(v.query), nil, &result.dmUsers)
		return result
	}
}
func (m *model) applyDMContacts(v dmSearchResult) {
	if !m.currentSearch(v.dmSearchTick) {
		return
	}
	p := m.page
	m.pressedPanel = nil
	if v.err != nil {
		p.info = "搜索失败 · 请修改关键词重试"
		return
	}
	p.info = "未找到可私信的用户"
	for _, u := range v.Users {
		if u.ID <= 0 || u.Anon != nil || u.Username == "" || u.Username == m.s.account {
			continue
		}
		label := "@" + u.Username
		if u.Name != "" && u.Name != u.Username {
			label = ansi.Truncate(simple(u.Name), max(6, m.w-6-ansi.StringWidth(label)), "…") + "  " + label
		}
		p.add(label, func() tea.Cmd { return m.openDM(m.contactThread(u)) })
	}
}
