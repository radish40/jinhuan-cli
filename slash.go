package main

import (
	"fmt"
	"image"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// The command line is separate from the draft, including its cursor and attachments.
type slashPicker struct {
	field   textinput.Model
	pick    int
	pressed string
	origin  image.Point
}
type slashItem struct {
	key, label string
	run        func() tea.Cmd
	score      int
}

var slashAliases = map[string]string{
	"quit":  "exit 退出",
	"title": "logo 标题 图标 字样 外观",
	"g":     "group groups 换群 群聊 群聊选择", "h": "help 帮助", "m": "menu 功能",
	"s": "stickers 收藏表情 表情包", "emoji": "表情包", "f": "favorites 收藏消息",
	"search": "find 查找 历史", "latest": "bottom 回到底部", "theme": "配色 主题 亮色 布局 靠左 靠右 消息位置",
	"img": "发图", "b": "mask 模糊", "e": "action", "update": "升级 检查更新",
}

func (m *model) slashItems() []slashItem {
	q := strings.ToLower(m.slash.field.Value())
	var out []slashItem
	add := func(key, label string, run func() tea.Cmd) {
		label, _, _ = strings.Cut(label, "   ")
		if key == "e" {
			label = "消息操作"
		}
		if key == "h" {
			label = "帮助 · 快捷键"
		}
		score := 0
		if q == "" {
			for i, k := range []string{"g", "h", "search", "emoji", "s", "f", "m", "update"} {
				if key == k {
					score = 10 - i
				}
			}
		} else {
			for _, part := range append([]string{key, strings.ToLower(label)}, strings.Fields(slashAliases[key])...) {
				switch {
				case part == q:
					score = max(score, 4)
				case strings.HasPrefix(part, q):
					score = max(score, 3)
				case strings.Contains(part, q):
					score = max(score, 2)
				default:
					rest := part
					matched := true
					for _, r := range q {
						_, tail, found := strings.Cut(rest, string(r))
						if !found {
							matched = false
							break
						}
						rest = tail
					}
					if matched {
						score = max(score, 1)
					}
				}
			}
			if score == 0 {
				return
			}
		}
		out = append(out, slashItem{key, label, run, score})
	}
	m.groupCommands(add)
	add("m", "群聊菜单", m.mainMenu)
	add("r", "回复消息", func() tea.Cmd { return m.key(tea.KeyMsg{Type: tea.KeyCtrlR}) })
	add("v", "预览图片", func() tea.Cmd { return m.key(tea.KeyMsg{Type: tea.KeyCtrlG}) })
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}
func (m *model) openSlash(raw string) tea.Cmd {
	f := textinput.New()
	f.Prompt = ""
	f.Width = max(8, m.w-7)
	f.SetCursorMode(textinput.CursorStatic)
	f.Focus()
	m.slash = &slashPicker{field: f}
	if len(raw) > 1 {
		return m.slashKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(raw[1:])})
	}
	return nil
}
func (m *model) slashRun(item slashItem) tea.Cmd {
	m.slash = nil
	m.typing = false
	return item.run()
}
func (m *model) slashKey(k tea.KeyMsg) tea.Cmd {
	p := m.slash
	items := m.slashItems()
	p.pressed = ""
	switch k.String() {
	case "ctrl+v":
		m.slash = nil
		return m.paste(true)
	case "esc":
		m.slash = nil
		return nil
	case "backspace", "ctrl+h":
		if p.field.Value() == "" {
			m.slash = nil
			return nil
		}
	case "up", "down", "tab", "shift+tab", "enter":
		if len(items) == 0 {
			return nil
		}
		p.pick = min(p.pick, len(items)-1)
		switch k.String() {
		case "up", "shift+tab":
			p.pick = (p.pick + len(items) - 1) % len(items)
		case "down":
			p.pick = (p.pick + 1) % len(items)
		case "tab":
			p.field.SetValue(items[p.pick].key)
			p.field.CursorEnd()
			p.pick = 0
		case "enter":
			return m.slashRun(items[p.pick])
		}
		return nil
	}
	var cmd tea.Cmd
	p.field, cmd = p.field.Update(k)
	p.pick = 0
	q := p.field.Value()
	// Preserve file paths, literal slash messages and existing bot commands.
	botText := m.bot && (q == "help" || strings.Contains(q, " ") || len(m.slashItems()) == 0)
	if botText || strings.ContainsAny(q, "/\\.") || strings.HasPrefix(q, "img ") {
		m.slash = nil
		if !strings.HasPrefix(q, "/") {
			q = "/" + q
		}
		if c, ok := m.stagePath(q, false); ok {
			return c
		}
		m.insert(q)
		return m.checkPastedPath()
	}
	return cmd
}
func (m *model) slashRange(total int) (top, start, count int) {
	count = min(total, 7, max(2, m.h/3))
	m.slash.pick = max(0, min(m.slash.pick, total-1))
	if count > 0 {
		start = max(0, m.slash.pick-count+1)
	}
	top = m.h - 2 - max(1, count)
	return
}
func (m *model) slashView() string {
	items := m.slashItems()
	top, start, n := m.slashRange(len(items))
	lines := m.aboveSheet(top - 1)
	hint := "↑↓ 选择   Tab 补全   Enter 打开   Esc 返回"
	if m.w < 58 {
		hint = "↑↓ 选择  Enter 打开  Esc 返回"
	}
	lines = append(lines, between(mint("  命令"), muted(hint+" "), m.w-1))
	if n == 0 {
		lines = append(lines, muted("  无匹配命令 · Esc 返回"))
	}
	for i, it := range items[start : start+n] {
		name := fit("/"+it.key, 14)
		if start+i == m.slash.pick {
			lines = append(lines, active(fit("› "+name+it.label, m.w-1)))
		} else {
			lines = append(lines, "  "+sky(name)+it.label)
		}
	}
	lines = append(lines, line(strings.Repeat("─", m.w-1)), "  "+mint("› /")+m.slash.field.View())
	if len(items) > n && m.w >= 60 {
		lines[top-1] = between(mint(fmt.Sprintf("  命令  %d/%d", m.slash.pick+1, len(items))), muted(hint+" "), m.w-1)
	}
	m.paint(lines)
	return screen(lines, m.w, m.h)
}
func (m *model) slashMouse(v tea.MouseMsg) tea.Cmd {
	p := m.slash
	items := m.slashItems()
	top, start, n := m.slashRange(len(items))
	i := v.Y - top
	pt := image.Pt(v.X, v.Y)
	if v.Action == tea.MouseActionPress {
		p.pressed = ""
		switch v.Button {
		case tea.MouseButtonWheelUp:
			p.pick = max(0, p.pick-1)
		case tea.MouseButtonWheelDown:
			p.pick = max(0, min(len(items)-1, p.pick+1))
		case tea.MouseButtonLeft:
			if i >= 0 && i < n {
				p.pick = start + i
				p.origin = pt
				p.pressed = items[p.pick].key
			} else if v.Y < top-1 || v.Y == top-1 && v.X >= m.w-12 {
				m.slash = nil
			}
		}
	} else if v.Action == tea.MouseActionRelease {
		if p.origin == pt && i >= 0 && i < n && p.pressed == items[start+i].key {
			return m.slashRun(items[start+i])
		}
		p.pressed = ""
	}
	return nil
}
