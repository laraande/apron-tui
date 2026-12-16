package store

import (
	"cmp"
	"encoding/json/jsontext"
	"hash/maphash"
	"maps"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
)

// reactionState is every reaction set kept for one message (§4.7). Sets for
// a message that is not loaded are kept too.
type reactionState struct {
	sets map[string]reacSet // user_id -> winning set
	// over holds a hash of each user past Limits.ReactionSets: counted, not
	// kept (docs/DESIGN.md §4.6, N37). At most overCap times the limit.
	over map[uint64]struct{}
}

type reacSet struct {
	log    LogID
	room   string   // room_id of its record: the room log it lies in (§4.3.1)
	emojis []string // emoji keys, deduplicated, in the order given
	forms  []string // the form of each, as given
	size   int64    // accounted bytes
}

// size is the accounted size of a reaction state without its sets.
func (st *reactionState) size() int64 { return reaxCost + overCost*int64(len(st.over)) }

// emojiKey drops U+FE0F: entries that differ only in it are one entry (§4.7).
func emojiKey(e string) string { return strings.ReplaceAll(e, "\ufe0f", "") }

// keySet holds the kept keys of one set, for the dedupe's lookups.
type keySet struct {
	m    map[string]struct{}
	step func() // if not nil, called by has (tests count the work)
}

// has reports whether k is kept. It calls step once per lookup, so tests
// count the dedupe's lookups: each is one map lookup, never a scan of the
// kept keys.
func (ks keySet) has(k string) bool {
	if ks.step != nil {
		ks.step()
	}
	_, ok := ks.m[k]
	return ok
}

// dedupeEmojis returns the distinct emoji keys of one set in the order
// given, at most limit of them, with the form of each as given (§4.7:
// duplicates collapse). cut reports that a distinct emoji past the limit was
// dropped (N37). Work is linear in len(emojis): each non-empty key is
// exactly one lookup in a keySet (keySet.has calls step once per lookup).
func dedupeEmojis(emojis []string, limit int, step func()) (keys, forms []string, cut bool) {
	seen := keySet{m: make(map[string]struct{}, min(len(emojis), limit)), step: step}
	for _, em := range emojis {
		k := emojiKey(em)
		if k == "" || seen.has(k) {
			continue
		}
		if len(keys) >= limit {
			return keys, forms, true // N37: first limit kept, rest dropped
		}
		seen.m[k] = struct{}{}
		keys, forms = append(keys, k), append(forms, em)
	}
	return keys, forms, false
}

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
		s.bytes += st.size()
	}
	for _, e := range rec.Reactions {
		uid, ok := userID(e.From)
		if !ok {
			s.drop("reactions", "invalid from")
			continue
		}
		if s.removed[uid] {
			continue // N74: a removed account's set stays forgotten
		}
		old, ok := st.sets[uid]
		if ok && lg <= old.log {
			continue
		}
		if !ok && len(st.sets) >= s.lim.ReactionSets {
			if len(e.Emojis) > 0 { // an empty set adds nothing to count
				changed = s.countOver(st, uid) || changed // N37
			}
			continue
		}
		size := 2 * int64(len(e.From)+len(rec.RoomID)+32)
		keys, forms, cut := dedupeEmojis(e.Emojis, s.lim.ReactionEmojis, nil)
		if cut {
			s.drop("reactions", "emojis past limit") // N37
		}
		for _, f := range forms {
			size += 2 * int64(len(f)+3)
		}
		if !ok && len(st.over) > 0 {
			// A user counted while the message was full is kept now.
			if h := maphash.String(s.seed, uid); st.hasOver(h) {
				delete(st.over, h)
				s.bytes -= overCost
			}
		}
		st.sets[uid] = reacSet{log: lg, room: rec.RoomID, emojis: keys, forms: forms, size: size}
		s.bytes += size - old.size
		changed = true
	}
	return changed
}

func (st *reactionState) hasOver(h uint64) bool { _, ok := st.over[h]; return ok }

// countOver counts a user whose set a full message does not keep. It
// reports whether the count grew.
func (s *Store) countOver(st *reactionState, uid string) bool {
	h := maphash.String(s.seed, uid)
	if _, ok := st.over[h]; ok || len(st.over) >= overCap*s.lim.ReactionSets {
		return false
	}
	if st.over == nil {
		st.over = map[uint64]struct{}{}
	}
	st.over[h] = struct{}{}
	s.bytes += overCost
	return true
}

// ReactionsNotKept returns how many users' sets on a message were counted
// but not kept, past Limits.ReactionSets (N37). The UI shows that the
// totals are incomplete.
func (s *Store) ReactionsNotKept(mid LogID) int {
	if st := s.reax[mid]; st != nil {
		return len(st.over)
	}
	return 0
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
