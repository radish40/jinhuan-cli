package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"sort"
	"time"
)

type privacy struct {
	escAt      time.Time
	hidden     bool
	masked     bool
	shown      map[target]bool
	draftShown *attachment
}
type escapeTimeout time.Time
type resumed string

const escapeInterval = 360 * time.Millisecond

func (m *model) handleKey(k tea.KeyMsg) tea.Cmd {
	if m.selection != nil && !m.hidden {
		if !k.Paste && (k.Type == tea.KeyCtrlC || k.String() == "c" && !m.typing) && m.selection.text != "" {
			return m.copySelection()
		}
		m.selection = nil
		if k.Type == tea.KeyEsc {
			return nil
		}
	}
	if k.Type == tea.KeyCtrlC && m.siteView != nil && !m.hidden {
		return m.siteKey(k)
	}
	if k.Type == tea.KeyCtrlC {
		return tea.Quit
	}
	if m.hidden {
		return nil
	}
	if m.mode != "chat" && m.mode != "demo" {
		return m.key(k)
	}
	if !m.escAt.IsZero() {
		at := m.escAt
		m.escAt = time.Time{}
		// Some terminals deliver the Meta prefix as a separate event.
		// Only join a short gap so Esc followed by a normal V still works.
		if m.typing && m.page == nil && !m.menu && !m.zoom && !k.Paste && (k.String() == "v" || k.String() == "V") && time.Since(at) < 80*time.Millisecond {
			k.Alt = true
			return m.key(k)
		}
		if k.Type == tea.KeyEsc && time.Since(at) <= escapeInterval {
			m.stopPlayback()
			m.stopBridge()
			m.hidden = true
			m.down = target{}
			m.dragging = false
			ctx := m.ctx
			return tea.Batch(tea.ClearScreen, func() tea.Msg { return resumed(hideTerminal(ctx)) })
		}
		cmd := m.key(tea.KeyMsg{Type: tea.KeyEsc})
		return tea.Batch(cmd, m.handleKey(k))
	}
	if k.Type == tea.KeyEsc {
		at := time.Now()
		m.escAt = at
		return tea.Tick(escapeInterval, func(time.Time) tea.Msg { return escapeTimeout(at) })
	}
	return m.key(k)
}
func (m *model) toggleMask() tea.Cmd {
	if !m.zoom {
		m.stopPlayback()
	}
	m.masked = !m.masked
	m.shown = map[target]bool{}
	m.draftShown = nil
	var refresh tea.Cmd
	if m.zoom {
		refresh = m.closePhoto()
	}
	for p := m.page; p != nil; p = p.back {
		p.reveal = false
		if g := p.pack; g != nil {
			clear(g.revealed)
			for i := range g.rows {
				g.rows[i].sheet = picture{}
			}
		}
	}
	if m.masked {
		m.closeDrop()
		m.status = "图片遮罩已开 · 点击单张揭开"
	} else {
		m.status = "图片遮罩已关"
	}
	m.book.Mask = m.masked
	m.remember()
	return tea.Batch(tea.ClearScreen, refresh, m.images())
}
func (m *model) covered(id, index int) bool {
	if m.shown[target{id, index, "photo"}] {
		return false
	}
	if m.masked {
		return true
	}
	r := m.room()
	i := sort.Search(len(r.messages), func(i int) bool { return r.messages[i].ID >= id })
	if i < len(r.messages) && r.messages[i].ID == id {
		pics := r.messages[i].pics()
		return index < len(pics) && pics[index].B != 0
	}
	return false
}
func (m *model) reveal(id, index int) tea.Cmd {
	if m.shown == nil {
		m.shown = map[target]bool{}
	}
	m.shown[target{id, index, "photo"}] = true
	m.status = fmt.Sprintf("已揭开 #%d 第 %d 张", id, index+1)
	return m.images()
}
