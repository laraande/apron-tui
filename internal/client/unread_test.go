package client

import (
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// unreads collects the Unread events so far, the latest per room.
func unreads(h *harness) map[string]Unread {
	out := map[string]Unread{}
	for _, u := range unreadEvents(h) {
		u.Reset = false // TestUnreadReset checks it
		out[u.RoomID] = u
	}
	return out
}

// unreadEvents collects the Unread events so far, in order.
func unreadEvents(h *harness) []Unread {
	var out []Unread
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				if u, ok := e.(Unread); ok {
					out = append(out, u)
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return out
		}
	}
}

// from is a message of user, mentioning mentions.
func from(id, room, user string, mentions ...string) string {
	b := `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"` + room + `","from":{"user_id":"` + user + `"},"body":{"text":"x"`
	if len(mentions) > 0 {
		b += `,"mentions":["` + mentions[0] + `"]`
	}
	return b + `}}`
}

// N96: with no saved or server cursor, what a tracked room holds after
// its first recovery counts as read; what comes after is unread, a
// mention of you is counted, and your own messages are not. Read moves R
// forward only (docs/DESIGN.md §4.5).
func TestN96_ReadStartsAfterFirstRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("90", "100", false, "100", "1", from("90", "a", "bob"), from("100", "a", "bob", "ada")))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100}) {
			t.Fatalf("after the first recovery: %+v", u)
		}
		c.Notify("message", from("110", "a", "bob"))
		c.Notify("message", from("120", "a", "bob", "ada"))
		c.Notify("message", from("130", "a", "ada"))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100, Count: 2, Mentions: 1}) {
			t.Errorf("after live messages: %+v", u)
		}
		h.s.Read("a", 120)
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 120}) {
			t.Errorf("after Read: %+v", u)
		}
		h.s.Read("a", 110)
		h.s.Read("", 200)
		h.s.Read("nope", 200)
		if u, ok := unreads(h)["a"]; ok {
			t.Errorf("Read moved R back: %+v", u)
		}
		// A later recovery (a reconnect) does not reset R: what it brings
		// is unread.
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "150", "1")), nil)
		hr = c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("140", "150", false, "150", "1", from("140", "a", "bob"), from("150", "a", "bob")))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 120, Count: 2}) {
			t.Errorf("after a reconnect: %+v", u)
		}
	})
}

// N96: a direct room (a thread not opened) holds only what came live in
// this process: its R starts at 0, and every message counts.
func TestN96_DirectRoomCountsFromZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T"}]}`)
		c.Notify("message", from("110", "t1", "bob", "ada"))
		if u := unreads(h)["t1"]; u != (Unread{RoomID: "t1", Count: 1, Mentions: 1}) {
			t.Errorf("thread: %+v", u)
		}
	})
}

// A failed recovery makes the counts a lower bound (docs/DESIGN.md §4.5),
// and R starts where the room is after it, its live records applied.
func TestUnreadLowerWhenFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100, Lower: true}) {
			t.Errorf("failed: %+v", u)
		}
		c.Notify("message", from("110", "a", "bob"))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100, Count: 1, Lower: true}) {
			t.Errorf("failed, a live message: %+v", u)
		}
	})
}

// The counts are exact when the tip reaches back to R, and a lower bound
// when it does not, unless it reaches the floor (docs/DESIGN.md §4.5).
func TestUnreadLower(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{History: true})}
	s := st.store
	s.SetTracked("a", true)
	s.Cover("a", 50, 100)
	for _, tc := range []struct {
		r    store.LogID
		want bool
	}{{49, false}, {60, false}, {48, true}, {0, true}} {
		if got := st.lower("a", tc.r); got != tc.want {
			t.Errorf("tip 50..100, R %d: lower %v", tc.r, got)
		}
	}
	s.RaiseFloor("a", 50)
	if st.lower("a", 0) {
		t.Error("a tip that reaches the floor is exact")
	}
	if st.lower("direct", 0) {
		t.Error("a direct room is exact")
	}
	s.SetTracked("b", true)
	if st.lower("b", 0) {
		t.Error("loading: not a lower bound")
	}
}

