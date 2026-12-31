package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/sixel"
)

func TestResizeAndMenu(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.input.SetValue(strings.Repeat("未发的草稿🙂", 35))
	file, err := preparePaste(dusk)
	if err != nil {
		t.Fatal(err)
	}
	m.room().file = file
	for _, c := range []cellSize{{}, {10, 20}} {
		m.cell = c
		for i := range 100 {
			w, h := i*37%179, i*29%54
			if i%10 == 0 {
				w, h = 0, 0
			}
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			m.menu = i%5 == 2
			m.zoom = i%5 == 3
			m.help = i%5 == 4
			m.room().selected = 119448
			m.scroll = i % 15
			view := m.View()
			if strings.ContainsRune(view, 0) {
				t.Fatal("unresolved marker")
			}
			if w >= 38 && h >= 10 {
				rows := strings.Split(view, "\n")
				if len(rows) != h {
					t.Fatal(w, h, len(rows))
				}
				for _, row := range rows {
					if ansi.StringWidth(row) > w {
						t.Fatalf("overflow %dx%d", w, h)
					}
				}
			}
		}
	}
	m.menu = false
	m.zoom = false
	m.help = false
	m.scroll = 0
	m.room().selected = 0
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 38})
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	if s := m.View(); strings.Count(s, "选择群聊") != 1 || !strings.Contains(s, "分享三张风景画") {
		t.Fatal("group picker should preserve chat above it")
	}
	m.key(tea.KeyMsg{Type: tea.KeyDown})
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.room().file != nil || m.input.Value() != "" {
		t.Fatal("draft crossed rooms")
	}
	m.change(0)
	if m.room().file != file || m.input.Value() == "" {
		t.Fatal("draft lost")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	if m.room().file != nil || m.input.Value() == "" {
		t.Fatal("cancel must keep text")
	}
}

func TestPasteAndSend(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.input.SetValue("配文")
	file, err := preparePaste(dusk)
	if err != nil {
		t.Fatal(err)
	}
	m.Update(pasteResult{file: file})
	if len(m.room().messages) != 4 || !strings.Contains(m.View(), "待发送图片") {
		t.Fatal("should stage the image")
	}
	m.Update(m.submit()())
	sent := m.room().messages[4]
	if sent.Body != "配文" || len(sent.Media) != 1 || m.room().file != nil {
		t.Fatal("image/caption not sent")
	}
	// A 2x1, 32-bit Windows CF_DIB with unused alpha bytes.
	dib := make([]byte, 48)
	for i, v := range []uint32{40, 2, 1, 0x200001} {
		binary.LittleEndian.PutUint32(dib[4*i:], v)
	}
	dib[42] = 255
	dib[45] = 255
	png, err := dibPNG(dib)
	if err != nil {
		t.Fatal(err)
	}
	p, err := preparePaste(png)
	if err != nil || p.width != 2 || p.height != 1 {
		t.Fatal("DIB conversion", err)
	}
	if c := color.NRGBAModel.Convert(p.thumb.img.At(0, 0)).(color.NRGBA); c.R != 255 || c.A != 255 {
		t.Fatal("transparent screenshot", c)
	}
}
func TestSixel(t *testing.T) {
	c := capabilities("\x1b[6;20;10t\x1b[?62;4;9;22c", false)
	if c != (cellSize{10, 20}) || capabilities("\x1b[?62;14c", false).w != 0 {
		t.Fatal("wrong capabilities")
	}
	m := newModel(context.Background(), defaultSite, "demo")
	m.cell = c
	m.Update(tea.WindowSizeMsg{Width: 106, Height: 35})
	view := m.View()
	if !strings.Contains(view, "\x1bP0;1q") || strings.Contains(view, "我的群聊") {
		t.Fatal("expected inline raster without sidebar")
	}
	r := m.cache["/img/demo"].hd
	data := strings.TrimSuffix(strings.TrimPrefix(r.encoded, "\x1bP0;1q"), "\x1b\\")
	im, err := new(sixel.Decoder).Decode(strings.NewReader(data))
	if err != nil || im.Bounds().Size() != image.Pt(168, 90) {
		t.Fatal(err, im.Bounds())
	}
	m.key(letter("t"))
	m.View()
	if m.cache["/img/demo"].hd.cols >= r.cols {
		t.Fatal("compact preview not smaller")
	}
}
func TestAbsoluteRows(t *testing.T) {
	diff := []byte(ansi.CursorHomePosition + "\r名字\r\n\n正文\r\n" + ansi.CursorPosition(0, 4))
	result := new(terminalOutput).absoluteRows(diff)
	for _, i := range []int{1, 3} {
		if !bytes.Contains(result, []byte(fmt.Sprintf("\x1b[%d;1H\x1b[2K", i))) {
			t.Fatal("missing cleared row", i)
		}
	}
	if bytes.ContainsAny(result, "\r\n") || bytes.Contains(result, []byte("\x1b[2;1H")) {
		t.Fatal("unexpected cursor drift")
	}
}

