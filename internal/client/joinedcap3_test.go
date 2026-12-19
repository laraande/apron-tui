package client

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The third round (F22 to F33): a dropped room reads as unknown, a room
// with no row never rings, a watch of a dropped room lists again, a result
// before its room_update tracks nothing, threads need their parent's row.

// bigListing is a, b and n rooms r00, r01, ...: past the limit 3 and the
// reserve of 16 rooms with no row, so the store drops the first ones.
func bigListing(n int) string {
	recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
	for i := range n {
		recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
	}
	return listing(recs...)
}

func start3Big(t *testing.T, mut func(*Config), n int) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		if mut != nil {
			mut(c)
		}
	}, nil)
	c := srv.Accept()
	connect(t, c, bigListing(n), nil)
	collect(h)
	return h, c
}

// F22, F28, C28, C34: a joined room with no row that the store dropped
// reads as a room never heard of; the saved cursor and checkpoint, and the
// page limit, stay.
func TestRoomListDroppedRowlessRoomReadsAsUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"r01": 90}}, cps: map[string]map[string]store.LogID{"ada": {"r01": 80}}}
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3}; c.Saved = saved }, nil)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"]}`)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
		rl := c.Take("room_list", "")
		onLoop(h, func(l *loop) {
			l.st.limits = map[string]int{"r01": 7}
			l.st.threadNewest = map[string]store.LogID{"r01": 5}
			l.st.threadSent = map[string]bool{"r01": true}
		})
		c.Reply(rl.ID, bigListing(25))
		collect(h)
		onLoop(h, func(l *loop) {
			if l.store.Joined("r01") {
				t.Error("r01 still held: the test needs it dropped")
				return
			}
			if !l.store.Joined("r24") {
				t.Error("r24 dropped: the newest rooms stay")
				return
			}
			st := l.st
			if st.listedRooms["r01"] || st.joined["r01"] || st.reads["r01"] != nil || st.bare["r01"] != nil {
				t.Errorf("r01 kept read state: listed %v joined %v", st.listedRooms["r01"], st.joined["r01"])
			}
			if _, ok := st.marks["r01"]; ok {
				t.Error("r01 kept its watermark")
			}
			if _, ok := st.threadNewest["r01"]; ok || st.threadSent["r01"] {
				t.Error("r01 kept its thread position")
			}
			if !st.listedRooms["r24"] {
				t.Error("r24, held, lost its listed mark")
			}
			if st.limits["r01"] != 7 {
				t.Errorf("page limit %d, want the halved 7 kept (N13)", st.limits["r01"])
			}
			if st.savedReads["r01"] != 90 || st.savedCP("r01") != 80 {
				t.Errorf("saved read %d, checkpoint %d, want 90 and 80", st.savedReads["r01"], st.savedCP("r01"))
			}
		})
	})
}

// F23, C29: a room with no row never rings for being joined or private,
// held by the store or dropped; a room with a row rings; its scope says
// neither joined nor private.
func TestRoomListRowlessRoomNeverRings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		recoverRoom(t, c, "a")
		collect(h)
		c.Notify("message", m("150", "150", "a"))
		c.Notify("message", m("151", "151", "r24")) // held, no row
		c.Notify("message", m("152", "152", "r01")) // dropped
		evs := collect(h)
		rang := map[string]NotifyWhy{}
		for _, n := range eventsOf[Notify](evs) {
			rang[n.RoomID] |= n.Why
		}
		if rang["a"]&WhyJoined == 0 {
			t.Errorf("rang %v: a room with a row should ring", rang)
		}
		if rang["r24"] != 0 || rang["r01"] != 0 {
			t.Errorf("rang %v: rooms with no row rang", rang)
		}
		for _, sc := range eventsOf[RoomScope](evs) {
			if sc.RoomID == "r24" && (sc.Joined || sc.Private) {
				t.Errorf("scope of a room with no row: %+v", sc)
			}
		}
	})
}

