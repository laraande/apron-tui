package store

import (
	"cmp"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
)

// Limits are the store's memory limits (docs/DESIGN.md §4.6). A server or a
// spammer must not be able to grow the process without bound; bytes are the
// binding limit, and the counts keep single structures small. A zero field
// takes its default, and so does a negative one.
type Limits struct {
	// RecordBytes is the byte budget for the records of one server:
	// messages, reaction sets, memberships, room records. Each counts as
	// the length of its raw JSON times two, and so does each sender's name
	// kept beside the messages (SenderName). Default 128 MiB.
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
	// Rooms is how many rooms the store keeps state for. Past it, rooms
	// that are not joined, not tracked, and not in view go entirely, least
	// recently viewed first. Default 5 000.
	Rooms int
	// ReactionSets is how many users' sets one message keeps; further users
	// are counted (ReactionsNotKept) but not kept. Default 1 000.
	ReactionSets int
	// ReactionEmojis is how many distinct emojis one user's set keeps: the
	// first ones in the order given; the rest are dropped (N37). Default 256.
	ReactionEmojis int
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
		ReactionEmojis:   256,
		Members:          10000,
		Moved:            10000,
	}
}

// WithDefaults returns the limits a store made with l keeps: each field
// that is zero or negative set to its default (DefaultLimits), and
// RoomMessagesKeep and RoomMessagesMax put on either side of RoomMessages.
func (l Limits) WithDefaults() Limits {
	d := DefaultLimits()
	l.RecordBytes = orDefault(l.RecordBytes, d.RecordBytes)
	l.RoomMessages = orDefault(l.RoomMessages, d.RoomMessages)
	l.RoomMessagesKeep = min(orDefault(l.RoomMessagesKeep, d.RoomMessagesKeep), l.RoomMessages)
	l.RoomMessagesMax = max(orDefault(l.RoomMessagesMax, d.RoomMessagesMax), l.RoomMessages)
	l.EvictKeep = orDefault(l.EvictKeep, d.EvictKeep)
	l.Rooms = orDefault(l.Rooms, d.Rooms)
	l.ReactionSets = orDefault(l.ReactionSets, d.ReactionSets)
	l.ReactionEmojis = orDefault(l.ReactionEmojis, d.ReactionEmojis)
	l.Members = orDefault(l.Members, d.Members)
	l.Moved = orDefault(l.Moved, d.Moved)
	return l
}

func orDefault[T int | int64](v, d T) T {
	if v <= 0 {
		return d
	}
	return v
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
	keep, hi LogID
	atBottom bool
}

// SetView tells the store which room's pane is in view, for eviction: keep
// is the least message_id that the viewport and one page around it need,
// hi the message_id of the last message within two pane heights below the
// view (0 for none), and atBottom whether the pane shows the newest
// message. Keep 0 is the newest EvictKeep messages at the bottom, and all
// of them elsewhere. Scrolled back past a limit, a room on a server with
// history keeps the messages from keep to hi and its newest, and drops the
// middle (trimMiddle; N92, slice M2.4c B7). The view also marks the room
// used, for "least recently viewed" (docs/DESIGN.md §4.6). A room that
// comes into view may load older messages again.
func (s *Store) SetView(roomID string, keep, hi LogID, atBottom bool) {
	r := s.room(roomID)
	if !s.view.set || s.view.room != roomID {
		r.limited = false
	}
	if freesMore(s.view, roomID, keep, atBottom) {
		s.stuck, s.roomsStuck = 0, 0 // step 3 may free something new, or a room left view
	}
	s.clock++
	r.used = s.clock
	s.view = viewState{set: true, room: roomID, keep: keep, hi: hi, atBottom: atBottom}
	if atBottom {
		s.grown[roomID] = true // the count limit applies again
	}
}

// freesMore reports whether a new view may let eviction free what the
// old one kept: another room, the bottom, or a higher keep (keep 0 away
// from the bottom keeps all). Scrolling back keeps more, and does not
// start a stuck store's passes again (found by the M2.2d3 spec review:
// every scroll key ran all the steps); nor does a lower hi, though the
// middle trim of step 5 may then cut more: that waits until the budget
// grew by a further 1/64 (N38).
func freesMore(old viewState, room string, keep LogID, atBottom bool) bool {
	switch {
	case !old.set || old.room != room || old.atBottom != atBottom:
		return true
	case atBottom:
		return false
	default:
		return keep > 0 && (old.keep == 0 || keep > old.keep)
	}
}

