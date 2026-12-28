package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The checklist's cases of the short menus and popup
// (fix-menu-choice-four-rows).

// pauseMenuShell is a shell with the pause menu open, for the goldens.
func pauseMenuShell(o Options) func(w, h int) *Shell {
	return func(w, h int) *Shell {
		m, _ := muteShell(o, w, h, false)
		keys(m, "f2", "p")
		return m
	}
}

// roomMenuShell is a shell with #general's menu open, opened at 100×30
// (under 60 columns there is no sidebar) and resized to w × h.
func roomMenuShell(w, h int) *Shell {
	m, _ := muteShell(Options{}, 100, 30, false)
	m.toInput()
	keys(m, "esc", "left", "g")
	for range len(m.order) {
		if m.cursor.id == "general" {
			break
		}
		keys(m, "j")
	}
	keys(m, "m")
	resize(m, w, h)
	return m
}

// statusMenuShell is the same for Example Chat's status menu, the cursor
// on its last choice.
func statusMenuShell(w, h int) *Shell {
	m, _ := youShell(Options{}, 100, 30, false)
	m.toInput()
	keys(m, "esc", "left", "g")
	for range len(m.order) {
		if m.cursorHead && m.cursor.srv == 0 {
			break
		}
		keys(m, "j")
	}
	keys(m, "s", "j", "j", "j", "j")
	resize(m, w, h)
	return m
}

func resize(m *Shell, w, h int) { feed(m, tea.WindowSizeMsg{Width: w, Height: h}) }

// F1: a menu of one choice, a thread muted with its room, keeps the row
// under the title, at 5 rows the bottom border too, and has no count.
func TestShortScreenMenuOneChoice(t *testing.T) {
	for _, h := range []int{4, 5} {
		m, _ := muteShell(Options{}, 100, 30, false, mutedRoom("ops", 0),
			serverMsg{0, client.RoomScope{RoomID: "o1", Joined: true, Muted: true}})
		toCursor(t, m, "deploy friday")
		keys(m, "m")
		if len(m.menu.items) != 1 {
			t.Fatalf("%d choices", len(m.menu.items))
		}
		resize(m, 44, h)
		rows := shortRows(m)
		if !strings.Contains(rows[0], "┌─ deploy friday ") || strings.Contains(rows[0], " of ") ||
			!strings.Contains(rows[1], "muted with ") || !strings.Contains(rows[2], "1  Unmute ") {
			t.Errorf("44×%d:\n%s", h, plainScreen(m))
		}
		if h == 5 && !strings.Contains(rows[3], "└─") {
			t.Errorf("44×5: no bottom border:\n%s", plainScreen(m))
		}
		checkGrid(t, m, 44, h)
	}
}

// F2: a server's room name with wide characters, ESC and a bidi override,
// longer than the box, is cut by cells in the top border; no control is
// drawn and the count stays whole.
func TestShortScreenMenuHostileTitle(t *testing.T) {
	const evil = "会議室会議室\x1b]0;x\x07\x1b[31m\u202e会議室会議室会議室会議室会議室会議室会議室"
	for _, w := range []int{30, 44} {
		m, _ := muteShell(Options{}, 100, 30, false)
		feed(m, roomsPut(0, client.Room{ID: "general", Title: evil}))
		m.toInput()
		keys(m, "esc", "left", "g")
		for range len(m.order) {
			if m.cursor.id == "general" {
				break
			}
			keys(m, "j")
		}
		keys(m, "m")
		if m.menu == nil {
			t.Fatal("no menu")
		}
		resize(m, w, 4)
		rows := shortRows(m)
		if !strings.Contains(rows[0], "Mute ") || !strings.Contains(rows[0], "会") || !strings.Contains(rows[0], "…") ||
			!strings.HasSuffix(strings.TrimRight(rows[0], " "), " 1–2 of 4 ─┐") {
			t.Errorf("%d×4: top border %q", w, rows[0])
		}
		if s := m.View().Content; strings.Contains(s, "\x1b]0;") || strings.Contains(s, "\x07") || strings.Contains(s, "\x1b[31m会") || strings.Contains(s, "\u202e") {
			t.Errorf("%d×4: a control is drawn: %q", w, s)
		}
		if s := ansi.Strip(m.View().Content); strings.ContainsAny(s, "\x1b\x07\u202e") {
			t.Errorf("%d×4: a control is drawn: %q", w, s)
		}
		checkGrid(t, m, w, 4)
	}
}

