package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/zalando/go-keyring"
)

func TestLoginConsent(t *testing.T) {
	dir := testLocalDir(t)
	m := newModel(context.Background(), defaultSite, "name")
	m.w, m.h = 38, 10
	m.loadLogin()
	if m.rememberLogin || !strings.Contains(m.View(), "账密不保存") {
		t.Fatal("must be opt-in")
	}
	clickAt(m, findButton(t, m, "rememberLogin", 0, 0))
	if !m.rememberLogin {
		t.Fatal("click failed")
	}
	path, _ := loginPath(defaultSite)
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("saved before login")
	}
	pair := loginPair{"someone", "private-password"}
	if e := saveLogin(defaultSite, pair); e != nil {
		t.Fatal(e)
	}
	if data, e := os.ReadFile(path); e != nil || len(data) != 0 {
		t.Fatal("marker must be empty")
	}
	for _, site := range []string{"https://elsewhere.invalid", defaultSite} {
		other := newModel(context.Background(), site, "name")
		other.memoryOnly = site == defaultSite
		other.loadLogin()
		if other.rememberLogin || other.input.Value() != "" {
			t.Fatal("wrong scope")
		}
	}
	m.loadLogin()
	if m.loginValue() != pair.Name || m.input.Value() != "" || strings.Contains(m.View(), pair.Name) {
		t.Fatal("missing login")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.loginValue() != pair.Password || m.input.Value() != "" || !strings.Contains(m.View(), "********") || strings.Contains(m.View(), pair.Password) {
		t.Fatal("incorrect masked password")
	}
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	check := func() {
		if _, err := keyring.Get(keyService, filepath.Base(path)); !errors.Is(err, keyring.ErrNotFound) {
			t.Fatal("credential remains")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("marker remains")
		}
	}
	check()
	if m.input.Value() != "" || m.rememberLogin {
		t.Fatal("not reset")
	}
	if err := saveLogin(defaultSite, pair); err != nil {
		t.Fatal(err)
	}
	m.mode = "name"
	m.loadLogin()
	m.input.SetValue("other")
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "" || m.rememberLogin {
		t.Fatal("password reused for another account")
	}
	if e := clearLocal(dir); e != nil {
		t.Fatal(e)
	}
	check()
}

func TestLocalPasswordOptIn(t *testing.T) {
	testLocalDir(t)
	site := os.Getenv("JH_TEST_PEER_SITE")
	if !strings.HasPrefix(site, "http://127.0.0.1:") || site != os.Getenv("JH_TEST_NATIVE_SITE") {
		t.Skip("requires isolated site")
	}
	for _, tc := range []struct{ save, valid bool }{{true, false}, {false, true}, {true, true}} {
		m := newModel(context.Background(), site, "name")
		m.input.SetValue("testuser")
		if tc.save {
			m.key(tea.KeyMsg{Type: tea.KeyTab})
		}
		m.key(tea.KeyMsg{Type: tea.KeyEnter})
		m.input.SetValue("bad-pass")
		if tc.valid {
			m.input.SetValue("demo-local-pass")
		}
		c := m.key(tea.KeyMsg{Type: tea.KeyEnter})().(connected)
		if c.s != nil {
			c.s.close()
		}
		if (c.err == nil) != tc.valid {
			t.Fatal("login result", c.err)
		}
		n := newModel(context.Background(), site, "name")
		n.loadLogin()
		if n.rememberLogin != (tc.valid && tc.save) {
			t.Fatal("wrong consent")
		}
		if n.useSaved {
			n.key(tea.KeyMsg{Type: tea.KeyEnter})
			c := n.key(tea.KeyMsg{Type: tea.KeyEnter})().(connected)
			if c.err != nil {
				t.Fatal("saved login failed", c.err)
			}
			c.s.close()
		}
	}
}

func TestLoginVaultUnavailable(t *testing.T) {
	dir := testLocalDir(t)
	keyring.MockInitWithError(errors.New("locked"))
	if saveLogin(defaultSite, loginPair{"account", "secret"}) == nil {
		t.Fatal("reported success with locked keyring")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) > 0 {
		t.Fatal("unexpected file after save failure", err)
	}
}
