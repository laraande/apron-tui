package ui

import (
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The load ahead (docs/DESIGN.md §6.4; slice M2.4a3).

// runOf is n messages from bob, a second apart from start, text text.
func runOf(start int64, n int, text string) []rec {
	out := make([]rec, n)
	for i := range out {
		out[i] = rec{id: start + int64(i)*1000, from: "bob", name: "Bob", text: text}
	}
	return out
}

// segView is room g, tracked, covered by segs (each lo, hi): a gap row
// between each two, and the older row on top; ld is its page load.
func segView(segs [][2]int64, ld *client.PageLoad, recs []rec, also ...func(*store.Store)) client.RoomView {
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		for _, s := range segs {
			st.Cover("g", store.LogID(s[0]), store.LogID(s[1]))
		}
		for _, f := range also {
			f(st)
		}
	}, recs...)
	v.Load = ld
	return v
}

// The rooms of these tests: tall is one segment of 80 messages under the
// older row; below has 3 messages, the gap, and 80 under it; above has 80
// messages, the gap, and 3 under it. The gap of below and above starts at
// 08:00 (aheadGap).
var (
	tallRecs  = runOf(at(0, 8, 0), 80, "tall")
	belowRecs = append(runOf(at(0, 7, 10), 3, "upper"), runOf(at(0, 9, 0), 80, "lower")...)
	aboveRecs = append(runOf(at(0, 7, 10), 80, "upper"), runOf(at(0, 9, 0), 3, "lower")...)
	aheadGap  = store.LogID(at(0, 8, 0))
	twoSegs   = [][2]int64{{at(0, 7, 0), at(0, 8, 0) - 1}, {at(0, 9, 0), at(0, 9, 45)}}
)

func tallView(ld *client.PageLoad, recs ...rec) client.RoomView {
	return segView([][2]int64{{at(0, 7, 0), at(0, 9, 45)}}, ld, append(append([]rec(nil), tallRecs...), recs...))
}

func belowView(ld *client.PageLoad) client.RoomView { return segView(twoSegs, ld, belowRecs) }
func aboveView(ld *client.PageLoad) client.RoomView { return segView(twoSegs, ld, aboveRecs) }

// rowAway is how many screen rows the first local row of kind k lies from
// the view (away): 0 in view, -1 for none in the layout.
func rowAway(m *Shell, k store.RowKind) int {
	w, n := m.paneSize()
	items := m.items()
	c := m.viewLayout(w, n)
	for i := range items {
		if l := items[i].local; l != nil && l.kind == k && len(c.first) == len(items) {
			return away(c, i, m.paneTop(c, n), n)
		}
	}
	return -1
}

// untilAsk presses key until the pane asks for a page (at most 300
// times), and returns the row's distance from the view before and after
// the press that asked.
func untilAsk(t *testing.T, m *Shell, asks *[]loadAsk, key string, k store.RowKind) (before, after int) {
	t.Helper()
	n := len(*asks)
	for range 300 {
		before = rowAway(m, k)
		keys(m, key)
		if len(*asks) > n {
			return before, rowAway(m, k)
		}
	}
	t.Fatalf("%s never asked", key)
	return 0, 0
}

