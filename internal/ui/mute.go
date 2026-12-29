package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Pausing notifications and muting rooms from the terminal (docs/DESIGN.md
// §8.4, §8.14; slice M2.2h3, the M2.2h3 mockup's agreed options). Both are
// the server's setting (§4.5.3 status with mute), never config.toml's. p
// in the Preferences pauses every live server that has status (decision
// 1A); m on the sidebar cursor mutes or unmutes its room (decision 6A).
// Each opens a numbered menu of how long (decision 5A). What the screen
// shows changes only with the status that comes back (decision 3B): the
// session's RoomScope and Quiet. A request's result says only how it
// ended, in the status bar for 10 s or until the next key.

// noticeFor is how long a status-bar notice stays without a key.
const noticeFor = 10 * time.Second

// morning is the hour "Until tomorrow" ends, by the local clock, as the
// web client's pause menu.
const morning = 9

// barNotice is a notice in the status bar, in place of the state and the
// server's name (the M2.2h3 mockup).
type barNotice struct {
	text sanitize.Safe
	// short, when not empty, is drawn in text's place where text does not
	// fit whole.
	short sanitize.Safe
	// narrow, when not nil, gives a narrower text for room cells, where
	// text does not fit whole. What is still too wide fitStatus cuts; the
	// welcome screen's bar and an open question's (askStatus) don't use it.
	narrow func(room int) sanitize.Safe
	st     style
	at     time.Time
	// asks are the requests an "asking…" notice is for (room "" for a
	// pause): a result without the status clears it, and only it;
	// asksStatus the servers whose status request it is for (slice
	// M2.2h5).
	asks       []roomRef
	asksStatus []int
}

// noticeTick ends the notice shown at at.
type noticeTick struct{ at time.Time }

// muteTick is due when a timed mute or pause ends: the sidebar and the
// status bar are drawn again (no event comes then, N103).
type muteTick struct{ at time.Time }

// menuItem is one choice of a menu.
type menuItem struct {
	label, hint string
	// run is the step that choosing it takes (M4.1e1, B3); the menu is
	// closed by then.
	run func() tea.Cmd
	// on: in the status menu, the status in effect, marked ●.
	on bool
}

// muteMenu is the open menu: the pause's (every server), a room's, or a
// server's status menu (status, slice M2.2h5).
type muteMenu struct {
	pause  bool
	status bool
	ref    roomRef // the room's, and its server; a status menu's server
	title  line
	sub    []line
	items  []menuItem
	sel    int
	// marks: each choice has a column for ● (the status in effect).
	marks bool
}

// asking reports whether server s waits for the answer about room ("" for
// its pause).
func (s *server) asking(room string) bool { return s.askingFor[room] }

// paused reports whether server s's notifications are paused at now.
func (s *server) paused(now time.Time) bool {
	return s.quiet.Paused && (s.quiet.Until.IsZero() || now.Before(s.quiet.Until))
}

// mutes reports whether server s takes mutes: its latest server frame
// lists status (§4).
func (s *server) mutes() bool { return s.hasStatus }

// say shows a notice in the status bar.
func (m *Shell) say(text string, st style) tea.Cmd {
	at := m.clock()
	m.notice = &barNotice{text: sanitize.Line(text), st: st, at: at}
	return tea.Tick(noticeFor, func(time.Time) tea.Msg { return noticeTick{at} })
}

// sayErr shows an error notice: "! " and the text, in the warning color.
func (m *Shell) sayErr(text string) tea.Cmd { return m.say("! "+text, stWarn) }

// sendMute asks server i's session for a mute, and notes it asks.
func (m *Shell) sendMute(i int, room string, mu client.Mute) bool {
	s := &m.servers[i]
	ok := false
	switch {
	case m.setMute != nil:
		ok = m.setMute(i, room, mu)
	case s.session != nil:
		ok = s.session.SetMute(room, mu)
	}
	if ok {
		if s.askingFor == nil {
			s.askingFor = map[string]bool{}
		}
		s.askingFor[room] = true
	}
	return ok
}

// pauseTargets are the servers a pause goes to: live, with status (the table's Requests).
func (m *Shell) pauseTargets() (to, skip []int) {
	for i := range m.servers {
		s := &m.servers[i]
		if !m.refused(s, gaPause) && s.mutes() {
			to = append(to, i)
		} else {
			skip = append(skip, i)
		}
	}
	return to, skip
}

// names is the servers' names joined with "and".
func (m *Shell) names(is []int) string {
	var n []string
	for _, i := range is {
		n = append(n, m.servers[i].name().String())
	}
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
}

// openPause opens the pause menu over the Preferences (p).
func (m *Shell) openPause() tea.Cmd {
	to, skip := m.pauseTargets()
	if len(to) == 0 {
		return m.sayErr("No connected server has mutes.")
	}
	now := m.clock()
	var items []menuItem
	for i := range m.servers {
		if s := &m.servers[i]; s.mutes() && s.paused(now) {
			// Also a pause set in another client (the mockup).
			items = append(items, menuItem{label: "Resume all", run: m.pauseStep(client.Mute{})})
			break
		}
	}
	for _, h := range []int{1, 8} {
		items = append(items, menuItem{label: forHours(h), hint: "until " + m.when(now.Add(time.Duration(h)*time.Hour)),
			run: m.pauseStep(client.Mute{On: true, For: time.Duration(h) * time.Hour})})
	}
	// Until 9:00 by the local clock, sent as the seconds until then, as
	// the web client does.
	ln := now.In(m.zone())
	end := time.Date(ln.Year(), ln.Month(), ln.Day(), morning, 0, 0, 0, m.zone())
	label := "Until this morning"
	if !ln.Before(end) {
		end, label = end.AddDate(0, 0, 1), "Until tomorrow"
	}
	items = append(items, menuItem{label: label, hint: m.when(end), run: m.pauseStep(client.Mute{On: true, For: end.Sub(now)})},
		menuItem{label: "Until I resume", run: m.pauseStep(client.Mute{On: true})})
	on := "on " + m.names(to)
	var why []string
	for _, i := range skip {
		s := &m.servers[i]
		switch {
		case !s.mutes() && s.hasStatusKnown:
			why = append(why, s.name().String()+" has no mutes")
		default:
			why = append(why, s.name().String()+" is not connected")
		}
	}
	if len(why) > 0 {
		on += " (" + strings.Join(why, "; ") + ")"
	}
	m.menu = &muteMenu{pause: true, title: line{glyph("Pause notifications", stBold)},
		sub: []line{{sp(sanitize.Line(on), stFaint)}}, items: items}
	return nil
}

func forHours(h int) string {
	if h == 1 {
		return "For 1 hour"
	}
	return "For " + strconv.Itoa(h) + " hours"
}

// openMute opens the menu of the room under the sidebar cursor (m).
func (m *Shell) openMute() tea.Cmd {
	if m.cursorHead {
		// A heading is not a room (the M2.2h5 mockup).
		return m.say("m mutes a room; p in Preferences pauses", stFaint)
	}
	ref := m.cursor
	if m.peeking(ref) {
		return m.peekRefusal(gaMute) // M3.10i B7
	}
	r := m.roomOf(ref)
	if r == nil {
		return nil
	}
	s := &m.servers[ref.srv]
	if cmd, no := m.statusGate(ref.srv, "mutes", gaMute); no {
		return cmd
	}
	now := m.clock()
	sc := s.scopes[ref.id]
	row, _ := m.rowOfRef(ref)
	name := r.label(m.glyphs(), row.thread)
	own := ownMute(r, sc, now)
	if r.parent != "" && !own {
		if p, ok := s.scopes[r.parent]; ok && p.OwnAt(now) {
			// N104: a thread muted with its room offers only to unmute
			// the room, and its threads with it, as the web client does.
			if s.asking(r.parent) {
				return m.say(s.name().String()+": asking"+m.glyphs().ell, stFaint)
			}
			pname := sanitize.Line(r.parent)
			if pr := m.roomOf(roomRef{ref.srv, r.parent}); pr != nil {
				pname = pr.label(m.glyphs(), false)
			}
			m.menu = &muteMenu{ref: ref, title: line{sp(name, stBold)},
				sub:   []line{{glyph("muted with ", stFaint), sp(pname, stFaint)}},
				items: []menuItem{{label: "Unmute " + pname.String(), run: m.muteStep(ref.srv, r.parent, client.Mute{})}}}
			return nil
		}
	}
	if s.asking(ref.id) {
		return m.say(s.name().String()+": asking"+m.glyphs().ell, stFaint)
	}
	var items []menuItem
	if own {
		items = append(items, menuItem{label: "Unmute", run: m.muteStep(ref.srv, ref.id, client.Mute{})})
	}
	for _, h := range []int{1, 2, 8} {
		d := time.Duration(h) * time.Hour
		items = append(items, menuItem{label: forHours(h), hint: "until " + m.when(now.Add(d)),
			run: m.muteStep(ref.srv, ref.id, client.Mute{On: true, For: d})})
	}
	items = append(items, menuItem{label: "Until I unmute", run: m.muteStep(ref.srv, ref.id, client.Mute{On: true})})
	title := line{glyph("Mute ", stBold), sp(name, stBold)}
	sub := line{sp(s.name(), stFaint)}
	if own {
		title = line{sp(name, stBold)}
		end := "muted until you unmute"
		if u, ok := m.endOf(ownEnd(r, sc), now); ok {
			end = "muted until " + u
		}
		sub = line{glyph(end, stFaint)}
	}
	m.menu = &muteMenu{ref: ref, title: title, sub: []line{sub}, items: items}
	return nil
}

// menuKey handles a key while a menu is open: a digit or Enter chooses,
// j/k and the arrows move, Esc or q closes it and sends nothing.
// Ctrl+C quits, as anywhere: first warning of unsent posts. Ctrl+Y turns
// mouse capture off and on, the menu staying open (B5 of M2.4g). Ctrl+L
// redraws and Ctrl+T asks every server to reconnect, the menu staying
// open; Ctrl+O closes the menu, sending nothing, and opens the switcher
// as the screen under it does: over ROOMS, or in the Preferences' place.
func (m *Shell) menuKey(k string) tea.Cmd {
	mn := m.menu
	if lookupAnywhere(k) == actSwitcher {
		m.menu = nil
		if m.top() == modePrefs {
			m.pop() // the switcher takes the Preferences' place
		}
		// Through do, so that it ends the /add-server follow as the key
		// from the input does (B8).
		c, _ := m.do(actSwitcher, k, tea.KeyPressMsg{})
		return c
	}
	switch k {
	case "ctrl+c":
		c, _ := m.do(actQuit, k, tea.KeyPressMsg{})
		return c
	case "ctrl+y":
		return m.toggleMouse()
	case "ctrl+l", "ctrl+t":
		c, _ := m.do(lookupAnywhere(k), k, tea.KeyPressMsg{})
		return c
	case "esc", "q":
		m.menu = nil
	case "down", "j":
		mn.sel = min(mn.sel+1, len(mn.items)-1)
	case "up", "k":
		mn.sel = max(mn.sel-1, 0)
	case "enter":
		return m.choose(mn.sel)
	default:
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			if n := int(k[0] - '1'); n < len(mn.items) {
				return m.choose(n)
			}
		}
	}
	return nil
}

