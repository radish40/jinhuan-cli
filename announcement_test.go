package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestMessageLocalDates(t *testing.T) {
	zone := time.FixedZone("local", 8*3600)
	now := time.Date(2026, 12, 30, 0, 2, 0, 0, zone)
	for _, tc := range []struct {
		when time.Time
		want string
	}{
		{now.Add(-time.Minute), "00:01"},
		{now.Add(-3 * time.Minute), "12-29 23:59"},
		{now.AddDate(-1, 0, 0), "2025-12-30 00:02"},
	} {
		if got := messageTime(tc.when.UTC(), now); got != tc.want {
			t.Fatal(got)
		}
	}
}

func TestUpdateAnnouncement(t *testing.T) {
	dir := testLocalDir(t)
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(noticePath(), []byte("0.17.0"), 0600); e != nil {
		t.Fatal(e)
	}
	if needsAnnouncement("demo") || !needsAnnouncement("name") {
		t.Fatal("wrong startup mode")
	}
	m := newModel(context.Background(), defaultSite, "start")
	m.announcement = needsAnnouncement(m.mode)
	m.w, m.h = 38, 10
	frame := ansi.Strip(m.View())
	for _, note := range releaseNotes {
		if !strings.Contains(frame, note) {
			t.Fatal(frame)
		}
	}
	p := findButton(t, m, "acknowledge", 0, 0)
	for _, a := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
		m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: a, X: p.X, Y: p.Y})
	}
	if m.announcement || needsAnnouncement("start") || m.mode != "start" {
		t.Fatal(m.View())
	}
	m.checking = true
	m.updatesMenu()
	choose(t, m, "查看本版更新公告")
	if !strings.Contains(m.View(), releaseNotes[0]) {
		t.Fatal(m.View())
	}
	if e := clearFiles(dir); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(noticePath()); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}

func TestReleaseHistory(t *testing.T) {
	if len(upgradeNotes("0.20.14", version)) != 1 {
		t.Fatal("retrospective leaked into subsequent release")
	}

	m := newModel(context.Background(), defaultSite, "start")
	m.announcement = true
	m.w, m.h = 38, 10
	m.upgradedFrom = "0.12.2"
	pages := m.notes()
	if len(pages) != 38 {
		t.Fatal(len(pages))
	}
	for i, page := range pages {
		frame := ansi.Strip(m.View())
		for _, s := range page {
			if !strings.Contains(frame, s) {
				t.Errorf("missing %q in %s", s, frame)
			}
		}
		if !strings.Contains(frame, "[下页]") || strings.Contains(frame, "…") {
			t.Errorf("clipped %s", frame)
		}
		if i < len(pages)-1 {
			p := findButton(t, m, "nextNotice", 0, 0)
			for _, a := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: a, X: p.X, Y: p.Y})
			}
		}
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if m.noticeIndex != len(pages)-1 {
		t.Fatal(m.noticeIndex)
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.noticeIndex != len(pages)-3 || !strings.Contains(m.announcementText(), "v0.13.0") {
		t.Fatal(m.noticeIndex)
	}
}
