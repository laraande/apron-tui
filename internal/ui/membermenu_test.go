package ui

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The menu of a person in the member list (slice M4.4a2,
// docs/briefs/M4.4a2.md).

// menuList is the open list of people, past the wait on the Enter that ran
// /members.
func menuList(o Options, w, h int, people ...client.ListedMember) *Shell {
	m, _, _ := memberShell(o, w, h)
	showList(m, people...)
	return m
}

func showList(m *Shell, people ...client.ListedMember) {
	openList(m)
	tellList(m, listOf(m, people...))
	step(m, time.Second)
}

// cursorTo moves the cursor to the person id.
func cursorTo(t *testing.T, m *Shell, id string) {
	t.Helper()
	keys(m, "g")
	for range len(m.members.people()) {
		if m.members.who == id {
			return
		}
		keys(m, "j")
	}
	if m.members.who != id {
		t.Fatalf("no %q in the list", id)
	}
}

func personMenu(t *testing.T, m *Shell, id string) {
	t.Helper()
	cursorTo(t, m, id)
	keys(m, "enter")
	if m.members.menu == nil {
		t.Fatalf("no menu on %q:\n%s", id, plainScreen(m))
	}
}

// menuRows are the rows' words of the open menu, "" with no menu.
func menuRows(m *Shell) string {
	mm := m.members.menu
	if mm == nil {
		return ""
	}
	var out []string
	for _, r := range mm.rows {
		s := r.lead + r.tail.String() + r.mark
		if r.letter != "" {
			s += " [" + r.letter + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func bo() client.ListedMember  { return person("bo", "Bo", "online") }
func cy() client.ListedMember  { return person("cy", "Cy", "online") }
func dee() client.ListedMember { return person("dee", "Dee", "online") }

// C1 (B1): Ctrl+J opens the menu only where it is Return; with nobody in
// the list nothing opens.
func TestMemberMenuOpens(t *testing.T) {
	m := menuList(Options{ReturnLF: true}, 44, 20, bo())
	keys(m, "ctrl+j")
	if m.members.menu == nil {
		t.Error("ctrl+j, Return: no menu")
	}
	m = menuList(Options{}, 44, 20, bo())
	keys(m, "ctrl+j")
	if m.members.menu != nil {
		t.Error("ctrl+j, not Return: a menu")
	}
	m = menuList(Options{}, 44, 20)
	keys(m, "enter", "c")
	if m.members.menu != nil || !m.membersOpen() || m.notice != nil {
		t.Errorf("nobody: menu %v, bar %q", m.members.menu, noteText(m))
	}
}

// C2 (B2): with the cursor out of view, Enter and c bring its person into
// view and do no more, and the next one acts.
func TestMemberMenuOutOfView(t *testing.T) {
	below := func() (*Shell, string) {
		m, _, _ := memberShell(Options{}, 44, 4)
		openList(m)
		l := wroteHere(m, client.MembersRefused, numberedWrote(3)...)
		l.Err = tooLong()
		tellList(m, l)
		return m, "u0"
	}
	above := func() (*Shell, string) {
		m, _, _ := memberShell(Options{}, 30, 4)
		openList(m)
		l := listOf(m, numbered(3)...)
		l.Total = 5000
		tellList(m, l)
		keys(m, "G")
		return m, "u2"
	}
	for name, open := range map[string]func() (*Shell, string){"below": below, "above": above} {
		for _, k := range []string{"enter", "c"} {
			m, who := open()
			step(m, time.Second)
			if r, _ := onCursor(t, m); r >= 0 {
				t.Fatalf("%s: the person is in view", name)
			}
			if got := rawsOf(keys(m, k)); len(got) != 0 || m.members.menu != nil || m.notice != nil {
				t.Errorf("%s, %s: copied %q, menu %v", name, k, got, m.members.menu)
			}
			if r, id := onCursor(t, m); r < 0 || id != who || !m.members.moved {
				t.Errorf("%s, %s: row %d, on %q, want %q", name, k, r, id, who)
			}
			step(m, time.Second)
			cmd := keys(m, k)
			if k == "enter" && m.members.menu == nil || k == "c" && len(rawsOf(cmd)) == 0 {
				t.Errorf("%s, %s: the second did nothing", name, k)
			}
		}
	}
	// The first c on the cursor in view counts as a move.
	m := menuList(Options{}, 44, 20, bo())
	keys(m, "c")
	if !m.members.moved {
		t.Error("c: not moved")
	}
}

// C3 (B3): a held Enter opens no menu, and one after an Enter that did
// something does nothing.
func TestMemberMenuHeldEnter(t *testing.T) {
	held := func(m *Shell, times int) {
		for range times {
			step(m, 100*time.Millisecond)
			keys(m, "enter")
		}
	}
	var s *outbox
	open := func() *Shell {
		var m *Shell
		m, s, _ = memberShell(Options{}, 44, 20)
		openList(m)
		tellList(m, listOf(m, bo(), cy()))
		return m
	}
	m := open()
	held(m, 30)
	if m.members.menu != nil || !m.membersOpen() || len(m.draft) != 0 {
		t.Fatalf("held from /members: menu %v, draft %q", m.members.menu, string(m.draft))
	}
	step(m, time.Second)
	keys(m, "enter")
	if m.members.menu == nil {
		t.Error("after a rest: no menu")
	}
	// Two quick ones then mention.
	step(m, 100*time.Millisecond)
	keys(m, "enter")
	if m.membersOpen() || string(m.draft) != "@bo " {
		t.Errorf("two quick: draft %q", string(m.draft))
	}
	// j ends the wait.
	m = open()
	keys(m, "j", "enter")
	if m.members.menu == nil {
		t.Error("after j: no menu")
	}
	// A click and the wheel end it.
	for _, msg := range []tea.Msg{tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft}, wheelAt(tea.MouseWheelDown, 1, 1)} {
		m = open()
		feed(m, msg)
		keys(m, "enter")
		if m.members.menu == nil {
			t.Errorf("after %T: no menu", msg)
		}
	}
	// After a row chosen by Enter that copied, and after an Enter that only
	// brought the person into view.
	m = open()
	step(m, time.Second)
	keys(m, "enter", "j", "enter")
	if !m.membersOpen() || m.members.menu != nil {
		t.Fatalf("copy: %s", badges(m))
	}
	held(m, 10)
	if m.members.menu != nil {
		t.Error("held after a copy: a menu")
	}
	m, _, _ = memberShell(Options{}, 44, 4)
	openList(m)
	l := wroteHere(m, client.MembersRefused, numberedWrote(3)...)
	l.Err = tooLong()
	tellList(m, l)
	step(m, time.Second)
	keys(m, "enter")
	if r, _ := onCursor(t, m); r < 0 {
		t.Fatal("not revealed")
	}
	held(m, 10)
	if m.members.menu != nil {
		t.Error("held after a reveal: a menu")
	}
	// A question answered by Enter: Ctrl+C's, over the list, over the menu,
	// and once the list closed.
	for _, tc := range []struct {
		name   string
		before func(*Shell)
		after  func(*Shell)
	}{
		{"list", func(*Shell) {}, func(*Shell) {}},
		{"menu", func(m *Shell) { step(m, time.Second); keys(m, "enter") }, func(*Shell) {}},
		{"closed", func(*Shell) {}, func(m *Shell) {
			m.drafts[roomRef{0, "ops"}] = draftState{text: draftText{draft: []rune("unsent")}}
			m.cur = roomRef{0, "ops"}
			feed(m, attendTick{})
		}},
	} {
		m = open()
		feed(m, outboxOf(post(1, "hello", client.Queued)))
		tc.before(m)
		keys(m, "ctrl+c")
		tc.after(m)
		step(m, time.Second)
		keys(m, "enter")
		draft := string(m.draft)
		held(m, 5)
		if m.asking() || string(m.draft) != draft || m.members.menu != nil && tc.name != "menu" {
			t.Errorf("%s: asking %v, draft %q, menu %v", tc.name, m.asking(), m.draft, m.members.menu)
		}
		if tc.name == "menu" && (m.members.menu == nil || m.members.menu.sel != 0) {
			t.Errorf("menu: the held Enter chose")
		}
		if tc.name == "list" && m.members.menu != nil {
			t.Errorf("list: a menu")
		}
		if tc.name == "closed" {
			if m.membersOpen() || draft != "unsent" || len(s.posts) != 0 {
				t.Errorf("closed: open %v, draft %q, posts %v", m.membersOpen(), draft, s.posts)
			}
			step(m, enterAgain)
			if keys(m, "enter"); len(s.posts) != 1 {
				t.Errorf("closed: after a rest: posts %v", s.posts)
			}
		}
	}
}

// C4, C5 (B4, B5): the rows.
func TestMemberMenuRows(t *testing.T) {
	sys := person("~bot", "Bot", "online")
	me := person("lars", "Lars", "online")
	marked := person("aIice", "alice", "online")
	marked.LookAlike = true
	t.Run("joined", func(t *testing.T) {
		m := menuList(Options{}, 100, 30, bo(), marked, me, sys, dee())
		withMembers(m, "cy") // the index lacks bo: mention is there all the same
		for _, tc := range []struct{ id, want string }{
			{"bo", "Mention in your message; Copy @bo [c]"},
			{"aIice", "Mention in your message; Copy @aIice [≈] [c]"},
			{"lars", "Copy @lars [c]"},
			{"~bot", "Copy @~bot [c]"},
		} {
			personMenu(t, m, tc.id)
			if got := menuRows(m); got != tc.want {
				t.Errorf("%s: %q, want %q", tc.id, got, tc.want)
			}
			keys(m, "esc")
			step(m, time.Second)
		}
	})
	t.Run("you by the list", func(t *testing.T) {
		p := bo()
		p.You = true
		m := menuList(Options{}, 100, 30, p)
		keys(m, "enter")
		if got := menuRows(m); got != "Copy @bo [c]" {
			t.Errorf("%q", got)
		}
	})
	for _, src := range []client.MemberSource{client.MembersAsked, client.MembersWrote} {
		t.Run(fmt.Sprint("source ", src), func(t *testing.T) {
			m, _, _ := memberShell(Options{}, 100, 30)
			withMembers(m, "bo") // who wrote there
			openList(m)
			l := listOf(m, bo(), cy())
			l.Source = src
			tellList(m, l)
			step(m, time.Second)
			for _, tc := range []struct{ id, want string }{
				{"bo", "Mention in your message; Copy @bo [c]"},
				{"cy", "Copy @cy [c]"},
			} {
				personMenu(t, m, tc.id)
				if got := menuRows(m); got != tc.want {
					t.Errorf("%s: %q, want %q", tc.id, got, tc.want)
				}
				keys(m, "esc")
				step(m, time.Second)
			}
		})
	}
	t.Run("stay", func(t *testing.T) {
		m := menuList(Options{}, 100, 30, bo(), cy())
		personMenu(t, m, "bo")
		rows, screen := menuRows(m), m.members.menu
		p := bo()
		p.You, p.Name, p.LookAlike = true, "Robert", true
		l := listOf(m, cy(), p)
		l.Source = client.MembersWrote
		tellList(m, l)
		if m.members.menu != screen || menuRows(m) != rows {
			t.Errorf("rows %q, were %q", menuRows(m), rows)
		}
		if s := plainScreen(m); !strings.Contains(s, "─ Bo ─") {
			t.Errorf("the title changed:\n%s", s)
		}
	})
}

// C6 (B4, B6): the menu on a phone's width and in the box.
func TestMemberMenuGolden(t *testing.T) {
	marked := person("aIice", "alice", "online")
	marked.LookAlike = true
	shared := person("eli", "Eli", "online")
	shared.NameShared = true
	me := person("lars", "Lars", "online")
	me.You = true
	noName := client.ListedMember{UserID: "u_5512", Group: client.MembersOther}
	people := []client.ListedMember{bo(), marked, shared, me, noName}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		on   string
	}{
		{"phone", Options{}, 44, 24, "bo"},
		{"box", Options{}, 100, 30, "bo"},
		{"nocolor", Options{NoColor: true}, 100, 30, "eli"},
		{"ascii", Options{ASCII: true}, 44, 24, "aIice"},
		{"shared", Options{}, 44, 24, "eli"},
		{"marked", Options{}, 44, 24, "aIice"},
		{"noname", Options{}, 44, 24, "u_5512"},
		{"you", Options{}, 44, 24, "lars"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := menuList(tc.o, tc.w, tc.h, people...)
			personMenu(t, m, tc.on)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C7 (B4, B6): title and rows fit, and a marked ID keeps its whole mark.
func TestMemberMenuWidths(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	word := func(n int) string {
		letters := []string{"a", "b", "w", " ", "界", "é", "I"}
		var b strings.Builder
		for range n {
			b.WriteString(letters[r.IntN(len(letters))])
		}
		return b.String()
	}
	for range 600 {
		w := 30 + r.IntN(71)
		o := Options{ASCII: r.IntN(3) == 0}
		m, _, _ := memberShell(o, w, 20)
		listRooms(m, client.Room{ID: "general", Title: "r" + word(r.IntN(60)), Tracked: true})
		p := person("i"+word(r.IntN(50)), word(r.IntN(50)), "online")
		p.LookAlike = r.IntN(2) == 0
		p.NameShared = r.IntN(2) == 0
		openList(m)
		tellList(m, listOf(m, p))
		step(m, time.Second)
		keys(m, "enter")
		mm := m.members.menu
		if mm == nil {
			t.Fatalf("%d: no menu", w)
		}
		b, _, _ := m.memberMenuPlace(w, 20)
		title := m.memberTitle(&mm.p, b.bw-6, membersTall, membersTall)
		if title.Width() > b.bw-6 {
			t.Fatalf("%d: title %q is %d in %d", w, title, title.Width(), b.bw-6)
		}
		if p.LookAlike && !strings.Contains(title.String(), m.idMark()) {
			t.Fatalf("%d: title %q lost the mark (%q, %q)", w, title, p.Name, p.UserID)
		}
		for _, row := range mm.rows {
			l := m.memberMenuLine(row, false, b.bw-2)
			var s strings.Builder
			for _, sg := range l {
				s.WriteString(sg.text.String())
			}
			if l.width() != b.bw-2 {
				t.Fatalf("%d: row %q is %d cells", w, s.String(), l.width())
			}
			if p.LookAlike && row.act == memberCopy && !strings.Contains(s.String(), m.idMark()+" ") {
				t.Fatalf("%d: row %q lost the mark", w, s.String())
			}
		}
		checkGrid(t, m, w, 20)
	}
}

// C8 (B7): the box's place.
func TestMemberMenuPlace(t *testing.T) {
	m := menuList(Options{}, 44, 14, numbered(30)...)
	place := func() (box, int, int, int) {
		c := m.membersLayout(m.width, m.height)
		b, top, k := m.memberMenuPlace(m.width, m.height)
		return b, top, k, c.g.row0 + 1 + c.rowOf(m.members.cur) - m.membersTop(c)
	}
	keys(m, "enter")
	if b, _, _, ry := place(); b.y != ry+1 || b.x != 2 || b.bw != 40 {
		t.Errorf("first: box %+v, row %d", b, ry)
	}
	keys(m, "esc", "G")
	step(m, time.Second)
	keys(m, "enter")
	if b, _, k, ry := place(); b.y+b.bh != ry || k != 2 {
		t.Errorf("last: box %+v, row %d", b, ry)
	}
	// A list told that puts people before: it goes with the row.
	before, _, _, ry := place()
	p := append([]client.ListedMember{person("abe", "Abe", "online")}, numbered(30)...)
	tellList(m, listOf(m, p...))
	if after, _, _, ry2 := place(); m.members.menu == nil || after.y+after.bh != ry2 || ry2 != ry && after == before {
		t.Errorf("told: box %+v, row %d", after, ry2)
	}
	for h := 4; h <= 8; h++ {
		for _, on := range []string{"g", "G", "j"} {
			m := menuList(Options{}, 44, h, numbered(30)...)
			keys(m, on)
			step(m, time.Second)
			keys(m, "enter")
			if m.members.menu == nil {
				t.Fatalf("%d, %s: no menu", h, on)
			}
			for range 2 {
				b, top, k := m.memberMenuPlace(44, h)
				sel := m.members.menu.sel
				if sel < top || sel >= top+k || b.y < 0 || b.y+1+sel-top >= h-1 {
					t.Errorf("%d, %s: choice %d out of view: box %+v, top %d, %d rows", h, on, sel, b, top, k)
				}
				keys(m, "j")
			}
			checkGrid(t, m, 44, h)
		}
	}
	// At the bottom, with no room under or over the row.
	m = menuList(Options{}, 44, 6, bo(), cy(), dee())
	cursorTo(t, m, "cy")
	keys(m, "enter")
	if b, _, _, ry := place(); b.y+b.bh != 5 || ry+1+b.bh <= 5 || ry-b.bh >= 0 {
		t.Errorf("bottom: box %+v, row %d", b, ry)
	}
	// A resize places it anew.
	m = menuList(Options{}, 44, 30, numbered(30)...)
	keys(m, "enter")
	was, _, _ := m.memberMenuPlace(44, 30)
	resize(m, 100, 30)
	if now, _, _, ry := place(); now == was || now.y != ry+1 {
		t.Errorf("resize: box %+v, row %d", now, ry)
	}
}

// C9 (B8): the menu's keys, and every other key does nothing.
func TestMemberMenuKeys(t *testing.T) {
	people := []client.ListedMember{bo(), cy()}
	at := func() *Shell {
		m := menuList(Options{}, 100, 30, people...)
		keys(m, "enter")
		return m
	}
	m := at()
	for _, tc := range []struct {
		key string
		sel int
	}{
		{"j", 1}, {"j", 1}, {"k", 0}, {"k", 0}, {"down", 1}, {"up", 0}, {"ctrl+n", 1}, {"ctrl+p", 0}, {"J", 1}, {"K", 0},
	} {
		keys(m, tc.key)
		if m.members.menu == nil || m.members.menu.sel != tc.sel {
			t.Fatalf("%s: choice, want %d", tc.key, tc.sel)
		}
	}
	stack := badges(m)
	for _, k := range []string{"x", "a", "b", "g", "G", "space", "r", "i", "0", "3", "9", "/", "?", "tab", "backspace",
		"f1", "f2", "f3", "pgup", "pgdown", "left", "right", "alt+1", "alt+a", "ctrl+j", "ctrl+u"} {
		got := keys(m, k)
		if m.members.menu == nil || m.members.menu.sel != 0 || m.members.cur != 0 || badges(m) != stack || len(m.draft) != 0 || strings.Join(rawsOf(got), "") != "" {
			t.Fatalf("%s: menu %v, stack %s", k, m.members.menu, badges(m))
		}
	}
	for _, k := range []string{"c", "y", "C", "Y", "2"} {
		m := at()
		if got := strings.Join(rawsOf(keys(m, k)), ""); got == "" || m.members.menu != nil || !m.membersOpen() {
			t.Errorf("%s: no copy, %s", k, badges(m))
		}
	}
	m = at()
	keys(m, "1")
	if m.membersOpen() || string(m.draft) != "@bo " {
		t.Errorf("1: draft %q", string(m.draft))
	}
	for _, k := range []string{"esc", "q", "Q"} {
		m := at()
		keys(m, k)
		if m.members.menu != nil || !m.membersOpen() {
			t.Errorf("%s: %s", k, badges(m))
		}
	}
	for _, k := range []string{"ctrl+o", "ctrl+k"} {
		m := at()
		keys(m, k)
		if m.membersOpen() || m.members.menu != nil || m.top() != modeSwitch {
			t.Errorf("%s: %s", k, badges(m))
		}
	}
	var asked []int
	m = at()
	m.reconnect = func(i int) { asked = append(asked, i) }
	if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) || m.members.menu == nil {
		t.Errorf("ctrl+l: %s", badges(m))
	}
	if keys(m, "ctrl+t"); len(asked) == 0 || m.members.menu == nil {
		t.Errorf("ctrl+t: %v", asked)
	}
	feed(m, outboxOf(post(1, "hello", client.Queued)))
	keys(m, "ctrl+c")
	if !m.asking() || m.members.menu == nil {
		t.Fatalf("ctrl+c: %s", badges(m))
	}
	keys(m, "esc")
	if m.asking() || m.members.menu == nil {
		t.Errorf("ctrl+c, then no: %s", badges(m))
	}
	// Too small to draw: only the keys anywhere, Esc and q.
	for _, size := range [][2]int{{29, 20}, {44, 3}} {
		for _, k := range []string{"enter", "c", "j", "1"} {
			m := at()
			resize(m, size[0], size[1])
			got := keys(m, k)
			if m.members.menu == nil || m.members.menu.sel != 0 || strings.Join(rawsOf(got), "") != "" || len(m.draft) != 0 {
				t.Errorf("%v, %s: acted", size, k)
			}
		}
		for _, k := range []string{"esc", "q"} {
			m := at()
			resize(m, size[0], size[1])
			keys(m, k)
			if m.members.menu != nil || !m.membersOpen() {
				t.Errorf("%v, %s: %s", size, k, badges(m))
			}
		}
		// And in the list Enter and c do nothing.
		m := menuList(Options{}, 100, 30, people...)
		resize(m, size[0], size[1])
		got := keys(m, "enter", "c")
		if m.members.menu != nil || strings.Join(rawsOf(got), "") != "" || m.members.moved {
			t.Errorf("%v: the list acted", size)
		}
	}
}

// C10, C34 (B7, B16): the badge and the hints.
func TestMemberMenuBar(t *testing.T) {
	for _, w := range []int{44, 100} {
		m := menuList(Options{}, w, 20, bo())
		bar := func() string { return strings.TrimRight(statusBar(m), " ") }
		list := bar()
		keys(m, "enter")
		hint := "Esc"
		if w == 100 {
			hint = "↑↓ move · Enter · Esc"
		}
		if s := bar(); !strings.HasPrefix(s, " MENU ") || !strings.HasSuffix(s, hint) {
			t.Errorf("%d: %q", w, s)
		}
		keys(m, "esc")
		if s := bar(); s != list || !strings.HasPrefix(s, " MEMBERS ") {
			t.Errorf("%d: after: %q, was %q", w, s, list)
		}
		l := wroteHere(m, client.MembersNoAnswer, bo())
		tellList(m, l)
		if s := bar(); !strings.HasSuffix(s, "r try again · Esc close") {
			t.Errorf("%d: %q", w, s)
		}
	}
}

// C11 (B9), C1: taps and the wheel.
func TestMemberMenuTaps(t *testing.T) {
	at := func(t *testing.T) *Shell {
		m := menuList(Options{}, 100, 30, bo(), cy())
		personMenu(t, m, "bo")
		return m
	}
	cell := func(m *Shell, i int) (int, int) {
		b, top, _ := m.memberMenuPlace(m.width, m.height)
		return b.x + 4, b.y + 1 + i - top
	}
	m := at(t)
	x, y := cell(m, 1)
	if cmd := feed(m, tapAt(x, y)...); len(rawsOf(cmd)) == 0 || m.members.menu != nil || !m.membersOpen() {
		t.Errorf("copy row: %s", badges(m))
	}
	m = at(t)
	x, y = cell(m, 0)
	tapCell(m, x, y)
	if m.membersOpen() || string(m.draft) != "@bo " {
		t.Errorf("mention row: draft %q", string(m.draft))
	}
	m = at(t)
	b, _, _ := m.memberMenuPlace(100, 30)
	for _, c := range [][2]int{{b.x, b.y}, {b.x, b.y + 1}, {b.x + b.bw - 1, b.y + 1}, {b.x + 3, b.y}, {b.x + 3, b.y + b.bh - 1}} {
		tapCell(m, c[0], c[1])
		if m.members.menu == nil || m.members.menu.sel != 0 {
			t.Fatalf("border %v: closed", c)
		}
	}
	// The wheel moves the choice and not the list.
	top := m.members.top
	feed(m, wheelAt(tea.MouseWheelDown, 1, 1), wheelAt(tea.MouseWheelDown, 1, 1))
	if m.members.menu.sel != 1 || m.members.top != top || m.members.who != "bo" {
		t.Errorf("wheel down: choice %d, on %q", m.members.menu.sel, m.members.who)
	}
	feed(m, wheelAt(tea.MouseWheelUp, 1, 1), wheelAt(tea.MouseWheelUp, 1, 1))
	if m.members.menu.sel != 0 {
		t.Errorf("wheel up: choice %d", m.members.menu.sel)
	}
	// Outside, and on × close: the menu alone closes.
	cy, cf, _ := closeCells(t, m)
	for _, c := range [][2]int{{0, 0}, {cf, cy}} {
		m := at(t)
		tapCell(m, c[0], c[1])
		if m.members.menu != nil || !m.membersOpen() {
			t.Errorf("outside %v: menu %v, open %v", c, m.members.menu, m.membersOpen())
		}
	}
	// A press and its release.
	press := func(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }
	release := func(x, y int) tea.Msg { return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft} }
	for _, tc := range []struct {
		name    string
		between func(m *Shell)
	}{
		{"closed", func(m *Shell) { keys(m, "esc") }},
		{"closed and opened", func(m *Shell) { keys(m, "esc"); keys(m, "enter") }},
		{"the list closed", func(m *Shell) { m.cur = roomRef{0, "ops"}; feed(m, attendTick{}) }},
	} {
		m := at(t)
		x, y := cell(m, 0)
		feed(m, press(x, y))
		tc.between(m)
		feed(m, release(x, y))
		if len(m.draft) != 0 {
			t.Errorf("%s: draft %q", tc.name, string(m.draft))
		}
	}
	m = menuList(Options{}, 100, 30, bo(), person("cy", "Cy", "online"))
	row, first, _ := listCell(t, m, "Bo (@bo)")
	feed(m, press(first, row), release(first, row))
	if m.members.menu == nil {
		t.Error("the cursor's person: no menu")
	}
	// A press on a person, and the cursor moves to them by a key.
	m = menuList(Options{}, 100, 30, bo(), person("cy", "Cy", "online"))
	row, first, _ = listCell(t, m, "Cy (@cy)")
	feed(m, press(first, row))
	keys(m, "j")
	feed(m, release(first, row))
	if m.members.menu == nil || m.members.menu.p.UserID != "cy" {
		t.Error("moved to them: no menu")
	}
	// A press in the list, and the menu opens by Enter.
	m = menuList(Options{}, 100, 30, bo(), person("cy", "Cy", "online"))
	row, first, _ = listCell(t, m, "Cy (@cy)")
	feed(m, press(first, row))
	keys(m, "enter")
	feed(m, release(first, row))
	if m.members.menu == nil || m.members.menu.p.UserID != "bo" || m.members.who != "bo" {
		t.Error("opened under a press: it acted")
	}
}

// C11 (B10): a press within 500 ms of a menu that closed by itself does
// nothing in the list, also when its release comes after. In the room:
// TestMemberListGone.
func TestMemberMenuEarlyPress(t *testing.T) {
	m := menuList(Options{}, 100, 30, bo(), cy(), dee())
	personMenu(t, m, "bo")
	tellList(m, listOf(m, cy(), dee()))
	row, first, _ := listCell(t, m, "@dee")
	feed(m, tea.MouseClickMsg{X: first, Y: row, Button: tea.MouseLeft})
	step(m, settleTime)
	feed(m, tea.MouseReleaseMsg{X: first, Y: row, Button: tea.MouseLeft})
	if m.members.menu != nil || m.members.who != "cy" {
		t.Errorf("the release acted: menu %v, on %q", m.members.menu, m.members.who)
	}
	if tapCell(m, first, row); m.members.who != "dee" {
		t.Errorf("a tap after the wait: on %q", m.members.who)
	}
}

// C12 (B10): the menu closes by itself.
func TestMemberMenuCloses(t *testing.T) {
	told := func(people ...client.ListedMember) func(m *Shell) {
		return func(m *Shell) { tellList(m, listOf(m, people...)) }
	}
	for _, tc := range []struct {
		name string
		by   func(m *Shell)
	}{
		{"left", told(cy(), dee())},
		{"new ID", told(person("bo2", "Bo", "online"), cy(), dee())},
		{"asking", func(m *Shell) {
			l := listOf(m)
			l.Source, l.Asking = client.MembersAsked, true
			tellList(m, l)
		}},
		{"empty", told()},
		{"another user", func(m *Shell) { feed(m, signedInAs("eve")) }},
	} {
		at := func() *Shell {
			m := menuList(Options{}, 100, 30, bo(), cy(), dee())
			personMenu(t, m, "bo")
			tc.by(m)
			if m.members.menu != nil || !m.membersOpen() || m.notice != nil && tc.name != "another user" {
				t.Fatalf("%s: menu %v, bar %q", tc.name, m.members.menu, noteText(m))
			}
			m.notice = nil
			return m
		}
		m := at()
		was := m.members.cur
		for _, k := range []string{"enter", "c", "1", "esc", "q"} {
			step(m, 50*time.Millisecond)
			if got := keys(m, k); strings.Join(rawsOf(got), "") != "" || m.members.menu != nil || !m.membersOpen() || len(m.draft) != 0 || m.members.cur != was {
				t.Errorf("%s, %s: acted", tc.name, k)
			}
		}
		if len(m.members.people()) > 0 {
			row, first, _ := listCell(t, m, "@cy")
			tapCell(m, first, row)
			if m.members.menu != nil || m.members.cur != was {
				t.Errorf("%s: the tap acted", tc.name)
			}
		}
		step(m, settleTime)
		keys(m, "esc")
		if m.membersOpen() {
			t.Errorf("%s: Esc after the wait", tc.name)
		}
		// A key not meant for it ends the wait.
		m = at()
		keys(m, "space", "esc")
		if m.membersOpen() {
			t.Errorf("%s: Esc after Space", tc.name)
		}
	}
	// Under Ctrl+C's question: the menu closes, and the question has its
	// keys.
	m := menuList(Options{}, 100, 30, bo(), cy())
	personMenu(t, m, "bo")
	feed(m, outboxOf(post(1, "hello", client.Queued)))
	keys(m, "ctrl+c")
	tellList(m, listOf(m, cy()))
	if m.members.menu != nil || !m.asking() {
		t.Fatalf("under the question: menu %v, %s", m.members.menu, badges(m))
	}
	keys(m, "n")
	if m.asking() {
		t.Error("the question kept no key")
	}
}

// roomState is what a key or a tap in the room may change.
func roomState(m *Shell) string {
	return fmt.Sprint(badges(m), m.cur, m.pos(), string(m.draft), m.pv.hasSel, m.pv.sel, m.msgMenu != nil)
}

// C13 (B10, B11): the list closes by itself: another room comes into view.
func TestMemberListGone(t *testing.T) {
	ops := roomRef{0, "ops"}
	gone := func(t *testing.T, menu bool, mode string) (*Shell, *outbox) {
		t.Helper()
		m, s, _ := memberShell(Options{}, 100, 30)
		feed(m, replyView(m, adaRec, bobRec))
		if mode == "messages" {
			keys(m, "up")
		}
		m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
		m.push(modeMembers)
		tellList(m, listOf(m, bo()))
		if menu {
			keys(m, "enter")
		}
		// The draft of the room shown next, and its messages.
		m.drafts[ops] = draftState{text: draftText{draft: []rune("unsent")}}
		m.cur = ops
		feed(m, attendTick{})
		feed(m, replyView(m, adaRec, bobRec))
		if m.membersOpen() || string(m.draft) != "unsent" {
			t.Fatalf("open %v, draft %q", m.membersOpen(), string(m.draft))
		}
		return m, s
	}
	for _, menu := range []bool{false, true} {
		for _, mode := range []string{"input", "messages"} {
			m, s := gone(t, menu, mode)
			was := roomState(m)
			keys(m, "enter")
			if len(s.posts) != 0 || roomState(m) != was {
				t.Errorf("menu %v, %s: posts %v, %s, was %s", menu, mode, s.posts, roomState(m), was)
			}
			step(m, settleTime)
			keys(m, "enter")
			if mode == "input" && len(s.posts) != 1 {
				t.Errorf("menu %v: after the wait: posts %v", menu, s.posts)
			}
			if mode == "messages" && m.msgMenu == nil {
				t.Errorf("menu %v: after the wait: no menu on the message", menu)
			}
		}
	}
	for _, mode := range []string{"input", "messages"} {
		for name, tc := range map[string]struct {
			x, y  int
			acted func(m *Shell) bool
		}{
			"pane":    {40, 22, func(m *Shell) bool { return m.top() == modeSelection && m.pv.hasSel }},
			"sidebar": {2, 4, func(m *Shell) bool { return m.cur == roomRef{0, "general"} }},
			"input":   {4, 28, func(m *Shell) bool { return m.top() == modeInput && m.pos() == 2 }},
		} {
			m, _ := gone(t, true, mode)
			was := roomState(m)
			tapCell(m, tc.x, tc.y)
			if roomState(m) != was {
				t.Errorf("%s, %s: a tap acted: %s, was %s", mode, name, roomState(m), was)
			}
			// Pressed in the wait, released after it.
			feed(m, tea.MouseClickMsg{X: tc.x, Y: tc.y, Button: tea.MouseLeft})
			step(m, settleTime)
			feed(m, tea.MouseReleaseMsg{X: tc.x, Y: tc.y, Button: tea.MouseLeft})
			if roomState(m) != was {
				t.Errorf("%s, %s: the release acted: %s, was %s", mode, name, roomState(m), was)
			}
			tapCell(m, tc.x, tc.y)
			if roomState(m) == was || !tc.acted(m) {
				t.Errorf("%s, %s: a tap after the wait: %s, was %s", mode, name, roomState(m), was)
			}
		}
	}
}

// C13 (B10, B11): so too where the session ends under the list.
func TestMemberListGoneWithTheSession(t *testing.T) {
	for name, ev := range map[string]tea.Msg{"signed out": state(client.SignedOut, ""), "closed": state(client.Closed, "")} {
		for _, menu := range []bool{false, true} {
			m, s, _ := memberShell(Options{}, 100, 30)
			showList(m, bo())
			if menu {
				keys(m, "enter")
			}
			m.draft = []rune("unsent")
			feed(m, ev)
			if m.membersOpen() || m.members.menu != nil {
				t.Fatalf("%s, menu %v: %s", name, menu, badges(m))
			}
			was := roomState(m)
			ks := []string{"enter"}
			if menu {
				ks = []string{"enter", "c", "1", "j"}
			}
			said := noteText(m)
			for _, k := range ks {
				if keys(m, k); roomState(m) != was || len(s.posts) != 0 || noteText(m) != said {
					t.Errorf("%s, menu %v, %s: posts %v, bar %q, %s, was %s", name, menu, k, s.posts, noteText(m), roomState(m), was)
				}
			}
			step(m, settleTime)
			if keys(m, "x"); string(m.draft) == "unsent" {
				t.Errorf("%s, menu %v: x after the wait did nothing", name, menu)
			}
		}
	}
}

// C14 (B12): a mention, and the spaces around it.
func TestMemberMention(t *testing.T) {
	for _, tc := range []struct{ draft, want string }{
		{"|", "@bo |"},
		{"|hi", "@bo |hi"},
		{"hi|", "hi @bo |"},
		{"hi |", "hi @bo |"},
		{"hi (|", "hi (@bo |"},
		{"hi| there", "hi @bo |there"},
		{"hi |there", "hi @bo |there"},
		{"a|b", "a @bo |b"},
		{"a|\nb", "a @bo\n|b"},
	} {
		for _, mode := range []string{"input", "messages", "rooms"} {
			m, _, _ := memberShell(Options{}, 100, 30)
			feed(m, replyView(m, adaRec, bobRec))
			loadDraft(m, tc.draft)
			switch mode {
			case "messages":
				m.push(modeSelection)
			case "rooms":
				m.push(modeSelection)
				m.push(modeRooms)
			}
			was, at := string(m.draft), m.pos()
			m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
			m.push(modeMembers)
			tellList(m, listOf(m, bo()))
			keys(m, "enter", "enter")
			before, after, _ := strings.Cut(tc.want, "|")
			if string(m.draft) != before+after || m.pos() != len([]rune(before)) {
				t.Errorf("%q in %s: %q at %d, want %q", tc.draft, mode, string(m.draft), m.pos(), tc.want)
			}
			if m.top() != modeInput || m.members.menu != nil || m.membersOpen() || m.compShown() {
				t.Errorf("%q in %s: %s, popup %v", tc.draft, mode, badges(m), m.compShown())
			}
			keys(m, "ctrl+z")
			if string(m.draft) != was || m.pos() != at {
				t.Errorf("%q in %s: undo: %q at %d", tc.draft, mode, string(m.draft), m.pos())
			}
		}
	}
	// A reply stays.
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	reply := m.reply
	if !m.replying() {
		t.Fatal("no reply")
	}
	m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
	m.push(modeMembers)
	tellList(m, listOf(m, bo()))
	keys(m, "enter", "enter")
	if m.membersOpen() || !m.replying() || m.reply != reply {
		t.Errorf("reply %v, was %v", m.reply, reply)
	}
}

// C15 (B12): a mention makes the room your choice and ends a follow.
func TestMemberMentionEndsFollows(t *testing.T) {
	for _, by := range []string{"key", "tap"} {
		m := menuList(Options{}, 100, 30, bo())
		keys(m, "enter")
		m.moved, m.following = false, true
		m.jf = &joinFollow{srv: 0, room: "ops", key: 7, keyed: true, replied: true}
		if by == "key" {
			keys(m, "enter")
		} else {
			b, _, _ := m.memberMenuPlace(100, 30)
			tapCell(m, b.x+4, b.y+1)
		}
		if string(m.draft) != "@bo " || !m.moved || m.following || m.jf != nil {
			t.Errorf("%s: draft %q, moved %v, following %v, follow %v", by, string(m.draft), m.moved, m.following, m.jf)
		}
	}
}

// pickIn mentions p by the member list's menu in the text in view, whatever
// it is; the people index never holds p.
func pickIn(t *testing.T, m *Shell, p client.ListedMember) {
	t.Helper()
	withMembers(m, "cy")
	m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
	m.push(modeMembers)
	tellList(m, listOf(m, p))
	keys(m, "enter", "enter")
	if m.membersOpen() || !strings.Contains(string(m.draft), "@"+p.UserID) {
		t.Fatalf("not picked: draft %q, bar %q", string(m.draft), noteText(m))
	}
	step(m, time.Second)
}

// drawnMentions are the IDs the input draws as mentions.
func drawnMentions(m *Shell) []string {
	var ids []string
	for _, sp := range m.mentionSpans(m.draft) {
		ids = append(ids, string(m.draft[sp.from+1:sp.to]))
	}
	return ids
}

// wantPick checks that the text in view mentions ids, drawn and sent alike.
func wantPick(t *testing.T, m *Shell, what string, ids ...string) {
	t.Helper()
	sent := m.sentMentions(m.cur.srv, m.cur.id, string(m.draft), m.draftMarkdown())
	if got := drawnMentions(m); !slices.Equal(got, ids) || !slices.Equal(sent, ids) {
		t.Errorf("%s: %q draws %q and sends %q, want %q", what, string(m.draft), got, sent, ids)
	}
}

func typeWord(m *Shell, s string) {
	keys(m, typed(s)...)
	keys(m, "space") // no list stays open on it
}

// C16 (B12, B23; spec 3.5.5): someone picked is in the message's mentions and
// drawn as one, also when the people index never holds them; one typed by
// hand, or a pick's token once the message went, goes by the index.
func TestMemberPickIsMentioned(t *testing.T) {
	sentOnce := func(t *testing.T, m *Shell, s *outbox, want ...string) {
		t.Helper()
		if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, want) {
			t.Fatalf("posts %+v, want mentions %q; bar %q", s.posts, want, noteText(m))
		}
		typeWord(m, "@bo")
		wantPick(t, m, "typed in the next one")
	}
	t.Run("a post", func(t *testing.T) {
		m, s, _ := memberShell(Options{}, 100, 30)
		pickIn(t, m, bo())
		typeWord(m, "@cy @dee")
		wantPick(t, m, "the draft", "bo", "cy")
		keys(m, "enter")
		sentOnce(t, m, s, "bo", "cy")
	})
	t.Run("a // line", func(t *testing.T) {
		m, s, _ := memberShell(Options{}, 100, 30)
		typeWord(m, "//x")
		pickIn(t, m, bo())
		if got := drawnMentions(m); !slices.Equal(got, []string{"bo"}) {
			t.Errorf("drawn %q", got)
		}
		keys(m, "enter")
		sentOnce(t, m, s, "bo")
	})
	t.Run("with files", func(t *testing.T) {
		m, s, d := severalShell(t, Options{}, 100, 30, pngs(2)...)
		pasteAll(t, m, d.paths(pngs(2)...))
		pickIn(t, m, bo())
		wantPick(t, m, "the draft", "bo")
		keys(m, "enter")
		if len(s.posts) != 1 || len(s.posts[0].Files) != 2 {
			t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
		}
		sentOnce(t, m, s, "bo")
	})
	t.Run("a caption", func(t *testing.T) {
		m, s, _ := uploadShell(t, Options{}, 100, 30)
		typeWord(m, "/upload a.png see")
		pickIn(t, m, bo())
		if got := drawnMentions(m); !slices.Equal(got, []string{"bo"}) {
			t.Errorf("drawn %q", got)
		}
		lookDone(t, m, keys(m, "enter"))
		answerY(m)
		sentOnce(t, m, s, "bo")
	})
	t.Run("asked to join first", func(t *testing.T) {
		m, s, _, _ := joiningShell(t, Options{}, 100, 30)
		pickIn(t, m, bo())
		keys(m, "enter")
		if m.confirm == nil || len(s.posts) != 0 {
			t.Fatalf("no question: bar %q", noteText(m))
		}
		answerY(m)
		if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"bo"}) {
			t.Errorf("posts %+v", s.posts)
		}
	})
	t.Run("an edit", func(t *testing.T) {
		m, _, l := editShell(Options{}, 100, 30)
		typeWord(m, "@bo by hand")
		keys(m, "esc")
		editOnAda(m)
		pickIn(t, m, bo())
		wantPick(t, m, "the edit", "bo")
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].mentions, []string{"bo"}) {
			t.Fatalf("saves %+v, bar %q", l.calls, noteText(m))
		}
		if m.editing() {
			t.Fatal("still editing")
		}
		wantPick(t, m, "the draft set aside")
	})
	t.Run("typed by hand", func(t *testing.T) {
		m, s, _ := memberShell(Options{}, 100, 30)
		withMembers(m, "cy")
		typeWord(m, "@bo @cy")
		wantPick(t, m, "the draft", "cy")
		keys(m, "enter")
		if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"cy"}) {
			t.Errorf("posts %+v", s.posts)
		}
	})
	t.Run("in an escape", func(t *testing.T) { // N202 holds for a pick too
		m, _, _ := memberShell(Options{}, 100, 30)
		keys(m, typed("&#27;]0;")...)
		m.change(undoOwn, len(m.draft), len(m.draft), []rune("@bo"))
		m.pick("bo")
		wantPick(t, m, "hidden")
	})
}

