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
	// kept (docs/DESIGN.md §4.6, N37), with the log_id of the set counted.
	// At most overCap times the limit.
	over map[uint64]LogID
	// lost: some user's set is neither kept nor counted in over, over being
	// at its cap; every user with no kept set is then not known (N37).
	lost bool
}

// countedSince reports a record of uid at log lg older than the set
// counted for uid past the limit (over): it says nothing new, and is
// neither kept nor clears the count (N37; backward paging brings older
// records after newer ones, found by the second code review).
func (s *Store) countedSince(st *reactionState, uid string, lg LogID) bool {
	m, ok := st.over[maphash.String(s.seed, uid)]
	return ok && lg < m
}

type reacSet struct {
	log    LogID
	room   string   // room_id of its record: the room log it lies in (§4.3.1)
	emojis []string // emoji keys, deduplicated, in the order given
	forms  []string // the form of each, as given
	size   int64    // accounted bytes
	cut    bool     // the set held more distinct emojis than Limits.ReactionEmojis: kept cut (N37)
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
	r.reach(lg)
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
		if !ok && s.countedSince(st, uid, lg) {
			continue // N37: older than the set counted
		}
		if !ok && len(st.sets) >= s.lim.ReactionSets {
			if len(e.Emojis) > 0 { // an empty set adds nothing to count
				changed = s.countOver(st, uid, lg) || changed // N37
			} else {
				changed = s.clearOver(st, uid) || changed // known empty now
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
		if !ok {
			// A user counted while the message was full is kept now.
			s.clearOver(st, uid)
		}
		st.sets[uid] = reacSet{log: lg, room: rec.RoomID, emojis: keys, forms: forms, size: size, cut: cut}
		s.bytes += size - old.size
		changed = true
	}
	return changed
}

func (st *reactionState) hasOver(h uint64) bool { _, ok := st.over[h]; return ok }

// clearOver takes uid out of over, its set being known now (N37). It
// reports whether the count of sets not kept changed.
func (s *Store) clearOver(st *reactionState, uid string) bool {
	if len(st.over) == 0 {
		return false
	}
	h := maphash.String(s.seed, uid)
	if !st.hasOver(h) {
		return false
	}
	delete(st.over, h)
	s.bytes -= overCost
	return true
}

// countOver counts a user whose set at log lg a full message does not
// keep. It reports whether the count grew.
func (s *Store) countOver(st *reactionState, uid string, lg LogID) bool {
	h := maphash.String(s.seed, uid)
	if m, ok := st.over[h]; ok {
		st.over[h] = max(m, lg)
		return false
	}
	if len(st.over) >= overCap*s.lim.ReactionSets {
		st.lost = true // neither kept nor counted: not known (N37)
		return false
	}
	if st.over == nil {
		st.over = map[uint64]LogID{}
	}
	st.over[h] = lg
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

// UserSet is one user's reaction set on a message as the store holds it
// (§4.7), for a client that sets its own (docs/DESIGN.md §5.4).
type UserSet struct {
	// Emojis are the set's emojis, each in the form given, in order; a copy.
	Emojis []string
	// Kept: a record of the set is kept.
	Kept bool
	// Complete: Emojis is the user's whole set as the server holds it. A
	// set is not when it was kept cut at Limits.ReactionEmojis, or counted
	// but not kept past Limits.ReactionSets or past that count's cap, as the
	// record was applied (N37). A user with no record held has an empty set,
	// which is complete: a set Trim, Evict or a trim of the middle dropped
	// later reads so too (N37, a known gap).
	Complete bool
	// Log is the log_id of the set's record; 0 when none is kept.
	Log LogID
	// Room is the room_id of that record.
	Room string
}

// UserSet returns user's set on message mid, as held.
func (s *Store) UserSet(mid LogID, user string) UserSet {
	st := s.reax[mid]
	if st == nil {
		return UserSet{Complete: true}
	}
	if set, ok := st.sets[user]; ok {
		return UserSet{Emojis: slices.Clone(set.forms), Kept: true, Complete: !set.cut, Log: set.log, Room: set.room}
	}
	if st.lost || st.hasOver(maphash.String(s.seed, user)) {
		return UserSet{} // counted, not kept (N37)
	}
	return UserSet{Complete: true}
}

// SetBehind reports that user's set on message mid may be behind: a newer
// record of it may lie in history that is not loaded, so a set built from
// the one held could undo it (§4.7; N179). named is the room the caller
// takes a message the store does not hold to be in, "" for none, which is
// then the room of the set's record. It judges only where history can be
// loaded: the server has history, and the room is tracked and has a
// segment. Lookups only, as every row of a view asks.
func (s *Store) SetBehind(mid LogID, user, named string) bool {
	if !s.cfg.History {
		return false // N179: nothing can be loaded, so the set as held
	}
	var set reacSet
	var kept bool
	if st := s.reax[mid]; st != nil {
		set, kept = st.sets[user]
	}
	room := named
	if m := s.msgs[mid]; m != nil {
		room = m.RoomID
	} else if named == "" && kept {
		room = set.room
	}
	r := s.rooms[room]
	if r == nil || !r.mode.tracked || len(r.cov) == 0 {
		return false // N179, as above
	}
	// Every change of my set since p would be in [p, tip], which the tip
	// segment holds whole when it starts at or below p.
	p := max(mid, r.floor)
	if kept && set.room == room {
		p = max(p, set.log)
	} else if kept && len(set.emojis) > 0 {
		// The message moved: the server logs a set that is not empty again
		// in the new room (§4.4), so with no record there it may have been
		// emptied before the move.
		return true
	}
	return p < r.cov[len(r.cov)-1].Lo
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

// EmojiKey is the key two emojis are compared by: the emoji without U+FE0F,
// entries that differ only in it being one entry (§4.7).
func EmojiKey(e string) string { return emojiKey(e) }
