package store

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The reader of one user's set (slice M3.6a1, B4; N37): whether it is kept,
// whether it is complete, its record's log_id and room.
func TestN37_UserSet(t *testing.T) {
	rec := func(log int, user string, emojis ...string) jsontext.Value {
		q := ""
		for i, e := range emojis {
			if i > 0 {
				q += ","
			}
			q += `"` + e + `"`
		}
		return jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"%s"},"emojis":[%s]}]}`, log, user, q))
	}
	s := New(Config{Limits: Limits{ReactionEmojis: 3, ReactionSets: 2}})
	if got := s.UserSet(1, "a"); got.Kept || !got.Complete || got.Log != 0 || len(got.Emojis) != 0 {
		t.Errorf("no record: %+v", got)
	}
	s.ApplyReactions(rec(2, "a", "x", "y\ufe0f"))
	got := s.UserSet(1, "a")
	if !got.Kept || !got.Complete || got.Log != 2 || got.Room != "r" || !slices.Equal(got.Emojis, []string{"x", "y\ufe0f"}) {
		t.Errorf("kept: %+v", got)
	}
	got.Emojis[0] = "changed"
	if s.UserSet(1, "a").Emojis[0] != "x" {
		t.Error("the reader gave the store's slice")
	}
	// Cut at the emoji cap: kept, not complete.
	s.ApplyReactions(rec(3, "a", "1", "2", "3", "4"))
	if got := s.UserSet(1, "a"); !got.Kept || got.Complete || got.Log != 3 || len(got.Emojis) != 3 {
		t.Errorf("cut: %+v", got)
	}
	// A cut mark goes with the next, whole set.
	s.ApplyReactions(rec(4, "a", "1"))
	if got := s.UserSet(1, "a"); !got.Complete {
		t.Errorf("whole again: %+v", got)
	}
	// Counted past the set limit: not kept, not complete.
	s.ApplyReactions(rec(5, "b", "x"))
	s.ApplyReactions(rec(6, "c", "x"))
	if got := s.UserSet(1, "c"); got.Kept || got.Complete || got.Log != 0 {
		t.Errorf("counted past the limit: %+v", got)
	}
	if got := s.UserSet(1, "d"); got.Kept || !got.Complete {
		t.Errorf("never seen, on a full message: %+v", got)
	}
}

// A set the store did not keep as it applied the record is not complete
// (B4; N37): a user past the count's cap. A user counted past the set limit
// who then clears the set is counted no more.
func TestN37_UserSetForgotten(t *testing.T) {
	rec := func(log int, user string, emojis ...string) jsontext.Value {
		q := ""
		for i, e := range emojis {
			if i > 0 {
				q += ","
			}
			q += `"` + e + `"`
		}
		return jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"%s"},"emojis":[%s]}]}`, log, user, q))
	}
	t.Run("past the count's cap", func(t *testing.T) {
		s := New(Config{Limits: Limits{ReactionSets: 1}})
		s.ApplyReactions(rec(2, "kept", "x"))
		for i := range overCap {
			s.ApplyReactions(rec(3+i, fmt.Sprintf("u%d", i), "x"))
		}
		if n := s.ReactionsNotKept(1); n != overCap {
			t.Fatalf("counted %d, want %d", n, overCap)
		}
		s.ApplyReactions(rec(50, "me", "x", "y"))
		if got := s.UserSet(1, "me"); got.Complete {
			t.Errorf("not counted, past the cap: %+v", got)
		}
	})
	t.Run("counted, then cleared", func(t *testing.T) {
		s := New(Config{Limits: Limits{ReactionSets: 1}})
		s.ApplyReactions(rec(2, "kept", "x"))
		s.ApplyReactions(rec(3, "me", "x"))
		if got := s.UserSet(1, "me"); got.Complete {
			t.Fatalf("counted: %+v", got)
		}
		s.ApplyReactions(rec(4, "me"))
		if got := s.UserSet(1, "me"); !got.Complete || len(got.Emojis) != 0 {
			t.Errorf("cleared: %+v", got)
		}
		if n := s.ReactionsNotKept(1); n != 0 {
			t.Errorf("still counted: %d", n)
		}
	})
}

// userRec is a reactions record of user's set on message mid, in room.
func userRec(log, mid int, room, user string, emojis ...string) jsontext.Value {
	q := make([]string, len(emojis))
	for i, e := range emojis {
		q[i] = fmt.Sprintf("%q", e)
	}
	return jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"%d","room_id":%q,"reactions":[{"from":{"user_id":%q},"emojis":[%s]}]}`, log, mid, room, user, strings.Join(q, ",")))
}

func checkBytes(t *testing.T, s *Store) {
	t.Helper()
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// N37: a record of a user older than the set counted past the limit does
// not make the user's set known: backward paging brings the newer record
// first (found by the second code review).
func TestN37_OlderRecordAfterNewer(t *testing.T) {
	t.Run("counted", func(t *testing.T) {
		s := New(Config{Limits: Limits{ReactionSets: 1}})
		s.ApplyMessage(msg(1, 1, "r")) // held: its state stays when "kept" goes
		s.ApplyReactions(userRec(2, 1, "r", "kept", "x"))
		s.ApplyReactions(userRec(10, 1, "r", "me", "🎉"))
		s.ApplyReactions(userRec(5, 1, "r", "me")) // older, empty
		if got := s.UserSet(1, "me"); got.Complete {
			t.Errorf("an older empty set cleared the count: %+v", got)
		}
		if n := s.ReactionsNotKept(1); n != 1 {
			t.Errorf("not kept %d, want 1", n)
		}
		s.ForgetUser("kept") // the message has room now
		s.ApplyReactions(userRec(6, 1, "r", "me", "👍"))
		if got := s.UserSet(1, "me"); got.Complete {
			t.Errorf("an older set is known: %+v", got)
		}
		s.ApplyReactions(userRec(11, 1, "r", "me", "👍"))
		if got := s.UserSet(1, "me"); !got.Kept || !got.Complete || got.Log != 11 {
			t.Errorf("a newer set: %+v", got)
		}
		checkBytes(t, s)
	})
}
