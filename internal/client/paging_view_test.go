package client

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The watched room's PageLoad in its RoomView (slice M2.4a2 B8, B11; C4/P2
// and E1, deferred from M2.4a1).

// capped5 is room a after a reconnect that cleared it (F 500 past C + 1):
// its tip [801, 1000], with step 7's first page, `before 800`, in flight
// and returned without a reply.
func capped5(t *testing.T) (*harness, *fakeserver.Conn, string) {
	t.Helper()
	srv, h, c := liveAt100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
	c.Close()
	c = srv.Accept()
	connect(t, c, listing(roomRec("a", "1000", "500")), nil)
	hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
	c.Reply(hr.ID, page("801", "1000", true, "1000", "500", m("900", "900", "a")))
	fill := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
	return h, c, fill.ID
}

// C10, B8: an ask held during the server's wait after a page of step 7
// failed on retry_after shows in the RoomView as that load, with RetryAt
// and not Failed; once the wait ends it is sent, and its RetryAt goes.
func TestN65_AskHeldThroughWaitShowsAsLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, fill := capped5(t)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":12}}}`, fill))
		synctest.Wait()
		end := time.Now().Add(12 * time.Second)
		// Step 7 is only logged: nothing shows for it.
		if v := lastView(t, h, "a"); v.Load != nil {
			t.Fatalf("load after step 7 failed %+v", v.Load)
		}
		h.s.LoadOlder("a", 0)
		noRequest(t, c, "history")
		v := lastView(t, h, "a")
		if l := v.Load; l == nil || l.Failed || !l.Older || l.Row != 0 || !l.RetryAt.Equal(end) {
			t.Fatalf("held load %+v, want older until %v", l, end)
		}
		time.Sleep(time.Until(end))
		c.Take("history", `{"room_id":"a","before":"800"}`)
		if l := lastView(t, h, "a").Load; l == nil || l.Failed || !l.RetryAt.IsZero() {
			t.Errorf("load sent %+v", l)
		}
	})
}

// C11, E1 (deferred from #157): the user's load of the older row fails
// with no wait; later a page of step 7 loads the same row, and the
// failure goes with it: loadReply clears it on its own, with no ask of
// the user's in between.
func TestPageLoadFailureClearedByFill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := capped5(t)
		time.Sleep(ReadTimeout) // step 7's page times out: the fill stops
		synctest.Wait()
		h.s.LoadOlder("a", 0)
		hr := c.Take("history", `{"room_id":"a","before":"800"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		if l := lastView(t, h, "a").Load; l == nil || !l.Failed || l.Row != 0 || !l.Older || l.RetryIn != 0 {
			t.Fatalf("load %+v, want failed", l)
		}
		// A recovery of the room starts step 7 again.
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1010", "500")+`]}`)
		hr = c.Take("history", `{"room_id":"a","after":"1001","before":"1010"}`)
		c.Reply(hr.ID, page("1001", "1010", false, "1010", "500"))
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		synctest.Wait()
		onLoop(h, func(*loop) {
			if tr := h.s.st.tracks["a"]; tr.load == nil || !tr.load.auto || tr.loadFail == nil {
				t.Fatalf("want step 7 in flight and the failure kept: %+v %+v", tr.load, tr.loadFail)
			}
		})
		c.Reply(hr.ID, page("601", "800", true, "1010", "500"))
		wantSegs(t, h, "a", "[601 1010]")
		onLoop(h, func(*loop) {
			if tr := h.s.st.tracks["a"]; tr.loadFail != nil {
				t.Errorf("failure kept after step 7 loaded its row: %+v", tr.loadFail)
			}
		})
		if l := lastView(t, h, "a").Load; l != nil && l.Failed {
			t.Errorf("view still carries the failure %+v", l)
		}
	})
}

// C13, B11: a page of step 7 in flight shows on the older row as a load,
// as any load of the room does.
func TestFillPageShowsAsLoading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := capped5(t)
		if l := lastView(t, h, "a").Load; l == nil || l.Failed || !l.Older || l.Row != 0 || !l.RetryAt.IsZero() {
			t.Errorf("load %+v, want the older row loading", l)
		}
	})
}
