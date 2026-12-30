package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The paging rows (docs/DESIGN.md §4.4, §6.4; slice M2.4a2).

// gapFrom and gapTo are the gap row's range in gapView: 08:02 – 09:10.
var (
	gapFrom = store.LogID(at(0, 8, 2))
	gapTo   = store.LogID(at(0, 9, 10))
)

// gapRecs are two messages above the gap and two below.
func gapRecs() []rec {
	return []rec{
		{id: at(0, 7, 40), from: "alice", name: "Alice", text: "v0.4.0 tagged"},
		{id: at(0, 8, 0), from: "bob", name: "Bob", text: "building the packages"},
		{id: at(0, 9, 15), from: "bob", name: "Bob", text: "packages are up"},
		{id: at(0, 9, 30), from: "alice", name: "Alice", text: "notes are out too"},
	}
}

// gapView is room g, tracked: the segments [07:00, 08:02) and (09:10,
// 09:45], so a gap row between them and the older row on top; ld is its
// page load. tracked false: a server whose history went (not loadable).
func gapView(tracked bool, ld *client.PageLoad, recs ...rec) client.RoomView {
	if recs == nil {
		recs = gapRecs()
	}
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		if !tracked {
			st.SetTracked("g", false)
		}
	}, recs...)
	v.Load = ld
	return v
}

// The loads of the goldens: the gap row's and the older row's, loading,
// failed, failed with a wait, and held through the server's wait (B8).
func gapLoad(failed bool, wait time.Duration) *client.PageLoad {
	return pageLoad(gapFrom, false, failed, wait)
}

func olderLoad(failed bool, wait time.Duration) *client.PageLoad {
	return pageLoad(0, true, failed, wait)
}

func pageLoad(row store.LogID, older, failed bool, wait time.Duration) *client.PageLoad {
	ld := &client.PageLoad{Row: row, Older: older, Failed: failed}
	if failed {
		ld.Reason, ld.Message = "the server refused a history request", "db down"
	}
	if wait > 0 {
		ld.RetryAt = paneNow.Add(wait)
		if failed {
			ld.Reason, ld.Message, ld.RetryIn = "history delayed by the server", "", wait
		}
	}
	return ld
}

// pagingShell is statesShell with view v, recording the pages it asks for.
func pagingShell(w, h int, v client.RoomView) (*Shell, *[]loadAsk) {
	m := statesShell(Options{}, w, h, v)
	var asks []loadAsk
	m.loadPage = func(i int, a loadAsk) { asks = append(asks, a) }
	return m, &asks
}

// rowText is the local row that holds s, stripped, from its dots on.
func rowText(m *Shell, s string) string {
	l := screenRow(m, s)
	if i := strings.Index(l, "···"); i >= 0 {
		l = l[i:]
	}
	return strings.TrimSpace(l)
}

// selKind is the kind of the selected local row, or -1 for a message.
func selKind(m *Shell) store.RowKind {
	it := m.selItem()
	if it == nil || it.local == nil {
		return -1
	}
	return it.local.kind
}

