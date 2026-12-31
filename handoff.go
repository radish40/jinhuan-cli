package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// This versioned pipe is private to the two processes. No session, draft or
// credential is written to disk, arguments, environment or diagnostic output.
type handoff struct {
	From, To, Site, Account, SID, Proxy, Mode     string
	MemoryOnly, Typing, Bot, Masked, Blocks, Dark bool
	Group, Cursor, Anchor, Scroll, CellW, CellH   int
	DM                                            *dmThread
	Book                                          reading
	Rooms, Private                                map[int]transferDraft
}
type transferDraft struct {
	Text  string
	Reply replyRef
	Files []transferFile
}
type transferFile struct {
	Data, Original, Poster []byte
	Blur, Car, Fixed       bool
	Source                 *message
	Sticker                *sticker
}

func (m *model) snapshot() handoff {
	m.remember()
	h := handoff{From: version, To: m.installedTag, Site: m.site, Mode: m.mode, Proxy: route(m.ctx).value, MemoryOnly: m.memoryOnly, Group: m.g, DM: m.dm, Bot: m.bot, Book: m.book, Masked: m.masked, Blocks: m.blocks, Dark: m.terminalDark, CellW: m.cell.w, CellH: m.cell.h, Typing: m.typing, Cursor: m.input.Position(), Scroll: m.scroll}
	if m.s != nil {
		h.Account = m.s.account
		h.Proxy = route(m.s.ctx).value
	}
	current := m.room()
	h.Anchor = current.selected
	collect := func(rooms map[int]*room) map[int]transferDraft {
		out := map[int]transferDraft{}
		for id, r := range rooms {
			d := transferDraft{Text: r.draft, Reply: r.draftRef()}
			if current == r {
				d.Text = m.input.Value()
			}
			for f := r.file; f != nil; f = f.next {
				d.Files = append(d.Files, transferFile{Data: f.data, Original: f.original, Poster: f.poster, Blur: f.blur, Car: f.car, Source: f.source, Fixed: f.source != nil && f.source.fixedCaption, Sticker: f.savedSticker})
			}
			if d.Text != "" || d.Reply.ID != 0 || len(d.Files) > 0 {
				out[id] = d
			}
		}
		return out
	}
	h.Rooms, h.Private = collect(m.rooms), collect(m.dmRooms)
	return h
}
func restoreDrafts(rooms map[int]*room, drafts map[int]transferDraft) error {
	for id, d := range drafts {
		r := rooms[id]
		if r == nil {
			r = &room{}
			rooms[id] = r
		}
		r.draft, r.reply, r.replyDraft = d.Text, d.Reply.ID, d.Reply
		tail := &r.file
		for _, file := range d.Files {
			a := &attachment{source: file.Source}
			if a.source != nil {
				a.source.fixedCaption = file.Fixed
			} else {
				preview := file.Data
				if len(file.Poster) > 0 {
					preview = file.Poster
				}
				var e error
				a, e = preparePaste(preview)
				if e != nil {
					return e
				}
				a.data, a.poster, a.original = file.Data, file.Poster, file.Original
				a.blur, a.car, a.savedSticker = file.Blur, file.Car, file.Sticker
			}
			*tail = a
			tail = &a.next
		}
	}
	return nil
}

