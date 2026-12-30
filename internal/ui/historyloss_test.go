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

// C2, B2: the failure row of an untracked failed room has no `Enter to
// retry`; Enter on it opens its menu, shows no `retrying` and asks nothing
// (selRetry false); it stays selectable, in the warning color, and its menu
// marks the room read.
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
	keys(m, "enter") // nothing to retry: the menu opens
	if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "Enter to retry") {
		t.Errorf("Enter on the row:\n%s", s)
	}
	keys(m, "esc")
	markPick(t, m)
	if len(rec.asks) != 1 || rec.asks[0].Room != "g" || len(*pages) != 0 {
		t.Errorf("m: marks %+v, pages %+v", rec.asks, *pages)
	}
	// A tracked failed room's row is unchanged.
	m = statesShell(Options{}, 160, 40, failedView())
	if got := rowText(m, "history unavailable"); !strings.HasSuffix(got, "· Enter to retry ···") {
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
// failure's notice (`— Enter to retry`) goes, and neither Enter on what is
// left nor an Enter pressed before history went leaves `retrying the
// history…` on the failure row, which nothing would ever clear.
func TestFailureNoticeGoesWithHistory(t *testing.T) {
	// The notice is there, then history goes; Enter on the last selectable row.
	m := statesShell(Options{}, 100, 40, failedView(), failedEv, client.StateChanged{State: client.Live})
	if !strings.Contains(plainScreen(m), "Enter to retry") {
		t.Fatalf("no failure notice:\n%s", plainScreen(m))
	}
	feed(m, serverMsg{0, failedUntrackedView()})
	keys(m, "esc")
	if m.selRetry() {
		t.Error("selRetry on the leftover notice of an untracked room")
	}
	keys(m, "enter")
	if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "Enter to retry") {
		t.Errorf("untracked, Enter:\n%s", s)
	}
	// Enter while tracked, then history goes before any result.
	m = statesShell(Options{}, 100, 40, failedView(), failedEv, client.StateChanged{State: client.Live})
	keys(m, "esc", "enter")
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
// failure's notice goes all the same, so Enter runs no retry that Session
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
	for _, before := range []bool{false, true} { // Enter before history went, or after
		m := statesShell(Options{}, 100, 40, failedTop(), failedEv, client.StateChanged{State: client.Live})
		if !strings.Contains(plainScreen(m), "Enter to retry") {
			t.Fatalf("no failure notice:\n%s", plainScreen(m))
		}
		if before {
			keys(m, "esc", "enter")
		}
		feed(m, serverMsg{0, gone})
		if p := m.panes[roomRef{0, "g"}]; p == nil || p.retrying {
			t.Errorf("before=%v: still marked retrying", before)
		}
		keys(m, "esc")
		if m.selRetry() {
			t.Errorf("before=%v: selRetry on the leftover notice of an untracked room", before)
		}
		keys(m, "enter")
		if s := plainScreen(m); strings.Contains(s, "retrying") || strings.Contains(s, "Enter to retry") {
			t.Errorf("before=%v: untracked, R:\n%s", before, s)
		}
	}
}

// C7, B4: a gap row in an untracked room reads `not available`; Enter,
// moving onto it and the load ahead ask nothing, and it stays selectable
// to be marked read past. A tracked failed room's gap row keeps a2's words,
// and asks nothing either.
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

// limited is v with the store refusing older pages (B5).
func limited(v client.RoomView) client.RoomView {
	v.OlderLimit = true
	return v
}

const atLimit = "··· earlier messages · memory limit reached ···"

// C8, B5: a tracked room's older row at the memory limit reads `memory
// limit reached`, dim; a move onto it, Enter and the load ahead ask
// nothing; the menu marks the room read; once the store allows older pages it
// reads `scroll up to load` again and loads.
func TestOlderRowAtMemoryLimit(t *testing.T) {
	m, asks := pagingShell(160, 40, limited(olderView()))
	if got := rowText(m, "earlier messages"); got != atLimit {
		t.Errorf("row %q, want %q", got, atLimit)
	}
	if row := screenRowStyled(m, "earlier messages"); strings.Contains(row, "\x1b[33m") {
		t.Errorf("in the warning color: %q", row)
	}
	keys(m, "esc", "k") // the load ahead: the older row is in view
	keys(m, "k", "enter", "g", "up", "enter")
	if selKind(m) != store.RowOlder || len(*asks) != 0 {
		t.Fatalf("selected %v, asks %+v", selKind(m), *asks)
	}
	rec := recordMarks(m)
	markPick(t, m)
	if len(rec.asks) != 1 || rec.asks[0].Room != "g" {
		t.Errorf("m: marks %+v", rec.asks)
	}
	// The store allows older pages again: the a2 words, and it loads.
	feed(m, serverMsg{0, olderView()})
	if got := rowText(m, "earlier messages"); got != "··· earlier messages · scroll up to load ···" {
		t.Errorf("after the limit: row %q", got)
	}
	loadByEnter(m)
	if len(*asks) != 1 || !(*asks)[0].older {
		t.Errorf("after the limit: asks %+v", *asks)
	}
}

