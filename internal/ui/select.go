package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// Selection mode in the pane (docs/DESIGN.md §8.6; slice M2.2d): entering
// it selects the newest message; j/k and the arrows move one message, g/G
// go to the ends, Space/b page (a page less two lines). Scrolled up, the
// pane stays where it is when messages arrive, and its last row counts
// those below that came since the newest was last in view. Leaving it
// goes back to the newest message. The actions on a message are M3.x.

// paneView is where the pane is scrolled, and what is selected.
type paneView struct {
	ref roomRef
	// The top row is delta rows from the first row of the item anchor;
	// without anchored the pane shows its newest rows.
	anchor   itemKey
	delta    int
	anchored bool
	sel      itemKey
	hasSel   bool
	seen     seenMark // what was in view, for the newer row
	// bottom: the newest rows are in view (atBottom), so arriving messages
	// come into view too; scrolled up, the pane stays (found by the hand
	// check).
	bottom bool
	// opened: the room was placed (unread.go, open); held: the input has
	// the keys, and the pane stays where open put it, the divider in its
	// upper third, until it reaches the bottom or selection mode starts.
	opened bool
	held   bool
	// replace: open placed the divider with the room's messages not all
	// held yet, and found none of yours; settle places it again when a
	// view brings one (N128).
	replace bool
	// up: the last move went up (k, Up, b, g): the load ahead looks above
	// the view (slice M2.4a3 B5).
	up bool
	// side: where a gap row the last move landed on loads from, and Enter
	// after it (M2.4a3 B13, V-UX-5): from above after j, Down and G, and
	// with no move yet; from below after k, Up, b, g, Space and PgDn.
	side client.Side
	// ahead: the load ahead (paging.go).
	ahead aheadState
	// moved: the user moved the selection in this room since it was made
	// current (or paged the view through it), or placed it on its newest
	// unsent post from the input, or sent a post from the input during
	// the late wait; open then leaves it where it is (slice M2.4h, B7,
	// B8; fix-ctrl-k-reads-at-once).
	moved bool
	// late: opened with unread messages its view does not hold yet (a
	// room left holds its last view); when a view brings the first unread
	// it is placed as open places it, the divider in view, and selected in
	// selection mode, unless the user moved (M2.4h B2; from the input, the
	// input keeps the keys: fix-ctrl-k-reads-at-once).
	// With exact counts it waits for that view (a recovery or fill may
	// still run); with a lower bound the messages may never come, and it
	// ends at the room's first view since it was made current.
	late bool
	// viewed: a view of the room came since it was made current.
	viewed bool
	// stay: rows of a preview changed in number while scrolled back, and
	// the selected message's header keeps its screen row until the view
	// moves (M3.12c2, B16).
	stay stayRow
	// lent is the selected message where a failed write's row gave it a
	// header: the header may stay out of view, also when it becomes the
	// message's own, until the selection or the view moves (M4.2a7, B7). Zero
	// for none.
	lent itemKey
	// paged: Space or b, off the bottom, left the view where the page put
	// it (DESIGN 8.6), where it stays also when the selected message does
	// not all show, until the selection or the view moves or the pane's
	// size changes; n is the height without the reaction picker. Also at the
	// bottom, short of the writes' rows after the newest row, until the next
	// key or message (page).
	paged stayRow
	// asked: the last p opened previews of the selected message, and
	// neither the selection nor the view moved since (M3.12c2, B16).
	asked stayRow
}

// seenMark is what was in view: the newest message_id, and the newest
// notice by arrival. Not one item key: a notice sits at the time it came
// by the client's clock (N17), so a message that comes after it may sort
// above it, and must still count as newer (found by the M2.2d3 work).
type seenMark struct {
	id store.LogID
	n  int
}

func (s *seenMark) add(k itemKey) {
	if k.n >= postBase {
		return // an unsent message's or a write's row, past every notice
	}
	if k.n > 0 {
		s.n = max(s.n, k.n)
	} else {
		s.id = max(s.id, k.id)
	}
}

func (s seenMark) has(k itemKey) bool {
	if k.n > 0 {
		return k.n <= s.n
	}
	return k.id <= s.id
}

// seenAll is the mark of all of items: the newest message, and every
// notice so far (m.seq counts them).
func (m *Shell) seenAll(items []item) seenMark {
	s := seenMark{n: m.seq}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].key.n == 0 {
			s.id = items[i].key.id
			break
		}
	}
	return s
}

// selecting reports selection mode, also under an overlay opened from it.
func (m *Shell) selecting() bool { return slices.Contains(m.stack, modeSelection) }

// paneSize is the pane's width and height at the current size, less the
// rows the reaction picker takes at its bottom (M3.6a2, C16): the pane is
// shorter, so it keeps the selected message in view above the box.
func (m *Shell) paneSize() (int, int) {
	w, n := m.paneRoom()
	return w, n - m.reactRows(n)
}

