package client

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// askToWait answers a request with a retry_after error of n seconds.
func askToWait(c *fakeserver.Conn, id string, n int) {
	c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":%d}}}`, id, n))
}

// wantBackward checks that a history request pages from its end, with no
// after: Take matches the members it names and lets others by.
func wantBackward(t *testing.T, f fakeserver.Frame) {
	t.Helper()
	if strings.Contains(string(f.Params), `"after"`) {
		t.Errorf("asked %s, want a page from the end, with no after", f.Raw)
	}
}

// scrolledGapRoom is gapRoom scrolled back at 1000, five messages below
// its memory limit of eight; past it, the middle goes and leaves two of
// the newest.
func scrolledGapRoom(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	_, h, c := gapRoom(t, func(cfg *Config) {
		cfg.Limits = store.Limits{RoomMessages: 8, RoomMessagesKeep: 2, RoomMessagesMax: 8}
	})
	h.s.Watch("a")
	h.s.Scrolled(1000, 1000, false)
	views(h)
	wantOlder(t, h, true)
	return h, c
}

// N152, C4: the page from below in flight at the limit is covered too: the
// gap shrinks from below, though the trim then cuts the room's middle.
func TestN152_GapPageAtLimitShrinksGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := scrolledGapRoom(t)
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		flood(h, c, "a", 1001, 1005)
		wantOlder(t, h, false)
		c.Reply(hr.ID, page("601", "800", true, "1005", "1", m("700", "700", "a")))
		if got := strings.Join(applied(h), " "); got != "700@700" {
			t.Errorf("applied %q, want the page's 700@700", got)
		}
		if got := segsOf(h, "a"); !strings.HasPrefix(got, "[1 500] [601 1000] ") {
			t.Errorf("segments %s, want the gap to end at 600", got)
		}
		noRequest(t, c, "history")
	})
}

// N152, N65, C5: an ask held through the server's long wait goes from
// above when the limit arrived meanwhile.
func TestN152_GapLoadLimitDuringLongWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		first := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		askToWait(c, first.ID, 12)
		synctest.Wait()
		h.s.LoadGap("a", 501, FromBelow) // held until the wait ends
		time.Sleep(6 * time.Second)
		c.Notify("message", m("1001", "1001", "a"))
		wantOlder(t, h, false)
		noRequest(t, c, "history")
		time.Sleep(6 * time.Second)
		c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		noRequest(t, c, "history")
	})
}

// N152, C6: the older row at the top still stops at the limit: a load held
// in a short wait sends nothing, and a page in flight is not applied.
func TestN152_OlderRowLimitStops(t *testing.T) {
	for _, wait := range []bool{true, false} {
		t.Run(fmt.Sprintf("wait=%v", wait), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, func(cfg *Config) {
					cfg.Limits = store.Limits{RoomMessages: 2, RoomMessagesKeep: 1, RoomMessagesMax: 2}
				})
				c := srv.Accept()
				connect(t, c, listing(roomRec("a", "1000", "1")), nil)
				hr := c.Take("history", `{"room_id":"a"}`)
				c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("1000", "1000", "a")))
				wantOlder(t, h, true)
				h.s.LoadOlder("a", 0)
				hr = c.Take("history", `{"room_id":"a","before":"800"}`)
				if wait {
					askToWait(c, hr.ID, 2)
				}
				c.Notify("message", m("1001", "1001", "a"))
				wantOlder(t, h, false)
				applied(h)
				if wait {
					time.Sleep(3 * time.Second)
				} else {
					c.Reply(hr.ID, page("601", "800", true, "1001", "1", m("700", "700", "a")))
				}
				if got := applied(h); len(got) != 0 {
					t.Errorf("applied %v past the limit", got)
				}
				noRequest(t, c, "history")
				wantSegs(t, h, "a", "[801 1001]")
			})
		})
	}
}

// N152, C7: a page of step 7 that waits, or is in flight, when the limit
// arrives ends the fill; it is never applied or turned into a forward load.
func TestN152_FillPageLimitStops(t *testing.T) {
	t.Run("wait", func(t *testing.T) { fillPageLimitStops(t, true) })
	t.Run("in flight", func(t *testing.T) { fillPageLimitStops(t, false) })
}

func fillPageLimitStops(t *testing.T, wait bool) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(cfg *Config) {
			cfg.PageCap = func(string) int { return 5 }
			cfg.Limits = store.Limits{RoomMessages: 2, RoomMessagesKeep: 1, RoomMessagesMax: 2}
		})
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "500")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
		c.Reply(hr.ID, page("801", "1000", true, "1000", "500", m("900", "900", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		wantOlder(t, h, true)
		if wait {
			askToWait(c, hr.ID, 2)
		}
		c.Notify("message", m("1001", "1001", "a"))
		wantOlder(t, h, false)
		if wait {
			time.Sleep(3 * time.Second)
		} else {
			c.Reply(hr.ID, page("601", "800", true, "1001", "500", m("700", "700", "a")))
		}
		noRequest(t, c, "history")
		wantSegs(t, h, "a", "[801 1001]")
	})
}

// N152, C8: the side is decided when the load is sent. The limit arrives
// and lifts again (the middle trim) while the ask is held: it goes from
// below, as asked.
func TestN152_GapLoadLimitLifts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := scrolledGapRoom(t)
		h.s.LoadGap("a", 501, FromBelow)
		first := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		askToWait(c, first.ID, 12)
		synctest.Wait()
		h.s.LoadGap("a", 501, FromBelow)
		flood(h, c, "a", 1001, 1005)
		wantOlder(t, h, false)
		flood(h, c, "a", 1006, 1006)
		wantOlder(t, h, true)
		time.Sleep(12 * time.Second)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		wantBackward(t, hr)
		noRequest(t, c, "history")
	})
}

// N152, B3, C9: a page that arrives while the room recovers is not
// applied, at the limit too; the load is held and goes from above.
func TestN152_GapPageWhileRecovering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1100", "1")+`]}`)
		rec := c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
		c.Reply(hr.ID, page("601", "800", true, "1100", "1", m("700", "700", "a")))
		if got := applied(h); len(got) != 0 {
			t.Errorf("applied %v while the room recovers", got)
		}
		c.Reply(rec.ID, page("1001", "1100", false, "1100", "1", m("1100", "1100", "a")))
		wantOlder(t, h, false)
		c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		noRequest(t, c, "history")
	})
}

// N152, N65: a short wait that ends while the room recovers holds the load;
// it goes from above once the room is live, at the limit by then.
func TestN152_GapLoadLimitWaitEndsNotLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		first := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		askToWait(c, first.ID, 2)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1100", "1")+`]}`)
		rec := c.Take("history", `{"room_id":"a","after":"1001","before":"1100"}`)
		time.Sleep(3 * time.Second)
		noRequest(t, c, "history")
		c.Reply(rec.ID, page("1001", "1100", false, "1100", "1", m("1100", "1100", "a")))
		wantOlder(t, h, false)
		next := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		if next.ID == first.ID {
			t.Errorf("another request with the first one's id %s", first.ID)
		}
		noRequest(t, c, "history")
	})
}

// N152, F4: a load held over a reconnect whose gap went (the server's log
// now starts below it) is dropped at the limit too: nothing is asked.
func TestN152_GapGoneAtLimitDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1003", "600")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1003"}`)
		c.Reply(hr.ID, page("1001", "1003", false, "1003", "600",
			m("1001", "1001", "a"), m("1002", "1002", "a"), m("1003", "1003", "a")))
		wantOlder(t, h, false)
		wantSegs(t, h, "a", "[801 1003]")
		noRequest(t, c, "history")
	})
}
