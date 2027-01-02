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
// (§8.1). The outbox's count is with the pause (slice M2.3a); who types
// comes last on the left, in what the rest leaves (slice M3.9b1,
// typing.go). While a question is open, askStatus draws it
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
	if top == modeInput && m.slash != nil {
		badgeText = "COMMANDS" // M4.1a2, B17
	}
	if m.msgMenu != nil || m.members.menu != nil {
		badgeText = "MENU" // M4.1e2, B14; M4.4a2, B7
	}
	badge := glyph(" "+badgeText+" ", badgeStyle(top))
	if m.asking() {
		return m.askStatus(w, badge)
	}
	if m.boxInBar() {
		return m.refusalStatus(w, badge) // a notice waits under it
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
		left.typing = nil // B10: not beside a bar that dropped a notice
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
	case modePrefs, modeServer, modeView, modeMembers:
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
	// narrow is a notice's text for a room (barNotice).
	narrow func(room int) sanitize.Safe
	reason sanitize.Safe // why the server is not connected (N79, B8)
	tail   sanitize.Safe // after the reason: `Ctrl+T now` (B1)
	// stateWhy is drawn in parentheses after the state: the reason of
	// `reconnected 14:02` (B5).
	stateWhy sanitize.Safe
	paused   line // the outbox's count, dnd and the pause
	// note is the server's notice without a room (slice M2.4e2, B6),
	// after the name and guest mark, or with noteEnd after the reason
	// and the tail, while the server is not live.
	note    sanitize.Safe
	noteEnd bool
	// typing is who types, in its forms longest first (slice M3.9b1).
	typing []sanitize.Safe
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
// in its place.
func (m *Shell) statusLeft(w int, top mode) statusParts {
	g := m.glyphs()
	left := statusParts{itemSt: stPlain}
	if m.welcome {
		left.items = []sanitize.Safe{sanitize.Line("no servers")}
		if n := m.notice; n != nil {
			// In its place.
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
		left.short, left.narrow = n.short, n.narrow
	} else if m.test.state != testNone {
		// M4.5b, B4, B6: the test's countdown or result, where a notice
		// would stand, under one.
		text, short, st := m.testLine()
		left.items, left.reason, left.tail, left.stateWhy, left.itemSt, left.cut = []sanitize.Safe{text}, sanitize.Safe{}, sanitize.Safe{}, sanitize.Safe{}, st, true
		left.short = short
	} else if m.roomAsk != nil {
		// M3.10j2, B4: where a notice would stand, for as long as the ask.
		left.items, left.reason, left.tail, left.stateWhy, left.itemSt, left.cut = []sanitize.Safe{m.askText()}, sanitize.Safe{}, sanitize.Safe{}, sanitize.Safe{}, stPlain, true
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
	left.typing = m.typingForms()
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
	if m.boxShows() {
		return []string{"Enter ok"}, stWarn
	}
	hints := m.modeHints(top, note)
	if m.menu != nil {
		hints = []string{"Esc back"}
	}
	if m.msgMenu != nil || m.members.menu != nil {
		// M4.1e2, B14; M4.4a2, B7.
		arrows := g.up[:len(g.up)-1] + g.down[:len(g.down)-1]
		hints = []string{arrows + " move" + g.sep + "Enter" + g.sep + "Esc", "Esc"}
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
	case top == modeInput && m.menu == nil && m.outAttention() && !m.compShown() && m.slash == nil:
		// A post of this room failed or has no reply for 30 s: Up
		// reaches it first (the M2.3b2 mockup's decision 2B).
		words := "retry or discard"
		if m.reading() && !m.outRetryable() {
			words = "discard" // M3.10i B12: a retry reads the room there
		}
		hints, hintSt = []string{g.up + words}, stWarn
	}
	return hints, hintSt
}

// modeHints is the key hint of mode top, longest first; with note, the
// hint of the status bar's notice (slice M2.4e2, B8) where top has one.
// WRITE's, MESSAGES's and ROOMS' own keys come with the mouse's hint first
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
		if m.links != nil {
			return m.linkHints(g) // slice M3.10a2, B14
		}
		return m.viewHints(g) // slices M2.4f2, B9 and M3.12e1, B8
	case modeReact:
		return m.reactHints(g)
	case modeMembers:
		return m.membersHints() // M4.4a3, B10
	}
	if top == modeInput && m.compShown() {
		// The completion popup (slice M3.1c1, B13): the badge stays WRITE;
		// the hint wins over a notice's.
		enter := "Enter choose"
		if m.compRuns() {
			enter = "Enter run" // M4.1a2, B18
		}
		return []string{g.up[:len(g.up)-1] + g.down[:len(g.down)-1] + " move" + g.sep + enter + g.sep + "Esc close"}
	}
	if top == modeInput && m.slash != nil {
		return []string{"Enter run" + g.sep + "Esc cancel", "Esc cancel"} // M4.1a2, B17
	}
	if top == modeInput && m.editing() {
		// M3.5a2, B4: in place of WRITE's hint.
		return []string{"Enter save" + g.sep + "Esc cancel", "Esc cancel"}
	}
	if top == modeInput && m.titling() {
		return []string{"Enter create" + g.sep + "Esc cancel", "Esc cancel"} // M3.7a2, B4
	}
	if top == modeInput && m.replying() {
		// M3.4a1, B8: in place of WRITE's hint.
		return []string{"Enter send" + g.sep + "Esc cancel", "Esc cancel"}
	}
	if note {
		// B8: F3 opens the log anywhere.
		return []string{"F3 log" + g.sep + "Esc messages", "F3 log"}
	}
	if rooms {
		// M4.1a1, B16: a bar too narrow for both keeps the first.
		full := "Esc messages" + g.sep + "Ctrl+O rooms"
		hints := []string{full, "Esc messages"}
		if len(m.draft) == 0 && m.notice == nil && m.test.state == testNone && !note && len(m.typingForms()) == 0 {
			// M4.1a2, B19: `/` only types otherwise; beside a notice, and
			// while someone in the room in view is typing, whose name it
			// could shorten or push out, the hints are as without it.
			hints = append([]string{full + g.sep + "/ commands"}, hints...)
		}
		return m.withMouse(hints)
	}
	return m.withMouse([]string{"Esc messages" + g.sep + "Ctrl+C quits", "Esc messages"})
}

// withMouse is a mode's hints, longest first, with a longer form first:
// the longest with the mouse's hint after it (slice M2.4g, B5), so that a
// narrow bar drops it first. WRITE, MESSAGES and ROOMS have it on their
// own keys; a notice's, a selected row's and the warnings in their place
// do not.
func (m *Shell) withMouse(hints []string) []string {
	return append([]string{hints[0] + m.mouseHint()}, hints...)
}

// selectionHints is the selection mode's key hint, longest first; with
// note, the status bar notice's (slice M2.4e2, B8), which a selected
// row's retry and outbox keys win over. On a row the message menu opens on it
// names Enter (M4.1e2, B15).
func (m *Shell) selectionHints(g glyphs, rooms, note bool) []string {
	offers := m.offers() // syncs the pane's rows
	if o := m.selOut(); o != nil {
		// An outbox row (M4.1e4, B14), also in a room open to read
		// (M3.10k1, B15).
		return m.outHints(g, o)
	}
	named := namedHints(offers)
	if it := m.selItem(); it != nil && it.uploadGoes() {
		if it.write != nil {
			return dropFromRight(g, []string{"Enter actions", "d cancel"}) // M4.2a3, B6
		}
		return dropFromRight(g, []string{"Enter actions", "d discard"}) // M4.2a7, B10
	}
	if m.selRetry() {
		return dropFromRight(g, []string{"Enter retry", "j/k move", "i write"})
	}
	if m.selItem() != nil {
		return m.menuHints(g, rooms, note, named[actReply])
	}
	var forms []string
	if note {
		forms = []string{"F3 log" + g.sep + "i write", "F3 log"}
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
			"j/k move" + g.sep + "g/G ends" + g.sep + "Space/b page" + g.sep + left + "? help" + g.sep + "i write",
			"j/k move" + g.sep + left + "? help" + g.sep + "i write",
			"? help" + g.sep + "i write",
		})
	}
	return forms
}

