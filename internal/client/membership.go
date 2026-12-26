package client

import (
	"encoding/json/jsontext"
	"errors"

	"github.com/laraande/apron-tui/internal/proto"
)

// The join and leave writes of docs/DESIGN.md §5.4 (slice M3.1d1, B1, B2):
// room_join and room_leave (§4.2.2) are outbox writes that set state,
// checked before each write and built from the state then, each in the
// queue of its room, so a leave waits behind the room's unsent posts. The
// room joins and leaves the sidebar only through room_update joined and
// left (§4.2.3), as ever: the end event changes no row.

// ErrBadRoomID is the error of a join or leave of a room_id that is not a
// valid ID (§2.1).
var ErrBadRoomID = errors.New("client: not a valid room_id")

// MembershipDone is a join or leave that ended: its result came (Err
// nil), or the server's error ended it, which is no failed entry (B2), or
// its check found it done already, with nothing sent (Err nil), or it was
// never written for a server without rooms (N146). One that fails as any
// outbox entry fails (retry_after three times, an invalid reply, the 60 s
// rule, another user, too large to write) stays a failed entry, and one the user
// discards ends with no MembershipDone.
type MembershipDone struct {
	Key  uint64
	Room string
	// Join: it was a join; else a leave.
	Join bool
	// Err is the server's error, or the client's own for a connection
	// without rooms (ErrNoRooms as its message; N146); nil for a result.
	// Its message is server text: sanitize it before display.
	Err *proto.Error
}

// JoinRoom adds a join of room to the outbox and returns its key at once:
// it waits in the room's queue and is written when the connection is live
// and signed in (docs/DESIGN.md §5.4).
func (s *Session) JoinRoom(room string) (uint64, error) {
	return s.membership(room, true)
}

// LeaveRoom adds a leave of room to the outbox, as JoinRoom does a join:
// it waits behind the room's unsent posts.
func (s *Session) LeaveRoom(room string) (uint64, error) {
	return s.membership(room, false)
}

func (s *Session) membership(room string, join bool) (uint64, error) {
	if !proto.ValidOpaqueID(room) {
		return 0, ErrBadRoomID
	}
	return s.enqueue(membershipWrite{room: room, join: join})
}

// membershipWrite is room_join or room_leave as an outbox write that sets
// state.
type membershipWrite struct {
	roomsWrite
	room string
	join bool
}

type membershipParams struct {
	RoomID string `json:"room_id"`
}

func (w membershipWrite) method() string {
	if w.join {
		return proto.MethodRoomJoin
	}
	return proto.MethodRoomLeave
}
func (w membershipWrite) queue() string           { return w.room }
func (w membershipWrite) joinsRoom() bool         { return w.join }
func (membershipWrite) creates() bool             { return false }
func (w membershipWrite) build(*sessionState) any { return membershipParams{w.room} }

// check is step 1 of §5.4 (B1): a join is done when the room is joined,
// a leave when it is not; the joined rooms are the rows of the sidebar.
// There is no "changed meanwhile": the newest intent for a room is the
// one the queue's order gives. The rows say so only once this connection
// listed the rooms for this account: live without a listing (N62, also
// after another account's listing was refused, N84), they may be the last
// connection's, the previous account's or what messages taught, so the
// write is sent and the server decides (found by the second code review).
func (w membershipWrite) check(st *sessionState) verdict {
	if w.join {
		// a joined room with no row, held or dropped, is not a join
		// that holds: it is sent, and its result gives the room its row.
		if rowed, known := st.side.joined(w.room); known && rowed {
			return holds
		}
		return sendIt
	}
	if joined, known := st.joinedRoom(w.room); known && !joined {
		return holds
	}
	return sendIt
}

// joined reports whether room is a joined room, a row of the sidebar, with
// known false when the rows do not say: live without this connection's
// listing (N62, N84) they may be the last connection's, the previous
// account's or what messages taught. The checks that read what the session
// holds of a room as current read it here (the join's and leave's, and the
// change's of a room, M3.2a1).
func (sb *sidebar) joined(room string) (joined, known bool) {
	if !sb.listed {
		return false, false
	}
	return sb.rows[room] != nil, true
}

// joinedRoom is sidebar.joined, counting a joined room with no row, held
// or dropped, as joined too: past the room limit it is joined,
// and a queued leave of it is sent.
func (st *sessionState) joinedRoom(room string) (joined, known bool) {
	joined, known = st.side.joined(room)
	if known && !joined && st.joinedNoRow(room) {
		joined = true
	}
	return joined, known
}

// done is the end event of e's write, with err (nil for a result).
func (w membershipWrite) done(key uint64, err *proto.Error) MembershipDone {
	return MembershipDone{Key: key, Room: w.room, Join: w.join, Err: err}
}

// resultEnd (slice M3.1d1, B2): the result is {} (§4.2.2); the room comes
// or goes by room_update.
func (w membershipWrite) resultEnd(l *loop, e *entry, _ jsontext.Value) func() {
	l.s.ob.memberships = append(l.s.ob.memberships, w.done(e.key, nil))
	if !w.join {
		return nil
	}
	// a room you joined always gets a row.
	room := w.room
	return func() { l.ownRoom(room) }
}

// errorEnd (slice M3.1d1, B2): any error ends a join or leave; no failed
// entry, the UI says the error.
func (w membershipWrite) errorEnd(ob *outbox, e *entry, err *proto.Error) {
	ob.memberships = append(ob.memberships, w.done(e.key, err))
}

// holdsEnd: a result, with nothing sent (slice M3.1d1, B2).
func (w membershipWrite) holdsEnd(ob *outbox, e *entry) {
	ob.memberships = append(ob.memberships, w.done(e.key, nil))
}

func (w membershipWrite) view(v *OutboxEntry) { v.Room = w.room }
