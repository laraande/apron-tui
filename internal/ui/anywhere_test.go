package ui

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/store"
)

// isClearScreen reports whether cmd is Ctrl+L's redraw.
func isClearScreen(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	return reflect.DeepEqual(cmd(), tea.ClearScreen())
}

// The keys the help lists under "Anywhere" that a menu ignored
// (fix-help-keys-anywhere-screens, F1, F2): in the mute, status and pause
// menus, Ctrl+L redraws and Ctrl+T asks every server to reconnect, the
// menu staying open; Ctrl+K closes the menu, sending nothing, and does
// what it does on the screen under it: the switcher opens.
func TestMenuKeysAnywhere(t *testing.T) {
	for _, tc := range []struct {
		name string
		both bool
		open func(t *testing.T, m *Shell)
		// below is the stack under the switcher after Ctrl+K.
		below string
	}{
		{"mute", false, func(t *testing.T, m *Shell) { toCursor(t, m, "general"); keys(m, "m") }, "WRITE>MESSAGES>ROOMS>SWITCH"},
		{"status", true, func(t *testing.T, m *Shell) { toHeading(t, m, 0); keys(m, "s") }, "WRITE>MESSAGES>ROOMS>SWITCH"},
		{"pause", false, func(t *testing.T, m *Shell) { keys(m, "f2", "p") }, "WRITE>SWITCH"},
		// The Preferences opened from the cursor: the switcher takes their
		// place over the cursor, which stays.
		{"pause from the cursor", false, func(t *testing.T, m *Shell) { toCursor(t, m, "general"); keys(m, ",", "p") }, "WRITE>MESSAGES>ROOMS>SWITCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, got := muteShell(Options{}, 100, 24, tc.both)
			var asked []int
			m.reconnect = func(i int) { asked = append(asked, i) }
			tc.open(t, m)
			if m.menu == nil {
				t.Fatalf("no %s menu: %s", tc.name, badges(m))
			}
			// The ▶ off the first item, so that a reset to it shows.
			keys(m, "j")
			mn, sel, stack, cur, pane := m.menu, m.menu.sel, badges(m), m.cur, m.pv.sel
			if sel == 0 {
				t.Fatalf("j did not move the %s menu's ▶", tc.name)
			}
			if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) || m.menu != mn || mn.sel != sel || badges(m) != stack {
				t.Errorf("Ctrl+L: redraw %v, menu %v (▶ %d, want %d), stack %s", isClearScreen(cmd), m.menu, mn.sel, sel, badges(m))
			}
			keys(m, "ctrl+t")
			if !slices.Equal(asked, []int{0, 1}) || m.menu != mn || mn.sel != sel || badges(m) != stack {
				t.Errorf("Ctrl+T: asked %v, menu %v (▶ %d, want %d), stack %s", asked, m.menu, mn.sel, sel, badges(m))
			}
			// F5: the other anywhere keys still do nothing in a menu.
			for _, k := range []string{"f1", "f2", "f3", "alt+2", "pgup"} {
				cpress(m, k)
				if m.menu != mn || mn.sel != sel || badges(m) != stack || m.cur != cur || m.pv.sel != pane || len(*got) != 0 {
					t.Errorf("%s: menu %v (▶ %d, want %d), stack %s, room %v, selection %v, sent %v", k, m.menu, mn.sel, sel, badges(m), m.cur, m.pv.sel, *got)
				}
			}
			// Ctrl+K ends the /add-server follow, as from the input (B8).
			m.following = true
			keys(m, "ctrl+k")
			if m.menu != nil || badges(m) != tc.below || len(*got) != 0 || m.following {
				t.Errorf("Ctrl+K: menu %v, stack %s (want %s), sent %v, following %v", m.menu, badges(m), tc.below, *got, m.following)
			}
			keys(m, "esc")
			if want := strings.TrimSuffix(tc.below, ">SWITCH"); badges(m) != want || m.menu != nil {
				t.Errorf("Esc from the switcher: stack %s (want %s), menu %v", badges(m), want, m.menu)
			}
		})
	}
	t.Run("message", messageMenuKeysAnywhere)
}

