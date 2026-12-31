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

func (m *model) reactionRows(msg message, w int, lines []string, links map[int][]region) []string {
	row := bodyIndent
	flush := func() {
		if row != bodyIndent {
			lines = append(lines, row)
			row = bodyIndent
		}
	}
	for _, rx := range msg.Reactions {
		label := strings.Join(strings.Fields(simple(m.reactionLabel(rx.Emoji))), " ")
		if rx.Mine {
			label = "✓ " + label
		}
		var names []string
		for _, u := range rx.Who {
			if name := strings.Join(strings.Fields(simple(u.label())), " "); name != "" {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			label += fmt.Sprintf(" %d", rx.Count)
		} else if len(names) < rx.Count {
			names = append(names, fmt.Sprintf("另%d人", rx.Count-len(names)))
		}
		badge := gold("[" + ansi.Truncate(label, max(4, (w-9)/2), "…") + "]")
		available := w - 2 - len(bodyIndent) - ansi.StringWidth(badge) - 1
		for i, name := range names {
			names[i] = ansi.Truncate(name, available, "…")
		}
		first := true
		for {
			part := badge
			if len(names) > 0 {
				n := 1
				for n < len(names) && ansi.StringWidth(strings.Join(names[:n+1], "、")) <= available {
					n++
				}
				part += " " + sky(strings.Join(names[:n], "、"))
				names = names[n:]
			}
			if !first || ansi.StringWidth(row)+2+ansi.StringWidth(part) > w-2 {
				flush()
			}
			if row != bodyIndent {
				row += "  "
			}
			x := ansi.StringWidth(row)
			links[len(lines)] = append(links[len(lines)], region{image.Rect(x, 0, x+ansi.StringWidth(badge), 1), target{msg.ID, 0, "rx:" + rx.Emoji}})
			row += part
			first = false
			if len(names) == 0 {
				break
			}
		}
	}
	flush()
	return lines
}
