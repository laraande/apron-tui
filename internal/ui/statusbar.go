package ui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// status draws the status bar: the badge (always leftmost), then by
// priority the connection state and the server, and the key hint on the
// right. What does not fit is dropped from the right; the hint goes first
// (§8.1). The outbox's count is with the pause (slice M2.3a); the typing
// line comes later (M3). While a question is open, askStatus draws it
// instead; otherwise it works in three steps: what stands on the left
// (statusLeft), the hints of the mode on top (statusHints), and fitting
// them into the width (fitStatus). A server's notice without a room
// (slice M2.4e2, B6) comes with hints of its own (B8); where it does not
// fit, the bar is fitted again without it, with the usual hints.
func (m *Shell) status(w int) line {
	top := m.top()
	if top == modeConfirm && len(m.stack) > 1 {
		// Confirm has the badge of the mode below it (docs/DESIGN.md §8.2).
		top = m.stack[len(m.stack)-2]
	}
	badgeText := top.badge()
	if top == modeInput && m.replying() {
		badgeText = m.replyBadge() // M3.4a1, B1, B7
	}
	if top == modeInput && m.editing() {
		badgeText = "EDIT" // M3.5a2, B4
	}
	if top == modeInput && m.titling() {
		badgeText = "THREAD" // M3.7a2, B4
	}
	badge := glyph(" "+badgeText+" ", badgeStyle(top))
	if m.asking() {
		return m.askStatus(w, badge)
	}
	// The left first: its held hint asks away() before the hints do, as
	// before the split. On the edge of idle the first to ask decides which
	// of them shows (found by the code review). The selection hints' look
	// at the pane's rows now comes after the held hint's; that changes no
	// hint.
	left := m.statusLeft(w, top)
	note := left.note.Width() > 0
	hints, hintSt := m.statusHints(top, note)
	l, ok := m.fitStatus(w, top, badge, left, hints, hintSt)
	if note && !ok {
		left.note = sanitize.Safe{}
		hints, hintSt = m.statusHints(top, false)
		l, _ = m.fitStatus(w, top, badge, left, hints, hintSt)
	}
	return l
}

// badgeStyle is the colors of mode top's badge.
func badgeStyle(top mode) style {
	switch top {
	case modeSelection:
		return badgeSelect
	case modeHelp:
		return badgeHelp
	case modeSwitch, modeHistory:
		// The input history's popup is the switcher's box (slice M2.3e).
		return badgeSwitch
	case modeRooms:
		return badgeRooms
	case modePrefs, modeServer, modeView:
		// The panel's badge is on white as the Preferences' (slice
		// M2.4e1, B3), and so is the view overlay's (slice M2.4f2, B9).
		return badgePrefs
	}
	return badgeInput
}

// statusParts is what stands on the left of the status bar, after the
// badge.
type statusParts struct {
	items  []sanitize.Safe // by priority: dropped from the right
	itemSt style           // the items' style: a notice's own, the held hint's (B9)
	cut    bool            // items[0] is a notice or the held hint, cut to the room left
	held   bool            // the held hint is in items[0] (N120, B9)
	short  sanitize.Safe   // a notice's shorter form (barNotice)
	reason sanitize.Safe   // why the server is not connected (N79, B8)
	tail   sanitize.Safe   // after the reason: `Ctrl+T now` (B1)
	// stateWhy is drawn in parentheses after the state: the reason of
	// `reconnected 14:02` (B5).
	stateWhy sanitize.Safe
	paused   line // the outbox's count, dnd and the pause
	// note is the server's notice without a room (slice M2.4e2, B6),
	// after the name and guest mark, or with noteEnd after the reason
	// and the tail, while the server is not live.
	note    sanitize.Safe
	noteEnd bool
}

// heldShortHint is the held hint's short form (N120, B9).
func heldShortHint(g glyphs) sanitize.Safe {
	return sanitize.Line("not loaded above" + g.sep + "/read")
}

