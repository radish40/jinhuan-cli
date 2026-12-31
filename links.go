package main

import (
	"fmt"
	"image"
	"net/url"
	"path"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Preview endpoints index each family independently, including direct images
// among web links. Build site media paths from message IDs and indices.
type linkCard struct {
	address, host, title, endpoint string
	sitePage, dropID, detail       string
	document                       string
	opened                         bool
	failed                         bool
	pictures                       []media
}
type linkResult struct {
	serial, id int
	body       string
	cards      []linkCard
}

var linkPattern = regexp.MustCompile("https?://[^\\s<>\\\"'`）)\\]】、，。；！？]+")
var noPreviewHost = regexp.MustCompile(`(^|\.)(linux\.do|ldstatic\.com)$`)
var publicName = regexp.MustCompile(`^[a-z0-9.-]+\.[a-z][a-z0-9-]*\.?$`)
var sharePatterns = []struct {
	pattern *regexp.Regexp
	kind    string
}{
	{regexp.MustCompile(`^(?:www\.|mobile\.)?(?:x|twitter)\.com/(?:[\w]{1,30}|i/web)/status/([0-9]{5,25})(?:/(?:photo|video)/\d)?/?$`), "X"},
	{regexp.MustCompile(`^(?:(?:www\.)?douyin\.com|jingxuan\.douyin\.com|www\.iesdouyin\.com)/(?:m/|share/)?(?:video|note)/([0-9]{5,25})/?$`), "抖音"},
	{regexp.MustCompile(`^v\.douyin\.com/([\w-]{4,40})/?$`), "抖音"},
	{regexp.MustCompile(`^(?:(?:www\.)?weibo\.com/(?:\d{4,20}|2/detail)|m\.weibo\.(?:cn|com)/(?:detail|status))/([a-zA-Z0-9]{5,25})/?$`), "微博"},
	{regexp.MustCompile(`^(?:(?:www\.)?instagram\.com|instagr\.am)/(?:[\w.]{1,30}/)?(?:p|reels?|tv)/([\w-]{5,40})/?$`), "Instagram"},
	{regexp.MustCompile(`^(?:www\.)?tiktok\.com/@[\w.-]+/(?:video|photo)/(\d{5,25})/?$`), "TikTok"},
	{regexp.MustCompile(`^(?:(?:www\.|m\.)?bilibili\.com/video/(?:BV[\da-zA-Z]{10}|av[1-9]\d{0,19})|b23\.tv/[\w-]{1,32})/?$`), "哔哩哔哩"},
}

func linkHost(host string) string {
	return strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(host), "."), "www.")
}
func skipPreview(host string) bool {
	return noPreviewHost.MatchString(strings.TrimSuffix(strings.ToLower(host), "."))
}

