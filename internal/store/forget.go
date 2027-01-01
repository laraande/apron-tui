package store

import (
	"hash/maphash"
	"maps"
	"slices"
)

// maxRemoved bounds the removed accounts the store remembers, and as many of
// their earlier user_ids: past it one is forgotten, and a stale page could
// bring its records back.
const maxRemoved = 1024

// maxRemovedBytes bounds the bytes of all those user_ids together: past it
// the earlier ones are forgotten first, and one that is longer alone is not
// remembered.
const maxRemovedBytes = 1 << 20

// ForgetUser forgets an account the server removed, and its records: §3.3.3
// "Clients forget the user and the user's records" (N74). The messages whose
// winning snapshot is from the user go, with their reaction sets and the
// user's own sets on other messages, and the user's memberships and place
// in member lists. Where a room showed messages of theirs, one RowRemoved
// per run of them takes their place, counting them (N74, the M2.2e mockup:
// without the name). Records from the user that arrive later are ignored.
// olds are the account's earlier user_ids: their memberships and places in
// member lists go too, those that arrive later are ignored, and the account
// counts once as gone (N35); their messages and reactions stay, and later
// ones apply (N74).
// It returns the rooms whose messages or members changed, sorted.
func (s *Store) ForgetUser(uid string, olds ...string) []string {
	if uid == "" {
		return nil
	}
	s.noteRemoved(uid, false)
	for _, x := range olds {
		s.noteRemoved(x, true)
	}
	changed := map[string]bool{}
	for room, hm := range s.homed {
		if s.forgetIn(room, hm, uid) {
			changed[room] = true
		}
	}
	h := maphash.String(s.seed, uid)
	for id, st := range s.reax {
		if set, ok := st.sets[uid]; ok {
			delete(st.sets, uid)
			s.bytes -= set.size
			changed[set.room] = true
		}
		if st.hasOver(h) {
			// Counted past the limit (N37): it no longer counts.
			delete(st.over, h)
			s.bytes -= overCost
			if m := s.msgs[id]; m != nil {
				changed[m.RoomID] = true
			}
		}
		if len(st.sets) == 0 && s.msgs[id] == nil {
			delete(s.reax, id)
			s.bytes -= st.size()
		}
	}
	ids := append([]string{uid}, olds...)
	for id, r := range s.rooms {
		// N35: a removed account counts as one that left.
		var a account
		for _, x := range ids {
			r.tally(&a, x, x == uid)
		}
		if n := a.counted(); n > 0 {
			r.gone += n
			changed[id] = true
		}
		for _, x := range ids {
			if ms, ok := r.mships[x]; ok {
				delete(r.mships, x)
				s.bytes -= ms.size
				changed[id] = true
			}
			if u, ok := r.list[x]; ok {
				delete(r.list, x)
				size := 2 * int64(len(u))
				r.listBytes -= size
				s.bytes -= size
				changed[id] = true
			}
		}
	}
	out := make([]string, 0, len(changed))
	for id := range changed {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// noteRemoved adds uid to removed, or with old to removedOlds, within
// maxRemoved and maxRemovedBytes. An old uid pushes no newest one out.
func (s *Store) noteRemoved(uid string, old bool) {
	set := &s.removed
	if old {
		set = &s.removedOlds
	}
	if (*set)[uid] || len(uid) > maxRemovedBytes {
		return
	}
	// Any one goes: the bounds matter, not which.
	for k := range *set {
		if len(*set) < maxRemoved {
			break
		}
		s.dropRemoved(*set, k)
	}
	for _, from := range []map[string]bool{s.removedOlds, s.removed} {
		for k := range from {
			if s.removedBytes+len(uid) <= maxRemovedBytes {
				break
			}
			s.dropRemoved(from, k)
		}
		if old {
			break
		}
	}
	if s.removedBytes+len(uid) > maxRemovedBytes {
		return
	}
	if *set == nil {
		*set = map[string]bool{}
	}
	(*set)[uid] = true
	s.removedBytes += len(uid)
}

func (s *Store) dropRemoved(set map[string]bool, uid string) {
	if set[uid] {
		delete(set, uid)
		s.removedBytes -= len(uid)
	}
}

// Removed reports whether uid is an account the server removed and has not
// named as one that exists since (N74, N94).
func (s *Store) Removed(uid string) bool { return s.removed[uid] }

// RemovedMember is Removed for what tells who is in a room or there now (a
// member list, a membership, typing): an earlier user_id of a removed account
// counts too. Messages and reactions under one stay, so they ask Removed
// (N74).
func (s *Store) RemovedMember(uid string) bool { return s.removed[uid] || s.removedOlds[uid] }

// NewConnection forgets which accounts were removed: only frames sent
// before a removal carry its records, and a new connection's carry none
// (N74, N94). A user_id given to a new account later is not ignored.
func (s *Store) NewConnection() { s.removed, s.removedOlds, s.removedBytes = nil, nil, 0 }

// Unremove lets records of uid apply again: a user notification named it
// as an account that exists (N94).
func (s *Store) Unremove(uid string) {
	s.dropRemoved(s.removed, uid)
	s.dropRemoved(s.removedOlds, uid)
}

// forgetIn drops uid's messages homed in room, and puts a RowRemoved at
// each run of them that the room's view shows: any other row, a gap's
// too, ends a run, and a message the view does not show is not counted
// (the M2.2e reviews). Snapshots that only a reply quote holds go too:
// the quote then says "message unavailable". It reports whether anything
// went.
func (s *Store) forgetIn(room string, hm map[LogID]*Message, uid string) bool {
	if !slices.ContainsFunc(slices.Collect(maps.Values(hm)), func(m *Message) bool { return m.From == uid }) {
		return false
	}
	_, rows := s.View(room)
	var runs []Row
	in := false
	for _, x := range rows {
		if x.Kind != RowMessage || x.Msg.From != uid {
			in = false
			continue
		}
		if !in {
			// A mark sits where the run's first message was, as that
			// message did.
			runs = append(runs, Row{Kind: RowRemoved, key: x.key})
			in = true
		}
		runs[len(runs)-1].Count++
	}
	if len(runs) > 0 {
		r := s.room(room)
		for _, x := range runs {
			r.addMark(x)
		}
	}
	gone := len(runs) > 0
	for id, m := range hm {
		if m.From == uid {
			s.dropMessage(id, m)
			gone = true
		}
	}
	return gone
}

// dropMessage forgets one message and its reaction sets.
func (s *Store) dropMessage(id LogID, m *Message) {
	s.unhome(m.RoomID, id)
	s.touch(m.RoomID, id)
	delete(s.msgs, id)
	s.bytes -= msgSize(m)
	if g, ok := s.gone[id]; ok {
		delete(s.gone, id)
		s.bytes -= movedSize(g)
	}
	if st := s.reax[id]; st != nil {
		for _, set := range st.sets {
			s.bytes -= set.size
		}
		s.bytes -= st.size()
		delete(s.reax, id)
	}
}
