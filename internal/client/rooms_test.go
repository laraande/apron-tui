package client

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The room list tells the UI each room's title, parent, private flag, and
// whether the session tracks it (§4.2, §4.2.4; slice M2.2c's sidebar).
// N80: a parent_room_id that is not a valid id, or the room's own, is no
// parent to show, but the room is still a thread to the session: direct,
// not tracked, so the sidebar shows no … for it.
func TestN80_RoomsListedCarryParentAndPrivate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(
			`{"room_id":"ops","log_id":"1","title":"Ops"}`,
			`{"room_id":"t1","log_id":"2","title":"deploy","parent_room_id":"ops"}`,
			`{"room_id":"p","log_id":"3","private":true}`,
			`{"room_id":"self","log_id":"4","parent_room_id":"self"}`,
			`{"room_id":"bad","log_id":"5","parent_room_id":"has space"}`,
		), nil)
		got := waitFor[RoomsListed](h)
		want := []Room{
			{ID: "ops", Title: "Ops", Tracked: true},
			{ID: "t1", Title: "deploy", Parent: "ops"},
			{ID: "p", Private: true, Tracked: true},
			{ID: "self"},
			{ID: "bad"},
		}
		if got.Partial || !slices.Equal(got.Joined, want) {
			t.Errorf("listed %+v, want %+v", got.Joined, want)
		}
	})
}

// A room_update reaches the UI as RoomsUpdated, with the rooms as stored
// after it (§4.2.3); a frame with no room in it sends nothing.
func TestRoomsUpdated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"101","title":"T","parent_room_id":"a","private":true},{"room_id":"x","log_id":"102","title":"X"}],"updated":[`+roomRec("a", "100", "1")+`]}`)
		got := waitFor[RoomsUpdated](h)
		if !slices.Equal(got.Joined, []Room{{ID: "t", Title: "T", Parent: "a", Private: true}, {ID: "x", Title: "X", Tracked: true}}) ||
			!slices.Equal(got.Updated, []Room{{ID: "a", Title: "A", Tracked: true}}) || len(got.Left) != 0 {
			t.Errorf("updated %+v", got)
		}
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		if got := waitFor[RoomsUpdated](h); !slices.Equal(got.Left, []string{"a"}) {
			t.Errorf("left %+v", got)
		}
		c.Notify("room_update", `{"users":[{"user_id":"u"}]}`)
		c.Notify("room_update", `{"updated":[`+roomRec("t", "101", "1")+`]}`)
		if got := waitFor[RoomsUpdated](h); len(got.Updated) != 1 || got.Updated[0].ID != "t" {
			t.Errorf("an update without rooms sent an event; next %+v", got)
		}
	})
}

// Each completed recovery sends RoomRecovered (the sidebar's … until a
// room has recovered once, docs/DESIGN.md §4.5), after a reconnect too.
func TestRoomRecovered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		if got := waitFor[RoomRecovered](h); got.RoomID != "a" {
			t.Errorf("recovered %+v", got)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		if got := waitFor[RoomRecovered](h); got.RoomID != "a" {
			t.Errorf("after a reconnect: %+v", got)
		}
	})
}

// N39 in room_update: a room in both joined and left is left. It is not
// reported joined, and the session does not track it (it started a
// recovery for a room nobody shows).
func TestN39_LeftWinsInRoomUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"y","log_id":"101","title":"Y"}],"left":[{"room_id":"y"}]}`)
		got := waitFor[RoomsUpdated](h)
		if len(got.Joined) != 0 || !slices.Equal(got.Left, []string{"y"}) {
			t.Errorf("updated %+v", got)
		}
		onLoop(h, func(l *loop) {
			if l.tracked("y") != nil {
				t.Error("y is tracked")
			}
		})
		noRequest(t, c, "history")
	})
}

// A room whose record the store refuses (an invalid log_id) keeps the
// listing's title (the M2.2c code review: it showed only its room_id).
func TestRoomTitleWhenStoreRefusesRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"ops","log_id":"x","title":"Ops"}`), nil)
		if got := waitFor[RoomsListed](h); len(got.Joined) != 1 || got.Joined[0].Title != "Ops" {
			t.Errorf("listed %+v", got.Joined)
		}
	})
}