// paneRoom is the pane's width and height without the reaction picker:
// beside the sidebar after the rule and a space, or under the room header.
func (m *Shell) paneRoom() (int, int) {
	if m.width < minWidth || m.height < minHeight || m.welcome {
		return 0, 0
	}
	if side := sidebarWidth(m.width); side > 0 {
		return m.width - side - 2, m.bodyHeight()
	}
	return m.width, m.bodyHeight() - 1 + b2i(m.compact())
}

// viewLayout is the layout the pane's view needs (layout is bounded): its
// newest rows and a page above them; scrolled up, a window of items around
// the top row with a page above and below the view (layoutAround), so that
// every key renders about three pages however far back it goes. A
// selection outside the window, after g or G, moves the view to it.
func (m *Shell) viewLayout(w, n int) *paneLayout {
	c, items := m.viewWindow(w, n), m.items()
	if j := lastOwn(items); j >= 0 && c.end > j && c.end < len(items) {
		// M4.2a6, B12: a window that ends at the newest row leaves out the
		// writes' rows after it, and the pane would not be at its bottom
		// (found by the code review).
		c = m.layoutToEnd(w, c.start)
	}
	return c
}

// viewWindow is viewLayout's window, which may leave out the writes' rows
// after the newest row.
func (m *Shell) viewWindow(w, n int) *paneLayout {
	items := m.items()
	if (!m.selecting() && !m.pv.held) || len(items) == 0 {
		return m.layout(w, n)
	}
	if m.selecting() && (!m.pv.anchored || m.pv.bottom) {
		// At the newest rows: they and a page above, if that holds the
		// selected message; else the view stays on it (settle).
		// M4.2a6, B12: and the writes' rows, two rows each: in a short pane
		// they alone fill the page (found by the fixes' test).
		k := index(items, m.pv.sel)
		c := m.layout(w, 2*n+2*len(m.writeRows(m.cur)))
		if !m.pv.hasSel || c.first[k] >= 0 {
			return c
		}
		m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = items[k].key, 0, true, false
	}
	p := m.panes[m.cur]
	if c := m.lay; m.fresh(c, p, w) && m.covers(c, n) {
		return c
	}
	// The top row is delta rows from the anchor's first: the window counts
	// from there (found by the code review: a top deep in a tall message
	// left the view's bottom out).
	d := m.pv.delta
	c := m.layoutAround(w, index(items, m.pv.anchor), 2*n+max(-d, 0), 3*n+max(d, 0))
	if k := index(items, m.pv.sel); m.pv.hasSel && c.first[k] < 0 {
		// The view moves to the selection: an older one at the top, a
		// newer one at the bottom (its start, if it is taller than the
		// pane), as moving to it one step at a time would leave it.
		newer := m.pv.sel.cmp(m.pv.anchor) > 0
		m.pv.anchor, m.pv.delta = items[k].key, 0
		c = m.layoutAround(w, k, 3*n, 3*n)
		if newer {
			m.pv.delta = min(c.last[k]-c.first[k]+1-n, 0)
		}
	}
	return c
}

// covers reports whether c holds what viewLayout needs: the anchor and
// the selected message, and a page above and below the view, or the ends.
func (m *Shell) covers(c *paneLayout, n int) bool {
	items := m.items()
	if len(c.first) != len(items) || len(items) == 0 {
		return false
	}
	f := c.first[index(items, m.pv.anchor)]
	if f < 0 || m.pv.hasSel && c.first[index(items, m.pv.sel)] < 0 {
		return false
	}
	top := f + m.pv.delta
	return (top >= n || c.start == 0) && (len(c.rows)-top-n >= n || c.end == len(items))
}

// storeView is where the pane is scrolled, for the store's eviction
// (client.Session.Scrolled): at the bottom, or keep, the least message_id
// that the view and a page above it need, and hi, the message_id of the
// last message within two pane heights below the view (0 for none), so
// that a middle trim leaves its gap row past the load ahead's one pane
// height (N92, slice M2.4c B7).
func (m *Shell) storeView() (keep, hi store.LogID, atBottom bool) {
	w, n := m.paneSize()
	items := m.items()
	if (!m.selecting() && !m.pv.held) || m.pv.bottom || w <= 0 || n <= 0 || len(items) == 0 {
		return 0, 0, true
	}
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return 0, 0, true
	}
	top := m.paneTop(c, n)
	limit := top + 3*n - 1 // the view's last row, and two pane heights
	if c.end < len(items) && len(c.rows) <= limit && m.pv.anchored {
		// The cached window may hold one page below the view (covers): lay
		// out two, as viewLayout does from the anchor.
		d := m.pv.delta
		c = m.layoutAround(w, index(items, m.pv.anchor), 2*n+max(-d, 0), 3*n+max(d, 0))
		top = m.paneTop(c, n)
		limit = top + 3*n - 1
	}
	for k := min(c.end, len(items)) - 1; k >= 0; k-- {
		if f := c.first[k]; items[k].message() && f >= 0 && f <= limit {
			hi = items[k].key.id
			break
		}
	}
	from := max(top-n, 0)
	for k, f := range c.first {
		if items[k].block() {
			continue // a state row's key is the message before it, or 0; an outbox row's is past them
		}
		if f >= from || c.last[k] >= from {
			// A notice's key is the newest message_id when it came, or the
			// client's time when that is later: every item after it has a
			// message_id at least as large, so every log_id is too (§2.2).
			// A message that came after it with a smaller id sorts above
			// it, outside what is kept for the view.
			return items[k].key.id, hi, false
		}
	}
	return 0, 0, true
}

