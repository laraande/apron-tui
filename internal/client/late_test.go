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
				l.noteLate(fmt.Sprintf("r%d", i), "a", PageLimit, false, 0, false)
			}
			if MaxLate != 64 {
				t.Errorf("MaxLate %d, the brief says 64", MaxLate)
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

// minLimit makes room a's next requests ask at MinPageLimit, so that a
// request wrongly blamed at a close fails the room as too large.
func minLimit(h *harness) {
	onLoop(h, func(*loop) { h.s.st.setLimit("a", MinPageLimit) })
}

func tooLargeReports(fails []string) int {
	n := 0
	for _, f := range fails {
		if f == TooLargeReason+"/true" {
			n++
		}
	}
	return n
}

// The user, 2026-12-18: a success clears the suspicion. A recovery of the
// room that completes on the connection clears its timed-out recovery
// requests: the retry for the same page fitted, so the old one was not the
// oversized reply. An oversized frame from anywhere then closes the
// connection: the room is not halved and not failed.
func TestN13_CompletedRecoveryClearsTimedOutSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		minLimit(h)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		h.s.Retry("a")
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "a")))
		if tip := tipOf(t, h, "a"); tip.Hi != 120 || phaseOf(h, "a") != PhaseLive {
			t.Fatalf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
		}
		recoveryFailures(h)
		c.Notify("message", big("300"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "130", "1")), nil)
		hr = c.Take("history", `{"room_id":"a","after":"121","before":"130"}`)
		if got := limitOf(t, hr); got != MinPageLimit {
			t.Errorf("limit %d", got)
		}
		if n := tooLargeReports(recoveryFailures(h)); n != 0 {
			t.Errorf("%d too-large reports", n)
		}
	})
}

// The same for a page load that applies on the connection.
func TestN13_AppliedPageLoadClearsTimedOutSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		minLimit(h)
		h.s.LoadOlder("a", 801)
		c.Take("history", `{"room_id":"a","before":"800"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Reply(hr.ID, page("791", "800", true, "1000", "1"))
		synctest.Wait()
		c.Notify("message", big("1100"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		synctest.Wait()
		onLoop(h, func(*loop) {
			if h.s.st.tracks["a"].loadTooLarge {
				t.Error("loadTooLarge set by a cleared suspect")
			}
		})
		h.s.LoadOlder("a", 791)
		c.Take("history", `{"room_id":"a","before":"790"}`)
		if v := lastView(t, h, "a"); v.Load != nil && v.Load.Failed {
			t.Errorf("load %+v", v.Load)
		}
	})
}

// The failure of another row is not the timed-out load's: it keeps its
// reason when the close comes.
func TestN13_OtherRowFailureKeepsReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		minLimit(h)
		h.s.LoadOlder("a", 801)
		c.Take("history", `{"room_id":"a","before":"800"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		onLoop(h, func(*loop) {
			// Row 777 failed another way, after row 501's load timed out.
			h.s.st.tracks["a"].loadFail = &PageLoad{Row: 777, Failed: true, Reason: "other"}
		})
		c.Notify("message", big("1100"))
		c.ExpectClosed()
		synctest.Wait()
		onLoop(h, func(*loop) {
			if f := h.s.st.tracks["a"].loadFail; f == nil || f.Reason != "other" {
				t.Errorf("loadFail %+v", f)
			}
		})
		_ = srv
	})
}

// A user load that timed out while its room was not live is held, with no
// request. A close on an oversized frame at MinPageLimit fails it as
// holdLoads does a load that was sent: it is not sent again.
func TestN13_HeldLoadTimedOutAtMinFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		minLimit(h)
		h.s.LoadOlder("a", 801)
		c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1100", "1")+`]}`)
		c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		onLoop(h, func(*loop) {
			if tr := h.s.st.tracks["a"]; tr.load == nil || !tr.load.held() {
				t.Errorf("load %+v: want it held", tr.load)
			}
		})
		c.Notify("message", big("1200"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1100", "1")), nil)
		noRequest(t, c, "history")
		onLoop(h, func(*loop) {
			if tr := h.s.st.tracks["a"]; tr.load != nil {
				t.Errorf("load %+v kept for the next connection", tr.load)
			}
		})
		if v := lastView(t, h, "a"); v.Load == nil || !v.Load.Failed || v.Load.Reason != TooLargeReason {
			t.Errorf("load %+v", v.Load)
		}
	})
}