func letter(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func TestLetterShortcuts(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	for _, k := range []string{"g", "2", "i", "y", "g", "v", "t", "q", "1"} {
		m.key(letter(k))
	}
	if m.g != 2 || m.input.Value() != "ygvtq1" || m.zoom || m.menu || m.pasting {
		t.Fatal("shortcut fired during input")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	m.key(letter("g"))
	m.key(letter("1"))
	m.key(letter("v"))
	if !m.zoom || !strings.Contains(m.View(), "#119448") {
		t.Fatal("letter preview failed")
	}
	m.key(letter("v"))
	m.key(letter("t"))
	if m.zoom || m.size != 1 {
		t.Fatal("size shortcut failed")
	}
}

func TestCompactComposer(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	for _, size := range [][2]int{{38, 10}, {70, 35}, {120, 18}, {92, 27}, {91, 28}, {120, 36}} {
		w, h := size[0], size[1]
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m.typing = false
		m.input.Reset()
		m.room().reply = 0
		m.status = ""
		view := ansi.Strip(m.View())
		wantRows := h - 2 - m.draftHeight()
		if h >= 16 {
			wantRows--
		}
		if m.compact() && (len(m.hits) != wantRows || strings.Contains(view, "帮助") || strings.Contains(view, "消息流")) {
			t.Fatal(size, view)
		}
		clickAt(m, image.Pt(4, m.inputRow()))
		m.key(letter("草稿"))
		m.room().reply = 119448
		view = ansi.Strip(m.View())
		if !m.typing || !strings.Contains(strings.Split(view, "\n")[m.inputRow()], "草稿") || !strings.Contains(view, "回复 小屿") || strings.Contains(view, "Ctrl+V") || strings.Contains(view, "Enter 发送") {
			t.Fatal(size, view)
		}
		m.status = "发送失败"
		if !strings.Contains(m.View(), m.status) {
			t.Fatal("missing error")
		}
		if cmd := clickAt(m, findButton(t, m, "send", 0, 0)); cmd == nil {
			t.Fatal("send")
		} else {
			m.Update(cmd())
		}
	}
}

func TestClickableMenusAndBounds(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "start")
	press := func(x, y int) {
		m.View()
		m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: x, Y: y})
		m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease, X: x, Y: y})
	}
	press((m.w-54)/2+2, (m.h-15)/2+6)
	if m.mode != "demo" {
		t.Fatal("demo button")
	}
	for _, wh := range [][2]int{{38, 10}, {90, 28}, {135, 40}} {
		m.Update(tea.WindowSizeMsg{Width: wh[0], Height: wh[1]})
		m.menu = true
		_, n := m.menuPage()
		top := m.groupMenuTop(n) + 2
		first := m.g
		press(0, top+1)
		if first != m.g {
			t.Fatal("outside menu changed group")
		}
		m.menu = true
		press(m.w/2, top+1)
		if m.menu || m.g != m.groups[1].ID {
			t.Fatal("group row")
		}
		ran := false
		m.confirm("确认操作", func() tea.Cmd { ran = true; return nil })
		press(m.w-3, m.panelTop()+3)
		press(1, m.panelTop())
		if ran || m.page == nil {
			t.Fatal("empty space activated a button")
		}
		press(3, m.panelTop()+3)
		if !ran {
			t.Fatal("confirmation missed")
		}
		press(m.w-5, m.panelTop())
		if m.page != nil {
			t.Fatal("return button missed")
		}
	}
}

