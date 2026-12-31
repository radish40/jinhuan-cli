package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Keep the toolbar pinned. Each thread has one selection and two hit rows.
type inboxMenu struct {
	threads []dmThread
	first   int
	unread  int
}

func (m *model) fillInbox(p *panel, threads []dmThread) {
	selected := 0
	if old := p.inbox; old != nil && p.pick >= old.first {
		selected = old.threads[p.pick-old.first].ID
	}
	p.rows = nil
	p.add("新私信 · 搜索昵称或账号", m.newDMSearch)
	if m.dm != nil {
		p.add("返回群聊", func() tea.Cmd { return m.switchRoom(m.g, false) })
	}
	p.inbox = &inboxMenu{threads: threads, first: len(p.rows)}
	if selected != 0 {
		p.pick = 0
	}
	unread := 0
	for _, d := range threads {
		if d.Muted == 0 {
			unread += d.Unread
		}
		if d.ID == selected && selected != 0 {
			p.pick = len(p.rows)
		}
		p.add(d.peer().label(), func() tea.Cmd { return m.openDM(d) })
	}
	p.inbox.unread = unread
	p.title = fmt.Sprintf("私信 · %d 个会话 · %d 条未读", len(threads), unread)
	if m.pressedPanel == p {
		m.pressedPanel = nil
	}
}

func (s *inboxMenu) capacity(h int) int { return max(1, (h-4-s.first)/2) }
func (s *inboxMenu) row(p *panel, i int) int {
	if i < s.first {
		return 2 + i
	}
	return 3 + s.first + 2*(i-s.first-p.top)
}
func (s *inboxMenu) index(p *panel, y int) int {
	if y < 2+s.first {
		return y - 2
	}
	if y == 2+s.first {
		return -1
	}
	return s.first + p.top + (y-3-s.first)/2
}
func (d dmThread) snippet() string {
	body := stickerTags.ReplaceAllString(oneLine(d.Last), "[表情]")
	if body == "" {
		if d.Sender == 0 {
			return "暂无消息"
		}
		body = "[附件]"
	}
	if d.Sender != 0 && d.Sender != d.PeerID {
		body = "我：" + body
	}
	return body
}

func (m *model) inboxRows(p *panel) []string {
	s := p.inbox
	h, w := m.panelHeight(p), m.w-1
	n := s.capacity(h)
	p.top = max(0, min(p.top, len(s.threads)-n))
	if p.pick >= s.first {
		index := p.pick - s.first
		p.top = max(0, min(index, max(p.top, index-n+1)))
	}
	title := p.title
	if ansi.StringWidth(title) > w-16 {
		title = fmt.Sprintf("私信 %d · 未读 %d", len(s.threads), s.unread)
	}
	lines := []string{m.panelTitle(p, mint(" "+title)), line(strings.Repeat("─", w))}
	for i := 0; i < s.first; i++ {
		label := p.rows[i].label
		if p.pick == i {
			lines = append(lines, active(fit("> "+label, w)))
		} else {
			lines = append(lines, sky("  "+label))
		}
	}
	lines = append(lines, line(strings.Repeat("─", w)))
	now := time.Now()
	for i := p.top; i < min(len(s.threads), p.top+n); i++ {
		d := s.threads[i]
		name := oneLine(d.peer().label())
		stamp := ""
		if d.LastAt > 0 {
			stamp = messageTime(time.Unix(d.LastAt, 0), now)
		}
		if d.Muted != 0 {
			stamp = "静音  " + stamp
		}
		state := "已读"
		if d.Unread > 0 {
			state = fmt.Sprintf("未读 %d 条", d.Unread)
		} else if d.Sender == 0 && d.Last == "" {
			state = ""
		}
		name = ansi.Truncate(name, max(1, w-5-ansi.StringWidth(stamp)), "…")
		text := ansi.Truncate(d.snippet(), max(1, w-5-ansi.StringWidth(state)), "…")
		if p.pick == s.first+i {
			lines = append(lines, active(between("> "+name, stamp+" ", w)), active(between("  "+text, state+" ", w)))
		} else {
			label, badge := light(name), muted(state)
			if d.Unread > 0 && d.Muted == 0 {
				label, badge = sky(name), mint(state)
			}
			lines = append(lines, between("  "+label, muted(stamp+" "), w), between("  "+muted(text), badge+" ", w))
		}
	}
	if len(s.threads) == 0 {
		lines = append(lines, muted("  暂无私信"))
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	hint := ""
	if len(s.threads) > n {
		hint = fmt.Sprintf(" %d–%d / %d  ↑↓ 滚动", p.top+1, p.top+n, len(s.threads))
	}
	if p.info != "" {
		hint = " " + oneLine(p.info)
	}
	return append(lines, muted(hint))
}
