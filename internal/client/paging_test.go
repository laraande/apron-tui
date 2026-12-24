package client

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Page loads after a recovery (docs/DESIGN.md §6.4 LoadOlder, LoadNewer,
// LoadGap; slice M2.4a1). Each runs in a synctest bubble over fakeserver's
// in-memory pipes.

// gapRoom is room a after a recovery capped at two pages: the segments
// [1, 500] and [801, 1000], with the gap row 501..800 between. Message
// 400 is in the older one, 1000 in the tip.
func gapRoom(t *testing.T, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv, h, c := liveAt100(t, func(cfg *Config) {
		cfg.PageCap = func(string) int { return 2 }
		if mut != nil {
			mut(cfg)
		}
	})
	c.Close()
	c = srv.Accept()
	connect(t, c, listing(roomRec("a", "1000", "1")), nil)
	hr := c.Take("history", `{"room_id":"a","after":"101","before":"1000"}`)
	c.Reply(hr.ID, page("101", "300", true, "1000", "1", m("300", "300", "a")))
	hr = c.Take("history", `{"room_id":"a","after":"301","before":"1000"}`)
	c.Reply(hr.ID, page("301", "500", true, "1000", "1", m("400", "400", "a")))
	hr = c.Take("history", `{"room_id":"a","before":"1000"}`)
	c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("1000", "1000", "a")))
	wantSegs(t, h, "a", "[1 500] [801 1000]")
	applied(h)
	return srv, h, c
}

// segsOf is the room's segments, as "[lo hi] ...".
func segsOf(h *harness, room string) string {
	synctest.Wait()
	var out []string
	inspect(h, func(s *store.Store) {
		for _, g := range s.Segments(room) {
			out = append(out, fmt.Sprintf("[%d %d]", g.Lo, g.Hi))
		}
	})
	return strings.Join(out, " ")
}

func wantSegs(t *testing.T, h *harness, room, want string) {
	t.Helper()
	if got := segsOf(h, room); got != want {
		t.Fatalf("segments %s, want %s", got, want)
	}
}

// lastView watches room and returns the last RoomView sent.
func lastView(t *testing.T, h *harness, room string) RoomView {
	t.Helper()
	h.s.Watch(room)
	time.Sleep(ViewEvery)
	var v RoomView
	got := false
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			if rv, ok := e.(RoomView); ok && rv.RoomID == room {
				v, got = rv, true
			}
			continue
		default:
		}
		break
	}
	if !got {
		t.Fatal("no RoomView")
	}
	return v
}

func kinds(v RoomView) []store.RowKind {
	var out []store.RowKind
	for _, r := range v.Rows {
		out = append(out, r.Kind)
	}
	return out
}

func hasRow(v RoomView, k store.RowKind) bool {
	for _, r := range v.Rows {
		if r.Kind == k {
			return true
		}
	}
	return false
}

// C1, V-UX-5: from above, the gap loads forward from the upper segment's
// hi + 1 to the lower one's lo - 1, and its records continue the upper
// segment, above the gap row.
func TestLoadGapFromAbove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadGap("a", 501, FromAbove)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		c.Reply(hr.ID, page("501", "700", true, "1000", "1", m("600", "600", "a")))
		wantSegs(t, h, "a", "[1 700] [801 1000]")
		if got := applied(h); strings.Join(got, " ") != "600@600" {
			t.Errorf("applied %v", got)
		}
		v := lastView(t, h, "a")
		var gap store.Row
		for _, r := range v.Rows {
			if r.Kind == store.RowGap {
				gap = r.Row
			}
		}
		if gap.From != 701 || gap.To != 800 {
			t.Errorf("gap row %+v", gap)
		}
		if v.Load != nil {
			t.Errorf("load %+v after the page", v.Load)
		}
		// One page per call (B6).
		noRequest(t, c, "history")
	})
}

// C2, V-UX-5: from below, the gap loads backward from the lower segment's
// lo - 1, without after, and its records join the lower segment, below the
// gap row.
func TestLoadGapFromBelow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		if strings.Contains(string(hr.Params), "after") {
			t.Fatalf("backward load with after: %s", hr.Raw)
		}
		c.Reply(hr.ID, page("601", "800", true, "1000", "1", m("700", "700", "a")))
		wantSegs(t, h, "a", "[1 500] [601 1000]")
		if got := applied(h); strings.Join(got, " ") != "700@700" {
			t.Errorf("applied %v", got)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 1000 {
			t.Errorf("C %d", tip.Hi)
		}
	})
}

// C3, UX-8: loading the gap until the segments touch merges them, and the
// view has no gap row, from either side.
func TestLoadGapMerges(t *testing.T) {
	for _, side := range []Side{FromAbove, FromBelow} {
		t.Run(fmt.Sprint(side), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := gapRoom(t, nil)
				h.s.LoadGap("a", 501, side)
				if side == FromAbove {
					hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
					c.Reply(hr.ID, page("501", "700", true, "1000", "1"))
					synctest.Wait() // the reply first: an ask while it is in flight does nothing (B6)
					h.s.LoadGap("a", 701, side)
					hr = c.Take("history", `{"room_id":"a","after":"701","before":"800"}`)
					c.Reply(hr.ID, page("701", "800", false, "1000", "1", m("750", "750", "a")))
				} else {
					hr := c.Take("history", `{"room_id":"a","before":"800"}`)
					c.Reply(hr.ID, page("601", "800", true, "1000", "1"))
					synctest.Wait() // the reply first: an ask while it is in flight does nothing (B6)
					h.s.LoadGap("a", 501, side)
					hr = c.Take("history", `{"room_id":"a","before":"600"}`)
					c.Reply(hr.ID, page("501", "600", true, "1000", "1", m("550", "550", "a")))
				}
				wantSegs(t, h, "a", "[1 1000]")
				v := lastView(t, h, "a")
				if hasRow(v, store.RowGap) || !hasRow(v, store.RowStart) {
					t.Errorf("rows %v", kinds(v))
				}
				if tip := tipOf(t, h, "a"); tip.Hi != 1000 || phaseOf(h, "a") != PhaseLive {
					t.Errorf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
				}
			})
		})
	}
}

