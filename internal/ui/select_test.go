package ui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/laraande/apron-tui/internal/store"
)

// bigRoom is n messages, a minute apart from 08:00 three days back, by
// three authors; every seventh is several lines long.
func bigRoom(n int) []rec {
	out := make([]rec, n)
	for i := range out {
		text := fmt.Sprintf("message %d", i)
		if i%7 == 0 {
			text += strings.Repeat("\nmore", 1+i%5)
		}
		out[i] = rec{id: at(-3, 8, 0) + int64(i)*60_000, from: []string{"bob", "alice", "carol"}[i%3], text: text}
	}
	return out
}

// selRows is the selected message's first and last row in view, and the
// view's top, from the layout the pane draws.
func selRows(t *testing.T, m *Shell) (a, b, top, n int) {
	t.Helper()
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	k := index(m.items(), m.pv.sel)
	return c.first[k], c.last[k], m.paneTop(c, n), n
}

// Scrolled back in a large room, each key lays out a window of about
// three pages around the view (layoutAround), never the room: g renders
// the oldest messages, not all of them (the layout is bounded since the
// M2.2d2 code review; a room scrolled back holds up to 50,000 messages).
func TestSelectionBigRoomBounded(t *testing.T) {
	const total = 3000
	recs := bigRoom(total)
	m := paneShell(Options{}, 72, 24, recs...)
	_, n := m.paneSize()
	p := m.panes[m.cur]
	bound := 6 * n // the window's rows hold at most this many items
	step := func(name string, want func(k int) bool) {
		t.Helper()
		rendered := len(p.bodies)
		keys(m, name)
		m.View()
		if d := len(p.bodies) - rendered; d > bound {
			t.Errorf("%s rendered %d bodies, bound %d", name, d, bound)
		}
		if k := index(m.items(), m.pv.sel); !want(k) {
			t.Errorf("%s: selected item %d", name, k)
		}
		a, b, top, n := selRows(t, m)
		if a < top || b >= top+n && a != top {
			t.Errorf("%s: selected rows %d–%d, view %d–%d", name, a, b, top, top+n-1)
		}
		if !strings.Contains(plainScreen(m), "▶") {
			t.Errorf("%s: the selection is not drawn:\n%s", name, plainScreen(m))
		}
	}
	step("esc", func(k int) bool { return k == total-1 })
	step("k", func(k int) bool { return k == total-2 })
	step("g", func(k int) bool { return k == 0 })
	if s := plainScreen(m); !strings.Contains(s, "message 0") {
		t.Errorf("g does not show the oldest:\n%s", s)
	}
	step("j", func(k int) bool { return k == 1 })
	step("space", func(k int) bool { return k > 1 })
	step("space", func(k int) bool { return k > 2 })
	step("b", func(k int) bool { return k > 1 })
	step("G", func(k int) bool { return k == total-1 })
	if !m.pv.bottom {
		t.Error("G is not at the bottom")
	}
	if len(p.bodies) > 4*bound {
		t.Errorf("%d bodies rendered in all", len(p.bodies))
	}
}

// A walk of selection mode's keys over a large room with tall messages:
// after every key the selected message is in view (its first row, and its
// last unless it is taller than the pane), the view is within the window,
// and the newer row never counts a message in view.
func TestSelectionWalkProperty(t *testing.T) {
	recs := bigRoom(800)
	m := paneShell(Options{}, 72, 20, recs...)
	keys(m, "esc")
	r := rand.New(rand.NewPCG(1, 2))
	names := []string{"k", "j", "up", "down", "space", "b", "g", "G", "pgup", "pgdown"}
	for i := range 400 {
		name := names[r.IntN(len(names))]
		if r.IntN(3) > 0 { // mostly small moves
			name = names[r.IntN(4)]
		}
		if i%40 == 39 { // a message comes
			recs = append(recs, rec{id: recs[len(recs)-1].id + 60_000, from: "dave", text: fmt.Sprint("came ", i)})
			feed(m, serverMsg{0, viewOf(recs...)})
			name = "arrival"
		} else {
			keys(m, name)
			if name == "down" && !m.selecting() {
				keys(m, "esc") // Down on the newest went to the input (M4.1a1, B9)
			}
		}
		a, b, top, n := selRows(t, m)
		w, _ := m.paneSize()
		c := m.viewLayout(w, n)
		rows := n
		if m.newer(c, top+n-1) > 0 {
			rows = n - 1 // the newer row covers the last row
		}
		if a < 0 || a < top || a >= top+rows || b >= top+rows && a != top && b-a+1 <= rows {
			t.Fatalf("step %d (%s): selected rows %d–%d, view %d–%d", i, name, a, b, top, top+rows-1)
		}
		if top < 0 || top > max(len(c.rows)-n, 0) {
			t.Fatalf("step %d (%s): top %d of %d rows", i, name, top, len(c.rows))
		}
	}
}

