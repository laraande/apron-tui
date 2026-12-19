package client

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// N13 (F5, F6): a room's history request that timed out on a connection
// stays a suspect there until its reply or the close, as the probe's does
// (TestN6_TimedOutProbeOversizedHalves).

// recoveryFailures drains the events and returns the RoomRecovery failures
// of room a, as "reason/noretry".
func recoveryFailures(h *harness) []string {
	var out []string
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			if rr, ok := e.(RoomRecovery); ok && rr.Phase == PhaseFailed {
				out = append(out, fmt.Sprintf("%s/%v", rr.Reason, rr.NoRetry))
			}
			continue
		default:
		}
		return out
	}
}

// timedOutRecovery plays a connection whose recovery request of room a is
// not answered in ReadTimeout, then answered with a page above the read
// limit, which closes it. It returns the request's limit and the next
// connection, listed at head 120.
func timedOutRecovery(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn) (int, *fakeserver.Conn) {
	t.Helper()
	hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
	time.Sleep(ReadTimeout + time.Second)
	synctest.Wait()
	c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
	c.ExpectClosed()
	next := srv.Accept()
	connect(t, next, listing(roomRec("a", "120", "1")), nil)
	return limitOf(t, hr), next
}

// C8: a recovery's request that timed out, then an oversized close on that
// connection, halves the room's limit.
func TestN13_TimedOutRecoveryOversizedHalves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		sent, c := timedOutRecovery(t, srv, c)
		if sent != PageLimit {
			t.Errorf("first limit %d", sent)
		}
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		if got := limitOf(t, hr); got != 100 {
			t.Errorf("limit after a late oversized reply %d", got)
		}
	})
}

// C8: the same for a page load's request.
func TestN13_TimedOutPageLoadOversizedHalves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		c.Reply(hr.ID, page("601", "800", true, "1000", "1", big("700")))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		h.s.LoadOlder("a", 801)
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		if got := limitOf(t, hr); got != 100 {
			t.Errorf("limit after a late oversized reply %d", got)
		}
	})
}

// C8: a late reply within the read limit ends the suspicion: a later close
// on another oversized frame does not halve the room's limit.
func TestN13_TimedOutRequestSmallReplyNotHalved(t *testing.T) {
	t.Run("recovery", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, _, c := liveAt100(t, nil)
			c = reconnectAt120(t, srv, c)
			hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "a")))
			synctest.Wait()
			c.Notify("message", big("300"))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "120", "1")), nil)
			hr = c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			if got := limitOf(t, hr); got != PageLimit {
				t.Errorf("limit after a small late reply and another close %d", got)
			}
		})
	})
	t.Run("page load", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			c.Reply(hr.ID, page("791", "800", true, "1000", "1"))
			synctest.Wait()
			c.Notify("message", big("1100"))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1000", "1")), nil)
			h.s.LoadOlder("a", 801)
			hr = c.Take("history", `{"room_id":"a","before":"800"}`)
			if got := limitOf(t, hr); got != PageLimit {
				t.Errorf("limit after a small late reply and another close %d", got)
			}
		})
	})
}

// C9: at MinPageLimit a timed-out recovery's request, then an oversized
// close, marks the room too large: its failure is reported with
// TooLargeReason, it is not asked again on its own, across a reconnect too.
func TestN13_TimedOutRecoveryAtMinFailsTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		var limits []int
		for {
			var sent int
			sent, c = timedOutRecovery(t, srv, c)
			limits = append(limits, sent)
			if sent <= MinPageLimit || len(limits) == 7 {
				break
			}
		}
		if got := fmt.Sprint(limits); got != "[200 100 50 25 12 10]" {
			t.Errorf("limits %s", got)
		}
		fails := recoveryFailures(h)
		if n := len(fails); n == 0 || fails[n-1] != TooLargeReason+"/true" {
			t.Errorf("failures %v", fails)
		}
		noRequest(t, c, "history")
		if p := phaseOf(h, "a"); p != PhaseFailed {
			t.Errorf("phase %v", p)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		noRequest(t, c, "history")
		if fails := recoveryFailures(h); len(fails) != 0 {
			t.Errorf("reported again: %v", fails)
		}
	})
}

// C9: a page load's request that timed out at MinPageLimit, then an
// oversized close: the load fails with TooLargeReason and is not sent
// again on its own (loadTooLarge).
func TestN13_TimedOutPageLoadAtMinFailsTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		var limits []int
		for {
			h.s.LoadOlder("a", 801)
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			limits = append(limits, limitOf(t, hr))
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			c.Reply(hr.ID, page("601", "800", true, "1000", "1", big("700")))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1000", "1")), nil)
			if limits[len(limits)-1] <= MinPageLimit || len(limits) == 7 {
				break
			}
		}
		if got := fmt.Sprint(limits); got != "[200 100 50 25 12 10]" {
			t.Errorf("limits %s", got)
		}
		noRequest(t, c, "history")
		v := lastView(t, h, "a")
		if f := v.Load; f == nil || !f.Failed || f.Reason != TooLargeReason {
			t.Fatalf("load %+v", f)
		}
		onLoop(h, func(*loop) {
			if !h.s.st.tracks["a"].loadTooLarge {
				t.Error("loadTooLarge not set")
			}
		})
	})
}

// C10 (F6): at most 64 timed-out requests are kept per connection, the
// oldest forgotten.
func TestN13_TimedOutRequestsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100(t, nil)
		onLoop(h, func(l *loop) {
			for i := range MaxLate + 5 {
				l.noteLate(fmt.Sprintf("r%d", i), "a", PageLimit, false)
			}
			if n := len(l.late); n != MaxLate {
				t.Errorf("%d kept, want %d", n, MaxLate)
			}
			if _, ok := l.late["r0"]; ok {
				t.Error("the oldest was kept")
			}
			if _, ok := l.late[fmt.Sprintf("r%d", MaxLate+4)]; !ok {
				t.Error("the newest was forgotten")
			}
		})
	})
}

// F5: a request forgotten for another reason than its timeout is no
// suspect: the room untracked (left, not listed) takes its record along.
func TestN13_ForgottenRequestNotSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			if len(l.late) != 1 {
				t.Errorf("%d timed-out requests kept", len(l.late))
				return
			}
			l.untrack("a", false)
			if len(l.late) != 0 {
				t.Errorf("%d kept after the room was untracked", len(l.late))
			}
		})
		c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr = c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		if got := limitOf(t, hr); got != PageLimit {
			t.Errorf("limit after a forgotten request's close %d", got)
		}
	})
}