// C4, V-P-5: a message above the gap whose delete lies in the gap shows as
// it was until the gap loads forward; then it is a tombstone.
func TestLoadGapTombstone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		deleted := `{"message_id":"400","log_id":"650","room_id":"a","deleted":true}`
		row := func() store.Row {
			for _, r := range lastView(t, h, "a").Rows {
				if r.Kind == store.RowMessage && r.Msg.ID == 400 {
					return r.Row
				}
			}
			t.Fatal("no row for message 400")
			return store.Row{}
		}
		if row().Msg.Deleted {
			t.Fatal("deleted before the gap loaded")
		}
		h.s.LoadGap("a", 501, FromAbove)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		c.Reply(hr.ID, page("501", "800", false, "1000", "1", deleted))
		if !row().Msg.Deleted {
			t.Error("message 400 is not a tombstone after the forward load")
		}
	})
}

// C6: LoadOlder pages back from the oldest segment; a page with more:
// true moves its lo to first_log_id under the older row, and one with
// more: false sets it to F: the view shows the start row.
func TestLoadOlderToFloor(t *testing.T) {
	for _, last := range []string{"more false", "first at F"} {
		t.Run(last, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				connect(t, c, listing(roomRec("a", "1000", "50")), nil)
				hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
				c.Reply(hr.ID, page("801", "1000", true, "1000", "50", m("900", "900", "a")))
				wantSegs(t, h, "a", "[801 1000]")
				v := lastView(t, h, "a")
				if !hasRow(v, store.RowOlder) || hasRow(v, store.RowStart) {
					t.Fatalf("rows %v", kinds(v))
				}
				h.s.LoadOlder("a", 0)
				hr = c.Take("history", `{"room_id":"a","before":"800"}`)
				if v := lastView(t, h, "a"); v.Load == nil || v.Load.Row != 0 || !v.Load.Older || v.Load.Failed {
					t.Errorf("load in flight %+v", v.Load)
				}
				c.Reply(hr.ID, page("601", "800", true, "1000", "50", m("700", "700", "a")))
				wantSegs(t, h, "a", "[601 1000]")
				h.s.LoadOlder("a", 0)
				hr = c.Take("history", `{"room_id":"a","before":"600"}`)
				if last == "more false" {
					c.Reply(hr.ID, page("50", "600", false, "1000", "50", m("500", "500", "a")))
				} else {
					c.Reply(hr.ID, page("40", "600", true, "1000", "50", m("500", "500", "a")))
				}
				wantSegs(t, h, "a", "[50 1000]")
				v = lastView(t, h, "a")
				if hasRow(v, store.RowOlder) || !hasRow(v, store.RowStart) {
					t.Errorf("rows %v", kinds(v))
				}
				// The start is reached: nothing more to load (C15).
				h.s.LoadOlder("a", 0)
				noRequest(t, c, "history")
			})
		})
	}
}

// C7: a forward load overtaken by the floor (history discarded from its
// after on) ignores the page, trims the room at the floor, and adds the
// discarded row; the tip, above the floor, stays.
func TestLoadNewerOvertaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadNewer("a", 500)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		c.Reply(hr.ID, page("700", "800", false, "1000", "700", m("750", "750", "a")))
		wantSegs(t, h, "a", "[801 1000]")
		if got := applied(h); len(got) != 0 {
			t.Errorf("applied %v from an overtaken page", got)
		}
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(400); ok {
				t.Error("message 400 below the floor kept")
			}
		})
		v := lastView(t, h, "a")
		if !hasRow(v, store.RowDiscarded) || hasRow(v, store.RowGap) {
			t.Errorf("rows %v", kinds(v))
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 1000 || phaseOf(h, "a") != PhaseLive {
			t.Errorf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
		}
	})
}

// C8, B1: a load that fails (an error, an invalid page, no reply in 30 s)
// leaves the room live, C and the rows as they were; the RoomView carries
// the failure on its row with the server's message. Nothing retries on a
// timer; the next ask of the row tries again and clears it.
func TestPageLoadFails(t *testing.T) {
	for _, how := range []string{"error", "invalid", "timeout"} {
		t.Run(how, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := gapRoom(t, nil)
				before := lastView(t, h, "a")
				h.s.LoadGap("a", 501, FromAbove)
				hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
				switch how {
				case "error":
					c.ReplyError(hr.ID, -32603, "db down")
				case "invalid":
					c.Reply(hr.ID, `{"more":"yes","latest_log_id":"1000","history_log_id":"1"}`)
				case "timeout":
					time.Sleep(ReadTimeout)
				}
				wantSegs(t, h, "a", "[1 500] [801 1000]")
				if p := phaseOf(h, "a"); p != PhaseLive {
					t.Errorf("phase %v", p)
				}
				v := lastView(t, h, "a")
				if fmt.Sprint(kinds(v)) != fmt.Sprint(kinds(before)) {
					t.Errorf("rows %v, before %v", kinds(v), kinds(before))
				}
				f := v.Load
				if f == nil || !f.Failed || f.Row != 501 || f.Older || f.Reason == "" {
					t.Fatalf("load %+v", f)
				}
				if how == "error" && (f.Message != "db down" || f.Reason != "the server refused a history request") {
					t.Errorf("failure %+v", f)
				}
				if how == "timeout" && f.Reason != "no reply to a history request" {
					t.Errorf("failure %+v", f)
				}
				time.Sleep(time.Hour)
				noRequest(t, c, "history")
				h.s.LoadGap("a", 501, FromAbove)
				c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
				if v := lastView(t, h, "a"); v.Load == nil || v.Load.Failed {
					t.Errorf("load after asking again %+v", v.Load)
				}
			})
		})
	}
}

