package ui

import (
	"image/color"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// A switch keeps the mode it came from (slice M2.4h,
// docs/briefs/M2.4h.md).

// opsRecs are n messages of #ops (o), one second apart, from bob and
// carol.
func opsRecs(n int) []rec {
	out := make([]rec, n)
	for i := range out {
		out[i] = rec{id: at(0, 7, 0) + int64(i)*1000, room: "o", from: []string{"bob", "carol"}[i%2], text: "ops " + string(rune('a'+i%26))}
	}
	return out
}

// switchShell is #general (g) with three messages, all read, current,
// and #ops (o) holding recs with R after message r (0: none read),
// before #ops was ever current. The clock is *now.
func switchShell(t *testing.T, w, h int, recs []rec, r int, now *time.Time) *Shell {
	t.Helper()
	m, _ := unreadShell(t, w, h, 3, 3, now)
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	var rid store.LogID
	if r > 0 {
		rid = store.LogID(recs[r-1].id)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: rid, Count: len(recs) - r}})
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	return m
}

// TestCursorEnterSelectsGolden pins the sidebar cursor's Enter landing in
// selection mode (M2.4h B1, B2): on the first unread message, the
// divider above it; with nothing unread, on the bottom row.
func TestCursorEnterSelectsGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		r    int
	}{
		{"unread", 20},
		{"read", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			m := switchShell(t, 100, 24, opsRecs(40), tc.r, &now)
			feed(m, dark)
			keys(m, "esc", "left", "j", "enter")
			if m.cur.id != "o" || badges(m) != "INSERT>SELECT" {
				t.Fatalf("Enter on #ops: current %q, stack %s", m.cur.id, badges(m))
			}
			checkGrid(t, m, 100, 24)
			golden.RequireEqual(t, screen(m))
		})
	}
}
