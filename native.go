package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Only the current process owns this session. No browser profile or disk cookie jar.
type nativeClient struct {
	client      *http.Client
	mu          sync.Mutex
	stream      *websocket.Conn
	group       int
	live, dirty bool
	temp        *sessionDir
}
type socketState struct{ Live, Dirty bool }
type uploadResult struct {
	Key  string
	W, H int
}

func passwordLogin(parent context.Context, site, name, password string) connected {
	s := newNativeSession(parent, site)
	var auth struct{ OK bool }
	e := s.call("POST", "/api/auth/password-login", map[string]string{"login": name, "password": password}, &auth)
	if e != nil || !auth.OK {
		s.close()
		if e == nil {
			e = errors.New("登录失败")
		}
		return connected{err: e}
	}
	list, e := s.groupsList()
	if e != nil || len(list.Groups) == 0 {
		s.close()
		if e == nil {
			e = errors.New("当前没有可访问的群聊")
		}
		return connected{err: e}
	}
	s.manage = list.Manage
	var me struct{ User user }
	if s.call("GET", "/api/me", nil, &me) == nil {
		s.account = me.User.Username
		s.self = me.User
	}
	return connected{s, list.Groups, nil}
}

func (s *session) httpCall(op, path string, arg, out any) error {
	n := s.native
	var body io.Reader
	method, mime := "GET", ""
	switch op {
	case "unsubscribe":
		n.mu.Lock()
		if n.stream != nil {
			n.stream.Close()
			n.stream = nil
		}
		n.live = false
		n.dirty = false
		n.mu.Unlock()
		return nil
	case "state":
		n.mu.Lock()
		defer n.mu.Unlock()
		if id, ok := arg.(int); ok && n.group != id {
			return nil
		}
		*out.(*socketState) = socketState{n.live, n.dirty}
		n.dirty = false
		return nil
	case "subscribe":
		return s.listen(arg)
	case "upload":
		data := arg.(map[string]any)
		b := data["file"].([]byte)
		name, _ := data["name"].(string)
		isFile := name != ""
		if data["video"] == true {
			name = "video." + strings.TrimPrefix(clipType(b), "video/")
		} else if !isFile {
			cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
			if e != nil {
				return e
			}
			name = "image." + format
			r := out.(*uploadResult)
			r.W, r.H = cfg.Width, cfg.Height
		}
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		f, e := form.CreateFormFile("file", name)
		if e != nil {
			return e
		}
		f.Write(b)
		if isFile {
			form.WriteField("as", "file")
		}
		if data["dm"] == true {
			form.WriteField("for", "dm")
		} else {
			form.WriteField("for", "chat")
		}
		form.WriteField("nonce", data["nonce"].(string))
		form.Close()
		body, method, mime = &buf, "POST", form.FormDataContentType()
	case "POST", "DELETE", "PATCH", "PUT":
		b, e := json.Marshal(arg)
		if e != nil {
			return e
		}
		body, method, mime = bytes.NewReader(b), op, "application/json"
	}
	req, e := http.NewRequestWithContext(s.ctx, method, s.origin+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Origin", s.origin)
	req.Header.Set("User-Agent", "Jinhuan-CLI/"+version)
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	resp, e := n.client.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if resp.StatusCode == 401 && strings.HasPrefix(path, "/api/chat/") {
			return errLogin
		}
		if resp.StatusCode == 403 && strings.HasPrefix(path, "/api/chat/groups/") && op == "GET" {
			return errAccess
		}
		var reason struct{ Error string }
		json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&reason)
		if reason.Error != "" {
			return errors.New(reason.Error)
		}
		return fmt.Errorf("尽欢返回 HTTP %d，请检查网络和登录状态", resp.StatusCode)
	}
	if op == "image" || op == "raw" {
		b, e := io.ReadAll(io.LimitReader(resp.Body, 20<<20+1))
		if e != nil {
			return e
		}
		if len(b) > 20<<20 {
			return errors.New("图片超过 20 MB")
		}
		*out.(*[]byte) = b
		return nil
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}

func (s *session) listen(arg any) error {
	n := s.native
	n.mu.Lock()
	if n.stream != nil {
		n.stream.Close()
		n.stream = nil
	}
	n.live = false
	n.mu.Unlock()
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 6 * time.Second, Jar: n.client.Jar}
	if t := route(s.ctx).transport; t != nil {
		dialer.Proxy = t.Proxy
	}
	ws, _, err := dialer.DialContext(s.ctx, "ws"+strings.TrimPrefix(s.origin, "http")+"/api/chat/ws", http.Header{"Origin": {s.origin}})
	if err != nil {
		return err
	}
	cmd := arg.(map[string]any)
	cmd["type"] = "subscribe"
	cmd["mode"] = "live"
	if err = ws.WriteJSON(cmd); err != nil {
		ws.Close()
		return err
	}
	ws.SetReadLimit(8 << 20)
	n.mu.Lock()
	if s.ctx.Err() != nil {
		n.mu.Unlock()
		ws.Close()
		return s.ctx.Err()
	}
	n.stream = ws
	n.group = cmd["group"].(int)
	n.mu.Unlock()
	go func() {
		defer func() {
			ws.Close()
			n.mu.Lock()
			defer n.mu.Unlock()
			if n.stream == ws {
				n.stream = nil
				n.live = false
				n.dirty = true
			}
		}()
		for {
			var evt struct{ Type string }
			if ws.ReadJSON(&evt) != nil {
				return
			}
			n.mu.Lock()
			if n.stream != ws {
				n.mu.Unlock()
				return
			}
			switch evt.Type {
			case "ready":
				n.live = true
			case "batch", "notify":
				n.live = true
				n.dirty = true
			case "reset", "resync", "disabled", "revoked":
				n.mu.Unlock()
				return
			}
			n.mu.Unlock()
		}
	}()
	return nil
}
func (s *session) viewNative(path string) error {
	var data []byte
	if err := s.call("image", path, nil, &data); err != nil {
		return err
	}
	_, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return errors.New("无法打开此图片格式")
	}
	n := s.native
	n.mu.Lock()
	defer n.mu.Unlock()
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	if n.temp == nil {
		n.temp, e = newSessionDir(sessionBase())
		if e != nil {
			return e
		}
	}
	f, e := os.CreateTemp(n.temp.path, "image-*."+format)
	if e != nil {
		return e
	}
	defer func() {
		if e != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, e = f.Write(data)
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	path, _ = filepath.Abs(f.Name())
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	go cmd.Wait()
	// The system viewer needs a real file. Limit its lifetime even for long sessions.
	time.AfterFunc(10*time.Minute, func() { _ = os.Remove(f.Name()) })
	return nil
}

func newNativeSession(parent context.Context, site string) *session {
	ctx, cancel := context.WithCancel(parent)
	jar, _ := cookiejar.New(nil)
	n := &nativeClient{client: &http.Client{Transport: route(ctx).clientTransport(), Jar: jar, Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	s := &session{ctx: ctx, origin: site, native: n, close: func() {
		cancel()
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.stream != nil {
			n.stream.Close()
		}
		n.client.CloseIdleConnections()
		n.temp.close()
	}}
	return s
}