// C9, B2, N65: a retry_after up to 5 s sends the same request again, with
// the same id, after the wait; a longer one fails the load with the wait,
// and so does the fourth in a row.
func TestN65_PageLoadRetryAfter(t *testing.T) {
	retry := func(c *fakeserver.Conn, id string, sec int) {
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":%d}}}`, id, sec))
	}
	t.Run("short", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			first := c.Take("history", `{"room_id":"a","before":"800"}`)
			retry(c, first.ID, 5)
			time.Sleep(4 * time.Second)
			noRequest(t, c, "history")
			if v := lastView(t, h, "a"); v.Load == nil || v.Load.Failed || v.Load.Row != 501 || !v.Load.Older {
				t.Errorf("load while waiting %+v", v.Load)
			}
			time.Sleep(time.Second)
			again := c.Take("history", `{"room_id":"a","before":"800"}`)
			if again.ID != first.ID || string(again.Params) != string(first.Params) {
				t.Errorf("asked again %s, first %s", again.Raw, first.Raw)
			}
			c.Reply(again.ID, page("601", "800", true, "1000", "1"))
			wantSegs(t, h, "a", "[1 500] [601 1000]")
		})
	})
	t.Run("long", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			first := c.Take("history", `{"room_id":"a","before":"800"}`)
			retry(c, first.ID, 12)
			v := lastView(t, h, "a")
			if f := v.Load; f == nil || !f.Failed || f.RetryIn != 12*time.Second || f.Row != 501 {
				t.Fatalf("load %+v", f)
			}
			time.Sleep(time.Hour)
			noRequest(t, c, "history")
			if p := phaseOf(h, "a"); p != PhaseLive {
				t.Errorf("phase %v", p)
			}
		})
	})
	t.Run("fourth", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			for range MaxWaits {
				retry(c, hr.ID, 1)
				time.Sleep(time.Second)
				hr = c.Take("history", `{"room_id":"a","before":"800"}`)
			}
			retry(c, hr.ID, 1)
			v := lastView(t, h, "a")
			// With the wait (B2; found by the code and spec reviews).
			if f := v.Load; f == nil || !f.Failed || f.Reason != "the server asked to wait 4 times in a row" || f.RetryIn != time.Second {
				t.Fatalf("load %+v", f)
			}
			time.Sleep(time.Hour)
			noRequest(t, c, "history")
		})
	})
}

// B2, B3, N65: a load whose segment goes during its short retry_after wait
// (the server discarded the history it continues) is dropped when the wait
// ends: nothing is sent, and the room takes the next ask.
func TestN65_PageLoadSegmentGoneInWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadGap("a", 501, FromAbove)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":5}}}`)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1000", "700")+`]}`)
		wantSegs(t, h, "a", "[801 1000]")
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Fatalf("phase %v, want live: the wait ends another way", p)
		}
		onLoop(h, func(*loop) {
			if p := h.s.st.tracks["a"].load; p == nil || !p.waiting {
				t.Errorf("load %+v, want it still waiting", p)
			}
		})
		time.Sleep(5 * time.Second)
		noRequest(t, c, "history")
		if v := lastView(t, h, "a"); v.Load != nil {
			t.Errorf("load after the wait %+v", v.Load)
		}
		h.s.LoadOlder("a", 801)
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Reply(hr.ID, page("700", "800", false, "1000", "700"))
		wantSegs(t, h, "a", "[700 1000]")
	})
}