// C1, C2, B5, UX-8, V-UX-5: a move that brings the older or a gap row
// within one pane height of the view asks once, before the row is
// reached: a row above the view from below, one below it from above.
func TestAheadAsks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		v     client.RoomView
		start []string // keys before the moves
		key   string
		kind  store.RowKind
		want  loadAsk
	}{
		{"older", tallView(nil), []string{"esc"}, "k", store.RowOlder, loadAsk{room: "g", older: true, side: client.FromBelow}},
		{"gap above the view", belowView(nil), []string{"esc"}, "k", store.RowGap, loadAsk{room: "g", from: aheadGap, side: client.FromBelow}},
		{"gap below the view", aboveView(nil), []string{"esc", "g"}, "j", store.RowGap, loadAsk{room: "g", from: aheadGap, side: client.FromAbove}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, asks := pagingShell(100, 24, tc.v)
			_, n := m.paneSize()
			keys(m, tc.start...)
			asked := len(*asks) // g asks for the older row it lands on
			before, after := untilAsk(t, m, asks, tc.key, tc.kind)
			if got := (*asks)[asked:]; !equalAsks(got, []loadAsk{tc.want}) {
				t.Fatalf("asks %+v, want %+v", got, tc.want)
			}
			if before <= n || after > n || after < 1 || selKind(m) == tc.kind {
				t.Errorf("asked at %d rows (%d before the move), pane %d, selected %v: want it at one pane height, before the row is reached",
					after, before, n, selKind(m))
			}
			// Its page loading, the moves on ask nothing until the row
			// is reached (a2: a move onto it asks).
			ld := olderLoad(false, 0)
			if tc.kind == store.RowGap {
				ld = pageLoad(aheadGap, tc.key == "k", false, 0)
			}
			v := tc.v
			v.Load = ld
			feed(m, serverMsg{0, v})
			asked = len(*asks)
			for range 2 * n {
				if keys(m, tc.key); selKind(m) == tc.kind {
					break
				}
				if len(*asks) != asked {
					t.Fatalf("a move asked %+v while the page loads", (*asks)[asked:])
				}
			}
		})
	}
}

// C3, B5, V-P-5, decision 3: a move that leaves the row more than one
// pane height away asks nothing; a pane opened on a capped room's gap
// asks nothing, as new views come, until a move or Enter.
func TestAheadOutOfRange(t *testing.T) {
	m, asks := pagingShell(100, 24, tallView(nil))
	_, n := m.paneSize()
	keys(m, "esc", "k", "k", "k", "b", "j", "G")
	if d := rowAway(m, store.RowOlder); len(*asks) != 0 || d >= 0 && d <= n {
		t.Errorf("moves far from the older row asked %+v", *asks)
	}

	m, asks = pagingShell(100, 40, gapView(true, nil))
	feed(m, serverMsg{0, gapView(true, nil, append(gapRecs(), rec{id: at(0, 9, 44), from: "bob", name: "Bob", text: "live"})...)})
	keys(m, "esc")
	feed(m, serverMsg{0, gapView(true, nil)})
	keys(m, "enter", "esc") // on a message: the menu (M4.1e2)
	feed(m, serverMsg{0, gapView(true, nil, append(gapRecs(), rec{id: at(0, 9, 43), from: "bob", name: "Bob", text: "live"})...)})
	if len(*asks) != 0 {
		t.Fatalf("asked %+v before a move", *asks)
	}
	keys(m, "k")
	if want := []loadAsk{{room: "g", from: gapFrom, side: client.FromBelow}}; !equalAsks(*asks, want) {
		t.Errorf("the first move asked %+v, want %+v", *asks, want)
	}
}

// olderPage is tallView after a page of extra messages landed under the
// older row (older than tallRecs, so above the view).
func olderPage(extra int) client.RoomView {
	return segView([][2]int64{{at(0, 6, 0), at(0, 9, 45)}}, nil, append(runOf(at(0, 6, 0), extra, "paged"), tallRecs...))
}