// choose closes the menu and takes menu item n's step.
func (m *Shell) choose(n int) tea.Cmd {
	it := m.menu.items[n]
	m.menu = nil
	return it.run()
}

// muteStep is the step of a room menu's choice: mute mu of room on server i.
func (m *Shell) muteStep(i int, room string, mu client.Mute) func() tea.Cmd {
	return func() tea.Cmd {
		// The server may have gone while the menu was open: a request
		// queued on a session that ended is never answered, and its asking
		// mark would stay (fix-status-asked-at-signout).
		if cmd, no := m.statusGate(i, "mutes", gaMute); no {
			return cmd
		}
		cmd, _ := m.requestMute(i, room, mu)
		return cmd
	}
}

// pauseStep is the step of a pause menu's choice: mu on every server that
// takes it now.
func (m *Shell) pauseStep(mu client.Mute) func() tea.Cmd {
	return func() tea.Cmd {
		to, _ := m.pauseTargets()
		if len(to) == 0 {
			// Every server went while the menu was open: as openPause says.
			return m.sayErr("No connected server has mutes.")
		}
		var sent, busy []int
		for _, i := range to {
			switch {
			case m.servers[i].asking(""):
				busy = append(busy, i)
			case m.sendMute(i, "", mu):
				sent = append(sent, i)
			default:
				busy = append(busy, i)
			}
		}
		if len(sent) == 0 {
			return m.say(m.names(busy)+": asking"+m.glyphs().ell, stFaint)
		}
		what := "pausing"
		if !mu.On {
			what = "resuming"
		}
		text := what + " on " + m.names(sent) + m.glyphs().ell
		if len(busy) > 0 {
			// Not sent where the last request still waits (found by the spec
			// review: the notice named only the others).
			text += " (" + m.names(busy) + ": asking" + m.glyphs().ell + ")"
		}
		cmd := m.say(text, stFaint)
		for _, i := range sent {
			m.notice.asks = append(m.notice.asks, roomRef{i, ""})
		}
		return cmd
	}
}