// statusLeft works out what stands on the left of the status bar: the
// connection state, the server's name, the guest mark and the reason of
// the current server, or of the server panel's while it is open (slice
// M2.4e1, B3); a
// notice or the held hint in their place; and the outbox's count, dnd
// and the pause. On the welcome screen, only "no servers", or a notice
// (Ctrl+Y's) in its place.
func (m *Shell) statusLeft(w int, top mode) statusParts {
	g := m.glyphs()
	left := statusParts{itemSt: stPlain}
	if m.welcome {
		left.items = []sanitize.Safe{sanitize.Line("no servers")}
		if n := m.notice; n != nil {
			// Ctrl+Y's (B4 of M2.4g), in its place.
			left.items, left.itemSt, left.cut = []sanitize.Safe{n.text}, n.st, true
		}
		return left
	}
	if s := m.barServer(); s != nil {
		// At most Ident's 64 cells; an untitled server's host keeps its
		// end there too (N78).
		st, again := m.stateWords(*s)
		left.items = append(left.items, sanitize.Line(st), s.nameIn(sanitize.MaxIdentWidth))
		left.stateWhy = sanitize.Line(again)
		if s.guest {
			// D§5.1: next to the title while the account is a guest
			// without a token.
			left.items = append(left.items, sanitize.Line("guest (new identity)"))
		}
		// N79, N93: N79's problem first, then the state's reason (a
		// waiting, signed out or disconnected server's, B1, B7 of slice
		// M2.4d), then N93's error until the next connection starts (B8;
		// slice M2.4e2, B5).
		why := cmp.Or(s.problem, m.stateReason(*s), s.lastErr)
		left.reason = sanitize.Line(why)
		if m.waiting(*s) {
			// B1: after the reason, while there is a wait to cut short.
			left.tail = sanitize.Line("Ctrl+T now")
		}
	}
	if n := m.notice; n != nil {
		// In place of the state and the server's name (the M2.2h3
		// mockup); the reason waits.
		left.items, left.reason, left.tail, left.stateWhy, left.itemSt, left.cut = []sanitize.Safe{n.text}, sanitize.Safe{}, sanitize.Safe{}, sanitize.Safe{}, n.st, true
		left.short = n.short
	} else if m.heldHint(top) {
		// N120, B9 (slice M2.4b): why the room is not read, in the
		// notice's place, while heldHint says so; a notice takes it.
		// Its short form under 60 columns, or where the long one
		// does not fit (fitStatus, once the pause's width is known).
		text := "unread messages above are not loaded" + g.sep + "/read marks this room read"
		if w < 60 {
			text = heldShortHint(g).String()
		}
		left.items, left.reason, left.tail, left.stateWhy, left.itemSt = []sanitize.Safe{sanitize.Line(text)}, sanitize.Safe{}, sanitize.Safe{}, sanitize.Safe{}, stWarn
		left.cut, left.held = true, true
	}
	if n := m.barNote(top); n != nil && len(left.items) > 0 {
		// B6, B7: under a notice or the held hint it waits, and comes
		// back after them within its minute.
		left.note = n.text
		left.noteEnd = stateText(*m.current()) != client.Live.String()
	}
	// The pause (the M2.2h3 mockup's decision 7A): after the state and the
	// name, never dropped before them; a notice is cut first.
	// With dnd before it (slice M2.2h5, decision 6A), and the outbox's
	// count before both (slice M2.3b2, decision 3A).
	left.paused = m.countLine()
	if q := m.quietText(); q != "" {
		if len(left.paused) > 0 {
			left.paused = append(left.paused, glyph(g.sep, stFaint))
		}
		left.paused = append(left.paused, glyph(q, stWarn))
	}
	return left
}

