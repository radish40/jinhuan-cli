package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"image"
	"strings"
	"time"
	"unicode"
)

type interaction struct {
	chatTop       int
	chatRegions   []region
	lastClick     bodyClick
	resizeAnchor  bodyLine
	resizePending bool
	focusID       int
	bodyRows      []bodyLine
	selection     *textSelection
	hits          []int
	dragging      bool
	dragY         int
	mention       bool
	pick, menuY   int
	visible       []user
}

// Keep mouse focus separate from the bottom row used for reading history.
func (m *model) actionIndex() int {
	r := m.room()
	id := m.focusID
	if id != 0 {
		for i, msg := range r.messages {
			if msg.ID == id {
				return i
			}
		}
	}
	return r.current()
}

func (m *model) repeat(i int) tea.Cmd {
	r := m.room()
	if i < 0 || i >= len(r.messages) || r.messages[i].Deleted || strings.TrimSpace(r.messages[i].Body) == "" {
		m.status = "只能 +1 文字消息"
		return nil
	}
	body := r.messages[i].Body
	var dest dmThread
	private := m.dm != nil
	if private {
		dest = *m.dm
	}
	s, g, bot, id := m.s, m.g, m.bot, r.messages[len(r.messages)-1].ID+1
	m.sending = true
	m.status = "正在 +1…"
	// Never interpret another user's text as a local command or attach the current draft.
	return func() tea.Msg {
		msg := message{ID: id, Body: body, Mine: true, CanEdit: true, CanDelete: true, User: user{Name: "晴川", Username: "me"}, Created: time.Now().Unix()}
		var err error
		if private {
			msg, thread, e := s.postDM(dest, body, 0, nil, nil, "")
			return posted{m: msg, thread: thread, err: e, repeated: true}
		}
		if s != nil {
			msg, err = s.postFile(g, body, 0, nil, "", bot)
		}
		return posted{m: msg, err: err, repeated: true}
	}
}

func (m *model) messageAction(id int, key string) tea.Cmd {
	r := m.room()
	for i, msg := range r.messages {
		if msg.ID != id || msg.Deleted {
			continue
		}
		switch key {
		case "c":
			if msg.Body != "" {
				return m.copyText(msg.Body)
			}
		case "r", "enter":
			r.beginReply(msg)
			m.typing = true
		case "@", "a":
			m.insertUser(msg.User, m.input.Position())
		case "1", "+":
			return m.repeat(i)
		}
		break
	}
	return nil
}

// Use the last painted viewport, including the narrower viewport above a
// sheet. Each separator row belongs to the nearest visible message.
func (m *model) openMessageAt(v tea.MouseMsg) tea.Cmd {
	y := v.Y - m.chatTop
	if y < 0 || y >= len(m.hits) {
		return nil
	}
	id := m.hits[y]
	if id == 0 && y > 0 {
		id = m.hits[y-1]
	}
	if id == 0 && y+1 < len(m.hits) {
		id = m.hits[y+1]
	}
	if id == 0 {
		return nil
	}
	msg, ok := m.room().replySource(id)
	if !ok {
		return nil
	}
	index := 0
	for _, r := range m.chatRegions {
		if r.id == id && image.Pt(v.X, v.Y).In(r.Rectangle) {
			index = r.index
			break
		}
	}
	m.down = target{}
	m.dragging, m.mention = false, false
	m.selection = nil
	m.pressedPanel = nil
	m.sheetAction = ""
	m.page = nil
	if m.sending || m.pasting {
		m.status = "附件或消息正在处理，请稍后再操作"
		return nil
	}
	return m.messageMenu(msg, index)
}