// C4, C5, B6, item 9: after a page lands with the row still within one
// pane height, the pane asks again, one page per ask; with the row out of
// range it does not, and keep-up has ended. An ask the session dropped
// while another load of the room ran is asked again when that load ends.
func TestAheadKeepUp(t *testing.T) {
	m, asks := pagingShell(100, 24, tallView(nil))
	_, n := m.paneSize()
	keys(m, "esc")
	untilAsk(t, m, asks, "k", store.RowOlder)
	feed(m, serverMsg{0, tallView(olderLoad(false, 0))})
	for rowAway(m, store.RowOlder) > n/2 {
		keys(m, "k")
	}
	asked := len(*asks)
	if asked != 1 {
		t.Fatalf("moves while the page loads asked %+v", *asks)
	}
	// A page of 3 lands: the row is 3 rows further, still in range.
	feed(m, serverMsg{0, olderPage(3)})
	if want := []loadAsk{{room: "g", older: true, side: client.FromBelow}}; !equalAsks((*asks)[asked:], want) {
		t.Fatalf("after a page in range: %+v, want %+v", (*asks)[asked:], want)
	}
	// The next one, of 40, takes the row out of range: no ask, also on a
	// later view (keep-up ended).
	feed(m, serverMsg{0, olderPage(43)})
	if d := rowAway(m, store.RowOlder); d >= 0 && d <= n {
		t.Fatalf("the row is %d rows away, want out of range", d)
	}
	feed(m, serverMsg{0, olderPage(44)})
	if len(*asks) != asked+1 {
		t.Errorf("asks out of range: %+v", (*asks)[asked+1:])
	}

	// C5: another load of the room runs (the gap's), so the session drops
	// the ask for the older row; when that load ends, keep-up asks again.
	running := func(ld *client.PageLoad) client.RoomView {
		return segView([][2]int64{{at(0, 7, 0), at(0, 7, 30)}, {at(0, 9, 0), at(0, 9, 45)}}, ld,
			append(runOf(at(0, 7, 10), 3, "upper"), runOf(at(0, 9, 0), 3, "lower")...))
	}
	m, asks = pagingShell(100, 24, running(pageLoad(store.LogID(at(0, 7, 30))+1, false, false, 0)))
	keys(m, "esc", "k", "k", "k", "k")
	if selKind(m) != -1 || len(*asks) == 0 {
		t.Fatalf("selected %v, asks %+v", selKind(m), *asks)
	}
	last := (*asks)[len(*asks)-1]
	if !last.older {
		t.Fatalf("the last ask %+v, want the older row's", last)
	}
	asked = len(*asks)
	feed(m, serverMsg{0, running(nil)}) // the gap's page landed: its load ended
	if got := (*asks)[asked:]; !equalAsks(got, []loadAsk{last}) {
		t.Errorf("when the other load ended: %+v, want %+v", got, last)
	}
}

// live is gapView with one message more, at 09:4x: a view that changed.
func live(min int) client.RoomView {
	return gapView(true, nil, append(gapRecs(), rec{id: at(0, 9, 40) + int64(min)*1000, from: "bob", name: "Bob", text: "live"})...)
}

// C6, C7, B6: keep-up ends on the row going, a move the other way,
// leaving selection mode, switching rooms, and a failed room; under help,
// the switcher or a popup a view that changed is followed by the next ask.
func TestAheadKeepUpEnds(t *testing.T) {
	merged := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
	}, append(gapRecs(), rec{id: at(0, 8, 30), from: "bob", name: "Bob", text: "paged"})...)
	failed := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, append(gapRecs(), rec{id: at(0, 9, 41), from: "bob", name: "Bob", text: "live"})...)
	for _, tc := range []struct {
		name string
		then func(m *Shell)
		ask  bool
	}{
		{"a view changed", func(m *Shell) { feed(m, serverMsg{0, live(1)}) }, true},
		{"the row went", func(m *Shell) { feed(m, serverMsg{0, merged}) }, false},
		{"a move the other way", func(m *Shell) { keys(m, "j"); feed(m, serverMsg{0, live(1)}) }, false},
		{"selection mode left", func(m *Shell) { keys(m, "esc"); feed(m, serverMsg{0, live(1)}); keys(m, "esc") }, false},
		{"another room", func(m *Shell) {
			keys(m, "ctrl+n")
			feed(m, serverMsg{0, live(1)})
			keys(m, "ctrl+p")
			feed(m, serverMsg{0, live(2)})
		}, false},
		{"the room failed", func(m *Shell) { feed(m, serverMsg{0, failed}); feed(m, serverMsg{0, live(2)}) }, false},
		{"under help", func(m *Shell) { keys(m, "?"); feed(m, serverMsg{0, live(1)}) }, true},
		{"under the switcher", func(m *Shell) { keys(m, "ctrl+k"); feed(m, serverMsg{0, live(1)}) }, true},
		{"under a popup", func(m *Shell) { keys(m, ","); feed(m, serverMsg{0, live(1)}) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, asks := pagingShell(100, 40, gapView(true, nil))
			keys(m, "esc", "k") // asks ahead for the gap row in view
			if len(*asks) != 1 {
				t.Fatalf("k asked %+v", *asks)
			}
			top := m.top()
			tc.then(m)
			if tc.ask && m.top() == top && tc.name != "a view changed" {
				t.Fatalf("nothing opened over the pane")
			}
			want := 1
			if tc.ask {
				want = 2
			}
			if len(*asks) != want {
				t.Errorf("asks %+v, want %d", *asks, want)
			}
		})
	}
}

