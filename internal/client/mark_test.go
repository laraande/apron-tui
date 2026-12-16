package client

import (
	"log/slog"
	"maps"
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
		h.s.Read("ada", "a", 120)
		c.Notify("message", edit("110", "140", "a", "bob", "ada"))
		c.Notify("message", from("150", "a", "carol", "ada"))
		if reads, _, _ := markEvents(h); reads["a"] != (Unread{RoomID: "a", R: 120, Count: 3, Mentions: 2, Edited: 110, EditedMentions: 1}) {
			t.Fatalf("before: %+v", reads["a"])
		}

		h.s.MarkRead(MarkAsk{ID: 7, Room: "a"})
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

		h.s.MarkRead(MarkAsk{ID: 8, Room: "a"})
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
		h.s.MarkRead(MarkAsk{})
		h.s.MarkRead(MarkAsk{ID: 1, All: true})
		reads, marks, _ := markEvents(h)
		if reads["a"] != (Unread{RoomID: "a", R: 120}) || reads["t1"] != (Unread{RoomID: "t1", R: 110}) {
			t.Errorf("marked: %+v", reads)
		}
		if len(marks) != 1 || !maps.Equal(marks[0].Rooms, map[string]store.LogID{"a": 120, "t1": 110}) {
			t.Errorf("Marked %+v", marks)
		}
		h.s.MarkRead(MarkAsk{ID: 2, All: true})
		if _, marks, _ := markEvents(h); len(marks) != 1 || len(marks[0].Rooms) != 0 {
			t.Errorf("again: %+v", marks)
		}
		h.s.MarkRead(MarkAsk{ID: 3, Room: "nope"})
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
		h.s.MarkRead(MarkAsk{ID: 1, Room: "a"})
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
		h.s.MarkRead(MarkAsk{ID: 9, All: true})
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
