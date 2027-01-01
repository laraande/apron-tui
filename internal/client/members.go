package client

import (
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The member list of one room (slice M4.4a4, docs/briefs/M4.4a4.md, B1-B10;
// slice M4.4a5, docs/briefs/M4.4a5.md, B1-B15; docs/DESIGN.md §4.3, §8.9):
// the screen names the room whose people it wants (ShowMembers), and the
// session tells the list, in order and marked, at once and after each
// change, at most once a second. The people are the members of a joined
// room whose list is held. A room not joined is asked for once, with
// room_list {room_id, members: true} (§4.2.1), and its answer is not
// followed; the list stays as it came. Every other room, and one whose ask
// failed, gives those who wrote.

// MembersEvery is the shortest time between two builds of a changed list.
const MembersEvery = time.Second

// The bounds of the ask for a room not joined (docs/DESIGN.md §4.6): how
// many people of its answer are kept, and how many rooms' retry_after waits.
const (
	MaxAskedPeople = 10_000
	maxAskWaits    = 64
	// maxWaitMessage is how many bytes of a retry_after's message are kept.
	maxWaitMessage = 1024
)

// askTries is on how many connections an ask is sent before it has failed.
// N13, N164: its answer may be over the read limit and end each of them, also
// when it comes after the timeout.
const askTries = 2

// MemberSource is where the people of a list come from.
type MemberSource int

const (
	// MembersListed: the room's member list and the memberships.
	MembersListed MemberSource = iota
	// MembersWrote: those who wrote in the messages held, and the members
	// that memberships name.
	MembersWrote
	// MembersAsked: the server's answer for a room not joined, or the wait
	// for it (MemberList.Asking).
	MembersAsked
)

// MemberFailure is why the ask for the people of a room not joined failed;
// the list then has those who wrote.
type MemberFailure int

const (
	MembersOK MemberFailure = iota
	// MembersRefused: the server's error (MemberList.Err).
	MembersRefused
	// MembersWait: the server's retry_after (Err), which ends at RetryAt.
	MembersWait
	// MembersNoAnswer: no reply within NotJoinedTimeout.
	MembersNoAnswer
	// MembersUnreadable: a reply that can't be read.
	MembersUnreadable
	// MembersNotNamed: the answer does not name the room.
	MembersNotNamed
	// MembersNotSent: the room's record has no members array.
	MembersNotSent
	// MembersLost: two connections ended before an answer.
	MembersLost
)

// MemberGroup is which of the three parts of the list a person is in.
type MemberGroup int

const (
	// MembersHere: online, idle, dnd, and you with invisible.
	MembersHere MemberGroup = iota
	// MembersOther: an unknown status, an empty one, and none known.
	MembersOther
	// MembersOffline: offline.
	MembersOffline
)

// ListedMember is one person of a member list. UserID, Name, Roles and
// Status are server text, raw: sanitize before drawing.
type ListedMember struct {
	// UserID is the newest ID of the person's account.
	UserID string
	// Name is the name as the people index has it, but in the answer for a
	// room not joined (MembersAsked) the one that the kept users gave when it
	// came; "" when none is known.
	Name  string
	Roles []string
	// Status is the status as the server wrote it, with StatusKnown; yours
	// is the one you chose.
	Status      string
	StatusKnown bool
	// Seen is when the status became offline; zero when not known.
	Seen time.Time
	You  bool
	// NameShared: another person has the name's collision key, so the ID is
	// shown beside it. LookAlike: another ID looks like this one, or this
	// one holds invisible or removed characters (sanitize.IdentUnchanged).
	NameShared bool
	LookAlike  bool
	Group      MemberGroup
}

// MemberList is the people of the room named last, in order: by Group, then
// by the name as shown, else the ID, in any case, then by ID. All server
// text in it, Err's strings too, is raw: sanitize before drawing. The
// session goes on reading People, each Roles and Err: copy them before a
// change, such as a sort.
type MemberList struct {
	RoomID string
	People []ListedMember
	// Held is how many People are, Total how many the room has.
	Held, Total int
	Source      MemberSource
	// Asking: the ask for a room not joined waits, for a live connection or
	// for its answer; People is empty.
	Asking bool
	// Failed is why that ask failed, Err the server's error, and RetryAt
	// when a retry_after's wait ends; its Err is cut (newWait).
	Failed  MemberFailure
	Err     *proto.Error
	RetryAt time.Time
}

func (MemberList) event() {}

// same reports whether l shows what o does.
func (l *MemberList) same(o *MemberList) bool {
	return l.RoomID == o.RoomID && l.Total == o.Total && l.Source == o.Source && l.Asking == o.Asking &&
		l.Failed == o.Failed && l.Err == o.Err && l.RetryAt.Equal(o.RetryAt) &&
		slices.EqualFunc(l.People, o.People, func(a, b ListedMember) bool {
			return a.UserID == b.UserID && a.Name == b.Name && slices.Equal(a.Roles, b.Roles) &&
				a.Status == b.Status && a.StatusKnown == b.StatusKnown && a.Seen.Equal(b.Seen) && a.You == b.You &&
				a.NameShared == b.NameShared && a.LookAlike == b.LookAlike && a.Group == b.Group
		})
}

// memberCalls is what the screen last asked for, under its own lock.
type memberCalls struct {
	mu   sync.Mutex
	room string
	n    uint64 // how many calls came
	// let: since the loop last took one, a call named another room, or
	// none.
	let bool
}

// ShowMembers names the room whose people the screen wants, "" for none. The
// latest call wins, and it never blocks. The session tells the list as a
// MemberList event at once and after each change. Naming the room again
// asks again after a failure, but not before a retry_after ends
// (MemberList.RetryAt).
func (s *Session) ShowMembers(room string) {
	c := &s.members
	c.mu.Lock()
	c.let = c.let || room != c.room
	c.room, c.n = room, c.n+1
	c.mu.Unlock()
	select {
	case s.membersPoke <- struct{}{}:
	default:
	}
}

// askedAnswer is the answer for a room not joined, as it came: its entries
// have no marks, which each build judges.
type askedAnswer struct {
	people []ListedMember
	total  int
}

// memberWait is a room's retry_after: the server's error, cut, and its end.
type memberWait struct {
	err   *proto.Error
	until time.Time
}

// newWait is the wait that pe asks for. It keeps the code and at most
// maxWaitMessage of the message, and no data: the waits are held for up to
// an hour, and an error may fill a frame.
func newWait(pe *proto.Error) memberWait {
	return memberWait{
		err:   &proto.Error{Code: pe.Code, Message: cutBytes(pe.Message, maxWaitMessage)},
		until: time.Now().Add(clampedWait(pe)),
	}
}

// memberKey is what is cleaned of one person, kept between builds.
type memberKey struct {
	name, nameKey, sortName, idKey string
	// odd: the ID holds invisible or removed characters.
	odd bool
	// index is what the people index holds under the account's IDs.
	index []indexedKey
}

// indexedKey is one ID of an account that the people index holds, with the
// collision keys of its name there and of itself.
type indexedKey struct {
	id, name, nameKey, idKey string
}

// memberSig is what a list is built from: a build is worth it when it
// changed.
type memberSig struct {
	changes, touched                 uint64
	builds                           int
	connection                       uint64
	status, userID                   string
	statusKnown, statusOn            bool
	joined, listed, noRooms, refused bool
}

// memberState is what the session keeps of the list.
type memberState struct {
	n     uint64 // the last call taken
	room  string
	force bool // a call waits for its telling
	// live: what is held counts, as the last connection that signed in got
	// live, and no other account has come since that is not listed (B8).
	live bool
	// yours is your status as the last connection that signed in left it,
	// from when a server frame without status took it before the sign-in of
	// a later one (applyServer) until one signs in; else nil (B8).
	yours *YourStatus
	// changes counts the changes of members and writers.
	changes uint64
	// The ask for a room not joined. asking: it waits, or is on its way.
	// tries counts the connections it was sent on since the last answer,
	// failure other than no answer in time, or naming; naming the room while
	// the ask waits starts no new count.
	asking bool
	tries  int
	// answer, or failed with err and retryAt, is what is held of it.
	answer  *askedAnswer
	failed  MemberFailure
	err     *proto.Error
	retryAt time.Time
	// waits are the retry_after of each room (holdWait).
	waits map[string]memberWait
	// now: the ask changed, which is told at once.
	now bool
	// source is that of the last list built.
	source MemberSource
	// told is the last list told; sig and builtAt are the last build's.
	told    *MemberList
	builtAt time.Time
	sig     memberSig
	keys    map[string]*memberKey
	// visits counts the people built, cleans the names and IDs cleaned, for
	// the test that bounds the work.
	visits, cleans int
}

// askChanged notes that it asks, an answer or a failure, which is told at
// once.
func (m *memberState) askChanged() { m.changes++; m.now = true }

// failAsk ends the ask with a failure; err is the server's error, or nil.
func (m *memberState) failAsk(why MemberFailure, err *proto.Error) {
	m.asking, m.failed, m.err, m.retryAt = false, why, err, time.Time{}
	m.askChanged()
}

// endWaits lets go of the waits that ended.
func (m *memberState) endWaits() {
	now := time.Now()
	maps.DeleteFunc(m.waits, func(_ string, w memberWait) bool { return !now.Before(w.until) })
}

// holdWait keeps room's retry_after: past maxAskWaits the one that ends
// first goes.
func (m *memberState) holdWait(room string, w memberWait) {
	m.endWaits()
	if m.waits == nil {
		m.waits = map[string]memberWait{}
	}
	m.waits[room] = w
	if len(m.waits) > maxAskWaits {
		delete(m.waits, slices.MinFunc(slices.Collect(maps.Keys(m.waits)), func(a, b string) int {
			return m.waits[a].until.Compare(m.waits[b].until)
		}))
	}
}

// dropAsk forgets the ask, its request, the answer and the reason, but not
// the count of tries; l is nil between connections.
func (s *Session) dropAsk(st *sessionState, l *loop) {
	m := &st.members
	if l != nil {
		l.dropMembersReq()
	}
	if m.asking || m.answer != nil || m.failed != MembersOK {
		m.changes++
	}
	m.asking, m.answer, m.failed, m.err, m.retryAt = false, nil, MembersOK, nil, time.Time{}
}

// restartTries starts the count of tries anew: at an answer, at a failure
// other than no answer in time, and at naming; l is nil between connections.
func (m *memberState) restartTries(l *loop) {
	m.tries = 0
	if l != nil {
		l.membersTried = false
	}
}

// membersDueMsg: the wait before the next build is over.
type membersDueMsg struct{}

// memberStep runs after each turn of the loop.
func (l *loop) memberStep() { l.s.membersTurn(l.st, l, l.emit) }

// membersTurn takes the latest call, asks when it must, and tells the list
// when it changed; l is nil between connections.
func (s *Session) membersTurn(st *sessionState, l *loop, emit func(Event)) {
	m := &st.members
	s.takeMembers(st, l)
	if m.room == "" || st.store == nil {
		return
	}
	// M4.4a5 B9: where rooms goes, what was asked goes at once. st.noRooms
	// changes only with a sign-in or after it (B15).
	if st.noRooms {
		s.dropAsk(st, l)
	}
	// B8: nothing while a connection is being made, signs in or lists, and
	// between connections only what a live one left.
	if l != nil && l.state != Live || l == nil && !m.live {
		return
	}
	s.askTurn(st, l)
	x, you := s.People(), st.memberStatus()
	sig := memberSig{changes: m.changes, touched: st.users.touched, builds: st.people.builds, connection: st.liveEra,
		status: you.Value, statusKnown: you.Known, statusOn: st.statusOn, userID: st.userID,
		joined: st.store.Joined(m.room), listed: st.store.MembersListed(m.room), noRooms: st.noRooms, refused: st.noList}
	if !m.force && !m.now {
		if sig == m.sig {
			return
		}
		if d := MembersEvery - time.Since(m.builtAt); d > 0 && !m.builtAt.IsZero() {
			if l != nil && l.membersTimer == nil {
				h := handler{ch: l.msgs, done: l.ctx.Done()}
				l.membersTimer = time.AfterFunc(d, func() { h.post(membersDueMsg{}) })
			}
			return
		}
	}
	v := &loop{s: s, st: st, store: st.store} // reads only
	list := v.buildMembers(x)
	m.sig, m.builtAt, m.source, m.now = sig, time.Now(), list.Source, false
	if !m.force && m.told != nil && list.same(m.told) {
		return
	}
	m.told, m.force = &list, false
	emit(list)
}

// takeMembers takes the latest call (M4.4a4 B1, M4.4a5 B11); l is nil
// between connections.
func (s *Session) takeMembers(st *sessionState, l *loop) {
	c, m := &s.members, &st.members
	c.mu.Lock()
	room, n, let := c.room, c.n, c.let
	c.let = false
	c.mu.Unlock()
	if n == m.n {
		return
	}
	m.n = n
	switch {
	case let || room != m.room:
		// The room was let go, if only for a moment: what was asked goes,
		// and a room's retry_after stays.
		s.dropAsk(st, l)
		m.restartTries(l)
		m.told, m.keys = nil, nil
		st.users.watch(nil)
	case !m.asking:
		// Named again: a failure is asked anew, and on a server whose room
		// list can't be had an answer held goes too.
		m.restartTries(l)
		if m.failed != MembersOK || st.noRooms || st.noList {
			s.dropAsk(st, l)
		}
	}
	m.room, m.force = room, room != ""
}

// askTurn starts, drops or sends the ask for the room named, which may be
// told (M4.4a5 B1, B9).
func (s *Session) askTurn(st *sessionState, l *loop) {
	m := &st.members
	switch {
	case st.noRooms:
	case st.heldJoined(m.room) || !st.noList && st.knownJoined(m.room):
		// Where the room list is refused a row is no join.
		s.dropAsk(st, l)
	case st.noList:
		// An answer or a reason held stays until the room is named again.
		if m.asking {
			s.dropAsk(st, l)
		}
	case !m.asking && m.answer == nil && m.failed == MembersOK && askable(m.room):
		m.endWaits()
		if w, ok := m.waits[m.room]; ok {
			m.failAsk(MembersWait, w.err)
			m.retryAt = w.until
		} else if m.tries >= askTries && (l == nil || !l.membersTried) {
			// B12: both tries are over. While the connection of the second
			// one lives, the ask is sent again on it.
			m.failAsk(MembersLost, nil)
		} else {
			m.asking = true
			m.askChanged()
		}
	}
	if l != nil {
		l.sendMembersAsk()
	}
}

// askable reports whether a room may be asked for, by AskRoom or for its
// people.
func askable(room string) bool {
	return proto.ValidOpaqueID(room) && len(room) <= MaxRoomAskID
}

// sendMembersAsk writes the ask on a live connection (B12). A try counts
// once for a connection, also when its request was dropped on it.
func (l *loop) sendMembersAsk() {
	m := &l.st.members
	if !m.asking || l.state != Live || l.membersReq != "" || l.membersUnwritten || l.server == nil || !l.server.HasCapability("rooms") {
		return
	}
	if !l.membersTried {
		l.membersTried = true
		m.tries++
	}
	call, err := l.request("", proto.MethodRoomList, relistParams{RoomID: m.room, Members: true})
	if err != nil {
		// The connection is going, and its end counts the try.
		l.s.log.Debug("room_list of a room's people not written", "err", err.Error())
		l.membersUnwritten = true
		return
	}
	l.membersReq = call.ID
	l.after(NotJoinedTimeout, call.ID)
}

// dropMembersReq forgets the ask's request on its way, whose reply then does
// nothing.
func (l *loop) dropMembersReq() {
	if l.membersReq == "" {
		return
	}
	l.forgetRequest(l.membersReq)
	l.membersReq = ""
}

// membersAccount drops what was held for the previous account (B13). The
// count of tries goes on, one without an answer in time included, and the
// failure of two tries stays.
func (l *loop) membersAccount() {
	m := &l.st.members
	lost := m.failed == MembersLost
	l.s.dropAsk(l.st, l)
	m.waits = nil
	if lost {
		m.failed = MembersLost
	}
}

// membersTimeout ends the wait for the ask's answer; false when id is not
// its request. The try stays counted (B12): the late answer may still end the
// connection.
func (l *loop) membersTimeout(id string) bool {
	if id == "" || id != l.membersReq {
		return false
	}
	l.dropMembersReq()
	l.st.members.failAsk(MembersNoAnswer, nil)
	return true
}

// membersReply handles the reply to the ask; false when id is not its
// request.
func (l *loop) membersReply(id string, res jsontext.Value, err error) bool {
	if id == "" || id != l.membersReq {
		return false
	}
	var pe *proto.Error
	if err != nil && !errors.As(err, &pe) && !errors.Is(err, proto.ErrInvalidReply) {
		return true // the connection is going, and its end counts the try
	}
	l.membersReq = ""
	m := &l.st.members
	m.restartTries(l)
	switch {
	case pe != nil && pe.Code == proto.CodeRetryAfter:
		// N163: it speaks for the ask of this room only.
		w := newWait(pe)
		m.holdWait(m.room, w)
		m.failAsk(MembersWait, w.err)
		m.retryAt = w.until
	case pe != nil:
		m.failAsk(MembersRefused, pe)
	case err != nil:
		m.failAsk(MembersUnreadable, nil)
	default:
		if a, why := l.askedAnswer(m.room, res); why != MembersOK {
			m.failAsk(why, nil)
		} else {
			m.asking, m.answer = false, a
			m.askChanged()
		}
	}
	return true
}

// askedAnswer reads the answer for room (B3, B4): only that room's first
// record, in whichever array it is. Its members and the users go to the kept
// users, as a listing's; the store gets nothing.
//
// N164: the asked room counts also beside others.
func (l *loop) askedAnswer(room string, res jsontext.Value) (*askedAnswer, MemberFailure) {
	if res.Kind() != '{' {
		return nil, MembersUnreadable
	}
	rl, err := proto.DecodeResult[struct {
		Joined    []jsontext.Value `json:"joined"`
		NotJoined []jsontext.Value `json:"not_joined"`
		Users     jsontext.Value   `json:"users"`
	}](res)
	if err != nil {
		return nil, MembersUnreadable
	}
	var rec jsontext.Value
	for _, raw := range slices.Concat(rl.Joined, rl.NotJoined) {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && h.RoomID == room {
			rec = raw
			break
		}
	}
	if rec == nil {
		return nil, MembersNotNamed
	}
	var r struct {
		Members jsontext.Value `json:"members"`
		Count   jsontext.Value `json:"member_count"`
	}
	var sent []jsontext.Value
	if proto.Unmarshal(rec, &r) != nil || r.Members.Kind() != '[' || proto.Unmarshal(r.Members, &sent) != nil {
		return nil, MembersNotSent
	}
	var users []jsontext.Value
	if rl.Users.Kind() == '[' {
		_ = proto.Unmarshal(rl.Users, &users) // best effort
	}
	name, was := l.yourName()
	renamed := slices.Concat(l.noteMembers([]jsontext.Value{rec}), l.noteNames(users))
	l.noteYou(name, was)

	out := &askedAnswer{}
	ids := map[string]bool{}      // the distinct IDs sent
	accounts := map[string]bool{} // their accounts
	left := 0                     // the IDs that add no account
	for _, raw := range sent {
		uid, ok := store.MemberID(raw, nil)
		if !ok || ids[uid] {
			continue
		}
		ids[uid] = true
		nu := l.st.users.newest(uid)
		switch {
		case l.store.RemovedMember(uid) || accounts[nu]:
			left++ // N74, N87
		default:
			accounts[nu] = true
			if len(out.people) < MaxAskedPeople {
				// Not memberName: the people index is from before the
				// answer (N168).
				n := l.indexName(store.Member{UserID: nu, User: raw})
				out.people = append(out.people, l.listedMember(nu, n, l.st.users.more[nu]))
			}
		}
	}
	// N35: the larger of member_count and the IDs sent.
	var count int
	if proto.Unmarshal(r.Count, &count) != nil {
		count = 0
	}
	out.total = max(max(count, len(ids))-left, len(out.people))
	// After the people are read, so that none loses what was kept.
	l.capUsers()
	l.resendPeople(renamed)
	return out, MembersOK
}

// renameAsked gives the entry of the answer held that has old the new
// user_id of a notification (B7). Where nu has an entry, the two are one.
// yours: the change is your own, so the entry of nu is you, also when old has
// none.
// N87: one account, one entry.
func (l *loop) renameAsked(old, nu string, yours bool) {
	a := l.st.members.answer
	if a == nil || old == "" || nu == "" || old == nu {
		return
	}
	at := func(id string) int {
		return slices.IndexFunc(a.people, func(p ListedMember) bool { return p.UserID == id })
	}
	i, j := at(old), at(nu)
	if yours && j >= 0 {
		a.people[j].You = true
	}
	switch {
	case i >= 0 && j >= 0:
		a.people = slices.Delete(a.people, i, i+1)
		a.total--
	case i >= 0:
		a.people[i].UserID = nu
	case !yours || j < 0:
		return
	}
	l.st.members.changes++
}

// forgetAsked takes a removed account out of the answer held (B8), before
// the kept users forget the links. N74.
func (l *loop) forgetAsked(uid string) {
	a := l.st.members.answer
	if a == nil {
		return
	}
	nu := l.st.users.newest(uid)
	n := len(a.people)
	a.people = slices.DeleteFunc(a.people, func(p ListedMember) bool { return p.UserID == uid || p.UserID == nu })
	if gone := n - len(a.people); gone > 0 {
		a.total -= gone
		l.st.members.changes++
	}
}

// connMembers runs when a connection that is retried ends: an ask that waits
// and whose second try it was has failed, and a change that waited for its
// second, and a room named meanwhile, are told (M4.4a4 B6, B8; M4.4a5 B12).
// One without an answer in time keeps that reason.
func (s *Session) connMembers(l *loop, emit func(Event)) {
	st := l.st
	m := &st.members
	if m.asking && l.membersTried && m.tries >= askTries {
		m.failAsk(MembersLost, nil)
	}
	m.builtAt = time.Time{}
	s.membersTurn(st, nil, emit)
}

// memberStatus is your status as the member list has it (B3, B8).
func (st *sessionState) memberStatus() YourStatus {
	if y := st.members.yours; y != nil {
		return *y
	}
	return YourStatus{Value: st.status, Known: st.statusKnown}
}

// writerBefore is what noteWriter compares with: the message of a snapshot
// as held before it applies, and the name its sender has then (writerName).
type writerBefore struct {
	msg  store.Message
	had  bool
	name string
}

func (l *loop) writerBefore(c *candidate) (w writerBefore) {
	m := &l.st.members
	if m.room == "" || m.source != MembersWrote || c == nil {
		return w
	}
	w.msg, w.had = l.store.Message(c.id)
	if c.m.From != nil && c.m.RoomID == m.room {
		w.name = l.writerName(c.m.From.UserID)
	}
	return w
}

// writerName is the recorded name of raw's account in the room named, over
// all its IDs; "" for one the list does not show yet, and for one the people
// index holds, whose name there counts (memberName).
func (l *loop) writerName(raw string) string {
	k := &l.st.users
	uid := k.newest(raw)
	if !k.watched[uid] || l.s.People().Holds(uid) {
		return ""
	}
	room := l.st.members.room
	return l.wroteAs(room, slices.DeleteFunc(append([]string{uid}, k.olds[uid]...), func(id string) bool {
		joined, held := l.store.Membership(room, id)
		return held && !joined || l.store.RemovedMember(id) // as wrote
	}))
}

// wroteAs is the name that the newest of the messages of ids in room records,
// "" for none and for a user with a kept name, also a cleared one
// (recordedName).
func (l *loop) wroteAs(room string, ids []string) string {
	var best recordedName
	for _, id := range ids {
		if r := l.recordedName(room, id); best.before(r) {
			best = r
		}
	}
	return keptName(best.name)
}

// noteWriter marks a change of the list of those who wrote when the message
// of snapshot c adds a writer to it, may take one from it, or gives one a new
// name that no later people index brings; before is from before it applied.
func (l *loop) noteWriter(c *candidate, before writerBefore) {
	m := &l.st.members
	if m.room == "" || m.source != MembersWrote || c == nil {
		return
	}
	cur, ok := l.store.Message(c.id)
	if !ok {
		return
	}
	was := before.msg
	if before.had && was.RoomID == m.room && (cur.RoomID != was.RoomID || cur.From != was.From) {
		m.changes++
	}
	if c.m.From != nil && c.m.RoomID == m.room && l.writerName(c.m.From.UserID) != before.name {
		m.changes++
	}
	if cur.RoomID == m.room && cur.From != "" && !strings.HasPrefix(cur.From, "~") &&
		!l.st.users.watched[l.st.users.newest(cur.From)] {
		m.changes++
	}
}

// buildMembers is the list of the room named, from its source (M4.4a4 B1,
// M4.4a5 B1). l only reads: st and store.
func (l *loop) buildMembers(x *PeopleIndex) MemberList {
	st, m := l.st, &l.st.members
	out := MemberList{RoomID: m.room}
	switch {
	case !st.noRooms && !st.noList && l.store.Joined(m.room) && l.store.MembersListed(m.room):
		held, total := l.store.Accounts(m.room, st.users.newest)
		out.Source, out.Total = MembersListed, total
		out.People = make([]ListedMember, 0, len(held))
		for _, p := range held {
			out.People = append(out.People, l.listedMember(p.UserID, l.memberName(x, p), st.users.more[p.UserID]))
		}
	case m.asking:
		out.Source, out.Asking = MembersAsked, true
	case m.answer != nil:
		out.Source, out.Total = MembersAsked, m.answer.total
		out.People = slices.Clone(m.answer.people) // marked and sorted below
	default:
		out.Source = MembersWrote
		out.Failed, out.Err, out.RetryAt = m.failed, m.err, m.retryAt
		out.People = l.wrote(x, m.room)
		out.Total = len(out.People)
	}
	out.Held = len(out.People)
	out.Total = max(out.Total, out.Held)
	l.markAndSort(x, out.People)
	var ids []string
	for _, p := range out.People {
		ids = append(ids, p.UserID)
		ids = append(ids, st.users.olds[p.UserID]...)
	}
	st.users.watch(ids)
	return out
}

// listedMember is one entry of the member list: your status is the one you
// chose (§4.5.2), and another's is told only while the server's frame lists
// status (B3, B7).
func (l *loop) listedMember(uid, name string, more userMore) ListedMember {
	st := l.st
	p := ListedMember{UserID: uid, Name: name, Roles: more.roles, You: uid == st.userID, Group: MembersOther}
	switch {
	case p.You:
		y := st.memberStatus()
		p.Status, p.StatusKnown = y.Value, y.Known
	case st.statusOn && more.hasStatus:
		p.Status, p.StatusKnown = more.status, true
		if more.status == statusOffline && more.seen != 0 {
			p.Seen = time.UnixMilli(int64(more.seen))
		}
	}
	if !p.StatusKnown {
		return p
	}
	switch p.Status {
	case StatusOnline, "idle", StatusDND:
		p.Group = MembersHere
	case StatusInvisible:
		if p.You {
			p.Group = MembersHere
		}
	case statusOffline:
		p.Group = MembersOffline
	}
	return p
}

// memberName is a member's name as the people index has it: the kept one
// (shownName, N168), else the index's, else the one its object records.
func (l *loop) memberName(x *PeopleIndex, m store.Member) string {
	if n, ok := l.st.users.shownName(m.UserID, l.st.userID); ok {
		return n
	}
	if x.Holds(m.UserID) {
		return x.nameOf(m.UserID)
	}
	return l.indexName(m)
}

// wrote is those who wrote in room's messages held, with the members that
// its memberships name (B2): each account once, without system identities,
// removed accounts and those who left.
func (l *loop) wrote(x *PeopleIndex, room string) []ListedMember {
	st := l.st
	type writer struct {
		user jsontext.Value // a membership's object
		sent []string       // the IDs messages are under
	}
	found := map[string]*writer{}
	var order []string
	add := func(raw string) *writer {
		uid := st.users.newest(raw)
		if uid == "" || strings.HasPrefix(uid, "~") || l.store.RemovedMember(raw) || l.store.RemovedMember(uid) {
			return nil // N74: also under an earlier ID
		}
		w := found[uid]
		if w == nil {
			w = &writer{}
			found[uid] = w
			order = append(order, uid)
		}
		return w
	}
	ms, _ := l.store.Members(room)
	for _, p := range ms {
		// Those that memberships name: not those of a list still held from
		// before the server's rooms went.
		if joined, _ := l.store.Membership(room, p.UserID); !joined {
			continue
		}
		if w := add(p.UserID); w != nil && (w.user == nil || p.UserID == st.users.newest(p.UserID)) {
			w.user = p.User
		}
	}
	senders, _ := l.store.Senders(room, MaxPeopleVisits)
	for _, raw := range senders {
		if w := add(raw); w != nil {
			w.sent = append(w.sent, raw)
		}
	}
	out := make([]ListedMember, 0, len(order))
	for _, uid := range order {
		if l.hasLeft(room, uid) {
			continue
		}
		w := found[uid]
		name := l.memberName(x, store.Member{UserID: uid, User: w.user})
		if name == "" && !x.Holds(uid) {
			name = l.wroteAs(room, w.sent)
		}
		p := l.listedMember(uid, name, userMore{})
		// Those who wrote have no status, you among them.
		p.Status, p.StatusKnown, p.Group = "", false, MembersOther
		out = append(out, p)
	}
	return out
}

// hasLeft reports whether the account whose newest ID is uid has left room
// (B2): the newest membership held of uid tells, and where it has none, that
// of the latest of its earlier IDs to have one.
func (l *loop) hasLeft(room, uid string) bool {
	if joined, held := l.store.Membership(room, uid); held {
		return !joined
	}
	olds := l.st.users.olds[uid]
	for _, id := range slices.Backward(olds) {
		if joined, held := l.store.Membership(room, id); held {
			return !joined
		}
	}
	return false
}

// markAndSort sets NameShared and LookAlike, judged against the people index
// and the list itself and never against the same account (B4), and puts the
// people in order (B5). Names and IDs are cleaned when new or changed, and
// kept for the people of this list alone (B10).
func (l *loop) markAndSort(x *PeopleIndex, people []ListedMember) {
	m := &l.st.members
	old := m.keys
	m.keys = make(map[string]*memberKey, len(people))
	names, ids := make(map[string]int, len(people)), make(map[string]int, len(people))
	for _, p := range people {
		m.visits++
		k := old[p.UserID]
		fresh := k == nil
		if fresh {
			m.cleans++
			k = &memberKey{idKey: sanitize.Key(p.UserID), odd: !sanitize.IdentUnchanged(p.UserID)}
		}
		if fresh || k.name != p.Name {
			m.cleans++
			k.name = p.Name
			k.nameKey = sanitize.NameKey(p.Name, p.UserID)
			k.sortName = strings.ToLower(sanitize.Name(p.Name, p.UserID).String())
		}
		l.indexedIDs(x, p.UserID, k)
		m.keys[p.UserID] = k
		names[k.nameKey]++
		ids[k.idKey]++
	}
	for i := range people {
		p := &people[i]
		k := m.keys[p.UserID]
		// The users of the index with the name's key, by name or ID, and
		// with the ID's, without the account's own.
		others, byID := x.index(k.nameKey)
		_, alike := x.index(k.idKey)
		for _, own := range k.index {
			if own.nameKey == k.nameKey {
				others--
			}
			if own.idKey == k.nameKey {
				byID--
			}
			if own.idKey == k.idKey {
				alike--
			}
		}
		listByID := ids[k.nameKey]
		if k.idKey == k.nameKey {
			listByID--
		}
		p.NameShared = names[k.nameKey] > 1 || listByID > 0 || others > 0 || byID > 0
		p.LookAlike = k.odd || ids[k.idKey] > 1 || alike > 0
	}
	slices.SortFunc(people, func(a, b ListedMember) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group),
			strings.Compare(m.keys[a.UserID].sortName, m.keys[b.UserID].sortName),
			strings.Compare(a.UserID, b.UserID))
	})
}

// indexedIDs sets k.index: uid and its earlier IDs that the index holds.
func (l *loop) indexedIDs(x *PeopleIndex, uid string, k *memberKey) {
	m := &l.st.members
	was := k.index
	var out []indexedKey
	add := func(id string) {
		if !x.Holds(id) {
			return
		}
		name := x.nameOf(id)
		i := slices.IndexFunc(was, func(e indexedKey) bool { return e.id == id })
		var e indexedKey
		if i >= 0 {
			e = was[i]
		} else {
			m.cleans++
			e = indexedKey{id: id, idKey: sanitize.Key(id)}
		}
		if i < 0 || e.name != name {
			m.cleans++
			e.name, e.nameKey = name, sanitize.NameKey(name, id)
		}
		out = append(out, e)
	}
	add(uid)
	for _, id := range l.st.users.olds[uid] {
		add(id)
	}
	k.index = out
}

// index is how many users of the index have the key k as their name's, and
// as their user_id's; x may be nil.
func (x *PeopleIndex) index(k string) (names, ids int) {
	if x == nil {
		return 0, 0
	}
	return x.twins[k], x.ids[k]
}