// C21, B2, N65: after a load failed on a long retry_after, or on the
// fourth in a row, the room remembers when the wait ends. An ask before
// then is held, a newer one replaces it, and it is sent when the wait
// ends, not before; a disconnect meanwhile keeps it held, and B3's drops
// apply. Until then the RoomView shows the held ask with when the wait
// ends (RetryAt), or with none held the failure, its RetryAt zero once the
// wait is over (M2.4a2 B8).
func TestN65_PageLoadHeldUntilWaitEnds(t *testing.T) {
	retry := func(c *fakeserver.Conn, id string, sec int) {
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":%d}}}`, id, sec))
	}
	// failLong fails a LoadOlder of the room on a 12 s wait, and returns
	// when the wait ends.
	failLong := func(t *testing.T, h *harness, c *fakeserver.Conn) time.Time {
		t.Helper()
		h.s.LoadOlder("a", 801)
		first := c.Take("history", `{"room_id":"a","before":"800"}`)
		retry(c, first.ID, 12)
		synctest.Wait()
		end := time.Now().Add(12 * time.Second)
		v := lastView(t, h, "a")
		if f := v.Load; f == nil || !f.Failed || f.RetryIn != 12*time.Second || !f.RetryAt.Equal(end) {
			t.Fatalf("load %+v, want failed until %v", f, end)
		}
		return end
	}
	t.Run("held", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			time.Sleep(2 * time.Second)
			h.s.LoadOlder("a", 801)
			noRequest(t, c, "history")
			// The held ask shows in the view, with when it is sent, rather
			// than the failure (slice M2.4a2 B8, C4/P2).
			if f := lastView(t, h, "a").Load; f == nil || f.Failed || f.Row != 501 || !f.Older || !f.RetryAt.Equal(end) {
				t.Errorf("load during the wait %+v", f)
			}
			h.s.LoadGap("a", 501, FromAbove) // replaces the held one
			time.Sleep(time.Until(end) - time.Millisecond)
			noRequest(t, c, "history")
			time.Sleep(time.Millisecond)
			hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
			noRequest(t, c, "history")
			if v := lastView(t, h, "a"); v.Load == nil || v.Load.Failed || v.Load.Older {
				t.Errorf("load sent %+v", v.Load)
			}
			c.Reply(hr.ID, page("501", "800", false, "1000", "1"))
			wantSegs(t, h, "a", "[1 1000]")
		})
	})
	// The held ask, sent when the wait ends, loads a page and its row
	// stays: the failure goes with it (found by the code and spec
	// reviews).
	t.Run("row stays", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			h.s.LoadOlder("a", 801)
			time.Sleep(time.Until(end))
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			c.Reply(hr.ID, page("601", "800", true, "1000", "1"))
			wantSegs(t, h, "a", "[1 500] [601 1000]")
			if v := lastView(t, h, "a"); v.Load != nil {
				t.Errorf("load after the page %+v", v.Load)
			}
		})
	})
	// A view built after the wait's timer fired, before its message is
	// handled, does not end the wait: the held ask is still sent (found by
	// the code review).
	t.Run("view at the end", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			h.s.LoadOlder("a", 801)
			time.Sleep(time.Until(end) - time.Millisecond)
			noRequest(t, c, "history")
			onLoop(h, func(l *loop) {
				time.Sleep(2 * time.Millisecond) // the timer fires; its message waits
				l.st.loadView("a", nil)
			})
			c.Take("history", `{"room_id":"a","before":"800"}`)
		})
	})
	t.Run("no ask", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			time.Sleep(time.Until(end) + time.Second)
			noRequest(t, c, "history")
			// The end of the wait sends a view by itself, its RetryAt zero.
			sent := false
			for len(h.events) > 0 {
				if v, ok := (<-h.events).(RoomView); ok && v.Load != nil && v.Load.Failed && v.Load.RetryAt.IsZero() {
					sent = true
				}
			}
			if !sent {
				t.Error("no RoomView at the end of the wait")
			}
			// The failure stays until the row is asked again; the wait is over.
			if f := lastView(t, h, "a").Load; f == nil || !f.Failed || !f.RetryAt.IsZero() || f.RetryIn != 12*time.Second {
				t.Errorf("load after the wait %+v", f)
			}
			h.s.LoadOlder("a", 801)
			c.Take("history", `{"room_id":"a","before":"800"}`)
		})
	})
	t.Run("fourth", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			for range MaxWaits {
				retry(c, hr.ID, 2)
				time.Sleep(2 * time.Second)
				hr = c.Take("history", `{"room_id":"a","before":"800"}`)
			}
			retry(c, hr.ID, 2)
			synctest.Wait()
			h.s.LoadOlder("a", 801)
			time.Sleep(time.Second)
			noRequest(t, c, "history")
			time.Sleep(time.Second)
			c.Take("history", `{"room_id":"a","before":"800"}`)
		})
	})
	t.Run("disconnect", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			h.s.LoadOlder("a", 801)
			c.Close()
			synctest.Wait()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1000", "1")), nil)
			if time.Until(end) <= 0 {
				t.Fatal("the reconnect outlasted the wait")
			}
			noRequest(t, c, "history")
			time.Sleep(time.Until(end))
			c.Take("history", `{"room_id":"a","before":"800"}`)
		})
	})
	t.Run("dropped", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			end := failLong(t, h, c)
			h.s.LoadOlder("a", 801)
			c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
			time.Sleep(time.Until(end) + time.Second)
			noRequest(t, c, "history")
		})
	})
}

// C10, B3: a load asked while the room is not live is held, one per room,
// and sent once the room is live again, if its row is still there; a
// newer ask replaces it; leaving the room, a reset, history going away,
// and another account (signed in, or a user notification on the same
// connection) drop it; a load in flight at a disconnect is held.
func TestPageLoadWaitsForLive(t *testing.T) {
	// reconnect drops the connection and plays the next one to its
	// listing, with head 1000: the room is live at once.
	reconnect := func(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn, ask func()) *fakeserver.Conn {
		c.Close()
		synctest.Wait()
		if ask != nil {
			ask()
		}
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		return c
	}
	t.Run("disconnected", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := gapRoom(t, nil)
			c = reconnect(t, srv, c, func() {
				h.s.LoadGap("a", 501, FromBelow)
				h.s.LoadGap("a", 501, FromAbove) // replaces the held one
				if v := lastView(t, h, "a"); v.Load == nil || v.Load.Failed || v.Load.Older {
					t.Errorf("held load %+v", v.Load)
				}
			})
			c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
			noRequest(t, c, "history")
		})
	})
	t.Run("recovering", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := gapRoom(t, nil)
			c.Close()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1010", "1")), nil)
			hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1010"}`)
			h.s.LoadOlder("a", 0) // the start is reached: nothing
			h.s.LoadNewer("a", 500)
			noRequest(t, c, "history")
			c.Reply(hr.ID, page("1001", "1010", false, "1010", "1"))
			c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		})
	})
	t.Run("in flight", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := gapRoom(t, nil)
			h.s.LoadOlder("a", 801)
			first := c.Take("history", `{"room_id":"a","before":"800"}`)
			c = reconnect(t, srv, c, nil)
			again := c.Take("history", `{"room_id":"a","before":"800"}`)
			if string(again.Params) != string(first.Params) {
				t.Errorf("sent again %s, first %s", again.Raw, first.Raw)
			}
			c.Reply(again.ID, page("601", "800", true, "1000", "1"))
			wantSegs(t, h, "a", "[1 500] [601 1000]")
		})
	})
	drops := map[string]func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn{
		"left": func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
			c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
			return c
		},
		"reset": func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "900", "1")), nil) // a head below C: another log (N3)
			hr := c.Take("history", `{"room_id":"a","before":"900"}`)
			c.Reply(hr.ID, page("1", "900", false, "900", "1"))
			return c
		},
		"no history": func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, listing(roomRec("a", "1000", "1")))
			return c
		},
		"other account": func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			c.SendServer(histServer)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"bob"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, listing(roomRec("a", "1000", "1")))
			if hr, ok := c.TryTake("history", ""); ok {
				c.Reply(hr.ID, page("801", "1000", true, "1000", "1"))
			}
			return c
		},
		// The same connection now acts as another account (§3.3.3): a
		// user notification, not a sign-in (found by the code and spec
		// reviews).
		"identity notification": func(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, listing(roomRec("a", "1000", "1")))
			return c
		},
	}
	for name, drop := range drops {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := gapRoom(t, nil)
				// Held while the room recovers: its head moved.
				c.Notify("room_update", `{"updated":[`+roomRec("a", "1010", "1")+`]}`)
				hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1010"}`)
				h.s.LoadNewer("a", 500)
				noRequest(t, c, "history")
				c = drop(t, h, srv, c)
				if name == "left" {
					c.Reply(hr.ID, page("1001", "1010", false, "1010", "1"))
				}
				synctest.Wait()
				for {
					f, ok := c.TryTake("history", "")
					if !ok {
						break
					}
					if strings.Contains(string(f.Params), `"after":"501"`) {
						t.Fatalf("the dropped load was sent: %s", f.Raw)
					}
					c.Reply(f.ID, page("", "", false, "1000", "1"))
					synctest.Wait()
				}
			})
		})
	}
}

