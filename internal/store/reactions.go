package store

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
)

// reactionState is every reaction set kept for one message (§4.7). Sets for
// a message that is not loaded are kept too.
type reactionState struct {
	sets map[string]reacSet // user_id -> winning set
	// first is, per emoji key, the least log_id of any set in which the
	// client saw it: the order of §4.7 ("the order in which they first
	// appeared"), the same on every client whatever the arrival order.
	first map[string]LogID
	form  map[string]string // emoji key -> the form first shown
}

type reacSet struct {
	log    LogID
	room   string   // room_id of its record: the room log it lies in (§4.3.1)
	emojis []string // emoji keys, deduplicated, in the order given
}

// emojiKey drops U+FE0F: entries that differ only in it are one entry (§4.7).
func emojiKey(e string) string { return strings.ReplaceAll(e, "\ufe0f", "") }

// ApplyReactions applies a reaction set record: the params of a reactions
// notification, or an element of a history result's reactions (§4.7). Each
// element of reactions[] replaces one user's set, with the record's log_id.
func (s *Store) ApplyReactions(raw jsontext.Value) (changed bool) {
	var rec struct {
		LogID     string `json:"log_id"`
		MessageID string `json:"message_id"`
		RoomID    string `json:"room_id"`
		Reactions []struct {
			From   jsontext.Value `json:"from"`
			Emojis []string       `json:"emojis"`
		} `json:"reactions"`
	}
	if raw.Kind() != '{' || proto.Unmarshal(raw, &rec) != nil {
		s.drop("reactions", "invalid record")
		return false
	}
	lg, err1 := proto.ParseLogID(rec.LogID)
	mid, err2 := proto.ParseLogID(rec.MessageID)
	if err1 != nil || err2 != nil || rec.RoomID != "" && !proto.ValidOpaqueID(rec.RoomID) {
		s.drop("reactions", "invalid ids")
		return false
	}
	r := s.room(rec.RoomID)
	r.seeLog(lg)
	if r.floor != 0 && lg < r.floor {
		return false // below the floor (N5)
	}
	st := s.reax[mid]
	if st == nil {
		st = &reactionState{sets: map[string]reacSet{}, first: map[string]LogID{}, form: map[string]string{}}
		s.reax[mid] = st
	}
	for _, e := range rec.Reactions {
		uid, ok := userID(e.From)
		if !ok {
			s.drop("reactions", "invalid from")
			continue
		}
		var keys []string
		for _, em := range e.Emojis {
			k := emojiKey(em)
			if k == "" || slices.Contains(keys, k) {
				continue // duplicates collapse (§4.7)
			}
			keys = append(keys, k)
			if f, ok := st.first[k]; !ok || lg < f || lg == f && em < st.form[k] {
				st.first[k] = lg
				st.form[k] = em
				changed = true
			}
		}
		if old, ok := st.sets[uid]; ok && lg <= old.log {
			continue
		}
		st.sets[uid] = reacSet{log: lg, room: rec.RoomID, emojis: keys}
		changed = true
	}
	return changed
}

// Reaction is one emoji's total on a message.
type Reaction struct {
	Emoji   string   // as first shown; compare with U+FE0F removed (§4.7)
	UserIDs []string // sorted
}

// Reactions returns the totals of a message, ordered by the least log_id of
// any set in which each emoji was seen, then by emoji (§4.7). A tombstone
// shows none (§4.4); its sets are kept.
func (s *Store) Reactions(mid LogID) []Reaction {
	if m := s.msgs[mid]; m != nil && m.Deleted {
		return nil
	}
	st := s.reax[mid]
	if st == nil {
		return nil
	}
	by := map[string][]string{}
	for uid, set := range st.sets {
		for _, k := range set.emojis {
			by[k] = append(by[k], uid)
		}
	}
	out := make([]Reaction, 0, len(by))
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(st.first[a], st.first[b]), strings.Compare(a, b))
	})
	for _, k := range keys {
		u := by[k]
		slices.Sort(u)
		out = append(out, Reaction{Emoji: st.form[k], UserIDs: u})
	}
	return out
}
