package ui

import (
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// status draws the status bar: the badge (always leftmost), then by
// priority the connection state and the server, and the key hint on the
// right. What does not fit is dropped from the right; the hint goes first
// (§8.1). The outbox's count is with the pause (slice M2.3a); the typing
// line comes later (M3).
func (m *Shell) status(w int) line {
	g := m.glyphs()
	top := m.top()
	if top == modeConfirm && len(m.stack) > 1 {
		// Confirm has the badge of the mode below it (docs/DESIGN.md §8.2).
		top = m.stack[len(m.stack)-2]
	}
	st := badgeInput
	switch top {
	case modeSelection:
		st = badgeSelect
	case modeHelp:
		st = badgeHelp
	case modeSwitch, modeHistory:
		// The input history's popup is the switcher's box (slice M2.3e).
		st = badgeSwitch
	case modeRooms:
		st = badgeRooms
	case modePrefs:
		st = badgePrefs
	}
	badge := glyph(" "+top.badge()+" ", st)
	if m.asking() {
		return m.askStatus(w, badge)
	}
	var items []sanitize.Safe
	var hint string
	var hints []string                                               // in place of hint: the first that fits
	var reason sanitize.Safe                                         // why the server is not connected (N79)
	itemSt := stPlain                                                // the held hint's style (B9); a notice has its own
	held := false                                                    // the held hint is in items[0] (N120, B9)
	heldShort := sanitize.Line("not loaded above" + g.sep + "/read") // its short form
	if m.welcome {
		items = append(items, sanitize.Line("no servers"))
		hint = "Ctrl+C quits"
	} else {
		if s := m.current(); s != nil {
			// At most Ident's 64 cells; an untitled server's host keeps its
			// end there too (N78).
			items = append(items, sanitize.Line(stateText(*s)), s.nameIn(sanitize.MaxIdentWidth))
			if s.guest {
				// D§5.1: next to the title while the account is a guest
				// without a token.
				items = append(items, sanitize.Line("guest (new identity)"))
			}
			reason = sanitize.Line(s.problem)
			if s.problem == "" {
				// N93: until it is placed in a room; N79's reason first.
				reason = sanitize.Line(s.lastErr)
			}
		}
		hint = "Esc select" + g.sep + "Ctrl+C quits"
		rooms := len(m.order) > 0
		if rooms {
			hint = "Esc select" + g.sep + "Ctrl+K rooms"
		}
		switch {
		case top == modeSwitch:
			hint = "Enter go" + g.sep + "Esc close"
		case top == modeHistory:
			// B9, as the switcher's (slice M2.3e).
			hint = "Enter use" + g.sep + "Esc close"
		case top == modeSelection:
			// The M2.2d mockup's hints, longest first.
			// ← rooms came with the sidebar cursor (M2.2d4); under 60
			// columns ← opens the switcher, so the hint stands there too.
			// Without rooms ← does nothing, and the hint goes (the code
			// review).
			left := ""
			if rooms {
				left = g.left + " rooms" + g.sep
			}
			hints = []string{
				"j/k move" + g.sep + "g/G ends" + g.sep + "Space/b page" + g.sep + left + "? help" + g.sep + "i back",
				"j/k move" + g.sep + left + "? help" + g.sep + "i back",
				"? help" + g.sep + "i back",
			}
			if m.selRetry() {
				// The M2.2e mockup: R first while a row that offers it is
				// selected.
				hints = []string{"R retry" + g.sep + "j/k move" + g.sep + "i back", "R retry" + g.sep + "i back", "R retry"}
			}
			if o := m.selOut(); o != nil {
				// An outbox row: its keys (the M2.3b2 mockup's decision 2B).
				hints = []string{o.keys, o.short}
			}
		case top == modeRooms:
			// The M2.2d4 mockup's hints, longest first; m where the
			// cursor's server takes mutes (slice M2.2h3).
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
			hints = []string{
				"j/k move" + g.sep + goHint + mute + g.right + " messages" + g.sep + "? help" + g.sep + "i back",
				"j/k move" + g.sep + goHint + mute + "i back",
				mute + "i back",
				"i back",
			}
		case top == modeHelp && m.filtering:
			hint = "Enter keep" + g.sep + "Esc clear"
		case top == modeHelp && len(m.filter) > 0:
			hint = "Esc clear" + g.sep + "q close"
		case top == modePrefs:
			hints = []string{"p pause" + g.sep + "Esc close", "Esc close"}
		case top == modeHelp:
			hint = "Esc close"
		}
		if m.menu != nil {
			hints = []string{"Esc back"}
		}
		if n := m.notice; n != nil {
			// In place of the state and the server's name (the M2.2h3
			// mockup); the reason waits.
			items, reason = []sanitize.Safe{n.text}, sanitize.Safe{}
		} else if m.heldHint(top) {
			// N120, B9 (slice M2.4b): why the room is not read, in the
			// notice's place; a notice and away or idle take it.
			// Its short form under 60 columns, or where the long one
			// does not fit (below, once the pause's width is known).
			text := "unread messages above are not loaded" + g.sep + "/read marks this room read"
			if w < 60 {
				text = heldShort.String()
			}
			items, reason, itemSt = []sanitize.Safe{sanitize.Line(text)}, sanitize.Safe{}, stWarn
			held = true
		}
	}
	// The pause (the M2.2h3 mockup's decision 7A): after the state and the
	// name, never dropped before them; a notice is cut first.
	var paused line
	if !m.welcome {
		// With dnd before it (slice M2.2h5, decision 6A), and the outbox's
		// count before both (slice M2.3b2, decision 3A).
		paused = m.countLine()
		if q := m.quietText(); q != "" {
			if len(paused) > 0 {
				paused = append(paused, glyph(g.sep, stFaint))
			}
			paused = append(paused, glyph(q, stWarn))
		}
	}
	sepW0 := sanitize.Line(g.sep).Width()
	pausedW := 0
	if len(paused) > 0 {
		pausedW = sepW0 + paused.width()
	}
	if n := m.notice; (n != nil || itemSt != stPlain) && !m.welcome {
		room := w - badge.text.Width() - 1 - pausedW
		if n == nil && items[0].Width() > room {
			items[0] = heldShort
		}
		if items[0].Width() > room {
			items[0] = sanitize.Fit(items[0], max(room, 0))
		}
	}
	hintSt := stFaint
	if a := m.away(); a != "" && !m.welcome {
		// Not attended (the M2.2f mockup's decision 3A), in every mode.
		hints, hintSt = []string{a + g.sep + "not marking read" + g.sep + "any key", a + g.sep + "any key", a}, stWarn
	}
	switch {
	case m.welcome:
	case m.lfHint && top == modeInput && m.menu == nil:
		// A lone \n made a line break (docs/DESIGN.md §8.3; decision 3A).
		hints, hintSt = []string{"Return made a new line? /set return lf", "/set return lf"}, stWarn
	case top == modeInput && m.menu == nil && m.outAttention():
		// A post of this room failed or has no reply for 30 s: Up
		// reaches it first (the M2.3b2 mockup's decision 2B).
		hints, hintSt = []string{g.up + "retry or discard"}, stWarn
	}
	sepW := sanitize.Line(g.sep).Width()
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
	if hints == nil {
		hints = []string{hint}
	}
	n, withHint := len(items), false
	fitHint := func() {
		for _, h := range hints {
			hint = h
			if need(n, true)+reasonWidth(reason, sepW) <= w {
				withHint = true
				break
			}
		}
	}
	fitHint()
	if held && !withHint && (hintSt == stWarn || top == modeSelection) && items[0].Width() > heldShort.Width() {
		// A warning, or the selected row's keys, is worth more than the
		// held hint's long form: the short one leaves it room (K1 of PR
		// #206's code review).
		items[0] = heldShort
		fitHint()
	}
	for n > 0 && need(n, false) > w {
		n--
	}
	l := line{badge}
	for i, it := range items[:n] {
		if i == 0 {
			l = append(l, glyph(" ", stPlain))
		} else {
			l = append(l, glyph(g.sep, stFaint))
		}
		st := itemSt
		if m.notice != nil && !m.welcome {
			st = m.notice.st
		}
		l = append(l, sp(it, st))
	}
	if len(paused) > 0 && l.width()+pausedW <= w {
		sep := glyph(g.sep, stFaint)
		if len(l) == 1 {
			sep = glyph(" ", stPlain)
		}
		l = append(append(l, sep), paused...)
	}
	// The reason comes last, cut to the room left: it can be long (a path),
	// and must not push the state and the name out.
	if left := w - l.width() - sepW; reason.Width() > 0 && n == len(items) && left >= minReason {
		l = append(l, glyph(g.sep, stFaint), sp(sanitize.Fit(reason, min(left, reason.Width())), stPlain))
	}
	if withHint {
		gap := w - l.width() - sanitize.Line(hint).Width()
		l = append(l, glyph(strings.Repeat(" ", max(gap, 1)), stPlain), glyph(hint, hintSt))
	}
	return l.fit(w)
}

// heldHint reports whether the status bar says why the room in view is
// not read (N120, B9): it is held back with its newest message drawn, in
// the input or selection mode (an overlay has hints of its own), and the
// terminal attended: away and idle take its place. So does the server's
// state while it is not live: the hint would hide the state, the name and
// the reason for as long as the room stays held (the interim answer,
// docs/BACKLOG.md "The held hint while not connected").
func (m *Shell) heldHint(top mode) bool {
	s := m.current()
	return (top == modeInput || top == modeSelection) && m.menu == nil &&
		m.away() == "" && s != nil && stateText(*s) == client.Live.String() &&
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
// before it goes.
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
	return line{glyph(" ", stPlain), glyph(short, stAsk)}.fit(w)
}

// minReason is the fewest cells worth showing of a reason in the status
// bar.
const minReason = 12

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
