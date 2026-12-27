package store

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

// Slice M3.3a1, B2, B8: Senders reads at most maxVisits users of the room's
// sender set, by user_id, whatever the messages held, so two builds give
// the same set and the work is bounded in counts.
func TestSendersBoundedAndDeterministic(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 1000)
	// 40 messages from 8 senders.
	for i := 1; i <= 40; i++ {
		s.ApplyMessage(msgFrom(i, "r", fmt.Sprintf("u%d", (i-1)/5)))
	}
	all, n := s.Senders("r", 100)
	if len(all) != 8 || n != 8 {
		t.Fatalf("distinct senders: %v visited %d, want 8 and 8", all, n)
	}
	var first []string
	for range 20 {
		got, n := s.Senders("r", 3)
		if n != 3 || len(got) != 3 {
			t.Fatalf("at the bound: %v visited %d, want 3", got, n)
		}
		if first == nil {
			first = got
		}
		if !slices.Equal(got, first) {
			t.Fatalf("two builds differ at the bound: %v and %v", first, got)
		}
	}
	if !slices.Equal(first, []string{"u0", "u1", "u2"}) {
		t.Errorf("kept %v, want the first by user_id u0 u1 u2", first)
	}
}

// Slice M3.3a1, B8: the reads of Senders are the users read, never the
// messages held: 5000 messages of 4 senders cost at most 4 visits.
func TestSendersReadsAreNotTheMessages(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 10000)
	for i := 1; i <= 5000; i++ {
		s.ApplyMessage(msgFrom(i, "r", fmt.Sprintf("u%d", i%4)))
	}
	if got, n := s.Senders("r", 1_000_000); len(got) != 4 || n != 4 {
		t.Errorf("5000 messages of 4 senders: kept %v, visited %d, want 4 and 4", got, n)
	}
}

// The sender set follows the messages: a sender whose last message is
// trimmed or moved away leaves it, and one whose newest membership seen is
// a leave does not count, but takes a visit.
func TestSendersFollowMessagesAndLeavers(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 1000)
	s.ApplyMessage(msgFrom(1, "r", "a"))
	s.ApplyMessage(msgFrom(2, "r", "b"))
	s.ApplyMessage(msgFrom(3, "r", "b"))
	// message 1 moves to room q: a no longer writes in r.
	s.ApplyMessage(jsontext.Value(`{"message_id":"1","log_id":"4","room_id":"q","from":{"user_id":"a"},"body":{"text":"t"}}`))
	if got, _ := s.Senders("r", 10); !slices.Equal(got, []string{"b"}) {
		t.Errorf("after a move: %v, want [b]", got)
	}
	if got, _ := s.Senders("q", 10); !slices.Equal(got, []string{"a"}) {
		t.Errorf("the room moved into: %v, want [a]", got)
	}
	s.Trim("r", 3) // drops message 2, keeps 3
	if got, _ := s.Senders("r", 10); !slices.Equal(got, []string{"b"}) {
		t.Errorf("after a trim keeping a message of b: %v, want [b]", got)
	}
	s.Trim("r", 10)
	if got, n := s.Senders("r", 10); len(got) != 0 || n != 0 {
		t.Errorf("after the last message went: %v visited %d", got, n)
	}
	// A leaver: skipped, and read.
	s.ApplyMessage(msgFrom(20, "r", "c"))
	s.ApplyMessage(msgFrom(21, "r", "d"))
	s.ApplyMembership(jsontext.Value(`{"log_id":"22","room_id":"r","members":[{"user":{"user_id":"c"},"joined":false}]}`))
	got, n := s.Senders("r", 10)
	if !slices.Equal(got, []string{"d"}) || n != 2 {
		t.Errorf("a leaver: kept %v visited %d, want [d] and 2", got, n)
	}
}

