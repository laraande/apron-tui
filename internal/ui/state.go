package ui

import (
	"context"
	"log/slog"
	"maps"
	"slices"

	"github.com/laraande/apron-tui/internal/store"
)

// note writes one line to the server's read-state log (Server.ReadLog);
// nothing without one.
func (s *server) note(msg string, args ...any) {
	if s.rlog != nil {
		s.rlog.Log(context.Background(), slog.LevelInfo, msg, args...)
	}
}

// The saved state (docs/DESIGN.md §6.2, §8.4; slice M2.2f3): the room
// current in the last run comes back as current, and each room's read
// cursor places its "new messages" divider when it opens, as where you
// read to last time. The same cursor starts the room's count in the
// session (Config.SavedReads, N96; fix-closed-app-unread): what came while
// apron-tui was closed is unread.

// loadState reads server i's saved state for its user, once signed in
// (prev is the user_id before; same: the same account under a new one,
// N70): the read cursors, and the last run's room while the user has not
// moved. The cursors of this run stay, whether saved or not (found by the
// code and spec reviews: a process that saves nothing lost them at each
// reconnect). Once the user chose a room elsewhere, the server's last
// room is no longer theirs (found by the reviews).
func (m *Shell) loadState(i int, prev string, same bool) {
	s := &m.servers[i]
	if s.saved == nil || s.youID == "" {
		s.savedRead = nil
		return
	}
	keep := prev == s.youID || same
	if same && prev != s.youID && s.saving() && len(s.saved.Reads(s.youID)) == 0 && s.saved.ActiveRoom(s.youID) == "" {
		// D§5.7 step 1 (N70): the new user_id takes the old one's state,
		// as the session's checkpoints (found by the reviews).
		for room, id := range s.savedRead {
			s.saved.SetRead(s.youID, room, id)
		}
		if a := s.saved.ActiveRoom(prev); a != "" {
			s.saved.SetActiveRoom(s.youID, a)
		}
	}
	fresh := s.saved.Reads(s.youID)
	if fresh == nil {
		fresh = map[string]store.LogID{}
	}
	if keep {
		for room, id := range s.savedRead {
			fresh[room] = max(fresh[room], id)
		}
	}
	s.savedRead = fresh
	for _, room := range slices.Sorted(maps.Keys(fresh)) {
		s.note("saved", "room", room, "r", fresh[room])
	}
	room := s.saved.ActiveRoom(s.youID)
	s.note("saved-active", "room", room)
	switch {
	case m.moved && m.cur.srv != i && room != "" && s.saving():
		s.saved.SetActiveRoom(s.youID, "")
	case room != "" && !m.moved && m.restore == (roomRef{}) && !s.restoreRead:
		m.restore = roomRef{i, room}
	}
	s.restoreRead = true // the last run's room: at the first sign-in only
}

// restoreEnds forgets the last run's room once its server is live
// without it after a full listing: it is not restored later, nor watched
// (found by the code and spec reviews). A server without a room list
// learns its rooms after Live (N6), so the room may come yet (found by
// the re-check of the review fixes).
func (m *Shell) restoreEnds(i int) {
	if m.restore.id != "" && m.restore.srv == i && m.servers[i].listed && m.roomOf(m.restore) == nil {
		m.restore = roomRef{}
	}
}

// forgetRead forgets a room's saved cursor when its log started over
// (N3): the new log's ids would not pass it (found by the code review).
func (m *Shell) forgetRead(s *server, room string) {
	if _, ok := s.savedRead[room]; !ok {
		return
	}
	delete(s.savedRead, room)
	s.note("state-forget", "room", room)
	if s.saving() {
		s.saved.SetRead(s.youID, room, 0)
	}
}

// divFor is where the divider goes when the current room r comes into
// view: at R, or where the last run read to when that is below it
// (D§4.5), but no earlier than your newest message in (saved, R]: a
// message you posted from another client means you read the room up to it
// (N128, refining N96). You are who the pane draws as you (the view's
// You, else the server's), as for divAt. own is that message's id, 0 for
// none.
func (m *Shell) divFor(r *room) (div, own store.LogID) {
	div = r.read.r
	s := &m.servers[m.cur.srv]
	sv := s.savedRead[m.cur.id]
	if sv <= 0 || sv >= div {
		return div, 0
	}
	div = sv
	you := s.youID
	if p := m.panes[m.cur]; p != nil && p.you() != "" {
		you = p.you()
	}
	if you == "" {
		return div, 0
	}
	// Only the items the pane holds (N128); unsent posts are notices.
	items := m.items()
	for k := len(items) - 1; k >= 0; k-- {
		it := &items[k]
		if !it.message() || it.userID != you || it.key.id > r.read.r {
			continue
		}
		if it.key.id <= sv {
			break
		}
		return it.key.id, it.key.id
	}
	return div, 0
}

// saving reports whether server s saves its state.
func (s *server) saving() bool { return s.saved != nil && s.youID != "" && !s.noSave }

// saveRead saves that room of server s is read up to id, when that is
// past what is saved: what the last run read to, or this run.
func (m *Shell) saveRead(s *server, room string, id store.LogID) {
	if s.savedRead[room] >= id {
		return
	}
	if s.savedRead == nil {
		s.savedRead = map[string]store.LogID{}
	}
	s.savedRead[room] = id
	if s.saving() {
		s.note("state-save", "room", room, "r", id)
		s.saved.SetRead(s.youID, room, id)
	}
}

// passSaved saves the current room as read up to id, its newest message,
// drawn while in view, though R is there already, as what a room holds at
// start (N96; found by the hand check: such a room was never saved).
func (m *Shell) passSaved(id store.LogID) {
	m.saveRead(&m.servers[m.cur.srv], m.cur.id, id)
}

// saveActive saves the current room once the user chose one: on its
// server as active_room, and on the others none, so that the next start
// restores this one. Until the user moves, the last run's room stays
// saved.
func (m *Shell) saveActive() {
	if !m.moved || m.cur == m.active || m.roomOf(m.cur) == nil {
		return
	}
	m.active = m.cur
	for i := range m.servers {
		s := &m.servers[i]
		if !s.saving() {
			continue
		}
		room := ""
		if i == m.cur.srv {
			room = m.cur.id
		}
		s.saved.SetActiveRoom(s.youID, room)
	}
}