// C16 (B23): each row of the brief's table "What a remembered pick does" but
// those on sending, which are above.
func TestMemberPickStaysWithTheText(t *testing.T) {
	gen, ops := roomRef{0, "general"}, roomRef{0, "ops"}
	picked := func(t *testing.T) (*Shell, *outbox) {
		t.Helper()
		m, s, _ := memberShell(Options{}, 100, 30)
		pickIn(t, m, bo())
		return m, s
	}
	t.Run("a refused send", func(t *testing.T) {
		m, s := picked(t)
		s.err = errors.New("boom")
		keys(m, "enter")
		wantPick(t, m, "refused", "bo")
		keys(m, "enter")
		if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"bo"}) {
			t.Errorf("posts %+v", s.posts)
		}
	})
	t.Run("deleted by keys and back", func(t *testing.T) {
		for _, ks := range [][]string{
			{"backspace", "backspace", "ctrl+z"},
			{"ctrl+w", "ctrl+z"},
			{"ctrl+u", "ctrl+z"},
			{"ctrl+u", "ctrl+y"},
			{"ctrl+w", "ctrl+y"},
			{"ctrl+a", "ctrl+k", "ctrl+y"},
		} {
			m, _ := picked(t)
			keys(m, ks[:len(ks)-1]...)
			wantPick(t, m, fmt.Sprint(ks, " before the last"))
			keys(m, ks[len(ks)-1])
			wantPick(t, m, fmt.Sprint(ks), "bo")
		}
		// Ctrl+Z past the pick takes it back too.
		m, _ := picked(t)
		keys(m, "ctrl+z")
		typeWord(m, "@bo")
		wantPick(t, m, "typed after the pick was undone")
		// Ctrl+Y after another message went; not in another room, where the
		// ID was not picked.
		m, s := picked(t)
		keys(m, "ctrl+u")
		typeWord(m, "first")
		keys(m, "enter")
		if len(s.posts) != 1 || len(s.posts[0].Mentions) != 0 {
			t.Fatalf("posts %+v", s.posts)
		}
		goRoom(m, ops)
		keys(m, "ctrl+y")
		if string(m.draft) != "@bo " || len(m.picks) != 0 {
			t.Errorf("in #ops: %q, picks %q", string(m.draft), m.picks)
		}
		goRoom(m, gen)
		keys(m, "ctrl+y")
		wantPick(t, m, "put back later", "bo")
		// What is put back brings only whom it names.
		m, _ = picked(t)
		typeWord(m, "word")
		keys(m, "ctrl+w", "enter", "ctrl+y")
		typeWord(m, " @bo")
		wantPick(t, m, "another word put back")
		// One typed by hand is nobody's pick when it is put back.
		m, _, _ = memberShell(Options{}, 100, 30)
		typeWord(m, "@bo")
		keys(m, "ctrl+u", "ctrl+y")
		if string(m.draft) != "@bo " {
			t.Fatalf("put back %q", string(m.draft))
		}
		wantPick(t, m, "typed by hand and put back")
		// A pick made after an undo leaves what Ctrl+Y holds as it was.
		m, _, _ = memberShell(Options{}, 100, 30)
		for _, id := range []string{"p1", "p2", "p3", "p4"} {
			pickIn(t, m, person(id, id, "online"))
		}
		keys(m, "ctrl+u", "ctrl+z", "ctrl+z")
		if string(m.draft) != "@p1 @p2 @p3 " {
			t.Fatalf("undone to %q", string(m.draft))
		}
		pickIn(t, m, person("p5", "p5", "online"))
		keys(m, "ctrl+y")
		if string(m.draft) != "@p1 @p2 @p3 @p5 @p1 @p2 @p3 @p4 " {
			t.Fatalf("put back to %q", string(m.draft))
		}
		sent := m.sentMentions(m.cur.srv, m.cur.id, string(m.draft), m.draftMarkdown())
		if got := drawnMentions(m); len(got) != 8 || !slices.Equal(sent, []string{"p1", "p2", "p3", "p5", "p4"}) {
			t.Errorf("put back after another pick: draws %q and sends %q", got, sent)
		}
	})
	t.Run("set aside and back", func(t *testing.T) {
		m, _ := picked(t)
		goRoom(m, ops)
		typeWord(m, "@bo")
		if len(m.picks) != 0 {
			t.Errorf("#ops has the picks %q", m.picks)
		}
		goRoom(m, gen)
		wantPick(t, m, "another room", "bo")

		for _, tc := range []struct {
			name string
			open func(m *Shell)
		}{
			{"an edit", func(m *Shell) { m.toInput(); keys(m, "esc"); editOnAda(m) }},
			{"a title", func(m *Shell) { m.openTitle(&m.items()[len(m.items())-1]) }},
			{"the command line", func(m *Shell) { m.openSlash(); m.comp.closed = true }},
		} {
			m, _, _ := editShell(Options{}, 100, 30)
			pickIn(t, m, bo())
			was := string(m.draft)
			tc.open(m)
			if string(m.draft) == was || len(m.picks) != 0 {
				t.Fatalf("%s: draft %q, picks %q", tc.name, string(m.draft), m.picks)
			}
			for range 3 {
				if string(m.draft) != was {
					keys(m, "esc")
				}
			}
			if string(m.draft) != was {
				t.Fatalf("%s: draft %q", tc.name, string(m.draft))
			}
			wantPick(t, m, tc.name, "bo")
		}
	})
	t.Run("the input history", func(t *testing.T) {
		m, _, _ := memberShell(Options{}, 100, 30)
		typeWord(m, "say @bo")
		keys(m, "enter")
		pickIn(t, m, bo())
		keys(m, "ctrl+r", "esc")
		wantPick(t, m, "looked at", "bo")
		keys(m, "ctrl+r", "enter")
		if string(m.draft) != "say @bo " {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantPick(t, m, "a line of it")
		keys(m, "ctrl+z")
		wantPick(t, m, "back from it", "bo")
	})
	t.Run("joined with text typed with no room", func(t *testing.T) {
		m, _, _ := memberShell(Options{}, 100, 30)
		m.drafts = map[roomRef]draftState{}
		pickIn(t, m, bo())
		m.drafts[ops] = draftState{text: m.draftText}
		m.clearText()
		typeWord(m, "@bo below")
		m.draftAt = roomRef{0, ""}
		goRoom(m, ops)
		if string(m.draft) != "@bo \n@bo below " || !slices.Equal(m.picks, []string{"bo"}) {
			t.Errorf("draft %q, picks %q", string(m.draft), m.picks)
		}
	})
	t.Run("the editor", func(t *testing.T) {
		m, e, _ := inEditor(t, "")
		pickIn(t, m, bo())
		keys(m, "ctrl+g")
		e.ret("hello @bo and more\n")
		wantPick(t, m, "back from it", "bo")
		// Its place gone meanwhile: Ctrl+Y brings it.
		keys(m, "ctrl+g")
		m.clearText()
		e.ret("again @bo\n")
		*e.now = e.now.Add(time.Minute)
		keys(m, "ctrl+y", "space")
		wantPick(t, m, "by Ctrl+Y", "bo")
	})
	t.Run("another text in its place", func(t *testing.T) {
		m, _ := picked(t)
		keys(m, "ctrl+u")
		typeWord(m, "/mouse")
		keys(m, "enter")
		typeWord(m, "@bo")
		wantPick(t, m, "after a command")

		// An /add-server line that was the whole draft leaves it when the
		// sign-in is done, in view or set aside.
		const line = "/add-server chat.example.org"
		for _, tc := range []struct {
			name        string
			aside, back func(m *Shell)
		}{
			{"in view", func(*Shell) {}, func(*Shell) {}},
			{"under a command line", func(m *Shell) { m.openSlash() }, func(m *Shell) { m.escSlash(); m.settleSlash(true) }},
			{"under an edit", func(m *Shell) { keys(m, "esc"); editOnAda(m) }, func(m *Shell) { m.endEdit() }},
			{"in another room", func(m *Shell) { goRoom(m, ops) }, func(m *Shell) { goRoom(m, gen) }},
			{
				"under an edit in another room",
				func(m *Shell) { keys(m, "esc"); editOnAda(m); goRoom(m, ops) },
				func(m *Shell) { goRoom(m, gen); m.endEdit() },
			},
		} {
			m, _, _ := editShell(Options{}, 100, 30)
			pickIn(t, m, bo())
			keys(m, "ctrl+u")
			m.insert(line)
			m.comp.closed = true
			tc.aside(m)
			m.addDone(&addLine{text: line, at: gen}, -1, SignInOutcome{})
			tc.back(m)
			if len(m.draft) != 0 {
				t.Fatalf("%s: draft %q", tc.name, string(m.draft))
			}
			m.toInput()
			typeWord(m, "@bo")
			if string(m.draft) != "@bo " {
				t.Fatalf("%s: typed %q", tc.name, string(m.draft))
			}
			wantPick(t, m, tc.name+", after /add-server ran")
		}
		// The same where the command line itself held the pick.
		m, _, _ = memberShell(Options{}, 100, 30)
		m.openSlash()
		pickIn(t, m, bo())
		keys(m, "ctrl+w")
		for len(m.draft) > 1 {
			keys(m, "backspace")
		}
		m.insert(line[1:])
		m.comp.closed = true
		if m.slash == nil || string(m.draft) != line || len(m.picks) == 0 {
			t.Fatalf("no command line: %q, picks %q", string(m.draft), m.picks)
		}
		m.addDone(&addLine{text: line, at: gen}, -1, SignInOutcome{})
		if len(m.draft) != 0 {
			t.Fatalf("the command line: %q", string(m.draft))
		}
		typeWord(m, "@bo")
		wantPick(t, m, "the command line, after /add-server ran")
	})
	t.Run("text put in beside it", func(t *testing.T) {
		m, _ := picked(t)
		feed(m, outboxOf(denied(post(7, "lost", client.Failed))))
		keys(m, "esc", "G", "e")
		if string(m.draft) != "lost\n@bo " {
			t.Fatalf("draft %q, %s, bar %q", string(m.draft), badges(m), noteText(m))
		}
		wantPick(t, m, "an unsent message before it", "bo")

		m, _, _ = editShell(Options{}, 100, 30, bobRec)
		feed(m, outboxOf(failed(saveOf(1, "lost", client.Failed), client.Expired)))
		m.discard = func(int, uint64) (client.OutboxEntry, bool) { return saveOf(1, "lost", client.Failed), true }
		pickIn(t, m, bo())
		keys(m, "esc", "G", "e")
		if m.editing() || string(m.draft) != "lost\n@bo " {
			t.Fatalf("draft %q, %s, bar %q", string(m.draft), badges(m), noteText(m))
		}
		wantPick(t, m, "an unsaved edit before it", "bo")

		m, _, _ = severalUnsent(t, "lost", pngs(2)...)
		m.toInput()
		pickIn(t, m, bo())
		keys(m, "esc", "G")
		editIt(t, m)
		if string(m.draft) != "lost\n@bo " {
			t.Fatalf("draft %q, %s, bar %q", string(m.draft), badges(m), noteText(m))
		}
		wantPick(t, m, "an unsent message with files before it", "bo")
	})
	t.Run("a line that ran taken from it", func(t *testing.T) {
		const line = "/add-server chat.example.org"
		for name, aside := range map[string]func(m *Shell) func(m *Shell){
			"in view": func(*Shell) func(*Shell) { return nil },
			"under a line": func(m *Shell) func(*Shell) {
				m.openSlash()
				return func(m *Shell) { m.escSlash(); m.settleSlash(true) }
			},
			"under an edit": func(m *Shell) func(*Shell) {
				keys(m, "esc")
				editOnAda(m)
				return func(m *Shell) { m.endEdit() }
			},
			"in another room": func(m *Shell) func(*Shell) {
				goRoom(m, ops)
				return func(m *Shell) { goRoom(m, gen) }
			},
			"under an edit in another room": func(m *Shell) func(*Shell) {
				keys(m, "esc")
				editOnAda(m)
				goRoom(m, ops)
				return func(m *Shell) { goRoom(m, gen); m.endEdit() }
			},
		} {
			m, _, _ := editShell(Options{}, 100, 30)
			pickIn(t, m, bo())
			m.insert("\n" + line)
			m.comp.closed = true
			back := aside(m)
			m.addDone(&addLine{text: line, at: gen}, -1, SignInOutcome{})
			if back != nil {
				back(m)
			}
			if string(m.draft) != "@bo " {
				t.Fatalf("%s: draft %q", name, string(m.draft))
			}
			wantPick(t, m, name, "bo")
		}
	})
	t.Run("the people index", func(t *testing.T) {
		m, _ := picked(t)
		withMembers(m, "cy", "bo")
		wantPick(t, m, "learns of them", "bo")
		withMembers(m, "cy")
		wantPick(t, m, "they leave", "bo")
	})
}