// items are the current room's items, built from its latest view.
func (m *Shell) items() []item {
	if m.panes[m.cur] == nil && len(m.postsAt(m.cur)) == 0 && len(m.writeRows(m.cur)) == 0 &&
		len(m.failsAt(m.cur)) == 0 {
		return nil // no pane yet, and none to make for posts
	}
	if p := m.layoutPane(); p != nil {
		return p.items
	}
	return nil
}

// index is the index of the first item at or after k, clamped to the
// items.
func index(items []item, k itemKey) int {
	i, _ := slices.BinarySearchFunc(items, k, func(it item, k itemKey) int { return it.key.cmp(k) })
	return min(i, len(items)-1)
}

// paneTop is the layout's first row in view.
func (m *Shell) paneTop(c *paneLayout, n int) int {
	maxTop := max(len(c.rows)-n, 0)
	items := m.items()
	if !m.pv.anchored || len(items) == 0 || len(c.first) != len(items) {
		return maxTop
	}
	return min(max(c.first[index(items, m.pv.anchor)]+m.pv.delta, 0), maxTop)
}

// setTop anchors the view at row top of c.
func (m *Shell) setTop(c *paneLayout, top int) {
	items := m.items()
	m.pv.anchored = false
	for r := top; r < len(c.rows); r++ {
		if k := c.rows[r].item; k >= 0 {
			m.pv.anchor, m.pv.delta, m.pv.anchored = items[k].key, top-c.first[k], true
			return
		}
	}
}

