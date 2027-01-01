package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
)

// newerCame brings n messages of one line after those of recs.
func newerCame(m *Shell, recs []rec, n int) {
	all := slices.Clone(recs)
	for range n {
		all = append(all, rec{id: all[len(all)-1].id + 60_000, from: "carol", text: "one more"})
	}
	feed(m, serverMsg{0, viewOf(all...)})
}

// firstUnread puts the "new messages" divider above the first of recs.
func firstUnread(m *Shell, recs []rec) {
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: 0, Count: len(recs)}})
}

// selAbove fails unless the selected row has its mark in view while the newer
// row shows, and the newer row covers none of the selected message (selClear).
func selAbove(t *testing.T, m *Shell, name string) {
	t.Helper()
	if s := plainScreen(m); !strings.Contains(s, "newer message") {
		t.Fatalf("%s: no newer row:\n%s", name, s)
	}
	pageSel(t, m, name)
	selClear(t, m, name)
}

// selClear fails where the newer row, on the pane's last row, covers a row of
// a selected message that fits above it. A page's view may end inside the
// message it selects.
func selClear(t *testing.T, m *Shell, name string) {
	t.Helper()
	a, b, top, n := selRows(t, m)
	if pg := m.pv.paged; pg.ok && pg.sel == m.pv.sel {
		return
	}
	if b-a+1 < n && b >= top+n-1 {
		t.Errorf("%s: selected rows %d–%d, the newer row on %d:\n%s", name, a, b, top+n-1, plainScreen(m))
	}
}

// A message that j selects, at the end of the rows laid out for the view
// before it, stands above the newer row at once, not at the next update.
func TestNewerRowLeavesTheSelectedRow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n       int
		heights []int
		upload  bool // a running one under the first message
		want    []string
	}{
		{"a message of one line", 4, []int{7, 1, 2, 7, 2, 1, 3}, false, nil},
		{"a message as tall as the pane less its header", 6, []int{10, 4, 7, 9, 6, 2, 2}, false, []string{"m1-1", "m1-2", "m1-3", "m1-4"}},
		{"a running upload's row", 4, []int{9, 1, 9, 10, 1, 5, 6}, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, tc.n, tc.heights...)
			if tc.upload {
				m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
				feed(m, writes(pageUpload(5, recs[0].id)))
				pass(m, time.Second)
			}
			newerCame(m, recs, 3)
			keys(m, "j")
			selAbove(t, m, "j")
			if got := m.selItem(); got.uploadGoes() != tc.upload {
				t.Fatalf("j selects the wrong row:\n%s", plainScreen(m))
			}
			if got := pageTexts(m); tc.want != nil && !slices.Equal(got, tc.want) {
				t.Errorf("j shows %v, want the whole message, %v:\n%s", got, tc.want, plainScreen(m))
			}
			before := plainScreen(m)
			m.settle()
			if got := plainScreen(m); got != before {
				t.Errorf("the next update moves the view:\n%s\nthen\n%s", before, got)
			}
		})
	}
}

// In 400 random rooms, half with a "new messages" divider above the first
// message, and panes of 4 rows or more, after each of 30 keys (j, k, g, Space,
// b) a selected row is in view while newer messages are counted (but in a
// page's view that no message has a row in, markless), and the next update
// moves nothing; also where more come between the keys, and so reach a page's
// view (settle's branch for one meets no window's end: see the comment there).
// No room has an upload's row.
func TestNewerRowLeavesTheSelectedRowProperty(t *testing.T) {
	for _, tc := range []struct {
		name    string
		between bool // messages come between the keys too
	}{
		{"newer messages before the keys", false},
		{"and between them", true},
	} {
		t.Run(tc.name, func(t *testing.T) { newerRowWalk(t, tc.between) })
	}
}

// markless reports a page's view, which settle leaves in place, with no row of
// a message above the newer row: in a pane of 4 rows, what stands above the
// room's first message fills it.
func markless(m *Shell) bool {
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	pg := m.pv.paged
	return pg.ok && pg.sel == m.pv.sel && m.pageSel(c, m.items(), m.paneTop(c, n), n) < 0
}

