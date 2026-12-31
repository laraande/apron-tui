package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /join (slice M3.1d3, docs/briefs/M3.1d3.md, docs/DESIGN.md §8.7; spec
// 4.2.2): a join of a room of the current server, by its ID or name,
// through the outbox as a leave is (leaveLine). The name is looked up
// among the joined rooms, then as the ID of a known room not joined (slice
// M3.10d), then in the last listing of the rooms not joined; when none has
// it, the listing is asked for once and the name looked up again (B4, B5).
// While the connection is up but not live only a joined room's name acts at
// once, or that of the room open to read (joinHere); any other line waits
// for Live (N44), or for the end of an ask it made already, as at Live
// before a relist. A connection that ends meanwhile looks the name of a
// line that waits for Live up in what is kept. The room joins the sidebar
// with its room_update joined; slice M3.1d4 (docs/briefs/M3.1d4.md) opens
// it then, unless the user edited the draft or moved first; the move to a
// room joined already is made by the same follow (joinfollow.go).

// joinWait is a /join line that waits for the listing of the rooms not
// joined (B5, B6).
type joinWait struct {
	ref  roomRef // the room it was typed in
	text string  // the line, as it ran
	name string  // the name (B1)
	// begun: the listing's wait was seen, so an event that ends it ends
	// this line too; an event from before the ask does not.
	begun bool
	f     *joinFollow // the follow it started (B1, joinfollow.go)
	// forLive: the line was typed while the connection was up but not
	// live, so it asked nothing and waits for Live (fix-join-leave-signed-out,
	// F1, spec 4.2.1), whatever a known room or the last listing has under
	// its name (N44; fix-join-before-live-listing, F1); notJoinedEvent
	// leaves it to joinsState at Live and to the /join lines' ends in
	// sessionWaits, which look the name up at a drop (F3).
	forLive bool
}

// joinName is the name /join takes (B1): the rest of the line, spaces at
// either end dropped, and one leading # dropped; "" for none.
func joinName(text string) string {
	n := strings.TrimSpace(strings.TrimPrefix(text, "/join"))
	return strings.TrimSpace(strings.TrimPrefix(n, "#"))
}

// typedName is how a name as typed shows in the status bar (B10): # and
// the name, sanitized.
func typedName(name string) sanitize.Safe { return sanitize.Ident("#" + name) }

// joinLine is /join (B1-B5), through the gates of B3 in order.
func (m *Shell) joinLine(text string, _ []string) tea.Cmd {
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	name := joinName(text)
	if name == "" && (!ok || m.viewRoom(m.cur) == nil) {
		return m.say("/join takes a room name", stWarn)
	}
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	if name == "" && !m.reading() {
		return m.joinHere(i, text, true) // nothing to send (M3.10i, B18)
	}
	s := &m.servers[i]
	if m.refused(s, gaJoin) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	if name == "" || m.namesOpenRoom(i, name) {
		return m.joinHere(i, text, name == "")
	}
	w := joinWait{ref: m.cur, text: text, name: name, f: m.startJoinFollow(i)}
	// N44: before Live the joined rooms are not complete, so only a match
	// among them acts now: one of a room not joined could be joined in the
	// place of a joined room's name that the room list still brings.
	if !upNotLive(s.state) || len(m.joinedMatches(i, name)) > 0 {
		if cmd, found := m.joinFind(i, w, s.nj); found {
			// Settled here: an earlier wait of the line would settle it twice.
			if k := s.waitOf(w); k >= 0 {
				s.joins = slices.Delete(s.joins, k, k+1)
			}
			return cmd
		}
	}
	return m.joinAsk(i, w)
}

// namesOpenRoom reports name the ID or the title of the room of server i
// open to read, which no joined room's comes before (slice M3.10i, B18;
// N44).
func (m *Shell) namesOpenRoom(i int, name string) bool {
	if !m.reading() || m.cur.srv != i || len(m.joinedMatches(i, name)) > 0 {
		return false
	}
	t := sanitize.Ident(m.peek.room.title)
	return name == m.cur.id || t.Width() > 0 && nameIs(t.String(), name)
}

// joinHere is /join of the room in view (slice M3.10i, B18): bare, or with
// the open room's name or ID. A room open to read is joined by its ID, with
// no lookup, also when no list knows it any more; a joined one is already
// in.
func (m *Shell) joinHere(i int, text string, bare bool) tea.Cmd {
	ref := m.cur
	w := joinWait{ref: ref, text: text}
	name := m.roomName(i, ref.id)
	switch {
	case !m.reading() || bare && m.notListed(ref):
		m.joinAccepted(w)
		return m.say("already in "+name.String(), stFaint)
	case m.joinWaiting(i, ref.id):
		m.joinAccepted(w)
		cmd := m.say("joining "+name.String()+m.glyphs().ell, stPlain)
		for k, n := range m.servers[i].cmds {
			if n.join == ref.id {
				n.bar = m.notice // gone if the join is refused
				m.servers[i].cmds[k] = n
			}
		}
		m.peek.joining = m.notice
		return cmd
	}
	w.f = m.startJoinFollow(i)
	cmd := m.queueJoin(i, ref.id, name, w)
	m.peek.joining = w.f.bar // nil for one not queued
	return cmd
}

// joinWaiting reports a /join of room of server i queued and not answered. A
// write's join is none: a /join typed meanwhile is queued, so that its end is
// told whatever becomes of the write; the session sends one room_join for
// both (M3.10k1, B3).
func (m *Shell) joinWaiting(i int, room string) bool {
	s := &m.servers[i]
	for key, n := range s.cmds {
		if n.join == room && !slices.ContainsFunc(s.outbox, func(e client.OutboxEntry) bool { return e.Key == key && e.State == client.Failed }) {
			return true
		}
	}
	return false
}

// waitOf is the index in s.joins of the wait of w's line, the same text
// typed in the same room; -1 for none.
func (s *server) waitOf(w joinWait) int {
	return slices.IndexFunc(s.joins, func(o joinWait) bool { return o.ref == w.ref && o.text == w.text })
}

// joinLookup is what a name names on server i, at the first step that has
// it: the rooms joined (B4 step 1); a known room or thread not joined, by its
// exact room_id (M3.10d, B15); the rooms of the listing nj (B4 step 2). N44: a
// joined room's name comes before the room_id of a room not joined, and a
// known room's room_id before the title of a listed one.
func (m *Shell) joinLookup(i int, name string, nj client.NotJoined) (joined []roomRef, known bool, listed []client.NotJoinedRoom) {
	if joined = m.joinedMatches(i, name); len(joined) > 0 {
		return joined, false, nil
	}
	if m.servers[i].learned.rooms[name] != nil {
		return nil, true, nil
	}
	return nil, false, listedMatches(nj, name)
}

// joinFind looks w's name up (joinLookup) and acts on a hit: the line's
// follow moves the view to a room joined, a room not joined is queued, two
// or more matches warn. found is false for no match.
func (m *Shell) joinFind(i int, w joinWait, nj client.NotJoined) (cmd tea.Cmd, found bool) {
	typed := typedName(w.name).String()
	several := func(n int) tea.Cmd {
		return m.say(typed+" matches "+strconv.Itoa(n)+" rooms: use the room_id", stWarn)
	}
	refs, known, rooms := m.joinLookup(i, w.name, nj)
	if len(refs) > 1 {
		return several(len(refs)), true
	} else if len(refs) == 1 {
		ref := refs[0]
		name := m.roomName(i, ref.id)
		m.joinAccepted(w)
		// B11: the view moves only while this line's follow lasts; after
		// an edit or a move, or for an older line, it stays, and the
		// newest /join's follow is not ended by a move that is not made.
		// followJoined makes the move at the end of this update, or once
		// an overlay, a menu or a question closes
		// (fix-join-before-live-listing, F5).
		if w.f != nil && w.f == m.jf {
			w.f.room = ref.id
		}
		return m.say("already in "+name.String(), stFaint), true
	}
	if known {
		return m.queueJoin(i, w.name, m.apronRoom(roomRef{i, w.name}, &apronNames{titled: true}), w), true
	}
	if len(rooms) > 1 {
		return several(len(rooms)), true
	} else if len(rooms) == 1 {
		r := rooms[0]
		return m.queueJoin(i, r.ID, m.listedName(r), w), true
	}
	return nil, false
}

// joinedMatches are the rows of server i's sidebar a name points to (B4
// step 1): the room_id exactly, else the name the sidebar shows, case
// ignored, its leading # or lock ignored.
func (m *Shell) joinedMatches(i int, name string) []roomRef {
	if m.roomOf(roomRef{i, name}) != nil {
		return []roomRef{{i, name}}
	}
	var out []roomRef
	for _, row := range m.order {
		if row.ref.srv != i || row.open {
			continue
		}
		if nameIs(unlocked(m.roomOf(row.ref).label(m.glyphs(), row.thread).String()), name) {
			out = append(out, row.ref)
		}
	}
	return out
}

// listedMatches are the rooms of the listing nj a name points to (B4 step
// 2): the room_id exactly, else the title, case ignored, a leading # ignored.
// A room with no title matches by its ID only.
func listedMatches(nj client.NotJoined, name string) []client.NotJoinedRoom {
	for _, r := range nj.Rooms {
		if r.ID == name {
			return []client.NotJoinedRoom{r}
		}
	}
	var out []client.NotJoinedRoom
	for _, r := range nj.Rooms {
		t := sanitize.Ident(r.Title)
		if t.Width() == 0 {
			continue
		}
		if nameIs(t.String(), name) {
			out = append(out, r)
		}
	}
	return out
}

// nameIs reports whether a room shown as shown is named name (B4 steps 1
// and 2, one rule for both): case ignored, a leading # and the spaces
// after it ignored, as joinName drops them from the name typed.
func nameIs(shown, name string) bool {
	return strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(shown, "#")), name)
}

