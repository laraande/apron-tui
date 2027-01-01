package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// newerCame brings n messages of one line after those of recs.
func newerCame(m *Shell, recs []rec, n int) {
	all := slices.Clone(recs)
	for range n {
		all = append(all, rec{id: all[len(all)-1].id + 60_000, from: "carol", text: "one more"})
	}
	feed(m, serverMsg{0, viewOf(all...)})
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
	_, b, top, n := selRows(t, m)
	w, _ := m.paneSize()
	a, _ := m.selRows(m.viewLayout(w, n), m.items(), index(m.items(), m.pv.sel), top, false)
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

// Whatever the room, the pane and the keys, a selected row is in view while
// newer messages are counted, and the next update moves nothing; also where
// more come between the keys, and so reach a page's view (settle's branch for
// one meets no window's end: see the comment there).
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
				key := []string{"j", "j", "j", "j", "k", "space", "b"}[r.IntN(7)]
				pressed = append(pressed, key)
				keys(m, key)
			}
			s := plainScreen(m)
			if !strings.Contains(s, "newer message") {
				continue
			}
			checked++
			if !strings.Contains(s, "▶") {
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
