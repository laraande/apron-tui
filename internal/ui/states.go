package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The pane's state rows (docs/DESIGN.md §4.4, §8.5; slice M2.2e, the
// mockup's agreed options): the local rows of a room's view (start, older,
// failure, no history, memory, a removed account's messages) drawn
// centered between dots from column 0, where no message can draw;
// `loading…` in the middle of a pane that has no page yet; and the
// client's own notices, under an `apron-tui` header: the reason a room's
// history failed, and the messages about a server (not connected, another
// protocol version, a token not saved) or an identity (a guest's new one).

// ownName heads the client's own notices (docs/DESIGN.md §4.4, §9.2).
const ownName = "apron-tui"

// localRow is a local row of a room's view: never in the store's messages.
type localRow struct {
	kind  store.RowKind
	from  store.LogID // RowFailure: C, or 0 at the top; RowGap: the range
	to    store.LogID
	count int  // RowRemoved
	load  bool // RowGap, RowOlder: Loadable, and the room not failed (no page loads until a retry brings it back)
	// tracked is the row's Loadable: false once the room is not tracked
	// (history gone): a gap row reads `not available` and the failure row
	// offers no retry (slice M2.4c B2, B4).
	tracked bool
	// limit: RowOlder of a tracked room whose store refuses older pages
	// (client.RoomView.OlderLimit): it reads `memory limit reached` and
	// asks nothing (slice M2.4c B5).
	limit bool
	// page is the view's page load of a RowGap or RowOlder (paging.go).
	page *client.PageLoad
}

// ownNote is one of the client's own notices in a room's pane.
type ownNote struct {
	key   itemKey
	at    time.Time
	text  string // raw: server data in it goes through render
	retry bool   // Enter retries the room's history
}

// pendNote is a notice about a server that waits for a room to show it
// in: the room in view when it is that server's, or any room for one
// that is not connected (the M2.2e mockup's decision 5).
type pendNote struct {
	srv     int
	anyRoom bool
	text    string
}

// lastKey is past every message: a failure's notice stays at the end of
// the room, above the input, while live messages arrive (decision 3).
const lastKey = store.LogID(1<<63 - 1)

// addOwn adds one of the client's notices to ref's pane: after the newest
// item it has, or with last at the very end.
func (m *Shell) addOwn(ref roomRef, text string, retry, last bool) {
	p := m.paneOf(ref)
	after := lastKey
	if !last {
		after = m.noticeAfter(p)
	}
	m.seq++
	p.own = append(p.own, ownNote{key: itemKey{after, m.seq, 0}, at: m.clock(), text: text, retry: retry})
	if len(p.own) > maxNotices {
		p.own = p.own[1:]
	}
	p.dirty = true
}

// dropFailure takes away a room's failure notice and its retrying mark:
// on its recovery's result, or once the room is not tracked (B2).
func (p *paneData) dropFailure() {
	n := len(p.own)
	p.own = slices.DeleteFunc(p.own, func(o ownNote) bool { return o.retry })
	if len(p.own) != n || p.retrying {
		p.dirty = true
	}
	p.retrying = false
}

// The steps of the pane's state rows for a session event of server i
// (events.go).

// rowsRecovery shows a room's failed recovery.
func (m *Shell) rowsRecovery(i int, ev client.RoomRecovery) {
	ref := roomRef{i, ev.RoomID}
	if m.viewRoom(ref) != nil {
		p := m.paneOf(ref)
		p.dropFailure()
		if ev.Phase == client.PhaseFailed {
			// D§8.5: the server's reason, near the input; Enter retries.
			m.addOwn(ref, "history unavailable: "+ev.Reason+" — Enter to retry", true, true)
		}
	}
}

// rowsRecovered drops a recovered room's failure.
func (m *Shell) rowsRecovered(i int, ev client.RoomRecovered) {
	if p := m.panes[roomRef{i, ev.RoomID}]; p != nil {
		p.dropFailure()
	}
}

// rowsServer notes a server frame of another version, once per version.
func (m *Shell) rowsServer(i int, ev client.ServerChanged) {
	s := &m.servers[i]
	if ev.OtherVersion && s.warnedVersion != ev.Server.Apron {
		m.pend(pendNote{srv: i, text: versionNote(*s, ev)})
		s.warnedVersion = ev.Server.Apron
	}
}

