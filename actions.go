package main

import (
	"fmt"
	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"slices"

	"strings"
	"time"
)

func (m *model) copyText(text string) tea.Cmd {
	return m.work(func() error { return clipboard.WriteAll(text) }, func() tea.Cmd { return m.finish("已复制") })
}
func (m *model) messageMenu(msg message, index int) tea.Cmd {
	if msg.Deleted {
		return m.finish("消息已撤回")
	}
	p := m.show(fmt.Sprintf("#%d · %s", msg.ID, msg.User.label()))
	id := msg.ID
	p.shortcuts = map[string]func() tea.Cmd{}
	quick := func(label, key string) {
		run := func() tea.Cmd { m.finish(""); return m.messageAction(id, key) }
		p.shortcuts[key] = run
		p.add(label, run)
	}
	quick("回复", "r")
	if msg.Body != "" {
		quick("复制全文", "c")
	}
	m.exileActions(p, msg)
	if msg.Mine && msg.CanEdit {
		p.add("编辑消息", func() tea.Cmd {
			return m.askField("编辑消息", msg.Body, true, func(v string) tea.Cmd {
				if strings.TrimSpace(v) == "" && len(msg.pics()) == 0 {
					return m.report(fmt.Errorf("请填写正文"))
				}
				return m.mutate(msg, "edit", v)
			})
		})
	}
	if msg.CanDelete {
		label := "撤回"
		if !msg.Mine {
			label = "删除"
		}
		p.add(label, func() tea.Cmd {
			return m.confirm(fmt.Sprintf("确认%s #%d？", label, id), func() tea.Cmd { return m.mutate(msg, "delete", "") })
		})
	}
	if strings.TrimSpace(msg.Body) != "" {
		quick("+1 复读", "1")
	}
	if m.dm != nil {
		if msg.Reply != nil {
			p.add("跳到原消息", func() tea.Cmd { return m.jump(msg.Reply.ID) })
		}
		if msg.Body != "" {
			p.add("查看全文", func() tea.Cmd { m.showText("私信全文", msg.Body); return nil })
		}
	} else {
		if !msg.Mine && msg.User.Username != "" && msg.User.Anon == nil && msg.User.ID >= 0 && m.s != nil {
			p.add("私信 @"+msg.User.Username, func() tea.Cmd { return m.dmFromSender(msg.User) })
		}
		p.add("表情回应", func() tea.Cmd { return m.emojiMenu(msg) })
		p.add("短句回应", func() tea.Cmd { return m.shortReply(msg) })
		if msg.canFavorite() {
			if m.favoriteIDs[id] {
				p.add("已收藏 · 查看收藏", func() tea.Cmd { return m.savedList("") })
			} else {
				p.add("收藏消息", func() tea.Cmd { return m.favoriteMessage(msg) })
			}
		}
		quick("@ 发送者", "a")
		p.shortcuts["@"] = p.shortcuts["a"]
		p.shortcuts["+"] = p.shortcuts["1"]
		p.add("引用", func() tea.Cmd {
			body := msg.Body
			if body == "" {
				body = "[图片]"
			}
			name := strings.NewReplacer("\"", "", "[", "", "]", "").Replace(msg.User.label())
			m.room().beginReply(msg)
			return m.insert(fmt.Sprintf("[quote=\"%s, msg:%d\"]%.300s[/quote] ", name, id, body))
		})
		if strings.Contains(msg.Body, "@") && m.s != nil {
			p.add("@ 已读情况", func() tea.Cmd { return m.readers(msg.ID) })
		}
		p.add("查看回复", func() tea.Cmd { return m.showReplies(msg.ID, false) })
		if msg.Reply != nil && msg.Reply.ID > 0 {
			p.add("跳到原消息", func() tea.Cmd { return m.jump(msg.Reply.ID) })
		}
		if msg.hasPacket() {
			p.add("查看红包", func() tea.Cmd { return m.openPacket(id) })
		}
		if msg.Body != "" {
			p.add("查看全文", func() tea.Cmd { m.showText("消息全文", msg.Body); return nil })
		}
	}
	for i, card := range msg.links {
		p.add("链接详情 · "+card.host, func() tea.Cmd { return m.linkInfo(id, i) })
	}
	if pics := msg.pics(); len(pics) > 0 {
		index = min(index, len(pics)-1)
		pic := pics[index]
		if m.shown[target{id, index, "photo"}] {
			p.add("重新遮罩这张图", func() tea.Cmd { delete(m.shown, target{id, index, "photo"}); m.finish(""); return tea.ClearScreen })
		}
		p.add("查看"+pic.kindLabel(), func() tea.Cmd { m.finish(""); return m.openPhoto(id, index) })
		if !msg.ViewOnly && pic.B == 0 && pic.K != "v" && !pic.video() {
			label := "复制原图"
			if pic.animated() {
				label = "复制图片（静态）"
			}
			if safeImage(pic.O) {
				label = "复制当前图片（已打码）"
			}
			p.add(label, func() tea.Cmd { return m.copyImage(msg, index, false) })
			if m.dm == nil && !pic.linked {
				p.add(fmt.Sprintf("添加表情 · 第 %d 张", index+1), func() tea.Cmd { return m.addSticker(id, index, pic.U) })
			}
		}
		if pic.B == 0 && !msg.ViewOnly && !pic.linked {
			p.add("复制图片链接", func() tea.Cmd { return m.copyText(m.site + pic.U) })
			if m.s != nil {
				if pic.video() {
					p.add("下载视频", func() tea.Cmd { return m.download(pic.V, "") })
				}
				p.add("下载图片", func() tea.Cmd { return m.download(pic.U, "") })
				if safeImage(pic.O) {
					p.add("下载打码前的原图", func() tea.Cmd { return m.download(pic.O, "") })
				}
			}
		}
	}
	if m.dm != nil {
		return nil
	}
	if msg.Post != 0 {
		p.add("查看帖子 · 网页", func() tea.Cmd { return m.webPage(fmt.Sprintf("/m/%d", msg.Post)) })
	} else if len(msg.pics()) > 0 || strings.Contains(msg.Body, "https://") {
		p.add("转成帖子", func() tea.Cmd { return m.toPost(msg.ID) })
	}
	if msg.System == "chat_poll" {
		p.add("查看投票", func() tea.Cmd { return m.activity("polls", id) })
	}
	if msg.System == "chat_rollcall" {
		p.add("查看接龙", func() tea.Cmd { return m.activity("rollcalls", id) })
	}
	return nil
}
func (m *model) mutate(msg message, op, value string) tea.Cmd {
	path, verb := msgPath(msg.ID), "POST"
	var body dict
	var out struct{ Message message }
	switch op {
	case "edit":
		verb = "PATCH"
		body = dict{"body": value}
	case "delete":
		verb = "DELETE"
	case "boosts":
		path += "/boosts"
		body = dict{"text": value}
	case "reactions":
		path += "/reactions"
		body = dict{"emoji": value}
	}
	apply := func() tea.Cmd {
		if op == "delete" {
			out.Message = message{ID: msg.ID, Created: msg.Created, User: msg.User, Mine: msg.Mine, Deleted: true}
		}
		if out.Message.ID != msg.ID {
			return m.report(fmt.Errorf("未收到消息回执"))
		}
		if op == "delete" && m.dm == nil {
			m.room().liveCounts(nil, []message{out.Message})
		}
		m.room().merge([]message{out.Message})
		if op == "reactions" && slices.ContainsFunc(out.Message.Reactions, func(r reaction) bool { return r.Emoji == value && r.Mine }) {
			m.usedEmoji(value)
		}
		m.finish("已更新")
		if op == "reactions" {
			return m.images()
		}
		return m.loadResponders()
	}
	if m.dm != nil {
		if !msg.Mine || op != "edit" && op != "delete" {
			return m.report(fmt.Errorf("私信不支持此操作"))
		}
		var data struct{ Message dmMessage }
		return m.request(verb, fmt.Sprintf("/api/dm/messages/%d", msg.ID), body, &data, func() tea.Cmd { out.Message = m.dm.convert(m.s, data.Message); return apply() })
	}
	if m.s != nil {
		return m.request(verb, path, body, &out, apply)
	}
	switch op {
	case "edit":
		msg.Body = value
	case "reactions":
		i := slices.IndexFunc(msg.Reactions, func(r reaction) bool { return r.Emoji == value })
		if i < 0 {
			msg.Reactions = append(msg.Reactions, reaction{Emoji: value, Count: 1, Mine: true, Who: []user{{Username: "me", Name: "晴川"}}})
		} else {
			r := &msg.Reactions[i]
			if r.Mine {
				r.Count--
				r.Who = slices.DeleteFunc(r.Who, func(u user) bool { return u.Username == "me" })
			} else {
				r.Count++
				r.Who = append(r.Who, user{Username: "me", Name: "晴川"})
			}
			r.Mine = !r.Mine
			if r.Count == 0 {
				msg.Reactions = slices.Delete(msg.Reactions, i, i+1)
			}
		}
	case "boosts":
		msg.Boosts = slices.DeleteFunc(msg.Boosts, func(b boost) bool { return b.Mine })
		if value != "" {
			msg.Boosts = append(msg.Boosts, boost{Name: "晴川", Text: value, Mine: true})
		}
	}
	out.Message = msg
	return apply()
}
func (m *model) showReplies(id int, quick bool) tea.Cmd {
	type entry struct {
		ID                   int
		At                   int64
		Image                bool
		Name, Username, Text string
	}
	var out struct{ Items []entry }
	apply := func() tea.Cmd {
		if quick && len(out.Items) == 1 {
			return m.jump(out.Items[0].ID)
		}
		p := m.show(fmt.Sprintf("%d 条回复 · 选择跳转", len(out.Items)))
		for _, x := range out.Items {
			name := user{Name: x.Name, Username: x.Username}.label()
			if x.At > 0 {
				name += "  " + messageTime(time.Unix(x.At, 0), time.Now())
			}
			if x.Text == "" && x.Image {
				x.Text = "[图片]"
			}
			p.add(name+"  "+x.Text, func() tea.Cmd { return m.jump(x.ID) })
		}
		return nil
	}
	if m.s == nil {
		for _, x := range m.room().messages {
			if !x.Deleted && x.Reply != nil && x.Reply.ID == id {
				out.Items = append(out.Items, entry{Name: x.User.label(), ID: x.ID, Text: x.Body})
			}
		}
		return apply()
	}
	return m.request("GET", msgPath(id)+"/replies", nil, &out, apply)
}
