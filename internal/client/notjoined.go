package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The rooms the account has not joined (slice M3.1d1,
// docs/briefs/M3.1d1.md; spec 4.2.1, docs/DESIGN.md §3, §8.4): the answer
// to room_list {filter:"not_joined", members:true}, kept by the session as
// a snapshot of its own beside RoomList and sent whole each time it
// changes. The UI asks (AskNotJoined): /join does, once per line, when a
// name is in no listing yet (slice M3.1d3).

// NotJoinedTimeout is how long the listing waits for its reply, as
// ext:command_list does (CommandListTimeout; B3). A reply after it is
// dropped.
const NotJoinedTimeout = CommandListTimeout

// MaxNotJoined is how many rooms the snapshot keeps (B4); NotJoined.More
// counts the rest.
const MaxNotJoined = 500

// NotJoined is the snapshot of the rooms not joined, whole (B4): sent when
// it changes, and for each ask that sent nothing.
type NotJoined struct {
	// Rooms are at most MaxNotJoined, in the server's order.
	Rooms []NotJoinedRoom
	// More counts the rooms of the answer left out of Rooms.
	More int
	// Waiting: an ask waits for its reply.
	Waiting bool
	// The last ask's failure, which keeps Rooms of the last answer: Err is
	// the server's error (its message is server text: sanitize it),
	// NoAnswer a wait that timed out, Bad a reply that is no result object,
	// Lost why a wait ended with no reply (slice M3.1d3, C10: told from an
	// answer, which has none of these). The next ask clears them.
	Err      *proto.Error
	NoAnswer bool
	Bad      bool
	Lost     LostWhy
	// NotSent says why the ask that came with this event sent nothing; it
	// is Sent for the other events.
	NotSent NotSent
}

func (NotJoined) event() {}

// RoomThreads is the snapshot of the threads not joined of one room, the
// room asked about last (slice M3.7a3, docs/briefs/M3.7a3.md, B1, B8;
// spec 4.2.1): a listing of the same kind as NotJoined, kept beside it,
// with its own request and waits.
type RoomThreads struct {
	// Parent is the room the threads are of; "" with nothing kept.
	Parent string
	// Answered: an answer for Parent is kept, also an empty one (B6).
	Answered bool
	// List is the threads and their ask, as NotJoined is the rooms'.
	// List.NotSent stays SendFailed until the next ask that is written.
	List NotJoined
}

func (RoomThreads) event() {}

// LostWhy says why the listing's wait ended with no reply (slice M3.1d3,
// C10). The event carries it because it comes before the event that says
// what changed (ServerChanged, StateChanged, IdentityChanged, SignedIn):
// the UI can't read the cause from its own state yet (found by the M3.1d3
// code review).
type LostWhy int

const (
	NotLost LostWhy = iota
	// LostConnection: the connection ended.
	LostConnection
	// LostNoRooms: a server frame without rooms (spec 3.1).
	LostNoRooms
	// LostSignedOut: the session signed out.
	LostSignedOut
	// LostAccount: another user_id came: a sign-in as another account,
	// or a user notification that changes you to another account on a
	// connection that stays live (§3.3.3). The UI queues no join for it,
	// as the line was typed as the account before (second M3.1d3 code
	// review); the UI says `you are signed in as another account now`
	// (B13).
	LostAccount
)

// NotJoinedRoom is a room not joined. Strings are server text.
type NotJoinedRoom struct {
	ID      string
	Title   string // "" when the record has none
	Private bool
	// Members is the member count: the distinct users of members that
	// count (store.MemberID), or member_count when larger (N35); -1 when the
	// record has no members.
	Members int
}

// notJoined is what the session keeps, in its sidebar (roomlist.go), whose
// hooks it follows: the hooks that empty it are the sidebar's.
type notJoined struct {
	rooms    []NotJoinedRoom
	more     int
	waiting  bool
	err      *proto.Error
	noAnswer bool
	bad      bool
	lost     LostWhy
	dirty    bool
	// decoded counts the records read in full, for the test of the work
	// bound.
	decoded int
}

func (n *notJoined) event(notSent NotSent) NotJoined {
	return NotJoined{Rooms: slices.Clone(n.rooms), More: n.more, Waiting: n.waiting, Err: n.err, NoAnswer: n.noAnswer, Bad: n.bad, Lost: n.lost, NotSent: notSent}
}

// send sends the snapshot when it changed.
func (n *notJoined) send(emit func(Event)) {
	if !n.dirty {
		return
	}
	n.dirty = false
	emit(n.event(Sent))
}

// clear empties the snapshot: no rooms, no error, no wait (B5).
// A wait that clear ends is Lost, for why.
func (n *notJoined) clear(why LostWhy) {
	if n.rooms == nil && n.more == 0 && !n.waiting && n.err == nil && !n.noAnswer && !n.bad {
		return
	}
	n.lost = NotLost
	if n.waiting {
		n.lost = why
	}
	n.rooms, n.more, n.waiting, n.err, n.noAnswer, n.bad = nil, 0, false, nil, false, false
	n.dirty = true
}

// endWait ends a wait with no error (B5): Lost with the connection.
func (n *notJoined) endWait() {
	if n.waiting {
		n.waiting, n.lost, n.dirty = false, LostConnection, true
	}
}

// joined takes the rooms of ids out (B5: room_update joined).
func (n *notJoined) joined(ids ...string) {
	if len(n.rooms) == 0 {
		return
	}
	k := len(n.rooms)
	n.rooms = slices.DeleteFunc(n.rooms, func(r NotJoinedRoom) bool { return slices.Contains(ids, r.ID) })
	if len(n.rooms) != k {
		n.dirty = true
	}
}

// threadList is the threads not joined the session keeps: of one room,
// parent, the last asked about (B8). It follows the hooks of the rooms'
// listing (roomlist.go).
type threadList struct {
	notJoined
	parent   string
	answered bool
	// unsent: the last ask for parent could not be written (B6).
	unsent bool
}

func (t *threadList) event(notSent NotSent) RoomThreads {
	if notSent == Sent && t.unsent {
		notSent = SendFailed
	}
	return RoomThreads{Parent: t.parent, Answered: t.answered, List: t.notJoined.event(notSent)}
}

// send sends the snapshot when it changed.
func (t *threadList) send(emit func(Event)) {
	if !t.dirty {
		return
	}
	t.dirty = false
	emit(t.event(Sent))
}

// clear forgets the threads, their room and the ask (B8). A wait that
// clear ends is Lost, for why.
func (t *threadList) clear(why LostWhy) {
	if t.parent == "" {
		return
	}
	lost := NotLost
	if t.waiting {
		lost = why
	}
	*t = threadList{notJoined: notJoined{lost: lost, dirty: true, decoded: t.decoded}}
}

// AskNotJoined asks the server for the rooms not joined (B3). It never
// blocks: false when the session's command queue is full, and nothing is
// asked. The answer is a NotJoined event: with Waiting while the request
// waits, then the snapshot; one that sent nothing says why in NotSent.
func (s *Session) AskNotJoined() bool {
	select {
	case s.cmds <- func(l *loop) { s.notJoinedCmd(l) }:
		return true
	default:
		return false
	}
}

// AskThreads asks the server for the threads of room parent not joined
// (slice M3.7a3, B1), as AskNotJoined does for the rooms: false when the
// session's command queue is full, or with no parent, which would ask for
// the server's rooms (spec 4.2.1). The answer is a RoomThreads event. An
// ask about another room than the last drops what was kept and the ask
// that waits (B8).
func (s *Session) AskThreads(parent string) bool {
	if parent == "" {
		return false
	}
	select {
	case s.cmds <- func(l *loop) { s.threadsCmd(l, parent) }:
		return true
	default:
		return false
	}
}

type notJoinedParams struct {
	ParentRoomID string `json:"parent_room_id,omitzero"`
	Filter       string `json:"filter"`
	Members      bool   `json:"members"`
}

// threadsCmd runs AskThreads on the session loop; l is nil between
// connections. An ask that is not live drops nothing (B8).
func (s *Session) threadsCmd(l *loop, parent string) {
	t := &s.st.side.threads
	switch {
	case l == nil || l.state != Live:
		s.emitFrom(l, t.event(NotLive))
		return
	case !l.server.HasCapability("rooms"):
		s.emitFrom(l, t.event(NoRooms))
		return
	case t.waiting && t.parent == parent:
		l.emit(t.event(AlreadyAsked))
		return
	}
	if t.parent != parent {
		if l.threadsReq != "" {
			l.forgetRequest(l.threadsReq)
			l.threadsReq = ""
		}
		*t = threadList{notJoined: notJoined{decoded: t.decoded}, parent: parent}
	}
	t.dirty = false
	call, err := l.request("", proto.MethodRoomList, notJoinedParams{ParentRoomID: parent, Filter: "not_joined", Members: true})
	if err != nil {
		l.s.log.Debug("not_joined room_list of a room not written", "err", err.Error())
		t.unsent, t.err, t.noAnswer, t.bad, t.lost = true, nil, false, false, NotLost
	} else {
		l.threadsReq = call.ID
		l.after(NotJoinedTimeout, call.ID)
		t.waiting, t.unsent, t.err, t.noAnswer, t.bad, t.lost = true, false, nil, false, false, NotLost
	}
	l.emit(t.event(Sent))
}

// notJoinedCmd runs AskNotJoined on the session loop; l is nil between
// connections.
func (s *Session) notJoinedCmd(l *loop) {
	nj := &s.st.side.nj
	notSent := Sent
	switch {
	case l == nil || l.state != Live:
		notSent = NotLive
	case !l.server.HasCapability("rooms"):
		notSent = NoRooms
	case nj.waiting:
		notSent = AlreadyAsked
	}
	if notSent == Sent {
		call, err := l.request("", proto.MethodRoomList, notJoinedParams{Filter: "not_joined", Members: true})
		if err != nil {
			l.s.log.Debug("not_joined room_list not written", "err", err.Error())
			notSent = SendFailed
		} else {
			l.njReq = call.ID
			l.after(NotJoinedTimeout, call.ID)
			nj.waiting, nj.err, nj.noAnswer, nj.bad, nj.lost = true, nil, false, false, NotLost
			nj.dirty = false
			l.emit(nj.event(Sent))
			return
		}
	}
	s.emitFrom(l, nj.event(notSent))
}

// listingOf is the listing that waits for request id, the rooms' or the
// threads', with its request's place; nil when id is neither's.
func (l *loop) listingOf(id string) (*notJoined, *string) {
	switch id {
	case "":
		return nil, nil
	case l.njReq:
		return &l.st.side.nj, &l.njReq
	case l.threadsReq:
		return &l.st.side.threads.notJoined, &l.threadsReq
	}
	return nil, nil
}

// notJoinedTimeout ends the wait for a reply; false when id is not a
// listing's request. The late reply is dropped (B3).
func (l *loop) notJoinedTimeout(id string) bool {
	nj, req := l.listingOf(id)
	if nj == nil {
		return false
	}
	*req = ""
	l.forgetRequest(id)
	if nj.waiting {
		nj.waiting, nj.noAnswer, nj.dirty = false, true, true
	}
	l.sendRooms()
	return true
}

// notJoinedReply handles the reply to a listing, the rooms' or the
// threads'; false when id is not one's request.
func (l *loop) notJoinedReply(id string, res jsontext.Value, err error) bool {
	nj, req := l.listingOf(id)
	if nj == nil {
		return false
	}
	*req = ""
	parent := ""
	if nj != &l.st.side.nj {
		parent = l.st.side.threads.parent
	}
	if !nj.waiting {
		return true // the wait ended meanwhile (B5)
	}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		nj.err = pe
	case errors.Is(err, proto.ErrInvalidReply):
		nj.bad = true // a reply that fits no shape of §1.1
	case err != nil:
		// The connection went: the wait ends with no error (B5), Lost.
		nj.lost = LostConnection
	default:
		rooms, more, users, ok := nj.parseUnder(res, parent, l.store.RemovedMember)
		if ok {
			nj.rooms, nj.more = rooms, more
			if parent != "" {
				l.st.side.threads.answered = true
			}
			// B4: the answer's users array is taken into the kept users
			// (spec 3.3.1) as a listing's is, under the users cap: the
			// complete objects replace, as noteNames does; the members[]
			// of the rooms are not merged. A newer name sends again the
			// joined rooms named after their people (N85) and your own
			// rename is told, as for a room_update.
			name, was := l.yourName()
			renamed := l.noteNames(users)
			l.noteYou(name, was)
			l.capUsers()
			l.resendPeople(renamed)
			nj.err, nj.noAnswer, nj.bad, nj.lost = nil, false, false, NotLost
		} else {
			nj.bad = true
		}
	}
	nj.waiting, nj.dirty = false, true
	l.sendRooms()
	return true
}

