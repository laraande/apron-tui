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

// gapBelowLimit is gapRoom one message below its memory limit: an older
// page may still be asked, and one more message brings the limit.
func gapBelowLimit(t *testing.T) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv, h, c := gapRoom(t, func(cfg *Config) {
		cfg.Limits = store.Limits{RoomMessages: 4, RoomMessagesKeep: 2, RoomMessagesMax: 4}
	})
	wantOlder(t, h, true)
	return srv, h, c
}

// wantOlder checks, as setup, whether room a may load older messages.
func wantOlder(t *testing.T, h *harness, want bool) {
	t.Helper()
	synctest.Wait()
	var got bool
	inspect(h, func(s *store.Store) { got = s.CanLoadOlder("a") })
	if got != want {
		t.Fatalf("setup: CanLoadOlder %v, want %v; segments %s", got, want, segsOf(h, "a"))
	}
}

// N152: a gap load asked from below before the limit, whose request was in
// flight when the connection went. The recovery's page brings the room to
// its limit: the load is sent from above, once the room is live.
func TestN152_GapLoadLimitDuringReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1001", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1001"}`)
		c.Reply(hr.ID, page("1001", "1001", false, "1001", "1", m("1001", "1001", "a")))
		wantOlder(t, h, false)
		c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		noRequest(t, c, "history")
	})
}

// N152, N65: the limit arrives during a short retry_after wait. The load
// goes from above when the wait ends, as a new request: only the same
// request keeps its id (§1.2).
func TestN152_GapLoadLimitDuringShortWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapBelowLimit(t)
		h.s.LoadGap("a", 501, FromBelow)
		first := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":2}}}`, first.ID))
		time.Sleep(time.Second)
		c.Notify("message", m("1001", "1001", "a"))
		wantOlder(t, h, false)
		noRequest(t, c, "history")
		time.Sleep(time.Second)
		next := c.Take("history", `{"room_id":"a","after":"501","before":"800","limit":200}`)
		if next.ID == first.ID {
			t.Errorf("another request with the first one's id %s", first.ID)
		}
		if v := lastView(t, h, "a"); v.Load == nil || v.Load.Older || v.Load.Row != 501 {
			t.Errorf("view load %+v, want the forward load of row 501", v.Load)
		}
	})
}

// N152: the limit arrives while the page from below is in flight. Its
// reply is applied, one page past the limit, and nothing is asked again.
func TestN152_GapLoadLimitDuringReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapBelowLimit(t)
		h.s.Watch("a")
		h.s.Scrolled(1000, 1000, false)
		h.s.LoadGap("a", 501, FromBelow)
		hr := c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Notify("message", m("1001", "1001", "a"))
		wantOlder(t, h, false)
		applied(h)
		c.Reply(hr.ID, page("601", "800", true, "1001", "1", m("700", "700", "a")))
		if got := strings.Join(applied(h), " "); got != "700@700" {
			t.Errorf("applied %q, want the page's 700@700", got)
		}
		noRequest(t, c, "history")
	})
}
