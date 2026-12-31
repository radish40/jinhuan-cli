package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

const maxAttachments = 12

func (a *attachment) items() []*attachment {
	var items []*attachment
	for ; a != nil; a = a.next {
		items = append(items, a)
	}
	return items
}
func (a *attachment) label() string {
	kind := "图片"
	if a.poster != nil {
		kind = "视频"
	}
	if a.blur {
		kind += " · 模糊发送"
	}
	if a.original != nil {
		kind += " · 含原图"
	}
	return fmt.Sprintf("%s %d×%d", kind, a.width, a.height)
}
func readMedia(path string) ([]byte, error) {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return nil, errors.New("仅支持本地附件")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errors.New("无法打开本地附件")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 20<<20 {
		return nil, errors.New("请选择不超过 20 MB 的文件")
	}
	b, e := io.ReadAll(io.LimitReader(f, 20<<20+1))
	if e != nil || len(b) == 0 || len(b) > 20<<20 {
		return nil, errors.New("附件为空、过大或读取失败")
	}
	return b, nil
}
func prepareMedia(ctx context.Context, b []byte) (*attachment, error) {
	if clipType(b) == "" {
		return preparePaste(b)
	}
	d := newDecoder(ctx)
	defer d.close()
	if e := d.load(b); e != nil {
		return nil, e
	}
	sample, e := d.sample(false, true, 0, 1280, 1280, false)
	if e != nil {
		return nil, e
	}
	a, e := preparePaste(sample.Frame)
	if e != nil {
		return nil, e
	}
	a.poster, a.data = sample.Frame, b
	a.width, a.height = sample.W, sample.H
	return a, nil
}
func readAttachments(ctx context.Context, paths []string, replace bool) pasteResult {
	if len(paths) > maxAttachments {
		return pasteResult{err: errors.New("一条消息最多 12 个附件")}
	}
	var head *attachment
	next := &head
	for _, path := range paths {
		b, e := readMedia(path)
		if e != nil {
			return pasteResult{err: e}
		}
		a, e := prepareMedia(ctx, b)
		if e != nil {
			return pasteResult{err: e}
		}
		*next = a
		next = &a.next
	}
	return pasteResult{file: head, replace: replace}
}
func (m *model) draftMenu() tea.Cmd {
	r := m.room()
	if r.file == nil || r.file.source != nil {
		return nil
	}
	p := m.show("待发送附件 · 选择预览或调整顺序")
	files := r.file.items()
	replace := func(updated []*attachment) tea.Cmd {
		r.file = nil
		next := &r.file
		for _, item := range updated {
			*next = item
			next = &item.next
		}
		*next = nil
		if len(updated) == 1 {
			updated[0].car = false
		}
		m.draftShown = nil
		m.page = p.back
		return m.draftMenu()
	}
	for i, a := range files {
		label := fmt.Sprintf("%d · %s", i+1, a.label())
		p.add(label, func() tea.Cmd {
			q := m.show(label)
			q.image = &a.thumb
			blur := "发出去先模糊"
			if a.blur {
				blur = "取消模糊"
			}
			if m.dm == nil {
				q.add(blur, func() tea.Cmd { a.blur = !a.blur; return replace(files) })
			}
			if a.poster == nil && !strings.HasPrefix(string(a.data[:min(len(a.data), 3)]), "GIF") {
				q.add("局部打码", func() tea.Cmd { return m.editImage(a, func() tea.Cmd { return replace(files) }) })
			}
			if a.original != nil {
				q.add("不附带原图", func() tea.Cmd { a.original = nil; return replace(files) })
			}
			q.add("移除附件", func() tea.Cmd { return replace(append(files[:i], files[i+1:]...)) })
			if i > 0 {
				q.add("向前移动", func() tea.Cmd { files[i], files[i-1] = files[i-1], files[i]; return replace(files) })
			}
			if i+1 < len(files) {
				q.add("向后移动", func() tea.Cmd { files[i], files[i+1] = files[i+1], files[i]; return replace(files) })
			}
			return nil
		})
	}
	if len(files) > 1 && m.dm == nil {
		all := true
		for _, a := range files {
			all = all && a.blur
		}
		label := "全部模糊"
		if all {
			label = "取消全部模糊"
		}
		p.add(label, func() tea.Cmd {
			for _, a := range files {
				a.blur = !all
			}
			return replace(files)
		})
		label = "合成轮播"
		if files[0].car {
			label = "改为平铺"
		}
		p.add(label, func() tea.Cmd {
			car := !files[0].car
			for _, a := range files {
				a.car = car
			}
			return replace(files)
		})
	}
	p.add("继续输入", func() tea.Cmd { m.typing = true; return m.finish("") })
	return nil
}

func (m *model) draftClickFile(index int, remove bool) tea.Cmd {
	r := m.room()
	if m.sending || m.pasting || r.file == nil || r.file.source != nil || index < 0 {
		return nil
	}
	slot := &r.file
	for i := 0; i < index && *slot != nil; i++ {
		slot = &(*slot).next
	}
	a := *slot
	if a == nil {
		return nil
	}
	if remove {
		*slot = a.next
		a.next = nil
		if m.draftShown == a {
			m.draftShown = nil
		}
		if r.file != nil && r.file.next == nil {
			r.file.car = false
		}
		m.status = ""
		if r.file == nil {
			m.status = "已移除附件"
		}
		return nil
	}
	if m.masked && m.draftShown != a {
		m.draftShown = a
		return nil
	}
	m.draftMenu()
	m.page.pick = index
	return m.page.rows[index].run()
}
func (s *session) postAttachments(g int, body string, reply int, a *attachment, bot bool) (message, error) {
	media, e := s.uploadAttachments(a, false)
	if e != nil {
		return message{}, e
	}
	return s.sendPayload(g, dict{"body": body, "reply_to": reply, "command_id": rand.Text(), "bot_space": bot, "media": media})
}

func (s *session) uploadAttachments(a *attachment, private bool) ([]dict, error) {
	files := a.items()
	if len(files) == 0 || len(files) > maxAttachments {
		return nil, errors.New("请选择 1 到 12 个附件")
	}
	for _, f := range files {
		if f.savedSticker != nil {
			if e := s.verifySticker(*f.savedSticker); e != nil {
				return nil, e
			}
		}
	}
	media := make([]dict, 0, len(files))
	upload := func(data []byte, video bool) (string, error) {
		var result uploadResult
		e := s.call("upload", "/api/uploads", dict{"file": data, "video": video, "dm": private, "nonce": rand.Text()}, &result)
		if e == nil && result.Key == "" {
			e = errors.New("未收到附件上传回执")
		}
		return result.Key, e
	}
	for _, f := range files {
		key, e := upload(f.data, f.poster != nil)
		if e != nil {
			return nil, e
		}
		item := dict{"key": key, "w": f.width, "h": f.height}
		if f.blur {
			item["blur"] = 1
		}
		if len(files) > 1 && a.car {
			item["car"] = 1
		}
		if f.original != nil {
			original, e := upload(f.original, false)
			if e != nil {
				return nil, e
			}
			item["orig"] = original
		}
		if f.poster != nil {
			poster, e := upload(f.poster, false)
			if e != nil {
				return nil, e
			}
			item["kind"], item["poster"] = "v", poster
		}
		media = append(media, item)
	}
	return media, nil
}
