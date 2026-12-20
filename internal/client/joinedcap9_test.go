package client

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Round six, the relist's bounds: waiters and held replies, the parent
// steps, a refused relist that holds threads, the warnings, relisted.

// startThreads is a, b, r00 with rows (limit 3), r01 to r24, then the
// threads h1 to h6 as the newest rooms: the store holds the threads joined
// with no row, and has dropped the older rooms. thread h<i> has the parent
// r<i+1>.
func startThreads(t *testing.T, mut func(*Config)) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		if mut != nil {
			mut(c)
		}
	}, nil)
	c := srv.Accept()
	recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
	for i := range 25 {
		recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
	}
	for i := 1; i <= 6; i++ {
		recs = append(recs, thread(fmt.Sprintf("h%d", i), fmt.Sprintf("r%02d", i+1)))
	}
	connect(t, c, listing(recs...), nil)
	collect(h)
	for _, id := range []string{"a", "b", "r00"} {
		c.Take("history", `{"room_id":"`+id+`"}`)
	}
	onLoop(h, func(l *loop) {
		for i := 1; i <= 6; i++ {
			if !l.store.Joined(fmt.Sprintf("h%d", i)) || !l.st.joinedNoRow(fmt.Sprintf("r%02d", i+1)) || l.store.Joined(fmt.Sprintf("r%02d", i+1)) {
				t.Fatalf("the test needs h%d held and r%02d dropped", i, i+1)
			}
		}
	})
	return h, c
}

// at most 64 rooms wait on one pending relist: a server that answers each
// of 100 threads with the same new parent cannot grow them; past the bound
// a thread is applied alone, forced.
func TestRoomListRelistWaitersAreBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		id := func(i int) string { return fmt.Sprintf("q%03d", i) }
		onLoop(h, func(l *loop) {
			for i := range 64 {
				l.askRelist(id(i), true)
			}
		})
		for i := range 100 {
			f := takeRelist(t, c, id(i))
			c.Reply(f.ID, listing(thread(id(i), "zzp")))
			collect(h)
			if i+64 < 100 {
				onLoop(h, func(l *loop) { l.askRelist(id(i+64), true) })
			}
		}
		onLoop(h, func(l *loop) {
			r := l.rl.byRoom["zzp"]
			if r == nil {
				t.Fatal("no request for the parent")
			}
			if len(r.waiters) != relistWaiterMax {
				t.Errorf("%d waiters, want %d", len(r.waiters), relistWaiterMax)
			}
			if l.rl.held > relistHeldMax {
				t.Errorf("%d held", l.rl.held)
			}
			n := 0
			for _, row := range loopRowsOf(l) {
				if strings.HasPrefix(row, "q") {
					n++
				}
			}
			if n != 100-relistWaiterMax {
				t.Errorf("%d threads applied alone, want %d", n, 100-relistWaiterMax)
			}
		})
	})
}

func loopRowsOf(l *loop) []string {
	var out []string
	for id := range l.st.side.rows {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// a room waits once on a pending relist, and the held replies in all are
// bounded.
func TestRoomListRelistWaitersDedupedAndHeldBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			l.askRelist("r05", true)
			for range 3 {
				l.relistAsk("r05", "r01", 1, false, &relistWaiter{room: "r01"})
			}
			if n := len(l.rl.byRoom["r05"].waiters); n != 1 {
				t.Errorf("%d waiters of one room, want 1", n)
			}
			l.rl.held = relistHeldMax
			if l.relistAsk("r05", "r01", 1, false, &relistWaiter{held: &relistHeld{room: "r02"}}) {
				t.Error("a held reply past the total bound waits")
			}
		})
	})
}

// the bound of 8 parent steps holds along parents the store holds: each
// such parent is a step, not a new start.
func TestRoomListRelistStepsCarryThroughHeldParents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startThreads(t, nil)
		h.s.Watch("r01")
		collect(h)
		var evs []Event
		for i := 1; i <= 5; i++ {
			f := takeRelist(t, c, fmt.Sprintf("r%02d", i))
			c.Reply(f.ID, listing(thread(fmt.Sprintf("r%02d", i), fmt.Sprintf("h%d", i))))
			evs = append(evs, collect(h)...)
		}
		synctest.Wait()
		if f, ok := c.TryTake("room_list", `{"room_id":"r06"}`); ok {
			t.Errorf("a ninth step: %s", f.Raw)
		}
		w := warnings(evs)
		if len(w) != 1 || !strings.Contains(w[0], "r01") {
			t.Errorf("warnings %q, want one that names r01, the room asked for", w)
		}
	})
}

