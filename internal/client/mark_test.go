package client

import (
	"log/slog"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
)

// markEvents collects the Unread and Marked events so far, in order.
func markEvents(h *harness) (reads map[string]Unread, marks []Marked, order []string) {
	reads = map[string]Unread{}
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				switch e := e.(type) {
				case Unread:
					e.Reset = false
					e.Epoch = 0 // TestN3_* check it
					reads[e.RoomID] = e
					order = append(order, "unread "+e.RoomID)
				case Marked:
					marks = append(marks, e)
					order = append(order, "marked")
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return reads, marks, order
		}
	}
}

// Slice M2.4b, B5 (DESIGN §4.5, "Marking read on purpose"): MarkRead
// moves a room's R to the newest message the session holds, clears its
// counts and N99's edited mentions, and answers with Marked after the
// room's Unread; asked again with nothing unread, it changes nothing and
// Marked names no room. A message that comes after counts as unread.
func TestMarkReadRoom(t *testing.T) {
	var buf lockedBuf
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(c *Config) { c.ReadLog = slog.New(slog.NewJSONHandler(&buf, nil)) })
		for _, id := range []string{"110", "120", "130"} {
			c.Notify("message", from(id, "a", "bob"))
		}
		markEvents(h)
		h.read("ada", "a", 120)
		c.Notify("message", edit("110", "140", "a", "bob", "ada"))
		c.Notify("message", from("150", "a", "carol", "ada"))
		if reads, _, _ := markEvents(h); reads["a"] != (Unread{RoomID: "a", R: 120, Count: 3, Mentions: 2, Edited: 110, EditedMentions: 1}) {
			t.Fatalf("before: %+v", reads["a"])
		}

		h.mark(MarkAsk{ID: 7, Room: "a"})
		reads, marks, order := markEvents(h)
		if reads["a"] != (Unread{RoomID: "a", R: 150}) {
			t.Errorf("marked: %+v, want R at the newest and nothing unread", reads["a"])
		}
		if len(marks) != 1 || marks[0].ID != 7 || !maps.Equal(marks[0].Rooms, map[string]store.LogID{"a": 150}) {
			t.Errorf("Marked %+v", marks)
		}
		if len(order) != 2 || order[1] != "marked" {
			t.Errorf("order %q, want the Unread before Marked", order)
		}
		if find(buf.lines(t), "r-read", map[string]any{"room": "a", "why": "mark", "to": float64(150)}) == nil {
			t.Errorf("no r-read line with why mark:\n%s", buf.b.String())
		}

		h.mark(MarkAsk{ID: 8, Room: "a"})
		reads, marks, _ = markEvents(h)
		if len(reads) != 0 || len(marks) != 1 || marks[0].ID != 8 || len(marks[0].Rooms) != 0 {
			t.Errorf("nothing unread: %+v %+v", reads, marks)
		}

		c.Notify("message", from("160", "a", "bob"))
		if reads, _, _ := markEvents(h); reads["a"] != (Unread{RoomID: "a", R: 150, Count: 1}) {
			t.Errorf("after: %+v, want the new message unread", reads["a"])
		}
	})
}

// Slice M2.4b, B6: marking every room marks each room whose R the session
// holds (a direct thread among them), counts only those it changed, and
// never moves R back (a room whose R is its head, above its newest
// message). A room with no R yet, and an ask with no room, mark nothing.
func TestMarkReadAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T"}]}`)
		c.Notify("message", from("110", "t1", "bob", "ada"))
		c.Notify("message", from("120", "a", "bob"))
		if reads, _, _ := markEvents(h); reads["t1"].Count != 1 || reads["a"].Count != 1 {
			t.Fatalf("before: %+v", reads)
		}
		h.mark(MarkAsk{})
		h.mark(MarkAsk{ID: 1, All: true})
		reads, marks, _ := markEvents(h)
		if reads["a"] != (Unread{RoomID: "a", R: 120}) || reads["t1"] != (Unread{RoomID: "t1", R: 110}) {
			t.Errorf("marked: %+v", reads)
		}
		if len(marks) != 1 || !maps.Equal(marks[0].Rooms, map[string]store.LogID{"a": 120, "t1": 110}) {
			t.Errorf("Marked %+v", marks)
		}
		h.mark(MarkAsk{ID: 2, All: true})
		if _, marks, _ := markEvents(h); len(marks) != 1 || len(marks[0].Rooms) != 0 {
			t.Errorf("again: %+v", marks)
		}
		h.mark(MarkAsk{ID: 3, Room: "nope"})
		if _, marks, _ := markEvents(h); len(marks) != 1 || len(marks[0].Rooms) != 0 {
			t.Errorf("a room with no R: %+v", marks)
		}
	})
}

// B5: a room whose R is above the newest message it holds (its head, at
// the first recovery) is not moved back, and has nothing to mark.
func TestMarkReadNeverMovesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100(t, nil)
		markEvents(h)
		h.mark(MarkAsk{ID: 1, Room: "a"})
		reads, marks, _ := markEvents(h)
		if len(reads) != 0 || len(marks) != 1 || len(marks[0].Rooms) != 0 {
			t.Errorf("%+v %+v", reads, marks)
		}
	})
}