// ClearView says no room's pane is in view.
func (s *Store) ClearView() { s.view, s.stuck, s.roomsStuck = viewState{}, 0, 0 }

func (s *Store) inView(roomID string) bool { return s.view.set && s.view.room == roomID }

// ViewRoom is the room SetView named, or "" when no room is in view.
func (s *Store) ViewRoom() string { return s.view.room }

// Joined reports whether the user is in a room, as the latest listing or
// update said.
func (s *Store) Joined(roomID string) bool {
	r := s.rooms[roomID]
	return r != nil && r.joined
}

// SetJoined records whether the user is in a room. room_list and
// room_update set it too. Records of rooms that are not joined are dropped
// first when the store is over a limit (docs/DESIGN.md §4.6).
func (s *Store) SetJoined(roomID string, joined bool) {
	if r := s.rooms[roomID]; r != nil || joined {
		s.room(roomID).joined = joined
	}
	if !joined {
		if r := s.rooms[roomID]; r != nil {
			r.rowless = false // a room not joined is dropped as such
		}
		s.roomsStuck = 0 // the room may go now
	}
}

// SetRowless records that the session lists a joined room nowhere: it has
// no row, and is not tracked (docs/DESIGN.md §4.6). Past the room
// limit the store drops such a room as it drops one that is not joined.
func (s *Store) SetRowless(roomID string, rowless bool) {
	r := s.rooms[roomID]
	if r == nil || r.rowless == rowless {
		return
	}
	r.rowless = rowless
	if rowless {
		// The newest goes last, so that a room refused a row just now,
		// which the user may have joined themselves, outlasts the rest.
		s.clock++
		r.used = s.clock
		s.roomsStuck = 0 // the room may go now
	}
}

// CanLoadOlder reports whether a room may load older messages: false once it
// holds RoomMessagesMax messages, or after Evict trimmed it while it was in
// view, until it comes into view again. The room's older row then reads
// "earlier messages · memory limit reached" and asks nothing
// (docs/DESIGN.md §4.6, slice M2.4c B5).
func (s *Store) CanLoadOlder(roomID string) bool {
	r := s.rooms[roomID]
	return (r == nil || !r.limited) && len(s.homed[roomID]) < s.lim.RoomMessagesMax
}

// EvictReport says what Evict did.
type EvictReport struct {
	Trimmed []string // rooms whose old end was trimmed, sorted
	Dropped []string // rooms whose record was dropped, sorted
	// DroppedRowless are the rooms of evictRooms that were joined with no
	// row (SetRowless) when dropped, oldest use first: the session notes
	// them, since the store no longer says they were joined.
	DroppedRowless []string
	// ViewLimited is true when the room in view had to be trimmed: loading
	// older stops (CanLoadOlder), and its older row says "memory limit
	// reached".
	ViewLimited bool
	// Over is true when the store is still past RecordBytes after every
	// step (N38): what is left is not evictable without breaking I1, such
	// as joined room records and the records of rooms whose checkpoint does
	// not move. The session may stop tracking rooms, or reconnect.
	Over bool
}