// TestPagingRowsGolden pins the gap and older rows in each state (B1–B3,
// B8) at the sizes of the other state-row goldens [UX-4].
func TestPagingRowsGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		w, h int
		ld   *client.PageLoad
	}{
		{"gap100", 100, 30, nil},
		{"gap72", 72, 30, nil},
		{"gap44", 44, 30, nil},
		{"gap-loading", 72, 30, gapLoad(false, 0)},
		{"gap-failed", 72, 30, gapLoad(true, 0)},
		{"gap-failed-wait", 72, 30, gapLoad(true, 12*time.Second)},
		{"gap-waiting", 72, 30, gapLoad(false, 12*time.Second)},
		{"older-loading", 72, 30, olderLoad(false, 0)},
		{"older-failed", 72, 30, olderLoad(true, 0)},
		{"older-failed-wait", 72, 30, olderLoad(true, 12*time.Second)},
		{"older-waiting", 44, 30, olderLoad(false, 12*time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, tc.w, tc.h, gapView(true, tc.ld))
			feed(m, dark)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C1–C3, C13, B1–B3, B8, B9: the rows' words in each state. A load that
// is not Failed reads as loading, also one held while the room is not
// live (B9; the client's view: TestPageLoadWaitsForLive), or a page of
// step 7 (B11; TestFillPageShowsAsLoading).
func TestPagingRowTexts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ld        *client.PageLoad
		gap, oldr string
		warn      bool
	}{
		{"idle", nil, "··· not loaded: 08:02 – 09:10 · messages above may be out of date · Enter to load ···",
			"··· earlier messages · scroll up to load ···", false},
		{"gap loading", gapLoad(false, 0), "··· loading 08:02 – 09:10… · messages above may be out of date ···", "", false},
		{"gap failed", gapLoad(true, 0), "··· could not load 08:02 – 09:10: the server refused a history request: db down · Enter to retry ···", "", true},
		{"gap failed wait", gapLoad(true, 12*time.Second), "··· could not load 08:02 – 09:10: history delayed by the server · try again in 12s ···", "", true},
		{"gap waiting", gapLoad(false, 12*time.Second), "··· loading 08:02 – 09:10 in 12s (the server asked to wait) ···", "", false},
		{"older loading", olderLoad(false, 0), "", "··· loading earlier messages… ···", false},
		{"older failed", olderLoad(true, 0), "", "··· could not load earlier messages: the server refused a history request: db down · Enter to retry ···", true},
		{"older failed wait", olderLoad(true, 12*time.Second), "", "··· could not load earlier messages: history delayed by the server · try again in 12s ···", true},
		{"older waiting", olderLoad(false, 12*time.Second), "", "··· loading earlier messages in 12s (the server asked to wait) ···", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, 160, 40, gapView(true, tc.ld))
			for _, want := range []string{tc.gap, tc.oldr} {
				if want == "" {
					continue
				}
				if got := rowText(m, strings.Trim(want, "· ")[:12]); got != want {
					t.Errorf("row %q, want %q", got, want)
				}
			}
			// The failed one in the warning color, as the failure row
			// (B3); the others dim.
			row := screenRowStyled(m, "could not load")
			if got := strings.Contains(row, "\x1b[33m"); got != tc.warn {
				t.Errorf("warning color %v, want %v: %q", got, tc.warn, row)
			}
		})
	}
	// Without history the older row is not available (C3), and so is the
	// gap row (slice M2.4c B4).
	m := statesShell(Options{}, 160, 40, gapView(false, nil))
	if got := rowText(m, "earlier messages"); got != "··· earlier messages · not available ···" {
		t.Errorf("older row without history %q", got)
	}
	if got := rowText(m, "08:02"); got != "··· 08:02 – 09:10 · not available · messages above may be out of date ···" {
		t.Errorf("gap row without history %q", got)
	}
}

// screenRowStyled is the screen's row that holds s, with its styles.
func screenRowStyled(m *Shell, s string) string {
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.Contains(ansi.Strip(l), s) {
			return l
		}
	}
	return ""
}

// C5, S-M11, B3: the reason and message are server text: drawn through
// sanitize, with no control byte, and what follows them still draws.
func TestPagingReasonSanitized(t *testing.T) {
	ld := gapLoad(true, 0)
	ld.Reason, ld.Message = "bad"+hostile.All+"REASON", "db"+hostile.All+"END"
	plain := screen(statesShell(Options{}, 160, 40, gapView(true, gapLoad(true, 0))))
	s := screen(statesShell(Options{}, 160, 40, gapView(true, ld)))
	hostile.Check(t, "gap row", s, hostile.Styles(plain))
	for _, want := range []string{"REASON", "END", "Enter to retry"} {
		if !strings.Contains(ansi.Strip(s), want) {
			t.Errorf("%q not drawn:\n%s", want, ansi.Strip(s))
		}
	}
}