// Slice M2.4b, B12: MarkRead reports an ask it drops, past maxMarks asks
// waiting for the loop, or with no room, so the UI never waits on one.
func TestMarkReadReportsDropped(t *testing.T) {
	s := &Session{} // no loop: the asks stay queued
	if s.MarkRead(MarkAsk{ID: 1}) {
		t.Error("an ask with no room was queued")
	}
	for i := range maxMarks {
		if !s.MarkRead(MarkAsk{ID: uint64(i + 1), Room: "a"}) {
			t.Fatalf("ask %d dropped", i+1)
		}
	}
	if s.MarkRead(MarkAsk{ID: maxMarks + 1, All: true}) {
		t.Error("an ask past maxMarks was queued")
	}
	if got := s.takeMarks(); len(got) != maxMarks || got[maxMarks-1].ID != maxMarks {
		t.Errorf("queued %+v", got)
	}
	if !s.MarkRead(MarkAsk{ID: 99, Room: "a"}) {
		t.Error("an ask after the loop took the others was dropped")
	}
}

// K2 of PR #206's code review (the user, 2026-12-11): a room that showed
// no mark, R behind its newest message only by a post of yours, still
// has R moved and saved (in Rooms), but is not in Cleared: `/read` there
// says `nothing unread` and `/read all` does not count it.
func TestMarkReadClearedOnlyWithMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		// N127: b is named by a record first, so its watermark is its
		// latest_log_id and the message counts.
		c.Notify("room_update", `{"updated":[`+roomRec("b", "100", "1")+`]}`)
		c.Notify("message", from("110", "a", "ada"))
		c.Notify("message", from("120", "b", "bob"))
		markEvents(h)
		h.mark(MarkAsk{ID: 9, All: true})
		_, marks, _ := markEvents(h)
		if len(marks) != 1 {
			t.Fatalf("Marked %+v", marks)
		}
		if marks[0].Rooms["a"] != 110 || marks[0].Rooms["b"] != 120 {
			t.Errorf("Rooms %+v, want both rooms' R saved", marks[0].Rooms)
		}
		if !maps.Equal(marks[0].Cleared, map[string]bool{"b": true}) {
			t.Errorf("Cleared %+v, want only the room that showed a mark", marks[0].Cleared)
		}
	})
}

// N3 (docs/DESIGN.md §4.5): a mark of one room names the room's
// log epoch and the user_id it was made as; a mark of every room names the
// user_id. One made at an earlier epoch of the room, or as another
// account, is dropped: nothing is marked or saved, and the Marked that
// answers it says so (Dropped), for the UI to say "mark it again". The
// same asks made now apply.
func TestN3_MarkOfOldLogDropped(t *testing.T) {
	saved := &memSaved{}
	st := &sessionState{userID: "ada", store: store.New(store.Config{}), wasLive: true, noRooms: true,
		savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	s := &Session{}
	var unreads []Unread
	var marks []Marked
	sync := func() {
		s.syncUnread(st, func(e Event) {
			switch e := e.(type) {
			case Unread:
				unreads = append(unreads, e)
			case Marked:
				marks = append(marks, e)
			}
		})
	}
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	sync()
	st.store.ApplyMessage([]byte(from("11", "d", "bob")))
	sync()
	old := unreads[len(unreads)-1].Epoch
	st.store.ResetRoom("d")
	st.restartRead("d")
	st.store.ApplyMessage([]byte(from("3", "d", "bob")))
	st.store.ApplyMessage([]byte(from("4", "d", "bob")))
	sync()
	cur := unreads[len(unreads)-1].Epoch
	if cur == old {
		t.Fatalf("the epoch did not change at the restart: %d", cur)
	}
	saved.sets = nil
	check := func(a MarkAsk, dropped bool, rooms map[string]store.LogID, sets []string) {
		t.Helper()
		marks = nil
		if !s.MarkRead(a) {
			t.Fatalf("%+v not queued", a)
		}
		sync()
		if len(marks) != 1 || marks[0].ID != a.ID || marks[0].Dropped != dropped || !maps.Equal(marks[0].Rooms, rooms) {
			t.Errorf("%+v: answered %+v, want Dropped %v, Rooms %v", a, marks, dropped, rooms)
		}
		if !slices.Equal(saved.sets, sets) {
			t.Errorf("%+v: saved %v, want %v", a, saved.sets, sets)
		}
		saved.sets = nil
	}
	check(MarkAsk{ID: 1, Room: "d", User: "ada", Epoch: old}, true, map[string]store.LogID{}, nil)
	check(MarkAsk{ID: 2, Room: "d", User: "ada", Epoch: cur}, false, map[string]store.LogID{"d": 4}, []string{"read ada d 4"})
	// Another account: every room's R starts again.
	st.store.ApplyMessage([]byte(from("5", "d", "bob")))
	st.userID = "bob"
	st.loadSaved("ada", false)
	st.resetReads()
	sync()
	check(MarkAsk{ID: 3, All: true, User: "ada"}, true, map[string]store.LogID{}, nil)
	check(MarkAsk{ID: 4, All: true, User: "bob"}, false, map[string]store.LogID{"d": 5}, []string{"read bob d 5"})
}