// Evict enforces the limits of docs/DESIGN.md §4.6. The session calls it
// after each frame, once the frame's records are applied and their coverage
// is recorded (Cover): never between a page and its Cover, or the segment
// would claim records that Evict just dropped, breaking I1. It is cheap when
// nothing is over. In order:
//
//   - a room past RoomMessages is trimmed to RoomMessagesKeep, when its
//     pane is at the bottom or not in view, or past RoomMessagesMax when
//     it is scrolled back: there, on a server with history, the middle
//     goes (trimMiddle), else it is trimmed as at the bottom (N92);
//   - past Rooms rooms, rooms that are not joined (or joined with no row,
//     SetRowless), not tracked, and not in view go entirely, least recently viewed first;
//   - past RecordBytes: 1. rooms not in view, least recently viewed first,
//     are trimmed each to its newest EvictKeep messages; 2. records and
//     member state of rooms that are not joined are dropped; 3. the room in
//     view is trimmed to what SetView's keep needs; 4. reaction sets of
//     messages that are not loaded and that lie in no segment go, then the
//     messages of rooms in direct mode that are not in view (session
//     scrollback; a room that is not joined goes entirely, also one that
//     holds segments, read without joining); 5. the room in
//     view scrolled back: its middle (trimMiddle), else as at the bottom
//     (N92). The steps stop
//     at 9/10 of the budget, so the next frames do not start again. When a
//     pass ends still over (EvictReport.Over, N38), the next passes skip the
//     budget until it grew by a further 1/64, so a stuck store does not
//     repeat the work on every frame;
//   - past Moved remembered moved messages, the oldest are forgotten.
//
// Every trim is Trim, which keeps I1 (docs/DESIGN.md §4.4): the client never
// believes it holds something it dropped; an "older" or gap row takes its
// place. A trim never cuts the room's tip above its checkpoint C, so the
// position recovery resumes from stays (see trimTo).
func (s *Store) Evict() EvictReport {
	var rep EvictReport
	s.evictCounts(&rep)
	s.evictRooms(&rep)
	s.evictBytes(&rep)
	s.evictMoved()
	rep.Over = s.bytes > s.lim.RecordBytes
	slices.Sort(rep.Trimmed)
	rep.Trimmed = slices.Compact(rep.Trimmed)
	slices.Sort(rep.Dropped)
	return rep
}

func (s *Store) evictCounts(rep *EvictReport) {
	for id := range s.grown {
		back := s.inView(id) && !s.view.atBottom
		if back && len(s.homed[id]) <= s.lim.RoomMessagesMax {
			continue // scrolled back: kept, up to RoomMessagesMax
		}
		if back {
			// N92: past RoomMessagesMax scrolled back, the middle goes on a
			// server with history (slice M2.4c); else the interim rule.
			switch s.trimMiddle(id, s.lim.RoomMessagesKeep) {
			case middleWait:
				continue // B9: tried again at the next Evict, still grown
			case middleDone:
				delete(s.grown, id)
				rep.Trimmed = append(rep.Trimmed, id)
				continue
			}
		}
		delete(s.grown, id)
		if len(s.homed[id]) > s.lim.RoomMessages && s.trimNewest(id, s.lim.RoomMessagesKeep) {
			rep.Trimmed = append(rep.Trimmed, id)
			if back {
				// N92: past RoomMessagesMax scrolled back, trimmed as at
				// the bottom; what was read may go.
				rep.ViewLimited = true
				s.rooms[id].limited = true
			}
		}
	}
}

// rowlessReserve is how many joined rooms with no row the store keeps
// past Limits.Rooms: a room refused a row just now may be one the user
// joined, whose result comes a moment after its room_update.
const rowlessReserve = 16

// droppable reports a room evictRooms may drop: not joined, or joined
// with no row, and neither tracked nor in view.
func droppable(s *Store, id string, r *room) bool {
	return (!r.joined || r.rowless) && !r.mode.tracked && !s.inView(id)
}

func (s *Store) evictRooms(rep *EvictReport) {
	if len(s.rooms) <= s.lim.Rooms || len(s.rooms) == s.roomsStuck {
		return
	}
	// What cannot go (rooms with a row, tracked, in view) may itself pass
	// the limit, as rooms the user joined do: the reserve is on top.
	rowless, fixed := 0, 0
	for id, r := range s.rooms {
		if r.rowless && r.joined {
			rowless++
		}
		if !droppable(s, id, r) {
			fixed++
		}
	}
	keep := max(s.lim.Rooms, fixed) + min(rowless, rowlessReserve)
	defer func() {
		if len(s.rooms) > s.lim.Rooms {
			s.roomsStuck = len(s.rooms) // nothing more to drop until it changes
		} else {
			s.roomsStuck = 0
		}
	}()
	for _, id := range s.lru(func(id string, r *room) bool { return droppable(s, id, r) }) {
		if len(s.rooms) <= keep {
			return
		}
		if r := s.rooms[id]; r.joined && r.rowless {
			rep.DroppedRowless = append(rep.DroppedRowless, id)
		}
		s.dropRoom(id)
		rep.Dropped = append(rep.Dropped, id)
	}
}