// C8, C9, C10, B7, B12, B14: after a row fails, a move nearby and a page
// landing ask nothing; Enter or a move onto it asks, also after another
// load replaced the failure in the view. During the wait after it failed
// on retry_after, a move nearby asks nothing, and Enter asks once (the
// client holds it until the wait ends: TestN65_PageLoadHeldUntilWaitEnds);
// after the wait, still only those two ask.
func TestAheadAfterFailure(t *testing.T) {
	failedGap := func(wait time.Duration) client.RoomView { return gapView(true, gapLoad(true, wait)) }
	// replaced: the older row's load replaced the gap's failure.
	replaced := gapView(true, olderLoad(false, 0))
	nearby := func(t *testing.T, m *Shell, asks *[]loadAsk, what string) {
		t.Helper()
		n := len(*asks)
		keys(m, "j", "k", "j", "k")
		feed(m, serverMsg{0, live(3)})
		if len(*asks) != n {
			t.Errorf("%s: moves nearby and a view asked %+v", what, (*asks)[n:])
		}
	}
	for _, tc := range []struct {
		name  string
		views []client.RoomView
	}{
		{"failed", []client.RoomView{failedGap(0)}},
		{"replaced", []client.RoomView{failedGap(0), replaced, gapView(true, nil)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, asks := pagingShell(100, 40, gapView(true, nil))
			keys(m, "esc", "k") // asks ahead for the gap row
			for _, v := range tc.views {
				feed(m, serverMsg{0, v})
			}
			nearby(t, m, asks, "after the failure")
			// A move onto it asks, and the row is no longer failed: it
			// is kept up again.
			n := len(*asks)
			keys(m, "k")
			if want := []loadAsk{{room: "g", from: gapFrom, side: client.FromBelow}}; selKind(m) != store.RowGap || !equalAsks((*asks)[n:], want) {
				t.Fatalf("a move onto it: selected %v, asks %+v", selKind(m), (*asks)[n:])
			}
			// It fails again: Enter on it asks.
			for _, v := range tc.views {
				feed(m, serverMsg{0, v})
			}
			n = len(*asks)
			keys(m, "j", "k") // onto it again: a move onto it asks
			loadByEnter(m)
			if len(*asks) != n+2 {
				t.Errorf("a move onto it and Enter asked %+v", (*asks)[n:])
			}
		})
	}

	t.Run("retry_after", func(t *testing.T) {
		now := paneNow
		m, asks := pagingShell(100, 40, gapView(true, nil))
		m.now = func() time.Time { return now }
		keys(m, "esc", "k")
		feed(m, serverMsg{0, failedGap(12 * time.Second)})
		nearby(t, m, asks, "during the wait")
		keys(m, "k") // onto the gap row
		n := len(*asks)
		loadByEnter(m)
		if len(*asks) != n+1 {
			t.Fatalf("Enter during the wait asked %+v", (*asks)[n:])
		}
		// The client holds it (M2.4a2 B8): the row reads loading.
		feed(m, serverMsg{0, gapView(true, gapLoad(false, 12*time.Second))})
		n = len(*asks)
		keys(m, "j")
		if len(*asks) != n {
			t.Errorf("a move nearby during the held ask asked %+v", (*asks)[n:])
		}
		// The held ask failed again; after the wait, nothing on a timer.
		feed(m, serverMsg{0, failedGap(12 * time.Second)})
		now = now.Add(13 * time.Second)
		feed(m, loadTickMsg{})
		nearby(t, m, asks, "after the wait")
	})

	// C10, B12: k on the older row asks while it is idle, not while it
	// loads or after it failed, also once another load replaced the
	// failure in the view.
	t.Run("older row", func(t *testing.T) {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, "esc", "g")
		feed(m, serverMsg{0, gapView(true, olderLoad(true, 0))})
		feed(m, serverMsg{0, gapView(true, gapLoad(false, 0))})
		n := len(*asks)
		keys(m, "k", "up", "b", "g")
		if len(*asks) != n {
			t.Errorf("k on the failed older row asked %+v", (*asks)[n:])
		}
		loadByEnter(m)
		if len(*asks) != n+1 || !(*asks)[n].older {
			t.Errorf("Enter on the failed older row: %+v", (*asks)[n:])
		}
	})
}

