package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The follow of /join (slice M3.1d4, docs/briefs/M3.1d4.md): the room a
// /join joined opens once it is a row of its server's sidebar, unless the
// user edited the draft or moved to another room first. A line that ends in
// `already in` moves the view through it too (joinFind). The pattern is
// /add-server's (following, followAdded, editEndsFollow in signin.go).

// joinFollow is the wait of the newest /join (B7): it starts at Enter on
// the line (B1) and ends with the open or with any of B2, B3, B8 and B9.
type joinFollow struct {
	srv int
	// room and key are known once the join is queued (queueJoin); keyed
	// says so. A room and no key: the line ended in `already in`, the room
	// is a row, and only the move is to come (joinFind;
	// fix-join-before-live-listing, F5). seen: an OutboxChanged listed the entry, so its absence
	// later means it was discarded (B9). replied: the join's answer came,
	// so the entry has left the outbox with it (B8).
	room string
	key  uint64
	// create: the follow of a /create or /create-private (slice M3.2a2,
	// B4), or of a /thread (slice M3.7a1, B9); its room is known at the
	// create's result, not before.
	create bool
	// name: a create's name as the texts show it, for its `created #x`
	// (B5): `#x` as typed, or a thread's full name.
	name    string
	keyed   bool
	seen    bool
	replied bool
	// dropped: the connection ended after the answer, the row there then;
	// the reconnect's room list must still have it (B8).
	dropped bool
	// bar: its `joining #ops…` notice, taken down when the room opens or
	// the answer comes, so no text says it still waits.
	bar *barNotice
}

// endBar takes the follow's own `joining` notice off the status bar.
func (f *joinFollow) endBar(m *Shell) {
	if f.bar != nil && m.notice == f.bar {
		m.notice = nil
	}
}

// startJoinFollow begins the follow of a /join line of server i, replacing
// the one before (B7); the line keeps it in joinWait.f. A create whose
// follow ended before its result says nothing at the result while a newer
// line's waiting text holds the bar (roomSetDone; slice M3.2a2, B5).
func (m *Shell) startJoinFollow(i int) *joinFollow {
	m.jf = &joinFollow{srv: i}
	return m.jf
}

// endJoinFollow ends the follow when it is server i's (any server for i < 0).
func (m *Shell) endJoinFollow(i int) {
	if m.jf != nil && (i < 0 || m.jf.srv == i) {
		m.endFollow()
	}
}

// endFollow ends the follow. A create's follow ended after its result,
// whose bar went then, says `created #x` at the end of the update (slice
// M3.2a2, B5): the room was created, whatever ends the wait for its row.
// One ended before the result says so at the result (roomSetDone).
func (m *Shell) endFollow() {
	if f := m.jf; f != nil && f.create && f.replied {
		m.createdSay = f.name
	}
	m.jf = nil
}

// userMoved ends the waits that a move of the view to another room ends:
// /add-server's (B8 of M2.3f) and /join's (B3 of M3.1d4). Opening the
// switcher or the sidebar cursor ends only /add-server's (B8 of M2.3f):
// /join's open waits under them (B5) and ends when they move the view.
func (m *Shell) userMoved() {
	m.following = false
	m.endedByUser()
}

// endedByUser ends the follow for an edit or a move (B2, B3).
func (m *Shell) endedByUser() { m.endFollow() }

// joinFailed ends the follow of the join with key, which failed in
// server i's outbox (B9): the failure path drops the entry before
// joinOutbox looks, also when the first snapshot that lists it has it
// failed.
func (m *Shell) joinFailed(i int, key uint64) {
	if f := m.jf; f != nil && f.srv == i && f.keyed && f.key == key {
		m.jf = nil
	}
}

// joinSettle drops a follow that has nothing left to wait for: its line
// ended with a text, no join and no move (a warning, an error). A follow
// waits while its line waits for the listing, and once its room is known.
func (m *Shell) joinSettle() {
	f := m.jf
	if f == nil || f.keyed || f.room != "" {
		return
	}
	for _, w := range m.servers[f.srv].joins {
		if w.f == f {
			return
		}
	}
	m.jf = nil
}

