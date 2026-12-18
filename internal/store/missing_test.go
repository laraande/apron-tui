package store

import (
	"testing"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

func reachedOf(s *Store, room string) LogID {
	if r := s.rooms[room]; r != nil {
		return r.reached
	}
	return 0
}

// F1: the reached position is the greatest log_id of a record delivered to
// the room, and nothing that only counts what was missed.
func TestReachedPosition(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "a"))
	if got := reachedOf(s, "a"); got != 10 {
		t.Fatalf("message: %d", got)
	}
	s.ApplyMessage(msg(10, 12, "a")) // an edit
	if got := reachedOf(s, "a"); got != 12 {
		t.Errorf("edit: %d", got)
	}
	s.ApplyReactions(jsontext.Value(`{"log_id":"15","message_id":"10","room_id":"a","reactions":[{"from":{"user_id":"u1"},"emojis":["x"]}]}`))
	if got := reachedOf(s, "a"); got != 15 {
		t.Errorf("reaction: %d", got)
	}
	s.ApplyMembership(jsontext.Value(`{"log_id":"17","room_id":"a","user_id":"u1","joined":true,"user":{"user_id":"u1"}}`))
	if got := reachedOf(s, "a"); got != 17 {
		t.Errorf("membership: %d", got)
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"a","log_id":"19"}`), FromFrame)
	if got := reachedOf(s, "a"); got != 19 {
		t.Errorf("room record: %d", got)
	}
	// What only counts what was missed does not reach.
	s.ApplyRoom(jsontext.Value(`{"room_id":"a","log_id":"19","latest_log_id":"500"}`), FromFrame)
	if got := reachedOf(s, "a"); got != 19 {
		t.Errorf("latest_log_id: %d", got)
	}
	if r := s.rooms["a"]; r.head != 500 {
		t.Errorf("head %d: latest_log_id still raises it", r.head)
	}
	// An embedded reply_to snapshot was not delivered to its own room.
	s.ApplyMessage(jsontext.Value(`{"message_id":"30","log_id":"30","room_id":"b","from":{"user_id":"a"},"body":{"text":"t"},"reply_to":{"message_id":"5","log_id":"5","room_id":"c","from":{"user_id":"a"},"body":{"text":"t"}}}`))
	if got := reachedOf(s, "b"); got != 30 {
		t.Errorf("reply: %d", got)
	}
	if got := reachedOf(s, "c"); got != 0 {
		t.Errorf("reply_to snapshot reached its room: %d", got)
	}
}

// F1, N66: a move is in both logs, so a move out raises the source room.
func TestReachedMoveOut(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "a"))
	s.ApplyMessage(jsontext.Value(`{"message_id":"10","log_id":"40","room_id":"b","prev_room_id":"a","from":{"user_id":"a"},"body":{"text":"t"}}`))
	if reachedOf(s, "a") != 40 || reachedOf(s, "b") != 40 {
		t.Errorf("move: a %d, b %d", reachedOf(s, "a"), reachedOf(s, "b"))
	}
}

// F1, N74: a record of a removed account still counts.
func TestReachedRemovedAccount(t *testing.T) {
	s := New(Config{})
	s.ForgetUser("a")
	s.ApplyMessage(msg(10, 10, "r"))
	if got := reachedOf(s, "r"); got != 10 {
		t.Errorf("removed account's message: %d", got)
	}
}

// F2: the position is the reached one and never lowered while set.
func TestMissingPositionSet(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "a"))
	if s.MissingAfter("a", 0) {
		t.Fatal("set before any reconnect")
	}
	s.MarkNoHistory("a")
	if !s.MissingAfter("a", 10) || s.MissingAfter("a", 11) || s.MissingAfter("none", 0) {
		t.Error("position not 10")
	}
	s.MarkNoHistory("a") // nothing arrived: same position
	s.ApplyMessage(msg(20, 20, "a"))
	s.MarkNoHistory("a")
	if !s.MissingAfter("a", 20) || s.MissingAfter("a", 21) {
		t.Error("position not raised to 20")
	}
	s.rooms["a"].reached = 5 // never lowered, whatever the reached position
	s.MarkNoHistory("a")
	if !s.MissingAfter("a", 20) {
		t.Error("position lowered")
	}
}

// F2: eviction sets it for a direct room only.
func TestMissingPositionEviction(t *testing.T) {
	lim := Limits{RoomMessages: 3, RoomMessagesKeep: 2}
	s := New(Config{History: true, Limits: lim})
	for _, id := range []int{10, 20, 30, 40, 50} {
		s.ApplyMessage(msg(id, id, "d"))
		s.ApplyMessage(msg(id, id, "t"))
	}
	s.SetTracked("t", true)
	s.Cover("t", 10, 50)
	s.Evict()
	if !s.MissingAfter("d", 50) || s.MissingAfter("d", 51) {
		t.Error("direct room: position not 50")
	}
	if s.MissingAfter("t", 0) {
		t.Error("tracked room set by eviction")
	}
}

// F3: only a completed recovery (ClearMissing), ResetRoom and dropRoom
// clear it; SetTracked, Cover, SetFailed and a page load (through
// ApplyHistoryWith) leave it.
func TestMissingPositionClear(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyMessage(msg(10, 10, "a"))
	s.MarkNoHistory("a")
	s.SetTracked("a", true)
	s.Cover("a", 5, 10)
	s.SetFailed("a", true)
	s.SetFailed("a", false)
	s.SetRecovering("a", true)
	s.SetRecovering("a", false)
	if !s.MissingAfter("a", 10) {
		t.Fatal("cleared by something but a completed recovery")
	}
	// A page load: its latest_log_id (500) counts what was missed, so it
	// raises neither the reached position nor clears the position.
	res := decodeHistory(t, `{"messages":[`+string(msg(8, 8, "a"))+`],"first_log_id":"1","last_log_id":"9","more":false,"latest_log_id":"500","history_log_id":"1"}`)
	if _, _, err := s.ApplyHistoryWith(&res, proto.History{RoomID: "a", Before: "10"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Message(8); !ok {
		t.Fatal("the page's message not applied")
	}
	if !s.MissingAfter("a", 10) || s.MissingAfter("a", 11) {
		t.Error("a page load moved the position")
	}
	if got := reachedOf(s, "a"); got != 10 {
		t.Errorf("page latest_log_id reached: %d", got)
	}
	s.ClearMissing("a")
	if s.MissingAfter("a", 0) {
		t.Error("kept after a completed recovery")
	}
	s.ClearMissing("none")

	for name, clear := range map[string]func(){
		"ResetRoom": func() { s.ResetRoom("a") },
		"dropRoom":  func() { s.dropRoom("a") },
	} {
		s.ApplyMessage(msg(10, 10, "a"))
		s.MarkNoHistory("a")
		clear()
		if s.MissingAfter("a", 0) {
			t.Errorf("%s kept the position", name)
		}
	}
}

// N154: a reconnect without history sets the position no lower than the top
// of the room's tip, which the room reached though no record there came in
// this run: an empty tip seeded at a saved checkpoint, or a tip whose top is
// a latest_log_id above the newest record.
func TestN154_MissingAtTipTop(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("a", 501, 500) // seeded at C0 500, nothing delivered
	s.MarkNoHistory("a")
	if !s.MissingAfter("a", 500) || s.MissingAfter("a", 501) {
		t.Error("seeded tip at 500: position not 500")
	}
	s.Cover("b", 50, 100)
	s.ApplyMessage(msg(80, 80, "b"))
	s.MarkNoHistory("b")
	if !s.MissingAfter("b", 100) || s.MissingAfter("b", 101) {
		t.Error("tip top 100 above the newest record 80: position not 100")
	}
	// The reached position above the tip still wins.
	s.ApplyMessage(msg(120, 120, "b"))
	s.MarkNoHistory("b")
	if !s.MissingAfter("b", 120) || s.MissingAfter("b", 121) {
		t.Error("reached 120 above the tip: position not 120")
	}
}

// F3, N3: a room that starts over on another log forgets the position it
// reached in the old log, so a later set takes the new log's position only.
func TestMissingPositionResetForgetsReached(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(900, 900, "a"))
	s.ResetRoom("a")
	if got := reachedOf(s, "a"); got != 0 {
		t.Errorf("reached %d kept from the old log", got)
	}
	s.ApplyMessage(msg(10, 10, "a"))
	s.MarkNoHistory("a")
	if !s.MissingAfter("a", 10) || s.MissingAfter("a", 50) {
		t.Error("position not the new log's 10")
	}
}
