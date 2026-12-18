package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// The tap's target is the row under the finger at the press: a row that
// moved into the cell before the release is not acted on (fix/tap-moved-row).

// A message arrives in the room followed at the bottom between the press
// and the release: the pane moves up a row, and the cell of the press now
// holds another message. The release selects nothing and leaves the mode,
// in every width.
func TestMouseTapRowMovedUnderPress(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 30)
		x, y, ok := paneCell(m, "No rollback")
		if !ok {
			t.Fatalf("%d: no row holds %q:\n%s", w, "No rollback", plainScreen(m))
		}
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, viewOf(append(sampleRecs(),
			rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"},
			rec{id: at(0, 9, 52), from: "dave", name: "Dave", text: "and another"})...)})
		if _, y2, _ := paneCell(m, "No rollback"); y2 == y {
			t.Fatalf("%d: the row did not move; the test does not reach the case:\n%s", w, plainScreen(m))
		}
		bar := statusBar(m)
		cmd := feed(m, tapAt(x, y)[1])
		if m.top() != modeInput || m.pv.hasSel || cmd != nil || statusBar(m) != bar {
			t.Errorf("%d: top %v, selected %q, cmd %v, status bar %q: the release acted on the row now in the cell", w, m.top(), selText(m), cmd != nil, statusBar(m))
		}
	}
}

// The same with a view that changes nothing on screen between the press
// and the release: the row under the finger is the one pressed, so the
// tap selects it, as with no view between them.
func TestMouseTapRowStillUnderPress(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 30)
		x, y, ok := paneCell(m, "No rollback")
		if !ok {
			t.Fatalf("%d: no row holds %q:\n%s", w, "No rollback", plainScreen(m))
		}
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, viewOf(sampleRecs()...)})
		feed(m, tapAt(x, y)[1])
		if m.top() != modeSelection || selText(m) != "No rollback needed, it's fine." {
			t.Errorf("%d: top %v, selected %q", w, m.top(), selText(m))
		}
	}
}

// A room listed between the press and the release moves the sidebar's
// rows down: the cell of the press on #general now holds #aardvark, and
// the release switches nowhere.
func TestMouseTapSideRowMovedUnderPress(t *testing.T) {
	for _, w := range []int{100, 72} {
		m := mouseShell(Options{}, w, 30)
		x, y, ok := sideCell(m, "#general")
		if !ok {
			t.Fatalf("%d: no sidebar row holds #general:\n%s", w, plainScreen(m))
		}
		// The room in view is the user's choice: until it is, a room that
		// sorts first takes the view (docs/DESIGN.md §8.4) with no tap.
		m.goTo(m.cur)
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "a", Title: "aardvark"}, {ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
		if _, y2, _ := sideCell(m, "#general"); y2 == y {
			t.Fatalf("%d: #general did not move; the test does not reach the case:\n%s", w, plainScreen(m))
		}
		feed(m, tapAt(x, y)[1])
		if m.cur.id != "g" || m.top() != modeInput || m.inRooms() {
			t.Errorf("%d: room %q, top %v, rooms %v: the release acted on the row now in the cell", w, m.cur.id, m.top(), m.inRooms())
		}
	}
}

// releaseAfter presses cell x, y of m, feeds between, checks that the cell
// now holds s (else the test does not reach the case), and releases there:
// the release's command and whether the status bar stayed as it was.
func releaseAfter(t *testing.T, m *Shell, x, y int, s string, pane bool, between ...tea.Msg) (cmd tea.Cmd, barKept bool) {
	t.Helper()
	cell := paneCell
	if !pane {
		cell = sideCell
	}
	if _, y0, ok := cell(m, s); ok && y0 == y {
		t.Fatalf("%d: %q is in the cell before the press; the test does not reach the case:\n%s", m.width, s, plainScreen(m))
	}
	feed(m, tapAt(x, y)[0])
	feed(m, between...)
	if _, y1, ok := cell(m, s); !ok || y1 != y {
		t.Fatalf("%d: %q did not move into the cell; the test does not reach the case:\n%s", m.width, s, plainScreen(m))
	}
	bar := statusBar(m)
	cmd = feed(m, tapAt(x, y)[1])
	return cmd, statusBar(m) == bar
}

