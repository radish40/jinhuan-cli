package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTerminalOutputClearsStaleSixel(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}

	// 1. Plain text frame: incremental mode, no full screen clear.
	frame1 := ansi.CursorHomePosition + "line 1\nline 2\nline 3"
	if _, err := out.Write([]byte(frame1)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "\x1b[2J") {
		t.Fatalf("unexpected clear screen on plain text frame: %q", buf.String())
	}
	buf.Reset()

	// 2. Sixel appears on row 2 while row 1 & 3 are unchanged (empty in diff).
	frame2 := ansi.CursorHomePosition + "\nimg \x1bP0;1q#0;2;0;0;0~\x1b\\\n"
	if _, err := out.Write([]byte(frame2)); err != nil {
		t.Fatal(err)
	}
	got2 := buf.String()
	if !strings.Contains(got2, "\x1b[?2026h") || !strings.Contains(got2, "\x1b[2J") || !strings.Contains(got2, "\x1b[?2026l") {
		t.Fatalf("expected synchronized clear-and-repaint for Sixel frame: %q", got2)
	}
	if !strings.Contains(got2, "\x1b[1;1Hline 1") || !strings.Contains(got2, "\x1b[3;1Hline 3") {
		t.Fatalf("expected cached unchanged rows to be repainted: %q", got2)
	}
	buf.Reset()

	// 3. Sixel disappears (e.g. masked or scrolled out) -> must still clear once.
	frame3 := ansi.CursorHomePosition + "\n[已遮罩 · 点击揭开]\n"
	if _, err := out.Write([]byte(frame3)); err != nil {
		t.Fatal(err)
	}
	got3 := buf.String()
	if !strings.Contains(got3, "\x1b[2J") || !strings.Contains(got3, "[已遮罩 · 点击揭开]") {
		t.Fatalf("expected clear screen when Sixel disappears: %q", got3)
	}
	buf.Reset()

	// 4. Next plain text frame -> back to incremental mode, no full screen clear.
	frame4 := ansi.CursorHomePosition + "\n\nline 3 updated"
	if _, err := out.Write([]byte(frame4)); err != nil {
		t.Fatal(err)
	}
	got4 := buf.String()
	if strings.Contains(got4, "\x1b[2J") {
		t.Fatalf("expected incremental mode after Sixel cleared: %q", got4)
	}
	if !strings.Contains(got4, "\x1b[3;1H\x1b[2Kline 3 updated") {
		t.Fatalf("expected incremental row update: %q", got4)
	}
}

func TestTerminalOutputIncrementalWhenSixelUntouched(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}

	// Multi-row Sixel spanning rows 2..4 (1-indexed), emitted on row 4 like raster.go.
	sixelRow := "   \x1b7\x1b[2;3H\x1bP0;1q#0;2;0;0;0~\x1b\\\x1b8"
	frame1 := ansi.CursorHomePosition + "header\n   sidebar\n   sidebar\n" + sixelRow + "\ncomposer: a" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame1)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "\x1b[2J") {
		t.Fatalf("expected synchronized clear on initial Sixel frame: %q", buf.String())
	}
	buf.Reset()

	// Typing in the composer (row 5) does not overlap rows 2..4 -> incremental only, no Sixel resend.
	frame2 := ansi.CursorHomePosition + "\n\n\n\ncomposer: ab" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame2)); err != nil {
		t.Fatal(err)
	}
	got2 := buf.String()
	if strings.Contains(got2, "\x1b[2J") || strings.Contains(got2, "\x1bP") {
		t.Fatalf("expected incremental composer update without full clear or Sixel resend: %q", got2)
	}
	if !strings.Contains(got2, "\x1b[5;1H\x1b[2Kcomposer: ab") {
		t.Fatalf("expected incremental update on composer row: %q", got2)
	}
	buf.Reset()

	// Updating row 2 (inside the Sixel's vertical span 2..4) must trigger full synchronized repaint
	// and preserve the latest composer text from the incremental update.
	frame3 := ansi.CursorHomePosition + "\n   sidebar [1]\n\n\n" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame3)); err != nil {
		t.Fatal(err)
	}
	got3 := buf.String()
	if !strings.Contains(got3, "\x1b[?2026h") || !strings.Contains(got3, "\x1b[2J") {
		t.Fatalf("expected synchronized repaint when row inside Sixel span changes: %q", got3)
	}
	if !strings.Contains(got3, "\x1b[2;1H   sidebar [1]") || !strings.Contains(got3, "\x1b[4;1H"+sixelRow) || !strings.Contains(got3, "\x1b[5;1Hcomposer: ab") {
		t.Fatalf("expected updated sidebar, Sixel, and cached composer row in repaint: %q", got3)
	}
}