// menuHints are the selection hints on a row the message menu opens on
// (M4.1e2, B15): a narrower bar drops the parts from the right, down to
// `Enter actions`. reply is `r reply` where the row takes it. With note,
// the notice's (M2.4e2, B8), which `F3 log` leads.
func (m *Shell) menuHints(g glyphs, rooms, note bool, reply string) []string {
	const enter = "Enter actions"
	if note {
		return []string{enter + g.sep + "F3 log" + g.sep + "i write", enter + g.sep + "F3 log", "F3 log"}
	}
	parts := []string{enter, "i write", "? help", "j/k move"}
	if rooms {
		parts = append(parts, g.left+" rooms")
	}
	if reply != "" {
		parts = append(parts, reply)
	}
	return m.withMouse(dropFromRight(g, parts))
}

// dropFromRight are the forms of a hint of parts, longest first: a narrower
// bar drops the parts from the right, down to the first.
func dropFromRight(g glyphs, parts []string) []string {
	var forms []string
	for n := len(parts); n > 0; n-- {
		forms = append(forms, strings.Join(parts[:n], g.sep))
	}
	return forms
}

// outHints are the selection hints on an unsent row (M4.1e4, B14): Enter,
// d, and e where it works.
func (m *Shell) outHints(g glyphs, o *outRow) []string {
	enter := "Enter actions"
	if m.retriesAtOnce(m.selItem()) {
		enter = "Enter retry"
		if w := o.does("R", "retry"); w != "retry" {
			enter += " " + w // the server's wait: `in 5s`
		}
	}
	parts := []string{enter, "d discard"}
	if o.edit {
		parts = append(parts, "e "+o.does("e", "edit"))
	}
	return dropFromRight(g, parts)
}

