package store

import (
	"cmp"
	"slices"
	"strings"
)

// Limits are the store's memory limits (docs/DESIGN.md §4.6). A server or a
// spammer must not be able to grow the process without bound; bytes are the
// binding limit, and the counts keep single structures small. A zero field
// takes its default.
type Limits struct {
	// RecordBytes is the byte budget for the records of one server:
	// messages, reaction sets, memberships, room records. Each counts as
	// the length of its raw JSON times two. Default 128 MiB.
	RecordBytes int64
	// RoomMessages is how many messages one room may hold before Evict
	// trims it to RoomMessagesKeep, when its pane is at the bottom or not in
	// view. Defaults 5 000 and 4 000.
	RoomMessages, RoomMessagesKeep int
	// RoomMessagesMax is how many messages the room in view keeps while the
	// user is scrolled back; past it, CanLoadOlder is false. Default 50 000.
	RoomMessagesMax int
	// EvictKeep is how many messages the first eviction step leaves in each
	// room that is not in view. Default 200.
	EvictKeep int
	// Rooms is how many room records the store keeps. Default 5 000.
	Rooms int
	// ReactionSets is how many users' sets one message keeps; further users
	// are counted (ReactionsNotKept) but not kept. Default 1 000.
	ReactionSets int
	// Members is how many members one room's list keeps, and how many
	// users' memberships. Default 10 000.
	Members int
	// Moved is how many trimmed moved messages are remembered (see Trim).
	// Past it the oldest are forgotten. Default 10 000.
	Moved int
}

// DefaultLimits returns the limits of docs/DESIGN.md §4.6.
func DefaultLimits() Limits {
	return Limits{
		RecordBytes:      128 << 20,
		RoomMessages:     5000,
		RoomMessagesKeep: 4000,
		RoomMessagesMax:  50000,
		EvictKeep:        200,
		Rooms:            5000,
		ReactionSets:     1000,
		Members:          10000,
		Moved:            10000,
	}
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	l.RecordBytes = cmp.Or(l.RecordBytes, d.RecordBytes)
	l.RoomMessages = cmp.Or(l.RoomMessages, d.RoomMessages)
	l.RoomMessagesKeep = min(cmp.Or(l.RoomMessagesKeep, d.RoomMessagesKeep), l.RoomMessages)
	l.RoomMessagesMax = max(cmp.Or(l.RoomMessagesMax, d.RoomMessagesMax), l.RoomMessages)
	l.EvictKeep = cmp.Or(l.EvictKeep, d.EvictKeep)
	l.Rooms = cmp.Or(l.Rooms, d.Rooms)
	l.ReactionSets = cmp.Or(l.ReactionSets, d.ReactionSets)
	l.Members = cmp.Or(l.Members, d.Members)
	l.Moved = cmp.Or(l.Moved, d.Moved)
	return l
}

// Fixed costs, in accounted bytes, of structures that have no raw JSON.
const (
	roomCost  = 256 // a room_id's state
	reaxCost  = 64  // a message's reaction state
	overCost  = 16  // one counted, not kept, reaction set
	movedCost = 64  // one remembered moved message, plus its room_id
	// overCap bounds the users counted past ReactionSets, as a multiple of it.
	overCap = 9
)

func msgSize(m *Message) int64 { return 2 * int64(len(m.Raw)) }

// Bytes returns the accounted size of the store's records (docs/DESIGN.md §4.6).
func (s *Store) Bytes() int64 { return s.bytes }

type viewState struct {
	set      bool
	room     string
	keep     LogID
	atBottom bool
}

// SetView tells the store which room's pane is in view, for eviction: keep
// is the least message_id that the viewport and one page around it need (0:
// all), and atBottom whether the pane shows the newest message. The view
// also marks the room used, for "least recently viewed" (docs/DESIGN.md
// §4.6). A room that comes into view may load older messages again.
func (s *Store) SetView(roomID string, keep LogID, atBottom bool) {
	r := s.room(roomID)
	if !s.view.set || s.view.room != roomID {
		r.limited = false
	}
	s.clock++
	r.used = s.clock
	s.view = viewState{set: true, room: roomID, keep: keep, atBottom: atBottom}
	if atBottom {
		s.grown[roomID] = true // the count limit applies again
	}
}