// settle keeps the pane consistent after any change: a new room starts at
// its newest rows; in selection mode a message is selected, and the view
// moves only as far as it must to show it, but stays where a page put it
// (paneView.paged), whatever that shows of the message; otherwise the pane
// follows the newest rows. It notes the newest item that is in view.
func (m *Shell) settle() {
	if m.pv.ref != m.cur {
		m.pv = paneView{ref: m.cur}
		m.foldBack = foldBack{} // B7: a room switch is a move
	}
	if m.react != nil && m.react.ref != m.cur {
		// Its room went (you were removed from it), and the view with it: a
		// digit must not react in a room you left (found by the code review).
		m.closeReact()
		m.closedAt = m.clock() // M4.1a1, B22
	}
	w, n := m.paneSize()
	// The height without the reaction picker: opening it is no resize.
	_, room := m.paneRoom()
	if m.foldBack.ok && (!m.selecting() || m.foldBack.w != w || m.foldBack.n != room) {
		m.foldBack = foldBack{} // B7: leaving selection mode and a resize are moves
	}
	if w <= 0 || n <= 0 {
		return
	}
	if a := m.pv.asked; a.ok && (a.sel != m.pv.sel || a.w != w || a.n != room) {
		m.pv.asked = stayRow{} // M3.12c2, B16: another selection or a resize
	}
	if a := m.pv.paged; a.ok && (a.sel != m.pv.sel || a.w != w || a.n != room) {
		m.pv.paged = stayRow{}
	}
	items := m.items()
	if len(items) == 0 {
		return
	}
	last := len(items) - 1
	if !m.pv.opened {
		m.open(w, n)
		items = m.items()
	}
	if m.pv.opened && m.pv.replace {
		m.replaceDiv()
		items = m.items()
	}
	if m.pv.late && !m.pv.moved {
		// The first unread message comes with a view: placed as open
		// places a room, selected in selection mode (M2.4h B2), and in
		// the input the divider in view with the input keeping the keys.
		if p, r := m.panes[m.cur], m.roomOf(m.cur); p != nil && r != nil {
			k := p.divK
			e := messageAt(items, r.read.edited)
			if e >= 0 {
				k = e // B3, N99: the mention first, as in open
			}
			m.pv.late = k < 0 && m.waitsLate(r)
			// B2: on the first unread, also with posts of yours unsent
			// (Up differs there, B8).
			if k >= 0 {
				if m.selecting() {
					m.pv.sel, m.pv.hasSel = items[k].key, true
					m.pv.seen = m.seenAll(items)
				}
				// The divider above it in view, as open places it (found
				// by the code and spec reviews: it was scrolled off).
				m.placeAt(w, n, k)
			}
		}
	}
	if !m.selecting() {
		if m.pv.held && m.hold(w, n) {
			m.pv.seen = m.seenAll(items)
			return
		}
		// The failed rows stay the pane's (M2.4a3 B7); keep-up ends.
		// A room opened from the input still waits for the view that
		// brings its unread messages (late, viewed); a pane the user moved
		// in selection mode does not, back in the input (found by the code
		// review: the wait outlived the move and placed it under typing).
		m.pv = paneView{ref: m.cur, seen: m.seenAll(items), bottom: true, opened: m.pv.opened, replace: m.pv.replace,
			late: m.pv.late && !m.pv.moved, viewed: m.pv.viewed,
			ahead: aheadState{failed: m.pv.ahead.failed, retried: m.pv.ahead.retried}}
		return
	}
	if !m.pv.hasSel {
		m.pv.sel, m.pv.hasSel = items[stopAt(items, last)].key, true
		m.pv.seen = m.seenAll(items)
	}
	at := index(items, m.pv.sel)
	gone := items[at].key != m.pv.sel
	k := stopAt(items, at)
	// A page's view stays for the row selected in place of one that went, a
	// gap row that its page filled (found by the code review: it scrolled at
	// the next update).
	carried := gone && m.pv.paged.ok && m.pv.paged.sel == m.pv.sel
	m.pv.sel = items[k].key
	if m.pv.lent != m.pv.sel {
		m.pv.lent = itemKey{}
	}
	if gone {
		m.cameSel, m.cameAt = m.pv.sel, m.clock() // M4.1a1, B20
	}
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return
	}
	maxTop := max(len(c.rows)-n, 0)
	top := m.paneTop(c, n)
	// The pane is at its bottom, or came to it (atBottom): it shows the
	// newest rows, the writes' too, as far as the selected message allows.
	follow := m.pv.bottom && c.end == len(items) || atBottom(c, items, top, n)
	if carried {
		// Where that row has no mark in the view, the one that a page to
		// it selects.
		if !follow && n == room && !m.marksIn(c, items, k, top, n) {
			if j := m.pageSel(c, items, top, n); j >= 0 {
				k = j
				m.pv.sel = items[k].key
				m.cameSel = m.pv.sel
			}
		}
		m.pv.paged.sel = m.pv.sel
	}
	if follow && m.pv.bottom && m.pv.paged.ok && m.pv.paged.sel == m.pv.sel && n == room && atBottom(c, items, top, n) {
		follow = false // a page stopped there, short of the writes' rows (page)
	}
	a, b := m.selRows(c, items, k, top, n, follow)
	if follow {
		top = maxTop
		if n == room { // the reaction picker gives the page's view back
			m.pv.paged = stayRow{}
		}
	}
	// M4.2a6, B12: the writes' rows after the newest row count as its last
	// ones when the view is at the bottom or scrolls to that row. The row's
	// own last one stays in view, however short the pane is (found by the
	// code review: the keys acted on a message out of view).
	own, toEnd := b-a+1, false
	if end := lastWriteRow(c, items, k); end > b && (follow || b >= top+n) {
		b, toEnd = min(end, b+n-1), true
	}
	f, st := m.foldBack, m.pv.stay
	held := f.ok && f.sel == m.pv.sel || st.ok && st.sel == m.pv.sel && st.w == w && st.n == n
	// The page's view holds while it shows a marked row of the selected
	// message, or no message has one there (page); under the reaction
	// picker the message is shown as ever.
	pg, marked := m.pv.paged, m.hasMark(c, k, top, n, false)
	if pg.ok && pg.sel == m.pv.sel && n == room && !follow && (marked || m.pageSel(c, items, top, n) < 0) {
		// The newer row that came would cover the only marked row: one
		// row down.
		if marked && top < maxTop && !m.marksIn(c, items, k, top, n) {
			top++
		}
	} else {
		if !held || a < top || a >= top+n {
			// B6: right after an unfold the header stays on its screen row,
			// and the rest runs down past the pane's bottom, until the view
			// moves (foldBack is cleared then).
			if toEnd && own <= n && b-a+1 > n {
				top = b - n + 1 // the rows show, the message's start gives way
			} else {
				top = showRows(top, a, b, n)
			}
		}
		// The newer row covers the last row: a selection there moves up
		// one (found by the code review: the row hid it).
		if top < maxTop && b == top+n-1 && b-a+1 < n && m.newerIn(c, top, n) > 0 {
			top++
		}
	}
	top = min(max(top, 0), maxTop)
	m.setTop(c, top)
	m.pv.bottom = atBottom(c, items, top, n)
	if m.pv.bottom {
		m.pv.seen = m.seenAll(items)
	}
	m.sawRows(c, items, top, n)
	m.pv.seen.add(m.pv.sel)
}

// sawRows notes as seen what is wholly in view in a pane of n rows from row
// top, above the newer row's place (found by the spec review: paging back
// counted it again).
func (m *Shell) sawRows(c *paneLayout, items []item, top, n int) {
	for r := top; r < min(top+n-1, len(c.rows)); r++ {
		if i := c.rows[r].item; i >= 0 && c.first[i] >= top && c.last[i] < top+n-1 {
			m.pv.seen.add(items[i].key)
		}
	}
}