// listedName is a room of the listing named as the sidebar would draw it
// from its record (B10).
func (m *Shell) listedName(r client.NotJoinedRoom) sanitize.Safe {
	return newRoom(client.Room{ID: r.ID, Title: r.Title, Private: r.Private}).label(m.glyphs(), false)
}

// asksListing asks server i's session for the listing; false when it
// could not be asked.
func (m *Shell) asksListing(i int) bool {
	switch s := &m.servers[i]; {
	case m.askNotJoined != nil:
		return m.askNotJoined(i)
	case s.session != nil:
		return s.session.AskNotJoined()
	}
	return false
}

// joinAsk asks for the listing for w, whose name joinFind did not find
// (B5), and keeps the line while it waits. A listing that waits already is
// waited for, with no second ask.
func (m *Shell) joinAsk(i int, w joinWait) tea.Cmd {
	s := &m.servers[i]
	looking := m.say("looking for "+typedName(w.name).String()+m.glyphs().ell, stFaint)
	if f := w.f; f != nil && f == m.jf {
		// Its waiting text: a create's result keeps quiet while it holds
		// the bar (slice M3.2a2, B5).
		f.bar = m.notice
	}
	if k := s.waitOf(w); k >= 0 {
		// Enter again on the line that waits (B6 keeps it in the input):
		// it waits once (found by the M3.1d3 reviews), and the new Enter's
		// follow is the one that waits (M3.1d4, B1).
		s.joins[k].f = w.f
		return looking
	}
	if upNotLive(s.state) {
		// F1: the session asks only when Live (notJoinedCmd), so wait.
		w.forLive = true
		s.joins = append(s.joins, w)
		return looking
	}
	switch {
	case s.nj.Waiting:
		w.begun = true
	case slices.ContainsFunc(s.joins, func(o joinWait) bool { return !o.begun && !o.forLive }):
		// An ask is on its way for an earlier line: its event ends both.
	case !m.asksListing(i):
		return m.joinNoLookup(i, w, "the request could not be sent")
	}
	s.joins = append(s.joins, w)
	return looking
}

