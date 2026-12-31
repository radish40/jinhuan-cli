package main

import tea "github.com/charmbracelet/bubbletea"

const lookAhead = 16

// Direction is in message order, independent of terminal row coordinates.
func (m *model) browse(direction int) tea.Cmd {
	r := m.room()
	r.direction = direction
	if !m.readingHistory() {
		r.direction = 0
	}
	return tea.Batch(m.images(), m.prefetchHistory())
}

// Use the ordinary pagination lock and serial so background pages cannot
// overwrite a new room, a jump, or a newer history window.
func (m *model) prefetchHistory() tea.Cmd {
	r := m.room()
	if m.s == nil || m.loading || m.hidden || m.zoom || r.direction == 0 || !m.readingHistory() {
		return nil
	}
	i := r.current()
	if i < 0 {
		return nil
	}
	if r.direction < 0 && i <= lookAhead+min(m.h/5, 12) && r.messages[0].ID != r.oldest {
		return m.refresh(r.messages[0].ID)
	}
	if r.direction > 0 && r.ahead && len(r.messages)-1-i <= lookAhead {
		return m.refresh(0)
	}
	return nil
}

// Schedule the visible tail first. Only two of the three transfer slots
// may be used for speculative work. Rebuild the queue on every completion
// so a change of direction immediately supersedes unscheduled requests.
func (m *model) imageQueue() ([]string, int, map[string]bool) {
	r := m.room()
	keep := map[string]bool{}
	var urls []string
	add := func(u string) {
		if !keep[u] {
			keep[u] = true
			urls = append(urls, u)
		}
	}
	addMessage := func(i int) {
		msg := r.messages[i]
		if m.s != nil && !m.zoom {
			for j, k := range msg.platformKeys() {
				if !m.masked || m.shown[target{msg.ID, j, "sticker:" + k}] {
					add(k)
				}
			}
		}
		if m.s != nil && !m.zoom && !m.masked && !msg.Deleted {
			for _, rx := range msg.Reactions {
				if reactionImageKey(rx.Emoji) && (reactionIcons[rx.Emoji] == "" || m.cell.w > 0 && !m.blocks) {
					add(rx.Emoji)
				}
			}
		}
		for index, pic := range msg.pics() {
			if m.zoom {
				if index != m.index {
					continue
				}
				if m.rawPhoto {
					pic.U = pic.originalURL()
				}
			}
			if !m.covered(msg.ID, index) {
				add(pic.U)
			}
		}
	}
	if m.zoom {
		if i := m.photoMessage(); i >= 0 {
			addMessage(i)
		}
		return urls, len(urls), keep
	}
	current := r.current()
	first := max(0, current-min(15, max(2, m.h/5)))
	for i := current; i >= first; i-- {
		if i != current && len(keep) >= 24 {
			first = i + 1
			break
		}
		addMessage(i)
	}
	urgent := len(urls)
	if m.s != nil && !m.hidden && !m.masked && m.readingHistory() && r.direction != 0 {
		next := current + 1
		if r.direction < 0 {
			next = first - 1
		}
		for n := 0; n < lookAhead && next >= 0 && next < len(r.messages) && len(keep) < 24; n++ {
			addMessage(next)
			next += r.direction
		}
	}
	return urls, urgent, keep
}
