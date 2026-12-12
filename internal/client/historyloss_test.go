package client

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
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