// A room with a request pending and a timed-out one, both at MinPageLimit,
// at the close: one report, one mark.
func TestN13_PendingAndTimedOutReportOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		minLimit(h)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		h.s.Retry("a")
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		recoveryFailures(h)
		c.Notify("message", big("300"))
		c.ExpectClosed()
		if n := tooLargeReports(recoveryFailures(h)); n != 1 {
			t.Errorf("%d too-large reports", n)
		}
	})
}

// A timed-out recovery run again on the connection, its new request
// pending at the close: the limit halves once, not twice.
func TestN13_TimedOutThenPendingHalvesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		h.s.Retry("a")
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Notify("message", big("300"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		if got := limitOf(t, hr); got != 100 {
			t.Errorf("limit %d", got)
		}
	})
}

// F6 over a connection: the request evicted past the bound is no suspect,
// and its late reply is dropped.
func TestN13_EvictedRequestNotSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := range MaxLate {
				l.noteLate(fmt.Sprintf("f%d", i), "zz", PageLimit, false, 0, false)
			}
			if _, ok := l.late[hr.ID]; ok {
				t.Error("the oldest was kept")
			}
		})
		c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "a")))
		synctest.Wait()
		if p := phaseOf(h, "a"); p != PhaseFailed {
			t.Errorf("phase %v: the dropped reply was applied", p)
		}
		c.Notify("message", big("300"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr = c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		if got := limitOf(t, hr); got != PageLimit {
			t.Errorf("limit %d", got)
		}
	})
}

// A timed-out request is no suspect once its room's request is forgotten
// for another reason: the N3 reset of the room, an identity change on the
// connection, and the drop of a page load.
func TestN13_OtherDropsClearSuspects(t *testing.T) {
	count := func(h *harness) (n int) {
		onLoop(h, func(l *loop) { n = len(l.late) })
		return n
	}
	t.Run("reset", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c = reconnectAt120(t, srv, c)
			c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			if n := count(h); n != 1 {
				t.Fatalf("%d suspects", n)
			}
			// A head below C: another log (step 1, N3).
			c.Notify("room_update", `{"updated":[`+roomRec("a", "50", "1")+`]}`)
			synctest.Wait()
			if n := count(h); n != 0 {
				t.Errorf("%d suspects after the reset", n)
			}
		})
	})
	t.Run("identity change", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c = reconnectAt120(t, srv, c)
			c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			synctest.Wait()
			if n := count(h); n != 0 {
				t.Errorf("%d suspects after the identity change", n)
			}
		})
	})
	t.Run("page load dropped", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			c.Take("history", `{"room_id":"a","before":"800"}`)
			time.Sleep(ReadTimeout + time.Second)
			synctest.Wait()
			if n := count(h); n != 1 {
				t.Fatalf("%d suspects", n)
			}
			onLoop(h, func(l *loop) { h.s.st.dropLoad(l, "a", h.s.st.tracks["a"]) })
			if n := count(h); n != 0 {
				t.Errorf("%d suspects after dropLoad", n)
			}
		})
	})
}

// A page of another row that applies is not the retry of the timed-out
// load: row A's load timed out, row B's page applies, and A's oversized
// reply then closes the connection: A is still blamed.
func TestN13_OtherRowPageKeepsTimedOutLoadSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		minLimit(h)
		h.s.LoadOlder("a", 801) // row 501, older
		c.Take("history", `{"room_id":"a","before":"800"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		h.s.LoadGap("a", 501, FromAbove) // row 501, newer: another load
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		c.Reply(hr.ID, page("501", "700", true, "1000", "1", m("600", "600", "a")))
		synctest.Wait()
		c.Notify("message", big("1100"))
		c.ExpectClosed()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		synctest.Wait()
		onLoop(h, func(*loop) {
			if !h.s.st.tracks["a"].loadTooLarge {
				t.Error("loadTooLarge not set: the other row's page cleared the suspect")
			}
		})
	})
}

// A recovery that completes without any history reply on the connection
// (a head at or below C, a floor past H) did not retry the timed-out
// request: it stays a suspect.
func TestN13_CompletionWithoutReplyKeepsSuspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			tr := l.st.tracks["a"]
			r := &recovery{room: "a", h: 100}
			tr.rec, tr.phase = r, PhaseRecovering
			l.complete(tr, r) // as step 3 does for a head at C: no request
			if len(l.late) != 1 {
				t.Errorf("%d suspects after a completion without a reply", len(l.late))
			}
		})
		_ = srv
	})
}