func newerRowWalk(t *testing.T, between bool) {
	r := rand.New(rand.NewPCG(3, 4))
	checked := 0
	for i := range 400 {
		h := 6 + r.IntN(14)
		heights := make([]int, 4+r.IntN(8))
		for k := range heights {
			heights[k] = 1 + r.IntN(1+r.IntN(2*h))
		}
		recs, _ := pageRoom(heights)
		m := paneShell(Options{}, 72, h, recs...)
		if _, n := m.paneSize(); n < 4 {
			continue
		}
		if i%2 == 1 {
			firstUnread(m, recs)
		}
		keys(m, "esc", "g")
		came := 1 + r.IntN(4)
		newerCame(m, recs, came)
		var pressed []string
		for range 30 {
			if between && r.IntN(6) == 0 {
				came++
				newerCame(m, recs, came)
				pressed = append(pressed, "a message")
			} else {
				key := []string{"j", "j", "j", "j", "k", "space", "b", "g"}[r.IntN(8)]
				pressed = append(pressed, key)
				keys(m, key)
			}
			s := plainScreen(m)
			if !strings.Contains(s, "newer message") {
				continue
			}
			checked++
			if !strings.Contains(s, "▶") && !markless(m) {
				t.Fatalf("room %d, height %d, messages of %v lines, %v: no ▶ in view:\n%s", i, h, heights, pressed, s)
			}
			if selClear(t, m, "walk"); t.Failed() {
				t.Fatalf("room %d, height %d, messages of %v lines, %v", i, h, heights, pressed)
			}
			m.settle()
			if got := plainScreen(m); got != s {
				t.Fatalf("room %d, height %d, messages of %v lines, %v: the next update moves the view:\n%s\nthen\n%s", i, h, heights, pressed, s, got)
			}
		}
	}
	if checked < 1000 {
		t.Errorf("only %d views with a newer row", checked)
	}
}

// The room's oldest message has the day's separator above it. Where the two
// fill the pane, the view leaves the separator, so that the newer row does not
// cover the message's last line, and stays there.
func TestNewerRowLeavesTheOldestMessage(t *testing.T) {
	m, recs, _ := pagePane(t, 6, 4, 2, 2)
	newerCame(m, recs, 3)
	selAbove(t, m, "arrival")
	want := []string{"m0-1", "m0-2", "m0-3", "m0-4"}
	if got := pageTexts(m); !slices.Equal(got, want) {
		t.Errorf("the pane shows %v, want %v:\n%s", got, want, plainScreen(m))
	}
	before := plainScreen(m)
	m.settle()
	if got := plainScreen(m); got != before {
		t.Errorf("the next update moves the view:\n%s\nthen\n%s", before, got)
	}
}

// What stands above the room's first message (the day, a blank row and the "new
// messages" divider) scrolls off, as many rows as it takes, where the message
// then fits above the newer row, or has no mark in view otherwise; not where a
// message that does not fit has one, nor before newer messages come.
func TestNewerRowLeavesTheFirstUnread(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rows, lines int // of the pane, and of the message under its header
		sep         int // the rows above the message in view, before and
		after       int // after the newer messages come
	}{
		{"all of it", 7, 5, 3, 0},
		{"one row above it stays", 7, 4, 3, 1},
		{"a pane of 4 rows", 4, 1, 2, 1},
		{"fills the pane with the rows above it", 7, 3, 3, 2},
		{"as tall as a pane of 4 rows", 4, 3, 2, 1},
		{"as tall as the pane", 7, 6, 3, 3},
		{"taller", 7, 9, 3, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, tc.rows, tc.lines, 2, 2, 2)
			keys(m, "i")
			firstUnread(m, recs)
			keys(m, "esc", "g")
			above := func() int {
				a, _, top, _ := selRows(t, m)
				return a - top
			}
			if got := above(); got != tc.sep || !strings.Contains(plainScreen(m), "new messages") {
				t.Fatalf("%d rows above the message, want %d with the divider:\n%s", got, tc.sep, plainScreen(m))
			}
			newerCame(m, recs, 2)
			for _, key := range []string{"arrival", "j", "k", "g"} {
				if key != "arrival" {
					keys(m, key)
				}
				if key == "j" {
					continue
				}
				selAbove(t, m, key)
				if got := above(); (key == "arrival" || tc.lines+2 <= tc.rows) && got != tc.after {
					t.Errorf("%s: %d rows above the message, want %d:\n%s", key, got, tc.after, plainScreen(m))
				}
				before := plainScreen(m)
				m.settle()
				if got := plainScreen(m); got != before {
					t.Errorf("%s: the next update moves the view:\n%s\nthen\n%s", key, before, got)
				}
			}
		})
	}
}

