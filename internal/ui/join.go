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
// among the joined rooms, then in the last listing of the rooms not
// joined; when neither has it, the listing is asked for once and the name
// looked up again (B4, B5). The room joins the sidebar with its
// room_update joined; slice M3.1d4 (docs/briefs/M3.1d4.md) opens it then,
// unless the user edited the draft or moved first (joinfollow.go).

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
	// noLine: the switcher's Enter (slice M3.1d5, B10): no line was
	// typed, so no history entry and no draft to clear.
	noLine bool
	// forLive: the line was typed while the connection was up but not
	// live, so it asked nothing and waits for Live (fix-join-leave-signed-out,
	// F1, spec 4.2.1); notJoinedEvent leaves it to joinsState.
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

// joinSignedOut reports server s unable to take a join now (B3 step 4).
func (m *Shell) joinSignedOut(s *server) bool { return writeSignedOut(s, m.joinRoom != nil) }

// writeSignedOut reports server s unable to take a write now: a room write
// (join, create, leave, ...), a message, a command, /nick or a mark-read.
// stub: a test stands in for the session.
func writeSignedOut(s *server, stub bool) bool {
	// B12: a session that ended before any sign-in (Closed, such as a host
	// that is no Apron server) counts as signed out.
	return s.signedOut || s.state == client.Closed || s.session == nil && !stub
}

// joinLine is /join (B1-B5), through the gates of B3 in order.
func (m *Shell) joinLine(text string, _ []string) tea.Cmd {
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	name := joinName(text)
	if name == "" {
		return m.say("/join takes a room name", stWarn)
	}
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.joinSignedOut(s) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	w := joinWait{ref: m.cur, text: text, name: name, f: m.startJoinFollow(i)}
	if cmd, found := m.joinFind(i, w, s.nj); found {
		return cmd
	}
	return m.joinAsk(i, w)
}

