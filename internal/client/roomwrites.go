package client

import (
	"encoding/json/jsontext"
	"errors"

	"github.com/laraande/apron-tui/internal/proto"
)

// The room writes of docs/DESIGN.md §5.4 (slice M3.2a1,
// docs/briefs/M3.2a1.md): room_set creates a room or changes its title and
// description (§4.2.4), and room_join and room_leave with a user_id add and
// remove someone (§4.2.2). They take room IDs, user IDs and field values,
// never the text or the name of a command that asks for them (B8, DESIGN
// §8.15 "Names").

// createQueue is the queue a top-level create waits in: no room's, as the
// name write's (B1). A room_id cannot hold a NUL (§2.4).
const createQueue = "\x00create"

// Errors of a room write that is refused when asked for (B4).
var (
	// ErrBadUserID is the error of an add or remove of a user_id that is
	// not a valid ID (§2.4).
	ErrBadUserID = errors.New("client: not a valid user_id")
	// ErrNoRoomFields is the error of a change that gives no field.
	ErrNoRoomFields = errors.New("client: a change needs a title or a description")
)

// RoomFields are the fields of a room that a create or a change gives: nil
// leaves one out, and a pointer to "" clears it (B2).
type RoomFields struct {
	Title, Description *string
}

// NewRoom is a room to create (B1). Parent "" makes a top-level room, else
// a thread of that room.
type NewRoom struct {
	Parent  string
	Private bool
	RoomFields
}

// RoomSetDone is a create or change of a room that ended: its result came
// (Err nil), or the server's error ended it, which is no failed entry (B4),
// or a change found its fields held already, with nothing sent (Holds), or
// it was never written for a server without rooms (N146).
type RoomSetDone struct {
	Key uint64
	// Create: it was a create; else a change.
	Create bool
	// Room is the room changed; for a create, the result's room_id, "" when
	// the result had none or an invalid one (§2.4), and on an error.
	Room string
	// Holds: a change whose fields the room's record had already before
	// any write of it ran (never written, or each write answered
	// retry_after, N113), counted from a retry as another user, which makes
	// it a new operation (§1.2); nothing was sent (B2). A change written before,
	// whose reply was lost and whose record then holds it, ran: it ends
	// with Holds false and Err nil, as a result does.
	Holds bool
	// Err is the server's error, or the client's own for a connection
	// without rooms (ErrNoRooms as its message; N146) or a server too old
	// for it (ErrOldServer; N158); nil for a result.
	// Its message is server text: sanitize it before display.
	Err *proto.Error
	// JoinRoom: a new thread that ended because the join it waited for
	// failed, of this room; Err is the join's error. "" for any other end.
	JoinRoom string
	// JoinNoReply: that join had no reply; Err is then empty, not nil.
	JoinNoReply bool
}

// MemberDone is an add or remove of someone that ended, as MembershipDone
// is a join or leave: its result came (Err nil), or the server's error
// ended it, which is no failed entry (B3), or it was never written for a
// server without rooms (N146) or too old for it (N158).
type MemberDone struct {
	Key  uint64
	Room string
	User string
	// Add: it was an add (room_join); else a remove (room_leave).
	Add bool
	// Err is the server's error, or the client's own (ErrNoRooms,
	// ErrOldServer; N158); nil for a result. Its message is server text: sanitize it before display.
	Err *proto.Error
}

// CreateRoom adds a create of a room to the outbox and returns its key at
// once. A top-level create waits in a queue of its own, a thread's behind
// its parent's unsent posts, and it is written when the connection is live
// and signed in. It opens nothing and checks nothing about Private (B1). A
// frame over proto.MaxFrameSize is not queued (*proto.TooLargeError).
func (s *Session) CreateRoom(n NewRoom) (uint64, error) {
	return s.createRoom(n, false)
}

// createRoom is CreateRoom; joins is CreateRoomJoining, for a thread.
func (s *Session) createRoom(n NewRoom, joins bool) (uint64, error) {
	if n.Parent != "" && !proto.ValidOpaqueID(n.Parent) || joins && n.Parent == "" {
		return 0, ErrBadRoomID
	}
	w := roomSetWrite{parent: n.Parent, private: n.Private, title: cloneStr(n.Title), desc: cloneStr(n.Description)}
	if !joins {
		return s.enqueue(w)
	}
	e := &entry{w: w, reqID: proto.NewRequestID(), built: w.build(nil), joining: true, joinDue: true}
	if _, err := proto.EncodeRequest(e.reqID, w.method(), e.built); err != nil {
		return 0, err
	}
	return s.add(e), nil
}

