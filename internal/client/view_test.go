package client

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// views drains the events that have arrived and returns the RoomViews.
func views(h *harness) []RoomView {
	synctest.Wait()
	var out []RoomView
	for {
		select {
		case e := <-h.events:
			if v, ok := e.(RoomView); ok {
				out = append(out, v)
			}
		default:
			return out
		}
	}
}

// ids is the message ids of a view's message rows.
func ids(v RoomView) []store.LogID {
	var out []store.LogID
	for _, r := range v.Rows {
		if r.Kind == store.RowMessage {
			out = append(out, r.Msg.ID)
		}
	}
	return out
}

// msgRows is a view's message rows.
func msgRows(v RoomView) []ViewRow {
	return slices.DeleteFunc(slices.Clone(v.Rows), func(r ViewRow) bool { return r.Kind != store.RowMessage })
}

// The watched room's rows reach the UI as RoomView snapshots
// (docs/DESIGN.md §3): at once on Watch, and after each change, with the
// reactions and the reply target that the row draws (§3.5.4, §4.7).
func TestWatchSendsRoomView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		vs := views(h)
		if len(vs) != 1 || vs[0].RoomID != "a" || vs[0].You != "ada" || len(ids(vs[0])) != 0 {
			t.Fatalf("on Watch: %+v", vs)
		}
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		vs = views(h)
		if len(vs) != 1 || !slices.Equal(ids(vs[0]), []store.LogID{101}) {
			t.Fatalf("after a message: %+v", vs)
		}
		c.Notify("reactions", `{"log_id":"102","message_id":"101","room_id":"a","reactions":[{"from":{"user_id":"ada"},"emojis":["🎉"]}]}`)
		c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"a","from":{"user_id":"u"},"body":{"text":"re"},"reply_to":{"message_id":"101"}}`)
		c.Notify("message", `{"message_id":"104","log_id":"104","room_id":"a","from":{"user_id":"u"},"body":{"text":"re"},"reply_to":{"message_id":"9"}}`)
		time.Sleep(ViewEvery)
		vs = views(h)
		if len(vs) == 0 {
			t.Fatal("no view after reactions and replies")
		}
		v := vs[len(vs)-1]
		if !slices.Equal(ids(v), []store.LogID{101, 103, 104}) {
			t.Fatalf("rows %v", ids(v))
		}
		rows := msgRows(v)
		if r := rows[0].Reactions; len(r) != 1 || r[0].Emoji != "🎉" || !slices.Equal(r[0].UserIDs, []string{"ada"}) {
			t.Errorf("reactions %+v", r)
		}
		if rp := rows[1].Reply; rp == nil || rp.ID != 101 {
			t.Errorf("reply target %+v", rp)
		}
		if rp := rows[2].Reply; rp != nil || rows[2].Msg.ReplyTo != 9 {
			t.Errorf("a target not held: %+v, ReplyTo %d", rp, rows[2].Msg.ReplyTo)
		}
	})
}

// A change elsewhere sends no RoomView, and a burst of changes sends at
// most one view per ViewEvery: the last one holds them all.
func TestRoomViewCoalesced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		views(h)
		c.Notify("message", m("101", "101", "b"))
		time.Sleep(ViewEvery)
		if vs := views(h); len(vs) != 0 {
			t.Errorf("a message in another room sent %d views", len(vs))
		}
		for i := range 20 {
			id := fmt.Sprint(110 + i)
			c.Notify("message", m(id, id, "a"))
		}
		synctest.Wait()
		first := views(h)
		time.Sleep(ViewEvery)
		later := views(h)
		if len(first)+len(later) > 2 || len(later) != 1 || len(ids(later[0])) != 20 {
			t.Errorf("a burst: %d views at once, %d later, last %v", len(first), len(later), later)
		}
	})
}

// Watch between connections sends the stored rows at once: switching rooms
// while reconnecting shows what is held (docs/DESIGN.md §5.5 keeps the
// store). Watch("") stops the views.
func TestWatchBetweenConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("101", "101", "a"))
		synctest.Wait()
		c.Close()
		h.nextBackoff()
		h.s.Watch("a")
		vs := views(h)
		if len(vs) != 1 || !slices.Equal(ids(vs[0]), []store.LogID{101}) {
			t.Errorf("between connections: %+v", vs)
		}
		h.s.Watch("")
		if vs := views(h); len(vs) != 0 {
			t.Errorf("Watch(\"\") sent %+v", vs)
		}
	})
}

// The view is built at most every ViewEvery however many frames come, and
// not again while nothing comes; the coalescing timer is one, not one more
// per view (found by the code review).
func TestRoomViewWorkBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		views(h)
		var before int
		onLoop(h, func(l *loop) { before = l.st.view.builds })
		for i := range 100 {
			id := fmt.Sprint(200 + i)
			c.Notify("message", m(id, id, "b"))
			time.Sleep(time.Millisecond)
		}
		time.Sleep(10 * ViewEvery)
		onLoop(h, func(l *loop) {
			// 100 ms of frames, then quiet: about 100/33 builds, plus the
			// one after the last frame.
			if n := l.st.view.builds - before; n > 6 {
				t.Errorf("%d views built for 100 frames of another room", n)
			}
			if n := len(l.timers); n > 2 {
				t.Errorf("%d timers kept", n)
			}
		})
		if vs := views(h); len(vs) != 0 {
			t.Errorf("another room's frames sent %d views", len(vs))
		}
	})
}

// §4.4: a tombstone shows no reactions, nor "+N more" (found by the spec
// review).
func TestRoomViewTombstoneHidesReactions(t *testing.T) {
	st := store.New(store.Config{Limits: store.Limits{ReactionSets: 1}})
	st.ApplyMessage(jsontext.Value(m("101", "101", "a")))
	st.ApplyReactions(jsontext.Value(`{"log_id":"102","message_id":"101","room_id":"a","reactions":[{"from":{"user_id":"u1"},"emojis":["🎉"]},{"from":{"user_id":"u2"},"emojis":["🎉"]}]}`))
	if rows := msgRows(roomView(st, "a", "ada")); len(rows) != 1 || rows[0].NotKept != 1 {
		t.Fatalf("before the tombstone: %+v", rows)
	}
	st.ApplyMessage(jsontext.Value(`{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"u"},"deleted":true}`))
	rows := msgRows(roomView(st, "a", "ada"))
	if len(rows) != 1 || !rows[0].Msg.Deleted || rows[0].Reactions != nil || rows[0].NotKept != 0 {
		t.Errorf("tombstone row %+v", rows)
	}
}

// N84: after a change to another account, the watched room shows no rows
// until the rooms are listed for it, also between connections: they may be
// the previous identity's (§3.3.3; found by the spec review). The same
// account under a new user_id (N70) keeps them.
func TestN84_NoRowsUntilListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || vs[len(vs)-1].You != "bob" || len(vs[len(vs)-1].Rows) != 0 || vs[len(vs)-1].Mode != store.Loading {
			t.Fatalf("before the listing: %+v", vs)
		}
		c.Close()
		h.nextBackoff()
		h.s.Watch("a")
		if vs := views(h); len(vs) != 1 || len(vs[0].Rows) != 0 {
			t.Errorf("between connections: %+v", vs)
		}
		_ = rl // never answered: the connection ends first
	})
}

func TestN84_SameAccountKeepsRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"ada2","name":"Ada"},"old":{"user_id":"ada"}}`)
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || vs[len(vs)-1].You != "ada2" || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{101}) {
			t.Errorf("same account: %+v", vs)
		}
	})
}

