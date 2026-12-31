package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	accent      = lipgloss.AdaptiveColor{Light: "#00665E", Dark: "#65E6C5"}
	secondary   = lipgloss.AdaptiveColor{Light: "#505E70", Dark: "#8294A8"}
	mint        = lipgloss.NewStyle().Foreground(accent).Bold(true).Render
	sky         = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#205997", Dark: "#92BDFF"}).Bold(true).Render
	muted       = lipgloss.NewStyle().Foreground(secondary).Render
	line        = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#C2CDD5", Dark: "#344659"}).Render
	classicGold = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#854B04", Dark: "#FFD098"}).Bold(true).Render
	authorGold  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#795B3C", Dark: "#C2A988"}).Render
	authorBlue  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#3F6080", Dark: "#92AACA"}).Render
	authorSelf  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#386B61", Dark: "#8AB6AB"}).Render
	authorID    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#676767", Dark: "#858585"}).Render
	gold        = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#854B04", Dark: "#FFD098"}).Render
	failure     = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#AB2737", Dark: "#FF929E"}).Render
	bold        = lipgloss.NewStyle().Bold(true).Render
	light       = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1D2C3B", Dark: "#E3EBF4"}).Render
	active      = lipgloss.NewStyle().
			Background(lipgloss.AdaptiveColor{Light: "#CBEFE8", Dark: "#17433F"}).
			Foreground(lipgloss.AdaptiveColor{Light: "#00453F", Dark: "#92F3D9"}).Bold(true).Render
)

var sourceLabels = map[string]func(...string) string{
	"cli": lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#861F2D", Dark: "#BE6067"}).Render,
	"web": lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1D427C", Dark: "#537FC2"}).Render,
	"app": lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#582880", Dark: "#9569BA"}).Render,
}

var backgroundReply = regexp.MustCompile("\x1b\\]11;rgb:([a-fA-F0-9]{1,4})/([a-fA-F0-9]{1,4})/([a-fA-F0-9]{1,4})")

func darkBackground(reply, colors string) bool {
	if parts := backgroundReply.FindStringSubmatch(reply); parts != nil {
		var brightness float64
		for i, weight := range []float64{0.299, 0.587, 0.114} {
			channel := parts[i+1]
			n, _ := strconv.ParseUint(channel, 16, 16)
			maxValue := uint64(1)<<(4*len(channel)) - 1
			brightness += weight * float64(n) / float64(maxValue)
		}
		return brightness < 0.55
	}
	switch colors[strings.LastIndex(colors, ";")+1:] {
	case "7", "15":
		return false
	}
	return true
}

func (m *model) applyTheme() {
	dark := m.terminalDark
	switch m.book.Theme {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	lipgloss.SetHasDarkBackground(dark)
}

func (m *model) authorLabel(name, handle string, mine, warm, rainbow bool) string {
	blue, gold, self := authorBlue, authorGold, authorSelf
	if m.book.ClassicColors {
		blue, gold, self = sky, classicGold, mint
	}
	style := blue
	if mine {
		style = self
	} else if warm {
		style = gold
	}
	var label string
	if rainbow && m.rainbowVisible() {
		label = rainbowRow(draftRow{text: name}, -1, m.rainbow.phase)
	} else {
		label = style(name)
	}
	if handle != "" {
		label += authorID(handle)
	}
	return label
}

func (m *model) themeMenu() tea.Cmd {
	p := m.show("界面配色与消息位置")
	add := func(label string, selected bool, change func()) {
		title := label
		if selected {
			title += "  ✓"
		}
		p.add(title, func() tea.Cmd {
			change()
			m.remember()
			m.finish("已切换 · " + label)
			return tea.ClearScreen
		})
	}
	for _, side := range []struct {
		left  bool
		label string
	}{{false, "自己的消息靠右"}, {true, "自己的消息靠左"}} {
		add(side.label, m.book.OwnLeft == side.left, func() { m.book.OwnLeft = side.left })
	}
	add("柔和配色 · 灰色账号", !m.book.ClassicColors, func() { m.book.ClassicColors = false })
	add("经典亮色 · 仅昵称提亮", m.book.ClassicColors, func() { m.book.ClassicColors = true })
	for _, option := range []struct{ key, label string }{{"", "跟随终端"}, {"dark", "深色背景"}, {"light", "浅色背景"}} {
		add(option.label, m.book.Theme == option.key, func() { m.book.Theme = option.key; m.applyTheme() })
	}
	toggle := func(label string, on bool, flip func()) {
		state, result := "关", "已开启"
		if on {
			state, result = "开", "已关闭"
		}
		p.add(label+" · "+state, func() tea.Cmd {
			flip()
			m.remember()
			return m.finish(result + label)
		})
	}
	toggle("公开来源 (Love from CLI)", m.book.ShareSource, func() { m.book.ShareSource = !m.book.ShareSource; m.syncChatPresentation() })
	toggle("我的彩虹昵称", m.book.MyRainbow, func() { m.book.MyRainbow = !m.book.MyRainbow; m.syncChatPresentation() })
	toggle("显示他人彩虹昵称", !m.book.HidePeerRainbow, func() { m.book.HidePeerRainbow = !m.book.HidePeerRainbow })
	toggle("输入彩虹动效", !m.book.NoRainbow, func() { m.book.NoRainbow = !m.book.NoRainbow })
	p.add(fmt.Sprintf("视频缩放 · %d%%", m.videoPercent()), m.videoMenu)
	p.info = "来源和我的彩虹昵称分别随新群消息公开，需站点支持"
	return nil
}

func (m *model) videoPercent() int {
	if n := m.book.VideoPercent; n >= 25 && n <= 200 {
		return n
	}
	return 100
}

func (m *model) videoMenu() tea.Cmd {
	current := m.videoPercent()
	p := m.show(fmt.Sprintf("视频缩放 · 当前 %d%%", current))
	p.info = "以图片缩略图为基准"
	apply := func(n int) tea.Cmd {
		if n < 25 || n > 200 {
			return m.report(fmt.Errorf("请输入 25 到 200 之间的整数"))
		}
		m.book.VideoPercent = n
		m.remember()
		m.finish(fmt.Sprintf("视频缩放 · %d%%", n))
		return tea.ClearScreen
	}
	for _, n := range []int{50, 75, 100, 125, 150, 200} {
		label := strconv.Itoa(n) + "%"
		if n == 100 {
			label += " · 跟随图片"
		}
		if n == current {
			label += "  ✓"
		}
		p.add(label, func() tea.Cmd { return apply(n) })
	}
	p.add("自定义 · 25% 到 200%", func() tea.Cmd {
		return m.ask("视频缩放百分比 · 25 到 200", "", func(raw string) tea.Cmd {
			raw = strings.TrimSpace(raw)
			n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(raw, "%"), "％")))
			return apply(n)
		})
	})
	return nil
}