// statusHints is the key hint on the right of the status bar, in its
// forms longest first (the first that fits is drawn), and its style: the
// hints of the mode on top, or in their place the menu's, the away hint
// or a warning. On the welcome screen, only "Ctrl+C quits". With note,
// the hints for the status bar's notice without a room (slice M2.4e2,
// B8), which these others win over.
func (m *Shell) statusHints(top mode, note bool) ([]string, style) {
	g := m.glyphs()
	if m.welcome {
		return []string{"Ctrl+C quits"}, stFaint
	}
	hints := m.modeHints(top, note)
	if m.menu != nil {
		hints = []string{"Esc back"}
	}
	hintSt := stFaint
	if more := m.moreOnStatus(top, note); more != "" {
		// The compact layout has no rule to carry the count of the
		// draft's rows out of view: it takes the key hint's place.
		hints, hintSt = []string{more}, stWarn
	}
	if a := m.away(); a != "" {
		// Not attended (the M2.2f mockup's decision 3A), in every mode.
		hints, hintSt = []string{a + g.sep + "not marking read" + g.sep + "any key", a + g.sep + "any key", a}, stWarn
	}
	switch {
	case m.lfHint && top == modeInput && m.menu == nil && !m.compShown():
		// The popup's keys come first while it is shown (B13).
		// A lone \n made a line break (docs/DESIGN.md §8.3; decision 3A).
		hints, hintSt = []string{"Return made a new line? /set return lf", "/set return lf"}, stWarn
	case top == modeInput && m.menu == nil && m.outAttention() && !m.compShown():
		// A post of this room failed or has no reply for 30 s: Up
		// reaches it first (the M2.3b2 mockup's decision 2B).
		hints, hintSt = []string{g.up + "retry or discard"}, stWarn
	}
	return hints, hintSt
}

// modeHints is the key hint of mode top, longest first; with note, the
// hint of the status bar's notice (slice M2.4e2, B8) where top has one.
// INSERT's, SELECT's and ROOMS' own keys come with the mouse's hint first
// (withMouse, slice M2.4g).
func (m *Shell) modeHints(top mode, note bool) []string {
	g := m.glyphs()
	rooms := len(m.order) > 0
	switch top {
	case modeSwitch:
		if m.picking() {
			return []string{"Enter move" + g.sep + "Esc close"} // M3.5a4
		}
		return []string{"Enter go" + g.sep + "Esc close"}
	case modeHistory:
		// B9, as the switcher's (slice M2.3e).
		return []string{"Enter use" + g.sep + "Esc close"}
	case modeSelection:
		return m.selectionHints(g, rooms, note)
	case modeRooms:
		return m.roomsHints(g, note)
	case modeHelp:
		switch {
		case m.filtering:
			return []string{"Enter keep" + g.sep + "Esc clear"}
		case len(m.filter) > 0:
			return []string{"Esc clear" + g.sep + "q close"}
		}
		return []string{"Esc close"}
	case modePrefs:
		return []string{"p pause" + g.sep + "Esc close", "Esc close"}
	case modeServer:
		// B3's text, with one server too (the code and spec reviews' C3,
		// P2).
		return []string{"Tab next server" + g.sep + "Esc close", "Esc close"}
	case modeView:
		return []string{"q close"} // slice M2.4f2, B9
	case modeReact:
		return m.reactHints(g)
	}
	if top == modeInput && m.compShown() {
		// The completion popup (slice M3.1c1, B13): the badge stays INSERT;
		// the hint wins over a notice's.
		return []string{g.up[:len(g.up)-1] + g.down[:len(g.down)-1] + " move" + g.sep + "Enter choose" + g.sep + "Esc close"}
	}
	if top == modeInput && m.editing() {
		// M3.5a2, B4: in place of INSERT's hint.
		return []string{"Enter save" + g.sep + "Esc cancel", "Esc cancel"}
	}
	if top == modeInput && m.titling() {
		return []string{"Enter create" + g.sep + "Esc cancel", "Esc cancel"} // M3.7a2, B4
	}
	if top == modeInput && m.replying() {
		// M3.4a1, B8: in place of INSERT's hint.
		return []string{"Enter send" + g.sep + "Esc cancel", "Esc cancel"}
	}
	if note {
		// B8: F3 opens the log anywhere.
		return []string{"F3 log" + g.sep + "Esc select", "F3 log"}
	}
	if rooms {
		return m.withMouse([]string{"Esc select" + g.sep + "Ctrl+K rooms"})
	}
	return m.withMouse([]string{"Esc select" + g.sep + "Ctrl+C quits"})
}

