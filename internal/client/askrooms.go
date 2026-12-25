package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The asks for rooms no list has named (slice M3.10e, brief
// docs/briefs/M3.10e.md; spec 4.2.1, docs/DESIGN.md §3, §4.3): the UI hands
// over the `#room_id` IDs on screen that it does not know, whole each time
// they change, and the session asks for one room at a time with room_list
// {room_id}, never joining. The reply is not applied to the store. A room of
// a room_update's updated that is outside the sidebar is told the same way,
// for its title (spec 4.2.3). The UI's Enter on an Apron link to a room it
// does not know asks too, about that one ID (AskRoom; slice M3.10j2, brief
// docs/briefs/M3.10j2.md): at most one such request at a time, and its
// outcome is told. Every function here but AskRooms and AskRoom runs on the
// loop goroutine.

// The bounds of one connection (B2).
const (
	// askSlots is how many asks wait at once, askMax how many are sent in
	// all, and MaxAskID the longest ID asked about, in bytes.
	askSlots = 4
	askMax   = 64
	MaxAskID = 256
)

// MaxRoomAskID is the longest ID the UI's Enter asks about, in bytes: a
// longer one can't become known (M3.10j2, B5).
const MaxRoomAskID = 4096

// userAskTimer is the key of the timeout of the Enter ask numbered n among
// the loop's timers; no request's id. One per number, so that a timeout
// already on its way ends no later ask.
func userAskTimer(n uint64) string { return "ask of a room " + strconv.FormatUint(n, 10) }

// AskOutcome is how the ask of AskRoom ended.
type AskOutcome int

const (
	// AskKnown: the room was told with RoomsNamed just before.
	AskKnown AskOutcome = iota
	// AskJoined: the answer or the session has it as joined.
	AskJoined
	// AskNotListed: the answer lacks the room.
	AskNotListed
	// AskRefused: Err is the server's error.
	AskRefused
	// AskUnreadable: the answer, or its record of the room, can't be used
	// (N197).
	AskUnreadable
	// AskNoAnswer: no reply within NotJoinedTimeout.
	AskNoAnswer
	// AskLost: there is no connection to ask on.
	AskLost
)

// RoomAsked is the outcome of an AskRoom. Ask is the number of the latest
// AskRoom that asked about the room or waited for the request. RetryIn is
// the wait a retry_after asked for, clamped; 0 else. Err's strings are server
// text.
type RoomAsked struct {
	RoomID  string
	Ask     uint64
	Outcome AskOutcome
	Err     *proto.Error
	RetryIn time.Duration
}

func (RoomAsked) event() {}

// userAsk is the one request of AskRoom: its room, the number of the latest
// ask and its request's id, "" until it is sent.
type userAsk struct {
	room string
	n    uint64
	req  string
}

// RoomsNamed tells of rooms not joined: the asked room of an ask's answer
// (Teach), or the rooms of a room_update's updated that are outside the
// sidebar, which only rename a room the UI knows already (B5, B12).
type RoomsNamed struct {
	Rooms []NamedRoom
	Teach bool
}

func (RoomsNamed) event() {}

// NamedRoom is one of them. Strings are server text.
type NamedRoom struct {
	ID      string
	Title   string // "" when the record has none
	Parent  string // a thread's room; "" when the record names none
	Private bool
}

// asks is what a connection keeps of its asks.
type asks struct {
	// sent are the IDs asked about as this account (B2, B4), the UI's Enter
	// asks too where an automatic one could repeat them (M3.10j2, B12);
	// count is how many automatic asks were sent on the connection.
	sent  map[string]bool
	count int
	// waiting are the asked rooms, by request id.
	waiting map[string]string
	// stopped: the server said to slow down, or ignores the filter: no more
	// asks on this connection (B7).
	stopped bool
	// late are the asks that timed out or were dropped and whose reply has
	// not come, by request id: at most askMax, as each was sent here. As a
	// history request that timed out (late.go), each stays a suspect at a
	// close on an oversized frame, and is not forgotten at the proto layer,
	// so that its reply ends the suspicion.
	late map[string]bool
	// user is the ask of the UI's Enter, nil for none.
	user *userAsk
}

// askTooLargeMax is how many connections in a row, with no automatic ask
// answered in between, may end on a frame over the read limit that may have
// been such an ask's answer before the session asks no more (B4).
const askTooLargeMax = 2

// AskRooms hands the session the IDs on screen to ask about, the topmost
// first; they replace those handed before. It never blocks. The session asks
// about each once, within the bounds above, on a live connection whose server
// has `rooms` and has answered with a full room list (B3, B4).
func (s *Session) AskRooms(ids []string) {
	s.askMu.Lock()
	s.askIDs = slices.Clone(ids)
	s.askMu.Unlock()
	select {
	case s.askPoke <- struct{}{}:
	default:
	}
}

func (s *Session) wanted() []string {
	s.askMu.Lock()
	defer s.askMu.Unlock()
	return s.askIDs
}

// AskRoom asks the server about room with room_list {room_id}, never
// joining, and tells the outcome as a RoomAsked event numbered n, after
// RoomsNamed when the room is now known (M3.10j2). One such request waits at
// a time: the same room again waits for it, for NotJoinedTimeout from now,
// and another room drops it, whose reply then does nothing. It is sent once
// the connection is live. It never blocks: false when the session's command
// queue is full, and nothing is asked.
//
// No RoomAsked comes for an ask that another room's replaced, for a room that
// is no valid ID or is over MaxRoomAskID bytes (the caller checks both), or
// when the session's part ends first: the connection, the account, or a
// server frame without `rooms`, each of which its own event tells.
func (s *Session) AskRoom(room string, n uint64) bool {
	select {
	case s.cmds <- func(l *loop) { s.askRoomCmd(l, room, n) }:
		return true
	default:
		return false
	}
}

// askRoomCmd runs AskRoom on the loop; l is nil between connections.
func (s *Session) askRoomCmd(l *loop, room string, n uint64) {
	if !proto.ValidOpaqueID(room) || len(room) > MaxRoomAskID {
		return
	}
	if l == nil {
		s.emitFrom(l, RoomAsked{RoomID: room, Ask: n, Outcome: AskLost})
		return
	}
	if u := l.asks.user; u != nil && u.room == room {
		l.dropTimer(userAskTimer(u.n))
		u.n = n
		l.after(NotJoinedTimeout, userAskTimer(n))
		return
	}
	l.dropUserAsk()
	l.asks.user = &userAsk{room: room, n: n}
	l.after(NotJoinedTimeout, userAskTimer(n))
	l.sendUserAsk()
}

// sendUserAsk writes the request of the UI's ask once the connection is live.
// N164: once sent, the automatic asks leave the ID alone on this connection;
// it is not counted among askMax, and needs no full room list.
func (l *loop) sendUserAsk() {
	u := l.asks.user
	if u == nil || u.req != "" || l.state != Live || l.server == nil || !l.server.HasCapability("rooms") {
		return
	}
	if len(u.room) <= MaxAskID { // no automatic ask takes a longer one
		l.asks.note(u.room)
	}
	call, err := l.request("", proto.MethodRoomList, askParams{RoomID: u.room})
	if err != nil {
		// The connection is going.
		l.s.log.Debug("room_list of a room not written", "err", err.Error())
		l.dropUserAsk()
		l.emit(RoomAsked{RoomID: u.room, Ask: u.n, Outcome: AskLost})
		return
	}
	u.req = call.ID
}

// dropUserAsk forgets the UI's ask and its request.
func (l *loop) dropUserAsk() {
	u := l.asks.user
	if u == nil {
		return
	}
	l.dropTimer(userAskTimer(u.n))
	if u.req != "" {
		l.conn.Forget(u.req)
	}
	l.asks.user = nil
}

// userAskTimeout ends the wait for the UI's ask; false when id is not its
// timer. A later reply is dropped.
func (l *loop) userAskTimeout(id string) bool {
	u := l.asks.user
	if u != nil && id == userAskTimer(u.n) {
		l.dropUserAsk()
		l.emit(RoomAsked{RoomID: u.room, Ask: u.n, Outcome: AskNoAnswer})
		return true
	}
	return strings.HasPrefix(id, "ask of a room ")
}

// userAskReply handles the reply to the UI's ask; false when id is not its
// request. A connection that went says so by its state. It leaves
// askTooLarge alone, which counts the automatic asks' answers only.
func (l *loop) userAskReply(id string, res jsontext.Value, err error) bool {
	u := l.asks.user
	if u == nil || u.req == "" || u.req != id {
		return false
	}
	l.dropTimer(userAskTimer(u.n))
	l.asks.user = nil
	if errors.Is(err, proto.ErrClosed) {
		return true
	}
	out := RoomAsked{RoomID: u.room, Ask: u.n}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		out.Outcome, out.Err = AskRefused, pe
		if pe.Code == proto.CodeRetryAfter {
			out.RetryIn = clampedWait(pe)
		}
		l.asks.stopOn(pe)
	case err != nil:
		out.Outcome = AskUnreadable
	default:
		out.Outcome = l.askAnswer(u.room, res)
	}
	l.emit(out)
	return true
}

