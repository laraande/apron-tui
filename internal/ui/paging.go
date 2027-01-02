package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The paging rows (docs/DESIGN.md §4.4, §6.4; slice M2.4a2): the gap and
// older rows say what is loading, what failed and why, and how long the
// server asked to wait (B1–B3, B8, B9); the selection stops on them, and
// moving onto a loadable one, or Enter on it, asks its session for a page
// (B4): a gap from the side the selection came from (V-UX-5).

// loadAsk is a page the pane asks of its session.
type loadAsk struct {
	room  string
	older bool        // the older row: LoadOlder of the oldest segment
	from  store.LogID // a gap row's From
	side  client.Side
}

// loadTickMsg: a second of a server's wait passed (B3).
type loadTickMsg struct{}

// pageOf is the view's page load of local row r, or nil: the load's Row
// is a gap row's From, or 0 for the older row (client.PageLoad).
func pageOf(v *client.RoomView, r store.Row) *client.PageLoad {
	if v == nil || v.Load == nil {
		return nil
	}
	ld := v.Load
	if ld.Row == 0 && r.Kind == store.RowOlder || ld.Row != 0 && r.Kind == store.RowGap && r.From == ld.Row {
		return ld
	}
	return nil
}

// loadText is the words of a loadable gap or older row (B1–B3, B8, B9),
// what is the range of a gap row, or "" for the older row. A load held
// while the room is not live reads as loading (B9).
func (m *Shell) loadText(l *localRow, span string) string {
	g := m.glyphs()
	what := "earlier messages"
	if span != "" {
		what = span
	}
	ld, now := l.page, m.clock()
	switch {
	case ld == nil:
		if span != "" {
			return "not loaded: " + span + g.sep + "messages above may be out of date" + g.sep + "Enter to load"
		}
		return what + g.sep + "scroll up to load"
	case !ld.Failed && ld.RetryAt.After(now):
		// B8: an ask held until the server's wait ends.
		return "loading " + what + " " + m.untilWords(ld.RetryAt, now) + " (the server asked to wait)"
	case !ld.Failed:
		if span != "" {
			return "loading " + span + g.ell + g.sep + "messages above may be out of date"
		}
		return "loading " + what + g.ell
	}
	// B3: the reason, and the server's message, are server text
	// (serverText): a page's validation error may quote a hostile page at
	// any length.
	why := m.serverText(ld.Reason)
	if msg := m.serverText(ld.Message); msg != "" {
		why += ": " + msg
	}
	end := "Enter to retry"
	if ld.RetryAt.After(now) {
		end = "try again " + m.untilWords(ld.RetryAt, now)
	}
	return "could not load " + what + ": " + why + g.sep + end
}

// loadStamp is what the current countdown shows, so that the pane is laid
// out again when it changes (syncLoad).
func (m *Shell) loadStamp(p *paneData) string {
	if p.view == nil || p.view.Load == nil || !p.view.Load.RetryAt.After(m.clock()) {
		return ""
	}
	return m.waitWords(p.view.Load.RetryAt, m.clock())
}

// syncLoad marks p to be built again when its countdown changed (B3).
func (m *Shell) syncLoad(p *paneData) {
	if s := m.loadStamp(p); s != p.loadStamp {
		p.loadStamp, p.dirty = s, true
	}
}

// loadTick asks for the next second of a countdown, while a row that
// shows one is in view (B3): never for a row out of view.
func (m *Shell) loadTick() tea.Cmd {
	if m.loadTicking || !m.ticking || !m.waitInView() {
		return nil
	}
	m.loadTicking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return loadTickMsg{} })
}

// waitInView reports a gap or older row in view whose load waits for the
// server.
func (m *Shell) waitInView() bool {
	p := m.panes[m.cur]
	if p == nil || p.view == nil || p.view.Load == nil || !p.view.Load.RetryAt.After(m.clock()) {
		return false
	}
	w, n := m.paneSize()
	items := m.items()
	if w <= 0 || n <= 0 || len(items) == 0 {
		return false
	}
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return false
	}
	top := m.paneTop(c, n)
	for k := range items {
		if l := items[k].local; l != nil && l.page != nil && c.first[k] >= 0 && c.last[k] >= top && c.first[k] < top+n {
			return true
		}
	}
	return false
}

// loadable reports a selected gap or older row that loads: not an older
// row at the memory limit (slice M2.4c B5), whose ask would be dropped.
func (it *item) loadable() bool {
	return it.local != nil && it.local.load && !it.local.limit && (it.local.kind == store.RowGap || it.local.kind == store.RowOlder)
}

