package store

import (
	"slices"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

// Unread counts (docs/DESIGN.md §4.5): the session keeps each room's read
// cursor R and counts over the messages the store holds. The store notes
// which rooms' messages changed, so that a count is made again only for
// them.

// Unread calls f for each of the room's shown messages after r
// (message_id > r) that are not from you and not tombstones, with whether
// its body.mentions holds you (docs/DESIGN.md §4.5). A shown message is a
// delivered one homed in the room (N25); a message below the tip inside a
// gap counts too, where the count is a lower bound anyway. It walks the
// whole room: the session does it when a room's R starts or your user_id
// changes, and counts one message at a time after that (UnreadOne).
func (s *Store) Unread(roomID string, r LogID, you string, f func(id LogID, mention bool)) {
	for id, m := range s.homed[roomID] {
		s.unreadWork++
		if c, men := m.unread(r, you); c {
			f(id, men)
		}
	}
}

// UnreadOne reports whether message id counts as unread in the room at r,
// as Unread counts it; false when the room does not hold it.
func (s *Store) UnreadOne(roomID string, id, r LogID, you string) (counted, mention bool) {
	s.unreadWork++
	if m := s.homed[roomID][id]; m != nil {
		return m.unread(r, you)
	}
	return false, false
}

// unread: by message_id, so an edit that adds a mention to a message at or
// below r does not count (N99).
func (m *Message) unread(r LogID, you string) (counted, mention bool) {
	if m.ID <= r || !m.Delivered || m.Deleted || (you != "" && m.From == you) {
		return false, false
	}
	return true, you != "" && slices.Contains(m.mentions(), you)
}

// UnreadWork is how many messages Unread and UnreadOne looked at, for
// tests that bound the work (the Pi budget, CLAUDE.md).
func (s *Store) UnreadWork() int { return s.unreadWork }

// Newest is the message_id of the room's newest shown message; 0 for
// none.
func (s *Store) Newest(roomID string) LogID {
	var newest LogID
	for id, m := range s.homed[roomID] {
		if m.Delivered {
			newest = max(newest, id)
		}
	}
	return newest
}

// NewestFrom is the message_id of the newest shown message in the room that
// is from user and has an id above lo and at or below hi; 0 for none
// (N128: your own post after a saved read cursor means you read up to it).
// A tombstone of yours counts: the pane draws it as a row, and the divider
// goes by the rows, as Newest does.
func (s *Store) NewestFrom(roomID, user string, lo, hi LogID) LogID {
	var newest LogID
	if user == "" {
		return 0
	}
	for id, m := range s.homed[roomID] {
		if m.Delivered && m.From == user && id > lo && id <= hi {
			newest = max(newest, id)
		}
	}
	return newest
}

// Tip is the room's newest segment, whose Hi is the checkpoint C; false
// when it has none. Unlike Segments it copies nothing.
func (s *Store) Tip(roomID string) (Segment, bool) {
	if r := s.rooms[roomID]; r != nil && len(r.cov) > 0 {
		return r.cov[len(r.cov)-1], true
	}
	return Segment{}, false
}

// Incomplete reports whether a direct room may have lost messages after r:
// eviction trimmed it, or NoHistoryAfter. Its count is then a lower bound.
// A covered room asks only NoHistoryAfter: the memory flag eviction set
// while it was direct is not cleared when it is tracked and covered.
func (s *Store) Incomplete(roomID string, r LogID) bool {
	rm := s.rooms[roomID]
	if rm == nil {
		return false
	}
	return rm.mode.memory || s.NoHistoryAfter(roomID, r)
}

// NoHistoryAfter reports whether the room reconnected without history
// with r at or below the newest message it held, or the top of its tip (the
// "no history" row at or after r, docs/DESIGN.md §4.4; MarkNoHistory): what
// came in while away is missing.
func (s *Store) NoHistoryAfter(roomID string, r LogID) bool {
	rm := s.rooms[roomID]
	return rm != nil && slices.ContainsFunc(rm.mode.marks, func(m Row) bool {
		return m.Kind == RowNoHistory && m.key.pos >= r
	})
}

// TakeChanged calls f for each message whose state in a room changed since
// the last call: installed, replaced, moved in or out, or dropped. It then
// forgets them.
func (s *Store) TakeChanged(f func(roomID string, id LogID)) {
	for room, ids := range s.changed {
		for id := range ids {
			f(room, id)
		}
	}
	clear(s.changed)
}

// touch notes that message id changed in a room (TakeChanged).
func (s *Store) touch(roomID string, id LogID) {
	if s.changed == nil {
		s.changed = map[string]map[LogID]bool{}
	}
	ids := s.changed[roomID]
	if ids == nil {
		ids = map[LogID]bool{}
		s.changed[roomID] = ids
	}
	ids[id] = true
}

// Mentions reports whether the snapshot's body.mentions holds user.
func (m *Message) Mentions(user string) bool {
	return user != "" && slices.Contains(m.mentions(), user)
}

// mentions is the snapshot's body.mentions, read once. A body or a list of
// the wrong shape mentions no one: the message itself is shown all the
// same.
func (m *Message) mentions() []string {
	if m.mentionsRead {
		return m.mentioned
	}
	m.mentionsRead = true
	var head struct {
		Body jsontext.Value `json:"body"`
	}
	if proto.Unmarshal(m.Raw, &head) != nil || head.Body.Kind() != '{' {
		return nil
	}
	var body struct {
		Mentions []string `json:"mentions"`
	}
	if proto.Unmarshal(head.Body, &body) == nil {
		m.mentioned = body.Mentions
	}
	return m.mentioned
}
