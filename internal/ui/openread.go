package ui

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Reading a room or thread without joining it (slice M3.10i,
// docs/briefs/M3.10i.md; docs/DESIGN.md §6.4 "Reading without joining",
// spec 4.3): Enter in the switcher on one not joined puts it in view with a
// sidebar row of its own, asks its history (client.Session.ReadRoom) and
// joins nothing. One room is open so, the one in view; it is never in
// s.rooms, so roomOf, and with it unread counts, saved positions and most
// writes, does not see it. viewRoom does, for what draws it and for a post, a
// reply and a reaction, which join it first (slice M3.10k1), as an edit, a
// deletion and a new thread do (slice M3.10k2).

// openRead is the room open to read.
type openRead struct {
	ref roomRef
	// room is made from the listing's record; never in s.rooms.
	room *room
	// ask: ReadRoom is to be asked, once the session watches the room.
	ask bool
	// byKey: the running read's end answers the user, so it says `nothing
	// new` when nothing newer came (B13): R or Enter asked it, or /refresh,
	// also one typed while a read ran that nobody asked for (M4.1e1, B9).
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
// is none. What draws a room uses it, and the writes that join a room open
// to read first (M3.10k1, M3.10k2): any other write, an unread count or a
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
		if m.edit != nil && m.draftAt == m.peek.ref {
			m.edit.peek = false // M3.10k2, B16: it ends, not parked
		}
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
	cmd, _ := m.askAgain(false)
	return cmd
}

// refreshLine is /refresh (slice M4.1e1, B6 to B9,
// docs/briefs/M4.1e1.md): a local command (N116) that reads the room in
// view again where it is open to read, with R's words. Its line goes and is
// saved where a read was asked or already runs; refused, it stays.
func (m *Shell) refreshLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/refresh takes nothing after it", stWarn)
	}
	if !m.reading() {
		return m.say("only in a room not joined", stWarn)
	}
	cmd, asked := m.askAgain(true)
	if asked {
		m.remember(text)
		m.draft, m.back, m.inTop = nil, 0, 0
	}
	return cmd
}

// askAgain is readAgain, and whether a read was asked for or already runs.
// Typed as /refresh it also answers for a running read that no key asked
// for, whose end is then said as if one had (M4.1e1, B9).
func (m *Shell) askAgain(typed bool) (tea.Cmd, bool) {
	p := m.peek
	s := &m.servers[p.ref.srv]
	switch gateStateOf(s, m.gateStub(gaRetryRow) || m.askRead != nil) {
	case gsEnded, gsSignedOut:
		return m.notSignedIn(s), false
	}
	switch {
	case s.state != client.Live:
		// The session keeps the ask and reads once it is live.
		if !m.sendRead(p.ref.srv, p.ref.id) {
			return m.readSay(busyText), false
		}
		return m.readSay("reads again once connected"), true
	case p.unavailable:
		return m.readSay(unavailableText), false
	case p.running:
		if p.byKey || typed {
			// The key took the text away; the read still runs.
			p.byKey = true
			return m.readSay("reading again" + m.glyphs().ell), true
		}
		return nil, true
	case p.waitTo.After(m.clock()):
		return m.readSay(m.waitText()), false
	}
	if !m.sendRead(p.ref.srv, p.ref.id) {
		return m.readSay(busyText), false
	}
	p.running, p.byKey = true, true
	if p.failed {
		if pane := m.panes[p.ref]; pane != nil {
			pane.retrying, pane.dirty = true, true
		}
	}
	return m.readSay("reading again" + m.glyphs().ell), true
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
		text := "can't read " + m.roomName(i, ev.RoomID).String() + ": " + why
		if len(m.bottomPostsAt(ref)) == 0 {
			// Else Esc selects the unsent row, which R would send (M3.10k1,
			// B15).
			text += m.glyphs().sep + "R tries again"
		}
		return m.readSay(text)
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
	return m.sayRefused(m.peekRefused(a))
}

// peekRefused is peekRefusal's words.
func (m *Shell) peekRefused(a gateAct) *refusal {
	ref := m.cur
	s := &m.servers[ref.srv]
	switch gateStateOf(s, m.gateStub(a) || m.askRead != nil) {
	case gsEnded, gsSignedOut, gsNotConnected:
		switch a {
		case gaMute:
			return errRefusal(s.name().String() + " is not connected: nothing sent.")
		case gaMarkRead:
			return &refusal{why: "not connected", st: stPlain}
		}
		return notSignedInRefusal(s)
	}
	if m.notListed(ref) {
		return errRefusal(m.roomName(ref.srv, ref.id).String() + " is not listed yet, nothing sent")
	}
	return errRefusal("not joined, nothing sent" + m.glyphs().sep + "/join first")
}

