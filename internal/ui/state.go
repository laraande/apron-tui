package ui

import (
	"context"
	"log/slog"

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
// current in the last run comes back as current. Each room's read cursor
// is the session's to save (client.Saved, D-M1 of the M2 design review);
// it comes in the room's Unread (Saved) and places its "new messages"
// divider when it opens, as where you read to last time.

// loadState reads server i's saved room for its user, once signed in:
// the last run's room while the user has not moved. The same account
// under a new user_id (N70) finds the old one's, which its session copied
// before it told the change. Once the user chose a room elsewhere, the
// server's last room is no longer theirs (found by the reviews).
func (m *Shell) loadState(i int) {
	s := &m.servers[i]
	if s.saved == nil || s.youID == "" {
		return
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

// youIn is your user_id in room ref, as its pane draws you: the view's
// You, else the server's. `e` (edit.go) and the divider ask it.
func (m *Shell) youIn(ref roomRef) string {
	if p := m.panes[ref]; p != nil && p.you() != "" {
		return p.you()
	}
	if ref.srv >= 0 && ref.srv < len(m.servers) {
		return m.servers[ref.srv].youID
	}
	return ""
}

// writer is who a write in a room was begun as: your user_id by the server's
// sign-in and by the room's view (youIn), which may be behind it.
type writer struct{ server, view string }

// writerIn is who a write in room ref begins as now.
func (m *Shell) writerIn(ref roomRef) writer {
	w := writer{view: m.youIn(ref)}
	if ref.srv >= 0 && ref.srv < len(m.servers) {
		w.server = m.servers[ref.srv].youID
	}
	return w
}

// sameWriter reports that a write in room ref begun as was may still go: you
// are who began it. The server's user_id must be the one it was, and the
// view's too, or it has only caught up with the server's. A server's user_id
// not known then may only turn out to be the view's; one gone since refuses.
// With neither known then there is nothing to compare.
func (m *Shell) sameWriter(ref roomRef, was writer) bool {
	if was == (writer{}) {
		return true
	}
	now := m.writerIn(ref)
	server := now.server == was.server || was.server == "" && now.server == was.view
	view := now.view == was.view || was.server != "" && now.view == was.server
	return server && view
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
	sv := r.read.saved
	if sv <= 0 || sv >= div {
		return div, 0
	}
	div = sv
	you := m.youIn(m.cur)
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
