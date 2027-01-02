package ui

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The mouse in the member list (slice M4.4a6, docs/briefs/M4.4a6.md).

// listCell is the screen cell of the first cell of the list's row that
// holds text, and that row's first and last cells inside the box.
func listCell(t *testing.T, m *Shell, text string) (y, first, last int) {
	t.Helper()
	g := m.membersLayout(m.width, m.height).g
	for i, r := range listRows(m) {
		if strings.Contains(r, text) {
			if g.framed {
				return g.row0 + i, g.x + 1, g.x + g.bw - 2
			}
			return g.row0 + i, 0, m.width - 1
		}
	}
	t.Fatalf("no %q:\n%s", text, listText(m))
	return 0, 0, 0
}

// closeCells are the title's row and the first and last cells of `× close`.
func closeCells(t *testing.T, m *Shell) (y, first, last int) {
	t.Helper()
	y = m.membersLayout(m.width, m.height).g.row0
	row := strings.Split(plainScreen(m), "\n")[y]
	i := strings.Index(row, m.closeLabel())
	if i < 0 {
		t.Fatalf("no × close: %q", row)
	}
	first = sanitize.StringWidth(row[:i])
	return y, first, first + sanitize.StringWidth(m.closeLabel()) - 1
}

func tapCell(m *Shell, x, y int) { feed(m, tapAt(x, y)...) }

// C16, B11.
func TestMembersMouse(t *testing.T) {
	m, _, _ := memberShell(Options{}, 100, 30)
	was := m.View().MouseMode
	openList(m)
	tellList(m, manyList(m, 40))
	if got := m.View().MouseMode; got != tea.MouseModeCellMotion || got != was {
		t.Errorf("open: %v", got)
	}
	_, x, _ := closeCells(t, m)
	row, _, _ := listCell(t, m, "P3 ")
	keys(m, "esc")
	keys(m, typed("/mouse")...)
	keys(m, "enter")
	openList(m)
	tellList(m, manyList(m, 40))
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("after /mouse: %v", got)
	}
	if strings.Contains(listText(m), "close") {
		t.Errorf("× close:\n%s", listText(m))
	}
	tapCell(m, x, m.membersLayout(100, 30).g.row0)
	tapCell(m, x, row)
	feed(m, wheelAt(tea.MouseWheelDown, x, row))
	if !m.membersOpen() || m.members.moved || m.members.top != 0 {
		t.Errorf("open %v, moved %v, top %d", m.membersOpen(), m.members.moved, m.members.top)
	}
	// The server panel gives the mouse to the terminal as before.
	m, _, _ = memberShell(Options{}, 100, 30)
	keys(m, "f3")
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("server panel: %v", got)
	}
}