// upNotLive reports the states of a connection that is up but not live:
// a /join waits there for Live (F1).
func upNotLive(st client.State) bool {
	return st == client.AwaitServer || st == client.SigningIn || st == client.Listing
}

// takeForLive removes the lines of server i that wait for Live and
// returns them in order.
func (s *server) takeForLive() []joinWait {
	var waits []joinWait
	s.joins = slices.DeleteFunc(s.joins, func(w joinWait) bool {
		if w.forLive {
			waits = append(waits, w)
		}
		return w.forLive
	})
	return waits
}

// joinsState looks the lines of server i that wait for Live up again, in
// order, when it is (fix-join-leave-signed-out, F2): one that nothing has
// asks.
func (m *Shell) joinsState(i int) tea.Cmd {
	return m.settleForLive(i, func(w joinWait) tea.Cmd { return m.joinAsk(i, w) })
}

// loseForLive ends the lines of server i that wait for Live when the
// connection ends (fix-join-leave-signed-out, F3): a name found in what is
// kept ends its line as at Live does, and any other ends as an ask lost to
// the connection does (joinEnded; fix-join-before-live-listing, F3).
func (m *Shell) loseForLive(i int) tea.Cmd {
	return m.settleForLive(i, func(w joinWait) tea.Cmd {
		return m.joinEnded(i, w, client.NotJoined{Lost: client.LostConnection})
	})
}

