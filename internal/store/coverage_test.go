package store

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"
)

func msg(id, lg int, room string) jsontext.Value {
	return jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"from":{"user_id":"a"},"body":{"text":"t"}}`, id, lg, room))
}

func sortedMsgs(s *Store, room string) []*Message {
	var out []*Message
	for _, m := range s.homed[room] {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b *Message) int { return int(a.ID - b.ID) })
	return out
}

// Cover merges segments that touch or overlap, keeps them sorted, and keeps
// at most MaxSegments by trimming the oldest away with its messages.
func TestCover(t *testing.T) {
	s := New(Config{})
	steps := []struct {
		lo, hi LogID
		want   string
	}{
		{50, 60, "[{50 60}]"},
		{10, 20, "[{10 20} {50 60}]"},
		{21, 30, "[{10 30} {50 60}]"},
		{40, 49, "[{10 30} {40 60}]"},
		{25, 45, "[{10 60}]"},
		{70, 69, "[{10 60} {70 69}]"}, // an empty tip
		{0, 5, "[{10 60} {70 69}]"},   // ignored
		{90, 80, "[{10 60} {70 69}]"}, // ignored
		{80, 85, "[{10 60} {70 69} {80 85}]"},
		{90, 95, "[{10 60} {70 69} {80 85} {90 95}]"},
	}
	for _, st := range steps {
		s.Cover("r", st.lo, st.hi)
		if got := fmt.Sprint(s.Segments("r")); got != st.want {
			t.Fatalf("Cover(%d, %d): %s, want %s", st.lo, st.hi, got, st.want)
		}
	}
	s.ApplyMessage(msg(15, 15, "r"))
	s.ApplyMessage(msg(75, 75, "r"))
	s.Cover("r", 100, 110) // a fifth segment: the oldest goes, with message 15
	if got := fmt.Sprint(s.Segments("r")); got != "[{70 69} {80 85} {90 95} {100 110}]" {
		t.Errorf("after a fifth: %s", got)
	}
	if _, ok := s.Message(15); ok {
		t.Error("message of the dropped segment kept")
	}
	if _, ok := s.Message(75); !ok {
		t.Error("message above the cut dropped")
	}
	s.ClearCoverage("r")
	if s.Segments("r") != nil {
		t.Error("ClearCoverage kept segments")
	}
}

// Trim cuts segments below x; the tip that ends just below x stays as an
// empty position (history.json exact-checkpoint-boundary).
func TestTrimSegments(t *testing.T) {
	s := New(Config{})
	s.Cover("r", 10, 20)
	s.Cover("r", 30, 40)
	s.Cover("r", 50, 60)
	s.Trim("r", 35)
	if got := fmt.Sprint(s.Segments("r")); got != "[{35 40} {50 60}]" {
		t.Errorf("trim 35: %s", got)
	}
	s.Trim("r", 61)
	if got := fmt.Sprint(s.Segments("r")); got != "[{61 60}]" {
		t.Errorf("trim 61: %s", got)
	}
	s.Trim("r", 70)
	if got := s.Segments("r"); got != nil {
		t.Errorf("trim 70: %v", got)
	}
	s.Trim("unknown", 5) // no panic
}

// N25: an embedded snapshot installs, and wins or loses by the replay rule,
// but is not delivered; a later delivery of the message marks it delivered
// even when it loses, and reports a change.
func TestN25_EmbeddedSnapshotIsNotDelivered(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(jsontext.Value(`{"message_id":"20","log_id":"20","room_id":"r","body":{},"reply_to":{"message_id":"5","log_id":"8","room_id":"r","body":{"text":"edited"}}}`))
	if m, ok := s.Message(5); !ok || m.Delivered || m.Log != 8 {
		t.Fatalf("embedded snapshot: %+v %v", m, ok)
	}
	if m, _ := s.Message(20); !m.Delivered {
		t.Error("the replying message is not delivered")
	}
	if !s.ApplyMessage(msg(5, 5, "r")) {
		t.Error("delivery of a known message reported no change")
	}
	if m, _ := s.Message(5); !m.Delivered || m.Log != 8 {
		t.Errorf("after delivery: %+v", m)
	}
	s.ApplyMessage(jsontext.Value(`{"message_id":"21","log_id":"21","room_id":"r","body":{},"reply_to":{"message_id":"5","log_id":"9","room_id":"r","body":{}}}`))
	if m, _ := s.Message(5); !m.Delivered || m.Log != 9 {
		t.Errorf("a newer embed dropped delivery: %+v", m)
	}
}

// A message that moved b -> a and was trimmed from a must not come back to
// b from a stale page of b (Trim, "ghost"); the dropped snapshot itself
// still reinstalls.
func TestTrimMovedMessageNoGhost(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyMessage(msg(10, 10, "b"))
	s.ApplyMessage(msg(10, 20, "a")) // moved to a
	s.Trim("a", 30)
	if _, ok := s.Message(10); ok {
		t.Fatal("not trimmed")
	}
	if s.ApplyMessage(msg(10, 10, "b")) {
		t.Error("stale snapshot of the room it left came back")
	}
	if !s.ApplyMessage(msg(10, 15, "a")) {
		t.Error("older snapshot in its own room refused")
	}
	if !s.ApplyMessage(msg(10, 20, "a")) {
		t.Error("the dropped snapshot did not reinstall")
	}
	if _, ok := s.gone[10]; ok {
		t.Error("memory of the trim kept after the snapshot came back")
	}
}

// Trim drops the room's reaction sets below x only: sets at or above x, and
// sets in another room's log, stay, also when their message goes.
func TestTrimReactionSets(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "a"))
	for _, r := range []string{
		`{"log_id":"11","message_id":"10","room_id":"a","reactions":[{"from":{"user_id":"u1"},"emojis":["x"]}]}`,
		`{"log_id":"40","message_id":"10","room_id":"a","reactions":[{"from":{"user_id":"u2"},"emojis":["x"]}]}`,
		`{"log_id":"12","message_id":"10","room_id":"b","reactions":[{"from":{"user_id":"u3"},"emojis":["x"]}]}`,
		`{"log_id":"13","message_id":"99","room_id":"a","reactions":[{"from":{"user_id":"u1"},"emojis":["y"]}]}`,
	} {
		s.ApplyReactions(jsontext.Value(r))
	}
	s.Trim("a", 30)
	st := s.reax[10]
	if st == nil || len(st.sets) != 2 || st.sets["u2"].log != 40 || st.sets["u3"].log != 12 {
		t.Errorf("sets of 10 = %+v", st)
	}
	if s.reax[99] != nil {
		t.Error("orphan set below x kept")
	}
}

// Spec review finding 1, scenario a: a move into a room whose floor is
// above it is discarded history, but still supersedes the older snapshot in
// the room the message left; no ghost stays there.
func TestMoveBelowDestinationFloorNoGhost(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"b","log_id":"5","latest_log_id":"300","history_log_id":null}`), FromFrame) // F_b = 301
	page := []string{
		`{"message_id":"100","log_id":"100","room_id":"a","body":{}}`,
		`{"message_id":"100","log_id":"300","room_id":"b","prev_room_id":"a","body":{}}`,
	}
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		s := s
		if order[0] == 1 {
			s = New(Config{History: true})
			s.ApplyRoom(jsontext.Value(`{"room_id":"b","log_id":"5","latest_log_id":"300","history_log_id":null}`), FromFrame)
		}
		for _, i := range order {
			s.ApplyMessage(jsontext.Value(page[i]))
		}
		if m, ok := s.Message(100); ok {
			t.Errorf("order %v: ghost %+v", order, m)
		}
		if info, _ := s.Room("b"); info.Head != 300 {
			t.Errorf("head of b = %d", info.Head)
		}
	}
}