// withMouse is a mode's hints, longest first, with a longer form first:
// the longest with the mouse's hint after it (slice M2.4g, B5), so that a
// narrow bar drops it first. INSERT, SELECT and ROOMS have it on their
// own keys; a notice's, a selected row's and the warnings in their place
// do not.
func (m *Shell) withMouse(hints []string) []string {
	return append([]string{hints[0] + m.mouseHint()}, hints...)
}

// selectionHints is the selection mode's key hint, longest first; with
// note, the status bar notice's (slice M2.4e2, B8), which a selected
// row's R and outbox keys win over.
func (m *Shell) selectionHints(g glyphs, rooms, note bool) []string {
	// selRetry before selOut, in the old order: both sync the pane's rows.
	retry := m.selRetry()
	if o := m.selOut(); o != nil {
		// An outbox row: its keys (the M2.3b2 mockup's decision 2B).
		return []string{o.keys, o.short}
	}
	if retry {
		// The M2.2e mockup: R first while a row that offers it is
		// selected.
		return []string{"R retry" + g.sep + "j/k move" + g.sep + "i back", "R retry" + g.sep + "i back", "R retry"}
	}
	var forms []string
	if note {
		forms = []string{"S log" + g.sep + "i type", "S log"}
	} else {
		// The M2.2d mockup's hints, longest first.
		// ← rooms came with the sidebar cursor (M2.2d4); under 60
		// columns ← opens the switcher, so the hint stands there too.
		// Without rooms ← does nothing, and the hint goes (the code
		// review).
		left := ""
		if rooms {
			left = g.left + " rooms" + g.sep
		}
		forms = m.withMouse([]string{
			"j/k move" + g.sep + "g/G ends" + g.sep + "Space/b page" + g.sep + left + "? help" + g.sep + "i back",
			"j/k move" + g.sep + left + "? help" + g.sep + "i back",
			"? help" + g.sep + "i back",
		})
	}
	// M3.4a2, B8: `Enter unfold` or `Enter fold` on a message that folds,
	// before `r reply`: the narrower forms drop it first, but after
	// `+ react`.
	fold := m.foldHint()
	// M3.6a2, C15: `+ react` after `r reply`, on a message `+` opens the
	// picker on, while the server lists reactions.
	keys, react := "", m.selReactHint()
	if m.selReplyable() {
		keys = "r reply"
	}
	reply := keys
	if react {
		if keys != "" {
			keys += g.sep
		}
		keys += "+ react"
	}
	if keys == "" {
		if fold == "" {
			return forms
		}
		var out []string
		for _, f := range forms {
			out = append(out, fold+g.sep+f)
		}
		return append(out, forms...)
	}
	// M3.4a1, B8: `r reply` first on a message that takes it, in front of
	// each form; the shortest form follows once more without it, so that
	// the narrowest bar drops it last.
	var out []string
	add := func(ks string) {
		for _, f := range forms {
			out = append(out, ks+g.sep+f)
		}
	}
	// M3.6a2: a narrower bar drops `+ react` before the fold hint and
	// `r reply`; it still comes before the movement hints.
	without := react && reply != ""
	if fold != "" {
		add(fold + g.sep + keys)
		if without {
			add(fold + g.sep + reply)
		}
	}
	add(keys)
	if without {
		add(reply)
	}
	return append(out, forms[len(forms)-1])
}

// roomsHints is the ROOMS mode's key hint: the M2.2d4 mockup's hints,
// longest first; m where the cursor's server takes mutes (slice M2.2h3).
// With note, while the cursor is on a row of the notice's server, the
// notice's (slice M2.4e2, B8): on another server's row S would open that
// server's panel.
func (m *Shell) roomsHints(g glyphs, note bool) []string {
	if note && m.cursor.srv == m.currentIndex() {
		if m.cursorHead {
			return []string{"S log" + g.sep + "i back", "S log"}
		}
		return []string{"S log" + g.sep + "Enter go", "S log"}
	}
	mute := ""
	if c := m.cursor; c.srv >= 0 && c.srv < len(m.servers) && m.servers[c.srv].mutes() {
		mute = "m mute" + g.sep
		if m.cursorHead {
			// On a heading (slice M2.2h5).
			mute = "s status" + g.sep
		}
	}
	goHint := "Enter go" + g.sep
	if m.cursorHead {
		goHint = ""
	}
	return m.withMouse([]string{
		"j/k move" + g.sep + goHint + mute + g.right + " messages" + g.sep + "? help" + g.sep + "i back",
		"j/k move" + g.sep + goHint + mute + "i back",
		mute + "i back",
		"i back",
	})
}

