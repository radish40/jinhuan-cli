package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	cd "github.com/chromedp/chromedp"
	"golang.org/x/sync/singleflight"
)

type group struct {
	Latest          *struct{ ID int }
	LastRead        int `json:"last_read"`
	Abyss           *abyssInfo
	needsJoin       bool
	Grant           *exileGrant `json:"roulette_grant"`
	AtMe            int         `json:"at_me"`
	RxMe            int         `json:"rx_me"`
	Pinned          bool
	Notify          int `json:"notify_level"`
	Online, Members int
	Notice          string
	ID              int
	Name            string
	Unread          int
}
type media struct {
	linked        bool
	U, K, N, V, O string
	B, C          int
}
type user struct {
	ID             int
	Anon           *struct{}
	Name, Username string
	Owner          bool
}

func (u user) label() string {
	if u.Name != "" {
		return u.Name
	}
	return u.Username
}

type reaction struct {
	Who   []user
	Emoji string
	Count int
	Mine  bool
}
type boost struct {
	Name, Username, Text string
	Mine                 bool
}
type message struct {
	ClientSource string `json:"client_source,omitempty"`
	CLIStyle     string `json:"cli_style,omitempty"`
	links        []linkCard
	rxLookup     *reactionResult
	Exile        *exileVote
	ViewOnly     bool `json:"autumn_view_only"`
	BotSpace     bool `json:"bot_space"`
	fixedCaption bool
	Version      string
	Reactions    []reaction
	Boosts       []boost
	CanEdit      bool   `json:"can_edit"`
	CanDelete    bool   `json:"can_delete"`
	ReplyCount   int    `json:"reply_count"`
	System       string `json:"system_kind"`
	Post         int    `json:"meme_id"`
	Redpack      json.RawMessage

	ID            int
	User          user
	Body, Image   string
	Media         []media
	Created       int64 `json:"created_at"`
	Mine, Deleted bool
	Expired       bool      `json:"media_expired"`
	Reply         *replyRef `json:"reply_to"`
}

func (m message) pics() []media {
	out := m.attachments()
	if !m.Deleted && !m.Expired {
		for _, card := range m.links {
			out = append(out, card.pictures...)
		}
	}
	return out
}
func (m message) attachments() []media {
	if m.Deleted || m.Expired {
		return nil
	}
	var out []media
	for _, v := range m.Media {
		if v.K != "f" && safeImage(v.U) {
			out = append(out, v)
		}
	}
	if len(m.Media) == 0 && safeImage(m.Image) {
		out = append(out, media{U: m.Image})
	}
	return out
}
func safeImage(s string) bool {
	return (strings.HasPrefix(s, "/img/") || strings.HasPrefix(s, "/api/dm/media/d/")) && !strings.ContainsAny(s, "?#%\\") && !strings.Contains(s, "..")
}

type history struct {
	LastRead       int  `json:"last_read"`
	CanManage      bool `json:"can_manage"`
	MoreAfter      bool `json:"more_after"`
	Items, Changed []message
	More           bool
	Now            int64
	Cursor         *int64 `json:"realtime_cursor"`
	Generation     string `json:"realtime_generation"`
}

var errAccess = errors.New("群聊访问权限已变化，请切换群聊")
var errLogin = errors.New("登录已失效，请重新登录")

type session struct {
	publishSource  atomic.Bool
	publishRainbow atomic.Bool
	stickerLoads   singleflight.Group
	loginWarning   string
	self           user
	cacheOrigin    string
	disk           *stickerDisk
	manage         bool
	account        string
	native         *nativeClient
	ctx            context.Context
	origin         string
	close          func()
}
type response struct {
	Status int
	Data   json.RawMessage
	Error  string
}

//go:embed bridge.js
var bridge string

