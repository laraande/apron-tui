package ui

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The cursor in the member list (slice M4.4a6, docs/briefs/M4.4a6.md).

// onCursor is the cursor as drawn: the row of the list with ▶, counted from
// the top of the page, and its person's ID; -1 and "" when none is drawn.
func onCursor(t *testing.T, m *Shell) (int, string) {
	t.Helper()
	at, id := -1, ""
	for i, r := range listRows(m) {
		if !strings.HasPrefix(r, m.glyphs().sel) {
			continue
		}
		if at >= 0 {
			t.Errorf("two cursors:\n%s", listText(m))
		}
		at, id = i-1, m.members.people()[m.members.cur].UserID
	}
	return at, id
}

func wantCursor(t *testing.T, m *Shell, what string, row int, id string) {
	t.Helper()
	if r, got := onCursor(t, m); r != row || got != id {
		t.Errorf("%s: cursor on %q in row %d, want %q in %d:\n%s", what, got, r, id, row, listText(m))
	}
}

// wantKept is where the cursor is, in view or not: its person's ID and the
// first row shown.
func wantKept(t *testing.T, m *Shell, what, id string, top int) {
	t.Helper()
	c := m.membersLayout(m.width, m.height)
	if got := m.members.people()[m.members.cur].UserID; got != id || m.membersTop(c) != top {
		t.Errorf("%s: on %q from row %d, want %q from %d:\n%s", what, got, m.membersTop(c), id, top, listText(m))
	}
}

func online(ids ...string) []client.ListedMember {
	var out []client.ListedMember
	for _, id := range ids {
		out = append(out, person(id, "n-"+id, "online"))
	}
	return out
}

func numbered(n int) []client.ListedMember {
	var ids []string
	for i := range n {
		ids = append(ids, "u"+strconv.Itoa(i))
	}
	return online(ids...)
}

func resizeTo(m *Shell, w, h int) { feed(m, tea.WindowSizeMsg{Width: w, Height: h}) }

// cursorShell is a list of people open on a w × h screen.
func cursorShell(o Options, w, h int, people []client.ListedMember) *Shell {
	m, _, _ := memberShell(o, w, h)
	openList(m)
	tellList(m, listOf(m, people...))
	return m
}

// C1, B1.
func TestMembersCursorRow(t *testing.T) {
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}, {ASCII: true, NoColor: true}} {
		m := cursorShell(o, 44, 30, team())
		sel := m.glyphs().sel
		if o.ASCII != (sel == "> ") {
			t.Fatalf("mark %q", sel)
		}
		rows := listRows(m)
		var marked []string
		for _, r := range rows {
			if strings.HasPrefix(r, sel) {
				marked = append(marked, r)
			}
		}
		if len(marked) != 1 || !strings.Contains(marked[0], "Ada") {
			t.Fatalf("%+v: %q", o, marked)
		}
		// The words are those of the row without the cursor.
		plain := ansi.Strip(m.rosterLine(&m.members.people()[0], false, 42).styled(true, true))
		if got, want := marked[0], sel+strings.TrimRight(plain[2:], " "); got != want {
			t.Errorf("%+v: %q, want %q", o, got, want)
		}
		var reverse []string
		for _, r := range strings.Split(m.View().Content, "\n")[:29] {
			if strings.Contains(r, "\x1b[7m") || strings.Contains(r, "\x1b[1;7m") {
				reverse = append(reverse, r)
			}
		}
		if len(reverse) != 1 || !strings.HasPrefix(ansi.Strip(reverse[0]), " "+sel) {
			t.Errorf("%+v: reverse %q", o, reverse)
		}
		// The whole of the row, to its last cell, and nothing but it.
		l := m.cursorLine(m.rosterLine(&m.members.people()[0], false, 42))
		for _, s := range l {
			if s.st != stChosen {
				t.Errorf("%+v: a part in style %d: %q", o, s.st, s.text.String())
			}
		}
		if l.width() != 42 {
			t.Errorf("%+v: %d cells", o, l.width())
		}
	}
}