// C3, F2: a gap row or the older row that moves into the cell of the press
// (two messages arrive in the room followed at the bottom) asks for no page
// at the release, selects nothing and leaves the mode and the status bar.
func TestMouseTapLoadRowMovedUnderPress(t *testing.T) {
	more := append(gapRecs(),
		rec{id: at(0, 9, 40), from: "carol", name: "Carol", text: "one more"},
		rec{id: at(0, 9, 42), from: "dave", name: "Dave", text: "and another"})
	for _, w := range []int{100, 72, 44} {
		for _, row := range []string{"not loaded", "earlier messages"} {
			probe, _ := pagingShell(w, 40, gapView(true, nil, more...))
			x, y, ok := paneCell(probe, row)
			if !ok {
				t.Fatalf("%d: no row holds %q:\n%s", w, row, plainScreen(probe))
			}
			m, asks := pagingShell(w, 40, gapView(true, nil))
			*asks = nil
			cmd, kept := releaseAfter(t, m, x, y, row, true, serverMsg{0, gapView(true, nil, more...)})
			if len(*asks) != 0 || m.top() != modeInput || m.pv.hasSel || cmd != nil || !kept {
				t.Errorf("%d, %s: asks %+v, top %v, selected %v, cmd %v, status bar %q", w, row, *asks, m.top(), selKind(m), cmd != nil, statusBar(m))
			}
		}
	}
}

// C2, F2: the newer row that comes into the bottom row while the finger is
// down there (the pane scrolled up, two messages arrive) is not acted on:
// the selection stays where it was, and the pane is not moved to the
// newest message as G would.
func TestMouseTapNewerRowMovedUnderPress(t *testing.T) {
	newer := serverMsg{0, viewOf(append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"},
		rec{id: at(0, 9, 52), from: "dave", name: "Dave", text: "and another"})...)}
	for _, w := range []int{100, 72, 44} {
		probe := mouseShell(Options{}, w, 24)
		keys(probe, "esc", "g")
		feed(probe, newer)
		x, y, ok := paneCell(probe, "newer messages")
		if !ok {
			t.Fatalf("%d: no newer row:\n%s", w, plainScreen(probe))
		}
		m := mouseShell(Options{}, w, 24)
		keys(m, "esc", "g")
		sel := m.pv.sel
		cmd, kept := releaseAfter(t, m, x, y, "newer messages", true, newer)
		if m.top() != modeSelection || m.pv.sel != sel || cmd != nil || !kept {
			t.Errorf("%d: top %v, selected %q, cmd %v, status bar %q", w, m.top(), selText(m), cmd != nil, statusBar(m))
		}
	}
}

// C3, F2: a server heading that moves into the cell of the press (a listing
// drops #ops above it) does not take the cursor at the release.
func TestMouseTapHeadingMovedUnderPress(t *testing.T) {
	for _, w := range []int{100, 72} {
		m := mouseShell(Options{}, w, 30)
		m.goTo(m.cur) // the room in view stays (docs/DESIGN.md §8.4)
		_, y, ok := sideCell(m, "example:8443")
		if !ok {
			t.Fatalf("%d: no heading:\n%s", w, plainScreen(m))
		}
		cmd, kept := releaseAfter(t, m, 0, y-1, "example:8443", false,
			serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
		if m.inRooms() || m.cursorHead || m.top() != modeInput || cmd != nil || !kept {
			t.Errorf("%d: top %v, rooms %v, on a heading %v, cmd %v", w, m.top(), m.inRooms(), m.cursorHead, cmd != nil)
		}
	}
}

// olderViewOf is olderView for room id, its messages a minute later each
// (log IDs are unique on a server): the same rows, the older row on top.
func olderViewOf(id string) client.RoomView {
	st := store.New(store.Config{History: true})
	st.SetTracked(id, true)
	st.Cover(id, store.LogID(at(0, 9, 0)), store.LogID(at(0, 9, 45)))
	for _, r := range gapRecs()[2:] {
		r.id, r.room = r.id+60_000, id
		st.ApplyMessage([]byte(r.json()))
	}
	return roomViewOf(st, id, "ada")
}

// F2: a pane row of another room is not the row pressed, even with the same
// key and part. Found by the code review: every room's older row is keyed
// before its first message, so when a room listed between the press and
// the release takes the view (docs/DESIGN.md §8.4) with its older row in
// the cell, the release would ask that room for a page.
func TestMouseTapRowOfAnotherRoom(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m, asks := pagingShell(w, 40, olderView())
		x, y, ok := paneCell(m, "earlier messages")
		if !ok {
			t.Fatalf("%d: no older row:\n%s", w, plainScreen(m))
		}
		*asks = nil
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "a", Title: "aardvark"}, {ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
		feed(m, serverMsg{0, olderViewOf("a")})
		if _, y1, _ := paneCell(m, "earlier messages"); m.cur.id != "a" || y1 != y {
			t.Fatalf("%d: room %q, older row at %d, want %d; the test does not reach the case:\n%s", w, m.cur.id, y1, y, plainScreen(m))
		}
		cmd := feed(m, tapAt(x, y)[1])
		if len(*asks) != 0 || m.pv.hasSel || cmd != nil {
			t.Errorf("%d: asks %+v, selected %v: the release acted on another room's row", w, *asks, selKind(m))
		}
	}
}