// N84: when no listing will come for the new account (room_list
// unsupported, N62), the previous identity's rooms go and the pane shows
// rows again, the new account's (found by the re-check of the review
// fixes: the rows stayed hidden for the session).
func TestN84_UnsupportedListingShowsRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.ReplyError(rl.ID, -32601, "unsupported")
		c.Notify("message", m("130", "130", "a"))
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{130}) {
			t.Fatalf("after an unsupported listing: %+v", vs)
		}
	})
}

// The watched room is the store's room in view, at the bottom, so
// eviction trims other rooms first (docs/DESIGN.md §4.6; owed by d1's spec
// review).
func TestWatchSetsStoreView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		inView := func() (room string) {
			synctest.Wait()
			inspect(h, func(s *store.Store) { room = s.ViewRoom() })
			return room
		}
		if r := inView(); r != "" {
			t.Fatalf("before Watch: %q", r)
		}
		h.s.Watch("a")
		if r := inView(); r != "a" {
			t.Errorf("after Watch(a): %q", r)
		}
		h.s.Watch("b")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		if r := inView(); r != "b" {
			t.Errorf("after Watch(b): %q", r)
		}
		h.s.Watch("")
		if r := inView(); r != "" {
			t.Errorf("after Watch(\"\"): %q", r)
		}
	})
}

