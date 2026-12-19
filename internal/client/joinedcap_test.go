package client

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The joined rooms stop at the room limit (docs/DESIGN.md §4.6), as the
// rooms learned do, and a server without rooms gets no room_update.

const (
	joinedLine  = `"msg":"joined rooms reached the limit; later rooms are not listed","limit":3`
	learnedLine = "rooms learned without a listing reached the limit"
)

func debugLog(b *syncBuffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// rooms is the rooms with the ids.
func rooms(ids ...string) []Room {
	var out []Room
	for _, id := range ids {
		out = append(out, Room{ID: id})
	}
	return out
}

// roomIDsOf is the ids of a RoomList's rows.
func roomIDsOf(rl RoomList) []string {
	var out []string
	for _, r := range rl.Rooms {
		out = append(out, r.ID)
	}
	return out
}

// N161: a room_update from a server that does not list rooms is ignored
// whole (§3.1: a capability is used only when listed; §4.2.3: room_update
// belongs to rooms): no row, no stored room, no tracking, no read state.
func TestN161_RoomUpdateWithoutRoomsIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		var log syncBuffer
		h := startWith(t, srv, func(c *Config) { c.Log = debugLog(&log) }, nil)
		c := srv.Accept()
		c.SendServer(bareServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		collect(h)
		upd := `{"joined":[` + roomRec("x", "310", "300") + `],"updated":[` + roomRec("y", "5", "1") +
			`],"left":[{"room_id":"z"}],"memberships":[{"room_id":"x","log_id":"9","user_id":"u","type":"join"}]}`
		c.Notify("room_update", upd)
		c.Notify("room_update", upd)
		evs := collect(h)
		if rls := eventsOf[RoomList](evs); len(rls) != 0 {
			t.Errorf("room lists %+v", rls)
		}
		noRequest(t, c, "history")
		onLoop(h, func(l *loop) {
			for _, id := range []string{"x", "y"} {
				if _, ok := l.store.Room(id); ok {
					t.Errorf("room %s in the store", id)
				}
			}
			if len(l.st.tracks) != 0 || len(l.st.side.rows) != 0 {
				t.Errorf("tracks %v, rows %v", l.st.tracks, l.st.side.rows)
			}
		})
		if n := strings.Count(log.String(), "room_update ignored"); n != 1 {
			t.Errorf("%d ignore lines, want 1 per connection; log:\n%s", n, log.String())
		}
	})
}

// start3 signs in to a server with rooms and history, limit 3, listing a
// and b, and returns the harness, the connection and the log.
func start3(t *testing.T, watch string) (*harness, *fakeserver.Conn, *syncBuffer) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	log := &syncBuffer{}
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		c.Log = debugLog(log)
	}, func(s *Session) {
		if watch != "" {
			s.Watch(watch)
		}
	})
	c := srv.Accept()
	connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1")), nil)
	collect(h)
	return h, c, log
}

// A joined room past the limit gets no row and no history request; the
// rooms before it stay as they were (F8, F9). A message of it is applied
// and emitted (F9), and the log line comes once (F10).
func TestRoomListJoinedPastLimitNotListedNorTracked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, log := start3(t, "")
		c.Notify("room_update", `{"joined":[`+roomRec("c", "100", "1")+`]}`)
		c.Notify("room_update", `{"joined":[`+roomRec("d", "100", "1")+`,`+roomRec("e", "100", "1")+`]}`)
		evs := collect(h)
		rls := eventsOf[RoomList](evs)
		if len(rls) == 0 || !slices.Equal(roomIDsOf(rls[len(rls)-1]), []string{"a", "b", "c"}) {
			t.Fatalf("room lists %v", rls)
		}
		c.Take("history", `{"room_id":"c"}`)
		for _, id := range []string{"d", "e"} {
			if f, ok := c.TryTake("history", `{"room_id":"`+id+`"}`); ok {
				t.Errorf("history for %s: %s", id, f.Raw)
			}
		}
		tr := tracksOf(h)
		if _, ok := tr["d"]; ok {
			t.Errorf("tracks %v", tr)
		}
		// F19: the store, at its room limit too, drops d as it drops a room
		// not joined; its messages still apply.
		c.Notify("message", m("500", "500", "d"))
		if n := len(eventsOf[MessageApplied](collect(h))); n != 1 {
			t.Errorf("%d messages applied, want 1", n)
		}
		if n := strings.Count(log.String(), joinedLine); n != 1 {
			t.Errorf("%d joined lines, want 1; log:\n%s", n, log.String())
		}
	})
}

