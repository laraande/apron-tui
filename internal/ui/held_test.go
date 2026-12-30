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

// The read cursor at gaps (N120; docs/DESIGN.md §4.5; slice M2.4b): R
// never moves across messages that are not loaded.

const (
	heldLong  = "unread messages above are not loaded · /read marks this room read"
	heldShort = "not loaded above · /read"
)

// olderView is room g, tracked, covered from 09:00 only: the older row on
// top, and gapRecs' two newest messages under it.
func olderView() client.RoomView {
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 9, 0)), store.LogID(at(0, 9, 45)))
	}, gapRecs()[2:]...)
}

// joinedView is gapView once its gap is loaded: one segment, and a
// message that was in the gap.
func joinedView() client.RoomView {
	recs := append(gapRecs()[:2:2], rec{id: at(0, 8, 30), from: "carol", name: "Carol", text: "in the gap"})
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
	}, append(recs, gapRecs()[2:]...)...)
}

// heldShell shows view v in a w×h shell with R at r and count unread
// messages, then a key: the room is chosen and attended.
func heldShell(w, h int, v client.RoomView, r store.LogID, count int) *Shell {
	m, _ := pagingShell(w, h, v)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: r, Count: count}})
	keys(m, "x")
	return m
}

func hasKind(m *Shell, k store.RowKind) bool {
	for _, it := range m.items() {
		if it.local != nil && it.local.kind == k {
			return true
		}
	}
	return false
}

// assertHeld checks that drawing the room's newest message moved nothing:
// R is r, the count stays, and the hint says why.
func assertHeld(t *testing.T, m *Shell, r store.LogID, count int) {
	t.Helper()
	if got := readOf(m, "g"); got.r != r || got.unread != count {
		t.Errorf("held: %+v, want R %d with %d unread", got, r, count)
	}
	if k := newestMessage(m.items()); k < 0 || !m.drawn(k) {
		t.Fatal("the newest message is not drawn")
	}
	if s := plainScreen(m); !strings.Contains(s, heldLong) {
		t.Errorf("no hint:\n%s", s)
	}
}

// assertRead checks that R moved to the newest message, without a hint.
func assertRead(t *testing.T, m *Shell, newest store.LogID) {
	t.Helper()
	if got := readOf(m, "g"); got.r != newest || got.unread != 0 {
		t.Errorf("not read: %+v, want R %d", got, newest)
	}
	if s := plainScreen(m); strings.Contains(s, "not loaded above") || strings.Contains(s, heldLong) {
		t.Errorf("a hint while not held:\n%s", s)
	}
}

// C1, item 10, V-UX-5, B1, B2: in view and attended, a gap row between
// the message at R and the newest holds R where it is.
func TestN120_HeldBehindGap(t *testing.T) {
	r := store.LogID(gapRecs()[1].id) // 08:00, above the gap
	m := heldShell(100, 40, gapView(true, nil), r, 2)
	if !hasKind(m, store.RowGap) {
		t.Fatal("no gap row")
	}
	assertHeld(t, m, r, 2)
	keys(m, "y")
	assertHeld(t, m, r, 2)
}

// C2, B1: the older row holds R when R is below the oldest message loaded.
func TestN120_HeldBehindOlderRow(t *testing.T) {
	r := store.LogID(gapRecs()[1].id) // 08:00: not loaded
	m := heldShell(100, 40, olderView(), r, 2)
	if !hasKind(m, store.RowOlder) || hasKind(m, store.RowGap) {
		t.Fatal("want the older row only")
	}
	assertHeld(t, m, r, 2)
}

// C3, B1: a failure row after R holds R.
func TestN120_HeldBehindFailure(t *testing.T) {
	for _, r := range []store.LogID{store.LogID(releasesRecs()[0].id), store.LogID(releasesRecs()[1].id)} {
		// 13:40, before C; 14:00, at C: the row sits after the message at C.
		m := heldShell(100, 40, failedView(), r, 2)
		if !hasKind(m, store.RowFailure) {
			t.Fatal("no failure row")
		}
		assertHeld(t, m, r, 2)
	}
}

// C4, B1: a gap row above R (its range ends below R) does not hold R.
func TestN120_GapAboveRNotHeld(t *testing.T) {
	m := heldShell(100, 40, gapView(true, nil), store.LogID(gapRecs()[2].id), 1)
	if !hasKind(m, store.RowGap) {
		t.Fatal("no gap row")
	}
	assertRead(t, m, store.LogID(gapRecs()[3].id))
}

