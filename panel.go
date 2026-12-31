package main

import (
	"fmt"
	"image"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type option struct {
	label string
	run   func() tea.Cmd
}
type panel struct {
	search     *dmPicker
	shortcuts  map[string]func() tea.Cmd
	previewKey string
	pack       *packGrid
	grid       *stickerGrid
	alternate  func(int) tea.Cmd
	editor     *editor
	title      string
	rows       []option
	pick, top  int
	field      *messageInput
	submit     func(string) tea.Cmd
	back       *panel
	info       string
	image      *picture
	reveal     bool
}
type menus struct {
	sheetAction              string
	packCache                packPictures
	emojis                   *emojiCatalog
	page                     *panel
	pressedPanel             *panel
	pressX, pressY, pressTop int
	pending                  bool
	favoriteIDs              map[int]bool
	favorites                []message
	stickers                 []sticker
}
type complete struct {
	apply func() tea.Cmd
	err   error
}
type dict = map[string]any

func (p *panel) add(label string, fn func() tea.Cmd) { p.rows = append(p.rows, option{label, fn}) }
func (m *model) show(title string) *panel {
	p := &panel{title: title, back: m.page}
	m.page = p
	return p
}
func (m *model) finish(info string) tea.Cmd { m.page = nil; m.status = info; return nil }
func (m *model) ask(title, initial string, submit func(string) tea.Cmd) tea.Cmd {
	return m.askField(title, initial, false, submit)
}
func (m *model) askField(title, initial string, multiline bool, submit func(string) tea.Cmd) tea.Cmd {
	p := m.show(title)
	f := messageInput{Model: textinput.New(), multiline: multiline}
	if multiline {
		f.Prompt = ""
	}
	f.Focus()
	f.SetCursorMode(textinput.CursorStatic)
	f.SetValue(initial)
	f.CursorEnd()
	p.field = &f
	p.submit = submit
	return nil
}
func (m *model) confirm(title string, fn func() tea.Cmd) tea.Cmd {
	p := m.show(title)
	p.add("取消", func() tea.Cmd { m.page = p.back; return nil })
	p.add("确认", fn)
	if ansi.StringWidth(simple(title)) > m.w-10 {
		m.detailRows(p, title)
	}
	return nil
}

// Menu callbacks run synchronously on the event loop. Only network and file
// work runs in a command, with state changes returned to Update.
func (m *model) work(job func() error, apply func() tea.Cmd) tea.Cmd {
	m.pending = true
	return func() tea.Msg { return complete{apply, job()} }
}
func (m *model) request(method, path string, body, out any, apply func() tea.Cmd) tea.Cmd {
	s := m.s
	if s == nil {
		m.status = "此操作需要登录"
		if m.page != nil {
			m.page.info = m.status
		}
		return nil
	}
	return m.work(func() error { return s.call(method, path, body, out) }, apply)
}
func (m *model) groupPath(path string) string {
	return fmt.Sprintf("/api/chat/groups/%d/%s", m.g, path)
}
func msgPath(id int) string { return fmt.Sprintf("/api/chat/messages/%d", id) }
func (m *model) action(verb, path string, data any, ok string) tea.Cmd {
	return m.request(verb, path, data, nil, func() tea.Cmd { return m.finish(ok) })
}
func (m *model) report(err error) tea.Cmd {
	m.status = err.Error()
	if m.page != nil {
		m.page.info = m.status
	}
	return nil
}
func (m *model) panelRows() []string {
	p := m.page
	if p.pack != nil {
		return m.packView(p)
	}
	if p.grid != nil && !p.grid.list {
		return m.gridView(p)
	}
	if p.editor != nil {
		p.editor.bounds = image.Rectangle{}
	}
	w, h := m.w, m.panelHeight(p)
	lines := []string{m.panelTitle(p, mint(" "+simple(p.title))), line(strings.Repeat("─", w-1))}
	hint := " ↑↓ 选择   Enter 打开   Esc 返回"
	if p.field != nil && p.search == nil {
		p.field.Width = w - 7
		p.field.SetCursor(p.field.Position())
		if p.field.multiline {
			lines = append(lines, p.field.render(w-7, h-4, true)...)
		} else {
			lines = append(lines, "", " "+p.field.View())
		}
		hint = " [确认]   Enter 确认   Esc 返回"
	} else {
		n := h - 4
		p.top = max(0, min(p.pick, max(p.top, p.pick-n+1)))
		if len(p.rows) == 0 {
			if p.search != nil {
				lines = append(lines, muted(" "+simple(p.info)))
			} else {
				lines = append(lines, muted(" 暂无内容"))
			}
		}
		for i := p.top; i < len(p.rows) && i < p.top+n; i++ {
			row := fit("  "+simple(p.rows[i].label), w-1)
			if i == p.pick {
				row = active("> " + row[2:])
			}
			lines = append(lines, row)
		}
		if len(p.rows) > n {
			hint = fmt.Sprintf(" %d/%d  ↑↓ 选择   Esc 返回", p.pick+1, len(p.rows))
		}
		if p.image != nil && len(lines) < h-2 {
			if m.masked && !p.reveal {
				lines = append(lines, " [图片已遮罩 · 点击揭开]")
			} else {
				var rows []string
				if m.cell.w > 0 && !m.blocks {
					rows = m.reserve(p.image, w-5, h-len(lines)-2)
				} else {
					rows = p.image.lines(w-5, h-len(lines)-2)
				}
				if p.editor != nil && len(rows) > 0 {
					p.editor.bounds = image.Rect(2, len(lines), 2+m.lineWidth(rows[0]), len(lines)+len(rows))
				}
				for _, row := range rows {
					lines = append(lines, "  "+row)
				}
			}
		}
	}
	for len(lines) < h-2 {
		lines = append(lines, "")
	}

	if p.search != nil {
		p.field.Width = w - 8
		p.field.SetCursor(p.field.Position())
		return append(lines, " "+mint("搜索 ")+p.field.View(), muted(" ↑↓ 选择  Enter 打开  Esc 返回"))
	}
	info := p.info
	if m.pending {
		info = "处理中…"
	}
	return append(lines, gold(" "+simple(info)), muted(hint))
}
func (m *model) panelKey(k tea.KeyMsg) tea.Cmd {
	p := m.page
	key := k.String()
	if key == "esc" {
		return m.backPanel()
	}
	if p.search != nil {
		return m.contactKey(k)
	}
	if run := p.shortcuts[key]; run != nil {
		return run()
	}
	if p != m.checkPanel {
		p.info = ""
	}
	if p.pack != nil {
		return m.packKey(key)
	}
	if p.grid != nil {
		return m.gridKey(key)
	}
	if p.field != nil {
		if key == "enter" {
			return p.submit(p.field.Value())
		}
		if key == "ctrl+v" {
			var raw string
			return m.work(func() error { var err error; raw, err = clipboard.ReadAll(); return err }, func() tea.Cmd {
				return p.field.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(raw), Paste: true}, m.w-7)
			})
		}
		return p.field.edit(k, m.w-7)
	}
	switch key {
	case "p":
		if p.alternate != nil && p.pick < len(p.rows) {
			return p.alternate(p.pick)
		}
	case "b", "B":
		p.reveal = false
		return m.toggleMask()
	case "q", "left":
		return m.backPanel()
	case "up", "k":
		p.pick--
	case "down", "j":
		p.pick++
	case "pgup":
		p.pick -= m.panelHeight(p) - 4
	case "pgdown":
		p.pick += m.panelHeight(p) - 4
	case "home":
		p.pick = 0
	case "end":
		p.pick = len(p.rows) - 1
	case "enter", "right":
		if p.pick >= 0 && p.pick < len(p.rows) && p.rows[p.pick].run != nil {
			return p.rows[p.pick].run()
		}
	}
	p.pick = max(0, min(p.pick, len(p.rows)-1))
	return nil
}
func (m *model) panelMouse(v tea.MouseMsg) tea.Cmd {
	p := m.page
	prev := m.pressedPanel
	m.pressedPanel = nil
	if m.w < 38 || m.h < 10 || v.X < 0 || v.X >= m.w-1 || v.Y < 0 || v.Y >= m.h {
		return nil
	}
	if p.editor != nil && p.editor.mouse(p, v) {
		return nil
	}
	if v.Action == tea.MouseActionRelease {
		if prev != p || m.pressX != v.X || m.pressY != v.Y || m.pressTop != p.top {
			return nil
		}
		v.Button = tea.MouseButtonLeft
	} else if v.Action != tea.MouseActionPress {
		return nil
	} else if v.Button == tea.MouseButtonLeft {
		m.pressedPanel = p
		m.pressX, m.pressY, m.pressTop = v.X, v.Y, p.top
		return nil
	}
	if p.pack != nil {
		return m.packMouse(v)
	}
	if p.grid != nil {
		return m.gridMouse(v)
	}
	switch v.Button {
	case tea.MouseButtonRight:
		i := v.Y - 2 + p.top
		if p.alternate != nil && v.Y >= 2 && v.Y < m.panelHeight(p)-2 && i < len(p.rows) && v.X < 2+ansi.StringWidth(simple(p.rows[i].label)) {
			p.pick = i
			return p.alternate(i)
		}
	case tea.MouseButtonWheelDown:
		if p.field == nil || p.search != nil {
			return m.panelKey(tea.KeyMsg{Type: tea.KeyDown})
		}
	case tea.MouseButtonWheelUp:
		if p.field == nil || p.search != nil {
			return m.panelKey(tea.KeyMsg{Type: tea.KeyUp})
		}
	case tea.MouseButtonLeft:
		if p.search == nil && p.field != nil && v.Y == m.panelHeight(p)-1 && v.X >= 1 && v.X < 7 {
			return m.panelKey(tea.KeyMsg{Type: tea.KeyEnter})
		}
		if v.Y == 0 && v.X >= m.w-8 && v.X < m.w-2 {
			return m.backPanel()
		}
		i := v.Y - 2 + p.top
		if (p.field == nil || p.search != nil) && v.Y >= 2 && i >= 0 && i < len(p.rows) && v.Y < m.panelHeight(p)-2 && (p.search != nil || v.X < 2+ansi.StringWidth(simple(p.rows[i].label))) {
			p.pick = i
			return m.panelKey(tea.KeyMsg{Type: tea.KeyEnter})
		}
		if p.image != nil && v.Y >= 2+len(p.rows) && v.Y < m.panelHeight(p)-2 {
			p.reveal = !p.reveal
		}
	}
	return nil
}
func (m *model) showText(title, body string) *panel {
	p := m.show(title)
	m.detailRows(p, body)
	return p
}
func (m *model) detailRows(p *panel, body string) {
	for _, s := range strings.Split(ansi.Hardwrap(simple(body), max(1, m.w-5), true), "\n") {
		p.add(s, nil)
	}
}
func (m *model) insert(text string) tea.Cmd {
	text = lineBreaks.Replace(text)
	m.page = nil
	m.typing = true
	v := []rune(m.input.Value())
	i := m.input.Position()
	m.input.SetValue(string(v[:i]) + text + string(v[i:]))
	m.input.SetCursor(i + utf8.RuneCountInString(text))
	return nil
}
func (m *model) jump(id int) tea.Cmd {
	m.room().direction = 0
	m.resizeAnchor = bodyLine{}
	m.focusID = 0
	r := m.room()
	m.finish("")
	m.scroll = 0
	for _, msg := range r.messages {
		if msg.ID == id {
			r.selected = id
			return m.images()
		}
	}
	if m.s == nil {
		return m.finish("原消息已不可用")
	}
	m.serial++
	m.loading = false
	m.lastRead = time.Time{}
	r.messages = nil
	r.since = 0
	r.after = 0
	r.ahead = false
	r.selected = id
	return m.refresh(0)
}

func (m *model) backPanel() tea.Cmd {
	m.page = m.page.back
	if p := m.page; p != nil && p.pack != nil {
		return m.packPage(p, p.pick)
	}
	return nil
}