// selItem is the selected item, or nil.
func (m *Shell) selItem() *item {
	items := m.items()
	if !m.selecting() || !m.pv.hasSel || len(items) == 0 {
		return nil
	}
	it := &items[index(items, m.pv.sel)]
	if it.key != m.pv.sel {
		return nil
	}
	return it
}

// loadRow asks for the page of gap or older row l and keeps asking while
// the user stays at it (B4), after a failure too (M2.4a3 B7). A gap row
// loads from the side the last move set, from above with no move yet
// (B13).
func (m *Shell) loadRow(l *localRow) {
	m.forget(l)
	m.askPage(l, m.pv.side)
	m.keepUp(l)
}

// keepUp makes l, just asked for by Enter or a move onto it, the load
// ahead's target, so that the pane keeps asking while the user stays at
// it (B6; found by the code and spec reviews: Enter loaded one page). The
// ask is made: nothing more is pending for this key.
func (m *Shell) keepUp(l *localRow) {
	a := &m.pv.ahead
	a.pend, a.target, a.has, a.side = aheadNone, refOf(l), true, m.pv.side
}

// askPage asks the current room's session for a page of row l. The
// session holds the ask, or drops it while a load of the room runs.
func (m *Shell) askPage(l *localRow, side client.Side) {
	a := loadAsk{room: m.cur.id, older: l.kind == store.RowOlder, from: l.from, side: side}
	if m.loadPage != nil {
		m.loadPage(m.cur.srv, a)
		return
	}
	if m.cur.srv < 0 || m.cur.srv >= len(m.servers) {
		return
	}
	s := m.servers[m.cur.srv].session
	switch {
	case s == nil:
	case a.older:
		s.LoadOlder(a.room, 0)
	default:
		s.LoadGap(a.room, a.from, side)
	}
}

// keepSel applies view v to the current room's pane p in selection mode,
// keeping the selected item where it is on screen (C9, V-UX-5): rows a
// page brings above it push those above up, and a gap row loaded from
// above stays selected though its key moves with the page. At the newest
// rows the pane follows them as before, unless a gap or older row is
// selected: its page's rows come in where the user reads. A page's view
// (paneView.paged) keeps its top row where the page fills the gap row: a day
// separator that the next message gets does not scroll it. With a row below
// every message selected, it keeps its top row too where messages come
// (keepBottomRow), but not under that row's menu, which would close.
func (m *Shell) keepSel(p *paneData, v *client.RoomView) {
	apply := func() { p.view, p.dirty = v, true }
	w, n := m.paneSize()
	it := m.selItem()
	if it == nil || w <= 0 || n <= 0 {
		apply()
		return
	}
	row := it.local != nil && (it.local.kind == store.RowGap || it.local.kind == store.RowOlder)
	items := m.items()
	c := m.viewLayout(w, n)
	k := index(items, m.pv.sel)
	keep := (!m.pv.bottom || row) && len(c.first) == len(items) && c.first[k] >= 0
	off := 0
	hadHead, wasByRow := m.selHeader()
	if keep {
		off = c.first[k] - m.paneTop(c, n)
	}
	if pg := m.pv.paged; keep && pg.ok && pg.sel == m.pv.sel && pg.sel.n >= postBase && m.msgMenu == nil {
		m.keepBottomRow(apply)
		return
	}
	var gapTo store.LogID
	if row && it.local.kind == store.RowGap {
		gapTo = it.local.to
	}
	apply()
	if gapTo != 0 {
		was := m.pv.sel
		for _, it := range m.items() {
			if it.local != nil && it.local.kind == store.RowGap && it.local.to == gapTo {
				m.pv.sel = it.key
			}
		}
		// M4.1e4, B12: the gap's menu stays with it.
		if mn := m.msgMenu; mn != nil && mn.key == was {
			mn.key = m.pv.sel
		}
	}
	if !keep {
		return
	}
	at := off
	// M4.2a7, B7: a header that an upload's row, moving with its message,
	// gives the selected one or takes from it moves no text. One that stays,
	// for another reason, is no such header.
	head, byRow := m.selHeader()
	switch {
	case byRow && !hadHead:
		off--
		m.pv.lent = m.pv.sel
	case wasByRow && !head:
		off++
	}
	m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = m.pv.sel, -off, true, false
	if gapTo != 0 && m.pv.paged.ok && k > 0 && c.first[k-1] >= 0 {
		if now := m.items(); len(now) > 0 && now[index(now, m.pv.sel)].key != m.pv.sel {
			m.pv.anchor, m.pv.delta = items[k-1].key, c.first[k]-at-c.first[k-1]
		}
	}
}

