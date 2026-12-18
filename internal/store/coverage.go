package store

import (
	"cmp"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// MaxSegments is how many coverage segments a room keeps; a fifth drops the
// oldest (docs/DESIGN.md §4.4).
const MaxSegments = 4

// Segment is an interval [Lo, Hi] of log_ids in which the client holds every
// record of the room's log (invariant I1, docs/DESIGN.md §6.1). Lo == Hi+1 is
// an empty tip: a position with nothing at or above Lo loaded yet.
type Segment struct{ Lo, Hi LogID }

// coverage is a room's segments, oldest first, disjoint and not touching.
type coverage []Segment

// Segments returns a room's coverage, oldest first. The last is the tip;
// its Hi is the checkpoint C.
func (s *Store) Segments(roomID string) []Segment {
	if r := s.rooms[roomID]; r != nil {
		return slices.Clone(r.cov)
	}
	return nil
}

// Cover records that every record of the room's log in [lo, hi] has been
// applied (the caller's I1 promise). Segments that touch or overlap merge.
// If more than MaxSegments remain, the oldest is trimmed away, with its
// messages, so I1 still holds and no message outlives its coverage.
func (s *Store) Cover(roomID string, lo, hi LogID) {
	if lo == 0 || hi+1 < lo {
		return
	}
	r := s.room(roomID)
	cov := append(r.cov, Segment{lo, hi})
	slices.SortFunc(cov, func(a, b Segment) int { return cmp.Compare(a.Lo, b.Lo) })
	out := cov[:1]
	for _, g := range cov[1:] {
		last := &out[len(out)-1]
		if g.Lo <= last.Hi+1 {
			last.Hi = max(last.Hi, g.Hi)
		} else {
			out = append(out, g)
		}
	}
	r.cov = out
	if len(r.cov) > MaxSegments {
		s.Trim(roomID, r.cov[len(r.cov)-MaxSegments].Lo)
	}
}

// cut is c without [lo, hi]: a segment it falls in splits in two, and
// segments wholly inside go (the middle trim, slice M2.4c B7).
func (c coverage) cut(lo, hi LogID) coverage {
	var out coverage
	for _, g := range c {
		if g.Hi < lo || g.Lo > hi {
			out = append(out, g)
			continue
		}
		if g.Lo < lo {
			out = append(out, Segment{g.Lo, lo - 1})
		}
		if g.Hi > hi {
			out = append(out, Segment{hi + 1, g.Hi})
		}
	}
	return out
}

// ClearCoverage forgets a room's segments and keeps its records.
func (s *Store) ClearCoverage(roomID string) {
	if r := s.rooms[roomID]; r != nil {
		r.cov = nil
	}
}

// ResetRoom forgets a room's messages, their reaction sets, its segments,
// its pane marks (their positions are in the old log), its failed flag, its
// position of missing messages, the position it reached, and its head: for
// a log that is not the one the checkpoint came from (N3,
// docs/DESIGN.md §6.4 step 1) and for a room the user left (§6.4
// "Leaving"). The room record, member state, and floor stay (the floor
// never decreases, §4.3.3; only eviction drops a whole room, N37). Whether the room is tracked is the session's
// (SetTracked).
func (s *Store) ResetRoom(roomID string) {
	s.Trim(roomID, proto.MaxLogID+1)
	if r := s.rooms[roomID]; r != nil {
		r.cov = nil
		r.mode.marks = nil
		r.mode.memory = false
		r.mode.missing, r.mode.missingAfter = false, 0
		r.mode.failed = false // a later join starts as a new room (§6.4)
		r.limited = false
		r.head = r.latest
		r.reached = 0 // a position in the old log (N3), like head
	}
}

// Trim is the one operation that forgets (docs/DESIGN.md §4.4). It drops
// the room's messages whose winning snapshot has log_id < x, and the reaction
// sets below x that lie in the room's log, and cuts the segments and pane
// marks below x. A message with an old message_id whose winning snapshot is
// at or above x stays (history.json floor-advances-with-old-message-id-retained). Reaction
// sets at or above x, and sets in another room's log, stay even when their
// message goes (§4.7 keeps sets of messages that are not loaded): they may
// lie in a segment that remains, which is never paged again. So I1 holds
// afterwards, and a page loaded again brings back exactly what was dropped.
//
// A message that moved away is trimmed by its new room only. Its earlier
// records may lie in a segment of the room it left. So that a later page of
// that room cannot install one of them as a ghost, Trim remembers the
// dropped snapshot's log_id and room (only for a message seen to move,
// Message.Moved; also below the floor, since another room's log is not cut
// by this room's floor), and ApplyMessage ignores an older
// snapshot of the message that would home it elsewhere. An older one in the
// same room installs: it shows the old state until the newer record is
// loaded again, as above a gap row (docs/DESIGN.md §6.4 "What the cap
// costs").
func (s *Store) Trim(roomID string, x LogID) {
	s.dropMessages(roomID, x)
	for id, st := range s.reax {
		if s.msgs[id] != nil && s.msgs[id].RoomID != roomID {
			continue // a message homed elsewhere keeps its sets
		}
		for uid, set := range st.sets {
			if set.room == roomID && set.log < x {
				delete(st.sets, uid)
				s.bytes -= set.size
			}
		}
		if len(st.sets) == 0 && s.msgs[id] == nil {
			delete(s.reax, id)
			s.bytes -= st.size()
		}
	}
	r := s.rooms[roomID]
	if r == nil {
		return
	}
	r.trimMarks(x)
	var out coverage
	for i, g := range r.cov {
		tip := i == len(r.cov)-1
		switch {
		case g.Lo >= x:
			out = append(out, g)
		case g.Hi >= x:
			out = append(out, Segment{x, g.Hi})
		case tip && g.Hi+1 == x:
			// The tip ends just below x: everything up to its Hi is still
			// known, and nothing below x exists. Keep the position, empty,
			// so a resume pages forward from x (history.json
			// exact-checkpoint-boundary).
			out = append(out, Segment{x, g.Hi})
		}
	}
	r.cov = out
}

// dropMessages drops the room's messages whose winning snapshot has log_id
// < x, remembering the moved ones (see Trim). It does not touch segments.
func (s *Store) dropMessages(roomID string, x LogID) {
	for id, m := range s.homed[roomID] {
		if m.Log < x {
			s.trimMessage(roomID, id, m)
		}
	}
}

// trimMessage drops message m, homed in the room, remembering it if it
// moved (see Trim). It does not touch segments.
func (s *Store) trimMessage(roomID string, id LogID, m *Message) {
	if m.Moved {
		s.remember(id, trimmed{m.Log, roomID})
	}
	delete(s.homed[roomID], id)
	delete(s.msgs, id)
	s.bytes -= msgSize(m)
	s.touch(roomID, id)
}
