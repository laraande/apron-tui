package ui

import (
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// The sidebar cursor's keys (docs/DESIGN.md §8.4, the M2.2d4 mockup's
// agreed options). The order of roomServers: ada, bob (dm), design,
// general, ops, ↳ deploy friday (o1), ↳ pager rota (o2), random, then
// Home Lab's five rooms.
func TestCursorKeys(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left")
	if badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != m.cur {
		t.Fatalf("Left in selection mode: stack %s, cursor %+v, current %+v", badges(m), m.cursor, m.cur)
	}
	keys(m, "j", "j", "down", "k")
	if m.cursor.id != "general" || m.cur.id != "dm" {
		t.Errorf("j j Down k: cursor %q, current %q; want general, dm (moving switches nothing)", m.cursor.id, m.cur.id)
	}
	keys(m, "k", "k")
	if m.cursor.id != "dm" || m.cursorHead {
		t.Errorf("k to the first room: cursor %q", m.cursor.id)
	}
	// The server's heading is a stop (slice M2.2h5, decision 2A), and the
	// ends stop the cursor.
	keys(m, "up", "k")
	if !m.cursorHead || m.cursor != (roomRef{srv: 0}) {
		t.Errorf("k past the first room: cursor %+v head %v; want the heading", m.cursor, m.cursorHead)
	}
	keys(m, "G")
	if m.cursor != (roomRef{1, "rm-f3d2a6"}) {
		t.Errorf("G: cursor %+v, want the last row", m.cursor)
	}
	keys(m, "j")
	if m.cursor != (roomRef{1, "rm-f3d2a6"}) {
		t.Errorf("j past the last row: cursor %+v", m.cursor)
	}
	// Enter switches and lands in selection mode (M2.4h B1, C1): the
	// cursor sits over selection, and a switch keeps the mode.
	keys(m, "g", "j", "j", "enter")
	if m.cur.id != "design" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Enter: current %q, stack %s; want design, selection mode (M2.4h B1)", m.cur.id, badges(m))
	}
	keys(m, "k")
	if string(m.draft) != "" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("k after Enter: draft %q, stack %s; want selection mode, nothing typed (the move: TestSwitchSelectsFirstUnreadOrBottom)", string(m.draft), badges(m))
	}
	keys(m, "i")

	// Right and l go back to the messages without switching.
	for _, back := range []string{"right", "l"} {
		keys(m, "esc", "h", "j", back)
		if m.cur.id != "design" || badges(m) != "WRITE>MESSAGES" {
			t.Errorf("%s: current %q, stack %s; want design, selection mode", back, m.cur.id, badges(m))
		}
		keys(m, "i")
	}
	// Esc and i go to the input without switching.
	for _, out := range []string{"esc", "i"} {
		keys(m, "esc", "left", "j", out)
		if m.cur.id != "design" || badges(m) != "WRITE" {
			t.Errorf("%s: current %q, stack %s; want design, typing", out, m.cur.id, badges(m))
		}
	}
	// A number switches and lands in selection mode, as Enter does (C2).
	keys(m, "esc", "left", "7")
	if m.cur.id != "random" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("7: current %q, stack %s; want random, selection mode", m.cur.id, badges(m))
	}
	// Ctrl+N and Ctrl+P switch as anywhere, and the cursor goes along.
	keys(m, "left", "ctrl+n")
	if m.cur.id != "rm-1a07d4" || m.cursor != m.cur || badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("Ctrl+N: current %q, cursor %+v, stack %s", m.cur.id, m.cursor, badges(m))
	}
	// Enter on the current room: selection mode in it.
	keys(m, "enter")
	if m.cur.id != "rm-1a07d4" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Enter on the current room: current %q, stack %s", m.cur.id, badges(m))
	}
	// Keys without a binding type nothing; Space does nothing here (Shift+Up
	// and PgUp scroll the pane: TestCursorScrollsPane).
	keys(m, "left", "x", "space")
	if string(m.draft) != "" || badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != m.cur {
		t.Errorf("unbound keys: draft %q, stack %s", string(m.draft), badges(m))
	}
	// ? opens the help; closing it comes back to the cursor.
	keys(m, "?")
	if badges(m) != "WRITE>MESSAGES>ROOMS>HELP" {
		t.Errorf("?: stack %s", badges(m))
	}
	keys(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("Esc in the help: stack %s", badges(m))
	}
	keys(m, "esc", "esc", "left", "alt+1") // ROOMS to the input, selection, ROOMS
	if m.cur.id != "dm" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Alt+1: current %q, stack %s; want dm, selection mode (as 1)", m.cur.id, badges(m))
	}
}