func originOf(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		!(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"))) {
		return "", errors.New("站点需为 HTTPS 根地址，或本机测试地址")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
func login(ctx context.Context, origin string, headless bool) (*session, []group, error) {
	// The allocator creates and removes an isolated temporary profile. Never attach to an existing browser.
	opts := []cd.ExecAllocatorOption{cd.NoFirstRun, cd.NoDefaultBrowserCheck, cd.Flag("disable-sync", true), cd.Flag("disable-background-timer-throttling", true)}
	if headless {
		opts = append(opts, cd.Headless)
	} else {
		opts = append(opts, cd.VisibleWindow)
	}
	alloc, stop := browserAllocator(ctx, opts...)
	tab, cancel := cd.NewContext(alloc, cd.WithErrorf(func(string, ...any) {}))
	s := &session{ctx: tab, origin: origin, close: func() { cancel(); stop() }}
	ok := false
	defer func() {
		if !ok {
			s.close()
		}
	}()
	if err := cd.Do(tab, cd.Navigate(origin+"/login")); err != nil {
		return nil, nil, fmt.Errorf("打开独立登录窗口失败，请检查 Edge / Chrome 和网络：%w", err)
	}
	timeout := time.After(8 * time.Minute)
	for {
		select {
		case <-tab.Done():
			return nil, nil, errors.New("登录窗口已关闭")
		case <-timeout:
			return nil, nil, errors.New("登录超时")
		case <-time.After(1500 * time.Millisecond):
		}
		var data struct{ User *user }
		if err := s.call("GET", "/api/me", nil, &data); err != nil {
			continue
		}
		if data.User == nil {
			continue
		}
		list, err := s.groupsList()
		if err != nil {
			return nil, nil, err
		}
		if len(list.Groups) == 0 {
			return nil, nil, errors.New("没有可访问的群聊，请先在网站加入群聊")
		}
		// Leave the interactive site so its own chat client does not mark messages read.
		if err := cd.Do(tab, cd.Navigate(origin+"/robots.txt")); err != nil {
			return nil, nil, err
		}
		if err := s.call("panel", "", nil, nil); err != nil {
			return nil, nil, err
		}
		s.manage = list.Manage
		s.account = data.User.Username
		s.self = *data.User
		ok = true
		return s, list.Groups, nil
	}
}
func (s *session) call(op, path string, payload, out any) error {
	if s.native != nil {
		return s.httpCall(op, path, payload, out)
	}
	args, e := json.Marshal([]any{s.origin, op, path, payload})
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(s.ctx, 40*time.Second)
	defer cancel()
	r, e := cd.Run(ctx, cd.Evaluate[response]("("+bridge+")(..."+string(args)+")", cd.EvalAwaitPromise))
	if e != nil {
		return errors.New("连接中断，请检查独立登录窗口和网络")
	}
	if r.Status == 401 && strings.HasPrefix(path, "/api/chat/") {
		return errLogin
	}
	if r.Status == 403 && strings.HasPrefix(path, "/api/chat/groups/") && op == "GET" {
		return errAccess
	}
	if r.Error != "" {
		return errors.New(r.Error)
	}
	if r.Status != 200 {
		return fmt.Errorf("尽欢返回 HTTP %d", r.Status)
	}
	if out != nil {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}
func (s *session) read(id, after int, since int64, before int) (h history, err error) {
	path := fmt.Sprintf("/api/chat/groups/%d/messages?after=%d&since=%d&before=%d&include_total=0", id, after, since, before)
	err = s.call("GET", path, nil, &h)
	return
}
func (s *session) post(g int, body string, reply int, file []byte) (message, error) {
	return s.postFile(g, body, reply, file, "", false)
}
func (s *session) postFile(g int, body string, reply int, file []byte, name string, bot bool) (message, error) {
	data := map[string]any{"body": body, "reply_to": reply, "command_id": rand.Text(), "bot_space": bot}
	if len(file) > 0 {
		var uploaded uploadResult
		if e := s.call("upload", "/api/uploads", map[string]any{"file": file, "name": name, "nonce": rand.Text()}, &uploaded); e != nil {
			return message{}, e
		}
		if uploaded.Key == "" {
			return message{}, errors.New("未收到上传回执")
		}
		data["media"] = []any{map[string]any{"key": uploaded.Key, "name": name, "w": uploaded.W, "h": uploaded.H}}
	}
	return s.sendPayload(g, data)
}
func (s *session) sendPayload(g int, data dict) (message, error) {
	// Keep presentation separate from the text, attachments and command ID.
	if g != 1 {
		if s.publishSource.Load() {
			data["client_source"] = "cli"
		}
		if s.publishRainbow.Load() {
			data["cli_style"] = "rainbow"
		}
	}
	var sent struct{ Message message }
	e := s.call("POST", fmt.Sprintf("/api/chat/groups/%d/messages", g), data, &sent)
	if e == nil && sent.Message.ID == 0 {
		e = errors.New("未收到消息回执，请核对群聊")
	}
	return sent.Message, e
}