func TestTerminalOutputShrinkPreservesLastRowAndClearsDroppedSixel(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}

	// Row 4 has a Sixel, row 3 is plain text.
	frame1 := ansi.CursorHomePosition + "r1\nr2\nr3\n\x1bP0;1q#0;2;0;0;0~\x1b\\" + ansi.CursorPosition(0, 4)
	if _, err := out.Write([]byte(frame1)); err != nil {
		t.Fatal(err)
	}
	buf.Reset()

	// Frame shrinks to 3 rows; row 3 is unchanged, so Bubble Tea appends EraseScreenBelow + CursorPosition.
	frame2 := ansi.CursorHomePosition + "\n\n" + ansi.EraseScreenBelow + ansi.CursorPosition(0, 3)
	if _, err := out.Write([]byte(frame2)); err != nil {
		t.Fatal(err)
	}
	got2 := buf.String()
	if !strings.Contains(got2, "\x1b[2J") {
		t.Fatalf("expected full clear when dropped row contained Sixel: %q", got2)
	}
	if !strings.Contains(got2, "\x1b[3;1Hr3") {
		t.Fatalf("expected unchanged last row r3 to be preserved on shrink: %q", got2)
	}
	if strings.Contains(got2, "\x1b[3;1H\x1b[J") {
		t.Fatalf("unexpected EraseScreenBelow leaked into cached row 3: %q", got2)
	}

	// Verify shrinking without Sixel emits EraseScreenBelow after the kept rows without erasing row 2.
	buf.Reset()
	frame3 := ansi.CursorHomePosition + "\n" + ansi.EraseScreenBelow + ansi.CursorPosition(0, 2)
	if _, err := out.Write([]byte(frame3)); err != nil {
		t.Fatal(err)
	}
	got3 := buf.String()
	if strings.Contains(got3, "\x1b[2;1H\x1b[2K") {
		t.Fatalf("unchanged last row should not be erased on shrink: %q", got3)
	}
	if !strings.Contains(got3, "\x1b[3;1H\x1b[J") {
		t.Fatalf("expected leftover rows below shrunk frame to be erased: %q", got3)
	}
}

func TestTerminalOutputReleasesOversizedSixelBackingSlice(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}

	big := "\x1bP0;1q" + strings.Repeat("~", 16*1024) + "\x1b\\"
	if _, err := out.Write([]byte(ansi.CursorHomePosition + "top\n" + big + "\nbottom")); err != nil {
		t.Fatal(err)
	}
	if cap(out.rows[1].data) <= 4096 {
		t.Fatalf("expected large backing slice for Sixel row, got cap=%d", cap(out.rows[1].data))
	}
	if _, err := out.Write([]byte(ansi.CursorHomePosition + "\nshort text\n")); err != nil {
		t.Fatal(err)
	}
	if cap(out.rows[1].data) > 4096 {
		t.Fatalf("expected oversized backing slice to be released, got cap=%d", cap(out.rows[1].data))
	}
}