// keepBottomRow applies apply to a page's view whose selected row stands below
// every message, and keeps the pane's top row (docs/DESIGN.md §8.6), a sent
// post's with its message: what comes pushes the selected row down. Where the
// top item goes, as a message that left the room, the selected row keeps its
// place instead. Where that row, or the one that took its place, has no mark in
// view, the selection goes where a page to this view would put it, by itself.
// The view still moves where, for example, the top message grows or shrinks (a
// reaction, an edit), and later for a link quote (holdQuotes) or a picture that
// opens or closes (holdRows).
func (m *Shell) keepBottomRow(apply func()) {
	// As settle places the view, also where the help hides a refusal's box.
	w, n := m.paneSettled()
	items, was := m.items(), m.pv.sel
	c := m.viewLayout(w, n)
	top := m.paneTop(c, n)
	off := c.first[index(items, was)] - top
	kept := m.holdUploadRows(apply)
	if items = m.items(); len(items) == 0 {
		return
	}
	if !kept && items[index(items, was)].key == was {
		m.pv.anchor, m.pv.delta = was, -off
	}
	// Not viewLayout, which moves the view to a selected row outside it.
	c = m.layoutAtAnchor(w, n, items)
	if len(c.first) != len(items) {
		return
	}
	top = m.paneTop(c, n)
	k := index(items, was)
	var marked bool
	if items[k].key == was {
		// A mark that the newer row covers counts: settle moves a row down.
		marked = m.hasMark(c, k, top, n, false)
	} else {
		k = stopAt(items, k)
		marked = m.marksIn(c, items, k, top, n)
	}
	if !marked {
		if j := m.pageSel(c, items, top, n); j >= 0 {
			k = j
		} else if j := itemFrom(c, top); j >= 0 {
			k = stopAt(items, j)
		}
	}
	m.pv.sel = items[k].key
	m.pv.paged.sel = m.pv.sel
	if m.pv.sel != was {
		m.cameSel, m.cameAt = m.pv.sel, m.clock() // M4.1a1, B20
	}
}

// The load ahead (docs/DESIGN.md §6.4; slice M2.4a3): a move in selection
// mode asks for the page of the nearest gap or older row in its direction
// once that row is within one pane height of the view (B5), and the pane
// keeps asking after each view change while it stays that close (B6).
// After a row's page fails, only Enter or a move onto it asks again (B7).

// The load ahead's pending check, run once the pane has settled (ahead).
const (
	aheadNone = iota
	aheadMove // a move: pick the target, then check it
	aheadView // the room's view changed: check the target (keep-up)
)

// aheadState is the pane's load ahead: the row the last move headed
// toward, and the rows whose page failed (B7). It goes with a room switch,
// as the rest of paneView does.
type aheadState struct {
	pend   int
	target rowRef
	has    bool
	side   client.Side // the target's: the side of the ask that set it (B6)
	// once: the one page asked of an unselected gap row from below at the
	// memory limit (N152, F6), as the row showed then; a view that shows
	// the load or a changed row ends the load ahead, one that shows
	// neither means the session dropped the ask: it is asked again.
	once     bool
	onceMark rowMark
	onceHas  bool
	failed   []rowRef
	// retried: failed rows asked again by Enter or a move onto them,
	// while the view still shows their old failure: a view the session
	// sent before it took the ask does not make them failed again (found
	// by the code review).
	retried []retry
}

// retry is a failed row asked again (retried), with how the view showed
// it and the row below it: once its failure leaves the view while neither
// its page lands nor its load runs, the ask failed or was dropped, also
// when the session's coalescing hid its load from the pane (found by the
// re-check review).
type retry struct {
	ref  rowRef
	mark rowMark
	has  bool // mark is set
}

// rowMark is a gap or older row's range and the row under it in a view: a
// page that lands changes one of them (a gap's range shrinks, or the new
// messages come in under the row).
type rowMark struct {
	from, to store.LogID
	next     store.RowKind
	nextID   store.LogID // a message's id, a local row's From
	last     bool        // no row under it
}

// markOf is the mark of the row r names in view v, false when v lacks it.
func markOf(v *client.RoomView, r rowRef) (rowMark, bool) {
	if v == nil {
		return rowMark{}, false
	}
	for i, row := range v.Rows {
		if !r.is(row.Kind, row.From, row.To) {
			continue
		}
		mk := rowMark{from: row.From, to: row.To, last: i+1 == len(v.Rows)}
		if !mk.last {
			n := v.Rows[i+1]
			mk.next, mk.nextID = n.Kind, n.From
			if n.Kind == store.RowMessage {
				mk.nextID = n.Msg.ID
			}
		}
		return mk, true
	}
	return rowMark{}, false
}