// rowsSignedIn tells each room of server i of a tokenless guest's new
// identity.
func (m *Shell) rowsSignedIn(i int, ev client.SignedIn) {
	m.servers[i].guest = ev.NewIdentity
	if ev.NewIdentity && ev.AnotherAccount() {
		// D§5.7: a guest without a token is new on every connection;
		// each of its rooms says so once.
		text := "you are now @" + ev.You.UserID + " · messages sent as @" + ev.Previous + " can no longer be edited from here"
		for _, r := range m.order {
			if r.ref.srv == i && !r.open {
				m.addOwn(r.ref, text, false, false)
			}
		}
	}
}

// rowsState applies a new connection state of server i to its rows.
func (m *Shell) rowsState(i int, ev client.StateChanged) {
	s := &m.servers[i]
	if ev.State == client.SignedOut {
		s.guest = false
	}
	if ev.State != client.Live && ev.State != client.Listing {
		// N95: the connection changed; a re-list keeps it (the
		// re-check of the review fixes).
		for ref, p := range m.panes {
			if ref.srv == i && p.retrying {
				p.retrying, p.dirty = false, true
			}
		}
	}
	if ev.State == client.Connecting {
		// N93: the error belongs to the connection it came on (the
		// M2.2e code review).
		s.lastErr = ""
	}
}

// versionNote is the notice for a server frame of an Apron version
// other than 10 and 11 (§3.1): shown in a room, and logged (serverlog.go).
// The server is named as the log's `server:` line names it (slice M2.4e1,
// B8): its title through sanitize.Ident, or with nothing visible there,
// its address without the query, which may carry a secret.
func versionNote(s server, ev client.ServerChanged) string {
	name := sanitize.Ident(ev.Server.Title).String()
	if strings.TrimSpace(name) == "" {
		name = addr.Label(s.addr)
	}
	return name + " speaks Apron v" + strconv.Itoa(ev.Server.Apron) + "; some features may not work"
}

// maxPending bounds the notices about servers that wait for a room.
const maxPending = 16

// pend queues a notice about a server, once per text, and at most
// maxPending of them (the M2.2e code review: a warning on every connection
// while another server's room is in view).
func (m *Shell) pend(n pendNote) {
	m.pending = slices.DeleteFunc(m.pending, func(o pendNote) bool { return o == n })
	m.pending = append(m.pending, n)
	if len(m.pending) > maxPending {
		m.pending = m.pending[1:]
	}
}

// placePending shows the notices about servers that wait for a room: in
// the current room when it is that server's, or for one that is not
// connected, in any room (decision 5).
func (m *Shell) placePending() {
	if len(m.pending) == 0 || m.viewRoom(m.cur) == nil {
		return
	}
	keep := m.pending[:0]
	for _, n := range m.pending {
		if n.anyRoom || n.srv == m.cur.srv {
			m.addOwn(m.cur, n.text, false, false)
			continue
		}
		keep = append(keep, n)
	}
	m.pending = keep
}

// notConnected queues, for each listed server that cannot connect (N79),
// a notice that says why.
func (m *Shell) notConnected() {
	for i, s := range m.servers {
		if s.problem != "" {
			m.pend(pendNote{srv: i, anyRoom: true, text: s.name().String() + " is not connected: " + s.problem})
		}
	}
}

// ownItem is an item for one of the client's notices.
func ownItem(o ownNote) item {
	return item{key: o.key, notice: true, sys: true, own: true, retry: o.retry, at: o.at, userID: ownName,
		m: proto.Message{From: &proto.User{UserID: ownName}, Body: &proto.Body{Text: proto.Some(o.text)}}}
}