// Messages that come while scrolled far back lie past the window's end:
// the newer row counts them all.
func TestSelectionNewerPastWindow(t *testing.T) {
	recs := bigRoom(500)
	m := paneShell(Options{}, 72, 24, recs...)
	keys(m, "esc", "g")
	recs = append(recs,
		rec{id: at(0, 9, 51), from: "dave", text: "one more"},
		rec{id: at(0, 9, 52), from: "dave", text: "and another"})
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !strings.Contains(s, "↓ 2 newer messages · G") {
		t.Errorf("no newer row:\n%s", s)
	}
}

// The store learns where the pane is scrolled (store.SetView through
// client.Session.Scrolled), so that eviction keeps what is read: at the
// bottom nothing to keep; scrolled back, from a page above the view; back
// at the bottom again (docs/DESIGN.md §4.6).
func TestSelectionTellsStore(t *testing.T) {
	recs := bigRoom(1000)
	m := paneShell(Options{}, 72, 24, recs...)
	s := &m.servers[0]
	if s.up || s.keep != 0 {
		t.Fatalf("at first: up %v keep %d", s.up, s.keep)
	}
	keys(m, "esc")
	if s.up {
		t.Error("selecting at the bottom is scrolled up")
	}
	keys(m, "b", "b", "b")
	if !s.up || s.keep == 0 {
		t.Fatalf("scrolled back: up %v keep %d", s.up, s.keep)
	}
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	top := m.paneTop(c, n)
	items := m.items()
	r := top
	for c.rows[r].item < 0 {
		r++ // a day separator or a blank row
	}
	inView := items[c.rows[r].item].key.id
	if s.keep >= inView || s.keep < store.LogID(recs[0].id) {
		t.Errorf("keep %d, first in view %d", s.keep, inView)
	}
	// A page above the view is kept: the item n rows above the top.
	if k := c.rows[max(top-n, 0)].item; k >= 0 && s.keep > items[k].key.id {
		t.Errorf("keep %d after the page above (%d)", s.keep, items[k].key.id)
	}
	keys(m, "g")
	if s.keep != store.LogID(recs[0].id) {
		t.Errorf("at the top, keep %d, want the oldest %d", s.keep, recs[0].id)
	}
	keys(m, "i")
	if s.up || s.keep != 0 {
		t.Errorf("back in the input: up %v keep %d", s.up, s.keep)
	}
}

// seenUpTo is the mark of items before end.
func seenUpTo(items []item, end int) seenMark {
	var s seenMark
	for _, it := range items[:end] {
		s.add(it.key)
	}
	return s
}

// A notice sits at the time it came by the client's clock (N17); a
// message that comes after it, with a message_id a little older (the
// server's clock behind), sorts above it. Scrolled up, it still counts as
// newer, and a notice that comes counts too.
func TestN17_NewerCountsMessageAboveNotice(t *testing.T) {
	recs := bigRoom(300)
	m := paneShell(Options{}, 72, 24, recs...)
	feed(m, privateNotice("came at 09:50"))
	keys(m, "esc", "g")
	recs = append(recs, rec{id: at(0, 9, 49), from: "dave", text: "sent at 09:49 by the server's clock"})
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !strings.Contains(s, "↓ 1 newer message · G") {
		t.Errorf("the message is not counted:\n%s", s)
	}
	feed(m, privateNotice("another"))
	if s := plainScreen(m); !strings.Contains(s, "↓ 2 newer messages · G") {
		t.Errorf("the notice is not counted:\n%s", s)
	}
}

// tall is a room of 40 messages whose message 20 is lines lines long: 30
// or fewer, so that it is drawn whole (over 30 it folds, M3.4a2).
func tall(lines int) []rec {
	recs := bigRoom(40)
	recs[20].text = "tall start" + strings.Repeat("\nline", lines-2) + "\ntall end"
	return recs
}