// F24, C30: the watch of a room the store dropped asks for the listing
// again, once, and the listing keeps the room first: a row and a recovery.
func TestRoomListWatchOfDroppedRoomLists(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			if l.store.Joined("r01") {
				t.Error("r01 held")
			}
		})
		noRequest(t, c, "room_list")
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, bigListing(25))
		collect(h)
		if got := loopRows(h); !slices.Contains(got, "r01") {
			t.Fatalf("rows %v, want the watched room", got)
		}
		c.Take("history", `{"room_id":"r01"}`)
		// Scrolling pokes the session without a new Watch: no listing.
		h.s.Scrolled(5, 6, false)
		collect(h)
		noRequest(t, c, "room_list")
	})
}

// F25, C31: your join's result before its room_update tracks nothing: the
// room is only noted as yours. The update gives it a row and a recovery
// from its newest page; a thread made this way is not tracked as a room.
func TestRoomListResultBeforeUpdateTracksNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := start3(t, "")
		fillTo3(t, h, c)
		for _, id := range []string{"a", "b", "c"} {
			recoverRoom(t, c, id)
		}
		if _, err := h.s.JoinRoom("x"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("room_join", "")
		c.Reply(f.ID, `{}`)
		collect(h)
		noRequest(t, c, "history")
		onLoop(h, func(l *loop) {
			if len(l.st.tracks) != 3 || l.store.Joined("x") || l.st.side.rows["x"] != nil {
				t.Errorf("tracks %d, joined %v, row %v: nothing for x before its record", len(l.st.tracks), l.store.Joined("x"), l.st.side.rows["x"])
			}
		})
		c.Notify("room_update", `{"joined":[`+roomRec("x", "100", "1")+`]}`)
		collect(h)
		hr := c.Take("history", `{"room_id":"x"}`)
		var p map[string]any
		if err := json.Unmarshal(hr.Params, &p); err != nil {
			t.Fatal(err)
		}
		if _, after := p["after"]; after {
			t.Errorf("history params %s: a newest-page request has no after", hr.Params)
		}
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		collect(h)
		// A thread of your own, created: its update gives a row and no
		// recovery of its own until it is opened.
		if _, err := h.s.JoinRoom("t"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f = c.Take("room_join", "")
		c.Reply(f.ID, `{}`)
		c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}]}`)
		collect(h)
		if got := loopRows(h); !slices.Contains(got, "t") {
			t.Errorf("rows %v, want the own thread", got)
		}
		noRequest(t, c, "history")
	})
}

// F26, C32: past the limit a thread gets a row only when its parent has
// one; a parent the listing does not name has none; your own or the
// watched thread brings its parent.
func TestRoomListThreadNeedsParentsRow(t *testing.T) {
	sb := sidebar{max: 3}
	th := Room{ID: "t", Parent: "p"}
	// A listing past the limit: a thread whose parent is not named.
	kept, rowless := sb.capListing([]Room{{ID: "x1"}, {ID: "x2"}, th, {ID: "x3"}}, "")
	if got := idsOf(kept); !slices.Equal(got, []string{"x1", "x2", "x3"}) || !slices.Equal(rowless, []string{"t"}) {
		t.Errorf("kept %v rowless %v: the thread has no parent in the listing", got, rowless)
	}
	// The watched thread keeps; its parent comes with it.
	kept, _ = sb.capListing([]Room{{ID: "x1"}, {ID: "x2"}, {ID: "x3"}, {ID: "p"}, th}, "t")
	if got := idsOf(kept); !slices.Contains(got, "t") || !slices.Contains(got, "p") {
		t.Errorf("kept %v, want the watched thread and its parent", got)
	}
	// Your own thread whose parent the listing does not name still keeps.
	sb.ownJoin("t")
	kept, _ = sb.capListing([]Room{{ID: "x1"}, {ID: "x2"}, {ID: "x3"}, th}, "")
	if got := idsOf(kept); !slices.Contains(got, "t") {
		t.Errorf("kept %v, want the own thread", got)
	}
	// A room_update past the limit: a parent the session does not know.
	sb = sidebar{max: 3}
	put(&sb, "a", "b", "c")
	none := func(string) bool { return false }
	if refused := sb.admit([]Room{th}, nil, "", none); !refused["t"] {
		t.Errorf("refused %v, want the thread of an unknown parent", refused)
	}
	// The watched thread is admitted with its parent, named in the frame.
	if refused := sb.admit([]Room{th, {ID: "p"}}, nil, "t", none); len(refused) != 0 {
		t.Errorf("refused %v, want the watched thread and its parent", refused)
	}
	// Below the limit nothing changes.
	sb = sidebar{max: 5}
	if refused := sb.admit([]Room{th}, nil, "", none); len(refused) != 0 {
		t.Errorf("refused %v below the limit", refused)
	}
}

// F32, C38: a flood of threads with saved state keeps the saved
// checkpoints and the saves near the limit.
func TestRoomListThreadFloodBoundsSavedState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{}
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 50}; c.Saved = saved }, nil)
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "100", "1")))
		collect(h)
		c.Take("history", `{"room_id":"a"}`)
		for i := range 2000 {
			id := fmt.Sprint("t", 1000+i)
			c.Notify("room_update", `{"joined":[{"room_id":"`+id+`","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}]}`)
			if i%200 == 0 {
				collect(h)
			}
		}
		collect(h)
		onLoop(h, func(l *loop) {
			if n := len(l.st.savedCPs); n > 60 {
				t.Errorf("%d saved checkpoints, want about the limit 50", n)
			}
		})
		if n := len(saved.sets); n > 120 {
			t.Errorf("%d saves, want about the limit 50", n)
		}
	})
}

