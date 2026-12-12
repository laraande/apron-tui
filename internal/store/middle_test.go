package store

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"encoding/json/jsontext"
)

// N92's target (docs/DESIGN.md §4.6; slice M2.4c B6–B9): a room in view,
// scrolled back on a server with history, keeps what is read and its
// newest messages, and drops the middle as a gap row that loads again.

// middleStore is room v, tracked and covered [1, n] with messages 1..n
// (message_id = log_id), in view scrolled back at keep..hi.
func middleStore(lim Limits, n int, keep, hi LogID) *Store {
	s := New(Config{History: true, Limits: lim})
	s.SetTracked("v", true)
	s.Cover("v", 1, LogID(n))
	s.SetView("v", keep, hi, false)
	fill(s, "v", 1, n)
	return s
}

func span(first, last int) string {
	var out []string
	for i := first; i <= last; i++ {
		out = append(out, fmt.Sprint(i))
	}
	return strings.Join(out, " ")
}

// C10, B6, B7: past RoomMessagesMax scrolled back, the store keeps the view
// part (and what lies above it) and the newest RoomMessagesKeep, drops the
// middle, and the coverage shows a gap there; C stays; loading older stays
// allowed.
func TestN92_MiddleTrimCount(t *testing.T) {
	s := middleStore(Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}, 40, 5, 10)
	rep := s.Evict()
	if want := span(1, 10) + " " + span(33, 40); ids(s, "v") != want {
		t.Errorf("v = %q, want %q", ids(s, "v"), want)
	}
	if got := fmt.Sprint(s.Segments("v")); got != "[{1 10} {33 40}]" {
		t.Errorf("segments %s", got)
	}
	if rep.ViewLimited || !s.CanLoadOlder("v") || len(rep.Trimmed) != 1 {
		t.Errorf("%+v, CanLoadOlder %v", rep, s.CanLoadOlder("v"))
	}
	if _, rows := s.View("v"); !strings.Contains(rowsString(rows), "10 gap(11-32) 33") {
		t.Errorf("rows %s", rowsString(rows))
	}
	if got := recount(s); got != s.Bytes() {
		t.Errorf("Bytes %d, recount %d", s.Bytes(), got)
	}
}

// C11, B6, B7: over the byte budget after steps 1–4, scrolled back with
// keep 0 (all above), the store keeps the view part and the newest
// EvictKeep, and drops the middle; loading older stays allowed.
func TestN92_MiddleTrimBytes(t *testing.T) {
	s := middleStore(Limits{RecordBytes: 1, EvictKeep: 3}, 10, 0, 4)
	rep := s.Evict()
	if ids(s, "v") != "1 2 3 4 8 9 10" || fmt.Sprint(s.Segments("v")) != "[{1 4} {8 10}]" {
		t.Errorf("v = %q, segments %v", ids(s, "v"), s.Segments("v"))
	}
	if rep.ViewLimited || !s.CanLoadOlder("v") || !rep.Over {
		t.Errorf("%+v, CanLoadOlder %v", rep, s.CanLoadOlder("v"))
	}
}

// C13, B7: a message of the view part whose winning snapshot (an edit),
// or a reaction set, lies in the cut stays with its sets and shows by its
// message_id. Sets in the cut of messages that go, go.
func TestN92_MiddleTrimKeepsViewPart(t *testing.T) {
	s := middleStore(Limits{RecordBytes: 1, EvictKeep: 3}, 10, 0, 4)
	s.Cover("v", 11, 12)
	s.ApplyMessage(msg(4, 6, "v")) // 4 edited at log 6, in the cut
	s.ApplyReactions(jsontext.Value(`{"log_id":"7","message_id":"3","room_id":"v","reactions":[{"from":{"user_id":"u"},"emojis":["x"]}]}`))
	s.ApplyReactions(jsontext.Value(`{"log_id":"7","message_id":"5","room_id":"v","reactions":[{"from":{"user_id":"u"},"emojis":["x"]}]}`))
	s.Evict()
	if m, ok := s.Message(4); !ok || m.Log != 6 {
		t.Fatalf("message 4: %+v %v", m, ok)
	}
	if _, rows := s.View("v"); !strings.HasPrefix(rowsString(rows), "start 1 2 3 4 gap(") {
		t.Errorf("rows %s", rowsString(rows))
	}
	if len(s.Reactions(3)) != 1 {
		t.Error("a set of a message kept went")
	}
	if _, ok := s.Message(5); ok || s.reax[5] != nil {
		t.Errorf("message 5 or its set in the cut stayed: %v", s.reax[5])
	}
	if got := recount(s); got != s.Bytes() {
		t.Errorf("Bytes %d, recount %d", s.Bytes(), got)
	}
}