// hasMark reports whether item k has a row with the selection's mark in a
// pane of n rows from row top of c; covered: the newer row takes the last
// one. A header row has none, nor has a quote's, which keeps its ↪ or ↗
// (selected); of a state row or a command's echo only the first has one
// (selectedLocal).
func (m *Shell) hasMark(c *paneLayout, k, top, n int, covered bool) bool {
	end := min(top+n-b2i(covered), len(c.rows))
	for r := max(c.first[k], top); r <= c.last[k] && r < end; r++ {
		switch rw := c.rows[r]; {
		case rw.item != k || rw.part == partHeader:
		case rw.part == partLocal:
			if r == c.first[k] {
				return true
			}
		case slices.ContainsFunc(rw.l, m.takesMark):
			return true
		}
	}
	return false
}

// coveredBy reports whether the newer row takes the last row of a pane of n
// rows from row top of c, once item k is selected and that view was seen.
func (m *Shell) coveredBy(c *paneLayout, items []item, k, top, n int) bool {
	seen := m.pv.seen
	defer func() { m.pv.seen = seen }()
	m.sawRows(c, items, top, n)
	m.pv.seen.add(items[k].key)
	return m.newerIn(c, top, n) > 0
}

// marksIn reports whether item k, once selected, has a marked row in a pane
// of n rows from row top of c, one that the newer row does not cover.
func (m *Shell) marksIn(c *paneLayout, items []item, k, top, n int) bool {
	// coveredBy goes through all of the room's items: only where it matters.
	return m.hasMark(c, k, top, n, false) &&
		(m.hasMark(c, k, top, n, true) || !m.coveredBy(c, items, k, top, n))
}

// pageSel is the message that a page to row top of c selects, in a pane of
// n rows: the first that starts in that view and has a marked row there,
// else the one above whose rows are in it; -1 for none.
func (m *Shell) pageSel(c *paneLayout, items []item, top, n int) int {
	above := -1
	for i := c.start; i < min(c.end, len(items)); i++ {
		if !items[i].selectable() || c.first[i] >= top+n || c.last[i] < top {
			continue
		}
		if !m.marksIn(c, items, i, top, n) {
			continue
		}
		if c.first[i] >= top {
			return i
		}
		above = i
	}
	return above
}

// lastOwn is the newest item that is no write's row; -1 for none.
func lastOwn(items []item) int {
	j := len(items) - 1
	for j >= 0 && items[j].write != nil {
		j--
	}
	return j
}

// ownRowsEnd is the last row of c but for the writes' rows after the newest
// other row.
func ownRowsEnd(c *paneLayout, items []item) int {
	if j := lastOwn(items); j >= 0 && c.last[j] >= 0 {
		return c.last[j]
	}
	return len(c.rows) - 1
}

// atBottom reports whether a pane of n rows from row top of c is at its
// bottom: the newest rows are in view, but for writes' rows after them. So
// it is at its bottom, and follows, where it would be without the writes
// (M4.2a6, B12); settle brings their rows into view as far as they fit.
func atBottom(c *paneLayout, items []item, top, n int) bool {
	return c.end == len(items) && top+n > ownRowsEnd(c, items)
}

// selRows are the first and last row to show of the selected item k, with
// the pane of n rows at row top; follow: it is at its bottom.
func (m *Shell) selRows(c *paneLayout, items []item, k, top, n int, follow bool) (a, b int) {
	a, b = c.first[k], c.last[k]
	p := m.panes[m.cur]
	switch {
	case k == 0:
		a = 0 // the day separator above the first message
	case p == nil:
	case (p.grouped.given[k] || p.grouped.head[k] && m.pv.lent == items[k].key) && (follow || a == top-1):
		// M4.2a6, B9: a header that only a write's row above gives it does
		// not move the view, nor end the following (found by the code
		// review). A failed write's row stays, so the header it gave counts
		// as any other once the selection or the view moved (M4.2a7).
		a++
	case follow && k == p.divK && ownRowsEnd(c, items) < len(c.rows)-1 && a+n-1 > ownRowsEnd(c, items):
		a-- // the divider stays in view where it does without the writes' rows
	}
	// B12: rows that writes add between it and the newest row don't end the
	// following either: its start gives way for them, never its last row.
	if low := ownRowsEnd(c, items) - n + 1; follow && p != nil && a < low && b >= low && a+writesAfter(p, items, k) >= low {
		a = low
	}
	return a, b
}

// writesAfter is how many rows the running writes add between item k and the
// newest other row: theirs, and the headers they give, with the blank rows above.
func writesAfter(p *paneData, items []item, k int) int {
	rows := 0
	for j := k + 1; j <= lastOwn(items); j++ {
		if items[j].write != nil {
			rows += 1 + b2i(!items[j].under())
		} else if p.grouped.given[j] {
			rows += 2
		}
	}
	return rows
}

