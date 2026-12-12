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

// N96: a direct room (a thread not opened) with no latest_log_id holds
// only what came live in this process: its watermark is 0 (markRoom), so
// every message counts.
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

// N96: a thread that comes in a room_update's joined takes its watermark
// from that record's latest_log_id: a live edit of an older message is
// read, a message created after counts. (A thread that already has a
// provisional mark is TestN127_ProvisionalThreadThenJoined.)
func TestN96_JoinedThreadWatermarkFromRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}]}`)
		c.Notify("message", `{"message_id":"90","log_id":"131","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"edited"}}`)
		if u := unreads(h)["t1"]; u.Count != 0 {
			t.Errorf("joined thread, an edit of an older message: %+v, want nothing unread", u)
		}
		c.Notify("message", from("140", "t1", "bob"))
		if u := unreads(h)["t1"]; u.Count != 1 {
			t.Errorf("joined thread, a new message: %+v, want 1 unread", u)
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
	st := &sessionState{store: store.New(store.Config{}), wasLive: true, noRooms: true}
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
	st := &sessionState{store: store.New(store.Config{}), wasLive: true, noRooms: true}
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

// N96 (fix-thread-edit-unread): a direct room (a thread not opened)
// listed at start holds messages from before this process, up to its
// latest_log_id then. A live edit of one of them is not a new message: it
// counts as unread neither before the thread is opened nor after, so the
// divider does not go above the thread's oldest message (found by hand,
// 2026-12-10). A message created after the listing, and an edit of it,
// still count.
func TestN96_DirectRoomEditOfOlderMessageIsRead(t *testing.T) {
	thread := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), thread), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("", "", false, "100", "1"))
		synctest.Wait()
		// bob edits message 90, from before the start.
		c.Notify("message", `{"message_id":"90","log_id":"131","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"edited"}}`)
		if u := unreads(h)["t1"]; u.Count != 0 || u.Mentions != 0 {
			t.Errorf("unopened thread after an edit of an older message: %+v, want nothing unread", u)
		}
		h.s.Watch("t1")
		ht := c.Take("history", `{"room_id":"t1"}`)
		c.Reply(ht.ID, page("90", "131", false, "131", "1",
			`{"message_id":"90","log_id":"131","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"edited"}}`,
			from("110", "t1", "bob"), from("120", "t1", "bob")))
		if u := unreads(h)["t1"]; u.Count != 0 || u.R < 120 {
			t.Errorf("opened: %+v, want R at 120 or above and nothing unread", u)
		}
		// A message created after the start counts, and so does its edit
		// while unread.
		c.Notify("message", from("140", "t1", "bob"))
		c.Notify("message", `{"message_id":"140","log_id":"141","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"edited"}}`)
		if u := unreads(h)["t1"]; u.Count != 1 {
			t.Errorf("a new message and its edit: %+v, want 1 unread", u)
		}
	})
}

// N96 (fix-thread-edit-unread): messages moved into a thread before the
// start come with its parent's first recovery, after the first Live
// (§4.4: the moved snapshot names the thread, prev_room_id the parent).
// The thread is not opened, so its first count (direct-start) walks all
// it holds: a moved message whose message_id is at or below the thread's
// latest_log_id in the listing is read, at that count and after the
// thread is opened (seen at every start, 2026-12-11). A thread whose
// first change is a message created after the start still counts it.
func TestN96_DirectStartMovedOlderMessageIsRead(t *testing.T) {
	t1 := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}`
	t2 := `{"room_id":"t2","log_id":"102","parent_room_id":"a","title":"T2","latest_log_id":"120","history_log_id":"1"}`
	moved := `{"message_id":"50","log_id":"115","room_id":"t1","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1"), t1, t2), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
		synctest.Wait()
		if u := unreads(h)["t1"]; u.Count != 0 || u.Mentions != 0 {
			t.Errorf("unopened thread after its parent's first recovery: %+v, want nothing unread", u)
		}
		// The guard: a new message is the first change of t2.
		c.Notify("message", from("130", "t2", "bob"))
		if u := unreads(h)["t2"]; u.Count != 1 {
			t.Errorf("unopened thread, a new message first: %+v, want 1 unread", u)
		}
		h.s.Watch("t1")
		ht := c.Take("history", `{"room_id":"t1"}`)
		c.Reply(ht.ID, page("101", "120", false, "120", "1", moved,
			from("118", "t1", "bob"), from("120", "t1", "bob")))
		if u := unreads(h)["t1"]; u.Count != 0 || u.R < 120 {
			t.Errorf("opened: %+v, want R at 120 or above and nothing unread", u)
		}
		c.Notify("message", from("140", "t1", "bob"))
		if u := unreads(h)["t1"]; u.Count != 1 {
			t.Errorf("opened, a new message: %+v, want 1 unread", u)
		}
	})
}

