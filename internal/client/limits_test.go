package client

import (
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Recovery limits (docs/DESIGN.md §6.3, §6.4 step 3, §6.5, §4.6): buffer
// overflow, page halving, the page cap, and eviction.

// flood sends live messages for room at log_ids from..to, draining the
// events now and then so that the session never waits on them. It returns
// the events other than MessageApplied.
func flood(h *harness, c *fakeserver.Conn, room string, from, to int) []Event {
	var other []Event
	drain := func() {
		for {
			synctest.Wait()
			read := 0
		pass:
			for {
				select {
				case e := <-h.events:
					read++
					switch e.(type) {
					case MessageApplied, Unread, Notify, RoomList, RoomMarks: // Notify: bell_test.go
					default:
						other = append(other, e)
					}
				default:
					break pass
				}
			}
			if read == 0 {
				return
			}
		}
	}
	for i := from; i <= to; i++ {
		s := strconv.Itoa(i)
		c.Notify("message", m(s, s, room))
		if i%500 == 0 {
			drain()
		}
	}
	drain()
	return other
}

// limitOf is the limit param of a history request.
func limitOf(t *testing.T, f fakeserver.Frame) int {
	t.Helper()
	var p struct {
		Limit int `json:"limit"`
	}
	if err := json.Unmarshal(f.Params, &p); err != nil {
		t.Fatal(err)
	}
	return p.Limit
}

// reconnectAt120 drops the connection of liveAt100 and returns the next
// one, after its listing reports head 120.
func reconnectAt120(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
	t.Helper()
	c.Close()
	c = srv.Accept()
	connect(t, c, listing(roomRec("a", "120", "1")), nil)
	return c
}

// V-P-4: 10 001 live records during a recovery drop the buffer and
// restart it from the unchanged C, with before at or above the greatest
// dropped log_id; the late reply to the first request changes nothing;
// records after the restart buffer anew and C reaches them.
func TestVP4_OverflowRestartsAboveDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		first := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		flood(h, c, "a", 121, 121+BufferMax)
		top := strconv.Itoa(121 + BufferMax)
		again := c.Take("history", `{"room_id":"a","after":"101","before":"`+top+`"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 100 || phaseOf(h, "a") != PhaseRecovering {
			t.Fatalf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
		}
		c.Reply(first.ID, page("101", "120", false, "120", "1"))
		next := strconv.Itoa(122 + BufferMax)
		c.Notify("message", m(next, next, "a"))
		c.Reply(again.ID, page("101", top, false, top, "1", m(top, top, "a")))
		synctest.Wait()
		if tip := tipOf(t, h, "a"); tip.Hi.String() != next || phaseOf(h, "a") != PhaseLive {
			t.Errorf("C %d, phase %v, want %s live", tip.Hi, phaseOf(h, "a"), next)
		}
		if got := applied(h); strings.Join(got, " ") != top+"@"+top+" "+next+"@"+next {
			t.Errorf("applied %v", got)
		}
	})
}

// V-P-4: the fourth overflow fails the room, with C unchanged, and no
// request follows on its own; a retry asks up to the dropped records.
func TestVP4_FourthOverflowFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101"}`)
		lg := 121
		for i := 1; i <= MaxRestarts; i++ {
			flood(h, c, "a", lg, lg+BufferMax)
			lg += BufferMax + 1
			c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(lg-1)+`"}`)
		}
		evs := flood(h, c, "a", lg, lg+BufferMax)
		top := lg + BufferMax
		if len(evs) != 1 {
			t.Fatalf("events %+v", evs)
		}
		// docs/DESIGN.md §6.5: the fourth overflow applies the buffer.
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(store.LogID(top)); !ok {
				t.Errorf("message %d of the last buffer is not applied", top)
			}
		})
		if rr, ok := evs[0].(RoomRecovery); !ok || rr.Phase != PhaseFailed || rr.Reason != OverflowReason {
			t.Fatalf("event %+v", evs[0])
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("C %d, want 100", tip.Hi)
		}
		time.Sleep(time.Hour)
		noRequest(t, c, "history")
		onLoop(h, func(*loop) {
			if r := h.s.st.tracks["a"].rec; r != nil {
				t.Errorf("a recovery holds %d buffered", len(r.buf))
			}
		})
		h.s.Retry("a")
		c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(top)+`"}`)
	})
}