// B23: the cache of the highlight does not hide a new pick.
func TestMemberPickRescans(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	withMembers(m, "cy")
	typeWord(m, "@bo")
	_ = m.View()
	m.pick("bo")
	wantPick(t, m, "picked with the text as it was", "bo")
	n := m.mentions.scans
	for range 5 {
		_ = m.View()
	}
	if m.mentions.scans != n {
		t.Errorf("%d scans in 5 draws", m.mentions.scans-n)
	}
}

// C17 (B13): an edit takes the mention; a thread's title refuses it.
func TestMemberMentionEditAndTitle(t *testing.T) {
	over := func(m *Shell) {
		m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
		m.push(modeMembers)
		tellList(m, listOf(m, bo()))
		keys(m, "enter", "enter")
	}
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, typed("half")...)
	keys(m, "esc")
	editOnAda(m)
	over(m)
	if !m.editing() || string(m.draft) != adaRec.text+" @bo " || string(m.edit.aside.text.draft) != "half" || m.membersOpen() {
		t.Errorf("edit: draft %q, aside %q", string(m.draft), string(m.edit.aside.text.draft))
	}
	m, _, _ = titleShell(Options{}, 100, 30)
	keys(m, typed("half")...)
	onBob(m)
	keys(m, "t")
	if !m.titling() {
		t.Fatalf("no title: %q", noteText(m))
	}
	title, aside := string(m.draft), string(m.edit.aside.text.draft)
	over(m)
	if !m.titling() || string(m.draft) != title || string(m.edit.aside.text.draft) != aside || !m.membersOpen() || m.members.menu != nil ||
		noteText(m) != "finish or Esc the thread title first" {
		t.Errorf("title: draft %q, bar %q, %s", string(m.draft), noteText(m), badges(m))
	}
}

