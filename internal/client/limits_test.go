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
		synctest.Wait()
		for {
			select {
			case e := <-h.events:
				if _, ok := e.(MessageApplied); !ok {
					other = append(other, e)
				}
			default:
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
// across a reconnect too; Retry asks again at MinPageLimit, and a
// completed recovery goes back to PageLimit.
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
		if limitOf(t, hr) != PageLimit {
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