// C3, B2.
func TestMembersCursorOpens(t *testing.T) {
	m := cursorShell(Options{}, 44, 12, online("b", "c", "d"))
	wantCursor(t, m, "opening", 1, "b")
	tellList(m, listOf(m, online("a", "b", "c", "d")...))
	wantCursor(t, m, "one before", 1, "a")
	wantKept(t, m, "at the top", "a", 0)
	tellList(m, listOf(m, numbered(40)...))
	wantKept(t, m, "a long list", "u0", 0)
	if m.members.moved {
		t.Error("moved")
	}
}

// C4, B3.
func TestMembersCursorMoves(t *testing.T) {
	for _, tc := range []struct {
		name  string
		run   func(m *Shell)
		moved bool
	}{
		{"j", func(m *Shell) { keys(m, "j") }, true},
		{"k at the top", func(m *Shell) { keys(m, "k") }, true},
		{"down", func(m *Shell) { keys(m, "down") }, true},
		{"up", func(m *Shell) { keys(m, "up") }, true},
		{"shift+down", func(m *Shell) { keys(m, "shift+down") }, true},
		{"shift+up", func(m *Shell) { keys(m, "shift+up") }, true},
		{"space", func(m *Shell) { keys(m, "space") }, true},
		{"b", func(m *Shell) { keys(m, "b") }, true},
		{"pgdown", func(m *Shell) { keys(m, "pgdown") }, true},
		{"pgup", func(m *Shell) { keys(m, "pgup") }, true},
		{"g", func(m *Shell) { keys(m, "g") }, true},
		{"G", func(m *Shell) { keys(m, "G") }, true},
		{"r", func(m *Shell) { keys(m, "r") }, false},
		{"enter", func(m *Shell) { keys(m, "enter") }, false},
		{"x", func(m *Shell) { keys(m, "x", "1", "tab", "/") }, false},
		{"a resize", func(m *Shell) { resize(m, 44, 8) }, false},
	} {
		m := cursorShell(Options{}, 44, 12, numbered(20))
		tc.run(m)
		if m.members.moved != tc.moved {
			t.Errorf("%s: moved %v", tc.name, m.members.moved)
		}
	}
	// A key while the list holds nobody is no move.
	m := cursorShell(Options{}, 44, 12, nil)
	keys(m, "j", "k", "space", "b", "g", "G")
	if m.members.moved {
		t.Error("moved with nobody")
	}
	tellList(m, listOf(m, online("a", "b")...))
	tellList(m, listOf(m, online("0", "a", "b")...))
	wantCursor(t, m, "not moved", 1, "0")
}

// C6, B4, B6: a reason longer than the page, and rows after the people.
func TestMembersCursorOutOfView(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 4)
	openList(m)
	l := wroteHere(m, client.MembersRefused, numberedWrote(3)...)
	l.Err = tooLong()
	tellList(m, l)
	c := m.membersLayout(44, 4)
	first := c.rowOf(0)
	if c.page() != 2 || first < 6 {
		t.Fatalf("page %d, first person in row %d", c.page(), first)
	}
	wantKept(t, m, "opening", "u0", 0)
	if r, _ := onCursor(t, m); r >= 0 {
		t.Error("drawn out of view")
	}
	keys(m, "j")
	wantKept(t, m, "j", "u0", 1)
	keys(m, "space")
	wantKept(t, m, "space", "u0", 3)
	keys(m, "space", "space")
	wantKept(t, m, "into view", "u0", first-1)
	wantCursor(t, m, "into view", 1, "u0")
	keys(m, "k")
	wantKept(t, m, "k scrolls", "u0", first-2)
	keys(m, "k", "k", "k", "k", "k", "k", "k", "k", "k", "k")
	wantKept(t, m, "k to the top", "u0", 0)
	keys(m, "b")
	wantKept(t, m, "b the other way", "u0", 0)

	// The last person above the page: the count after them takes two rows,
	// at 44 columns only when it is as long as it can be.
	for _, tc := range []struct{ w, total int }{{44, math.MaxInt64}, {30, 5000}} {
		m, _, _ = memberShell(Options{}, tc.w, 4)
		openList(m)
		long := listOf(m, numbered(3)...)
		long.Total = tc.total
		tellList(m, long)
		c = m.membersLayout(tc.w, 4)
		last, max := c.rowOf(2), c.maxTop()
		if max <= last {
			t.Fatalf("%d: max %d, last %d", tc.w, max, last)
		}
		keys(m, "G")
		wantKept(t, m, "G", "u2", max)
		if r, _ := onCursor(t, m); r >= 0 {
			t.Errorf("%d: drawn out of view", tc.w)
		}
		keys(m, "k")
		wantKept(t, m, "k", "u2", max-1)
		for m.members.top > last {
			keys(m, "k")
		}
		wantCursor(t, m, "back in view", 0, "u2")
		keys(m, "j")
		wantKept(t, m, "j scrolls", "u2", last+1)
		keys(m, "space")
		wantKept(t, m, "space the other way", "u2", max)
		// A page back goes no farther than brings them into view.
		for _, k := range []string{"b", "pgup"} {
			keys(m, "G", k)
			wantCursor(t, m, k+" into view", 0, "u2")
			wantKept(t, m, k+" into view", "u2", last)
		}
	}
}