// joinRefusal is why a write that joins the open room ref first can't start
// (slice M3.10k1, B6): the session ended or signed out says its own words,
// a server without rooms says so, and one not live that nothing is sent. no
// is false when it may start.
func (m *Shell) joinRefusal(ref roomRef, a gateAct) (cmd tea.Cmd, no bool) {
	if r := m.joinRefused(ref, a); r != nil {
		return m.sayRefused(r), true
	}
	return nil, false
}

// joinStopped is joinRefusal but for the connection: what stops a write also
// in a room joined meanwhile, which queues while not live (M3.10k3, B11).
func (m *Shell) joinStopped(ref roomRef, a gateAct) (cmd tea.Cmd, no bool) {
	if r := m.joinStops(ref, a); r != nil {
		return m.sayRefused(r), true
	}
	return nil, false
}

// signedOff reports the session of ref's server ended or signed out.
func (m *Shell) signedOff(ref roomRef, a gateAct) bool {
	switch gateStateOf(&m.servers[ref.srv], m.gateStub(a) || m.askRead != nil) {
	case gsEnded, gsSignedOut:
		return true
	}
	return false
}

// threadStranded reports the room in view a thread open to read whose room
// you have not joined, so no thread can start there (M3.10k2, B8).
func (m *Shell) threadStranded() bool {
	r := m.viewRoom(m.cur)
	if !m.reading() || r.parent == "" {
		return false
	}
	p, _ := m.threadParent(m.cur.srv, r)
	return m.roomOf(roomRef{m.cur.srv, p}) == nil && !m.servers[m.cur.srv].unlisted[p]
}

// strandedText is threadStranded's refusal.
const strandedText = "can't start a thread here: you have not joined its room"

// The question before a write joins a room open to read (slice M3.10k3,
// docs/briefs/M3.10k3.md).

// joinWords are a caller's words of the question: what joins, what y does
// with it (B5), and what a no says.
type joinWords struct{ doing, verb, no string }

const nothingSent = "nothing sent"

var (
	joinPost   = joinWords{"posting joins", "send", nothingSent}
	joinReact  = joinWords{"reacting joins", "react", nothingSent}
	joinRemove = joinWords{"removing it joins", "remove", nothingSent}
	// M3.10k2, B4, B5.
	joinEdit   = joinWords{"saving joins", "save", nothingSent}
	joinDelete = joinWords{"deleting joins", "delete", "not deleted"}
	joinThread = joinWords{"creating it joins", "create", nothingSent}
)

// asksJoin reports whether a write in room ref asks before it joins (B1,
// B3, B4): the room is open to read, the join is not confirmed already, and
// nothing you agreed to waits there for it.
func (m *Shell) asksJoin(ref roomRef) bool {
	return m.peeking(ref) && !m.notListed(ref) && !m.joinComing(ref)
}

// joinComing reports a join of room ref on its way (B3): a /join queued or
// not answered, or a write you agreed to that waits unwritten. A failed one
// that stays in the outbox asks again, unless R was just pressed on it. One
// you discarded counts for nothing, also when an event made before the
// discard brought it back.
func (m *Shell) joinComing(ref roomRef) bool {
	if m.joinWaiting(ref.srv, ref.id) {
		return true
	}
	s := &m.servers[ref.srv]
	coming := false
	// Agreed to or retried, and not in an outbox event yet.
	for _, room := range s.agreed {
		coming = coming || room == ref.id
	}
	for _, e := range s.outbox {
		if _, ok := s.agreed[e.Key]; ok || s.discarded[e.Key] || !e.Joins || entryRoom(e) != ref.id {
			continue
		}
		if e.State == client.Failed {
			return false
		}
		coming = coming || e.Written.IsZero()
	}
	return coming
}

// noteAgreed keeps that entry key of server i, not in the outbox's last
// event as it now is, joins room (B3).
func (m *Shell) noteAgreed(i int, key uint64, room string) {
	s := &m.servers[i]
	if s.agreed == nil {
		s.agreed = map[uint64]string{}
	}
	s.agreed[key] = room
}

// agreedSeen forgets the notes of noteAgreed that ev speaks for: an entry
// made by then, which it holds or which has ended, also one no event ever
// held (a reaction that was there already), and every one of a room whose
// join ended.
func (s *server) agreedSeen(ev client.OutboxChanged) {
	if len(s.agreed) == 0 {
		return
	}
	maps.DeleteFunc(s.agreed, func(k uint64, _ string) bool { return k <= ev.Last })
	ended := func(room string) {
		maps.DeleteFunc(s.agreed, func(_ uint64, r string) bool { return r == room })
	}
	for _, f := range ev.JoinsFailed {
		ended(f.Room)
	}
	for _, d := range ev.Memberships {
		ended(d.Room)
	}
}

