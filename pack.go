package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/disintegration/imaging"
)

type packPictures struct {
	data     map[string]image.Image
	order    []string
	bytes    int
	fetching map[string]bool
}
type packReady struct {
	key string
	img image.Image
}
type packRow struct {
	first, end, y, height int
	sheet                 picture
}
type packDiskPage struct {
	grid *packGrid
	hits []packReady
}
type packGrid struct {
	checked           map[string]bool
	category          string
	msg               message
	keys              []string
	rows              []packRow
	pages             []int
	page, cols, width int
	buttons           []region
	failed            map[string]bool
	revealed          map[string]bool
}

func (m *model) showPack(msg message, title string, items []string) tea.Cmd {
	p := m.show(strings.TrimPrefix(title, "表情包 · "))
	g := &packGrid{category: title, msg: msg, failed: map[string]bool{}, revealed: map[string]bool{}}
	p.pack = g
	seen := map[string]bool{}
	for _, k := range items {
		if seen[k] || k == "" {
			continue
		}
		seen[k] = true
		g.keys = append(g.keys, k)
	}
	return m.packPage(p, 0)
}

// Place Unicode glyphs in compact text rows. Give image rows enough height
// for a nearly square thumbnail, with a separate clickable caption.
func (m *model) packPage(p *panel, pick int) tea.Cmd {
	g := p.pack
	g.rows = nil
	g.pages = []int{0}
	g.page = 0
	w, h := max(38, m.w), max(7, m.panelHeight(p))
	g.cols = min(16, max(4, (w-2)/9))
	g.width = min(10, (w-2)/g.cols)
	if m.cell.w > 0 && !m.blocks {
		g.width = min(g.width, max(3, 1920/(g.cols*m.cell.w)))
	}
	p.pick = min(max(0, pick), max(0, len(g.keys)-1))
	height := min(4, h-5)
	y := 3
	for i := 0; i < len(g.keys); {
		pic := platformKey.MatchString(g.keys[i])
		n := 2
		if pic {
			n = height
		}
		if y+n > h-2 {
			g.pages = append(g.pages, len(g.rows))
			y = 3
		}
		end := i + 1
		for end < len(g.keys) && end < i+g.cols && pic == platformKey.MatchString(g.keys[end]) {
			end++
		}
		if p.pick >= i && p.pick < end {
			g.page = len(g.pages) - 1
		}
		g.rows = append(g.rows, packRow{first: i, end: end, y: y, height: n})
		y += n
		i = end
	}
	if len(g.rows) > 0 {
		p.top = g.rows[g.pages[g.page]].first
	}
	return m.loadPack(g)
}
func (g *packGrid) visible() []packRow {
	end := len(g.rows)
	if g.page+1 < len(g.pages) {
		end = g.pages[g.page+1]
	}
	return g.rows[g.pages[g.page]:end]
}
func (m *model) packImage(k string) image.Image {
	if v := m.cache[k]; v != nil && v.img != nil {
		return v.img
	}
	return m.packCache.data[k]
}