// C5, B1: a direct room that lost messages (a no-history row; no gap
// row) is not held: it has no row to mark read past.
func TestN120_DirectRoomNotHeld(t *testing.T) {
	recs := releasesRecs()
	m := heldShell(100, 40, lobbyView(), store.LogID(recs[0].id), 2)
	if !hasKind(m, store.RowNoHistory) {
		t.Fatal("no no-history row")
	}
	assertRead(t, m, store.LogID(recs[2].id))
}

// C6, V-UX-5, B2: once the gap is loaded and the parts join, drawing the
// newest message moves R to it.
func TestN120_MovesOnceJoined(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(100, 40, gapView(true, nil), r, 2)
	assertHeld(t, m, r, 2)
	feed(m, serverMsg{0, joinedView()})
	if hasKind(m, store.RowGap) {
		t.Fatal("still a gap row")
	}
	keys(m, "y")
	assertRead(t, m, store.LogID(gapRecs()[3].id))
}

// C7, B2: while held, reading through the part of the room that holds R
// moves nothing, not even to the end of that part.
func TestN120_ScrollingMovesNothing(t *testing.T) {
	recs := gapRecs()
	for i := range 20 {
		recs = append(recs, rec{id: at(0, 9, 31) + int64(i)*1000, from: "bob", name: "Bob", text: "after the gap"})
	}
	r := store.LogID(recs[1].id)
	m := heldShell(100, 14, gapView(true, nil, recs...), r, 22)
	keys(m, "esc", "g")
	for range 30 {
		keys(m, "j")
		if got := readOf(m, "g"); got.r != r || got.unread != 22 {
			t.Fatalf("moved while scrolling: %+v", got)
		}
	}
	keys(m, "G")
	if got := readOf(m, "g"); got.r != r || got.unread != 22 {
		t.Errorf("moved at the bottom: %+v", got)
	}
}

// C8, B3: a room whose R is 0 (joined while running) is never held: its
// newest message drawn reads it, older row or not.
func TestN120_ZeroRNotHeld(t *testing.T) {
	m := heldShell(100, 40, olderView(), 0, 2)
	if !hasKind(m, store.RowOlder) {
		t.Fatal("no older row")
	}
	assertRead(t, m, store.LogID(gapRecs()[3].id))
}

// discardedView: the floor moved past 09:00 and the room was cleared:
// the discarded row, the start row, and the two messages after it.
func discardedView() client.RoomView {
	floor := store.LogID(at(0, 9, 0))
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", floor, store.LogID(at(0, 9, 45)))
		st.RaiseFloor("g", floor)
		st.MarkDiscarded("g")
	}, gapRecs()[2:]...)
}

// C27, B1: not held by a RowDiscarded row after R (nothing can be loaded),
// nor by a failure row at the top (From 0: above R); a room whose newest
// message is at R, its failure row still after R, shows no hint.
func TestN120_NotHeldDiscardedOrTopFailure(t *testing.T) {
	m := heldShell(100, 40, discardedView(), store.LogID(gapRecs()[1].id), 2)
	if !hasKind(m, store.RowDiscarded) || hasKind(m, store.RowOlder) {
		t.Fatal("want the discarded row, no older row")
	}
	assertRead(t, m, store.LogID(gapRecs()[3].id))

	// failedTop: the failure row at the top (From 0), then 14:30 and
	// 14:41; R at 14:30.
	recs := releasesRecs()
	m = heldShell(100, 40, failedTop(), store.LogID(recs[2].id), 1)
	top := false
	for _, it := range m.items() {
		if it.local != nil && it.local.kind == store.RowFailure {
			top = it.local.from == 0
		}
	}
	if !top {
		t.Fatal("no failure row at the top")
	}
	assertRead(t, m, store.LogID(recs[3].id))

	// After /read: R at the newest message, the failure row after it.
	newest := store.LogID(recs[3].id)
	m = heldShell(100, 40, failedView(), newest, 0)
	if !hasKind(m, store.RowFailure) {
		t.Fatal("no failure row")
	}
	assertRead(t, m, newest)
}

