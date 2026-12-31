package main

import (
	"context"
	"encoding/json"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLocalDM(t *testing.T) {
	a, b := localParticipant(t, "testuser"), localParticipant(t, "testpeer")
	a.input.SetValue("群草稿")
	peerMsg, e := b.s.post(8, "群聊入口测试", 0, nil)
	if e != nil {
		t.Fatal(e)
	}
	clickMessage(t, a, "menu", peerMsg.ID)
	choose(t, a, "私信 @fixture-703")
	if a.dm == nil || a.dm.PeerID != 703 || a.page != nil || a.dm.ID != 0 || len(a.room().messages) > 0 {
		t.Fatal("expected empty direct conversation", a.dm)
	}
	runCmd(t, a, a.switchRoom(8, false))
	a.openSlash("/dm")
	runCmd(t, a, a.slashKey(tea.KeyMsg{Type: tea.KeyEnter}))
	choose(t, a, "新私信")
	runCmd(t, a, a.key(letter("fixture-703")))
	choose(t, a, "@fixture-703")
	if a.dm == nil || a.input.Value() != "" {
		t.Fatal(a.View())
	}
	a.input.SetValue("私信首条")
	runCmd(t, a, a.submit())
	if a.dm.ID == 0 || !a.room().messages[0].Mine {
		t.Fatal(a.View())
	}
	runCmd(t, b, b.syncDM())
	if !strings.Contains(ansi.Strip(b.View()), "私信首条") {
		t.Fatal(b.View(), b.inbox)
	}
	runCmd(t, b, clickAt(b, findButton(t, b, "dmPreview", a.dm.ID, 0)))
	if b.dm == nil || len(b.room().messages) != 1 || b.room().messages[0].Mine {
		t.Fatal(b.View(), b.status)
	}
	b.View()
	runCmd(t, b, b.syncDM())
	if b.inbox[0].Unread != 0 {
		t.Fatal("unread", b.inbox)
	}
	if b.syncGroups() != nil {
		t.Fatal("group sync during DM")
	}
	rightMessage(t, b, b.room().messages[0].ID)
	choose(t, b, "回复")
	b.input.SetValue("私信配图")
	b.room().file, e = preparePaste(dusk)
	if e != nil {
		t.Fatal(e)
	}
	runCmd(t, b, b.submit())
	refresh := func(m *model) { m.lastRead = time.Time{}; runCmd(t, m, m.refresh(0)) }
	refresh(a)
	if len(a.room().messages) != 2 {
		t.Fatal(a.View(), a.status)
	}
	msg := a.room().messages[1]
	if msg.Mine || msg.Reply == nil || msg.Reply.Text != "私信首条" || len(msg.pics()) != 1 || !strings.HasPrefix(msg.pics()[0].U, "/api/dm/media/") {
		t.Fatalf("%+v", msg)
	}
	if pic := a.cache[msg.pics()[0].U]; pic == nil || pic.img == nil {
		t.Fatal("image not loaded", pic)
	}
	b.latest()
	rightMessage(t, b, msg.ID)
	choose(t, b, "编辑消息")
	fieldClick(t, b, "修改私信")
	refresh(a)
	if a.room().messages[1].Body != "修改私信" {
		t.Fatal(a.View())
	}
	rightMessage(t, b, msg.ID)
	choose(t, b, "撤回")
	choose(t, b, "确认")
	refresh(a)
	if !a.room().messages[1].Deleted {
		t.Fatal(a.View())
	}
	a.View()
	runCmd(t, a, a.syncDM())
	a.mainMenu()
	choose(t, a, "静音当前会话")
	a.input.SetValue("私信草稿")
	a.View()
	runCmd(t, a, clickAt(a, findButton(t, a, "dmBack", 0, 0)))
	if a.dm != nil || a.input.Value() != "群草稿" {
		t.Fatal(a.View())
	}
	for _, item := range a.room().messages {
		if strings.Contains(item.Body, "私信") {
			t.Fatal("leaked")
		}
	}
	b.input.SetValue("静音私信")
	runCmd(t, b, b.submit())
	a.inboxAt = time.Time{}
	runCmd(t, a, a.syncDM())
	if _, n := a.dmUnread(); n != 0 {
		t.Fatal("muted preview")
	}
	a.View()
	runCmd(t, a, clickAt(a, findButton(t, a, "dmInbox", 0, 0)))
	choose(t, a, "[1] 静音")
	if a.input.Value() != "私信草稿" {
		t.Fatal(a.View())
	}
	a.mainMenu()
	choose(t, a, "取消静音")
	runCmd(t, a, a.switchRoom(8, false))
	clickMessage(t, a, "menu", peerMsg.ID)
	choose(t, a, "私信 @fixture-703")
	if a.dm == nil || a.dm.ID == 0 || a.input.Value() != "私信草稿" || a.page != nil {
		t.Fatal("existing thread not restored")
	}
	t.Log("DM search, notification, read, image, quote, edit, recall, mute and draft isolation passed")
}
func TestDMPreview(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.s = &session{}
	m.inbox = []dmThread{{ID: 1, PeerID: 3, Sender: 3, Name: "白茶", Unread: 2, Last: "预览正文"}, {ID: 2, Unread: 5, Muted: 1, Last: "静音内容"}}
	m.w, m.h = 90, 40
	frame := ansi.Strip(m.View())
	if !strings.Contains(frame, "预览正文") || strings.Contains(frame, "静音内容") || !strings.Contains(frame, "[私信 2]") {
		t.Fatal(frame)
	}
	m.w = 38
	frame = ansi.Strip(m.View())
	if strings.Contains(frame, "预览正文") || !strings.Contains(frame, "[私信 2]") {
		t.Fatal(frame)
	}
	m.w = 90
	lines := []string{"", strings.Repeat("长", 42), ""}
	prior := lines[1]
	m.dmPreview(lines, 1)
	if prior != lines[1] {
		t.Fatal("covered message")
	}
}

func TestLocalBrowserDM(t *testing.T) {
	site := os.Getenv("JH_TEST_LOCAL_SITE")
	if !strings.HasPrefix(site, "http://127.0.0.1:") {
		t.Skip("local fixture only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, _, e := login(ctx, site, true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	d := dmThread{PeerID: 704, Username: "fixture-704"}
	a, e := preparePaste(moon)
	if e != nil {
		t.Fatal(e)
	}
	a.next, e = preparePaste(dusk)
	if e != nil {
		t.Fatal(e)
	}
	msg, id, e := s.postDM(d, "多图私信", 0, a, nil, "")
	if e != nil || id == 0 || len(msg.pics()) != 2 {
		t.Fatal(e, msg)
	}
	p := loadPicture(s, msg.pics()[0].U)().(picture)
	if p.err != nil || p.img == nil {
		t.Fatal(p.err)
	}
	d.ID = id
	msg, _, e = s.postDM(d, "", 0, nil, []byte("private attachment"), "note.txt")
	if e != nil || len(msg.Media) != 1 || msg.Media[0].K != "f" {
		t.Fatal(e, msg)
	}
	var data []byte
	if e = s.call("raw", msg.Media[0].U, nil, &data); e != nil || string(data) != "private attachment" {
		t.Fatal(e, string(data))
	}
}

func TestDMHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/dm/threads/44/read" && r.Method == "PUT" {
			var req struct{ Through int }
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Through != 12 {
				t.Errorf("wrong read cursor: %d", req.Through)
			}
			w.Write([]byte("{}"))
			return
		}
		if r.URL.Path == "/api/dm/threads" {
			w.Write([]byte("{}"))
			return
		}
		if r.URL.Path != "/api/dm/threads/44/messages" {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		q := r.URL.Query()
		start, end := 111, 150
		if q.Has("after") {
			n, _ := strconv.Atoi(q.Get("after"))
			start, end = n+1, min(n+100, 150)
		}
		if q.Has("before") {
			n, _ := strconv.Atoi(q.Get("before"))
			start, end = max(1, n-40), n-1
		}
		var items []dmMessage
		for id := start; id <= end; id++ {
			items = append(items, dmMessage{ID: id, Body: "历史", Sender: 3})
		}
		json.NewEncoder(w).Encode(dict{"messages": items, "thread": dict{"first_unread": 12, "last_read": 11}, "server_now": 100})
	}))
	defer server.Close()
	m := newModel(context.Background(), server.URL, "chat")
	m.s = &session{ctx: m.ctx, origin: server.URL, native: &nativeClient{client: server.Client()}}
	m.g = 44
	runCmd(t, m, m.openDM(dmThread{ID: 44, PeerID: 3}))
	r := m.room()
	if r.selected != 12 || len(r.messages) != 100 || !r.ahead {
		t.Fatal(r.selected, len(r.messages), r.ahead)
	}
	m.View()
	runCmd(t, m, m.syncDM())
	if r.receipt != 12 {
		t.Fatal("first page read cursor", r.receipt)
	}
	runCmd(t, m, m.refresh(12))
	if r.messages[0].ID != 1 || r.selected != 12 {
		t.Fatal("older page")
	}
	runCmd(t, m, m.latest())
	if r.selected != 0 || r.messages[r.current()].ID != 150 || r.ahead {
		t.Fatal("back to bottom")
	}
	runCmd(t, m, m.jump(20))
	if r.selected != 20 {
		t.Fatal("quoted message jump")
	}
}