// C4, B3: a failure with a wait counts down on a 1 s tick, only while its
// row is in view; once the wait is over it reads Enter to retry.
func TestPagingWaitCountsDown(t *testing.T) {
	now := paneNow
	m, _ := pagingShell(160, 40, gapView(true, gapLoad(true, 12*time.Second)))
	m.now = func() time.Time { return now }
	m.ticking = true
	if !strings.HasSuffix(rowText(m, "could not load"), "try again in 12s ···") {
		t.Fatalf("row %q", rowText(m, "could not load"))
	}
	// ticked feeds a tick, and reports whether the next was asked for.
	ticked := func() bool {
		feed(m, loadTickMsg{})
		return m.loadTicking
	}
	if !ticked() {
		t.Fatal("no tick while the row is in view")
	}
	now = now.Add(5 * time.Second)
	ticked()
	if !strings.HasSuffix(rowText(m, "could not load"), "try again in 7s ···") {
		t.Errorf("after 5 s: %q", rowText(m, "could not load"))
	}
	now = now.Add(7 * time.Second)
	if ticked() {
		t.Error("a tick after the wait is over")
	}
	if !strings.HasSuffix(rowText(m, "could not load"), "Enter to retry ···") {
		t.Errorf("after the wait: %q", rowText(m, "could not load"))
	}

	// Out of view, no tick: a room with many messages below the gap, at
	// the bottom.
	recs := gapRecs()
	for i := range 40 {
		recs = append(recs, rec{id: at(0, 9, 11) + int64(i)*1000, from: "bob", name: "Bob", text: "more"})
	}
	m, _ = pagingShell(100, 24, gapView(true, gapLoad(true, 12*time.Second), recs...))
	m.ticking = true
	if strings.Contains(plainScreen(m), "could not load") {
		t.Fatal("the gap row is in view")
	}
	if ticked() {
		t.Error("a tick for a row out of view")
	}
}

// C6, B4, V-UX-5: j and k stop on the gap and older rows; moving onto a
// loadable one asks for a page: a gap from below when reached moving up,
// from above otherwise. M2.4a3 B16: the rows are in view, so each move up
// toward one asks ahead for it (ahead, an ask of the load ahead), and a
// page that lands with the older row still in view asks again (B6).
func TestPagingMoveOntoRows(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	ahead := loadAsk{room: "g", from: gapFrom, side: client.FromBelow}
	aheadOlder := loadAsk{room: "g", older: true, side: client.FromBelow}
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("k k selected %v, want the gap row", selKind(m))
	}
	want := []loadAsk{ahead, {room: "g", from: gapFrom, side: client.FromBelow}}
	if !equalAsks(*asks, want) {
		t.Fatalf("asks %+v, want %+v", *asks, want)
	}
	keys(m, "k", "j")
	want = append(want, aheadOlder, loadAsk{room: "g", from: gapFrom, side: client.FromAbove})
	if selKind(m) != store.RowGap || !equalAsks(*asks, want) {
		t.Fatalf("k j: selected %v, asks %+v", selKind(m), *asks)
	}
	keys(m, "k", "k", "k")
	if selKind(m) != store.RowOlder {
		t.Fatalf("selected %v, want the older row", selKind(m))
	}
	want = append(want, aheadOlder, aheadOlder, loadAsk{room: "g", older: true, from: 0, side: client.FromBelow})
	if !equalAsks(*asks, want) {
		t.Fatalf("asks %+v, want %+v", *asks, want)
	}
	// At the top, its page loading: no move, no ask (an idle one asks
	// again, TestPagingScrollUpOnOlderRow).
	feed(m, serverMsg{0, gapView(true, olderLoad(false, 0))})
	keys(m, "k")
	feed(m, serverMsg{0, gapView(true, nil)})
	want = append(want, aheadOlder)
	keys(m, "G", "g")
	want = append(want, loadAsk{room: "g", older: true, side: client.FromBelow})
	if !equalAsks(*asks, want) {
		t.Errorf("g: asks %+v, want %+v", *asks, want)
	}

	// Without history the rows still stop the selection, and nothing
	// loads (C3).
	m, asks = pagingShell(100, 40, gapView(false, nil))
	keys(m, "esc", "k", "k", "enter", "esc", "g", "enter", "esc") // M4.1e4: menus
	if selKind(m) != store.RowOlder || len(*asks) != 0 {
		t.Errorf("without history: selected %v, asks %+v", selKind(m), *asks)
	}
}

func equalAsks(a, b []loadAsk) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// C6, B2, B4: the older row says `scroll up to load`, and does: with it
// selected and idle after a page, an upward move asks again, though the
// selection cannot move. While it loads, or after a failure (Enter to
// retry), it asks nothing (found by the M2.4a2 code review).
func TestPagingScrollUpOnOlderRow(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "g")
	n := len(*asks)
	if n == 0 || !(*asks)[n-1].older {
		t.Fatalf("g asked %+v", *asks)
	}
	// The page came, the row is idle again and still selected.
	feed(m, serverMsg{0, gapView(true, nil)})
	for _, k := range []string{"k", "up", "g", "b"} {
		keys(m, k)
		if len(*asks) != n+1 || !(*asks)[n].older {
			t.Fatalf("%s on the idle older row: %+v", k, (*asks)[n:])
		}
		n++
	}
	feed(m, serverMsg{0, gapView(true, olderLoad(false, 0))})
	keys(m, "k")
	feed(m, serverMsg{0, gapView(true, olderLoad(true, 0))})
	keys(m, "k")
	if len(*asks) != n {
		t.Errorf("k on a loading or failed older row: %+v", (*asks)[n:])
	}
}

