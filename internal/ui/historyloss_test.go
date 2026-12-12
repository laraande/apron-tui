package ui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// History loss (docs/DESIGN.md §4.4; slice M2.4c B1–B4): the rows of a
// room that is no longer tracked, once history went away.

// failedUntrackedView is failedView once history went: the room keeps its
// segment and its failed flag, and is not tracked (B1).
func failedUntrackedView() client.RoomView {
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 13, 0)), store.LogID(at(0, 14, 0)))
		st.SetFailed("g", true)
		st.SetTracked("g", false)
	}, releasesRecs()...)
}

// failedGapView is gapView, tracked, whose last recovery failed.
func failedGapView() client.RoomView {
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, gapRecs()...)
}

const untrackedFailure = "··· history unavailable: messages after 14:00 may be missing ···"

// C2, B2: the failure row of an untracked failed room has no `R retry`;
// R on it shows no `retrying` and asks nothing (selRetry false); it stays
// selectable, in the warning color, and m marks the room read.
func TestFailureRowWithoutHistory(t *testing.T) {
	m, pages := pagingShell(100, 40, failedUntrackedView())
	if v := m.paneOf(m.cur).view; v.Mode != store.Failed {
		t.Fatalf("mode %v, want Failed", v.Mode)
	}
	if got := rowText(m, "history unavailable"); got != untrackedFailure {
		t.Errorf("row %q, want %q", got, untrackedFailure)
	}
	if row := screenRowStyled(m, "history unavailable"); !strings.Contains(row, "\x1b[33m") {
		t.Errorf("not in the warning color: %q", row)
	}
	rec := recordMarks(m)
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowFailure {
		t.Fatalf("selected %v, want the failure row", selKind(m))
	}
	if m.selRetry() {
		t.Error("selRetry on an untracked failure row")
	}
	keys(m, "R")
	if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "R retry") {
		t.Errorf("R on the row:\n%s", s)
	}
	keys(m, "m")
	if len(rec.asks) != 1 || rec.asks[0].Room != "g" || len(*pages) != 0 {
		t.Errorf("m: marks %+v, pages %+v", rec.asks, *pages)
	}
	// A tracked failed room's row is unchanged.
	m = statesShell(Options{}, 160, 40, failedView())
	if got := rowText(m, "history unavailable"); !strings.HasSuffix(got, "· R retry ···") {
		t.Errorf("tracked: row %q", got)
	}
}

// C3, B2, N120: the failure row of an untracked failed room still holds
// R, and /read marks the room read past it.
func TestN120_HeldBehindUntrackedFailure(t *testing.T) {
	r := store.LogID(releasesRecs()[0].id) // 13:40, before C
	m := heldShell(100, 40, failedUntrackedView(), r, 2)
	if !hasKind(m, store.RowFailure) {
		t.Fatal("no failure row")
	}
	assertHeld(t, m, r, 2)
	rec := recordMarks(m)
	keys(m, "backspace") // heldShell's key
	keys(m, typed("/read")...)
	keys(m, "enter")
	if len(rec.asks) != 1 || rec.asks[0].Room != "g" || rec.asks[0].All {
		t.Errorf("/read asks %+v", rec.asks)
	}
}

// B2 (C1/P1 of the M2.4c reviews): once a failed room is untracked, its
// failure's notice (`— R retry`) goes, and neither R on what is left nor
// an R pressed before history went leaves `retrying the history…` on the
// failure row, which nothing would ever clear.
func TestFailureNoticeGoesWithHistory(t *testing.T) {
	// The notice is there, then history goes; R on the last selectable row.
	m := statesShell(Options{}, 100, 40, failedView(), failedEv, client.StateChanged{State: client.Live})
	if !strings.Contains(plainScreen(m), "R retry") {
		t.Fatalf("no failure notice:\n%s", plainScreen(m))
	}
	feed(m, serverMsg{0, failedUntrackedView()})
	keys(m, "esc")
	if m.selRetry() {
		t.Error("selRetry on the leftover notice of an untracked room")
	}
	keys(m, "R")
	if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "R retry") {
		t.Errorf("untracked, R:\n%s", s)
	}
	// R while tracked, then history goes before any result.
	m = statesShell(Options{}, 100, 40, failedView(), failedEv, client.StateChanged{State: client.Live})
	keys(m, "esc", "R")
	if !strings.Contains(plainScreen(m), "retrying") {
		t.Fatalf("tracked R shows no retrying:\n%s", plainScreen(m))
	}
	feed(m, serverMsg{0, failedUntrackedView()})
	if got := rowText(m, "history unavailable"); got != untrackedFailure {
		t.Errorf("after history went: row %q, want %q", got, untrackedFailure)
	}
	if s := plainScreen(m); strings.Contains(s, "retrying") {
		t.Errorf("still retrying:\n%s", s)
	}
}

