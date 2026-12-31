package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"time"
)

type position struct{ ID, Scroll, Tail, Day int }
type reading struct {
	NoLinks                                bool
	VideoPercent                           int `json:",omitempty"`
	OwnLeft, ClassicColors                 bool
	ShareSource                            bool `json:",omitempty"`
	MyRainbow                              bool `json:",omitempty"`
	HidePeerRainbow                        bool `json:",omitempty"`
	NoRainbow                              bool `json:",omitempty"`
	Title                                  titleSettings
	Theme                                  string
	aead                                   *storageKey
	Pinned, Recent, EmojiOrder, SavedEmoji []string
	EmojiHits                              map[string]emojiUsage
	Mask                                   bool
	Last                                   int
	Rooms                                  map[int]position
	path                                   string
	saved                                  [32]byte
}

func (m *model) openPositions() {
	defer func() {
		for _, g := range m.groups {
			if g.ID == m.book.Last {
				m.g = g.ID
				break
			}
		}
		m.syncChatPresentation()
		m.restore()
	}()
	dir, err := os.UserConfigDir()
	if m.memoryOnly {
		m.status = "不保存模式 · 重登后按服务器已读进度续读"
		return
	}
	if err != nil || m.s.account == "" {
		m.status = "本机记录不可用 · 本次按服务器已读进度续读"
		m.memoryOnly = true
		return
	}
	root := filepath.Join(dir, "jinhuan-cli")
	a, e := localCipher(root)
	if e != nil || migrateLocal(a, root) != nil {
		m.status = "本机密钥或配置不可用，本次仅使用内存"
		m.memoryOnly = true
		return
	}
	key := sha256.Sum256([]byte(m.site + "\x00" + m.s.account))
	p := &m.book
	path := filepath.Join(root, fmt.Sprintf("%x.json.enc", key[:16]))
	if data, e := readRecord(path, settingsLimit); e == nil {
		raw, e := openFileData(a, path, data)
		var restored reading
		if e != nil || json.Unmarshal(raw, &restored) != nil {
			m.memoryOnly = true
			m.status = "读取本机记录失败，保留原文件并使用内存"
			return
		}
		*p = restored
	} else if !errors.Is(e, os.ErrNotExist) {
		m.memoryOnly = true
		m.status = "本机记录不可用，本次仅使用内存"
		return
	}
	p.aead = a
	p.path = path
	m.s.disk = &stickerDisk{aead: a, dir: filepath.Join(root, stickerFolder), scope: fmt.Sprintf("%x", key)}
	m.masked = p.Mask
}

func (m *model) restore() {
	r := m.room()
	pos := m.book.Rooms[m.g]
	for _, g := range m.groups {
		if g.ID != m.g {
			continue
		}
		if g.Abyss != nil && pos.Day != g.Abyss.Day {
			pos = position{}
			delete(m.book.Rooms, m.g)
		}
		r.receipt = max(r.receipt, g.LastRead)
		// Legacy bookmarks have no tail. Preserve intentional scrollback.
		if pos.ID == 0 || pos.Tail > 0 && r.receipt > pos.Tail {
			pos = position{}
			if g.Unread > 0 && (g.Latest == nil || g.Latest.ID > r.receipt) {
				pos.ID = max(1, r.receipt)
			}
		}
		break
	}
	r.selected = pos.ID
	m.scroll = max(0, pos.Scroll)
}

func (m *model) remember() {
	p := &m.book
	if !m.bot && m.dm == nil && m.g > 0 {
		r := m.room()
		if i := r.current(); i >= 0 && (r.selected == 0 || r.messages[i].ID == r.selected) {
			if p.Rooms == nil {
				p.Rooms = map[int]position{}
			}
			day := 0
			if g := m.abyssGroup(); g != nil {
				day = g.Abyss.Day
			}
			p.Last = m.g
			p.Rooms[m.g] = position{Day: day, ID: r.messages[i].ID, Scroll: m.scroll, Tail: max(r.receipt, r.messages[len(r.messages)-1].ID)}
		}
	}
	if p.path == "" || m.memoryOnly {
		return
	}
	data, e := json.Marshal(p)
	digest := sha256.Sum256(data)
	if e != nil || digest == p.saved {
		return
	}
	if saveSettings(p.aead, p.path, data) == nil {
		p.saved = digest
	}
}

func (m *model) readingHistory() bool {
	r := m.room()
	return r.ahead || m.scroll > 0 || r.selected != 0 && r.current() < len(r.messages)-1
}

// Keep the reading anchor, even if the message arrived over the socket
// before the send completed. Never splice a new message into a distant page.
func (m *model) mergeSent(msg message) {
	r := m.room()
	if r.ahead || msg.BotSpace && !m.bot {
		return
	}
	if (m.focusID != 0 || m.selection != nil) && r.selected == 0 && len(r.messages) > 0 {
		r.selected = r.messages[len(r.messages)-1].ID
	} else if !m.readingHistory() {
		r.selected = 0
	}
	if m.dm == nil {
		r.liveCounts([]message{msg}, nil)
	}
	r.merge([]message{msg})
}

// While browsing a distant bookmark, page forward on demand. Jumping to
// latest discards the historical window instead of joining disjoint ranges.
func (m *model) latest() tea.Cmd {
	m.room().direction = 0
	m.resizeAnchor = bodyLine{}
	m.focusID = 0
	r := m.room()
	r.selected = 0
	m.scroll = 0
	if r.ahead {
		r.ahead = false
		r.messages = nil
		r.after, r.since = 0, 0
		m.serial++
		m.loading = false
		m.lastRead = time.Time{}
		return m.refresh(0)
	}
	return m.images()
}