// A message taller than the pane is read with Space and b: the view moves
// through it while it stays selected, and j/k still move a message
// (found by the code review: Space jumped past it).
func TestSelectionTallMessagePages(t *testing.T) {
	m := paneShell(Options{}, 72, 16, tall(28)...)
	keys(m, "esc", "g")
	for range 20 {
		keys(m, "j")
	}
	if s := plainScreen(m); !strings.Contains(s, "tall start") {
		t.Fatalf("the tall message's start:\n%s", s)
	}
	keys(m, "space")
	if k := index(m.items(), m.pv.sel); k != 20 {
		t.Fatalf("Space selected item %d", k)
	}
	if s := plainScreen(m); strings.Contains(s, "tall start") || !strings.Contains(s, "line") {
		t.Errorf("Space did not move through it:\n%s", s)
	}
	for i := 0; !strings.Contains(plainScreen(m), "tall end"); i++ {
		if k := index(m.items(), m.pv.sel); k != 20 || i == 8 {
			t.Fatalf("Space %d: item %d selected before its end:\n%s", i, k, plainScreen(m))
		}
		keys(m, "space")
	}
	keys(m, "b")
	if k := index(m.items(), m.pv.sel); k != 20 {
		t.Errorf("b selected item %d", k)
	}
}

// Scrolled into a tall message with the next one selected, a message that
// comes does not move the view (found by the code review: the window was
// counted from the tall message's first row).
func TestSelectionTallAnchorStays(t *testing.T) {
	recs := tall(28)
	m := paneShell(Options{}, 72, 16, recs...)
	keys(m, "esc", "g")
	for range 21 {
		keys(m, "j")
	}
	before := plainScreen(m)
	if !strings.Contains(before, "tall end") {
		t.Fatalf("not at the tall message's end:\n%s", before)
	}
	recs = append(recs, rec{id: at(0, 9, 51), from: "dave", text: "new"})
	feed(m, serverMsg{0, viewOf(recs...)})
	// It may move up one row, for the newer row under the selection; it
	// must not jump to the selection at the top.
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	after := plainScreen(m)
	if top := m.paneTop(c, n); c.rows[top].item != 20 || !strings.Contains(after, "tall end") || !strings.Contains(after, "message 21") {
		t.Errorf("the view moved:\n%s\nthen\n%s", before, after)
	}
}

// Selection mode entered while the terminal is too small has no selection
// yet: the first key starts from the newest message, not the oldest
// (found by the code review).
func TestSelectionEnteredTooSmall(t *testing.T) {
	m := paneShell(Options{}, 72, 24, bigRoom(100)...)
	feed(m, tea.WindowSizeMsg{Width: 20, Height: 5})
	keys(m, "esc", "k")
	feed(m, tea.WindowSizeMsg{Width: 72, Height: 24})
	if k, last := index(m.items(), m.pv.sel), len(m.items())-1; k != last-1 {
		t.Errorf("selected item %d, want %d", k, last-1)
	}
	if s := &m.servers[0]; s.keep == store.LogID(bigRoom(1)[0].id) {
		t.Errorf("keep is the oldest message")
	}
}

// While the pane has no size, the store keeps the last scroll position:
// "at the bottom" would let eviction drop what is being read (found by the
// spec review).
func TestSelectionNoSizeKeepsPosition(t *testing.T) {
	m := paneShell(Options{}, 72, 24, bigRoom(300)...)
	keys(m, "esc", "b", "b")
	s := &m.servers[0]
	keep := s.keep
	if !s.up {
		t.Fatal("not scrolled up")
	}
	feed(m, tea.WindowSizeMsg{Width: 20, Height: 5})
	if !s.up || s.keep != keep {
		t.Errorf("with no size: up %v keep %d, want %d", s.up, s.keep, keep)
	}
}

// The newer row counts what has not been in view: messages paged past
// while scrolled up stay seen when paging back (found by the spec review).
func TestSelectionSeenWhatWasInView(t *testing.T) {
	recs := bigRoom(300)
	m := paneShell(Options{}, 72, 24, recs...)
	keys(m, "esc")
	for range 6 {
		keys(m, "b")
	}
	for i := range 40 {
		recs = append(recs, rec{id: at(0, 9, 0) + int64(i)*1000, from: "dave", text: fmt.Sprint("came ", i)})
	}
	feed(m, serverMsg{0, viewOf(recs...)})
	count := func() int {
		w, n := m.paneSize()
		c := m.viewLayout(w, n)
		return m.newer(c, m.paneTop(c, n)+n-1)
	}
	before := count()
	for range 7 {
		keys(m, "space")
	}
	keys(m, "b", "b", "b")
	if after := count(); after >= before || after == 0 {
		t.Errorf("newer %d, then %d after paging through some of them", before, after)
	}
}