// showRows is the top row that shows rows a to b of the selected message
// in n rows, moving as little as it can from top. A message taller than
// the pane keeps a top within it, so what was read through to stays in
// view (found by the code review: it could not be read past its first
// page).
func showRows(top, a, b, n int) int {
	if b-a+1 > n {
		return min(max(top, a), b-n+1)
	}
	if b >= top+n {
		top = b - n + 1
	}
	return min(top, a)
}

// onNewest reports the selection on the newest row it stops on, or a room
// with no row to select (M4.1a1, B9).
func (m *Shell) onNewest() bool {
	items := m.items()
	if len(items) == 0 {
		return true
	}
	it := &items[stopAt(items, len(items)-1)]
	return !it.selectable() || m.pv.hasSel && it.key == m.pv.sel
}

// enterSelect enters selection mode on the newest message.
func (m *Shell) enterSelect() {
	if !m.selecting() {
		// A late placement from the input carries into selection mode as
		// the late selection (M2.4h B2): entering it is not a move; a key
		// that then moves the selection or the view is (scroll, moveView).
		m.push(modeSelection)
	}
	// M2.4h B7, B8: on the newest unsent post the user places this
	// selection, so open leaves it when R becomes known (found by the code
	// and spec reviews). Without one, open still places it by B2 (found by
	// the re-check).
	// A save drawn under its message is no such post (M3.5a2).
	bottom := len(m.bottomPostsAt(m.cur)) > 0
	if bottom {
		m.pv.moved, m.pv.late = true, false
	}
	if p := m.panes[m.cur]; m.pv.held && p != nil && p.divK >= 0 && !bottom {
		// Opened at the divider: selection starts on the first unread
		// message, where the pane is (the M2.2f mockup). With posts
		// unsent, Up reaches the newest of them first (V-UX-14): the
		// bottom row, below.
		m.pv.held, m.pv.sel, m.pv.hasSel = false, p.items[p.divK].key, true
		m.pv.seen = m.seenAll(p.items)
		m.settle()
		return
	}
	m.pv.hasSel, m.pv.anchored, m.pv.held = false, false, false
	m.settle()
}

// moveSel selects the next item the selection stops on (item.selectable),
// d = 1 newer or -1 older; at the end it stays.
func (m *Shell) moveSel(d int) {
	items := m.items()
	if len(items) == 0 {
		return
	}
	for k := index(items, m.pv.sel) + d; k >= 0 && k < len(items); k += d {
		if items[k].selectable() {
			m.pv.sel, m.pv.hasSel = items[k].key, true
			return
		}
	}
}

// selectAt selects item k, within the ends, or the nearest the selection
// stops on.
func (m *Shell) selectAt(k int) {
	items := m.items()
	if len(items) == 0 {
		return
	}
	m.pv.sel, m.pv.hasSel = items[stopAt(items, min(max(k, 0), len(items)-1))].key, true
}

// stopAt is item k when the selection stops on it, else the nearest newer
// one, else the nearest older one; k itself when there is none.
func stopAt(items []item, k int) int {
	for j := k; j < len(items); j++ {
		if items[j].selectable() {
			return j
		}
	}
	for j := k - 1; j >= 0; j-- {
		if items[j].selectable() {
			return j
		}
	}
	return k
}

// page moves the view a page less two lines down (d = 1) or up (d = -1),
// and selects the first message that starts in it (pageSel); at the bottom,
// the newest (as the M2.2d mockup does). Where no message would have a
// marked row in that view, it moves less or, where that leaves it in
// place, more (pageTop). It reports whether settle is to leave the view
// there (paneView.paged): off the bottom, and where following would skip
// the row under the newer row, it never scrolls on to show the
// whole selected message, past rows not on the screen yet (DESIGN 8.6).
func (m *Shell) page(d int) bool {
	w, n := m.paneSize()
	items := m.items()
	if w <= 0 || n <= 0 || len(items) == 0 {
		return false
	}
	c := m.viewLayout(w, n)
	maxTop := max(len(c.rows)-n, 0)
	was, end := m.paneTop(c, n), ownRowsEnd(c, items)
	top := min(max(was+d*max(n-2, 1), 0), maxTop)
	// The last row in view, where the newer row covers it and it isn't blank.
	covered := d > 0 && was+n <= len(c.rows) && c.rows[was+n-1].part != partNone && m.newerIn(c, was, n) > 0
	short := false // at the bottom, but not followed yet
	// M4.2a6, B12: the writes' rows after the newest row don't count.
	switch {
	case d < 0:
		top = min(top, max(end-n, 0)) // off the bottom
	case !atBottom(c, items, top, n):
	case min(maxTop+b2i(covered), end) > was+n:
		// Settle would show them all, past rows not read yet, the one under
		// the newer row among them.
		top = end - n
	case covered && maxTop >= was+n:
		// The newest row is the one after it, so every view further down is
		// at the bottom, where settle would show the writes' rows and go
		// past the covered one: this view first, and the next key goes on.
		short = true
	}
	top = m.pageTop(c, items, was, top, d, n)
	k, bottom := m.pageSel(c, items, top, n), atBottom(c, items, top, n)
	switch {
	case d > 0 && bottom:
		k = len(items) - 1
	case k < 0:
		// No row near has a mark: more writes' rows than the pane has, the
		// middle of a tall echo or of a failed upload's row (its first
		// line only has one), or a pane of a few rows. The view moves the
		// page all the same, with the item at its top selected.
		k = coverOf(c, top)
		for i := top; k < 0 && i < len(c.rows); i++ {
			k = c.rows[i].item
		}
	}
	if top != was {
		// M2.4h B7: Space and b inside a message taller than the pane
		// move the view, not the selection; the user moved it all the
		// same, so open leaves both (found by the re-check).
		m.pv.moved = true
	}
	m.setTop(c, top)
	m.pv.bottom = bottom
	m.selectAt(k)
	return !bottom || short
}