// settleForLive settles the lines of server i that wait for Live, in the
// order typed: by joinNow, else by unfound. The bar ends with the last
// warning among their texts, if any: its line may be in no input and no
// history, so a later line's text must not hide it.
func (m *Shell) settleForLive(i int, unfound func(joinWait) tea.Cmd) tea.Cmd {
	var cmds []tea.Cmd
	var warned *barNotice
	for _, w := range m.servers[i].takeForLive() {
		w.forLive = false
		cmd, ended := m.joinNow(i, w)
		if !ended {
			cmd = unfound(w)
		}
		cmds = append(cmds, cmd)
		if n := m.notice; n != nil && n.st == stWarn {
			warned = n
		}
	}
	if warned != nil {
		m.notice = warned
	}
	return tea.Batch(cmds...)
}

// joinNow ends w, a line that waited for Live, when it can end with no
// ask: by the gates of B3, else by the lookup in N44's order in what is kept.
// ended is false for a name nothing has.
func (m *Shell) joinNow(i int, w joinWait) (cmd tea.Cmd, ended bool) {
	if cmd, ended = m.joinGatesAgain(i, false, false); ended {
		return cmd, true
	}
	return m.joinFind(i, w, m.servers[i].nj)
}

// joinGatesAgain are the gates of B3 checked again after a line's wait
// (DESIGN §8.7): a frame without rooms, then a sign-out, each known to the
// shell or, from the event that ended the wait, not yet (noRooms,
// signedOut). ended is true when one of them ends the line, with cmd its
// text.
func (m *Shell) joinGatesAgain(i int, noRooms, signedOut bool) (cmd tea.Cmd, ended bool) {
	s := &m.servers[i]
	switch {
	case m.lacksRooms(i) || noRooms:
		return m.say(s.name().String()+" has no rooms", stWarn), true
	case m.refused(s, gaJoin) || signedOut:
		return m.sayErr(s.name().String() + " is not signed in: nothing sent"), true
	}
	return nil, false
}

// endForLive ends the lines of server i that wait for Live because the
// session is another account's now (F4, B13): nothing is queued, a valid
// room_id included. The switcher's failed ask for threads goes too (slice
// M3.7a3, B6).
func (m *Shell) endForLive(i int) tea.Cmd {
	m.forgetUnsent(i)
	s := &m.servers[i]
	var cmds []tea.Cmd
	for _, w := range s.takeForLive() {
		cmds = append(cmds, m.say("could not look up "+typedName(w.name).String()+" on "+s.name().String()+": "+accountChanged, stWarn))
	}
	return tea.Batch(cmds...)
}

// accountChanged is why a listing could not be had once the session is
// another account's (B13).
const accountChanged = "you are signed in as another account now"

// joinNoLookup ends w when the listing could not be had (B5): a name that
// is a valid room_id is queued as typed, any other warns with the reason.
func (m *Shell) joinNoLookup(i int, w joinWait, reason string) tea.Cmd {
	if proto.ValidOpaqueID(w.name) {
		return m.queueJoin(i, w.name, typedName(w.name), w)
	}
	return m.say("could not look up "+typedName(w.name).String()+" on "+m.servers[i].name().String()+": "+reason, stWarn)
}