// The switcher over the cursor: Esc comes back to it, Enter switches and
// lands in selection mode, as the cursor's Enter (M2.4h B1, C3).
func TestCursorSwitcher(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left", "ctrl+k")
	if badges(m) != "WRITE>MESSAGES>ROOMS>SWITCH" {
		t.Fatalf("Ctrl+K in ROOMS: stack %s", badges(m))
	}
	keys(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("Esc in the switcher: stack %s", badges(m))
	}
	keys(m, "ctrl+k")
	keys(m, typed("rand")...)
	keys(m, "enter")
	if m.cur.id != "random" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Enter in the switcher: current %q, stack %s; want selection mode", m.cur.id, badges(m))
	}
}

// Under 60 columns there is no sidebar: Left opens the switcher, and a
// terminal narrowed while the cursor is out goes back to selection mode.
func TestCursorNarrow(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 44, 22, servers, ev...)
	keys(m, "esc", "left")
	if badges(m) != "WRITE>MESSAGES>SWITCH" {
		t.Errorf("Left at 44 columns: stack %s; want the switcher", badges(m))
	}
	keys(m, "esc")
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Esc: stack %s", badges(m))
	}

	m = shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left", "j", "f1")
	feed(m, tea.WindowSizeMsg{Width: 59, Height: 26})
	if badges(m) != "WRITE>MESSAGES>HELP" {
		t.Errorf("narrowed to 59 columns: stack %s; want the cursor gone", badges(m))
	}
	if strings.Contains(plainScreen(m), "ROOMS") {
		t.Errorf("ROOMS still on screen:\n%s", plainScreen(m))
	}
}

// The cursor's room goes (left): the cursor moves to the current room.
func TestCursorRoomLeaves(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left", "j", "j")
	if m.cursor.id != "general" {
		t.Fatalf("cursor %q", m.cursor.id)
	}
	feed(m, roomsLeave(0, "general"))
	if m.cursor != m.cur || badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("after the cursor's room left: cursor %+v, current %+v, stack %s", m.cursor, m.cur, badges(m))
	}
}

// N91: passing a joined thread with the cursor does not open it, and no
// room the cursor passes is watched (watching is what loads a room and,
// with slice f, marks it read); only Enter does.
func TestN91_CursorPassingThreadDoesNotOpenIt(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left")
	for range 6 {
		keys(m, "j")
		if w := m.servers[0].watching; w != "dm" {
			t.Fatalf("cursor on %q: the session watches %q; want only the current room, dm", m.cursor.id, w)
		}
	}
	keys(m, "g", "j", "j", "j", "j", "j") // ↳ deploy friday, past the heading
	if m.cursor.id != "o1" {
		t.Fatalf("cursor %q", m.cursor.id)
	}
	keys(m, "enter")
	if w := m.servers[0].watching; w != "o1" {
		t.Errorf("Enter on the thread: watching %q, want o1", w)
	}
}

// sideWindow keeps the focus row in view, never under an edge row; an
// edge row counts only rooms and comes only where a room is cut off; the
// window moves from where it was only as far as it must.
func TestSideWindowProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 2))
	for range 5000 {
		total := r.IntN(30)
		room := make([]bool, total)
		for i := range room {
			room[i] = r.IntN(5) > 0
		}
		n := 1 + r.IntN(20)
		focus := r.IntN(total+1) - 1
		top := r.IntN(total + 2)
		first, up, down := sideWindow(room, n, focus, top)
		if total <= n {
			if first != 0 || up || down {
				t.Fatalf("total %d fits n %d: first %d up %v down %v", total, n, first, up, down)
			}
			continue
		}
		if first < 0 || first > total-n {
			t.Fatalf("first %d out of 0..%d", first, total-n)
		}
		lo, hi := first+b2i(up), first+n-b2i(down)
		if focus >= 0 && (focus < lo || focus >= hi) {
			t.Fatalf("room %v n %d focus %d top %d: first %d up %v down %v hides the focus", room, n, focus, top, first, up, down)
		}
		if up && (first == 0 || countRooms(room, 0, first+1) == 0) {
			t.Fatalf("an up row with no room cut off: room %v first %d", room, first)
		}
		if down && (first+n >= total || countRooms(room, first+n-1, total) == 0) {
			t.Fatalf("a down row with no room cut off: room %v first %d n %d", room, first, n)
		}
		if !up && first > 0 && n >= 3 && countRooms(room, 0, first+1) > 0 {
			t.Fatalf("rooms cut off above with no row: room %v first %d", room, first)
		}
		if !down && first+n < total && n >= 3 && countRooms(room, first+n-1, total) > 0 {
			t.Fatalf("rooms cut off below with no row: room %v first %d n %d", room, first, n)
		}
		// It moves from where it was only when the focus is not in view
		// there, and once moved it stays.
		if focus >= 0 {
			c := min(max(top, 0), total-n)
			uC := n >= 3 && c > 0 && countRooms(room, 0, c+1) > 0
			dC := n >= 3 && c+n < total && countRooms(room, c+n-1, total) > 0
			if focus >= c+b2i(uC) && focus < c+n-b2i(dC) && first != c {
				t.Fatalf("moved from %d to %d with the focus %d in view", c, first, focus)
			}
			if f2, _, _ := sideWindow(room, n, focus, first); f2 != first {
				t.Fatalf("not stable: from %d to %d", first, f2)
			}
		}
	}
}

