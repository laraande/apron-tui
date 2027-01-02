package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Unread marks (docs/DESIGN.md §4.5, §8.4, §8.5; slice M2.2f1, the M2.2f
// mockup's agreed options): each room's read cursor R and counts come from
// its session (client.Unread); the shell decides when the room in view is
// read, and draws the marks, the "new messages" divider, and where an
// unread room opens.
//
// A room is read only while it is in view: current, the terminal
// attended, and chosen by a key (4B). Then R moves to the room's newest
// message once a row of its own, not its author line nor the line it quotes,
// is drawn in the pane (N97); reading through the middle moves nothing. It
// never moves across messages that are not loaded (heldBack, N120).

// The defaults of config.toml's away_after and idle_after (the M2.2f
// mockup's decision 3).
const (
	defaultAwayAfter = 10 * time.Second
	defaultIdleAfter = 5 * time.Minute
)

// attendTick wakes the shell when the attended state may change: idle
// time ran out, or "away" is due in the status bar.
type attendTick struct{ at time.Time }

// readState is what the shell knows of a room's read cursor, from its
// session's Unread events.
type readState struct {
	known bool        // an Unread came: R is known
	r     store.LogID // R: read up to this message_id
	// unread, mentions, and replies are the counts after R (replies: to
	// you, not mentioning you); lower: a lower bound. editedMentions of
	// them are the edited mentions below (N99), mentions only.
	unread, mentions, replies, editedMentions int
	lower                                     bool
	// edited: the oldest message at or below R that an edit made mention
	// you (N99); 0 for none. The room opens at it, and it is read once it
	// is drawn.
	edited store.LogID
	// saved: the room's saved read cursor (client.Unread.Saved), raised
	// by the shell's own Reads until the session's next Unread has them:
	// the divider goes there when it is below R (divFor; N96, N128).
	saved store.LogID
	// epoch: the room's log epoch of the last Unread (client.Unread.Epoch;
	// N3). A Read or a ReadEdited is made only when the pane's view has
	// the same one.
	epoch uint64
}

func (m *Shell) awayAfter() time.Duration {
	if m.opts.AwayAfter > 0 {
		return m.opts.AwayAfter
	}
	return defaultAwayAfter
}

func (m *Shell) idleAfter() time.Duration {
	if m.opts.IdleAfter > 0 {
		return m.opts.IdleAfter
	}
	return defaultIdleAfter
}

// attend notes what msg says of the user (docs/DESIGN.md §4.5): a key,
// mouse, or paste event, or a FocusIn, is input; a FocusOut ends
// attention at once. It reports whether msg was input.
func (m *Shell) attend(msg tea.Msg) bool {
	if m.lastInput.IsZero() {
		// The start counts as input: the terminal was just used.
		m.lastInput = m.clock()
	}
	switch msg.(type) {
	case tea.FocusMsg:
		// Coming back to the window. A FocusIn without a FocusOut before
		// it is a terminal saying where focus is as reporting starts: no
		// one chose anything (decision 4B; found by the code review). It may
		// also be a return to the window whose FocusOut came while an editor
		// or a sign-in had the terminal (M4.5b, B6).
		m.focusBackAt = m.clock()
		if !m.focusOut {
			return false
		}
		m.lastInput, m.focusOut, m.chosen = m.clock(), false, true
		return true
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
		k, isKey := msg.(tea.KeyPressMsg)
		if m.focusOut {
			m.focusBackAt = m.clock() // M4.5b, B6: it brought focus back
		}
		m.lastInput, m.focusOut = m.clock(), false
		// M4.1d2, B17: a Return meant for the editor reads nothing.
		m.chosen = m.chosen || !isKey || !m.strayReturn(k.String())
		return true
	case tea.BlurMsg:
		if !m.focusOut {
			m.focusOut, m.focusOutAt = true, m.clock()
		}
	}
	return false
}

// attended: no FocusOut since the last input, and input within
// idle_after (docs/DESIGN.md §4.5). A terminal that never sends focus
// events counts as focused.
func (m *Shell) attended() bool {
	return !m.focusOut && m.clock().Sub(m.lastInput) < m.idleAfter()
}

// inView reports whether the current room is read as it is drawn: the
// terminal is attended, the room was chosen, by a key, or by input since
// it became current on its own (at start, or after the current room went;
// the M2.2f mockup's decision 4B) or a sign-in inside the UI returned
// (M3.9a, B12), no editor was asked for on the input's text whose return
// was not taken (M4.1d2, B10), and no overlay covers the pane (the
// switcher and help can cover all of it; found by the code review; the
// view overlay covers all of it, slice M2.4f2).
func (m *Shell) inView() bool {
	return m.roomOf(m.cur) != nil && m.chosen && m.attended() && m.draftJob == nil &&
		!slices.Contains(m.stack, modeSwitch) && !slices.Contains(m.stack, modeHelp) &&
		!slices.Contains(m.stack, modePrefs) && !slices.Contains(m.stack, modeHistory) &&
		!slices.Contains(m.stack, modeServer) && !slices.Contains(m.stack, modeView) &&
		!slices.Contains(m.stack, modeMembers)
}

// away is what the status bar says while the terminal is not attended
// (the M2.2f mockup's decision 3A): "away" once focus has been out for
// away_after, "idle" after idle_after without input; "" otherwise.
// Marking read stops at once all the same.
func (m *Shell) away() string {
	switch {
	case m.focusOut && m.clock().Sub(m.focusOutAt) >= m.awayAfter():
		return "away"
	case !m.focusOut && !m.attended():
		return "idle"
	}
	return ""
}

// idleHanded is what a session was last handed of the terminal
// (reportIdle).
type idleHanded struct {
	session        *client.Session
	idle, focusOut bool
}

// reportIdle hands each session what the terminal shows of the user, for
// its idle report (§4.5.3; slice M3.9a): when that changed, and to a
// session that is new. A key that changes nothing wakes no session. While
// the editor or a sign-in has the terminal nothing is handed over (B5,
// B12): no key reaches the UI, so idle_after passing says nothing.
func (m *Shell) reportIdle() {
	if m.handovers > 0 || m.lastInput.IsZero() {
		return
	}
	idle := m.clock().Sub(m.lastInput) >= m.idleAfter()
	for i := range m.servers {
		s := &m.servers[i]
		if s.session == nil && m.setIdle == nil {
			continue
		}
		h := idleHanded{s.session, idle, m.focusOut}
		if s.idle != nil && *s.idle == h {
			continue
		}
		s.idle = &h
		if m.setIdle != nil {
			m.setIdle(i, m.lastInput, idle, m.focusOut)
		} else {
			s.session.SetIdle(m.lastInput, idle, m.focusOut)
		}
	}
}

// handOver notes that the editor or a sign-in is about to take the
// terminal: what led here is handed to the sessions first, and nothing more
// until it returns (B5, B12). Its one return is resumed.
func (m *Shell) handOver() {
	m.reportIdle()
	m.handovers++
}

// resumed ends one handOver: the return is input, and ends a loss of focus
// too (B5, B12). Another editor may be about to take the terminal: after it
// exits, a tick or a server's event can be handled before its return, so
// nothing is handed over until then.
func (m *Shell) resumed() {
	m.handovers = max(m.handovers-1, 0) // tests feed a return with no start
	// M4.5b, B6: no FocusOut is reported while the terminal is taken, so
	// focusOut does not say whether focus was away.
	m.focusBackAt = m.clock()
	m.lastInput, m.focusOut = m.clock(), false
	m.testReturned()
}

// attendTimer is the tick for the next change of attended or away, or for
// idle_after, which the idle report needs also while focus is out; nil when
// one is due at that time or sooner, or none is due. Init starts the
// ticks: a shell that was not started (the tests) has none, and moves
// its clock itself.
func (m *Shell) attendTimer() tea.Cmd {
	if !m.ticking {
		return nil
	}
	now := m.clock()
	var at time.Time
	if m.focusOut {
		if t := m.focusOutAt.Add(m.awayAfter()); t.After(now) {
			at = t
		}
	}
	if t := m.lastInput.Add(m.idleAfter()); t.After(now) && (at.IsZero() || t.Before(at)) {
		at = t
	}
	if at.IsZero() || (!m.tickAt.IsZero() && !at.Before(m.tickAt)) {
		// When the tick due comes early, it sets the next one.
		return nil
	}
	m.tickAt = at
	return tea.Tick(at.Sub(now), func(time.Time) tea.Msg { return attendTick{at} })
}

// unreadEvent applies a session's Unread to its room. R never moves back,
// so a Read the session has not applied yet stays, unless the session's R
// started again (Reset: found by the code review).
func (s *server) unreadEvent(ev client.Unread) {
	r := s.rooms[ev.RoomID]
	if r == nil {
		return
	}
	if ev.R < r.read.r && !ev.Reset {
		// The counts are for an older R; the next event brings the new.
		return
	}
	saved := ev.Saved
	if !ev.Reset {
		// A Read the session has not applied yet stays saved.
		saved = max(saved, r.read.saved)
	}
	r.read = readState{known: true, r: ev.R, unread: ev.Count, mentions: ev.Mentions, replies: ev.Replies,
		editedMentions: ev.EditedMentions, lower: ev.Lower, edited: ev.Edited, saved: saved, epoch: ev.Epoch}
}

// readCurrent runs after each update: when the current room comes into
// view again with messages that came meanwhile, its divider moves to R
// (docs/DESIGN.md §4.5; only then, so a short switch to another window
// keeps it); and while it is in view, R moves to its newest message once
// that is drawn.
func (m *Shell) readCurrent() {
	in := m.inView()
	was := m.wasInView && m.viewRef == m.cur
	m.wasInView, m.viewRef = in, m.cur
	if !in {
		return
	}
	r := m.roomOf(m.cur)
	p := m.panes[m.cur]
	if p == nil || !r.read.known {
		return
	}
	if !was && m.pv.opened && r.read.unread > 0 {
		// Where the last run read to, or your newest message past it, stays
		// marked (N128; found by the code and spec reviews: the first key
		// in the restored room moved it).
		div, own := m.divFor(r)
		m.noteDivider("back-in-view", r, div, own)
		p.setDiv(div)
	}
	// N97: read only once the newest message is drawn, and up to it.
	items := m.items()
	k := newestMessage(items)
	if k < 0 {
		return
	}
	// N3: the items come from the pane's view, whose epoch may differ from
	// the last Unread's for a moment, either one arriving first: their ids
	// may be of a log that has gone, so nothing is read until they match.
	sameEpoch := p.view != nil && p.view.Epoch == r.read.epoch
	if id := items[k].key.id; !sameEpoch {
		// Nothing is read.
	} else if id <= r.read.r && m.drawn(k) {
		// Read already, as what a room held at start (N96): the last
		// run's cursor is passed all the same, which the session saves.
		if r.read.saved < id {
			m.read(id, r.read.epoch)
			r.read.saved = id
		}
	} else if id > r.read.r && m.drawn(k) && !heldBack(items, r.read.r) {
		// N120: not across messages that are not loaded (B1, B2).
		m.read(id, r.read.epoch)
		// Read up to the newest message: nothing after it is unread but
		// edited mentions, which stay until drawn (N99); the session's
		// next Unread has their count.
		e := r.read.edited
		r.read = readState{known: true, r: id, edited: e, saved: max(r.read.saved, id), epoch: r.read.epoch}
		if e != 0 {
			// As edited (M2.4h waitsLate; found by the re-check).
			r.read.unread, r.read.mentions, r.read.editedMentions = 1, 1, 1
		}
	}
	// N99: a message read before that an edit made mention you is read
	// once it is drawn, itself; R stays. The session sends the next one.
	// N3: as for a Read, only from a view of the Unread's epoch.
	if e := messageAt(items, r.read.edited); sameEpoch && e >= 0 && m.drawn(e) {
		if s := &m.servers[m.cur.srv]; s.session != nil {
			s.session.ReadEdited(m.cur.id, r.read.edited, r.read.epoch)
		}
		r.read.edited = 0
	}
}

// heldBack reports whether R, read up to r, is held back (N120;
// docs/DESIGN.md §4.5; slice M2.4b, docs/briefs/M2.4b.md): R must never
// move across messages that are not loaded, so while the room's view has
// a gap, older or failure row after the message at R, and its newest
// message is above R, drawing the newest message reads nothing. It
// follows the rows of the view, whether or not they are on screen:
//   - a gap row whose range ends after R (one that ends before R lies
//     above R);
//   - the older row, when R is below the oldest message loaded (an
//     "earlier message" shown only for its snapshot's log_id does not
//     count: its neighbours are not loaded);
//   - a failure row at C after R: a local row at C sits after the message
//     at C, so C == R holds too. One at the top (From == 0) lies above R.
//
// Each row counts only when it lies before the room's newest message
// (N121, interim): R moving to that message crosses nothing a row after
// it stands for.
//
// Not held: a room whose R is 0 (B3: no message at R, as a room joined
// while running), a RowDiscarded row (nothing can be loaded, and it has
// no menu row to mark read past it), and a direct room's no-history or memory rows (no row to
// mark read past; B1).
func heldBack(items []item, r store.LogID) bool {
	if r == 0 {
		return false // B3
	}
	newest := newestMessage(items)
	if newest < 0 || items[newest].key.id <= r {
		return false // nothing after R: no hint either (C27)
	}
	older, oldest := false, false
	// N121: only rows before the newest message: one after it lies past
	// every message R could move to.
	for k := range items[:newest+1] {
		it := &items[k]
		if it.message() && !it.row.Earlier && !oldest {
			// The oldest message loaded: the older row is above it. N123:
			// compared with this item, not the segment's lower end.
			if older && r < it.key.id {
				return true
			}
			oldest = true
		}
		if it.local == nil {
			continue
		}
		switch it.local.kind {
		case store.RowOlder:
			older = true
		case store.RowGap:
			if it.local.to > r {
				return true
			}
		case store.RowFailure:
			// N122: a room marked read past C (from < r) is not held again.
			if it.local.from != 0 && it.local.from >= r {
				return true
			}
		}
	}
	return false
}

// heldInView reports whether the current room is held back (heldBack)
// with its newest message drawn: the status bar then says why it is not
// read (B9).
func (m *Shell) heldInView() bool {
	r := m.roomOf(m.cur)
	if r == nil || !r.read.known {
		return false
	}
	items := m.items()
	k := newestMessage(items)
	return k >= 0 && m.drawn(k) && heldBack(items, r.read.r)
}

// noteDivider logs where the current room's divider goes, and from what:
// this run's R, the last run's saved cursor, and the message of yours the
// divider moved to, 0 for none (divFor; N128).
func (m *Shell) noteDivider(why string, r *room, div, own store.LogID) {
	s := &m.servers[m.cur.srv]
	s.note("divider", "room", m.cur.id, "why", why, "div", div, "r", r.read.r,
		"saved", r.read.saved, "unread", r.read.unread, "edited", r.read.edited, "own", own)
}

// read tells the current room's session that it is read up to id; the
// session moves R and saves it (client.Saved); epoch is the one of the
// view id was drawn from, and the session drops the Read when the room's
// is another (N3).
func (m *Shell) read(id store.LogID, epoch uint64) {
	switch s := &m.servers[m.cur.srv]; {
	case m.readHook != nil:
		m.readHook(m.cur.srv, m.cur.id, id, epoch)
	case s.session != nil:
		s.session.Read(s.youID, m.cur.id, id, epoch)
	}
}

// messageAt is the index of message id among items; -1 for none, or for
// id 0.
func messageAt(items []item, id store.LogID) int {
	if id == 0 {
		return -1
	}
	for k := range items {
		if items[k].message() && items[k].key.id == id {
			return k
		}
	}
	return -1
}

// newestMessage is the index of the newest message among items; -1 for
// none.
func newestMessage(items []item) int {
	for k := len(items) - 1; k >= 0; k-- {
		if items[k].message() {
			return k
		}
	}
	return -1
}

// drawn reports whether a row of item k other than its author line and a
// reply's quoted line, another person's text, is drawn in the pane, above the
// newer-messages row (N97: Space can leave those alone on the last rows). They
// count in a pane of one row, where nothing else may fit; of an item with no
// other row, the last one does. A day separator and the divider above an item
// are no rows of it.
func (m *Shell) drawn(k int) bool {
	w, n := m.paneSize()
	if w <= 0 || n <= 0 {
		return false
	}
	c := m.viewLayout(w, n)
	if len(c.first) != len(m.items()) || c.first[k] < 0 {
		return false
	}
	top := m.paneTop(c, n)
	end := min(top+n, len(c.rows)) - 1
	if m.newerIn(c, top, n) > 0 {
		end = top + n - 2
	}
	first := c.first[k]
	if n > 1 {
		for first < c.last[k] && (c.rows[first].part == partHeader || c.rows[first].part == partQuote) {
			first++
		}
	}
	return first <= end && c.last[k] >= top
}

// setDiv places the divider after message id; it shows only with a
// message after it that is not yours.
func (p *paneData) setDiv(id store.LogID) {
	if !p.hasDiv || p.div != id {
		p.div, p.hasDiv, p.dirty = id, true, true
	}
}

// divAt is the index of the item the divider goes above: the first
// message after the divider, when a message not from you comes after it;
// -1 for none (the M2.2f mockup).
func (p *paneData) divAt(you string) int {
	if !p.hasDiv {
		return -1
	}
	first := -1
	for k := range p.items {
		it := &p.items[k]
		if !it.message() || it.key.id <= p.div {
			continue
		}
		if first < 0 {
			first = k
		}
		if it.userID != you || you == "" {
			return first
		}
	}
	return -1
}

// open places a room that was just made current: the divider at R, and
// with unread messages the pane scrolled so that the divider is in its
// upper third, the input keeping the keys (docs/DESIGN.md §4.5); or a
// message read before that an edit made mention you, when the pane holds
// it (N99). It waits until R is known and the room has rows; when those
// are not its messages yet (a notice, part of the room) and none of yours
// was found, settle places the divider again as a view brings them
// (replaceDiv; N128).
//
// Opened in selection mode (a switch keeps the mode, slice M2.4h), the
// row selected follows B2: the first unread message, the divider above it
// in view, also with posts of yours unsent in the room (selecting the
// bottom row would read every unread message at once); with nothing
// unread, the bottom row. The edited mention of N99 is the exception: it
// is selected (B3). A selection the user moved while R was not known
// stays (B7), and so does one placed on an unsent post with Up (B8).
//
// Unread messages the pane does not hold yet wait for the view that
// brings them (paneView.late, waitsLate), in either mode: settle places
// them then, as here (fix-ctrl-k-reads-at-once).
func (m *Shell) open(w, n int) {
	r := m.roomOf(m.cur)
	p := m.panes[m.cur]
	if m.reading() && p != nil {
		// M3.10i B1: the newest, no unread divider; a join later does not
		// place the view again.
		m.pv.opened = true
		return
	}
	if r == nil || p == nil || !r.read.known {
		return
	}
	m.pv.opened = true
	// After a restart, the divider goes where the last run read to, or
	// after your newest message past it, which is where the session's
	// count started from too (state.go; N96, N128).
	div, own := m.divFor(r)
	m.noteDivider("opened", r, div, own)
	p.setDiv(div)
	items := m.items()
	// The pane may hold a notice, or part of the room, before the view
	// that brings your message (N128): place it again then.
	m.pv.replace = own == 0 && !holdsR(items, r)
	k := p.divK
	e := messageAt(items, r.read.edited)
	if e >= 0 {
		k = e // the mention first: it is older than the divider
	}
	pick := m.selecting() && !m.pv.moved
	if pick {
		// B2, B7: the bottom row (settle) unless below; a selection
		// placed while R was not known is placed again.
		m.pv.hasSel = false
	}
	// B2: unread messages the pane does not hold yet (the room's last
	// view, from before they came) are placed when a view brings them,
	// and selected in selection mode (settle; found by the hand check).
	m.pv.late = (pick || !m.selecting()) && k < 0 && m.waitsLate(r)
	if r.read.unread == 0 && div == r.read.r || k < 0 {
		return
	}
	if m.selecting() && m.pv.moved {
		return // B7: the view stays with the selection the user moved
	}
	if pick {
		// The first unread message (or N99's mention) is selected, the
		// divider above it in view (found by the hand check: the newest
		// was, and it was read).
		m.pv.sel, m.pv.hasSel = items[k].key, true
		m.pv.seen = m.seenAll(items)
	}
	m.placeAt(w, n, k)
}

// holdsR reports whether the pane holds a message at or above R: the
// room's messages up to what was read are there (N128).
func holdsR(items []item, r *room) bool {
	k := newestMessage(items)
	return k >= 0 && items[k].key.id >= r.read.r
}

// replaceDiv places the divider again for a room open placed before its
// view brought your message (paneView.replace; N128): once one is held
// it goes after it, and it stops looking when the pane holds R. The
// selection and the placement open made for the old divider move to the
// new one, unless the user moved the selection (B7), or an edited
// mention (N99) is first.
func (m *Shell) replaceDiv() {
	r, p := m.roomOf(m.cur), m.panes[m.cur]
	if r == nil || p == nil || !r.read.known {
		return
	}
	if div, own := m.divFor(r); own != 0 {
		m.noteDivider("opened-late", r, div, own)
		p.setDiv(div)
		m.pv.replace = false
		m.placeAgain(r, p)
	} else if holdsR(m.items(), r) {
		m.pv.replace = false
	}
}

// placeAgain places the new divider of replaceDiv as open places one:
// the first unread message selected, in selection mode, and the divider
// above it in view.
func (m *Shell) placeAgain(r *room, p *paneData) {
	w, n := m.paneSize()
	items := m.items() // rebuilt for the new divider
	k := p.divK
	if w <= 0 || n <= 0 || k < 0 || m.pv.moved || messageAt(items, r.read.edited) >= 0 {
		return
	}
	if m.selecting() {
		m.pv.sel, m.pv.hasSel = items[k].key, true
		m.pv.seen = m.seenAll(items)
	}
	m.placeAt(w, n, k)
}

// waitsLate reports whether the late placement (paneView.late) still
// waits for a view that brings r's first unread message. With exact
// counts the messages are coming: the first view, built from the store
// at the switch, may not hold them while a recovery or fill runs (found
// by the code review). With a lower bound they may never come, so the
// first view decides: a message that arrives later does not move the
// pane or the selection (found by the code and spec reviews). So when the count is
// only edited mentions below R (N99): the message may be gone from the
// store (a trim), and no view brings it (found by the spec review).
func (m *Shell) waitsLate(r *room) bool {
	onlyEdited := r.read.unread == r.read.editedMentions
	return r.read.unread > 0 && !((r.read.lower || onlyEdited) && m.pv.viewed)
}

// placeAt scrolls the pane so that the divider's row, above item k, is in
// its upper third (docs/DESIGN.md §4.5), unless k shows from the bottom.
func (m *Shell) placeAt(w, n, k int) {
	items := m.items()
	c := m.layoutAround(w, k, n, 2*n)
	rule := c.first[k] - 1 // the divider's row, above the message
	top := max(rule-n/3, 0)
	if c.end == len(items) && top >= len(c.rows)-n {
		return // it shows from the bottom
	}
	m.setTop(c, top)
	m.pv.held, m.pv.bottom = m.pv.anchored && !m.selecting(), false
}

// hold keeps the input's pane where open put it; false when that is at
// the bottom now, where the pane follows the newest rows again.
func (m *Shell) hold(w, n int) bool {
	c := m.viewLayout(w, n)
	if len(c.first) != len(m.items()) {
		return false
	}
	top, items := m.paneTop(c, n), m.items()
	if atBottom(c, items, top, n) || m.pv.bottom {
		return false
	}
	m.setTop(c, top)
	return m.pv.anchored
}

// divider is the "new messages" rule: a heavy red rule with the words at
// the right (ASCII ===; the M2.2f mockup's decision 2A).
func (m *Shell) divider(w int) line {
	rule := "━"
	if m.opts.ASCII {
		rule = "="
	}
	const t = " new messages"
	return line{glyph(strings.Repeat(rule, max(w-len(t), 0)), stDivider), glyph(t, stDividerText)}
}

// mark is a room's unread mark at its row's end (the M2.2f mockup's
// decision 1A): … while the count is not known, (2) for mentions, (2+)
// for a lower bound, ● (ASCII o) for unread messages; none when read, or
// when nothing held is unread, even with a lower bound (N98). A thread
// that is not open with news since its saved position has ◦ (ASCII ~)
// when none of these shows (slice M3.1a, B6).
// cur: the room is current, and the mark takes its row's reverse video.
func (m *Shell) mark(r *room, cur bool) (seg, bool) {
	mk, ok := m.markOnly(r, cur)
	// The space before it in its style, as the … was drawn before.
	return mk.with(sanitize.Line(" " + mk.text.String())), ok
}

func (m *Shell) markOnly(r *room, cur bool) (seg, bool) {
	g := m.glyphs()
	if r.tracked && !r.ready {
		st := stFaint
		if cur {
			st = stCurrent
		}
		return glyph(g.ell, st), true
	}
	if r.read.mentions > 0 {
		t := "(" + strconv.Itoa(r.read.mentions)
		if r.read.lower {
			t += "+"
		}
		st := stMention
		if cur {
			st = stCurBold
		}
		return glyph(t+")", st), true
	}
	if r.read.unread > 0 {
		st := stBold
		if cur {
			st = stCurBold
		}
		return glyph(g.dot, st), true
	}
	if r.changed {
		// M3.1a B6: a thread not open with news since its saved position,
		// when the row has no other mark; faint, and no bold name.
		st := stFaint
		if cur {
			st = stCurrent
		}
		return glyph(g.changed, st), true
	}
	return seg{}, false
}

// nextUnread goes to the first unread room after the one in view, in the
// sidebar's order over all servers, wrapping around (n and Alt+A; M4.1a1,
// B4). Unread is a bold name there. A muted room is passed over unless it
// holds an unread mention (B5). The room opens as with a digit key (B7).
func (m *Shell) nextUnread() tea.Cmd {
	now, n, at := m.clock(), len(m.order), m.index(m.cur)
	muted := false
	for k := 1; k <= n; k++ {
		ref := m.order[(at+k)%n].ref
		r := m.roomOf(ref)
		if ref == m.cur || r == nil || !r.unreadName() {
			continue
		}
		if m.servers[ref.srv].scopes[ref.id].MutedAt(now) && r.read.mentions == 0 {
			muted = true
			continue
		}
		m.cursorGo(ref)
		return nil
	}
	if muted {
		return m.say("only muted rooms are unread", stPlain)
	}
	return m.say("no other unread room", stPlain)
}

// unreadName: the room's name is bold in the sidebar.
func (r *room) unreadName() bool { return !(r.tracked && !r.ready) && r.read.unread > 0 }

// elsewhere counts the rooms other than the current one with unread
// messages, and the mentions among them: the header's "2 unread
// elsewhere (1)" without a sidebar (docs/DESIGN.md §8.1).
func (m *Shell) elsewhere() (rooms, mentions int) {
	for _, row := range m.order {
		if r := m.roomOf(row.ref); row.ref != m.cur && r != nil && r.unreadName() {
			rooms++
			mentions += r.read.mentions
		}
	}
	return rooms, mentions
}