func TestLatestPreservesDraft(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	for _, w := range []int{38, 75, 110} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 18})
		m.room().selected = 119448
		m.input.SetValue("未发送")
		m.room().reply = 119447
		f, _ := preparePaste(dusk)
		m.room().file = f
		if !strings.Contains(m.View(), "[回到底部]") {
			t.Fatal(w, m.View())
		}
		latest := findButton(t, m, "latest", 0, 0)
		send := findButton(t, m, "send", 0, 0)
		latest.X += ansi.StringWidth("[回到底部]") - 1
		if latest.X >= send.X {
			t.Fatal("overlapping buttons")
		}
		clickAt(m, latest)
		if m.room().selected != 0 || m.input.Value() != "未发送" || m.sending || m.room().reply != 119447 || m.room().file != f {
			t.Fatal("latest changed draft")
		}
	}
}

// Exercise the real Sixel renderer and the changed-row format used by Bubble Tea.
func TestVideoFrameReplacement(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.cell = cellSize{11, 23}
	m.w, m.h = 92, 36
	m.s = &session{}
	pic := media{U: "/img/demo", K: "v", V: "/img/movie"}
	m.room().messages = []message{{ID: 1, Media: []media{pic}, ReplyCount: 2}}
	m.player = &player{inline: &target{id: 1}, url: pic.V, ready: true}
	var output terminalOutput
	previous := make([]string, m.h)
	render := func(width int, red uint8) (string, string) {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, width, 330))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i] = red
			img.Pix[i+3] = 255
		}
		m.player.picture = &picture{img: img}
		lines := strings.Split(m.View(), "\n")
		var diff strings.Builder
		diff.WriteString(ansi.CursorHomePosition)
		var graphic string
		for i, row := range lines {
			if row != previous[i] {
				if start := strings.Index(row, "\x1b7\x1b["); start >= 0 {
					graphic = row[start:]
				}
				diff.WriteString(row + ansi.EraseLineRight + "\r")
			}
			if i < len(lines)-1 {
				diff.WriteByte('\n')
			}
		}
		diff.WriteString(ansi.CursorPosition(0, len(lines)))
		previous = lines
		if graphic == "" {
			t.Fatal("no new video pixels")
		}
		return string(output.absoluteRows([]byte(diff.String()))), graphic
	}
	first, _ := render(296, 12)
	if !strings.Contains(first, ansi.EraseEntireScreen) {
		t.Fatal("initial paint must clear old content")
	}
	for i := 1; i <= 10; i++ {
		out, pixels := render(296, uint8(20*i))
		if out != "\x1b[?7l"+pixels+"\x1b[?7h" {
			t.Fatalf("frame %d cleared or rewrote the bottom row: %.100q", i, out)
		}
	}
	// Even a one-pixel resize within the same terminal cell needs cleanup.
	resized, _ := render(298, 42)
	if !strings.Contains(resized, ansi.EraseEntireScreen) {
		t.Fatal("stale pixels on resize")
	}
	output.absoluteRows([]byte(ansi.EraseEntireScreen))
	reset, _ := render(298, 90)
	if !strings.Contains(reset, ansi.EraseEntireScreen) {
		t.Fatal("screen reset was ignored")
	}
}