// N96 (fix-thread-edit-unread, as apron-web's watermark): a thread made
// while running, from messages moved out of its parent (§4.4), starts at
// the newest position known when the session first sees it: its
// latest_log_id in the room_update, from its record (§4.2.3). The old
// messages moved in after it keep their message_ids, below that, and
// count as read; a message created after that counts.
func TestN96_ThreadMadeWhileRunningMovedInIsRead(t *testing.T) {
	m50 := `{"message_id":"50","log_id":"152","room_id":"t2","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	m60 := `{"message_id":"60","log_id":"153","room_id":"t2","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"updated":[{"room_id":"t2","log_id":"150","parent_room_id":"a","title":"T2","latest_log_id":"150","history_log_id":"1"}]}`)
		c.Notify("message", m50)
		c.Notify("message", m60)
		if u := unreads(h)["t2"]; u.Count != 0 || u.Mentions != 0 {
			t.Errorf("thread made while running, old messages moved in: %+v, want nothing unread", u)
		}
		c.Notify("message", from("160", "t2", "bob"))
		if u := unreads(h)["t2"]; u.Count != 1 {
			t.Errorf("a new message: %+v, want 1 unread", u)
		}
	})
}

// wmState is a sessionState with a store, for the watermark tests: rooms
// are applied as a listing frame gives them, and sync runs syncUnread.
func wmState() (st *sessionState, room func(id, latest string), sync func() map[string]Unread) {
	st = &sessionState{store: store.New(store.Config{}), wasLive: true, userID: "ada"}
	s := &Session{}
	room = func(id, latest string) {
		rec := `{"room_id":"` + id + `","log_id":"1","parent_room_id":"a","title":"T"`
		if latest != "" {
			rec += `,"latest_log_id":"` + latest + `"`
		}
		st.store.ApplyRoom([]byte(rec+`}`), store.FromFrame)
		st.markRoom(id)
	}
	sync = func() map[string]Unread {
		var got []Unread
		s.syncUnread(st, onlyUnread(&got))
		out := map[string]Unread{}
		for _, u := range got {
			out[u.RoomID] = u
		}
		return out
	}
	return st, room, sync
}

// N96: the watermark is the greater of the record's latest_log_id and the
// newest message held when the room is first seen, and fixed then.
func TestN96_WatermarkIsFixedWhenTaken(t *testing.T) {
	st, room, sync := wmState()
	st.store.ApplyMessage([]byte(from("130", "t1", "bob")))
	room("t1", "120") // a message newer than its latest_log_id is held
	room("t2", "120")
	st.store.ApplyMessage([]byte(from("140", "t2", "bob")))
	st.markRoom("t2") // taken already: the message above does not raise it
	if st.marks["t1"] != 130 || st.marks["t2"] != 120 {
		t.Errorf("watermarks %v, want t1 130, t2 120", st.marks)
	}
	st.store.ApplyMessage([]byte(from("125", "t1", "bob")))
	if u := sync(); u["t1"].Count != 0 || u["t1"].R != 130 || u["t2"].Count != 1 || u["t2"].R != 120 {
		t.Errorf("counts %+v", u)
	}
}