// C4, B6, B7, item 9: Enter on a row whose page failed keeps it up, as a
// move onto it does: a page that lands with the row still in range is
// followed by the next ask (found by the code and spec reviews: Enter
// loaded one page and stopped).
func TestAheadEnterKeepsUp(t *testing.T) {
	m, asks := pagingShell(100, 24, tallView(nil))
	keys(m, "esc", "g")
	if selKind(m) != store.RowOlder {
		t.Fatalf("g selected %v, want the older row", selKind(m))
	}
	feed(m, serverMsg{0, tallView(olderLoad(true, 0))})
	n := len(*asks)
	loadByEnter(m)
	feed(m, serverMsg{0, tallView(olderLoad(false, 0))})
	feed(m, serverMsg{0, olderPage(3)})
	older := loadAsk{room: "g", older: true, side: client.FromBelow}
	if want := []loadAsk{older, older}; !equalAsks((*asks)[n:], want) {
		t.Errorf("Enter after a failure, then a page: asks %+v, want %+v", (*asks)[n:], want)
	}
}

// C4, C8, B7: a view the session sent before it took the ask of Enter
// still shows the row failed; it does not make the row failed again, so
// the page that lands is followed by the next ask (found by the code
// review: a live message's view stopped the load ahead).
func TestAheadRetryNotFailedByOldView(t *testing.T) {
	m, asks := pagingShell(100, 24, tallView(nil))
	keys(m, "esc", "g")
	feed(m, serverMsg{0, tallView(olderLoad(true, 0))})
	n := len(*asks)
	loadByEnter(m)
	liveMsg := rec{id: at(0, 9, 46), from: "bob", name: "Bob", text: "live"}
	feed(m, serverMsg{0, tallView(olderLoad(true, 0), liveMsg)}) // sent before the ask
	feed(m, serverMsg{0, tallView(olderLoad(false, 0), liveMsg)})
	feed(m, serverMsg{0, segView([][2]int64{{at(0, 6, 0), at(0, 9, 46)}}, nil, append(runOf(at(0, 6, 0), 3, "paged"), append(append([]rec(nil), tallRecs...), liveMsg)...))})
	older := loadAsk{room: "g", older: true, side: client.FromBelow}
	if want := []loadAsk{older, older}; !equalAsks((*asks)[n:], want) {
		t.Errorf("Enter, an old view, then a page: asks %+v, want %+v", (*asks)[n:], want)
	}
	// A new failure of the row is remembered: a page landing asks nothing.
	feed(m, serverMsg{0, tallView(olderLoad(true, 0), liveMsg)})
	n = len(*asks)
	feed(m, serverMsg{0, tallView(olderLoad(true, 0), liveMsg, rec{id: at(0, 9, 47), from: "bob", name: "Bob", text: "more"})})
	if len(*asks) != n {
		t.Errorf("a view after a new failure asked %+v", (*asks)[n:])
	}
}