func parseLinks(msg message, site string) []linkCard {
	if msg.Deleted || msg.Expired || msg.ID <= 0 || msg.System != "" || msg.hasPacket() || !strings.Contains(msg.Body, "://") {
		return nil
	}
	origin, _ := url.Parse(site)
	var cards []linkCard
	seen := map[string]bool{}
	indices := map[string]int{}
	for _, raw := range linkPattern.FindAllString(msg.Body, -1) {
		original := raw
		raw = strings.TrimRight(raw, ".,!;:")
		u, e := url.Parse(raw)
		if e != nil || len(raw) > 2048 || u.User != nil || strings.Contains(raw, "\\") || simple(raw) != raw {
			continue
		}
		// Match the site URL parser, which removes explicit default ports.
		if port := u.Port(); port != "" && !(u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80") {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if !publicName.MatchString(host) {
			continue
		}
		u.Host = host
		u.Fragment = ""
		if u.Path == "" {
			u.Path = "/"
		}
		key, family, kind := u.String(), "link", ""
		if u.Scheme == "https" {
			for _, p := range sharePatterns {
				if match := p.pattern.FindStringSubmatch(host + u.Path); match != nil {
					kind = p.kind
					family = "social"
					if kind == "哔哩哔哩" {
						family = "bilibili"
					} else if kind == "X" {
						key = "x:" + match[1]
					}
					break
				}
			}
		}
		dropID := ""
		if strings.TrimSuffix(host, ".") == "drop.lafi.sh" && strings.HasPrefix(u.Path, "/f/") {
			match := dropPath.FindStringSubmatch(u.EscapedPath())
			if host != "drop.lafi.sh" || u.Scheme != "https" || match == nil || original != raw && !strings.HasSuffix(original, ";") {
				continue
			}
			dropID = match[1]
			key = "drop:" + dropID
			family = "drop"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		card := linkCard{address: raw, host: host}
		if origin != nil && linkHost(host) == linkHost(origin.Hostname()) {
			if u.Path == u.EscapedPath() && strings.HasPrefix(u.Path, "/img/") && safeImage(u.Path) && u.RawQuery == "" {
				card.title = "站内图片"
				card.pictures = []media{{U: u.Path, linked: true}}
			} else if u.Scheme == "https" && sitePagePath.MatchString(u.EscapedPath()) {
				card.sitePage = "https://" + origin.Hostname() + u.Path
				card.title = sitePageTitle(u.Path)
			} else {
				continue
			}
		} else {
			idx := indices[family]
			indices[family]++
			base := fmt.Sprintf("/api/chat/messages/%d/preview", msg.ID)
			// Preserve the server index and manual copy/open without creating
			// preview endpoints or media for excluded links.
			switch {
			case skipPreview(host):
			// Keep only the raw address for the message menu.
			case family == "drop":
				card.dropID = dropID
				card.title = "寄存柜文件 · " + dropID
				card.endpoint = fmt.Sprintf("%s/drop?index=%d&file=%s", base, idx, dropID)
			case family == "social":

				card.title = kind + " 分享"
				if kind != "TikTok" {
					card.endpoint = fmt.Sprintf("%s?index=%d", base, idx)
				}
			case family == "bilibili":
				card.title = "哔哩哔哩视频"
				if host == "b23.tv" {
					card.endpoint = fmt.Sprintf("%s/bilibili?index=%d", base, idx)
				} else {
					card.title += " · " + path.Base(u.Path)
				}
			default:
				ext := strings.ToLower(path.Ext(u.Path))
				switch ext {
				case ".png", ".jpg", ".jpeg", ".gif", ".webp":
					if u.Scheme == "https" {
						card.title = "图片"
						pic := media{U: key, linked: true}
						if strings.EqualFold(path.Ext(u.Path), ".gif") {
							pic.K = "g"
						}
						card.pictures = []media{pic}
					}
				case ".mp4", ".mov", ".webm", ".m4v":
					if u.Scheme == "https" {
						card.title = "视频"
						card.pictures = []media{{U: key, V: key, K: "v", linked: true}}
					}
				}
				if card.title == "" {
					card.title = "网页"
					card.endpoint = fmt.Sprintf("%s/link?index=%d", base, idx)
				}
			}
		}
		cards = append(cards, card)
		if len(cards) == 2 {
			break
		}
	}
	return cards
}
func oneLine(s string) string { return strings.Join(strings.Fields(simple(s)), " ") }
func (card *linkCard) resolve(s *session) {
	if card.sitePage != "" {
		card.resolveSite(s.ctx)
		return
	}
	if card.endpoint == "" || card.dropID != "" {
		return
	}
	var data struct {
		Title, Description, Image string
		Sensitive                 bool
		Available                 *bool
		Reason                    string
		Media                     []struct{ Kind, Poster string }
		Embed                     struct{ URL string }
	}
	endpoint, query, _ := strings.Cut(card.endpoint, "?")
	if s.call("GET", card.endpoint, nil, &data) != nil {
		card.failed = true
		card.title = "暂时无法预览"
		return
	}
	if data.Sensitive {
		card.title = "敏感内容，已隐藏预览"
		return
	}
	if data.Available != nil && !*data.Available {
		card.failed = data.Reason != "login"
		card.title = "暂时无法预览"
		if !card.failed {
			card.title = "需要登录原站查看"
		}
		return
	}
	if strings.HasSuffix(endpoint, "/bilibili") {
		if u, e := url.Parse(data.Embed.URL); e == nil && u.Hostname() == "www.bilibili.com" {
			card.title += " · " + oneLine(path.Base(u.Path))
		}
		return
	}
	web := strings.HasSuffix(endpoint, "/link")
	// For X, the API puts the author's name in Title and the post in Description.
	title := oneLine(data.Title)
	if card.title == "X 分享" && oneLine(data.Description) != "" {
		title = oneLine(data.Description)
	}
	if title != "" && title != card.host && title != card.address {
		card.title = title
	} else if web {
		if u, err := url.Parse(card.address); err == nil && u.Path != "" && u.Path != "/" {
			card.title = u.EscapedPath()
		}
	} else if text := oneLine(data.Description); text != "" {
		card.title = text
	}
	// Generic Open Graph images are often unreadable screenshots of the title.
	if web {
		return
	}
	for i, item := range data.Media {
		if i >= 12 {
			break
		}
		source := fmt.Sprintf("%s/media/%d?%s", endpoint, i, query)
		pic := media{U: source, linked: true}
		if item.Kind == "video" {
			pic.V, pic.K = source, "v"
			if item.Poster != "" {
				pic.U += "&poster=1"
			}
		} else if item.Kind != "image" {
			continue
		}
		card.pictures = append(card.pictures, pic)
	}
	if len(card.pictures) == 0 && strings.HasPrefix(data.Image, "https://") {
		if img, err := url.Parse(data.Image); err == nil && !skipPreview(img.Hostname()) {
			card.pictures = []media{{U: data.Image, linked: true}}
		}
	}
}

// Fold only whole URL lines represented by a card. Inline links, failed
// previews and the original text used by copy/edit stay intact.
func (msg message) foldedLink(line string) bool {
	for _, card := range msg.links {
		if !card.failed && strings.TrimSpace(line) == card.address && !skipPreview(card.host) {
			return true
		}
	}
	return false
}

func (m *model) previewLinks() tea.Cmd {
	if m.s == nil || m.dm != nil || m.bot || m.hidden || m.zoom || m.book.NoLinks || m.linkJobs >= 2 {
		return nil
	}
	for _, g := range m.groups {
		if g.ID == m.g && g.Abyss != nil {
			return nil
		}
	}
	r := m.room()
	for i, last := r.current(), max(0, r.current()-min(15, max(2, m.h/5))); i >= last; i-- {
		msg := &r.messages[i]
		if msg.links != nil || !strings.Contains(msg.Body, "://") {
			continue
		}
		cards := parseLinks(*msg, m.site)
		msg.links = []linkCard{}
		if len(cards) == 0 {
			continue
		}
		preview := false
		for _, card := range cards {
			if skipPreview(card.host) || card.dropID != "" {
				msg.links = append(msg.links, card)
				continue
			}
			preview = true
			msg.links = append(msg.links, linkCard{address: card.address, host: card.host, title: "正在读取预览…"})
		}
		if !preview {
			continue
		}
		s := m.s
		result := linkResult{m.serial, msg.ID, msg.Body, cards}
		m.linkJobs++
		return func() tea.Msg {
			for i := range result.cards {
				result.cards[i].resolve(s)
			}
			return result
		}
	}
	return nil
}

func (m *model) showLinks(msg message, w, h int, lines []string, links map[int][]region) []string {
	offset := len(msg.attachments())
	for i, card := range msg.links {
		if skipPreview(card.host) {
			continue
		}
		width := max(8, w-len(bodyIndent)-4)
		row := func(label string) {
			links[len(lines)] = []region{{image.Rect(len(bodyIndent), 0, w-2, 1), target{msg.ID, i, "linkInfo"}}}
			lines = append(lines, bodyIndent+label)
		}
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
		title := card.title
		if card.dropID != "" && !card.opened && !m.masked {
			title = "正在读取寄存柜文件…"
		}
		row(sky("│ " + ansi.Truncate(title, width, "…")))
		host := card.host
		if card.detail != "" {
			host = card.detail + " · " + host
		}
		if card.sitePage != "" {
			host = "站内 · " + host
		}
		row(muted("│ " + ansi.Truncate(host, width, "…")))
		if card.dropID != "" {
			links[len(lines)-1][0].action = "dropPreview"
			links[len(lines)-2][0].action = "dropPreview"
			if card.document != "" && !m.masked {
				text := ansi.Hardwrap(strings.ToValidUTF8(card.document[:min(len(card.document), 2048)], ""), min(76, width), true)
				parts := strings.Split(text, "\n")
				count := min(len(parts), max(2, min(8, h/4)))
				for j, s := range parts[:count] {
					if j == count-1 && len(parts) > count {
						s = ansi.Truncate(s, width-1, "") + "…"
					}
					row(muted("│ " + s))
					links[len(lines)-1][0].action = "dropPreview"
				}
			}
		}
		if len(card.pictures) > 0 {
			lines = m.mediaRowsAt(msg.ID, card.pictures, offset, w, h, lines, links)
			offset += len(card.pictures)
		}
	}
	return lines
}
func (m *model) linkInfo(id, index int) tea.Cmd {
	msg, ok := m.room().replySource(id)
	if !ok || msg.Deleted || index < 0 || index >= len(msg.links) {
		return nil
	}
	c := msg.links[index]
	p := m.show("链接 · " + c.host)
	p.compact = true
	p.add("复制原链接", func() tea.Cmd { return m.copyText(c.address) })
	p.add("浏览器打开原链接", func() tea.Cmd {
		return m.confirmExternal(c.address)
	})
	retry := c.failed
	for _, pic := range c.pictures {
		if cached := m.cache[pic.U]; cached != nil && cached.err != nil {
			retry = true
		}
	}
	if !retry {
		return nil
	}
	p.add("重新读取预览", func() tea.Cmd {
		for i := range m.room().messages {
			item := &m.room().messages[i]
			if item.ID == id && item.Body == msg.Body {
				for _, card := range item.links {
					for _, pic := range card.pictures {
						if cached := m.cache[pic.U]; cached != nil && cached.err != nil {
							delete(m.cache, pic.U)
						}
					}
				}
				item.links = nil
				break
			}
		}
		m.finish("")
		return m.images()
	})

	return nil
}

func (m *model) toggleLinks() tea.Cmd {
	m.book.NoLinks = !m.book.NoLinks
	m.remember()
	if m.book.NoLinks {
		m.closeDrop()
		for _, r := range m.rooms {
			for i := range r.messages {
				r.messages[i].links = nil
			}
		}
		m.stopPlayback()
		m.finish("链接预览已关闭")
		return tea.ClearScreen
	}
	m.finish("链接预览已开启")
	return m.images()
}

func (m *model) confirmExternal(address string) tea.Cmd {
	return m.confirm("打开外部链接？ "+address, func() tea.Cmd {
		s := m.s
		return m.work(func() error { return s.openExternal(address) }, func() tea.Cmd { return m.finish("已打开链接") })
	})
}