// big is a message whose frame is above ReadLimit.
func big(id string) string {
	return `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"a","from":{"user_id":"u"},"body":{"text":"` + strings.Repeat("x", ReadLimit) + `"}}`
}

// N13, P-m8: a reply above the read limit closes the connection; the next
// request asks for half as many records, down to MinPageLimit. At it, the
// room fails with TooLargeReason and is not requested again on its own,
// across a reconnect too; Retry asks again at MinPageLimit, and the halved
// limit stays after a completed recovery: it lasts until the process ends.
func TestN13_OversizedPageHalvesLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		var limits []int
		for {
			hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			limits = append(limits, limitOf(t, hr))
			c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "120", "1")), nil)
			if limits[len(limits)-1] <= MinPageLimit {
				break
			}
		}
		if got := fmt.Sprint(limits); got != "[200 100 50 25 12 10]" {
			t.Errorf("limits %s", got)
		}
		rr := waitFor[RoomRecovery](h)
		if rr.Phase != PhaseFailed || rr.Reason != TooLargeReason || !rr.NoRetry {
			t.Fatalf("event %+v", rr)
		}
		c.Notify("room_update", `{"updated":[`+roomRec("a", "130", "1")+`]}`)
		c.Notify("message", m("131", "131", "a"))
		noRequest(t, c, "history")
		if got := applied(h); len(got) != 1 || got[0] != "131@131" {
			t.Errorf("applied %v", got)
		}
		// Across a reconnect too.
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "131", "1")), nil)
		noRequest(t, c, "history")
		if phaseOf(h, "a") != PhaseFailed {
			t.Errorf("phase %v", phaseOf(h, "a"))
		}
		h.s.Retry("a")
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"131"}`)
		if limitOf(t, hr) != MinPageLimit {
			t.Errorf("retry limit %d", limitOf(t, hr))
		}
		c.Reply(hr.ID, page("101", "131", false, "131", "1"))
		if tip := tipOf(t, h, "a"); tip.Hi != 131 || phaseOf(h, "a") != PhaseLive {
			t.Fatalf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
		}
		c.Notify("room_update", `{"updated":[`+roomRec("a", "140", "1")+`]}`)
		hr = c.Take("history", `{"room_id":"a","after":"132","before":"140"}`)
		if limitOf(t, hr) != MinPageLimit {
			t.Errorf("limit after completion %d", limitOf(t, hr))
		}
	})
}

// I2c (decision 3): past the cap, C stays at the last forward page, the
// newest page follows, and a gap lies between the two segments.
func TestI2c_PageCapLeavesGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(cfg *Config) {
			cfg.PageCap = func(string) int { return 2 }
		})
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"1000"}`)
		c.Reply(hr.ID, page("101", "300", true, "1000", "1", m("300", "300", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"301","before":"1000"}`)
		c.Reply(hr.ID, page("301", "500", true, "1000", "1", m("500", "500", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"1000"}`)
		if strings.Contains(string(hr.Params), "after") {
			t.Fatalf("newest page with after: %s", hr.Raw)
		}
		c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("1000", "1000", "a")))
		synctest.Wait()
		var segs []store.Segment
		inspect(h, func(s *store.Store) { segs = s.Segments("a") })
		if len(segs) != 2 || segs[0].Hi != 500 || segs[1].Lo != 801 || segs[1].Hi != 1000 {
			t.Errorf("segments %+v", segs)
		}
		if phaseOf(h, "a") != PhaseLive {
			t.Errorf("phase %v", phaseOf(h, "a"))
		}
	})
}