func numberedWrote(n int) []client.ListedMember {
	p := numbered(n)
	for i := range p {
		p[i] = client.ListedMember{UserID: p[i].UserID, Name: p[i].Name, Group: client.MembersOther}
	}
	return p
}

// C7, B5, B6: over random lists, sizes and keys, the cursor is on a person
// and in view, or out of view only on the first below the page or the last
// above it, and the first row is never past the last that fills the page.
func TestMembersCursorProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	names := []string{"j", "k", "space", "b", "pgup", "pgdown", "down", "up"}
	for i := range 300 {
		w, h := 30+r.IntN(80), 4+r.IntN(30)
		m, _, _ := memberShell(Options{}, w, h)
		openList(m)
		n := r.IntN(30) + 1
		people := numbered(n)
		at := 0
		for j, status := range []string{"online", "away", "offline"} {
			end := at + r.IntN(n-at+1)
			if j == 2 {
				end = n
			}
			for ; at < end; at++ {
				people[at] = person(people[at].UserID, "p", status)
			}
		}
		l := listOf(m, people...)
		if r.IntN(3) == 0 {
			l = wroteHere(m, client.MembersRefused, people...)
			l.Err = tooLong()
		} else if r.IntN(3) == 0 {
			l.Total = n + 1 + r.IntN(100)
		}
		tellList(m, l)
		for range 60 {
			k := names[r.IntN(len(names))]
			keys(m, k)
			c := m.membersLayout(w, h)
			v := &m.members
			if v.cur < 0 || v.cur >= n {
				t.Fatalf("%d: cursor %d of %d", i, v.cur, n)
			}
			top, row := m.membersTop(c), c.rowOf(v.cur)
			in := row >= top && row < top+c.page()
			if top < 0 || top > c.maxTop() || !in && !(v.cur == 0 && row >= top+c.page()) && !(v.cur == n-1 && row < top) {
				t.Fatalf("%d at %d×%d after %s: person %d of %d in row %d, top %d, page %d, max %d", i, w, h, k, v.cur, n, row, top, c.page(), c.maxTop())
			}
			if drawn, _ := onCursor(t, m); (drawn >= 0) != in {
				t.Fatalf("%d: drawn %d, in view %v", i, drawn, in)
			}
		}
	}
}

// C8, B5: the heading of a group reached upward, on a page of more than 4
// rows.
func TestMembersCursorHeading(t *testing.T) {
	people := append(online("a", "b", "c", "d", "e", "f"), person("o", "O", "offline"), person("p", "P", "offline"), person("q", "Q", "offline"),
		person("r", "R", "offline"), person("s", "S", "offline"), person("t", "T", "offline"))
	for _, tc := range []struct {
		page    int
		heading bool
	}{{5, true}, {4, false}} {
		h := tc.page + 2
		m := cursorShell(Options{}, 44, h, people)
		if got := m.membersLayout(44, h).page(); got != tc.page {
			t.Fatalf("page %d at %d rows", got, h)
		}
		keys(m, "G")
		for m.members.cur > 6 {
			keys(m, "k")
		}
		c := m.membersLayout(44, h)
		row, top := c.rowOf(6), m.membersTop(c)
		if want := row; tc.heading {
			want--
			if top != want {
				t.Errorf("page %d: top %d, want %d:\n%s", tc.page, top, want, listText(m))
			}
			if !strings.Contains(listRows(m)[1], "Offline · 6") {
				t.Errorf("no heading:\n%s", listText(m))
			}
		} else if top != want {
			t.Errorf("page %d: top %d, want %d:\n%s", tc.page, top, want, listText(m))
		}
	}
}