// askJoin asks whether to join room ref, open to read, and then does send
// (B5-B9). Any key but y answers no. y checks again what changed while it
// asked, in the order of B11, a being the gate's action.
func (m *Shell) askJoin(ref roomRef, w joinWords, a gateAct, send func() tea.Cmd) {
	name := m.roomName(ref.srv, ref.id)
	was := m.writerIn(ref)
	rest := " and " + w.verb + "? y/N"
	short := "join " + name.String() + rest
	m.ask(&confirmState{
		question: w.doing + " " + name.String() + ", and its members see it: join and " + w.verb + "? y/N",
		short:    short,
		// B6: the name is cut, so that y/N shows.
		narrow: func(cells int) string {
			room := cells - sanitize.StringWidth("join "+rest)
			return "join " + strings.TrimRight(sanitize.Fit(name, room).String(), " ") + rest
		},
		anyNo:  true,
		settle: true,
		yes: func() tea.Cmd {
			if !m.sameWriter(ref, was) {
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			}
			if m.peeking(ref) {
				if cmd, no := m.joinRefusal(ref, a); no {
					return cmd
				}
			} else if cmd, no := m.joinStopped(ref, a); no {
				return cmd
			}
			if m.cur != ref || m.viewRoom(ref) == nil {
				return m.say("nothing sent: "+name.String()+" is no longer open", stPlain)
			}
			return send()
		},
		no: func() tea.Cmd { return m.say(w.no, stPlain) },
	})
}

// postingHint reports the empty input saying `posting joins` (M3.10k1,
// B16): a room open to read whose post would join it.
func (m *Shell) postingHint() bool {
	// M3.10k2, B15: not under an edit or a thread's title.
	if !m.reading() || m.asideOpen() || m.slash != nil || m.notListed(m.cur) || m.lacksRooms(m.cur.srv) {
		return false
	}
	switch gateStateOf(&m.servers[m.cur.srv], true) {
	case gsEnded, gsSignedOut:
		return false
	}
	return true
}

// noteJoinName keeps the name of room of server i, a write of which joins
// it: its row may be gone when the join's end is told.
func (m *Shell) noteJoinName(i int, room string) {
	s := &m.servers[i]
	if _, ok := m.rowOfRef(roomRef{i, room}); !ok {
		return
	}
	if s.joinNames == nil {
		s.joinNames = map[string]sanitize.Safe{}
	}
	s.joinNames[room] = m.roomName(i, room)
}

// joinedName names room of server i in the words of a write's join: as its
// row does, else as it was when the write was made.
func (m *Shell) joinedName(i int, room string) sanitize.Safe {
	if _, ok := m.rowOfRef(roomRef{i, room}); !ok {
		if n, ok := m.servers[i].joinNames[room]; ok {
			return n
		}
	}
	return m.roomName(i, room)
}

// joinWhy is why a write's join failed: the server's message, as /join
// shows it, or that none came (B13).
func (m *Shell) joinWhy(err *proto.Error) string {
	if err == nil {
		return "no reply in 30 s"
	}
	return m.errWords(err)
}

// joinWriteFailed says in the status bar that the join a write of server i
// waited for failed (B11, B12): once for a join; with the room in view a
// post's row says it. The `joining` text of a /join typed meanwhile is that
// line's: its own end takes it away. With a new thread ended too, the bar
// keeps the thread's words (M3.10k2, B10, roomSetDone).
func (m *Shell) joinWriteFailed(i int, f client.JoinFailed) tea.Cmd {
	words := "could not join " + m.joinedName(i, f.Room).String() + ": " + m.joinWhy(f.Err)
	away := m.cur != (roomRef{i, f.Room})
	switch {
	case f.Creates > 0:
		return nil
	case f.Reactions > 0:
		return m.say("reaction not sent: "+words, stWarn)
	case f.Post && away:
		return m.say("not sent: "+words, stWarn)
	case f.Edit && away:
		return m.say("not saved: "+words, stWarn) // M3.10k2, B12
	case f.Delete && away:
		return m.say("not deleted: "+words, stWarn)
	}
	return nil
}

// peekKey is a key of selection mode in a room open to read: a move and a
// mark are refused at the press, before a picker or a question (M3.10i B7;
// M3.10k1, B18; M3.10k2, B2); the other writes join first. R acts on a
// selected outbox row; on any other row, or none, it reads the room again
// (M3.10k1, B15).
func (m *Shell) peekKey(a action) (cmd tea.Cmd, handled bool) {
	if !m.reading() || !m.selecting() {
		return nil, false
	}
	switch a {
	case actRetry:
		if m.selOut() != nil {
			return nil, false
		}
		if it, cmd := m.allowed(actRetry); it == nil && m.selItem() != nil {
			return cmd, true
		}
		return m.readAgain(), true
	case actMarkRead, actMove:
		if m.selItem() != nil {
			_, cmd := m.allowed(a) // refused on every row
			return cmd, true
		}
		gate := gaMarkRead
		if a == actMove {
			gate = gaMessage
		}
		return m.peekRefusal(gate), true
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