// C12, B7: loading the gap again brings back exactly what was dropped
// (table), and I1 holds through middle trims (property).
func TestN92_MiddleTrimKeepsI1(t *testing.T) {
	// The room's log 1..20: a message at each log_id, but 15 (an edit of
	// 9, in the cut) and 19 (an edit of 18, in the newest part).
	rec := func(l int) jsontext.Value {
		switch l {
		case 15:
			return msg(9, 15, "v")
		case 19:
			return msg(18, 19, "v")
		}
		return msg(l, l, "v")
	}
	s := New(Config{History: true, Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 4, RoomMessagesMax: 12}})
	s.SetTracked("v", true)
	s.Cover("v", 1, 20)
	s.SetView("v", 3, 6, false)
	for l := 1; l <= 20; l++ {
		s.ApplyMessage(rec(l))
	}
	before := fmt.Sprint(s.Homed("v"))
	s.Evict()
	segs := s.Segments("v")
	if len(segs) != 2 {
		t.Fatalf("segments %v", segs)
	}
	lo, hi := segs[0].Hi+1, segs[1].Lo-1
	// The gap's page: every record of the room's log in [lo, hi].
	for l := lo; l <= hi; l++ {
		s.ApplyMessage(rec(int(l)))
	}
	s.Cover("v", lo, hi)
	if after := fmt.Sprint(s.Homed("v")); after != before {
		t.Errorf("after the gap loaded:\n%s\nbefore:\n%s", after, before)
	}

	cuts := 0
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 9))
		recs := genLog(rng, 60)
		top := recs[len(recs)-1].log
		s := New(Config{History: true, Limits: Limits{
			RecordBytes: int64(1000 + rng.IntN(4000)), RoomMessages: 6, RoomMessagesKeep: 3, RoomMessagesMax: 8, EvictKeep: 2,
		}})
		s.SetTracked("a", true)
		for range 40 {
			switch rng.IntN(5) {
			case 0:
				r := recs[rng.IntN(len(recs))]
				r.apply(s, r.raw)
			case 1, 2:
				lo := 100 + LogID(rng.IntN(int(top-99)))
				hi := lo + LogID(rng.IntN(25))
				for _, r := range recs {
					if r.log >= lo && r.log <= hi && inRoom(r, "a") {
						r.apply(s, r.raw)
					}
				}
				s.Cover("a", lo, hi)
			case 3:
				keep := 100 + LogID(rng.IntN(int(top-99)))
				s.SetView("a", keep, keep+LogID(rng.IntN(20)), false)
			case 4:
				s.SetLoading("a", rng.IntN(3) == 0)
			}
			n := len(s.Segments("a"))
			if rep := s.Evict(); !rep.ViewLimited && slices.Contains(rep.Trimmed, "a") && len(s.Segments("a")) > n {
				cuts++ // a middle trim: a segment split
			}
			checkI1(t, s, recs, "a")
			if got := recount(s); got != s.Bytes() {
				t.Fatalf("seed %d: Bytes %d, recount %d", seed, s.Bytes(), got)
			}
		}
	}
	if cuts < 50 {
		t.Errorf("only %d middle trims ran", cuts)
	}
}

// C15, B8: a cut that would leave more than four segments trims those
// wholly older than keep first; past that, or with nothing between the
// parts, the interim rule runs.
func TestN92_MiddleTrimSegmentCap(t *testing.T) {
	lim := Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}
	cover := func(s *Store, segs ...Segment) {
		s.ClearCoverage("v")
		for _, g := range segs {
			s.Cover("v", g.Lo, g.Hi)
		}
	}
	s := middleStore(lim, 40, 12, 15)
	cover(s, Segment{1, 2}, Segment{4, 5}, Segment{7, 8}, Segment{10, 40})
	s.Evict()
	if got := fmt.Sprint(s.Segments("v")); got != "[{12 15} {33 40}]" || ids(s, "v") != span(12, 15)+" "+span(33, 40) {
		t.Errorf("older trimmed first: segments %s, v = %q", got, ids(s, "v"))
	}
	if !s.CanLoadOlder("v") {
		t.Error("loading older stopped")
	}

	s = middleStore(lim, 40, 10, 21)
	cover(s, Segment{10, 12}, Segment{14, 15}, Segment{17, 18}, Segment{20, 40})
	rep := s.Evict()
	if !rep.ViewLimited || ids(s, "v") != span(33, 40) {
		t.Errorf("still five: %+v, v = %q", rep, ids(s, "v"))
	}

	s = middleStore(lim, 40, 20, 32) // the view part reaches the newest part
	rep = s.Evict()
	if !rep.ViewLimited || ids(s, "v") != span(33, 40) {
		t.Errorf("nothing between: %+v, v = %q", rep, ids(s, "v"))
	}
}

