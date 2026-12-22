package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The read cursor the server sends, on screen (slice M3.8a1,
// docs/briefs/M3.8a1.md): the session sends a higher R in an Unread.

// cursorUnread is the session's Unread after the server's cursor moved #g's
// R to r, leaving count messages unread.
func cursorUnread(r int64, count int) serverMsg {
	return serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(r), Count: count}}
}

// keptDivider is a room with unread messages below its divider, its newest
// one not drawn, after the server's cursor read them all.
func keptDivider(t *testing.T, attended bool, now *time.Time) (*Shell, []rec) {
	t.Helper()
	m, recs := unreadShell(t, 100, 20, 40, 2, now)
	if attended {
		keys(m, "x")
	} else {
		feed(m, tea.BlurMsg{})
	}
	if k := newestMessage(m.items()); m.drawn(k) {
		t.Fatal("the newest message is drawn")
	}
	feed(m, cursorUnread(recs[39].id, 0))
	return m, recs
}

// C10, B2: in the room in view the count clears, the divider stays and the
// status bar says nothing, whether or not the terminal is attended.
func TestServerCursorKeepsDivider(t *testing.T) {
	for _, attended := range []bool{true, false} {
		var now time.Time
		m, recs := keptDivider(t, attended, &now)
		p := m.panes[m.cur]
		if got := readOf(m, "g"); got.r != store.LogID(recs[39].id) || got.unread != 0 {
			t.Errorf("attended %v: %+v", attended, got)
		}
		if k := p.divK; k < 0 || m.items()[k].key.id != store.LogID(recs[2].id) {
			t.Errorf("attended %v: the divider moved (item %d)", attended, k)
		}
		if s := plainScreen(m); !strings.Contains(s, "new messages") {
			t.Errorf("attended %v: no divider:\n%s", attended, s)
		}
		if m.notice != nil {
			t.Errorf("attended %v: the status bar says %+v", attended, m.notice)
		}
	}
	var now time.Time
	m, _ := keptDivider(t, true, &now)
	feed(m, tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}})
	golden.RequireEqual(t, screen(m))
}

// C11, B8: a gap, older or failure row holds nothing once the cursor is
// past it, and the hint goes.
func TestServerCursorPassesGap(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    client.RoomView
		r    int64
	}{
		{"gap", gapView(true, nil), gapRecs()[1].id},
		{"older", olderView(), gapRecs()[1].id},
		{"failure", failedView(), releasesRecs()[0].id},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := heldShell(100, 40, tc.v, store.LogID(tc.r), 2)
			assertHeld(t, m, store.LogID(tc.r), 2)
			k := newestMessage(m.items())
			newest := m.items()[k].key.id
			feed(m, cursorUnread(int64(newest), 0))
			assertRead(t, m, newest)
		})
	}
}

// C12, B2: a pane that waits for its first unread message stops waiting
// when the cursor leaves none, and is placed at the divider when it leaves
// some.
func TestServerCursorEndsLateWait(t *testing.T) {
	t.Run("none left", func(t *testing.T) {
		var now time.Time
		m, recs := staleOps(t, &now)
		enterOps(t, m)
		feed(m, opsView(recs[:3]))
		if !m.pv.late {
			t.Fatal("not waiting")
		}
		feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[32].id)}})
		if m.pv.late {
			t.Error("still waiting")
		}
		feed(m, opsView(recs))
		if selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
			t.Error("placed at the divider")
		}
	})
	t.Run("some left", func(t *testing.T) {
		var now time.Time
		m, recs := staleOps(t, &now)
		enterOps(t, m)
		feed(m, opsView(recs[:3]))
		feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[12].id), Count: 20}})
		feed(m, opsView(recs))
		// Placed at the divider, as today: above the first unread.
		if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
			t.Errorf("selected %+v", m.pv.sel)
		}
		if got := m.roomOf(m.cur).read.r; got != store.LogID(recs[12].id) {
			t.Errorf("R %d", got)
		}
	})
}