// The same where the message is the room's only one, and the pane followed the
// newest rows until the newer messages came.
func TestNewerRowLeavesTheOnlyUnread(t *testing.T) {
	for lines := 1; lines <= 5; lines++ {
		m, recs, _ := pagePane(t, 7, lines)
		keys(m, "i")
		firstUnread(m, recs)
		keys(m, "esc")
		newerCame(m, recs, 7)
		selAbove(t, m, "arrival")
		if a, b, top, n := selRows(t, m); a != 3 || top != max(b-n+2, 0) {
			t.Errorf("%d lines: the message on rows %d–%d, the view from %d:\n%s", lines, a, b, top, plainScreen(m))
		}
		before := plainScreen(m)
		m.settle()
		if got := plainScreen(m); got != before {
			t.Errorf("%d lines: the next update moves the view:\n%s\nthen\n%s", lines, before, got)
		}
	}
}

// A message as tall as the pane, or taller, that j selects at the end of the
// rows laid out starts at the pane's top, and the newer row covers its last
// row: nothing moves it, then or later.
func TestNewerRowOverAMessageAsTallAsThePane(t *testing.T) {
	const n = 6
	for _, tc := range []struct {
		name  string
		lines int // of the second message, under its header
	}{
		{"as tall as the pane", n - 1},
		{"taller", n + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, n, 12, tc.lines, 6, 2, 7, 2, 2)
			newerCame(m, recs, 3)
			keys(m, "j")
			selAbove(t, m, "j")
			want := []string{"m1-1", "m1-2", "m1-3", "m1-4"}
			if got := pageTexts(m); !slices.Equal(got, want) {
				t.Fatalf("j shows %v, want the header and %v:\n%s", got, want, plainScreen(m))
			}
			before := plainScreen(m)
			m.settle()
			if got := plainScreen(m); got != before {
				t.Errorf("the next update moves the view:\n%s\nthen\n%s", before, got)
			}
		})
	}
}

// The header that an unfold holds in place keeps its row while newer messages
// come, in a room that goes on past the laid-out rows. Such a view cannot end
// where those rows do: it has not moved, and viewLayout's window holds a page
// below it (covers).
func TestNewerRowLeavesAHeldUnfold(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("line\n", 40), "\n")
	recs := []rec{
		{id: at(0, 8, 0), from: "bob", text: "first"},
		{id: at(0, 8, 1), from: "alice", name: "Alice", text: long},
	}
	for i := range 200 {
		recs = append(recs, rec{id: at(0, 8, 2) + int64(i)*60_000, from: "bob", text: "later"})
	}
	m := paneShell(Options{}, 72, 24, recs...)
	keys(m, "esc", "g", "j", "enter", "1")
	row := paneRow(m, "Alice")
	if row < 0 || !m.foldBack.ok {
		t.Fatalf("not unfolded with its header in view:\n%s", plainScreen(m))
	}
	newerCame(m, recs, 3)
	selAbove(t, m, "arrival")
	_, n := m.paneSize()
	if c := m.lay; c.end >= len(m.items()) || m.paneTop(c, n) >= len(c.rows)-n {
		t.Fatalf("the window ends at item %d of %d, the view at row %d of %d", c.end, len(m.items()), m.paneTop(c, n)+n, len(c.rows))
	}
	before := plainScreen(m)
	m.settle()
	if got := plainScreen(m); got != before || paneRow(m, "Alice") != row || !m.foldBack.ok {
		t.Errorf("the held header moved from row %d:\n%s\nthen\n%s", row, before, got)
	}
}

// The room's first message, held after an unfold, keeps its header's row where
// it and the day's separator just fill the pane: the separator counts there
// (settle), whether the newer messages come after the unfold or before it.
func TestNewerRowLeavesAHeldFirstMessage(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "alice", name: "Alice", text: strings.TrimSuffix(strings.Repeat("line\n", 40), "\n")}}
	for i := range 40 {
		recs = append(recs, rec{id: at(0, 9, i), from: "bob", text: "later"})
	}
	for _, before := range []bool{false, true} {
		t.Run(map[bool]string{false: "messages after the unfold", true: "messages before it"}[before], func(t *testing.T) {
			m := paneShell(Options{}, 72, 45, recs...)
			keys(m, "esc", "g")
			if before {
				newerCame(m, recs, 3)
			}
			row := paneRow(m, "Alice")
			keys(m, "enter", "1")
			if !before {
				newerCame(m, recs, 3)
			}
			screen := plainScreen(m)
			a, b, top, n := selRows(t, m)
			if !m.foldBack.ok || b-a+1 != n-1 || !strings.Contains(screen, "newer message") {
				t.Fatalf("not held, one row short of the pane, with a newer row (rows %d–%d of %d):\n%s", a, b, n, screen)
			}
			if got := paneRow(m, "Alice"); got != row || top != a-1 {
				t.Errorf("the held header moved from row %d to %d:\n%s", row, got, screen)
			}
			m.settle()
			if got := plainScreen(m); got != screen {
				t.Errorf("the next update moves the view:\n%s\nthen\n%s", screen, got)
			}
		})
	}
}