// movedTo is a list of people with the cursor moved to id.
func movedTo(t *testing.T, w, h int, people []client.ListedMember, id string) *Shell {
	t.Helper()
	m := cursorShell(Options{}, w, h, people)
	keys(m, "g")
	for m.members.who != id {
		keys(m, "j")
		if m.members.cur == len(people)-1 && m.members.who != id {
			t.Fatalf("no %q", id)
		}
	}
	return m
}

// C9, B7: the person stays under the cursor in the same row of the screen.
func TestMembersCursorFollows(t *testing.T) {
	base := numbered(30)
	m := movedTo(t, 44, 12, base, "u15")
	row, _ := onCursor(t, m)
	check := func(what string, people []client.ListedMember) {
		t.Helper()
		tellList(m, listOf(m, people...))
		wantCursor(t, m, what, row, "u15")
	}
	check("others before", append(online("x", "y", "z"), base...))
	check("others gone before", base[5:])
	check("others after", append(slices.Clone(base), online("x", "y")...))
	check("others gone after", base[:20])
	moved := slices.Clone(base)
	p := moved[15]
	p.Status, p.Group = "offline", client.MembersOffline
	moved = append(slices.Delete(moved, 15, 16), p)
	// At the list's end it goes as near its row as it can.
	tellList(m, listOf(m, moved...))
	c := m.membersLayout(44, 12)
	if got, id := onCursor(t, m); id != "u15" || m.membersTop(c) != c.maxTop() || got != c.rowOf(29)-c.maxTop() {
		t.Errorf("changed group: %q in row %d", id, got)
	}
	// And at its start.
	m = movedTo(t, 44, 12, base, "u15")
	tellList(m, listOf(m, base[14:]...))
	wantCursor(t, m, "at the start", 2, "u15")
}

// C10, B7: a resize, the reason's rows, a new user_id and another account,
// and a page too short for the row.
func TestMembersCursorRowKept(t *testing.T) {
	base := numbered(200)
	m := movedTo(t, 44, 24, base, "u20")
	keys(m, "space", "k", "k", "k")
	row, id := onCursor(t, m)
	if row < 10 {
		t.Fatalf("row %d:\n%s", row, listText(m))
	}
	resize(m, 100, 30)
	wantCursor(t, m, "wider", row, id)
	resize(m, 44, 24)
	wantCursor(t, m, "back", row, id)
	resize(m, 44, 10)
	page := m.membersLayout(44, 10).page()
	wantCursor(t, m, "short", page-1, id)
	resize(m, 44, 24)
	wantCursor(t, m, "grown", page-1, id)

	// The reason's words take a row more as the wait ends.
	m, _, _ = memberShell(Options{}, 44, 14)
	now := m.clock()
	m.now = func() time.Time { return now }
	openList(m)
	l := wroteHere(m, client.MembersWait, numberedWrote(30)...)
	l.RetryAt = now.Add(45 * time.Second)
	tellList(m, l)
	keys(m, "space", "j")
	row, id = onCursor(t, m)
	head := len(m.membersLayout(44, 14).head)
	now = now.Add(time.Minute)
	feed(m, nil)
	if got := len(m.membersLayout(44, 14).head); got != head+1 {
		t.Fatalf("head %d, was %d", got, head)
	}
	wantCursor(t, m, "the wait over", row, id)

	// Your own row under a new user_id; another account.
	people := numbered(30)
	people[15].You = true
	m = movedTo(t, 44, 12, people, "u15")
	row, _ = onCursor(t, m)
	renamed := slices.Clone(people)
	renamed[15].UserID = "lars2"
	tellList(m, listOf(m, renamed...))
	wantCursor(t, m, "renamed", row, "lars2")
	both := slices.Clone(renamed)
	both[15].You = false
	both[20].You, both[20].UserID = true, "eve"
	tellList(m, listOf(m, both...))
	wantCursor(t, m, "another account, the earlier one listed", row, "lars2")
	m = movedTo(t, 44, 12, people, "u15")
	row, _ = onCursor(t, m)
	gone := slices.Clone(people)
	gone = slices.Delete(gone, 15, 16)
	gone[19].You, gone[19].UserID = true, "eve"
	tellList(m, listOf(m, gone...))
	wantCursor(t, m, "the earlier one gone", row, "eve")
	// The earlier one listed at first, then gone: you, also after an event
	// that left the cursor on them.
	for _, between := range []func(m *Shell){
		func(*Shell) {},
		func(m *Shell) { feed(m, wheelAt(tea.MouseWheelDown, 1, 1), wheelAt(tea.MouseWheelUp, 1, 1)) },
	} {
		m = movedTo(t, 44, 12, people, "u15")
		row, _ = onCursor(t, m)
		tellList(m, listOf(m, signedInAsEve(people)...))
		wantCursor(t, m, "the earlier one still listed", row, "u15")
		between(m)
		row, _ = onCursor(t, m)
		tellList(m, listOf(m, gone...))
		wantCursor(t, m, "then gone", row, "eve")
	}
	// Moved off them and back, the cursor is on them alone, not on you.
	m = movedTo(t, 44, 12, people, "u15")
	tellList(m, listOf(m, signedInAsEve(people)...))
	keys(m, "j", "k")
	tellList(m, listOf(m, gone...))
	if _, id := onCursor(t, m); id != "u16" {
		t.Errorf("moved off and back: on %q", id)
	}
}

