package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/disintegration/imaging"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
)

const maxStickerPage = 30

func (m *model) gridCols() int     { return min(10, max(4, (m.w-3)/10)) }
func (m *model) gridCapacity() int { return m.gridCols() * 3 }

type stickerGrid struct {
	items      []sticker
	list       bool
	generation int
	thumbs     [maxStickerPage]image.Image
	sheet      picture
	layout     image.Point
}
type stickerReady struct {
	grid              *stickerGrid
	p                 *panel
	generation, index int
	img               image.Image
	cached            [maxStickerPage]image.Image
}

func (m *model) removeSticker(st sticker) tea.Cmd {
	return m.confirm(fmt.Sprintf("移除 #%d 第 %d 张表情？", st.ID, st.Index+1), func() tea.Cmd {
		if m.s == nil {
			m.stickers = slices.DeleteFunc(m.stickers, func(x sticker) bool { return x == st })
			return m.finish("已移除")
		}
		return m.request("DELETE", st.path(), nil, nil, func() tea.Cmd {
			m.updateSticker(st, false)
			return m.finish("已移除")
		})
	})
}

func (m *model) gridPage(i int) tea.Cmd {
	return m.gridPageFor(m.page, i)
}
func (m *model) gridPageFor(p *panel, i int) tea.Cmd {
	g := p.grid
	p.pick = max(0, min(i, len(p.rows)-1))
	p.top = p.pick / m.gridCapacity() * m.gridCapacity()
	g.thumbs = [maxStickerPage]image.Image{}
	g.generation++
	g.sheet = picture{}
	return m.gridLoad(p, 0)
}

// Return consecutive disk hits together so the terminal paints a warm page once.
// A page change invalidates in-flight results.
// Only a separately revalidated full image may be staged for sending.
func (m *model) gridLoad(p *panel, i int) tea.Cmd {
	g := p.grid
	if m.masked || g.list {
		return nil
	}
	for ; i < m.gridCapacity() && p.top+i < len(g.items); i++ {
		st := g.items[p.top+i]
		if g.thumbs[i] != nil || st.Unavailable || !safeImage(st.URL) {
			continue
		}
		if im := m.packCache.data["saved:"+st.URL]; im != nil {
			g.thumbs[i] = im
			continue
		}
		if m.s == nil {
			if f := m.cache[st.URL]; f != nil {
				g.thumbs[i] = f.img
			}
			continue
		}
		s := m.s
		v := stickerReady{grid: g, p: p, generation: g.generation, index: i}
		// Copy the current page before returning to the event loop.
		items := slices.Clone(g.items[p.top:min(p.top+m.gridCapacity(), len(g.items))])
		return func() tea.Msg {
			v.img = s.savedThumb(st.URL)
			for j := i + 1; j < len(items); j++ {
				next := items[j]
				if next.Unavailable || !safeImage(next.URL) {
					continue
				}
				im := s.disk.image("saved:" + next.URL)
				if im == nil {
					break
				}
				v.cached[j] = im
			}
			return v
		}
	}
	return nil
}
func (m *model) gridReady(v stickerReady) tea.Cmd {
	g := v.p.grid
	if g == nil || g != v.grid || g.generation != v.generation || m.masked || g.list {
		return nil
	}
	for p := m.page; p != nil; p = p.back {
		if p == v.p {
			v.cached[v.index] = v.img
			for j, im := range v.cached {
				if im != nil {
					m.packCache.put(packReady{"saved:" + g.items[p.top+j].URL, im})
					g.thumbs[j] = im
				}
			}
			g.sheet = picture{}
			return m.gridLoad(v.p, v.index+1)
		}
	}
	return nil
}