// dropRoom forgets everything about a room that is not joined, or has no
// row: its
// messages, segments, marks, record, and member state. It goes from the
// store, with its floor; a later record or message starts it again.
func (s *Store) dropRoom(id string) {
	s.Trim(id, proto.MaxLogID+1)
	r := s.rooms[id]
	r.cov, r.mode.marks, r.mode.failed, r.mode.memory = nil, nil, false, false
	r.mode.missing, r.mode.missingAfter = false, 0
	s.dropRecord(id)
}

func (s *Store) evictBytes(rep *EvictReport) {
	if s.bytes <= s.lim.RecordBytes {
		s.stuck = 0
		return
	}
	target := s.lim.RecordBytes - s.lim.RecordBytes/10
	over := func() bool { return s.bytes > target }
	if s.stuck != 0 && s.bytes < s.stuck+s.lim.RecordBytes/64 {
		return // the last pass freed all it could
	}
	s.evictSteps(rep, over)
	if s.bytes > s.lim.RecordBytes {
		s.stuck = s.bytes
	} else {
		s.stuck = 0
	}
}

func (s *Store) evictSteps(rep *EvictReport, over func() bool) {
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
	// 2. Room records and member state of rooms that are not joined. A
	// tracked room is joined, or open to read (docs/DESIGN.md §6.3); a
	// stale flag must not cost it its record.
	for _, id := range s.lru(func(id string, r *room) bool {
		return !r.joined && !r.mode.tracked && !s.inView(id) && (r.rec != nil || r.listSet || len(r.mships) > 0)
	}) {
		s.dropRecord(id)
		rep.Dropped = append(rep.Dropped, id)
		if !over() {
			return
		}
	}
	// 3. The room in view, down to what the viewport needs: at the bottom
	// with no keep, its newest EvictKeep messages, which hold the
	// viewport and a page (found by the M2.2d2 code review: the watched
	// room could not be trimmed at all).
	// Scrolled back, to keep.
	if s.view.set && (s.view.keep > 0 || s.view.atBottom) {
		trim := func() bool { return s.trimNewest(s.view.room, s.lim.EvictKeep) }
		if !s.view.atBottom {
			trim = func() bool { return s.trimTo(s.view.room, s.view.keep) }
		}
		if trim() {
			s.viewLimited(rep)
		}
		if !over() {
			return
		}
	}
	// 4. Reaction sets of messages that are not loaded (no total shows
	// them) and that lie in no segment of their room: I1 does not hold them.
	// Not in a room whose recovery runs: its pages are covered only when it
	// completes.
	for id, st := range s.reax {
		if s.msgs[id] != nil {
			continue
		}
		for uid, set := range st.sets {
			if r := s.rooms[set.room]; r == nil || !r.recovering && !r.cov.closedHolds(set.log) {
				delete(st.sets, uid)
				s.bytes -= set.size
			}
		}
		if len(st.sets) == 0 {
			s.bytes -= st.size()
			delete(s.reax, id)
		}
	}
	// Then direct-mode rooms not in view: their scrollback is session-only,
	// and with no segment there is no I1 to keep. A room not joined that
	// holds segments, read without joining, goes whole too: a read asks
	// for it again (slice M3.10h).
	for _, id := range s.lru(func(id string, r *room) bool {
		return !s.inView(id) && !r.mode.tracked && (len(r.cov) == 0 || !r.joined) && len(s.homed[id]) > 0
	}) {
		if !over() {
			return
		}
		if s.rooms[id].joined {
			s.Trim(id, proto.MaxLogID+1)
			s.markMemory(s.rooms[id], true)
			rep.Trimmed = append(rep.Trimmed, id)
		} else {
			s.dropRoom(id)
			rep.Dropped = append(rep.Dropped, id)
		}
	}
	// 5. N92: still over with the pane scrolled back, the room in view as
	// at the bottom, so that a pane left scrolled back does not grow the
	// process without bound. Last: what is being read goes only when
	// nothing else frees enough (found by the re-check of the M2.2d3
	// fixes).
	// On a server with history its middle goes, the view kept (N92's
	// target, slice M2.4c B6); while its recovery or a page load runs,
	// nothing, and the pass reports Over (B9, N38).
	if !over() || !s.view.set || s.view.atBottom {
		return
	}
	switch s.trimMiddle(s.view.room, s.lim.EvictKeep) {
	case middleDone:
		rep.Trimmed = append(rep.Trimmed, s.view.room)
	case middleNo:
		if s.trimNewest(s.view.room, s.lim.EvictKeep) {
			s.viewLimited(rep)
		}
	}
}