// The edge rows on a short sidebar, and the sidebar scrolling only as far
// as the cursor needs.
func TestSidebarMoreRows(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 12, servers, ev...)
	side := func() []string {
		var out []string
		for _, l := range strings.Split(plainScreen(m), "\n")[:9] {
			out = append(out, strings.TrimSpace(ansi.Cut(l, 0, 23)))
		}
		return out
	}
	got := side()
	if got[8] != "↓ 6 more" {
		t.Errorf("last row %q, want ↓ 6 more:\n%s", got[8], strings.Join(got, "\n"))
	}
	keys(m, "esc", "left", "G")
	got = side()
	if got[0] != "↑ 7 more" || got[8] != "▶ #rm-f3d2a6" {
		t.Errorf("at the last room:\n%s", strings.Join(got, "\n"))
	}
	top := m.sideTop
	keys(m, "k", "k", "k")
	if m.sideTop != top {
		t.Errorf("k within the view scrolled the sidebar from %d to %d", top, m.sideTop)
	}
}

// TestCursorGolden pins the cursor (the M2.2d4 mockup's agreed options):
// ▶ in place of the number, the row tinted, the bar on the current room;
// the cursor on the current room; without color; in ASCII; the narrow
// sidebar; the edge rows; the selected message dimmed.
func TestCursorGolden(t *testing.T) {
	servers, ev := roomServers()
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"full", Options{}, 100, 26, []string{"esc", "left", "j", "j", "j"}},
		{"on-current", Options{}, 100, 26, []string{"esc", "left"}},
		{"nocolor", Options{NoColor: true}, 72, 22, []string{"esc", "left", "j", "j", "j", "j"}},
		{"ascii", Options{ASCII: true, NoColor: true}, 72, 22, []string{"esc", "left", "j", "j", "j", "j"}},
		{"narrow", Options{}, 72, 22, []string{"esc", "left", "j", "j", "j", "j"}},
		{"more", Options{}, 100, 12, []string{"esc", "left", "j", "j", "j", "j", "j", "j", "j", "j"}},
		{"help", Options{}, 100, 44, []string{"esc", "left", "?", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			feed(m, dark)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The selected message's ▶ dims while the cursor is in the sidebar
// (decision 2): faint, no tint; Right brings it back.
func TestCursorDimsSelection(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	m := paneShell(Options{}, 72, 24, sampleRecs()...)
	feed(m, dark)
	keys(m, "esc", "k")
	sel := m.View().Content
	keys(m, "left")
	dim := m.View().Content
	if dim == sel || strings.Contains(dim, "48;2;") {
		t.Errorf("in ROOMS the selection keeps its tint or bold mark")
	}
	if !strings.Contains(ansi.Strip(dim), "▶") {
		t.Errorf("in ROOMS the selected message lost its ▶")
	}
	keys(m, "right")
	if m.View().Content != sel {
		t.Errorf("Right did not bring the selection back as it was")
	}
}

// sideShape says what sideRows draws: the same rows are rooms, the same
// focus, with two servers, one signed out and one not connected, in the
// input and in ROOMS.
func TestSideShapeMatchesRows(t *testing.T) {
	servers, ev := roomServers()
	// A server waiting for the N79 question has a `not connected` row too
	// (found by the M2.3d2 code review).
	servers = append(servers, Server{Address: "wss://off.example/", Problem: "no route"}, Server{Address: "wss://out.example/"},
		Server{Address: "ws://lan.example/ws", Ask: true})
	m := shellWith(Options{}, 100, 26, servers, ev...)
	check := func(when string) {
		t.Helper()
		_, room, focus := m.sideRows(sidebarFull)
		room2, focus2 := m.sideShape(nil)
		if !slices.Equal(room, room2) || focus != focus2 {
			t.Errorf("%s: sideRows %v focus %d, sideShape %v focus %d", when, room, focus, room2, focus2)
		}
	}
	check("input")
	keys(m, "esc", "left", "j", "j", "j")
	check("ROOMS")
	// On a heading (slice M2.2h5; found by the code review), the first,
	// and those of a server not connected and one signed out.
	keys(m, "g")
	check("first heading")
	for range len(m.order) + len(m.servers) {
		keys(m, "j")
		if m.cursorHead {
			check("heading of server " + string(rune('0'+m.cursor.srv)))
		}
	}
	keys(m, "G")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	check("signed out")
	keys(m, "g")
	check("heading, signed out")
}

// settleRooms, run after every message, draws nothing: it allocates
// nothing per room (the spec review found every row drawn on every
// event, 1.5 ms with 500 rooms).
func TestSettleRoomsDrawsNothing(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "left", "j")
	// One per server: titled() sanitizes the server's title. None per room.
	if n := testing.AllocsPerRun(100, m.settleRooms); n > float64(len(m.servers)) {
		t.Errorf("settleRooms allocates %v times with %d servers", n, len(m.servers))
	}
}

// Session.Watch is called from one place, watchCurrent, keyed on the
// current room: the cursor can never make the session watch a room it
// passes (the spec review's suggestion, N91).
func TestWatchHasOneCaller(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		n += strings.Count(string(b), ".Watch(")
	}
	if n != 1 {
		t.Errorf("internal/ui calls Watch %d times; only watchCurrent may", n)
	}
}

