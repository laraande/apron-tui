package client

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// A room that was direct and is tracked again catches up anew: its ready
// and failed marks go, whatever brings the row, a listing or a room
// record. A room that stayed tracked keeps them, and so does one while it
// is direct; the changed mark stays throughout (fix-sidebar-row-marks F1).
func TestReadyMarkResetWhenTrackedAgain(t *testing.T) {
	tracked := []Room{{ID: "bad", Tracked: true}, {ID: "ok", Tracked: true}}
	for _, tc := range []struct {
		name  string
		again func(sb *sidebar)
	}{
		{"listing", func(sb *sidebar) { sb.listing(tracked, false) }},
		{"room record", func(sb *sidebar) { sb.update(nil, tracked, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sb sidebar
			sb.listing(tracked, false)
			sb.recovered("ok")
			sb.recoveryFailed("bad")
			sb.threadChanged("ok", true)
			tc.again(&sb)
			if got, want := sidebarRows(t, &sb), []string{"bad:trf", "ok:trc"}; !slices.Equal(got, want) {
				t.Errorf("tracked all along: %v, want %v", got, want)
			}
			sb.server(&proto.Server{Capabilities: []string{"rooms"}})
			if got, want := sidebarRows(t, &sb), []string{"bad:rf", "ok:rc"}; !slices.Equal(got, want) {
				t.Errorf("direct: %v, want %v", got, want)
			}
			tc.again(&sb)
			if got, want := sidebarRows(t, &sb), []string{"bad:t", "ok:tc"}; !slices.Equal(got, want) {
				t.Errorf("tracked again: %v, want %v", got, want)
			}
		})
	}
}

// The same through a session: the server drops history and brings it back
// (P-M3). Room a is not ready while it catches up again.
func TestReadyMarkHistoryBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.SendServer(roomsServer)
		collect(h)
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		hr := c.Take("history", `{"room_id":"a"}`)
		if got, ok := lastBefore(collect(h), func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == Live }); !ok || !slices.Equal(rowsOf(got), []string{"a:t"}) {
			t.Errorf("catching up again: %v (%v), want a:t", rowsOf(got), ok)
		}
		c.Reply(hr.ID, page("130", "130", false, "130", "1", m("130", "130", "a")))
		collect(h)
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v after the page", p)
		}
	})
}

// sentRows is the rooms as last sent, which is what the UI holds.
func sentRows(h *harness) []string {
	var out []string
	synctest.Wait()
	onLoop(h, func(*loop) { out = rowsOf(h.s.st.side.sent) })
	return out
}

// newWithoutHistory drops the connection and signs in on a new one whose
// first server frame lacks history. It returns it with the listing not yet
// answered.
func newWithoutHistory(srv *fakeserver.Server, c *fakeserver.Conn) (*fakeserver.Conn, fakeserver.Frame) {
	c.Close()
	c = srv.Accept()
	c.SendServer(roomsServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	return c, c.Take("room_list", "")
}

// A recovery that fails again is not reported again, but marks the row,
// which dropped its marks when it was tracked again (F2).
func TestReadyMarkFailedAgainNotReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		c.ReplyError(c.Take("history", "").ID, -32603, "db down")
		if got := len(eventsOf[RoomRecovery](collect(h))); got != 1 {
			t.Fatalf("%d reports of the first failure", got)
		}
		c, _ = newWithoutHistory(srv, c)
		c.SendServer(histServer)
		c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "100", "1")))
		hr := c.Take("history", "")
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:t"}) {
			t.Errorf("catching up again: %v", got)
		}
		c.ReplyError(hr.ID, -32603, "db down")
		if got := len(eventsOf[RoomRecovery](collect(h))); got != 0 {
			t.Errorf("%d reports of the repeat", got)
		}
		if got := sentRows(h); !slices.Equal(got, []string{"a:trf"}) {
			t.Errorf("after the repeat: %v", got)
		}
	})
}