// N96: a room in the listing without a latest_log_id, and no message held,
// starts at 0: what comes counts.
func TestN96_WatermarkWithoutLatestStartsAtZero(t *testing.T) {
	st, room, sync := wmState()
	room("t1", "")
	if w, ok := st.marks["t1"]; !ok || w != 0 {
		t.Fatalf("watermarks %v, want t1 at 0", st.marks)
	}
	st.store.ApplyMessage([]byte(from("50", "t1", "bob")))
	if u := sync()["t1"]; u.R != 0 || u.Count != 1 {
		t.Errorf("room without a latest_log_id: %+v, want R 0, 1 unread", u)
	}
}

// N96 (F3): a message moved into a thread whose message_id is above its
// watermark counts, as in the web client; one below does not.
func TestN96_MovedInAboveWatermarkCounts(t *testing.T) {
	st, room, sync := wmState()
	room("t1", "120")
	st.store.ApplyMessage([]byte(`{"message_id":"150","log_id":"160","room_id":"t1","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`))
	st.store.ApplyMessage([]byte(`{"message_id":"60","log_id":"161","room_id":"t1","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`))
	if u := sync()["t1"]; u.Count != 1 || u.R != 120 {
		t.Errorf("moved in, one above the watermark: %+v, want 1 unread at R 120", u)
	}
}

// N96 (F5): leaving a room forgets its watermark: it is taken again when
// the room is next first seen, from its new record.
func TestN96_WatermarkForgottenOnLeave(t *testing.T) {
	st, room, _ := wmState()
	room("t1", "120")
	st.leftRead("t1", "left")
	if _, ok := st.marks["t1"]; ok {
		t.Fatalf("watermark kept after leaving: %v", st.marks)
	}
	room("t1", "300")
	if st.marks["t1"] != 300 {
		t.Errorf("watermark %d after seeing the room again, want 300", st.marks["t1"])
	}
}

// N96 (F5): a restart on another log (N3) forgets the watermark too.
func TestN96_WatermarkForgottenOnRestart(t *testing.T) {
	st, room, _ := wmState()
	room("t1", "120")
	st.restartRead("t1")
	if _, ok := st.marks["t1"]; ok {
		t.Errorf("watermark kept after a restart on another log: %v", st.marks)
	}
}

// N96 (N37): a room the store evicted loses its watermark with its read
// state, so the marks stay bounded by the rooms held, and the room, listed
// again, takes a new one from its new record.
func TestN96_WatermarkDroppedWithEvictedRoom(t *testing.T) {
	st, room, sync := wmState()
	st.store = store.New(store.Config{Limits: store.Limits{Rooms: 1}})
	room("t1", "120")
	room("t2", "130")
	room("t3", "140")
	sync()
	if rep := st.store.Evict(); len(rep.Dropped) == 0 {
		t.Fatal("the store evicted no room")
	}
	sync()
	for id := range st.marks {
		if _, ok := st.store.Room(id); !ok {
			t.Errorf("watermark of evicted room %s kept: %v", id, st.marks)
		}
	}
	if len(st.marks) > 1 {
		t.Errorf("watermarks %v, want at most the one room held", st.marks)
	}
	for _, id := range []string{"t1", "t2", "t3"} {
		if _, ok := st.store.Room(id); ok {
			continue
		}
		room(id, "500")
		if st.marks[id] != 500 {
			t.Errorf("room %s listed again: watermark %d, want 500", id, st.marks[id])
		}
	}
}