// Without a cap (tail), the forward fill pages to H.
func TestI2c_NoCapPagesToHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		after := 101
		for _, last := range []int{300, 500, 700, 900} {
			hr := c.Take("history", `{"room_id":"a","after":"`+strconv.Itoa(after)+`","before":"1000"}`)
			c.Reply(hr.ID, page(strconv.Itoa(after), strconv.Itoa(last), true, "1000", "1"))
			after = last + 1
		}
		hr := c.Take("history", `{"room_id":"a","after":"901","before":"1000"}`)
		c.Reply(hr.ID, page("901", "1000", false, "1000", "1"))
		var segs []store.Segment
		synctest.Wait()
		inspect(h, func(s *store.Store) { segs = s.Segments("a") })
		if len(segs) != 1 || segs[0].Hi != 1000 {
			t.Errorf("segments %+v", segs)
		}
	})
}

// docs/DESIGN.md §4.6: the session evicts after each frame. A room past
// RoomMessages that is not in view is trimmed, and I1 holds: the trimmed
// messages lie in no segment.
func TestEvictAfterFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		lim := store.DefaultLimits()
		flood(h, c, "a", 101, 101+lim.RoomMessages)
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			n := len(s.Homed("a"))
			if n > lim.RoomMessages {
				t.Errorf("%d messages kept, limit %d", n, lim.RoomMessages)
			}
			segs := s.Segments("a")
			if len(segs) == 0 || segs[0].Lo <= 101 {
				t.Errorf("segments %+v after the trim", segs)
			}
			if tip := segs[len(segs)-1]; tip.Hi != store.LogID(101+lim.RoomMessages) {
				t.Errorf("C %d", tip.Hi)
			}
		})
	})
}

// V-P-4 for a room still waiting for a slot: the overflow drops its
// buffer, and its recovery, when it starts, asks up to the dropped
// records, not to the listing's head.
func TestVP4_OverflowWhilePending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		var rooms []string
		for i := range Slots + 1 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		var got []fakeserver.Frame
		for range Slots {
			got = append(got, c.Take("history", ""))
		}
		flood(h, c, "r4", 11, 11+BufferMax)
		noRequest(t, c, "history")
		if phaseOf(h, "r4") != PhasePending {
			t.Fatalf("phase %v", phaseOf(h, "r4"))
		}
		c.Reply(got[0].ID, page("", "", false, "10", "1"))
		top := strconv.Itoa(11 + BufferMax)
		hr := c.Take("history", `{"room_id":"r4","before":"`+top+`"}`)
		c.Reply(hr.ID, page("", "", false, top, "1", m(top, top, "r4")))
		if tip := tipOf(t, h, "r4"); tip.Hi.String() != top {
			t.Errorf("C %d, want %s", tip.Hi, top)
		}
	})
}

// V-P-4, N65, and §1.2: an overflow during a short retry_after wait
// restarts the recovery once the wait is over, with a new request under a
// new id: the old id belongs to other params.
func TestVP4_OverflowDuringWaitTakesNewID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		first := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":3}}}`)
		synctest.Wait()
		flood(h, c, "a", 121, 121+BufferMax)
		noRequest(t, c, "history") // the restart waits too (N65)
		time.Sleep(3 * time.Second)
		again := c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(121+BufferMax)+`"}`)
		if again.ID == first.ID {
			t.Errorf("the restart reused id %s for other params", again.ID)
		}
		time.Sleep(5 * time.Second)
		noRequest(t, c, "history") // no repeat of the old request
	})
}