func TestDMSearchRevision(t *testing.T) {
	m := newModel(context.Background(), defaultSite, "demo")
	m.s = &session{account: "myself"}
	m.w, m.h = 38, 10
	m.input.SetValue("群聊草稿")
	m.show("最近会话")
	m.newDMSearch()
	m.key(letter("小"))
	p := m.page
	old := dmSearchTick{p, p.search.revision, "小"}
	m.key(letter("明"))
	next := dmSearchTick{p, p.search.revision, "小明"}
	if m.findDMContacts(old) != nil || m.pending {
		t.Fatal("stale query or blocked keyboard")
	}
	m.Update(dmSearchResult{next, dmUsers{[]user{{ID: 3, Name: "小明", Username: "xiaoming"}, {ID: 4, Name: "小明", Username: "xiaoming2"}}}, nil})
	m.Update(dmSearchResult{old, dmUsers{[]user{{ID: 7, Username: "wrong"}}}, nil})
	frame := ansi.Strip(m.View())
	if !strings.Contains(frame, "@xiaoming2") || strings.Contains(frame, "wrong") || strings.Contains(frame, "[确认]") || p.field.Value() != "小明" {
		t.Fatal(frame)
	}
	m.key(tea.KeyMsg{Type: tea.KeyDown})
	if p.pick != 1 {
		t.Fatal("down")
	}
	m.key(tea.KeyMsg{Type: tea.KeyBackspace})
	if len(p.rows) != 0 || p.field.Value() != "小" || m.key(tea.KeyMsg{Type: tea.KeyEnter}) != nil || m.dm != nil {
		t.Fatal("stale selection")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(dmSearchResult{next, dmUsers{[]user{{ID: 3, Username: "late"}}}, nil})
	if m.page.title != "最近会话" || m.input.Value() != "群聊草稿" {
		t.Fatal("late results replaced panel")
	}
	m.newDMSearch()
	m.key(letter("@小明"))
	m.applyDMContacts(dmSearchResult{dmSearchTick{m.page, m.page.search.revision, "小明"}, dmUsers{[]user{{ID: 3, Username: "one"}, {ID: 4, Username: "two"}}}, nil})
	m.key(tea.KeyMsg{Type: tea.KeyDown})
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	if m.dm == nil || m.dm.PeerID != 4 || m.page != nil {
		t.Fatal("wrong peer")
	}
}

func TestDMExactSender(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dm/users" || r.Method != "GET" {
			t.Error("unexpected request", r.URL)
		}
		w.Write([]byte(`{"users":[{"id":12,"username":"ann12","name":"ann"},{"id":14,"username":"ann"}]}`))
	}))
	defer srv.Close()
	m := newModel(context.Background(), srv.URL, "chat")
	m.s = newNativeSession(m.ctx, srv.URL)
	defer m.s.close()
	m.g = 8
	m.messageMenu(message{User: user{ID: 5, Username: "anon", Anon: &struct{}{}}}, 0)
	for _, item := range m.page.rows {
		if strings.HasPrefix(item.label, "私信 @") {
			t.Fatal("anonymous sender offered")
		}
	}
	runCmd(t, m, m.dmFromSender(user{Username: "ann"}))
	if m.dm == nil || m.dm.PeerID != 14 {
		t.Fatal("selected fuzzy result", m.dm)
	}
}
