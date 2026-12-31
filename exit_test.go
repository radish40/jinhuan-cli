package main

import (
	"context"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionRecovery(t *testing.T) {
	base := t.TempDir()
	makeSession := func() *sessionDir {
		d, e := newSessionDir(base)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(d.path, "fixture"), []byte("temporary"), 0600); e != nil {
			t.Fatal(e)
		}
		return d
	}
	live, abandoned := makeSession(), makeSession()
	defer live.close()
	abandoned.lock.Close()
	unknown := filepath.Join(base, "session-111111", "data")
	if e := os.MkdirAll(unknown, 0700); e != nil {
		t.Fatal(e)
	}
	foreign := t.TempDir()
	_ = os.Symlink(foreign, filepath.Join(abandoned.path, "link"))
	_ = os.Symlink(filepath.Dir(live.path), filepath.Join(base, "session-999999"))
	cleanSessions(base)
	if _, e := os.Stat(abandoned.path); !os.IsNotExist(e) {
		t.Fatal("stale data remains", e)
	}
	for _, path := range []string{unknown, foreign, filepath.Join(live.path, "fixture")} {
		if _, e := os.Stat(path); e != nil {
			t.Fatal(e)
		}
	}
	live.close()
	if _, e := os.Stat(live.path); !os.IsNotExist(e) {
		t.Fatal("active data was not removed on exit")
	}
}
func TestExitButton(t *testing.T) {
	for _, w := range []int{38, 52, 110} {
		m := newModel(context.Background(), defaultSite, "demo")
		m.w = w
		m.input.SetValue("草稿")
		m.View()
		clickAt(m, findButton(t, m, "quit", 0, 0))
		if m.page == nil || m.clearOnExit {
			t.Fatal("missing exit confirmation")
		}
		choose(t, m, "取消")
		if m.input.Value() != "草稿" || m.page != nil {
			t.Fatal("cancel dropped draft")
		}
		m.openSlash("/quit")
		m.slashKey(tea.KeyMsg{Type: tea.KeyEnter})
		if m.page == nil || m.page.rows[1].label != "确认退出" || m.clearOnExit {
			t.Fatal("wrong action")
		}
	}
}
func TestCredentialDisplay(t *testing.T) {
	testLocalDir(t)
	for name, want := range map[string]string{"abc": "****", "小青": "****", "hello@example.com": "h***o@***", "一二三四": "一***四"} {
		if maskedAccount(name) != want {
			t.Fatal(name)
		}
	}
	m := newModel(context.Background(), defaultSite, "start")
	m.w, m.h = 38, 10
	expect := func(want string) {
		frame := ansi.Strip(m.View())
		if !strings.Contains(frame, want) || strings.Contains(frame, "person") || strings.Contains(frame, "example.org") || strings.Contains(frame, "secret") || strings.Contains(frame, "✓") {
			t.Fatal(frame)
		}
	}
	expect("账密未保存")
	if err := saveLogin(m.site, loginPair{"person@example.org", "secret"}); err != nil {
		t.Fatal(err)
	}
	expect("账密已保存")
	m.key(letter("6"))
	expect("已存账密本次不读写")
	m.key(letter("1"))
	expect("账密不读取、不保存")
	if m.useSaved || m.loginValue() != "" {
		t.Fatal("temporary mode loaded credentials")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	m.key(letter("6"))
	m.key(letter("1"))
	expect("p***n@***")
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	expect("********")
	m.key(tea.KeyMsg{Type: tea.KeyLeft})
	expect("********")
	m.key(letter("x"))
	if m.loginValue() != "x" {
		t.Fatal("password edit must replace")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	m.key(letter("1"))
	m.key(letter("z"))
	if m.loginValue() != "z" || m.rememberLogin {
		t.Fatal("account edit must clear prefill")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.loginValue() != "" {
		t.Fatal("password reused")
	}
}