// note marks room as asked about on this connection.
func (a *asks) note(room string) {
	if a.sent == nil {
		a.sent, a.waiting, a.late = map[string]bool{}, map[string]string{}, map[string]bool{}
	}
	a.sent[room] = true
}

// stopOn stops the automatic asks after a refusal that says to (B7).
func (a *asks) stopOn(pe *proto.Error) {
	switch pe.Code {
	case proto.CodeRetryAfter, proto.CodeUnsupported, proto.CodeDenied:
		a.stopped = true
	}
}

// askStep sends asks while there are free slots, the first IDs handed over
// first. It runs after each turn of the loop.
func (l *loop) askStep() {
	l.sendUserAsk() // first, so that no automatic ask repeats it
	a := &l.asks
	if a.stopped || l.st.askTooLarge >= askTooLargeMax || len(a.waiting) >= askSlots || a.count >= askMax || l.state != Live || !l.listed ||
		l.server == nil || !l.server.HasCapability("rooms") {
		return
	}
	for _, id := range l.s.wanted() {
		if len(a.waiting) >= askSlots || a.count >= askMax {
			return
		}
		if a.sent[id] || len(id) > MaxAskID || !proto.ValidOpaqueID(id) || l.st.side.rows[id] != nil {
			continue
		}
		l.askRoom(id)
	}
}

