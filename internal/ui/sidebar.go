package ui

import (
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// sidebarWidth is the sidebar's width at terminal width w; 0 for none.
func sidebarWidth(w int) int {
	switch {
	case w >= fullWidth:
		return sidebarFull
	case w >= narrowWidth:
		return sidebarSmall
	}
	return 0
}

// sidebar draws n rows of width w: each server's name, its host under a
// title (N78), "signed out" for a server without an account, and its
// rooms (slice M2.2c, docs/DESIGN.md §8.4). It keeps its focus row in view,
// the cursor's in ROOMS and the current room otherwise, moving from
// m.sideTop only as far as needed, with "↑ N more"/"↓ N more" rows where
// rooms are cut off (sideWindow). The last column is left blank, before
// the rule.
func (m *Shell) sidebar(w, n int) []line {
	g := m.glyphs()
	rows, room, focus := m.sideRows(w)
	// m.sideTop is where settleRooms left it; the window is worked out
	// again here, so drawing never moves it.
	first, up, down := sideWindow(room, n, focus, m.sideTop)
	more := func(arrow string, k int) line {
		return line{glyph(arrow+strconv.Itoa(k)+" more", stFaint)}
	}
	out := make([]line, n)
	for i := range out {
		var l line
		switch {
		case i == 0 && up:
			l = more(g.up, countRooms(room, 0, first+1))
		case i == n-1 && down:
			l = more(g.down, countRooms(room, first+n-1, len(room)))
		case first+i < len(rows):
			l = rows[first+i]
		}
		out[i] = l.fit(w - 1).append(glyph(" ", stPlain))
	}
	return out
}

// sideRows is the sidebar at width w before it is cut to the screen: its
// rows, which of them are rooms, and the focus row, the cursor's in ROOMS
// and else the current room's (-1: none).
func (m *Shell) sideRows(w int) (rows []line, room []bool, focus int) {
	rows, room, _, focus = m.sideLayout(w)
	return rows, room, focus
}

// sideAt is what a sidebar row belongs to, for a tap (mouse.go, slice
// M2.4g B6): server srv's heading (k = -1: its name, host and state rows)
// or row k of m.order; srv = -1 for a blank row.
type sideAt struct{ srv, k int }

// sideLayout is sideRows with what each row belongs to (sideAt): the taps
// read the rows the sidebar draws (docs/DESIGN.md §8.1: no second layout).
func (m *Shell) sideLayout(w int) (rows []line, room []bool, at []sideAt, focus int) {
	focus = -1
	want := m.cur
	if m.inRooms() {
		want = m.cursor
	}
	head := m.inRooms() && m.cursorHead // the focus is a heading (M2.2h5)
	cur := sideAt{-1, -1}               // what the next row added belongs to
	add := func(l line, isRoom bool) {
		rows = append(rows, l)
		room = append(room, isRoom)
		at = append(at, cur)
	}
	k := 0 // the next row of m.order
	for i, s := range m.servers {
		if i > 0 {
			cur = sideAt{-1, -1}
			add(line{}, false)
		}
		cur = sideAt{i, -1}
		if head && want.srv == i {
			focus = len(rows)
		}
		// Your status after the host, or after an untitled server's name
		// (slice M2.2h5, decision 3A).
		add(m.headRow(i, w-1), false)
		if s.titled() {
			// N78: always, as the web client does; cut from the left.
			add(m.hostRow(&m.servers[i], w-1), false)
		}
		switch {
		case s.problem != "":
			// The reason is in the status bar; a row for it in the pane
			// comes with the pane's state rows (M2.2e).
			add(line{glyph("not connected", stFaint)}, false)
		case s.askInsecure:
			// N79: the status bar asks.
			add(line{glyph("not connected", stFaint)}, false)
		case s.signedOut:
			// Enter on the heading signs in (docs/DESIGN.md §7.1): the
			// longest hint that fits whole, only where Enter does it (the
			// cursor on the heading, or the empty input with no room). In
			// the input, Enter sends the draft.
			t := "signed out"
			hints := []string{"Enter to sign in", "Enter"}
			if !(head && m.cursor.srv == i) && !m.enterSignsIn(i) {
				hints = nil
			}
			for _, h := range hints {
				if l := t + m.glyphs().sep + h; sanitize.Line(l).Width() <= w-1 {
					t = l
					break
				}
			}
			add(line{glyph(t, stFaint)}, false)
		case s.lastErr != "" && &m.servers[i] != m.barServer():
			// N93: the server's latest error, until its next connection
			// (slice M2.4e2, B5), after N79's problem and the signed-out
			// row. The sidebar has no row for a wait's or a close's reason,
			// so the error shows there though the status bar puts that
			// reason first (the user, 2026-12-13, on the re-check); the status bar's
			// server's (the current one, or the server panel's while it is
			// open) is in the status bar.
			add(line{sp(sanitize.Fit(sanitize.Line(s.lastErr), w-1), stFaint)}, false)
		}
		for ; k < len(m.order) && m.order[k].ref.srv == i; k++ {
			if !head && m.order[k].ref == want {
				focus = len(rows)
			}
			cur = sideAt{i, k}
			add(m.roomRow(k, w-1), true)
		}
	}
	return rows, room, at, focus
}

// sideShape is sideRows without drawing: which rows are rooms, and the
// focus row. settleRooms runs it after every message, so it draws nothing
// and reuses buf (found by the spec review: drawing every row there cost
// 1.5 ms an event with 500 rooms). TestSideShapeMatchesRows keeps the two
// in step.
func (m *Shell) sideShape(buf []bool) (room []bool, focus int) {
	room, focus = buf[:0], -1
	want := m.cur
	if m.inRooms() {
		want = m.cursor
	}
	head := m.inRooms() && m.cursorHead
	k := 0
	for i, s := range m.servers {
		if i > 0 {
			room = append(room, false)
		}
		if head && want.srv == i {
			focus = len(room)
		}
		room = append(room, false)
		if s.titled() {
			room = append(room, false)
		}
		if s.problem != "" || (s.lastErr != "" && &m.servers[i] != m.barServer()) || s.askInsecure || s.signedOut {
			room = append(room, false)
		}
		for ; k < len(m.order) && m.order[k].ref.srv == i; k++ {
			if !head && m.order[k].ref == want {
				focus = len(room)
			}
			room = append(room, true)
		}
	}
	return room, focus
}

// roomRow draws row k of the order in w cells: its number (the first nine
// rows), a thread's arrow, the room's label, and … at the end while it is
// tracked and not ready yet (room.ready). The current room is in reverse
// video. The sidebar cursor's row has ▶ (ASCII *) in place of its number
// and, with color, a tint (the M2.2d4 mockup's decision 1).
func (m *Shell) roomRow(k, w int) line {
	g := m.glyphs()
	row := m.order[k]
	r := m.viewRoom(row.ref)
	num := "  "
	if n := m.numberOf(k); n > 0 {
		num = string(rune('0'+n)) + " "
	}
	isCursor := m.cursorOn(row.ref)
	head := line{glyph(num, stFaint)}
	if isCursor {
		head = line{glyph(g.mark, stMark)}
	}
	if row.thread {
		head = append(head, glyph(g.thread, stFaint))
	}
	cur := row.ref == m.cur
	// The mark at the row's end, after a space, and the name bold while
	// the room has unread messages (the M2.2f mockup's decision 1A).
	var tail line
	if mk, ok := m.mark(r, cur); ok {
		tail = line{mk}
	}
	name := stPlain
	if r.unreadName() {
		name = stBold
	}
	// Muted (the M2.2h3 mockup's decision 4A): 🔕 before the name, after
	// a lock, as 🔒 (ASCII [m]), and the row dim; a thread muted with its
	// room is dim without a mark of its own (N104). Unread marks stay at
	// the end: mentions still ring there.
	label := r.label(g, row.thread)
	now := m.clock()
	sc := m.servers[row.ref.srv].scopes[row.ref.id]
	if sc.MutedAt(now) {
		name = stFaint
		if ownMute(r, sc, now) {
			label = sanitize.Ident(g.muted + label.String())
			if r.private {
				// After the lock; the name as label has it, its marks
				// stripped or its room_id (found by the code review).
				label = sanitize.Ident(g.lock + g.muted + strings.TrimPrefix(r.label(g, row.thread).String(), g.lock))
			}
		}
	}
	if row.open {
		// M3.10i B14: dim and italic.
		name = stOpen
	}
	room := max(w-head.width()-tail.width(), 0)
	l := head.cat(line{sp(label, name)}.fit(room)).cat(tail).fit(w)
	switch {
	case cur:
		// Reverse video; what is bold stays bold in it, so the mark does
		// not vanish into the bar.
		for i := range l {
			switch l[i].st {
			case stBold, stCurBold:
				l[i].st = stCurBold
			case stOpen:
				l[i].st = stOpenCur
			default:
				l[i].st = stCurrent
			}
		}
		if isCursor {
			l[0].st = stCursorCur
		}
	case isCursor:
		if tint := m.tint(); tint != nil {
			for i := range l {
				l[i].bg = tint
			}
		}
	}
	return l
}