// rowRef names a gap or older row across views: a gap row by its range,
// which a page from either side shrinks but keeps overlapping, until the
// segments merge and the row goes.
type rowRef struct {
	older    bool
	from, to store.LogID
}

func refOf(l *localRow) rowRef {
	return rowRef{older: l.kind == store.RowOlder, from: l.from, to: l.to}
}

// is reports whether a row of kind k and range from–to is the row r names.
func (r rowRef) is(k store.RowKind, from, to store.LogID) bool {
	if r.older {
		return k == store.RowOlder
	}
	return k == store.RowGap && from <= r.to && to >= r.from
}

func kindOf(r rowRef) store.RowKind {
	if r.older {
		return store.RowOlder
	}
	return store.RowGap
}

func (r rowRef) isLocal(l *localRow) bool { return l != nil && r.is(l.kind, l.from, l.to) }

// failedRow reports a row the pane remembers failing (B7; N65: only
// Enter or a move onto it asks again, never the load ahead).
func (m *Shell) failedRow(l *localRow) bool {
	return slices.ContainsFunc(m.pv.ahead.failed, func(r rowRef) bool { return r.isLocal(l) })
}

// forget drops l from the failed rows: Enter or a move onto it asks again
// (B7).
func (m *Shell) forget(l *localRow) {
	a := &m.pv.ahead
	if m.failedRow(l) {
		r := retry{ref: refOf(l)}
		if p := m.panes[m.cur]; p != nil {
			r.mark, r.has = markOf(p.view, r.ref)
		}
		a.retried = append(a.retried, r)
	}
	a.failed = slices.DeleteFunc(a.failed, func(r rowRef) bool { return r.isLocal(l) })
}

// noteLoad keeps the failed rows up to date with v, the current room's new
// view (B7, N65: the load ahead never retries a failed page): a row whose
// page failed is remembered, also once another load replaces the failure
// in the view, until it goes. A row asked again keeps its old failure in
// the view until the session takes the ask: that is not a new failure.
func (m *Shell) noteLoad(v *client.RoomView) {
	a := &m.pv.ahead
	var shown []rowRef // the row whose failure v shows
	if ld := v.Load; ld != nil && ld.Failed {
		for _, r := range v.Rows {
			if ld.Row == 0 && r.Kind == store.RowOlder || ld.Row != 0 && r.Kind == store.RowGap && r.From == ld.Row {
				ref := rowRef{older: ld.Row == 0, from: r.From, to: r.To}
				shown = append(shown, ref)
				old := slices.ContainsFunc(a.retried, func(f retry) bool { return f.ref.is(r.Kind, r.From, r.To) })
				if !old {
					m.fail(ref)
				}
			}
		}
	}
	// Once the view no longer shows a retried row's failure, its next
	// failure is a new one. If the row's load does not run in v and its
	// page did not land (the row and the one under it are as the view
	// showed them), the ask failed unseen, the session coalescing its views,
	// or was dropped: the row stays failed (B7, N65).
	kept := a.retried[:0]
	for _, f := range a.retried {
		mk, ok := markOf(v, f.ref)
		if slices.ContainsFunc(shown, func(r rowRef) bool { return f.ref.is(kindOf(r), r.from, r.to) }) {
			if ok {
				f.mark, f.has = mk, true
			}
			kept = append(kept, f)
			continue
		}
		running := false
		if ld := v.Load; ld != nil && !ld.Failed {
			running = slices.ContainsFunc(v.Rows, func(r client.ViewRow) bool { return pageOf(v, r.Row) == ld && f.ref.is(r.Kind, r.From, r.To) })
		}
		if !running && ok && f.has && mk == f.mark {
			m.fail(rowRef{older: f.ref.older, from: mk.from, to: mk.to})
		}
	}
	clear(a.retried[len(kept):])
	a.retried = kept
	a.failed = slices.DeleteFunc(a.failed, func(f rowRef) bool {
		return !slices.ContainsFunc(v.Rows, func(r client.ViewRow) bool { return f.is(r.Kind, r.From, r.To) })
	})
}

// fail remembers the row r names as failed (B7).
func (m *Shell) fail(r rowRef) {
	a := &m.pv.ahead
	if !slices.ContainsFunc(a.failed, func(f rowRef) bool { return f.is(kindOf(r), r.from, r.to) }) {
		a.failed = append(a.failed, r)
	}
}