// fitStatus fits the badge, the left's parts and a hint into width w:
// the held hint, or a notice that has one, takes its short form where the
// long one is wider than the room the pause leaves, and a notice or the
// held hint is cut to that room; the longest hint that fits is drawn, and where none fits while
// the hint is a warning or the mode is selection, the held hint takes its
// short form and the hints are tried again; then the items are dropped from the right until
// they fit. The pause follows them where it fits, and the reason comes
// last, cut to the room left; the tail after it (`Ctrl+T now`, slice
// M2.4d) is dropped before the reason is cut. The reason of
// `reconnected` (slice M2.4d) goes in parentheses after the state, cut
// to the room the items and the pause leave, or left out. The hint is
// drawn only where these reasons and the tail fit whole beside it. A
// notice without a room (slice M2.4e2, B6) is cut first and dropped first,
// before the reason, the tail and the pause: it gets the room they and
// the hint leave, and the hint is drawn only where it leaves the notice
// minReason cells (or the notice whole); ok reports whether the notice,
// if any, was drawn.
func (m *Shell) fitStatus(w int, top mode, badge seg, left statusParts, hints []string, hintSt style) (l line, ok bool) {
	g := m.glyphs()
	items := left.items
	sepW := sanitize.Line(g.sep).Width()
	pausedW := 0
	if len(left.paused) > 0 {
		pausedW = sepW + left.paused.width()
	}
	if left.cut {
		room := w - badge.text.Width() - 1 - pausedW
		if left.held && items[0].Width() > room {
			items[0] = heldShortHint(g)
		}
		if left.short.Width() > 0 && items[0].Width() > room {
			items[0] = left.short
		}
		if items[0].Width() > room {
			items[0] = sanitize.Fit(items[0], max(room, 0))
		}
	}
	var hint string
	need := func(n int, withHint bool) int {
		t := badge.text.Width() + pausedW
		for i, it := range items[:n] {
			t += it.Width()
			if i == 0 {
				t++
			} else {
				t += sepW
			}
		}
		if withHint {
			t += 2 + sanitize.Line(hint).Width()
		}
		return t
	}
	noteMin := 0
	if left.note.Width() > 0 {
		noteMin = sepW + min(minReason, left.note.Width())
	}
	n, withHint := len(items), false
	fitHint := func() {
		for _, h := range hints {
			hint = h
			if need(n, true)+parenWidth(left.stateWhy)+reasonWidth(left.reason, sepW)+reasonWidth(left.tail, sepW)+noteMin <= w {
				withHint = true
				break
			}
		}
	}
	fitHint()
	if more := m.moreOnStatus(top, note0(left)); !withHint && more != "" && len(hints) == 1 && hints[0] == more &&
		left.reason.Width() == 0 && left.tail.Width() == 0 && left.stateWhy.Width() == 0 {
		// The draft's count (compact layout) is worth more than the
		// name and the guest mark: they go from the right until it fits
		// beside the state and the badge. Never a reason or `Ctrl+T
		// now`, which go with the name: with one of them the count is
		// the key hint, and gives way.
		hint = more
		for k := len(items) - 1; k >= 1; k-- {
			if need(k, true) <= w {
				n, withHint = k, true
				break
			}
		}
	}
	if left.held && !withHint && (hintSt == stWarn || top == modeSelection) && items[0].Width() > heldShortHint(g).Width() {
		// A warning, or the selected row's keys, is worth more than the
		// held hint's long form: the short one leaves it room (K1 of PR
		// #206's code review).
		items[0] = heldShortHint(g)
		fitHint()
	}
	for n > 0 && need(n, false) > w {
		n--
	}
	if why := left.stateWhy; why.Width() > 0 && n == len(items) {
		// B5: the reason after `reconnected 14:02`, cut to the room the
		// items and the pause leave, or left out: never the title. One
		// narrower than minReason is drawn when it fits whole.
		if room := w - need(n, false) - len(" ()"); room >= min(minReason, why.Width()) {
			items = slices.Clone(items)
			items[0] = sanitize.Line(items[0].String() + " (" + sanitize.Fit(why, min(room, why.Width())).String() + ")")
		}
	}
	l = line{badge}
	for i, it := range items[:n] {
		if i == 0 {
			l = append(l, glyph(" ", stPlain))
		} else {
			l = append(l, glyph(g.sep, stFaint))
		}
		l = append(l, sp(it, left.itemSt))
	}
	afterItems := len(l)
	whole := n == len(items) // nothing the notice goes before was dropped or cut
	if len(left.paused) > 0 {
		if l.width()+pausedW <= w {
			sep := glyph(g.sep, stFaint)
			if len(l) == 1 {
				sep = glyph(" ", stPlain)
			}
			l = append(append(l, sep), left.paused...)
		} else {
			whole = false
		}
	}
	// The reason comes last, cut to the room left: it can be long (a path),
	// and must not push the state and the name out. `Ctrl+T now` after
	// it goes first, before the reason is cut (B3).
	if n == len(items) {
		tail := left.tail
		if l.width()+reasonWidth(left.reason, sepW)+reasonWidth(tail, sepW) > w {
			tail = sanitize.Safe{}
			whole = whole && left.tail.Width() == 0
		}
		if room := w - l.width() - sepW; left.reason.Width() > 0 && room >= min(minReason, left.reason.Width()) {
			l = append(l, glyph(g.sep, stFaint), sp(sanitize.Fit(left.reason, min(room, left.reason.Width())), stPlain))
			whole = whole && room >= left.reason.Width()
		} else if left.reason.Width() > 0 {
			whole = false
		}
		if tail.Width() > 0 {
			l = append(l, glyph(g.sep, stFaint), sp(tail, stFaint))
		}
	}
	ok = left.note.Width() == 0
	if !ok && whole {
		room := w - l.width() - sepW
		if withHint {
			room -= 2 + sanitize.Line(hint).Width()
		}
		if room >= min(minReason, left.note.Width()) {
			note := line{glyph(g.sep, stFaint), sp(sanitize.Fit(left.note, min(room, left.note.Width())), stNoticeText)}
			if left.noteEnd {
				l = append(l, note...)
			} else {
				l = append(l[:afterItems:afterItems], append(note, l[afterItems:]...)...)
			}
			ok = true
		}
	}
	if withHint {
		gap := w - l.width() - sanitize.Line(hint).Width()
		l = append(l, glyph(strings.Repeat(" ", max(gap, 1)), stPlain), glyph(hint, hintSt))
	}
	return l.fit(w), ok
}

