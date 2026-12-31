package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const version = "0.20.16"
const defaultSite = "https://52dmeme.com"

type room struct {
	dmOpened          bool
	direction, oldest int
	alertState
	replyDraft      replyRef
	receipt         int
	seen            map[int]bool
	ahead           bool
	members         []user
	fetching        bool
	fetched         time.Time
	file            *attachment
	messages        []message
	draft           string
	reply, selected int
	after           int
	since           int64
}
type model struct {
	gifTargets  map[target]*picture
	gifViewport []*picture
	rainbow     rainbowState
	autoplay    map[*picture]*autoGIF
	gifLoading  int
	loginPrefs
	linkJobs, reactionJobs int
	dropJobs               map[string]*dropJob
	dmState
	bridge            *chatBridge
	sendUI            func(tea.Msg)
	logo              titleRaster
	slash             *slashPicker
	terminalDark      bool
	stickerGeneration int
	preload           *packDownload
	cacheReport       string
	maintenance
	player                  *player
	bot, botManage          bool
	siteView                *siteScreen
	siteGuide               bool
	syncing                 bool
	lastGroups, lastReceipt time.Time
	menus
	privacy
	gallery
	interaction
	book                                     reading
	typing, blocks                           bool
	pasting                                  bool
	cell                                     cellSize
	graphicsHint                             bool
	frames                                   []*raster
	size                                     int
	loginName                                string
	ctx                                      context.Context
	site                                     string
	s                                        *session
	mode                                     string
	groups                                   []group
	rooms                                    map[int]*room
	g, choice, w, h                          int
	input                                    messageInput
	status                                   string
	menu, zoom, help, sending, loading, live bool
	index, scroll, serial                    int
	cache                                    map[string]*picture
	active                                   int
	lastRead, lastSocket                     time.Time
}
type connected struct {
	s      *session
	groups []group
	err    error
}
type tick time.Time
type update struct {
	firstDM, dmRead               int
	serial                        int
	h                             history
	older, live, read, subscribed bool
	err                           error
}
type posted struct {
	thread   int
	repeated bool
	m        message
	err      error
	demoPics map[string]*picture
}
type notice string

func simple(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
}
func newModel(ctx context.Context, site, mode string) *model {
	t := textinput.New()
	t.Prompt = ""
	t.Placeholder = "写点什么…"
	t.Focus()
	t.SetCursorMode(textinput.CursorStatic)
	t.PlaceholderStyle = lipgloss.NewStyle().Foreground(secondary)
	m := &model{ctx: ctx, site: site, mode: mode, input: messageInput{Model: t, multiline: true}, w: 90, h: 28, rooms: map[int]*room{}, cache: map[string]*picture{}}
	if mode == "name" {
		m.input.Placeholder = "输入尽欢登录名"
	}
	if mode == "demo" {
		m.demo()
	}
	return m
}
func (m *model) demo() {
	m.mode = "demo"
	m.groups = []group{{ID: 1, Name: "迷友", Online: 23, Members: 43, Notice: "周末摄影分享，来晒一张你拍的日落吧。"}, {ID: 2, Name: "摄影小组", Unread: 3}, {ID: 3, Name: "夜猫子"}}
	m.g = 1
	m.rooms[1] = &room{messages: []message{
		{ID: 119446, Created: time.Now().Add(-5 * time.Minute).Unix(), User: user{Username: "tea", Name: "白茶"}, Body: "刚下班，今天的晚霞好漂亮。"},
		{ID: 119447, Created: time.Now().Add(-3 * time.Minute).Unix(), User: user{Username: "mountain", Name: "空山"}, Body: "湖边的日落是不是特别好看？"},
		{ID: 119448, Created: time.Now().Add(-time.Minute).Unix(), User: user{Username: "island", Name: "小屿"}, Body: "分享三张风景画，日落、月夜和清晨。", Media: []media{{U: "/img/demo"}, {U: "/img/moon"}, {U: "/img/morning"}}},
		{ID: 119449, Created: time.Now().Unix(), User: user{Username: "me", Name: "晴川"}, Body: "这张我想留着做壁纸！", Mine: true, CanEdit: true, CanDelete: true},
	}}
	for i, data := range [][]byte{dusk, moon, morning} {
		u := m.rooms[1].messages[2].Media[i].U
		img, _, _ := decodePreview(data)
		m.cache[u] = &picture{img: img, url: u, info: imageInfo(img, "png", len(data))}
	}
}
func (m *model) room() *room {
	if m.dm != nil {
		if m.dmRooms == nil {
			m.dmRooms = map[int]*room{}
		}
		if m.dmRooms[m.dm.PeerID] == nil {
			m.dmRooms[m.dm.PeerID] = &room{}
		}
		return m.dmRooms[m.dm.PeerID]
	}
	if m.rooms[m.roomKey()] == nil {
		m.rooms[m.roomKey()] = &room{}
	}
	return m.rooms[m.roomKey()]
}
func (r *room) current() int {
	if r.selected != 0 {
		for i, msg := range r.messages {
			if msg.ID == r.selected {
				return i
			}
		}
	}
	return len(r.messages) - 1
}
func (r *room) merge(list []message) {
	byID := map[int]int{}
	for i, msg := range r.messages {
		byID[msg.ID] = i
	}
	for _, msg := range list {
		if i, found := byID[msg.ID]; found {
			if msg.ID == r.reply {
				r.replyDraft = reference(msg)
			}
			if r.messages[i].Body == msg.Body && !msg.Deleted {
				msg.links = r.messages[i].links
			}
			r.messages[i] = msg
		} else {
			byID[msg.ID] = len(r.messages)
			r.messages = append(r.messages, msg)
		}
	}
	sort.Slice(r.messages, func(i, j int) bool { return r.messages[i].ID < r.messages[j].ID })
}
func (m *model) Init() tea.Cmd {
	if m.handedOver && m.announcement {
		return nil
	}
	if m.announcement {
		return m.checkUpdates()
	}
	if m.mode == "login" {
		return tea.Batch(m.connect(), m.checkUpdates())
	}
	if m.mode != "demo" {
		return m.checkUpdates()
	}
	return nil
}
func (m *model) connect() tea.Cmd {
	m.mode = "login"
	m.status = ""
	ctx, site := m.ctx, m.site
	return func() tea.Msg { s, g, e := login(ctx, site, false); return connected{s, g, e} }
}
func later(d time.Duration) tea.Cmd { return tea.Tick(d, func(t time.Time) tea.Msg { return tick(t) }) }
func (m *model) refresh(before int) tea.Cmd {
	if g := m.abyssGroup(); g != nil && g.needsJoin {
		return nil
	}
	if m.s == nil || m.loading {
		return nil
	}
	m.loading = true
	if m.dm != nil {
		return m.refreshDM(before)
	}
	if m.bot {
		return m.refreshBot(before)
	}
	r := m.room()
	after, since := r.after, r.since
	anchor, ahead := r.selected, r.ahead
	threshold := 10
	if r.direction > 0 {
		threshold = lookAhead + 1
	}
	if ahead && before == 0 && len(r.messages)-r.current() > threshold {
		m.loading = false
		return nil
	}
	s, g, n := m.s, m.g, m.serial
	last, ws := m.lastRead, m.lastSocket
	return func() tea.Msg {
		result := update{serial: n, older: before != 0}
		if before != 0 {
			after = 0
			since = 0
		} else if after != 0 && !ahead && !last.IsZero() {
			var state socketState
			if err := s.call("state", "", g, &state); err != nil {
				result.err = err
				return result
			}
			result.live = state.Live
			wait := 3 * time.Second
			if state.Live {
				wait = 25 * time.Second
			}
			if !state.Dirty && time.Since(last) < wait {
				return result
			}
		}
		result.read = true
		if before == 0 && after == 0 && anchor > 0 {
			result.err = s.call("GET", fmt.Sprintf("/api/chat/groups/%d/messages?around=%d", g, anchor), nil, &result.h)
		} else {
			result.h, result.err = s.read(g, after, since, before)
		}
		if result.err == nil && before == 0 {
			if ahead {
				result.h.MoreAfter = result.h.More
			}
			if result.h.MoreAfter {
				return result
			}
		}
		if result.err == nil && before == 0 && result.h.Cursor == nil && (last.IsZero() || result.live) {
			result.live = false
			_ = s.call("unsubscribe", "", nil, nil)
		}
		if result.err == nil && before == 0 && result.h.Cursor != nil && (!result.live && time.Since(ws) > 20*time.Second || last.IsZero()) {
			_ = s.call("subscribe", "", map[string]any{"group": g, "cursor": *result.h.Cursor, "generation": result.h.Generation}, nil)
			result.subscribed = true
		}
		return result
	}
}