// N127 (spec review's probe): a thread no listing or room_update names yet
// still gets a watermark at its first counted change: the moved snapshots
// in its parent's history are the newest it holds, and read. Its record,
// when it comes, takes the mark again from latest_log_id, so a message
// moved in after it (below that) is read too; a new one counts.
func TestN127_RoomWithoutRecordTakesWatermarkAtFirstChange(t *testing.T) {
	moved := `{"message_id":"50","log_id":"115","room_id":"t9","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	m60 := `{"message_id":"60","log_id":"152","room_id":"t9","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
		synctest.Wait()
		if u := unreads(h)["t9"]; u.Count != 0 {
			t.Errorf("thread with no record, a moved snapshot in the parent's history: %+v, want nothing unread", u)
		}
		c.Notify("room_update", `{"updated":[{"room_id":"t9","log_id":"150","parent_room_id":"a","title":"T9","latest_log_id":"150","history_log_id":"1"}]}`)
		c.Notify("message", m60)
		if u := unreads(h)["t9"]; u.Count != 0 {
			t.Errorf("its record, then a message moved in: %+v, want nothing unread", u)
		}
		c.Notify("message", from("160", "t9", "bob"))
		if u := unreads(h)["t9"]; u.Count != 1 {
			t.Errorf("a new message: %+v, want 1 unread", u)
		}
	})
}

// N96 (F4): after a change to another account, a direct room the session
// held starts again at 0, and a room first seen after the change gets its
// watermark.
func TestN96_WatermarkAfterAccountChange(t *testing.T) {
	st, room, sync := wmState()
	room("t1", "120")
	st.store.ApplyMessage([]byte(from("130", "t1", "bob")))
	sync() // t1 is direct with R 120 and 1 unread
	st.resetReads()
	if len(st.marks) != 0 {
		t.Fatalf("watermarks kept at the account change: %v", st.marks)
	}
	room("t2", "200") // first seen after the change
	st.store.ApplyMessage([]byte(from("150", "t2", "bob")))
	st.store.ApplyMessage([]byte(from("210", "t2", "bob")))
	u := sync()
	if u["t1"].R != 0 || u["t1"].Count != 1 {
		t.Errorf("held direct room: %+v, want R 0 (on purpose, N96)", u["t1"])
	}
	if u["t2"].R != 200 || u["t2"].Count != 1 {
		t.Errorf("room first seen after the change: %+v, want R 200, 1 unread", u["t2"])
	}
}

// N99 in a direct room (fix-thread-edit-unread): an edit that adds you to a
// message the room holds, at or below its watermark (moved in with its
// parent's recovery), is an edited mention, as the first change of the
// room; opening the thread keeps it.
func TestN99_EditedMentionInDirectRoomSurvivesOpening(t *testing.T) {
	t1 := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}`
	moved := `{"message_id":"50","log_id":"115","room_id":"t1","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1"), t1), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
		bellEvents(h)
		c.Notify("message", edit("50", "130", "t1", "bob", "ada"))
		rings, reads := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "t1", Why: WhyMention, Edited: 50}}) {
			t.Errorf("rings: %+v", rings)
		}
		want := Unread{RoomID: "t1", R: 120, Count: 1, Mentions: 1, Edited: 50, EditedMentions: 1}
		if u := reads["t1"]; u != want {
			t.Errorf("after the edit: %+v, want %+v", u, want)
		}
		h.s.Watch("t1")
		ht := c.Take("history", `{"room_id":"t1"}`)
		c.Reply(ht.ID, page("50", "130", false, "130", "1",
			edit("50", "130", "t1", "bob", "ada"), from("118", "t1", "bob"), from("120", "t1", "bob")))
		_, reads = bellEvents(h)
		if u := reads["t1"]; u.R < 120 || u.Edited != 50 || u.EditedMentions != 1 {
			t.Errorf("opened: %+v, want R at 120 or above and the edited mention kept", u)
		}
	})
}

// N99: an edit that adds you to a message an unopened thread does not hold
// is not a mark: it rings nothing and counts nothing.
func TestN99_EditedMentionOfMessageNotHeldInDirectRoom(t *testing.T) {
	t1 := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), t1), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("", "", false, "100", "1"))
		bellEvents(h)
		c.Notify("message", edit("90", "131", "t1", "bob", "ada"))
		rings, reads := bellEvents(h)
		if len(rings) != 0 || reads["t1"].Count != 0 || reads["t1"].Edited != 0 {
			t.Errorf("rings %+v, unread %+v: want nothing", rings, reads["t1"])
		}
	})
}

