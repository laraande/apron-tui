package ui

import (
	"slices"

	"github.com/laraande/apron-tui/internal/client"
)

// Asking about a `#room_id` that no list has named (slice M3.10e, brief
// docs/briefs/M3.10e.md, B1 to B3; docs/DESIGN.md §4.3): the IDs that the
// messages and notices with a row on screen write, unknown in the pane's
// server, are handed to its session (client.Session.AskRooms), which asks.

// askedFrom is what the IDs were last taken from: the layout, its rows in
// view, the server and its titles. While it stands, no text is scanned again
// and nothing is handed over.
type askedFrom struct {
	lay      *paneLayout
	top, end int
	srv, gen int
	// ok: set in one that was taken, so that the zero value matches none.
	ok bool
}

// handRooms hands the sessions the IDs to ask about, the topmost first, when
// they changed. The pane's server gets those on screen; the others none. A
// popup, a view or help over the pane leaves it on screen; with the terminal
// too small for a pane, nothing is.
func (m *Shell) handRooms() {
	at := askedFrom{ok: true}
	at.srv = m.cur.srv
	w, n := m.paneSize()
	if w > 0 && n > 0 && at.srv >= 0 && at.srv < len(m.servers) && m.hasPane() && !m.loadingPane() && m.mayWriteRooms() {
		c, top, _, newer := m.paneWindow(w, n)
		end := min(top+n, len(c.rows))
		if newer > 0 {
			end = min(end, top+n-1) // the newer row covers the last one
		}
		at.lay, at.top, at.end, at.gen = c, top, end, m.servers[at.srv].titleGen
	}
	if at == m.asked {
		return
	}
	m.asked = at
	var ids []string
	if at.lay != nil {
		ids = m.unknownRooms(at, w)
	}
	for i := range m.servers {
		s := &m.servers[i]
		want := ids
		if i != at.srv {
			want = nil
		}
		if slices.Equal(s.askSent, want) {
			continue
		}
		s.askSent = want
		switch {
		case m.askRooms != nil:
			m.askRooms(i, want)
		case s.session != nil:
			s.session.AskRooms(want)
		}
	}
}

// mayWriteRooms reports a current pane with a text that may write a
// `#room_id`, looked at once for each change of its items: a pane with none
// is not laid out here.
func (m *Shell) mayWriteRooms() bool {
	p := m.layoutPane()
	if p == nil {
		return false
	}
	if p.hashRev != p.rev+1 {
		p.hashRev, p.hash = p.rev+1, false
		for k := range p.items {
			if it := &p.items[k]; !it.block() && !it.own && textHasHash(it) {
				p.hash = true
				break
			}
		}
	}
	return p.hash
}

// unknownRooms are the IDs of the messages and notices in at's rows that are
// neither in the sidebar nor known (B1): at most render.MaxRoomIDs of each
// message's text (B2), as its body was rendered, with what a fold hides. An
// outbox row, a command's row and the client's own notice are none.
func (m *Shell) unknownRooms(at askedFrom, w int) []string {
	p, s := m.panes[m.cur], &m.servers[at.srv]
	items := m.items()
	if p == nil {
		return nil
	}
	m.askScans++
	var ids []string
	seen, last := map[string]bool{}, -1
	for _, row := range at.lay.rows[at.top:at.end] {
		k := row.item
		if k < 0 || k == last || k >= len(items) || items[k].block() || items[k].own {
			continue
		}
		last = k
		it := &items[k]
		b, ok := p.bodies[it.key]
		if !ok {
			m.body(p, it, w)
			b = p.bodies[it.key]
		}
		for _, id := range b.written {
			if !seen[id] && len(id) <= client.MaxAskID && s.rooms[id] == nil && s.learned.rooms[id] == nil {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}