// pageTop is the top row for a page from row was to row top of c, down
// (d = 1) or up (d = -1): top itself where a message has a marked row in
// that view (pageSel), else the nearest before it, else the nearest past it
// that skips no row but a blank one; top again where there is none. was is
// no answer: b stayed in place under a message's upload rows (found by the
// checklist pass).
func (m *Shell) pageTop(c *paneLayout, items []item, was, top, d, n int) int {
	if d > 0 && atBottom(c, items, top, n) {
		return top
	}
	for t := top; (t-was)*d > 0; t -= d {
		if atBottom(c, items, t, n) {
			break // up from the bottom: settle would go back to it
		}
		if m.pageSel(c, items, t, n) >= 0 {
			return t
		}
	}
	for t := top + d; t >= 0 && (t-was)*d <= n; t += d {
		bottom := d > 0 && atBottom(c, items, t, n)
		if bottom {
			t = max(len(c.rows)-n, 0) // where settle follows to
		}
		// A whole pane on, the last row of the upper view must not be one
		// under the newer row, unless it is blank.
		up := min(t, was)
		if gap := (t - was) * d; gap > n || gap == n && c.rows[up+n-1].part != partNone && m.newerIn(c, up, n) > 0 {
			break
		}
		if bottom || m.pageSel(c, items, t, n) >= 0 {
			return t
		}
	}
	return top
}

// coverOf is the item that row r of c belongs to, or -1 for none.
func coverOf(c *paneLayout, r int) int {
	if r < 0 || r >= len(c.rows) {
		return -1
	}
	return c.rows[r].item
}

// paneLines draws the pane in w×n cells: its rows bottom-aligned, the
// selected message marked, and the newer-messages row on the last row.
func (m *Shell) paneLines(w, n int) []line {
	out := make([]line, n)
	for i := range out {
		out[i] = line{}.fit(w)
	}
	if w <= 0 || n <= 0 {
		return out
	}
	if !m.hasPane() {
		return m.noRoomLines(w, n)
	}
	if m.loadingPane() {
		return m.loadingLines(w, n)
	}
	c, top, pad, newer := m.paneWindow(w, n)
	if pad > 0 && m.openEmpty() {
		copy(out, m.loadingLines(w, pad)) // M3.10i B11: above the notices there
	}
	vis := c.rows[top:min(top+n, len(c.rows))]
	selIdx := -1
	if items := m.items(); m.selecting() && m.pv.hasSel && len(items) > 0 {
		selIdx = index(items, m.pv.sel)
	}
	for i, r := range vis {
		l := m.drawRow(r)
		// M4.2a6, B8: a write's row is never marked.
		if r.item >= 0 && r.item == selIdx && r.part != partUpload {
			if r.part == partLocal {
				l = m.selectedLocal(l, top+i == c.first[r.item])
			} else {
				l = m.selected(l, m.inRooms())
			}
		}
		out[pad+i] = l
	}
	if newer > 0 {
		out[n-1] = m.newerRow(newer, w)
	}
	return out
}

// paneWindow is where paneLines draws the pane's rows in w×n cells: the
// layout c, its first row in view (top), the blank rows above them (pad:
// the rows are bottom-aligned), and how many messages the newer row on
// the last row counts (0: no newer row). A tap reads the same (mouse.go,
// slice M2.4g; docs/DESIGN.md §8.1: no second layout).
func (m *Shell) paneWindow(w, n int) (c *paneLayout, top, pad, newer int) {
	c = m.viewLayout(w, n)
	top = m.paneTop(c, n)
	pad = n - (min(top+n, len(c.rows)) - top)
	// The row covers the pane's last row: a message there counts as
	// below (found by the hand check).
	return c, top, pad, m.newerIn(c, top, n)
}