// A change of account forgets the read cursors: they are the previous
// account's.
func TestUnreadForgottenOnNewAccount(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	st.newRead("a", 10, false, "test")
	st.forgetRead("a", "test")
	if st.reads["a"] != nil {
		t.Error("forgetRead kept the room")
	}
}

// Signing in as another account on a reconnect forgets the cursors, and a
// direct room's Unread comes again, for the new user_id, so the UI, which
// forgot them too, knows R again (found by the code review).
func TestUnreadResetOnNewIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, roomsServer, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		c.Notify("message", from("5", "a", "bob"))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", Count: 1}) {
			t.Fatalf("first: %+v", u)
		}
		h.s.Read("a", 5)
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 5}) {
			t.Fatalf("read: %+v", u)
		}
		srv.ConnsDrop()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(roomsServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_2"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"a","title":"A"}]}`)
		var got []Unread
		for _, u := range unreadEvents(h) {
			if u.RoomID == "a" {
				got = append(got, u)
			}
		}
		// Reset, at R 0 for the new user_id; then a lower bound, the
		// reconnect being without history.
		want := []Unread{{RoomID: "a", Count: 1, Reset: true}, {RoomID: "a", Count: 1, Lower: true}}
		if !slices.Equal(got, want) {
			t.Errorf("after the new account: %+v", got)
		}
	})
}

// Unread.Reset marks the first Unread of a read state: the UI takes its R
// even when it is lower than its own.
func TestUnreadReset(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{}), wasLive: true}
	s := &Session{}
	var got []Unread
	sync := func() { s.syncUnread(st, onlyUnread(&got)) }
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	sync()
	st.store.ApplyMessage([]byte(from("11", "d", "bob")))
	sync()
	st.forgetRead("d", "test")
	st.store.ApplyMessage([]byte(from("12", "d", "bob")))
	sync()
	want := []Unread{{RoomID: "d", Count: 1, Reset: true}, {RoomID: "d", Count: 2}, {RoomID: "d", Count: 3, Reset: true}}
	if !slices.Equal(got, want) {
		t.Errorf("events %+v, want %+v", got, want)
	}
}

// A message counts by itself: a room is walked when its R starts, not again
// for each message that comes (the Pi budget; found by the code review).
func TestUnreadWorkBound(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{}), wasLive: true}
	s := &Session{}
	for i := 1; i <= 5000; i++ {
		st.store.ApplyMessage([]byte(from(strconv.Itoa(i), "d", "bob")))
	}
	s.syncUnread(st, func(Event) {})
	before := st.store.UnreadWork()
	for i := 5001; i <= 5100; i++ {
		st.store.ApplyMessage([]byte(from(strconv.Itoa(i), "d", "bob")))
		s.syncUnread(st, func(Event) {})
	}
	if work := st.store.UnreadWork() - before; work > 2*100 {
		t.Errorf("100 messages looked at %d messages", work)
	}
	if rs := st.reads["d"]; rs.count != 5100 {
		t.Errorf("count %d", rs.count)
	}
}

// N96: a thread that was direct, with an unread live message, keeps it
// unread when opened: its first recovery's page counts as read up to the
// first message that came live (found by the spec review: the whole page
// counted).
func TestN96_ThreadOpenedKeepsLiveUnread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T"}]}`)
		c.Notify("message", from("110", "t1", "bob"))
		if u := unreads(h)["t1"]; u != (Unread{RoomID: "t1", Count: 1}) {
			t.Fatalf("direct thread: %+v", u)
		}
		h.s.Watch("t1")
		hr := c.Take("history", `{"room_id":"t1"}`)
		c.Reply(hr.ID, page("90", "110", false, "110", "1", from("90", "t1", "bob"), from("95", "t1", "bob", "ada"), from("110", "t1", "bob")))
		if u := unreads(h)["t1"]; u != (Unread{RoomID: "t1", R: 109, Count: 1}) {
			t.Errorf("opened: %+v, want R 109 and the live message unread", u)
		}
	})
}