// B2, R1 of the M2.4c re-check: a room whose first recovery failed, with
// no segment, is Direct once untracked (B1) and has no failure row; its
// failure's notice goes all the same, so R offers no retry that Session
// would ignore, and shows no `retrying` that nothing would clear.
func TestFailureNoticeGoesUntrackedWithoutSegment(t *testing.T) {
	gone := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.SetFailed("g", true)
		st.SetTracked("g", false)
	}, releasesRecs()[2:]...)
	if gone.Mode != store.Direct {
		t.Fatalf("mode %v, want Direct", gone.Mode)
	}
	for _, before := range []bool{false, true} { // R before history went, or after
		m := statesShell(Options{}, 100, 40, failedTop(), failedEv, client.StateChanged{State: client.Live})
		if !strings.Contains(plainScreen(m), "R retry") {
			t.Fatalf("no failure notice:\n%s", plainScreen(m))
		}
		if before {
			keys(m, "esc", "R")
		}
		feed(m, serverMsg{0, gone})
		if p := m.panes[roomRef{0, "g"}]; p == nil || p.retrying {
			t.Errorf("before=%v: still marked retrying", before)
		}
		keys(m, "esc")
		if m.selRetry() {
			t.Errorf("before=%v: selRetry on the leftover notice of an untracked room", before)
		}
		keys(m, "R")
		if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "R retry") {
			t.Errorf("before=%v: untracked, R:\n%s", before, s)
		}
	}
}

// C7, B4: a gap row in an untracked room reads `not available`; Enter,
// moving onto it and the load ahead ask nothing, and it stays selectable
// for m. A tracked failed room's gap row keeps a2's words, and asks
// nothing either.
func TestGapRowNotAvailable(t *testing.T) {
	const notAvail = "··· 08:02 – 09:10 · not available · messages above may be out of date ···"
	m, asks := pagingShell(160, 40, gapView(false, nil))
	if got := rowText(m, "08:02"); got != notAvail {
		t.Errorf("untracked: row %q, want %q", got, notAvail)
	}
	keys(m, "esc", "k")
	keys(m, "k") // onto the gap row
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v, want the gap row", selKind(m))
	}
	keys(m, "enter", "k", "j", "enter")
	if len(*asks) != 0 {
		t.Errorf("asks %+v", *asks)
	}
	m, asks = pagingShell(160, 40, failedGapView())
	if got := rowText(m, "not loaded"); got != "··· not loaded: 08:02 – 09:10 · messages above may be out of date ···" {
		t.Errorf("tracked failed: row %q", got)
	}
	keys(m, "esc")
	for range 5 {
		if selKind(m) != store.RowGap {
			keys(m, "k")
		}
	}
	keys(m, "enter")
	if selKind(m) != store.RowGap || len(*asks) != 0 {
		t.Errorf("tracked failed: selected %v, asks %+v", selKind(m), *asks)
	}
}

// B2, B4 [UX-4]: the goldens of the new row states.
func TestHistoryLossGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		w, h int
		v    client.RoomView
	}{
		{"failure-untracked72", 72, 24, failedUntrackedView()},
		{"failure-untracked44", 44, 24, failedUntrackedView()},
		{"gap-not-available72", 72, 30, gapView(false, nil)},
		{"gap-not-available44", 44, 30, gapView(false, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, tc.w, tc.h, tc.v)
			feed(m, dark)
			golden.RequireEqual(t, screen(m))
		})
	}
}