// listingFailure is why the ask that ended with ev gave no listing (B5);
// "" for an answer.
func (m *Shell) listingFailure(ev client.NotJoined) string {
	switch {
	case ev.NotSent == client.NotLive:
		return "not connected"
	case ev.NotSent != client.Sent:
		return "the request could not be sent"
	case ev.Err != nil:
		return m.errWords(ev.Err)
	case ev.NoAnswer:
		return "no answer"
	case ev.Bad:
		return "the answer was not understood"
	case ev.Lost != client.NotLost:
		if ev.Lost == client.LostAccount {
			return accountChanged // B13
		}
		return "the connection ended before it answered"
	}
	return ""
}

// answered reports whether ev holds an answer: no ask waits, and the last
// one did not fail.
func (m *Shell) answered(ev client.NotJoined) bool {
	return !ev.Waiting && m.listingFailure(ev) == ""
}

// notJoinedEvent keeps the last listing of server i and ends the lines
// that wait for it (B5): an event that says the wait began marks them, one
// that ends it, or an ask that sent nothing, ends them.
func (m *Shell) notJoinedEvent(i int, ev client.NotJoined) tea.Cmd {
	s := &m.servers[i]
	s.nj = ev
	m.learnList(i, listedRooms, ev, "")
	if m.answered(ev) {
		s.njHad = true // B5 (slice M3.1d5)
	}
	if len(s.joins) == 0 {
		return nil
	}
	if ev.Waiting {
		for k := range s.joins {
			s.joins[k].begun = !s.joins[k].forLive
		}
		return nil
	}
	var cmds []tea.Cmd
	was, waits := m.notice, s.joins
	s.joins = nil
	for _, w := range waits {
		if w.forLive {
			s.joins = append(s.joins, w) // no ask made yet (F1)
			continue
		}
		if !w.begun && ev.NotSent == client.Sent {
			s.joins = append(s.joins, w) // an event from before its ask
			continue
		}
		cmds = append(cmds, m.joinEnded(i, w, ev))
	}
	if len(cmds) > 0 {
		// A loss comes before the event that says what changed, and a failed
		// write before the connection's end; an event that says NotLive or
		// NoRooms comes after its own, and its Lost is an earlier ask's.
		m.joinSaid(i, was, ev.NotSent == client.SendFailed || ev.NotSent == client.Sent && ev.Lost != client.NotLost)
	}
	return tea.Batch(cmds...)
}

// joinEnded ends the wait of w when the listing's did, with ev (B5): the
// gates of B3 again, then the reason it failed, or the lookup again. A
// frame without rooms and a sign-out are read from ev.Lost too: the
// session sends ev before the event that changes the shell's state.
func (m *Shell) joinEnded(i int, w joinWait, ev client.NotJoined) tea.Cmd {
	s := &m.servers[i]
	if cmd, ended := m.joinGatesAgain(i, ev.NotSent == client.NoRooms || ev.Lost == client.LostNoRooms, ev.Lost == client.LostSignedOut); ended {
		return cmd
	}
	if reason := m.listingFailure(ev); reason != "" {
		if ev.Lost == client.LostAccount {
			// Another account now: nothing is queued as it, a valid ID
			// included, as /leave sends nothing then (second M3.1d3 code
			// review; B13 gives it its own words).
			return m.say("could not look up "+typedName(w.name).String()+" on "+s.name().String()+": "+reason, stWarn)
		}
		return m.joinNoLookup(i, w, reason)
	}
	if cmd, found := m.joinFind(i, w, ev); found {
		return cmd
	}
	if proto.ValidOpaqueID(w.name) {
		return m.queueJoin(i, w.name, typedName(w.name), w)
	}
	// N153 (B14): the listing may be partial without saying so (spec
	// 4.2.1), and there is no lookup by title: the interim answer is that
	// a name it lacks is no room; a room_id still joins by its ID.
	// B12 (slice M3.1d5): the hint, for this text only.
	return m.say("no room "+typedName(w.name).String()+" on "+s.name().String()+"; Ctrl+O lists the others", stWarn)
}

