package store

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// recount computes the accounted size of a store from scratch.
func recount(s *Store) int64 {
	var n int64
	for id, r := range s.rooms {
		n += roomCost + int64(len(id)) + 2*int64(len(r.rec))
		for _, u := range r.list {
			n += 2 * int64(len(u))
		}
		for _, ms := range r.mships {
			n += 2 * int64(len(ms.user)+32)
		}
	}
	for _, m := range s.msgs {
		n += msgSize(m)
	}
	for _, st := range s.reax {
		n += st.size()
		for _, set := range st.sets {
			n += set.size
		}
	}
	for _, g := range s.gone {
		n += movedSize(g)
	}
	for _, ss := range s.senders {
		for _, x := range ss.names {
			n += nameSize(x.name)
		}
	}
	return n
}

func ids(s *Store, room string) string {
	var out []string
	for _, m := range sortedMsgs(s, room) {
		out = append(out, m.ID.String())
	}
	return strings.Join(out, " ")
}

// fill adds messages first..last, one per log_id, to room.
func fill(s *Store, room string, first, last int) {
	for i := first; i <= last; i++ {
		s.ApplyMessage(msg(i, i, room))
	}
}

// §12 M0 [S-M9, V-S-6]: the store keeps a running byte total, and it always
// equals a recount, through applies, replacements, moves, trims, floors,
// resets, caps, and eviction.
func TestBytesAccounting(t *testing.T) {
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 3))
		recs := genLog(rng, 80)
		top := recs[len(recs)-1].log
		s := New(Config{History: true, Limits: Limits{
			RecordBytes: int64(2000 + rng.IntN(6000)), RoomMessages: 8, RoomMessagesKeep: 4,
			EvictKeep: 2, Rooms: 2, ReactionSets: 2, Members: 2, Moved: 3,
		}})
		for step := range 120 {
			room := []string{"a", "b", "c"}[rng.IntN(3)]
			switch rng.IntN(10) {
			case 0, 1, 2:
				r := recs[rng.IntN(len(recs))]
				r.apply(s, r.raw)
			case 3:
				s.Trim(room, 100+LogID(rng.IntN(int(top-99))))
			case 4:
				if f := 100 + LogID(rng.IntN(int(top-99))); s.RaiseFloor(room, f) {
					s.Trim(room, f)
				}
			case 5:
				s.ApplyRoomList(proto.RoomListResult{
					Joined:    []jsontext.Value{jsontext.Value(fmt.Sprintf(`{"room_id":"a","members":[{"user_id":"u1"},{"user_id":"u2"},{"user_id":"u%d"}]}`, step))},
					NotJoined: []jsontext.Value{jsontext.Value(`{"room_id":"b","title":"b"}`), jsontext.Value(fmt.Sprintf(`{"room_id":"x%d"}`, step))},
				})
			case 6:
				s.ApplyReactions(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"100","room_id":%q,"reactions":[{"from":{"user_id":"v%d"},"emojis":["x"]}]}`, top+LogID(step), room, rng.IntN(6))))
			case 7:
				s.SetView(room, 100+LogID(rng.IntN(int(top-99))), 0, rng.IntN(2) == 0)
				s.Evict()
			case 8:
				if rng.IntN(4) == 0 {
					s.ResetRoom(room)
				} else {
					s.Cover(room, 100, 100+LogID(rng.IntN(int(top-99))))
				}
			case 9:
				if rng.IntN(8) == 0 {
					s.ForgetUser([]string{"a", "u1", "v2"}[rng.IntN(3)])
				}
			}
			if got, want := s.Bytes(), recount(s); got != want {
				t.Fatalf("seed %d step %d: Bytes() = %d, recount = %d", seed, step, got, want)
			}
		}
	}
}

// §12 M0 [S-M9, V-S-6]: I1 holds through eviction, with the segment
// property's log and steps.
func TestEvictKeepsI1(t *testing.T) {
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 4))
		recs := genLog(rng, 60)
		top := recs[len(recs)-1].log
		s := New(Config{History: true, Limits: Limits{
			RecordBytes: int64(1000 + rng.IntN(4000)), RoomMessages: 6, RoomMessagesKeep: 3, EvictKeep: 2,
		}})
		for range 40 {
			room := []string{"a", "b"}[rng.IntN(2)]
			switch rng.IntN(4) {
			case 0:
				r := recs[rng.IntN(len(recs))]
				r.apply(s, r.raw)
			case 1, 2:
				lo := 100 + LogID(rng.IntN(int(top-99)))
				hi := lo + LogID(rng.IntN(15))
				for _, r := range recs {
					if r.log >= lo && r.log <= hi && inRoom(r, room) {
						r.apply(s, r.raw)
					}
				}
				s.Cover(room, lo, hi)
			case 3:
				s.SetView(room, 100+LogID(rng.IntN(int(top-99))), 0, rng.IntN(2) == 0)
			}
			s.Evict()
			checkI1(t, s, recs, "a")
			checkI1(t, s, recs, "b")
		}
	}
}

// §12 M0 [S-M9, V-S-6]: past the byte budget, eviction follows the order of
// docs/DESIGN.md §4.6 and stops once under it.
func TestEvictOrder(t *testing.T) {
	setup := func(budget int64) *Store {
		s := New(Config{Limits: Limits{RecordBytes: budget, EvictKeep: 2}})
		s.ApplyRoomList(proto.RoomListResult{
			Joined:    []jsontext.Value{jsontext.Value(`{"room_id":"a"}`), jsontext.Value(`{"room_id":"b"}`), jsontext.Value(`{"room_id":"v"}`)},
			NotJoined: []jsontext.Value{jsontext.Value(`{"room_id":"n","title":"` + strings.Repeat("x", 500) + `"}`)},
		})
		fill(s, "b", 1, 5)
		fill(s, "a", 11, 15)
		fill(s, "v", 21, 25)
		s.SetView("b", 0, 0, true) // b viewed first, then a: b is least recent
		s.SetView("a", 0, 0, true)
		s.SetView("v", 23, 0, false)
		return s
	}
	full := setup(1 << 30).Bytes()
	msgCost := msgSize(&Message{Raw: msg(1, 1, "a")})

	// Just over: step 1 trims only b, the least recently viewed.
	s := setup(full - 1)
	rep := s.Evict()
	if fmt.Sprint(rep.Trimmed) != "[b]" || len(rep.Dropped) != 0 || rep.ViewLimited {
		t.Errorf("report %+v", rep)
	}
	if ids(s, "b") != "4 5" || ids(s, "a") != "11 12 13 14 15" {
		t.Errorf("b = %q, a = %q", ids(s, "b"), ids(s, "a"))
	}

	// Over by more than b and a give: step 2 drops n's record, not a joined one.
	s = setup(full - 7*msgCost)
	rep = s.Evict()
	if fmt.Sprint(rep.Trimmed) != "[a b]" || fmt.Sprint(rep.Dropped) != "[n]" || rep.ViewLimited {
		t.Errorf("report %+v", rep)
	}
	if _, ok := s.Room("n"); ok {
		t.Error("an empty room that is not joined stays")
	}
	if _, ok := s.Room("a"); !ok {
		t.Error("a joined room went")
	}
	if !s.CanLoadOlder("v") {
		t.Error("v limited before step 3")
	}

	// Far over: step 3 trims the room in view to keep, and loading older
	// stops; still over, to its newest EvictKeep, as at the bottom (N92).
	s = setup(1)
	rep = s.Evict()
	if !rep.ViewLimited || ids(s, "v") != "24 25" {
		t.Errorf("report %+v, v = %q", rep, ids(s, "v"))
	}
	if s.CanLoadOlder("v") {
		t.Error("CanLoadOlder after step 3")
	}
	s.SetView("a", 0, 0, true)
	s.SetView("v", 23, 0, false)
	if !s.CanLoadOlder("v") {
		t.Error("coming back into view does not allow loading older")
	}

	// At the bottom with no keep, step 3 leaves the newest EvictKeep.
	s = setup(1)
	s.SetView("v", 0, 0, true)
	if rep := s.Evict(); !rep.ViewLimited || ids(s, "v") != "24 25" {
		t.Errorf("at the bottom: report %+v, v = %q", rep, ids(s, "v"))
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}

	// Under the budget, nothing happens.
	s = setup(full)
	if rep := s.Evict(); len(rep.Trimmed)+len(rep.Dropped) != 0 || rep.ViewLimited {
		t.Errorf("under budget: %+v", rep)
	}
}

// Eviction never cuts a tip above its checkpoint C: the position recovery
// resumes from stays, and records above C stay.
func TestEvictKeepsCheckpoint(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RecordBytes: 1, EvictKeep: 2}})
	s.SetTracked("r", true)
	fill(s, "r", 1, 10)
	s.Cover("r", 1, 6)
	s.Evict()
	if got := fmt.Sprint(s.Segments("r")); got != "[{7 6}]" {
		t.Errorf("segments %s, want the empty tip at C = 6", got)
	}
	if ids(s, "r") != "7 8 9 10" {
		t.Errorf("messages %q", ids(s, "r"))
	}
	if s.Mode("r") != Covered {
		t.Errorf("mode %v", s.Mode("r"))
	}
}

// docs/DESIGN.md §4.6: past RoomMessages a room is trimmed to
// RoomMessagesKeep when its pane is at the bottom or not in view; scrolled
// back, it keeps what was loaded, and loading older stops at RoomMessagesMax.
func TestRoomMessageCountLimit(t *testing.T) {
	lim := Limits{RoomMessages: 10, RoomMessagesKeep: 5, RoomMessagesMax: 20}
	s := New(Config{Limits: lim})
	fill(s, "r", 1, 11)
	if rep := s.Evict(); fmt.Sprint(rep.Trimmed) != "[r]" || ids(s, "r") != "7 8 9 10 11" {
		t.Errorf("not in view: %+v, %q", rep, ids(s, "r"))
	}

	s = New(Config{Limits: lim})
	s.SetView("r", 1, 0, false)
	fill(s, "r", 1, 20)
	s.Evict()
	if n := len(s.homed["r"]); n != 20 {
		t.Errorf("scrolled back: %d messages", n)
	}
	if s.CanLoadOlder("r") {
		t.Error("CanLoadOlder at RoomMessagesMax")
	}
	s.SetView("r", 16, 0, true) // back at the bottom
	s.Evict()
	if ids(s, "r") != "16 17 18 19 20" {
		t.Errorf("at the bottom: %q", ids(s, "r"))
	}
	if !s.CanLoadOlder("r") {
		t.Error("CanLoadOlder after the trim")
	}
}

// docs/DESIGN.md §4.6: past Rooms rooms, those that are not joined go
// entirely, messages too, least recently viewed first; joined rooms and the
// room in view stay.
func TestRoomRecordLimit(t *testing.T) {
	s := New(Config{Limits: Limits{Rooms: 2}})
	room := func(id string) jsontext.Value { return jsontext.Value(`{"room_id":"` + id + `"}`) }
	s.ApplyRoomList(proto.RoomListResult{
		Joined:    []jsontext.Value{room("j1"), room("j2")},
		NotJoined: []jsontext.Value{room("n1"), room("n2"), room("n3")},
	})
	fill(s, "n1", 1, 1)
	s.SetView("n2", 0, 0, true)
	s.SetView("n3", 0, 0, true) // in view: stays
	rep := s.Evict()
	if fmt.Sprint(rep.Dropped) != "[n1 n2]" {
		t.Errorf("dropped %v", rep.Dropped)
	}
	if _, ok := s.Room("n1"); ok || len(s.homed["n1"]) != 0 {
		t.Error("n1 stays")
	}
	for _, id := range []string{"j1", "j2", "n3"} {
		if info, _ := s.Room(id); info.Record == nil {
			t.Errorf("%s lost its record", id)
		}
	}
	// room_update left: the room is no longer joined.
	s.ApplyRoomUpdate(proto.RoomUpdate{Left: []jsontext.Value{room("j1")}})
	s.ClearView()
	if rep := s.Evict(); fmt.Sprint(rep.Dropped) != "[j1]" {
		t.Errorf("after leaving: dropped %v", rep.Dropped)
	}
}

// N37: past Limits.ReactionSets, further users' sets are counted but not
// kept; a kept user's set still updates.
func TestN37_ReactionSetsPastLimitCountedNotKept(t *testing.T) {
	s := New(Config{Limits: Limits{ReactionSets: 2}})
	set := func(lg int, user, emoji string) bool {
		return s.ApplyReactions(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":%q},"emojis":[%q]}]}`, lg, user, emoji)))
	}
	set(2, "a", "x")
	set(3, "b", "x")
	if !set(4, "c", "x") || !set(5, "d", "y") {
		t.Error("a counted set is no change")
	}
	if set(6, "c", "z") {
		t.Error("a user counted twice")
	}
	set(7, "a", "y")
	got := ""
	for _, r := range s.Reactions(1) {
		got += fmt.Sprintf("%s:%v ", r.Emoji, r.UserIDs)
	}
	if got != "x:[b] y:[a] " || s.ReactionsNotKept(1) != 2 {
		t.Errorf("totals %q, not kept %d", got, s.ReactionsNotKept(1))
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// N37: a members list past Limits.Members is cut, keeping the first, and
// counts what it had when the frame gave no member_count. Memberships of
// further users are not kept.
func TestN37_MemberListCut(t *testing.T) {
	s := New(Config{Limits: Limits{Members: 2}})
	// Duplicates and invalid entries are not counted.
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"a"},{"user_id":"b"},{"user_id":"c"},{"user_id":"c"},{"user_id":""},{"user_id":"d"}]}`), FromFrame)
	ms, _ := s.Members("r")
	if info, _ := s.Room("r"); len(ms) != 2 || ms[0].UserID != "a" || ms[1].UserID != "b" || info.MemberCount != 4 {
		t.Errorf("members %v, count %d", ms, info.MemberCount)
	}
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"a"},{"user_id":"b"},{"user_id":"c"}],"member_count":900}`), FromFrame)
	if info, _ := s.Room("r"); info.MemberCount != 900 {
		t.Errorf("server count %d", info.MemberCount)
	}
	for i, u := range []string{"x", "y", "z"} {
		s.ApplyMembership(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","room_id":"q","members":[{"user":{"user_id":%q},"joined":true}]}`, i+1, u)))
	}
	if ms, _ := s.Members("q"); len(ms) != 2 {
		t.Errorf("memberships kept %v", ms)
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// Past Limits.Moved, the oldest remembered moved messages are forgotten.
func TestMovedRememberedBounded(t *testing.T) {
	s := New(Config{Limits: Limits{Moved: 2}})
	for i := 1; i <= 4; i++ {
		s.ApplyMessage(msg(i, i, "a"))
		s.ApplyMessage(jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"b","prev_room_id":"a"}`, i, 10+i)))
	}
	s.Trim("b", 100)
	if len(s.gone) != 4 {
		t.Fatalf("remembered %d", len(s.gone))
	}
	s.Evict()
	var kept []LogID
	for id := range s.gone {
		kept = append(kept, id)
	}
	slices.Sort(kept)
	if fmt.Sprint(kept) != "[3 4]" {
		t.Errorf("kept %v", kept)
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// The defaults are those of docs/DESIGN.md §4.6, and a partial Limits fills in.
func TestLimitsDefaults(t *testing.T) {
	l := Limits{RoomMessages: 10}.WithDefaults()
	if l.RecordBytes != 128<<20 || l.RoomMessagesKeep != 10 || l.RoomMessagesMax != 50000 || l.Rooms != 5000 || l.ReactionSets != 1000 || l.Members != 10000 || l.EvictKeep != 200 {
		t.Errorf("%+v", l)
	}
}

// A failed room's checkpoint does not move (docs/DESIGN.md §6.5): eviction
// keeps C and drops the old messages above it, which lie in no segment.
func TestEvictFailedRoomAboveCheckpoint(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 5}})
	s.SetTracked("r", true)
	fill(s, "r", 1, 30)
	s.Cover("r", 1, 5)
	s.SetFailed("r", true)
	if rep := s.Evict(); fmt.Sprint(rep.Trimmed) != "[r]" {
		t.Errorf("report %+v", rep)
	}
	if got := fmt.Sprint(s.Segments("r")); got != "[{6 5}]" {
		t.Errorf("segments %s, want the empty tip at C = 5", got)
	}
	if ids(s, "r") != "26 27 28 29 30" {
		t.Errorf("messages %q", ids(s, "r"))
	}
	if _, rows := s.View("r"); rowsString(rows) != "older failure(5) 26 27 28 29 30" {
		t.Errorf("rows %q", rowsString(rows))
	}
}

// Trimming only segments (no message to drop) is still reported.
func TestEvictReportsSegmentOnlyTrim(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RecordBytes: 1}})
	s.SetTracked("v", true)
	s.Cover("v", 100, 200)
	s.Cover("v", 300, 400)
	s.SetView("v", 350, 0, false)
	if rep := s.Evict(); !rep.ViewLimited || fmt.Sprint(s.Segments("v")) != "[{350 400}]" {
		t.Errorf("report %+v, segments %v", rep, s.Segments("v"))
	}
}

// N38: what cannot be evicted without breaking I1 is reported, and a stuck
// store does not repeat the work until it grows.
func TestN38_OverBudgetReported(t *testing.T) {
	s := New(Config{Limits: Limits{RecordBytes: 1000}})
	for i := range 10 {
		s.ApplyRoomList(proto.RoomListResult{Joined: []jsontext.Value{jsontext.Value(fmt.Sprintf(`{"room_id":"j%d","title":"%s"}`, i, strings.Repeat("x", 100)))}})
	}
	if rep := s.Evict(); !rep.Over || len(rep.Dropped) != 0 {
		t.Errorf("report %+v", rep)
	}
	if s.stuck == 0 {
		t.Error("not marked stuck")
	}
	if rep := s.Evict(); !rep.Over {
		t.Errorf("second pass %+v", rep)
	}
}

// Step 4: reaction sets of messages not loaded go only outside segments;
// then direct-mode rooms not in view lose their scrollback.
func TestEvictStep4(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RecordBytes: 1}})
	s.SetJoined("d", true)
	s.SetTracked("c", true)
	s.Cover("c", 10, 20)
	fill(s, "d", 1, 3)
	for _, l := range []int{15, 25} { // message 9 is not loaded
		s.ApplyReactions(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"9","room_id":"c","reactions":[{"from":{"user_id":"u%d"},"emojis":["x"]}]}`, l, l)))
	}
	rep := s.Evict()
	if st := s.reax[9]; st == nil || len(st.sets) != 1 || st.sets["u15"].log != 15 {
		t.Errorf("sets %+v", s.reax[9])
	}
	if len(s.homed["d"]) != 0 || !slices.Contains(rep.Trimmed, "d") {
		t.Errorf("direct room kept %q; %+v", ids(s, "d"), rep)
	}
	if _, ok := s.Room("d"); !ok {
		t.Error("a joined direct room went")
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// N37: past Limits.Moved, a forgotten moved message can come back in the
// room it left from a stale page, and goes when its newer record is loaded.
func TestN37_ForgottenMoveCanGhost(t *testing.T) {
	s := New(Config{Limits: Limits{Moved: 1}})
	move := jsontext.Value(`{"message_id":"1","log_id":"30","room_id":"b","prev_room_id":"a"}`)
	s.ApplyMessage(msg(1, 1, "a"))
	s.ApplyMessage(move)
	s.ApplyMessage(msg(2, 2, "a"))
	s.ApplyMessage(jsontext.Value(`{"message_id":"2","log_id":"31","room_id":"b","prev_room_id":"a"}`))
	s.Trim("b", 100)
	s.Evict() // Moved 1: message 1, the older, is forgotten
	if _, ok := s.gone[1]; ok {
		t.Fatal("message 1 still remembered")
	}
	s.ApplyMessage(msg(1, 1, "a")) // a stale page of a
	s.ApplyMessage(msg(2, 2, "a"))
	if ids(s, "a") != "1" {
		t.Errorf("a shows %q, want the ghost 1 only", ids(s, "a"))
	}
	s.ApplyMessage(move)
	if ids(s, "a") != "" {
		t.Errorf("ghost stays: %q", ids(s, "a"))
	}
}

// A dropped room loses its floor (N37); the next frame with a bound raises
// it again and reports it, so the session trims (N5).
func TestDroppedRoomFloorComesBack(t *testing.T) {
	s := New(Config{Limits: Limits{Rooms: 1}})
	s.ApplyRoomList(proto.RoomListResult{
		Joined:    []jsontext.Value{jsontext.Value(`{"room_id":"j"}`)},
		NotJoined: []jsontext.Value{jsontext.Value(`{"room_id":"n","latest_log_id":"900","history_log_id":"850"}`)},
	})
	s.FloorsRaised()
	if rep := s.Evict(); fmt.Sprint(rep.Dropped) != "[n]" {
		t.Fatalf("report %+v", rep)
	}
	s.ApplyRoomList(proto.RoomListResult{NotJoined: []jsontext.Value{jsontext.Value(`{"room_id":"n","latest_log_id":"900","history_log_id":"850"}`)}})
	if info, _ := s.Room("n"); info.Floor != 850 || fmt.Sprint(s.FloorsRaised()) != "[n]" {
		t.Errorf("floor %d", info.Floor)
	}
}

// A dropped record keeps its log_id: an older record stays out, the same
// one comes back.
func TestDroppedRecordOlderStaysOut(t *testing.T) {
	s := New(Config{Limits: Limits{RecordBytes: 1}})
	s.SetTracked("v", true) // keeps the room
	s.SetTracked("v", false)
	s.Cover("v", 1, 1)
	s.ApplyRoom(jsontext.Value(`{"room_id":"v","log_id":"500","title":"new"}`), FromHistory)
	s.Evict()
	if info, _ := s.Room("v"); info.Record != nil {
		t.Fatalf("record kept: %s", info.Record)
	}
	if s.ApplyRoom(jsontext.Value(`{"room_id":"v","log_id":"300","title":"old"}`), FromHistory) {
		t.Error("an older record came back")
	}
	if !s.ApplyRoom(jsontext.Value(`{"room_id":"v","log_id":"500","title":"new"}`), FromHistory) {
		t.Error("the same record does not come back")
	}
}

// N39: a room in both joined and left of one room_list result is joined:
// joined is the current state.
func TestN39_JoinedWinsOverLeftInRoomList(t *testing.T) {
	s := New(Config{})
	r := jsontext.Value(`{"room_id":"r"}`)
	s.ApplyRoomList(proto.RoomListResult{Joined: []jsontext.Value{r}, Left: []jsontext.Value{r}})
	if !s.rooms["r"].joined {
		t.Error("not joined")
	}
}

// N37: a user counted while the message was full, and kept later, is no
// longer counted; an empty set is not counted.
func TestN37_ReactionCountedThenKept(t *testing.T) {
	s := New(Config{Limits: Limits{ReactionSets: 1}})
	set := func(lg int, user, emojis string) {
		s.ApplyReactions(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":%q},"emojis":[%s]}]}`, lg, user, emojis)))
	}
	set(2, "a", `"x"`)
	set(3, "b", `"x"`)
	set(4, "c", ``)
	if n := s.ReactionsNotKept(1); n != 1 {
		t.Errorf("not kept %d", n)
	}
	s.Trim("r", 3) // a's set goes
	set(3, "b", `"x"`)
	if n := s.ReactionsNotKept(1); n != 0 || len(s.reax[1].sets) != 1 {
		t.Errorf("not kept %d, sets %v", n, s.reax[1].sets)
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

func TestNegativeLimitsTakeDefaults(t *testing.T) {
	l := Limits{RecordBytes: -1, EvictKeep: -5, Moved: -1, RoomMessagesKeep: -1}.WithDefaults()
	d := DefaultLimits()
	if l != d {
		t.Errorf("%+v", l)
	}
	New(Config{Limits: Limits{Moved: -1}}).Evict() // no panic
}

// While a failed room's retry runs, its forward-fill pages lie above C and
// are not covered until it completes (docs/DESIGN.md §6.4): eviction must
// not drop them, or the completing Cover would claim them (I1).
func TestEvictKeepsForwardFillOfRetry(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 5, RecordBytes: 1}})
	s.SetTracked("r", true)
	s.Cover("r", 1, 5)
	s.SetFailed("r", true)
	s.SetRecovering("r", true)
	var recs []record
	for i := 6; i <= 30; i++ { // pages of the fill, and a reaction set of a message not loaded
		recs = append(recs, record{log: LogID(i), rooms: []string{"r"}, msgID: LogID(i), raw: msg(i, i, "r"), apply: (*Store).ApplyMessage})
	}
	recs = append(recs, record{log: 31, rooms: []string{"r"}, msgID: 2, user: "u", apply: (*Store).ApplyReactions,
		raw: jsontext.Value(`{"log_id":"31","message_id":"2","room_id":"r","reactions":[{"from":{"user_id":"u"},"emojis":["x"]}]}`)})
	for _, r := range recs {
		r.apply(s, r.raw)
		s.Evict()
	}
	s.SetRecovering("r", false)
	s.SetFailed("r", false)
	s.Cover("r", 6, 31)
	checkI1(t, s, recs, "r")
}

// A stuck store (N38) starts its passes again only for a view that may
// free more: scrolling further back keeps more and does not (found by the
// M2.2d3 spec review).
func TestN38_ScrollBackKeepsStuck(t *testing.T) {
	s := New(Config{Limits: Limits{RecordBytes: 1000}})
	for i := range 10 {
		s.ApplyRoomList(proto.RoomListResult{Joined: []jsontext.Value{jsontext.Value(fmt.Sprintf(`{"room_id":"j%d","title":"%s"}`, i, strings.Repeat("x", 100)))}})
	}
	s.SetView("v", 500, 0, false)
	s.Evict()
	if s.stuck == 0 {
		t.Fatal("not stuck")
	}
	for _, tc := range []struct {
		keep   LogID
		bottom bool
		reset  bool
	}{
		{400, false, false}, // further back
		{0, false, false},   // keep all
		{300, false, true},  // from keep all
		{350, false, true},  // forward
		{350, true, true},   // the bottom
		{0, true, false},
		{200, false, true}, // away from the bottom
	} {
		s.stuck = 1
		s.SetView("v", tc.keep, 0, tc.bottom)
		if got := s.stuck == 0; got != tc.reset {
			t.Errorf("keep %d bottom %v: reset %v", tc.keep, tc.bottom, got)
		}
	}
	s.stuck = 1
	s.SetView("w", 200, 0, false)
	if s.stuck != 0 {
		t.Error("another room did not reset")
	}
}

// N92: a pane left scrolled back does not grow its room without bound.
// Past RoomMessagesMax it is trimmed as at the bottom, to RoomMessagesKeep;
// under it, the room keeps what the view needs.
func TestN92_ScrolledBackCountBound(t *testing.T) {
	s := New(Config{Limits: Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}})
	s.SetView("v", 1, 0, false)
	fill(s, "v", 1, 20)
	if rep := s.Evict(); len(rep.Trimmed) != 0 || len(s.homed["v"]) != 20 {
		t.Fatalf("at RoomMessagesMax: %+v, %d kept", rep, len(s.homed["v"]))
	}
	fill(s, "v", 21, 21)
	rep := s.Evict()
	if !rep.ViewLimited || ids(s, "v") != "14 15 16 17 18 19 20 21" {
		t.Errorf("past RoomMessagesMax: %+v, v = %q", rep, ids(s, "v"))
	}
	if s.CanLoadOlder("v") {
		t.Error("loading older after the trim")
	}
}

