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
	inbox       *inboxMenu
	compact     bool
	question    bool
	questionTop int
	promptWidth int
	prompt      []string
	search      *dmPicker
	shortcuts   map[string]func() tea.Cmd
	previewKey  string
	pack        *packGrid
	grid        *stickerGrid
	alternate   func(int) tea.Cmd
	editor      *editor
	title       string
	rows        []option
	pick, top   int
	field       *messageInput
	submit      func(string) tea.Cmd
	back        *panel
	info        string
	image       *picture
	reveal      bool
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
	p.question = true
	p.compact = true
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

// Confirmation prompts belong to the header. Reflow on resize and keep both
// actions visible even when a long URL requires scrolling.
func (m *model) promptLines(p *panel) []string {
	if p.prompt == nil || p.promptWidth != m.w {
		p.promptWidth = m.w
		p.prompt = strings.Split(ansi.Hardwrap(simple(p.title), max(1, m.w-10), true), "\n")
	}
	return p.prompt
}
func (m *model) listStart(p *panel) int {
	if !p.question {
		return 2
	}
	return 1 + min(len(m.promptLines(p)), max(1, m.h-m.popupFooterFor(p)-5))
}
func (p *panel) actionable(i int) bool {
	return i >= 0 && i < len(p.rows) && p.rows[i].run != nil
}

