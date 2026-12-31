package main

import (
	"context"
	"image"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) inlineMedia(t target) (media, bool) {
	msg, ok := m.room().replySource(t.id)
	if !ok || t.index < 0 || m.covered(t.id, t.index) {
		return media{}, false
	}
	pics := msg.pics()
	if t.index >= len(pics) || m.detectGIF(pics[t.index]).playURL() == "" {
		return media{}, false
	}
	return m.detectGIF(pics[t.index]), true
}

func (m *model) startPlayback(pic media, inline *target) tea.Cmd {
	m.stopPlayback()
	p := &player{url: pic.playURL(), inline: inline, muted: true}
	if !pic.animated() {
		ctx, cancel := context.WithCancel(m.ctx)
		p.decoder, p.cancel = newDecoder(ctx), cancel
	}
	m.player = p
	return m.sampleVideo()
}
func (m *model) inlineControl(t target) tea.Cmd {
	pic, ok := m.inlineMedia(t)
	if ok {
		if a := m.autoplay[m.cache[pic.U]]; a != nil && a.ready {
			return m.controlGIF(a, t.action == "inlineStop")
		}
	}
	if !ok || m.s == nil {
		return nil
	}
	p := m.player
	if p == nil || p.inline == nil || p.inline.id != t.id || p.inline.index != t.index || p.url != pic.playURL() {
		if t.action != "play" && t.action != "inlineFrame" && t.action != "photo" {
			return nil
		}
		return m.startPlayback(pic, &t)
	}
	switch t.action {
	case "inlineMute":
		return m.playControl("n")
	case "inlineBack":
		return m.playControl("h")
	case "inlineForward":
		return m.playControl("l")
	case "inlineStop":
		m.stopPlayback()
		return nil
	}
	return m.playControl("t")
}

// Check the final, cropped frame so a hidden video cannot keep playing audio.
func (m *model) stopInvisibleVideo() {
	p := m.player
	if p == nil || p.inline == nil {
		return
	}
	if m.currentPlaybackURL() == p.url {
		for _, r := range m.targets {
			if r.action == "inlineFrame" && r.id == p.inline.id && r.index == p.inline.index {
				return
			}
		}
	}
	m.stopPlayback()
}

func inlineControls(id, index int, pic media, p *player, w int) (string, []region) {
	row := bodyIndent
	var buttons []region
	add := func(label, key string) {
		label = "[" + label + "]"
		x := ansi.StringWidth(row)
		end := x + ansi.StringWidth(label)
		if end >= w {
			return
		}
		buttons = append(buttons, region{image.Rect(x, 0, end, 1), target{id, index, key}})
		row += sky(label) + " "
	}
	title := "播放" + pic.kindLabel()
	if p != nil {
		title = "暂停"
		if p.paused {
			title = "继续"
		}
		if p.ended {
			title = "重播"
		}
	}
	add(title, "play")
	if p != nil {
		if pic.video() {
			sound := "开声"
			if !p.muted {
				sound = "静音"
			}
			add(sound, "inlineMute")
		}
		add("停止", "inlineStop")
	}
	add("大图", "inlineZoom")
	if p != nil {
		if pic.video() {
			add("-5秒", "inlineBack")
			add("+5秒", "inlineForward")
		}
		row += muted(p.label())
	}
	return row, buttons
}