// middle is what trimMiddle did.
type middle int

const (
	middleNo   middle = iota // not for this room: the interim rule runs (N92)
	middleWait               // a recovery or page load runs: nothing trimmed (B9)
	middleDone               // the middle went
)

// trimMiddle is N92's target (slice M2.4c B6–B8): the room in view,
// scrolled back, in covered mode on a server with history (tracked, not
// failed), keeps its view part, the messages with message_id from keep to
// the view's hi, and its newest n messages by winning log_id (trimNewest's
// order), and drops what lies between: every message homed in the room
// with message_id above hi and winning log_id in the cut, with the
// reaction sets in the room's log there of messages it no longer holds,
// and the marks there. The coverage loses the cut range, as an ordinary gap
// row that loads again (DESIGN §6.4 LoadGap): the segment it falls in
// splits, segments wholly inside go. A message of the view part stays with
// its sets though its snapshot or a set lies in the cut: the cut claims
// nothing, so I1 holds. N129: one shown only by its winning log_id, in the
// cut (its message_id in no segment left), hides until the gap loads
// again, a known limit. The cut stops below C, so the tip keeps its Hi;
// it does not set limited.
//
// More than MaxSegments segments after the cut: those wholly older than
// keep are trimmed first (Trim to keep, B8). It reports middleNo, and
// trims nothing, where the interim rule runs: another room or mode, no hi,
// nothing between the parts (N130: also once reading down through the gap
// piled up messages below keep), or still too many segments; middleWait while
// a recovery or page load of the room runs (B9).
func (s *Store) trimMiddle(roomID string, n int) middle {
	r, v := s.rooms[roomID], s.view
	if r == nil || !s.inView(roomID) || v.atBottom || !s.cfg.History || !r.mode.tracked || r.mode.failed ||
		len(r.cov) == 0 || v.hi == 0 || v.hi < v.keep {
		return middleNo
	}
	if r.recovering || r.loading {
		return middleWait
	}
	hm := s.homed[roomID]
	if len(hm) <= n {
		return middleNo
	}
	logs := make([]LogID, 0, len(hm))
	for _, m := range hm {
		logs = append(logs, m.Log)
	}
	slices.SortFunc(logs, func(a, b LogID) int { return cmp.Compare(b, a) })
	// The newest part is above logs[n] (trimNewest); the cut ends below
	// it, and below C.
	lo, hi := v.hi+1, min(logs[n], r.cov[len(r.cov)-1].Hi-1)
	cut := func(id LogID, m *Message) bool { return id > v.hi && m.Log >= lo && m.Log <= hi }
	between := false
	for id, m := range hm {
		between = between || cut(id, m)
	}
	if lo > hi || !between {
		return middleNo // the parts meet: nothing between them
	}
	cov := r.cov.cut(lo, hi)
	old := len(cov) > MaxSegments
	if old {
		kept := 0
		for _, g := range cov {
			if g.Hi >= v.keep {
				kept++
			}
		}
		if kept > MaxSegments {
			return middleNo
		}
		s.Trim(roomID, v.keep) // B8: the older row takes their place
	}
	for id, m := range hm {
		if cut(id, m) {
			s.trimMessage(roomID, id, m)
		}
	}
	for id, st := range s.reax {
		if s.msgs[id] != nil {
			continue // a message held keeps its sets
		}
		for uid, set := range st.sets {
			if set.room == roomID && set.log >= lo && set.log <= hi {
				delete(st.sets, uid)
				s.bytes -= set.size
			}
		}
		if len(st.sets) == 0 {
			delete(s.reax, id)
			s.bytes -= st.size()
		}
	}
	r.dropMarks(func(m Row) bool { return m.key.pos >= lo && m.key.pos <= hi })
	r.cov = r.cov.cut(lo, hi)
	return middleDone
}

// viewLimited reports a trim of the room in view: loading older stops.
func (s *Store) viewLimited(rep *EvictReport) {
	rep.Trimmed = append(rep.Trimmed, s.view.room)
	rep.ViewLimited = true
	s.rooms[s.view.room].limited = true
}