// C8, B5, N120: the older row at the memory limit still holds R.
func TestN120_HeldBehindOlderRowAtLimit(t *testing.T) {
	r := store.LogID(gapRecs()[1].id) // 08:00: not loaded
	m := heldShell(100, 40, limited(olderView()), r, 2)
	assertHeld(t, m, r, 2)
}

// C9, B5: the older row's words in order: not tracked or failed, `not
// available`; a load in flight (or held through a wait), its loading
// words; at the limit, `memory limit reached`, also over a failed load;
// otherwise a2/a3's.
func TestOlderRowWordsOrder(t *testing.T) {
	failedOlder := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 9, 0)), store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, gapRecs()[2:]...)
	withLoad := func(v client.RoomView, ld *client.PageLoad) client.RoomView {
		v.Load = ld
		return v
	}
	for _, tc := range []struct {
		name string
		v    client.RoomView
		want string
	}{
		{"untracked at the limit", limited(gapView(false, nil)), "··· earlier messages · not available ···"},
		{"failed at the limit", limited(failedOlder), "··· earlier messages · not available ···"},
		{"loading at the limit", limited(withLoad(olderView(), olderLoad(false, 0))), "··· loading earlier messages… ···"},
		{"held at the limit", limited(withLoad(olderView(), olderLoad(false, 12*time.Second))), "··· loading earlier messages in 12s (the server asked to wait) ···"},
		{"failed load at the limit", limited(withLoad(olderView(), olderLoad(true, 0))), atLimit},
		{"failed wait at the limit", limited(withLoad(olderView(), olderLoad(true, 12*time.Second))), atLimit},
		{"at the limit", limited(olderView()), atLimit},
		{"idle", olderView(), "··· earlier messages · scroll up to load ···"},
		{"failed load", withLoad(olderView(), olderLoad(true, 0)), "··· could not load earlier messages: the server refused a history request: db down · Enter to retry ···"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, 160, 40, tc.v)
			if got := rowText(m, "earlier messages"); got != tc.want {
				t.Errorf("row %q, want %q", got, tc.want)
			}
		})
	}
}

// B5 [UX-4]: the older row at the memory limit.
func TestOlderLimitGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"older-limit72", 72, 24},
		{"older-limit44", 44, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, tc.w, tc.h, limited(olderView()))
			feed(m, dark)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// N152, C4, C5, F2: a gap row reached from below in a room at the memory
// limit (OlderLimit) still asks for its page, from below, once for each
// form: the load ahead toward it, a move onto it, Enter on it and a tap on
// it. The UI adds no refusal of its own, and the session loads it from
// above. Its words are unchanged: `Enter to load` before the ask, `loading
// …` while the session's forward page loads. The older row at the limit
// asks nothing (TestOlderRowAtMemoryLimit).
func TestN152_GapRowFromBelowAtLimitAsks(t *testing.T) {
	want := loadAsk{room: "g", from: gapFrom, side: client.FromBelow}
	m, asks := pagingShell(160, 40, limited(gapView(true, nil)))
	if got := rowText(m, "08:02"); !strings.HasSuffix(got, "Enter to load ···") {
		t.Errorf("row %q, want it to say Enter to load", got)
	}
	keys(m, "esc", "k") // the load ahead: the gap row within one pane height above
	if selKind(m) == store.RowGap || !equalAsks(*asks, []loadAsk{want}) {
		t.Fatalf("load ahead: selected %v, asks %+v, want %+v", selKind(m), *asks, want)
	}
	for _, step := range []struct {
		name string
		act  func()
	}{
		{"a move onto it", func() { keys(m, "k") }},
		{"Enter", func() { loadByEnter(m) }},
		{"a tap", func() {
			tapText(t, m, "not loaded")
			loadByEnter(m)
		}},
	} {
		*asks = nil
		step.act()
		if selKind(m) != store.RowGap || !equalAsks(*asks, []loadAsk{want}) {
			t.Errorf("%s: selected %v, asks %+v, want %+v", step.name, selKind(m), *asks, want)
		}
	}
	// The session loads it from above (a forward load of the row).
	feed(m, serverMsg{0, limited(gapView(true, gapLoad(false, 0)))})
	if got := rowText(m, "08:02"); !strings.HasPrefix(got, "··· loading 08:02 – 09:10…") {
		t.Errorf("row while loading %q, want it to say loading", got)
	}
}