// a thread whose held parent itself waits for a grandparent is not applied
// before it: it waits behind the parent.
func TestRoomListRelistThreadWaitsBehindHeldParent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startThreads(t, nil)
		h.s.Watch("r01")
		collect(h)
		f := takeRelist(t, c, "r01")
		c.Reply(f.ID, listing(thread("r01", "h1"))) // h1: held, its parent r02 dropped
		collect(h)
		if slices.Contains(loopRows(h), "r01") {
			t.Fatal("r01 has a row before its parent h1 has one")
		}
		g := takeRelist(t, c, "r02")
		c.Reply(g.ID, oneRoom("r02"))
		evs := collect(h)
		var first []string
		for _, l := range eventsOf[RoomList](evs) {
			if got := roomIDsOf(l); slices.Contains(got, "r01") {
				first = got
				break
			}
		}
		if !slices.Contains(first, "h1") || !slices.Contains(first, "r02") {
			t.Errorf("the first RoomList with r01 is %v: h1 and r02 come first", first)
		}
	})
}

// a refused relist (denied) does not lose the thread held for another: it is
// applied alone.
func TestRoomListRefusedRelistAppliesHeldThreads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		f := takeRelist(t, c, "r01")
		onLoop(h, func(l *loop) { l.askRelist("r03", true) })
		collect(h)
		other := takeRelist(t, c, "r03")
		c.Reply(f.ID, listing(thread("r01", "zzp"))) // held for zzp's relist
		collect(h)
		if slices.Contains(loopRows(h), "r01") {
			t.Fatal("r01 has a row before its parent settles")
		}
		c.Send(`{"id":"` + other.ID + `","error":{"code":-32001,"message":"no"}}`)
		collect(h)
		if !slices.Contains(loopRows(h), "r01") {
			t.Errorf("rows %v: the held thread r01 was lost", loopRows(h))
		}
	})
}

// relisted is bounded: past the limit and 64 rooms, a non-fresh ask stops
// with one Debug line; a Watch still asks.
func TestRoomListRelistedIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncBuffer{}
		h, c := start3Big(t, func(cfg *Config) { cfg.Log = debugLog(log) }, 25)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			l.relisted = map[string]bool{}
			for i := range 3 + droppedExtra {
				l.relisted[fmt.Sprintf("x%03d", i)] = true
			}
			for range 5 {
				if l.relistAsk("r05", "r05", 0, false, nil) {
					t.Error("asked past the bound")
				}
			}
			if len(l.relisted) != 3+droppedExtra {
				t.Errorf("relisted grew to %d", len(l.relisted))
			}
			if !l.relistAsk("r06", "r06", 0, true, nil) {
				t.Error("a Watch is refused")
			}
		})
		if n := strings.Count(log.String(), "too many rooms asked"); n != 1 {
			t.Errorf("%d lines, want 1", n)
		}
	})
}

// a give-up names the room the user asked for, also when a parent step
// failed; an ask nobody made (no origin) is a Debug line only.
func TestRoomListRelistGiveUpNamesTheRoomAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncBuffer{}
		h, c := start3Big(t, func(cfg *Config) { cfg.Log = debugLog(log) }, 25)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		f := takeRelist(t, c, "r01")
		c.Reply(f.ID, listing(thread("r01", "zzp")))
		collect(h)
		g := takeRelist(t, c, "zzp")
		c.Send(`{"id":"` + g.ID + `","error":{"code":-32603,"message":"boom"}}`)
		evs := collect(h)
		w := warnings(evs)
		if len(w) != 1 || !strings.Contains(w[0], "get r01 ") || !strings.Contains(w[0], "boom") {
			t.Errorf("warnings %q, want one naming r01 and the server's words", w)
		}
		onLoop(h, func(l *loop) { l.relistAsk("r03", "", 0, false, nil) })
		collect(h)
		k := takeRelist(t, c, "r03")
		c.Send(`{"id":"` + k.ID + `","error":{"code":-32603,"message":"quiet"}}`)
		evs = collect(h)
		if w := warnings(evs); len(w) != 0 {
			t.Errorf("warnings %q for an ask nobody made", w)
		}
		if !strings.Contains(log.String(), "one-room relist failed") {
			t.Error("no Debug line")
		}
	})
}

