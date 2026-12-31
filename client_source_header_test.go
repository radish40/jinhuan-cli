package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestSourceHeader(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "chat")
	m.g = 8
	now := time.Now().AddDate(-1, 0, 0)
	msg := message{ID: 10, User: user{Name: "麦麦", Username: "radish40"}, Created: now.Unix(), Body: "正文"}
	for _, source := range []string{"cli", "web", "app"} {
		msg.ClientSource = source
		for _, mine := range []bool{true, false} {
			msg.Mine = mine
			for _, w := range []int{38, 46, 100} {
				lines, links, _ := m.block(msg, w, 20, true)
				head := ansi.Strip(lines[0])
				label := "(" + strings.ToUpper(source) + ")"
				if w == 100 {
					label = "(Love from " + strings.ToUpper(source) + ")"
				}
				if !strings.Contains(head, label) || !strings.HasSuffix(head, now.Format("2006-01-02 15:04")) || ansi.StringWidth(head) > w-1 {
					t.Fatalf("width %d: %q", w, head)
				}
				if links[0][1].Max.X > ansi.StringWidth(strings.Split(head, label)[0]) {
					t.Fatal("label included in mention")
				}
			}
		}
	}
	msg.Mine = false
	for _, change := range []func(*message){
		func(v *message) { v.ClientSource = "" },
		func(v *message) { v.ClientSource = "custom" },
		func(v *message) { v.Deleted = true },
		func(v *message) { v.System = "chat_bot" },
		func(v *message) { v.User.Anon = &struct{}{} },
		func(v *message) { m.g = 1 },
		func(v *message) { m.g = 8; m.dm = &dmThread{PeerID: 42} },
	} {
		v := msg
		change(&v)
		lines, _, _ := m.block(v, 100, 20, false)
		if strings.Contains(ansi.Strip(lines[0]), "(") {
			t.Fatal(lines[0])
		}
	}
}

func TestSourceLabelColors(t *testing.T) {
	oldProfile, oldDark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() { lipgloss.SetColorProfile(oldProfile); lipgloss.SetHasDarkBackground(oldDark) })
	m := newModel(context.Background(), defaultSite, "chat")
	m.g = 8
	msg := message{User: user{Name: "麦麦", Username: "radish40"}, Created: time.Now().Unix(), Body: "测试"}
	for _, dark := range []bool{true, false} {
		lipgloss.SetHasDarkBackground(dark)
		for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.Ascii} {
			lipgloss.SetColorProfile(profile)
			colors := map[string]bool{}
			for _, source := range []string{"cli", "web", "app"} {
				msg.ClientSource = source
				for _, w := range []int{40, 100} {
					lines, _, _ := m.block(msg, w, 20, false)
					label := "(" + strings.ToUpper(source) + ")"
					if w == 100 {
						label = "(Love from " + strings.ToUpper(source) + ")"
					}
					styled := sourceLabels[source](label)
					if !strings.Contains(lines[0], styled) || !strings.Contains(lines[0], authorID(" @radish40")) {
						t.Fatalf("wrong header %q", lines[0])
					}
					if profile == termenv.Ascii && styled != label {
						t.Fatal("unexpected escape sequence")
					}
					colors[strings.Replace(styled, label, "", 1)] = true
				}
			}
			if profile != termenv.Ascii && (len(colors) != 3 || colors[""]) {
				t.Fatalf("indistinct colors %v", colors)
			}
		}
	}
}