// C18, B9: the hint shows while held with the newest message drawn, its
// short form under 60 columns; a status message and away or idle take
// its place. Not while the newest message is scrolled out of view.
func TestN120_HeldHint(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(59, 40, gapView(true, nil), r, 2)
	if s := plainScreen(m); !strings.Contains(s, heldShort) || strings.Contains(s, heldLong) {
		t.Errorf("under 60 columns:\n%s", s)
	}
	// From 60 columns the long form, unless it does not fit beside the
	// badge: then the short one, never the long one cut (C6 of the code
	// review).
	m = heldShell(66, 40, gapView(true, nil), r, 2)
	if s := plainScreen(m); !strings.Contains(s, heldShort) || strings.Contains(s, "unread messages above") {
		t.Errorf("at 66 columns:\n%s", s)
	}
	m = heldShell(80, 40, gapView(true, nil), r, 2)
	if s := plainScreen(m); !strings.Contains(s, heldLong) {
		t.Errorf("at 80 columns:\n%s", s)
	}

	m = heldShell(100, 40, gapView(true, nil), r, 2)
	m.say("marked read", stPlain)
	if s := plainScreen(m); strings.Contains(s, heldLong) || !strings.Contains(s, "marked read") {
		t.Errorf("a status message did not take its place:\n%s", s)
	}
	m.notice = nil
	if s := plainScreen(m); !strings.Contains(s, heldLong) {
		t.Errorf("not back after the status message:\n%s", s)
	}

	now := paneNow
	m.now = func() time.Time { return now }
	feed(m, tea.BlurMsg{})
	now = now.Add(defaultAwayAfter)
	feed(m, attendTick{})
	if s := plainScreen(m); strings.Contains(s, heldLong) || !strings.Contains(s, "away") {
		t.Errorf("away did not take its place:\n%s", s)
	}
	keys(m, "y")
	now = now.Add(defaultIdleAfter)
	feed(m, attendTick{})
	if s := plainScreen(m); strings.Contains(s, heldLong) || !strings.Contains(s, "idle") {
		t.Errorf("idle did not take its place:\n%s", s)
	}
	keys(m, "y")
	if s := plainScreen(m); !strings.Contains(s, heldLong) {
		t.Errorf("not back once attended:\n%s", s)
	}

	// Scrolled up so the newest message is not drawn: no hint.
	recs := gapRecs()
	for i := range 40 {
		recs = append(recs, rec{id: at(0, 9, 31) + int64(i)*1000, from: "bob", name: "Bob", text: "after the gap"})
	}
	m = heldShell(100, 14, gapView(true, nil, recs...), r, 42)
	keys(m, "esc", "g")
	if s := plainScreen(m); strings.Contains(s, heldLong) {
		t.Errorf("a hint with the newest message not drawn:\n%s", s)
	}
}

// C18, B9: the held room's status bar, wide and under 60 columns.
func TestHeldHintGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		w    int
	}{{"wide", 100}, {"narrow", 44}} {
		t.Run(tc.name, func(t *testing.T) {
			m := heldShell(tc.w, 30, gapView(true, nil), store.LogID(gapRecs()[1].id), 2)
			feed(m, dark)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// N121 (C1, P1 of the M2.4b reviews): a row after the room's newest
// message holds nothing: R would cross no message that is not loaded. A
// failure row at C with nothing after it, R before C: drawing C reads it.
func TestN121_RowAfterNewestNotHeld(t *testing.T) {
	recs := releasesRecs()[:2] // 13:40 and 14:00 = C
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 13, 0)), store.LogID(at(0, 14, 0)))
		st.SetFailed("g", true)
	}, recs...)
	m := heldShell(100, 40, v, store.LogID(recs[0].id), 1)
	if !hasKind(m, store.RowFailure) {
		t.Fatal("no failure row")
	}
	assertRead(t, m, store.LogID(recs[1].id))
}

// N121: the older row above a room whose one loaded message is the newest
// still holds R below it.
func TestN121_OlderRowAboveOnlyMessageHeld(t *testing.T) {
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 9, 20)), store.LogID(at(0, 9, 45)))
	}, gapRecs()[3:]...)
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(100, 40, v, r, 1)
	if !hasKind(m, store.RowOlder) {
		t.Fatal("no older row")
	}
	assertHeld(t, m, r, 1)
}