// C16, B9: while a page load or a recovery of the room in view runs, the
// middle trim waits: the count limit tries again at the next Evict, and
// the byte budget reports Over; once it ends, the trim runs.
func TestN92_MiddleTrimWaitsForLoad(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		set := func(s *Store, on bool) {
			if recovery {
				s.SetRecovering("v", on)
			} else {
				s.SetLoading("v", on)
			}
		}
		s := middleStore(Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}, 40, 5, 10)
		set(s, true)
		if rep := s.Evict(); len(rep.Trimmed) != 0 || len(s.homed["v"]) != 40 {
			t.Fatalf("recovery %v: count limit while loading: %+v, %d kept", recovery, rep, len(s.homed["v"]))
		}
		set(s, false)
		if rep := s.Evict(); len(rep.Trimmed) != 1 || ids(s, "v") != span(1, 10)+" "+span(33, 40) {
			t.Errorf("recovery %v: count limit after: %+v, v = %q", recovery, rep, ids(s, "v"))
		}

		s = middleStore(Limits{RecordBytes: 1, EvictKeep: 3}, 10, 0, 4)
		set(s, true)
		if rep := s.Evict(); !rep.Over || len(s.homed["v"]) != 10 {
			t.Fatalf("recovery %v: bytes while loading: %+v, %d kept", recovery, rep, len(s.homed["v"]))
		}
		set(s, false)
		s.stuck = 0 // the next frame grew the store
		if s.Evict(); ids(s, "v") != "1 2 3 4 8 9 10" {
			t.Errorf("recovery %v: bytes after: v = %q", recovery, ids(s, "v"))
		}
	}
}

// C17, B6, N92: a failed room, a room not tracked (a direct room, or one
// whose history went) and a store without history keep the interim rule:
// the room in view is trimmed as at the bottom, and loading older stops.
func TestN92_FailedRoomKeepsInterim(t *testing.T) {
	lim := Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}
	for _, tc := range []struct {
		name string
		set  func(*Store)
	}{
		{"failed", func(s *Store) { s.SetFailed("v", true) }},
		{"untracked", func(s *Store) { s.SetTracked("v", false) }},
		{"direct", func(s *Store) { s.SetTracked("v", false); s.ClearCoverage("v") }},
		{"no history", func(s *Store) { s.SetHistory(false) }},
		{"no hi", func(s *Store) { s.SetView("v", 5, 0, false) }},
	} {
		s := middleStore(lim, 40, 5, 10)
		tc.set(s)
		rep := s.Evict()
		if !rep.ViewLimited || ids(s, "v") != span(33, 40) || s.CanLoadOlder("v") {
			t.Errorf("%s: %+v, v = %q", tc.name, rep, ids(s, "v"))
		}
	}
}

// N128 (the M2.4c spec review, P2): a message of the view part shown only
// by its winning log_id (its message_id in no segment, an edit in the
// cut) is kept by the middle trim but hides from the view until the gap
// loads again: the cut removes the only segment that showed it. Interim
// (a): accepted, as a known limit.
func TestN128_ViewPartShownByLogHidesUntilGapLoads(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}})
	s.SetTracked("v", true)
	s.Cover("v", 100, 140)
	s.SetView("v", 50, 105, false)
	fill(s, "v", 100, 119)
	s.ApplyMessage(msg(50, 120, "v")) // 50 edited at log 120, in the cut
	fill(s, "v", 121, 140)
	if _, rows := s.View("v"); !strings.HasPrefix(rowsString(rows), "older 50^ 100") {
		t.Fatalf("before: rows %s", rowsString(rows))
	}
	s.Evict()
	if m, ok := s.Message(50); !ok || m.Log != 120 {
		t.Fatalf("message 50: %+v %v", m, ok)
	}
	if _, rows := s.View("v"); strings.Contains(rowsString(rows), "50^") || !strings.Contains(rowsString(rows), "105 gap(") {
		t.Errorf("after: rows %s", rowsString(rows))
	}
	s.ApplyMessage(msg(50, 120, "v")) // the gap's page brings it back
	s.Cover("v", 106, 132)
	if _, rows := s.View("v"); !strings.HasPrefix(rowsString(rows), "older 50^ 100") {
		t.Errorf("gap loaded: rows %s", rowsString(rows))
	}
}

// N129 (the M2.4c spec review, P3): reading down through a middle trim's
// gap piles up messages below keep, which the count path never trims
// (only those above hi are cut): at RoomMessagesMax the two parts meet,
// nothing lies between them, and the interim rule drops the view. Interim
// (a): accepted, as B8 words it.
func TestN129_ReadingDownThroughGapFallsBackToInterim(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 4, RoomMessagesMax: 20}})
	s.SetTracked("v", true)
	s.Cover("v", 1, 21)
	s.Cover("v", 97, 100)
	s.SetView("v", 15, 21, false)
	fill(s, "v", 1, 21)
	fill(s, "v", 97, 100)
	rep := s.Evict()
	if got := ids(s, "v"); got != "97 98 99 100" {
		t.Errorf("v = %q", got)
	}
	if !rep.ViewLimited || s.CanLoadOlder("v") {
		t.Errorf("%+v, CanLoadOlder %v", rep, s.CanLoadOlder("v"))
	}
}