// N65 (interim): a page load in flight when the connection ends is held
// and sent on the next connection with the same params under a new id,
// though §1.2 says a retry SHOULD keep its id also across reconnects (B3).
func TestN65_HeldPageLoadTakesNewID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		first := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Close()
		synctest.Wait()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		again := c.Take("history", `{"room_id":"a","before":"800"}`)
		if again.ID == first.ID {
			t.Errorf("a new connection reuses the id %s", first.ID)
		}
		if string(again.Params) != string(first.Params) {
			t.Errorf("sent again %s, first %s", again.Raw, first.Raw)
		}
	})
}

// C13, B6: one page per call, and an ask while a load of the room is in
// flight sends nothing.
func TestOneLoadPerRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadGap("a", 501, FromAbove)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800"}`)
		h.s.LoadGap("a", 501, FromBelow)
		h.s.LoadOlder("a", 801)
		h.s.LoadNewer("a", 500)
		noRequest(t, c, "history")
		c.Reply(hr.ID, page("501", "600", true, "1000", "1"))
		noRequest(t, c, "history") // one page: the UI asks for the next
		// The reply first: an ask while it is in flight does nothing (B6).
		synctest.Wait()
		h.s.LoadGap("a", 601, FromBelow)
		c.Take("history", `{"room_id":"a","before":"800"}`)
	})
}

// C14, B7, N13: a close on a frame above the read limit while a load is
// pending halves the room's limit for the rest of the process and holds
// the load, which goes again once the room is live; at MinPageLimit the
// load fails with TooLargeReason and is not sent again on its own.
func TestN13_PageLoadHalves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		var limits []int
		for {
			hr := c.Take("history", `{"room_id":"a","before":"800"}`)
			limits = append(limits, limitOf(t, hr))
			c.Reply(hr.ID, page("601", "800", true, "1000", "1", big("700")))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1000", "1")), nil)
			if limits[len(limits)-1] <= MinPageLimit {
				break
			}
		}
		if got := fmt.Sprint(limits); got != "[200 100 50 25 12 10]" {
			t.Errorf("limits %s", got)
		}
		noRequest(t, c, "history")
		v := lastView(t, h, "a")
		if f := v.Load; f == nil || !f.Failed || f.Reason != TooLargeReason || f.Row != 501 {
			t.Fatalf("load %+v", f)
		}
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
		// Asked again, at the least limit. The limit stays halved for the
		// room until the process ends: a page that applies, or a
		// reconnect, does not take it back to PageLimit.
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		if limitOf(t, hr) != MinPageLimit {
			t.Errorf("limit %d", limitOf(t, hr))
		}
		c.Reply(hr.ID, page("791", "800", true, "1000", "1"))
		synctest.Wait() // the reply first: an ask while it is in flight does nothing (B6)
		h.s.LoadOlder("a", 791)
		hr = c.Take("history", `{"room_id":"a","before":"790"}`)
		if limitOf(t, hr) != MinPageLimit {
			t.Errorf("limit after a page %d", limitOf(t, hr))
		}
		c.Reply(hr.ID, page("781", "790", true, "1000", "1"))
		synctest.Wait()
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		h.s.LoadOlder("a", 781)
		if hr := c.Take("history", `{"room_id":"a","before":"780"}`); limitOf(t, hr) != MinPageLimit {
			t.Errorf("limit after a reconnect %d", limitOf(t, hr))
		}
	})
}

// C15: a load sends nothing on a room that is not tracked (no history, or
// not joined), past CanLoadOlder (docs/DESIGN.md §4.6), with the start
// reached, or for a segment it cannot continue (the tip, a gap that is not
// there).
func TestLoadNotAvailable(t *testing.T) {
	t.Run("no history", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, listing(roomRec("a", "1000", "1")))
			c.Notify("message", m("1001", "1001", "a"))
			synctest.Wait()
			h.s.LoadOlder("a", 0)
			h.s.LoadGap("a", 1, FromBelow)
			noRequest(t, c, "history")
		})
	})
	t.Run("not joined", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			c.Notify("room_update", `{"updated":[{"room_id":"b","log_id":"5","title":"B","latest_log_id":"900","history_log_id":"1"}]}`)
			c.Notify("message", m("901", "901", "b"))
			synctest.Wait()
			h.s.LoadOlder("b", 0)
			noRequest(t, c, "history")
		})
	})
	t.Run("start", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, nil)
			h.s.LoadOlder("a", 0)
			noRequest(t, c, "history")
		})
	})
	t.Run("no next segment", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := gapRoom(t, nil)
			h.s.LoadNewer("a", 1000)          // the tip
			h.s.LoadNewer("a", 400)           // no segment ends there
			h.s.LoadOlder("a", 600)           // nor starts there
			h.s.LoadGap("a", 1001, FromAbove) // no gap there
			h.s.LoadGap("a", 1001, FromBelow)
			noRequest(t, c, "history")
		})
	})
	for _, limited := range []bool{false, true} {
		t.Run(fmt.Sprint("memory ", limited), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, func(cfg *Config) {
					if limited {
						cfg.Limits = store.Limits{RoomMessages: 2, RoomMessagesMax: 2}
					}
				})
				c := srv.Accept()
				connect(t, c, listing(roomRec("a", "1000", "1")), nil)
				hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
				c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("900", "900", "a"), m("950", "950", "a"), m("1000", "1000", "a")))
				synctest.Wait()
				h.s.LoadOlder("a", 0)
				if !limited {
					c.Take("history", `{"room_id":"a","before":"800"}`)
					return
				}
				noRequest(t, c, "history")
			})
		})
	}
}