// F2: a menu and the popup opened at 100×30 keep their choice, in view,
// through a resize to 44×4 and back.
func TestShortScreenResizeKeepsChoice(t *testing.T) {
	m, _ := muteShell(Options{}, 100, 30, false)
	keys(m, "f2", "p", "j", "j", "j")
	label := m.menu.items[3].label
	for _, sz := range [][2]int{{44, 4}, {100, 30}} {
		resize(m, sz[0], sz[1])
		if m.menu == nil || m.menu.sel != 3 || !strings.Contains(plainScreen(m), "4  "+label) {
			t.Errorf("menu at %d×%d:\n%s", sz[0], sz[1], plainScreen(m))
		}
		checkGrid(t, m, sz[0], sz[1])
	}
	p, _ := outShell(Options{}, 100, 30)
	keys(p, "/", "down", "down", "down")
	name := p.compSet().rows[3].name
	for _, sz := range [][2]int{{44, 4}, {100, 30}} {
		resize(p, sz[0], sz[1])
		if !p.compShown() || p.comp.sel != 3 || !strings.Contains(plainScreen(p), "▶ "+name) {
			t.Errorf("popup at %d×%d:\n%s", sz[0], sz[1], plainScreen(p))
		}
		checkGrid(t, p, sz[0], sz[1])
	}
}

// F2, C12: the short menu's box widens for its title and the count, up to
// the menu's maximum (52; all of the screen under 60 columns), and only
// past that is the title cut. want is the top border, bw the box's width (0:
// the full box's).
func TestShortScreenMenuWidens(t *testing.T) {
	name := func(n int) string { return strings.Repeat("abcdefghi ", 9)[:n-1] + "z" }
	for _, tc := range []struct {
		what, title string
		w, h        int
		want        string
		bw          int
	}{
		// The full menu is 38 wide for this title; the border needs 2 cells
		// more, and 10 for the count.
		{"widened", name(28), 100, 5, "┌─ Mute #" + name(28) + "  1–3 of 4 ─┐", 50},
		{"widened, no count", name(28), 100, 6, "┌─ Mute #" + name(28) + " ─┐", 40},
		{"the maximum exactly", name(30), 100, 5, "┌─ Mute #" + name(30) + "  1–3 of 4 ─┐", 52},
		{"past the maximum", name(31), 100, 5, "┌─ Mute #" + name(31)[:29] + "…  1–3 of 4 ─┐", 52},
		{"not needed", "abc", 100, 5, "┌─ Mute #abc ───", 0},
		{"widened", name(28), 72, 4, "┌─ Mute #" + name(28) + "  1–2 of 4 ─┐", 50},
		{"past the maximum", name(40), 72, 4, "┌─ Mute #" + name(40)[:29] + "…  1–2 of 4 ─┐", 52},
		{"widened", name(20), 44, 4, "┌─ Mute #" + name(20) + "  1–2 of 4 ─┐", 42},
		{"past the maximum", name(30), 44, 4, "┌─ Mute #" + name(30)[:21] + "…  1–2 of 4 ─┐", 44},
	} {
		t.Run(tc.what+" "+strconv.Itoa(tc.w)+"x"+strconv.Itoa(tc.h), func(t *testing.T) {
			m, _ := muteShell(Options{}, 100, 30, false)
			feed(m, roomsPut(0, client.Room{ID: "general", Title: tc.title}))
			toCursor(t, m, tc.title)
			keys(m, "m")
			if m.menu == nil {
				t.Fatal("no menu")
			}
			full, _ := m.menuRows()
			fullBW := 0
			for _, r := range full {
				fullBW = max(fullBW, r.width()+4)
			}
			resize(m, tc.w, tc.h)
			rows := shortRows(m)
			if !strings.Contains(rows[0], tc.want) {
				t.Errorf("top border %q, want %q in it", rows[0], tc.want)
			}
			want := tc.bw
			if want == 0 {
				want = fullBW // the full box's own width
			}
			// The box: its corners, and each choice's row between them.
			cells := []rune(rows[0])
			l, r := slices.Index(cells, '┌'), slices.Index(cells, '┐')
			if r-l+1 != want {
				t.Errorf("the box is %d wide, want %d:\n%s", r-l+1, want, plainScreen(m))
			}
			x := (tc.w - want) / 2
			if side := sidebarWidth(tc.w); side > 0 {
				x = side + 2 // beside the sidebar, as the full box
			}
			if l != x {
				t.Errorf("the box starts at %d, want %d:\n%s", l, x, plainScreen(m))
			}
			for i, row := range rows[1:3] {
				if c := []rune(row); r >= len(c) || c[l] != '│' || c[r] != '│' {
					t.Errorf("row %d does not fill the box:\n%s", i+1, plainScreen(m))
				}
			}
			// The cursor's choice is highlighted across the box.
			out := make([]line, tc.h)
			for i := range out {
				out[i] = line{}.fit(tc.w)
			}
			m.overlayMenu(out, tc.w, tc.h)
			chosen := 0
			for _, s := range out[1] {
				if s.st == stChosen {
					chosen += s.text.Width()
				}
			}
			if chosen != want-4 {
				t.Errorf("%d cells highlighted, want %d", chosen, want-4)
			}
			checkGrid(t, m, tc.w, tc.h)
		})
	}
}

