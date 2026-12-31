package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type dmThread struct {
	ID, Unread, Muted int
	PeerID            int    `json:"peer_id"`
	Username          string `json:"peer_username"`
	Name              string `json:"peer_name"`
	Last              string `json:"last_body"`
	Sender            int    `json:"last_sender"`
}
type dmState struct {
	dm         *dmThread
	dmRooms    map[int]*room
	inbox      []dmThread
	inboxAt    time.Time
	checkingDM bool
	dmEpoch    int
}
type dmList struct{ Threads []dmThread }
type dmSync struct {
	dmList
	epoch, thread, through int
	fetched                bool
}
type dmMessage struct {
	ID      int
	Body    string
	Media   []media
	Deleted bool
	Sender  int   `json:"sender_id"`
	Created int64 `json:"created_at"`
	Reply   *struct {
		ID     int
		Body   string
		Sender int `json:"sender_id"`
	} `json:"reply_to"`
}

func (d dmThread) peer() user { return user{Name: d.Name, Username: d.Username} }
func (d dmThread) convert(s *session, x dmMessage) message {
	who := func(id int) user {
		if id == d.PeerID {
			return d.peer()
		}
		return s.self
	}
	mine := x.Sender != d.PeerID
	msg := message{ID: x.ID, Created: x.Created, User: who(x.Sender), Body: x.Body, Media: x.Media, Mine: mine, Deleted: x.Deleted, CanEdit: mine, CanDelete: mine}
	if x.Reply != nil {
		u := who(x.Reply.Sender)
		msg.Reply = &replyRef{ID: x.Reply.ID, Name: u.Name, Username: u.Username, Text: x.Reply.Body}
	}
	return msg
}
func (m *model) dmInbox() tea.Cmd {
	var list dmList
	return m.request("GET", "/api/dm/threads", nil, &list, func() tea.Cmd {
		m.setInbox(list.Threads)
		p := m.show("私信 · 最近会话")
		p.add("新私信 · 搜索昵称或账号", m.newDMSearch)
		if m.dm != nil {
			p.add("返回群聊", func() tea.Cmd { return m.switchRoom(m.g, false) })
		}
		for _, d := range list.Threads {
			label := d.peer().label()
			if d.Muted != 0 {
				label = "静音 · " + label
			}
			if d.Unread > 0 {
				label = fmt.Sprintf("[%d] ", d.Unread) + label
			}
			p.add(label+"  "+strings.Join(strings.Fields(d.Last), " "), func() tea.Cmd { return m.openDM(d) })
		}
		if len(list.Threads) == 0 {
			p.info = "还没有私信，搜索联系人开始聊天"
		}
		return nil
	})
}
func (m *model) openDM(d dmThread) tea.Cmd {
	if d.PeerID == 0 || m.s == nil {
		return m.report(errors.New("私信联系人不可用"))
	}
	return m.switchConversation(m.g, false, &d)
}
func (m *model) setInbox(list []dmThread) {
	m.inbox = list
	m.inboxAt = time.Now()
	m.dmEpoch++
}
func (m *model) muteDM() tea.Cmd {
	d := m.dm
	mute := d.Muted == 0
	return m.request("PUT", fmt.Sprintf("/api/dm/threads/%d/mute", d.ID), dict{"muted": mute}, nil, func() tea.Cmd {
		d.Muted = 0
		if mute {
			d.Muted = 1
		}
		for i := range m.inbox {
			if m.inbox[i].ID == d.ID {
				m.inbox[i].Muted = d.Muted
			}
		}
		m.dmEpoch++
		if mute {
			return m.finish("私信已静音")
		}
		return m.finish("私信已恢复提醒")
	})
}
func (m *model) syncDM() tea.Cmd {
	if m.s == nil || m.hidden || m.checkingDM || m.siteView != nil {
		return nil
	}
	v := dmSync{epoch: m.dmEpoch}
	if m.dm != nil && m.dm.ID != 0 && !m.loading && !m.menu && m.page == nil && !m.help && !m.zoom && m.slash == nil && m.room().dmOpened {
		v.thread = m.dm.ID
		for _, id := range m.hits {
			if id > m.room().receipt {
				v.through = max(v.through, id)
			}
		}
	}
	poll := time.Since(m.inboxAt) > 6*time.Second
	if !poll && v.through == 0 {
		return nil
	}
	s := m.s
	m.checkingDM = true
	m.inboxAt = time.Now()
	return func() tea.Msg {
		if v.through != 0 && s.call("PUT", fmt.Sprintf("/api/dm/threads/%d/read", v.thread), dict{"through": v.through}, nil) != nil {
			v.through = 0
		}
		if poll || v.through > 0 {
			v.fetched = s.call("GET", "/api/dm/threads", nil, &v.dmList) == nil
		}
		return v
	}
}
func (m *model) applyDMSync(v dmSync) tea.Cmd {
	m.checkingDM = false
	if v.epoch != m.dmEpoch {
		return nil
	}
	if v.fetched {
		m.setInbox(v.Threads)
	}
	if m.dm == nil {
		return nil
	}
	if v.thread == m.dm.ID {
		m.room().receipt = max(m.room().receipt, v.through)
	}
	for _, d := range v.Threads {
		if d.PeerID == m.dm.PeerID && d.ID == m.dm.ID {
			m.dm.Muted = d.Muted
		}
		if d.PeerID == m.dm.PeerID && m.dm.ID == 0 {
			*m.dm = d
			return m.refresh(0)
		}
	}
	return nil
}
func (m *model) refreshDM(before int) tea.Cmd {
	d, s, n := *m.dm, m.s, m.serial
	r := m.room()
	after, since, anchor := r.after, r.since, r.selected
	skipUnread := r.dmOpened
	if d.ID == 0 || before == 0 && ((!r.ahead && time.Since(m.lastRead) < 2*time.Second) || (r.ahead && len(r.messages)-r.current() > lookAhead+1)) {
		m.loading = false
		return nil
	}
	return func() tea.Msg {
		v := update{serial: n, read: true, older: before > 0}
		var data struct {
			Messages, Updates []dmMessage
			Now               int64 `json:"server_now"`

			Thread struct {
				First int `json:"first_unread"`
				Last  int `json:"last_read"`
			}
		}
		path := fmt.Sprintf("/api/dm/threads/%d/messages", d.ID)
		query := ""
		if before > 0 {
			query = fmt.Sprintf("?before=%d", before)
		} else if after > 0 {
			query = fmt.Sprintf("?after=%d&since=%d", after, since)
		}
		if v.err = s.call("GET", path+query, nil, &data); v.err != nil {
			return v
		}
		if query == "" {
			if !skipUnread {
				v.firstDM = data.Thread.First
			}
			if anchor != 0 {
				v.firstDM = anchor
			}
			if v.firstDM > 0 && len(data.Messages) > 0 && v.firstDM < data.Messages[0].ID {
				query = fmt.Sprintf("?after=%d", v.firstDM-1)
				if v.err = s.call("GET", path+query, nil, &data); v.err != nil {
					return v
				}
			}
		}
		v.h.MoreAfter = strings.HasPrefix(query, "?after") && len(data.Messages) >= 100
		if anchor == 0 && v.firstDM > 0 && len(data.Messages) > 0 && data.Messages[len(data.Messages)-1].ID == v.firstDM && !v.h.MoreAfter {
			v.firstDM = 0
		}
		v.h.Now = data.Now
		v.dmRead = data.Thread.Last
		for _, x := range data.Messages {
			v.h.Items = append(v.h.Items, d.convert(s, x))
		}
		for _, x := range data.Updates {
			v.h.Changed = append(v.h.Changed, d.convert(s, x))
		}
		return v
	}
}
func (s *session) postDM(d dmThread, body string, reply int, a *attachment, file []byte, name string) (message, int, error) {
	payload := dict{"body": body, "reply_to": reply, "nonce": rand.Text()}
	if name != "" {
		var result uploadResult
		if e := s.call("upload", "/api/uploads", dict{"file": file, "name": name, "nonce": rand.Text(), "dm": true}, &result); e != nil {
			return message{}, 0, e
		}
		if result.Key == "" {
			return message{}, 0, errors.New("未收到私信文件回执")
		}
		payload["media"] = []dict{{"key": result.Key, "name": name}}
	} else {
		if a == nil && len(file) > 0 {
			var e error
			a, e = preparePaste(file)
			if e != nil {
				return message{}, 0, e
			}
		}
		if a != nil {
			media, e := s.uploadAttachments(a, true)
			if e != nil {
				return message{}, 0, e
			}
			payload["media"] = media
		}
	}
	path := fmt.Sprintf("/api/dm/threads/%d/messages", d.ID)
	if d.ID == 0 {
		path = fmt.Sprintf("/api/dm/users/%d/messages", d.PeerID)
	}
	var result struct {
		Thread  int `json:"thread_id"`
		Message dmMessage
	}
	if e := s.call("POST", path, payload, &result); e != nil {
		return message{}, 0, e
	}
	if result.Message.ID == 0 || result.Thread == 0 || d.ID != 0 && result.Thread != d.ID {
		return message{}, 0, errors.New("未收到私信回执，请核对会话")
	}
	return d.convert(s, result.Message), result.Thread, nil
}
func (m *model) dmSent(id int) {
	m.dm.ID = id
	m.dmEpoch++
	m.inboxAt = time.Time{}
	m.lastRead = time.Time{}
}
func (m *model) dmUnread() (dmThread, int) {
	var latest dmThread
	count := 0
	for _, d := range m.inbox {
		if d.Unread <= 0 || d.Muted != 0 || m.dm != nil && m.dm.ID == d.ID {
			continue
		}
		count += d.Unread
		if latest.ID == 0 {
			latest = d
		}
	}
	return latest, count
}