func (m *model) restoreHandoff(h *handoff) error {
	if h.Mode == "start" {
		return nil
	}
	if h.Mode == "demo" {
		m.demo()
	} else {
		if h.Mode != "chat" || h.Account == "" || h.SID == "" || h.Site != m.site {
			return errLogin
		}
		u, _ := url.Parse(m.site)
		s := newNativeSession(m.ctx, m.site)
		m.s = s
		s.native.client.Jar.SetCookies(u, []*http.Cookie{{Name: "sid", Value: h.SID, Path: "/", Secure: u.Scheme == "https", HttpOnly: true}})
		var me struct{ User user }
		if s.call("GET", "/api/me", nil, &me) != nil || me.User.Username != h.Account {
			return errLogin
		}
		list, e := s.groupsList()
		if e != nil || len(list.Groups) == 0 {
			return errLogin
		}
		s.account, s.self, s.manage = me.User.Username, me.User, list.Manage
		s.cacheOrigin, _ = originOf(os.Getenv("JINHUAN_STICKER_CACHE"))
		m.mode, m.groups, m.g = "chat", list.Groups, list.Groups[0].ID
		m.openPositions()
	}
	if err := m.restoreWorkspace(h); err != nil {
		return err
	}
	if m.mode == "chat" {
		m.resumed = true
		if g := m.abyssGroup(); g != nil && (g.needsJoin || g.expired()) {
			return nil
		}
		if cmd := m.refresh(0); cmd != nil {
			v := cmd().(update)
			if errors.Is(v.err, errLogin) {
				return errLogin
			}
			if v.err != nil {
				m.loading = false
				m.lastRead = time.Time{}
				return nil
			}
			// Defer UI work, image downloads and background jobs until takeover.
			m.initialHistory = &v
		}
	}
	return nil
}
func (m *model) restoreWorkspace(h *handoff) error {
	if m.mode == "chat" {
		if m.s == nil || h.Site != m.site || h.Account == "" || h.Account != m.s.account {
			return errLogin
		}
		found := false
		for _, g := range m.groups {
			if g.ID == h.Group {
				found = true
				break
			}
		}
		if !found {
			return errAccess
		}
	}
	rooms, private := map[int]*room{}, map[int]*room{}
	if e := restoreDrafts(rooms, h.Rooms); e != nil {
		return e
	}
	if e := restoreDrafts(private, h.Private); e != nil {
		return e
	}
	if m.mode == "demo" {
		for id, r := range rooms {
			if old := m.rooms[id]; old != nil {
				r.messages = old.messages
			}
		}
		for id, r := range m.rooms {
			if rooms[id] == nil {
				rooms[id] = r
			}
		}
	}
	m.rooms, m.dmRooms = rooms, private
	// Keep the new process's local key and paths, never accept them over IPC.
	h.Book.path, h.Book.aead = m.book.path, m.book.aead
	m.book = h.Book
	m.syncChatPresentation()
	m.g, m.bot, m.dm = h.Group, h.Bot, h.DM
	r := m.room()
	r.selected, m.scroll, r.dmOpened = h.Anchor, h.Scroll, true
	m.masked, m.blocks, m.typing = h.Masked, h.Blocks, h.Typing
	m.input.SetValue(r.draft)
	m.input.SetCursor(h.Cursor)
	return nil
}
func (m *model) resumeChat() tea.Cmd {
	m.resumed = false
	var first tea.Cmd
	if v := m.initialHistory; v != nil {
		m.initialHistory = nil
		_, first = m.Update(*v)
	} else {
		first = m.enterHistory()
	}
	return tea.Batch(first, later(650*time.Millisecond), m.preloadStickers(), m.s.readFavoriteIndex)
}

type successor struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	login bool
}

func (c *successor) activate() error {
	_, e := c.input.Write([]byte{1})
	c.input.Close()
	debug.FreeOSMemory()
	return errors.Join(e, c.cmd.Wait())
}
func verifyInstalled(path string, a releaseAsset) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, maxUpdateSize+1))
	if e != nil || n != a.Size || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != a.Digest {
		return errors.New("已安装文件发生变化，已停止切换")
	}
	return nil
}

