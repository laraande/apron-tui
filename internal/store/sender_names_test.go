package store

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"encoding/json/jsontext"
)

// namedMsg is message id of room, at log_id log, from uid; name is the raw
// JSON of from.name, "" for none.
func namedMsg(id, log int, room, uid, name, prev string) jsontext.Value {
	n := ""
	if name != "" {
		n = `,"name":` + name
	}
	p := ""
	if prev != "" {
		p = fmt.Sprintf(`,"prev_room_id":%q`, prev)
	}
	return jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"from":{"user_id":%q%s},"body":{"text":"t"}%s}`, id, log, room, uid, n, p))
}

func wantSender(t *testing.T, s *Store, step, room, name string, id LogID) {
	t.Helper()
	if n, i, _ := s.SenderName(room, "u"); n != name || i != id {
		t.Errorf("%s: %s: SenderName = %q, %d, want %q, %d", step, room, n, i, name, id)
	}
}

// N86: one name per sender and room, of the newest message_id, kept while
// the room holds any message of theirs.
func TestN86_StoreSenderName(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 1000)
	s.ApplyMessage(namedMsg(2, 2, "r", "u", `"Two"`, ""))
	s.ApplyMessage(namedMsg(1, 1, "r", "u", `"One"`, ""))
	wantSender(t, s, "an older message after", "r", "Two", 2)
	// An edit of the older one, at a greater log_id, changes nothing.
	s.ApplyMessage(namedMsg(1, 5, "r", "u", `"Edited"`, ""))
	wantSender(t, s, "an edit of an older one", "r", "Two", 2)
	// An edit of the newest, its sender's only one in a room, replaces.
	s.ApplyMessage(namedMsg(9, 9, "q", "u", `"Old"`, ""))
	s.ApplyMessage(namedMsg(9, 10, "q", "u", `"New"`, ""))
	wantSender(t, s, "an edit of the newest", "q", "New", 9)
	s.ApplyMessage(namedMsg(3, 6, "r", "u", "", ""))
	wantSender(t, s, "a newest with no name", "r", "", 3)
	s.ApplyMessage(namedMsg(4, 7, "r", "u", `"Four"`, ""))
	s.ApplyMessage(namedMsg(4, 8, "q", "u", `"Four"`, "r"))
	wantSender(t, s, "moved away", "r", "Four", 4)
	s.Trim("r", 6) // message 1 goes (log 5), 3 stays
	wantSender(t, s, "trimmed", "r", "Four", 4)
	s.Trim("r", 100)
	wantSender(t, s, "the last one gone", "r", "", 0)

	// A trim goes by log_id: the message that gave the name goes, and an
	// older one edited since stays.
	s.Cover("t", 1, 1000)
	s.ApplyMessage(namedMsg(20, 20, "t", "u", `"Older"`, ""))
	s.ApplyMessage(namedMsg(21, 21, "t", "u", `"Giver"`, ""))
	s.ApplyMessage(namedMsg(20, 30, "t", "u", `"Edited"`, ""))
	s.Trim("t", 25)
	if _, ok := s.Message(21); ok {
		t.Fatal("the case is not built: the message that gave the name is held")
	}
	wantSender(t, s, "its message trimmed", "t", "Giver", 21)
	s.Trim("t", 100)
	wantSender(t, s, "the last one trimmed", "t", "", 0)
}

// N86: a snapshot of the message that gave the name replaces it only when it
// is not older: once that message is trimmed, a reply may embed it as first
// posted (N34).
func TestN86_StoreSenderNameOlderSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id, log int
		embed   bool
		from    string
		want    string
		wantID  LogID
	}{
		{"as first posted, embedded", 102, 102, true, `"Eve"`, "Alice", 102},
		{"as first posted, embedded with no name", 102, 102, true, "", "Alice", 102},
		{"the same snapshot, embedded", 102, 103, true, `"Alice"`, "Alice", 102},
		{"a later snapshot, embedded", 102, 111, true, `"Al"`, "Al", 102},
		{"a later snapshot, delivered", 102, 111, false, `"Al"`, "Al", 102},
		{"an older message, embedded", 100, 120, true, `"Eve"`, "Alice", 102},
		{"a newer message", 121, 121, false, `"Al"`, "Al", 121},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(Config{History: true})
			s.Cover("r", 1, 1000)
			s.ApplyMessage(namedMsg(101, 101, "r", "u", `"Eve"`, ""))
			s.ApplyMessage(namedMsg(102, 102, "r", "u", `"Eve"`, ""))
			s.ApplyMessage(namedMsg(102, 103, "r", "u", `"Alice"`, ""))
			s.ApplyMessage(namedMsg(101, 110, "r", "u", `"Eve"`, ""))
			s.Trim("r", 105)
			if _, ok := s.Message(102); ok {
				t.Fatal("the case is not built: message 102 is held")
			}
			wantSender(t, s, "trimmed", "r", "Alice", 102)
			m := string(namedMsg(tc.id, tc.log, "r", "u", tc.from, ""))
			if tc.embed {
				outer := strings.TrimSuffix(string(namedMsg(130, 130, "r", "bo", `"Bo"`, "")), "}")
				m = outer + `,"reply_to":` + m + "}"
			}
			s.ApplyMessage(jsontext.Value(m))
			if _, ok := s.Message(LogID(tc.id)); !ok {
				t.Fatal("the case is not built: the snapshot is not held")
			}
			wantSender(t, s, tc.name, "r", tc.want, tc.wantID)
			if got, want := s.Bytes(), recount(s); got != want {
				t.Errorf("Bytes() = %d, recount = %d", got, want)
			}
		})
	}
}

// N86: a from.name that is no string names no one and drops no message.
func TestN86_StoreSenderNameNotAString(t *testing.T) {
	for i, name := range []string{"5", "null", "true", `{"a":1}`, `["x"]`, `""`} {
		s := New(Config{History: true})
		s.Cover("r", 1, 1000)
		if !s.ApplyMessage(namedMsg(i+1, i+1, "r", "u", name, "")) {
			t.Fatalf("name %s: the message was dropped", name)
		}
		wantSender(t, s, name, "r", "", LogID(i+1))
	}
}

// N86: the names count in the byte budget, over random applies, edits,
// moves, trims and dropped rooms.
func TestN86_SenderNameBytes(t *testing.T) {
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(seed, 11))
		s := New(Config{History: true, Limits: Limits{RoomMessages: 12, RoomMessagesKeep: 6, EvictKeep: 4, Rooms: 2, RecordBytes: 6000}})
		rooms := []string{"r0", "r1", "r2"}
		users := []string{"", "a", "b", "c"}
		for _, r := range rooms {
			s.Cover(r, 1, 100000)
		}
		next, log := 0, 0
		name := func() string {
			if rng.IntN(4) == 0 {
				return ""
			}
			return `"` + strings.Repeat("n", rng.IntN(200)) + `"`
		}
		for i := range 300 {
			room, uid := rooms[rng.IntN(3)], users[rng.IntN(len(users))]
			switch k := rng.IntN(12); {
			case k < 5 || next == 0:
				next, log = next+1, log+1
				s.ApplyMessage(namedMsg(next, log, room, uid, name(), ""))
			case k < 8:
				id := 1 + rng.IntN(next)
				log++
				prev := ""
				if m := s.msgs[LogID(id)]; m != nil && m.RoomID != room {
					prev = m.RoomID
				}
				s.ApplyMessage(namedMsg(id, log, room, uid, name(), prev))
			case k < 9:
				s.Trim(room, LogID(1+rng.IntN(log+1)))
			case k < 10:
				s.SetJoined(room, rng.IntN(2) == 0)
				s.Evict()
			case k < 11:
				s.ForgetUser("a")
				s.Unremove("a")
			default:
				if s.rooms[room] != nil {
					s.dropRoom(room)
				}
			}
			step := fmt.Sprintf("seed %d step %d", seed, i)
			if got, want := s.Bytes(), recount(s); got != want {
				t.Fatalf("%s: Bytes() = %d, recount = %d", step, got, want)
			}
			checkSenders(t, s, step)
		}
	}
}

// N86: long names count against the budget and trim messages as other
// records do.
func TestN86_LongSenderNamesTrim(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RecordBytes: 100_000, EvictKeep: 2}})
	s.Cover("r", 1, 1000)
	long := `"` + strings.Repeat("n", 1000) + `"`
	for i := 1; i <= 30; i++ {
		s.ApplyMessage(namedMsg(i, i, "r", fmt.Sprintf("u%d", i), long, ""))
	}
	// The records alone are within the budget; the names take it over.
	if recs := s.Bytes() - 30*nameSize(strings.Repeat("n", 1000)); recs > 100_000 || s.Bytes() <= 100_000 {
		t.Fatalf("the case is not built: %d bytes, %d without the names", s.Bytes(), recs)
	}
	rep := s.Evict()
	if len(rep.Trimmed) == 0 || s.Bytes() > 100_000 {
		t.Errorf("trimmed %v, %d bytes", rep.Trimmed, s.Bytes())
	}
}