// C7, B4: Enter on a selected gap row loads it from the side of the last
// move, from above by default; on the older row, LoadOlder; after a
// failure it tries again. On a message it loads nothing.
func TestPagingEnter(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "enter", "esc") // M4.1e2: the menu
	if len(*asks) != 0 {
		t.Fatalf("Enter on a message asked %+v", *asks)
	}
	// M2.4a3 B16: the first k asks ahead for the gap row in view.
	keys(m, "k", "k")
	loadByEnter(m)
	if got := (*asks)[len(*asks)-1]; got.side != client.FromBelow || len(*asks) != 3 {
		t.Errorf("Enter after k: %+v", *asks)
	}
	keys(m, "k", "j")
	loadByEnter(m)
	if got := (*asks)[len(*asks)-1]; got.side != client.FromAbove || got.from != gapFrom || got.older {
		t.Errorf("Enter after j: %+v", *asks)
	}
	// The gap row failed: Enter tries again.
	feed(m, serverMsg{0, gapView(true, gapLoad(true, 0))})
	n := len(*asks)
	loadByEnter(m)
	if len(*asks) != n+1 {
		t.Errorf("Enter on a failed row asked nothing")
	}
	keys(m, "g")
	loadByEnter(m)
	if got := (*asks)[len(*asks)-1]; !got.older {
		t.Errorf("Enter on the older row: %+v", got)
	}
	// The session takes it: LoadOlder of the oldest segment, LoadGap of
	// the row (a session that is not running drops it).
	m.loadPage = nil
	loadByEnter(m)
}

// C7, B4: where Return sends \n (return_key = "lf", no keyboard
// enhancements), it arrives as ctrl+j: on a selected gap or older row it
// loads as Enter does, and the \n of a \r\n is the same press (found by
// the M2.4a2 code review).
func TestPagingEnterReturnLF(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	m.returnSet = returnLF
	keys(m, "esc", "k", "k")
	n := len(*asks)
	keys(m, "ctrl+j", "ctrl+j") // M4.1e4: the menu, then `Load them`
	m.menuEnter = time.Time{}
	if len(*asks) != n+1 || (*asks)[n].from != gapFrom {
		t.Fatalf("ctrl+j with return lf on the gap row: %+v", (*asks)[n:])
	}
	// A \r\n: one press, which opens the menu and chooses nothing.
	keys(m, "enter", "ctrl+j")
	if len(*asks) != n+1 || m.msgMenu == nil {
		t.Fatalf("\\r\\n asked %d times with the menu %v", len(*asks)-n-1, m.msgMenu != nil)
	}
	keys(m, "enter")
	m.menuEnter = time.Time{}
	if len(*asks) != n+2 {
		t.Errorf("\\r\\n asked %d times, want once", len(*asks)-n-1)
	}
	// Where \n is not Return, ctrl+j loads nothing.
	m.returnSet = returnCR
	keys(m, "ctrl+j")
	if len(*asks) != n+2 {
		t.Errorf("ctrl+j with return cr asked %+v", (*asks)[n+2:])
	}
}

// In selection mode, where Return sends \n (return_key = "lf"), the \n
// that loads the gap row is no \r: a second \n right after it loads it
// again, not dropped as its pair, and it marks no \r (F1). A \n a second
// after an Enter does what it did before the fix (F3): with lf it loads,
// with cr it loads nothing.
func TestCRLFSelectionGapRow(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	m.returnSet = returnLF
	keys(m, "esc", "k", "k")
	n := len(*asks)
	keys(m, "ctrl+j") // M4.1e4: the menu
	if m.msgMenu == nil || m.sawCR || m.justCR {
		t.Fatalf("a lone \\n on the gap row: menu %v, sawCR %v, justCR %v", m.msgMenu != nil, m.sawCR, m.justCR)
	}
	keys(m, "ctrl+j")
	m.menuEnter = time.Time{}
	if len(*asks) != n+1 || m.sawCR || m.justCR {
		t.Fatalf("a lone \\n on the gap row: %d asks, sawCR %v, justCR %v; want 1, unmarked",
			len(*asks)-n, m.sawCR, m.justCR)
	}
	keys(m, "ctrl+j", "ctrl+j")
	m.menuEnter = time.Time{}
	if len(*asks) != n+2 {
		t.Errorf("a \\n right after the remapped \\n: %d asks, want 2", len(*asks)-n)
	}
	keys(m, "enter")
	step(m, time.Second)
	keys(m, "ctrl+j")
	m.menuEnter = time.Time{}
	if len(*asks) != n+3 {
		t.Errorf("lf: Enter, then a \\n a second later: %d asks, want 3", len(*asks)-n)
	}
	m.returnSet = returnCR
	keys(m, "enter")
	step(m, time.Second)
	keys(m, "ctrl+j")
	if len(*asks) != n+3 || m.msgMenu == nil {
		t.Errorf("cr: Enter, then a \\n a second later: %d asks, menu %v; want 3 and the menu",
			len(*asks)-n, m.msgMenu != nil)
	}
}