// parse reads the result of the rooms' listing (parseUnder).
func (n *notJoined) parse(res jsontext.Value) (out []NotJoinedRoom, more int, users []jsontext.Value, ok bool) {
	return n.parseUnder(res, "", nil)
}

// parseUnder reads the result of a listing (B4): the rooms in the server's
// order, at most MaxNotJoined, with the number left out. A record that is
// no object, has no valid room_id (§2.4) or repeats an earlier one is
// skipped. users is the result's users array, for the kept users. ok is
// false when the result is no object. The work is bounded by the frame, and
// at most MaxNotJoined records are read in full. With parent, only a record
// whose parent_room_id is parent counts (slice M3.7a3, B9): another is
// left out and not counted. removed reports the accounts the server removed,
// left out of the member counts (N74); nil: none.
func (n *notJoined) parseUnder(res jsontext.Value, parent string, removed func(string) bool) (out []NotJoinedRoom, more int, users []jsontext.Value, ok bool) {
	if res.Kind() != '{' {
		return nil, 0, nil, false
	}
	// Only not_joined and users are read: another field of the wrong type does not
	// make the answer bad.
	rl, err := proto.DecodeResult[struct {
		NotJoined []jsontext.Value `json:"not_joined"`
		Users     jsontext.Value   `json:"users"`
	}](res)
	if err != nil {
		return nil, 0, nil, false
	}
	// users of another type are ignored.
	if rl.Users.Kind() == '[' {
		_ = proto.Unmarshal(rl.Users, &users) // best effort
	}
	seen := map[string]bool{}
	for _, raw := range rl.NotJoined {
		var h struct {
			RoomID string         `json:"room_id"`
			Parent jsontext.Value `json:"parent_room_id"`
		}
		if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil || !proto.ValidOpaqueID(h.RoomID) || seen[h.RoomID] {
			continue
		}
		if parent != "" {
			var p string
			if proto.Unmarshal(h.Parent, &p) != nil || p != parent {
				continue
			}
		}
		seen[h.RoomID] = true
		if len(out) >= MaxNotJoined {
			more++
			continue
		}
		n.decoded++
		out = append(out, notJoinedRoom(h.RoomID, raw, removed))
	}
	return out, more, users, true
}