// joinFind looks w's name up in the rooms of server i joined, then in the
// listing nj (B4 steps 1 to 3) and acts on a hit: the view moves to a room
// joined, a room of the listing is queued, two or more matches warn. found
// is false for no match. N44: an exact room_id wins within each step, but a
// joined room's name comes before a listed room's room_id (B4).
func (m *Shell) joinFind(i int, w joinWait, nj client.NotJoined) (cmd tea.Cmd, found bool) {
	typed := typedName(w.name).String()
	several := func(n int) tea.Cmd {
		return m.say(typed+" matches "+strconv.Itoa(n)+" rooms: use the room_id", stWarn)
	}
	if refs := m.joinedMatches(i, w.name); len(refs) > 1 {
		return several(len(refs)), true
	} else if len(refs) == 1 {
		ref := refs[0]
		name := m.roomName(i, ref.id)
		m.joinAccepted(w)
		// B11: the view moves only while this line's follow lasts; after
		// an edit or a move, or for an older line, it stays, and the
		// newest /join's follow is not ended by a move that is not made.
		if w.f != nil && w.f == m.jf {
			m.goTo(ref)
		}
		return m.say("already in "+name.String(), stFaint), true
	}
	if rooms := listedMatches(nj, w.name); len(rooms) > 1 {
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
	if m.index(roomRef{i, name}) >= 0 {
		return []roomRef{{i, name}}
	}
	var out []roomRef
	for _, row := range m.order {
		if row.ref.srv != i {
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

// joinAsk asks for the listing for w, which no room of the sidebar or the
// last listing has (B5), and keeps the line while it waits. A listing that
// waits already is waited for, with no second ask.
func (m *Shell) joinAsk(i int, w joinWait) tea.Cmd {
	s := &m.servers[i]
	looking := m.say("looking for "+typedName(w.name).String()+m.glyphs().ell, stFaint)
	if f := w.f; f != nil && f == m.jf {
		// Its waiting text: a create's result keeps quiet while it holds
		// the bar (slice M3.2a2, B5).
		f.bar = m.notice
	}
	if k := slices.IndexFunc(s.joins, func(o joinWait) bool { return o.ref == w.ref && o.text == w.text }); k >= 0 {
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

// joinsState acts on the lines of server i that wait for Live when it
// enters st (fix-join-leave-signed-out, F2, F3): Live looks them up again
// in order, a state that ends the connection ends them as an ask lost to
// it does. SignedOut and Closed are dropJoins's.
func (m *Shell) joinsState(i int, st client.State) tea.Cmd {
	s := &m.servers[i]
	switch st {
	case client.Live:
		var cmds []tea.Cmd
		for _, w := range s.takeForLive() {
			w.forLive = false
			if cmd, ended := m.joinGatesAgain(i, false, false); ended {
				cmds = append(cmds, cmd)
				continue
			}
			if cmd, found := m.joinFind(i, w, s.nj); found {
				cmds = append(cmds, cmd)
				continue
			}
			cmds = append(cmds, m.joinAsk(i, w))
		}
		return tea.Batch(cmds...)
	case client.Idle, client.Connecting, client.Backoff:
		// F3: as an ask lost to the connection ends (joinEnded), gates
		// first.
		var cmds []tea.Cmd
		for _, w := range s.takeForLive() {
			cmds = append(cmds, m.joinEnded(i, w, client.NotJoined{Lost: client.LostConnection}))
		}
		return tea.Batch(cmds...)
	}
	return nil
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
	case m.joinSignedOut(s) || signedOut:
		return m.sayErr(s.name().String() + " is not signed in: nothing sent"), true
	}
	return nil, false
}

// endForLive ends the lines of server i that wait for Live because the
// session is another account's now (F4, B13): nothing is queued, a valid
// room_id included.
func (m *Shell) endForLive(i int, reason string) tea.Cmd {
	s := &m.servers[i]
	var cmds []tea.Cmd
	for _, w := range s.takeForLive() {
		cmds = append(cmds, m.say("could not look up "+typedName(w.name).String()+" on "+s.name().String()+": "+reason, stWarn))
	}
	return tea.Batch(cmds...)
}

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
			return "you are signed in as another account now" // B13
		}
		return "the connection ended before it answered"
	}
	return ""
}

// notJoinedEvent keeps the last listing of server i and ends the lines
// that wait for it (B5): an event that says the wait began marks them, one
// that ends it, or an ask that sent nothing, ends them.
func (m *Shell) notJoinedEvent(i int, ev client.NotJoined) tea.Cmd {
	s := &m.servers[i]
	s.nj = ev
	if !ev.Waiting && ev.NotSent == client.Sent && m.listingFailure(ev) == "" {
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
	waits := s.joins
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
	return m.say("no room "+typedName(w.name).String()+" on "+s.name().String()+"; Ctrl+K lists rooms to join", stWarn)
}

// dropJoins ends the lines of server i that wait for a listing, and
// forgets the listing kept, when its session ends signed out or is
// replaced: no other answer comes for them (B5, B3 step 4). A sign-out or
// a Closed session (B12) says step 4's text for them.
func (m *Shell) dropJoins(i int, signedOut bool) tea.Cmd {
	s := &m.servers[i]
	n := len(s.joins)
	s.joins, s.nj, s.njHad = nil, client.NotJoined{}, false
	m.dropCreateChecks(i) // M3.2a2, B6
	m.endJoinFollow(i)    // B9: a sign-out, a closed or replaced session
	if n == 0 || !signedOut {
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
	if m.joinSignedOut(s) {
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
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, noLine: w.noLine}
	cmd := m.say("joining "+name.String()+m.glyphs().ell, stPlain)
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
	if w.noLine {
		return false
	}
	same := func(d []rune) bool { return strings.TrimRightFunc(string(d), unicode.IsSpace) == w.text }
	switch {
	case m.draftAt == w.ref && m.edit != nil:
		// An edit holds the line in the draft it set aside (M3.5a2, B5).
		if same(m.edit.aside.text) {
			m.edit.aside = draftState{}
		}
	case m.draftAt != w.ref && m.drafts[w.ref].edit != nil:
		if e := m.drafts[w.ref].edit; same(e.aside.text) {
			e.aside = draftState{}
		}
	case m.draftAt == w.ref && same(m.draft):
		return m.accepted(w.text)
	case m.draftAt != w.ref:
		if d, ok := m.drafts[w.ref]; ok && same(d.text) {
			delete(m.drafts, w.ref)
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