// roomsHints is the ROOMS mode's key hint: the M2.2d4 mockup's hints,
// longest first; m where the cursor's server takes mutes (slice M2.2h3).
// With note, while the cursor is on a row of the notice's server, the
// notice's (slice M2.4e2, B8): on another server's row F3 would open that
// server's panel.
func (m *Shell) roomsHints(g glyphs, note bool) []string {
	if note && m.cursor.srv == m.currentIndex() {
		if m.cursorHead {
			return []string{"F3 log" + g.sep + "i write", "F3 log"}
		}
		return []string{"F3 log" + g.sep + "Enter go", "F3 log"}
	}
	mute := ""
	if c := m.cursor; c.srv >= 0 && c.srv < len(m.servers) && m.servers[c.srv].mutes() && (m.cursorHead || !m.peeking(c)) {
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
		"j/k move" + g.sep + goHint + mute + g.right + " messages" + g.sep + "? help" + g.sep + "i write",
		"j/k move" + g.sep + goHint + mute + "i write",
		mute + "i write",
		"i write",
	})
}

// barKind is what a part of the status bar is, for the rules that are its
// own.
type barKind int

const (
	partItem   barKind = iota // the state, the name, the guest mark; or a notice or the held hint
	partWhy                   // the reason of `reconnected`, in parentheses after the state
	partPaused                // the outbox's count, dnd and the pause
	partReason                // why the server is not connected
	partTail                  // `Ctrl+T now`
	partNote                  // the notice without a room
)

// barSlot is where a part is drawn, left to right.
type barSlot int

const (
	slotItems barSlot = iota
	slotNote          // a notice without a room, after the items
	slotPaused
	slotReason
	slotTail
	slotNoteEnd // a notice without a room, after the reason and the tail
	slotCount
)

// barPart is a part of the left of the status bar.
type barPart struct {
	kind  barKind
	slot  barSlot
	text  sanitize.Safe
	line  line // partPaused's segments
	st    style
	lead  int // the cells it takes beside its own: its separator or parentheses
	width int
	least int // the narrowest it is cut to; width for one that is never cut
}

// barParts are the parts of left with items in place of its own, in the
// order they are kept (§8.1): a part later in the list is given up before
// one earlier. The pause's cells are held for it before the items take
// theirs, so it is not dropped before them.
func barParts(left statusParts, items []sanitize.Safe, sepW int) []barPart {
	var parts []barPart
	add := func(p barPart) {
		if p.width > 0 {
			parts = append(parts, p)
		}
	}
	whole := func(kind barKind, slot barSlot, text sanitize.Safe, st style, lead int) barPart {
		return barPart{kind: kind, slot: slot, text: text, st: st, lead: lead, width: text.Width(), least: text.Width()}
	}
	cut := func(kind barKind, slot barSlot, text sanitize.Safe, st style, lead int) barPart {
		p := whole(kind, slot, text, st, lead)
		p.least = min(minReason, p.width)
		return p
	}
	for i, it := range items {
		lead := sepW
		if i == 0 {
			lead = 1
		}
		// Kept also when empty (a cut to nothing): it takes its cell.
		parts = append(parts, whole(partItem, slotItems, it, left.itemSt, lead))
	}
	add(cut(partWhy, slotItems, left.stateWhy, left.itemSt, len(" ()")))
	if len(left.paused) > 0 {
		w := left.paused.width()
		parts = append(parts, barPart{kind: partPaused, slot: slotPaused, line: left.paused, lead: sepW, width: w, least: w})
	}
	add(cut(partReason, slotReason, left.reason, stPlain, sepW))
	add(whole(partTail, slotTail, left.tail, stFaint, sepW))
	noteAt := slotNote
	if left.noteEnd {
		noteAt = slotNoteEnd
	}
	add(cut(partNote, noteAt, left.note, stNoticeText, sepW))
	return parts
}

