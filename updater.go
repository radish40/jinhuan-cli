package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const project = "radish40/jinhuan-cli"
const maxUpdateSize = 64 << 20

type releaseAsset struct {
	Name, Digest string
	Size         int64
}
type releaseInfo struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []releaseAsset
}
type releaseCheck struct {
	source  *cliRoute
	release *releaseInfo
	err     error
}
type updateDownload struct {
	asset releaseAsset
	data  []byte
	err   error
}
type maintenance struct {
	upgradedFrom, installedPath                  string
	installedAsset                               releaseAsset
	pendingWorkspace                             *handoff
	handedOver, resumed, switching, switchWanted bool
	progress                                     int
	initialHistory                               *update
	next                                         *successor
	announcement                                 bool
	noticeIndex                                  int
	autoDownload, downloading                    bool
	updateError                                  error
	installedTag                                 string
	installFailed                                bool
	release                                      *releaseInfo
	memoryOnly, clearOnExit, installed, checking bool
	checkPanel                                   *panel
	staged                                       *updateDownload
	promptPending                                bool
}

func binaryName() string {
	name := "jinhuan-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

var stableVersion = regexp.MustCompile(`^v[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)

func newer(tag, current string) bool {
	if !stableVersion.MatchString(tag) || !stableVersion.MatchString("v"+current) {
		return false
	}
	parts := strings.Split(current, ".")
	for i, x := range strings.Split(tag[1:], ".") {
		a, _ := strconv.Atoi(x)
		b, _ := strconv.Atoi(parts[i])
		if a != b {
			return a > b
		}
	}
	return false
}
func (r *releaseInfo) asset() (releaseAsset, error) {
	for _, a := range r.Assets {
		if a.Name == binaryName() && a.Size > 0 && a.Size <= maxUpdateSize && strings.HasPrefix(a.Digest, "sha256:") {
			if b, e := hex.DecodeString(a.Digest[7:]); e == nil && len(b) == sha256.Size {
				return a, nil
			}
		}
	}
	return releaseAsset{}, errors.New("此平台没有可校验的更新包")
}

// The chat site's cookies and API endpoints never participate in updates.
func releaseRequest(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "jinhuan-cli/"+version)
	client := http.Client{Transport: releaseTransport(ctx), CheckRedirect: func(r *http.Request, via []*http.Request) error {
		host := r.URL.Hostname()
		if len(via) > 4 || r.URL.Scheme != "https" || !(host == "github.com" || strings.HasSuffix(host, ".githubusercontent.com")) {
			return errors.New("更新地址不受信任")
		}
		return nil
	}}
	resp, e := client.Do(req)
	if e != nil {
		var dns *net.DNSError
		var cert *tls.CertificateVerificationError
		var network net.Error
		reason := "无法连接，请检查网络或代理"
		switch {
		case errors.As(e, &cert):
			reason = "证书验证失败，请检查系统时间和证书"
		case errors.As(e, &dns):
			reason = "域名解析失败，请检查 DNS"
		case strings.Contains(e.Error(), "proxyconnect"):
			reason = "代理连接失败，请检查代理设置"
		case errors.As(e, &network) && network.Timeout():
			reason = "连接超时，请检查网络或代理"
		}
		return nil, fmt.Errorf("%s %s", req.URL.Hostname(), reason)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub 更新请求失败 (%d)", resp.StatusCode)
	}
	return resp.Body, nil
}

const directManifest = "https://github.com/" + project + "/releases/latest/download/update.json"

func checkRelease(parent context.Context, current string) releaseCheck {
	primary := checkManifest(parent, current, "https://api.github.com/repos/"+project+"/releases/latest")
	if primary.err == nil || parent.Err() != nil {
		return primary
	}
	fallback := checkManifest(parent, current, directManifest)
	if fallback.err != nil {
		fallback.err = fmt.Errorf("发布页 %v · 版本接口 %v", fallback.err, primary.err)
	}
	return fallback
}
func checkManifest(parent context.Context, current, endpoint string) releaseCheck {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	body, e := releaseRequest(ctx, endpoint)
	if e != nil {
		return releaseCheck{err: e}
	}
	defer body.Close()
	var r releaseInfo
	if json.NewDecoder(io.LimitReader(body, 2<<20)).Decode(&r) != nil || r.Draft || r.Prerelease || !stableVersion.MatchString(r.Tag) {
		return releaseCheck{err: errors.New("无法验证发布信息")}
	}
	if !newer(r.Tag, current) {
		return releaseCheck{}
	}
	if _, e = r.asset(); e != nil {
		return releaseCheck{err: e}
	}
	return releaseCheck{release: &r}
}
func (r *releaseInfo) download(parent context.Context, current string) updateDownload {
	return r.downloadProgress(parent, current, nil)
}
func (r *releaseInfo) downloadProgress(parent context.Context, current string, send func(tea.Msg)) updateDownload {
	if !newer(r.Tag, current) || r.Prerelease || r.Draft {
		return updateDownload{err: errors.New("版本不适用")}
	}
	a, e := r.asset()
	if e != nil {
		return updateDownload{err: e}
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	body, e := releaseRequest(ctx, "https://github.com/"+project+"/releases/download/"+r.Tag+"/"+a.Name)
	if e != nil {
		return updateDownload{err: e}
	}
	defer body.Close()
	var reader io.Reader = body
	if send != nil {
		var received int64
		last := 0
		reader = io.TeeReader(body, progressWriter(func(p []byte) (int, error) {
			received += int64(len(p))
			n := min(88, int(received*88/a.Size))
			if n > last {
				last = n
				send(upgradeProgress(n))
			}
			return len(p), nil
		}))
	}
	data, e := io.ReadAll(io.LimitReader(reader, a.Size+1))
	if e == nil {
		sum := sha256.Sum256(data)
		e = a.verify(int64(len(data)), sum[:])
	}
	return updateDownload{a, data, e}
}

func (a releaseAsset) verify(n int64, digest []byte) error {
	if n != a.Size || "sha256:"+hex.EncodeToString(digest) != a.Digest {
		return errors.New("更新包校验失败，已保留原版本")
	}
	return nil
}

type progressWriter func([]byte) (int, error)

func (w progressWriter) Write(p []byte) (int, error) { return w(p) }
func replaceBinary(path string, body io.Reader, a releaseAsset) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".jinhuan-update-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, a.Size+1))
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = a.verify(n, hash.Sum(nil)); e != nil {
		return e
	}
	if e = os.Chmod(f.Name(), 0755); e != nil {
		return e
	}
	if runtime.GOOS != "windows" {
		return os.Rename(f.Name(), path)
	}
	// Windows locks the running image until exit. Move it aside first.
	backup := path + ".jinhuan-previous-" + strconv.Itoa(os.Getpid())
	if _, e = os.Lstat(backup); !errors.Is(e, os.ErrNotExist) {
		return errors.New("旧版仍在使用，请关闭其他客户端后重试")
	}
	if e = os.Rename(path, backup); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return errors.Join(e, os.Rename(backup, path))
	}
	return nil
}
func executablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}
func removePrevious() {
	if runtime.GOOS != "windows" {
		return
	}
	path, e := executablePath()
	if e != nil {
		return
	}
	// Older processes may still be waiting for their successors.
	dir := filepath.Dir(path)
	entries, _ := os.ReadDir(dir)
	prefix := filepath.Base(path) + ".jinhuan-previous"
	for _, entry := range entries {
		name := entry.Name()
		if name != prefix {
			suffix, ok := strings.CutPrefix(name, prefix+"-")
			if !ok {
				continue
			}
			if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
				continue
			}
		}
		old := filepath.Join(dir, name)
		if st, e := os.Lstat(old); e == nil && st.Mode().IsRegular() {
			if info, e := buildinfo.ReadFile(old); e == nil && info.Path == "github.com/"+project {
				_ = os.Remove(old)
			}
		}
	}
}
func autoFile() (string, error) {
	dir, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "jinhuan-cli", "automatic-updates"), nil
}
func autoEnabled() bool {
	path, e := autoFile()
	if e != nil {
		return false
	}
	b, e := readRecord(path, 64)
	return errors.Is(e, os.ErrNotExist) || e == nil && string(b) == "enabled"
}
func setAuto(on bool) error {
	path, e := autoFile()
	if e != nil {
		return e
	}
	dir := filepath.Dir(path)
	if e = privateDir(dir); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".automatic-updates-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	value := "disabled"
	if on {
		value = "enabled"
	}
	_, e = f.WriteString(value)
	if e = errors.Join(e, f.Close()); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func (m *model) checkUpdates() tea.Cmd {
	if route(m.ctx).value == blockedMode {
		m.updateError = errProxyLocked
		return nil
	}
	if m.checking || m.downloading || m.installed || m.staged != nil {
		return nil
	}
	m.installFailed = false
	m.status = ""
	m.checking = true
	ctx := m.ctx
	return func() tea.Msg { result := checkRelease(ctx, version); result.source = route(ctx); return result }
}
func (m *model) downloadUpdate() tea.Cmd {
	if m.downloading || m.release == nil || m.installed || m.staged != nil {
		return nil
	}
	m.downloading = true
	m.updateError = nil
	m.installFailed = false
	m.progress = 0
	r, ctx, send := m.release, m.ctx, m.sendUI
	m.refreshUpdatePanel()
	return func() tea.Msg { return r.downloadProgress(ctx, version, send) }
}
func (m *model) finishDownload(v updateDownload) {
	if !m.downloading {
		return
	}
	m.downloading = false
	if v.err != nil {
		m.installFailed = true
		m.updateError = v.err
		m.refreshUpdatePanel()
		return
	}
	m.staged = &v
	m.promptPending = true
	m.refreshUpdatePanel()
}

func (m *model) promptUpdate() {
	if !m.promptPending || m.staged == nil {
		return
	}
	if m.page == nil && !m.typing && m.selection == nil && m.down.action == "" && m.escAt.IsZero() && !m.busyForSwitch() && m.w >= 38 && m.h >= 10 {
		m.updatesMenu()
	}
}

func (m *model) installStaged() tea.Cmd {
	if m.staged == nil {
		return nil
	}
	v := *m.staged
	m.staged = nil
	path, err := executablePath()
	v.err = err
	m.installAt(path, v)
	if !m.installed {
		return nil
	}
	m.switchWanted = true
	return m.trySwitch()
}
func (m *model) installAt(path string, v updateDownload) {
	m.downloading = false
	m.updateError = v.err
	if v.err == nil {
		e := replaceBinary(path, bytes.NewReader(v.data), v.asset)
		m.updateError = e
		if e == nil {
			m.installedPath, m.installedAsset = path, v.asset
			m.installed = true
			m.installedTag = m.release.Tag
			m.release = nil
		}
	}
	m.installFailed = m.updateError != nil
	m.status = m.updateResult()
	m.refreshUpdatePanel()
}
func (m *model) updateResult() string {
	if m.installed {
		return "已安装 " + m.installedTag + " · 等待切换"
	}
	if m.installFailed {
		return "更新失败 · " + m.updateError.Error()
	}
	return ""
}
func (m *model) updatesMenu() tea.Cmd {
	m.checkPanel = m.show("客户端更新 · v" + version)
	var cmd tea.Cmd
	if m.release == nil && m.updateError == nil {
		cmd = m.checkUpdates()
	}
	m.refreshUpdatePanel()
	return cmd
}
func (m *model) refreshUpdatePanel() {
	p := m.checkPanel
	if p == nil {
		return
	}
	p.rows = nil
	p.info = ""
	p.pick, p.top = 0, 0
	p.title = "客户端更新 · v" + version
	p.compact = false
	showNotes := func() tea.Cmd { m.showText("更新公告 · v"+version, m.announcementText()); return nil }
	if m.downloading || m.checking {
		if m.downloading {
			p.info = "正在下载并校验，可返回聊天"
		} else {
			p.info = "正在检查 GitHub…"
		}
		p.add("返回", m.backPanel)
		p.add("查看本版更新公告", showNotes)
		return
	}
	if m.updateError != nil && !m.installed {
		p.info = "检查失败 · " + m.updateError.Error()
		if m.installFailed {
			p.info = m.updateResult()
		}
		m.detailRows(p, p.info)
		p.info = ""
		p.add("复制浏览器下载地址", func() tea.Cmd {
			return m.copyText("https://github.com/" + project + "/releases/latest/download/" + binaryName())
		})
	}
	switch {
	case m.installed:
		p.info = m.updateResult()
		if m.updateError != nil {
			p.info = "无法启动新版，旧版仍可使用"
		}
		p.add("切换至 "+m.installedTag, func() tea.Cmd { m.switchWanted = true; return m.trySwitch() })
		p.add("返回", m.backPanel)
	case m.staged != nil:
		if m.page == p {
			m.promptPending = false
		}
		p.title = "新版已就绪 · " + m.release.Tag
		p.compact = true
		p.info = "已下载并校验 · 当前 v" + version
		p.add("稍后更新", m.backPanel)
		p.add("立即更新至 "+m.release.Tag, m.installStaged)
	case m.release != nil:
		p.add("下载并校验 "+m.release.Tag, m.downloadUpdate)
	case m.updateError == nil:
		p.add("已是最新稳定版", nil)
	}
	if !m.installed && m.staged == nil {
		p.add("重新检查", func() tea.Cmd { cmd := m.checkUpdates(); m.refreshUpdatePanel(); return cmd })
	}
	p.add("查看本版更新公告", showNotes)
	label := "开启自动下载"
	if m.autoDownload {
		label = "关闭自动下载"
	}
	p.add(label, func() tea.Cmd {
		return m.confirm(label+"？", func() tea.Cmd {
			if e := setAuto(!m.autoDownload); e != nil {
				return m.report(e)
			}
			m.autoDownload = !m.autoDownload
			m.page = p
			if m.autoDownload && m.release != nil && m.staged == nil {
				return m.downloadUpdate()
			}
			m.refreshUpdatePanel()
			return nil
		})
	})
	if m.staged == nil {
		m.detailRows(p, "GitHub · "+project+"\n启动时检查稳定版。下载并校验后，确认才会安装并切换。")
	}
}
