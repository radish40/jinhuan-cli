package main

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"image"
	"strings"
	"time"
)

func fit(s string, w int) string {
	s = ansi.Truncate(strings.ReplaceAll(s, "\n", " "), max(w, 1), "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func between(a, b string, w int) string { return fit(a, max(1, w-ansi.StringWidth(b))) + b }
func screen(lines []string, w, h int) string {
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i, s := range lines {
		lines[i] = strings.TrimRight(fit(strings.ReplaceAll(s, "\x00", ""), max(1, w-1)), " ")
	}
	return strings.Join(lines[:h], "\n")
}

const graphicsAdvice = "请升级或换用支持 Sixel 的终端"

func (m *model) welcome() string {
	lines := make([]string, max(0, (m.h-15)/2))
	start := strings.Repeat(" ", max(2, (m.w-54)/2))
	lines = append(lines, start+mint("尽欢")+"  "+light("JINHUAN")+"   "+muted("terminal  /  v"+version))
	if m.mode == "start" && m.release != nil {
		label := "[更新 " + m.release.Tag + "]"
		if m.downloading {
			label = "[下载中 " + m.release.Tag + "]"
		}
		y := len(lines) - 1
		x := m.w - 1 - ansi.StringWidth(label)
		lines[y] = between(start+mint("尽欢")+"  v"+version, sky(label), m.w-1)
		m.targets = append(m.targets, region{image.Rect(x, y, m.w-1, y+1), target{action: "4"}})
	}
	if m.graphicsHint {
		lines = append(lines, start+gold("未检测到 Sixel，无法内嵌高清图片"), start+light(graphicsAdvice), "")
	} else {
		lines = append(lines, "", start+line(strings.Repeat("─", min(52, m.w-5))), "")
	}
	if m.mode == "name" || m.mode == "password" {
		label := "登录名"
		if m.mode == "password" {
			label = "密码 · " + maskedAccount(m.loginName)
		}
		lines = append(lines, start+mint(label)+"   "+muted(m.site), "", start+mint("> ")+m.loginField())
		toggle := "账密不保存  [Tab 开启]"
		if m.rememberLogin {
			toggle = "登录成功后保存账密  [Tab 关闭]"
			if m.useSaved {
				toggle = "账密已保存  [Tab 删除]"
			} else if m.savedLogin.Name != "" {
				toggle = "登录后更新账密  [Tab 删除旧账密]"
			}
		}
		if m.memoryOnly {
			toggle = "临时模式 · 账密不读取、不保存"
		} else {
			m.targets = append(m.targets, region{image.Rect(len(start), len(lines), len(start)+ansi.StringWidth(toggle), len(lines)+1), target{action: "rememberLogin"}})
		}
		hint := "Enter 继续    Esc 返回"
		if m.useSaved {
			hint = "Enter 使用 · 直接输入替换"
		}
		lines = append(lines, start+sky(toggle), start+muted(hint))
	} else if m.mode == "signing" {
		lines = append(lines, start+"正在登录…")
	} else if m.mode == "login" {
		lines = append(lines, start+mint("●  等待登录")+"   "+muted(m.site), "", start+"请在新打开的独立窗口登录，成功后自动进入群聊。", start+"聊天时请保持窗口打开，可以最小化。", "", start+muted("Esc 退出"))
	} else {
		lines = append(lines, start+active(" 1 ")+"  登录名和密码    "+muted(m.site), "", start+sky(" 2 ")+"  离线体验    "+muted("预览界面和图片，不会向群里发送消息"), "", start+sky(" 3 ")+"  独立网页登录    "+muted("使用 Edge 或 Chrome"), "", start)
		update := "4 更新"

		if m.downloading {
			update = "4 下载中"
		}
		if m.installed {
			update = "4 切换新版"
		} else if m.installFailed {
			update = "4 失败"
		}
		mode := "6 切换模式"
		if m.h >= 14 {
			lines = append(lines, start+mint(m.loginSummary()), start)
		} else {
			lines[len(lines)-2] = start + mint(m.loginSummary())
		}
		y := len(lines) - 1
		clear := "5 清除数据"
		if m.w < 52 {
			clear = "5 清除"
			mode = "6 模式"
			switch {
			case m.installed:
				update = "4 切换"
			case m.downloading:
				update = "4 下载"
			default:
				if !m.installFailed {
					update = "4 更新"
				}
			}
		}
		for i, label := range []string{update, clear, mode, "7 代理"} {
			x := ansi.StringWidth(lines[y])
			m.targets = append(m.targets, region{image.Rect(x, y, x+ansi.StringWidth(label), y+1), target{action: fmt.Sprint(i + 4)}})
			lines[y] += sky(label) + "  "
		}
	}
	if m.status != "" {
		if len(lines)+2 > m.h && (m.mode == "start" || m.mode == "name" || m.mode == "password") {
			lines[3] = gold(" " + simple(m.status))
		} else {
			lines = append(lines, "", gold(" "+simple(m.status)))
		}
	}
	return screen(lines, m.w, m.h)
}
func (m *model) menuPage() (int, int) {
	limit := min(9, max(1, m.h-7))
	start := m.choice / limit * limit
	return start, min(limit, len(m.groups)-start)
}
func (m *model) groupMenuTop(count int) int {
	return m.h - count - 4
}
func (m *model) groupMenu() string {
	w, h := m.w, m.h
	width := min(54, w-6)
	start, count := m.menuPage()
	margin := strings.Repeat(" ", (w-width)/2)
	lines := m.aboveSheet(m.groupMenuTop(count))
	lines = append(lines, margin+between(mint("选择群聊"), muted(fmt.Sprintf("%d / %d", m.choice+1, len(m.groups))), width), margin+line(strings.Repeat("─", width)))
	for idx := start; idx < start+count; idx++ {
		g := m.groups[idx]
		mark := "   "
		if idx == m.choice {
			mark = " > "
		}
		state := ""
		if g.needsJoin || g.expired() {
			state = "今日加入  "
		} else if g.ID == m.g {
			state = "当前  "
		} else if g.Unread > 0 {
			state = fmt.Sprintf("%d 未读  ", g.Unread)
		}
		item := between(mark+fmt.Sprintf("%d   ", idx-start+1)+simple(g.Name), state, width)
		if idx == m.choice {
			item = active(item)
		} else {
			item = light(item)
		}
		lines = append(lines, margin+item)
	}
	lines = append(lines, "", margin+muted("数字进入   j/k 选择   b/n 翻页   g 返回"))
	m.paint(lines)
	return screen(lines, w, h)
}

func (m *model) photo(pic media, w, h int) []string {
	if pic.B != 0 {
		return []string{muted("已模糊 · 请在网站查看")}
	}
	return m.pictureRows(m.displayPicture(pic), w, h, 1)
}
func (m *model) pictureRows(p *picture, w, h int, factor float64) []string {
	if p == nil {
		return []string{muted("图片 · 选中查看")}
	}
	if p.err != nil {
		return []string{gold(ansi.Truncate(simple(p.err.Error()), w, "…")), muted("v 查看 · r 重试 · o 打开原图")}
	}
	if p.img == nil {
		return []string{muted("正在读取图片…")}
	}
	if m.cell.w > 0 && !m.blocks {
		return m.reserveRaster(p.scaledRaster(w, h, m.cell, factor))
	}
	return p.scaledLines(w, h, factor)
}
func messageTime(sent, now time.Time) string {
	sent = sent.In(now.Location())
	if sent.Year() != now.Year() {
		return sent.Format("2006-01-02 15:04")
	}
	if sent.YearDay() != now.YearDay() {
		return sent.Format("01-02 15:04")
	}
	return sent.Format("15:04")
}

func (m *model) block(msg message, w, h int, selected bool) ([]string, map[int][]region, map[int]bodyLine) {
	// Align a whole paragraph as one unit so wrapped lines keep a stable
	// left edge. Move text selection and mouse targets with their content.
	width := w
	rightAligned := msg.Mine && !m.book.OwnLeft
	if rightAligned {
		width = min(w, w*3/4+8)
	}
	lines, links, textRows := m.messageLines(msg, width, h, selected)
	if rightAligned {
		for start := 0; start < len(lines); {
			if lines[start] == "" {
				start++
				continue
			}
			end, right := start, 0
			for end < len(lines) && lines[end] != "" {
				right = max(right, m.lineWidth(lines[end]))
				end++
			}
			dx := max(0, w-2-right)
			pad := strings.Repeat(" ", dx)
			for y := start; y < end; y++ {
				lines[y] = pad + lines[y]
				for i := range links[y] {
					r := &links[y][i]
					r.Rectangle = r.Add(image.Pt(dx, 0))
					r.Max.X = min(r.Max.X, w-1)
				}
				if line, ok := textRows[y]; ok {
					line.left += dx
					textRows[y] = line
				}
			}
			start = end
		}
	}
	return lines, links, textRows
}
func (m *model) messageLines(msg message, w, h int, selected bool) ([]string, map[int][]region, map[int]bodyLine) {
	var textRows map[int]bodyLine
	links := map[int][]region{}
	name := simple(msg.User.label())
	if name == "" {
		name = "群消息"
	}
	prefix := "  "
	if selected {
		prefix = mint("› ")
	}
	left := 2
	gap := "  "
	if w < 58 {
		gap = " "
	}
	stamp := ""
	if msg.Created > 0 {
		stamp = gap + muted(messageTime(time.Unix(msg.Created, 0), time.Now()))
	}
	available := w - left - 2 - ansi.StringWidth(stamp)
	handle := simple(msg.User.Username)
	if handle == name {
		handle = ""
	}
	// Prefer the short label to truncating an otherwise readable sender.
	if render := sourceLabels[msg.ClientSource]; render != nil && m.showSenderMetadata(&msg) {
		source := strings.ToUpper(msg.ClientSource)
		label := "(Love from " + source + ")"
		needed := ansi.StringWidth(name)
		if handle != "" {
			needed += 2 + ansi.StringWidth(handle)
		}
		if w < 58 || available-len(gap)-len(label) < min(44, needed) {
			label = "(" + source + ")"
		}
		if available-len(gap)-len(label) >= min(8, needed) {
			stamp = gap + render(label) + stamp
			available -= len(gap) + len(label)
		}
	}
	limit := min(44, available)
	nameWidth := limit
	if handle != "" {
		nameWidth = max(limit/2, limit-2-ansi.StringWidth(handle))
	}
	author := ansi.Truncate(name, nameWidth, "…")
	if handle != "" {
		handle = " " + ansi.Truncate("@"+handle, limit-ansi.StringWidth(author)-1, "…")
	}
	author = m.authorLabel(author, handle, msg.Mine, []rune(name)[0]%2 == 1, m.hasRainbow(&msg))
	head := prefix + author + stamp
	links[0] = []region{
		{image.Rect(0, 0, left, 1), target{msg.ID, 0, "focus"}},
		{image.Rect(left, 0, left+ansi.StringWidth(author), 1), target{msg.ID, 0, "mention"}},
	}
	lines := []string{head, ""}
	body := bodyIndent
	if msg.Deleted {
		return append(lines, body+muted("消息已撤回"), "", ""), links, nil
	}
	if msg.Reply != nil {
		ref := *msg.Reply
		if ref.ID > 0 && !ref.Deleted {
			if src, ok := m.room().replySource(ref.ID); ok {
				if m.dm != nil || src.Deleted || ref.Text == "" && !ref.Image && ref.Thumb == "" && ref.File == "" && !ref.Expired {
					ref = reference(src)
				}
			}
		}
		for _, row := range []string{sky(ansi.Truncate("│ 回复 "+ref.author(), w-8, "…")), muted("│ " + ansi.Truncate(ref.snippet(), w-10, "…"))} {
			if ref.ID > 0 {
				links[len(lines)] = []region{{image.Rect(5, 0, w-3, 1), target{ref.ID, 0, "jump"}}}
			}
			lines = append(lines, body+row)
		}
	}
	if msg.hasPacket() {
		links[len(lines)] = []region{{image.Rect(5, 0, w-3, 1), target{msg.ID, 0, "packet"}}}
		lines = append(lines, body+gold(ansi.Truncate("[查看红包] "+simple(msg.packetTitle()), w-8, "…")))
	} else if msg.Body != "" {
		text := func(part string, offset int) {
			if strings.TrimSpace(part) == "" {
				return
			}
			if textRows == nil {
				textRows = make(map[int]bodyLine)
			}
			for _, paragraph := range strings.Split(simple(part), "\n") {
				if msg.foldedLink(paragraph) {
					offset += len(paragraph) + 1
					continue
				}
				for i, s := range strings.Split(ansi.Hardwrap(paragraph, w-8, true), "\n") {
					textRows[len(lines)] = bodyLine{id: msg.ID, left: len(bodyIndent), row: len(lines), offset: offset, text: s, wrapped: i > 0}
					offset += len(s)
					lines = append(lines, body+light(s))
				}
				offset++
			}
		}
		start := 0
		if m.s != nil {
			for i, match := range stickerTags.FindAllStringSubmatchIndex(msg.Body, 3) {
				k := msg.Body[match[2]:match[3]]
				t := target{msg.ID, i, "sticker:" + k}
				var rows []string
				if m.masked && !m.shown[t] {
					rows = []string{muted("[表情已遮罩 · 点击揭开]")}
				} else if p := m.cache[k]; p != nil && p.img != nil {
					rows = m.photo(media{U: k}, min(18, w-7), max(2, min(7, h/3)))
				} else {
					continue
				}
				text(msg.Body[start:match[0]], start)
				start = match[1]
				for _, row := range rows {
					links[len(lines)] = []region{{image.Rect(5, 0, 5+m.lineWidth(row), 1), t}}
					lines = append(lines, body+row)
				}
			}
		}
		text(msg.Body[start:], start)
	}
	if v := msg.Exile; msg.System == "chat_exile" && v != nil && m.exileGroup() != nil {
		summary := fmt.Sprintf("放逐投票 · 同意 %d/4 · 不同意 %d", v.Yes, v.No)
		if ansi.StringWidth(summary) > w-7 {
			summary = fmt.Sprintf("同意 %d/4 · 不同意 %d", v.Yes, v.No)
		}
		lines = append(lines, body+gold(summary))
		for _, line := range strings.Split(ansi.Hardwrap(v.status(), w-6, true), "\n") {
			lines = append(lines, body+muted(line))
		}
		if v.open() && v.Mine == nil {
			x := len(bodyIndent)
			links[len(lines)] = []region{{image.Rect(x, 0, x+6, 1), target{msg.ID, 0, "exileYes"}}, {image.Rect(x+8, 0, x+16, 1), target{msg.ID, 0, "exileNo"}}}
			lines = append(lines, body+sky("[同意]  [不同意]"))
		}
	}
	if msg.System == "chat_poll" || msg.System == "chat_rollcall" {
		label, kind := "[参与投票]", "polls"
		if msg.System == "chat_rollcall" {
			label, kind = "[查看接龙]", "rollcalls"
		}
		links[len(lines)] = []region{{image.Rect(5, 0, 5+ansi.StringWidth(label), 1), target{msg.ID, 0, kind}}}
		lines = append(lines, body+sky(label))
	}
	if msg.Expired {
		lines = append(lines, body+muted("附件已过期"))
	}
	for i, a := range msg.Media {
		if a.K == "f" {
			links[len(lines)] = []region{{image.Rect(5, 0, w-3, 1), target{msg.ID, i, "file"}}}
			lines = append(lines, body+sky("文件  ")+ansi.Truncate(simple(a.N), w-13, "…"))
		}
	}
	if pics := msg.attachments(); len(pics) > 0 {
		if msg.Body != "" {
			lines = append(lines, "")
		}
		lines = m.mediaRows(msg.ID, pics, w, h, lines, links)
	}
	if len(msg.links) > 0 {
		lines = m.showLinks(msg, w, h, lines, links)
	}
	lines = m.reactionRows(msg, w, lines, links)
	for _, b := range msg.Boosts {
		text := simple(user{Name: b.Name, Username: b.Username}.label() + " · " + b.Text)
		if b.Mine {
			text = "[编辑] " + text
		}
		for _, line := range strings.Split(ansi.Hardwrap(text, max(1, w-7), true), "\n") {
			links[len(lines)] = []region{{image.Rect(5, 0, 5+ansi.StringWidth(line), 1), target{msg.ID, 0, "boost"}}}
			lines = append(lines, body+sky(line))
		}
	}
	if msg.ReplyCount > 0 {
		label := fmt.Sprintf("[↪ %d 条回复 · 跳转]", msg.ReplyCount)
		links[len(lines)] = []region{{image.Rect(5, 0, 5+ansi.StringWidth(label), 1), target{msg.ID, 0, "replies"}}}
		lines = append(lines, body+sky(label))
	}
	if len(lines) == 2 {
		lines = append(lines, body+muted("此消息请在网页端查看"))
	}
	return append(lines, "", ""), links, textRows
}
func (m *model) feed(w, h, top int) []string {
	m.chatTop = top
	m.chatRegions = nil
	m.hits = make([]int, h)
	m.bodyRows = make([]bodyLine, h)
	r := m.room()
	if len(r.messages) == 0 {
		label := "还没有消息"
		if g := m.abyssGroup(); g != nil && g.needsJoin {
			label = "地狱修罗 · 按 g 选择今日加入"
		}
		if m.loading {
			label = "正在同步消息…"
		}
		return []string{"", muted("  " + label)}
	}
	var lines []string
	end := h
	trim := 0
	current := r.current()
	focus := m.actionIndex()
	for i := current; i >= 0 && end > 0; i-- {
		msg := r.messages[i]
		block, links, textRows := m.block(msg, w, h, i == focus && m.page == nil && !m.menu)
		contentEnd := len(block) - 2
		if i == current {
			// Preserve the last visible character across repeated width changes.
			if anchor := m.resizeAnchor; m.resizePending && anchor.id != 0 && msg.ID == anchor.id && m.page == nil && !m.menu {
				m.resizePending = false
				last := anchor.offset + len(anchor.text) - 1
				for j, row := range textRows {
					if row.offset <= last && last < row.offset+len(row.text) {
						m.scroll = len(block) - 3 - j
						break
					}
				}
			}
			// Include the separator while moving between adjacent messages.
			endRow := len(block) - 2 - min(m.scroll, len(block)-1)
			if endRow <= 0 {
				trim = -endRow
				continue
			}
			block = block[:endRow]
		} else if trim > 0 {
			block = block[:len(block)-trim]
			trim = 0
		}
		start := max(0, len(block)-end)
		// A cropped older message needs space for both its sender and
		// content above the two blank rows separating it from the next.
		if i < current && start > 0 && end <= 3 && len(lines) > 0 {
			break
		}
		visible := block[start:]
		if start > 0 && end >= 3 {
			visible[0] = block[0]
		}
		for n, row := range visible {
			j := end - len(visible) + n
			original := start + n
			if start > 0 && end >= 3 && n == 0 {
				original = 0
			}
			if text, ok := textRows[original]; ok {
				m.bodyRows[j] = text
				if m.selection != nil {
					visible[n] = m.selection.highlight(text)
				}
			}
			if row != "" || original < contentEnd && original > 0 {
				m.hits[j] = msg.ID
			}
			for _, link := range links[original] {
				link.Rectangle = link.Add(image.Pt(0, j+top))
				m.targets = append(m.targets, link)
				if link.action == "mention" && m.hasRainbow(&msg) {
					m.rainbow.rows = append(m.rainbow.rows, j+top)
				}
				if link.action == "photo" || link.action == "inlineFrame" {
					m.chatRegions = append(m.chatRegions, link)
					if p := m.gifTargets[link.target]; p != nil {
						m.watchGIF(p)
						delete(m.gifTargets, link.target)
					}
				} else if strings.HasPrefix(link.action, "sticker:") && (!m.masked || m.shown[link.target]) {
					m.watchGIF(m.cache[strings.TrimPrefix(link.action, "sticker:")])
				}
			}
		}
		block = visible
		end -= len(block)
		lines = append(block, lines...)
	}
	return append(make([]string, end), lines...)
}
func (m *model) compact() bool { return m.w < 92 || m.h < 28 }
func (m *model) feedTop() int {
	if m.compact() {
		return 1
	}
	return 2
}

// Lay out every pending attachment before measuring the remaining chat area.
// Sixel placeholders have a different byte length from their rendered width.
func (m *model) draftStrip(head *attachment) ([]string, []region) {
	if head == nil || head.source != nil {
		return nil, nil
	}
	files := head.items()
	available := m.w - 4
	limit := min(8, max(1, m.h/4))
	if m.h < 16 {
		limit = 1
	}
	cols := max(1, (available+1)/9)
	rows := min((len(files)+cols-1)/cols, (limit+1)/2)
	cols = (len(files) + rows - 1) / rows
	pw, ph := m.previewBounds(m.w-4, m.h-6)
	pw = min(pw, (available+1)/cols-1)
	ph = min(ph, 5, (limit+1)/rows-1)
	var out []string
	var hits []region
	for start := 0; start < len(files); start += cols {
		if start > 0 {
			out = append(out, "")
		}
		y := len(out)
		x := 0
		ends := make([]int, ph)
		for i := start; i < min(len(files), start+cols); i++ {
			a := files[i]
			var tile []string
			switch {
			case m.masked && m.draftShown != a:
				label := fmt.Sprintf("%d", i+1)
				if pw >= 9 {
					label = "[遮罩 " + label + "]"
				}
				if len(files) == 1 && available >= 28 {
					label = "[待发图片已遮罩 · 点击揭开]"
				}
				tile = []string{muted(label)}
			case a.thumb.img == nil:
				tile = []string{muted(fmt.Sprint(i + 1))}
			default:
				tile = m.pictureRows(&a.thumb, pw, ph, 1)
			}
			width := m.lineWidth(tile[0])
			for j, line := range tile {
				if y+j == len(out) {
					out = append(out, "")
				}
				out[y+j] += strings.Repeat(" ", x-ends[j]) + line
				ends[j] = x + width
			}
			hits = append(hits, region{image.Rect(3+x, y, 3+x+width, y+len(tile)), target{index: i, action: "draftThumb"}})
			x += width + 1
		}
	}
	return out, hits
}

func (m *model) View() string {
	if m.rainbow.repaint {
		m.rainbow.repaint = false
		return m.animateFrame()
	}
	defer m.syncGIFs()
	defer m.syncDrops()
	m.rainbow.frame = nil
	m.frames = nil
	m.rainbow.rows = m.rainbow.rows[:0]
	m.rainbow.laidOut = true
	m.targets = nil
	m.hits = nil
	m.chatRegions = nil
	if m.player != nil && m.player.inline != nil {
		defer m.stopInvisibleVideo()
	}
	w, h := m.w, m.h
	if m.hidden {
		m.hits = nil
		return screen(nil, w, h)
	}
	if w < 38 || h < 10 {
		m.hits = nil
		return screen([]string{"请放大终端窗口（至少 38 × 10）"}, w, h)
	}
	if m.switching || (m.downloading && m.checkPanel != nil && m.page == m.checkPanel) {
		return m.upgradeView()
	}
	if m.announcement {
		return m.announcementView()
	}
	if m.mode == "start" && m.page != nil {
		return m.panelView()
	}
	if m.mode != "demo" && m.mode != "chat" {
		return m.welcome()
	}
	if m.siteView != nil {
		return m.sitePage()
	}
	if m.page != nil {
		return m.panelView()
	}
	if !m.pending {
		m.sheetAction = ""
	}
	if m.menu {
		return m.groupMenu()
	}
	if m.help {
		return screen([]string{"", mint("  尽欢 CLI  /  快捷键"), "",
			"  m / e     群聊菜单 / 消息操作",
			"  f / s     消息收藏 / 收藏的表情",
			"  /         命令菜单 · /search 搜索 · /g 切换群聊",
			"  i         输入文字，Ctrl+J 换行，Enter 发送",
			"  g         群聊菜单，数字直接进入，b/n 翻页",
			"  j / k     选择下一条 / 上一条消息",
			"  PgUp/Dn   翻页，B 遮罩图片",
			"  r         回复选中消息",
			"  1 / +     直接复读正文，@ 搜索成员",
			"  鼠标      点击看图、点击昵称 @、右键菜单",
			"  复制      拖选后 Ctrl+C 或右键，双击选词，三击选行",
			"  Alt+V     输入中粘贴图片，浏览时也可按 y",
			"  u         输入本地图片路径",
			"  v         预览图片，a/d 切图，o 打开原图",
			"  看图      双击或滚轮缩放，拖动平移，点空白关闭",
			"  t         缩略图大小：自动 / 小 / 大",
			"  x         取消回复、移除图片或回到最新",
			"  l         刷新整个界面 · 双击 Esc 隐藏终端",
			"  q         退出程序", "", muted("  按任意键返回")}, w, h)
	}
	r := m.room()
	if m.zoom {
		if i := m.photoMessage(); i >= 0 {
			msg := r.messages[i]
			pics := msg.pics()
			if m.index < len(pics) {
				return m.viewer(msg, pics)
			}
		}
		m.stopPlayback()
		m.zoom = false
		m.followID = 0
		m.resetScale()
	}
	if m.slash != nil {
		return m.slashView()
	}
	var lines []string
	if m.graphicsHint && m.mode == "demo" {
		lines = []string{gold("高清图需升级或换用支持 Sixel 的终端")}
	} else {
		lines = []string{m.header()}
	}
	if !m.compact() {
		lines = append(lines, "")
	}
	preview, thumbs := m.draftStrip(r.file)
	footer := 1 + m.draftHeight() + len(preview)
	if r.reply != 0 {
		footer += 2
	}
	if h >= 16 {
		footer++
	}
	if !m.compact() {
		footer++
	}
	bodyH := h - len(lines) - footer
	lines = append(lines, m.feed(w, bodyH, len(lines))...)
	for len(lines) < h-footer {
		lines = append(lines, "")
	}
	m.dmPreview(lines, m.feedTop())
	m.overlay(lines, len(lines))
	m.readVisibleAlerts()
	if h >= 16 {
		lines = append(lines, line(strings.Repeat("─", w-1)))
	}
	label := ""
	if m.readingHistory() && !r.ahead {
		if n := len(r.messages) - r.current() - 1; n > 0 {
			label = fmt.Sprintf("↓ 下方 %d 条", n)
		}
	}
	if r.file != nil {
		label = ""
		if r.file.source != nil {
			label += fmt.Sprintf("收藏附件 × %d", len(r.file.source.Media))
		} else {
			label += "待发送" + r.file.label()
			if n := len(r.file.items()); n > 1 {
				label = fmt.Sprintf("待发送 %d 个附件", n)
				if r.file.car {
					label += " · 轮播"
				}
				for _, item := range r.file.items() {
					if item.original != nil {
						label += " · 含原图"
						break
					}
				}
			}
		}
	}
	for _, hit := range thumbs {
		hit.Rectangle = hit.Add(image.Pt(0, len(lines)))
		m.targets = append(m.targets, hit)
	}
	for _, s := range preview {
		lines = append(lines, "   "+s)
	}
	if r.reply != 0 {
		lines = append(lines, m.replyBar(len(lines), r.draftRef())...)
	}
	lines = append(lines, m.composerBar(len(lines), label, false))
	lines = append(lines, m.draftRows()...)
	if !m.compact() {
		lines = append(lines, m.footerHints())
	}
	m.paint(lines)
	frame := screen(lines, w, h)
	if m.rainbow.pending && len(lines) == h && (len(m.rainbow.rows) > 0 || m.animateInput()) {
		m.rainbow.frame = lines
	}
	return frame
}

func (m *model) header() string {
	var g group
	for _, item := range m.groups {
		if item.ID == m.g {
			g = item
			break
		}
	}
	badge := muted("● 同步中")
	if m.mode == "demo" {
		badge = muted("● 离线演示")
	} else if m.live {
		badge = sky("● 实时")
	} else if !m.lastRead.IsZero() {
		badge = muted("● 轮询")
	}
	if m.masked {
		badge = gold("遮罩")
	}
	access := ""
	if !m.zoom {
		type button struct{ label, action string }
		var buttons []button
		if m.s != nil {
			label := "私信"
			if _, n := m.dmUnread(); n > 0 {
				label = fmt.Sprintf("私信 %d", n)
			}
			buttons = append(buttons, button{label, "dmInbox"})
		}
		if m.bridge != nil {
			buttons = append(buttons, button{"MCP", "mcp"})
		}
		if m.installed {
			buttons = append(buttons, button{"已更新·待切换", "updateClient"})
		} else if m.installFailed {
			buttons = append(buttons, button{"更新失败·查看", "updateClient"})
		} else if m.release != nil {
			label := "更新 " + m.release.Tag
			if m.downloading {
				label = "下载中 " + m.release.Tag
			}
			buttons = append(buttons, button{label, "updateClient"})
		}
		buttons = append(buttons, button{"退出", "quit"})
		for i := len(buttons) - 1; i >= 0; i-- {
			item := buttons[i]
			if item.action == "updateClient" && m.downloading && m.w < 54 {
				item.label = "下载中"
			}
			label := "[" + item.label + "]"
			if m.w < 46 {
				switch item.action {
				case "updateClient":
					if m.staged != nil {
						label = "更新" + m.release.Tag + " "
					}
				case "dmInbox":
					label = "私信 "
					if _, n := m.dmUnread(); n > 0 {
						label = "[" + item.label + "]"
					}
				case "quit":
					label = "退出"
				}
			}
			end := m.w - 1 - ansi.StringWidth(access)
			x := end - ansi.StringWidth(label)
			if x < 12 {
				continue
			}
			m.targets = append(m.targets, region{image.Rect(x, 0, end, 1), target{action: item.action}})
			access = sky(label) + access
		}
	}
	if m.dm != nil {
		back := "[返回群聊]"
		m.targets = append(m.targets, region{image.Rect(0, 0, ansi.StringWidth(back), 1), target{action: "dmBack"}})
		name := m.dm.peer().label()
		if name != m.dm.Username {
			name += " @" + m.dm.Username
		}
		if m.dm.Muted != 0 {
			name = "静音 " + name
		}
		return between(sky(back)+mint(" 私信 · "+simple(name)), access, m.w-1)
	}
	return m.chatHeading(g, badge, access)
}

func (m *model) viewer(msg message, pics []media) string {
	w, h := m.w, m.h
	pic := pics[m.index]
	if m.rawPhoto {
		pic.U = pic.originalURL()
	}
	pic = m.detectGIF(pic)
	author := msg.User.label()
	album, pos := m.album()
	caption := fmt.Sprintf(" %s预览  [%d/%d]  ·  %s  ·  #%d ", pic.kindLabel(), pos+1, len(album), simple(author), msg.ID)
	title := ansi.Truncate(strings.ReplaceAll(caption, "\n", " "), w-8, "…")
	lines := []string{m.header(), line(" ╭─") + light(title) + line(strings.Repeat("─", max(0, w-5-ansi.StringWidth(title)))+"╮")}
	body := []string{muted("[图片已遮罩 · 点击揭开]")}
	if !m.covered(msg.ID, m.index) {
		pic.B = 0
		m.watchGIF(m.cache[pic.U])
		body = m.preview(pic, w-10, h-7)
	}
	rows := h - 5
	gap := max(0, (rows-len(body))/2)
	width := 0
	for _, s := range body {
		width = max(width, m.lineWidth(s))
	}
	left := (w - width) / 2
	m.bounds = image.Rect(left, gap+2, left+width, gap+2+len(body))
	for j := 0; j < rows; j++ {
		s := ""
		if j >= gap && j-gap < len(body) {
			s = body[j-gap]
		}
		if s != "" && !strings.HasPrefix(s, "\x00") {
			s = strings.Repeat(" ", max(0, (w-ansi.StringWidth(s))/2)) + s
		}
		lines = append(lines, s)
	}
	m.paint(lines)
	for i := 2; i < len(lines); i++ {
		lines[i] = line(" │") + strings.TrimPrefix(strings.TrimPrefix(fit(lines[i], w-3), " "), " ") + line("│")
	}
	protocol := "彩色字符"
	if m.cell.w > 0 && !m.blocks {
		protocol = "Sixel"
	}
	info := ""
	if p := m.cache[pic.U]; p != nil && pic.B == 0 {
		info = p.info
	}
	if safeImage(pic.O) {
		if m.rawPhoto {
			info = "原图 · " + info
		} else {
			info = "已打码 · " + info
		}
	}
	if m.player != nil {
		info = m.player.label()
	} else if a := m.autoPlayer(pic); a != nil {
		info = a.label()
	}
	detail := between(" "+info, fmt.Sprintf("%s  %.0f%% ", protocol, max(1.0, m.scale)*100), w-5)
	if m.status != "" {
		detail = fit(" "+simple(m.status), w-5)
	}
	lines = append(lines, line(" │")+muted(detail)+line("│"), line(" ╰"+strings.Repeat("─", w-5)+"╯"), m.tools(len(album), pic, msg.ViewOnly))
	return screen(lines, w, h)
}