// The help opened from the cursor: PgUp, PgDn and Shift+Up/Down leave the
// selection behind where it was (the code review: they moved it).
func TestCursorHelpKeepsSelection(t *testing.T) {
	m := paneShell(Options{}, 72, 24, sampleRecs()...)
	keys(m, "esc", "k", "left")
	before := plainScreen(m)
	for _, k := range []string{"pgup", "pgdown", "shift+up", "shift+down"} {
		keys(m, "?", k, "esc")
		if got := plainScreen(m); got != before || badges(m) != "WRITE>MESSAGES>ROOMS" {
			t.Errorf("? %s Esc: stack %s, screen\n%s\nwant\n%s", k, badges(m), got, before)
		}
	}
}

// The help opened from the input: PgUp does not put selection mode over
// it (the code review; before, the help vanished and Esc brought it back).
func TestHelpFromInputPgUp(t *testing.T) {
	m := paneShell(Options{}, 72, 24, sampleRecs()...)
	keys(m, "f1", "pgup")
	if badges(m) != "WRITE>HELP" {
		t.Errorf("F1 PgUp: stack %s; want the help to stay on top", badges(m))
	}
}

// The help opened from selection mode covers the pane too: the scroll keys
// leave the selection where it was and ask for no page under it (the
// second code review: PgUp moved it and loaded the older row unseen).
func TestHelpFromSelectionKeepsSelection(t *testing.T) {
	for _, k := range []string{"pgup", "pgdown", "shift+up", "shift+down"} {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, "esc", "k", "k")
		sel, n := m.pv.sel, len(*asks)
		cpress(m, "f1")
		for range 3 {
			cpress(m, k)
		}
		if badges(m) != "WRITE>MESSAGES>HELP" {
			t.Errorf("F1 %s: stack %s; want the help to stay on top", k, badges(m))
		}
		keys(m, "esc")
		if m.pv.sel != sel || len(*asks) != n || badges(m) != "WRITE>MESSAGES" {
			t.Errorf("F1 %s×3 Esc: selection %+v (want %+v), asks %+v (want %d), stack %s", k, m.pv.sel, sel, *asks, n, badges(m))
		}
	}
}

// Under 60 columns Left opens the switcher in the sidebar's place, and its
// Enter lands in selection mode as the cursor's does (M2.4h B1, C4).
// Opened with Ctrl+K from selection mode, Enter leaves you there too.
func TestCursorNarrowEnterSelects(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 44, 22, servers, ev...)
	keys(m, "esc", "left", "down", "enter")
	if badges(m) != "WRITE>MESSAGES" || m.cur.id == "dm" {
		t.Errorf("Left Down Enter at 44 columns: stack %s, current %q; want selection mode in another room", badges(m), m.cur.id)
	}
	keys(m, "ctrl+k", "down", "enter")
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("Ctrl+K Down Enter from selection mode: stack %s; want selection mode", badges(m))
	}
}

// A switch keeps the mode it came from (M2.4h B1, C5): from the input,
// Ctrl+K Enter, Alt+1–9 while typing, and Ctrl+N/Ctrl+P leave the input
// on top, and a key types into the new room's draft.
func TestSwitchFromInputStaysInInput(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	for _, sw := range [][]string{
		append(append([]string{"ctrl+k"}, typed("rand")...), "enter"),
		{"alt+3"},
		{"ctrl+n"},
		{"ctrl+p"},
	} {
		was := m.cur
		keys(m, typed("hi")...)
		keys(m, sw...)
		if badges(m) != "WRITE" || m.cur == was {
			t.Errorf("%v while typing: stack %s, current %q (was %q); want the input in another room", sw, badges(m), m.cur.id, was.id)
		}
		keys(m, typed("x")...)
		if !strings.HasSuffix(string(m.draft), "x") {
			t.Errorf("%v: draft %q; want x typed into it", sw, string(m.draft))
		}
	}
}