// barHint is a form of the status bar's hint, and how many of the left's
// items, from the last, it may push out to be drawn (M4.1e1, B4).
type barHint struct {
	text string
	push int
}

func (h barHint) width() int { return sanitize.Line(h.text).Width() }

// barHints are hints with what each may push out. The count of the draft's
// rows out of view (compact layout) is worth more than the name and the
// guest mark: all but the state, but never with a reason or `Ctrl+T now`,
// which go with the name: with one of them the count is the key hint, and
// gives way. On a picture in the view, where the server is fine
// (serverFine), the forms that name the move and Enter (pictureNames;
// M3.12e2, B17) may push out the guest mark, the name and then `live`.
// In the member list, likewise, its keys may push out the guest mark and
// the name, but not `Esc close` alone (M4.4a3, B10), nor what stands in
// the keys' place while you are idle or away.
func (m *Shell) barHints(top mode, left statusParts, hints []string) []barHint {
	out := make([]barHint, len(hints))
	for i, h := range hints {
		out[i].text = h
	}
	more := m.moreOnStatus(top, note0(left))
	if more != "" && len(hints) == 1 && hints[0] == more && left.reason.Width() == 0 && left.tail.Width() == 0 && left.stateWhy.Width() == 0 {
		out[0].push = len(left.items) - 1
	}
	if serverFine(left) {
		for i := range m.pictureNames(top, hints) {
			out[i].push = len(left.items)
		}
	}
	if top == modeMembers && serverFine(left) && slices.Equal(hints, m.membersHints()) {
		for i := range len(out) - 1 {
			out[i].push = len(left.items) - 1
		}
	}
	return out
}

// barFit is what fitStatus chose to draw: the hint, when with, and at most
// items of the left's items, among parts.
type barFit struct {
	parts []barPart
	hint  barHint
	with  bool
	items int
}

// barRoom is what fitStatus fits into: the width, the badge's cells, the
// separator's, and the pause's with no separator (0 with no pause).
type barRoom struct {
	w, badge, sep, paused int
}

// held is the cells the pause takes beside its separator.
func (r barRoom) held() int {
	if r.paused == 0 {
		return 0
	}
	return r.sep + r.paused
}

// fitStatus fits the badge, the left's parts (barParts) and a hint into
// width w. The held hint, or a notice that has one, takes its short form
// where the long one is wider than the room the pause leaves, a notice
// that can be made narrower is (barNotice.narrow), with no hint beside
// it, and a notice or the held hint is cut to that room (cutNotice). Then
// the hint and the items are picked (pickHint), and the parts placed
// (placeStatus). ok reports whether the notice without a room, if any, was
// drawn.
func (m *Shell) fitStatus(w int, top mode, badge seg, left statusParts, hints []string, hintSt style) (l line, ok bool) {
	g := m.glyphs()
	room := barRoom{w: w, badge: badge.text.Width(), sep: sanitize.Line(g.sep).Width()}
	if len(left.paused) > 0 {
		room.paused = left.paused.width()
	}
	items, alone := cutNotice(g, w-room.badge-1-room.held(), left)
	if alone {
		hints = nil
	}
	fit := m.pickHint(room, left, items, m.barHints(top, left, hints))
	if left.held && !fit.with && (hintSt == stWarn || top == modeSelection) && items[0].Width() > heldShortHint(g).Width() {
		// A warning, or the selected row's keys, is worth more than the
		// held hint's long form: the short one leaves it room (K1 of PR
		// #206's code review).
		items[0] = heldShortHint(g)
		fit.parts = barParts(left, items, room.sep)
		fit.hint, fit.with = wholeHint(room, fit.parts, m.barHints(top, left, hints))
	}
	return m.placeStatus(room, badge, left, items, fit, hintSt)
}