// B3, docs/DESIGN.md §6.4: a page load runs only while its room is live
// (found by the code review). A reply that arrives while the room
// recovers is not applied, and the load is sent again once the room is
// live; a recovery that starts again at once sends nothing between.
func TestPageLoadWaitsForRecovery(t *testing.T) {
	// gapRoom with step 7 off after it: the cap is 0 for later runs.
	quiet := func(t *testing.T) (*fakeserver.Server, *harness, *fakeserver.Conn) {
		var capv atomic.Int32
		capv.Store(2)
		srv, h, c := gapRoom(t, func(cfg *Config) { cfg.PageCap = func(string) int { return int(capv.Load()) } })
		capv.Store(0)
		return srv, h, c
	}
	t.Run("reply while recovering", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := quiet(t)
			h.s.LoadGap("a", 501, FromBelow)
			lr := c.Take("history", `{"room_id":"a","before":"800"}`)
			c.Notify("room_update", `{"updated":[`+roomRec("a", "1100", "1")+`]}`)
			hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
			c.Reply(lr.ID, page("601", "800", true, "1100", "1", m("700", "700", "a")))
			wantSegs(t, h, "a", "[1 500] [801 1000]")
			c.Reply(hr.ID, page("1001", "1100", false, "1100", "1"))
			lr = c.Take("history", `{"room_id":"a","before":"800"}`)
			c.Reply(lr.ID, page("601", "800", true, "1100", "1", m("700", "700", "a")))
			wantSegs(t, h, "a", "[1 500] [601 1100]")
			noRequest(t, c, "history")
		})
	})
	// No reply in 30 s while the room recovers: the load is held as for a
	// reply, not failed (found by the spec review).
	t.Run("timeout while recovering", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := quiet(t)
			h.s.LoadGap("a", 501, FromBelow)
			c.Take("history", `{"room_id":"a","before":"800"}`)
			time.Sleep(time.Second)
			c.Notify("room_update", `{"updated":[`+roomRec("a", "1100", "1")+`]}`)
			hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
			time.Sleep(ReadTimeout - time.Second) // the load's timeout, not the recovery's
			synctest.Wait()
			c.Reply(hr.ID, page("1001", "1100", false, "1100", "1"))
			lr := c.Take("history", `{"room_id":"a","before":"800"}`)
			if v := lastView(t, h, "a"); v.Load == nil || v.Load.Failed {
				t.Errorf("load %+v", v.Load)
			}
			c.Reply(lr.ID, page("601", "800", true, "1100", "1"))
			wantSegs(t, h, "a", "[1 500] [601 1100]")
		})
	})
	t.Run("recovers again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := quiet(t)
			c.Close()
			synctest.Wait()
			h.s.LoadGap("a", 501, FromBelow) // held
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "1100", "1")), nil)
			hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
			// A head past C during the recovery: it runs again at once.
			c.Notify("room_update", `{"updated":[`+roomRec("a", "1200", "1")+`]}`)
			synctest.Wait()
			c.Reply(hr.ID, page("1001", "1100", false, "1100", "1"))
			hr = c.Take("history", `{"room_id":"a","after":"1101","before":"1200"}`)
			noRequest(t, c, "history")
			c.Reply(hr.ID, page("1101", "1200", false, "1200", "1"))
			c.Take("history", `{"room_id":"a","before":"800"}`)
		})
	})
}

// B2, N65 (found by the code review): a reply that is not a retry_after,
// here an error, ends the retry_after replies in a row; the next load
// waits again before the fourth fails it.
func TestN65_PageLoadErrorEndsRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		retry := func(id string) {
			c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`, id))
		}
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		for range MaxWaits {
			retry(hr.ID)
			time.Sleep(time.Second)
			hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		}
		c.ReplyError(hr.ID, -32603, "db down")
		synctest.Wait()
		h.s.LoadOlder("a", 801)
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		retry(hr.ID)
		time.Sleep(time.Second)
		c.Take("history", `{"room_id":"a","before":"800"}`)
	})
}

// B1, B2 (found by the spec review): the timeout of an earlier send, posted
// as its reply came, does not fail the load sent again with the same id
// after a retry_after (§1.2).
func TestPageLoadStaleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		first := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`, first.ID))
		time.Sleep(time.Second)
		again := c.Take("history", `{"room_id":"a","before":"800"}`)
		if again.ID != first.ID {
			t.Fatalf("id %s, first %s", again.ID, first.ID)
		}
		// The first send's timeout, stale: it names the same id.
		onLoop(h, func(l *loop) {
			l.loadTimeout(pageTimeoutMsg{p: h.s.st.tracks["a"].load, id: first.ID, n: 1})
		})
		c.Reply(again.ID, page("601", "800", true, "1000", "1"))
		wantSegs(t, h, "a", "[1 500] [601 1000]")
	})
}