// heldHint reports whether the status bar says why the room in view is
// not read (N120, B9): it is held back with its newest message drawn, in
// the input or selection mode with no menu open (an overlay or a menu has
// hints of its own), a current server, and the terminal attended: away and idle take its place. So does the server's
// state while it is not live: the hint would hide the state, the name and
// the reason for as long as the room stays held (the interim answer,
// docs/BACKLOG.md "The held hint while not connected"); and
// `reconnected` for its minute (B12 of slice M2.4d).
func (m *Shell) heldHint(top mode) bool {
	s := m.current()
	// N120: and not during the `reconnected` minute (B12 of slice M2.4d).
	return (top == modeInput || top == modeSelection) && m.menu == nil &&
		m.away() == "" && s != nil && stateText(*s) == client.Live.String() && !m.reconnected(*s) &&
		m.heldInView()
}

// askStatus is the status bar while a question is open (option A, agreed
// 2026-12-09, in place of the M2.3c mockup's row over the input): the
// badge of the mode below, the question in place of everything else on
// the left (the state, the name, the count, the pause), bold in the
// warning color, and its keys on the right. What does not fit goes in
// this order: the keys (the question ends with y/N), the question's long
// form for its short one (`, 1 may still post`, `21 lines`), then the
// badge. A notice meanwhile (a paste left out), or else the away hint
// (the M2.2f mockup's decision 3A, in every mode), takes the keys' place
// and is worth more than them: the short question is tried with it
// before it goes. A short form that is not whole even without the badge is
// cut at its end, but one that can be made narrower (confirmState.narrow)
// is made to fit.
func (m *Shell) askStatus(w int, badge seg) line {
	g := m.glyphs()
	c := m.confirm
	short := c.short
	if short == "" {
		short = c.question
	}
	var says []seg // in place of the keys: a notice, or the away hint, longest first
	if n := m.notice; n != nil {
		says = []seg{sp(n.text, n.st)}
	} else if a := m.away(); a != "" {
		for _, h := range []string{a + g.sep + "not marking read" + g.sep + "any key", a + g.sep + "any key", a} {
			says = append(says, glyph(h, stWarn))
		}
	}
	type try struct {
		q     string
		right *seg
	}
	var tries []try
	if len(says) == 0 {
		keys := glyph("y yes"+g.sep+"n no", stFaint)
		tries = []try{{c.question, &keys}, {c.question, nil}, {short, nil}}
	} else {
		for _, q := range []string{c.question, short} {
			for i := range says {
				tries = append(tries, try{q, &says[i]})
			}
		}
		tries = append(tries, try{c.question, nil}, try{short, nil})
	}
	for _, t := range tries {
		l := line{badge, glyph(" ", stPlain), glyph(t.q, stAsk)}
		if t.right == nil {
			if l.width() <= w {
				return l.fit(w)
			}
			continue
		}
		if gap := w - l.width() - t.right.text.Width(); gap >= 2 {
			return append(l, glyph(strings.Repeat(" ", gap), stPlain), *t.right).fit(w)
		}
	}
	pad := glyph(" ", stPlain)
	if room := w - pad.text.Width(); c.narrow != nil && sanitize.StringWidth(short) > room {
		short = c.narrow(room)
	}
	return line{pad, glyph(short, stAsk)}.fit(w)
}