func (m *model) cacheThumbnails(thumbs []packReady) {
	for _, thumb := range thumbs {
		if thumb.img == nil {
			continue
		}
		url, saved := strings.CutPrefix(thumb.key, "saved:")
		if saved && !m.hasSticker(url) {
			continue
		}
		m.packCache.put(thumb)
		for p := m.page; p != nil; p = p.back {
			if p.previewKey == thumb.key && p.image == nil {
				p.image = &picture{img: thumb.img}
				p.info = ""
			}
			if grid := p.pack; grid != nil {
				delete(grid.failed, thumb.key)
				for i, row := range grid.visible() {
					if slices.Contains(grid.keys[row.first:row.end], thumb.key) {
						grid.visible()[i].sheet = picture{}
					}
				}
			}
			if grid := p.grid; saved && grid != nil && !m.masked && !grid.list {
				for i, st := range grid.items[p.top:min(p.top+m.gridCapacity(), len(grid.items))] {
					if st.URL == url && !st.Unavailable {
						grid.thumbs[i] = thumb.img
						grid.sheet = picture{}
					}
				}
			}
		}
	}
}
func (m *model) loadPack(g *packGrid) tea.Cmd {
	c := &m.packCache
	if c.fetching == nil {
		c.fetching = map[string]bool{}
	}
	// Disk hits on the current page should never queue behind slow network misses.
	if m.s != nil && m.s.disk != nil {
		if g.checked == nil {
			g.checked = map[string]bool{}
		}
		var keys []string
		for _, r := range g.visible() {
			for _, k := range g.keys[r.first:r.end] {
				if !g.checked[k] && platformKey.MatchString(k) && (!m.masked || g.revealed[k]) && m.packImage(k) == nil && !c.fetching[k] {
					g.checked[k] = true
					keys = append(keys, k)
				}
			}
		}
		if len(keys) > 0 {
			disk := m.s.disk
			return func() tea.Msg {
				v := packDiskPage{grid: g, hits: make([]packReady, len(keys))}
				var wg sync.WaitGroup
				for lane := range min(stickerWorkers, len(keys)) {
					wg.Go(func() {
						for i := lane; i < len(keys); i += stickerWorkers {
							k := keys[i]
							v.hits[i] = packReady{k, packThumbnail(disk.image(k))}
						}
					})
				}
				wg.Wait()
				v.hits = slices.DeleteFunc(v.hits, func(hit packReady) bool { return hit.img == nil })
				return v
			}
		}
	}
	var jobs []tea.Cmd
	for _, row := range g.visible() {
		for _, k := range g.keys[row.first:row.end] {
			if len(c.fetching) >= 4 {
				return tea.Batch(jobs...)
			}
			if !platformKey.MatchString(k) || m.masked && !g.revealed[k] || m.packImage(k) != nil || g.failed[k] || c.fetching[k] {
				continue
			}
			c.fetching[k] = true
			s, ext := m.s, m.stickerExt(k)
			jobs = append(jobs, func() tea.Msg { return packReady{k, packThumbnail(s.platformPicture(k, ext).img)} })
		}
	}
	return tea.Batch(jobs...)
}
func (m *model) applyPackDisk(v packDiskPage) tea.Cmd {
	for p := m.page; p != nil; p = p.back {
		if p.pack != v.grid {
			continue
		}
		for _, hit := range v.hits {
			m.packCache.put(hit)
			for preview := m.page; preview != p; preview = preview.back {
				if preview.previewKey == hit.key {
					preview.image = &picture{img: hit.img}
					preview.info = ""
				}
			}
		}
		rows := v.grid.visible()
		for i := range rows {
			rows[i].sheet = picture{}
		}
		return m.loadPack(v.grid)
	}
	return nil
}

// Resize outside the UI loop, once per image.
func packThumbnail(im image.Image) image.Image {
	if im != nil {
		if b := im.Bounds(); b.Dx() > 256 || b.Dy() > 256 {
			return imaging.Fit(im, 256, 256, imaging.Linear)
		}
	}
	return im
}
func (c *packPictures) put(v packReady) {
	if c.data == nil {
		c.data = make(map[string]image.Image)
	}
	if v.img != nil && c.data[v.key] == nil {
		size := func(im image.Image) int { b := im.Bounds(); return b.Dx() * b.Dy() * 4 }
		c.data[v.key] = v.img
		c.order = append(c.order, v.key)
		c.bytes += size(v.img)
		for c.bytes > cacheLimit {
			k := c.order[0]
			c.order = c.order[1:]
			c.bytes -= size(c.data[k])
			delete(c.data, k)
		}
	}
}
func (m *model) packLoaded(v packReady) tea.Cmd {
	c := &m.packCache
	delete(c.fetching, v.key)
	if v.img == nil {
		v.img = m.packImage(v.key)
	}
	c.put(v)
	if old := m.cache[v.key]; old != nil && old.err != nil && v.img != nil {
		m.cache[v.key] = &picture{url: v.key, img: v.img}
	}
	for p := m.page; p != nil; p = p.back {
		if p.previewKey == v.key {
			if v.img != nil {
				p.image = &picture{img: v.img}
				p.info = ""
			} else {
				p.info = "加载失败，返回后按 R 重试"
			}
		}
		if g := p.pack; g != nil {
			if v.img == nil {
				g.failed[v.key] = true
			} else {
				delete(g.failed, v.key)
			}
			rows := g.visible()
			for i, r := range rows {
				if slices.Contains(g.keys[r.first:r.end], v.key) {
					rows[i].sheet = picture{}
				}
			}
			return m.loadPack(g)
		}
	}
	return nil
}

