package main

import (
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReactionRows(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	msg := message{ID: 10, Body: "测试消息", Reactions: []reaction{
		{Emoji: "❤️", Count: 2, Who: []user{{Name: "小明"}, {Username: "lafish"}}},
		{Emoji: "paiju:kick", Count: 1, Mine: true, Who: []user{{Name: "小林"}}}},
		Boosts: []boost{{Name: "小雨", Username: "rain", Text: "达咩"}}}
	for _, mine := range []bool{true, false} {
		msg.Mine = mine
		for _, w := range []int{38, 62, 110} {
			rows, targets, _ := m.block(msg, w, 24, false)
			frame := ansi.Strip(strings.Join(rows, "\n"))
			for _, part := range []string{"[❤️] 小明、lafish", "[✓ 踢] 小林", "小雨 · 达咩"} {
				if !strings.Contains(frame, part) {
					t.Fatal(frame)
				}
			}
			for i, row := range rows {
				if ansi.StringWidth(row) > w-1 || strings.Contains(row, "谁回应了") {
					t.Fatal(row)
				}
				for _, hit := range targets[i] {
					if strings.HasPrefix(hit.action, "rx:") {
						badge := ansi.Cut(row, hit.Min.X, hit.Max.X)
						if !strings.HasSuffix(ansi.Strip(badge), "]") {
							t.Fatal("hitbox extends into name", badge)
						}
					}
				}
			}
		}
	}
}
func TestReactionFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != msgPath(8)+"/reactions" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"items":[{"emoji":"❤️","name":"甲"},{"emoji":"👍","name":"匿名旅客"},{"emoji":"❤️","name":"乙"},{"emoji":"❤️","name":"丙"},{"emoji":"❤️","name":"丁"}]}`)
	}))
	defer server.Close()
	m := newModel(context.Background(), server.URL, "chat")
	m.s = newNativeSession(m.ctx, server.URL)
	defer m.s.close()
	m.g = 1
	r := m.room()
	partial := func() message {
		return message{ID: 8, Reactions: []reaction{
			{Emoji: "❤️", Count: 4, Who: []user{{Name: "甲"}, {Name: "乙"}, {Name: "丙"}}},
			{Emoji: "👍", Count: 1}}}
	}
	r.messages = []message{partial()}
	cmd := m.loadResponders()
	if cmd == nil || m.loadResponders() != nil {
		t.Fatal("request not deduplicated")
	}
	m.g = 2
	m.room().messages = []message{{ID: 8, Body: "另一个群"}}
	m.Update(cmd())
	if len(m.room().messages[0].Reactions) != 0 {
		t.Fatal("cross-room result")
	}
	m.g = 1
	if m.loadResponders() != nil {
		t.Fatal("reloaded complete names")
	}
	rows, _, _ := m.block(r.messages[0], 80, 25, false)
	frame := ansi.Strip(strings.Join(rows, "\n"))
	if !strings.Contains(frame, "[❤️] 甲、乙、丙、丁") || !strings.Contains(frame, "[👍] 匿名旅客") {
		t.Fatal(frame)
	}
	r.messages = []message{partial()}
	cmd = m.loadResponders()
	r.merge([]message{{ID: 8, Deleted: true}})
	m.Update(cmd())
	if len(r.messages[0].Reactions) > 0 {
		t.Fatal("stale names after delete")
	}
}
func TestFocusedChinesePlaceholder(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.typing = true
	for _, w := range []int{38, 74, 127} {
		m.w = w
		m.input.Width = w - 7
		row := m.draftRows()[0]
		if strings.ContainsRune(row, 0) || ansi.Strip(row) != "  › 写点什么…" || m.input.Value() != "" {
			t.Fatalf("%q", row)
		}
	}
}