// minReason is the fewest cells worth showing of a reason cut to fit the
// status bar; a narrower reason is drawn when it fits whole.
const minReason = 12

// parenWidth is the width a reason in parentheses adds after the state,
// ` (` and `)` included.
func parenWidth(r sanitize.Safe) int {
	if r.Width() == 0 {
		return 0
	}
	return 3 + r.Width()
}

// reasonWidth is the width the reason adds to the status bar, separator
// included.
func reasonWidth(r sanitize.Safe, sepW int) int {
	if r.Width() == 0 {
		return 0
	}
	return sepW + r.Width()
}

// stateText is a server's connection state in words; the reason for "not
// connected" is the status bar's last item.
func stateText(s server) string {
	switch {
	case s.problem != "" || s.askInsecure:
		return "not connected"
	case s.signedOut:
		return "signed out"
	case s.session == nil || s.state == client.Idle:
		// Before the session's first state: it is about to connect.
		return client.Connecting.String()
	}
	return s.state.String()
}

// moreOnStatus is the count of the draft's rows out of view
// (`↑ 2 more · ↓ 1 more`, inputMore) for the status bar's right side in the
// compact layout, where the rule that shows it is gone; "" elsewhere, with
// all rows in view, or where a hint of more weight stands: a menu's, the
// completion popup's, a notice's. The away hint, a failed post's and a
// line-feed warning come after it in statusHints and win over it.
func (m *Shell) moreOnStatus(top mode, note bool) string {
	if !m.compact() || m.welcome || m.menu != nil || m.compShown() || note {
		return ""
	}
	switch top {
	case modeInput, modeSelection, modeRooms:
		return strings.TrimSpace(m.inputMore(m.width, m.height))
	}
	return ""
}

// note0 reports whether the status bar has a notice without a room, for
// moreOnStatus.
func note0(left statusParts) bool { return left.note.Width() > 0 }