// requestMute asks server i for mute mu of room and says what it waits
// for (the m menu's choice, and /mute and /unmute: slice M3.1b3, B7); ok
// is false when nothing was sent, which it says.
func (m *Shell) requestMute(i int, room string, mu client.Mute) (cmd tea.Cmd, ok bool) {
	s := &m.servers[i]
	if !m.sendMute(i, room, mu) {
		return m.sayErr(s.name().String() + " is busy: nothing sent."), false
	}
	what := "muting "
	if !mu.On {
		what = "unmuting "
	}
	cmd = m.say(what+m.roomName(i, room).String()+" on "+s.name().String()+m.glyphs().ell, stFaint)
	m.notice.asks = []roomRef{{i, room}}
	return cmd, true
}

// roomName is how a notice names room of server i: its sidebar label, a
// thread with its room, or its room_id.
func (m *Shell) roomName(i int, room string) sanitize.Safe {
	ref := roomRef{i, room}
	if row, ok := m.rowOfRef(ref); ok {
		if row.thread {
			return m.fullName(row)
		}
		return m.viewRoom(ref).label(m.glyphs(), false)
	}
	return sanitize.Ident(room)
}

// muteResult shows how a request of server i ended (the M2.2h3 mockup's
// smaller choices): what came back, or that nothing changed.
func (m *Shell) muteResult(i int, ev client.MuteResult) tea.Cmd {
	s := &m.servers[i]
	delete(s.askingFor, ev.RoomID)
	name := s.name().String()
	switch {
	case ev.NotSent == client.NotLive:
		return m.sayErr(name + " is not connected: nothing sent.")
	case ev.NotSent == client.NoMutes:
		return m.sayErr(name + " has no mutes.")
	case ev.NotSent != client.Sent:
		return m.sayErr(name + ": the request could not be sent. Nothing changed.")
	case ev.Lost:
		return m.sayErr(name + ": the connection ended before it answered. Its mutes come back when it reconnects.")
	case ev.NoAnswer:
		// What comes later still changes the screen.
		return m.sayErr(name + ": no answer in 30 s.")
	case ev.Err != nil:
		return m.sayErr(name + ": " + m.errText(ev.Err, ev.RetryAfter) + ". Nothing changed.")
	case !ev.Echoed:
		// Decision 3B (N110): nothing changes on screen; its asking
		// notice goes, and only it (found by the code review).
		if n := m.notice; n != nil && slices.Contains(n.asks, roomRef{i, ev.RoomID}) {
			m.notice = nil
		}
		return nil
	}
	now := m.clock()
	if ev.RoomID == "" {
		what := "notifications resumed"
		if s.paused(now) {
			what = "notifications paused until you resume"
			if u, ok := m.endOf(s.quiet.Until, now); ok {
				what = "notifications paused until " + u
			}
		}
		return m.say(name+": "+what+".", stPlain)
	}
	sc, r := s.scopes[ev.RoomID], s.rooms[ev.RoomID]
	what := " unmuted"
	if ownMute(r, sc, now) {
		what = " muted until you unmute"
		if u, ok := m.endOf(ownEnd(r, sc), now); ok {
			what = " muted until " + u
		}
	}
	return m.say(name+": "+m.roomName(i, ev.RoomID).String()+what+".", stPlain)
}