// A full listing of more rooms than the limit keeps the watched room,
// then the first in the listing's order; the others are not tracked
// (F8, F9).
func TestRoomListFullListingCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, log := start3(t, "e")
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"),
			roomRec("d", "100", "1"), roomRec("e", "100", "1")))
		evs := collect(h)
		rls := eventsOf[RoomsListed](evs)
		if len(rls) != 1 {
			t.Fatalf("%d RoomsListed", len(rls))
		}
		var got []string
		for _, r := range rls[0].Joined {
			got = append(got, r.ID)
		}
		if !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) || !slices.Equal(rls[0].NoRow, []string{"c", "d"}) {
			t.Errorf("listed %v, no row %v, want every joined room, c and d without a row", got, rls[0].NoRow)
		}
		lists := eventsOf[RoomList](evs)
		if !slices.Equal(roomIDsOf(lists[len(lists)-1]), []string{"a", "b", "e"}) {
			t.Errorf("rows %v", roomIDsOf(lists[len(lists)-1]))
		}
		synctest.Wait()
		for _, id := range []string{"c", "d"} {
			if f, ok := c.TryTake("history", `{"room_id":"`+id+`"}`); ok {
				t.Errorf("history for %s: %s", id, f.Raw)
			}
		}
		if tr := tracksOf(h); len(tr) != 3 {
			t.Errorf("tracks %v", tr)
		}
		if n := strings.Count(log.String(), joinedLine); n != 1 {
			t.Errorf("%d joined lines, want 1", n)
		}
	})
}

// A room that leaves frees its row; a room refused earlier gets a row and
// its tracking at the next full listing that keeps it (F11).
func TestRoomListLeftFreesRowAndListingKeepsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := start3(t, "")
		c.Notify("room_update", `{"joined":[`+roomRec("c", "100", "1")+`,`+roomRec("d", "100", "1")+`]}`)
		collect(h)
		if _, ok := tracksOf(h)["d"]; ok {
			t.Fatal("d tracked")
		}
		c.Notify("room_update", `{"left":[{"room_id":"a"}],"joined":[`+roomRec("f", "100", "1")+`]}`)
		lists := eventsOf[RoomList](collect(h))
		if got := roomIDsOf(lists[len(lists)-1]); !slices.Equal(got, []string{"b", "c", "f"}) {
			t.Errorf("rows %v, want the freed row taken by f", got)
		}
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("d", "100", "1")))
		collect(h)
		c.Take("history", `{"room_id":"d"}`)
		if _, ok := tracksOf(h)["d"]; !ok {
			t.Error("d not tracked after a listing that keeps it")
		}
	})
}

// The joined line comes once per sign-in, again after a sign-out, apart
// from the learned line (F10).
func TestRoomListJoinedLimitLogsAgainAfterSignOut(t *testing.T) {
	lg, buf := syncLog()
	sb := sidebar{log: lg, max: 1}
	sb.message(ChangeNew, "m1", "")
	sb.message(ChangeNew, "m2", "")
	sb.state(Live)
	kept, _ := sb.capListing([]Room{{ID: "a"}, {ID: "b"}}, "")
	sb.listing(kept, false)
	sb.admit(rooms("c", "d"), nil, "", func(string) bool { return false })
	if n := strings.Count(buf.String(), "joined rooms reached"); n != 1 {
		t.Errorf("%d joined lines, want 1", n)
	}
	if n := strings.Count(buf.String(), learnedLine); n != 1 {
		t.Errorf("%d learned lines, want 1", n)
	}
	sb.state(SignedOut)
	sb.admit(rooms("a", "b"), nil, "", func(string) bool { return false })
	if n := strings.Count(buf.String(), "joined rooms reached"); n != 2 {
		t.Errorf("%d joined lines after a sign-out, want 2", n)
	}
}

// Hostile server: 10 000 room_updates, each joining a new room, with a
// limit of 100: no RoomList over 100 rows, at most 100 after the listing,
// and at most 100 history requests (F8, F9).
func TestRoomListJoinedHostileFlood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 100} }, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		collect(h)
		for i := range 10000 {
			c.Notify("room_update", `{"joined":[`+roomRec(fmt.Sprint(1000+i), "100", "1")+`]}`)
		}
		rls := eventsOf[RoomList](collect(h))
		if len(rls) > 100 {
			t.Errorf("%d RoomLists", len(rls))
		}
		for _, rl := range rls {
			if len(rl.Rooms) > 100 {
				t.Fatalf("a RoomList of %d rows", len(rl.Rooms))
			}
		}
		if n := len(tracksOf(h)); n > 100 {
			t.Errorf("%d tracked rooms", n)
		}
		n := 0
		for {
			if _, ok := c.TryTake("history", ""); !ok {
				break
			}
			n++
		}
		if n > 100 {
			t.Errorf("%d history requests", n)
		}
	})
}