// V-P-4 for a room without a tip that starts at its head (tail without
// --resume): the dropped records came after the start, so the restart
// pages forward from the least of them. Four rooms with a position hold
// every slot; the new room r4 waits for one and overflows meanwhile.
func TestVP4_OverflowAtHeadPagesDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(cfg *Config) { cfg.Start = StartAtHead })
		c := srv.Accept()
		var rooms []string
		for i := range Slots {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		noRequest(t, c, "history") // at their heads
		c.Close()
		c = srv.Accept()
		rooms = rooms[:0]
		for i := range Slots {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "20", "1"))
		}
		connect(t, c, listing(append(rooms, roomRec("r4", "10", "1"))...), nil)
		var held []fakeserver.Frame
		for range Slots {
			held = append(held, c.Take("history", `{"after":"11","before":"20"}`))
		}
		flood(h, c, "r4", 11, 11+BufferMax)
		noRequest(t, c, "history")
		c.Reply(held[0].ID, page("11", "20", false, "20", "1"))
		top := strconv.Itoa(11 + BufferMax)
		hr := c.Take("history", `{"room_id":"r4","after":"11","before":"`+top+`"}`)
		c.Reply(hr.ID, page("11", top, false, top, "1", m("11", "11", "r4"), m(top, top, "r4")))
		if got := applied(h); strings.Join(got, " ") != "11@11 "+top+"@"+top {
			t.Errorf("applied %v", got)
		}
		if tip := tipOf(t, h, "r4"); tip.Hi.String() != top || tip.Lo != 11 {
			t.Errorf("tip %+v", tip)
		}
	})
}

// tooLargeAt100 is liveAt100 with room a marked too large (N13): six
// oversized replies, then the reconnect that reports it.
func tooLargeAt100(t *testing.T, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv, h, c := liveAt100(t, mut)
	c = reconnectAt120(t, srv, c)
	for {
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = srv.Accept()
		if limitOf(t, hr) <= MinPageLimit {
			return srv, h, c
		}
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
	}
}

// N13: Retry before this connection's listing sends nothing; the room
// stays failed after the listing, and Retry then asks again.
func TestN13_RetryWaitsForListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := tooLargeAt100(t, nil)
		c.SendServer(histServer)
		a := c.Expect("auth")
		h.s.Retry("a")
		noRequest(t, c, "history")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		h.s.Retry("a")
		noRequest(t, c, "history")
		c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		noRequest(t, c, "history")
		if phaseOf(h, "a") != PhaseFailed {
			t.Fatalf("phase %v", phaseOf(h, "a"))
		}
		h.s.Retry("a")
		c.Take("history", `{"room_id":"a","limit":10}`)
	})
}

// N13: a room that failed before for another reason still reports that it
// is no longer retried.
func TestN13_ReportedAfterEarlierFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		if rr := waitFor[RoomRecovery](h); rr.NoRetry {
			t.Fatalf("event %+v", rr)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		for {
			hr := c.Take("history", `{"room_id":"a"}`)
			c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
			c.ExpectClosed()
			if limitOf(t, hr) <= MinPageLimit {
				break
			}
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "120", "1")), nil)
		}
		if rr := waitFor[RoomRecovery](h); !rr.NoRetry || rr.Reason != TooLargeReason {
			t.Errorf("event %+v", rr)
		}
	})
}

// docs/DESIGN.md §4.6: eviction also runs after a timer applies a buffer,
// without a frame after it.
func TestEvictAfterTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a"}`)
		lim := store.DefaultLimits()
		flood(h, c, "a", 121, 121+lim.RoomMessages)
		time.Sleep(ReadTimeout)
		synctest.Wait()
		applied(h)
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if n := len(s.Homed("a")); n > lim.RoomMessages {
				t.Errorf("%d messages kept, limit %d", n, lim.RoomMessages)
			}
		})
	})
}

// V-P-4: a second overflow, after a forward page moved C past the
// listing's head (I2d), restarts from C; step 1 (N3) does not take the
// listing's head for another log.
func TestVP4_SecondOverflowAfterPageNoReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		flood(h, c, "a", 121, 121+BufferMax)
		top := strconv.Itoa(121 + BufferMax)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"`+top+`"}`)
		c.Reply(hr.ID, page("101", "5000", true, top, "1"))
		c.Take("history", `{"room_id":"a","after":"5001","before":"`+top+`"}`)
		evs := flood(h, c, "a", 122+BufferMax, 122+2*BufferMax)
		for _, e := range evs {
			if _, ok := e.(RoomRestarted); ok {
				t.Fatalf("the room was reset: %+v", evs)
			}
		}
		top = strconv.Itoa(122 + 2*BufferMax)
		c.Take("history", `{"room_id":"a","after":"5001","before":"`+top+`"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 5000 {
			t.Errorf("C %d, want 5000", tip.Hi)
		}
	})
}