// Let the new program initialize on its own stdin pipe. It cannot read the
// keyboard until the old TUI has shut down and sent the final commit byte.
func launchSuccessor(ctx context.Context, path string, h handoff) (*successor, error) {
	cmd := exec.Command(path, "--handoff-v1")
	cmd.Stdout = os.Stdout
	inheritKeyboard(cmd)
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	ack, e := cmd.StderrPipe()
	if e != nil {
		in.Close()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	done := make(chan byte, 1)
	go func() {
		hello := "JH1 " + h.To + "\n"
		buf := make([]byte, len(hello))
		if _, err := io.ReadFull(ack, buf); err != nil || string(buf) != hello {
			done <- 0
			return
		}
		data, err := json.Marshal(h)
		if err != nil || len(data) > 512<<20 || binary.Write(in, binary.BigEndian, uint32(len(data))) != nil {
			done <- 0
			return
		}
		var reply [4]byte
		if _, err = in.Write(data); err == nil {
			if _, err = io.ReadFull(ack, reply[:]); err == nil && string(reply[:3]) == "OK:" {
				done <- reply[3]
				return
			}
		}
		done <- 0
	}()
	select {
	case signal := <-done:
		if signal == 'R' || signal == 'L' {
			return &successor{cmd, in, signal == 'L'}, nil
		}
	case <-ctx.Done():
	case <-time.After(45 * time.Second):
	}
	_ = cmd.Process.Kill()
	in.Close()
	_ = cmd.Wait()
	return nil, errors.New("新版未能启动")
}

func acceptHandoff(ctx context.Context, site string) (*model, error) {
	input, e := takeKeyboard()
	if e != nil {
		return nil, e
	}
	var h handoff
	if _, e = os.Stderr.WriteString("JH1 v" + version + "\n"); e != nil {
		return nil, e
	}
	var n uint32
	if binary.Read(os.Stdin, binary.BigEndian, &n) != nil || n > 512<<20 {
		return nil, errLogin
	}
	data := make([]byte, n)
	if _, e = io.ReadFull(os.Stdin, data); e != nil || json.Unmarshal(data, &h) != nil || h.To != "v"+version || !newer(h.To, h.From) || h.Site != site {
		return nil, errLogin
	}
	if h.Proxy != "" && h.Proxy != directMode && h.Proxy != blockedMode {
		if proxy, e := parseProxy(h.Proxy); e != nil || proxy != h.Proxy {
			return nil, errProxy
		}
	}
	ctx = networkContext(ctx, h.Proxy)
	m := newModel(ctx, site, "start")
	m.memoryOnly = h.MemoryOnly
	signal := "R"
	if h.Proxy == blockedMode || m.restoreHandoff(&h) != nil {
		if m.s != nil {
			m.s.close()
		}
		m = newModel(ctx, site, "start")
		m.memoryOnly = h.MemoryOnly
		if h.Mode == "chat" && h.Account != "" {
			h.SID, h.Proxy = "", ""
			m.pendingWorkspace = &h
		}
		signal = "L"
	}
	m.handedOver = true
	m.upgradedFrom = h.From
	m.cell, m.terminalDark = cellSize{h.CellW, h.CellH}, h.Dark
	m.announcement = true
	m.status = "已更新至 v" + version
	if signal == "L" {
		m.status += " · 请重新登录"
	}
	if _, e = os.Stderr.WriteString("OK:" + signal); e != nil {
		return nil, e
	}
	var commit [1]byte
	if _, e = io.ReadFull(os.Stdin, commit[:]); e != nil || commit[0] != 1 {
		return nil, errLogin
	}
	os.Stdin.Close()
	os.Stderr.Close()
	os.Stdin, os.Stderr = input, os.Stdout
	return m, nil
}

type upgradeProgress int
type swapResult struct {
	child *successor
	err   error
}
type swapTick struct{}

func (m *model) busyForSwitch() bool {
	return m.announcement || m.mode != "start" && m.mode != "chat" && m.mode != "demo" || m.sending || m.pasting || m.pending || m.help || m.dragging || m.hidden || m.zoom || m.menu || m.mention || m.siteView != nil || m.slash != nil || m.player != nil || m.page != nil && m.page != m.checkPanel
}
func (m *model) trySwitch() tea.Cmd {
	if !m.installed || !m.switchWanted || m.switching {
		return nil
	}
	if m.busyForSwitch() {
		return tea.Tick(time.Second, func(time.Time) tea.Msg { return swapTick{} })
	}
	m.switching, m.progress = true, 92
	m.page = nil
	h := m.snapshot()
	path, a, s, ctx := m.installedPath, m.installedAsset, m.s, m.ctx
	return func() tea.Msg {
		if e := verifyInstalled(path, a); e != nil {
			return swapResult{err: e}
		}
		if s != nil {
			h.SID, _ = s.sessionID()
		}
		child, e := launchSuccessor(ctx, path, h)
		if e != nil && ctx.Err() == nil {
			// Retry once without any private state, asking for a fresh login.
			clean := handoff{From: h.From, To: h.To, Site: h.Site, Mode: "login", Proxy: h.Proxy, MemoryOnly: h.MemoryOnly, Dark: h.Dark, CellW: h.CellW, CellH: h.CellH}
			if verifyInstalled(path, a) == nil {
				child, e = launchSuccessor(ctx, path, clean)
			}
		}
		return swapResult{child, e}
	}
}
func (m *model) upgradeView() string {
	w := min(m.w-4, 50)
	x := strings.Repeat(" ", (m.w-w)/2)
	bar := w - 11
	fill := bar * m.progress / 100
	lines := make([]string, (m.h-6)/2)
	label := "正在下载新版"
	switch {
	case m.progress == 100:
		label = "更新完成"
		if m.next != nil && m.next.login {
			label = "更新完成 · 请重新登录"
		}
	case m.switching:
		label = "正在恢复登录与会话"
	case m.progress >= 88:
		label = "正在校验更新包"
	}
	row := func(s string) string { return x + line("│ ") + fit(s, w-4) + line(" │") }
	lines = append(lines, x+line("╭"+strings.Repeat("─", w-2)+"╮"), row(mint("在线更新  "+m.targetTag())), row(""), row(sky(strings.Repeat("█", fill))+muted(strings.Repeat("░", bar-fill))+fmt.Sprintf(" %3d%%", m.progress)), row(label), x+line("╰"+strings.Repeat("─", w-2)+"╯"))
	return screen(lines, m.w, m.h)
}
func (m *model) targetTag() string {
	if m.release != nil {
		return m.release.Tag
	}
	return m.installedTag
}