// C17, B12.
func TestMembersWheel(t *testing.T) {
	m := cursorShell(Options{}, 44, 12, numbered(30))
	wheelBy := func(b tea.MouseButton) { feed(m, wheelAt(b, 1, 1)) }
	down, up := func() { wheelBy(tea.MouseWheelDown) }, func() { wheelBy(tea.MouseWheelUp) }
	c := m.membersLayout(44, 12)
	page := c.page()
	keys(m, "j", "j", "j") // person 3, row 4
	down()
	wantKept(t, m, "kept while in view", "u3", 2)
	down()
	wantKept(t, m, "still in view", "u3", 4)
	down()
	wantKept(t, m, "the first in view", "u5", 6)
	up()
	up()
	wantKept(t, m, "kept going back", "u5", 2)
	up()
	up()
	wantKept(t, m, "the top", "u5", 0)
	keys(m, "G")
	up()
	up()
	up()
	up()
	up()
	wantKept(t, m, "the last in view", "u"+strconv.Itoa(c.maxTop()-10+page-2), c.maxTop()-10)
	for range 40 {
		down()
	}
	wantKept(t, m, "the end", "u"+strconv.Itoa(c.maxTop()-1), c.maxTop())
	if m.members.top != c.maxTop() {
		t.Errorf("top %d", m.members.top)
	}
	// Sideways and with a modifier, nothing.
	top, who := m.members.top, m.members.who
	wheelBy(tea.MouseWheelLeft)
	wheelBy(tea.MouseWheelRight)
	for _, mod := range []tea.KeyMod{tea.ModShift, tea.ModCtrl, tea.ModAlt} {
		feed(m, tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelUp, Mod: mod})
	}
	if m.members.top != top || m.members.who != who {
		t.Errorf("top %d, on %q", m.members.top, m.members.who)
	}
	// A wheel at the top counts as a move.
	m = cursorShell(Options{}, 44, 12, numbered(30))
	up()
	if !m.members.moved {
		t.Error("not moved")
	}
	// A page with no person: the first before the people, the last after.
	m, _, _ = memberShell(Options{}, 44, 4)
	openList(m)
	l := wroteHere(m, client.MembersRefused, numberedWrote(3)...)
	l.Err = tooLong()
	tellList(m, l)
	down()
	wantKept(t, m, "before the people", "u0", 2)
	long := listOf(m, numbered(3)...)
	long.Total = 5000
	tellList(m, long)
	resize(m, 30, 4)
	keys(m, "g")
	for range 10 {
		down()
	}
	c = m.membersLayout(30, 4)
	if c.maxTop() <= c.rowOf(2) {
		t.Fatalf("max %d", c.maxTop())
	}
	wantKept(t, m, "after the people", "u2", c.maxTop())
	// With nobody it scrolls, and is no move.
	m, _, _ = memberShell(Options{}, 44, 4)
	openList(m)
	l = wroteHere(m, client.MembersRefused)
	l.Err = tooLong()
	tellList(m, l)
	down()
	if m.members.top != 2 || m.members.moved {
		t.Errorf("top %d, moved %v", m.members.top, m.members.moved)
	}
}

// C18, B13: a tap selects, in the box and on the whole screen.
func TestMembersTap(t *testing.T) {
	for _, w := range []int{44, 100} {
		m := cursorShell(Options{}, w, 30, team())
		cur, draft := m.cur, string(m.draft)
		y, first, last := listCell(t, m, "Eli (@eli)")
		for _, x := range []int{first, last} {
			keys(m, "g")
			tapCell(m, x, y)
			if m.members.who != "eli" || !m.members.moved {
				t.Errorf("%d, cell %d: on %q", w, x, m.members.who)
			}
			if m.members.menu != nil {
				t.Errorf("%d, cell %d: a menu on someone the cursor was not on", w, x)
			}
		}
		top := m.members.top
		tapCell(m, first, y)
		if m.members.who != "eli" || m.members.top != top || !m.membersOpen() || m.members.menu == nil {
			t.Errorf("%d: a second tap: on %q, top %d, menu %v", w, m.members.who, m.members.top, m.members.menu)
		}
		keys(m, "esc")
		hy, _, _ := listCell(t, m, "Here now")
		oy, _, _ := listCell(t, m, "Other")
		g := m.membersLayout(w, 30).g
		off := [][2]int{{first, hy}, {first, oy - 1}, {first, g.row0}, {first, 29}, {first, g.row0 + g.rows - 1}}
		if g.framed {
			off = append(off, [2]int{g.x, y}, [2]int{g.x + g.bw - 1, y}, [2]int{0, y}, [2]int{w - 1, y}, [2]int{first, g.y}, [2]int{first, g.y + g.bh - 1})
		}
		screen := m.View().Content
		fresh := cursorShell(Options{}, w, 30, team())
		for _, c := range off {
			if tapCell(fresh, c[0], c[1]); fresh.members.moved {
				t.Fatalf("%d: a tap at %v moved the cursor", w, c)
			}
			tapCell(m, c[0], c[1])
			if m.members.who != "eli" || !m.membersOpen() || m.cur != cur || string(m.draft) != draft || m.View().Content != screen {
				t.Fatalf("%d: a tap at %v: on %q, stack %s", w, c, m.members.who, badges(m))
			}
		}
		// A tap on the first person counts as a move.
		m = cursorShell(Options{}, w, 30, team())
		y, first, _ = listCell(t, m, "Ada (@ada)")
		tapCell(m, first, y)
		if !m.members.moved {
			t.Errorf("%d: not moved", w)
		}
	}
	// A tap on a row of text: the reason, a cut list's count, nobody.
	for _, w := range []int{44, 100} {
		for _, tc := range []struct {
			text string
			list func(m *Shell) client.MemberList
		}{
			{"No list: ", func(m *Shell) client.MemberList { return wroteHere(m, client.MembersNotSent, numberedWrote(3)...) }},
			{"not in this list", func(m *Shell) client.MemberList {
				l := listOf(m, team()...)
				l.Total = 3214
				return l
			}},
			{"nobody is in this room", func(m *Shell) client.MemberList { return listOf(m) }},
		} {
			m, _, _ := memberShell(Options{}, w, 30)
			openList(m)
			tellList(m, tc.list(m))
			y, first, last := listCell(t, m, tc.text)
			was := m.members
			screen := m.View().Content
			for _, x := range []int{first, last} {
				tapCell(m, x, y)
				if v := m.members; !m.membersOpen() || v.moved || v.who != was.who || v.top != was.top || m.View().Content != screen {
					t.Errorf("%d: a tap on %q, cell %d: on %q, moved %v, stack %s", w, tc.text, x, v.who, v.moved, badges(m))
				}
			}
		}
	}
	// A tap scrolls nothing, also on the first row of a scrolled list.
	m := cursorShell(Options{}, 44, 12, numbered(30))
	keys(m, "space", "space")
	top := m.members.top
	g := m.membersLayout(44, 12).g
	tapCell(m, 3, g.row0+1)
	if m.members.top != top || m.members.cur != top-1 {
		t.Errorf("top %d, was %d, on %d", m.members.top, top, m.members.cur)
	}
}

