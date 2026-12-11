package ui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// The sidebar cursor (docs/DESIGN.md §8.2, §8.4; slice M2.2d4, the
// mockup's agreed options): from selection mode, Left or h pushes the
// ROOMS mode with a ▶ cursor on the current room. Up/Down and k/j move it,
// g/G go to the ends; moving switches nothing, so a room passed is neither
// opened nor marked read (D§4.5, N91). Enter (and 1–9) switch and leave you
// in selection mode in the new room: a switch keeps the mode it came from,
// and the cursor sits over selection (slice M2.4h, B1; this replaced the
// mockup's decision 5); Right or l go back to the messages without
// switching; Esc and i go to the input. The reverse-video bar stays on the
// current room. Under 60 columns there is no sidebar, and Left opens the
// switcher instead.
//
// Each server's heading is a stop too (slice M2.2h5, the mockup's decision
// 2A): k from a server's first room goes onto it, and g goes to the first
// heading. s there chooses your status (yourstatus.go); Enter and the
// digits do nothing there, and say so.

// cursorStop is a stop of the sidebar cursor: a server's heading, or a
// room.
type cursorStop struct {
	ref  roomRef // a heading's has its server and id ""
	head bool
}

// stops are the cursor's stops in sidebar order: each server's heading,
// then its rooms.
func (m *Shell) stops() []cursorStop {
	out := make([]cursorStop, 0, len(m.order)+len(m.servers))
	k := 0
	for i := range m.servers {
		out = append(out, cursorStop{ref: roomRef{srv: i}, head: true})
		for ; k < len(m.order) && m.order[k].ref.srv == i; k++ {
			out = append(out, cursorStop{ref: m.order[k].ref})
		}
	}
	return out
}

// setCursor puts the cursor on room ref.
func (m *Shell) setCursor(ref roomRef) { m.cursor, m.cursorHead = ref, false }

// cursorKey runs one of the cursor's actions.
func (m *Shell) cursorKey(a action) tea.Cmd {
	if a == actRooms {
		switch {
		case sidebarWidth(m.width) == 0:
			// Its Enter keeps selection mode, as the cursor's (M2.4h B1).
			m.openSwitcher()
		case m.index(m.cur) >= 0:
			m.setCursor(m.cur)
			m.push(modeRooms)
		}
		return nil
	}
	st := m.stops()
	i := slices.Index(st, cursorStop{m.cursor, m.cursorHead})
	if i < 0 {
		return nil
	}
	switch a {
	case actCursorUp:
		i = max(i-1, 0) // the ends stop it (Ctrl+N/Ctrl+P wrap: they switch)
	case actCursorDown:
		i = min(i+1, len(st)-1)
	case actCursorFirst:
		i = 0
	case actCursorLast:
		i = len(st) - 1
	case actCursorGo:
		if m.cursorHead {
			if i := m.cursor.srv; i >= 0 && i < len(m.servers) && m.servers[i].signedOut {
				// Its row says Enter signs in (docs/DESIGN.md §7.1).
				return m.signIn(i, m.servers[i].addr)
			}
			// A heading is not a room (the M2.2h5 mockup).
			return m.say("s sets your status here", stFaint)
		}
		m.cursorGo(m.cursor)
		return nil
	case actCursorBack:
		m.pop() // back to selection mode, the selection where it was
		return nil
	}
	m.cursor, m.cursorHead = st[i].ref, st[i].head
	return nil
}

// cursorGo switches to ref from the sidebar and leaves the cursor for
// selection mode in the new room (M2.4h B1): the cursor sits over
// selection, and a switch keeps the mode. open places the selection
// (unread.go, B2).
func (m *Shell) cursorGo(ref roomRef) {
	m.goTo(ref)
	if m.top() == modeRooms {
		m.pop()
	}
}

// cursorFollows puts the cursor on the current room after Ctrl+N or
// Ctrl+P switched it from the sidebar.
func (m *Shell) cursorFollows() {
	if m.top() == modeRooms {
		m.setCursor(m.cur)
	}
}

// inRooms reports the sidebar cursor, also under an overlay opened from it.
func (m *Shell) inRooms() bool { return slices.Contains(m.stack, modeRooms) }

// settleRooms keeps the cursor and the sidebar's scroll valid after any
// message: without a sidebar (the terminal narrowed under 60 columns) or
// without rooms the cursor goes, back to selection mode; a cursor whose
// room went moves to the current room. Then the sidebar scrolls as far as
// its focus row needs.
func (m *Shell) settleRooms() {
	if m.inRooms() && (sidebarWidth(m.width) == 0 || len(m.order) == 0) {
		m.stack = slices.DeleteFunc(m.stack, func(md mode) bool { return md == modeRooms })
	}
	switch {
	case !m.inRooms():
	case m.cursorHead && m.cursor.srv >= 0 && m.cursor.srv < len(m.servers):
	case m.cursorHead || m.index(m.cursor) < 0:
		m.setCursor(m.cur)
	}
	w := sidebarWidth(m.width)
	if w == 0 || m.height < minHeight || m.welcome {
		return
	}
	room, focus := m.sideShape(m.sideBuf)
	m.sideBuf = room
	m.sideTop, _, _ = sideWindow(room, m.bodyHeight(), focus, m.sideTop)
}

// sideWindow picks the sidebar's visible rows: n rows from first, out of
// rows whose room rows room marks. The window moves from top only as far
// as the focus row needs (-1: none). up and down: the first or last
// visible row says how many rooms are cut off there, "↑ 3 more" (the
// mockup's decision 4); only where a room, not only a heading, is cut
// off, and only with three rows or more.
func sideWindow(room []bool, n, focus, top int) (first int, up, down bool) {
	total := len(room)
	if n <= 0 || total <= n {
		return 0, false, false
	}
	edges := func(f int) (u, d bool) {
		if n < 3 {
			return false, false
		}
		return f > 0 && countRooms(room, 0, f+1) > 0, f+n < total && countRooms(room, f+n-1, total) > 0
	}
	first = min(max(top, 0), total-n)
	if focus >= 0 && focus < total {
		for first > 0 {
			u, _ := edges(first)
			if lo := first + b2i(u); focus >= lo {
				break
			}
			first--
		}
		for first < total-n {
			_, d := edges(first)
			if hi := first + n - b2i(d); focus < hi {
				break
			}
			first++
		}
	}
	up, down = edges(first)
	return first, up, down
}

// countRooms counts the room rows among room[a:b].
func countRooms(room []bool, a, b int) int {
	n := 0
	for _, r := range room[a:b] {
		if r {
			n++
		}
	}
	return n
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