// UpdateRoom adds a change of room's title and description to the outbox,
// as CreateRoom does a create, behind the room's unsent posts. Nothing is
// sent when the room's record has the given fields already (B2).
func (s *Session) UpdateRoom(room string, f RoomFields) (uint64, error) {
	if !proto.ValidOpaqueID(room) {
		return 0, ErrBadRoomID
	}
	if f.Title == nil && f.Description == nil {
		return 0, ErrNoRoomFields
	}
	return s.enqueueMeasured(roomSetWrite{room: room, title: cloneStr(f.Title), desc: cloneStr(f.Description)})
}

// AddMember adds an add of user to room to the outbox: room_join with a
// user_id (§4.2.2), behind the room's unsent posts. It is sent whoever
// the session holds as a member (B3).
func (s *Session) AddMember(room, user string) (uint64, error) {
	return s.member(room, user, true)
}

// RemoveMember adds a remove of user from room, as AddMember does an add:
// room_leave with a user_id.
func (s *Session) RemoveMember(room, user string) (uint64, error) {
	return s.member(room, user, false)
}

func (s *Session) member(room, user string, add bool) (uint64, error) {
	if !proto.ValidOpaqueID(room) {
		return 0, ErrBadRoomID
	}
	if !proto.ValidOpaqueID(user) {
		return 0, ErrBadUserID
	}
	return s.enqueueMeasured(memberWrite{room: room, user: user, add: add})
}

// enqueueMeasured is enqueue for a write that sets state, not queued when
// its frame would exceed proto.MaxFrameSize (B4; P-m8): enqueue measures a
// creating write only, and the loop a write that sets state, which would
// fail it as TooLarge after it waited.
func (s *Session) enqueueMeasured(w write) (uint64, error) {
	if _, err := proto.EncodeRequest(proto.NewRequestID(), w.method(), w.build(nil)); err != nil {
		return 0, err
	}
	return s.enqueue(w)
}

func cloneStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// roomSetWrite is room_set as an outbox write: a create (room "") is a
// creating write; a change sets state.
type roomSetWrite struct {
	roomsWrite
	room, parent string
	private      bool
	title, desc  *string
}

type roomSetParams struct {
	RoomID       string  `json:"room_id,omitzero"`
	ParentRoomID string  `json:"parent_room_id,omitzero"`
	Title        *string `json:"title,omitzero"`
	Description  *string `json:"description,omitzero"`
	Private      bool    `json:"private,omitzero"`
}

func (roomSetWrite) method() string { return proto.MethodRoomSet }
func (w roomSetWrite) queue() string {
	switch {
	case w.room != "":
		return w.room
	case w.parent != "":
		return w.parent
	}
	return createQueue
}
func (w roomSetWrite) creates() bool { return w.room == "" }

// joinsFirst: a new thread joins its parent first (M3.10k2); a top-level
// create has no room to join, and a change joins nothing.
func (w roomSetWrite) joinsFirst() bool { return w.creates() && w.parent != "" }

func (roomSetWrite) joinFailed(done *JoinFailed) joinEnd {
	done.Creates++
	return joinEnds
}

// build is the params: only the fields given, and for a change never
// parent_room_id or private (§4.2.4; B1, B2).
func (w roomSetWrite) build(*sessionState) any {
	return roomSetParams{RoomID: w.room, ParentRoomID: w.parent, Title: cloneStr(w.title), Description: cloneStr(w.desc), Private: w.private}
}

// check is step 1 of §5.4 for a change (B2; N142: an exact comparison):
// done when each field given is the record's already, an absent one
// counting as "". The record is read only for a joined room on a listed
// connection, the rooms whose records the server keeps current (§4.2.1,
// §4.2.3); a room the session does not hold, has left or never
// joined, or holds without a record, is sent (found by the spec review).
// There is no step 2, "changed meanwhile": a change keeps no base, and the
// newest change wins, as the name's does (N142).
//
// A record that does not decode whole is sent, where roomOf and roomTitle
// keep what decoded: sending is the safe side of a check.
func (w roomSetWrite) check(st *sessionState) verdict {
	if w.room == "" {
		panic("a creating write is never checked")
	}
	if joined, _ := st.joinedRoom(w.room); !joined {
		return sendIt
	}
	info, ok := st.store.Room(w.room)
	if !ok || info.Record == nil {
		return sendIt
	}
	var rec struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if proto.Unmarshal(info.Record, &rec) != nil {
		return sendIt
	}
	if (w.title != nil && *w.title != rec.Title) || (w.desc != nil && *w.desc != rec.Description) {
		return sendIt
	}
	return holds
}