// cutNotice is the left's items, a notice or the held hint among them
// fitted to n cells; alone: the notice takes no hint beside it.
func cutNotice(g glyphs, n int, left statusParts) (items []sanitize.Safe, alone bool) {
	items = slices.Clone(left.items)
	if !left.cut {
		return items, false
	}
	if left.held && items[0].Width() > n {
		items[0] = heldShortHint(g)
	}
	if left.short.Width() > 0 && items[0].Width() > n {
		items[0] = left.short
	}
	if left.narrow != nil && items[0].Width() > n {
		items[0] = left.narrow(n)
		// The hint gives way to a notice that is not whole, also where its
		// narrower form leaves room.
		alone = true
	}
	if items[0].Width() > n {
		items[0] = sanitize.Fit(items[0], max(n, 0))
	}
	return items, alone
}

// wholeHint is the longest of hints that leaves every part whole (a notice
// without a room: its least); ok false where none does.
func wholeHint(r barRoom, parts []barPart, hints []barHint) (barHint, bool) {
	need := r.badge
	for _, p := range parts {
		if p.kind == partNote {
			need += p.lead + p.least
		} else {
			need += p.lead + p.width
		}
	}
	for _, h := range hints {
		if need+2+h.width() <= r.w {
			return h, true
		}
	}
	return barHint{}, false
}

// pickHint picks the hint and how many items are drawn: the longest hint
// that leaves every part whole; where none does, or it is narrower than the
// shortest one that may push items out, the most items with which such a
// hint fits, and the longest that does.
func (m *Shell) pickHint(r barRoom, left statusParts, items []sanitize.Safe, hints []barHint) barFit {
	fit := barFit{parts: barParts(left, items, r.sep), items: len(items)}
	fit.hint, fit.with = wholeHint(r, fit.parts, hints)
	push, shortest := 0, 0
	for _, h := range hints {
		if h.push > 0 {
			push, shortest = h.push, h.width()
		}
	}
	if fit.with && fit.hint.width() >= shortest {
		return fit
	}
	for k := len(items) - 1; k >= len(items)-push; k-- {
		need := r.badge + 2
		for _, p := range fit.parts[:k] {
			need += p.lead + p.width
		}
		if r.paused > 0 {
			lead := r.sep
			if k == 0 {
				lead = 1
			}
			need += lead + r.paused
		}
		for _, h := range hints {
			if h.push >= len(items)-k && need+h.width() <= r.w {
				fit.hint, fit.with, fit.items = h, true, k
				return fit
			}
		}
	}
	return fit
}

// barDrawing is the status bar as placeStatus builds it.
type barDrawing struct {
	slots [slotCount]line
	used  int
	// whole: nothing the notice goes before was dropped or cut; itemsGone:
	// an item was dropped, so what follows the items goes too; reasonShort:
	// the reason was cut or left out, so the tail goes; trimmed: a part was
	// dropped, cut or took its short form; noted: the notice was drawn.
	whole, itemsGone, reasonShort, trimmed, noted bool
}

// placeStatus places the parts in the order they are kept: items are
// dropped from the right until they fit, the reason of `reconnected` (slice
// M2.4d) and the reason are cut to the room left or left out, `Ctrl+T now`
// is dropped before the reason is cut, and a notice without a room (slice
// M2.4e2, B6) is cut first and dropped first: it is drawn only where
// nothing before it was dropped or cut, but the reason of `reconnected`.
// Who types (slice M3.9b1, B10) is placed after all of them, in the room
// they and the hint leave, and only where none was dropped, cut or took its
// short form: it changes nothing of the rest.
func (m *Shell) placeStatus(r barRoom, badge seg, left statusParts, items []sanitize.Safe, fit barFit, hintSt style) (line, bool) {
	g := m.glyphs()
	d := barDrawing{used: r.badge + r.held(), whole: true, noted: left.note.Width() == 0}
	for i, p := range fit.parts {
		d.place(g, r, i, p, fit)
	}
	l := line{badge}
	for _, s := range d.slots {
		l = append(l, s...)
	}
	if left.cut && len(items) > 0 {
		// The notice or the held hint: cut to the room, or short.
		was := items[0].String()
		d.trimmed = d.trimmed || was != left.items[0].String() || left.held && was == heldShortHint(g).String()
	}
	if len(left.typing) > 0 && !d.trimmed {
		l = appendTyping(g, l, r.w, left.typing, fit)
	}
	if fit.with {
		gap := r.w - l.width() - fit.hint.width()
		l = append(l, glyph(strings.Repeat(" ", max(gap, 1)), stPlain), glyph(fit.hint.text, hintSt))
	}
	return l.fit(r.w), d.noted
}

// drop records that part p was left out.
func (d *barDrawing) drop(p barPart) {
	// The reason of `reconnected` never costs the notice.
	d.whole = d.whole && p.kind == partWhy
	d.trimmed = true
	d.reasonShort = d.reasonShort || p.kind == partReason
}