// Watched before the first frame, when there is no store yet: the store
// learns it once the server frame makes one (M2.2d2 spec review).
func TestWatchBeforeStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		h.s.Watch("a")
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		time.Sleep(ViewEvery)
		synctest.Wait()
		var room string
		inspect(h, func(s *store.Store) { room = s.ViewRoom() })
		if room != "a" {
			t.Errorf("in view: %q", room)
		}
	})
}

const openThreadRec = `{"room_id":"t","log_id":"5","parent_room_id":"a","latest_log_id":"9","history_log_id":"1"}`

// §4.3.5 "a thread loads when the user opens it" (docs/DESIGN.md §6.3):
// watching a joined thread loads its history, and from then on it
// recovers after a reconnect like a top-level room (found by hand on #60:
// a thread's pane stayed empty).
func TestWatchOpensThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(openThreadRec), nil)
		noRequest(t, c, "history")
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("9", "9", false, "9", "1", m("9", "9", "t")))
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{9}) {
			t.Fatalf("the thread's view: %+v", vs)
		}
		if p := phaseOf(h, "t"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
		h.s.Watch("a")
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(`{"room_id":"t","log_id":"5","parent_room_id":"a","latest_log_id":"12","history_log_id":"1"}`), nil)
		c.Take("history", `{"room_id":"t"}`)
	})
}

// A thread watched before the first connection is tracked by its listing.
func TestWatchOpensThreadBeforeListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		h.s.Watch("t")
		c := srv.Accept()
		connect(t, c, listing(openThreadRec), nil)
		c.Take("history", `{"room_id":"t"}`)
	})
}

// A thread that is not joined is never tracked (V-P-8), watched or not:
// its updates come without its messages.
func TestWatchUnjoinedThreadStaysDirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"updated":[{"room_id":"t2","log_id":"220","parent_room_id":"a","title":"T","latest_log_id":"220"}]}`)
		synctest.Wait()
		h.s.Watch("t2")
		synctest.Wait()
		noRequest(t, c, "history")
		if p := phaseOf(h, "t2"); p != PhaseDirect {
			t.Errorf("phase %v", p)
		}
	})
}

// Messages that came live while the thread was not opened stay in view
// once it is: messages in a thread move no latest_log_id (§4.2.3), so the
// listing's head is behind them (found by the code review).
func TestN91_OpenThreadHeadIncludesLiveRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(openThreadRec), nil)
		c.Notify("message", m("10", "10", "t"))
		c.Notify("message", m("11", "11", "t"))
		synctest.Wait()
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t","before":"11"}`)
		c.Reply(hr.ID, page("9", "11", false, "11", "1", m("9", "9", "t"), m("10", "10", "t"), m("11", "11", "t")))
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{9, 10, 11}) {
			t.Fatalf("the thread's view: %+v", vs)
		}
		if tip := tipOf(t, h, "t"); tip.Hi != 11 {
			t.Errorf("T %d, want 11", tip.Hi)
		}
	})
}

// N91: a thread that took more live messages than a room keeps
// (RoomMessages) while it was direct asks for its newest page from the
// newest of them, so no trimmed record lies inside its coverage (found by
// the spec review).
func TestN91_OpenThreadAfterTrim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(openThreadRec), nil)
		lim := store.DefaultLimits()
		top := 10 + lim.RoomMessages + 5
		flood(h, c, "t", 10, top)
		h.s.Watch("t")
		c.Take("history", fmt.Sprintf(`{"room_id":"t","before":"%d"}`, top))
	})
}