// localText is a local row's words (docs/DESIGN.md §4.4); a loadable gap
// or older row's say how its page load goes (paging.go, slice M2.4a2).
func (m *Shell) localText(it *item) string {
	l := it.local
	sep := m.glyphs().sep
	switch l.kind {
	case store.RowOlder:
		// Slice M2.4c B5's order: not tracked or failed; a load in
		// flight; the memory limit (over a failed load); then a2/a3.
		if !l.load {
			return "earlier messages" + sep + "not available"
		}
		if l.limit && l.page == nil {
			return "earlier messages" + sep + "memory limit reached"
		}
		return m.loadText(l, "")
	case store.RowStart:
		return "start of the history the server keeps"
	case store.RowDiscarded:
		return "earlier messages are no longer kept by the server"
	case store.RowFailure:
		retry := sep + "Enter to retry"
		if !l.tracked {
			retry = "" // B2: untracked, nothing retries it
		} else if it.retrying {
			return "retrying the history" + m.glyphs().ell
		}
		if l.from == 0 {
			return "history unavailable: earlier messages are not loaded" + retry
		}
		return "history unavailable: messages after " + time.UnixMilli(int64(l.from)).In(m.zone()).Format("15:04") + " may be missing" + retry
	case store.RowNoHistory:
		return "reconnected; messages sent meanwhile are not available"
	case store.RowNoHistoryTop:
		return "this server keeps no history; earlier messages are not shown"
	case store.RowMemory:
		return "memory limit reached; older messages are not kept"
	case store.RowRemoved:
		t := strconv.Itoa(l.count) + " message"
		if l.count != 1 {
			t += "s"
		}
		return t + " from a removed account"
	case store.RowGap:
		z := m.zone()
		span := time.UnixMilli(int64(l.from)).In(z).Format("15:04") + " – " + time.UnixMilli(int64(l.to)).In(z).Format("15:04")
		if l.load {
			return m.loadText(l, span)
		}
		if !l.tracked {
			// B4: history went away; nothing will load it.
			return span + sep + "not available" + sep + "messages above may be out of date"
		}
		// A tracked failed room's: nothing loads until a retry brings it back.
		return "not loaded: " + span + sep + "messages above may be out of date"
	}
	return ""
}

// localLines draws a local row at width w: centered between dots from
// column 0, dim; the failure and removed-account rows in the warning
// color. Too long for one line, it breaks at its · first, the dots before
// the first line and after the last (decision 1).
func (m *Shell) localLines(it *item, w int) []line {
	dots := "··· "
	if m.opts.ASCII {
		dots = "... "
	}
	st := stFaint
	if k := it.local.kind; k == store.RowFailure || k == store.RowRemoved || it.local.page != nil && it.local.page.Failed {
		// A page that failed too, as the failure row (M2.4a2 B3).
		st = stWarn
	}
	text := m.localText(it)
	inner := max(w-4, 1) // room for the selection mark on either side
	whole := dots + text + reverse(dots)
	var parts []string
	if sanitize.Line(whole).Width() <= inner {
		parts = []string{whole}
	} else {
		parts = breakAt(text, m.glyphs().sep, max(inner-2*sanitize.Line(dots).Width(), 1))
		parts[0] = dots + parts[0]
		parts[len(parts)-1] += reverse(dots)
	}
	var out []line
	for _, p := range parts {
		t := fitIn(sanitize.Line(p), inner)
		left := max((w-t.Width())/2, 0)
		out = append(out, line{glyph(strings.Repeat(" ", left), stPlain), sp(t, st)})
	}
	return out
}

func reverse(dots string) string { return " " + strings.TrimSpace(dots) }

// breakAt breaks text into lines of at most w cells (w below 1 counts as
// 1): at sep where it can, keeping the separator's dot at the end of a
// line, else at spaces (wrapWords). Exceptions: a separator at the
// text's start, or after an empty part, starts its line with the dot (on
// a line alone when the word after it leaves no room beside it within
// the room endWithDot keeps for a dot); a line whose last
// words leave no room for the dot puts the dot on a line of its own
// (endWithDot). Empty parts add no line, but an empty text is one empty
// line.
func breakAt(text, sep string, w int) []string {
	w = max(w, 1)
	var lines []string
	cur := ""
	dot := strings.TrimSpace(sep)
	for i, part := range strings.Split(text, sep) {
		part = strings.TrimSpace(part)
		piece := part
		if i > 0 {
			piece = strings.TrimSpace(strings.TrimLeft(sep, " ") + part) // "· part"
		}
		switch {
		case cur == "":
			cur = piece
		case sanitize.Line(cur+" "+piece).Width() <= w:
			cur += " " + piece
		default:
			lines = append(lines, endWithDot(cur, dot, w)...)
			cur = part
		}
	}
	if cur != "" || len(lines) == 0 {
		lines = append(lines, wrapWords(cur, w)...)
	}
	return lines
}