// N96: a failed first recovery starts R at the room's head, so the retry's
// page counts as read (found by the spec review: it counted as unread).
func TestN96_FailedThenRetryCountsAsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100, Lower: true}) {
			t.Errorf("failed: %+v", u)
		}
		h.s.Retry("a")
		hr = c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("80", "100", false, "100", "1", from("80", "a", "bob"), from("90", "a", "bob", "ada"), from("100", "a", "bob")))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100}) {
			t.Errorf("after the retry: %+v", u)
		}
	})
}

// A tracked room gets its R from its phase, not from an event: a failure
// that is not reported again (an account change after a failure) still
// settles it (found by the spec review).
func TestUnreadSettlesWithoutEvent(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{History: true}), wasLive: true,
		tracks: map[string]*track{"a": {phase: PhaseFailed, failed: true}}}
	st.store.SetTracked("a", true)
	s := &Session{}
	var got []Unread
	s.syncUnread(st, onlyUnread(&got))
	if len(got) != 1 || got[0].RoomID != "a" || !got[0].Lower {
		t.Errorf("events %+v", got)
	}
}

// A direct room that eviction trimmed, or that reconnected without
// history, may have lost unread messages: its count is a lower bound
// (found by the spec review; the M2.2f mockup's #lobby).
func TestUnreadLowerDirectIncomplete(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	if st.lower("d", 0) {
		t.Error("a direct room with all it got: lower")
	}
	st.store.MarkNoHistory("d")
	if !st.lower("d", 0) {
		t.Error("a direct room after a reconnect without history: exact")
	}
}

// N96: a message applied with a direct room's first recovery (the buffer
// of live records comes with the page) counts as read, as what any room
// holds after its first recovery does; it cannot be told from the page
// (found by the re-check of the review fixes).
func TestN96_AppliedWithRecoveryCountsAsRead(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{History: true}), wasLive: true, userID: "ada",
		tracks: map[string]*track{"t": {phase: PhaseDirect}}}
	s := &Session{}
	st.store.ApplyMessage([]byte(from("90", "t", "ada")))
	s.syncUnread(st, func(Event) {}) // direct: R 0, nothing unread (yours)
	st.store.SetTracked("t", true)
	st.store.ApplyMessage([]byte(from("110", "t", "bob")))
	st.tracks["t"].phase = PhaseLive
	var got []Unread
	s.syncUnread(st, onlyUnread(&got))
	if len(got) != 1 || got[0].R != 110 || got[0].Count != 0 {
		t.Errorf("events %+v, want R 110, nothing unread", got)
	}
}

// Before the first Live the store's changes are dropped, not kept: they
// would grow with each message (found by the re-check).
func TestUnreadChangesDroppedBeforeLive(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	s := &Session{}
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	s.syncUnread(st, func(Event) {})
	n := 0
	st.store.TakeChanged(func(string, store.LogID) { n++ })
	if n != 0 || len(st.reads) != 0 {
		t.Errorf("%d changes kept, %d read states", n, len(st.reads))
	}
}

func TestN96_RoomJoinedWhileRunningCountsAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		unreads(h)
		// Added to b: what it holds counts as unread, whether it came
		// before its first recovery ended or with it (agreed after #70).
		c.Notify("room_update", `{"joined":[`+roomRec("b", "20", "1")+`]}`)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Notify("message", from("30", "b", "bob"))
		c.Reply(hr.ID, page("10", "20", false, "20", "1", from("10", "b", "bob", "ada"), from("20", "b", "ada")))
		if u := unreads(h)["b"]; u != (Unread{RoomID: "b", Count: 2, Mentions: 1}) {
			t.Errorf("a room joined while running: %+v", u)
		}
		c.Notify("message", from("40", "b", "bob"))
		if u := unreads(h)["b"]; u != (Unread{RoomID: "b", Count: 3, Mentions: 1}) {
			t.Errorf("then a live message: %+v", u)
		}
	})
}

func TestN96_RoomJoinedWhileDisconnectedCountsAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		unreads(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "20", "1")), nil)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("10", "20", false, "20", "1", from("10", "b", "bob"), from("20", "b", "bob")))
		got := unreads(h)
		if u := got["b"]; u != (Unread{RoomID: "b", Count: 2}) {
			t.Errorf("a room joined while disconnected: %+v", u)
		}
		if u, ok := got["a"]; ok {
			t.Errorf("a room listed before changed: %+v", u)
		}
	})
}

