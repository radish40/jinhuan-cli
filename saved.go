package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"image/png"
	"net/url"
	"slices"
	"strings"
	"unicode/utf16"
)

type sticker struct {
	ID                    int `json:"message_id"`
	Index                 int
	URL                   string
	Unavailable, Animated bool
}

func (st sticker) path() string { return fmt.Sprintf("/api/chat/stickers/%d/%d", st.ID, st.Index) }

type savedThumbnail struct {
	session *session
	thumb   packReady
}

func (m *model) addSticker(id, index int, u string) tea.Cmd {
	if m.dm != nil {
		return m.report(fmt.Errorf("私信图片不可加入群聊表情"))
	}
	if m.s == nil {
		st := sticker{ID: id, Index: index, URL: u}
		if !slices.Contains(m.stickers, st) {
			m.stickers = append(m.stickers, st)
		}
		return m.finish("已添加到表情包")
	}
	var out struct{ Item sticker }
	return m.request("POST", msgPath(id)+"/sticker", dict{"index": index}, &out, func() tea.Cmd {
		m.finish("已添加到表情包")
		st := out.Item
		if st.ID != id || st.Index != index || !safeImage(st.URL) {
			return nil
		}
		m.updateSticker(st, true)
		s := m.s
		if m.masked || m.packCache.data["saved:"+st.URL] != nil {
			return nil
		}
		return func() tea.Msg {
			return savedThumbnail{s, packReady{"saved:" + st.URL, s.savedThumb(st.URL)}}
		}
	})
}
func (m *model) fillStickers(p *panel, items []sticker) tea.Cmd {
	pick := 0
	list := false
	if p.grid != nil && len(p.grid.items) > 0 {
		prior := p.grid.items[p.pick]
		pick = max(0, slices.IndexFunc(items, func(x sticker) bool { return x.ID == prior.ID && x.Index == prior.Index }))
		list = p.grid.list
	}
	p.rows = nil
	p.grid = nil
	p.pick = 0
	p.top = 0
	for _, st := range items {
		label := fmt.Sprintf("#%d  第 %d 张", st.ID, st.Index+1)
		if st.Animated {
			label += " · GIF"
		}
		if st.Unavailable {
			label += " · 已失效"
		}
		p.add(label, func() tea.Cmd {
			detail := m.show(label)
			detail.add("移除收藏", func() tea.Cmd { return m.removeSticker(st) })
			if st.Unavailable {
				return nil
			}
			return m.previewSaved(detail, st)
		})
	}
	if len(items) == 0 {
		return nil
	}
	p.grid = &stickerGrid{items: slices.Clone(items), list: list}
	return m.gridPageFor(p, pick)
}
func (m *model) loadSaved(p *panel, u string, stage bool) tea.Cmd {
	if !safeImage(u) {
		return m.report(fmt.Errorf("图片地址不可用"))
	}
	s := m.s
	var f *attachment
	var demo []byte
	if s == nil && m.cache[u] != nil && m.cache[u].img != nil {
		var buf bytes.Buffer
		if e := png.Encode(&buf, m.cache[u].img); e != nil {
			return m.report(e)
		}
		demo = buf.Bytes()
	}
	return m.work(func() error {
		var b []byte
		var e error
		if s == nil {
			b = demo
		} else if e = s.call("raw", u, nil, &b); e != nil {
			return e
		}
		f, e = preparePaste(b)
		return e
	}, func() tea.Cmd {
		p.image = &f.thumb
		if stage {
			p.add("放入输入框 · Enter 再发送", func() tea.Cmd {
				m.finish("")
				return m.finishPaste(pasteResult{file: f})
			})
			p.pick = len(p.rows) - 1
		}
		return nil
	})
}

// Only keep IDs in memory. An explicit list read or a local change takes
// precedence over an older response from the initial background sync.
type favoriteIndex struct {
	session *session
	ids     map[int]bool
}

func (s *session) readFavoriteIndex() tea.Msg {
	result := favoriteIndex{s, map[int]bool{}}
	cursor := ""
	for range 5 {
		var page struct {
			Items []struct{ ID int }
			Next  string
		}
		if s.call("GET", "/api/chat/favorites?before="+url.QueryEscape(cursor), nil, &page) != nil {
			return nil
		}
		for _, item := range page.Items {
			result.ids[item.ID] = true
		}
		if page.Next == "" || page.Next == cursor {
			break
		}
		cursor = page.Next
	}
	return result
}