// C19, B14.
func TestMembersCloseTap(t *testing.T) {
	for _, w := range []int{44, 100} {
		for _, ascii := range []bool{false, true} {
			m := cursorShell(Options{ASCII: ascii}, w, 30, team())
			y, first, last := closeCells(t, m)
			for x := first - 3; x <= last+3 && x < w; x++ {
				if !m.membersOpen() {
					openList(m)
					tellList(m, listOf(m, team()...))
				}
				tapCell(m, x, y)
				if want := x < first-1 || x > last+1; m.membersOpen() != want {
					t.Errorf("%d, ascii %v, cell %d of %d..%d: open %v", w, ascii, x, first, last, m.membersOpen())
				}
			}
		}
	}
}

// C20, B14.
func TestMembersCloseTitle(t *testing.T) {
	const most = 9223372036854775807
	for _, ascii := range []bool{false, true} {
		for _, name := range []string{"o", "ops", "general", "a-much-longer-room-name-than-any", strings.Repeat("漢字", 30)} {
			m, _, _ := memberShell(Options{ASCII: ascii}, 100, 30)
			listRooms(m, client.Room{ID: "general", Title: name, Tracked: true})
			openList(m)
			full := m.fullName(m.order[m.index(m.members.ref)])
			ell := m.glyphs().ell
			up, down := "↑", "↓"
			if ascii {
				up, down = "^", "v"
			}
			for _, held := range []struct{ n, total int }{{12, 12}, {10000, 10000}, {10000, most}} {
				count := m.glyphs().sep + strconv.Itoa(held.n) + " people"
				if held.total > held.n {
					count = m.glyphs().sep + strconv.Itoa(held.n) + " of " + strconv.Itoa(held.total)
				}
				v := &m.members
				v.list = &client.MemberList{RoomID: "general", Held: held.n, Total: held.total}
				for w := 30; w <= 100; w++ {
					inner := m.membersLayout(w, 30).g.inner
					for _, at := range []struct {
						top, maxTop int
						arrows      string
					}{{0, 0, ""}, {0, 5, down}, {2, 5, up + down}, {5, 5, up}} {
						l := m.membersTitle(inner, at.top, at.maxTop)
						s := ansi.Strip(l.styled(true, true))
						if l.width() != inner || !strings.HasSuffix(s, m.closeLabel()) {
							t.Fatalf("%d: %q (%d)", w, s, l.width())
						}
						left := strings.TrimRight(strings.TrimSuffix(s, m.closeLabel()), " ")
						gotArrows, word := at.arrows != "" && strings.Contains(left, at.arrows), strings.HasSuffix(left, " more")
						numWhole := strings.Contains(left, count)
						nameWhole := strings.HasPrefix(left, full.String()+count)
						nameWidth := sanitize.StringWidth(strings.SplitN(left, m.glyphs().sep, 2)[0])
						least := min(memberNameMin, full.Width())
						// What goes does so in this order.
						switch {
						case word && (!numWhole || nameWidth < least-1):
							t.Fatalf("%d %v: the word is there, the name cut to %d: %q", w, held, nameWidth, s)
						case !word && gotArrows && !numWhole:
							t.Fatalf("%d %v: the number cut before the arrows: %q", w, held, s)
						case at.arrows != "" && !gotArrows && numWhole && nameWidth > 1 && inner-sanitize.StringWidth(m.closeLabel())-sanitize.StringWidth(at.arrows)-3-sanitize.StringWidth(count) >= 1:
							t.Fatalf("%d %v: the arrows gone with room for them: %q", w, held, s)
						case !numWhole && (nameWidth > 1 && !strings.HasPrefix(left, string([]rune(ell)[:1]))):
							t.Fatalf("%d %v: the number cut with the name %d wide: %q", w, held, nameWidth, s)
						case !nameWhole && full.Width()+sanitize.StringWidth(count)+1+sanitize.StringWidth(m.closeLabel())+sanitize.StringWidth(at.arrows)+9 <= inner:
							t.Fatalf("%d %v: the name cut with room: %q", w, held, s)
						}
					}
				}
			}
		}
	}
	// The order, cell by cell.
	m, _, _ := memberShell(Options{}, 100, 30)
	listRooms(m, client.Room{ID: "general", Title: "deployments", Tracked: true})
	openList(m)
	m.members.list = &client.MemberList{RoomID: "general", Held: 200, Total: 3214}
	for _, tc := range []struct {
		w    int
		want string
	}{
		{42, "#deploymen… · 200 of 3214 ↑↓ more × close"},
		{37, "#depl… · 200 of 3214 ↑↓ more × close"}, // the name at 6 cells
		{36, "#deployme… · 200 of 3214 ↑↓ × close"},  // the word goes
		{31, "#dep… · 200 of 3214 ↑↓ × close"},       // the name under 6
		{27, "… · 200 of 3214 ↑↓ × close"},           // and at 1
		{26, "#de… · 200 of 3214 × close"},           // the arrows go
		{23, "… · 200 of 3214 × close"},
		{20, "… · 200 of … × close"}, // the number is cut
	} {
		got := strings.Join(strings.Fields(ansi.Strip(m.membersTitle(tc.w, 2, 5).styled(true, true))), " ")
		if want := strings.Join(strings.Fields(tc.want), " "); got != want {
			t.Errorf("%d: %q, want %q", tc.w, got, want)
		}
	}
}

