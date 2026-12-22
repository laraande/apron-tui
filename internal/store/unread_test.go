package store

import (
	"encoding/json/jsontext"
	"slices"
	"testing"
)

// changed is the rooms TakeChanged reports, sorted, each once.
func changed(s *Store) []string {
	var out []string
	s.TakeChanged(func(room string, _ LogID) { out = append(out, room) })
	slices.Sort(out)
	return slices.Compact(out)
}

// unreadCount counts as the session does: Unread's messages, and each
// checked against UnreadOne.
func unreadCount(t *testing.T, s *Store, room string, r LogID, you string) (n, mentions int) {
	t.Helper()
	s.Unread(room, r, you, func(id LogID, men bool) {
		if c, m := s.UnreadOne(room, id, r, you); !c || m != men {
			t.Errorf("UnreadOne(%s, %d) = %v, %v; Unread gave %v", room, id, c, m, men)
		}
		n++
		if men {
			mentions++
		}
	})
	return n, mentions
}

// Unread counts the shown messages after R that are not yours and not
// tombstones, and the mentions of you among them (docs/DESIGN.md §4.5).
// A mention list of the wrong shape, or a body that is not an object,
// mentions no one, and the message still counts.
func TestUnreadCounts(t *testing.T) {
	s := New(Config{})
	for _, raw := range []string{
		`{"message_id":"10","log_id":"10","room_id":"r","from":{"user_id":"bob"},"body":{"text":"old"}}`,
		`{"message_id":"11","log_id":"11","room_id":"r","from":{"user_id":"bob"},"body":{"text":"hi","mentions":["me","ken"]}}`,
		`{"message_id":"12","log_id":"12","room_id":"r","from":{"user_id":"me"},"body":{"text":"mine","mentions":["me"]}}`,
		`{"message_id":"13","log_id":"13","room_id":"r","from":{"user_id":"bob"},"body":{"text":"x","mentions":"me"}}`,
		`{"message_id":"14","log_id":"14","room_id":"r","from":{"user_id":"bob"},"body":"not an object"}`,
		`{"message_id":"15","log_id":"16","room_id":"r","deleted":true}`,
		`{"message_id":"17","log_id":"17","room_id":"r","from":{"user_id":"bob"},"body":{"mentions":[1,"me"]}}`,
		// An embedded reply target is not shown (N25): it does not count.
		`{"message_id":"20","log_id":"20","room_id":"r","from":{"user_id":"bob"},"body":{"mentions":["me"]},"reply_to":{"message_id":"18","log_id":"18","room_id":"r","from":{"user_id":"ken"},"body":{"mentions":["me"]}}}`,
		`{"message_id":"21","log_id":"21","room_id":"q","from":{"user_id":"bob"},"body":{"mentions":["me"]}}`,
	} {
		s.ApplyMessage(jsontext.Value(raw))
	}
	// Shown in r: 10, 11, 13, 14, 17, 20 from bob, 12 from me; 15 is a
	// tombstone, 18 only embedded. 11 mentions me and ken, 20 me; 13's
	// and 17's lists are of the wrong shape.
	for _, tc := range []struct {
		r          LogID
		you        string
		n, mention int
	}{
		{0, "me", 6, 2},
		{10, "me", 5, 2},
		{11, "me", 4, 1},
		{20, "me", 0, 0},
		{0, "", 7, 0}, // before sign-in: nothing is yours
		{0, "ken", 7, 1},
		{100, "me", 0, 0},
		{16, "bob", 0, 0}, // 17 and 20 are bob's
	} {
		if n, men := unreadCount(t, s, "r", tc.r, tc.you); n != tc.n || men != tc.mention {
			t.Errorf("Unread(r, %d, %q) = %d, %d; want %d, %d", tc.r, tc.you, n, men, tc.n, tc.mention)
		}
	}
	if n, men := unreadCount(t, s, "q", 0, "me"); n != 1 || men != 1 {
		t.Errorf("room q: %d, %d", n, men)
	}
	if got := s.Newest("r"); got != 20 {
		t.Errorf("Newest = %d, want 20", got)
	}
	for _, id := range []LogID{12, 15, 18, 99} {
		if c, _ := s.UnreadOne("r", id, 0, "me"); c {
			t.Errorf("UnreadOne(r, %d): counted", id)
		}
	}
	if got := s.Newest("none"); got != 0 {
		t.Errorf("Newest of no room = %d", got)
	}
}

// TakeChanged names the message that changed, in each room it changed.
func TestTakeChangedIDs(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "a"))
	s.ApplyMessage(msg(11, 11, "a"))
	changed(s)
	s.ApplyMessage(jsontext.Value(`{"message_id":"11","log_id":"13","room_id":"c","prev_room_id":"a"}`))
	var got []string
	s.TakeChanged(func(room string, id LogID) { got = append(got, room+":"+id.String()) })
	slices.Sort(got)
	if !slices.Equal(got, []string{"a:11", "c:11"}) {
		t.Errorf("a move: %v", got)
	}
}

