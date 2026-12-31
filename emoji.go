package main

import (
	"cmp"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type emojiGroup struct {
	Label string
	Items []string
}
type emojiPack struct {
	Key, Label, Tab, Ext string
	Items                []string
	Hidden               bool
}
type emojiCatalog struct {
	Groups            []emojiGroup
	Names, Words, Ext map[string]string
	Partial           bool
}

var platformKey = regexp.MustCompile("^[a-z]+:[a-z0-9_]+$")

func emojiText(k string) string {
	if platformKey.MatchString(k) {
		return "[" + k + "]"
	}
	return k
}

type emojiUsage struct {
	Score float64
	At    int64
}

func (u emojiUsage) score(now int64) float64 {
	return u.Score * math.Exp2(-float64(max(0, now-u.At))/(14*86400))
}
func (b *reading) ranked(now int64) []string {
	var keys []string
	for k, u := range b.EmojiHits {
		if u.score(now) >= 0.05 {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, c string) int {
		x, y := b.EmojiHits[a], b.EmojiHits[c]
		return cmp.Or(cmp.Compare(y.score(now), x.score(now)), cmp.Compare(y.At, x.At), cmp.Compare(a, c))
	})
	return keys
}
func (m *model) usedEmoji(k string) {
	b := &m.book
	b.Recent = append([]string{k}, slices.DeleteFunc(b.Recent, func(x string) bool { return x == k })...)
	b.Recent = b.Recent[:min(100, len(b.Recent))]
	now := time.Now().Unix()
	if b.EmojiHits == nil {
		b.EmojiHits = map[string]emojiUsage{}
	}
	b.EmojiHits[k] = emojiUsage{b.EmojiHits[k].score(now) + 1, now}
	ranked := b.ranked(now)
	keep := ranked[:min(80, len(ranked))]
	for key := range b.EmojiHits {
		if !slices.Contains(keep, key) {
			delete(b.EmojiHits, key)
		}
	}
	m.remember()
}
func (s *session) loadEmoji() *emojiCatalog {
	c := &emojiCatalog{Names: map[string]string{}, Words: map[string]string{}, Ext: map[string]string{"qq": "gif", "muscle": "webp", "touhou": "webp", "heartgif": "webp"}}
	var me struct {
		Emojis []struct{ Key, Label string }
		Groups []emojiGroup `json:"emoji_groups"`
	}
	var base, extra []emojiPack
	var dup map[string]any
	if s != nil {
		if s.call("GET", "/api/me", nil, &me) != nil {
			c.Partial = true
		}
		if s.stickerResource("GET", "/emoji-search.json", &c.Words) != nil {
			c.Partial = true
		}
		if s.stickerResource("GET", "/stickers/packs.json", &base) != nil {
			c.Partial = true
		}
		_ = s.stickerResource("GET", "/stickers/extra-packs.json", &extra)
		_ = s.stickerResource("GET", "/stickers/dupes.json", &dup)
	}
	var featured []string
	for _, e := range me.Emojis {
		featured = append(featured, e.Key)
		c.Names[e.Key] = e.Label
	}
	if len(featured) == 0 {
		featured = strings.Fields("❤️ 👍 😆 😮 👏 🎊 🤗 😳 🥲 🦃 😺 😂 🤣 😭 🔥 🤔 👀 🤝 😍 😅 😘 😎 🥳 🥰 😢 🙏 💯 🎉")
	}
	c.Groups = append([]emojiGroup{{"精选", featured}}, me.Groups...)
	seen := map[string]bool{}
	merged := map[string]string{"ld-bili": "B站", "bb": "B站", "bm": "B站", "ld-tieba": "贴吧", "tieba": "贴吧", "ld-lark": "飞书", "ld-xhs": "小红书"}
	for _, p := range append(base, extra...) {
		if seen[p.Key] || p.Hidden {
			continue
		}
		seen[p.Key] = true
		if slices.Contains([]string{"png", "gif", "webp"}, p.Ext) {
			c.Ext[p.Key] = p.Ext
		}
		if p.Tab == "" {
			p.Tab = p.Key
		}
		label := merged[p.Tab]
		if label == "" {
			label = strings.TrimPrefix(p.Label, "L站·")
		}
		if p.Key == "muscle" {
			label = "💗"
			slices.Reverse(p.Items)
		}
		label = "表情包 · " + label
		i := slices.IndexFunc(c.Groups, func(g emojiGroup) bool { return g.Label == label })
		for _, name := range p.Items {
			k := p.Key + ":" + name
			if _, ok := dup[k]; ok || !platformKey.MatchString(k) {
				continue
			}
			if i < 0 {
				i = len(c.Groups)
				c.Groups = append(c.Groups, emojiGroup{Label: label})
			}
			c.Groups[i].Items = append(c.Groups[i].Items, k)
		}
	}
	return c
}
func (m *model) myEmoji() tea.Cmd {
	if m.emojis == nil {
		s := m.s
		var catalog *emojiCatalog
		return m.work(func() error { catalog = s.catalog(false); return nil }, func() tea.Cmd { m.emojis = catalog; return m.myEmoji() })
	}
	return m.showPack(message{}, "我的表情", m.book.SavedEmoji)
}
func (m *model) emojiMenu(msg message) tea.Cmd {
	return m.openEmoji(msg, true)
}
func (m *model) openEmoji(msg message, home bool) tea.Cmd {
	if m.emojis == nil {
		s := m.s
		if s != nil {
			var c *emojiCatalog
			return m.work(func() error { c = s.catalog(false); return nil }, func() tea.Cmd { m.emojis = c; return m.openEmoji(msg, home) })
		}
		m.emojis = s.loadEmoji()
	}
	c := m.emojis
	if home {
		return m.showPack(msg, "常用", m.frequentEmoji())
	}
	p := m.show("表情分类 · 右键或 P 置顶")
	p.add("搜索表情", func() tea.Cmd { return m.searchEmoji(msg) })
	if msg.ID == 0 {
		p.add("收藏的表情", m.stickerList)
	}
	p.add("常用", func() tea.Cmd {
		return m.showPack(msg, "常用", m.frequentEmoji())
	})
	p.add("我的表情", func() tea.Cmd { return m.showPack(msg, "我的表情", m.book.SavedEmoji) })
	p.add("最近使用", func() tea.Cmd { return m.showPack(msg, "最近使用", m.book.Recent) })
	p.add("已置顶", func() tea.Cmd { return m.showPack(msg, "已置顶", m.book.Pinned) })
	groups := slices.Clone(c.Groups)
	rank := func(k string) int {
		i := slices.Index(m.book.EmojiOrder, k)
		if i < 0 {
			return len(m.book.EmojiOrder)
		}
		return i
	}
	slices.SortStableFunc(groups, func(a, b emojiGroup) int { return rank(a.Label) - rank(b.Label) })
	start := len(p.rows)
	for _, g := range groups {
		p.add(fmt.Sprintf("%s  ·  %d", g.Label, len(g.Items)), func() tea.Cmd { return m.showPack(msg, g.Label, g.Items) })
	}
	p.alternate = func(i int) tea.Cmd {
		if i < start || i >= start+len(groups) {
			return nil
		}
		label := groups[i-start].Label
		m.book.EmojiOrder = append([]string{label}, slices.DeleteFunc(m.book.EmojiOrder, func(x string) bool { return x == label })...)
		m.remember()
		m.page = p.back
		return m.openEmoji(msg, false)
	}
	if s := m.s; s != nil {
		p.add("刷新表情目录", func() tea.Cmd {
			var catalog *emojiCatalog
			return m.work(func() error { catalog = s.catalog(true); return nil }, func() tea.Cmd { m.emojis = catalog; m.page = p.back; return m.openEmoji(msg, false) })
		})
	}
	if c.Partial {
		p.info = "部分资源未加载，可在列表末尾重试"
	}
	return nil
}
func (m *model) frequentEmoji() []string {
	if m.emojis == nil || len(m.emojis.Groups) == 0 {
		return m.book.Pinned
	}
	keys := slices.DeleteFunc(m.book.ranked(time.Now().Unix()), func(k string) bool { return slices.Contains(m.book.Pinned, k) })
	return slices.Concat(m.book.Pinned, keys[:min(32, len(keys))], strings.Fields("⬆️ ⬇️ ⬅️ ➡️"), m.emojis.Groups[0].Items)
}
func (m *model) pickEmoji(msg message, k string) tea.Cmd {
	if msg.ID != 0 {
		return m.mutate(msg, "reactions", k)
	}
	m.usedEmoji(k)
	return m.insert(emojiText(k))
}
func (m *model) shortReply(msg message) tea.Cmd {
	initial := ""
	for _, b := range msg.Boosts {
		if b.Mine {
			initial = b.Text
		}
	}
	return m.ask("短句回应 · 最多 12 字 · 清空撤销", initial, func(v string) tea.Cmd {
		text := strings.Join(strings.Fields(v), " ")
		if utf8.RuneCountInString(text) > 12 {
			return m.report(fmt.Errorf("最多 12 个字"))
		}
		return m.mutate(msg, "boosts", text)
	})
}
func (m *model) readers(id int) tea.Cmd {
	var result struct{ Reads map[int]map[string]bool }
	return m.request("GET", m.groupPath(fmt.Sprintf("reads?ids=%d", id)), nil, &result, func() tea.Cmd {
		p := m.show(fmt.Sprintf("#%d · @ 已读情况", id))
		for _, name := range slices.Sorted(maps.Keys(result.Reads[id])) {
			state := "未读"
			if result.Reads[id][name] {
				state = "已读"
			}
			p.add("@"+name+"  "+state, nil)
		}
		return nil
	})
}

// Only fetch well-formed same-origin sticker assets, with a bounded number
// of requests per message. Keep the original text visible if an asset is absent.
var stickerTags = regexp.MustCompile(`\[([a-z]{1,32}:[a-z0-9_]{1,80})\]`)

func (msg message) platformKeys() []string {
	if msg.Deleted || msg.hasPacket() || !strings.Contains(msg.Body, "[") {
		return nil
	}
	var keys []string
	for _, match := range stickerTags.FindAllStringSubmatch(msg.Body, 3) {
		keys = append(keys, match[1])
	}
	return keys
}
func (m *model) stickerExt(key string) string {
	pack, _, _ := strings.Cut(key, ":")
	if m.emojis != nil && m.emojis.Ext[pack] != "" {
		return m.emojis.Ext[pack]
	}
	switch pack {
	case "qq":
		return "gif"
	case "muscle", "touhou", "heartgif", "paiju", "paijuka":
		return "webp"
	}
	return "png"
}
func (s *session) platformPicture(k, ext string) picture {
	p := picture{url: k, err: fmt.Errorf("站点未提供预览，仍可使用表情代码")}
	if s == nil || !reactionImageKey(k) {
		return p
	}
	v, _, _ := s.stickerLoads.Do(k, func() (any, error) {
		if im := s.disk.image(k); im != nil {
			return picture{url: k, img: im}, nil
		}
		pic := s.fetchPlatformPicture(k, ext)
		s.disk.storeImage(k, pic.img)
		return pic, nil
	})
	return v.(picture)
}
func (s *session) fetchPlatformPicture(k, ext string) picture {
	p := picture{url: k, err: fmt.Errorf("站点未提供预览，仍可使用表情代码")}
	pack, name, _ := strings.Cut(k, ":")
	if icon := reactionIcons[k]; icon != "" {
		var b []byte
		if s.stickerResource("raw", "/emoji/"+icon+".png", &b) == nil {
			if f, e := preparePaste(b); e == nil {
				return picture{url: k, img: f.thumb.img}
			}
		}
		return p
	}
	base := "/stickers/" + pack + "/"
	if pack == "heartgif" || pack == "touhou" {
		var b []byte
		if s.stickerResource("raw", base+"thumbs/"+name+".webp", &b) == nil {
			if a, err := preparePaste(b); err == nil {
				return picture{url: k, img: a.thumb.img}
			}
		}
	}
	tried := map[string]bool{}
	for _, suffix := range []string{ext, "png", "gif", "webp"} {
		if tried[suffix] || !slices.Contains([]string{"png", "gif", "webp"}, suffix) {
			continue
		}
		tried[suffix] = true
		var b []byte
		if suffix == "gif" {
			b = s.gifSticker(base + name + ".gif")
		} else if s.stickerResource("raw", base+name+"."+suffix, &b) != nil {
			continue
		}
		if len(b) > 0 {
			if f, e := preparePaste(b); e == nil {
				p.img = f.thumb.img
				if suffix == "gif" {
					p.gifData = b
					p.isGIF = true
				}
				p.err = nil
				break
			}
		}
	}
	return p
}

func (m *model) searchEmoji(msg message) tea.Cmd {
	c := m.emojis
	return m.ask("搜索表情 · 中文 / 英文 / 编号", "", func(q string) tea.Cmd {
		var results []string
		tokens := strings.Fields(strings.ToLower(strings.ReplaceAll(q, "️", "")))
		seen := map[string]bool{}
		for _, g := range c.Groups {
			for _, k := range g.Items {
				if seen[k] {
					continue
				}
				text := strings.ToLower(strings.ReplaceAll(strings.Join([]string{k, c.Names[k], c.Words[k], packName(k), g.Label}, " "), "️", ""))
				if !slices.ContainsFunc(tokens, func(t string) bool { return !strings.Contains(text, t) }) {
					results = append(results, k)
					seen[k] = true
				}
			}
		}
		return m.showPack(msg, "搜索结果", results)
	})
}
