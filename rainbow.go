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
	laidOut bool
	rows    []int
	pending bool
	phase   int
	frame   []string
	repaint bool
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

// Rotate only our own color sequences. Never rewrap text or decode media
// when the only change is an animation step.
var rotateRainbow = func() *strings.Replacer {
	var pairs []string
	for _, palette := range []*[rainbowSteps]string{&rainbowDark, &rainbowLight} {
		for i, code := range palette {
			pairs = append(pairs, code, palette[(i+rainbowSteps-1)%rainbowSteps])
		}
	}
	return strings.NewReplacer(pairs...)
}()

func (m *model) animateFrame() string {
	rows := m.rainbow.frame
	for _, y := range m.rainbow.rows {
		if y >= 0 && y < len(rows) {
			rows[y] = rotateRainbow.Replace(rows[y])
		}
	}
	if m.animateInput() {
		for y := m.inputRow(); y < m.inputRow()+m.draftHeight(); y++ {
			rows[y] = rotateRainbow.Replace(rows[y])
		}
	}
	return strings.Join(rows, "\n")
}

func (m *model) rainbowVisible() bool {
	return (m.mode == "chat" || m.mode == "demo") && !m.hidden && !m.switching && !m.announcement &&
		!m.menu && !m.help && !m.zoom && m.page == nil && m.siteView == nil && m.slash == nil &&
		m.w >= 38 && m.h >= 10 && os.Getenv("NO_COLOR") == ""
}
func (m *model) animateInput() bool {
	return m.typing && !m.book.NoRainbow && m.input.Model.Value() != "" && m.rainbowVisible()
}
func (m *model) syncChatPresentation() {
	if m.s != nil {
		m.s.publishSource.Store(m.book.ShareSource)
		m.s.publishRainbow.Store(m.book.MyRainbow)
	}
}

func (m *model) showSenderMetadata(msg *message) bool {
	return !msg.Deleted && msg.System == "" && msg.User.Anon == nil && m.dm == nil &&
		(m.mode == "demo" || (m.g != 1 && m.abyssGroup() == nil))
}

func (m *model) hasRainbow(msg *message) bool {
	if !m.showSenderMetadata(msg) {
		return false
	}
	if msg.Mine && (m.mode == "demo" || msg.ClientSource == "" && msg.CLIStyle == "") {
		return m.book.MyRainbow
	}
	return (msg.ClientSource == "" || msg.ClientSource == "cli") && msg.CLIStyle == "rainbow" && (msg.Mine || !m.book.HidePeerRainbow)
}

func (m *model) animateNames() bool {
	if m.dm != nil || !m.rainbowVisible() {
		return false
	}
	if m.rainbow.laidOut {
		return len(m.rainbow.rows) > 0
	}
	// Update runs before layout. Bound the initial search to one screen.
	r := m.room()
	end := r.current()
	for i := end; i >= 0 && i > end-m.h; i-- {
		if m.hasRainbow(&r.messages[i]) {
			return true
		}
	}
	return false
}

// Share a single timer between the draft and visible sender names.
func (m *model) Update(raw tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if _, ok := raw.(rainbowTick); ok {
		m.rainbow.repaint = m.rainbow.frame != nil
		m.rainbow.pending = false
		m.rainbow.phase = (m.rainbow.phase + 1) % rainbowSteps
	} else {
		// Any real event (including a resize, new message, or keystroke)
		// invalidates the layout before the next View.
		m.rainbow.frame = nil
		m.rainbow.laidOut = false
		m.rainbow.repaint = false
		_, cmd = m.updateMessage(raw)
	}
	if m.sendUI != nil && !m.rainbow.pending {
		interval := 90 * time.Millisecond
		if !m.animateInput() {
			if !m.animateNames() {
				return m, cmd
			}
			interval = 150 * time.Millisecond
		}
		m.rainbow.pending = true
		cmd = tea.Batch(cmd, tea.Tick(interval, func(time.Time) tea.Msg { return rainbowTick{} }))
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