// gone reports part p, the i-th, left out whatever its room: for what went
// before it.
func (d *barDrawing) gone(i int, p barPart, r barRoom, fit barFit) bool {
	switch p.kind {
	case partItem:
		if d.itemsGone || i >= fit.items || d.used+p.lead+p.width > r.w {
			d.itemsGone, d.whole, d.trimmed = true, false, true
			return true
		}
	case partPaused:
		d.used -= r.held() // held for it until now
	case partWhy, partReason:
		if d.itemsGone {
			d.trimmed = true
			return true
		}
	case partTail:
		if d.itemsGone || d.reasonShort {
			d.whole, d.trimmed = false, true
			return true
		}
	case partNote:
		if !d.whole {
			d.trimmed = true
			return true
		}
		if fit.with {
			d.used += 2 + fit.hint.width()
		}
	}
	return false
}

// place draws part p, the i-th, if it has room.
func (d *barDrawing) place(g glyphs, r barRoom, i int, p barPart, fit barFit) {
	if d.gone(i, p, r, fit) {
		return
	}
	room := r.w - d.used - p.lead
	if room < p.least {
		d.drop(p)
		return
	}
	text := p.text
	if p.kind == partWhy || p.kind == partReason || p.kind == partNote {
		text = sanitize.Fit(text, min(room, p.width))
		d.trimmed = d.trimmed || room < p.width
		if p.kind == partReason && room < p.width {
			d.whole, d.reasonShort = false, true
		}
	}
	d.put(g, i, p, text)
}

// put writes part p, the i-th, as text into its slot.
func (d *barDrawing) put(g glyphs, i int, p barPart, text sanitize.Safe) {
	switch p.kind {
	case partItem:
		sep := glyph(g.sep, stFaint)
		if i == 0 {
			sep = glyph(" ", stPlain)
		}
		d.slots[p.slot] = append(d.slots[p.slot], sep, sp(text, p.st))
		d.used += p.lead + p.width
	case partWhy:
		// B5: the reason after `reconnected 14:02`, in the state's own
		// segment: never the title.
		state := &d.slots[slotItems][1]
		was := state.text.Width()
		state.text = sanitize.Line(state.text.String() + " (" + text.String() + ")")
		d.used += state.text.Width() - was
	case partPaused:
		sep := glyph(g.sep, stFaint)
		if len(d.slots[slotItems]) == 0 {
			sep = glyph(" ", stPlain)
		}
		d.slots[p.slot] = append(line{sep}, p.line...)
		d.used += p.lead + p.width
	default:
		d.slots[p.slot] = line{glyph(g.sep, stFaint), sp(text, p.st)}
		d.used += p.lead + text.Width()
		d.noted = d.noted || p.kind == partNote
	}
}

// appendTyping adds to l the longest form of who types that leaves room for
// the hint in w cells.
func appendTyping(g glyphs, l line, w int, forms []sanitize.Safe, fit barFit) line {
	sep := glyph(g.sep, stFaint)
	if len(l) == 1 {
		sep = glyph(" ", stPlain)
	}
	room := w - l.width() - sep.text.Width()
	if fit.with {
		room -= 2 + fit.hint.width()
	}
	for _, f := range forms {
		if f.Width() <= room {
			return append(l, sep, sp(f, stFaint))
		}
	}
	return l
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
	return (top == modeInput || top == modeSelection) && !m.menuOpen() &&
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
// before it goes. A notice or a hint with a shorter form is shortened
// before the question is. A question's short form that is not whole even
// without the badge is cut at its end, but one that can be made narrower
// (confirmState.narrow) is made to fit.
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
		if n.short.Width() > 0 {
			says = append(says, sp(n.short, n.st)) // M3.10c, B7
		}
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

// serverFine reports whether the left of the bar is a server that is live
// with no reason, no notice and no other line in its place (M3.12e2, B17).
func serverFine(left statusParts) bool {
	return !left.cut && len(left.items) > 0 && left.items[0].String() == client.Live.String() &&
		left.reason.Width() == 0 && left.tail.Width() == 0 && left.stateWhy.Width() == 0 && left.note.Width() == 0
}

// minReason is the fewest cells worth showing of a reason cut to fit the
// status bar; a narrower reason is drawn when it fits whole.
const minReason = 12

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
	if !m.compact() || m.welcome || m.menuOpen() || m.compShown() || note {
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