type askParams struct {
	RoomID string `json:"room_id"`
}

// askRoom writes the ask for room: room_id alone, with no filter, so that
// joined and not_joined are told apart.
func (l *loop) askRoom(room string) {
	a := &l.asks
	a.note(room)
	a.count++
	call, err := l.request("", proto.MethodRoomList, askParams{RoomID: room})
	if err != nil {
		// The connection is going, and its end says so.
		l.s.log.Debug("room_list of a room not written", "err", err.Error())
		return
	}
	a.waiting[call.ID] = room
	l.after(NotJoinedTimeout, call.ID)
}

// askTimeout ends the wait for a reply; false when id is no ask's. A later
// reply is dropped (B6).
func (l *loop) askTimeout(id string) bool {
	if _, ok := l.asks.waiting[id]; !ok {
		return false
	}
	delete(l.asks.waiting, id)
	l.asks.late[id] = true
	return true
}

// askReply handles the reply to an ask; false when id is no ask's. Nothing
// is said of a failure (B6), and a late reply teaches nothing. A reply of any
// kind was within the read limit, so it ends the row of askTooBig (B4).
//
// N164: after a retry_after, unsupported or denied no more asks go out on the
// connection; another error ends this ask alone.
func (l *loop) askReply(id string, res jsontext.Value, err error) bool {
	room, waits := l.asks.waiting[id]
	if !waits && !l.asks.late[id] {
		return false
	}
	delete(l.asks.waiting, id)
	delete(l.asks.late, id)
	if errors.Is(err, proto.ErrClosed) {
		return true // no reply: the connection went
	}
	l.st.askTooLarge = 0
	if !waits {
		return true
	}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		l.asks.stopOn(pe)
	case err == nil:
		l.askAnswer(room, res)
	}
	return true
}