// memberWrite is room_join or room_leave with a user_id as an outbox write
// that sets state, but never checked against the members held, which may
// be a part of the list (N37; B3).
type memberWrite struct {
	roomsWrite
	room, user string
	add        bool
}

type memberParams struct {
	RoomID string `json:"room_id"`
	UserID string `json:"user_id"`
}

func (w memberWrite) method() string {
	if w.add {
		return proto.MethodRoomJoin
	}
	return proto.MethodRoomLeave
}
func (w memberWrite) queue() string           { return w.room }
func (memberWrite) creates() bool             { return false }
func (w memberWrite) build(*sessionState) any { return memberParams{w.room, w.user} }
func (memberWrite) check(*sessionState) verdict {
	return sendIt
}

// roomsWrite is what a join, leave and the writes of this file share: the
// rooms capability (N146), a check that reads no history (N143: a join or
// leave's reads only the sidebar rows, M3.1d1, B1; a change's the room's
// record, an add or remove's nothing, M3.2a1, B4), and a late N146 error
// that reaches them also under an id a retry replaced: it gives them a new id
// (§5.4), and the pending call is the only one this connection can answer.
type roomsWrite struct{}

func (roomsWrite) capability() string    { return "rooms" }
func (roomsWrite) readsNoHistory() bool  { return true }
func (roomsWrite) answersReplaced() bool { return true }

// minApron: a room change is below version 10 an older server's misread
// (room_set merge; a create is written whatever the version, N158, B9).
func (w roomSetWrite) minApron() int {
	if w.creates() {
		return 0
	}
	return 10
}

// minApron: version 7 gave room_join and room_leave a user_id (N158, B9).
func (memberWrite) minApron() int { return 7 }

// resultEnd (slice M3.2a1, B4): a room_set's result carries the room_id,
// and a room you made always gets a row.
func (w roomSetWrite) resultEnd(l *loop, e *entry, res jsontext.Value) func() {
	l.s.ob.roomsEnded(e, res, nil, false)
	if !w.creates() {
		return nil
	}
	room := roomResultID(res)
	if room == "" {
		return nil
	}
	return func() { l.ownRoom(room) }
}

// errorEnd (slice M3.2a1, B3, B4): any error ends a room_set; `unsupported`
// among them, and it is never sent again (N126).
func (roomSetWrite) errorEnd(ob *outbox, e *entry, err *proto.Error) {
	ob.roomsEnded(e, nil, err, false)
}

// holdsEnd: a room change holds already only when none of its writes ran:
// never written, or each answered retry_after (N113); else it ran (found by
// the code and spec reviews, and the re-check of their fixes).
func (roomSetWrite) holdsEnd(ob *outbox, e *entry) {
	ob.roomsEnded(e, nil, nil, e.writes == e.notRun)
}

func (memberWrite) resultEnd(l *loop, e *entry, res jsontext.Value) func() {
	l.s.ob.roomsEnded(e, res, nil, false)
	return nil
}

func (memberWrite) errorEnd(ob *outbox, e *entry, err *proto.Error) {
	ob.roomsEnded(e, nil, err, false)
}

// roomResultID is the room_id of a room_set result: "" when it has none or
// not a valid ID (§2.4; B1).
func roomResultID(res jsontext.Value) string {
	var r struct {
		RoomID string `json:"room_id"`
	}
	if proto.Unmarshal(res, &r) != nil || !proto.ValidOpaqueID(r.RoomID) {
		return ""
	}
	return r.RoomID
}

// roomsEnded reports e's end if it is a room_set or an add or remove:
// with its result res, or err (the server's, or the client's own), or as a
// change that holds already. false for any other entry. ob.mu held.
func (ob *outbox) roomsEnded(e *entry, res jsontext.Value, err *proto.Error, holds bool) bool {
	switch w := e.w.(type) {
	case roomSetWrite:
		d := RoomSetDone{Key: e.key, Create: w.creates(), Room: w.room, Holds: holds, Err: err}
		if w.creates() && err == nil && !holds {
			d.Room = roomResultID(res)
		}
		ob.roomSets = append(ob.roomSets, d)
	case memberWrite:
		ob.members = append(ob.members, MemberDone{Key: e.key, Room: w.room, User: w.user, Add: w.add, Err: err})
	default:
		return false
	}
	return true
}

func (w roomSetWrite) view(v *OutboxEntry) {
	v.Room, v.Create, v.Private = w.room, w.room == "", w.private
	if w.room == "" {
		v.Room = w.parent
	}
	v.Fields = RoomFields{Title: cloneStr(w.title), Description: cloneStr(w.desc)}
}

func (w memberWrite) view(v *OutboxEntry) { v.Room, v.User = w.room, w.user }