// N99: a direct room settled through the joined branch (joined while
// running, tracked after) keeps its edited mentions.
func TestN99_EditedMentionSurvivesSettleJoined(t *testing.T) {
	st, room, sync := wmState()
	st.store.ApplyMessage([]byte(from("90", "t1", "bob")))
	room("t1", "120")
	sync() // t1 is direct, R 120
	st.editMention("t1", 90)
	if !st.reads["t1"].edited[90] {
		t.Fatal("edited mention not noted")
	}
	st.joined = map[string]bool{"t1": true}
	st.settle("t1")
	if rs := st.reads["t1"]; rs == nil || !rs.edited[90] {
		t.Errorf("edited mentions after settle through joined: %+v, want 90 kept", rs)
	}
}

// N99 (review of fix-thread-edit-unread): an edit that adds you, as a
// direct room's first change after the first Live, rings and marks the
// message an edited mention at the room's watermark (the room has no read
// state yet: its message before the listing was dropped).
func TestN99_EditedMentionAsFirstChangeOfDirectRoom(t *testing.T) {
	t1 := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"T","latest_log_id":"120","history_log_id":"1"}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), t1), func() {
			c.Notify("message", from("110", "t1", "bob"))
		})
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("", "", false, "100", "1"))
		synctest.Wait()
		bellEvents(h)
		c.Notify("message", edit("110", "131", "t1", "bob", "ada"))
		rings, reads := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "t1", Why: WhyMention, Edited: 110}}) {
			t.Errorf("rings: %+v", rings)
		}
		if u := reads["t1"]; u != (Unread{RoomID: "t1", R: 120, Count: 1, Mentions: 1, Edited: 110, EditedMentions: 1}) {
			t.Errorf("after the edit: %+v, want R 120 and an edited mention", u)
		}
	})
}

// N127 (user, 2026-12-12): on a server without rooms (§3.4: core only,
// no record names a room), a room has no mark: its first live message
// counts, from R 0.
func TestN127_NoRoomsServerStartsAtZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		synctest.Wait()
		c.Notify("message", from("120", "r", "bob"))
		if u := unreads(h)["r"]; u.Count != 1 || u.R != 0 {
			t.Errorf("room on a server without rooms: %+v, want R 0 and 1 unread", u)
		}
	})
}

// provState is a wmState whose thread t9 got its mark provisionally: a
// moved snapshot (message 50) came first, with no record (N127). rec
// applies t9's record as a frame does, and rd gives its R and count.
func provState(t *testing.T, lim store.Limits) (st *sessionState, room func(id, latest string), sync func() map[string]Unread, rec func(latest, title string), rd func() (store.LogID, int)) {
	t.Helper()
	st, room, sync = wmState()
	if lim != (store.Limits{}) {
		st.store = store.New(store.Config{Limits: lim})
	}
	st.store.ApplyMessage([]byte(from("50", "t9", "bob")))
	sync()
	if !st.provisional["t9"] || st.marks["t9"] != 50 {
		t.Fatalf("t9 not marked provisionally at 50: %v %v", st.provisional, st.marks)
	}
	rec = func(latest, title string) {
		st.store.ApplyRoom([]byte(`{"room_id":"t9","log_id":"150","parent_room_id":"a","title":"`+title+`","latest_log_id":"`+latest+`"}`), store.FromFrame)
	}
	rd = func() (store.LogID, int) {
		rs := st.reads["t9"]
		if rs == nil {
			t.Fatal("t9 has no read state")
		}
		return rs.r, rs.count
	}
	return
}