// C21, B15: a press and its release.
func TestMembersPressRelease(t *testing.T) {
	people := numbered(5)
	swapped := append(online("x"), people...)
	type run = func(m *Shell)
	for _, tc := range []struct {
		name    string
		between run
		want    string // who the cursor is on after
		open    bool
	}{
		{"nothing", func(*Shell) {}, "u2", true},
		{"a list told, the same person in the cell", func(m *Shell) { tellList(m, listOf(m, people[:4]...)) }, "u2", true},
		{"another person in the cell", func(m *Shell) { tellList(m, listOf(m, swapped...)) }, "x", true},
		{"a heading in the cell", func(m *Shell) {
			was, _, _ := listCell(t, m, "n-u2")
			tellList(m, listOf(m, append(online("x"), person("o", "O", "away"))...))
			if y, _, _ := listCell(t, m, "Other"); y != was {
				t.Fatalf("the heading in row %d, not %d", y, was)
			}
		}, "x", true},
		{"nothing in the cell", func(m *Shell) { tellList(m, listOf(m, people[:1]...)) }, "u0", true},
		{"the pointer leaves the cell", func(m *Shell) {
			feed(m, tea.MouseMotionMsg{X: 50, Y: 3, Button: tea.MouseLeft})
		}, "u0", true},
		{"closes by a key", func(m *Shell) { keys(m, "esc") }, "", false},
		{"closes by itself", func(m *Shell) { feed(m, state(client.SignedOut, "")) }, "", false},
		{"closes and opens again", func(m *Shell) { keys(m, "esc"); openList(m); tellList(m, listOf(m, people...)) }, "u0", true},
		{"a question opens", func(m *Shell) { m.confirm = &confirmState{question: "q"}; m.push(modeConfirm); feed(m, nil) }, "u0", true},
		{"the mouse turned off", func(m *Shell) {
			reloadMouse(m, true)
			if !m.mouseOff || strings.Contains(listText(m), "close") {
				t.Errorf("off %v:\n%s", m.mouseOff, listText(m))
			}
		}, "u0", true},
	} {
		for _, target := range []string{"member", "close"} {
			m := cursorShell(Options{}, 100, 30, people)
			y, x, _ := listCell(t, m, "n-u2")
			x += 5
			if target == "close" {
				y, x, _ = closeCells(t, m)
			}
			pressAt(m, x, y)
			tc.between(m)
			who := m.members.who
			releaseAt(m, x, y)
			switch {
			case !tc.open:
				if m.membersOpen() || m.top() != modeInput || len(m.draft) != 0 {
					t.Errorf("%s, %s: stack %s", tc.name, target, badges(m))
				}
			case target == "close":
				// Only the same `× close` closes.
				closes := tc.name == "nothing" || strings.HasPrefix(tc.name, "a list told") ||
					strings.HasSuffix(tc.name, " in the cell")
				if m.membersOpen() == closes {
					t.Errorf("%s, close: open %v", tc.name, m.membersOpen())
				}
			default:
				want := tc.want
				if want != "u2" {
					want = who // the release did nothing
				}
				if !m.membersOpen() || m.members.who != want {
					t.Errorf("%s: on %q, want %q", tc.name, m.members.who, want)
				}
			}
		}
	}
	// The mouse turned on between the two: no press was noted, and × close
	// comes.
	for _, target := range []string{"member", "close"} {
		m := cursorShell(Options{}, 100, 30, people)
		y, x, _ := listCell(t, m, "n-u2")
		if target == "close" {
			y, x, _ = closeCells(t, m)
		}
		reloadMouse(m, true)
		pressAt(m, x, y)
		reloadMouse(m, false)
		closeCells(t, m)
		releaseAt(m, x, y)
		if m.mouseOff || !m.membersOpen() || m.members.moved || m.members.who != "u0" {
			t.Errorf("turned on, %s: off %v, on %q, stack %s", target, m.mouseOff, m.members.who, badges(m))
		}
	}
	// A press in the room, then the list opens, also if it closes again.
	for _, again := range []bool{false, true} {
		m, _, _ := memberShell(Options{}, 100, 30)
		keys(m, "esc")
		cur, top := m.cur, m.top()
		y := 5
		pressAt(m, 3, y)
		m.membersLine("/members", []string{"/members"})
		feed(m, nil)
		tellList(m, listOf(m, people...))
		if again {
			keys(m, "esc")
		}
		releaseAt(m, 3, y)
		if m.cur != cur || m.membersOpen() == again || again && m.top() != top || m.pressed != nil {
			t.Errorf("again %v: room %v, stack %s", again, m.cur, badges(m))
		}
	}
}