// ClearView says no room's pane is in view.
func (s *Store) ClearView() { s.view = viewState{} }

func (s *Store) inView(roomID string) bool { return s.view.set && s.view.room == roomID }

// SetJoined records whether the user is in a room. room_list and
// room_update set it too. Records of rooms that are not joined are dropped
// first when the store is over a limit (docs/DESIGN.md §4.6).
func (s *Store) SetJoined(roomID string, joined bool) {
	if r := s.rooms[roomID]; r != nil || joined {
		s.room(roomID).joined = joined
	}
}

// CanLoadOlder reports whether a room may load older messages: false once it
// holds RoomMessagesMax messages, or after Evict trimmed it while it was in
// view, until it comes into view again. The UI then shows "memory limit
// reached; older messages are not kept" (docs/DESIGN.md §4.6).
func (s *Store) CanLoadOlder(roomID string) bool {
	r := s.rooms[roomID]
	return (r == nil || !r.limited) && len(s.homed[roomID]) < s.lim.RoomMessagesMax
}

// EvictReport says what Evict did.
type EvictReport struct {
	Trimmed []string // rooms whose old end was trimmed, sorted
	Dropped []string // rooms whose record was dropped, sorted
	// ViewLimited is true when the room in view had to be trimmed: loading
	// older stops (CanLoadOlder) with the notice "memory limit reached;
	// older messages are not kept".
	ViewLimited bool
}

// Evict enforces the limits of docs/DESIGN.md §4.6. The session calls it
// after applying each frame; it is cheap when nothing is over. In order:
//
//   - a room past RoomMessages is trimmed to RoomMessagesKeep, when its
//     pane is at the bottom or not in view;
//   - past Rooms room records, records of rooms that are not joined go,
//     least recently viewed first;
//   - past RecordBytes: 1. rooms not in view, least recently viewed first,
//     are trimmed each to its newest EvictKeep messages; 2. records of
//     rooms that are not joined are dropped; 3. the room in view is trimmed
//     to what SetView's keep needs. Each step stops once under the budget;
//   - past Moved remembered moved messages, the oldest are forgotten.
//
// Every trim is Trim, which keeps I1 (docs/DESIGN.md §4.4): the client never
// believes it holds something it dropped; an "older" or gap row takes its
// place. A trim never cuts the room's tip above its checkpoint C, so the
// position recovery resumes from stays.
func (s *Store) Evict() EvictReport {
	var rep EvictReport
	s.evictCounts(&rep)
	s.evictRooms(&rep)
	s.evictBytes(&rep)
	s.evictMoved()
	slices.Sort(rep.Trimmed)
	rep.Trimmed = slices.Compact(rep.Trimmed)
	slices.Sort(rep.Dropped)
	return rep
}

func (s *Store) evictCounts(rep *EvictReport) {
	for id := range s.grown {
		if s.inView(id) && !s.view.atBottom {
			continue // scrolled back: kept, up to RoomMessagesMax
		}
		delete(s.grown, id)
		if len(s.homed[id]) > s.lim.RoomMessages && s.trimNewest(id, s.lim.RoomMessagesKeep) {
			rep.Trimmed = append(rep.Trimmed, id)
		}
	}
}

func (s *Store) evictRooms(rep *EvictReport) {
	n := 0
	for _, r := range s.rooms {
		if r.rec != nil {
			n++
		}
	}
	if n <= s.lim.Rooms {
		return
	}
	for _, id := range s.lru(func(id string, r *room) bool { return r.rec != nil && !r.joined && !s.inView(id) }) {
		if n <= s.lim.Rooms {
			return
		}
		s.dropRecord(id)
		rep.Dropped = append(rep.Dropped, id)
		n--
	}
}