// F2: with --ascii the cut title ends in the ASCII ellipsis.
func TestShortScreenMenuASCIITitle(t *testing.T) {
	m, _ := muteShell(Options{ASCII: true}, 100, 30, false)
	feed(m, roomsPut(0, client.Room{ID: "general", Title: strings.Repeat("long name ", 8)}))
	m.toInput()
	keys(m, "esc", "left", "g")
	for range len(m.order) {
		if m.cursor.id == "general" {
			break
		}
		keys(m, "j")
	}
	keys(m, "m")
	if m.menu == nil {
		t.Fatal("no menu")
	}
	resize(m, 44, 4)
	top := shortRows(m)[0]
	if !strings.Contains(top, "long name") || !strings.Contains(top, "...  1-2") || !strings.HasSuffix(top, " 1-2 of 4 -+") || strings.Contains(top, "…") {
		t.Errorf("top border %q", top)
	}
	checkGrid(t, m, 44, 4)
}

// F3: each kind of popup at 4 rows, and at 5 under the reply bar and the
// edit bar, is its top border and one row. An edit lists no commands.
func TestShortScreenPopupKinds(t *testing.T) {
	for _, tc := range []struct{ typed, title string }{
		{"/", " commands "}, {"#gen", " rooms "}, {"@b", " people "}, {":tada", " emoji "},
	} {
		for _, bar := range []string{"", "reply", "edit"} {
			if bar == "edit" && tc.typed == "/" {
				continue
			}
			m, _, _ := editShell(Options{}, 44, 30)
			publish(m, generalIndex(client.Person{UserID: "bob", Name: "Bob"}))
			h := 4
			switch bar {
			case "reply":
				h, m.reply = 5, &replyDraft{id: proto.LogID(at(4, 14, 25))}
			case "edit":
				h = 5
				editOnAda(m)
				if !m.editing() {
					t.Fatal("not editing")
				}
				m.draft, m.back = nil, 0
				m.compSync()
			}
			resize(m, 44, h)
			keys(m, typed(tc.typed)...)
			rows := shortRows(m)
			if !m.compShown() || !strings.HasPrefix(rows[0], "┌─"+tc.title) || !strings.HasPrefix(rows[1], "│▶ ") {
				t.Errorf("%s %q bar at %d rows:\n%s", tc.typed, bar, h, plainScreen(m))
			}
			if n := len(rows); !strings.HasPrefix(rows[n-2], "› ") || slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "└") }) {
				t.Errorf("%s %q bar at %d rows: the input or a bottom border:\n%s", tc.typed, bar, h, plainScreen(m))
			}
			checkGrid(t, m, 44, h)
		}
	}
}