// C18 (B14): a mention that can't be written.
func TestMemberMentionRefused(t *testing.T) {
	long := strings.Repeat("a", maxDraft-2)
	for _, tc := range []struct{ id, draft, want string }{
		{"b\u200bo", "x", "! this ID holds characters that cannot be typed safely; not inserted"},
		{"b o", "x", "! this user's ID cannot be written as @id; not inserted"},
		{"bo!", "x", "! this user's ID cannot be written as @id; not inserted"},
		{"bo", long, "! the input is full; not inserted"},
	} {
		m, _, _ := memberShell(Options{}, 100, 30)
		m.draft = []rune(tc.draft)
		m.setPos(len(m.draft))
		m.members = membersView{ref: m.cur, open: true, row: memberRowNone}
		m.push(modeMembers)
		tellList(m, listOf(m, person(tc.id, "Bo", "online")))
		keys(m, "enter", "enter")
		if noteText(m) != tc.want || string(m.draft) != tc.draft || !m.membersOpen() || m.members.menu != nil {
			t.Errorf("%q: bar %q, %s", tc.id, noteText(m), badges(m))
		}
	}
}

// C19 (B15): what is copied, from the menu and by c.
func TestMemberCopy(t *testing.T) {
	long := strings.Repeat("x", 400)
	marked := person("aIice", "alice", "online")
	marked.LookAlike = true
	for _, tc := range []struct {
		p    client.ListedMember
		bar  string
		keys [][]string
	}{
		{bo(), "copied @bo", nil},
		{marked, "copied @aIice [≈]", nil},
		{person(long, "Bo", "online"), "copied @" + strings.Repeat("x", memberIDCut-1) + "…", nil},
	} {
		for _, ks := range [][]string{{"c"}, {"enter", "c"}, {"enter", "2"}} {
			m := menuList(Options{}, 100, 30, tc.p)
			cmd := keys(m, ks...)
			copies(t, cmd, "@"+tc.p.UserID)
			got := noteText(m)
			if tc.p.UserID == long {
				if !strings.HasPrefix(got, tc.bar) {
					t.Errorf("%v: bar %q", ks, got)
				}
			} else if got != tc.bar {
				t.Errorf("%v: bar %q, want %q", ks, got, tc.bar)
			}
			if !m.membersOpen() || m.members.menu != nil {
				t.Errorf("%v: %s", ks, badges(m))
			}
		}
	}
	for _, tc := range []struct{ id, bar string }{
		{"b\u200bo", "! this ID holds characters that cannot be typed safely; not copied"},
		{strings.Repeat("y", 200_000), "too large to copy"},
	} {
		m := menuList(Options{}, 100, 30, person(tc.id, "Bo", "online"))
		cmd := keys(m, "c")
		silent(t, cmd)
		if noteText(m) != tc.bar {
			t.Errorf("bar %q, want %q", noteText(m), tc.bar)
		}
	}
}