func (m *model) reactionLabel(k string) string {
	if platformKey.MatchString(k) {
		if strings.HasSuffix(k, ":blush") {
			return "脸红"
		}
		return m.packLabel(k)
	}
	return k
}
func (m *model) packLabel(k string) string {
	if m.emojis != nil {
		if name := m.emojis.Names[k]; name != "" {
			return name
		}
	}
	if name := packName(k); name != "" {
		return name
	}
	if m.emojis != nil {
		if f := strings.Fields(m.emojis.Words[k]); len(f) > 0 {
			return f[0]
		}
	}
	if _, name, ok := strings.Cut(k, ":"); ok {
		return strings.ReplaceAll(name, "_", " ")
	}
	return k
}
func packCenter(s string, w int) string {
	s = ansi.Truncate(simple(s), w, "…")
	left := max(0, (w-ansi.StringWidth(s))/2)
	return strings.Repeat(" ", left) + fit(s, w-left)
}
func (m *model) packStrip(g *packGrid, r *packRow) []string {
	cols, rows := g.width*(r.end-r.first), r.height-1
	hd := m.cell.w > 0 && !m.blocks
	// picture.lines treats a terminal cell as twice as tall as it is wide.
	cell := cellSize{2, 4}
	if hd {
		cell = m.cell
	}
	w, h := g.width*cell.w, rows*cell.h
	if r.sheet.img == nil {
		canvas := image.NewNRGBA(image.Rect(0, 0, cols*cell.w, h))
		fill := func(rect image.Rectangle, c color.NRGBA) {
			draw.Draw(canvas, rect, image.NewUniform(c), image.Point{}, draw.Src)
		}
		fill(canvas.Bounds(), color.NRGBA{12, 16, 22, 255})
		for i, k := range g.keys[r.first:r.end] {
			x := i * w
			gap := max(1, cell.w/3)
			fill(image.Rect(x+gap, 0, x+w-gap, h), color.NRGBA{31, 39, 50, 255})
			if m.masked && !g.revealed[k] {
				continue
			}
			if im := m.packImage(k); im != nil {
				f := imaging.Fit(im, max(1, w-4*gap), max(1, h-2*gap), imaging.Lanczos)
				b := f.Bounds()
				at := image.Pt(x+(w-b.Dx())/2, (h-b.Dy())/2)
				draw.Draw(canvas, b.Add(at), f, b.Min, draw.Over)
			}
		}
		r.sheet = picture{img: canvas}
	}
	if hd {
		return m.reserve(&r.sheet, cols, rows)
	}
	return r.sheet.lines(cols, rows)
}
func (m *model) packView(p *panel) []string {
	h := m.panelHeight(p)
	g := p.pack
	lines := make([]string, h)
	lines[0] = m.panelTitle(p, mint(" "+simple(p.title))+muted(fmt.Sprintf("   %d/%d 页 · %d 个", g.page+1, len(g.pages), len(g.keys))))
	g.buttons = nil
	bar := " "
	button := func(label, key string) {
		x := ansi.StringWidth(bar)
		end := x + ansi.StringWidth(label) + 2
		if end >= m.w {
			return
		}
		bar += sky("["+label+"]") + " "
		g.buttons = append(g.buttons, region{image.Rect(x, 1, end, 2), target{action: key}})
	}
	button("分类", "g")
	button("搜索", "/")
	button("上页", "a")
	button("下页", "d")
	if g.msg.ID == 0 {
		button("收藏图片", "i")
	}
	lines[1] = bar
	lines[2] = m.categoryBar(g)
	rows := g.visible()
	for ri := range rows {
		r := &rows[ri]
		pics := platformKey.MatchString(g.keys[r.first])
		if pics && (!m.masked || slices.ContainsFunc(g.keys[r.first:r.end], func(k string) bool { return g.revealed[k] })) {
			for j, row := range m.packStrip(g, r) {
				lines[r.y+j] = " " + row
			}
		}
		labels, glyphs := " ", " "
		for i := r.first; i < r.end; i++ {
			k := g.keys[i]
			label := m.packLabel(k)
			if slices.Contains(m.book.Pinned, k) {
				label = "★ " + label
			}
			if slices.Contains(m.book.SavedEmoji, k) {
				label = "♥ " + label
			}
			for _, rx := range g.msg.Reactions {
				if rx.Emoji == k {
					if rx.Mine {
						label = "✓ " + label
					}
					label += fmt.Sprintf(" %d", rx.Count)
				}
			}
			if pics {
				if m.masked && !g.revealed[k] {
					label = "点按揭开"
				} else if g.failed[k] {
					label = "加载失败"
				} else if m.packImage(k) == nil {
					label = "加载中…"
				}
			} else {
				glyphs += packCenter(k, g.width)
			}
			cell := packCenter(label, g.width)
			if p.pick == i {
				labels += active(cell)
			} else {
				labels += muted(cell)
			}
		}
		if !pics {
			lines[r.y] = glyphs
		}
		lines[r.y+r.height-1] = labels
	}
	if len(g.keys) == 0 {
		lines[3] = muted(" 暂无表情，点「分类」或「搜索」继续浏览")
	} else {
		k := g.keys[p.pick]
		action := "插入草稿"
		if g.msg.ID != 0 {
			action = "回应消息"
		}
		if m.masked && !g.revealed[k] && platformKey.MatchString(k) {
			action = "揭开"
		}
		lines[h-2] = mint(" "+simple(m.packLabel(k))) + muted(fmt.Sprintf("  ·  %d/%d   点击%s", p.pick+1, len(g.keys), action))
	}
	if p.info != "" {
		lines[h-2] = gold(" " + p.info)
	}
	if m.pending {
		lines[h-2] = gold(" 正在提交…")
	}
	lines[h-1] = muted(" Tab 换分类  A/D 翻页  右键预览  P 置顶  R 重试")
	if m.s != nil && (m.preload != nil || slices.ContainsFunc(g.keys, platformKey.MatchString)) {
		label := "[缓存整包]"
		mode := "加密缓存"
		if m.s.disk == nil {
			mode = "内存缓存"
		}
		lines[h-1] = muted(" " + mode)
		if m.preload == nil && m.cacheReport != "" {
			lines[h-1] = muted(" " + mode + " " + m.cacheReport)
		}
		if job := m.preload; job != nil {
			label = fmt.Sprintf("[停止缓存 %d/%d]", job.done, len(job.keys))
			lines[h-1] = muted(fmt.Sprintf(" %s · 失败 %d", mode, job.failed))
		}
		x := m.w - 1 - ansi.StringWidth(label)
		lines[h-1] = fit(lines[h-1], x) + sky(label)
		g.buttons = append(g.buttons, region{image.Rect(x, h-1, m.w-1, h), target{action: "cache"}})
	}
	return lines
}