// The viewport can scroll through read-only text without selecting it.
func (p *panel) moveList(key string, n int) {
	n = max(1, n)
	last := max(0, len(p.rows)-n)
	step := 1
	switch key {
	case "home":
		p.top, p.pick = 0, -1
	case "end":
		p.top, p.pick, step = last, -1, -1
	case "pgdown":
		p.top, p.pick = min(last, p.top+n), -1
	case "pgup":
		p.top, p.pick, step = max(0, p.top-n), -1, -1
	case "up", "k":
		step = -1
	}
	start := p.pick + step
	if p.pick < 0 {
		start = p.top
		if step < 0 {
			start = min(len(p.rows), p.top+n) - 1
		}
	}
	for i := start; i >= p.top && i < min(len(p.rows), p.top+n); i += step {
		if p.actionable(i) {
			p.pick = i
			return
		}
	}
	switch key {
	case "up", "k", "down", "j":
		next := max(0, min(last, p.top+step))
		if next == p.top {
			return
		}
		p.top = next
		edge := next
		if step > 0 {
			edge += n - 1
		}
		if p.actionable(edge) {
			p.pick = edge
		} else if p.pick < p.top || p.pick >= p.top+n {
			p.pick = -1
		}
	}
}
func (m *model) listHeight(p *panel) int {
	if p.inbox != nil {
		return p.inbox.first + p.inbox.capacity(m.panelHeight(p))
	}
	if p.compact {
		return len(p.rows)
	}
	return m.panelHeight(p) - 4
}
func (m *model) panelRows() []string {
	p := m.page
	if p.inbox != nil {
		return m.inboxRows(p)
	}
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
	title := simple(p.title)
	var extra []string
	if p.question {
		parts := m.promptLines(p)
		count := m.listStart(p) - 1
		p.questionTop = min(p.questionTop, len(parts)-count)
		title = parts[p.questionTop]
		for _, part := range parts[p.questionTop+1 : p.questionTop+count] {
			extra = append(extra, muted(" "+part))
		}
	}
	lines := []string{m.panelTitle(p, mint(" "+title))}
	lines = append(lines, extra...)
	separator := line(strings.Repeat("─", w-1))
	if p.question && len(m.promptLines(p)) > len(lines) {
		separator = muted(fmt.Sprintf(" %d–%d/%d  滚轮或 PgUp/PgDn 翻页", p.questionTop+1, p.questionTop+len(lines), len(m.promptLines(p))))
	}
	lines = append(lines, separator)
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
		n := m.listHeight(p)
		p.top = min(p.top, max(0, len(p.rows)-n))
		if p.pick < 0 && p.grid == nil && p.search == nil {
			p.pick = p.top
		}
		if p.pick >= 0 {
			p.top = max(0, min(p.pick, max(p.top, p.pick-n+1)))
			if !p.actionable(p.pick) && p.grid == nil && p.search == nil {
				p.pick = -1
				for i := p.top; i < min(len(p.rows), p.top+n); i++ {
					if p.actionable(i) {
						p.pick = i
						break
					}
				}
			}
		}
		if len(p.rows) == 0 {
			if p.search != nil {
				lines = append(lines, muted(" "+simple(p.info)))
			} else {
				lines = append(lines, muted(" 暂无内容"))
			}
		}
		for i := p.top; i < len(p.rows) && i < p.top+n; i++ {
			row := fit("  "+simple(p.rows[i].label), w-1)
			if !p.actionable(i) {
				row = muted("│ " + row[2:])
			} else if i == p.pick {
				row = active("> " + row[2:])
			}
			lines = append(lines, row)
		}
		if p.compact && len(lines) == h {
			return lines
		}
		if len(p.rows) > n {
			hint = fmt.Sprintf(" %d–%d/%d  ↑↓ 滚动   Esc 返回", p.top+1, min(len(p.rows), p.top+n), len(p.rows))
		} else if p.pick < 0 {
			hint = " Esc 返回"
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
	if p.question {
		last := len(m.promptLines(p)) - m.listStart(p) + 1
		if last > 0 {
			switch key {
			case "pgup":
				p.questionTop = max(0, p.questionTop-m.listStart(p)+1)
				return nil
			case "pgdown":
				p.questionTop = min(last, p.questionTop+m.listStart(p)-1)
				return nil
			}
		}
	}
	switch key {
	case "p":
		if p.alternate != nil && p.actionable(p.pick) {
			return p.alternate(p.pick)
		}
	case "b", "B":
		p.reveal = false
		return m.toggleMask()
	case "q", "left":
		return m.backPanel()
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		if p.inbox != nil {
			n := p.inbox.capacity(m.panelHeight(p))
			switch key {
			case "up", "k":
				p.pick--
			case "down", "j":
				p.pick++
			case "home":
				p.pick, p.top = 0, 0
			case "end":
				p.pick = len(p.rows) - 1
			case "pgup":
				p.pick -= n
			case "pgdown":
				p.pick += n
			}
			p.pick = max(0, min(p.pick, len(p.rows)-1))
		} else {
			p.moveList(key, m.listHeight(p))
		}
	case "enter", "right":
		if p.actionable(p.pick) {
			return p.rows[p.pick].run()
		}
	}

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
	start := m.listStart(p)
	if p.question && (v.Button == tea.MouseButtonWheelUp || v.Button == tea.MouseButtonWheelDown) {
		last := len(m.promptLines(p)) - start + 1
		if last > 0 {
			if v.Button == tea.MouseButtonWheelUp {
				p.questionTop = max(0, p.questionTop-1)
			} else {
				p.questionTop = min(last, p.questionTop+1)
			}
			return nil
		}
	}
	switch v.Button {
	case tea.MouseButtonRight:
		i := v.Y - start + p.top
		if p.alternate != nil && v.Y >= start && v.Y < start+m.listHeight(p) && p.actionable(i) && v.X < 2+ansi.StringWidth(simple(p.rows[i].label)) {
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
		i := v.Y - start + p.top
		if s := p.inbox; s != nil {
			i = s.index(p, v.Y)
			if v.Y >= 2 && v.Y < m.panelHeight(p)-1 && p.actionable(i) && i < s.first+p.top+s.capacity(m.panelHeight(p)) {
				p.pick = i
				return p.rows[i].run()
			}
			return nil
		}
		if (p.field == nil || p.search != nil) && v.Y >= start && p.actionable(i) && v.Y < start+m.listHeight(p) && (p.search != nil || v.X < 2+ansi.StringWidth(simple(p.rows[i].label))) {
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