// C2 of the M2.4b code review: while the server is not live, the status
// bar keeps its state, name and reason; the held hint comes back once it
// is (the interim answer: docs/BACKLOG.md, "The held hint while not
// connected"). B12 of slice M2.4d: a server that was live shows
// `reconnected` for its minute first, and the hint after it.
func TestHeldHintGivesWayToState(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(80, 40, gapView(true, nil), r, 2)
	now := paneNow
	m.now = func() time.Time { return now }
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "connection lost", Brief: "connection lost", Delay: 5 * time.Second}})
	s := plainScreen(m)
	if strings.Contains(s, "unread messages above") || !strings.Contains(s, "reconnecting") {
		t.Errorf("the hint hid the state:\n%s", s)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	if s := plainScreen(m); strings.Contains(s, "unread messages above") || !strings.Contains(s, "reconnected") {
		t.Errorf("the hint did not wait for the reconnected minute:\n%s", s)
	}
	now = now.Add(reconnectedFor - time.Second)
	if s := plainScreen(m); strings.Contains(s, "unread messages above") {
		t.Errorf("the hint before the minute ended:\n%s", s)
	}
	now = now.Add(time.Second)
	if s := plainScreen(m); !strings.Contains(s, "unread messages above") || strings.Contains(s, "reconnected") {
		t.Errorf("no hint after the reconnected minute:\n%s", s)
	}
}

// N122 (P2 of the M2.4b spec review), interim (a): a failed room marked
// read past its tip C is no longer held. R at the newest message (after
// /read), the failure row at C above it; a live message after an outage
// is drawn and R moves to it, across anything the outage lost.
func TestN122_FailedMarkedPastCNotHeld(t *testing.T) {
	recs := releasesRecs()
	m := heldShell(100, 40, failedView(), store.LogID(recs[3].id), 0)
	if !hasKind(m, store.RowFailure) {
		t.Fatal("no failure row")
	}
	live := rec{id: at(0, 15, 0), from: "bob", name: "Bob", text: "after the outage"}
	feed(m, serverMsg{0, stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 13, 0)), store.LogID(at(0, 14, 0)))
		st.SetFailed("g", true)
	}, append(recs, live)...)})
	if !hasKind(m, store.RowFailure) {
		t.Fatal("no failure row after the live message")
	}
	keys(m, "y")
	assertRead(t, m, store.LogID(live.id))
}

// N123 (C3, P3 of the M2.4b reviews), interim: the older row compares R
// with the oldest message item, not the segment's lower end, so a room
// whose segment starts right after R is held though nothing is missing,
// until /read or the menu's mark.
func TestN123_OlderRowHoldsWithNothingMissing(t *testing.T) {
	r := store.LogID(gapRecs()[1].id) // 08:00: read, not loaded
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", r+1, store.LogID(at(0, 9, 45)))
	}, gapRecs()[2:]...)
	m := heldShell(100, 40, v, r, 2)
	if !hasKind(m, store.RowOlder) || hasKind(m, store.RowGap) {
		t.Fatal("want the older row only")
	}
	assertHeld(t, m, r, 2)
}

// K1 of PR #206's code review: the long held hint leaves no room on the
// right, so a warning hint there (here the lone-\n one) was dropped. The
// held hint takes its short form when the long one would push the first
// hint that fits out.
func TestHeldHintLeavesRoomForWarnings(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(80, 40, gapView(true, nil), r, 2)
	m.lfHint = true
	lines := strings.Split(plainScreen(m), "\n")
	status := lines[len(lines)-1]
	if !strings.Contains(status, "/set return lf") {
		t.Errorf("the held hint pushed the warning out:\n%q", status)
	}
	if !strings.Contains(status, "not loaded above") {
		t.Errorf("no short held hint beside the warning:\n%q", status)
	}
}

// K1: in selection mode the selected row's keys stay beside the held
// hint, in its short form when the long one leaves them no room.
func TestHeldHintLeavesRoomForSelectionKeys(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(80, 40, gapView(true, nil), r, 2)
	keys(m, "esc")
	lines := strings.Split(plainScreen(m), "\n")
	status := lines[len(lines)-1]
	if !strings.Contains(status, "MESSAGES") || !strings.Contains(status, "not loaded above") || !strings.Contains(status, "i write") {
		t.Errorf("want the short held hint and the row's keys:\n%q", status)
	}
}

// A failed post's warning stays beside the held hint: here its counts
// (`1 unsent · 1 failed`) already leave the long form no room, so the
// short form comes from the room check, not K1's refit.
func TestHeldHintLeavesRoomForFailedPost(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(80, 40, gapView(true, nil), r, 2)
	e := denied(post(1, "hello", client.Queued))
	e.Post.RoomID = m.cur.id
	feed(m, outboxOf(e))
	status := linePlain(m.status(80))
	if !strings.Contains(status, "retry or discard") || !strings.Contains(status, "not loaded above") {
		t.Errorf("want the short held hint and the failed post's warning:\n%q", status)
	}
}