// endWithDot wraps s to w cells with dot at the end of its last line. The
// words wrap to leave the dot room (found by slice M2.4a2: a line that
// just fit put it on a line of its own): lines are filled to that room,
// a word wider than it but within w standing alone, and only a word wider
// than w is broken. When the last line leaves no room, the dot goes on a
// line of its own.
func endWithDot(s, dot string, w int) []string {
	w = max(w, 1)
	n := max(w-1-sanitize.StringWidth(dot), 1) // room for the words before " ·"
	ws := wrapFill(s, n, w)
	if last := ws[len(ws)-1]; sanitize.Line(last+" "+dot).Width() <= w {
		ws[len(ws)-1] = last + " " + dot
		return ws
	}
	return append(ws, dot)
}

// wrapWords wraps s at spaces to lines of at most w cells (w below 1
// counts as 1). A word wider than w is broken between its clusters, each
// of its lines filled but the last, which the next word may join; only a
// single cluster wider than w (a double-width one at width 1) makes a
// line wider than w, alone on it. Words that fit wrap at spaces.
func wrapWords(s string, w int) []string { return wrapFill(s, w, w) }

// wrapFill is wrapWords filling lines to fill cells but breaking only
// words wider than brk (both below 1 count as 1; fill is at most brk): a
// word wider than fill but within brk stands alone on its line, and the
// pieces of a broken word are filled to brk.
func wrapFill(s string, fill, brk int) []string {
	brk = max(brk, 1)
	fill = min(max(fill, 1), brk)
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		if sanitize.StringWidth(word) > brk {
			if cur != "" {
				out = append(out, cur)
			}
			ps := breakWord(word, brk)
			out = append(out, ps[:len(ps)-1]...)
			cur = ps[len(ps)-1]
			continue
		}
		switch {
		case cur == "":
			cur = word
		case sanitize.Line(cur+" "+word).Width() <= fill:
			cur += " " + word
		default:
			out = append(out, cur)
			cur = word
		}
	}
	if cur != "" || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

// breakWord breaks word between its clusters into lines of at most w
// cells, each as full as its clusters allow; a single cluster wider than
// w stands alone. TestWrapWordsProperty covers it through wrapWords.
func breakWord(word string, w int) []string {
	var out []string
	var b strings.Builder
	n := 0
	sanitize.Clusters(word, func(c string, cw int) bool {
		if n > 0 && n+cw > w {
			out = append(out, b.String())
			b.Reset()
			n = 0
		}
		b.WriteString(c)
		n += cw
		return true
	})
	return append(out, b.String())
}

// fitIn is t cut to w cells when it is wider, and as it is otherwise:
// sanitize.Fit pads, and a centered row must not be.
func fitIn(t sanitize.Safe, w int) sanitize.Safe {
	if t.Width() > w {
		return sanitize.Fit(t, w)
	}
	return t
}

// selectedLocal is a local row's line with the selection mark at column 0
// (docs/DESIGN.md §8.6), and the tint where there is one.
func (m *Shell) selectedLocal(l line, first bool) line {
	tint := m.tint()
	st := stMarkRev
	if tint != nil {
		st = stMark
	}
	mark := m.glyphs().mark
	if !first {
		mark = "  "
		st = stPlain
	}
	var out line
	out = append(out, glyph(mark, st))
	skip := 2
	for _, s := range l {
		if skip > 0 {
			w := s.text.Width()
			if w <= skip {
				skip -= w
				continue
			}
			s = s.with(sanitize.Line(strings.Repeat(" ", w-skip)))
			skip = 0
		}
		out = append(out, s)
	}
	if tint != nil {
		for i := range out {
			out[i].bg = tint
		}
	}
	return out
}

// selRetry reports whether the selected item offers a retry: a failure row of a
// tracked room (an untracked one has nothing to retry, slice M2.4c B2) or
// a failure's notice.
func (m *Shell) selRetry() bool {
	items := m.items()
	if !m.selecting() || !m.pv.hasSel || len(items) == 0 {
		return false
	}
	it := &items[index(items, m.pv.sel)]
	return it.key == m.pv.sel && !it.retrying && (it.retry || it.local != nil && it.local.kind == store.RowFailure && it.local.tracked)
}