// N127: the provisional mark is retaken once, from the first record: a
// later record of the room (a rename) does not take it again, so counts
// stay.
func TestN127_ProvisionalMarkRetakenOnce(t *testing.T) {
	st, _, sync, rec, rd := provState(t, store.Limits{})
	rec("150", "T")
	st.markRecord("t9")
	if r, n := rd(); r != 150 || n != 0 {
		t.Fatalf("after its record: R %d, count %d, want R 150, 0", r, n)
	}
	st.store.ApplyMessage([]byte(from("160", "t9", "bob")))
	sync()
	if _, n := rd(); n != 1 {
		t.Fatalf("a new message: count %d, want 1", n)
	}
	rec("150", "T renamed")
	st.markRecord("t9")
	st.store.ApplyMessage([]byte(from("170", "t9", "bob")))
	sync()
	if r, n := rd(); r != 150 || n != 2 {
		t.Errorf("after a second record: R %d, count %d, want R 150, count 2", r, n)
	}
}

// N127: R never moves back, and a room that is tracked now is not moved,
// when the record retakes a provisional mark.
func TestN127_RecordDoesNotMoveReadBackOrTrackedRoom(t *testing.T) {
	st, _, _, rec, rd := provState(t, store.Limits{})
	st.reads["t9"].read(200) // read past what the record says
	rec("150", "T")
	st.markRecord("t9")
	if r, _ := rd(); r != 200 {
		t.Errorf("R %d after a record below it, want 200", r)
	}
	st2, _, _, rec2, rd2 := provState(t, store.Limits{})
	st2.settle("t9") // opened: tracked now, R at what it holds
	if st2.reads["t9"].direct {
		t.Fatal("settle left t9 direct")
	}
	rec2("150", "T")
	st2.markRecord("t9")
	if r, _ := rd2(); r != 50 {
		t.Errorf("tracked room's R %d after its record, want 50", r)
	}
}

// N127: the provisional flag goes where the mark goes. A stale flag would,
// when the record reaches the store without markRecord (history's rooms),
// retake the mark at the next updated and wipe the counts.
func TestN127_ProvisionalFlagGoesWithMark(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lim   store.Limits
		clear func(st *sessionState, sync func() map[string]Unread, room func(id, latest string))
	}{
		{"left", store.Limits{}, func(st *sessionState, _ func() map[string]Unread, _ func(string, string)) { st.leftRead("t9", "left") }},
		{"restart", store.Limits{}, func(st *sessionState, _ func() map[string]Unread, _ func(string, string)) { st.restartRead("t9") }},
		{"evicted", store.Limits{Rooms: 1}, func(st *sessionState, sync func() map[string]Unread, room func(string, string)) {
			room("x1", "10")
			if rep := st.store.Evict(); !slices.Contains(rep.Dropped, "t9") {
				t.Fatalf("t9 not evicted: %v", rep.Dropped)
			}
			sync()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, room, sync, rec, rd := provState(t, tc.lim)
			tc.clear(st, sync, room)
			// The record and a message come with a history page (no
			// markRecord); the room starts at its mark.
			rec("150", "T")
			st.store.ApplyMessage([]byte(from("155", "t9", "bob")))
			sync()
			st.store.ApplyMessage([]byte(from("160", "t9", "bob")))
			sync()
			if r, n := rd(); r != 155 || n != 1 {
				t.Fatalf("R %d, count %d, want R 155, 1 unread", r, n)
			}
			rec("150", "T renamed")
			st.markRecord("t9")
			if r, n := rd(); r != 155 || n != 1 {
				t.Errorf("after an updated: R %d, count %d, want R 155, 1 unread", r, n)
			}
		})
	}
}

// N127: the account change clears the flag too: the held direct room
// starts at 0 on purpose, and its record does not move it.
func TestN127_ProvisionalFlagGoesAtAccountChange(t *testing.T) {
	st, _, sync, rec, rd := provState(t, store.Limits{})
	st.resetReads()
	sync()
	rec("150", "T")
	st.markRecord("t9")
	sync()
	if r, n := rd(); r != 0 || n != 1 {
		t.Errorf("R %d, count %d, want R 0 and 1 unread", r, n)
	}
}

