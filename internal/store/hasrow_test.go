package store

import (
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"testing"
)

// N25, M3.10m B6: HasRow agrees with View for every message, however the room
// got to where it is.
func TestN25_HasRowAgreesWithView(t *testing.T) {
	rooms := []string{"a", "b"}
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 1))
		s := New(Config{History: r.IntN(4) > 0})
		var ids []LogID
		for range 60 {
			room := rooms[r.IntN(2)]
			id := LogID(1 + r.IntN(40))
			switch r.IntN(10) {
			case 0:
				s.SetTracked(room, r.IntN(2) == 0)
			case 1:
				s.Cover(room, id, id+LogID(r.IntN(10)))
			case 2:
				s.SetFailed(room, r.IntN(2) == 0)
			case 3:
				s.ResetRoom(room)
			case 4:
				// Embedded only: no row (N25).
				s.ApplyMessage(jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"%s","reply_to":{"message_id":"%d","log_id":"%d","room_id":"%s"}}`,
					id+40, id+40, room, id, id, room)))
				ids = append(ids, id, id+40)
			default:
				extra := ""
				if r.IntN(8) == 0 {
					extra = `,"deleted":true`
				}
				s.ApplyMessage(jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"%s"%s}`,
					id, id+LogID(r.IntN(20)), room, extra)))
				ids = append(ids, id)
			}
			for _, room := range append(rooms, "none") {
				_, rows := s.View(room)
				in := map[LogID]bool{}
				for _, row := range rows {
					if row.Kind == RowMessage {
						in[row.Msg.ID] = true
					}
				}
				for _, id := range ids {
					if got := s.HasRow(room, id); got != in[id] {
						t.Fatalf("seed %d room %q message %d: HasRow %v, View %v (mode %v)", seed, room, id, got, in[id], s.Mode(room))
					}
				}
			}
		}
	}
}

// N25, M3.10m B6: what counts as held, case by case.
func TestN25_HasRow(t *testing.T) {
	msg := func(id int, room, extra string) jsontext.Value {
		return jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"%s"%s}`, id, id, room, extra))
	}
	for _, tc := range []struct {
		name string
		do   func(s *Store)
		want bool
	}{
		{"held", func(s *Store) { s.ApplyMessage(msg(5, "a", "")) }, true},
		{"not held", func(*Store) {}, false},
		{"only inside a reply", func(s *Store) {
			s.ApplyMessage(msg(9, "a", `,"reply_to":{"message_id":"5","log_id":"5","room_id":"a"}`))
		}, false},
		// A deleted message keeps its row; the session leaves it out of
		// what it tells (TestQuotesTold).
		{"deleted", func(s *Store) { s.ApplyMessage(msg(5, "a", `,"deleted":true`)) }, true},
		{"moved away", func(s *Store) {
			s.ApplyMessage(msg(5, "a", ""))
			s.ApplyMessage(jsontext.Value(`{"message_id":"5","log_id":"6","room_id":"b","prev_room_id":"a"}`))
		}, false},
		{"older than the loaded part", func(s *Store) {
			s.ApplyMessage(msg(5, "a", ""))
			s.SetTracked("a", true)
			s.Cover("a", 7, 9)
		}, false},
		{"in the loaded part", func(s *Store) {
			s.ApplyMessage(msg(8, "a", ""))
			s.SetTracked("a", true)
			s.Cover("a", 7, 9)
		}, false},
	} {
		s := New(Config{History: true})
		tc.do(s)
		got := s.HasRow("a", 5)
		if tc.name == "in the loaded part" {
			got, tc.want = s.HasRow("a", 8), true
		}
		if got != tc.want {
			t.Errorf("%s: %v (mode %v)", tc.name, got, s.Mode("a"))
		}
	}
}