// checkSenders compares each room's sender set with the distinct non-empty
// from of the messages homed there, with counts, and Senders with the sorted
// set (slice M3.3a1, B2). Each sender has one name entry, no older than
// their homed messages, and with the name of the message it came from while
// that one is homed there (N86).
func checkSenders(t *testing.T, s *Store, step string) {
	t.Helper()
	rooms := map[string]bool{}
	for room := range s.homed {
		rooms[room] = true
	}
	for room := range s.senders {
		rooms[room] = true
	}
	for room := range rooms {
		want := map[string]int{}
		for _, m := range s.homed[room] {
			if m.From != "" {
				want[m.From]++
			}
		}
		ss := s.senders[room]
		got := map[string]int{}
		if ss != nil {
			got = ss.n
			if len(ss.sorted) != len(ss.n) || !slices.IsSorted(ss.sorted) {
				t.Fatalf("%s: room %s: sorted %v does not match counts %v", step, room, ss.sorted, ss.n)
			}
			if len(ss.n) == 0 && len(s.homed[room]) == 0 {
				t.Fatalf("%s: room %s: an empty set outlives its messages", step, room)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("%s: room %s: counts %v, want %v", step, room, got, want)
		}
		for u, n := range want {
			if got[u] != n {
				t.Fatalf("%s: room %s: counts %v, want %v", step, room, got, want)
			}
		}
		if ss != nil {
			if len(ss.names) != len(ss.n) {
				t.Fatalf("%s: room %s: names %v, counts %v", step, room, ss.names, ss.n)
			}
			for id, m := range s.homed[room] {
				if m.From == "" {
					continue
				}
				x := ss.names[m.From]
				var h msgHead
				if err := proto.Unmarshal(m.Raw, &h); err != nil {
					t.Fatalf("%s: room %s: message %d: %v", step, room, id, err)
				}
				if x.id < id || x.id == id && x.name != nameString(h.From.Name) {
					t.Fatalf("%s: room %s: %s named %v, but message %d names them %q", step, room, m.From, x, id, nameString(h.From.Name))
				}
			}
		}
		var users []string
		for u := range want {
			users = append(users, u)
		}
		slices.Sort(users)
		if all, _ := s.Senders(room, 1<<30); len(all) != len(users) || (len(users) > 0 && !slices.Equal(all, users)) {
			t.Fatalf("%s: room %s: Senders %v, want %v", step, room, all, users)
		}
	}
}

// Slice M3.3a1, B2: after every operation the store's sender sets are the
// distinct non-empty from of each room's homed messages, with counts:
// messages, edits and replays, moves, tombstones, Trim, eviction, a
// removed user, a snapshot superseded below a floor, and a dropped room.
func TestSendersIndexInvariant(t *testing.T) {
	for seed := range 60 {
		rng := rand.New(rand.NewPCG(uint64(seed), 7))
		s := New(Config{History: true, Limits: Limits{
			RoomMessages: 12, RoomMessagesKeep: 6, EvictKeep: 4, Rooms: 3,
			RecordBytes: 6000,
		}})
		rooms := []string{"r0", "r1", "r2", "r3", "r4"}
		users := []string{"", "a", "b", "c", "d", "e"}
		for _, r := range rooms {
			s.Cover(r, 1, 100000)
		}
		next := 0
		log := 0
		for i := range 400 {
			var op string
			switch k := rng.IntN(20); {
			case k < 9: // a new message
				next++
				log++
				op = fmt.Sprintf("new %d", next)
				s.ApplyMessage(senderMsg(next, log, rooms[rng.IntN(len(rooms))], users[rng.IntN(len(users))], "", false))
			case k < 12: // an edit or replay of an old message_id, maybe another sender or a tombstone
				if next == 0 {
					continue
				}
				id := 1 + rng.IntN(next)
				log++
				room := rooms[rng.IntN(len(rooms))]
				prev := ""
				if m := s.msgs[LogID(id)]; m != nil && m.RoomID != room {
					prev = m.RoomID
				}
				op = fmt.Sprintf("edit %d in %s from %s", id, room, prev)
				s.ApplyMessage(senderMsg(id, log, room, users[rng.IntN(len(users))], prev, rng.IntN(4) == 0))
			case k < 13: // a stale replay: an older log_id of an existing message
				if next == 0 {
					continue
				}
				id := 1 + rng.IntN(next)
				op = fmt.Sprintf("stale %d", id)
				s.ApplyMessage(senderMsg(id, id, rooms[rng.IntN(len(rooms))], users[rng.IntN(len(users))], "", false))
			case k < 14:
				room := rooms[rng.IntN(len(rooms))]
				x := LogID(1 + rng.IntN(log+1))
				op = fmt.Sprintf("trim %s %d", room, x)
				s.Trim(room, x)
			case k < 15: // a floor raised, then a snapshot below it supersedes an older one
				room := rooms[rng.IntN(len(rooms))]
				op = "floor " + room
				s.RaiseFloor(room, LogID(1+rng.IntN(log+1)))
				if next > 0 {
					id := 1 + rng.IntN(next)
					log++
					s.ApplyMessage(senderMsg(id, log, room, users[rng.IntN(len(users))], "", false))
				}
			case k < 17:
				op = "evict"
				s.SetJoined(rooms[rng.IntN(len(rooms))], rng.IntN(2) == 0)
				s.Evict()
			case k < 18:
				u := users[1+rng.IntN(len(users)-1)]
				op = "forget " + u
				s.ForgetUser(u)
				if rng.IntN(2) == 0 {
					s.Unremove(u)
				}
			case k < 19:
				room := rooms[rng.IntN(len(rooms))]
				op = "reset " + room
				s.ResetRoom(room)
			default:
				room := rooms[rng.IntN(len(rooms))]
				op = "drop " + room
				if s.rooms[room] != nil {
					s.dropRoom(room)
				}
			}
			checkSenders(t, s, fmt.Sprintf("seed %d step %d (%s)", seed, i, op))
		}
	}
}

func senderMsg(id, log int, room, from, prev string, deleted bool) jsontext.Value {
	p := ""
	if prev != "" {
		p = fmt.Sprintf(`,"prev_room_id":%q`, prev)
	}
	d := ""
	if deleted {
		d = `,"deleted":true`
	}
	return jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"from":{"user_id":%q},"body":{"text":"t"}%s%s}`, id, log, room, from, p, d))
}
