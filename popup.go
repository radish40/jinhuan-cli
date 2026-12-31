package main

import (
	"fmt"
	"image"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Render the conversation and the sheet in one terminal frame. Sixel coordinates
// are absolute, so resolve the reserved image rows only after composition.
func (m *model) popup(p *panel) bool {
	return p != nil && (m.mode == "chat" || m.mode == "demo") && !m.zoom && p.editor == nil
}
func (m *model) panelHeight(p *panel) int {
	if !m.popup(p) {
		return m.h
	}
	if s := p.inbox; s != nil {
		base := 4 + s.first
		n := min(max(1, len(s.threads)), max(1, (m.h/2-base)/2))
		return base + 2*n
	}
	if p.compact {
		height := m.listStart(p) + len(p.rows)
		if p.info != "" || m.pending {
			height += 2
		}
		return height
	}
	h := min(max(7, m.h/2), max(6, len(p.rows)+4))
	if p.field != nil {
		h = 6
		if p.field.multiline {
			h = 7
		}
	}
	if p.search != nil {
		h = min(12, max(7, m.h/2))
	}
	if p.image != nil || p.previewKey != "" {
		h = max(10, m.h*3/5)
	}
	if p.pack != nil || p.grid != nil || p.previewKey != "" || strings.HasPrefix(p.title, "表情分类") {
		h = min(13, max(9, m.h/2))
	}
	if p.grid != nil && !p.grid.list {
		h = min(h, 4+3*m.gridRows(p))
	}
	return min(h, max(7, m.h-m.popupFooterFor(p)-3))
}
func (m *model) popupFooter() int { return m.popupFooterFor(m.page) }
func (m *model) popupFooterFor(p *panel) int {
	if m.h < 14 {
		return 0
	}
	if p != nil && (p.pack != nil || p.grid != nil || strings.HasPrefix(p.title, "表情分类")) {
		return 1 + m.draftHeight()
	}
	return 2
}
func (m *model) panelTop() int {
	if !m.popup(m.page) {
		return 0
	}
	return m.h - m.popupFooter() - m.panelHeight(m.page)
}
func (m *model) aboveSheet(top int) []string {
	var lines []string
	if top > 0 {
		if top >= 5 {
			lines = append(lines, m.header())
		}
		lines = append(lines, m.feed(m.w, top-len(lines), len(lines))...)
		// The history is scrollable, but clicks must not activate links behind the popup.
		m.targets = nil
		for len(lines) < top {
			lines = append(lines, "")
		}
	}
	return lines
}

func (m *model) panelTitle(p *panel, title string) string {
	if m.popup(p) && !p.compact {
		return fit(title, m.w-15) + sky("[关闭] [返回] ")
	}
	return between(title, sky("[返回] "), m.w-1)
}

func (m *model) panelView() string {
	top := m.panelTop()
	lines := m.aboveSheet(top)
	lines = append(lines, m.panelRows()...)
	if top > 0 && m.popupFooter() > 0 {
		lines = append(lines, m.composerBar(len(lines), "", true))
		if m.popupFooter() > 2 {
			lines = append(lines, m.draftRows()...)
		} else {
			lines = append(lines, m.input.render(m.w-7, 1, m.typing)[0])
		}
	}
	m.paint(lines)
	return screen(lines, m.w, m.h)
}
func (m *model) composerBar(y int, label string, popup bool) string {
	w := m.w - 1
	r := m.room()
	hasDraft := !popup && (m.input.Value() != "" || r.file != nil)
	right := ""
	addRight := func(text, key string) {
		end := w - ansi.StringWidth(right)
		x := end - ansi.StringWidth(text)
		m.targets = append(m.targets, region{image.Rect(x, y, end, y+1), target{action: key}})
		right = " " + text + right
	}
	if !popup && m.selection != nil && m.selection.text != "" {
		addRight(active("[复制]"), "copySelection")
		label = "Ctrl+C 或右键"
	} else if hasDraft {
		addRight(mint("[发送]"), "send")
	}
	alerts := !popup && !m.bot && len(r.alerts) > 0
	if !popup && m.readingHistory() {
		label := "[回到底部]"
		if alerts && m.w < 50 {
			label = "[底部]"
		}
		addRight(active(label), "latest")
	}
	if alerts {
		a := r.alerts[0]
		label := fmt.Sprintf("[%s %d]", a.label(), len(r.alerts))
		if w-ansi.StringWidth(right)-ansi.StringWidth(label) < 14 {
			label = "[" + a.label() + "]"
		}
		addRight(gold(label), "alert")
		m.targets[len(m.targets)-1].id = a.ID
	}
	available := w - ansi.StringWidth(right)
	left := ""
	add := func(name, key string) {
		x := ansi.StringWidth(left)
		button := " " + name + " "
		end := x + ansi.StringWidth(button)
		limit := available
		if key != "more" && key != "draftMenu" && !popup && (label != "" || m.status != "") {
			limit -= min(14, max(0, available-6))
		}
		if end > limit {
			return
		}
		m.targets = append(m.targets, region{image.Rect(x, y, end, y+1), target{action: key}})
		if popup && m.sheetAction == key {
			left += active(button)
		} else {
			left += sky(button)
		}
	}
	add("菜单", "more")
	if !popup && r.file != nil && r.file.source == nil {
		add("附件", "draftMenu")
	}
	add("表情", "emojiPicker")
	if available-ansi.StringWidth(left) >= 10 && m.w >= 64 {
		add("收藏表情", "stickerList")
	} else {
		add("收藏", "stickerList")
	}
	if m.w >= 80 {
		add("我的表情", "savedEmoji")
	}
	space := available - ansi.StringWidth(left)
	mid := ""
	if space > 0 {
		if m.status != "" && !popup {
			status := simple(m.status)
			style := muted
			if strings.Contains(status, "失败") || strings.Contains(status, "不可用") || strings.Contains(status, "错误") {
				style = failure
			} else if strings.HasPrefix(status, "已") {
				style = sky
			}
			mid = style(" " + status + " ")
		} else if label != "" {
			if ansi.StringWidth(label) >= space-1 {
				mid = muted(label)
			} else {
				mid = muted(" " + label + " ")
			}
		}
		mid = fit(mid, space)
	}
	return left + mid + right
}

func (m *model) shortcut(key string) tea.Cmd {
	closeOnly := m.page != nil && m.sheetAction == key
	m.page = nil
	m.sheetAction = ""
	if closeOnly || key == "closeSheet" {
		return nil
	}
	m.sheetAction = key
	switch key {
	case "more":
		return m.mainMenu()
	case "emojiPicker":
		return m.emojiMenu(message{})
	case "savedEmoji":
		return m.myEmoji()
	case "stickerList":
		return m.stickerList()
	}
	return nil
}

func (m *model) popupMouse(v tea.MouseMsg) tea.Cmd {
	top := m.panelTop()
	if top == 0 {
		return m.panelMouse(v)
	}
	y := v.Y - top
	if v.X < 0 || v.X >= m.w || v.Y < 0 || v.Y >= m.h || m.h < 10 || m.w < 38 {
		return nil
	}
	if y < 0 {
		if v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonRight {
			return m.openMessageAt(v)
		}
		if v.Button == tea.MouseButtonWheelUp {
			return m.moveRows(3)
		}
		if v.Button == tea.MouseButtonWheelDown {
			return m.moveRows(-3)
		}
	}
	if y < 0 || y >= m.panelHeight(m.page) || !m.page.compact && y == 0 && v.X >= m.w-15 && v.X < m.w-9 {
		action := "closeSheet"
		if hit := m.hit(v.X, v.Y); hit.action != "" {
			action = hit.action
		}
		if v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft {
			m.pressedPanel = nil
			m.down = target{action: action}
			m.origin = image.Pt(v.X, v.Y)
		} else if v.Action == tea.MouseActionRelease {
			same := m.down.action == action && m.origin == image.Pt(v.X, v.Y)
			m.down = target{}
			m.pressedPanel = nil
			if same {
				return m.shortcut(action)
			}
		}
		return nil
	}
	m.down = target{}
	v.Y = y
	return m.panelMouse(v)
}

func (m *model) inputRow() int {
	if m.compact() {
		return m.h - m.draftHeight()
	}
	return m.h - 1 - m.draftHeight()
}

// Only advertise shortcuts that apply to the current input mode.
func (m *model) footerHints() string {
	var hints [][2]string
	switch {
	case m.selection != nil && m.selection.text != "":
		hints = [][2]string{{"Ctrl+C", "复制"}, {"右键", "复制"}, {"Esc", "取消选择"}}
	case m.mention:
		hints = [][2]string{{"↑↓", "选成员"}, {"Tab", "插入"}, {"Esc", "取消"}}
	case m.typing:
		escape := "退出输入"
		if m.room().file != nil {
			escape = "移除附件"
		}
		hints = [][2]string{{"@", "提及"}, {"Esc", escape}}
		if m.input.Value() == "" {
			hints = append(hints, [2]string{"/", "命令"})
		}
	default:
		hints = [][2]string{{"/", "命令"}, {"i", "输入"}, {"g", "群聊"}, {"j/k", "选消息"}, {"r", "回复"}, {"v", "看图"}, {"?", "更多"}}
	}
	out := "  "
	for i, h := range hints {
		if i > 0 {
			out += muted("  ·  ")
		}
		start := ansi.StringWidth(out)
		out += bold(h[0]) + muted(" "+h[1])
		end := ansi.StringWidth(out)
		add := func(x1, x2 int, key string) {
			m.targets = append(m.targets, region{image.Rect(x1, m.h-1, x2, m.h), target{action: "hint:" + key}})
		}
		switch h[0] {
		case "j/k":
			add(start, start+1, "j")
			add(start+1, end, "k")
		case "↑↓":
			add(start, start+1, "up")
			add(start+1, end, "down")
		default:
			add(start, end, h[0])
		}
	}
	return out
}