// N19: on a server whose frame before sign-in lacks history and whose whole
// frame after it has it, every plain reconnect shows a room that was ready
// as catching up (…) until its recovery ends (F1).
func TestN19_ReducedFirstFrameCatchesUpAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		for _, head := range []string{"110", "120"} {
			collect(h)
			if got := sentRows(h); !slices.Equal(got, []string{"a:tr"}) {
				t.Fatalf("head %s: before the reconnect: %v", head, got)
			}
			c, _ = newWithoutHistory(srv, c)
			c.SendServer(histServer)
			c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", head, "1")))
			hr := c.Take("history", `{"room_id":"a"}`)
			collect(h)
			if got := sentRows(h); !slices.Equal(got, []string{"a:t"}) {
				t.Errorf("head %s: catching up: %v, want a:t", head, got)
			}
			c.Reply(hr.ID, page(head, head, false, head, "1", m(head, head, "a")))
			collect(h)
			if got := sentRows(h); !slices.Equal(got, []string{"a:tr"}) {
				t.Errorf("head %s: caught up: %v, want a:tr", head, got)
			}
		}
	})
}

// N13: a room held back after an oversized page is ready and failed in the
// list that shows it tracked again, with no … before (F2).
func TestN13_HeldRoomTrackedAgainIsFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		onLoop(h, func(*loop) { h.s.st.setLimit("a", MinPageLimit) })
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", "")
		c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		collect(h)
		c, _ = newWithoutHistory(srv, c)
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:rf"}) {
			t.Fatalf("direct: %v", got)
		}
		c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		for _, l := range eventsOf[RoomList](collect(h)) {
			if got := rowsOf(l); !slices.Equal(got, []string{"a:trf"}) && !slices.Equal(got, []string{"a:rf"}) {
				t.Errorf("list %v", got)
			}
		}
		if got := sentRows(h); !slices.Equal(got, []string{"a:trf"}) {
			t.Errorf("tracked again: %v", got)
		}
		noRequest(t, c, "history")
	})
}

// On a new connection whose first frame lacks history, a room record before
// the listing leaves the row direct, though the track outlives the frame
// (F1).
func TestReadyMarkRecordWithoutHistoryStaysDirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c, _ = newWithoutHistory(srv, c)
		collect(h)
		c.Notify("room_update", `{"updated":[{"room_id":"a","log_id":"2","title":"Renamed"}]}`)
		collect(h)
		var title string
		onLoop(h, func(*loop) { title = h.s.st.side.rows["a"].Title })
		if got := sentRows(h); title != "Renamed" || !slices.Equal(got, []string{"a:r"}) {
			t.Errorf("title %q, rows %v", title, got)
		}
	})
}

// A room record that tracks a room before the relisting's reply resets its
// marks once: the listing keeps those of a recovery that ended meanwhile
// (F1).
func TestReadyMarkKeptByRelisting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.SendServer(roomsServer)
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:r"}) {
			t.Fatalf("direct: %v", got)
		}
		c.Notify("room_update", `{"joined":[`+roomRec("a", "130", "1")+`]}`)
		hr := c.Take("history", "")
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:t"}) {
			t.Errorf("tracked by the record: %v", got)
		}
		c.Reply(hr.ID, page("130", "130", false, "130", "1", m("130", "130", "a")))
		collect(h)
		c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		for _, l := range eventsOf[RoomList](collect(h)) {
			if got := rowsOf(l); !slices.Equal(got, []string{"a:tr"}) {
				t.Errorf("list after the listing %v", got)
			}
		}
		if got := sentRows(h); !slices.Equal(got, []string{"a:tr"}) {
			t.Errorf("after the listing: %v", got)
		}
	})
}

// A direct thread that kept the ready mark of an earlier session, whose
// rooms seeded this one, catches up when it is opened: it is not ready
// until its recovery ends (F1; §4.3.5: a thread loads when it is opened).
func TestReadyMarkOpenedThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) {
			s.SeedRooms(RoomList{Listed: true, Rooms: []RoomRow{
				{Room: Room{ID: "a", Tracked: true}, Ready: true},
				{Room: Room{ID: "t", Parent: "a", Tracked: true}, Ready: true},
			}})
		})
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"),
			`{"room_id":"t","log_id":"2","title":"T","parent_room_id":"a","latest_log_id":"90","history_log_id":"1"}`), nil)
		c.Reply(c.Take("history", `{"room_id":"a"}`).ID, page("100", "100", false, "100", "1", m("100", "100", "a")))
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:tr", "t:r"}) {
			t.Fatalf("before it is opened: %v", got)
		}
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:tr", "t:t"}) {
			t.Errorf("opened: %v", got)
		}
		c.Reply(hr.ID, page("90", "90", false, "90", "1", m("90", "90", "t")))
		collect(h)
		if got := sentRows(h); !slices.Equal(got, []string{"a:tr", "t:tr"}) {
			t.Errorf("caught up: %v", got)
		}
	})
}