// F3: the emoji list under the thread-title bar: the short form at 5
// rows; at 4 it stays closed and Enter creates the thread.
func TestShortScreenPopupTitleBar(t *testing.T) {
	for _, h := range []int{5, 4} {
		m, _, r := titleShell(Options{}, 44, 30)
		onBob(m)
		titled(t, m, bobTitle)
		m.draft, m.back = nil, 0
		m.compSync()
		resize(m, 44, h)
		keys(m, typed(":tada")...)
		rows := shortRows(m)
		if h == 5 {
			if !m.compShown() || !strings.HasPrefix(rows[0], "┌─ emoji ") || !strings.HasPrefix(rows[1], "│▶ ") || !strings.HasPrefix(rows[3], "› :tada") {
				t.Errorf("44×5:\n%s", plainScreen(m))
			}
		} else {
			if m.compShown() {
				t.Errorf("44×4: shown:\n%s", plainScreen(m))
			}
			if keys(m, "enter"); len(r.rooms) != 1 {
				t.Errorf("44×4: Enter created %d threads", len(r.rooms))
			}
		}
		checkGrid(t, m, 44, h)
	}
}

// F3, F4: with the server's commands still asked for, the one row is a
// matching command, with its position, or with none the `asking` row,
// with `Esc close` alone.
func TestShortScreenPopupAsking(t *testing.T) {
	for _, tc := range []struct{ typed, right, row string }{
		{"/", " 1 of " + strconv.Itoa(len(helpOrder)) + " · Esc close ─┐", "│▶ /keys"},
		{"/emb", "─ Esc close ─┐", "│  asking Example Chat…"},
	} {
		m, _, a := cmdShell(Options{}, 44, 4)
		keys(m, typed(tc.typed)...)
		if a.n != 1 || !m.compSet().asking {
			t.Fatalf("%q: asked %d, asking %v", tc.typed, a.n, m.compSet().asking)
		}
		rows := shortRows(m)
		if !m.compShown() || !strings.HasPrefix(rows[0], "┌─ commands ") || !strings.HasSuffix(rows[0], tc.right) ||
			!strings.HasPrefix(rows[1], tc.row) || !strings.HasPrefix(rows[2], "› "+tc.typed) {
			t.Errorf("%q:\n%s", tc.typed, plainScreen(m))
		}
		checkGrid(t, m, 44, 4)
	}
}

// F4: `of 200+` in the top border, in ASCII too; at 30 columns `Esc close`
// gives way for each kind.
func TestShortScreenPopupPositionMore(t *testing.T) {
	for _, tc := range []struct {
		o    Options
		want string
	}{
		{Options{}, " 1 of 200+ · Esc close ─┐"},
		{Options{ASCII: true}, " 1 of 200+ - Esc close -+"},
	} {
		m, _ := compShell()
		m.opts.ASCII = tc.o.ASCII
		bigRooms(m, 10000)
		resize(m, 44, 4)
		keys(m, "#")
		if top := shortRows(m)[0]; !strings.HasSuffix(top, tc.want) {
			t.Errorf("ascii %v: top border %q, want it to end %q", tc.o.ASCII, top, tc.want)
		}
		checkGrid(t, m, 44, 4)
	}
	for _, text := range []string{"/", "#", "@", ":ta"} {
		m, _, _ := editShell(Options{}, 30, 30)
		publish(m, generalIndex(client.Person{UserID: "bob", Name: "Bob"}, client.Person{UserID: "bea", Name: "Bea"}))
		resize(m, 30, 4)
		keys(m, typed(text)...)
		if n := len(m.compSet().rows); n < 2 {
			t.Fatalf("%q: %d rows", text, n)
		}
		top := shortRows(m)[0]
		if !strings.Contains(top, " 1 of ") || strings.Contains(top, "Esc close") {
			t.Errorf("%q at 30×4: top border %q, want the position alone", text, top)
		}
		checkGrid(t, m, 30, 4)
	}
}
