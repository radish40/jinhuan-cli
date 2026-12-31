package main

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/disintegration/imaging"
)

type target struct {
	id, index int
	action    string
}
type region struct {
	image.Rectangle
	target
}
type gallery struct {
	rawPhoto          bool
	targets           []region
	down              target
	origin            image.Point
	photoID, followID int
	bounds            image.Rectangle
	scale             float64
	pan, limit        image.Point
	tap               time.Time
	last              image.Point
	crop              image.Rectangle
	source            *picture
	detail            picture
}

func (m *model) hit(x, y int) target {
	for _, t := range m.targets {
		if image.Pt(x, y).In(t.Rectangle) {
			return t.target
		}
	}
	return target{}
}
func (m *model) resetScale() {
	m.scale = 1
	m.pan = image.Point{}
	m.tap = time.Time{}
	m.detail = picture{}
	m.source = nil
}
func (m *model) openPhoto(id, index int) tea.Cmd {
	r := m.room()
	for _, msg := range r.messages {
		if msg.ID != id {
			continue
		}
		pics := msg.pics()
		if index < 0 || index >= len(pics) {
			m.status = "此图片无法预览，请在网站查看"
			return nil
		}
		if !m.zoom && r.selected == 0 && len(r.messages) > 0 {
			r.selected = r.messages[len(r.messages)-1].ID
			m.followID = r.selected
		}
		m.stopPlayback()
		m.rawPhoto = false
		m.photoID = id
		m.index = index
		m.zoom = true
		m.resetScale()
		return m.images()
	}
	return nil
}
func (m *model) photoMessage() int {
	r := m.room()
	if m.photoID == 0 {
		return r.current()
	}
	for i, msg := range r.messages {
		if msg.ID == m.photoID {
			return i
		}
	}
	return -1
}
func (m *model) album() ([]target, int) {
	var all []target
	pos := 0
	current := m.photoMessage()
	for i, msg := range m.room().messages {
		for j, p := range msg.pics() {
			if p.B != 0 && m.covered(msg.ID, j) && !(i == current && j == m.index) {
				continue
			}
			if i == current && j == m.index {
				pos = len(all)
			}
			all = append(all, target{msg.ID, j, "photo"})
		}
	}
	return all, pos
}
func (m *model) switchPhoto(delta int) tea.Cmd {
	all, pos := m.album()
	if len(all) < 2 {
		m.status = "当前仅有一张可预览图片"
		return nil
	}
	next := all[(pos+delta+len(all))%len(all)]
	return m.openPhoto(next.id, next.index)
}
func (m *model) closePhoto() tea.Cmd {
	m.stopPlayback()
	m.rawPhoto = false
	m.down = target{}
	m.zoom = false
	m.index = 0
	m.photoID = 0
	r := m.room()
	if m.followID != 0 && len(r.messages) > 0 && r.messages[len(r.messages)-1].ID == m.followID {
		r.selected = 0
	}
	m.followID = 0
	m.dragging = false
	m.status = ""
	m.resetScale()
	return m.images()
}

func (m *model) magnify(factor float64, at image.Point) {
	old := max(1.0, m.scale)
	m.scale = min(8.0, max(1.0, old*factor))
	if m.scale <= 1.001 {
		m.resetScale()
		return
	}
	center := m.bounds.Min.Add(m.bounds.Max).Div(2)
	d := at.Sub(center)
	ratio := m.scale / old
	m.pan = image.Pt(int(math.Round(float64(m.pan.X-d.X)*ratio))+d.X, int(math.Round(float64(m.pan.Y-d.Y)*ratio))+d.Y)
}