// askAnswer reads the asked room of an answer. Only that room counts: one in
// not_joined and not in joined is told (B5). An answer that names another
// room shows that the server ignores the filter, and stops the asks (B7).
// It says how the answer reads; only the UI's ask uses that.
//
// N164: the asked room counts also beside others.
func (l *loop) askAnswer(room string, res jsontext.Value) AskOutcome {
	if res.Kind() != '{' {
		return AskUnreadable
	}
	rl, err := proto.DecodeResult[struct {
		Joined    []jsontext.Value `json:"joined"`
		NotJoined []jsontext.Value `json:"not_joined"`
	}](res)
	if err != nil {
		return AskUnreadable
	}
	pick := func(list []jsontext.Value) (rec jsontext.Value) {
		for _, raw := range list {
			var h struct {
				RoomID string `json:"room_id"`
			}
			if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil || !proto.ValidOpaqueID(h.RoomID) {
				continue
			}
			switch {
			case h.RoomID != room:
				l.asks.stopped = true
			case rec == nil:
				rec = raw
			}
		}
		return rec
	}
	joined, notJoined := pick(rl.Joined), pick(rl.NotJoined)
	// A room joined since the ask was sent is not known from it, with or
	// without a row (B5). Only what is known for certain counts: past what
	// the sidebar notes, joinedNoRow guesses, and the answer knows better.
	switch {
	case joined != nil || l.st.side.rows[room] != nil || l.store.Joined(room) || l.st.side.dropped[room]:
		return AskJoined
	case notJoined == nil:
		return AskNotListed
	}
	rec, ok := l.newestRecord(room, notJoined)
	if !ok {
		return AskUnreadable
	}
	l.emit(RoomsNamed{Rooms: []NamedRoom{namedRoom(room, rec)}, Teach: true})
	return AskKnown
}

// newestRecord is the record of room id that counts of raw, just received,
// and the one the store holds: the one with the greater log_id, whatever
// order they came in (spec 2.3, B13). A raw without a log_id counts as it
// arrives (N2). It is false when raw's log_id is invalid, for which the store
// refuses a record too (B12), and when raw is older than a record the store
// held and let go.
func (l *loop) newestRecord(id string, raw jsontext.Value) (jsontext.Value, bool) {
	var h struct {
		LogID jsontext.Value `json:"log_id"`
	}
	if proto.Unmarshal(raw, &h) != nil {
		return nil, false
	}
	if h.LogID == nil || h.LogID.Kind() == 'n' {
		return raw, true
	}
	var s string
	if proto.Unmarshal(h.LogID, &s) != nil {
		return nil, false
	}
	lg, err := proto.ParseLogID(s)
	if err != nil {
		return nil, false
	}
	ri, held := l.store.Room(id)
	switch {
	case !held || ri.Log < lg:
		return raw, true
	case ri.Record != nil:
		return ri.Record, true
	}
	return raw, ri.Log == lg
}

// namedRoom reads a record's title, private flag and room (N80: a parent that
// is not a valid id, or the room itself, is none).
func namedRoom(id string, raw jsontext.Value) NamedRoom {
	r := notJoinedRoom(id, raw)
	var h struct {
		Parent jsontext.Value `json:"parent_room_id"`
	}
	_ = proto.Unmarshal(raw, &h) // best effort
	var p string
	if proto.Unmarshal(h.Parent, &p) != nil || !proto.ValidOpaqueID(p) || p == id {
		p = ""
	}
	return NamedRoom{ID: id, Title: r.Title, Parent: p, Private: r.Private}
}

// tellRenamed tells of the rooms of a room_update's updated that have no row
// and were not left (N39), with the newest record; one the store refuses
// tells nothing (B12).
func (l *loop) tellRenamed(updated []jsontext.Value, left []string) {
	var out []NamedRoom
	gone := make(map[string]bool, len(left))
	for _, id := range left {
		gone[id] = true
	}
	for _, raw := range updated {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil || !proto.ValidOpaqueID(h.RoomID) ||
			gone[h.RoomID] || l.st.side.rows[h.RoomID] != nil {
			continue
		}
		if rec, ok := l.newestRecord(h.RoomID, raw); ok {
			out = append(out, namedRoom(h.RoomID, rec))
		}
	}
	if len(out) > 0 {
		l.emit(RoomsNamed{Rooms: out})
	}
}

// dropAsks drops the asks that wait, so that a reply that comes after teaches
// nothing (B8), the UI's too (M3.10j2, B9).
func (l *loop) dropAsks() {
	l.dropUserAsk()
	for id := range l.asks.waiting {
		l.dropTimer(id)
		l.asks.late[id] = true
	}
	clear(l.asks.waiting)
}

// askTooBig runs when a frame over the read limit ended the connection. It
// may have been an ask's answer, as from a server that ignores the filter and
// lists every room, or another frame, such as a page of history (N13), which
// is not asked for the same way again. So the next connection asks again, and
// a second such end in a row stops the asks for this session: each next
// connection would end that way too (B4).
//
// N164: this is the interim answer for an answer too large to read.
func (l *loop) askTooBig() {
	if len(l.asks.waiting) > 0 || len(l.asks.late) > 0 {
		l.st.askTooLarge++
	}
}