// pausedText is the status bar's pause (decision 7A): with every server
// that has mutes paused, "paused" and the earliest end; with some, how
// many; "" with none.
func (m *Shell) pausedText() string {
	now := m.clock()
	var with, paused int
	var end time.Time // the earliest end; zero: every pause is until resumed
	for i := range m.servers {
		s := &m.servers[i]
		if !s.mutes() {
			continue
		}
		with++
		if !s.paused(now) {
			continue
		}
		paused++
		if _, ok := m.endOf(s.quiet.Until, now); ok && (end.IsZero() || s.quiet.Until.Before(end)) {
			end = s.quiet.Until
		}
	}
	switch {
	case paused == 0:
		return ""
	case paused < with:
		return "paused (" + strconv.Itoa(paused) + " of " + strconv.Itoa(with) + ")"
	case end.IsZero():
		return "paused"
	}
	return "paused until " + m.when(end)
}

// ownMute reports whether room r carries a mute of its own at now (N104):
// a thread's apart from its room's; a room's mute is always its own.
func ownMute(r *room, sc client.RoomScope, now time.Time) bool {
	return sc.OwnAt(now) || r != nil && r.parent == "" && sc.MutedAt(now)
}

// ownEnd is when room r's own mute ends; zero for none.
func ownEnd(r *room, sc client.RoomScope) time.Time {
	if sc.Own {
		return sc.OwnUntil
	}
	return sc.MutedUntil
}