func (m *model) mouse(v tea.MouseMsg) tea.Cmd {
	if (m.mode == "name" || m.mode == "password") && v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft && m.hit(v.X, v.Y).action == "rememberLogin" {
		m.toggleLogin()
		return nil
	}
	if m.mode == "start" && m.w >= 38 && m.h >= 10 && v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft {
		if hit := m.hit(v.X, v.Y); hit.action != "" {
			return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(hit.action)})
		}
		x, y := v.X-max(2, (m.w-54)/2), v.Y-max(0, (m.h-15)/2)-4
		if x >= 0 && x < 19 && y >= 0 && y <= 4 && y%2 == 0 {
			return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{rune('1' + y/2)}})
		}
	}
	if m.help && v.Action == tea.MouseActionPress {
		m.help = false
		return nil
	}
	if m.help || (m.sending || m.pasting) && v.Button != tea.MouseButtonRight || m.h < 10 || m.w < 38 || (m.mode != "chat" && m.mode != "demo") {
		return nil
	}
	if m.zoom {
		return m.viewerMouse(v)
	}
	if v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonRight && (m.menu || m.slash != nil) {
		if v.Y >= m.chatTop && v.Y < m.chatTop+len(m.hits) {
			m.menu = false
			m.slash = nil
			return m.openMessageAt(v)
		}
		return nil
	}
	if m.menu {
		if v.Action != tea.MouseActionPress {
			return nil
		}
		start, count := m.menuPage()
		top := m.groupMenuTop(count) + 2
		if v.Y < top-2 {
			if v.Button == tea.MouseButtonWheelUp {
				return m.moveRows(3)
			}
			if v.Button == tea.MouseButtonWheelDown {
				return m.moveRows(-3)
			}
		}
		switch v.Button {
		case tea.MouseButtonWheelUp:
			m.choice = max(0, m.choice-1)
		case tea.MouseButtonWheelDown:
			m.choice = min(len(m.groups)-1, m.choice+1)
		case tea.MouseButtonLeft:
			width := min(54, m.w-6)
			left := (m.w - width) / 2
			if v.X >= left && v.X < left+width && v.Y >= top && v.Y < top+count {
				return m.change(start + v.Y - top)
			}
			m.menu = false
		}
		return nil
	}
	if m.slash != nil {
		return m.slashMouse(v)
	}
	if v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft {
		if hit := m.hit(v.X, v.Y); strings.HasPrefix(hit.action, "hint:") {
			m.down, m.origin = hit, image.Pt(v.X, v.Y)
			return nil
		}
	}
	if v.Action == tea.MouseActionRelease && strings.HasPrefix(m.down.action, "hint:") {
		down := m.down
		m.down = target{}
		if down != m.hit(v.X, v.Y) || m.origin != image.Pt(v.X, v.Y) {
			return nil
		}
		key := strings.TrimPrefix(down.action, "hint:")
		switch key {
		case "Ctrl+C", "右键":
			if m.selection != nil {
				return m.copySelection()
			}
			return nil
		case "Esc":
			if m.selection != nil {
				m.selection = nil
				return nil
			}
			return m.key(tea.KeyMsg{Type: tea.KeyEsc})
		case "Tab":
			return m.key(tea.KeyMsg{Type: tea.KeyTab})
		case "up", "down":
			m.mentionKey(key)
			return nil
		}
		return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	}
	if hit := m.hit(v.X, v.Y); hit.action == "dmPreview" {
		if v.Button != tea.MouseButtonLeft {
			return nil
		}
		if v.Action == tea.MouseActionPress {
			m.down = hit
			m.origin = image.Pt(v.X, v.Y)
		} else if v.Action == tea.MouseActionRelease && m.down == hit {
			m.down = target{}
			for _, d := range m.inbox {
				if d.ID == hit.id {
					return m.openDM(d)
				}
			}
		}
		return nil
	}
	if m.selection != nil {
		if handled, cmd := m.selectionMouse(v); handled {
			return cmd
		}
	}
	if v.Action == tea.MouseActionRelease {
		clicked := m.down
		m.down = target{}
		m.dragging = false
		if clicked.action != "" && clicked == m.hit(v.X, v.Y) && image.Pt(v.X, v.Y) == m.origin {
			if k, ok := strings.CutPrefix(clicked.action, "sticker:"); ok {
				if m.masked && !m.shown[clicked] {
					if m.shown == nil {
						m.shown = map[target]bool{}
					}
					m.shown[clicked] = true
					return m.images()
				}
				if pic := m.cache[k]; pic != nil && pic.img != nil {
					p := m.show(m.reactionLabel(k))
					p.image = pic
					p.reveal = true
					p.add("插入输入框", func() tea.Cmd { m.usedEmoji(k); return m.insert(emojiText(k)) })
					if m.masked {
						p.add("重新遮罩", func() tea.Cmd { delete(m.shown, clicked); m.finish(""); return tea.ClearScreen })
					}
				}
				return nil
			}
			if strings.HasPrefix(clicked.action, "rx:") || clicked.action == "boost" {
				for _, msg := range m.room().messages {
					if msg.ID != clicked.id || msg.Deleted {
						continue
					}
					if clicked.action == "boost" {
						return m.shortReply(msg)
					}
					for _, r := range msg.Reactions {
						if "rx:"+r.Emoji == clicked.action {
							return m.mutate(msg, "reactions", r.Emoji)
						}
					}
				}
				return nil
			}
			switch clicked.action {
			case "focus":
				m.focusID = clicked.id
			case "exileYes", "exileNo":
				return m.voteExile(clicked.id, clicked.action == "exileYes")
			case "linkInfo":
				return m.linkInfo(clicked.id, clicked.index)
			case "dropPreview":
				return m.toggleDrop(clicked.id, clicked.index)
			case "packet":
				return m.openPacket(clicked.id)
			case "polls", "rollcalls":
				return m.activity(clicked.action, clicked.id)
			case "file":
				for _, msg := range m.room().messages {
					if msg.ID == clicked.id && !msg.Deleted && clicked.index < len(msg.Media) {
						a := msg.Media[clicked.index]
						if a.K == "f" && m.s != nil {
							return m.confirm("下载 "+a.N+"？", func() tea.Cmd { return m.download(a.U, a.N) })
						}
					}
				}
			case "cancelReply":
				m.room().clearReply()
				return nil
			case "showReply":
				return m.showReply(m.room().draftRef())
			case "jump":
				return m.jump(clicked.id)
			case "replies":
				return m.showReplies(clicked.id, true)
			case "alert":
				return m.nextAlert(clicked.id)
			case "draftMenu":
				return m.draftMenu()
			case "draftThumb":
				return m.draftClickFile(clicked.index, false)
			case "latest":
				m.status = ""
				return m.latest()
			case "emojiPicker", "savedEmoji", "stickerList", "more":
				return m.shortcut(clicked.action)
			case "title":
				return m.titleMenu()
			case "quit":
				return m.confirmExit()
			case "dmInbox":
				return m.dmInbox()
			case "dmBack":
				return m.switchRoom(m.g, false)
			case "mcp":
				return m.bridgeMenu()
			case "updateClient":
				return m.updatesMenu()
			case "send":
				return m.submit()
			case "play", "inlineFrame", "inlineMute", "inlineStop", "inlineBack", "inlineForward":
				return m.inlineControl(clicked)
			case "inlineZoom":
				return m.openPhoto(clicked.id, clicked.index)
			case "photo":
				if m.covered(clicked.id, clicked.index) {
					return m.reveal(clicked.id, clicked.index)
				}
				if _, ok := m.inlineMedia(clicked); ok {
					return m.inlineControl(clicked)
				}
				return m.openPhoto(clicked.id, clicked.index)
			case "mention":
				return m.messageAction(clicked.id, "a")
			}
		}
		return nil
	}
	if v.Action == tea.MouseActionMotion {
		if !m.dragging || v.Button != tea.MouseButtonLeft {
			return nil
		}
		if image.Pt(v.X, v.Y) != m.origin {
			m.down = target{}
		}
		delta := v.Y - m.dragY
		m.dragY = v.Y
		return m.moveRows(delta)
	}
	m.dragging = false
	m.down = target{}
	if v.Button == tea.MouseButtonRight {
		if hit := m.hit(v.X, v.Y); hit.action == "draftThumb" {
			return m.draftClickFile(hit.index, true)
		}
		return m.openMessageAt(v)
	}
	if m.mention {
		n := v.Y - m.menuY
		if v.Button == tea.MouseButtonLeft && n >= 0 && n < len(m.visible) {
			start, _, ok := m.query()
			if ok {
				m.insertUser(m.visible[n], start)
			}
		}
		m.mention = false
		return nil
	}
	if v.Button == tea.MouseButtonLeft {
		if v.Y == 0 {
			if hit := m.hit(v.X, v.Y); hit.action != "" {
				m.down = hit
				m.origin = image.Pt(v.X, v.Y)
				return nil
			}
		}
		if m.bot && v.Y == 0 && v.X < 12 {
			return m.switchRoom(m.g, false)
		}
		if v.Y == 0 {
			return m.key(tea.KeyMsg{Type: tea.KeyTab})
		}
		if hit := m.hit(v.X, v.Y); hit.action == "alert" || hit.action == "showReply" || hit.action == "cancelReply" || hit.action == "emojiPicker" || hit.action == "savedEmoji" || hit.action == "stickerList" || hit.action == "latest" || hit.action == "more" || hit.action == "send" || hit.action == "draftThumb" || hit.action == "draftMenu" {
			m.down = hit
			m.origin = image.Pt(v.X, v.Y)
			return nil
		}
		if v.Y >= m.inputRow() && v.Y < m.inputRow()+m.draftHeight() {
			m.draftClick(v.X-4, v.Y-m.inputRow())
			m.typing = true
			return nil
		}
	}
	y := v.Y - m.feedTop()
	if y < 0 || y >= len(m.hits) {
		return nil
	}
	m.status = ""
	switch v.Button {
	case tea.MouseButtonWheelUp:
		return m.moveRows(3)
	case tea.MouseButtonWheelDown:
		return m.moveRows(-3)
	case tea.MouseButtonLeft:
		if y < len(m.bodyRows) && m.bodyRows[y].contains(v.X) {
			pt := image.Pt(v.X, y)
			m.selection = &textSelection{rows: m.bodyRows, start: pt, dragging: true}
			return nil
		}
		m.dragging = true
		m.dragY = v.Y
		m.origin = image.Pt(v.X, v.Y)
		m.down = m.hit(v.X, v.Y)
	}
	return nil
}