// Ctrl+K in the input-history popup (F3): the popup closes, the draft
// and its cursor as they were, nothing sent, and the switcher opens in
// its place, as from the help.
func TestHistoryPopupCtrlKSwitcher(t *testing.T) {
	for _, query := range []string{"", "dep"} {
		t.Run("query "+strconv.Quote(query), func(t *testing.T) {
			m, s := inputShell(Options{}, 100, 24)
			goRoom(m, roomRef{0, "general"})
			for _, x := range sample {
				m.remember(x)
			}
			keys(m, typed("my draft")...)
			keys(m, "left", "ctrl+r")
			keys(m, typed(query)...)
			keys(m, "down") // the second match where there is one, so that a reset shows
			hq, hs := string(m.histQuery), m.histSel
			// F5: the other anywhere keys still do nothing in the popup.
			for _, k := range []string{"f1", "f2", "f3", "alt+2", "pgup"} {
				cpress(m, k)
				if badges(m) != "WRITE>HISTORY" || string(m.histQuery) != hq || m.histSel != hs || string(m.draft) != "my draft" || m.cur != (roomRef{0, "general"}) {
					t.Errorf("%s: stack %s, query %q at %d (want %q at %d), draft %q, room %v", k, badges(m), string(m.histQuery), m.histSel, hq, hs, string(m.draft), m.cur)
				}
			}
			// Ctrl+K ends the /add-server follow, as from the input (B8).
			m.following = true
			keys(m, "ctrl+k")
			if badges(m) != "WRITE>SWITCH" || string(m.draft) != "my draft" || m.pos() != 7 || len(s.posts) != 0 || m.following {
				t.Errorf("Ctrl+K: stack %s, draft %q at %d, sent %q, following %v", badges(m), string(m.draft), m.pos(), s.texts(), m.following)
			}
			keys(m, "esc")
			if badges(m) != "WRITE" || string(m.draft) != "my draft" || m.pos() != 7 {
				t.Errorf("Esc after: stack %s, draft %q at %d", badges(m), string(m.draft), m.pos())
			}
		})
	}
}

// In the sidebar cursor (F4), Shift+Up/Down and PgUp/PgDn scroll the pane
// as in selection mode, the cursor staying in ROOMS on its room; the same
// keys pressed in selection mode move the selection the same way.
func TestCursorScrollsPane(t *testing.T) {
	for _, k := range []string{"pgup", "shift+up", "pgdown", "shift+down"} {
		t.Run(k, func(t *testing.T) {
			pre := []string{"esc", "k", "k", "k"}
			want := paneShell(Options{}, 72, 24, sampleRecs()...)
			keys(want, pre...)
			cpress(want, k)

			m := paneShell(Options{}, 72, 24, sampleRecs()...)
			keys(m, pre...)
			keys(m, "left", "j")
			cursor := m.cursor
			cpress(m, k)
			if badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != cursor {
				t.Fatalf("stack %s, cursor %+v (want %+v)", badges(m), m.cursor, cursor)
			}
			if m.pv.sel != want.pv.sel || m.pv.anchor != want.pv.anchor || m.pv.delta != want.pv.delta {
				t.Errorf("selection %v at %v%+d, want %v at %v%+d (as in selection mode)", m.pv.sel, m.pv.anchor, m.pv.delta, want.pv.sel, want.pv.anchor, want.pv.delta)
			}
		})
	}
}

// PgUp in the sidebar cursor to the top of a room with an older row loads
// it, as in selection mode (F4): the same asks, the cursor on its row.
func TestCursorPgUpLoadsOlder(t *testing.T) {
	want, wantAsks := pagingShell(100, 40, gapView(true, nil))
	keys(want, "esc")
	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "left", "j")
	cursor := m.cursor
	if cursor == m.cur {
		t.Fatalf("j left the cursor on the room in view %+v", m.cur)
	}
	for range 3 {
		cpress(want, "pgup")
		cpress(m, "pgup")
	}
	if selKind(want) != store.RowOlder || len(*wantAsks) == 0 || !(*wantAsks)[len(*wantAsks)-1].older {
		t.Fatalf("selection mode: selected %v, asks %+v; want the older row asked for", selKind(want), *wantAsks)
	}
	if !equalAsks(*asks, *wantAsks) || selKind(m) != store.RowOlder {
		t.Errorf("ROOMS: selected %v, asks %+v, want %+v (as in selection mode)", selKind(m), *asks, *wantAsks)
	}
	if badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != cursor {
		t.Errorf("stack %s, cursor %+v (want %+v)", badges(m), m.cursor, cursor)
	}
}

// Ctrl+K from the help, the Preferences and the server panel ends the
// /add-server follow, as from the input, a menu and the history popup
// (B8): opening the switcher is the user moving, whatever it opens over.
// Opened from the sidebar cursor, the switcher takes the overlay's place
// over the cursor, which stays.
func TestOverlayCtrlKEndsFollow(t *testing.T) {
	for _, from := range []struct {
		name, below string
		keys        []string
	}{
		{"input", "WRITE", nil},
		{"cursor", "WRITE>MESSAGES>ROOMS", []string{"esc", "left"}},
	} {
		for _, tc := range []struct{ name, open, badge string }{
			{"help", "f1", "HELP"},
			{"preferences", "f2", "PREFS"},
			{"server panel", "f3", "SERVER"},
		} {
			t.Run(from.name+"/"+tc.name, func(t *testing.T) {
				m, _ := inputShell(Options{}, 100, 24)
				goRoom(m, roomRef{0, "general"})
				keys(m, from.keys...)
				if badges(m) != from.below {
					t.Fatalf("%v: stack %s, want %s", from.keys, badges(m), from.below)
				}
				cpress(m, tc.open)
				if badges(m) != from.below+">"+tc.badge {
					t.Fatalf("%s did not open the %s: %s", tc.open, tc.name, badges(m))
				}
				m.following = true
				keys(m, "ctrl+k")
				if want := from.below + ">SWITCH"; badges(m) != want || m.following {
					t.Errorf("Ctrl+K: stack %s (want %s), following %v", badges(m), want, m.following)
				}
			})
		}
	}
}