func (m *model) gridRows(p *panel) int {
	return min(3, max(1, (len(p.rows)-p.top+m.gridCols()-1)/m.gridCols()))
}
func (m *model) gridSize() image.Point {
	size := image.Pt(min(10, (m.w-3)/m.gridCols()), min(3, (m.panelHeight(m.page)-4)/m.gridRows(m.page)))
	if m.cell.w > 0 && !m.blocks {
		size.X = min(size.X, max(1, 480/m.cell.w))
		size.Y = min(size.Y, max(1, 400/max(1, m.cell.h)))
	}
	return size
}
func (m *model) gridView(p *panel) []string {
	g := p.grid
	size := m.gridSize()
	lines := []string{m.panelTitle(p, mint(fmt.Sprintf(" 收藏的表情  %d/%d", p.pick+1, len(p.rows)))), sky(" [A 上页] [D 下页] [L 列表]")}
	cols, rows := m.gridCols()*size.X, m.gridRows(p)*size.Y
	hd := m.cell.w > 0 && !m.blocks
	// picture.lines treats a terminal cell as twice as tall as it is wide.
	cell := cellSize{2, 4}
	if hd {
		cell = m.cell
	}
	extent := image.Pt(cols*cell.w, rows*cell.h)
	if m.masked {
		for row := range m.gridRows(p) {
			var labels string
			for col := range m.gridCols() {
				if i := row*m.gridCols() + col; p.top+i < len(p.rows) {
					labels += fit(fmt.Sprintf("[%02d 遮罩]", i+1), size.X)
				}
			}
			lines = append(lines, " "+labels)
			for n := 1; n < size.Y; n++ {
				lines = append(lines, "")
			}
		}
	} else {
		if g.sheet.img == nil || g.layout != extent {
			canvas := image.NewNRGBA(image.Rect(0, 0, extent.X, extent.Y))
			draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{12, 18, 24, 255}), image.Point{}, draw.Src)
			w, h := size.X*cell.w, size.Y*cell.h
			for n, img := range g.thumbs[:m.gridCapacity()] {
				if p.top+n >= len(g.items) {
					break
				}
				x, y := n%m.gridCols()*w, n/m.gridCols()*h
				bg := color.NRGBA{32, 46, 56, 255}
				if g.items[p.top+n].Unavailable {
					bg = color.NRGBA{72, 39, 39, 255}
				}
				draw.Draw(canvas, image.Rect(x, y, x+w-1, y+h-1), image.NewUniform(bg), image.Point{}, draw.Src)
				if img != nil {
					f := imaging.Fit(img, w-1, h-1, imaging.Linear)
					b := f.Bounds()
					at := image.Pt(x+(w-b.Dx())/2, y+(h-b.Dy())/2)
					draw.Draw(canvas, b.Add(at), f, image.Point{}, draw.Over)
				}
			}
			g.sheet = picture{img: canvas}
			g.layout = extent
		}
		var rendered []string
		if hd {
			rendered = m.reserve(&g.sheet, cols, rows)
		} else {
			rendered = g.sheet.lines(cols, rows)
		}
		for _, row := range rendered {
			lines = append(lines, " "+row)
		}
	}
	for len(lines) < m.panelHeight(p)-2 {
		lines = append(lines, "")
	}

	info := fmt.Sprintf(" 第 %d 行 %d 列  %s", (p.pick-p.top)/m.gridCols()+1, (p.pick-p.top)%m.gridCols()+1, p.rows[p.pick].label)
	if p.info != "" {
		info = p.info
	}
	return append(lines, gold(info), muted(" 点击预览 · 右键移除 · B 遮罩"))
}
func (m *model) gridKey(k string) tea.Cmd {
	p := m.page
	g := p.grid
	i := p.pick
	switch strings.ToLower(k) {
	case "b":
		cmd := m.toggleMask()
		return tea.Batch(cmd, m.gridPage(i))
	case "q":
		return m.backPanel()
	case "l":
		g.list = !g.list
		return m.gridPage(i)
	case "delete", "x":
		return m.removeSticker(g.items[i])
	case "enter":
		return p.rows[i].run()
	case "a", "pgup":
		if i >= m.gridCapacity() {
			i -= m.gridCapacity()
		}
	case "d", "pgdown":
		if (i/m.gridCapacity()+1)*m.gridCapacity() < len(g.items) {
			i += m.gridCapacity()
		}
	case "home":
		i = 0
	case "end":
		i = len(g.items) - 1
	case "right":
		i++
	case "left":
		i--
	case "down", "j":
		if g.list {
			i++
		} else {
			i += m.gridCols()
		}
	case "up", "k":
		if g.list {
			i--
		} else {
			i -= m.gridCols()
		}
	}
	i = min(len(g.items)-1, max(0, i))
	if i/m.gridCapacity() != p.pick/m.gridCapacity() {
		return m.gridPage(i)
	}
	p.pick = i
	return nil
}
func (m *model) gridMouse(v tea.MouseMsg) tea.Cmd {
	p := m.page
	if v.Button == tea.MouseButtonWheelUp {
		if p.grid.list {
			return m.gridKey("up")
		}
		return m.gridKey("a")
	}
	if v.Button == tea.MouseButtonWheelDown {
		if p.grid.list {
			return m.gridKey("down")
		}
		return m.gridKey("d")
	}
	if v.Button != tea.MouseButtonLeft && v.Button != tea.MouseButtonRight {
		return nil
	}
	if v.Y == 0 && v.X >= m.w-8 && v.X < m.w-2 && v.Button == tea.MouseButtonLeft {
		return m.backPanel()
	}
	if !p.grid.list && v.Y == 1 && v.Button == tea.MouseButtonLeft {
		for i, k := range []string{"a", "d", "l"} {
			if v.X >= 1+i*9 && v.X < 9+i*9 {
				return m.gridKey(k)
			}
		}
	}
	if v.Y < 2 || v.Y >= m.panelHeight(p)-2 {
		return nil
	}
	i := p.top + v.Y - 2
	if !p.grid.list {
		sz := m.gridSize()
		if v.X < 1 || v.X >= 1+sz.X*m.gridCols() || v.Y >= 2+sz.Y*m.gridRows(p) {
			return nil
		}
		i = p.top + (v.Y-2)/sz.Y*m.gridCols() + (v.X-1)/sz.X
	}
	if i >= len(p.rows) {
		return nil
	}
	p.pick = i
	if v.Button == tea.MouseButtonRight {
		return m.gridKey("x")
	}
	return m.gridKey("enter")
}
