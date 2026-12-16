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
	f.Add([]byte(`{"message_id":"5","log_id":"5","room_id":"r","from":{"user_id":"v"},"body":{"mentions":["u",1]}}`))
	f.Add([]byte(`{"room_id":"r","log_id":"3","title":"t","latest_log_id":"9","history_log_id":null,"members":[{"user_id":"u"}],"member_count":3}`))
	f.Add([]byte(`{"log_id":"7","message_id":"5","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["👍\ufe0f","👍"]},{"from":{"user_id":"v"},"emojis":[]}]}`))
	f.Add([]byte(`{"log_id":"8","room_id":"r","members":[{"user":{"user_id":"u"},"joined":false}]}`))
	// N29: room records with a lone surrogate, a repeated name below the
	// top level, and an invalid UTF-8 byte reach the lenient re-marshal.
	f.Add([]byte(`{"room_id":"r","title":"a\ud800b","ext":{"k":1,"k":2}}`))
	f.Add([]byte("{\"room_id\":\"r\",\"log_id\":\"3\",\"title\":\"a\xffb\"}"))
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
				// The unread count reads each snapshot's mentions (M2.2f1).
				if n, men := unreadCount(t, s, room, 0, "u"); men > n || n > len(s.homed[room]) {
					t.Fatalf("unread %d, mentions %d", n, men)
				}
				s.Trim(room, 5)
				s.View(room)
			}
		}
	})
}

// FuzzForgetUser: a removal names a user_id from the server's bytes
// (spec 3.3.3, N74). Whatever the records and the name, the byte total
// stays equal to a recount, the views hold, and nothing of that user's
// comes back.
func FuzzForgetUser(f *testing.F) {
	f.Add([]byte(`{"message_id":"5","log_id":"6","room_id":"r","from":{"user_id":"u"},"body":{"text":"x"}}`), "u")
	f.Add([]byte(`{"log_id":"7","message_id":"5","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["x"]}]}`), "u")
	f.Add([]byte(`{"room_id":"r","log_id":"3","members":[{"user_id":"u"}]}`), "")
	f.Fuzz(func(t *testing.T, raw []byte, uid string) {
		v := jsontext.Value(raw)
		s := New(Config{History: true})
		s.ApplyMessage(msgFrom(4, "r", uid))
		s.ApplyMessage(v)
		s.ApplyRoom(v, FromFrame)
		s.ApplyReactions(v)
		s.ApplyMembership(v)
		s.ForgetUser(uid)
		if got, want := s.Bytes(), recount(s); got != want {
			t.Fatalf("Bytes() = %d, recount = %d", got, want)
		}
		for room := range s.rooms {
			s.View(room)
		}
		for _, m := range s.msgs {
			if uid != "" && m.From == uid {
				t.Fatalf("message %d of %q kept", m.ID, uid)
			}
		}
		if uid != "" && s.ApplyMessage(msgFrom(9, "r", uid)) {
			t.Fatal("a record of the removed user applied")
		}
	})
}
