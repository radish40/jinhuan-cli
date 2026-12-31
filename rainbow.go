package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rivo/uniseg"
)

type rainbowTick struct{}
type rainbowState struct {
	pending bool
	phase   int
}

const rainbowSteps = 84

var rainbowDark = gradient([7][3]int{{255, 130, 148}, {255, 185, 110}, {238, 226, 120}, {110, 227, 156}, {92, 217, 234}, {135, 166, 255}, {213, 148, 255}})
var rainbowLight = gradient([7][3]int{{185, 35, 77}, {168, 76, 14}, {129, 99, 0}, {16, 119, 70}, {0, 104, 141}, {53, 76, 194}, {142, 48, 165}})

func gradient(stops [7][3]int) [rainbowSteps]string {
	var palette [rainbowSteps]string
	span := rainbowSteps / len(stops)
	for i := range palette {
		j, t := i/span, i%span
		a, b := stops[j], stops[(j+1)%len(stops)]
		channel := func(k int) int { return (a[k]*(span-t) + b[k]*t) / span }
		palette[i] = fmt.Sprintf("\x1b[38;2;%d;%d;%dm", channel(0), channel(1), channel(2))
	}
	return palette
}

func (m *model) animateInput() bool {
	return (m.mode == "chat" || m.mode == "demo") && m.typing && !m.book.NoRainbow && !m.hidden && !m.switching && !m.announcement && !m.menu && !m.help && !m.zoom && m.page == nil && m.siteView == nil && m.slash == nil && m.w >= 38 && m.h >= 10 && m.input.Model.Value() != "" && os.Getenv("NO_COLOR") == ""
}

// Only one animation timer can be outstanding. It stops as soon as the
// draft is empty or covered, independent of the network polling interval.
func (m *model) Update(raw tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if _, ok := raw.(rainbowTick); ok {
		m.rainbow.pending = false
		m.rainbow.phase = (m.rainbow.phase + 1) % rainbowSteps
	} else {
		_, cmd = m.updateMessage(raw)
	}
	if m.sendUI != nil && !m.rainbow.pending && m.animateInput() {
		m.rainbow.pending = true
		cmd = tea.Batch(cmd, tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return rainbowTick{} }))
	}
	return m, cmd
}

func rainbowRow(r draftRow, cursor, phase int) string {
	palette := &rainbowDark
	if !lipgloss.HasDarkBackground() {
		palette = &rainbowLight
	}
	var out strings.Builder
	pos := r.start
	color := (r.start*6 + rainbowSteps - phase) % rainbowSteps
	it := uniseg.NewGraphemes(r.text)
	for it.Next() {
		end := pos + utf8.RuneCountInString(it.Str())
		if cursor >= pos && cursor < end {
			out.WriteString("\x1b[0m")
			out.WriteString(draftCursor(it.Str()))
		} else {
			out.WriteString(palette[color])
			out.WriteString(it.Str())
		}
		pos = end
		color = (color + 6) % rainbowSteps
	}
	out.WriteString("\x1b[0m")
	if cursor == pos {
		out.WriteString(draftCursor(" "))
	}
	return out.String()
}
