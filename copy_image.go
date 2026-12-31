package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/image/bmp"
)

// Use the original resolution, including the first frame of animated GIFs.
// The thumbnail cache is downsampled, so only use it for the built-in demo.
func (m *model) copyImage(msg message, index int, original bool) tea.Cmd {
	pics := msg.pics()
	if index < 0 || index >= len(pics) || msg.ViewOnly || pics[index].video() || pics[index].K == "v" {
		return m.report(errors.New("该附件不支持复制图片"))
	}
	if m.covered(msg.ID, index) {
		return m.report(errors.New("请先揭开图片"))
	}
	path := pics[index].U
	if original {
		path = pics[index].originalURL()
	}
	s := m.s
	var demo image.Image
	var local []byte
	if cached := m.cache[path]; cached != nil {
		local = cached.dropData
	}
	if s == nil && m.cache[path] != nil {
		demo = m.cache[path].img
	}
	m.status = "正在复制图片…"
	return m.work(func() error {
		im := demo
		if s != nil {
			b := local
			var err error
			if len(b) == 0 {
				b, err = s.mediaBytes(path)
			}
			if err != nil {
				return err
			}
			cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 50000000/cfg.Height {
				return errors.New("图片无法解码或尺寸过大")
			}
			im, _, err = decodePreview(b)
			if err != nil {
				return err
			}
		}
		if im == nil {
			return noPicture
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return err
		}
		return writeClipboardImage(im, buf.Bytes())
	}, func() tea.Cmd { return m.finish("已复制图片，可粘贴到输入框") })
}

func clipboardDIB(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	// The generic encoder always emits 24-bit BGR scanlines without a palette.
	if err := bmp.Encode(&buf, struct{ image.Image }{im}); err != nil {
		return nil, err
	}
	return buf.Bytes()[14:], nil
}
