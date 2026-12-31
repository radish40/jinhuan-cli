package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type stickerSync struct {
	page       *panel
	generation int
	items      []sticker
	err        error
}

func (d *stickerDisk) savedList() []sticker {
	var items []sticker
	if json.Unmarshal(d.read("favorites", "json", 30*24*time.Hour), &items) != nil {
		return nil
	}
	return items
}
func (d *stickerDisk) saveList(items []sticker) {
	if d == nil {
		return
	}
	if data, e := json.Marshal(items); e == nil {
		d.write("favorites", "json", data)
	}
}
func (d *stickerDisk) forgetSticker(url string) {
	if d == nil || url == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_ = os.Remove(d.path("saved:"+url, "png"))
	_ = os.Remove(d.path("original:"+url, "media"))
}
func (s *session) stickerFile(url string) (*attachment, error) {
	if !safeImage(url) {
		return nil, errors.New("收藏图片地址无效")
	}
	key := "original:" + url
	if data := s.disk.read(key, "media", 30*24*time.Hour); len(data) > 0 {
		if a, e := preparePaste(data); e == nil {
			return a, nil
		}
	}
	var b []byte
	if e := s.call("raw", url, nil, &b); e != nil {
		return nil, e
	}
	a, e := preparePaste(b)
	if e == nil {
		s.disk.write(key, "media", b)
	}
	return a, e
}
func (s *session) verifySticker(st sticker) error {
	var fresh struct{ Item sticker }
	if e := s.call("GET", st.path(), nil, &fresh); e != nil {
		return e
	}
	if fresh.Item.ID != st.ID || fresh.Item.Index != st.Index || fresh.Item.Unavailable || fresh.Item.URL != st.URL || !safeImage(fresh.Item.URL) {
		return errors.New("收藏表情已变更或失效，请重新选择")
	}
	return nil
}

func (m *model) cachedStickers() []sticker {
	if m.stickers == nil {
		m.stickers = m.s.disk.savedList()
	}
	return m.stickers
}

func (m *model) hasSticker(url string) bool {
	return slices.ContainsFunc(m.stickers, func(st sticker) bool {
		return st.URL == url && !st.Unavailable
	})
}

func (m *model) forgetSticker(url string) {
	m.s.disk.forgetSticker(url)
	key := "saved:" + url
	cache := &m.packCache
	if img := cache.data[key]; img != nil {
		cache.bytes -= img.Bounds().Dx() * img.Bounds().Dy() * 4
		delete(cache.data, key)
		cache.order = slices.DeleteFunc(cache.order, func(k string) bool { return k == key })
	}
}

// Discard list responses started before the user added or removed a sticker.
func (m *model) updateSticker(st sticker, added bool) {
	m.stickerGeneration++
	items := slices.DeleteFunc(m.cachedStickers(), func(x sticker) bool {
		return x.ID == st.ID && x.Index == st.Index
	})
	if added {
		items = append([]sticker{st}, items...)
	} else {
		m.forgetSticker(st.URL)
	}
	m.stickers = items
	m.s.disk.saveList(items)
}

func (m *model) stickerList() tea.Cmd {
	p := m.show("收藏的表情 · 选择预览")
	s := m.s
	if s == nil {
		return m.fillStickers(p, m.stickers)
	}
	m.stickerGeneration++
	n := m.stickerGeneration
	items := m.cachedStickers()
	p.info = "正在同步收藏…"
	if len(items) > 0 {
		p.info = "本机缓存 · 正在同步收藏…"
	}
	load := m.fillStickers(p, items)
	return tea.Batch(load, func() tea.Msg {
		var out struct{ Items []sticker }
		e := s.call("GET", "/api/chat/stickers", nil, &out)
		return stickerSync{p, n, out.Items, e}
	})
}
func (m *model) syncStickers(v stickerSync) tea.Cmd {
	if m.s == nil || m.stickerGeneration != v.generation {
		return nil
	}
	p := v.page
	if v.err != nil {
		p.info = "同步失败 · " + v.err.Error()
		return nil
	}
	d := m.s.disk
	m.stickers = v.items
	d.saveList(v.items)
	p.info = ""
	if p.grid != nil {
		if slices.Equal(p.grid.items, v.items) {
			return nil
		}
		for _, old := range p.grid.items {
			if !slices.ContainsFunc(v.items, func(st sticker) bool { return !st.Unavailable && st.URL == old.URL }) {
				m.forgetSticker(old.URL)
			}
		}
	}
	for at := m.page; at != nil; at = at.back {
		if at == p {
			m.pressedPanel = nil
			return m.fillStickers(p, v.items)
		}
	}
	return nil
}
func (m *model) previewSaved(p *panel, st sticker) tea.Cmd {
	s := m.s
	if s == nil {
		return m.loadSaved(p, st.URL, true)
	}
	var file *attachment
	return m.work(func() error {
		var e error
		file, e = s.stickerFile(st.URL)
		return e
	}, func() tea.Cmd {
		file.savedSticker = &st
		p.image = &file.thumb
		p.add("放入输入框 · Enter 再发送", func() tea.Cmd { m.finish(""); return m.finishPaste(pasteResult{file: file}) })
		p.pick = len(p.rows) - 1
		return nil
	})
}
