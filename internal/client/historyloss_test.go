package client

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Slice M2.4c B3 (docs/DESIGN.md §4.4): once a later server frame drops
// history, a room keeps its segments, untracked; after a reconnect without
// history, it shows the no-history row in Covered mode, which only Direct
// rooms did before.
func TestNoHistoryRowAfterHistoryGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.SendServer(roomsServer) // history gone (N19)
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Fatalf("phase %v", p)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		signIn(t, c, roomsServer, listing(roomRec("a", "120", "1")))
		h.waitState(Live)
		h.cancel()
		h.runEnded()
		mode, rows := h.s.st.store.View("a")
		var kinds []store.RowKind
		for _, r := range rows {
			kinds = append(kinds, r.Kind)
		}
		want := []store.RowKind{store.RowStart, store.RowMessage, store.RowNoHistory}
		if mode != store.Covered || !slices.Equal(kinds, want) {
			t.Errorf("mode %v rows %v, want Covered %v", mode, kinds, want)
		}
	})
}

// Slice M2.4c B5: the RoomView says when the store refuses older pages of
// the room (store.CanLoadOlder false), so the UI asks nothing at its older
// row; with room to grow it does not.
func TestRoomViewOlderLimit(t *testing.T) {
	for _, limited := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, func(cfg *Config) {
				if limited {
					cfg.Limits = store.Limits{RoomMessages: 2, RoomMessagesMax: 2}
				}
			})
			c := srv.Accept()
			connect(t, c, listing(roomRec("a", "1000", "1")), nil)
			hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("900", "900", "a"), m("950", "950", "a"), m("1000", "1000", "a")))
			synctest.Wait()
			h.s.Watch("a")
			vs := views(h)
			if len(vs) == 0 {
				t.Fatal("no view")
			}
			if got := vs[len(vs)-1].OlderLimit; got != limited {
				t.Errorf("limited %v: OlderLimit %v", limited, got)
			}
		})
	}
}

// C14, slice M2.4c B7: the pane's hi reaches the store through Scrolled:
// scrolled back past RoomMessagesMax, a tracked room keeps keep..hi and
// its newest messages, and its middle goes as a gap (N92's target).
func TestN92_MiddleTrimThroughSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}
		})
		h.s.Watch("a")
		h.s.Scrolled(101, 105, false)
		views(h)
		flood(h, c, "a", 101, 140)
		segs := segsOf(h, "a")
		if !strings.HasPrefix(segs, "[1 105] [") || strings.Count(segs, "[") != 2 {
			t.Errorf("segments %s, want [1 105] and the newest", segs)
		}
		inspect(h, func(s *store.Store) {
			for id := store.LogID(101); id <= 105; id++ {
				if _, ok := s.Message(id); !ok {
					t.Errorf("message %d of the view went", id)
				}
			}
			if !s.CanLoadOlder("a") {
				t.Error("loading older stopped")
			}
		})
	})
}

// C16, slice M2.4c B9: while a page load of the room in view runs, the
// middle trim waits; once its reply is applied, the trim runs.
func TestN92_MiddleTrimWaitsForPageLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}
		})
		h.s.Watch("a")
		h.s.Scrolled(1000, 1002, false)
		views(h)
		h.s.LoadGap("a", 501, FromAbove)
		lr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		flood(h, c, "a", 1001, 1030)
		wantSegs(t, h, "a", "[1 500] [801 1030]")
		c.Reply(lr.ID, page("501", "600", true, "1030", "1", m("550", "550", "a")))
		synctest.Wait()
		if segs := segsOf(h, "a"); !strings.Contains(segs, " 1002] [") {
			t.Errorf("after the load: segments %s, want a gap after 1002", segs)
		}
	})
}

// After a later server frame drops history and the client reconnects, a
// room that keeps its segments, untracked (Covered), may have missed what
// was sent while it was away: its counts are a lower bound, as a direct
// room's are (docs/DESIGN.md §4.5; docs/briefs/fix-untracked-room-counts.md).
func TestUnreadLowerAfterHistoryGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", from("110", "a", "bob"))
		c.SendServer(roomsServer) // history gone (N19)
		u := unreads(h)["a"]
		if u.Count != 1 || u.Lower {
			t.Fatalf("live, history gone: %+v, want 1 exact", u)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		signInUser(t, c, roomsServer, "ada", listing(roomRec("a", "120", "1")))
		h.waitState(Live)
		// The counts change only through a new Unread: none keeps the last.
		if v, ok := unreads(h)["a"]; ok {
			u = v
		}
		if u.Count != 1 || !u.Lower {
			t.Errorf("reconnected without history: %+v, want 1, a lower bound", u)
		}
		if mode, _ := h.s.st.store.View("a"); mode != store.Covered {
			t.Errorf("mode %v, want Covered", mode)
		}
	})
}

// N98: with nothing unread (the last message is yours), the room's Unread
// after a reconnect without history is count 0, a lower bound; the UI
// draws no mark for it.
func TestUnreadLowerAfterHistoryGoesNothingUnread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", from("110", "a", "ada"))
		c.SendServer(roomsServer) // history gone (N19)
		if u, ok := unreads(h)["a"]; ok && (u.Count != 0 || u.Lower) {
			t.Fatalf("live, history gone: %+v, want 0 exact", u)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		signInUser(t, c, roomsServer, "ada", listing(roomRec("a", "120", "1")))
		h.waitState(Live)
		// The row makes the counts a lower bound: a new Unread says so.
		if u := unreads(h)["a"]; u.RoomID != "a" || u.Count != 0 || !u.Lower {
			t.Errorf("reconnected without history: %+v, want 0, a lower bound", u)
		}
		if mode, _ := h.s.st.store.View("a"); mode != store.Covered {
			t.Errorf("mode %v, want Covered", mode)
		}
	})
}