// a retry wait that ends on a connection that is not Live sends nothing.
func TestRoomListRelistWakeNeedsLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		f := takeRelist(t, c, "r01")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"later","data":{"retry_after":1}}}`)
		collect(h)
		onLoop(h, func(l *loop) {
			l.state = Listing
			l.rl.waitEnd = time.Time{}
			l.relistWake()
			if len(l.rl.byID) != 0 {
				t.Errorf("relists %+v left on a connection that is not Live", l.rl.byID)
			}
		})
		synctest.Wait()
		if f, ok := c.TryTake("room_list", ""); ok {
			t.Errorf("sent %s", f.Raw)
		}
	})
}

// startResumeHead is startResume as tail runs it: StartAtHead.
func startResumeHead(t *testing.T, pos map[string]map[string]store.LogID, list string, live func(c *fakeserver.Conn)) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		c.Positions = pos
		c.Checkpoints = true
		c.OpenThreads = true
		c.Start, c.Rebuild = StartAtHead, StartFromFloor
	}, nil)
	c := srv.Accept()
	c.SendServer(histServer)
	c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Take("room_list", "")
	if live != nil {
		live(c)
		collect(h)
	}
	c.Reply(rl.ID, list)
	return h, c
}

// a rowless room that prints a live record before it is watched starts its
// recovery at that record, not at the listing's: the saved position is
// then at the record, and a next --resume does not print it again.
func TestRoomListWatchedRowlessRoomStartsPastLiveRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"a": 40}}
		h, c := startResumeHead(t, pos, bigListing(25), nil)
		collect(h)
		c.Notify("message", m("120", "120", "r24"))
		if got := printed(collect(h)); !slices.Equal(got, []string{"120"}) {
			t.Fatalf("printed %v, want the live record", got)
		}
		h.s.Watch("r24")
		evs := collect(h)
		var at store.LogID
		for _, cm := range eventsOf[CheckpointMoved](evs) {
			if cm.RoomID == "r24" {
				at = cm.C
			}
		}
		onLoop(h, func(l *loop) {
			if c := l.knownOf("ada")["r24"]; c > at {
				at = c
			}
		})
		if at < 120 {
			t.Errorf("r24 saved at %d, want at least 120", at)
		}
	})
}

// a watched thread that waits for its parent's relist gets live records
// meanwhile: when the parent settles, the thread's recovery reaches them
// (N91), and does not start at the listing's head.
func TestRoomListWatchedHeldThreadRecoversPastLiveRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3} }, nil)
		c := srv.Accept()
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for i := range 25 {
			recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
		}
		connect(t, c, listing(append(recs, thread("tt", "r01"))...), nil)
		collect(h)
		for _, id := range []string{"a", "b", "r00"} {
			c.Take("history", `{"room_id":"`+id+`"}`)
		}
		h.s.Watch("tt")
		collect(h)
		pr := takeRelist(t, c, "r01")
		c.Notify("message", m("150", "150", "tt"))
		collect(h)
		c.Reply(pr.ID, oneRoom("r01"))
		collect(h)
		// the newest page is asked before H, which is the live record's
		// 150 or more, not the listing's 100 (N91).
		c.Take("history", `{"room_id":"tt","before":"150"}`)
	})
}

// the held records are bounded by their size too: a reply may carry up to
// ReadLimit, so 256 of them cannot be held. With 6 MiB records, two are held
// and the third thread is applied alone, forced.
func TestRoomListRelistHeldBytesAreBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		big := func(id, parent string) string {
			rec := thread(id, parent)
			return strings.Replace(rec, `"title":"T"`, `"title":"`+strings.Repeat("x", 6<<20)+`"`, 1)
		}
		ids := []string{"q0", "q1", "q2"}
		onLoop(h, func(l *loop) {
			for _, id := range ids {
				l.askRelist(id, true)
			}
		})
		for i, id := range ids {
			f := takeRelist(t, c, id)
			c.Reply(f.ID, listing(big(id, fmt.Sprintf("p%d", i))))
			collect(h)
		}
		onLoop(h, func(l *loop) {
			if l.rl.heldBytes > relistHeldBytesMax {
				t.Errorf("%d bytes held, want at most %d", l.rl.heldBytes, relistHeldBytesMax)
			}
			if l.rl.held != 2 {
				t.Errorf("%d held, want 2", l.rl.held)
			}
			if l.st.side.rows["q2"] == nil || l.st.side.rows["q0"] != nil || l.st.side.rows["q1"] != nil {
				t.Errorf("rows %v: want q2 alone applied", loopRowsOf(l))
			}
		})
	})
}

// what a waiting room dropped is this account's: another account's
// identity does not inherit it.
func TestRoomListNewAccountForgetsWaitingTops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r05": 40}}
		h, c := startResume(t, pos, bigListing(25), func(c *fakeserver.Conn) {
			c.Notify("message", m("90", "90", "r05")) // buffered, then cut by the listing
		})
		collect(h)
		onLoop(h, func(l *loop) {
			if l.waitTop["r05"] != 90 {
				t.Fatalf("waitTop %v: the test needs r05's cut recorded", l.waitTop)
			}
		})
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if len(l.waitTop) != 0 {
				t.Errorf("waitTop %v after another account signed in", l.waitTop)
			}
		})
	})
}

// a Watch that asks again for a thread whose earlier record still waits on
// its parent: the newer record replaces the older, and the rooms that wait
// on the second request are adopted when the parent settles, not lost.
func TestRoomListRelistAskedAgainKeepsNewerHeldWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3} }, nil)
		c := srv.Accept()
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for i := range 25 {
			recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
		}
		recs = append(recs, thread("h1", "r02"), thread("h2", "r02"))
		connect(t, c, listing(recs...), nil)
		collect(h)
		for _, id := range []string{"a", "b", "r00"} {
			c.Take("history", `{"room_id":"`+id+`"}`)
		}
		// h1 asks for its parent r02; the reply names a parent zzp that is
		// unknown, so r02's record is held behind zzp's relist, h1 with it.
		h.s.Watch("h1")
		collect(h)
		r1 := takeRelist(t, c, "r02")
		c.Reply(r1.ID, listing(thread("r02", "zzp")))
		collect(h)
		pz := takeRelist(t, c, "zzp")
		// A new Watch of r02 asks again; h2 waits for that second request.
		h.s.Watch("r02")
		collect(h)
		r2 := takeRelist(t, c, "r02")
		h.s.Watch("h2")
		collect(h)
		c.Reply(r2.ID, listing(thread("r02", "zzp")))
		collect(h)
		c.Reply(pz.ID, oneRoom("zzp"))
		collect(h)
		onLoop(h, func(l *loop) {
			for _, id := range []string{"zzp", "r02", "h1", "h2"} {
				if l.st.side.rows[id] == nil {
					t.Errorf("%s has no row: rows %v", id, loopRowsOf(l))
				}
			}
			if l.rl.held != 0 || l.rl.heldBytes != 0 {
				t.Errorf("held %d, %d bytes after everything settled", l.rl.held, l.rl.heldBytes)
			}
		})
	})
}

// a log reset on the same connection: a waiting room holds a position (40)
// above the head its record says (2), and the one live record it dropped (2)
// is below it too. Its recovery's step 1 still sees another log and starts
// the room over (spec 4.3.5 step 1, N3), though a dropped record set H.
func TestN3_WaitingRoomBelowItsPositionRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		low := `{"room_id":"t1","log_id":"1","title":"T","parent_room_id":"zz","latest_log_id":"2","history_log_id":"1"}`
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"), low)
		h, c := startResume(t, pos, list, nil)
		collect(h)
		c.Notify("message", m("2", "2", "t1"))
		if got := printed(collect(h)); len(got) != 0 {
			t.Fatalf("printed %v of a waiting room", got)
		}
		onLoop(h, func(l *loop) {
			if !l.waiting("t1") || l.waitTop["t1"] != 2 {
				t.Fatalf("the test needs t1 waiting with a dropped record 2: waitTop %v", l.waitTop)
			}
		})
		h.s.Watch("t1")
		evs := collect(h)
		if rr := eventsOf[RoomRestarted](evs); len(rr) != 1 || rr[0].RoomID != "t1" {
			t.Errorf("RoomRestarted %v, want one for t1", rr)
		}
	})
}

// a live room with a position that a later listing cuts keeps what it
// printed: the second listing's record (100) is stale against its position
// (101), and a watch that adopts it again does not take it for another log
// (N3), which would print the room's records again: the store's head
// (101, from the live record) is in H (N91).
func TestN3_CutLiveRoomAdoptedWithStaleRecordIsNotRestarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r04": 40}}
		h, c := startResume(t, pos, bigListing(25), nil)
		collect(h)
		f := c.Take("history", `{"room_id":"r01","after":"41","before":"100"}`)
		c.Reply(f.ID, `{"messages":[`+m("100", "100", "r01")+`],"first_log_id":"41","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		collect(h)
		c.Notify("message", m("101", "101", "r01"))
		if got := printed(collect(h)); !slices.Equal(got, []string{"101"}) {
			t.Fatalf("printed %v, want the live record", got)
		}
		// the second listing names the saved rooms in another order: r01 is
		// the fourth and has no row now.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		collect(h)
		c.SendServer(histServer)
		collect(h)
		rl := c.Take("room_list", "")
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for _, id := range []string{"r04", "r03", "r02", "r01"} {
			recs = append(recs, roomRec(id, "100", "1"))
		}
		c.Reply(rl.ID, listing(recs...))
		collect(h)
		onLoop(h, func(l *loop) {
			if l.st.side.rows["r01"] != nil || !l.store.Joined("r01") {
				t.Fatalf("the test needs r01 cut and held: rows %v", loopRowsOf(l))
			}
		})
		h.s.Watch("r01")
		evs := collect(h)
		if rr := eventsOf[RoomRestarted](evs); len(rr) != 0 {
			t.Errorf("RoomRestarted %v: the room is not another log", rr)
		}
		if got := printed(evs); len(got) != 0 {
			t.Errorf("printed %v again", got)
		}
	})
}