// signedInAsEve is people with you, person 15, no longer you, and eve, who is,
// after them.
func signedInAsEve(people []client.ListedMember) []client.ListedMember {
	p := slices.Clone(people)
	p[15].You = false
	p[20].You, p[20].UserID = true, "eve"
	return p
}

// C11, B7: a cursor out of view and a list told.
func TestMembersCursorOutOfViewTold(t *testing.T) {
	m, _, _ := memberShell(Options{}, 44, 6)
	openList(m)
	tell := func(people ...client.ListedMember) {
		l := wroteHere(m, client.MembersRefused, people...)
		l.Err = tooLong()
		tellList(m, l)
	}
	people := numberedWrote(5)
	tell(people...)
	keys(m, "j")
	wantKept(t, m, "out of view", "u0", 1)
	tell(people[:4]...)
	wantKept(t, m, "still first", "u0", 1)
	tell(append(numberedWrote(6)[5:], people...)...)
	c := m.membersLayout(44, 6)
	if r, id := onCursor(t, m); id != "u0" || r < 0 || m.membersTop(c) <= 1 {
		t.Errorf("no longer first: %q in row %d:\n%s", id, r, listText(m))
	}
}

// C12, B8.
func TestMembersCursorPersonGone(t *testing.T) {
	base := numbered(30)
	m := movedTo(t, 44, 12, base, "u15")
	row, _ := onCursor(t, m)
	tellList(m, listOf(m, slices.Delete(slices.Clone(base), 15, 16)...))
	wantCursor(t, m, "gone", row, "u16")
	renamed := slices.Delete(slices.Clone(base), 15, 16)
	renamed[15].UserID = "other"
	tellList(m, listOf(m, renamed...))
	wantCursor(t, m, "a new user_id", row, "other")
	if !m.members.moved {
		t.Error("not moved")
	}
	m = movedTo(t, 44, 12, base, "u29")
	row, _ = onCursor(t, m)
	tellList(m, listOf(m, base[:29]...))
	wantCursor(t, m, "the last gone", row, "u28")
}

