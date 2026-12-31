package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// terminalRow stores the latest contents for synchronized repaints.
// Bubble Tea's alternate-screen diff skips unchanged rows with LF. Some
// consoles also wrap wide glyphs at the right edge, shifting every later
// change down. Anchor each changed row explicitly and erase its previous text.
// When Sixel graphics appear, change, disappear, or overlap a modified row,
// clear the screen inside a synchronized-output block and repaint cached rows
// so terminals never leave stale Sixel artifacts behind, while unrelated
// updates (e.g. typing in the composer) stay incremental and in-place video
// frame updates with identical layout replace pixels directly without flicker.
type terminalRow struct {
	data       []byte
	hasSixel   bool
	sixelStart int // 0-indexed top row covered by any Sixel emitted on this row
}

type terminalOutput struct {
	*os.File
	dst     io.Writer
	mu      sync.Mutex
	rows    []terminalRow
	layouts map[int]string
}

var (
	sixelIntro    = []byte("\x1bP")
	clearSeq      = []byte("\x1b[2J")
	altExitSeq    = []byte("\x1b[?1049l")
	eraseBelowSeq = []byte(ansi.EraseScreenBelow)
)

func stripLastRowControl(row []byte, rowNum int) ([]byte, bool) {
	pos := []byte(ansi.CursorPosition(0, rowNum))
	if bytes.HasSuffix(row, pos) {
		row = row[:len(row)-len(pos)]
	}
	erasedBelow := bytes.HasSuffix(row, eraseBelowSeq)
	if erasedBelow {
		row = row[:len(row)-len(eraseBelowSeq)]
	}
	return row, erasedBelow
}

// precedingCursorRow extracts the 0-indexed target row from a CSI CUP/HVP
// sequence (\x1b[<row>;<col>H or \x1b[H) immediately before a Sixel introducer.
func precedingCursorRow(prefix []byte) (int, bool) {
	n := len(prefix)
	if n < 3 || (prefix[n-1] != 'H' && prefix[n-1] != 'f') {
		return 0, false
	}
	i := n - 2
	for i >= 0 && ((prefix[i] >= '0' && prefix[i] <= '9') || prefix[i] == ';') {
		i--
	}
	if i < 1 || prefix[i-1] != '\x1b' || prefix[i] != '[' {
		return 0, false
	}
	params := prefix[i+1 : n-1]
	if semi := bytes.IndexByte(params, ';'); semi >= 0 {
		params = params[:semi]
	}
	if len(params) == 0 {
		return 0, true
	}
	row := 0
	for _, c := range params {
		row = row*10 + int(c-'0')
		if row > 10000 {
			return 0, false
		}
	}
	if row <= 1 {
		return 0, true
	}
	return row - 1, true
}

func sixelSpan(row []byte, rowIdx int) (bool, int) {
	idx := bytes.Index(row, sixelIntro)
	if idx < 0 {
		return false, rowIdx
	}
	start := rowIdx
	for pos := idx; ; {
		if top, ok := precedingCursorRow(row[:pos]); ok && top < start {
			start = top
		}
		next := bytes.Index(row[pos+len(sixelIntro):], sixelIntro)
		if next < 0 {
			break
		}
		pos += len(sixelIntro) + next
	}
	return true, max(0, start)
}

func storeRowData(dst, src []byte) []byte {
	// Release oversized backing arrays left behind by large Sixel payloads.
	if cap(dst) > 4096 && len(src) < cap(dst)/4 {
		out := make([]byte, len(src))
		copy(out, src)
		return out
	}
	return append(dst[:0], src...)
}

// paint attaches a complete opaque Sixel image to its last occupied row.
// Erasing that row or reprinting its padding before every frame exposes a
// black strip while the terminal parses the image. Keep only the placement
// and raster dimensions in the layout key.
func (t *terminalOutput) replacement(i int, row []byte) []byte {
	previous := t.layouts[i]
	delete(t.layouts, i)
	start := bytes.Index(row, []byte("\x1b7\x1b["))
	if start < 0 {
		return nil
	}
	graphic := bytes.TrimSuffix(row[start:], []byte(ansi.EraseLineRight))
	if !bytes.HasSuffix(graphic, []byte("\x1b\\\x1b8")) || bytes.Count(graphic, []byte("\x1b7")) != 1 {
		return nil
	}
	header := bytes.Index(graphic, []byte("\x1bP0;1q\""))
	if header < 0 {
		return nil
	}
	palette := bytes.IndexByte(graphic[header:], '#')
	if palette < 0 {
		return nil
	}
	layout := string(row[:start+header+palette])
	if t.layouts == nil {
		t.layouts = make(map[int]string)
	}
	t.layouts[i] = layout
	if previous == layout {
		return graphic
	}
	return nil
}

