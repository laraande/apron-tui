package client

import (
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The read cursor the server sends (§4.6; docs/DESIGN.md §4.5; slice
// M3.8a1, docs/briefs/M3.8a1.md): your own read_message_id for a room,
// from an activity notification, after the room is listed and whenever
// you read from another client (N14). R moves forward to it and it is
// saved; before R starts, it is kept and R starts there (unread.go).

// serverCursor is what the session keeps of a room's cursors, for a room
// the store holds only (B13).
type serverCursor struct {
	// top is the greatest received, which R starts from; last the latest
	// received, a repeat of which writes no log line (B5), unless last was
	// dropped (lastVoid) and the repeat is applied.
	top, last store.LogID
	lastVoid  bool
	// void: the room's log started over and R has not started again: a
	// cursor meanwhile may be the old log's, and is dropped (B14).
	void bool
}

// cursorTop is the room's greatest cursor kept; 0 for none.
func (st *sessionState) cursorTop(room string) store.LogID {
	if c := st.cursors[room]; c != nil {
		return c.top
	}
	return 0
}

// cursorOf is the room's entry, made when there is none.
func (st *sessionState) cursorOf(room string) *serverCursor {
	c := st.cursors[room]
	if c == nil {
		if st.cursors == nil {
			st.cursors = map[string]*serverCursor{}
		}
		c = &serverCursor{}
		st.cursors[room] = c
	}
	return c
}

// activity applies an activity notification (§4.6). Only the cursor of
// the current user_id is yours (B6), not one of an earlier user_id of the
// account (N70): others' change nothing, and the client shows no read
// receipts. A server that does not list activity, a room the store does
// not hold or, with rooms, one you have not joined, and a value that is
// no valid ID are ignored (B10).
func (l *loop) activity(f proto.Frame) {
	if l.store == nil || !l.server.HasCapability("activity") {
		return // N181: as room_update without rooms (N161)
	}
	a, err := proto.DecodeParams[proto.Activity](f)
	if err != nil {
		l.s.log.Debug("dropped invalid activity notification", "reason", err.Error())
		return
	}
	// N183: one with no from names nobody, so it is not yours.
	if a.From == nil || a.From.UserID == "" || a.From.UserID != l.st.userID || a.RoomID == "" {
		return
	}
	id, err := proto.ParseLogID(a.ReadMessageID)
	if err != nil || id <= 0 {
		return
	}
	// N182: aprond sends yours for a room you have not joined too.
	if _, held := l.store.Room(a.RoomID); !held || l.server.HasCapability("rooms") && !l.store.Joined(a.RoomID) {
		return
	}
	l.st.serverRead(a.RoomID, id)
}

// serverRead takes your cursor id for room. R never moves back (§4.6,
// B7); it moves forward also across messages that are not loaded, which
// you read elsewhere (B8), and above every message known here (B9).
// N184: an id that names no message the room holds is taken as it is.
// Mentions an edit added at or below R stay until drawn (B3, N99).
func (st *sessionState) serverRead(room string, id store.LogID) {
	c := st.cursorOf(room)
	repeat := c.last == id && c.lastVoid == c.void
	c.last, c.lastVoid = id, c.void
	var from, to store.LogID
	outcome := "dropped"
	if !c.void {
		c.top = max(c.top, id)
		rs := st.reads[room]
		switch {
		case rs == nil:
			outcome = "held"
		case id > rs.r:
			from, to, outcome = rs.r, id, "moved"
			rs.userRead(id)
		default:
			from, to, outcome = rs.r, rs.r, "already-there"
		}
		// Saved also when below R: the divider and the next start count
		// from it, as from any saved cursor below R (B7).
		st.saveRead(room, id)
		st.serverHas(room, id) // M3.8a2 B6, B7
	}
	if !repeat {
		st.note("cursor-received", "room", room, "id", id, "from", from, "to", to, "outcome", outcome)
	}
}
