package main

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rivo/uniseg"
)

// Bubbles textinput folds CR/LF into spaces. A Unicode line separator keeps
// each break at one cursor position inside the editor. Only expose LF to
// drafts, the renderer and the wire.
type messageInput struct {
	textinput.Model
	multiline bool
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

func encodeDraft(s string) string {
	return strings.ReplaceAll(simple(lineBreaks.Replace(s)), "\n", "\u2028")
}
func (f *messageInput) SetValue(s string) {
	if f.multiline {
		s = encodeDraft(s)
	}
	f.Model.SetValue(s)
}
func (f messageInput) Value() string {
	if !f.multiline {
		return f.Model.Value()
	}
	return strings.ReplaceAll(f.Model.Value(), "\u2028", "\n")
}
func (f *messageInput) edit(k tea.KeyMsg, width int) tea.Cmd {
	if f.multiline {
		switch k.String() {
		case "ctrl+j", "alt+enter":
			k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'\n'}, Paste: true}
		case "up", "down":
			rows, i := f.layout(width)
			col := uniseg.StringWidth(string([]rune(rows[i].text)[:f.Position()-rows[i].start]))
			if k.Type == tea.KeyUp {
				i--
			} else {
				i++
			}
			if i >= 0 && i < len(rows) {
				f.place(rows[i], col)
			}
			return nil
		}
		if k.Type == tea.KeyRunes {
			k.Runes = []rune(encodeDraft(string(k.Runes)))
		}
	}
	var cmd tea.Cmd
	f.Model, cmd = f.Model.Update(k)
	return cmd
}

func (m *model) draftHeight() int {
	if m.h < 16 {
		return 1
	}
	return 3
}

type draftRow struct {
	text  string
	start int // rune position in the original textinput
}

// Keep the existing single-message editor and wrap by grapheme for display.
// The final empty row is needed when the cursor follows an exactly full line.
func (f messageInput) layout(width int) ([]draftRow, int) {
	value := f.Value()
	width = max(4, width)
	rows := []draftRow{{}}
	g := uniseg.NewGraphemes(value)
	x, pos, current := 0, 0, 0
	for g.Next() {
		part := g.Str()
		if x+g.Width() > width || part == "\n" {
			if part == "\n" {
				pos++
			}
			rows = append(rows, draftRow{start: pos})
			x = 0
			if part == "\n" {
				continue
			}
		}
		rows[len(rows)-1].text += part
		x += g.Width()
		pos += utf8.RuneCountInString(part)
	}
	if x == width {
		rows = append(rows, draftRow{start: pos})
	}
	for i, r := range rows {
		if r.start <= f.Position() {
			current = i
		}
	}
	return rows, current
}
func (f messageInput) window(width, height int) ([]draftRow, int) {
	rows, current := f.layout(width)
	first := max(0, current-height+1)
	return rows[first:min(first+height, len(rows))], current - first
}

// The upstream placeholder renderer indexes runes by display width. For
// wide characters this inserts NUL padding into terminal colour sequences.
func (f messageInput) View() string {
	if f.Model.Value() != "" || f.Placeholder == "" {
		return f.Model.View()
	}
	g := uniseg.NewGraphemes(f.Placeholder)
	g.Next()
	_, end := g.Positions()
	return f.Prompt + draftCursor(g.Str()) + muted(f.Placeholder[end:])
}

var draftCursor = lipgloss.NewStyle().Reverse(true).Render

func (m *model) draftRows() []string {
	if m.rainbow.pending && m.animateInput() {
		return m.input.renderDraft(m.w-7, m.draftHeight(), true, m.rainbow.phase)
	}
	return m.input.render(m.w-7, m.draftHeight(), m.typing)
}
func (f messageInput) render(width, height int, typing bool) []string {
	return f.renderDraft(width, height, typing, -1)
}
func (f messageInput) renderDraft(width, height int, typing bool, phase int) []string {
	rows, current := f.window(width, height)
	out := make([]string, height)
	for i, r := range rows {
		prefix := line("  │ ")
		if i == 0 {
			prefix = "  " + sky("› ")
			if r.start > 0 {
				prefix = "  " + sky("↑ ")
			}
		}
		if i == 0 && f.Value() == "" {
			if typing {
				out[i] = "  " + mint("›") + " " + f.View()
			} else {
				out[i] = "  " + muted("› "+f.Placeholder)
			}

			break
		}
		if phase >= 0 {
			cursor := -1
			if i == current {
				cursor = f.Position()
			}
			out[i] = prefix + rainbowRow(r, cursor, phase)
			continue
		}
		if i != current || !typing {
			out[i] = prefix + light(r.text)
			continue
		}
		pos := f.Position() - r.start
		g := uniseg.NewGraphemes(r.text)
		cursor := draftCursor(" ")
		for g.Next() {
			pos -= utf8.RuneCountInString(g.Str())
			if pos < 0 {
				before, after := g.Positions()
				cursor = light(r.text[:before]) + draftCursor(g.Str()) + light(r.text[after:])
				break
			}
		}
		if pos >= 0 {
			cursor = light(r.text) + cursor
		}
		out[i] = prefix + cursor
	}
	for i := len(rows); i < len(out); i++ {
		out[i] = line("  │")
	}
	return out
}
func (m *model) draftClick(x, y int) {
	rows, _ := m.input.window(m.w-7, m.draftHeight())
	if y >= len(rows) {
		m.input.CursorEnd()
		return
	}
	m.input.place(rows[y], x)
}
func (f *messageInput) place(row draftRow, x int) {
	pos := row.start
	g := uniseg.NewGraphemes(row.text)
	for g.Next() {
		if x < g.Width() {
			break
		}
		x -= g.Width()
		pos += utf8.RuneCountInString(g.Str())
	}
	f.SetCursor(pos)
}