// C13, B9: a list that asks, or with nobody, keeps the cursor's person and
// row.
func TestMembersCursorKeptThroughNobody(t *testing.T) {
	base := numbered(30)
	asking := func(m *Shell) {
		l := listOf(m)
		l.Source, l.Asking = client.MembersAsked, true
		tellList(m, l)
	}
	for _, none := range []func(m *Shell){asking, func(m *Shell) { tellList(m, listOf(m)) }} {
		m := movedTo(t, 44, 12, base, "u15")
		row, _ := onCursor(t, m)
		none(m)
		none(m)
		tellList(m, listOf(m, append(online("x"), base...)...))
		wantCursor(t, m, "back", row, "u15")
		none(m)
		tellList(m, listOf(m, numbered(10)...))
		wantCursor(t, m, "not in it", 1, "u0")
		wantKept(t, m, "at the top", "u0", 0)
		if m.members.moved {
			t.Error("moved")
		}
	}
	// Out of view: at the top for the first, at the end for the last, else
	// scrolled until in view.
	m, _, _ := memberShell(Options{}, 44, 6)
	openList(m)
	long := func(people []client.ListedMember) {
		l := wroteHere(m, client.MembersRefused, people...)
		l.Err = tooLong()
		tellList(m, l)
	}
	people := numberedWrote(5)
	long(people)
	keys(m, "j")
	for _, tc := range []struct {
		name string
		list []client.ListedMember
		top  func(c membersContent) int
	}{
		{"first", people, func(membersContent) int { return 0 }},
		{"last", append(numberedWrote(9)[5:], people[0]), func(c membersContent) int { return c.maxTop() }},
		{"another", append(numberedWrote(9)[5:], people...), func(c membersContent) int { return c.rowOf(4) - c.page() + 1 }},
	} {
		long(people)
		keys(m, "g")
		asking(m)
		long(tc.list)
		wantKept(t, m, tc.name, "u0", tc.top(m.membersLayout(44, 6)))
	}
}

// C14, B9.
func TestMembersCursorNobody(t *testing.T) {
	m, _, _ := memberShell(Options{}, 30, 4)
	openList(m)
	l := wroteHere(m, client.MembersRefused)
	l.Err = tooLong()
	tellList(m, l)
	c := m.membersLayout(30, 4)
	for _, tc := range []struct {
		key string
		top int
	}{{"j", 1}, {"space", 3}, {"b", 1}, {"k", 0}, {"G", c.maxTop()}, {"g", 0}} {
		keys(m, tc.key)
		if got := m.membersTop(m.membersLayout(30, 4)); got != tc.top {
			t.Errorf("%s: top %d, want %d", tc.key, got, tc.top)
		}
		if strings.Contains(listText(m), m.glyphs().sel) {
			t.Errorf("a cursor:\n%s", listText(m))
		}
	}
}

// C24, B2, B3, B7, B9: the other cells of the states table.
func TestMembersCursorStates(t *testing.T) {
	base := numbered(30)
	// One kept while nobody is in the list, moved and not.
	for _, moved := range []bool{true, false} {
		m := cursorShell(Options{}, 44, 12, base)
		if moved {
			keys(m, "space")
		}
		kept := m.members.who
		l := wroteHere(m, client.MembersRefused)
		l.Err = tooLong()
		tellList(m, l)
		keys(m, "j", "k")
		resize(m, 44, 10)
		m.confirm = &confirmState{question: "q"}
		m.push(modeConfirm)
		feed(m, nil)
		m.pop()
		if m.members.who != kept || m.members.moved != moved {
			t.Errorf("moved %v: kept %q, moved %v", moved, m.members.who, m.members.moved)
		}
		tellList(m, listOf(m, append(online("x"), base...)...))
		want := "x"
		if moved {
			want = kept
		}
		if _, id := onCursor(t, m); id != want {
			t.Errorf("moved %v: on %q", moved, id)
		}
	}
	// Each state under a question: a list told is taken as ever.
	m := movedTo(t, 44, 12, base, "u15")
	row, _ := onCursor(t, m)
	m.confirm = &confirmState{question: "q"}
	m.push(modeConfirm)
	tellList(m, listOf(m, append(online("x"), base...)...))
	keys(m, "j")
	m.pop()
	feed(m, nil)
	wantCursor(t, m, "under a question", row, "u15")
	underQuestion(t)
	closedWithNobody(t)
	// A new opening starts anew.
	keys(m, "esc")
	openList(m)
	tellList(m, listOf(m, base...))
	wantCursor(t, m, "a new opening", 1, "u0")
	if m.members.moved {
		t.Error("moved")
	}
}