// dropJoins ends server i's waits when its session is replaced
// (causeReplaced). With signedOut it ends them all as a sign-out does,
// which no caller asks for now: event calls endWaits itself.
func (m *Shell) dropJoins(i int, signedOut bool) tea.Cmd {
	if signedOut {
		return m.endWaits(i, causeSignedOut)
	}
	return m.endWaits(i, causeReplaced)
}

// forgetJoins ends the lines of server i that wait for a listing, and
// forgets the listings kept, the threads' too, with no text: no other
// answer comes for them (B5, B3 step 4). The learned rooms go with them
// (M3.10d, B4).
func (m *Shell) forgetJoins(i int) {
	s := &m.servers[i]
	s.joins, s.nj, s.njHad = nil, client.NotJoined{}, false
	s.threads = client.RoomThreads{}
	// A new session has been handed nothing (M3.10e).
	s.askSent, m.asked = nil, askedFrom{}
	m.forgetLearned(i)
	m.dropQuotes(i) // M3.10m, B17
	m.forgetUnsent(i)
}

// signOutJoins is forgetJoins for a session that signed out or is Closed
// (B12), saying step 4's text when a line waited.
func (m *Shell) signOutJoins(i int) tea.Cmd {
	s := &m.servers[i]
	n := len(s.joins)
	m.forgetJoins(i)
	if n == 0 {
		return nil
	}
	return m.sayErr(s.name().String() + " is not signed in: nothing sent")
}

// queueJoin puts the join of room of server i into the outbox (B7): the
// line is saved, the draft cleared, and the bar says it waits.
func (m *Shell) queueJoin(i int, room string, name sanitize.Safe, w joinWait) tea.Cmd {
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.refused(s, gaJoin) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	var key uint64
	var err error
	if m.joinRoom != nil {
		key, err = m.joinRoom(i, room)
	} else {
		key, err = s.session.JoinRoom(room)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.joinAccepted(w)
	if f := w.f; f != nil && f == m.jf {
		f.room, f.key, f.keyed = room, key, true // B8: the entry's key
	}
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	cmd := m.say("joining "+name.String()+m.glyphs().ell, stPlain)
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, join: room, bar: m.notice}
	if f := w.f; f != nil && f == m.jf {
		f.bar = m.notice
	}
	return cmd
}

// joinAccepted ends a /join line typed in w.ref (B6): the line goes to
// that room's history, and its draft clears if it still holds the line. A
// draft edited meanwhile is left as it is. It reports whether the history
// saved the line.
func (m *Shell) joinAccepted(w joinWait) bool {
	same := func(d []rune) bool { return strings.TrimRightFunc(string(d), unicode.IsSpace) == w.text }
	switch {
	case m.draftAt == w.ref && m.slash != nil:
		// M4.1a2, B13: the command line first, then the draft it set aside.
		if same(m.draft) {
			return m.accepted(w.text)
		}
		if same(m.slash.aside.text.draft) {
			m.slash.aside = draftState{reply: keptByCommand(m.slash.aside.reply)}
		}
	case m.draftAt == w.ref && m.edit != nil:
		// An edit holds the line in the draft it set aside (M3.5a2, B5).
		if same(m.edit.aside.text.draft) {
			m.edit.aside = draftState{reply: keptByCommand(m.edit.aside.reply)}
		}
	case m.draftAt != w.ref && m.drafts[w.ref].edit != nil:
		if e := m.drafts[w.ref].edit; same(e.aside.text.draft) {
			e.aside = draftState{reply: keptByCommand(e.aside.reply)}
		}
	case m.draftAt == w.ref && same(m.draft):
		return m.accepted(w.text)
	case m.draftAt != w.ref:
		if d, ok := m.drafts[w.ref]; ok && same(d.text.draft) {
			m.clearParked(w.ref)
		}
	}
	k, ok := m.histKeyOf(w.ref)
	if !ok {
		return false
	}
	k.room = w.ref.id // a room gone from the sidebar keeps its own key
	m.history.add(k, w.text, m.historyLimit())
	return true
}