// provServer starts a server whose parent a holds, in its first history
// page, a snapshot of message 50 moved into thread t9, which no record
// names yet: t9 starts provisionally at 50 (N127).
func provServer(t *testing.T) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	moved := `{"message_id":"50","log_id":"115","room_id":"t9","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	connect(t, c, listing(roomRec("a", "120", "1")), nil)
	ha := c.Take("history", `{"room_id":"a"}`)
	c.Reply(ha.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
	synctest.Wait()
	if u := unreads(h)["t9"]; u.Count != 0 {
		t.Fatalf("t9 before its record: %+v", u)
	}
	return srv, h, c
}

const (
	t9Record  = `{"room_id":"t9","log_id":"150","parent_room_id":"a","title":"T9","latest_log_id":"150","history_log_id":"1"}`
	t9Moved60 = `{"message_id":"60","log_id":"152","room_id":"t9","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
)

// N127: a thread started provisionally and then named by a room_update's
// joined takes its mark from the record: a message moved in below its
// latest_log_id is read, one created after counts.
func TestN127_ProvisionalThreadThenJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := provServer(t)
		c.Notify("room_update", `{"joined":[`+t9Record+`]}`)
		c.Notify("message", t9Moved60)
		if u := unreads(h)["t9"]; u.Count != 0 {
			t.Errorf("joined, then a message moved in: %+v, want nothing unread", u)
		}
		c.Notify("message", from("160", "t9", "bob"))
		if u := unreads(h)["t9"]; u.Count != 1 {
			t.Errorf("a new message: %+v, want 1 unread", u)
		}
	})
}

// N127: a thread started provisionally and then named by the listing of a
// reconnect takes its mark from the record.
func TestN127_ProvisionalThreadThenRelisted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := provServer(t)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1"), t9Record), nil)
		synctest.Wait()
		c.Notify("message", t9Moved60)
		if u := unreads(h)["t9"]; u.Count != 0 {
			t.Errorf("relisted, then a message moved in: %+v, want nothing unread", u)
		}
		c.Notify("message", from("160", "t9", "bob"))
		if u := unreads(h)["t9"]; u.Count != 1 {
			t.Errorf("a new message: %+v, want 1 unread", u)
		}
	})
}

// N99: an edit that adds you starts no read state before the first Live,
// nor in a room that is tracked.
func TestN99_EditMentionStartsDirectRoomOnlyWhenLive(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(st *sessionState)
		want bool
	}{
		{"live", func(*sessionState) {}, true},
		{"before first Live", func(st *sessionState) { st.wasLive = false }, false},
		{"tracked", func(st *sessionState) { st.tracks = map[string]*track{"t1": {phase: PhaseLive}} }, false},
		{"direct phase", func(st *sessionState) { st.tracks = map[string]*track{"t1": {phase: PhaseDirect}} }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, room, _ := wmState()
			room("t1", "120")
			st.store.ApplyMessage([]byte(from("110", "t1", "bob")))
			tc.mut(st)
			st.editMention("t1", 110)
			if got := st.reads["t1"] != nil; got != tc.want {
				t.Errorf("read state started: %v, want %v", got, tc.want)
			}
		})
	}
}

// N127: a server frame that adds rooms later (§3.1) ends the no-rooms
// fallback: the relisted room takes marks again, and a moved snapshot in
// its history is read.
func TestN127_RoomsAppearingEndsNoRoomsFallback(t *testing.T) {
	moved := `{"message_id":"50","log_id":"115","room_id":"t9","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		synctest.Wait()
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
		synctest.Wait()
		if u := unreads(h)["t9"]; u.Count != 0 {
			t.Errorf("thread after rooms appeared: %+v, want nothing unread", u)
		}
	})
}

// N127: a server frame that drops rooms (§3.1) starts the fallback: a room
// first seen after it counts from R 0.
func TestN127_RoomsDisappearingStartsNoRoomsFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		synctest.Wait()
		c.Notify("message", from("130", "r", "bob"))
		if u := unreads(h)["r"]; u.Count != 1 || u.R != 0 {
			t.Errorf("room after rooms disappeared: %+v, want R 0 and 1 unread", u)
		}
	})
}
