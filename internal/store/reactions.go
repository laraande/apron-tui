package store

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
)

// reactionState is every reaction set kept for one message (§4.7). Sets for
// a message that is not loaded are kept too.
type reactionState struct {
	sets map[string]reacSet // user_id -> winning set
}

type reacSet struct {
	log    LogID
	room   string   // room_id of its record: the room log it lies in (§4.3.1)
	emojis []string // emoji keys, deduplicated, in the order given
	forms  []string // the form of each, as given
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
		st = &reactionState{sets: map[string]reacSet{}}
		s.reax[mid] = st
	}
	for _, e := range rec.Reactions {
		uid, ok := userID(e.From)
		if !ok {
			s.drop("reactions", "invalid from")
			continue
		}
		var keys, forms []string
		for _, em := range e.Emojis {
			k := emojiKey(em)
			if k == "" || slices.Contains(keys, k) {
				continue // duplicates collapse (§4.7)
			}
			keys, forms = append(keys, k), append(forms, em)
		}
		if old, ok := st.sets[uid]; ok && lg <= old.log {
			continue
		}
		st.sets[uid] = reacSet{log: lg, room: rec.RoomID, emojis: keys, forms: forms}
		changed = true
	}
	return changed
}

// Reaction is one emoji's total on a message.
type Reaction struct {
	Emoji   string   // as first shown; compare with U+FE0F removed (§4.7)
	UserIDs []string // sorted
}

// Reactions returns the totals of a message. N33: an emoji's position is
// the least log_id among the kept sets that hold it, then the emoji; N31:
// its form is the one in that set (at an equal log_id, the smaller string).
// Both are a function of the kept sets, so every client with the same sets
// shows the same totals, whatever the arrival order, also after Trim. A
// tombstone shows none (§4.4); its sets are kept.
func (s *Store) Reactions(mid LogID) []Reaction {
	if m := s.msgs[mid]; m != nil && m.Deleted {
		return nil
	}
	st := s.reax[mid]
	if st == nil {
		return nil
	}
	type total struct {
		first LogID
		form  string
		users []string
	}
	by := map[string]*total{}
	for uid, set := range st.sets {
		for i, k := range set.emojis {
			t := by[k]
			if t == nil {
				t = &total{first: set.log, form: set.forms[i]}
				by[k] = t
			} else if set.log < t.first || set.log == t.first && set.forms[i] < t.form {
				t.first, t.form = set.log, set.forms[i]
			}
			t.users = append(t.users, uid)
		}
	}
	keys := slices.Collect(maps.Keys(by))
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(by[a].first, by[b].first), strings.Compare(a, b))
	})
	out := make([]Reaction, 0, len(keys))
	for _, k := range keys {
		t := by[k]
		slices.Sort(t.users)
		out = append(out, Reaction{Emoji: t.form, UserIDs: t.users})
	}
	return out
}
