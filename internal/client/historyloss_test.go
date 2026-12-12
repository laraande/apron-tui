package client

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Slice M2.4c B3 (docs/DESIGN.md §4.4): once a later server frame drops
// history, a room keeps its segments, untracked; after a reconnect without
// history, it shows the no-history row in Covered mode, which only Direct
// rooms did before.
func TestNoHistoryRowAfterHistoryGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.SendServer(roomsServer) // history gone (N19)
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Fatalf("phase %v", p)
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		signIn(t, c, roomsServer, listing(roomRec("a", "120", "1")))
		h.waitState(Live)
		h.cancel()
		h.runEnded()
		mode, rows := h.s.st.store.View("a")
		var kinds []store.RowKind
		for _, r := range rows {
			kinds = append(kinds, r.Kind)
		}
		want := []store.RowKind{store.RowStart, store.RowMessage, store.RowNoHistory}
		if mode != store.Covered || !slices.Equal(kinds, want) {
			t.Errorf("mode %v rows %v, want Covered %v", mode, kinds, want)
		}
	})
}

// Slice M2.4c B5: the RoomView says when the store refuses older pages of
// the room (store.CanLoadOlder false), so the UI asks nothing at its older
// row; with room to grow it does not.
func TestRoomViewOlderLimit(t *testing.T) {
	for _, limited := range []bool{false, true} {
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
			h.s.Watch("a")
			vs := views(h)
			if len(vs) == 0 {
				t.Fatal("no view")
			}
			if got := vs[len(vs)-1].OlderLimit; got != limited {
				t.Errorf("limited %v: OlderLimit %v", limited, got)
			}
		})
	}
}
