package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// A normal history row carries up to three names per emoji. Only ask for
// the full list near the viewport, using the site's own anonymous aliases.
type reactionResult struct {
	room  *room
	id    int
	retry time.Time
	names map[string][]user
}

func (m *model) loadResponders() tea.Cmd {
	if m.s == nil || m.dm != nil || m.bot || m.switching || m.hidden || m.zoom || m.reactionJobs >= 2 {
		return nil
	}
	r := m.room()
	for i, last := r.current(), max(0, r.current()-min(20, m.h/4)); i >= last; i-- {
		msg := &r.messages[i]
		if msg.Deleted || msg.rxLookup != nil && (msg.rxLookup.retry.IsZero() || time.Now().Before(msg.rxLookup.retry)) {
			continue
		}
		for _, rx := range msg.Reactions {
			if len(rx.Who) >= rx.Count {
				continue
			}
			result := &reactionResult{room: r, id: msg.ID}
			msg.rxLookup = result
			m.reactionJobs++
			s := m.s
			return func() tea.Msg {
				var out struct {
					Items []struct{ Emoji, Name, Username string }
				}
				if s.call("GET", msgPath(result.id)+"/reactions", nil, &out) == nil {
					result.names = map[string][]user{}
					for _, x := range out.Items {
						result.names[x.Emoji] = append(result.names[x.Emoji], user{Name: x.Name, Username: x.Username})
					}
				}
				return result
			}
		}
	}
	return nil
}

func (m *model) applyResponders(v *reactionResult) tea.Cmd {
	m.reactionJobs = max(0, m.reactionJobs-1)
	r := v.room
	v.room = nil
	for i := range r.messages {
		msg := &r.messages[i]
		if msg.ID != v.id || msg.rxLookup != v || msg.Deleted {
			continue
		}
		for j, rx := range msg.Reactions {
			names := v.names[rx.Emoji]
			if len(names) == rx.Count {
				msg.Reactions[j].Who = names
			} else if len(rx.Who) < rx.Count {
				v.retry = time.Now().Add(time.Minute)
			}
		}
		v.names = nil
		break
	}
	return m.loadResponders()
}

// The web client uses these seven image assets for its featured Unicode
// reactions. The original key is also the mutation payload, never the URL.
var reactionIcons = map[string]string{
	"❤️": "heart", "👍": "thumbsup", "😆": "laughing", "😮": "open_mouth", "👏": "clap", "🎊": "confetti_ball", "🤗": "hugs",
}

func reactionImageKey(k string) bool {
	return reactionIcons[k] != "" || len(k) <= 113 && platformKey.MatchString(k)
}

func (m *model) reactionIcon(k string) []string {
	if m.masked || !reactionImageKey(k) {
		return nil
	}
	p := m.cache[k]
	if p == nil || p.img == nil || p.err != nil {
		return nil
	}
	if m.cell.w > 0 && m.cell.h > 0 && !m.blocks {
		return m.reserve(p, 3, 1)
	}
	// Keep native Unicode glyphs on text terminals. Custom stickers get a
	// small color sample alongside their accessible name.
	if reactionIcons[k] != "" {
		return nil
	}
	return p.lines(4, 2)
}

func (m *model) reactionRows(msg message, w int, lines []string, links map[int][]region) []string {
	left := len(bodyIndent)
	x := left
	var row []string
	flush := func() {
		lines = append(lines, row...)
		row = nil
		x = left
	}
	for _, rx := range msg.Reactions {
		var names []string
		for _, u := range rx.Who {
			if name := oneLine(u.label()); name != "" {
				names = append(names, name)
			}
		}
		count := ""
		if len(names) == 0 {
			count = fmt.Sprintf(" %d", rx.Count)
		} else if len(names) < rx.Count {
			names = append(names, fmt.Sprintf("另%d人", rx.Count-len(names)))
		}
		mark := ""
		if rx.Mine {
			mark = "✓ "
		}
		for {
			icon := m.reactionIcon(rx.Emoji)
			label := oneLine(m.reactionLabel(rx.Emoji))
			// One terminal row is enough for a full-resolution reaction icon.
			if len(icon) > 0 && m.cell.w > 0 && !m.blocks {
				label = ""
			}
			label = ansi.Truncate(label, max(4, (w-9)/2), "…")
			badge := gold("[" + mark + label + count + "]")
			if len(icon) > 0 {
				if label != "" {
					label = " " + label
				}
				badge = gold(mark) + icon[0] + gold(label+count)
			}
			bw := m.lineWidth(badge)
			available := max(1, w-3-left-bw)
			part := badge
			if len(names) > 0 {
				group := ansi.Truncate(names[0], available, "…")
				names = names[1:]
				for len(names) > 0 && ansi.StringWidth(group+"、"+names[0]) <= available {
					group += "、" + names[0]
					names = names[1:]
				}
				part += " " + sky(group)
			}
			width := m.lineWidth(part)
			if x > left && x+2+width > w-2 {
				flush()
			}
			if x > left {
				x += 2
			}
			for j := 0; j < max(1, len(icon)); j++ {
				if len(row) <= j {
					row = append(row, "")
				}
				text := part
				if j > 0 {
					text = icon[j]
				}
				row[j] += strings.Repeat(" ", max(0, x-m.lineWidth(row[j]))) + text
				y := len(lines) + j
				hitWidth := bw
				if j > 0 {
					hitWidth = m.lineWidth(text)
				}
				links[y] = append(links[y], region{image.Rect(x, 0, x+hitWidth, 1), target{msg.ID, 0, "rx:" + rx.Emoji}})
			}
			x += width
			if len(names) == 0 {
				break
			}
			flush()
		}
	}
	flush()
	return lines
}