// C9, V-UX-5, UX-8: a page loaded from below adds its rows under the gap
// row, one from above over it; the selected row stays where it was on
// screen, in a pane full of messages.
func TestPagingNewRowsKeepSelection(t *testing.T) {
	rowOf := func(m *Shell, s string) int {
		for i, l := range strings.Split(plainScreen(m), "\n") {
			if strings.Contains(l, s) {
				return i
			}
		}
		return -1
	}
	// fuller are gapRecs with ten more above the gap, and extra.
	fuller := func(extra rec) []rec {
		var recs []rec
		for i := range 10 {
			recs = append(recs, rec{id: at(0, 7, 1+i), from: "dan", name: "Dan", text: "earlier"})
		}
		return append(append(recs, gapRecs()...), extra)
	}
	view := func(aHi, bLo store.LogID, recs []rec) client.RoomView {
		return stateView(true, func(st *store.Store) {
			st.SetTracked("g", true)
			st.Cover("g", store.LogID(at(0, 7, 0)), aHi)
			st.Cover("g", bLo, store.LogID(at(0, 9, 45)))
		}, recs...)
	}
	start := fuller(rec{id: at(0, 9, 40), from: "bob", name: "Bob", text: "newest"})
	// From below: the segment below grows down from 09:10 to 08:40.
	m, _ := pagingShell(100, 24, view(gapFrom-1, gapTo+1, start))
	keys(m, "esc", "k", "k", "k")
	at0 := rowOf(m, "not loaded")
	if selKind(m) != store.RowGap || at0 < 0 {
		t.Fatalf("the gap row is not selected:\n%s", plainScreen(m))
	}
	more := append(start, rec{id: at(0, 8, 50), from: "carol", name: "Carol", text: "from below"})
	feed(m, serverMsg{0, view(gapFrom-1, store.LogID(at(0, 8, 40)), more)})
	if selKind(m) != store.RowGap || rowOf(m, "not loaded: 08:02 – 08:39") != at0 {
		t.Errorf("from below: selected %v, gap row at %d, was %d:\n%s", selKind(m), rowOf(m, "not loaded"), at0, plainScreen(m))
	}
	if rowOf(m, "from below") <= at0 {
		t.Errorf("from below: the new row is not under the gap row:\n%s", plainScreen(m))
	}
	// From above: the segment above grows up to 08:30.
	m, _ = pagingShell(100, 24, view(gapFrom-1, gapTo+1, start))
	keys(m, "esc", "k", "k", "k", "k", "j")
	at0 = rowOf(m, "not loaded")
	if selKind(m) != store.RowGap || at0 < 0 {
		t.Fatalf("the gap row is not selected:\n%s", plainScreen(m))
	}
	more = append(start, rec{id: at(0, 8, 20), from: "carol", name: "Carol", text: "from above"})
	feed(m, serverMsg{0, view(store.LogID(at(0, 8, 30)), gapTo+1, more)})
	if selKind(m) != store.RowGap || rowOf(m, "not loaded: 08:30 – 09:10") != at0 {
		t.Errorf("from above: selected %v, gap row at %d, was %d:\n%s", selKind(m), rowOf(m, "not loaded"), at0, plainScreen(m))
	}
	if r := rowOf(m, "from above"); r < 0 || r >= at0 {
		t.Errorf("from above: the new row is not over the gap row:\n%s", plainScreen(m))
	}
}

