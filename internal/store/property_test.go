package store

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"testing"
)

// record is one logged record of a generated log, with how to apply it.
type record struct {
	log   LogID
	rooms []string // the room logs it is in (§4.3.1)
	msgID LogID    // message and reaction records: the message it is about
	user  string   // reaction records: the user whose set it is
	raw   jsontext.Value
	apply func(*Store, jsontext.Value) bool
}

// genLog makes a log over rooms "a" and "b": room records, creations,
// edits, deletes, redactions at the same log_id, moves, reaction sets, and
// memberships.
func genLog(rng *rand.Rand, n int) []record {
	var out []record
	var ids []LogID
	home := map[LogID]string{}
	rooms := []string{"a", "b"}
	users := []string{"u1", "u2", "u3"}
	emojis := []string{"x", "y", "z\ufe0f", "z"}
	for l := LogID(100); len(out) < n; l++ {
		room := rooms[rng.IntN(2)]
		switch k := rng.IntN(10); {
		case k < 3 || len(ids) == 0:
			ids = append(ids, l)
			home[l] = room
			out = append(out, record{log: l, rooms: []string{room}, msgID: l, raw: msg(int(l), int(l), room), apply: (*Store).ApplyMessage})
		case k < 5:
			id := ids[rng.IntN(len(ids))]
			out = append(out, record{log: l, rooms: []string{home[id]}, msgID: id, raw: msg(int(id), int(l), home[id]), apply: (*Store).ApplyMessage})
		case k == 5:
			id := ids[rng.IntN(len(ids))]
			raw := jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"deleted":true}`, id, l, home[id]))
			out = append(out, record{log: l, rooms: []string{home[id]}, msgID: id, raw: raw, apply: (*Store).ApplyMessage})
		case k == 6:
			id := ids[rng.IntN(len(ids))]
			from := home[id]
			home[id] = room
			raw := msg(int(id), int(l), room)
			if from != room { // a move snapshot names the room it left (§4.3.1)
				raw = jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"prev_room_id":%q,"body":{}}`, id, l, room, from))
			}
			out = append(out, record{log: l, rooms: []string{from, room}, msgID: id, raw: raw, apply: (*Store).ApplyMessage})
		case k == 7:
			id := ids[rng.IntN(len(ids))]
			u := users[rng.IntN(3)]
			raw := fmt.Sprintf(`{"log_id":"%d","message_id":"%d","room_id":%q,"reactions":[{"from":{"user_id":%q},"emojis":[%q,%q]}]}`,
				l, id, home[id], u, emojis[rng.IntN(4)], emojis[rng.IntN(4)])
			out = append(out, record{log: l, rooms: []string{home[id]}, msgID: id, user: u, raw: jsontext.Value(raw), apply: (*Store).ApplyReactions})
		case k == 8:
			raw := fmt.Sprintf(`{"log_id":"%d","room_id":%q,"members":[{"user":{"user_id":%q},"joined":%v}]}`, l, room, users[rng.IntN(3)], rng.IntN(2) == 0)
			out = append(out, record{log: l, rooms: []string{room}, raw: jsontext.Value(raw), apply: (*Store).ApplyMembership})
		default:
			raw := fmt.Sprintf(`{"room_id":%q,"log_id":"%d","title":"t%d"}`, room, l, l)
			out = append(out, record{log: l, rooms: []string{room}, raw: jsontext.Value(raw), apply: func(s *Store, v jsontext.Value) bool { return s.ApplyRoom(v, FromHistory) }})
		}
		// A redaction rewrites a snapshot at its own log_id (§4.4).
		if last := out[len(out)-1]; last.msgID != 0 && last.user == "" && rng.IntN(8) == 0 {
			raw := jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"deleted":true}`, last.msgID, last.log, last.rooms[len(last.rooms)-1]))
			out = append(out, record{log: last.log, rooms: last.rooms, msgID: last.msgID, raw: raw, apply: (*Store).ApplyMessage})
		}
	}
	return out
}

// state is everything the replay rule decides, as one comparable string.
func state(t *testing.T, s *Store) string {
	var b bytes.Buffer
	b.Write(project(t, s))
	for _, room := range []string{"a", "b"} {
		for _, m := range sortedMsgs(s, room) {
			fmt.Fprintf(&b, "|%d:%v", m.ID, s.Reactions(m.ID))
		}
	}
	return b.String()
}

// The replay property (§2.3, docs/DESIGN.md §12 M0): any order and any
// duplication of a set of records gives the same state.
func TestReplayOrderIndependence(t *testing.T) {
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 1))
		recs := genLog(rng, 5+rng.IntN(40))
		ref := New(Config{})
		for _, r := range recs {
			r.apply(ref, r.raw)
		}
		want := state(t, ref)
		for range 5 {
			s := New(Config{})
			perm := rng.Perm(len(recs))
			for _, i := range perm {
				recs[i].apply(s, recs[i].raw)
				if rng.IntN(4) == 0 { // a duplicate, now or later
					j := perm[rng.IntN(len(perm))]
					recs[j].apply(s, recs[j].raw)
				}
			}
			if got := state(t, s); got != want {
				t.Fatalf("seed %d: order %v gives\n%s\nwant\n%s", seed, perm, got, want)
			}
		}
	}
}

// A duplicate never reports a change, so side effects fire once.
func TestDuplicateIsNotAChange(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	recs := genLog(rng, 200)
	s := New(Config{})
	for _, r := range recs {
		r.apply(s, r.raw)
	}
	for _, r := range recs {
		if r.apply(s, r.raw) {
			t.Fatalf("duplicate of %s reported a change", r.raw)
		}
	}
}

// checkI1 checks invariant I1 (docs/DESIGN.md §6.1) for room: every record
// of the room's log inside a segment has been applied and not trimmed. For a
// message record, its message's winning snapshot is at least as new.
// Segments are also sorted, disjoint, not touching, and at most four.
func checkI1(t *testing.T, s *Store, recs []record, room string) {
	t.Helper()
	segs := s.Segments(room)
	if len(segs) > MaxSegments {
		t.Fatalf("%d segments", len(segs))
	}
	for i, g := range segs {
		if g.Hi+1 < g.Lo || i > 0 && g.Lo <= segs[i-1].Hi+1 {
			t.Fatalf("bad segments %v", segs)
		}
	}
	floor := s.rooms[room].floorOrZero()
	for _, r := range recs {
		if r.msgID == 0 || !inRoom(r, room) || r.log < floor {
			continue
		}
		for _, g := range segs {
			if r.log < g.Lo || r.log > g.Hi {
				continue
			}
			if r.user != "" {
				st := s.reax[r.msgID]
				if (st == nil || st.sets[r.user].log < r.log) && !movedAway(recs, r, room) {
					t.Fatalf("I1: reaction record %s in segment %v of %s was lost", r.raw, g, room)
				}
				continue
			}
			m, ok := s.Message(r.msgID)
			if g, trimmed := s.gone[r.msgID]; trimmed && g.log >= r.log {
				// Trim dropped r or a newer state; r's segment cannot
				// rebuild it, and must not bring a ghost back (see Trim).
				continue
			}
			if !ok || m.Log < r.log {
				t.Fatalf("I1: record %s in segment %v of %s, store has %+v (%v)", r.raw, g, room, m, ok)
			}
		}
	}
}

// movedAway reports whether r, or a later record of its message, homes it outside room.
func movedAway(recs []record, r record, room string) bool {
	for _, x := range recs {
		if x.msgID == r.msgID && x.user == "" && x.log >= r.log && x.rooms[len(x.rooms)-1] != room {
			return true
		}
	}
	return false
}

func inRoom(r record, room string) bool {
	for _, x := range r.rooms {
		if x == room {
			return true
		}
	}
	return false
}

// The segment property (docs/DESIGN.md §12 M0 [P-M1, S-M9]): I1 holds
// through live applies, page loads, merges, trims, and floors that rise per
// room.
func TestSegmentInvariantI1(t *testing.T) {
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 2))
		recs := genLog(rng, 60)
		top := recs[len(recs)-1].log
		s := New(Config{History: true})
		for range 40 {
			room := []string{"a", "b"}[rng.IntN(2)]
			switch rng.IntN(5) {
			case 4: // the floor rises (retention); the session trims (N5)
				f := 100 + LogID(rng.IntN(int(top-99)))
				if s.RaiseFloor(room, f) {
					s.Trim(room, f)
				}
			case 0: // live record
				r := recs[rng.IntN(len(recs))]
				r.apply(s, r.raw)
			case 1, 2: // a page of room's log [lo, hi], applied in any order
				lo := 100 + LogID(rng.IntN(int(top-99)))
				hi := lo + LogID(rng.IntN(15))
				var page []record
				for _, r := range recs {
					if r.log >= lo && r.log <= hi && inRoom(r, room) {
						page = append(page, r)
					}
				}
				rng.Shuffle(len(page), func(i, j int) { page[i], page[j] = page[j], page[i] })
				for _, r := range page {
					r.apply(s, r.raw)
				}
				s.Cover(room, lo, hi)
			case 3:
				s.Trim(room, 100+LogID(rng.IntN(int(top-99))))
			}
			checkI1(t, s, recs, "a")
			checkI1(t, s, recs, "b")
		}
	}
}

// §12 M0 [P-n3]: reaction totals are ordered by the least log_id seen,
// whatever the arrival order.
func TestReactionOrderByLeastLogID(t *testing.T) {
	sets := []string{
		`{"log_id":"30","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"b"},"emojis":["🎉","👍"]}]}`,
		`{"log_id":"10","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["👀"]}]}`,
		`{"log_id":"20","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["👍"]}]}`,
		`{"log_id":"40","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"c"},"emojis":["❤\ufe0f","❤"]}]}`,
	}
	// 👀 was seen first, at 10, but a's set at 20 replaced it: no total.
	// The two hearts differ only in U+FE0F: one entry (§4.7).
	want := "👍:[a b] 🎉:[b] ❤\ufe0f:[c] "
	for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {2, 0, 3, 1}, {1, 3, 0, 2}} {
		s := New(Config{})
		s.ApplyMessage(msg(1, 1, "r"))
		for _, i := range order {
			s.ApplyReactions(jsontext.Value(sets[i]))
		}
		got := ""
		for _, r := range s.Reactions(1) {
			got += fmt.Sprintf("%s:%v ", r.Emoji, r.UserIDs)
		}
		if got != want {
			t.Errorf("order %v: %q", order, got)
		}
	}
}