// F27, F30, F31, C33, C36, C37: a listing's rooms with no row leave the
// rooms not joined and report Tracked false; an invalid id reaches no
// read state.
func TestRoomListListingRowlessRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 4)
		onLoop(h, func(l *loop) {
			l.st.side.nj.rooms = []NotJoinedRoom{{ID: "r03"}, {ID: "q"}}
		})
		c.Close()
		c = h.srv.Accept()
		bad := `{"room_id":"bad id","log_id":"1","title":"X","latest_log_id":"1","history_log_id":"1"}`
		connect(t, c, bigListing(4)[:len(`{"joined":[`)]+bad+`,`+bigListing(4)[len(`{"joined":[`):], nil)
		evs := collect(h)
		onLoop(h, func(l *loop) {
			if got := l.st.side.nj.rooms; len(got) != 1 || got[0].ID != "q" {
				t.Errorf("not joined %v, want q only", got)
			}
			if l.st.listedRooms["bad id"] {
				t.Error("an invalid id reached the read state")
			}
			if _, ok := l.st.marks["bad id"]; ok {
				t.Error("an invalid id got a watermark")
			}
		})
		rls := eventsOf[RoomsListed](evs)
		if len(rls) == 0 {
			t.Fatal("no RoomsListed")
		}
		last := rls[len(rls)-1]
		if len(last.NoRow) == 0 {
			t.Fatal("no room without a row")
		}
		for _, r := range last.Joined {
			if slices.Contains(last.NoRow, r.ID) && r.Tracked {
				t.Errorf("%s has no row and is Tracked", r.ID)
			}
		}
	})
}

// F29, C35: a queued leave of a joined room with no row is sent; a room
// the session does not hold joined still holds it.
func TestMembershipCheckCountsJoinedRoomWithoutRow(t *testing.T) {
	s := store.New(store.Config{})
	s.SetJoined("r", true)
	st := &sessionState{store: s}
	st.side.listed = true
	if v := (membershipWrite{room: "r", join: false}).check(st); v != sendIt {
		t.Errorf("leave of a joined room with no row: %v, want sendIt", v)
	}
	// F38: a join of it is sent too, and its result gives it a row.
	if v := (membershipWrite{room: "r", join: true}).check(st); v != sendIt {
		t.Errorf("join of a joined room with no row: %v, want sendIt", v)
	}
	st.side.rows = map[string]*RoomRow{"r": {}}
	if v := (membershipWrite{room: "r", join: true}).check(st); v != holds {
		t.Errorf("join of a room with a row: %v, want holds", v)
	}
	if v := (membershipWrite{room: "z", join: false}).check(st); v != holds {
		t.Errorf("leave of an unknown room: %v, want holds", v)
	}
}