// A page load sent again with the same id after retry_after: the timer
// that send armed still fails the load.
func TestPageLoadResentTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		h.s.LoadOlder("a", 801)
		first := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`, first.ID))
		time.Sleep(time.Second)
		again := c.Take("history", `{"room_id":"a","before":"800"}`)
		if again.ID != first.ID {
			t.Fatalf("id %s, first %s", again.ID, first.ID)
		}
		time.Sleep(ReadTimeout)
		f := lastView(t, h, "a").Load
		if f == nil || !f.Failed || f.Reason != "no reply to a history request" {
			t.Fatalf("load %+v", f)
		}
	})
}

// N13, B7 (decision 5b, 2026-12-15): a page load at MinPageLimit pending
// at a close on an oversized frame fails with TooLargeReason, also when
// another room's request was pending; that room's limit halves.
func TestN13_PageLoadAtMinFailsWithOthersPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1"), roomRec("z", "1000", "1")), nil)
		for range 2 {
			hr := c.Take("history", `{"before":"1000"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "1"))
		}
		wantSegs(t, h, "a", "[801 1000]")
		onLoop(h, func(l *loop) { l.st.limits = map[string]int{"a": MinPageLimit} })
		h.s.LoadOlder("a", 0)
		c.Take("history", `{"room_id":"a","before":"800","limit":10}`)
		c.Notify("room_update", `{"updated":[`+roomRec("z", "1100", "1")+`]}`)
		hz := c.Take("history", `{"room_id":"z","after":"1001","before":"1100","limit":200}`) // not held for a
		c.Reply(hz.ID, page("1001", "1100", false, "1100", "1", big("1050")))
		c.ExpectClosed()
		synctest.Wait()
		if f := lastView(t, h, "a").Load; f == nil || !f.Failed || f.Reason != TooLargeReason {
			t.Fatalf("load %+v", f)
		}
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1"), roomRec("z", "1100", "1")), nil)
		c.Take("history", `{"room_id":"z","limit":100}`)
		noRequest(t, c, "history") // a's load is not sent again on its own
	})
}

// N119 (interim): a server's retry_after wait on a room's page load holds
// that room's asks only; a page of another room is asked for at once.
func TestN119_WaitHoldsItsRoomOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1"), roomRec("b", "1000", "1")), nil)
		for _, room := range []string{"a", "b"} {
			hr := c.Take("history", `{"room_id":"`+room+`"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "1"))
		}
		wantSegs(t, h, "a", "[801 1000]")
		wantSegs(t, h, "b", "[801 1000]")
		applied(h)
		h.s.LoadOlder("a", 801)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":12}}}`, hr.ID))
		synctest.Wait()
		h.s.LoadOlder("a", 801)
		noRequest(t, c, "history")
		h.s.LoadOlder("b", 801)
		c.Take("history", `{"room_id":"b","before":"800"}`)
		noRequest(t, c, "history")
	})
}

// N152: at the memory limit (CanLoadOlder false) a
// gap asked from below loads from above, the side the store still takes,
// as a newer page: the backward ask would be refused and nothing load.
// The view shows the load on the gap row.
func TestN152_GapFromBelowAtLimitLoadsNewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, func(cfg *Config) {
			// gapRoom keeps three messages (300, 400, 1000): the room is
			// at RoomMessagesMax, and nothing is past RoomMessages.
			cfg.Limits = store.Limits{RoomMessages: 3, RoomMessagesKeep: 2, RoomMessagesMax: 3}
		})
		var older bool
		inspect(h, func(s *store.Store) { older = s.CanLoadOlder("a") })
		if older {
			t.Fatal("setup: CanLoadOlder true, want the room at its memory limit")
		}
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		v := lastView(t, h, "a")
		if v.Load == nil || v.Load.Row != 501 {
			t.Errorf("view load %+v, want the gap row's (501)", v.Load)
		}
		// The page is applied; with these small limits Evict then trims
		// the room, so the segments are not checked here.
		c.Reply(hr.ID, page("501", "700", true, "1000", "1", m("600", "600", "a")))
		if got := applied(h); strings.Join(got, " ") != "600@600" {
			t.Errorf("applied %v, want the page's 600@600", got)
		}
	})
}

// gapRows is the view's gap rows, as "[from to] ...".
func gapRows(v RoomView) string {
	var out []string
	for _, r := range v.Rows {
		if r.Kind == store.RowGap {
			out = append(out, fmt.Sprintf("[%d %d]", r.From, r.To))
		}
	}
	return strings.Join(out, " ")
}

// seenView is the last RoomView of room sent once ViewEvery passed,
// without watching it again (lastView's Watch puts the pane at the bottom,
// where Evict trims as there).
func seenView(t *testing.T, h *harness, room string) RoomView {
	t.Helper()
	time.Sleep(ViewEvery)
	var v RoomView
	got := false
	for _, rv := range views(h) {
		if rv.RoomID == room {
			v, got = rv, true
		}
	}
	if !got {
		t.Fatalf("no view of %s", room)
	}
	return v
}

