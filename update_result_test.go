package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type manifestTransport func(*http.Request) (*http.Response, error)

func (f manifestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDirectUpdateFallback(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	body := "new"
	manifest := fmt.Sprintf(`{"tag_name":"v9.9.9","assets":[{"name":"%s","size":3,"digest":"sha256:%x"}]}`, binaryName(), sha256.Sum256([]byte(body)))
	for _, broken := range []bool{true, false} {
		http.DefaultTransport = manifestTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "api.github.com" {
				return nil, context.DeadlineExceeded
			}
			content := body
			if req.URL.String() == directManifest {
				content = manifest
			} else if req.URL.String() != "https://github.com/"+project+"/releases/download/v9.9.9/"+binaryName() {
				t.Fatal(req.URL)
			}
			if broken && content == body {
				content = "bad"
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(content))}, nil
		})
		m := newModel(context.Background(), defaultSite, "demo")
		v := checkRelease(m.ctx, version)
		if v.err != nil || v.release == nil {
			t.Fatal(v.err)
		}
		m.Update(v)
		m.updatesMenu()
		d := m.downloadUpdate()().(updateDownload)
		if !strings.Contains(m.View(), "正在下载") {
			t.Fatal(m.View())
		}
		m.backPanel()
		path := filepath.Join(t.TempDir(), binaryName())
		if err := os.WriteFile(path, []byte("old"), 0700); err != nil {
			t.Fatal(err)
		}
		m.installAt(path, d)
		b, _ := os.ReadFile(path)
		if broken {
			if !strings.Contains(m.View(), "更新失败") || string(b) != "old" {
				t.Fatal(m.View())
			}
			m.updatesMenu()
			if !strings.Contains(m.View(), "校验失败") {
				t.Fatal(m.View())
			}
		} else {
			if !strings.Contains(m.View(), "切换") || string(b) != "new" {
				t.Fatal(m.View())
			}
			m.updatesMenu()
			m.key(tea.KeyMsg{Type: tea.KeyDown})
			if !strings.Contains(m.View(), "切换") || !strings.Contains(m.View(), "v9.9.9") {
				t.Fatal(m.View())
			}
		}
	}
}
func TestUpdateHelpers(t *testing.T) {
	if macProxyAddress("  HTTPSProxy : localhost\n  HTTPSPort : 7890\n  HTTPSEnable : 1") != "localhost:7890" || windowsProxyAddress("http=a:80;https=localhost:7890") != "localhost:7890" {
		t.Fatal("proxy config")
	}
	m := newModel(context.Background(), defaultSite, "start")
	m.release = &releaseInfo{Tag: "v2.0.0"}
	m.updatesMenu()
	m.downloadUpdate()
	m.Update(updateDownload{err: errors.New("连接超时")})
	if !strings.Contains(m.View(), "连接超时") || strings.Contains(m.View(), "正在下载") {
		t.Fatal(m.View())
	}
}
func TestPublishedDirect(t *testing.T) {
	if os.Getenv("JH_VERIFY_RELEASE") != "1" {
		t.Skip()
	}
	v := checkManifest(context.Background(), "0.0.0", directManifest)
	if v.err != nil || v.release == nil || v.release.Tag != "v"+version {
		t.Fatal(v.err, v.release)
	}
	d := v.release.download(context.Background(), "0.0.0")
	if d.err != nil {
		t.Fatal(d.err)
	}
	if err := replaceBinary(filepath.Join(t.TempDir(), binaryName()), strings.NewReader(string(d.data)), d.asset); err != nil {
		t.Fatal(err)
	}
	t.Log(v.release.Tag, d.asset.Digest)
}

func TestAutomaticUpdatePrompt(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	const tag = "v0.99.99"
	body := "new"
	count := 0
	http.DefaultTransport = manifestTransport(func(req *http.Request) (*http.Response, error) {
		count++
		if !strings.HasSuffix(req.URL.Path, "/"+tag+"/"+binaryName()) {
			t.Fatal(req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	a := releaseAsset{Name: binaryName(), Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body)))}
	check := releaseCheck{release: &releaseInfo{Tag: tag, Assets: []releaseAsset{a}}}
	for _, mode := range []string{"start", "demo"} {
		m := newModel(context.Background(), defaultSite, mode)
		m.autoDownload = true
		m.Update(releaseCheck{})
		if m.page != nil || m.downloading {
			t.Fatal("prompt without update")
		}
		before := count
		_, download := m.Update(check)
		if download == nil || !m.downloading || m.page != nil {
			t.Fatal("not in background")
		}
		m.Update(download())
		if m.page == nil || m.staged == nil || m.installed || m.switchWanted || !strings.Contains(m.View(), "立即更新至 "+tag) {
			t.Fatal(m.View())
		}
		choose(t, m, "稍后更新")
		saved := m.staged
		key := "updateClient"
		if mode == "start" {
			key = "4"
		}
		for _, w := range []int{38, 46, 54, 90} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
			m.Update(check)
			if m.page != nil || !strings.Contains(m.View(), tag) {
				t.Fatal(m.View())
			}
			pt := findButton(t, m, key, 0, 0)
			for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: pt.X, Y: pt.Y})
			}
			if m.page == nil || !strings.Contains(m.View(), "立即更新至 "+tag) || m.staged != saved || m.downloadUpdate() != nil || m.checkUpdates() != nil {
				t.Fatal(m.View())
			}
			m.key(tea.KeyMsg{Type: tea.KeyEsc})
		}
		if m.page != nil || count != before+1 || m.installed {
			t.Fatal("unexpected repeat")
		}
	}
	m := newModel(context.Background(), defaultSite, "demo")
	m.autoDownload = true
	body = "bad"
	_, download := m.Update(check)
	m.Update(download())
	if !m.installFailed || m.staged != nil || m.page != nil || !strings.Contains(m.updateError.Error(), "校验失败") {
		t.Fatal(m.View())
	}
	body = "new"
	m.typing = true
	m.input.SetValue("草稿")
	m.Update(m.downloadUpdate()())
	if m.page != nil || !m.promptPending || m.installFailed {
		t.Fatal(m.View())
	}
	m.typing = false
	m.player = &player{}
	m.Update(upgradeProgress(1))
	if m.page != nil {
		t.Fatal("interrupted playback")
	}
	m.player = nil
	m.Update(upgradeProgress(1))
	if m.page == nil || m.input.Value() != "草稿" || m.promptPending {
		t.Fatal(m.View())
	}
}
