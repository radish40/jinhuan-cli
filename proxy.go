package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	cd "github.com/chromedp/chromedp"
)

const proxyFile = "proxy.json.enc"
const directMode = "direct"
const blockedMode = "unavailable"

var errProxy = errors.New("请输入 HTTP 或 SOCKS5 地址和端口")
var errProxyLocked = errors.New("无法读取代理，请按 7 重新设置")

func parseProxy(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 1024 || raw == "" || strings.ContainsAny(raw, "?#;\\,") {
		return "", errProxy
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "socks5") || u.User != nil || u.Hostname() == "" || u.Path != "" && u.Path != "/" {
		return "", errProxy
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return "", errProxy
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		for _, c := range host {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
				return "", errProxy
			}
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func proxyPath() (string, error) {
	dir, e := os.UserConfigDir()
	return filepath.Join(dir, "jinhuan-cli", proxyFile), e
}
func readProxy() string {
	path, e := proxyPath()
	if e != nil {
		return blockedMode
	}
	b, e := readRecord(path, 4096)
	if errors.Is(e, os.ErrNotExist) {
		return ""
	}
	if e != nil {
		return blockedMode
	}
	a, e := localCipher(filepath.Dir(path))
	if e != nil {
		return blockedMode
	}
	b, e = openFileData(a, path, b)
	if e != nil {
		return blockedMode
	}
	if string(b) == directMode {
		return directMode
	}
	val, e := parseProxy(string(b))
	if e != nil {
		return blockedMode
	}
	return val
}
func persistProxy(value string) error {
	path, e := proxyPath()
	if e != nil {
		return e
	}
	if value == "" {
		if e := realDir(filepath.Dir(path)); errors.Is(e, os.ErrNotExist) {
			return nil
		} else if e != nil {
			return e
		}
		e = os.Remove(path)
		if errors.Is(e, os.ErrNotExist) {
			return nil
		}
		return e
	}
	a, e := localCipher(filepath.Dir(path))
	if e != nil {
		return e
	}
	return saveSettings(a, path, []byte(value))
}

// The session inherits a snapshot. Never change the process environment or
// route an already authenticated connection through a different proxy.
type routeKey struct{}
type cliRoute struct {
	value     string
	transport *http.Transport
}

func networkContext(parent context.Context, value string) context.Context {
	r := &cliRoute{value: value}
	if value != "" {
		base, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			base = &http.Transport{}
		}
		t := base.Clone()
		switch value {
		case directMode:
			t.Proxy = nil
		case blockedMode:
			t.Proxy = func(*http.Request) (*url.URL, error) { return nil, errProxyLocked }
		default:
			u, _ := url.Parse(value)
			t.Proxy = func(req *http.Request) (*url.URL, error) {
				host := req.URL.Hostname()
				if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
					return nil, nil
				}
				return u, nil
			}
		}
		r.transport = t
	}
	return context.WithValue(parent, routeKey{}, r)
}

var defaultRoute = &cliRoute{}

func route(ctx context.Context) *cliRoute {
	if r, ok := ctx.Value(routeKey{}).(*cliRoute); ok {
		return r
	}
	return defaultRoute
}
func (r *cliRoute) clientTransport() http.RoundTripper {
	if r.transport != nil {
		return r.transport
	}
	return nil
}
func browserAllocator(ctx context.Context, opts ...cd.ExecAllocatorOption) (context.Context, context.CancelFunc) {
	switch value := route(ctx).value; value {
	case "":
	case directMode:
		opts = append(opts, cd.Flag("no-proxy-server", true))
	default:
		opts = append(opts, cd.ProxyServer(value))
	}
	dir, err := newSessionDir(sessionBase())
	if err == nil {
		opts = append(opts, cd.UserDataDir(dir.path))
	}
	alloc, stop := cd.NewExecAllocator(ctx, opts...)
	return alloc, trackBrowser(ctx, stop, dir)
}

func (m *model) proxyMenu() tea.Cmd {
	p := m.show("网络代理")
	val := route(m.ctx).value
	initial := val
	switch val {
	case "":
		val = "默认"
	case directMode:
		val, initial = "直连", ""
	case blockedMode:
		val, initial = "读取失败，请重新配置", ""
	}
	if protocol, address, ok := strings.Cut(val, "://"); ok {
		p.title = strings.ToUpper(protocol) + " " + address
	} else {
		p.title = "网络代理 · " + val
	}
	p.info = "仅本客户端 · 不修改系统设置"
	p.add("设置代理 · HTTP / SOCKS5", func() tea.Cmd {
		m.ask("代理地址 · 主机:端口默认 HTTP", initial, func(raw string) tea.Cmd {
			v, e := parseProxy(raw)
			if e != nil {
				return m.report(e)
			}
			return m.applyProxy(v)
		})
		m.page.field.Placeholder = "http://127.0.0.1:7890"
		m.page.info = "也可填 socks5://127.0.0.1:1080"
		return nil
	})
	p.add("直连 · 忽略环境和系统代理", func() tea.Cmd { return m.applyProxy(directMode) })
	p.add("恢复默认 · 清除自定义配置", func() tea.Cmd { return m.applyProxy("") })
	p.add("测试当前配置 · 连接群聊站点", func() tea.Cmd {
		ctx, site := m.ctx, m.site
		return m.work(func() error {
			ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			req, e := http.NewRequestWithContext(ctx, "HEAD", site+"/", nil)
			if e != nil {
				return e
			}
			c := http.Client{Transport: route(ctx).clientTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, e := c.Do(req)
			if e != nil {
				return errors.New("连接失败，请检查代理和网络")
			}
			resp.Body.Close()
			if resp.StatusCode >= 400 && resp.StatusCode != 405 {
				return errors.New("连接失败，HTTP " + strconv.Itoa(resp.StatusCode))
			}
			return nil
		}, func() tea.Cmd { p.info = "已连接站点 · HTTP 响应正常"; return nil })
	})
	return nil
}
func (m *model) applyProxy(value string) tea.Cmd {
	if m.downloading {
		return m.report(errors.New("请等待更新下载完成"))
	}
	if m.memoryOnly && m.s != nil {
		return m.report(errors.New("不保存模式下请在启动页设置代理"))
	}
	saved := !m.memoryOnly && persistProxy(value) == nil
	if !saved && m.s != nil {
		return m.report(errors.New("代理保存失败，请在启动页设置"))
	}
	if current := route(m.ctx).transport; current != nil {
		current.CloseIdleConnections()
	}
	m.ctx = networkContext(m.ctx, value)
	m.checking = false
	m.status = ""
	if m.staged == nil {
		m.release, m.updateError = nil, nil
		m.installFailed = false
	}
	if m.page.field != nil {
		m.backPanel()
	}
	m.backPanel()
	m.proxyMenu()
	switch {
	case !saved:
		m.page.info = "仅本次生效 · 配置未保存"
	case m.s != nil:
		m.page.info = "已保存 · 聊天连接需重启"
	default:
		m.page.info = "已生效 · Esc 返回"
	}
	return nil
}