// N152, C7, N120: a page loaded from above at the limit shrinks the gap
// from above; the gap row stays after the message at R, so R stays held.
func TestN152_GapShrunkFromAboveHoldsR(t *testing.T) {
	shrunk := limited(stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 8, 30))-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
	}, append(gapRecs(), rec{id: at(0, 8, 15), from: "bob", name: "Bob", text: "paged"})...))
	r := store.LogID(gapRecs()[1].id) // 08:00, above the gap
	m := heldShell(100, 40, shrunk, r, 3)
	if got := rowText(m, "08:30"); !strings.HasPrefix(got, "··· not loaded: 08:30 – 09:10") {
		t.Fatalf("gap row %q, want it shrunk from above", got)
	}
	assertHeld(t, m, r, 3)
}

// shrunkAbove is the limited gap view after i pages loaded from above: a
// message per page above the row, so its range starts i minutes later.
func shrunkAbove(i int) client.RoomView {
	recs := gapRecs()
	for j := 0; j < i; j++ {
		recs = append(recs, rec{id: at(0, 8, 2+j), from: "bob", name: "Bob", text: "paged"})
	}
	return limited(stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 8, 2+i))-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
	}, recs...))
}

// N152, F6, C9: at the memory limit the load ahead asks a gap row it
// reached from below, while the row is not selected, for one page per
// move: the page lands above the row, which stays within the distance, and
// the pane does not ask again over the view changes that follow; a later
// move asks once more. With the selection on the row, keep-up asks once
// per view change (F4).
func TestN152_LoadAheadFromBelowAtLimitAsksOnce(t *testing.T) {
	want := loadAsk{room: "g", from: gapFrom, side: client.FromBelow}
	t.Run("not selected", func(t *testing.T) {
		m, asks := pagingShell(160, 40, shrunkAbove(0))
		keys(m, "esc", "k")
		if selKind(m) == store.RowGap || !equalAsks(*asks, []loadAsk{want}) {
			t.Fatalf("load ahead: selected %v, asks %+v, want %+v", selKind(m), *asks, want)
		}
		for i := 1; i <= 6; i++ {
			feed(m, serverMsg{0, shrunkAbove(i)}) // the page landed above the row
			if len(*asks) != 1 {
				t.Fatalf("view change %d: asks %+v, want the one ask only", i, *asks)
			}
		}
	})
	t.Run("a later move asks once more", func(t *testing.T) {
		m, asks := pagingShell(160, 40, shrunkAbove(0))
		keys(m, "esc", "k")
		feed(m, serverMsg{0, shrunkAbove(1)}) // the page landed above the row
		keys(m, "j", "k")
		if selKind(m) == store.RowGap {
			t.Fatalf("selected the gap row")
		}
		again := loadAsk{room: "g", from: store.LogID(at(0, 8, 3)), side: client.FromBelow}
		if !equalAsks(*asks, []loadAsk{want, again}) {
			t.Fatalf("after j, k: asks %+v, want %+v then %+v", *asks, want, again)
		}
		for i := 2; i <= 6; i++ {
			feed(m, serverMsg{0, shrunkAbove(i)})
			if len(*asks) != 2 {
				t.Fatalf("view change %d: asks %+v, want two only", i, *asks)
			}
		}
	})
	t.Run("selected", func(t *testing.T) {
		m, asks := pagingShell(160, 40, shrunkAbove(0))
		keys(m, "esc", "k", "k")
		if selKind(m) != store.RowGap {
			t.Fatalf("selected %v, want the gap row", selKind(m))
		}
		n := len(*asks)
		for i := 1; i <= 6; i++ {
			feed(m, serverMsg{0, shrunkAbove(i)})
			if len(*asks) != n+i {
				t.Fatalf("view change %d: %d asks, want %d (one per view change)", i, len(*asks)-n, i)
			}
		}
	})
}

// limitedNewer is the limited gap view after i newer messages came in
// under the gap: its row and the page ask are unchanged, only the view is.
func limitedNewer(i int) client.RoomView {
	recs := gapRecs()
	for j := 0; j < i; j++ {
		recs = append(recs, rec{id: at(0, 9, 46+j), from: "alice", name: "Alice", text: "newer"})
	}
	return limited(stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 46+i)))
	}, recs...))
}