// reloadMouse is the answer of a reload of the settings that turns the mouse
// off or on.
func reloadMouse(m *Shell, off bool) {
	o := m.opts
	o.MouseOff = off
	feed(m, prefsReloadMsg{n: m.prefsReloads, r: PrefsReload{Opts: o}})
}

// C22, B15: a question over the list.
func TestMembersMouseUnderQuestion(t *testing.T) {
	m := cursorShell(Options{}, 100, 30, numbered(40))
	y, x, _ := listCell(t, m, "n-u3 ")
	cy, cx, _ := closeCells(t, m)
	m.confirm = &confirmState{question: "q"}
	m.push(modeConfirm)
	feed(m, nil)
	tapCell(m, x+5, y)
	tapCell(m, cx, cy)
	feed(m, wheelAt(tea.MouseWheelDown, x+5, y))
	if !m.membersOpen() || m.top() != modeConfirm || m.members.moved || m.members.top != 0 {
		t.Errorf("stack %s, moved %v, top %d", badges(m), m.members.moved, m.members.top)
	}
}

// C23, B16: what is left of a wheel's swing does nothing in the room.
func TestMembersCloseHoldsWheel(t *testing.T) {
	for _, tc := range []struct {
		name  string
		close func(t *testing.T, m *Shell)
	}{
		{"esc", func(_ *testing.T, m *Shell) { keys(m, "esc") }},
		{"q", func(_ *testing.T, m *Shell) { keys(m, "q") }},
		{"× close", func(t *testing.T, m *Shell) { y, x, _ := closeCells(t, m); tapCell(m, x, y) }},
		{"another room", func(_ *testing.T, m *Shell) { m.goTo(roomRef{0, "ops"}); feed(m, nil) }},
		{"signed out", func(_ *testing.T, m *Shell) { feed(m, state(client.SignedOut, "")) }},
		{"closed", func(_ *testing.T, m *Shell) { feed(m, state(client.Closed, "")) }},
		{"replaced", func(_ *testing.T, m *Shell) {
			m.servers[0].session = nil
			m.connect(0, Server{Address: m.servers[0].addr, Session: &client.Session{}})
			feed(m, nil)
		}},
		{"no room", func(_ *testing.T, m *Shell) { listRooms(m) }},
		{"Ctrl+O", func(_ *testing.T, m *Shell) { keys(m, "ctrl+o") }},
		{"Ctrl+K", func(_ *testing.T, m *Shell) { keys(m, "ctrl+k") }},
	} {
		for _, then := range []string{"a rest", "a key", "a click"} {
			t.Run(fmt.Sprint(tc.name, ", ", then), func(t *testing.T) {
				m, _, _ := memberShell(Options{}, 100, 30)
				now := m.clock()
				m.now = func() time.Time { return now }
				openList(m)
				tellList(m, listOf(m, numbered(3)...))
				tc.close(t, m)
				was := badges(m)
				for range 5 {
					now = now.Add(200 * time.Millisecond)
					feed(m, wheelAt(tea.MouseWheelUp, 40, 5))
					if badges(m) != was {
						t.Fatalf("the wheel acted: %s, was %s", badges(m), was)
					}
				}
				switch then {
				case "a rest":
					now = now.Add(wheelRest)
				case "a key":
					keys(m, "x")
				case "a click":
					pressAt(m, 40, 5)
				}
				if m.dropsWheel() {
					t.Error("still dropped")
				}
				// In a room the next event acts: it selects a message.
				if m.top() != modeInput {
					keys(m, "esc") // the switcher, which takes no wheel
				}
				if !m.hasPane() {
					listRooms(m, client.Room{ID: "general", Tracked: true})
				}
				if m.paneIdle() {
					t.Fatal("no room to scroll")
				}
				feed(m, wheelAt(tea.MouseWheelUp, 40, 5))
				if !m.selecting() {
					t.Errorf("the wheel did not act: stack %s", badges(m))
				}
			})
		}
	}
}