// C14, B10: under help the countdown keeps redrawing, as the pane has not
// moved; switching rooms, or leaving selection mode (back to the newest
// message), ends the tick.
func TestPagingTickStops(t *testing.T) {
	recs := gapRecs()
	for i := range 40 {
		recs = append(recs, rec{id: at(0, 9, 11) + int64(i)*1000, from: "bob", name: "Bob", text: "more"})
	}
	start := func() *Shell {
		m, _ := pagingShell(100, 24, gapView(true, gapLoad(true, 12*time.Second), recs...))
		m.ticking = true
		keys(m, "esc", "g")
		if !strings.Contains(plainScreen(m), "try again in 12s") {
			t.Fatalf("the gap row is not in view:\n%s", plainScreen(m))
		}
		return m
	}
	ticked := func(m *Shell) bool {
		feed(m, loadTickMsg{})
		return m.loadTicking
	}

	m := start()
	keys(m, "?")
	if len(m.stack) == 0 {
		t.Fatal("help is not open")
	}
	step(m, 5*time.Second)
	if !ticked(m) {
		t.Error("no tick under help")
	}
	plainScreen(m) // draws the pane under help
	if got := m.panes[m.cur].loadStamp; got != "7s" {
		t.Errorf("under help the countdown reads %q, want 7s", got)
	}
	keys(m, "esc")
	if !strings.Contains(plainScreen(m), "try again in 7s") {
		t.Errorf("after help:\n%s", plainScreen(m))
	}

	m = start()
	keys(m, "ctrl+n")
	if m.cur.id == "g" {
		t.Fatal("ctrl+n did not switch rooms")
	}
	if ticked(m) {
		t.Error("a tick after switching rooms")
	}

	m = start()
	keys(m, "esc")
	if m.selecting() {
		t.Fatal("still in selection mode")
	}
	if ticked(m) {
		t.Error("a tick after leaving selection mode")
	}
}

// B4: a key that places a missing selection (selection mode entered while
// the pane had no size) on a loadable row has moved onto it, and asks for
// its page: here the gap row is the newest stop, so j, G and Space, which
// cannot move past it, still ask (found by the M2.4a2 re-check: the keys
// read where the selection was after placing it). The selection placed
// when selection mode starts loads from above, also on Space (M2.4a3 B13).
func TestPagingPlacedSelectionAsks(t *testing.T) {
	for _, tc := range []struct {
		k    string
		side client.Side
	}{{"j", client.FromAbove}, {"G", client.FromAbove}, {"space", client.FromAbove}} {
		k := tc.k
		m, asks := pagingShell(0, 0, gapView(true, nil, gapRecs()[:2]...))
		keys(m, "esc")
		if m.pv.hasSel {
			t.Fatalf("%s: a selection before the key", k)
		}
		keys(m, k)
		want := []loadAsk{{room: "g", from: gapFrom, side: tc.side}}
		if selKind(m) != store.RowGap || !equalAsks(*asks, want) {
			t.Errorf("%s: selected %v, asks %+v, want the gap row and %+v", k, selKind(m), *asks, want)
		}
	}
}

// B3: a failure's reason and message are each cut at 200 runes, with the
// ellipsis, as a failed post's message is: a page's validation error may
// quote a hostile page at any length (found by the M2.4a2 code review).
func TestPagingReasonCut(t *testing.T) {
	m, _ := pagingShell(100, 40, gapView(true, nil))
	ell := m.glyphs().ell
	for _, tc := range []struct{ name, reason, msg, want string }{
		{"reason", strings.Repeat("r", 300), "db down", strings.Repeat("r", 199) + ell + ": db down"},
		{"message", "refused", strings.Repeat("m", 300), "refused: " + strings.Repeat("m", 199) + ell},
		{"at 200", strings.Repeat("r", 200), "", strings.Repeat("r", 200)},
	} {
		ld := gapLoad(true, 0)
		ld.Reason, ld.Message = tc.reason, tc.msg
		got := m.loadText(&localRow{kind: store.RowGap, from: gapFrom, load: true, page: ld}, "")
		if want := "could not load earlier messages: " + tc.want + m.glyphs().sep + "Enter to retry"; got != want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, want)
		}
	}
}