// A tombstone hides reactions and keeps the sets (§4.4).
func TestTombstoneHidesReactions(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(1, 1, "r"))
	s.ApplyReactions(jsontext.Value(`{"log_id":"2","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["x"]}]}`))
	s.ApplyMessage(jsontext.Value(`{"message_id":"1","log_id":"1","room_id":"r","deleted":true}`))
	if rs := s.Reactions(1); rs != nil {
		t.Errorf("tombstone shows %v", rs)
	}
	if s.reax[1] == nil {
		t.Error("sets dropped")
	}
}

// N31: entries that differ only in U+FE0F are one entry (§4.7), shown in the
// form of the earliest set that held it, whatever the arrival order.
func TestN31_EmojiFormFromEarliestSet(t *testing.T) {
	sets := []string{
		`{"log_id":"20","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["❤"]}]}`,
		`{"log_id":"10","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"b"},"emojis":["❤\ufe0f"]}]}`,
		`{"log_id":"30","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"c"},"emojis":["❤","❤\ufe0f"]}]}`,
	}
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
		s := New(Config{})
		for _, i := range order {
			s.ApplyReactions(jsontext.Value(sets[i]))
		}
		rs := s.Reactions(1)
		if len(rs) != 1 || rs[0].Emoji != "❤\ufe0f" || fmt.Sprint(rs[0].UserIDs) != "[a b c]" {
			t.Errorf("order %v: %+v", order, rs)
		}
	}
}

func (r *room) floorOrZero() LogID {
	if r == nil {
		return 0
	}
	return r.floor
}