// retrySelected is the retry of the selected row, outside a room open to read
// (peekKey): a resend of an unsent row, or the room's recovery.
func (m *Shell) retrySelected() tea.Cmd {
	it, cmd := m.allowed(actRetry)
	if it == nil {
		return cmd
	}
	if o := m.selOut(); o != nil {
		return m.retryPost(o)
	}
	return m.retry()
}

// retry (docs/DESIGN.md §8.6): on a selected failure row or a
// failure's notice, the room's recovery runs again from its unchanged C
// (§6.5); anywhere else nothing happens.
func (m *Shell) retry() tea.Cmd {
	if !m.selRetry() {
		return nil
	}
	s := &m.servers[m.cur.srv]
	// N95: the table's Retries (gate.go): an ended or signed-out session
	// is asked nothing and the row keeps offering the retry; the offer says why
	// (retryRefusal).
	if m.refused(s, gaRetryRow) {
		return nil
	}
	if s.session == nil {
		return nil
	}
	if !s.session.Retry(m.cur.id) {
		// N95: the queue is full, so nothing was asked: no "retrying"
		// mark, the retry stays, and the notice says so, live or not.
		m.notTried()
		return m.say("not retried: too busy; press Enter again", stPlain)
	}
	// N95: the client says how it went (RoomRecovery). Between connections
	// Retry does nothing, as a reconnect recovers every room: no
	// "retrying" then, and any change of the connection clears it, so a retry
	// never waits on a result that will not come (the M2.2e reviews).
	if s.state == client.Live {
		p := m.paneOf(m.cur)
		p.retrying, p.dirty = true, true
	}
	return nil
}

// selectable: the selection stops on messages, notices, and rows that
// offer a key (the failure row's retry; the gap and older rows' Enter, slice
// M2.4a2 B4); the other local rows and a write's row it passes.
func (it *item) selectable() bool {
	if it.write != nil {
		return false // M4.2a6, B8
	}
	if it.local == nil {
		return true
	}
	k := it.local.kind
	return k == store.RowFailure || k == store.RowGap || k == store.RowOlder
}

// noRoomLines is the pane with no room at all: when a server is not
// connected, why, in the middle (the M2.2e mockup); when one is signed
// out, that Enter signs in to the first (slice M2.3d2).
func (m *Shell) noRoomLines(w, n int) []line {
	out := make([]line, n)
	for i := range out {
		out[i] = line{}.fit(w)
	}
	var text []line
	for i, s := range m.servers {
		why := s.problem
		head := s.name().String() + " is not connected"
		switch {
		case s.signedOut:
			head, why = s.name().String()+" is signed out", ""
			if m.enterSignsIn(i) {
				why = "Enter to sign in"
			}
		case why == "":
			continue
		}
		hd := fitIn(sanitize.Ident(head), w)
		text = append(text, line{glyph(strings.Repeat(" ", max((w-hd.Width())/2, 0)), stPlain), sp(hd, stBold)})
		if why == "" {
			continue
		}
		for _, l := range wrapWords(sanitize.Line(why).String(), max(min(w-4, 56), 1)) {
			t := fitIn(sanitize.Line(l), w)
			text = append(text, line{glyph(strings.Repeat(" ", max((w-t.Width())/2, 0)), stPlain), sp(t, stFaint)})
		}
	}
	at := max((n-len(text))/2, 0)
	for i, l := range text {
		if at+i < n {
			out[at+i] = l.fit(w)
		}
	}
	return out
}

// loadingLines is a pane whose first page has not come: `loading…` in the
// middle (decision 2).
func (m *Shell) loadingLines(w, n int) []line {
	out := make([]line, n)
	for i := range out {
		out[i] = line{}.fit(w)
	}
	t := "loading" + m.glyphs().ell
	if m.reading() && m.peek.unavailable {
		// M3.10i B11: no read will come.
		var rows []line
		for _, l := range wrapWords(unavailableText, max(w-4, 1)) {
			rows = append(rows, line{glyph(strings.Repeat(" ", max((w-sanitize.Line(l).Width())/2, 0)), stPlain), glyph(l, stFaint)})
		}
		for i, l := range rows {
			if at := max((n-len(rows))/2, 0) + i; at < n {
				out[at] = l.fit(w)
			}
		}
		return out
	}
	l := line{glyph(strings.Repeat(" ", max((w-len([]rune(t)))/2, 0)), stPlain), glyph(t, stFaint)}
	out[max((n-1)/2, 0)] = l.fit(w)
	return out
}
