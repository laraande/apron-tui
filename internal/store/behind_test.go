package store

import (
	"testing"
)

// behindStore is a store with history where room r is tracked, with no
// segment yet.
func behindStore() *Store {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	return s
}

// F1: my set is behind when the newest position it is known to be current
// at (the message_id, its record in the room, the floor) lies below the
// tip segment, or its record is not empty and lies in another room; judged
// only where history can be loaded.
func TestN179_SetBehind(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prep  func(s *Store)
		named string // the room the reaction names
		want  bool
	}{
		{"message below the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.Cover("r", 90, 100)
		}, "", true},
		{"message at the tip's start", func(s *Store) {
			s.ApplyMessage(msg(90, 90, "r"))
			s.Cover("r", 90, 100)
		}, "", false},
		{"an older segment does not count", func(s *Store) {
			s.ApplyMessage(msg(50, 50, "r"))
			s.Cover("r", 1, 60)
			s.Cover("r", 90, 100)
		}, "", true},
		{"tip from 1", func(s *Store) {
			s.ApplyMessage(msg(1, 1, "r"))
			s.Cover("r", 1, 100)
		}, "", false},
		{"my record in the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 50, "r"))
			s.ApplyReactions(userRec(92, 50, "r", "me", "x"))
			s.Cover("r", 90, 100)
		}, "", false},
		{"my record below the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 50, "r"))
			s.ApplyReactions(userRec(60, 50, "r", "me", "x"))
			s.Cover("r", 90, 100)
		}, "", true},
		{"another's record in the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 50, "r"))
			s.ApplyReactions(userRec(92, 50, "r", "you", "x"))
			s.Cover("r", 90, 100)
		}, "", true},
		{"the floor reaches the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.RaiseFloor("r", 90)
			s.Cover("r", 90, 100)
		}, "", false},
		{"the floor below the tip", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.RaiseFloor("r", 70)
			s.Cover("r", 90, 100)
		}, "", true},
		{"empty tip above the message", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.Cover("r", 101, 100)
		}, "", true},
		{"unheld, named room, below the tip", func(s *Store) {
			s.Cover("r", 90, 100)
		}, "r", true},
		{"unheld, named room, above", func(s *Store) {
			s.Cover("r", 40, 100)
		}, "r", false},
		{"unheld, the room of my record", func(s *Store) {
			s.ApplyReactions(userRec(60, 50, "r", "me", "x"))
			s.Cover("r", 90, 100)
		}, "", true},
		{"unheld, no room", func(s *Store) {
			s.Cover("r", 90, 100)
		}, "", false},
		{"held: its room, not the one named", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.Cover("r", 90, 100)
		}, "other", true},
		{"moved, my set not empty", func(s *Store) {
			s.ApplyReactions(userRec(95, 50, "old", "me", "x"))
			s.ApplyMessage(msg(50, 96, "r"))
			s.Cover("r", 1, 100)
		}, "", true},
		{"moved, my set empty, all loaded", func(s *Store) {
			s.ApplyReactions(userRec(95, 50, "old", "me"))
			s.ApplyMessage(msg(50, 96, "r"))
			s.Cover("r", 1, 100)
		}, "", false},
		{"moved, my set empty, below the tip", func(s *Store) {
			s.ApplyReactions(userRec(95, 50, "old", "me"))
			s.ApplyMessage(msg(50, 96, "r"))
			s.Cover("r", 90, 100)
		}, "", true},
		{"moved, then the move's own record", func(s *Store) {
			s.ApplyReactions(userRec(95, 50, "old", "me", "x"))
			s.ApplyMessage(msg(50, 96, "r"))
			s.ApplyReactions(userRec(97, 50, "r", "me", "x"))
			s.Cover("r", 90, 100)
		}, "", false},
		// F6.
		{"no history", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.Cover("r", 90, 100)
			s.SetHistory(false)
		}, "", false},
		{"not tracked", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
			s.Cover("r", 90, 100)
			s.SetTracked("r", false)
		}, "", false},
		{"no segment", func(s *Store) {
			s.ApplyMessage(msg(50, 95, "r"))
		}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := behindStore()
			tc.prep(s)
			mid := LogID(50)
			switch tc.name {
			case "message at the tip's start":
				mid = 90
			case "tip from 1":
				mid = 1
			}
			if got := s.SetBehind(mid, "me", tc.named); got != tc.want {
				t.Errorf("behind %v, want %v", got, tc.want)
			}
		})
	}
}

// F1 (N179): a set a trim or a middle trim dropped is behind, still so
// with its page back and a gap after it, and held once loaded up to the
// tip.
func TestN179_SetBehindAfterTrim(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(s *Store)
	}{
		{"trim", func(s *Store) { s.Trim("r", 80) }},
		{"middle trim", func(s *Store) {
			s.SetView("r", 0, 4, false)
			fill(s, "r", 1, 100)
			s.lim.RoomMessagesMax, s.lim.RoomMessages, s.lim.RoomMessagesKeep = 20, 10, 8
			s.Evict()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := behindStore()
			// Message 2 is kept by the view in the middle trim; 50 is not.
			const mid = 50
			s.ApplyReactions(userRec(60, mid, "r", "me", "x"))
			s.Cover("r", 1, 100)
			if s.SetBehind(mid, "me", "r") {
				t.Fatal("behind before")
			}
			tc.drop(s)
			if got := s.UserSet(mid, "me"); got.Kept {
				t.Fatalf("set kept: %+v", got)
			}
			if !s.SetBehind(mid, "me", "r") {
				t.Fatalf("not behind: %v", s.Segments("r"))
			}
			// The page with the set, a gap still after it.
			s.ApplyReactions(userRec(60, mid, "r", "me", "x"))
			s.Cover("r", 45, 62)
			if !s.SetBehind(mid, "me", "r") {
				t.Fatalf("not behind with a gap after: %v", s.Segments("r"))
			}
			tip := s.Segments("r")
			s.Cover("r", 62, tip[len(tip)-1].Lo)
			if s.SetBehind(mid, "me", "r") || !s.UserSet(mid, "me").Kept {
				t.Errorf("behind once loaded: %v", s.Segments("r"))
			}
		})
	}
}
