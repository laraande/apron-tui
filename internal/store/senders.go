package store

import "slices"

// senderSet is the distinct users of a room's homed messages, with how many
// messages each wrote, and the users sorted (slice M3.3a1, B2, B8).
type senderSet struct {
	n      map[string]int
	sorted []string
}

func (s *Store) senderSet(room string) *senderSet {
	ss := s.senders[room]
	if ss == nil {
		ss = &senderSet{n: map[string]int{}}
		s.senders[room] = ss
	}
	return ss
}

func (ss *senderSet) add(uid string) {
	if uid == "" {
		return
	}
	if ss.n[uid]++; ss.n[uid] == 1 {
		i, _ := slices.BinarySearch(ss.sorted, uid)
		ss.sorted = slices.Insert(ss.sorted, i, uid)
	}
}

func (ss *senderSet) remove(uid string) {
	if uid == "" || ss.n[uid] == 0 {
		return
	}
	if ss.n[uid]--; ss.n[uid] == 0 {
		delete(ss.n, uid)
		i, _ := slices.BinarySearch(ss.sorted, uid)
		ss.sorted = slices.Delete(ss.sorted, i, i+1)
	}
}

// unhome takes message id out of the room's homed messages, if it is there.
func (s *Store) unhome(room string, id LogID) {
	if m := s.homed[room][id]; m != nil {
		if ss := s.senders[room]; ss != nil {
			ss.remove(m.From)
			if len(ss.n) == 0 {
				delete(s.senders, room) // a room's set does not outlive its messages
			}
		}
		delete(s.homed[room], id)
	}
}