func TestN96_NewAccountListingIsAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		unreads(h)
		c.Close()
		c = srv.Accept()
		c.SendServer(histServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"eve"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("b", "20", "1")))
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("10", "20", false, "20", "1", from("10", "b", "bob"), from("20", "b", "bob")))
		// The new account's first listing is its start: what b holds is
		// read, as at a start.
		if u := unreads(h)["b"]; u != (Unread{RoomID: "b", R: 20}) {
			t.Errorf("another account's room: %+v", u)
		}
	})
}

// Found by the code review: a room without a track at a later listing,
// as on a server that had no history, was taken for one joined meanwhile.
func TestN96_HistoryGainedIsNotAJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, roomsServer, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(histServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "20", "1")))
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("10", "20", false, "20", "1", from("10", "a", "bob"), from("20", "a", "bob")))
		if u := unreads(h)["a"]; u.R != 20 || u.Count != 0 {
			t.Errorf("a room listed at start, history gained: %+v", u)
		}
	})
}

// Found by the code review: a room_update that names a room listed at
// start, before its first recovery ended, is not a join.
func TestN96_JoinedAgainIsNotAJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Notify("room_update", `{"joined":[`+roomRec("a", "100", "1")+`]}`)
		c.Reply(hr.ID, page("90", "100", false, "100", "1", from("90", "a", "bob"), from("100", "a", "bob")))
		if u := unreads(h)["a"]; u != (Unread{RoomID: "a", R: 100}) {
			t.Errorf("a room listed at start: %+v", u)
		}
	})
}

// Found by the code review: a room joined while running that restarts on
// another log (N3) during its first recovery still counts all as unread.
func TestN96_JoinedRoomRestartedStaysJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		unreads(h)
		c.Notify("room_update", `{"joined":[`+roomRec("b", "20", "1")+`]}`)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("15", "20", true, "20", "1", from("15", "b", "bob"), from("20", "b", "bob")))
		synctest.Wait()
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "10", "1")), nil)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("5", "10", false, "10", "1", from("5", "b", "bob"), from("10", "b", "bob")))
		waitFor[RoomRestarted](h)
		if u := unreads(h)["b"]; u.R != 0 || u.Count != 2 {
			t.Errorf("a joined room restarted: %+v", u)
		}
	})
}

// Found by the code review: leaving a room that is not tracked forgets its
// R, so joining it again counts all it holds.
func TestN96_LeftUntrackedRoomForgetsR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, roomsServer, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		c.Notify("message", from("5", "a", "bob"))
		unreads(h)
		h.s.Read("a", 5)
		unreads(h)
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		synctest.Wait()
		inspect(h, func(*store.Store) {})
		if rs := h.s.st.reads["a"]; rs != nil && rs.r != 0 {
			t.Errorf("left, R kept: %+v", rs.r)
		}
	})
}

// Found by the re-check of the review fixes: a joined room read since is
// not a join after a restart on another log (N3).
func TestN96_JoinedRoomReadThenRestartedIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("100", "100", false, "100", "1", from("100", "a", "bob")))
		unreads(h)
		c.Notify("room_update", `{"joined":[`+roomRec("b", "20", "1")+`]}`)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("15", "20", false, "20", "1", from("15", "b", "bob"), from("20", "b", "bob")))
		unreads(h)
		h.s.Read("b", 20)
		unreads(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "10", "1")), nil)
		hr = c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("5", "10", false, "10", "1", from("5", "b", "bob"), from("10", "b", "bob")))
		waitFor[RoomRestarted](h)
		if u := unreads(h)["b"]; u.R != 10 || u.Count != 0 {
			t.Errorf("a joined room read, then restarted: %+v", u)
		}
	})
}

// onlyUnread is an emit that keeps the Unread events in got.
func onlyUnread(got *[]Unread) func(Event) {
	return func(e Event) {
		if u, ok := e.(Unread); ok {
			*got = append(*got, u)
		}
	}
}