// N152, F6: the one page of an unselected gap row from below at the limit
// is not lost when the session drops the ask (one load in flight, a full
// queue): the view shows neither its load nor a change of the row, so the
// next view change asks again, once; then the load shows (or the page
// lands) and nothing more is asked. A load already running for the row is
// its one page: nothing is asked.
func TestN152_LoadAheadFromBelowAtLimitDroppedAsk(t *testing.T) {
	want := loadAsk{room: "g", from: gapFrom, side: client.FromBelow}
	t.Run("dropped, then the load shows", func(t *testing.T) {
		m, asks := pagingShell(160, 40, limitedNewer(0))
		keys(m, "esc", "k")
		if selKind(m) == store.RowGap || !equalAsks(*asks, []loadAsk{want}) {
			t.Fatalf("load ahead: selected %v, asks %+v, want %+v", selKind(m), *asks, want)
		}
		feed(m, serverMsg{0, limitedNewer(1)}) // the ask was dropped: nothing shows it
		if !equalAsks(*asks, []loadAsk{want, want}) {
			t.Fatalf("after a view without the load: asks %+v, want the ask once more", *asks)
		}
		feed(m, serverMsg{0, limited(gapView(true, gapLoad(false, 0), rec{id: at(0, 9, 46), from: "alice", name: "Alice", text: "newer"}))})
		for i := 2; i <= 5; i++ {
			feed(m, serverMsg{0, limitedNewer(i)})
		}
		if len(*asks) != 2 {
			t.Fatalf("after the load showed: asks %+v, want two only", *asks)
		}
	})
	t.Run("dropped, then the page lands", func(t *testing.T) {
		m, asks := pagingShell(160, 40, limitedNewer(0))
		keys(m, "esc", "k")
		feed(m, serverMsg{0, limitedNewer(1)})
		feed(m, serverMsg{0, shrunkAbove(1)})
		for i := 2; i <= 5; i++ {
			feed(m, serverMsg{0, shrunkAbove(i)})
		}
		if !equalAsks(*asks, []loadAsk{want, want}) {
			t.Fatalf("asks %+v, want two only", *asks)
		}
	})
	t.Run("its load is already running", func(t *testing.T) {
		m, asks := pagingShell(160, 40, limited(gapView(true, gapLoad(false, 0))))
		keys(m, "esc", "k")
		if selKind(m) == store.RowGap {
			t.Fatalf("selected the gap row")
		}
		before := len(*asks)
		feed(m, serverMsg{0, shrunkAbove(1)}) // the running load's page landed
		feed(m, serverMsg{0, shrunkAbove(2)})
		if before != 0 || len(*asks) != 0 {
			t.Fatalf("asks %+v, want no ask after the running load's page", *asks)
		}
	})
}

// N152, F6: keep-up from above at the limit is unchanged: the page lands
// above the row, which stays in range, so each view change asks again,
// from above, until the gap is gone.
func TestN152_LoadAheadFromAboveAtLimitKeepsUp(t *testing.T) {
	m, asks := pagingShell(160, 40, shrunkAbove(2))
	keys(m, "esc", "k", "k", "k", "k") // 09:30, 09:15, the gap, 08:03, 08:02
	if selKind(m) != -1 {
		t.Fatalf("selected %v, want a message above the gap", selKind(m))
	}
	*asks = nil
	keys(m, "j") // 08:03: the gap row is below, not selected
	if selKind(m) == store.RowGap || len(*asks) != 1 || (*asks)[0].side != client.FromAbove || (*asks)[0].from != store.LogID(at(0, 8, 4)) {
		t.Fatalf("a move down: selected %v, asks %+v, want one ask from above", selKind(m), *asks)
	}
	for i := 3; i <= 6; i++ {
		feed(m, serverMsg{0, shrunkAbove(i)})
		a := *asks
		if len(a) != i-1 || a[len(a)-1].side != client.FromAbove || a[len(a)-1].from != store.LogID(at(0, 8, 2+i)) {
			t.Fatalf("view change %d: asks %+v, want one more ask from above", i, a)
		}
	}
}

// N152, F6: a tap on a message below an unselected gap row at the limit
// sets the load ahead as the move up does: one ask, then none.
func TestN152_LoadAheadFromBelowAtLimitTap(t *testing.T) {
	want := loadAsk{room: "g", from: gapFrom, side: client.FromBelow}
	m, asks := pagingShell(160, 40, shrunkAbove(0))
	tapText(t, m, "packages are up")
	if selKind(m) == store.RowGap || !equalAsks(*asks, []loadAsk{want}) {
		t.Fatalf("a tap: selected %v, asks %+v, want %+v", selKind(m), *asks, want)
	}
	for i := 1; i <= 6; i++ {
		feed(m, serverMsg{0, shrunkAbove(i)})
		if len(*asks) != 1 {
			t.Fatalf("view change %d: asks %+v, want the one ask only", i, *asks)
		}
	}
}
