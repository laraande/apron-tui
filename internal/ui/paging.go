package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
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
	// B3: the reason, and the server's message, are server text (§3.5.2,
	// §5.4): sanitized, each cut as a failed post's message is (a page's
	// validation error may quote a hostile page at any length).
	cut := func(s string) string {
		if r := []rune(s); len(r) > 200 {
			return string(r[:199]) + g.ell
		}
		return s
	}
	why := cut(sanitize.Line(ld.Reason).String())
	if msg := cut(sanitize.Line(ld.Message).String()); msg != "" {
		why += ": " + msg
	}
	end := "Enter to retry"
	if ld.RetryAt.After(now) {
		end = "try again " + m.untilWords(ld.RetryAt, now)
	}
	return "could not load " + what + ": " + why + g.sep + end
}

// untilWords is `in 12s`, `in 1m 05s`, or past ten minutes `at 15:04`
// (waitWords).
func (m *Shell) untilWords(at, now time.Time) string {
	w := m.waitWords(at, now)
	if len(w) > 3 && w[:3] == "at " {
		return w
	}
	return "in " + w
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

// loadable reports a selected gap or older row that loads.
func (it *item) loadable() bool {
	return it.local != nil && it.local.load && (it.local.kind == store.RowGap || it.local.kind == store.RowOlder)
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

// side is where a gap row is loaded from (B4, V-UX-5): from below when
// the last move went up, else from above, the default for Enter.
func (m *Shell) side() client.Side {
	if m.pv.up {
		return client.FromBelow
	}
	return client.FromAbove
}

// loadSelected is Enter on a selected gap or older row (B4): it asks for a
// page, and after a failure tries again.
func (m *Shell) loadSelected() {
	if it := m.selItem(); it != nil && it.loadable() {
		m.askPage(it.local, m.side())
	}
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
// selected: its page's rows come in where the user reads.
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
	if keep {
		off = c.first[k] - m.paneTop(c, n)
	}
	var gapTo store.LogID
	if row && it.local.kind == store.RowGap {
		gapTo = it.local.to
	}
	apply()
	if gapTo != 0 {
		for _, it := range m.items() {
			if it.local != nil && it.local.kind == store.RowGap && it.local.to == gapTo {
				m.pv.sel = it.key
			}
		}
	}
	if keep {
		m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = m.pv.sel, -off, true, false
	}
}