// N92: scrolled back with keep 0 (all), a store over its byte budget after
// the other steps trims the room in view as at the bottom.
func TestN92_ScrolledBackByteBound(t *testing.T) {
	s := New(Config{Limits: Limits{RecordBytes: 1, EvictKeep: 3}})
	fill(s, "v", 1, 10)
	s.SetView("v", 0, 0, false)
	rep := s.Evict()
	if !rep.ViewLimited || ids(s, "v") != "8 9 10" {
		t.Errorf("%+v, v = %q", rep, ids(s, "v"))
	}
}

// N92: the room in view goes last: direct-mode scrollback of rooms not in
// view is freed first (found by the re-check of the M2.2d3 fixes).
func TestN92_ScrolledBackTrimmedLast(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{EvictKeep: 3}})
	s.SetTracked("v", true)
	s.Cover("v", 1, 10)
	fill(s, "v", 1, 10)
	s.SetJoined("d", true)
	b0 := s.Bytes()
	fill(s, "d", 100, 140)
	per := (s.Bytes() - b0) / 41
	// Step 1 leaves d its newest 3; the budget's 9/10 lies between that and
	// d without them, so only step 4 frees enough.
	after1 := s.Bytes() - 38*per
	s.lim.RecordBytes = (after1 - 3*per/2) * 10 / 9
	s.SetView("v", 0, 0, false)
	rep := s.Evict()
	if rep.ViewLimited || ids(s, "v") != "1 2 3 4 5 6 7 8 9 10" || len(s.homed["d"]) != 0 {
		t.Errorf("%+v; v = %q, d holds %d", rep, ids(s, "v"), len(s.homed["d"]))
	}
}