// editEndsJoinFollow ends the follow that msg, a key, a paste, the
// editor's return or a path that Tab fills in, found there (before: the
// follow before the update) when it changed the draft (was: the draft before
// it): B2, as editEndsFollow counts it. A follow
// started by the update itself, by the Enter that queued the line and
// cleared it (B1), is no edit's.
func (m *Shell) editEndsJoinFollow(msg tea.Msg, was []rune, before *joinFollow) {
	if before != nil && m.jf == before && m.draftEdited(msg, was) {
		m.endedByUser()
	}
}

// loseJoinFollow ends an answered follow of server i when the connection
// ends with the room not a row then (B8): the row's state at the
// disconnect counts, not at the answer. A row there keeps the follow, as
// its open waits only for an overlay (B5), until the reconnect is live
// (joinState). A relist on a connection that stays up (Listing, then
// Live) is no end (found by the second code review).
func (m *Shell) loseJoinFollow(i int) {
	f := m.jf
	if f == nil || f.srv != i || !f.replied {
		return
	}
	if m.roomOf(roomRef{i, f.room}) == nil {
		m.endFollow()
	}
	f.dropped = true
}

// joinState ends a follow the lost connection kept when server i is live
// again with a room list that lacks its row (B8).
func (m *Shell) joinState(i int) {
	f := m.jf
	if f == nil || f.srv != i || !f.replied {
		return
	}
	if f.dropped && m.roomOf(roomRef{i, f.room}) == nil {
		m.endFollow()
	}
	f.dropped = false
}

// joinOutbox ends the follow when its entry was discarded (B9): in server
// i's outbox as the session sent it. An entry not listed yet is no end;
// one listed, then gone before the answer, was discarded. (A failure ends
// it in commandsFailed, joinFailed.)
func (m *Shell) joinOutbox(i int, done []client.MembershipDone, sets []client.RoomSetDone) {
	f := m.jf
	if f == nil || f.srv != i || !f.keyed || f.replied {
		return
	}
	for _, d := range done {
		if d.Key == f.key {
			return // the entry left with its answer
		}
	}
	for _, d := range sets {
		if d.Key == f.key {
			return // a create's, the same
		}
	}
	for _, e := range m.servers[i].outbox {
		if e.Key == f.key {
			f.seen = true
			return
		}
	}
	if f.seen {
		m.jf = nil
	}
}

// joinAnswered applies the answer d of a join of server i to the follow
// (B8, B10): it reports whether the follow was this join's, in which case
// the answer shows no `joined`. An error ends the follow.
func (m *Shell) joinAnswered(i int, d client.MembershipDone, failed bool) bool {
	f := m.jf
	if f == nil || !f.keyed || f.srv != i || f.key != d.Key {
		return false
	}
	if failed {
		f.endBar(m)
		m.jf = nil
		return true
	}
	// Answered: later snapshots no longer list it, which is no discard;
	// its row there, the open is due, maybe after an overlay (B5).
	f.replied = true
	f.endBar(m)
	return true
}

// joinFollows reports a follow that waits to open room of server i.
func (m *Shell) joinFollows(i int, room string) bool {
	f := m.jf
	return f != nil && f.srv == i && f.room != "" && f.room == room
}

// followJoined opens the room of the follow once it is a row of its
// server's sidebar, when the input or selection mode is on top: under an
// overlay, a popup or a question it waits (B5). The open moves the view as
// the switcher does, keeps the mode (B6), and shows no `joined` (B10). The
// move of a line that ended in `already in` is the same, and its text stays;
// it ends when the room leaves first.
//
// N156: the spec does not say whether room_update joined comes before or
// with the join's answer; either order opens the room, with no text.
func (m *Shell) followJoined() {
	f := m.jf
	if f == nil || f.room == "" {
		return
	}
	ref := roomRef{f.srv, f.room}
	if m.roomOf(ref) == nil {
		// The joined row, not the one open to read (M3.10i).
		if !f.keyed {
			m.jf = nil // it was a row, and left
		}
		return
	}
	if !m.viewMayMove() {
		return
	}
	m.jf = nil
	f.endBar(m)
	if f.keyed && !f.replied {
		// Its answer is still to come: it says nothing (B10).
		s := &m.servers[f.srv]
		if n, ok := s.cmds[f.key]; ok {
			n.quiet = true
			s.cmds[f.key] = n
		}
	}
	m.goTo(ref)
	m.chosen, m.openedNow = true, true // the user's choice (B6)
}