// N152, F1, F4, C2, C7: the limit also holds after Evict trimmed the room
// in view (the store's `limited`, with fewer than RoomMessagesMax homed):
// a gap asked from below loads from above. The view is scrolled to
// 1000-1035, above the gap, so the pages land under it: each shrinks the
// row from above. A page past RoomMessagesMax makes Evict cut the middle
// above the view's hi (N92), and the page, among the newest, survives it;
// each ask is for the next page, once, until the segments merge and the
// row goes. (That the row stays in the view, so R stays held, is N120:
// TestN152_GapShrunkFromAboveHoldsR.)
func TestN152_GapFromBelowAfterViewTrimLoadsNewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const max = 21
		srv, h, c := gapRoom(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: max}
		})
		h.s.Watch("a")
		h.s.Scrolled(1000, 1035, false)
		views(h)
		// Scrolled back with nothing between the view and the newest, the
		// flood trims the room as at the bottom (N130): limited.
		flood(h, c, "a", 1001, 1040)
		var older bool
		inspect(h, func(s *store.Store) { older = s.CanLoadOlder("a") })
		if older {
			t.Fatalf("setup: CanLoadOlder true after the view trim; segments %s", segsOf(h, "a"))
		}
		// A reconnect finds the room far ahead: two capped pages, then the
		// newest, leave a gap above the trimmed room, which is still limited.
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "2000", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"1041","before":"2000"}`)
		c.Reply(hr.ID, page("1041", "1240", true, "2000", "1", m("1100", "1100", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"1241","before":"2000"}`)
		c.Reply(hr.ID, page("1241", "1440", true, "2000", "1", m("1300", "1300", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"2000"}`)
		c.Reply(hr.ID, page("1801", "2000", true, "2000", "1", m("2000", "2000", "a")))
		wantSegs(t, h, "a", "[1026 1440] [1801 2000]")
		var homed int
		inspect(h, func(s *store.Store) { older, homed = s.CanLoadOlder("a"), len(s.Homed("a")) })
		if older || homed >= max {
			t.Fatalf("setup: CanLoadOlder %v with %d homed, want it false by `limited` alone (under %d)", older, homed, max)
		}
		h.s.LoadGap("a", 1441, FromBelow)
		hr = c.Take("history", `{"room_id":"a","after":"1441","before":"1800","limit":200}`)
		// Four messages put the room past RoomMessagesMax: the middle above
		// the view's hi (1035) goes, and the page, among the newest, stays.
		c.Reply(hr.ID, page("1441", "1640", true, "2000", "1",
			m("1450", "1450", "a"), m("1500", "1500", "a"), m("1550", "1550", "a"), m("1600", "1600", "a")))
		wantSegs(t, h, "a", "[1026 1035] [1040 1640] [1801 2000]")
		if v := seenView(t, h, "a"); gapRows(v) != "[1036 1039] [1641 1800]" || v.Load != nil {
			t.Fatalf("after the first page: gap rows %s, load %+v; want the row shrunk from above, idle", gapRows(v), v.Load)
		}
		noRequest(t, c, "history") // one page per ask
		h.s.LoadGap("a", 1641, FromBelow)
		hr = c.Take("history", `{"room_id":"a","after":"1641","before":"1800","limit":200}`)
		c.Reply(hr.ID, page("1641", "1800", false, "2000", "1", m("1700", "1700", "a")))
		wantSegs(t, h, "a", "[1026 1035] [1040 2000]")
		if v := seenView(t, h, "a"); gapRows(v) != "[1036 1039]" || v.Load != nil {
			t.Errorf("after the last page: gap rows %s, load %+v; want the row gone (merged), idle", gapRows(v), v.Load)
		}
		noRequest(t, c, "history")
	})
}

// N152, F4, C8, N130: at the limit, with nothing between the view and the
// newest, a page loaded from above makes Evict trim the room to its newest
// (N130's interim rule): the messages older than the newest go, with what
// the page brought, and the gap row stays only above what is kept of the
// page. No failure, and the same page is not asked again: the next ask is
// for the rest of the gap.
func TestN152_GapFromAboveAtLimitTrimsToNewest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 3, RoomMessagesKeep: 1, RoomMessagesMax: 3}
		})
		h.s.Watch("a")
		h.s.Scrolled(300, 1000, false) // the view reaches the newest: nothing between
		views(h)
		var older bool
		inspect(h, func(s *store.Store) { older = s.CanLoadOlder("a") })
		if older {
			t.Fatal("setup: CanLoadOlder true, want the room at its memory limit")
		}
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		c.Reply(hr.ID, page("501", "700", true, "1000", "1", m("600", "600", "a")))
		wantSegs(t, h, "a", "[601 700] [801 1000]")
		var homed int
		inspect(h, func(s *store.Store) { older, homed = s.CanLoadOlder("a"), len(s.Homed("a")) })
		if older || homed != 1 {
			t.Fatalf("after the page: CanLoadOlder %v with %d homed, want the room trimmed to its newest (1), limited", older, homed)
		}
		v := seenView(t, h, "a")
		if gapRows(v) != "[701 800]" || v.Load != nil {
			t.Errorf("gap rows %s, load %+v; want the rest of the gap, no failure", gapRows(v), v.Load)
		}
		noRequest(t, c, "history")
		h.s.LoadGap("a", 701, FromBelow)
		c.Take("history", `{"room_id":"a","after":"701","before":"800","limit":200}`)
		noRequest(t, c, "history")
	})
}

// N152, F5, C6: a gap load from below at the limit, held over a short
// retry_after wait (N65), is sent again as the same forward request.
func TestN152_HeldGapLoadAtLimitStaysForward(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 3, RoomMessagesKeep: 2, RoomMessagesMax: 3}
		})
		h.s.LoadGap("a", 501, FromBelow)
		first := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":2}}}`, first.ID))
		time.Sleep(time.Second)
		noRequest(t, c, "history")
		if v := lastView(t, h, "a"); v.Load == nil || v.Load.Older || v.Load.Row != 501 {
			t.Errorf("load while waiting %+v, want the forward load of row 501", v.Load)
		}
		time.Sleep(time.Second)
		again := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		if again.ID != first.ID {
			t.Errorf("asked again %s, first %s", again.Raw, first.Raw)
		}
	})
}

// N152, F5, B3: a gap load from below at the limit, held over a reconnect
// (its request in flight when the connection went), is sent again as the
// same forward request once the room is live again, not as a refused
// older one.
func TestN152_HeldGapLoadAtLimitOverReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 3, RoomMessagesKeep: 2, RoomMessagesMax: 3}
		})
		h.s.LoadGap("a", 501, FromBelow)
		c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		var older bool
		inspect(h, func(s *store.Store) { older = s.CanLoadOlder("a") })
		if older {
			t.Fatal("setup: CanLoadOlder true after the reconnect, want the room at its memory limit")
		}
		c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		noRequest(t, c, "history")
	})
}