// A room whose last recovery failed loads no page until a retry brings it
// back: its gap and older rows ask nothing and say they cannot load, never
// `loading…` (the client would hold the ask, and after a recovery too large
// to retry, forever).
func TestPagingFailedRoomAsksNothing(t *testing.T) {
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, gapRecs()...)
	m, asks := pagingShell(100, 24, v)
	keys(m, "esc", "g", "enter", "k", "j", "j", "enter")
	if len(*asks) != 0 {
		t.Errorf("a failed room asked %+v", *asks)
	}
	if s := rowText(m, "earlier messages"); !strings.Contains(s, "not available") {
		t.Errorf("older row: %q", s)
	}
	if s := rowText(m, "not loaded"); strings.Contains(s, "Enter to load") {
		t.Errorf("gap row: %q", s)
	}
}

// C9 in a pane its rows don't fill: the selected gap row stays on its
// screen row when a page from above makes the rows fill the pane (the
// rows sit at the pane's bottom, and a top past the last one is clamped
// to it, so the blank lines above them need no offset of their own).
func TestPagingNewRowsKeepSelectionShortPane(t *testing.T) {
	rowOf := func(m *Shell, s string) int {
		for i, l := range strings.Split(plainScreen(m), "\n") {
			if strings.Contains(l, s) {
				return i
			}
		}
		return -1
	}
	view := func(aHi store.LogID, recs []rec) client.RoomView {
		return stateView(true, func(st *store.Store) {
			st.SetTracked("g", true)
			st.Cover("g", store.LogID(at(0, 7, 0)), aHi)
			st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		}, recs...)
	}
	m, _ := pagingShell(100, 40, view(gapFrom-1, gapRecs()))
	keys(m, "esc", "k", "k")
	at0 := rowOf(m, "not loaded")
	if selKind(m) != store.RowGap || at0 < 0 {
		t.Fatalf("the gap row is not selected:\n%s", plainScreen(m))
	}
	more := gapRecs()
	for i := range 40 {
		more = append(more, rec{id: at(0, 8, 10) + int64(i)*1000, from: "carol", name: "Carol", text: "from above"})
	}
	feed(m, serverMsg{0, view(store.LogID(at(0, 8, 30)), more)})
	if got := rowOf(m, "not loaded"); selKind(m) != store.RowGap || got != at0 {
		t.Errorf("selected %v, gap row at %d, was %d:\n%s", selKind(m), got, at0, plainScreen(m))
	}
}

// A failed room's rows that kept an earlier load's failure, or a wait,
// from before the recovery failed: drawn as rows that cannot load, not in
// the warning color, and with no countdown ticking for them.
func TestPagingFailedRoomIgnoresKeptLoad(t *testing.T) {
	failed := func(ld *client.PageLoad) client.RoomView {
		v := stateView(true, func(st *store.Store) {
			st.SetTracked("g", true)
			st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
			st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
			st.SetFailed("g", true)
		}, gapRecs()...)
		v.Load = ld
		return v
	}
	plain := statesShell(Options{}, 100, 40, failed(nil))
	for _, tc := range []struct {
		name string
		ld   *client.PageLoad
		row  string
	}{
		{"gap failed", gapLoad(true, 0), "not loaded"},
		{"gap waiting", gapLoad(true, time.Minute), "not loaded"},
		{"older failed", olderLoad(true, 0), "earlier messages"},
		{"older held", olderLoad(false, time.Minute), "earlier messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(Options{}, 100, 40, failed(tc.ld))
			if got, want := screenRowStyled(m, tc.row), screenRowStyled(plain, tc.row); got != want {
				t.Errorf("row drawn\n %q\nwant\n %q", got, want)
			}
			if m.waitInView() {
				t.Error("a countdown ticks for a row that shows none")
			}
		})
	}
}

// C15, V-P-5, decision 3: a pane that opens on a capped room's gap asks
// for nothing, also as new views come, until a move or Enter.
func TestPagingOpenAsksNothing(t *testing.T) {
	m, asks := pagingShell(100, 40, gapView(true, nil))
	feed(m, serverMsg{0, gapView(true, nil, append(gapRecs(), rec{id: at(0, 9, 44), from: "bob", name: "Bob", text: "live"})...)})
	keys(m, "esc")
	feed(m, serverMsg{0, gapView(true, nil)})
	if len(*asks) != 0 {
		t.Fatalf("asked %+v before a move", *asks)
	}
	// M2.4a3 B16: the first k asks ahead for the gap row in view.
	keys(m, "k", "k")
	if len(*asks) != 2 {
		t.Errorf("asks after moving onto the gap row: %+v", *asks)
	}
}