// a room whose newest record came through its recovery's buffer, then cut
// by a later listing with a stale record and adopted again by a watch, is
// not taken for another log (N3, N165): what the buffer counted floors H as
// a live room's record does.
func TestN3_CutRoomBufferedRecordStaleRecordIsNotRestarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r04": 40}}
		h, c := startResume(t, pos, bigListing(25), nil)
		collect(h)
		f := c.Take("history", `{"room_id":"r01","after":"41","before":"100"}`)
		// live 101 comes while the recovery buffers it: it is counted in
		// the recovery's buffer, not as a live room's record.
		c.Notify("message", m("101", "101", "r01"))
		collect(h)
		c.Reply(f.ID, `{"messages":[`+m("100", "100", "r01")+`],"first_log_id":"41","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		if got := printed(collect(h)); !slices.Equal(got, []string{"100", "101"}) {
			t.Fatalf("printed %v, want the page and the buffered record", got)
		}
		// the second listing names the saved rooms in another order: r01 is
		// the fourth and has no row now.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		collect(h)
		c.SendServer(histServer)
		collect(h)
		rl := c.Take("room_list", "")
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for _, id := range []string{"r04", "r03", "r02", "r01"} {
			recs = append(recs, roomRec(id, "100", "1"))
		}
		c.Reply(rl.ID, listing(recs...))
		collect(h)
		onLoop(h, func(l *loop) {
			if l.st.side.rows["r01"] != nil || !l.store.Joined("r01") {
				t.Fatalf("the test needs r01 cut and held: rows %v", loopRowsOf(l))
			}
		})
		h.s.Watch("r01")
		evs := collect(h)
		if rr := eventsOf[RoomRestarted](evs); len(rr) != 0 {
			t.Errorf("RoomRestarted %v: the room is not another log", rr)
		}
		if got := printed(evs); len(got) != 0 {
			t.Errorf("printed %v again", got)
		}
	})
}

// a waiting room that restarts (N3 step 1) under tail's modes pages the
// records it dropped above the frame's H: the listing says 2, the saved
// position (40) is above it, and live 3 and 4 were dropped. They print once
// and C ends at 4 (V-P-4).
func TestN3_WaitingRoomRestartPagesWhatItDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		low := `{"room_id":"t1","log_id":"1","title":"T","parent_room_id":"zz","latest_log_id":"2","history_log_id":"1"}`
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"), low)
		h, c := startResumeHead(t, pos, list, nil)
		collect(h)
		c.Notify("message", m("3", "3", "t1"))
		c.Notify("message", m("4", "4", "t1"))
		if got := printed(collect(h)); len(got) != 0 {
			t.Fatalf("printed %v of a waiting room", got)
		}
		h.s.Watch("t1")
		evs := collect(h)
		if rr := eventsOf[RoomRestarted](evs); len(rr) != 1 {
			t.Errorf("RoomRestarted %v, want one", rr)
		}
		f := c.Take("history", `{"room_id":"t1","after":"3"}`)
		c.Reply(f.ID, page("3", "4", false, "4", "1", m("3", "3", "t1"), m("4", "4", "t1")))
		evs = collect(h)
		if got := printed(evs); !slices.Equal(got, []string{"3", "4"}) {
			t.Errorf("printed %v, want 3 and 4 once", got)
		}
		if tip := tipOf(t, h, "t1"); tip.Hi != 4 {
			t.Errorf("C %d, want 4", tip.Hi)
		}
	})
}

// a reset across a reconnect is seen: a room cut from the sidebar keeps its
// tip (100) from the first connection, and the second connection's listing
// says its log went back to 5. The store's head from before is no frame's H,
// nor a floor of this connection's, so step 1 starts the room over (N3).
func TestN3_CutRoomKeepsTipReconnectToResetLogRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r04": 40}}
		h, c := startResume(t, pos, bigListing(25), nil)
		collect(h)
		f := c.Take("history", `{"room_id":"r01","after":"41","before":"100"}`)
		c.Reply(f.ID, `{"messages":[`+m("100", "100", "r01")+`],"first_log_id":"41","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		collect(h)
		c.Close()
		c = h.srv.Accept()
		c.SendServer(histServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for _, id := range []string{"r04", "r03", "r02"} {
			recs = append(recs, roomRec(id, "100", "1"))
		}
		recs = append(recs, roomRec("r01", "5", "1"))
		c.Reply(rl.ID, listing(recs...))
		collect(h)
		onLoop(h, func(l *loop) {
			if l.st.side.rows["r01"] != nil || !l.store.Joined("r01") {
				t.Fatalf("the test needs r01 cut and held: rows %v", loopRowsOf(l))
			}
		})
		h.s.Watch("r01")
		evs := collect(h)
		if rr := eventsOf[RoomRestarted](evs); len(rr) != 1 || rr[0].RoomID != "r01" {
			t.Errorf("RoomRestarted %v, want one for r01", rr)
		}
	})
}