// evictMoved forgets the oldest remembered moved messages past Moved,
// down to 9/10 of it. A forgotten one can come back as a ghost in a room it
// left, if a stale page of that room is loaded again (N37): a bounded cost of
// a bounded store.
func (s *Store) evictMoved() {
	if len(s.gone) <= s.lim.Moved {
		return
	}
	keep := s.lim.Moved - s.lim.Moved/10
	ids := make([]LogID, 0, len(s.gone))
	for id := range s.gone {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b LogID) int { return cmp.Or(cmp.Compare(s.gone[a].log, s.gone[b].log), cmp.Compare(a, b)) })
	for _, id := range ids[:len(ids)-keep] {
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

// trimTo is Trim(room, x) for eviction, except that the tip keeps its
// checkpoint C (docs/DESIGN.md §6.2): Trim stops at C+1. In a covered room C
// follows the live records, so little lies above it. In a failed room C does
// not move (docs/DESIGN.md §6.5), so the messages above C up to x go too,
// without touching the segments: they lie in none, so I1 holds, the failure
// row says that messages after C may be missing, and a retry pages them
// again. Not while that retry runs (SetRecovering): its pages are above C
// until its Cover, which would claim what was dropped. It reports whether
// anything changed.
func (s *Store) trimTo(roomID string, x LogID) bool {
	r := s.rooms[roomID]
	if r == nil {
		return false
	}
	bytes, cov, marks := s.bytes, slices.Clone(r.cov), len(r.mode.marks)
	if n := len(r.cov); n > 0 && x > r.cov[n-1].Hi+1 {
		s.Trim(roomID, r.cov[n-1].Hi+1)
		if r.mode.tracked && r.mode.failed && !r.recovering {
			s.dropMessages(roomID, x)
		}
	} else {
		s.Trim(roomID, x)
	}
	changed := s.bytes < bytes || !slices.Equal(cov, r.cov) || len(r.mode.marks) != marks
	s.markMemory(r, changed)
	return changed
}

// markMemory notes that eviction trimmed a room in direct mode: what went
// cannot be loaded again, and its pane says so (RowMemory). A room with a
// segment shows the older row instead.
func (s *Store) markMemory(r *room, trimmed bool) {
	if trimmed && len(r.cov) == 0 && !r.mode.tracked {
		r.mode.memory = true
		r.markMissing()
	}
}

// dropRecord forgets a room's record, its delivery state, and its member
// state. Its recLog stays, so an older record does not come back in its
// place (§2.3). A room that then holds nothing goes from the store
// entirely, with its floor and recLog (N37; a room that is not joined is not
// paged).
func (s *Store) dropRecord(id string) {
	r := s.rooms[id]
	s.bytes -= 2 * int64(len(r.rec))
	s.dropMembers(r)
	r.rec, r.latest, r.memberCount = nil, 0, -1
	r.countPos, r.gone = 0, 0
	if len(s.homed[id]) == 0 && len(r.cov) == 0 && !r.mode.tracked && !r.mode.failed && len(r.mode.marks) == 0 && !s.inView(id) {
		delete(s.rooms, id)
		delete(s.homed, id)
		s.dropSenders(id)
		delete(s.raised, id)
		delete(s.grown, id)
		s.bytes -= roomCost + int64(len(id))
	}
}

// dropMembers forgets a room's members list and memberships.
func (s *Store) dropMembers(r *room) {
	s.bytes -= r.listBytes
	for _, ms := range r.mships {
		s.bytes -= ms.size
	}
	r.list, r.listSet, r.listPos, r.listBytes, r.mships = nil, false, 0, 0, nil
}

// SetLoading records whether a page load of the room runs (sent, or in
// a short retry_after wait): the middle trim waits meanwhile (N92, slice
// M2.4c B9), since a load extends a segment page by page and a cut in
// that segment between two pages would break it. The session sets it for
// the room in view before each Evict.
func (s *Store) SetLoading(roomID string, loading bool) {
	if r := s.rooms[roomID]; r != nil {
		r.loading = loading
	}
}

// SetRecovering records whether a recovery of the room is running
// (docs/DESIGN.md §6.3 phase recovering). Its pages lie above C and are
// covered only when it completes, so eviction keeps every record above C
// meanwhile (N38). The session sets it when a recovery starts and clears
// it when it completes or fails.
func (s *Store) SetRecovering(roomID string, recovering bool) {
	if r := s.rooms[roomID]; r != nil || recovering {
		s.room(roomID).recovering = recovering
	}
}