// Anchor the bottom row to a message and an offset within it. Incoming
// messages and prepended history cannot change the anchor's identity.
func (m *model) moveRows(delta int) tea.Cmd {
	m.resizeAnchor = bodyLine{}
	m.focusID = 0
	r := m.room()
	i := r.current()
	if i < 0 || delta == 0 {
		return nil
	}
	r.direction = 1
	if delta > 0 {
		r.direction = -1
	}
	frames := m.frames
	defer func() { m.frames = frames }()
	height := func(i int) int {
		block, _, _ := m.block(r.messages[i], m.w, max(3, len(m.hits)), false)
		return len(block)
	}
	off := min(m.scroll, height(i)-1) + delta
	for off >= height(i) {
		if i == 0 {
			off = max(0, height(i)-2-max(3, len(m.hits)))
			if m.s != nil {
				r.selected = r.messages[0].ID
				m.scroll = off
				return m.refresh(r.selected)
			}
			break
		}
		off -= height(i)
		i--
	}
	for off < 0 {
		if i+1 >= len(r.messages) {
			m.scroll = 0
			if r.ahead {
				return m.refresh(0)
			}
			r.selected = 0
			return m.images()
		}
		i++
		off += height(i)
	}
	if i == 0 {
		off = min(off, max(0, height(i)-2-max(3, len(m.hits))))
	}
	m.scroll = off
	r.selected = r.messages[i].ID
	if i == len(r.messages)-1 && off == 0 && !r.ahead {
		r.selected = 0
	}
	return m.browse(r.direction)
}