// N15, §4.3.5 step 2: buffered records at or below H do not apply at
// completion. The pages brought them, and eviction may have trimmed them
// since: applying them again would deliver them twice.
func TestN15_BufferedAtOrBelowHNotRedelivered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		lim := store.DefaultLimits()
		last := 101 + lim.RoomMessages + 100
		head := strconv.Itoa(last + 50)
		connect(t, c, listing(roomRec("a", head, "1")), func() {
			c.Notify("message", m("101", "101", "a")) // buffered, also in the page
		})
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"`+head+`"}`)
		msgs := make([]string, 0, last-100)
		for i := 101; i <= last; i++ {
			msgs = append(msgs, m(strconv.Itoa(i), strconv.Itoa(i), "a"))
		}
		c.Reply(hr.ID, page("101", strconv.Itoa(last), true, head, "1", msgs...))
		applied(h)
		hr = c.Take("history", `{"room_id":"a","after":"`+strconv.Itoa(last+1)+`","before":"`+head+`"}`)
		c.Reply(hr.ID, page(strconv.Itoa(last+1), head, false, head, "1"))
		for _, a := range applied(h) {
			if a == "101@101" {
				t.Errorf("101 delivered again at completion")
			}
		}
		var segs []store.Segment
		inspect(h, func(s *store.Store) { segs = s.Segments("a") })
		if len(segs) == 0 || segs[0].Lo <= 101 {
			t.Fatalf("segments %+v: the test needs 101 trimmed", segs)
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(101); ok {
				t.Error("101 is held below every segment")
			}
		})
	})
}

// N69: eviction bounds a failed room's live messages by dropping the
// oldest above C, and C stays; the next recovery pages them again (a
// documented limit of tail, which prints them a second time).
func TestN69_FailedRoomEvictsAboveC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		waitFor[RoomRecovery](h)
		lim := store.DefaultLimits()
		flood(h, c, "a", 121, 121+lim.RoomMessages)
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(121); ok {
				t.Error("the oldest live message above C is kept")
			}
			if n := len(s.Homed("a")); n > lim.RoomMessages {
				t.Errorf("%d messages kept", n)
			}
		})
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("C %d, want 100", tip.Hi)
		}
		c.Notify("room_update", `{"updated":[`+roomRec("a", strconv.Itoa(121+lim.RoomMessages), "1")+`]}`)
		c.Take("history", `{"room_id":"a","after":"101"}`)
	})
}

// N13 (decision 5b, 2026-12-15): at MinPageLimit a recovery pending at a
// close on an oversized frame fails with TooLargeReason, also when other
// requests were pending: the close does not say whose reply it was, and no
// room runs alone to find out. A room above MinPageLimit pending at the
// same close halves instead; two rooms at it both fail. Retry brings a
// failed room back.
func TestN13_MinLimitFailsWithOthersPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1"), roomRec("b", "10", "1"), roomRec("c", "10", "1")), nil)
		for range 3 {
			hr := c.Take("history", "")
			c.Reply(hr.ID, page("", "", false, "10", "1"))
		}
		synctest.Wait()
		onLoop(h, func(l *loop) { l.st.limits = map[string]int{"a": MinPageLimit, "c": MinPageLimit} })
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "20", "1"), roomRec("b", "20", "1"), roomRec("c", "20", "1")), nil)
		c.Take("history", `{"room_id":"a","limit":10}`)
		c.Take("history", `{"room_id":"c","limit":10}`)
		hb := c.Take("history", `{"room_id":"b","limit":200}`) // no room runs alone
		c.Reply(hb.ID, page("11", "20", false, "20", "1", big("15")))
		c.ExpectClosed()
		failed := map[string]bool{}
		for range 2 {
			rr := waitFor[RoomRecovery](h)
			if rr.Phase != PhaseFailed || rr.Reason != TooLargeReason || !rr.NoRetry {
				t.Fatalf("event %+v", rr)
			}
			failed[rr.RoomID] = true
		}
		if !failed["a"] || !failed["c"] {
			t.Fatalf("failed %v, want a and c", failed)
		}
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "20", "1"), roomRec("b", "20", "1"), roomRec("c", "20", "1")), nil)
		c.Take("history", `{"room_id":"b","limit":100}`)
		noRequest(t, c, "history") // a is not asked on its own
		h.s.Retry("a")
		c.Take("history", `{"room_id":"a","limit":10}`)
	})
}

// N13, B7 (decision 5): a room has one limit, for its recoveries and its
// page loads: a close that halves a recovery's limit halves the next page
// load's too, after the recovery completed; and one that halves a page
// load's halves the next recovery's (TestN13_LoadHalvingReachesRecovery).
func TestN13_OneLimitPerRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1100","limit":200}`)
		c.Reply(hr.ID, page("1001", "1100", false, "1100", "1", big("1050")))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1100", "1")), nil)
		hr = c.Take("history", `{"room_id":"a","after":"1001","before":"1100","limit":100}`)
		c.Reply(hr.ID, page("1001", "1100", false, "1100", "1"))
		synctest.Wait()
		h.s.LoadOlder("a", 801)
		c.Take("history", `{"room_id":"a","before":"800","limit":100}`)
	})
}