func (m *model) packKey(key string) tea.Cmd {
	p := m.page
	g := p.pack
	if !strings.HasPrefix(key, "tab:") {
		key = strings.ToLower(key)
	}
	switch key {
	case "tab", "shift+tab", "nextcategory", "prevcategory":
		tabs := m.packCategories()
		i := slices.IndexFunc(tabs, func(t emojiGroup) bool { return t.Label == g.category })
		if key == "shift+tab" || key == "prevcategory" {
			i += len(tabs) - 1
		} else {
			i++
		}
		return m.switchCategory(tabs[i%len(tabs)])
	case "cache":
		return m.cachePack()
	case "q":
		return m.backPanel()
	case "b":
		return tea.Batch(m.toggleMask(), m.packPage(p, p.pick))
	case "g", "/", "f", "s", "i":
		if key == "i" {
			if g.msg.ID == 0 {
				return m.stickerList()
			}
			return nil
		}
		if key == "g" {
			if p.back != nil && strings.HasPrefix(p.back.title, "表情分类") {
				return m.backPanel()
			}
			return m.openEmoji(g.msg, false)
		}
		if key == "/" {
			return m.searchEmoji(g.msg)
		}
		m.page = p.back
		if key == "f" {
			return m.showPack(g.msg, "常用", m.frequentEmoji())
		}
		return m.showPack(g.msg, "我的表情", m.book.SavedEmoji)
	case "r":
		clear(g.failed)
		return m.loadPack(g)
	}
	if label, ok := strings.CutPrefix(key, "tab:"); ok {
		for _, group := range m.packCategories() {
			if group.Label == label {
				return m.switchCategory(group)
			}
		}
		return nil
	}
	if len(g.keys) == 0 {
		return nil
	}
	i := p.pick
	k := g.keys[i]
	switch key {
	case "a", "pgup", "d", "pgdown":
		delta := 1
		if key == "a" || key == "pgup" {
			delta = -1
		}
		pg := g.page + delta
		if pg < 0 || pg >= len(g.pages) {
			return nil
		}
		i = g.rows[g.pages[pg]].first
	case "home":
		i = 0
	case "end":
		i = len(g.keys) - 1
	case "left":
		i--
	case "right":
		i++
	case "up", "k", "down", "j":
		row := slices.IndexFunc(g.rows, func(r packRow) bool { return i >= r.first && i < r.end })
		col := i - g.rows[row].first
		if key == "up" || key == "k" {
			row--
		} else {
			row++
		}
		if row >= 0 && row < len(g.rows) {
			r := g.rows[row]
			i = min(r.first+col, r.end-1)
		}
	case "enter", "v":
		if platformKey.MatchString(k) && m.masked && !g.revealed[k] {
			g.revealed[k] = true
			return m.packPage(p, i)
		}
		if key == "v" {
			return m.packPreview(p, k)
		}
		return m.pickEmoji(g.msg, k)
	case "p":
		return m.packMark(p, k, true)
	default:
		return nil
	}
	i = max(0, min(i, len(g.keys)-1))
	if i < p.top || i >= g.visible()[len(g.visible())-1].end {
		return m.packPage(p, i)
	}
	p.pick = i
	return nil
}
func (m *model) packMouse(v tea.MouseMsg) tea.Cmd {
	p := m.page
	g := p.pack
	switch v.Button {
	case tea.MouseButtonWheelUp:
		if v.Y == 2 {
			return m.packKey("prevcategory")
		}
		return m.packKey("a")
	case tea.MouseButtonWheelDown:
		if v.Y == 2 {
			return m.packKey("nextcategory")
		}
		return m.packKey("d")
	case tea.MouseButtonLeft:
		if v.Y == 0 && v.X >= m.w-8 && v.X < m.w-2 {
			return m.packKey("q")
		}
		for _, b := range g.buttons {
			if image.Pt(v.X, v.Y).In(b.Rectangle) {
				return m.packKey(b.action)
			}
		}
	case tea.MouseButtonRight:
	default:
		return nil
	}
	if v.X < 1 {
		return nil
	}
	for _, r := range g.visible() {
		if v.Y >= r.y && v.Y < r.y+r.height {
			i := r.first + (v.X-1)/g.width
			if i >= r.end {
				return nil
			}
			p.pick = i
			if v.Button == tea.MouseButtonRight {
				return m.packKey("v")
			}
			return m.packKey("enter")
		}
	}
	return nil
}
func (m *model) packPreview(p *panel, k string) tea.Cmd {
	g := p.pack
	d := m.show(m.packLabel(k))
	action := "插入输入框"
	if g.msg.ID != 0 {
		action = "切换回应"
	}
	d.add(action, func() tea.Cmd { return m.pickEmoji(g.msg, k) })
	pin, save := "置顶到常用", "收藏到我的表情"
	if slices.Contains(m.book.Pinned, k) {
		pin = "取消置顶"
	}
	if slices.Contains(m.book.SavedEmoji, k) {
		save = "取消收藏"
	}
	d.add(pin, func() tea.Cmd { return m.packMark(p, k, true) })
	d.add(save, func() tea.Cmd { return m.packMark(p, k, false) })
	if !platformKey.MatchString(k) {
		d.add(k, nil)
		return nil
	}
	d.previewKey = k
	d.reveal = true
	if m.masked {
		d.add("重新遮罩", func() tea.Cmd { delete(g.revealed, k); m.page = p; return m.packPage(p, p.pick) })
	}
	if img := m.packImage(k); img != nil {
		d.image = &picture{img: img}
		return nil
	}
	if g.failed[k] {
		d.info = "图片未加载，可按返回后用 R 重试"
	} else {
		d.info = "加载中…"
	}
	return nil
}
func (m *model) packMark(p *panel, k string, pin bool) tea.Cmd {
	list := &m.book.SavedEmoji
	if pin {
		list = &m.book.Pinned
	}
	if j := slices.Index(*list, k); j >= 0 {
		*list = slices.Delete(*list, j, j+1)
	} else {
		*list = append(*list, k)
		if pin && len(*list) > 40 {
			*list = (*list)[1:]
		}
	}
	m.remember()
	m.page = p
	var items []string
	switch p.title {
	case "已置顶":
		items = m.book.Pinned
	case "我的表情":
		items = m.book.SavedEmoji
	case "常用":
		items = m.frequentEmoji()
	default:
		return nil
	}
	m.page = p.back
	cmd := m.showPack(p.pack.msg, p.title, items)
	return tea.Batch(cmd, m.packPage(m.page, p.pick))
}