func (t *terminalOutput) absoluteRows(frame []byte) []byte {
	home := []byte(ansi.CursorHomePosition)
	if !bytes.HasPrefix(frame, home) || (!bytes.Contains(frame, []byte{'\n'}) && !bytes.HasSuffix(frame[len(home):], []byte(ansi.CursorPosition(0, 1)))) {
		clear(t.layouts)
		if bytes.Contains(frame, clearSeq) || bytes.Contains(frame, altExitSeq) {
			t.rows = nil
		}
		return frame
	}

	rawRows := bytes.Split(frame[len(home):], []byte{'\n'})
	shrunkSixel := false

	if len(rawRows) > len(t.rows) {
		grown := make([]terminalRow, len(rawRows))
		copy(grown, t.rows)
		t.rows = grown
	} else if len(rawRows) < len(t.rows) {
		for i, dropped := range t.rows[len(rawRows):] {
			delete(t.layouts, len(rawRows)+i)
			if dropped.hasSixel {
				shrunkSixel = true
			}
		}
		clear(t.rows[len(rawRows):])
		t.rows = t.rows[:len(rawRows)]
	}

	sixelAffected := shrunkSixel
	// A replacement overwrites pixels without erasing any cells. Only rows
	// that actually need EraseLine can cut into an existing graphic.
	erase := make([]bool, len(rawRows))
	erasedBelow := false
	for i, row := range rawRows {
		row = bytes.Trim(row, "\r")
		if i == len(rawRows)-1 {
			row, erasedBelow = stripLastRowControl(row, i+1)
		}
		rawRows[i] = row
		if len(row) == 0 {
			continue
		}
		cached := &t.rows[i]
		cached.data = storeRowData(cached.data, row)
		if graphic := t.replacement(i, row); graphic != nil {
			rawRows[i] = graphic
			continue
		}
		erase[i] = true
		hadSixel := cached.hasSixel
		cached.hasSixel, cached.sixelStart = sixelSpan(row, i)
		sixelAffected = sixelAffected || hadSixel || cached.hasSixel
	}
	// If any modified row overlaps the vertical span of a cached Sixel image,
	// incremental \x1b[2K would slice through the image; repaint cleanly instead.
	if !sixelAffected {
		for i, r := range t.rows {
			if r.hasSixel && slices.Contains(erase[r.sixelStart:i+1], true) {
				sixelAffected = true
				break
			}
		}
	}
	if !sixelAffected {
		var out bytes.Buffer
		out.Grow(len(frame) + 16)
		out.WriteString("\x1b[?7l")
		for i, row := range rawRows {
			if erase[i] {
				fmt.Fprintf(&out, "\x1b[%d;1H\x1b[2K", i+1)
			}
			out.Write(row)
		}
		if erasedBelow {
			fmt.Fprintf(&out, "\x1b[%d;1H%s", len(rawRows)+1, ansi.EraseScreenBelow)
		}
		out.WriteString("\x1b[?7h")
		return out.Bytes()
	}

	total := 64
	for _, row := range t.rows {
		if len(row.data) > 0 {
			total += len(row.data) + 12
		}
	}
	var out bytes.Buffer
	out.Grow(total)
	out.WriteString("\x1b[?2026h\x1b[?7l\x1b[2J")
	for i, row := range t.rows {
		if len(row.data) == 0 {
			continue
		}
		fmt.Fprintf(&out, "\x1b[%d;1H", i+1)
		out.Write(row.data)
	}
	out.WriteString(ansi.CursorPosition(0, len(t.rows)))
	out.WriteString("\x1b[?7h\x1b[?2026l")
	return out.Bytes()
}

func (t *terminalOutput) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.dst
	if w == nil {
		w = t.File
	}
	_, err := w.Write(t.absoluteRows(b))
	if err != nil {
		clear(t.layouts)
		t.rows = nil
		return 0, err
	}
	return len(b), nil
}

func windowBounds(w, h int) (int, int) { return min(1000, max(1, w)), min(500, max(1, h)) }

func validWindow(_ tea.Model, msg tea.Msg) tea.Msg {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		size.Width, size.Height = windowBounds(size.Width, size.Height)
		return size
	}
	return msg
}