func TestTerminalOutputVideoFrameReplacement(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}

	makeRow := func(w int, pix string) string {
		return fmt.Sprintf("   \x1b7\x1b[2;3H\x1bP0;1q\"1;1;%d;24#0;2;0;0;0%s\x1b\\\x1b8", w, pix)
	}
	row1 := makeRow(120, "~")
	frame1 := ansi.CursorHomePosition + "header\n   \n   \n" + row1 + "\ncomposer" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame1)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "\x1b[2J") {
		t.Fatalf("expected initial Sixel frame to trigger synchronized clear: %q", buf.String())
	}
	buf.Reset()

	// Next video frame with identical placement & raster dimensions should overwrite in place.
	row2 := makeRow(120, "@")
	frame2 := ansi.CursorHomePosition + "\n\n\n" + row2 + ansi.EraseLineRight + "\n" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame2)); err != nil {
		t.Fatal(err)
	}
	got2 := buf.String()
	wantGraphic := strings.TrimPrefix(row2, "   ")
	if got2 != "\x1b[?7l"+wantGraphic+"\x1b[?7h" {
		t.Fatalf("expected flicker-free in-place video replacement, got %q", got2)
	}
	buf.Reset()

	// Resizing the video raster must fall back to synchronized clear-and-repaint.
	row3 := makeRow(124, "!")
	frame3 := ansi.CursorHomePosition + "\n\n\n" + row3 + "\n" + ansi.CursorPosition(0, 5)
	if _, err := out.Write([]byte(frame3)); err != nil {
		t.Fatal(err)
	}
	got3 := buf.String()
	if !strings.Contains(got3, "\x1b[?2026h") || !strings.Contains(got3, "\x1b[2J") {
		t.Fatalf("expected synchronized repaint on video resize: %q", got3)
	}
}

func TestTerminalOutputMixedVideoAndText(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}
	video := func(pixel string) string {
		return "\x1b7\x1b[2;3H\x1bP0;1q\"1;1;120;24#0;2;0;0;0" + pixel + "\x1b\\\x1b8"
	}
	write := func(rows string) string {
		buf.Reset()
		if _, err := out.Write([]byte(ansi.CursorHomePosition + rows + ansi.CursorPosition(0, 5))); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	write("00:01\n   \n   \n   " + video("~") + "\ninput")
	mixed := write("00:02\n\n\n   " + video("@") + ansi.EraseLineRight + "\ninput x")
	if strings.Contains(mixed, ansi.EraseEntireScreen) || strings.Contains(mixed, "\x1b[4;1H") || !strings.Contains(mixed, video("@")) || !strings.Contains(mixed, "00:02") || !strings.Contains(mixed, "input x") {
		t.Fatalf("unexpected repaint during mixed update: %q", mixed)
	}
	overlap := write("\noverlap\n\n\n")
	if !strings.Contains(overlap, ansi.EraseEntireScreen) || !strings.Contains(overlap, video("@")) || !strings.Contains(overlap, "input x") || strings.Contains(overlap, video("~")) {
		t.Fatal("repaint did not use latest frame", overlap)
	}
}

func TestTerminalOutputSingleRowShrinkAndReset(t *testing.T) {
	var buf bytes.Buffer
	out := &terminalOutput{dst: &buf}
	write := func(frame string) string {
		buf.Reset()
		if _, err := out.Write([]byte(frame)); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	write(ansi.CursorHomePosition + "header\n\x1bP0;1q#0~\x1b\\" + ansi.CursorPosition(0, 2))
	got := write(ansi.CursorHomePosition + ansi.EraseScreenBelow + ansi.CursorPosition(0, 1))
	if !strings.Contains(got, ansi.EraseEntireScreen) || !strings.Contains(got, "header") || strings.Contains(got, "\x1bP") {
		t.Fatal("one-row resize retained image or lost text", got)
	}
	write("\x1b[?1049l")
	if len(out.rows) != 0 || len(out.layouts) != 0 {
		t.Fatal("cached terminal state survived exit")
	}
}