// Keep all categories reachable even when only two tabs fit.
func (m *model) packCategories() []emojiGroup {
	tabs := []emojiGroup{{Label: "常用"}, {Label: "我的表情", Items: m.book.SavedEmoji}}
	if m.emojis != nil {
		for _, name := range []string{"精选", "表情包 · 牌局小人"} {
			for _, group := range m.emojis.Groups {
				if name == group.Label {
					tabs = append(tabs, group)
				}
			}
		}
	}
	tabs = append(tabs, emojiGroup{"最近使用", m.book.Recent}, emojiGroup{"已置顶", m.book.Pinned})
	if m.emojis != nil {
		for _, group := range m.emojis.Groups {
			if group.Label != "精选" && group.Label != "表情包 · 牌局小人" {
				tabs = append(tabs, group)
			}
		}
	}
	return tabs
}
func (m *model) switchCategory(group emojiGroup) tea.Cmd {
	msg := m.page.pack.msg
	m.page = m.page.back
	if group.Label == "常用" {
		group.Items = m.frequentEmoji()
	}
	return m.showPack(msg, group.Label, group.Items)
}
func (m *model) categoryBar(g *packGrid) string {
	tabs := m.packCategories()
	current := max(0, slices.IndexFunc(tabs, func(t emojiGroup) bool { return t.Label == g.category }))
	start := max(0, current-max(2, (m.w-8)/14)+1)
	bar := " "
	add := func(label, key string, selected bool) bool {
		x := ansi.StringWidth(bar)
		end := x + ansi.StringWidth(label)
		if end > m.w-1 {
			return false
		}
		g.buttons = append(g.buttons, region{image.Rect(x, 2, end, 3), target{action: key}})
		if selected {
			bar += active(label)
		} else {
			bar += sky(label)
		}
		return true
	}
	add(" ‹ ", "prevcategory", false)
	for _, tab := range tabs[start:] {
		name := strings.TrimPrefix(tab.Label, "表情包 · ")
		key := "tab:" + tab.Label
		switch name {
		case "常用":
			key = "f"
		case "我的表情":
			name = "收藏"
			key = "s"
		}
		label := " " + ansi.Truncate(simple(name), min(12, (m.w-13)/2), "…") + " "
		if ansi.StringWidth(bar+label) > m.w-4 {
			break
		}
		add(label, key, tab.Label == g.category)
	}
	add(" › ", "nextcategory", false)
	return bar
}