// N91: opening a thread sends it again, tracked, so the sidebar shows …
// while it loads (found by the code review).
func TestN91_OpenedThreadSentTracked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(openThreadRec), nil)
		collect(h)
		h.s.Watch("t")
		c.Take("history", `{"room_id":"t"}`)
		tracked := false
		for _, rl := range eventsOf[RoomList](collect(h)) {
			for _, r := range rl.Rooms {
				tracked = tracked || r.ID == "t" && r.Tracked
			}
		}
		if !tracked {
			t.Error("no RoomList with the thread tracked")
		}
	})
}

// N91: a thread stays opened until it is left or the account changes;
// joined again or listed for another account, it waits to be watched.
func TestN91_OpenedUntilLeftOrAccountChange(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(c *fakeserver.Conn)
	}{
		{"left and joined", func(c *fakeserver.Conn) {
			c.Notify("room_update", `{"left":[{"room_id":"t"}]}`)
			c.Notify("room_update", `{"joined":[`+openThreadRec+`]}`)
		}},
		{"another account", func(c *fakeserver.Conn) {
			c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, listing(roomRec("a", "100", "1"), openThreadRec))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				connect(t, c, listing(roomRec("a", "100", "1"), openThreadRec), nil)
				hr := c.Take("history", `{"room_id":"a"}`)
				c.Reply(hr.ID, page("", "", false, "100", "1"))
				h.s.Watch("t")
				hr = c.Take("history", `{"room_id":"t"}`)
				c.Reply(hr.ID, page("9", "9", false, "9", "1", m("9", "9", "t")))
				h.s.Watch("a")
				synctest.Wait()
				tc.change(c)
				noRequest(t, c, "history")
				if p := phaseOf(h, "t"); p != PhaseDirect {
					t.Errorf("phase %v", p)
				}
			})
		})
	}
}

// The pane's scroll position reaches the store (Scrolled, store.SetView):
// scrolled back, the watched room keeps its messages past RoomMessages;
// back at the bottom, the next eviction trims it at once, with no frame
// needed (docs/DESIGN.md §4.6). A scroll alone sends no RoomView while
// nothing changed, nor builds one while nothing was trimmed (found by the
// spec review), and a new Watch starts at the bottom.
func TestScrolledReachesStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		views(h)
		var before, after int
		time.Sleep(ViewEvery) // a build would not wait for the coalescing
		onLoop(h, func(l *loop) { before = l.st.view.builds })
		h.s.Scrolled(150, 0, false)
		if vs := views(h); len(vs) != 0 {
			t.Errorf("a scroll sent %d views", len(vs))
		}
		time.Sleep(ViewEvery)
		onLoop(h, func(l *loop) { after = l.st.view.builds })
		// The first read is a command, and a command ends with a build.
		if after-before > 1 {
			t.Errorf("a scroll that trimmed nothing built %d views", after-before-1)
		}
		lim := store.DefaultLimits()
		flood(h, c, "a", 101, 101+lim.RoomMessages+50)
		held := func() (n int) {
			synctest.Wait()
			inspect(h, func(s *store.Store) { n = len(s.Homed("a")) })
			return n
		}
		if n := held(); n <= lim.RoomMessages {
			t.Fatalf("scrolled back, %d messages kept; want more than %d", n, lim.RoomMessages)
		}
		h.s.Scrolled(0, 0, true)
		if n := held(); n > lim.RoomMessages {
			t.Errorf("at the bottom, %d messages kept; limit %d", n, lim.RoomMessages)
		}
		if pos := h.s.watchPos(); pos != (watchPos{room: "a"}) {
			t.Errorf("at the bottom: %+v", pos)
		}
		h.s.Scrolled(9000, 0, false)
		h.s.Watch("b")
		if pos := h.s.watchPos(); pos != (watchPos{room: "b"}) {
			t.Errorf("a new watch: %+v", pos)
		}
	})
}