// viewChanged reports whether view b differs from a in what the pane
// shows: its rows, its mode, its page load or the memory limit of its
// older row. A view sent again unchanged
// (a watch starting, say) is no change, so an ask the session dropped is
// not repeated on it (B14, at the memory limit).
func viewChanged(a, b *client.RoomView) bool {
	if a == nil || b == nil {
		return a != b
	}
	if a.Mode != b.Mode || a.OlderLimit != b.OlderLimit || len(a.Rows) != len(b.Rows) || (a.Load == nil) != (b.Load == nil) {
		return true
	}
	if x, y := a.Load, b.Load; x != nil && (x.Row != y.Row || x.Older != y.Older || x.Failed != y.Failed ||
		x.Reason != y.Reason || x.Message != y.Message || x.RetryIn != y.RetryIn || !x.RetryAt.Equal(y.RetryAt)) {
		return true
	}
	for i := range a.Rows {
		x, y := &a.Rows[i], &b.Rows[i]
		if x.Kind != y.Kind || x.Msg.ID != y.Msg.ID || x.Msg.Log != y.Msg.Log || x.From != y.From || x.To != y.To ||
			x.Loadable != y.Loadable || x.Count != y.Count {
			return true
		}
	}
	return false
}

// nearestRow is the nearest gap or older row to item k in direction up (or
// down), k itself included, or -1.
func nearestRow(items []item, k int, up bool) int {
	d := 1
	if up {
		d = -1
	}
	for ; k >= 0 && k < len(items); k += d {
		if l := items[k].local; l != nil && (l.kind == store.RowGap || l.kind == store.RowOlder) {
			return k
		}
	}
	return -1
}

// away is how many screen rows item k of c lies from the view of n rows
// at row top: 0 in view, -1 outside c (B5).
func away(c *paneLayout, k, top, n int) int {
	f, l := c.first[k], c.last[k]
	switch {
	case f < 0:
		return -1
	case l < top:
		return top - l
	case f >= top+n:
		return f - (top + n - 1)
	}
	return 0
}

// ahead runs the load ahead's pending check once the pane has settled, so
// that the view is where the move or the new view put it. After a move the
// target is the nearest gap or older row in its direction, loaded from
// below when above the view and from above when below it (B5); after a
// move or a changed view the target's page is asked when it is idle and
// within one pane height (B5, B6). Keep-up ends when the row goes, is out
// of range, cannot load (the room failed) or failed (B7).
func (m *Shell) ahead() {
	a := &m.pv.ahead
	pend := a.pend
	a.pend = aheadNone
	if pend == aheadNone || !m.selecting() || !m.pv.hasSel {
		return
	}
	w, n := m.paneSize()
	items := m.items()
	if w <= 0 || n <= 0 || len(items) == 0 {
		return
	}
	c := m.viewLayout(w, n)
	if len(c.first) != len(items) {
		return
	}
	k := -1
	if pend == aheadMove {
		a.has = false
		if k = nearestRow(items, index(items, m.pv.sel), m.pv.up); k < 0 {
			return
		}
		a.once = false
		a.target, a.has, a.side = refOf(items[k].local), true, client.FromAbove
		if m.pv.up {
			a.side = client.FromBelow
		}
	} else if a.has {
		k = slices.IndexFunc(items, func(it item) bool { return a.target.isLocal(it.local) })
	}
	if !a.has {
		return
	}
	if k < 0 {
		a.has = false // the row went: the segments merged
		return
	}
	l := items[k].local
	if d := away(c, k, m.paneTop(c, n), n); d < 0 || d > n || !items[k].loadable() || m.failedRow(l) {
		a.has = false
		return
	}
	a.target = refOf(l)
	// N152, F6: at the memory limit a gap asked from below loads from
	// above, so its page lands above the row and the row stays in range:
	// keep-up would page the whole gap. An unselected row gets that one
	// page; Enter or a move onto it keeps paging (keepUp). The page is
	// the one asked or running; a view that shows neither the load nor a
	// change of the row means the session dropped the ask (one load in
	// flight, B6; a full queue): ask again.
	if p := m.panes[m.cur]; p != nil && p.view != nil && p.view.OlderLimit &&
		l.kind == store.RowGap && a.side == client.FromBelow {
		if sel := m.selItem(); sel == nil || !a.target.isLocal(sel.local) {
			if l.page != nil {
				a.has = false
				return
			}
			mk, ok := markOf(p.view, a.target)
			if a.once && (!ok || !a.onceHas || mk != a.onceMark) {
				a.has = false // its page landed
				return
			}
			a.once, a.onceMark, a.onceHas = true, mk, ok
			m.askPage(l, a.side)
			return
		}
	}
	if l.page == nil {
		m.askPage(l, a.side)
	}
}