// The room's first message, moved up by the newer row, stays there when another
// message's preview answers, which holds the selected one's header in place.
func TestNewerRowFirstMessageHeldByAPreview(t *testing.T) {
	recs := []rec{picRec(0, "m0-1\nm0-2\nm0-3\nm0-4\nm0-5"), picRec(1, "second", pics("a")...)}
	for i := range 10 {
		recs = append(recs, picRec(2+i, "later"))
	}
	for _, divider := range []bool{false, true} {
		t.Run(map[bool]string{false: "under the day", true: "under the divider"}[divider], func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 10, recs...)
			if _, n := m.paneSize(); n != 7 {
				t.Fatalf("a pane of %d rows, want 7", n)
			}
			if divider {
				firstUnread(m, recs)
			}
			keys(m, "esc", "g", "j", "p", "g")
			newerCame(m, recs, 3)
			selAbove(t, m, "arrival")
			before := plainScreen(m)
			if a, _, top, _ := selRows(t, m); a != top || a != 1+2*b2i(divider) {
				t.Fatalf("the header is on row %d, the view from %d:\n%s", a, top, before)
			}
			picFail(t, m, "no answer")
			if !m.pv.stay.ok {
				t.Fatal("the header is not held")
			}
			if got := plainScreen(m); got != before {
				t.Errorf("the answer moves the view:\n%s\nthen\n%s", before, got)
			}
			m.settle()
			if got := plainScreen(m); got != before {
				t.Errorf("the next update moves the view:\n%s\nthen\n%s", before, got)
			}
		})
	}
}

// A message held with its header in place (holdRows) whose only marked row in
// view is the pane's last, and that runs on below it, goes one row up for the
// newer row, which would leave no ▶ in view.
func TestNewerRowLeavesAHeldMark(t *testing.T) {
	m, recs, _ := pagePane(t, 6, 9, 1, 2, 2)
	keys(m, "j")
	_, b, top, n := selRows(t, m)
	if b != top+n-1 {
		t.Fatalf("the message does not end on the pane's last row:\n%s", plainScreen(m))
	}
	m.holdRows(true, func() {}) // as a preview's answer does
	if !m.pv.stay.ok {
		t.Fatal("the header is not held")
	}
	recs[1].text += strings.Repeat("\nmore", 9)
	recs[1].log = at(1, 0, 0) // a new snapshot
	newerCame(m, recs, 3)
	selAbove(t, m, "arrival")
	if a, b, top, _ := selRows(t, m); a-top != n-3 || b < top+n {
		t.Errorf("rows %d–%d, the view from %d, want the header on row %d, one up:\n%s", a, b, top, n-3, plainScreen(m))
	}
	before := plainScreen(m)
	m.settle()
	if got := plainScreen(m); got != before {
		t.Errorf("the next update moves the view:\n%s\nthen\n%s", before, got)
	}
}

// In a large room with newer messages below, a j whose move ends where the
// laid-out rows do lays the window out again (settle), and renders no more
// than any key there may (TestSelectionBigRoomBounded). Only
// a move of two pages comes there (storeView keeps as much laid out), such as
// from the start of a message far longer than the pane to the next one.
func TestNewerRowBigRoomBounded(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	heights := make([]int, 3000)
	for i := range heights {
		heights[i] = 1 + r.IntN(30)
	}
	m, recs, _ := pagePane(t, 6, heights...)
	w, n := m.paneSize()
	newerCame(m, recs, 3)
	p := m.panes[m.cur]
	again := 0
	for i := range 400 {
		old, rendered := m.lay, len(p.bodies)
		cached := m.fresh(old, p, w) && m.covers(old, n)
		keys(m, "j")
		m.View()
		selAbove(t, m, "j")
		if d := len(p.bodies) - rendered; d > 6*n {
			t.Errorf("j number %d rendered %d bodies, bound %d", i+1, d, 6*n)
		}
		if t.Failed() {
			t.Fatalf("j number %d", i+1)
		}
		// settle began with the cached window, which held the message j
		// selected, and the view now ends past that window's end: only
		// settle's laying out again takes it there.
		items := m.items()
		if f := old.first[index(items, m.pv.anchor)]; cached && f >= 0 && old.first[index(items, m.pv.sel)] >= 0 &&
			old.end < len(items) && f+m.pv.delta > len(old.rows)-n {
			again++
		}
	}
	if again == 0 {
		t.Error("no j laid the window out again at its end")
	}
}