func (msg message) canFavorite() bool {
	return !msg.Deleted && msg.System == "" && !msg.hasPacket()
}
func (m *model) favoriteMessage(msg message) tea.Cmd {
	if !msg.canFavorite() {
		return m.report(fmt.Errorf("这条消息不能收藏"))
	}
	done := func() tea.Cmd {
		if m.favoriteIDs == nil {
			m.favoriteIDs = make(map[int]bool)
		}
		m.favoriteIDs[msg.ID] = true
		return m.finish("已收藏消息 · 按 F 查看")
	}
	if m.s == nil {
		m.favorites = slices.DeleteFunc(m.favorites, func(x message) bool { return x.ID == msg.ID })
		m.favorites = append([]message{msg}, m.favorites...)
		return done()
	}
	return m.request("POST", msgPath(msg.ID)+"/favorite", dict{}, nil, done)
}
func (m *model) savedList(cursor string) tea.Cmd {
	var out struct {
		Items []struct {
			ID          int
			Body        string
			Unavailable bool
			Attachments []string
		}
		Next string
	}
	apply := func() tea.Cmd {
		p := m.show("消息收藏")
		if m.favoriteIDs == nil || cursor == "" && out.Next == "" {
			m.favoriteIDs = map[int]bool{}
		}
		add := func(msg message, missing bool) {
			m.favoriteIDs[msg.ID] = true
			label := msg.Body
			if label == "" {
				label = "[附件]"
			}
			if missing {
				label = "[来源已失效]"
			}
			p.add(fmt.Sprintf("#%d  %s", msg.ID, label), func() tea.Cmd {
				path := fmt.Sprintf("/api/chat/favorites/%d", msg.ID)
				show := func() tea.Cmd {
					d := m.show("收藏 #" + fmt.Sprint(msg.ID))
					if !missing {
						if len(msg.Media) > 0 && m.s != nil && msg.Version != "" {
							d.add("填入正文和全部附件", func() tea.Cmd {
								if m.room().file != nil {
									return m.report(fmt.Errorf("请先移除已有附件"))
								}
								m.room().file = &attachment{source: &msg}
								return m.insert(msg.Body)
							})
						}
						if msg.Body != "" {
							d.add("预览全文", func() tea.Cmd { m.showText("收藏全文", msg.Body); return nil })
							d.add("填入正文", func() tea.Cmd { return m.insert(msg.Body) })
						}
						for i, pic := range msg.pics() {
							if pic.B == 0 && pic.K != "v" {
								d.add(fmt.Sprintf("预览附件 %d", i+1), func() tea.Cmd { return m.loadSaved(m.show("收藏图片"), pic.U, true) })
							}
						}
					}
					d.add("取消收藏", func() tea.Cmd {
						return m.confirm("取消收藏？", func() tea.Cmd {
							done := func() tea.Cmd { delete(m.favoriteIDs, msg.ID); return m.finish("已取消收藏") }
							if m.s == nil {
								m.favorites = slices.DeleteFunc(m.favorites, func(x message) bool { return x.ID == msg.ID })
								return done()
							}
							return m.request("DELETE", path, nil, nil, done)
						})
					})
					return nil
				}
				if m.s == nil || missing {
					return show()
				}
				var detail struct {
					Body    *string
					Media   []media
					Version string
				}
				return m.request("GET", path+"/media", nil, &detail, func() tea.Cmd {
					msg.Media, msg.Version = detail.Media, detail.Version
					if detail.Body != nil {
						msg.Body = *detail.Body
						return show()
					}
					msg.fixedCaption = true
					// Older servers truncate list entries at 500 UTF-16 units.
					if len(utf16.Encode([]rune(msg.Body))) < 500 && !strings.HasSuffix(msg.Body, "�") {
						return show()
					}
					var full struct {
						Body     string
						Favorite struct {
							ID      int
							Version string
						}
					}
					return m.request("POST", path+"/prepare", dict{"nonce": rand.Text()}, &full, func() tea.Cmd {
						if full.Favorite.ID != msg.ID || full.Favorite.Version != msg.Version {
							return m.report(fmt.Errorf("来源消息已变化，请重新打开收藏"))
						}
						msg.Body = full.Body
						return show()
					})
				})
			})
		}
		if m.s == nil {
			for _, x := range m.favorites {
				add(x, false)
			}
		} else {
			for _, x := range out.Items {
				add(message{ID: x.ID, Body: x.Body}, x.Unavailable)
			}
			if out.Next != "" {
				p.add("下一页", func() tea.Cmd { return m.savedList(out.Next) })
			}
		}
		return nil
	}
	if m.s == nil {
		return apply()
	}
	return m.request("GET", "/api/chat/favorites?before="+strings.TrimSpace(cursor), nil, &out, apply)
}

// Keep the server-side reference until the user confirms sending. The
// service rechecks ownership and version when it copies the attachments.
func (s *session) postSaved(g int, body string, reply int, source message) (message, error) {
	return s.postSavedTo(g, body, reply, source, false)
}
func (s *session) postSavedTo(g int, body string, reply int, source message, bot bool) (message, error) {
	if source.fixedCaption && body != strings.TrimSpace(source.Body) {
		return message{}, fmt.Errorf("本站要求收藏附件使用原配文，草稿已保留。可单独预览图片后加入草稿")
	}
	if source.fixedCaption {
		body = source.Body
	}
	var prepared struct {
		Media    []dict
		Favorite struct {
			ID      int
			Version string
		}
	}
	err := s.call("POST", fmt.Sprintf("/api/chat/favorites/%d/prepare", source.ID), dict{"nonce": rand.Text()}, &prepared)
	if err != nil {
		return message{}, err
	}
	if prepared.Favorite.ID != source.ID || prepared.Favorite.Version != source.Version || len(prepared.Media) == 0 {
		return message{}, fmt.Errorf("来源消息已变化，请重新打开收藏")
	}
	payload := dict{"bot_space": bot, "command_id": rand.Text(), "body": body, "reply_to": reply, "media": prepared.Media, "favorite": dict{"id": source.ID, "version": source.Version, "editedCaption": true}}
	return s.sendPayload(g, payload)
}