// docs/DESIGN.md §8.4 (slice M2.2f3): the room the UI shows, as the last
// run's room restored at start, recovers before the rooms the listing
// queued ahead of it.
func TestWatchedRoomRecoversFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		h.s.Watch("f")
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1"), roomRec("b", "10", "1"), roomRec("c", "10", "1"),
			roomRec("d", "10", "1"), roomRec("e", "10", "1"), roomRec("f", "10", "1")), nil)
		synctest.Wait()
		if _, ok := c.TryTake("history", `{"room_id":"f"}`); !ok {
			t.Error("the watched room is not among the first recoveries")
		}
		if _, ok := c.TryTake("history", `{"room_id":"d"}`); ok {
			t.Error("more recoveries than slots")
		}
	})
}

// Slice M2.4f1 (C8): the view carries the kept names of the users its rows
// show, the authors, the quoted authors and the reactors, "" for a name
// cleared and none for a user not kept or kept with no name field (N168); a rename sends the watched room's
// view again, with nothing else changed.
func TestRoomViewNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"},{"user_id":"qa","name":"Qa"},{"user_id":"ri","name":"Ri"},{"user_id":"cy","name":""},{"user_id":"ab"},{"user_id":"zz","name":"Zz"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"qa","name":"Q"},"body":{"text":"q"}}`)
		c.Notify("message", `{"message_id":"102","log_id":"102","room_id":"a","from":{"user_id":"bo","name":"Bobby"},"body":{"text":"re"},"reply_to":{"message_id":"101"}}`)
		c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"a","from":{"user_id":"cy","name":"Cy"},"body":{"text":"c"}}`)
		c.Notify("message", `{"message_id":"104","log_id":"104","room_id":"a","from":{"user_id":"mo","name":"Mo"},"body":{"text":"m"}}`)
		c.Notify("message", `{"message_id":"106","log_id":"106","room_id":"a","from":{"user_id":"ab","name":"Abe"},"body":{"text":"n"}}`)
		c.Notify("reactions", `{"log_id":"105","message_id":"104","room_id":"a","reactions":[{"from":{"user_id":"ri"},"emojis":["x"]}]}`)
		synctest.Wait()
		h.s.Watch("a")
		vs := views(h)
		if len(vs) != 1 {
			t.Fatalf("%d views", len(vs))
		}
		want := map[string]string{"bo": "Bo", "qa": "Qa", "ri": "Ri", "cy": ""}
		if !maps.Equal(vs[0].Names, want) {
			t.Errorf("names %v, want %v", vs[0].Names, want)
		}
		c.Notify("user", `{"new":{"user_id":"qa","name":"Quinn"}}`)
		time.Sleep(ViewEvery)
		vs = views(h)
		if len(vs) != 1 || vs[0].Names["qa"] != "Quinn" {
			t.Fatalf("after a rename: %+v", vs)
		}
		c.Notify("user", `{"new":{"user_id":"zz","name":"Zed"}}`)
		time.Sleep(ViewEvery)
		if vs := views(h); len(vs) != 0 {
			t.Errorf("a rename of a user the view does not show sent %d views", len(vs))
		}
	})
}

// NoView (tail, which shows no pane): a watched room builds and sends no
// RoomView however many of its frames come, and is still in view for the
// store's eviction (found by the code review: tail's watch of a room past
// the room limit built a view of every held row about 30 times a second).
func TestNoViewBuildsNoRoomView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(cfg *Config) { cfg.NoView = true })
		h.s.Watch("a")
		for i := range 20 {
			id := fmt.Sprint(101 + i)
			c.Notify("message", m(id, id, "a"))
			time.Sleep(time.Millisecond)
		}
		time.Sleep(10 * ViewEvery)
		if vs := views(h); len(vs) != 0 {
			t.Errorf("%d views sent with NoView", len(vs))
		}
		onLoop(h, func(l *loop) {
			if n := l.st.view.builds; n != 0 {
				t.Errorf("%d views built with NoView", n)
			}
			if l.st.view.inStore.room != "a" {
				t.Errorf("the store's view is %q, want the watched room", l.st.view.inStore.room)
			}
		})
	})
}
