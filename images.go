package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	cd "github.com/chromedp/chromedp"
	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"
)

//go:embed assets/dusk.png
var dusk []byte

//go:embed assets/moon.png
var moon []byte

//go:embed assets/morning.png
var morning []byte

func imageInfo(img image.Image, format string, size int) string {
	return fmt.Sprintf("%d×%d  ·  %s  ·  %d KB", img.Bounds().Dx(), img.Bounds().Dy(), strings.ToUpper(format), (size+1023)/1024)
}

type picture struct {
	dropData         []byte
	gifData          []byte
	isGIF, gifFailed bool
	frame            []byte
	info             string
	hd               *raster
	url              string
	img              image.Image
	err              error
	width, height    int
	rendered         []string
}

func (p *picture) lines(w, h int) []string { return p.scaledLines(w, h, 1) }
func (p *picture) scaledLines(w, h int, factor float64) []string {
	if p.img == nil {
		return nil
	}
	b := p.img.Bounds()
	scale := factor * min(float64(w)/float64(b.Dx()), float64(h*2)/float64(b.Dy()))
	cols := max(1, int(float64(b.Dx())*scale))
	rows := max(1, int(float64(b.Dy())*scale+1)/2)
	if p.width == cols && p.height == rows {
		return p.rendered
	}
	thumb := imaging.Resize(p.img, cols*2, rows*2, imaging.Lanczos)
	var lines []string
	for y := 0; y < rows*2; y += 2 {
		var line strings.Builder
		for x := 0; x < cols*2; x += 2 {
			glyph, a, c := splitCell([4]color.NRGBA{thumb.NRGBAAt(x, y), thumb.NRGBAAt(x+1, y), thumb.NRGBAAt(x, y+1), thumb.NRGBAAt(x+1, y+1)})
			fmt.Fprintf(&line, "\033[38;2;%d;%d;%d;48;2;%d;%d;%dm%c", a.R, a.G, a.B, c.R, c.G, c.B, glyph)
		}
		lines = append(lines, line.String()+"\033[0m")
	}
	p.width, p.height, p.rendered = cols, rows, lines
	return lines
}

func localFile(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 20<<20 {
		return nil, errors.New("请选择 20 MB 以内的图片文件")
	}
	b, e := io.ReadAll(io.LimitReader(f, 20<<20+1))
	if e != nil {
		return nil, e
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 50000000 {
		return nil, errors.New("请使用 PNG、JPG、GIF 或 WebP 图片，最多 5000 万像素")
	}
	return b, nil
}

func loadPicture(s *session, u string) tea.Cmd {
	return func() tea.Msg {
		p := picture{url: u}
		var b []byte
		if s == nil {
			b = dusk
		} else if previewMediaPath.MatchString(u) || strings.HasPrefix(u, "https://") {
			b, p.err = s.mediaBytes(u)
			if p.err == nil && clipType(b) != "" {
				var a *attachment
				a, p.err = prepareMedia(s.ctx, b)
				if p.err == nil {
					b = a.poster
				}
			}
		} else if safeImage(u) {
			for i := 0; i < 2; i++ {
				if s.native == nil {
					var web struct {
						Data []byte
						Info string
					}
					p.err = s.call("image", u, nil, &web)
					b, p.info = web.Data, web.Info
				} else {
					p.err = s.call("image", u, nil, &b)
				}
				if p.err == nil {
					break
				}
				if i == 0 {
					time.Sleep(500 * time.Millisecond)
				}
			}
		}
		return decodePicture(p, b)
	}
}

func decodePicture(p picture, b []byte) picture {
	if p.err == nil {
		cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil || int64(cfg.Width)*int64(cfg.Height) > 50000000 {
			p.err = errors.New("图片无法解码或过大，请按 O 查看原图")
		} else {
			p.img, _, p.err = decodePreview(b)
			if format == "gif" && p.err == nil {
				p.isGIF = true
				p.gifData = b
			}
			if p.err == nil && p.info == "" {
				p.info = imageInfo(p.img, format, len(b))
			}
			if p.err == nil && (cfg.Width > 1280 || cfg.Height > 1280) {
				p.img = imaging.Fit(p.img, 1280, 1280, imaging.Lanczos)
			}
		}
	}
	return p
}

func (s *session) original(path string) error {

	if !safeImage(path) && !previewMediaPath.MatchString(path) {
		return errors.New("图片路径无效")
	}
	if s.native != nil {
		return s.viewNative(path)
	}
	tab, cancel := cd.NewContext(s.ctx)
	// Keep only this tab alive until the user closes it or the session ends.
	if err := cd.Do(tab, cd.Navigate(s.origin+path)); err != nil {
		cancel()
		return errors.New("无法打开原图")
	}
	go func() { <-tab.Done(); cancel() }()
	return nil
}
