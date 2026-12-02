package store

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// FuzzApplyHistory feeds server bytes as a history result for a request in
// either direction. It must not panic; a valid page obeys the bounds rules
// of docs/DESIGN.md §6.5; an invalid one applies nothing.
func FuzzApplyHistory(f *testing.F) {
	f.Add([]byte(`{"messages":[{"message_id":"5","log_id":"6","room_id":"r","reply_to":{"message_id":"4","log_id":"4","room_id":"q"}}],"reactions":[{"log_id":"7","message_id":"5","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["👍\ufe0f"]}]}],"memberships":[{"log_id":"8","room_id":"r","members":[{"user":{"user_id":"u"},"joined":true}]}],"rooms":[{"room_id":"r","log_id":"3","latest_log_id":"9"}],"first_log_id":"3","last_log_id":"8","more":true,"latest_log_id":"9","history_log_id":"2"}`), "3", "9")
	f.Add([]byte(`{"more":false,"latest_log_id":"9","history_log_id":null}`), "", "9")
	f.Add([]byte(`{"first_log_id":"5","last_log_id":"9","more":true,"latest_log_id":"9","history_log_id":"1"}`), "", "9")
	f.Add([]byte(`{"messages":null,"more":false,"latest_log_id":"9","history_log_id":"1"}`), "1", "")
	f.Fuzz(func(t *testing.T, raw []byte, after, before string) {
		res, err := proto.DecodeResult[proto.HistoryResult](jsontext.Value(raw))
		if err != nil {
			return
		}
		req := proto.History{RoomID: "r", After: after, Before: before}
		s := New(Config{History: true})
		p, _, err := s.ApplyHistory(&res, req)
		if err != nil {
			if len(s.msgs) != 0 || len(s.rooms) != 0 || len(s.reax) != 0 {
				t.Fatal("invalid page applied records")
			}
			return
		}
		if p.First > p.Last || p.More && p.First == 0 || p.Bound == 0 {
			t.Fatalf("valid page with bounds %+v", p)
		}
		a, b, _ := reqBounds(req)
		if after != "" && p.More && (p.Last < a || b != 0 && p.Last >= b) {
			t.Fatalf("forward page %+v accepted for [%d, %d]", p, a, b)
		}
		if after == "" && p.First != 0 && b != 0 && p.Last > b {
			t.Fatalf("backward page %+v accepted for before %d", p, b)
		}
		if f := s.rooms["r"].floor; f < p.Bound {
			t.Fatalf("floor %d below bound %d", f, p.Bound)
		}
	})
}

// FuzzApplyRecord feeds server bytes as each kind of record. It must not
// panic, and applying the same bytes again is never a change (the replay
// rule makes duplicates harmless, docs/DESIGN.md §4.2).
func FuzzApplyRecord(f *testing.F) {
	f.Add([]byte(`{"message_id":"5","log_id":"6","room_id":"r","body":{"text":"x"},"reply_to":{"message_id":"4","log_id":"4","room_id":"q","reply_to":{"message_id":"3","log_id":"3"}}}`))
	f.Add([]byte(`{"message_id":"5","log_id":"5","deleted":true}`))
	f.Add([]byte(`{"room_id":"r","log_id":"3","title":"t","latest_log_id":"9","history_log_id":null,"members":[{"user_id":"u"}],"member_count":3}`))
	f.Add([]byte(`{"log_id":"7","message_id":"5","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["👍\ufe0f","👍"]},{"from":{"user_id":"v"},"emojis":[]}]}`))
	f.Add([]byte(`{"log_id":"8","room_id":"r","members":[{"user":{"user_id":"u"},"joined":false}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		v := jsontext.Value(raw)
		apply := []func(*Store) bool{
			func(s *Store) bool { return s.ApplyMessage(v) },
			func(s *Store) bool { return s.ApplyRoom(v, FromHistory) },
			func(s *Store) bool { return s.ApplyReactions(v) },
			func(s *Store) bool { return s.ApplyMembership(v) },
		}
		for i, ap := range apply {
			s := New(Config{History: true})
			ap(s)
			if ap(s) {
				t.Fatalf("kind %d: duplicate reported a change", i)
			}
			for room := range s.rooms {
				s.Members(room)
				s.View(room)
				s.Trim(room, 5)
				s.View(room)
			}
		}
	})
}