// C4, C8, B7, N65: the session coalesces views, so after Enter or a move
// onto a failed row the pane may never see the row loading: the next view
// already shows it failed again, or its page landed. A new failure is
// remembered once another load replaces it in the view, so keep-up does not
// ask the row again (found by the re-check review); a page that landed is
// followed by the next ask.
func TestAheadRetryUnseenLoad(t *testing.T) {
	t.Run("gap failed again", func(t *testing.T) {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, "esc", "k") // asks ahead for the gap row
		feed(m, serverMsg{0, gapView(true, gapLoad(true, 0))})
		n := len(*asks)
		keys(m, "k") // onto it: asks again
		if len(*asks) != n+1 {
			t.Fatalf("a move onto the failed gap row asked %+v", (*asks)[n:])
		}
		feed(m, serverMsg{0, gapView(true, gapLoad(true, 0))}) // failed again
		n = len(*asks)
		feed(m, serverMsg{0, gapView(true, olderLoad(false, 0))}) // step 7's fill
		feed(m, serverMsg{0, live(3)})
		if len(*asks) != n {
			t.Errorf("keep-up asked the row that failed again: %+v", (*asks)[n:])
		}
	})
	t.Run("older failed again", func(t *testing.T) {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, "esc", "g")
		feed(m, serverMsg{0, gapView(true, olderLoad(true, 0))})
		n := len(*asks)
		loadByEnter(m)
		if len(*asks) != n+1 {
			t.Fatalf("Enter on the failed older row asked %+v", (*asks)[n:])
		}
		feed(m, serverMsg{0, gapView(true, olderLoad(true, 0))}) // failed again
		n = len(*asks)
		feed(m, serverMsg{0, gapView(true, gapLoad(false, 0))})
		feed(m, serverMsg{0, live(3)})
		if len(*asks) != n {
			t.Errorf("keep-up asked the row that failed again: %+v", (*asks)[n:])
		}
	})
	t.Run("older page landed", func(t *testing.T) {
		m, asks := pagingShell(100, 24, tallView(nil))
		keys(m, "esc", "g")
		feed(m, serverMsg{0, tallView(olderLoad(true, 0))})
		n := len(*asks)
		loadByEnter(m)
		feed(m, serverMsg{0, olderPage(3)})
		older := loadAsk{room: "g", older: true, side: client.FromBelow}
		if want := []loadAsk{older, older}; !equalAsks((*asks)[n:], want) {
			t.Errorf("Enter, then a page: asks %+v, want %+v", (*asks)[n:], want)
		}
	})
}

// N65 (M2.4a3's interim answer): after a page load failed, the load ahead
// never asks its row again; only Enter or a move onto it does.
func TestN65_LoadAheadNeverRetriesFailedRow(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "k") // asks ahead for the gap row in view
	feed(m, serverMsg{0, gapView(true, gapLoad(true, 0))})
	n := len(*asks)
	keys(m, "j", "k", "j", "k")
	feed(m, serverMsg{0, live(1)})
	if len(*asks) != n {
		t.Errorf("the load ahead asked a failed row again: %+v", (*asks)[n:])
	}
	keys(m, "k") // onto it
	if len(*asks) != n+1 {
		t.Errorf("a move onto the failed row asked %+v", (*asks)[n:])
	}
}

