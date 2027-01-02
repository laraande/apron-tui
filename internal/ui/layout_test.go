package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The rows of an item are made in one place, and counted from there (slice
// M4.6a, docs/briefs/M4.6a.md, B1).

// roomOfThousands are n messages, by two authors in turn, every seventh of them
// some rows long.
func roomOfThousands(n int) []rec {
	out := manyRecs(n)
	for i := 0; i < n; i += 7 {
		out[i].text += "\nand\nmore\nrows"
	}
	return out
}

// C1 (B1): in a room with 5,000 messages, the first draw, a resize and the
// moves of selection mode make the rows of a number of items in proportion to
// the pane's height, and of no item twice in one layout.
func TestLayoutWorkBounds(t *testing.T) {
	m := paneShell(Options{}, 100, 30, roomOfThousands(5000)...)
	bounded := func(name string, do func()) {
		t.Helper()
		m.rowBuilds = 0
		do()
		plainScreen(m)
		_, n := m.paneSize()
		if m.rowBuilds > 20*n {
			t.Errorf("%s: the rows of %d items made, for a pane of %d rows", name, m.rowBuilds, n)
		}
	}
	bounded("first draw", func() { m.lay = nil })
	bounded("resize", func() { feed(m, tea.WindowSizeMsg{Width: 90, Height: 40}) })
	keys(m, "esc")
	bounded("k", func() { keys(m, "k") })
	bounded("g", func() { keys(m, "g") })
	bounded("page down from the top", func() { keys(m, "space") })
	bounded("page down again", func() { keys(m, "space", "space", "space") })
	bounded("G", func() { keys(m, "G") })
	bounded("page up", func() { keys(m, "b", "b", "b") })
	for range 200 {
		keys(m, "b")
		plainScreen(m)
	}
	if k := index(m.items(), m.pv.anchor); k < 500 || k > 4500 {
		t.Fatalf("not in the middle: item %d of 5,000", k)
	}
	bounded("a page in the middle", func() { keys(m, "b") })
	bounded("a page down in the middle", func() { keys(m, "space") })

	// One layout makes each item of its window once, and no other.
	p := m.layoutPane()
	w, n := m.paneSize()
	once := func(name string, lay func() *paneLayout) {
		t.Helper()
		m.lay, m.rowBuilds = nil, 0
		c := lay()
		if m.rowBuilds != c.end-c.start || m.rowBuilds == 0 || m.rowBuilds > 8*n {
			t.Errorf("%s: %d items' rows made, %d items laid out, pane %d rows", name, m.rowBuilds, c.end-c.start, n)
		}
	}
	once("newest", func() *paneLayout { return m.layout(w, n) })
	once("two pages", func() *paneLayout { return m.layout(w, 2*n) })
	for _, k := range []int{0, 1, len(p.items) / 2, len(p.items) - 1} {
		once("around "+strconv.Itoa(k), func() *paneLayout { return m.layoutAround(w, k, 3*n, 3*n) })
	}
}

func plainLine(l line) string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.text.String())
	}
	return b.String()
}

// countedAsDrawn checks that each item of the room's rows, counted alone, are
// the rows the layout draws for it, and returns what the layout held.
func countedAsDrawn(t *testing.T, name string, m *Shell, seen map[part]bool) {
	t.Helper()
	p := m.layoutPane()
	w, _ := m.paneSize()
	newDay, head := m.groups(p)
	// As m.layout does: the rows that the count made are the ones drawn.
	m.lay = nil
	c := m.layout(w, 1000)
	var all []string
	text := func(rows []prow) (out []string) {
		for _, r := range rows {
			out = append(out, plainLine(r.l)+"|"+strconv.Itoa(int(r.part))+"|"+strconv.Itoa(r.item))
		}
		return out
	}
	for k := c.start; k < c.end; k++ {
		rows := m.itemRows(p, w, k, newDay, head)
		all = append(all, text(rows)...)
		for _, r := range rows {
			seen[r.part] = true
		}
		lead := 0
		for lead < len(rows) && rows[lead].above() {
			lead++
		}
		if c.last[k]-c.first[k]+1 != len(rows)-lead {
			t.Errorf("%s: item %d: rows %d to %d drawn, %d counted, %d above", name, k, c.first[k], c.last[k], len(rows), lead)
		}
	}
	if got := text(c.rows); !slices.Equal(got, all) {
		t.Errorf("%s: drawn\n%q\ncounted\n%q", name, got, all)
	}
}