// C19 (B15): on every width the words of a copy fit the bar, and a marked
// ID keeps its whole mark.
func TestMemberCopyNarrow(t *testing.T) {
	for _, o := range []Options{{}, {ASCII: true}} {
		for _, id := range []string{"aIice", "aIice.long", "aIice.longer.id.of.x", "界界界界界界界界界界界界", strings.Repeat("x", 400)} {
			for _, marked := range []bool{false, true} {
				for w := minWidth; w <= 100; w++ {
					p := person(id, "alice", "online")
					p.LookAlike = marked
					m := menuList(o, w, 20, p)
					copies(t, keys(m, "c"), "@"+id)
					s := statusBar(m)
					if !strings.Contains(s, "copied @"+string([]rune(id)[:1])) {
						t.Errorf("%d, %q: %q", w, id, s)
					}
					if marked && !strings.Contains(s, m.idMark()) {
						t.Errorf("%d, %q: no whole mark in %q", w, id, s)
					}
					if n := sanitize.StringWidth(s); n > w {
						t.Errorf("%d, %q: %d cells", w, id, n)
					}
				}
			}
		}
	}
}

// B15: beside the outbox's count, or the pause, where no room is left for the
// ID and its mark, the start of the ID shows, and as cut: a marked ID never
// shows as another whole one.
func TestMemberCopyNarrowBesideOthers(t *testing.T) {
	now := paneNow
	beside := map[string]func(m *Shell){
		"count": func(m *Shell) {
			feed(m, outboxOf(denied(post(1, "a", client.Failed)), post(2, "b", client.Queued)))
		},
		"pause": func(m *Shell) {
			feed(m, serverMsg{0, client.Quiet{On: true, Paused: true, Until: now.Add(time.Hour)}})
		},
	}
	for name, add := range beside {
		for _, o := range []Options{{}, {ASCII: true}} {
			for _, id := range []string{"aIice", "aIice.longer.id", "界界界界界界界界界界界界"} {
				for w := minWidth; w <= 100; w++ {
					p := person(id, "alice", "online")
					p.LookAlike = true
					m := menuList(o, w, 20, p)
					add(m)
					keys(m, "c")
					s := statusBar(m)
					_, after, ok := strings.Cut(s, "copied @")
					if !ok {
						if w >= 44 {
							t.Errorf("%s, %d, %q: %q", name, w, id, s)
						}
						continue
					}
					start := string([]rune(id)[:1])
					if w >= 44 && !strings.HasPrefix(after, start) {
						t.Errorf("%s, %d, %q: no start of the ID in %q", name, w, id, s)
					}
					if strings.Contains(after, m.idMark()) {
						if !strings.HasPrefix(after, start) {
							t.Errorf("%s, %d, %q: a mark alone in %q", name, w, id, s)
						}
						continue
					}
					shown, _, cut := strings.Cut(after, "…")
					if !cut {
						shown, _, cut = strings.Cut(after, "...")
					}
					if !cut || !strings.HasPrefix(id+m.idMark(), strings.TrimRight(shown, " ")) {
						t.Errorf("%s, %d, %q: neither marked nor cut in %q", name, w, id, s)
					}
				}
			}
		}
	}
}