type roster struct {
	group   int
	members []user
	err     error
}

func (m *model) fetchMembers() tea.Cmd {
	r := m.room()
	if m.s == nil || r.fetching || time.Since(r.fetched) < time.Minute {
		return nil
	}
	r.fetching = true
	s, g, key := m.s, m.g, m.roomKey()
	return func() tea.Msg {
		var data struct{ Members []user }
		err := s.call("GET", fmt.Sprintf("/api/chat/groups/%d/members?view=mention", g), nil, &data)
		return roster{key, data.Members, err}
	}
}
func (m *model) query() (int, string, bool) {
	text := []rune(m.input.Value())[:m.input.Position()]
	for i := len(text) - 1; i >= 0; i-- {
		if unicode.IsSpace(text[i]) {
			break
		}
		if text[i] == '@' {
			return i, strings.ToLower(string(text[i+1:])), true
		}
	}
	return 0, "", false
}
func (m *model) matches() []user {
	_, q, ok := m.query()
	if !ok {
		return nil
	}
	r := m.room()
	var out []user
	seen := map[string]bool{}
	add := func(u user) {
		if u.Username != "" && !seen[u.Username] && strings.Contains(strings.ToLower(u.Username+" "+u.Name), q) {
			seen[u.Username] = true
			out = append(out, u)
		}
	}
	for i := len(r.messages) - 1; i >= 0; i-- {
		if !r.messages[i].Mine {
			add(r.messages[i].User)
		}
	}
	for _, u := range r.members {
		add(u)
	}
	return out
}
func (m *model) insertUser(u user, start int) {
	m.mention = false
	if u.Username == "" {
		m.status = "该发送者没有可用的用户名"
		return
	}
	text := []rune(m.input.Value())
	head := string(text[:start])
	if start > 0 && !unicode.IsSpace(text[start-1]) {
		head += " "
	}
	head += "@" + simple(u.Username) + " "
	m.input.SetValue(head + string(text[m.input.Position():]))
	m.input.SetCursor(len([]rune(head)))
	m.typing = true
}
func (m *model) mentionKey(key string) bool {
	list := m.matches()
	switch key {
	case "esc":
		m.mention = false
		return true
	case "up":
		m.pick = max(0, m.pick-1)
		return true
	case "down":
		m.pick = max(0, min(len(list)-1, m.pick+1))
		return true
	case "enter", "tab":
		if len(list) > 0 {
			start, _, _ := m.query()
			m.insertUser(list[min(m.pick, len(list)-1)], start)
			return true
		}
		m.mention = false
		return key == "tab"
	case "ctrl+v", "ctrl+u", "ctrl+r", "ctrl+g":
		m.mention = false
	}
	return false
}

func (m *model) overlay(lines []string, bottom int) {
	m.visible = nil
	if m.mention {
		list := m.matches()
		n := min(5, bottom-m.feedTop(), len(list))
		if n == 0 {
			lines[bottom-1] = muted("  无匹配成员 · Esc 关闭")
			if m.room().fetching {
				lines[bottom-1] = muted("  正在读取群成员…")
			}
			return
		}
		m.pick = min(m.pick, len(list)-1)
		start := max(0, m.pick-n+1)
		m.visible = list[start : start+n]
		m.menuY = bottom - n
		for i, u := range m.visible {
			label := fit("  "+simple(u.label()+"  @"+u.Username), min(55, m.w-2))
			lines[m.menuY+i] = sky(label)
			if start+i == m.pick {
				lines[m.menuY+i] = active("> " + label[2:])
			}
		}
	}
}