// NoHistoryAfter asks the "no history" row alone: a direct room trimmed by
// eviction (its memory row) has none past it.
func TestNoHistoryAfter(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "d"))
	s.MarkNoHistory("d")
	s.markMemory(s.rooms["d"], true)
	if s.NoHistoryAfter("d", 11) || !s.NoHistoryAfter("d", 10) || s.NoHistoryAfter("none", 0) {
		t.Error("NoHistoryAfter: not the no-history row alone")
	}
}

// TakeChanged reports each room whose messages changed once: an install,
// a later snapshot, a move (both rooms), a message delivered after it
// came embedded, a trim, a removed account; not a duplicate.
func TestTakeChanged(t *testing.T) {
	s := New(Config{})
	if got := changed(s); got != nil {
		t.Errorf("empty store: %v", got)
	}
	s.ApplyMessage(msg(10, 10, "a"))
	s.ApplyMessage(msg(11, 11, "a"))
	s.ApplyMessage(msg(12, 12, "b"))
	if got := changed(s); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("installs: %v", got)
	}
	s.ApplyMessage(msg(10, 10, "a"))
	if got := changed(s); got != nil {
		t.Errorf("a duplicate: %v", got)
	}
	s.ApplyMessage(jsontext.Value(`{"message_id":"11","log_id":"13","room_id":"c","prev_room_id":"a"}`))
	if got := changed(s); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("a move: %v", got)
	}
	s.ApplyMessage(jsontext.Value(`{"message_id":"30","log_id":"30","room_id":"b","reply_to":{"message_id":"20","log_id":"20","room_id":"d"}}`))
	changed(s)
	s.ApplyMessage(msg(20, 20, "d"))
	if got := changed(s); !slices.Equal(got, []string{"d"}) {
		t.Errorf("delivered after embedded: %v", got)
	}
	s.Trim("b", 100)
	if got := changed(s); !slices.Equal(got, []string{"b"}) {
		t.Errorf("a trim: %v", got)
	}
	s.ApplyMessage(msgFrom(40, "e", "gone"))
	changed(s)
	s.ForgetUser("gone")
	if got := changed(s); !slices.Equal(got, []string{"e"}) {
		t.Errorf("a removed account: %v", got)
	}
	s.RaiseFloor("a", 50)
	s.ApplyMessage(msg(10, 51, "a")) // above: the old snapshot goes
	changed(s)
	s.ApplyMessage(msg(10, 49, "a")) // below the floor: discarded, nothing changes
	if got := changed(s); got != nil {
		t.Errorf("below the floor: %v", got)
	}
}

// Tip is the last segment, without a copy.
func TestTip(t *testing.T) {
	s := New(Config{History: true})
	if _, ok := s.Tip("r"); ok {
		t.Error("a tip without segments")
	}
	s.Cover("r", 1, 5)
	s.Cover("r", 10, 20)
	if tip, ok := s.Tip("r"); !ok || tip != (Segment{10, 20}) {
		t.Errorf("tip %+v %v", tip, ok)
	}
}

// N99: an edit that adds a mention of you to a message at or below R does
// not count: R counts by message_id (§4.6).
func TestN99_MentionAddedBelowRNotCounted(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(jsontext.Value(`{"message_id":"10","log_id":"10","room_id":"r","from":{"user_id":"bob"},"body":{"text":"hi"}}`))
	s.ApplyMessage(jsontext.Value(`{"message_id":"10","log_id":"20","room_id":"r","from":{"user_id":"bob"},"body":{"text":"hi @me","mentions":["me"]}}`))
	if n, men := unreadCount(t, s, "r", 10, "me"); n != 0 || men != 0 {
		t.Errorf("at R 10: %d, %d", n, men)
	}
	if n, men := unreadCount(t, s, "r", 9, "me"); n != 1 || men != 1 {
		t.Errorf("at R 9: %d, %d (the edit's mention)", n, men)
	}
}

// M3.8a2 B9: the newest shown message at or below an id.
func TestNewestAt(t *testing.T) {
	s := New(Config{History: true})
	for _, id := range []string{"10", "20", "30"} {
		s.ApplyMessage([]byte(`{"message_id":"` + id + `","log_id":"` + id + `","room_id":"a","from":{"user_id":"u"},"body":{"text":"x"}}`))
	}
	for id, want := range map[LogID]LogID{5: 0, 10: 10, 25: 20, 99: 30} {
		if got := s.NewestAt("a", id); got != want {
			t.Errorf("at %d: %d, want %d", id, got, want)
		}
	}
}