// newerIn is what the newer row counts in a pane of n rows from row top:
// none in a pane of one row, which the selection keeps (found by the
// second code review: at 4 rows with the reply bar up, the row hid it).
func (m *Shell) newerIn(c *paneLayout, top, n int) int {
	if n < 2 {
		return 0
	}
	return m.newer(c, top+n-1)
}

// newer counts the items below row end that came since the newest was last
// in view (docs/DESIGN.md §8.5): only while scrolled up in selection mode.
func (m *Shell) newer(c *paneLayout, end int) int {
	items := m.items()
	if !m.selecting() || len(c.first) != len(items) {
		return 0
	}
	k := 0
	for i, f := range c.first {
		// Past the window's end is below the view too. An outbox row, a
		// write's row, running or failed, or an echo is yours, not news.
		if (f >= end || i >= c.end) && items[i].out == nil && items[i].echo == nil && !items[i].uploadGoes() && !m.pv.seen.has(items[i].key) {
			k++
		}
	}
	return k
}

// newerRow is `↓ 2 newer messages · G`, right-aligned with a space after
// it, in reverse video (agreed on the M2.2d mockup).
func (m *Shell) newerRow(k, w int) line {
	g := m.glyphs()
	t := g.down + strconv.Itoa(k) + " newer message"
	if k > 1 {
		t += "s"
	}
	t += g.sep + "G"
	l := line{glyph(t, stNewer), glyph(" ", stPlain)}
	return append(line{glyph(strings.Repeat(" ", max(w-l.width(), 0)), stPlain)}, l...).fit(w)
}

// scroll runs a key of selection mode that moves (docs/DESIGN.md §8.3).
// Entered while the pane had no size, nothing is selected yet: the keys
// start from the newest message (found by the code review: they started
// from the oldest).
func (m *Shell) scroll(a action) {
	// was is read before a missing selection is placed: placed on a
	// loadable row, it has moved onto it (B4).
	was, had := m.pv.sel, m.pv.hasSel
	// B7: the view before the key, to tell a move from a key that changed
	// nothing.
	anchor, delta, anchored, bottom := m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom
	if items := m.items(); !m.pv.hasSel && len(items) > 0 {
		m.pv.sel, m.pv.hasSel = items[stopAt(items, len(items)-1)].key, true
		m.pv.seen = m.seenAll(items)
	}
	placed := m.pv.sel
	paged := false
	defer func() {
		// B13: the selection placed when selection mode starts loads from
		// above, also on a key (Space) that cannot move past it.
		if !had && m.pv.sel == placed {
			m.pv.side = client.FromAbove
		}
		// B4: moving onto a loadable gap or older row asks for a page,
		// also after a failure (M2.4a3 B7); so does a move up that stays
		// on an idle one, at the top: the older row says `scroll up to
		// load` (B2; found by the code review). One loading or failed
		// waits for Enter (B12). Otherwise the load ahead checks once the
		// pane has settled (B5): one ask per move.
		it := m.selItem()
		moved := m.pv.sel != was || !had
		// B7: only a key that changed the selection or the top row moved
		// the view; one that changed neither (j on the newest message)
		// leaves the unfolded message where B6 put it, still held (found
		// by the code review: the view jumped to the header).
		if moved || m.pv.anchor != anchor || m.pv.delta != delta || m.pv.anchored != anchored {
			m.letGo()
		} else if m.foldBack.ok {
			m.pv.bottom = bottom
		}
		// After letGo. A key that is no page ends the hold also where it
		// moves nothing: G on the newest message shows all of it (found by
		// the code review).
		w, n := m.paneSize()
		m.pv.paged = stayRow{ok: paged, sel: m.pv.sel, w: w, n: n}
		if m.pv.sel != placed {
			// M2.4h B7: open leaves it where the user put it; a key that
			// leaves it where it was (j on the bottom row) did not move
			// it (found by the code review).
			m.pv.moved = true
		}
		// N65: a failed row is not asked again by a move that stays on it.
		stay := !moved && m.pv.up && it != nil && it.local != nil && it.local.page == nil && !m.failedRow(it.local)
		m.pv.ahead.pend = aheadMove
		if it != nil && (moved || stay) && it.loadable() {
			m.forget(it.local)
			m.askPage(it.local, m.pv.side)
			m.keepUp(it.local)
		}
	}()
	m.pv.up = a == actScrollUp || a == actPageUp || a == actTop
	// B13: the key sets the side; Space and PgDn leave a gap row they land
	// on at the top, read from below (but the placed selection: above).
	m.pv.side = client.FromBelow
	if a == actScrollDown || a == actBottom {
		m.pv.side = client.FromAbove
	}
	switch a {
	case actScrollUp:
		m.moveSel(-1)
	case actScrollDown:
		m.moveSel(1)
	case actTop:
		m.selectAt(0)
	case actBottom:
		m.selectAt(len(m.items()) - 1)
	case actPageUp:
		paged = m.page(-1)
	case actPageDown:
		paged = m.page(1)
	}
}