// N37: one user's set keeps its first Limits.ReactionEmojis distinct
// emojis, in the order given; the rest are dropped with a log line, and
// a duplicate of a kept emoji past the cap is no drop. The default is
// 256.
func TestN37_ReactionEmojisPastLimitDropped(t *testing.T) {
	if got := DefaultLimits().ReactionEmojis; got != 256 {
		t.Errorf("default %d, want 256", got)
	}
	var buf bytes.Buffer
	s := New(Config{Limits: Limits{ReactionSets: 10, ReactionEmojis: 3}, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	if !s.ApplyReactions(jsontext.Value(`{"log_id":"2","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["x","y","x","z","w","v","y"]}]}`)) {
		t.Fatal("no change")
	}
	got := ""
	for _, r := range s.Reactions(1) {
		got += r.Emoji
	}
	if got != "xyz" {
		t.Errorf("kept %q, want xyz", got)
	}
	if n := strings.Count(buf.String(), "record dropped"); n != 1 {
		t.Errorf("%d drop lines, want 1:\n%s", n, buf.String())
	}
	checkKeptSetSize(t, s)
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// checkKeptSetSize checks that user a's set on message 1 (from
// {"user_id":"a"}, room r) is charged for its kept forms only: recount
// adds set.size, so it alone cannot tell.
func checkKeptSetSize(t *testing.T, s *Store) {
	t.Helper()
	set := s.reax[1].sets["a"]
	want := 2 * int64(len(`{"user_id":"a"}`)+len("r")+32)
	for _, f := range set.forms {
		want += 2 * int64(len(f)+3)
	}
	if set.size != want {
		t.Errorf("set size %d, want %d for forms %q", set.size, want, set.forms)
	}
}

// N37: a set of exactly the cap, and one of duplicates only, cut nothing
// (no log line); a distinct emoji past the cap cuts, even after duplicates.
func TestN37_ReactionEmojisCutOnlyPastCap(t *testing.T) {
	for name, tc := range map[string]struct {
		emojis  string
		kept    string
		dropped int
	}{
		"exactly the cap":            {`"a","b","c"`, "abc", 0},
		"duplicates only":            {`"a","a","a","a","a","a"`, "a", 0},
		"dup of kept past cap":       {`"a","b","c","a","c"`, "abc", 0},
		"new one past cap":           {`"a","b","c","a","d"`, "abc", 1},
		"FE0F form of kept past cap": {`"a","b","\u2764","\u2764\ufe0f"`, "ab\u2764", 0},
		"lone FE0F past cap":         {`"a","b","c","\ufe0f"`, "abc", 0},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			s := New(Config{Limits: Limits{ReactionEmojis: 3}, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
			s.ApplyReactions(jsontext.Value(`{"log_id":"2","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":[` + tc.emojis + `]}]}`))
			got := ""
			for _, r := range s.Reactions(1) {
				got += r.Emoji
			}
			if got != tc.kept {
				t.Errorf("kept %q, want %q", got, tc.kept)
			}
			if n := strings.Count(buf.String(), "record dropped"); n != tc.dropped {
				t.Errorf("%d drop lines, want %d", n, tc.dropped)
			}
			checkKeptSetSize(t, s)
			if got, want := s.Bytes(), recount(s); got != want {
				t.Errorf("Bytes() = %d, recount = %d", got, want)
			}
		})
	}
}

// N37: the dedupe's work is counted in steps, not time. Each non-empty
// emoji goes through exactly one map lookup (keySet.has counts one step
// per lookup), so the step count is exact: a dedupe that skipped has, for
// a scan of the kept keys, counts too few. With the limit at n, all
// 200,000 distinct emojis are looked up; at 256, the 257th lookup finds a
// new emoji past the cap and ends the pass.
func TestN37_ReactionEmojiDedupeLinear(t *testing.T) {
	const n = 200000
	distinct := make([]string, n)
	same := make([]string, n)
	for i := range n {
		distinct[i] = fmt.Sprintf("e%d", i)
		same[i] = "x"
	}
	for _, tc := range []struct {
		name  string
		in    []string
		limit int
		kept  int
		steps int
	}{
		{"distinct, all kept", distinct, n, n, n},
		{"distinct, cut at 256", distinct, 256, 256, 257},
		{"one emoji", same, 256, 1, n},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := 0
			keys, _, _ := dedupeEmojis(tc.in, tc.limit, func() { steps++ })
			if steps != tc.steps {
				t.Errorf("%d steps for %d emojis, want %d", steps, len(tc.in), tc.steps)
			}
			if len(keys) != tc.kept {
				t.Errorf("%d kept, want %d", len(keys), tc.kept)
			}
		})
	}
}

// N37: a lookup in the kept keys counts one step however many keys are
// kept, so TestN37_ReactionEmojiDedupeLinear counts lookups.
func TestN37_ReactionEmojiKeySetLookupOneStep(t *testing.T) {
	steps := 0
	ks := keySet{m: map[string]struct{}{}, step: func() { steps++ }}
	for i := range 1000 {
		ks.m[fmt.Sprintf("e%d", i)] = struct{}{}
	}
	if !ks.has("e999") || ks.has("absent") || steps != 2 {
		t.Errorf("%d steps for 2 lookups among 1000 keys, want 2", steps)
	}
}

// N37: a set cut at the cap replaces a full one of the same user, and the
// reverse: each is charged for its kept forms, and Bytes() matches a
// recount after each record.
func TestN37_ReactionEmojisCutSetReplaces(t *testing.T) {
	small := `"a"`
	over := `"a","b","c","d","e"`
	for name, order := range map[string][2]string{
		"full then cut": {small, over},
		"cut then full": {over, small},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(Config{Limits: Limits{ReactionEmojis: 3}})
			for i, emojis := range order {
				s.ApplyReactions(jsontext.Value(fmt.Sprintf(`{"log_id":"%d","message_id":"1","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":[%s]}]}`, i+2, emojis)))
				checkKeptSetSize(t, s)
				if got, want := s.Bytes(), recount(s); got != want {
					t.Errorf("record %d: Bytes() = %d, recount = %d", i+2, got, want)
				}
			}
			want := "a"
			if order[1] == over {
				want = "abc"
			}
			got := ""
			for _, r := range s.Reactions(1) {
				got += r.Emoji
			}
			if got != want {
				t.Errorf("kept %q, want %q", got, want)
			}
		})
	}
}

// Evict says which dropped rooms were joined with no row, since the
// store no longer says it afterwards; a room not joined is not among them.
func TestEvictReportsDroppedRowlessRooms(t *testing.T) {
	s := New(Config{Limits: Limits{Rooms: 1}})
	s.room("b") // held, not joined
	for i := range 20 {
		id := fmt.Sprintf("r%02d", i)
		s.SetJoined(id, true)
		s.SetRowless(id, true)
	}
	rep := s.Evict()
	if !slices.Contains(rep.Dropped, "b") {
		t.Fatalf("b not dropped: %v", rep.Dropped)
	}
	if len(rep.DroppedRowless) == 0 || slices.Contains(rep.DroppedRowless, "b") {
		t.Errorf("DroppedRowless %v, want joined rooms with no row only", rep.DroppedRowless)
	}
	for _, id := range rep.DroppedRowless {
		if !slices.Contains(rep.Dropped, id) {
			t.Errorf("%s reported but not dropped", id)
		}
	}
}
