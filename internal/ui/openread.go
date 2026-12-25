package ui

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Reading a room or thread without joining it (slice M3.10i,
// docs/briefs/M3.10i.md; docs/DESIGN.md §6.4 "Reading without joining",
// spec 4.3): Enter in the switcher on one not joined puts it in view with a
// sidebar row of its own, asks its history (client.Session.ReadRoom) and
// joins nothing. One room is open so, the one in view; it is never in
// s.rooms, so roomOf, and with it every write, unread count and saved
// position, does not see it. viewRoom does, for what only draws it.

// openRead is the room open to read.
type openRead struct {
	ref roomRef
	// room is made from the listing's record; never in s.rooms.
	room *room
	// ask: ReadRoom is to be asked, once the session watches the room.
	ask bool
	// byKey: R or Enter asked the running read, so its end says
	// `nothing new` when nothing newer came (B13).
	byKey bool
	// quiet: a link naming a message asked for the read, or found it
	// running: its end says no `nothing new` (M3.10j1, B7).
	quiet bool
	// How the read goes, from RoomReading. loaded: a read completed.
	running, failed, unavailable, loaded bool
	// waitTo is when the server's wait ends (RetryIn).
	waitTo time.Time
	// note is the read's last status bar text, taken away with the room.
	note *barNotice
	// joining is the `joining` text of a /join of it, taken away once it is
	// joined, also when the draft was edited since (B19).
	joining *barNotice
}

// openShortWidth is the width under which the line above the input of a
// room open to read is the short one (B10).
const openShortWidth = 43

// The texts of B11 and B13.
const (
	unavailableText = "this server can't show rooms you haven't joined"
	busyText        = "not read: too busy; press R again"
)

// peeking reports ref the room open to read, not joined.
func (m *Shell) peeking(ref roomRef) bool {
	return m.peek != nil && m.peek.ref == ref && m.roomOf(ref) == nil
}

// reading reports the room in view open to read.
func (m *Shell) reading() bool { return m.peeking(m.cur) }

// viewRoom is the room ref names, joined or open to read; nil when there
// is none. Only what draws a room uses it: a write, an unread count or a
// saved position asks roomOf.
func (m *Shell) viewRoom(ref roomRef) *room {
	if r := m.roomOf(ref); r != nil {
		return r
	}
	if m.peek != nil && m.peek.ref == ref {
		return m.peek.room
	}
	return nil
}

// openToRead is Enter in the switcher on a room not joined (B1): the room
// comes into view in the mode the switcher came from, its history is asked
// for, and nothing is joined. On the room already open it reads again, as
// R does (B2).
func (m *Shell) openToRead(mt match) tea.Cmd {
	i := mt.row.ref.srv
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	ref := mt.row.ref
	s := &m.servers[i]
	if m.refused(s, gaJoin) {
		if m.top() == modeRooms {
			m.pop()
		}
		return m.notSignedIn(s)
	}
	switch {
	case m.peeking(ref) && m.cur == ref:
		m.cursorGo(ref)
		return m.readAgain()
	case m.roomOf(ref) != nil:
		m.cursorGo(ref) // joined since the list was drawn
		return nil
	}
	m.putPeek(ref, mt.room)
	return nil
}

// putPeek brings room ref, not joined and described by from, into view, open
// to read, its history to be asked (askPeek): the switcher's Enter, and an
// Apron link's (M3.10j1, B1, B3).
func (m *Shell) putPeek(ref roomRef, from client.NotJoinedRoom) {
	i := ref.srv
	s := &m.servers[i]
	parent := ""
	if t := s.threads; t.Parent != "" && slices.ContainsFunc(t.List.Rooms, func(r client.NotJoinedRoom) bool { return r.ID == ref.id }) {
		parent = t.Parent
	} else if e := s.learned.rooms[ref.id]; e != nil {
		parent = e.parent
	}
	// Another open room goes only once the view has moved: with its row gone
	// first, the first row would be in view, and so a recent room (B2).
	old := m.peek
	m.peek = &openRead{ref: ref, ask: true,
		room: newRoom(client.Room{ID: ref.id, Title: from.Title, Private: from.Private, Parent: parent})}
	m.cursorGo(ref)
	m.endPeek(old)
	m.peekLearned(i)
	m.reorder()
}

// peekLearned gives server i's open room the newest title, private flag and
// room that a list, an answer or `updated` gave it (learnList, learnTold);
// once those are forgotten it keeps the ones it has.
func (m *Shell) peekLearned(i int) {
	p := m.peek
	if p == nil || p.ref.srv != i {
		return
	}
	e, r := m.servers[i].learned.rooms[p.ref.id], p.room
	if e == nil {
		return
	}
	parent := cmp.Or(e.parent, r.parent)
	if r.title == e.title && r.private == e.private && r.parent == parent {
		return
	}
	p.room = newRoom(client.Room{ID: r.id, Title: e.title, Private: e.private, Parent: parent})
	m.reorder()
}

// syncPeek ends the read of a room that is no longer in view (B3).
func (m *Shell) syncPeek() {
	if m.peek != nil && m.cur != m.peek.ref {
		m.dropPeek()
	}
}

// dropPeek takes the open room away, its row and pane with it; the held
// records are the session's, and its draft stays its own.
func (m *Shell) dropPeek() {
	p := m.peek
	if p == nil {
		return
	}
	m.peek = nil
	m.endPeek(p)
	m.reorder()
}

// endPeek drops what the shell holds of the room p that was open to read;
// nil for none.
func (m *Shell) endPeek(p *openRead) {
	if p == nil {
		return
	}
	if m.roomOf(p.ref) == nil {
		delete(m.panes, p.ref)
		m.lay = nil
	}
	m.dropReadNote(p)
}

// dropReadNote takes p's text out of the status bar, if it is still there.
func (m *Shell) dropReadNote(p *openRead) {
	if p.note != nil && m.notice == p.note {
		m.notice = nil
	}
}

// dropJoining takes the `joining` text of p, joined now, out of the status
// bar, if it is still there (B19).
func (m *Shell) dropJoining(p *openRead) {
	if p.joining != nil && m.notice == p.joining {
		m.notice = nil
	}
}

// dropPeekOf is dropPeek for a room of server i: a sign-out, or another
// account (B4). What the account was told of joins goes too.
func (m *Shell) dropPeekOf(i int) {
	m.servers[i].unlisted = nil
	if m.peek != nil && m.peek.ref.srv == i {
		m.dropPeek()
	}
}

// sendRead asks server i's session to read room; false when its queue is
// full.
func (m *Shell) sendRead(i int, room string) bool {
	switch s := &m.servers[i]; {
	case m.askRead != nil:
		return m.askRead(i, room)
	case s.session != nil:
		return s.session.ReadRoom(room)
	}
	return true // no session to ask
}

// askPeek asks for the read of a room just opened. Update calls it after
// watchCurrent: the session reads only the room it watches. An open says
// nothing, unless the queue is full (B13).
func (m *Shell) askPeek() tea.Cmd {
	p := m.peek
	if p == nil || !p.ask || m.cur != p.ref {
		return nil
	}
	p.ask = false
	if !m.sendRead(p.ref.srv, p.ref.id) {
		p.quiet = false // no read was asked
		return m.readSay(busyText)
	}
	return nil
}

// readSay shows a text of the open room's read, taken away with the room.
func (m *Shell) readSay(text string) tea.Cmd {
	cmd := m.say(text, stWarn)
	m.peek.note = m.notice
	return cmd
}

// waitText is what a long server wait says, with the time left (B11).
func (m *Shell) waitText() string {
	p := m.peek
	secs := int((p.waitTo.Sub(m.clock()) + time.Second - 1) / time.Second)
	return m.roomName(p.ref.srv, p.ref.id).String() + ": the server asks to wait " + strconv.Itoa(secs) + "s"
}

// readAgain is R, or Enter on the room open (B2, B12, B13): the read runs
// again, or the bar says why not.
func (m *Shell) readAgain() tea.Cmd {
	p := m.peek
	s := &m.servers[p.ref.srv]
	switch gateStateOf(s, m.gateStub(gaRetryRow) || m.askRead != nil) {
	case gsEnded, gsSignedOut:
		return m.notSignedIn(s)
	}
	switch {
	case s.state != client.Live:
		// The session keeps the ask and reads once it is live.
		if !m.sendRead(p.ref.srv, p.ref.id) {
			return m.readSay(busyText)
		}
		return m.readSay("reads again once connected")
	case p.unavailable:
		return m.readSay(unavailableText)
	case p.running:
		if p.byKey {
			// The key took the text away; the read still runs.
			return m.readSay("reading again" + m.glyphs().ell)
		}
		return nil
	case p.waitTo.After(m.clock()):
		return m.readSay(m.waitText())
	}
	if !m.sendRead(p.ref.srv, p.ref.id) {
		return m.readSay(busyText)
	}
	p.running, p.byKey = true, true
	if p.failed {
		if pane := m.panes[p.ref]; pane != nil {
			pane.retrying, pane.dirty = true, true
		}
	}
	return m.readSay("reading again" + m.glyphs().ell)
}

// roomReading applies how the read of server i's open room goes (B11,
// B13); a room not in view changes nothing.
func (m *Shell) roomReading(i int, ev client.RoomReading) tea.Cmd {
	p := m.peek
	ref := roomRef{i, ev.RoomID}
	if p == nil || p.ref != ref || m.cur != ref || !m.reading() {
		return nil
	}
	if ev.State == client.ReadReading {
		p.running, p.failed, p.unavailable = true, false, false
		p.waitTo = time.Time{}
		return nil
	}
	p.running = false
	if pane := m.panes[ref]; pane != nil && pane.retrying {
		pane.retrying, pane.dirty = false, true
	}
	byKey, quiet := p.byKey, p.quiet
	p.byKey, p.quiet = false, false
	switch ev.State {
	case client.ReadUpToDate:
		p.failed, p.unavailable, p.loaded = false, false, true
		p.waitTo = time.Time{}
		// M3.10j1, B5, B7: the message a link names is looked for now, and
		// while it is waited for no read says `nothing new`.
		waiting := m.msgWait != nil && m.msgWait.ref == ref
		if waiting {
			m.msgWait.read = true
		}
		if byKey && !quiet && !waiting && !ev.Newer {
			return m.readSay("nothing new")
		}
		m.dropReadNote(p)
	case client.ReadFailed:
		p.failed = true
		if ev.RetryIn > 0 {
			p.waitTo = m.clock().Add(ev.RetryIn)
			return m.readSay(m.waitText())
		}
		why := m.serverText(ev.Message)
		if why == "" {
			why = m.serverText(ev.Reason)
		}
		return m.readSay("can't read " + m.roomName(i, ev.RoomID).String() + ": " + why + m.glyphs().sep + "R tries again")
	case client.ReadUnavailable:
		p.failed, p.unavailable = false, true
		return m.readSay(unavailableText)
	}
	return nil
}

// peekState forgets how the open room's read went when its connection
// goes: the session reads it again once live. The read's text goes with a
// live connection; one said since (`reads again once connected`) stays.
// connState has not run yet, so the server's state is the one before.
func (m *Shell) peekState(i int, st client.State) {
	p := m.peek
	if p == nil || p.ref.srv != i || st == client.Live {
		return
	}
	p.running, p.unavailable, p.byKey, p.quiet = false, false, false, false
	p.waitTo = time.Time{}
	if m.servers[i].state == client.Live {
		m.dropReadNote(p)
	}
}

// openEmpty reports a room open to read of which nothing was ever read,
// whether or not a view has come: its pane says `loading…`, or that no read
// will come (loadingLines), above any notices and posts of yours in it
// (B11, B23).
func (m *Shell) openEmpty() bool {
	if !m.reading() || m.peek.loaded || m.peek.failed {
		return false
	}
	p := m.panes[m.cur]
	return p == nil || p.view == nil || len(p.view.Rows) == 0
}

// openLine is the line above the input while a room is open to read
// (B10): one row, the reply bar's place.
func (m *Shell) openLine(w int) line {
	g := m.glyphs()
	rest := ": new messages don't show"
	if w < openShortWidth {
		rest = ""
	}
	l := line{glyph("not joined", stAsk), glyph(rest, stPlain), glyph(g.sep+"/join", stFaint)}
	return l.fit(w)
}

// openLineShown reports the line above the input drawn: a room open to
// read is in view, not joined as far as anyone has said (B20), outside
// the compact layout.
func (m *Shell) openLineShown() bool {
	return m.reading() && !m.notListed(m.cur) && !m.welcome && !m.compact()
}

// forgetUnlisted forgets the joins that had no row, when a room list made
// after them still lacks the room: it is open to read again (B20).
func (m *Shell) forgetUnlisted(i int, ev client.RoomsListed) {
	if ev.Partial {
		return
	}
	s := &m.servers[i]
	for id := range s.unlisted {
		if !slices.ContainsFunc(ev.Joined, func(r client.Room) bool { return r.ID == id }) {
			delete(s.unlisted, id)
		}
	}
}

// Writes (B7).

// notListed reports a room you joined that has no row yet (B20).
func (m *Shell) notListed(ref roomRef) bool {
	return m.servers[ref.srv].unlisted[ref.id]
}

// peekRefusal is what a write refused in a room open to read says (B7):
// its action's own words when the session ended, signed out or has no
// connection to be had, else that the room is not joined.
func (m *Shell) peekRefusal(a gateAct) tea.Cmd {
	ref := m.cur
	s := &m.servers[ref.srv]
	switch gateStateOf(s, m.gateStub(a) || m.askRead != nil) {
	case gsEnded, gsSignedOut, gsNotConnected:
		switch a {
		case gaMute:
			return m.sayErr(s.name().String() + " is not connected: nothing sent.")
		case gaMarkRead:
			return m.say("not connected", stPlain)
		}
		return m.notSignedIn(s)
	}
	if m.notListed(ref) {
		return m.sayErr(m.roomName(ref.srv, ref.id).String() + " is not listed yet, nothing sent")
	}
	return m.sayErr("not joined, nothing sent" + m.glyphs().sep + "/join first")
}

// peekKey is a key of selection mode in a room open to read: a write is
// refused at the press, before a bar, a picker or a question (B7), and R
// reads the room again, whatever row is selected (B12).
func (m *Shell) peekKey(a action) (cmd tea.Cmd, handled bool) {
	if !m.reading() || !m.selecting() {
		return nil, false
	}
	switch a {
	case actRetry:
		return m.readAgain(), true
	case actMarkRead:
		return m.peekRefusal(gaMarkRead), true
	case actReply, actThreadFrom, actReact, actEditPost, actDelete, actMove:
		return m.peekRefusal(gaMessage), true
	}
	return nil, false
}

// peekCommand runs a command line typed in a room open to read (B7, B8):
// handled reports that the line ends here; otherwise it runs as anywhere.
// r is the line's local row, nil for one that would go to the server.
func (m *Shell) peekCommand(text, name string, f []string, r *row) (cmd tea.Cmd, handled bool) {
	switch name {
	case "/join":
		if r == nil {
			// Here, also when the server takes commands and lacks rooms.
			return m.joinLine(text, f), true
		}
		return nil, false
	case "/help":
		// It works as anywhere; but once the server's frame lacks rooms
		// nothing typed goes there.
		if r == nil && m.lacksRooms(m.cur.srv) {
			return m.helpLine(text, f), true
		}
		return nil, false
	case "/status":
		// It changes nothing of the room, so on a server that lacks status
		// it goes as a command, as anywhere (B8); not once the frame lacks
		// rooms.
		if r != nil || !m.lacksRooms(m.cur.srv) {
			return nil, false
		}
	case "/read":
		if len(f) != 2 || f[1] != "all" {
			return m.peekRefusal(gaMarkRead), true
		}
	case "/mute", "/unmute":
		return m.peekRefusal(gaMute), true
	case "/thread", "/rename", "/topic", "/invite", "/remove", "/leave":
		return m.peekRefusal(gaCommand), true
	}
	if r == nil && !keptBack(name) {
		return m.peekRefusal(gaCommand), true // a server command
	}
	return nil, false
}

// openRoomName names the open room as the switcher and the sidebar do.
func (m *Shell) openRoomName() sanitize.Safe {
	return m.roomName(m.peek.ref.srv, m.peek.ref.id)
}