// Keep only a short window of full-color thumbnails. Fetch other attachments on demand.
func (m *model) images() tea.Cmd {
	preview := m.previewLinks()
	urls, urgent, keep := m.imageQueue()
	if len(m.cache) > 20 && m.s != nil && !m.zoom {
		for u := range m.cache {
			if p := m.cache[u]; !keep[u] && (p == nil || p.img != nil || p.err != nil) {
				delete(m.cache, u)
			}
		}
	}
	cmds := []tea.Cmd{preview, m.loadResponders()}
	for i, u := range urls {
		if m.active >= 3 || i >= urgent && m.active >= 2 {
			break
		}
		if strings.HasPrefix(u, "drop:") {
			continue
		}
		if _, ok := m.cache[u]; !ok {
			if img := m.packCache.data[u]; img != nil {
				m.cache[u] = &picture{url: u, img: img}
				continue
			}
			m.cache[u] = &picture{url: u}
			m.active++
			if reactionImageKey(u) {
				s, ext := m.s, m.stickerExt(u)
				cmds = append(cmds, func() tea.Msg { return s.platformPicture(u, ext) })
			} else {
				cmds = append(cmds, loadPicture(m.s, u))
			}
		}
	}
	return tea.Batch(cmds...)
}
func (m *model) change(i int) tea.Cmd {
	m.menu = false
	m.typing = false
	return m.switchRoom(m.groups[i].ID, false)
}
func (m *model) switchRoom(g int, bot bool) tea.Cmd { return m.switchConversation(g, bot, nil) }
func (m *model) switchConversation(g int, bot bool, dm *dmThread) tea.Cmd {
	if m.sending || m.pasting || m.pending {
		return nil
	}
	m.finish("")
	m.typing, m.mention, m.dragging = false, false, false
	m.down = target{}
	if m.g == g && m.bot == bot && m.dm == nil && dm == nil {
		if a := m.abyssGroup(); a != nil && (a.needsJoin || a.expired()) {
			return m.checkAbyss()
		}
		return nil
	}
	m.stopBridge()
	m.closeDrop()
	m.stopPlayback()
	m.remember()
	m.room().draft = m.input.Value()
	m.resizeAnchor = bodyLine{}
	m.lastClick = bodyClick{}
	m.focusID = 0
	if m.dm != nil {
		m.inboxAt = time.Time{}
		// Keep drafts but release the old conversation transcript.
		m.room().messages = nil
		for key := range m.cache {
			if strings.HasPrefix(key, "/api/dm/media/") {
				delete(m.cache, key)
			}
		}
	}
	m.dm = dm
	m.selection = nil
	m.slash = nil
	m.g, m.bot, m.botManage = g, bot, false
	m.room().dmOpened = false
	m.lastGroups = time.Time{}
	m.room().direction, m.room().oldest = 0, 0
	m.input.SetValue(m.room().draft)
	m.input.CursorEnd()
	m.serial++
	m.loading = false
	m.live = false
	m.index = 0
	m.scroll = 0
	m.status = ""
	m.lastRead = time.Time{}
	m.hits = nil
	m.shown = nil
	m.draftShown = nil
	if m.s != nil {
		m.room().messages = nil
		m.room().after = 0
		m.room().since = 0
		m.room().ahead = false
		if !bot && dm == nil {
			m.restore()
		} else {
			m.room().selected = 0
		}
	}
	return tea.Batch(m.enterHistory(), m.images())
}
func (m *model) submit() tea.Cmd {
	if g := m.abyssGroup(); g != nil && (g.needsJoin || g.expired()) {
		return m.checkAbyss()
	}
	text := strings.TrimSpace(m.input.Value())
	draftFile := m.room().file
	if (text == "" && draftFile == nil) || m.sending || m.pasting {
		return nil
	}
	if cmd, ok := m.stagePath(text, true); ok {
		return cmd
	}
	if embeddedPath.MatchString(text) && !strings.HasPrefix(text, "/img ") {
		m.status = "检测到本地路径，请单独粘贴图片或视频"
		return nil
	}
	if text == "/quit" {
		return m.confirmExit()
	}
	if text == "/help" && !m.bot {
		m.help = true
		m.input.Reset()
		return nil
	}
	var path string
	if text == "/img" || strings.HasPrefix(text, "/img ") {
		if draftFile != nil {
			m.status = "请先按 Esc 移除已粘贴的图片"
			return nil
		}
		path = strings.Trim(strings.TrimSpace(strings.TrimPrefix(text, "/img")), "\"'")
		if path == "" {
			m.status = "请在 /img 后填写图片路径"
			return nil
		}
		text = ""
	}
	if len(utf16.Encode([]rune(text))) > 2000 {
		m.status = "消息超过 2000 字，请分段发送"
		return nil
	}
	m.sending = true
	m.status = "发送中…"
	s, g, r, bot := m.s, m.g, m.room(), m.bot
	var dest dmThread
	private := m.dm != nil
	if private {
		dest = *m.dm
	}
	reply := r.reply
	ref := r.draftRef()
	id := 119450
	if len(r.messages) > 0 {
		id = max(id, r.messages[len(r.messages)-1].ID+1)
	}
	return func() tea.Msg {
		var file []byte
		if draftFile != nil {
			file = draftFile.data
		}
		var e error
		if path != "" {
			file, e = localFile(path)
			if e != nil {
				return posted{err: e}
			}
		}
		if s != nil {
			if private {
				if draftFile != nil && draftFile.source != nil {
					return posted{err: errors.New("私信不支持转发群聊附件")}
				}
				msg, thread, e := s.postDM(dest, text, reply, draftFile, file, "")
				return posted{m: msg, thread: thread, err: e}
			}
			if draftFile != nil && draftFile.source != nil {
				msg, e := s.postSavedTo(g, text, reply, *draftFile.source, bot)
				return posted{m: msg, err: e}
			}
			if draftFile != nil {
				msg, e := s.postAttachments(g, text, reply, draftFile, bot)
				return posted{m: msg, err: e}
			}
			msg, e := s.postFile(g, text, reply, file, "", bot)
			return posted{m: msg, err: e}
		}
		msg := message{ID: id, Body: text, Mine: true, CanEdit: true, CanDelete: true, User: user{Username: "me", Name: "晴川"}, Created: time.Now().Unix()}
		if reply != 0 {
			msg.Reply = &ref
		}
		result := posted{m: msg, demoPics: map[string]*picture{}}
		if draftFile == nil && file != nil {
			draftFile, e = preparePaste(file)
			if e != nil {
				return posted{err: e}
			}
		}
		for i, a := range draftFile.items() {
			if a.poster != nil {
				return posted{err: errors.New("发送视频请先登录")}
			}
			img, format, err := decodePreview(a.data)
			if err != nil {
				return posted{err: err}
			}
			u := fmt.Sprintf("/img/demo-%d-%d-%d", g, id, i)
			item := media{U: u}
			if a.blur {
				item.B = 1
			}
			if a.car {
				item.C = 1
			}
			result.m.Media = append(result.m.Media, item)
			p := &picture{url: u, img: img, info: imageInfo(img, format, len(a.data))}
			if format == "gif" {
				p.gifData = a.data
				p.isGIF = true
				result.m.Media[i].K = "g"
			}
			result.demoPics[u] = p
		}
		return result
	}
}
func (m *model) updateMessage(raw tea.Msg) (tea.Model, tea.Cmd) {
	defer m.promptUpdate()
	switch v := raw.(type) {
	case gifReady:
		m.gifLoading--
		a := v.slot
		if a.poster == nil {
			return m, nil
		}
		if v.frames == nil {
			a.poster.gifFailed = true
			delete(m.autoplay, a.poster)
			return m, nil
		}
		a.gif, a.ready = v.frames, true
		return m, m.nextGIF(a)
	case gifPulse:
		if v.slot.generation == v.generation {
			return m, m.nextGIF(v.slot)
		}
		return m, nil
	}
	if m.switching {
		switch raw.(type) {
		case swapResult, tea.WindowSizeMsg, *reactionResult:
		default:
			return m, nil
		}
	}
	switch v := raw.(type) {
	case dmSearchTick:
		return m, m.findDMContacts(v)
	case dmSearchResult:
		m.applyDMContacts(v)
		return m, nil
	case dmPaste:
		if m.page != nil && m.page == v.page && m.page.search != nil && m.page.search.revision == v.revision {
			if v.err != nil {
				m.page.info = "无法读取剪贴板"
				return m, nil
			}
			return m, m.contactKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(v.text), Paste: true})
		}
		return m, nil
	case dmSync:
		return m, m.applyDMSync(v)
	case chatRead:
		m.readChat(v)
		return m, nil
	case releaseCheck:
		if m.downloading || m.staged != nil || m.installed || v.source != nil && v.source != route(m.ctx) {
			return m, nil
		}
		m.checking = false
		m.release = v.release
		m.updateError = v.err
		if m.autoDownload && m.release != nil {
			return m, m.downloadUpdate()
		}
		m.refreshUpdatePanel()
		return m, nil
	case upgradeProgress:
		if m.downloading {
			m.progress = int(v)
		}
	case updateDownload:
		m.finishDownload(v)
	case swapTick:
		return m, m.trySwitch()
	case swapResult:
		if v.err != nil {
			m.switching, m.switchWanted = false, false
			m.updateError = v.err
			m.status = "无法启动新版，旧版仍可用 · /update 重试"
			m.refreshUpdatePanel()
			if m.mode == "chat" {
				m.loading, m.syncing, m.checkingDM = false, false, false
				m.serial++
				return m, later(time.Second)
			}
			return m, nil
		}
		m.next = v.child
		m.progress = 100
		return m, tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return tea.Quit() })
	case favoriteIndex:
		if m.s == v.session && m.favoriteIDs == nil {
			m.favoriteIDs = v.ids
		}
		return m, nil
	case stickerInventory:
		return m, m.startPreload(v)
	case savedThumbnail:
		if m.s == v.session {
			m.cacheThumbnails([]packReady{v.thumb})
		}
		return m, nil
	case packProgress:
		if m.preload != v.job {
			return m, nil
		}
		v.job.done += v.done
		v.job.failed += v.failed
		v.job.hits += v.hits
		m.cacheThumbnails(v.thumbs)
		return m, m.nextSticker()
	case packDiskPage:
		return m, m.applyPackDisk(v)
	case packReady:
		return m, m.packLoaded(v)
	case stickerSync:
		return m, m.syncStickers(v)
	case stickerReady:
		return m, m.gridReady(v)
	case clipResult:
		return m, m.videoReady(v)
	case clipTick:
		if m.player == v.p && v.generation == v.p.generation && !v.p.paused {
			return m, m.sampleVideo()
		}
		return m, nil
	case pageFrame:
		return m, m.frameReady(v)
	case pageTick:
		if m.siteView == v.screen && v.screen.generation == v.generation && !v.screen.busy {
			return m, m.siteInput()
		}
	case tea.WindowSizeMsg:
		if m.scroll > 0 && m.resizeAnchor.id == 0 && len(m.bodyRows) > 0 && m.page == nil && !m.menu && !m.zoom {
			last := m.bodyRows[len(m.bodyRows)-1]
			if last.id == m.room().selected && last.text != "" {
				m.resizeAnchor = last
			}
		}
		m.resizePending = m.resizeAnchor.id != 0
		m.lastClick = bodyClick{}
		m.focusID = 0
		m.selection = nil
		if m.page != nil && m.page.editor != nil {
			m.page.editor.dragging = false
		}
		m.pressedPanel = nil
		m.down = target{}
		m.dragging = false
		m.w, m.h = windowBounds(v.Width, v.Height)
		if m.slash != nil {
			m.slash.field.Width = max(8, m.w-7)
			m.slash.field.SetCursor(m.slash.field.Position())
		}
		m.input.Width = max(8, m.w-7)
		if m.mode == "name" || m.mode == "password" {
			m.input.Width = max(1, min(36, m.w-8))
		}
		m.input.SetCursor(m.input.Position())
		for p := m.page; p != nil; p = p.back {
			if p.grid != nil {
				return m, m.gridPageFor(p, p.pick)
			}
			if p.pack != nil {
				return m, m.packPage(p, p.pick)
			}
		}
		if m.siteView != nil {
			m.siteView.cols, m.siteView.rows = 0, 0
			m.siteView.pickerDown = 0
			if d := m.siteView.modal; d != nil {
				d.down = 0
			}
			return m, m.siteInput()
		}
	case connected:
		if v.err != nil {
			m.mode = "start"
			m.status = v.err.Error()
			return m, nil
		}
		m.mode = "chat"
		m.graphicsHint = false
		m.s = v.s
		m.status = ""
		if endpoint := os.Getenv("JINHUAN_STICKER_CACHE"); endpoint != "" {
			m.s.cacheOrigin, _ = originOf(endpoint)
		}
		m.groups = v.groups
		m.g = v.groups[0].ID
		m.openPositions()
		if h := m.pendingWorkspace; h != nil {
			m.pendingWorkspace = nil
			if h.Account == m.s.account && m.restoreWorkspace(h) != nil {
				m.status = "已登录，无法恢复原会话草稿"
			}
		}
		if v.s.loginWarning != "" {
			m.status = v.s.loginWarning
		}
		m.applyTheme()
		return m, tea.Batch(m.enterHistory(), later(time.Second), m.preloadStickers(), m.s.readFavoriteIndex)
	case groupSync:
		m.synced(v)
	case tick:
		if g := m.abyssGroup(); g != nil && !g.needsJoin && g.expired() && !m.pending && !m.sending && !m.pasting {
			return m, tea.Batch(m.checkAbyss(), later(650*time.Millisecond))
		}
		m.remember()
		if m.s != nil && m.s.ctx.Err() != nil {
			m.stopBridge()
			m.status = "独立窗口已关闭，请退出后重新登录"
			return m, nil
		}
		return m, tea.Batch(m.previewLinks(), m.syncDM(), m.syncGroups(), m.refresh(0), later(650*time.Millisecond))
	case update:
		if v.serial != m.serial {
			return m, nil
		}
		m.loading = false
		if v.err != nil {
			m.status = v.err.Error()
			if errors.Is(v.err, errAccess) || errors.Is(v.err, errLogin) {
				m.stopBridge()
				if m.siteView != nil {
					old := m.siteView
					m.siteView = nil
					go old.cancel()
				}
				m.page = nil
				m.mention = false
				m.stopPlayback()
				m.selection = nil
				m.room().members = nil
				m.room().alertState = alertState{}
				m.shown = nil
				m.room().messages = nil
				m.room().after = 0
				m.room().since = 0
				m.zoom = false
				m.cache = map[string]*picture{}
			}
			m.live = false
			m.lastRead = time.Now()
			m.hits = nil
			if errors.Is(v.err, errAccess) && m.abyssGroup() != nil && !m.pending {
				return m, m.inspectAbyss(true)
			}
			return m, nil
		}
		if !v.older {
			m.live = v.live
		}
		if v.subscribed {
			m.lastSocket = time.Now()
		}
		if !v.read {
			return m, m.prefetchHistory()
		}
		if m.status == errAccess.Error() {
			m.status = ""
		}
		r := m.room()
		if m.bot && !v.older {
			m.botManage = v.h.CanManage
		}
		if (m.selection != nil || m.focusID != 0) && r.selected == 0 && len(r.messages) > 0 {
			last := r.messages[len(r.messages)-1].ID
			for _, item := range v.h.Items {
				if item.ID > last {
					r.selected = last
					break
				}
			}
		}
		if m.dm != nil {
			r.dmOpened = true
			r.receipt = max(r.receipt, v.dmRead)
			if v.firstDM > 0 {
				r.selected = v.firstDM
			}
		}
		if !v.older && !m.bot && m.dm == nil {
			r.receipt = max(r.receipt, v.h.LastRead)
			r.liveCounts(v.h.Items, v.h.Changed)
		}
		r.merge(v.h.Items)
		if !v.older {
			r.ahead = v.h.MoreAfter
			if r.selected != 0 && (len(r.messages) == 0 || r.messages[r.current()].ID != r.selected) {
				// History may be trimmed. Resume at the next accessible message.
				anchor := r.selected
				r.selected, m.scroll = 0, 0
				for _, msg := range r.messages {
					if msg.ID >= anchor {
						r.selected = msg.ID
						break
					}
				}
			}
			if r.after == 0 && !r.ahead && m.scroll == 0 && r.current() == len(r.messages)-1 && m.dm == nil && !m.bot {
				r.selected = 0
			}
		}
		if v.older {
			if len(v.h.Items) == 0 && len(r.messages) > 0 {
				r.oldest = r.messages[0].ID
				if r.current() == 0 {
					m.status = "已经到最早一条了"
				}
			}
			return m, m.images()
		}
		for _, patch := range v.h.Changed {
			for i, msg := range r.messages {
				if msg.ID == patch.ID {
					if m.dm != nil && patch.Deleted && r.reply == msg.ID {
						r.clearReply()
					}
					if msg.Body == patch.Body && !patch.Deleted {
						patch.links = msg.links
					}
					r.messages[i] = patch
					break
				}
			}
		}
		if m.player != nil && m.currentPlaybackURL() != m.player.url {
			m.stopPlayback()
		}
		for _, msg := range v.h.Items {
			r.after = max(r.after, msg.ID)
		}
		r.since = v.h.Now
		m.lastRead = time.Now()
		if m.dm == nil && (v.h.More || v.h.MoreAfter) && len(v.h.Items) >= 100 {
			m.lastRead = time.Time{}
		}
		return m, tea.Batch(m.images(), m.prefetchHistory())
	case *reactionResult:
		return m, m.applyResponders(v)
	case dropResult:
		return m, m.applyDrop(v)
	case linkResult:
		m.linkJobs--
		if v.serial == m.serial && m.dm == nil && !m.book.NoLinks {
			for i := range m.room().messages {
				item := &m.room().messages[i]
				if item.ID == v.id && item.Body == v.body && !item.Deleted {
					for index, card := range v.cards {
						if card.dropID != "" && index < len(item.links) && item.links[index].endpoint == card.endpoint {
							v.cards[index] = item.links[index]
							continue
						}
						for _, pic := range card.pictures {
							if previewMediaPath.MatchString(pic.U) {
								delete(m.cache, pic.U)
							}
						}
					}
					item.links = v.cards
					break
				}
			}
		}
		return m, m.images()
	case picture:
		if _, requested := m.cache[v.url]; requested {
			if len(v.gifData) > 0 {
				total := len(v.gifData)
				for _, p := range m.cache {
					if p != nil {
						total += len(p.gifData)
					}
				}
				if total > 32<<20 {
					v.gifData = nil
				}
			}
			m.cache[v.url] = &v
		}
		m.active--
		return m, m.images()
	case notice:
		m.status = string(v)
	case pasteResult:
		return m, m.finishPaste(v)
	case posted:
		m.sending = false
		if v.err != nil {
			m.status = v.err.Error()
			return m, nil
		}
		for u, p := range v.demoPics {
			m.cache[u] = p
		}
		if v.thread > 0 && m.dm != nil {
			m.dmSent(v.thread)
		}
		m.mergeSent(v.m)
		if v.repeated {
			m.status = "已 +1"
			return m, m.images()
		}
		m.room().clearReply()
		m.room().file = nil
		m.draftShown = nil
		m.typing = false
		m.index = 0
		m.input.Reset()
		switch {
		case v.m.BotSpace && !m.bot:
			m.status = "已发送到 BOT 空间"
		case m.mode == "chat" && m.book.MyRainbow && m.dm == nil && m.g != 1 && m.abyssGroup() == nil && v.m.CLIStyle == "":
			m.status = "已发送 · 站点未返回装扮，仅本机预览"
		case m.readingHistory():
			m.status = "已发送"
		default:
			m.status = ""
		}
		return m, m.images()
	case roster:
		r := m.rooms[v.group]
		if r != nil {
			r.fetching = false
			if v.err == nil {
				r.members = v.members
				r.fetched = time.Now()
			} else if v.group == m.roomKey() {
				m.status = "成员列表加载失败，可手动输入 @用户名"
			}
		}
	case pathCandidate:
		return m, m.acceptCandidate(v)
	case complete:
		m.pending = false
		if v.err != nil {
			return m, m.report(v.err)
		}
		if v.apply != nil {
			return m, v.apply()
		}
	case escapeTimeout:
		if m.escAt.Equal(time.Time(v)) {
			m.escAt = time.Time{}
			return m, m.key(tea.KeyMsg{Type: tea.KeyEsc})
		}
	case resumed:
		m.hidden = false
		m.status = string(v)
		if m.siteView != nil {
			return m, tea.Batch(tea.ClearScreen, m.siteInput())
		}
		return m, tea.ClearScreen
	case tea.MouseMsg:
		if m.announcement {
			return m, m.announcementMouse(v)
		}
		if !m.hidden && !m.pending {
			if v.Action == tea.MouseActionPress {
				m.graphicsHint = false
			}
			if m.siteView != nil {
				return m, m.siteMouse(v)
			}
			if m.page != nil {
				return m, m.popupMouse(v)
			}
			return m, m.mouse(v)
		}
	case tea.KeyMsg:
		if m.announcement {
			switch v.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "down", "right", "j", "pgdown":
				m.turnAnnouncement(1)
			case "up", "left", "k", "pgup":
				m.turnAnnouncement(-1)
			case "enter", "esc", "q":
				return m, m.closeAnnouncement()
			}
			return m, nil
		}
		m.graphicsHint = false
		m.pressedPanel = nil
		return m, m.handleKey(v)
	default:
		var cmd tea.Cmd
		m.input.Model, cmd = m.input.Model.Update(raw)
		return m, cmd
	}
	return m, nil
}
func (m *model) resetInput() {
	m.input.Reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = "写点什么…"
	m.input.Width = max(8, m.w-7)
}
func (m *model) key(k tea.KeyMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	if m.mode == "name" || m.mode == "password" {
		if key == "tab" {
			m.toggleLogin()
			return nil
		}
		if key == "esc" {
			m.loginPrefs = loginPrefs{}
			m.loginName = ""
			m.status = ""
			m.mode = "start"
			m.resetInput()
			return nil
		}
		if key == "enter" {
			val := m.loginValue()
			if val == "" {
				return nil
			}
			if m.mode == "name" {
				m.loginName = strings.TrimSpace(val)
				m.mode = "password"
				m.input.Reset()
				m.input.Placeholder = "输入登录密码"
				m.input.EchoMode = textinput.EchoPassword
				m.input.EchoCharacter = '*'
				if m.useSaved && m.savedLogin.Name != m.loginName {
					m.rememberLogin = false
				}
				m.useSaved = m.rememberLogin && m.loginName == m.savedLogin.Name && m.savedLogin.Name != ""
				return nil
			}
			m.mode = "signing"
			name, site, ctx := m.loginName, m.site, m.ctx
			m.loginName = ""
			save := m.rememberLogin && !m.memoryOnly && (!m.useSaved || m.input.Model.Value() != "")
			m.loginPrefs = loginPrefs{}
			m.resetInput()
			return func() tea.Msg {
				c := passwordLogin(ctx, site, name, val)
				if c.err == nil && save && saveLogin(site, loginPair{name, val}) != nil {
					c.s.loginWarning = "登录成功，但系统凭据库不可用，未保存密码"
				}
				return c
			}
		}
		if m.useSaved && (k.Type == tea.KeyRunes || k.Type == tea.KeyBackspace || k.Type == tea.KeyDelete || key == "ctrl+v" || key == "ctrl+u" || key == "ctrl+w" || key == " ") {
			m.useSaved = false
			if m.mode == "name" {
				m.rememberLogin = false
				m.status = "已切换账号，原账密仍保留"
			}
		}
		var cmd tea.Cmd
		m.input.Model, cmd = m.input.Model.Update(k)
		return cmd
	}
	if m.mode == "signing" {
		return nil
	}
	if m.mode == "login" {
		if key == "esc" {
			return tea.Quit
		}
		return nil
	}
	if m.mode == "start" {
		if m.pending {
			return nil
		}
		if m.page != nil {
			return m.panelKey(k)
		}
		switch key {
		case "7":
			return m.proxyMenu()
		case "4":
			return m.updatesMenu()
		case "5":
			return m.confirmClear()
		case "6":
			m.memoryOnly = !m.memoryOnly
			m.status = ""
			return nil
		case "1", "enter":
			if route(m.ctx).value == blockedMode {
				return m.report(errProxyLocked)
			}
			m.status = ""
			m.mode = "name"
			m.loadLogin()
			m.input.Placeholder = "输入尽欢登录名"
			m.input.Width = max(1, min(36, m.w-8))
		case "3":
			if route(m.ctx).value == blockedMode {
				return m.report(errProxyLocked)
			}
			return m.connect()
		case "2", "d":
			m.demo()
			m.status = ""
		case "q", "esc":
			return tea.Quit
		}
		return nil
	}
	if m.siteView != nil {
		return m.siteKey(k)
	}
	if m.pending {
		return nil
	}
	if m.page != nil {
		return m.panelKey(k)
	}
	if m.slash == nil && !k.Paste && (key == "B" || key == "b") && !m.menu && !m.help && (m.zoom || !m.typing) {
		return m.toggleMask()
	}
	if m.help {
		m.help = false
		return nil
	}
	if m.sending || m.pasting {
		return nil
	}
	m.status = ""
	if imagePasteKey(k) && !m.zoom && !m.menu {
		m.mention = false
		m.slash = nil
		return m.paste(false)
	}
	r := m.room()
	if m.mention {
		if handled := m.mentionKey(key); handled {
			return nil
		}
	}
	if m.menu {
		start, count := m.menuPage()
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			n := int(key[0] - '1')
			if n < count {
				return m.change(start + n)
			}
			return nil
		}
		switch key {
		case "k", "up":
			m.choice = max(0, m.choice-1)
		case "j", "down":
			m.choice = min(len(m.groups)-1, m.choice+1)
		case "n", "right":
			m.choice = min(len(m.groups)-1, start+count)
		case "b", "left":
			m.choice = max(0, start-1)
		case "enter":
			return m.change(m.choice)
		case "g", "q", "esc", "tab":
			m.menu = false
		}
		return nil
	}
	i := m.actionIndex()
	if m.zoom {
		if key == "esc" || key == "v" || key == "q" || key == "enter" || key == "ctrl+g" {
			return m.closePhoto()
		}
		i = m.photoMessage()
		if i < 0 || len(r.messages[i].pics()) == 0 {
			m.stopPlayback()
			m.zoom = false
			return nil
		}
		pics := r.messages[i].pics()
		m.index = min(m.index, len(pics)-1)
		switch strings.ToLower(key) {
		case "t", " ", "space", "n", "h", "l":
			key = strings.ToLower(key)
			if key == " " || key == "space" {
				key = "t"
			}
			return m.playControl(key)
		case "c":
			return m.copyImage(r.messages[i], m.index, m.rawPhoto)
		case "y":
			if pics[m.index].linked {
				return m.report(errors.New("链接预览不支持下载"))
			}
			if r.messages[i].ViewOnly {
				return m.report(fmt.Errorf("仅可查看此图片"))
			}
			pic := pics[m.index]
			if m.s == nil || m.covered(r.messages[i].ID, m.index) {
				m.status = "请先揭开附件"
				return nil
			}
			u := pic.U
			if m.rawPhoto {
				u = pic.originalURL()
			}
			if pic.video() {
				u = pic.V
			}
			return m.download(u, "")
		case "s":
			pic := pics[m.index]
			if pic.linked || r.messages[i].ViewOnly || pic.B != 0 || pic.K == "v" || pic.video() {
				m.status = "该图片无法添加表情"
				return nil
			}
			return m.addSticker(r.messages[i].ID, m.index, pic.U)
		case "p":
			if m.cell.w > 0 {
				m.blocks = !m.blocks
				m.resetScale()
			} else {
				m.status = "终端未报告 Sixel 支持，可用 o 打开原图"
			}
		case "a", "k", "left":
			return m.switchPhoto(-1)
		case "d", "j", "right":
			return m.switchPhoto(1)
		case "z", "0", "+", "=", "-":
			center := m.bounds.Min.Add(m.bounds.Max).Div(2)
			switch key {
			case "+", "=":
				m.magnify(1.25, center)
			case "-":
				m.magnify(.8, center)
			default:
				if m.scale > 1 || key == "0" {
					m.resetScale()
				} else {
					m.magnify(2, center)
				}
			}
		case "r":
			u := pics[m.index].U
			if m.rawPhoto {
				u = pics[m.index].originalURL()
			}
			if p := m.cache[u]; p != nil && p.err != nil {
				delete(m.cache, u)
			}
		case "o":
			if r.messages[i].ViewOnly {
				return m.report(fmt.Errorf("仅可查看此图片"))
			}
			if m.covered(r.messages[i].ID, m.index) {
				m.status = "请先揭开图片"
				return nil
			}
			if safeImage(pics[m.index].O) {
				m.rawPhoto = !m.rawPhoto
				m.resetScale()
				return m.images()
			}
			if m.s != nil && pics[m.index].B == 0 {
				u := pics[m.index].originalURL()
				if match := dropMediaKey.FindStringSubmatch(u); match != nil {
					m.closePhoto()
					return m.confirmExternal("https://drop.lafi.sh/f/" + match[2])
				}
				if strings.HasPrefix(u, "https://") {
					m.closePhoto()
					return m.confirmExternal(u)
				}
				s := m.s
				return func() tea.Msg {
					if e := s.original(u); e != nil {
						return notice(e.Error())
					}
					return notice("已打开原图")
				}
			}
		}
		return m.images()
	}
	if m.slash != nil {
		return m.slashKey(k)
	}
	if (!m.typing || m.input.Value() == "") && k.Type == tea.KeyRunes && !k.Paste && strings.HasPrefix(string(k.Runes), "/") {
		return m.openSlash(string(k.Runes))
	}
	if k.Type == tea.KeyRunes && (k.Paste || len(k.Runes) > 1) && !m.mention {
		if cmd, ok := m.stagePath(string(k.Runes), strings.TrimSpace(m.input.Value()) == "/img"); ok {
			return cmd
		}
	}
	if !m.typing && !k.Paste {
		switch key {
		case "w", "W":
			if m.dm != nil {
				return m.switchRoom(m.g, false)
			}
			return m.enterSite()
		case "m", "M":
			return m.shortcut("more")
		case "f", "F":
			if m.dm != nil {
				return m.dmInbox()
			}
			return m.savedList("")
		case "s", "S":
			return m.shortcut("stickerList")
		case "e", "E":
			if i >= 0 {
				return m.messageMenu(r.messages[i], 0)
			}
			return nil
		case "1", "+":
			return m.repeat(i)
		case "h", "?":
			m.help = true
			return nil
		case "t":
			m.resizeAnchor = bodyLine{}
			m.size = (m.size + 1) % 3
			m.status = "预览大小 · " + []string{"自动", "小", "大"}[m.size]
			m.scroll = 0
			return nil
		case "i":
			m.typing = true
			return nil
		case "g":
			key = "tab"
		case "j":
			key = "down"
		case "k":
			key = "up"

		case "n":
			key = "pgdown"
		case "v":
			key = "ctrl+g"
		case "r":
			key = "ctrl+r"
		case "y":
			return m.paste(false)
		case "u":
			key = "ctrl+u"
		case "l":
			return tea.ClearScreen
		case "q":
			return tea.Quit
		case "x":
			key = "esc"
		case "enter":
			m.typing = true
			return nil
		}
	}
	switch key {
	case "ctrl+v":
		return m.paste(true)
	case "ctrl+l":
		return tea.ClearScreen
	case "tab":
		m.menu = true
		for j, g := range m.groups {
			if g.ID == m.g {
				m.choice = j
			}
		}
		return nil
	case "esc":
		wasTyping := m.typing
		m.typing = false
		if r.file != nil {
			files := r.file.items()
			if r.file.source != nil {
				r.file = nil
			} else {
				m.draftClickFile(len(files)-1, true)
			}
			m.status = "已移除最后一个附件"
			return nil
		}
		if wasTyping {
			return nil
		}
		if r.reply != 0 {
			r.clearReply()
			return nil
		}
		m.index = 0
		return m.latest()
	case "up", "down":
		if m.typing && strings.Contains(m.input.Value(), "\n") {
			return m.input.edit(k, m.w-7)
		}
		m.resizeAnchor = bodyLine{}
		m.focusID = 0
		if i < 0 {
			return nil
		}
		if key == "up" && i == 0 && m.s != nil {
			r.selected = r.messages[0].ID
			return m.refresh(r.selected)
		}
		if key == "up" {
			i = max(0, i-1)
		} else {
			i++
		}
		if i >= len(r.messages) && r.ahead {
			return m.refresh(0)
		}
		if i >= len(r.messages) {
			r.selected = 0
		} else {
			r.selected = r.messages[i].ID
		}
		m.index = 0
		m.scroll = 0
		if key == "up" {
			return m.browse(-1)
		}
		return m.browse(1)
	case "pgup", "pgdown":
		delta := max(1, len(m.hits)-2)
		if key == "pgdown" {
			delta = -delta
		}
		return m.moveRows(delta)
	case "ctrl+r":
		if i >= 0 && !r.messages[i].Deleted {
			r.beginReply(r.messages[i])
			m.typing = true
		}
		return nil
	case "ctrl+g":
		for ; i >= 0; i-- {
			pics := r.messages[i].pics()
			if len(pics) > 0 {
				return m.openPhoto(r.messages[i].ID, 0)
			}
		}
		m.status = "当前没有可预览的图片"
		return nil
	case "ctrl+u":
		if m.input.Value() == "" {
			m.typing = true
			m.input.SetValue("/img ")
			m.input.CursorEnd()
		} else {
			m.status = "请先处理输入框里的草稿"
		}
		return nil
	case "enter":
		return m.submit()
	}
	if k.Type == tea.KeyRunes || k.Type == tea.KeySpace || key == "ctrl+j" || key == "alt+enter" {
		m.typing = true
	}
	cmd := m.input.edit(k, m.w-7)
	if k.Type == tea.KeyRunes {
		if candidate := m.checkPastedPath(); candidate != nil {
			return tea.Batch(cmd, candidate)
		}
	}
	if key == "@" && !k.Paste && m.dm == nil {
		m.mention = true
		m.pick = 0
		return tea.Batch(cmd, m.fetchMembers())
	}
	if m.mention {
		m.pick = 0
		_, _, m.mention = m.query()
	}
	return cmd
}
func run() error {
	site := os.Getenv("JINHUAN_URL")
	if site == "" {
		site = defaultSite
	}
	site, err := originOf(site)
	if err != nil {
		return err
	}
	mode := "start"
	handover := false
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--handoff-v1":
			handover = true
		case "cache-server":
			return serveStickers(site)
		case "login", "chat":
			mode = "name"
		case "web":
			mode = "login"
		case "demo", "--demo":
			mode = "demo"
		case "--version", "-v":
			fmt.Println(version)
			return nil
		default:
			fmt.Println("jinhuan [login | web | demo | cache-server | --version]")
			return nil
		}
	}
	signals, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	var browsers browserTracker
	ctx, cancel := context.WithCancel(context.WithValue(signals, trackerKey{}, &browsers))
	defer cancel()
	cleanSessions(sessionBase())
	var m *model
	if handover {
		m, err = acceptHandoff(ctx, site)
		if err != nil {
			return err
		}
	} else {
		removePrevious()
		proxy := readProxy()
		if proxy == blockedMode {
			mode = "start"
		}
		m = newModel(networkContext(ctx, proxy), site, mode)
		if proxy == blockedMode {
			m.status = errProxyLocked.Error()
		}
		if mode == "name" {
			m.loadLogin()
		}
		m.announcement = needsAnnouncement(mode)
		if m.announcement {
			m.upgradedFrom = lastAnnounced()
		}
		m.cell, m.terminalDark = detectTerminal()
		m.graphicsHint = needsGraphicsHint(m.cell, os.Getenv("JINHUAN_GRAPHICS"))
	}
	m.autoDownload = autoEnabled()
	m.applyTheme()
	program := tea.NewProgram(m, tea.WithoutSignalHandler(), tea.WithContext(ctx), tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(&terminalOutput{File: os.Stdout}), tea.WithFilter(validWindow))
	m.sendUI = program.Send
	_, err = program.Run()
	cancel()
	m.stopBridge()
	m.stopPlayback()
	if m.siteView != nil {
		m.siteView.cancel()
	}
	if m.s != nil {
		if !m.clearOnExit {
			m.remember()
		}
		m.s.close()
		if d := m.s.disk; d != nil {
			d.mu.Lock()
			d.stopped = true
			d.mu.Unlock()
		}
	}
	browsers.wait()
	if m.clearOnExit {
		dir, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		if e = clearLocal(filepath.Join(dir, "jinhuan-cli")); e != nil {
			return fmt.Errorf("清除未完成：%w", e)
		}
		fmt.Println("本机配置和表情缓存已清除。")
	}
	if m.next != nil {
		signalsClosed := signals.Err() != nil
		stopSignals()
		if signalsClosed {
			m.next.input.Close()
			return m.next.cmd.Wait()
		}
		return m.next.activate()
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
