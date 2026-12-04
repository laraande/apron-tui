package ui

import "slices"

// The sidebar cursor (docs/DESIGN.md §8.2, §8.4; slice M2.2d4, the
// mockup's agreed options): from selection mode, Left or h pushes the
// ROOMS mode with a ▶ cursor on the current room. Up/Down and k/j move it,
// g/G go to the ends; moving switches nothing, so a room passed is neither
// opened nor marked read (D§4.5, N91). Enter (and 1–9) switch and leave you
// typing in the new room; Right or l go back to the messages without
// switching; Esc and i go to the input. The reverse-video bar stays on the
// current room. Under 60 columns there is no sidebar, and Left opens the
// switcher instead.

// cursorKey runs one of the cursor's actions.
func (m *Shell) cursorKey(a action) {
	if a == actRooms {
		switch {
		case sidebarWidth(m.width) == 0:
			m.openSwitcher()
			m.switchToInput = true // its Enter goes to the input, as the cursor's
		case m.index(m.cur) >= 0:
			m.cursor = m.cur
			m.push(modeRooms)
		}
		return
	}
	i := m.index(m.cursor)
	if i < 0 {
		return
	}
	switch a {
	case actCursorUp:
		i = max(i-1, 0) // the ends stop it (Ctrl+N/Ctrl+P wrap: they switch)
	case actCursorDown:
		i = min(i+1, len(m.order)-1)
	case actCursorFirst:
		i = 0
	case actCursorLast:
		i = len(m.order) - 1
	case actCursorGo:
		m.cursorGo(m.cursor)
		return
	case actCursorBack:
		m.pop() // back to selection mode, the selection where it was
		return
	}
	m.cursor = m.order[i].ref
}

// cursorGo switches to ref from the sidebar and goes to the input, as
// chat clients do (the mockup's decision 5).
func (m *Shell) cursorGo(ref roomRef) {
	m.goTo(ref)
	m.toInput()
}

// cursorFollows puts the cursor on the current room after Ctrl+N or
// Ctrl+P switched it from the sidebar.
func (m *Shell) cursorFollows() {
	if m.top() == modeRooms {
		m.cursor = m.cur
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
	if m.inRooms() && m.index(m.cursor) < 0 {
		m.cursor = m.cur
	}
	w := sidebarWidth(m.width)
	if w == 0 || m.height < minHeight || m.welcome {
		return
	}
	room, focus := m.sideShape(m.sideBuf)
	m.sideBuf = room
	m.sideTop, _, _ = sideWindow(room, m.height-3, focus, m.sideTop)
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