// C11, B13, V-UX-5: a gap row landed on by Space or PgDn loads from below;
// by j or G from above; by k or b from below; Enter after them uses the
// same side, and from above with no move yet.
func TestAheadSide(t *testing.T) {
	last := func(asks *[]loadAsk) loadAsk { return (*asks)[len(*asks)-1] }
	gapAsk := func(side client.Side) loadAsk { return loadAsk{room: "g", from: gapFrom, side: side} }
	for _, tc := range []struct {
		name string
		keys []string
		want client.Side
	}{
		{"k", []string{"esc", "k", "k"}, client.FromBelow},
		{"j", []string{"esc", "k", "k", "k", "j"}, client.FromAbove},
	} {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, tc.keys...)
		if selKind(m) != store.RowGap || last(asks) != gapAsk(tc.want) {
			t.Errorf("%s: selected %v, asked %+v, want %+v", tc.name, selKind(m), last(asks), gapAsk(tc.want))
		}
		loadByEnter(m)
		if last(asks) != gapAsk(tc.want) {
			t.Errorf("Enter after %s: %+v", tc.name, last(asks))
		}
	}

	// The gap row is the newest stop: placed there when selection mode
	// starts, Enter loads from above; G, which stays on it, from above.
	m, asks := pagingShell(100, 40, gapView(true, nil, gapRecs()[:2]...))
	keys(m, "esc")
	if selKind(m) != store.RowGap || len(*asks) != 0 {
		t.Fatalf("selection mode started on %v, asked %+v", selKind(m), *asks)
	}
	loadByEnter(m)
	if last(asks) != gapAsk(client.FromAbove) {
		t.Errorf("Enter with no move: %+v", last(asks))
	}
	keys(m, "b", "G")
	loadByEnter(m)
	if a := *asks; a[len(a)-2] != gapAsk(client.FromAbove) || last(asks) != gapAsk(client.FromAbove) {
		t.Errorf("G and Enter: %+v", a)
	}

	// b onto it, then Space and PgDn: tall rooms on both sides of the
	// gap, the number of messages on the side the pages start from picked
	// so that a page lands on the gap row (one row a message).
	aheadAsk := loadAsk{room: "g", from: aheadGap, side: client.FromBelow}
	for _, k := range []string{"b", "space", "pgdown"} {
		landed := false
		for i := 40; i < 70 && !landed; i++ {
			nA, nB := i, 40
			if k == "b" {
				nA, nB = 40, i
			}
			v := segView(twoSegs, nil, append(runOf(at(0, 7, 10), nA, "upper"), runOf(at(0, 9, 0), nB, "lower")...))
			m, asks := pagingShell(100, 24, v)
			keys(m, "esc", "g")
			if k == "b" {
				keys(m, "G")
			}
			for range 20 {
				keys(m, k)
				if selKind(m) == store.RowGap {
					landed = true
					break
				}
			}
			if !landed {
				continue
			}
			if last(asks) != aheadAsk {
				t.Errorf("%s onto the gap row asked %+v, want from below", k, last(asks))
			}
			loadByEnter(m)
			if last(asks) != aheadAsk {
				t.Errorf("Enter after %s: %+v", k, last(asks))
			}
		}
		if !landed {
			t.Errorf("%s never landed on the gap row", k)
		}
	}
}

// C12, B14: a room reconnecting, or during another load's wait, still
// gets the ask (the client holds it); at the memory limit the client
// drops it, and a view sent again unchanged does not repeat it, but one
// that changed does.
func TestAheadRoomStates(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	keys(m, "esc", "k")
	if want := []loadAsk{{room: "g", from: gapFrom, side: client.FromBelow}}; !equalAsks(*asks, want) {
		t.Errorf("reconnecting: asks %+v, want %+v", *asks, want)
	}

	// Another load of the room failed with a wait: the ask is the room's
	// to hold (N119).
	m, asks = pagingShell(100, 40, gapView(true, olderLoad(true, 12*time.Second)))
	keys(m, "esc", "k")
	if want := []loadAsk{{room: "g", from: gapFrom, side: client.FromBelow}}; !equalAsks(*asks, want) {
		t.Errorf("during another load's wait: asks %+v, want %+v", *asks, want)
	}

	// At the memory limit: the same view again asks nothing.
	m, asks = pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "k")
	feed(m, serverMsg{0, gapView(true, nil)}, serverMsg{0, gapView(true, nil)})
	if len(*asks) != 1 {
		t.Errorf("an unchanged view asked again: %+v", *asks)
	}
	feed(m, serverMsg{0, live(1)})
	if len(*asks) != 2 {
		t.Errorf("a changed view: %+v", *asks)
	}
}

// loadByEnter is Enter on a gap or older row: the menu, then its `Load
// them` (M4.1e4, B1).
func loadByEnter(m *Shell) {
	keys(m, "enter")
	if m.msgMenu != nil && len(m.msgMenu.rows) > 0 && m.msgMenu.rows[0].act == actLoad {
		keys(m, "enter")
		m.menuEnter = time.Time{}
	}
}