func (s *Store) evictBytes(rep *EvictReport) {
	over := func() bool { return s.bytes > s.lim.RecordBytes }
	if !over() {
		return
	}
	// 1. The old end of rooms not in view, least recently viewed first.
	for _, id := range s.lru(func(id string, _ *room) bool {
		return !s.inView(id) && len(s.homed[id]) > s.lim.EvictKeep
	}) {
		if s.trimNewest(id, s.lim.EvictKeep) {
			rep.Trimmed = append(rep.Trimmed, id)
		}
		if !over() {
			return
		}
	}
	// 2. Room records of rooms that are not joined.
	for _, id := range s.lru(func(id string, r *room) bool { return r.rec != nil && !r.joined && !s.inView(id) }) {
		s.dropRecord(id)
		rep.Dropped = append(rep.Dropped, id)
		if !over() {
			return
		}
	}
	// 3. The room in view, down to what the viewport needs.
	if s.view.set && s.view.keep > 0 {
		if s.trimTo(s.view.room, s.view.keep) {
			rep.Trimmed = append(rep.Trimmed, s.view.room)
			rep.ViewLimited = true
			s.rooms[s.view.room].limited = true
		}
	}
}

// evictMoved forgets the oldest remembered moved messages past Moved. A
// forgotten one can come back as a ghost in a room it left, if a stale page
// of that room is loaded again: a bounded cost of a bounded store.
func (s *Store) evictMoved() {
	if len(s.gone) <= s.lim.Moved {
		return
	}
	ids := make([]LogID, 0, len(s.gone))
	for id := range s.gone {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b LogID) int { return cmp.Or(cmp.Compare(s.gone[a].log, s.gone[b].log), cmp.Compare(a, b)) })
	for _, id := range ids[:len(ids)-s.lim.Moved] {
		s.forget(id)
	}
}

// lru returns the rooms that pass keep, least recently viewed first, then
// by room_id, so eviction is deterministic.
func (s *Store) lru(keep func(string, *room) bool) []string {
	var ids []string
	for id, r := range s.rooms {
		if keep(id, r) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(s.rooms[a].used, s.rooms[b].used), strings.Compare(a, b))
	})
	return ids
}

// trimNewest trims a room's old end so that at most n of its messages stay,
// by winning log_id (Trim's order). Messages that share the cut log_id go
// too. It reports whether anything was dropped.
func (s *Store) trimNewest(roomID string, n int) bool {
	hm := s.homed[roomID]
	if len(hm) <= n {
		return false
	}
	logs := make([]LogID, 0, len(hm))
	for _, m := range hm {
		logs = append(logs, m.Log)
	}
	slices.SortFunc(logs, func(a, b LogID) int { return cmp.Compare(b, a) })
	return s.trimTo(roomID, logs[n]+1)
}

// trimTo is Trim(room, x) for eviction, with x lowered to C+1 so that the
// tip keeps its checkpoint (docs/DESIGN.md §6.2). It reports whether
// anything was dropped.
func (s *Store) trimTo(roomID string, x LogID) bool {
	if r := s.rooms[roomID]; r != nil && len(r.cov) > 0 {
		x = min(x, r.cov[len(r.cov)-1].Hi+1)
	}
	before := s.bytes
	s.Trim(roomID, x)
	return s.bytes < before
}

// dropRecord forgets a room's record, its delivery state, and its member
// state. A room that then holds nothing goes from the store entirely; its
// floor goes with it (a room that is not joined is not paged).
func (s *Store) dropRecord(id string) {
	r := s.rooms[id]
	s.bytes -= 2*int64(len(r.rec)) + r.listBytes
	for _, ms := range r.mships {
		s.bytes -= ms.size
	}
	r.rec, r.recLog, r.latest, r.memberCount = nil, 0, 0, -1
	r.list, r.listSet, r.listPos, r.listBytes, r.mships = nil, false, 0, 0, nil
	if len(s.homed[id]) == 0 && len(r.cov) == 0 && !r.mode.tracked && !r.mode.failed && len(r.mode.marks) == 0 && !s.inView(id) {
		delete(s.rooms, id)
		delete(s.homed, id)
		delete(s.raised, id)
		delete(s.grown, id)
		s.bytes -= roomCost + int64(len(id))
	}
}