// notJoinedRoom reads a record's title, private flag and member count; a
// member of the wrong type leaves its field empty (as roomOf).
func notJoinedRoom(id string, raw jsontext.Value, removed func(string) bool) NotJoinedRoom {
	r, m := recordHead(id, raw)
	if v, has := m["members"]; has && v.Kind() == '[' {
		r.Members = countMembers(v, removed)
		// N35: member_count is the size of a truncated list.
		var c int
		if proto.Unmarshal(m["member_count"], &c) == nil && c > r.Members {
			r.Members = c
		}
	}
	return r
}

// recordHead reads a record's title and private flag, with Members -1, and
// gives the record's members by name, nil when raw is no object.
func recordHead(id string, raw jsontext.Value) (NotJoinedRoom, map[string]jsontext.Value) {
	r := NotJoinedRoom{ID: id, Members: -1}
	var m map[string]jsontext.Value
	if proto.Unmarshal(raw, &m) != nil {
		return r, nil
	}
	_ = proto.Unmarshal(m["title"], &r.Title)     // best effort: another type leaves it empty
	_ = proto.Unmarshal(m["private"], &r.Private) // best effort
	return r, m
}

// countMembers counts the distinct users of the members array v that count
// (store.MemberID, N35). Of each entry only the user_id is decoded, and the
// set of ids goes with the call.
func countMembers(v jsontext.Value, removed func(string) bool) int {
	var users []jsontext.Value
	if proto.Unmarshal(v, &users) != nil {
		return 0
	}
	ids := map[string]bool{}
	for _, u := range users {
		if uid, ok := store.MemberID(u, removed); ok {
			ids[uid] = true
		}
	}
	return len(ids)
}
