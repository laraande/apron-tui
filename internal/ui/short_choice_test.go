package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The short forms of the mute, pause and status menus and of the
// completion popup (fix-menu-choice-four-rows).

// menuShells are the real menus, open at w × h. Under 60 columns there is
// no sidebar to open the room's and the status menu from: each is opened
// at 100×30, and the screen resized.
func menuShells(t *testing.T, w, h int) map[string]*Shell {
	t.Helper()
	paused := serverMsg{0, client.Quiet{Paused: true}}
	out := map[string]*Shell{}
	add := func(name string, m *Shell) {
		feed(m, tea.WindowSizeMsg{Width: w, Height: h})
		if m.menu == nil {
			t.Fatalf("%s: no menu", name)
		}
		out[name] = m
	}
	m, _ := muteShell(Options{}, 100, 30, false)
	toCursor(t, m, "general")
	keys(m, "m")
	add("room", m)
	m, _ = muteShell(Options{}, 100, 30, false, mutedRoom("general", 0))
	toCursor(t, m, "general")
	keys(m, "m")
	add("muted room", m)
	m, _ = muteShell(Options{}, 100, 30, false)
	keys(m, "f2", "p")
	add("pause", m)
	m, _ = muteShell(Options{}, 100, 30, false, paused)
	keys(m, "f2", "p")
	add("resume", m)
	m, _ = youShell(Options{}, 100, 30, false)
	toHeading(t, m, 0)
	keys(m, "s")
	add("status", m)
	return out
}

// F1, F2: at every height each choice shows when the cursor is on it, and
// the title with it; as many choices show as there are rows for.
func TestShortScreenMenuChoices(t *testing.T) {
	for _, w := range []int{44, 72, 100} {
		for h := minHeight; h <= 14; h++ {
			for name, m := range menuShells(t, w, h) {
				items := m.menu.items
				for range items {
					keys(m, "k")
				}
				for i, it := range items {
					rows := shortRows(m)
					above := strings.Join(rows[:h-1], "\n")
					shown := 0
					for _, o := range items {
						shown += b2i(strings.Contains(above, o.label))
					}
					if !strings.Contains(above, it.label) || m.menu.sel != i {
						t.Errorf("%s %d×%d: the cursor's choice %d, %q, is not shown:\n%s", name, w, h, i+1, it.label, plainScreen(m))
					}
					if !strings.Contains(above, m.menu.title[0].text.String()) {
						t.Errorf("%s %d×%d: no title:\n%s", name, w, h, plainScreen(m))
					}
					if want := min(len(items), h-2); shown != want {
						t.Errorf("%s %d×%d: %d choices shown, want %d:\n%s", name, w, h, shown, want, plainScreen(m))
					}
					if count := fmt.Sprintf(" of %d ", len(items)); strings.Contains(rows[0], count) != (shown < len(items)) {
						t.Errorf("%s %d×%d: the count %q shows only while some choices do not:\n%s", name, w, h, count, plainScreen(m))
					}
					checkGrid(t, m, w, h)
					keys(m, "j")
				}
			}
		}
	}
}

// F1, F2: the pause menu's agreed screens at 44 columns, from the short
// form at 4 rows to the last short one at 8; at 9 it is as it was.
func TestShortScreenPauseMenu(t *testing.T) {
	const (
		top   = "┌─ Pause notifications ───────────────────┐ "
		on    = "│ on Example Chat (Home Lab has no mutes) │ "
		one   = "│ 1  For 1 hour      until 10:50          │ "
		two   = "│ 2  For 8 hours     until 17:50          │ "
		three = "│ 3  Until tomorrow  Dec 5 09:00          │ "
		four  = "│ 4  Until I resume                       │ "
		end   = "└─────────────────────────────────────────┘ "
	)
	for _, tt := range []struct {
		h    int
		keys []string
		want []string
	}{
		{4, nil, []string{"┌─ Pause notifications ──────── 1–2 of 4 ─┐ ", one, two}},
		{4, []string{"j", "j"}, []string{"┌─ Pause notifications ──────── 2–3 of 4 ─┐ ", two, three}},
		{5, nil, []string{"┌─ Pause notifications ──────── 1–3 of 4 ─┐ ", one, two, three}},
		{6, nil, []string{top, one, two, three, four}},
		{7, nil, []string{top, on, one, two, three, four}},
		{8, nil, []string{top, on, one, two, three, four, end}},
		{9, nil, []string{
			"┌─────────────────────────────────────────┐ ",
			"│ Pause notifications                     │ ", on,
			"│                                         │ ", one, two, three, four,
		}},
	} {
		m, _ := muteShell(Options{}, 44, tt.h, false)
		keys(m, "f2", "p")
		keys(m, tt.keys...)
		got := strings.Join(shortRows(m)[:tt.h-1], "\n")
		if want := strings.Join(tt.want, "\n"); got != want {
			t.Errorf("44×%d after %v:\n%s\nwant:\n%s", tt.h, tt.keys, got, want)
		}
	}
}

// F3, F4: at 4 rows the popup's position is in its top border, before
// `Esc close`, which gives way where both do not fit.
func TestShortScreenPopupPosition(t *testing.T) {
	m, _ := outShell(Options{}, 44, 4)
	keys(m, "/")
	n := len(m.compSet().rows)
	for i := range 3 {
		rows := shortRows(m)
		if want := fmt.Sprintf(" %d of %d · Esc close ─┐", i+1, n); !strings.HasPrefix(rows[0], "┌─ commands ─") || !strings.HasSuffix(rows[0], want) {
			t.Errorf("44×4: top border %q, want it to end %q", rows[0], want)
		}
		if !strings.HasPrefix(rows[1], "│▶ /") || !strings.HasPrefix(rows[2], "› /") {
			t.Errorf("44×4: want a row and the input:\n%s", plainScreen(m))
		}
		checkGrid(t, m, 44, 4)
		keys(m, "down")
	}
	m, _ = outShell(Options{}, 30, 4)
	keys(m, "/")
	if top := shortRows(m)[0]; !strings.HasSuffix(top, fmt.Sprintf(" 1 of %d ─┐", n)) {
		t.Errorf("30×4: top border %q, want the position alone", top)
	}
	checkGrid(t, m, 30, 4)
	// One row in all: no position.
	m, _ = outShell(Options{}, 44, 4)
	keys(m, typed("#gen")...)
	if top := shortRows(m)[0]; !strings.HasSuffix(top, "── Esc close ─┐") {
		t.Errorf("44×4 with one row: top border %q", top)
	}
}