// muteTimer is the tick for the next timed mute or pause to end, so that
// the screen drops it then; nil when none, or one is due by then.
func (m *Shell) muteTimer() tea.Cmd {
	if !m.ticking {
		return nil
	}
	now := m.clock()
	var next time.Time
	soonest := func(t time.Time) {
		if t.After(now) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for i := range m.servers {
		s := &m.servers[i]
		if s.paused(now) {
			soonest(s.quiet.Until)
		}
		for id, sc := range s.scopes {
			if s.rooms[id] != nil && sc.MutedAt(now) {
				soonest(sc.MutedUntil)
				if sc.OwnAt(now) {
					soonest(sc.OwnUntil)
				}
			}
		}
	}
	if next.IsZero() || m.muteAt.After(now) && !next.Before(m.muteAt) {
		return nil
	}
	m.muteAt = next
	return tea.Tick(next.Sub(now), func(time.Time) tea.Msg { return muteTick{next} })
}

// overlayMenu draws the open menu: beside the sidebar cursor's row for a
// room, else in the middle of the screen; under 60 columns at the bottom,
// across the screen. Where the box would cut a choice, it has the short
// form (shortMenu; D§8.14).
func (m *Shell) overlayMenu(out []line, w, h int) {
	mn := m.menu
	full, first := m.menuRows()
	body := max(h-1, 0) // above the status bar
	rows, sel, need := full, first+mn.sel, 0
	f := boxFrame{st: stPlain, pad: " "}
	var name sanitize.Safe
	// The top border, the rows down to the first choice and the choices.
	short := body < 1+first+len(mn.items)
	if short {
		rows, sel, name, f.right = m.shortMenu(full, first, body)
		// The corners, a rule at each end, the title's two spaces and the
		// whole count.
		need = 6 + sanitize.Line(f.right).Width()
	}
	b, iw := m.menuBox(w, h, full, need+name.Width(), len(rows)+2)
	if short {
		f.title = " " + cutCells(name, b.bw-need, m.glyphs().ell).String() + " "
	}
	for i, r := range rows {
		r = r.fit(iw)
		if i == sel {
			for j := range r {
				r[j].st = stChosen
			}
		}
		rows[i] = r
	}
	// In the short form the bottom border is cut where it has no row.
	m.drawBox(out[:min(body, len(out))], w, b, f, rows)
}

// shortMenu is the menu's short form with body rows above the status bar,
// from the full form's rows: the title, not cut, and, where not all
// choices show, their count for the top border, and under it the window of
// choices that keeps the cursor's in view, with no blank rows and no keys
// row; sel is the cursor's row in shown. Spare rows take the rows under
// the title first, all or none.
func (m *Shell) shortMenu(rows []line, first, body int) (shown []line, sel int, title sanitize.Safe, count string) {
	mn := m.menu
	n := len(mn.items)
	k := max(min(n, body-1), 0)
	top := max(mn.sel-k+1, 0)
	// rows is the title, the rows under it, a blank row, the choices.
	if sub := rows[1 : first-1]; body-1-k >= len(sub) {
		shown = append(shown, sub...)
	}
	sel = len(shown) + mn.sel - top
	shown = append(shown, rows[first+top:first+top+k]...)
	if k < n {
		dash := "–"
		if m.opts.ASCII {
			dash = "-"
		}
		count = " " + strconv.Itoa(top+1) + dash + strconv.Itoa(top+k) + " of " + strconv.Itoa(n) + " "
	}
	var t strings.Builder
	for _, s := range mn.title {
		t.WriteString(s.text.String())
	}
	// The title holds a server's room name: overlayMenu cuts it by cells.
	return shown, sel, sanitize.Line(t.String()), count
}

// menuBox is where the open menu's box, bh rows high with its borders,
// goes on a w × h screen, and the rows' width inside it. Its full form's
// rows give the width, or need, the cells the short form's top border
// takes, where that is more; never more than the menu's maximum.
func (m *Shell) menuBox(w, h int, rows []line, need, bh int) (box, int) {
	side := sidebarWidth(w)
	maxW := w
	if w >= narrowWidth {
		// The status menu's hints are longer (the M2.2h5 mockup: 60).
		maxW = min(w-side-3, 52)
		if m.menu.marks {
			maxW = min(w-side-3, 60)
		}
	}
	iw := need - 4
	for _, r := range rows {
		iw = max(iw, r.width())
	}
	iw = min(iw, maxW-4)
	body := h - 1 // above the status bar
	b := box{bw: iw + 4, bh: bh}
	b.x = max((w-b.bw)/2, 0)
	b.y = max((body-b.bh)/2, 0)
	if !m.menu.pause && side > 0 && m.inRooms() {
		b.x = side + 2
		b.y = min(max(m.cursorRow()-1, 0), max(body-b.bh, 0))
	}
	if w < narrowWidth {
		b.y = max(body-b.bh, 0)
	}
	return b, iw
}

// menuRows is the open menu's rows, from its title to its keys, and the
// index of the first item among them.
func (m *Shell) menuRows() ([]line, int) {
	mn := m.menu
	g := m.glyphs()
	var rows []line
	rows = append(rows, mn.title)
	rows = append(rows, mn.sub...)
	rows = append(rows, line{})
	lw := 0
	for _, it := range mn.items {
		lw = max(lw, sanitize.Line(it.label).Width())
	}
	first := len(rows)
	for i, it := range mn.items {
		l := line{glyph(strconv.Itoa(i+1)+"  ", stFaint), glyph(it.label, stPlain)}
		if mn.marks {
			// The status in effect (the M2.2h5 mockup): ● (ASCII *).
			mk := " "
			if it.on {
				mk = g.chosen
			}
			l = line{glyph(strconv.Itoa(i+1)+" ", stFaint), glyph(mk+" ", stPlain), glyph(it.label, stPlain)}
		}
		if it.hint != "" {
			l = append(l, glyph(strings.Repeat(" ", lw-sanitize.Line(it.label).Width()+2), stPlain), glyph(it.hint, stFaint))
		}
		rows = append(rows, l)
	}
	dash := "–"
	if m.opts.ASCII {
		dash = "-"
	}
	how := "1" + dash + strconv.Itoa(len(mn.items)) + " or j/k Enter"
	if len(mn.items) == 1 {
		how = "1 or Enter"
	}
	rows = append(rows, line{}, line{glyph(how+g.sep+"Esc", stFaint)})
	return rows, first
}

// cursorRow is the screen row of the sidebar cursor's room.
func (m *Shell) cursorRow() int {
	room, focus := m.sideShape(nil)
	first, _, _ := sideWindow(room, m.bodyHeight(), focus, m.sideTop)
	return focus - first
}