// Draw only into unused cells. The inbox button remains available on busy rows.
func (m *model) dmPreview(lines []string, top int) {
	d, n := m.dmUnread()
	if n == 0 || m.w < 64 || m.h < 16 || len(lines) < top+2 || m.mention || m.selection != nil {
		return
	}
	width := min(30, m.w/3)
	x := m.w - width - 1
	for y := top; y < top+2; y++ {
		if strings.Contains(lines[y], "\x00") || ansi.StringWidth(lines[y]) >= x-1 {
			return
		}
		for _, t := range m.targets {
			if t.Min.Y <= y && t.Max.Y > y && t.Max.X > x {
				return
			}
		}
	}
	body := strings.Join(strings.Fields(simple(d.Last)), " ")
	if d.Sender != d.PeerID || body == "" {
		body = "点击查看未读私信"
	}
	suffix := fmt.Sprintf(" · %d 未读", d.Unread)
	name := ansi.Truncate(simple(d.peer().label()), max(2, width-2-ansi.StringWidth(suffix)), "…")
	for i, row := range []string{sky("│ " + name + suffix), muted("│ " + body)} {
		y := top + i
		lines[y] = fit(lines[y], x) + fit(row, width)
	}
	m.targets = append(m.targets, region{image.Rect(x, top, x+width, top+2), target{id: d.ID, action: "dmPreview"}})
}