// Spec review finding 1, scenario b: the destination's floor rises past the
// move and the room is trimmed; a later page of the source room does not
// bring the message back there.
func TestTrimBelowFloorMovedNoGhost(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyMessage(msg(100, 100, "a"))
	s.ApplyMessage(jsontext.Value(`{"message_id":"100","log_id":"300","room_id":"b","prev_room_id":"a","body":{}}`))
	if s.RaiseFloor("b", 400) {
		s.Trim("b", 400)
	}
	if s.ApplyMessage(msg(100, 100, "a")) {
		t.Error("stale snapshot of the source room came back")
	}
}

// A move snapshot counts for the head of the room it left
// (docs/DESIGN.md §6.3).
func TestMoveRaisesPrevRoomHead(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(jsontext.Value(`{"message_id":"10","log_id":"50","room_id":"b","prev_room_id":"a","body":{}}`))
	if info, _ := s.Room("a"); info.Head != 50 {
		t.Errorf("head of a = %d", info.Head)
	}
}

func TestResetRoom(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","log_id":"5","latest_log_id":"60","history_log_id":"10"}`), FromFrame)
	s.ApplyMessage(msg(50, 70, "r"))
	s.ApplyReactions(jsontext.Value(`{"log_id":"71","message_id":"50","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["x"]}]}`))
	s.Cover("r", 10, 71)
	s.ResetRoom("r")
	info, _ := s.Room("r")
	if _, ok := s.Message(50); ok || s.Segments("r") != nil || s.reax[50] != nil {
		t.Error("messages, reactions, or segments kept")
	}
	if info.Head != 60 || info.Floor != 10 || info.Record == nil {
		t.Errorf("info = %+v", info)
	}
}