// C20 (B17): under the menu a list told moves the rows and the cursor as
// without it.
func TestMemberMenuListTold(t *testing.T) {
	with := menuList(Options{}, 44, 14, numbered(30)...)
	without := menuList(Options{}, 44, 14, numbered(30)...)
	for _, m := range []*Shell{with, without} {
		for range 15 {
			keys(m, "j")
		}
	}
	keys(with, "enter")
	for _, people := range [][]client.ListedMember{
		append([]client.ListedMember{person("abe", "Abe", "online")}, numbered(30)...),
		numbered(30)[5:],
		numbered(20),
	} {
		tellList(with, listOf(with, people...))
		tellList(without, listOf(without, people...))
		a, b := with.members, without.members
		if a.menu == nil || a.cur != b.cur || a.who != b.who || a.top != b.top || a.row != b.row {
			t.Fatalf("with %d, %q, %d; without %d, %q, %d", a.cur, a.who, a.top, b.cur, b.who, b.top)
		}
	}
}

// C28 (S-M11): hostile text in the name and the ID, and the room's name.
func TestMemberMenuHostileText(t *testing.T) {
	bad := func(s string) string { return "\x1b]0;x\x07\x1b[31m\u202e" + s + "\u009bZ" }
	m, _, _ := memberShell(Options{}, 100, 30)
	listRooms(m, client.Room{ID: "general", Title: bad("ROOM"), Tracked: true})
	p := person(bad("ID"), bad("NAME"), "online")
	p.NameShared = true
	showList(m, p)
	check := func(markers ...string) {
		t.Helper()
		s := m.View().Content
		for _, r := range []string{"\x1b]", "\u202e", "\u009b", "\x07", "\x1b[31m"} {
			if strings.Contains(s, r) {
				t.Errorf("%q drawn", r)
			}
		}
		for _, mk := range markers {
			if !strings.Contains(ansi.Strip(s), mk) {
				t.Errorf("no %q:\n%s", mk, ansi.Strip(s))
			}
		}
	}
	keys(m, "enter")
	check("NAME", "ID", "Copy @")
	keys(m, "c")
	check("not copied")
}

// C4: a system identity from the server's frame has no mention (B5).
func TestMemberMenuSystem(t *testing.T) {
	m := menuList(Options{}, 100, 30, client.ListedMember{UserID: "~sys"})
	keys(m, "enter")
	if got := menuRows(m); got != "Copy @~sys [c]" {
		t.Errorf("%q", got)
	}
}