// a held record asked again replaces the older one, unless that passes
// relistHeldBytesMax: then the older stays, and what waits behind the newer
// still waits. A nested waiter of the same room merges the same way, and
// held and heldBytes count what is left exactly.
func TestRelistWaitDedupeKeepsCountsExact(t *testing.T) {
	big := func(n int) jsontext.Value { return jsontext.Value(strings.Repeat("x", n)) }
	held := func(room string, n int, then ...relistWaiter) *relistWaiter {
		return &relistWaiter{held: &relistHeld{room: room, rec: big(n), then: then}}
	}
	count := func(ws []relistWaiter) (n, bytes int) {
		var walk func(ws []relistWaiter)
		walk = func(ws []relistWaiter) {
			for _, w := range ws {
				if w.held != nil {
					n++
					bytes += len(w.held.rec)
					walk(w.held.then)
				}
			}
		}
		walk(ws)
		return
	}
	l := &loop{}
	r1, r2, r3 := &relistReq{}, &relistReq{}, &relistReq{}
	// "n" (100 bytes) waits for r1, and "tt" (10) waits for r2 with it behind.
	if !l.relistWait(r1, held("n", 100)) || !l.relistWait(r3, held("n", 300)) {
		t.Fatal("a waiter was refused")
	}
	if !l.relistWait(r2, held("tt", 10, r1.waiters...)) {
		t.Fatal("tt refused")
	}
	// "tt" asked again with a record too large to replace, and the newer
	// "n" (300) behind it: the older tt stays, the newer n replaces the older.
	if !l.relistWait(r2, held("tt", relistHeldBytesMax, r3.waiters...)) {
		t.Fatal("asked again: refused")
	}
	o := r2.waiters[0].held
	if len(r2.waiters) != 1 || len(o.rec) != 10 {
		t.Fatalf("%d waiters, record of %d bytes: want one, the older (10)", len(r2.waiters), len(o.rec))
	}
	if len(o.then) != 1 || len(o.then[0].held.rec) != 300 {
		t.Errorf("behind it %v, want the newer n (300)", o.then)
	}
	if n, b := count(r2.waiters); n != l.rl.held || b != l.rl.heldBytes {
		t.Errorf("counted held %d (%d bytes); the waiters hold %d (%d)", l.rl.held, l.rl.heldBytes, n, b)
	}
	// a newer record that fits replaces the older.
	if !l.relistWait(r2, held("tt", 20)) || len(r2.waiters[0].held.rec) != 20 {
		t.Fatalf("a record that fits did not replace: %v", r2.waiters)
	}
	if n, b := count(r2.waiters); n != l.rl.held || b != l.rl.heldBytes {
		t.Errorf("counted held %d (%d bytes); the waiters hold %d (%d)", l.rl.held, l.rl.heldBytes, n, b)
	}
}
