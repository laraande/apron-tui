package store

import "slices"

// senderSet is the distinct users of a room's homed messages, with how many
// messages each wrote, and the users sorted (slice M3.3a1, B2, B8).
type senderSet struct {
	n      map[string]int
	sorted []string
	// names is, per user, the from.name of their newest message by
	// message_id that was applied while the set held them (N86).
	names map[string]senderName
}

// senderName is a recorded from.name, "" when the message gives none, and
// the message_id and log_id of the snapshot it came from.
type senderName struct {
	name    string
	id, log LogID
}

// nameSize is the accounted size of a sender's name (docs/DESIGN.md §4.6).
func nameSize(name string) int64 { return 2 * int64(len(name)) }

func (s *Store) senderSet(room string) *senderSet {
	ss := s.senders[room]
	if ss == nil {
		ss = &senderSet{n: map[string]int{}, names: map[string]senderName{}}
		s.senders[room] = ss
	}
	return ss
}

// SenderName is the name of a sender of the room's homed messages: the
// from.name of their newest one by message_id (not by log_id: an edit may
// repeat the name of the time of posting, §3.3.1, §4.4), and the message_id
// and log_id of the snapshot that gave it. It stays while the room holds any
// message of theirs, also when the one that gave it went: after a move two
// rooms give a name for one message_id, and the greater log_id is the
// current snapshot's. name is "" when that message records none; id is 0
// when the room holds no message of theirs.
func (s *Store) SenderName(roomID, uid string) (name string, id, log LogID) {
	ss := s.senders[roomID]
	if ss == nil {
		return "", 0, 0
	}
	n := ss.names[uid]
	return n.name, n.id, n.log
}

// addSender counts message id of uid in the room, recorded as name in the
// snapshot at log.
func (s *Store) addSender(room, uid, name string, id, log LogID) {
	ss := s.senderSet(room)
	if uid == "" {
		return
	}
	// A later snapshot of the same message replaces its name; an older one,
	// which a reply may embed once the message was trimmed, does not.
	if old := ss.names[uid]; id > old.id || id == old.id && log >= old.log {
		s.bytes += nameSize(name) - nameSize(old.name)
		ss.names[uid] = senderName{name, id, log}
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

// dropSenders forgets the room's sender set.
func (s *Store) dropSenders(room string) {
	if ss := s.senders[room]; ss != nil {
		for _, n := range ss.names {
			s.bytes -= nameSize(n.name)
		}
		delete(s.senders, room)
	}
}

// unhome takes message id out of the room's homed messages, if it is there.
func (s *Store) unhome(room string, id LogID) {
	if m := s.homed[room][id]; m != nil {
		if ss := s.senders[room]; ss != nil {
			ss.remove(m.From)
			if ss.n[m.From] == 0 {
				s.bytes -= nameSize(ss.names[m.From].name)
				delete(ss.names, m.From)
			}
			if len(ss.n) == 0 {
				s.dropSenders(room) // a room's set does not outlive its messages
			}
		}
		delete(s.homed[room], id)
	}
}