// N13 (decision 5): the page cap counts pages, so a catch-up at a halved
// limit reaches fewer records before the newest page and the gap (I2c;
// accepted by the user, 2026-12-15). That the limit outlasts a completed
// recovery is TestN13_OneLimitPerRoom's.
func TestN13_HalvedLimitCapsCatchUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(cfg *Config) {
			cfg.PageCap = func(string) int { return 2 }
		})
		onLoop(h, func(l *loop) { l.st.limits = map[string]int{"a": MinPageLimit} })
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"1000","limit":10}`)
		c.Reply(hr.ID, page("101", "110", true, "1000", "1", m("110", "110", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"111","before":"1000","limit":10}`)
		c.Reply(hr.ID, page("111", "120", true, "1000", "1", m("120", "120", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"1000","limit":10}`)
		c.Reply(hr.ID, page("991", "1000", true, "1000", "1", m("1000", "1000", "a")))
		synctest.Wait()
		var segs []store.Segment
		inspect(h, func(s *store.Store) { segs = s.Segments("a") })
		if len(segs) != 2 || segs[0].Hi != 120 || segs[1].Lo != 991 || segs[1].Hi != 1000 {
			t.Errorf("segments %+v", segs)
		}
	})
}

// N13 (decision 5): nothing runs alone, so the room the UI shows recovers
// first even at MinPageLimit (docs/DESIGN.md §8.4).
func TestN13_WatchedAtMinGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1"), roomRec("b", "10", "1"), roomRec("c", "10", "1")), nil)
		for range 3 {
			hr := c.Take("history", "")
			c.Reply(hr.ID, page("", "", false, "10", "1"))
		}
		synctest.Wait()
		onLoop(h, func(l *loop) { l.st.limits = map[string]int{"c": MinPageLimit} })
		h.s.Watch("c")
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "20", "1"), roomRec("b", "20", "1"), roomRec("c", "20", "1")), nil)
		if hr := c.Take("history", ""); !strings.Contains(string(hr.Params), `"room_id":"c"`) || limitOf(t, hr) != MinPageLimit {
			t.Errorf("first request %s", hr.Params)
		}
		c.Take("history", `{"room_id":"a"}`)
		c.Take("history", `{"room_id":"b"}`)
	})
}

// N13, B7 (decision 5): a close that halves a page load's limit halves
// the room's next recovery too: one limit per room.
func TestN13_LoadHalvingReachesRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Reply(hr.ID, page("601", "800", true, "1000", "1", big("700")))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1100", "1")), nil)
		c.Take("history", `{"room_id":"a","after":"1001","before":"1100","limit":100}`)
	})
}