// C2 (B1): the count of rows is the number drawn, for each kind of item.
func TestLayoutCountsWhatItDraws(t *testing.T) {
	seen := map[part]bool{}
	// Days, a divider, headers, a fold, link quotes, reactions, cards.
	long := rec{id: at(1, 9, 0), from: "ada", name: "Ada", text: linkTo("dep", at(0, 9, 44)) + "\n" + strings.Repeat("a\n", 40),
		reactions: map[string][]string{"bob": {"x"}}}
	for _, w := range []int{100, 44, 20} {
		m, _ := quoteShell(Options{}, w, 30, []rec{
			genRec(1, "ada", "Ada", "hello"),
			genRec(2, "ada", "Ada", linkTo("ops", at(0, 8, 2))),
			long,
			{id: at(2, 9, 0), from: "bob", name: "Bob", text: "next day"},
		})
		tell(m, 0, daveMsg, depMsg)
		p := m.layoutPane()
		p.divK = 1 // the divider
		p.rev++
		countedAsDrawn(t, "messages at "+strconv.Itoa(w), m, seen)
	}
	// An open preview.
	m, _ := autoShell(Options{}, 100, 30, embedRec("", upl("a.png", "https://f.example/a", og(map[string]any{"image": map[string]any{"url": "https://chat.example/a.png"}}))))
	keys(m, "up", "p")
	countedAsDrawn(t, "a preview", m, seen)
	// Your own rows that wait, and the client's.
	for name, sel := range copyOwnRows("typed") {
		m, _ := outShell(Options{}, 100, 30)
		sel(m)
		m.addOwn(m.cur, "a note of the client's", true, true)
		countedAsDrawn(t, name, m, seen)
	}
	// The echo of a command that ended.
	m, _ = outShell(Options{}, 100, 30)
	e := command(101, "/kick @bob", client.Queued)
	feed(m, outboxOf(e))
	feed(m, outboxOf(), doneMsg(done(e, nil)))
	if p := m.layoutPane(); !slices.ContainsFunc(p.items, func(it item) bool { return it.echo != nil }) {
		t.Fatal("no echo row")
	}
	countedAsDrawn(t, "an echo", m, seen)
	// State rows, uploads and failed uploads.
	countedAsDrawn(t, "a gap", statesShell(Options{}, 100, 40, gapView(true, gapLoad(true, 0))), seen)
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 1
	feed(m, writes(write(5, "a.png", 820, adaMsg)), writeFailed(6, "general", "b.png", 0, errFull))
	countedAsDrawn(t, "uploads", m, seen)
	for _, pt := range []part{partDay, partDivider, partHeader, partBody, partReactions, partLocal, partOut} {
		if !seen[pt] {
			t.Errorf("no row of part %d laid out", pt)
		}
	}
}

// A layout that runs across midnight is made again once the day is over,
// wherever in it the clock turns: no day separator keeps the old day's words.
func TestLayoutAcrossMidnight(t *testing.T) {
	m := paneShell(Options{}, 100, 30, rec{id: at(0, 9, 0), from: "ada", name: "Ada", text: "hello"})
	w, n := m.paneSize()
	before := time.Date(paneNow.Year(), paneNow.Month(), paneNow.Day(), 23, 59, 59, 0, time.UTC)
	after := before.Add(time.Second)
	for name, lay := range map[string]func() *paneLayout{
		"newest": func() *paneLayout { return m.layout(w, n) },
		"around": func() *paneLayout { return m.layoutAround(w, 0, n, n) },
	} {
		for turn := range 10 {
			reads := 0
			m.now = func() time.Time {
				if reads++; reads > turn {
					return after
				}
				return before
			}
			m.lay = nil
			c := lay()
			m.now = func() time.Time { return after }
			p := m.layoutPane()
			if day := m.dayWords(p.items[0].at, after); m.fresh(c, p, w) && !strings.Contains(plainLine(c.rows[0].l), day) {
				t.Errorf("%s, midnight after %d reads: kept %q, want %q", name, turn, plainLine(c.rows[0].l), day)
			}
		}
	}
}