// Crop before scaling so zoom never allocates an 8x full-size raster.
func (m *model) enlarged(p *picture, w, h int) (*picture, int, int) {
	b := p.img.Bounds()
	cw, ch := 1, 2
	sixel := m.cell.w > 0 && !m.blocks
	if sixel {
		cw, ch = m.cell.w, m.cell.h
	}
	fit := min(float64(w*cw)/float64(b.Dx()), float64(h*ch)/float64(b.Dy()))
	if sixel {
		fit = min(1.0, fit)
	}
	scale := fit * m.scale
	cols := max(1, int(math.Round(float64(b.Dx())*scale/float64(cw))))
	rows := max(1, int(math.Round(float64(b.Dy())*scale/float64(ch))))
	m.limit = image.Pt(max(0, (cols-w+1)/2), max(0, (rows-h+1)/2))
	m.pan.X = max(-m.limit.X, min(m.limit.X, m.pan.X))
	m.pan.Y = max(-m.limit.Y, min(m.limit.Y, m.pan.Y))
	w, h = min(w, cols), min(h, rows)
	dx, dy := max(1, b.Dx()*w/cols), max(1, b.Dy()*h/rows)
	x := max(0, min(b.Dx()-dx, (b.Dx()-dx)/2-m.pan.X*b.Dx()/cols))
	y := max(0, min(b.Dy()-dy, (b.Dy()-dy)/2-m.pan.Y*b.Dy()/rows))
	rect := image.Rect(x, y, x+dx, y+dy).Add(b.Min)
	if m.source != p || m.crop != rect {
		m.source = p
		m.crop = rect
		m.detail = picture{img: imaging.Crop(p.img, rect)}
	}
	return &m.detail, w, h
}
func (m *model) preview(pic media, w, h int) []string {
	p := m.displayPicture(pic)
	if m.scale <= 1 || p == nil || p.img == nil || pic.B != 0 {
		return m.photo(pic, w, h)
	}
	if m.cell.w > 0 && !m.blocks {
		limit := math.Min(1, math.Min(2560/float64(w*m.cell.w), 1600/float64(h*m.cell.h)))
		w, h = max(1, int(float64(w)*limit)), max(1, int(float64(h)*limit))
	}
	detail, w, h := m.enlarged(p, w, h)
	if m.cell.w > 0 && !m.blocks {
		if detail.hd == nil || detail.hd.cols != w || detail.hd.rows != h {
			detail.img = imaging.Resize(imaging.Crop(p.img, m.crop), w*m.cell.w, h*m.cell.h, imaging.Lanczos)
		}
		return m.reserve(detail, w, h)
	}
	return detail.lines(w, h)
}
func (m *model) lineWidth(row string) int {
	// Mixed rows can contain text and several reserved Sixel images.
	width := 0
	for {
		before, rest, found := strings.Cut(row, "\x00")
		width += ansi.StringWidth(before)
		if !found {
			return width
		}
		token, tail, ok := strings.Cut(rest, ";")
		if !ok {
			return width
		}
		var idx, offset int
		if _, err := fmt.Sscanf(token, "%d/%d", &idx, &offset); err == nil && idx >= 0 && idx < len(m.frames) {
			width += m.frames[idx].cols
		}
		row = tail
	}
}
func (m *model) tools(count int, pic media, viewOnly bool) string {
	bar := " "
	type control struct{ title, key string }
	items := []control{{"A 上一张", "k"}, {"D 下一张", "j"}, {"缩放", "z"}, {"关闭", "v"}, {"S 添加表情", "s"}, {"原图", "o"}, {"Y 保存", "y"}, {"重试", "r"}, {"切换显示", "p"}}
	if safeImage(pic.O) {
		label := "O 看原图"
		if m.rawPhoto {
			label = "O 恢复打码"
		}
		items = []control{{label, "o"}, {"V 关闭", "v"}, {"Y 保存", "y"}, {"A 上一张", "k"}, {"D 下一张", "j"}, {"缩放", "z"}, {"重试", "r"}, {"切换显示", "p"}}
	}
	if pic.playURL() != "" {
		title, sound := "T 播放", "N 开声"
		p := m.player
		if p == nil {
			p = m.autoPlayer(pic)
		}
		if p != nil {
			if !p.paused {
				title = "T 暂停"
			}
			if p.ended {
				title = "T 重播"
			}
			if !p.muted {
				sound = "N 静音"
			}
		}
		items = []control{{title, "t"}, {"V 关闭", "v"}}
		if m.player != nil && pic.video() {
			items = append(items, control{sound, "n"}, control{"H -5秒", "h"}, control{"L +5秒", "l"})
		}
		if pic.animated() {
			items = append(items, control{"S 添加表情", "s"})
		}
		items = append(items, control{"Y 保存", "y"}, control{"A 上一张", "k"}, control{"D 下一张", "j"}, control{"缩放", "z"}, control{"切换显示", "p"})
	}
	// Keep navigation and close visible at the minimum supported width.
	if m.w < 86 && (pic.playURL() != "" || safeImage(pic.O)) {
		first := items[0]
		items = []control{first, {"V关", "v"}, {"A前", "k"}, {"D后", "j"}}
		if pic.video() && m.player != nil {
			sound := "N声"
			if !m.player.muted {
				sound = "N静"
			}
			items = append(items, control{sound, "n"})
		}
		items = append(items, control{"Y存", "y"})
		if pic.video() && m.player != nil {
			items = append(items, control{"H-5", "h"}, control{"L+5", "l"})
		}
		if pic.animated() {
			items = append(items, control{"S表情", "s"})
		}
		items = append(items, control{"Z缩放", "z"}, control{"P显示", "p"})
	}
	if !pic.video() && pic.K != "v" {
		items = append(items, control{"C 复制", "c"})
	}
	for _, item := range items {
		if pic.linked && (item.key == "s" || item.key == "y") {
			continue
		}
		if viewOnly && (item.key == "s" || item.key == "c" || item.key == "y" || item.key == "o") {
			continue
		}
		if count < 2 && (item.key == "k" || item.key == "j") {
			continue
		}
		if (item.key == "y" || item.key == "o") && m.s == nil {
			continue
		}
		x := ansi.StringWidth(bar)
		label := "[" + item.title + "]"
		end := x + ansi.StringWidth(label)
		if end >= m.w {
			break
		}
		m.targets = append(m.targets, region{image.Rect(x, m.h-1, end, m.h), target{action: item.key}})
		bar += sky(label)
		if m.w >= 48 || pic.playURL() == "" && !safeImage(pic.O) {
			bar += " "
		}
	}
	return bar
}
func (m *model) viewerMouse(v tea.MouseMsg) tea.Cmd {
	pt := image.Pt(v.X, v.Y)
	switch v.Button {
	case tea.MouseButtonWheelUp:
		m.magnify(1.25, pt)
		return nil
	case tea.MouseButtonWheelDown:
		m.magnify(0.8, pt)
		return nil
	}
	if v.Action == tea.MouseActionRelease {
		clicked := m.down
		m.down = target{}
		m.dragging = false
		if clicked.action != "" && m.origin == pt && clicked == m.hit(v.X, v.Y) {
			return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(clicked.action)})
		}
		return nil
	}
	if v.Button != tea.MouseButtonLeft {
		return nil
	}
	if v.Action == tea.MouseActionMotion {
		m.down = target{}
		if m.dragging && m.scale > 1 {
			m.pan = m.pan.Add(pt.Sub(m.origin))
			m.origin = pt
			m.tap = time.Time{}
		}
		return nil
	}
	m.down = target{}
	if hit := m.hit(v.X, v.Y); hit.action != "" {
		m.down = hit
		m.origin = pt
		return nil
	}
	if v.Y == m.h-1 || v.Y == m.h-3 {
		return nil
	}
	if !pt.In(m.bounds) {
		return m.closePhoto()
	}
	if m.covered(m.photoID, m.index) {
		return m.reveal(m.photoID, m.index)
	}
	m.dragging = true
	m.origin = pt
	if time.Since(m.tap) < 400*time.Millisecond && pt == m.last {
		if m.scale > 1 {
			m.resetScale()
		} else {
			m.magnify(2, pt)
		}
		m.tap = time.Time{}
	} else {
		m.tap = time.Now()
		m.last = pt
	}
	return nil
}
