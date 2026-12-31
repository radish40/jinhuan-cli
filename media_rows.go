package main

import (
	"image"
	"strings"
)

// Place each thumbnail at its natural cell width. Video controls stay next
// to their own frame and split the strip without reordering attachments.
func (m *model) mediaRows(id int, pics []media, w, h int, lines []string, links map[int][]region) []string {
	return m.mediaRowsAt(id, pics, 0, w, h, lines, links)
}
func (m *model) mediaRowsAt(id int, pics []media, offset, w, h int, lines []string, links map[int][]region) []string {
	pw, ph := m.previewBounds(w-4, h)
	left := len(bodyIndent)
	x, top := left, len(lines)
	for n, pic := range pics {
		pic = m.detectGIF(pic)
		idx := offset + n
		covered := m.covered(id, idx)
		video := !covered && pic.playURL() != ""
		playing := m.autoPlayer(pic)
		poster := m.cache[pic.U]
		if playing != nil && playing.picture != nil {
			poster = playing.picture
		}
		if p := m.player; p != nil && p.inline != nil && p.inline.id == id && p.inline.index == idx && p.url == pic.playURL() {
			playing = p
			if p.picture != nil {
				poster = p.picture
			}
		}
		action := "photo"
		if video {
			bar, buttons := inlineControls(id, idx, pic, playing, w)
			links[len(lines)] = buttons
			lines = append(lines, bar)
			x, top = left, len(lines)
			action = "inlineFrame"
		}
		rows := []string{muted("[图片已遮罩 · 点击揭开]")}
		if !covered {
			if m.cache[pic.U] != nil && m.cache[pic.U].isGIF && !pic.video() && m.sendUI != nil {
				if m.gifTargets == nil {
					m.gifTargets = map[target]*picture{}
				}
				m.gifTargets[target{id, idx, action}] = m.cache[pic.U]
			}
			scale := 0.5
			if pic.animated() {
				scale = 1
			} else if video {
				scale *= float64(m.videoPercent()) / 100
			}
			rows = m.pictureRows(poster, pw, ph, scale)
			if pic.linked && poster != nil && poster.err != nil {
				label := "图片暂不可用"
				if video {
					label = "封面暂不可用 · 可尝试播放"
				}
				rows = []string{muted(label)}
			}
		}
		width := 0
		for _, row := range rows {
			width = max(width, m.lineWidth(row))
		}
		if x > left && x+width > w-2 {
			lines = append(lines, "")
			top, x = len(lines), left
		}
		for j, row := range rows {
			y := top + j
			if y == len(lines) {
				lines = append(lines, "")
			}
			end := 0
			if prev := links[y]; len(prev) > 0 {
				end = prev[len(prev)-1].Max.X
			}
			lines[y] += strings.Repeat(" ", max(0, x-end)) + row
			right := x + m.lineWidth(row)
			links[y] = append(links[y], region{image.Rect(x, 0, right, 1), target{id, idx, action}})
		}
		x += width + 2
		if video {
			x, top = left, len(lines)
		}
	}
	return lines
}