// inRoom is recs in room id, each a minute later (log IDs are unique on a
// server).
func inRoom(id string, recs []rec) client.RoomView {
	st := store.New(store.Config{History: true})
	for _, r := range recs {
		r.id, r.room = r.id+60_000, id
		st.ApplyMessage([]byte(r.json()))
	}
	return roomViewOf(st, id, "ada")
}

// F2: the newer row of another room is not the row pressed either. Found
// by the re-check of the fixes: every room's newer row is the same target,
// so when a room listed between the press and the release takes the view,
// opened at its unread messages with two more arriving below, the release
// would act as G in that room.
func TestMouseTapNewerRowOfAnotherRoom(t *testing.T) {
	more := append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"},
		rec{id: at(0, 9, 52), from: "dave", name: "Dave", text: "and another"})
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 24)
		keys(m, "esc", "g")
		feed(m, serverMsg{0, viewOf(more...)})
		x, y, ok := paneCell(m, "newer messages")
		if !ok {
			t.Fatalf("%d: no newer row:\n%s", w, plainScreen(m))
		}
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "a", Title: "aardvark"}, {ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
		feed(m, serverMsg{0, inRoom("a", sampleRecs())})
		feed(m, serverMsg{0, client.Unread{RoomID: "a", R: store.LogID(at(-1, 17, 42) + 60_000), Count: 8}})
		feed(m, serverMsg{0, inRoom("a", more)})
		if _, y1, _ := paneCell(m, "newer messages"); m.cur.id != "a" || y1 != y {
			t.Fatalf("%d: room %q, newer row at %d, want %d; the test does not reach the case:\n%s", w, m.cur.id, y1, y, plainScreen(m))
		}
		sel, screen, bar := m.pv.sel, plainScreen(m), statusBar(m)
		cmd := feed(m, tapAt(x, y)[1])
		if m.top() != modeSelection || m.pv.sel != sel || plainScreen(m) != screen || cmd != nil || statusBar(m) != bar {
			t.Errorf("%d: top %v, selected %q, cmd %v, status bar %q: the release acted on another room's newer row:\n%s", w, m.top(), selText(m), cmd != nil, statusBar(m), plainScreen(m))
		}
	}
}

// F3: a listing that changes sidebar rows away from the cell of the press
// (a room added below #ops) leaves #ops in that cell: the release switches
// there, as with no listing between the press and the release.
func TestMouseTapSideRowStillUnderPress(t *testing.T) {
	for _, w := range []int{100, 72} {
		m := mouseShell(Options{}, w, 30)
		m.goTo(m.cur) // the room in view stays (docs/DESIGN.md §8.4)
		x, y, ok := sideCell(m, "#ops")
		if !ok {
			t.Fatalf("%d: no sidebar row holds #ops:\n%s", w, plainScreen(m))
		}
		before := plainScreen(m)
		feed(m, tapAt(x, y)[0])
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}, {ID: "z", Title: "zebra"}}}})
		if _, y1, ok := sideCell(m, "#zebra"); !ok || plainScreen(m) == before {
			t.Fatalf("%d: #zebra not listed (row %d); the test does not reach the case:\n%s", w, y1, plainScreen(m))
		}
		if _, y1, _ := sideCell(m, "#ops"); y1 != y {
			t.Fatalf("%d: #ops moved to %d from %d; the test does not reach the case:\n%s", w, y1, y, plainScreen(m))
		}
		feed(m, tapAt(x, y)[1])
		if m.cur.id != "o" || m.top() != modeInput {
			t.Errorf("%d: room %q, top %v: the release did not switch to the room still in the cell", w, m.cur.id, m.top())
		}
	}
}

// F3: a message that arrives in the room followed at the bottom moves the
// pane up one row, and the cell of the press, on a body row of Alice's
// three-row message, now holds the next body row of the same message: the
// same item and part, so the release selects it.
func TestMouseTapSameMessageMovedUnderPress(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 30)
		x, y, ok := paneCell(m, "the sidebar lists threads")
		if !ok {
			t.Fatalf("%d: no row holds %q:\n%s", w, "the sidebar lists threads", plainScreen(m))
		}
		releaseAfter(t, m, x, y, "opens the switcher", true, serverMsg{0, viewOf(append(sampleRecs(),
			rec{id: at(0, 9, 45), from: "mallory2", name: "~server", text: "back"})...)})
		if m.top() != modeSelection || !strings.HasPrefix(selText(m), "Two things in the release notes") {
			t.Errorf("%d: top %v, selected %q: the release did not select the message still in the cell", w, m.top(), selText(m))
		}
	}
}