// underQuestion tells a list under a question in each of the other states.
func underQuestion(t *testing.T) {
	t.Helper()
	base := numbered(30)
	refused := func(m *Shell, people ...client.ListedMember) client.MemberList {
		l := wroteHere(m, client.MembersRefused, people...)
		l.Err = tooLong()
		return l
	}
	for _, tc := range []struct {
		name  string
		h     int
		setup func(m *Shell)
		told  func(m *Shell) client.MemberList
		id    string
		top   int
		moved bool
	}{
		{"not moved", 12, func(m *Shell) { tellList(m, listOf(m, base...)) },
			func(m *Shell) client.MemberList { return listOf(m, append(online("x"), base...)...) }, "x", 0, false},
		{"moved, out of view", 6, func(m *Shell) { tellList(m, refused(m, numberedWrote(5)...)); keys(m, "j") },
			func(m *Shell) client.MemberList { return refused(m, numberedWrote(4)...) }, "u0", 1, true},
		{"nobody, none before", 12, func(m *Shell) { tellList(m, listOf(m)) },
			func(m *Shell) client.MemberList { return listOf(m, base...) }, "u0", 0, false},
		{"nobody, one kept, moved", 12, func(m *Shell) { tellList(m, listOf(m, base...)); keys(m, "j"); tellList(m, listOf(m)) },
			func(m *Shell) client.MemberList { return listOf(m, base...) }, "u1", 0, true},
		{"nobody, one kept, not moved", 12, func(m *Shell) { tellList(m, listOf(m, base...)); tellList(m, listOf(m)) },
			func(m *Shell) client.MemberList { return listOf(m, append(online("x"), base...)...) }, "x", 0, false},
	} {
		m, _, _ := memberShell(Options{}, 44, tc.h)
		openList(m)
		tc.setup(m)
		m.confirm = &confirmState{question: "q"}
		m.push(modeConfirm)
		tellList(m, tc.told(m))
		if !m.membersOpen() || m.top() != modeConfirm {
			t.Fatalf("%s: stack %s", tc.name, badges(m))
		}
		wantKept(t, m, tc.name+", under a question", tc.id, tc.top)
		if m.members.moved != tc.moved {
			t.Errorf("%s: moved %v", tc.name, m.members.moved)
		}
	}
}

// closedWithNobody closes the list while nobody is in it, with no one kept
// and one kept, moved and not: the next opening starts anew.
func closedWithNobody(t *testing.T) {
	t.Helper()
	base := numbered(30)
	for name, setup := range map[string]func(m *Shell){
		"none before":     func(*Shell) {},
		"kept, moved":     func(m *Shell) { tellList(m, listOf(m, base...)); keys(m, "space") },
		"kept, not moved": func(m *Shell) { tellList(m, listOf(m, base...)) },
	} {
		m, _, _ := memberShell(Options{}, 44, 12)
		openList(m)
		setup(m)
		tellList(m, listOf(m))
		keys(m, "esc")
		openList(m)
		tellList(m, listOf(m, append(online("x"), base...)...))
		wantCursor(t, m, name+", a new opening", 1, "x")
		if m.members.moved {
			t.Errorf("%s: moved", name)
		}
	}
}

// C32, B17.
func TestMembersCursorTooSmall(t *testing.T) {
	base := numbered(30)
	m := movedTo(t, 44, 24, base, "u15")
	row, _ := onCursor(t, m)
	for _, size := range [][2]int{{29, 24}, {44, 3}} {
		resize(m, size[0], size[1])
		top := m.members.top
		keys(m, "j", "k", "space", "b", "g", "G", "down", "pgup")
		if m.members.who != "u15" || m.members.top != top {
			t.Errorf("%v: on %q, top %d", size, m.members.who, m.members.top)
		}
		tellList(m, listOf(m, append(online("x", "y"), base...)...))
		resize(m, 44, 24)
		wantCursor(t, m, "back", row, "u15")
		tellList(m, listOf(m, base...))
	}
	// Not moved stays so.
	m = cursorShell(Options{}, 29, 24, base)
	keys(m, "j")
	if m.members.moved {
		t.Error("moved")
	}
	keys(m, "esc")
	if m.membersOpen() {
		t.Error("Esc did not close")
	}
}

// tooLong is a refusal whose words take many rows.
func tooLong() *proto.Error {
	return &proto.Error{Code: 403, Message: strings.Repeat("you may not see this room's people. ", 8)}
}
