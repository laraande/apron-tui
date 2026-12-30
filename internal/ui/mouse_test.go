package ui

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// mouseShell is the pane of paneShell at w×h, with sampleRecs.
func mouseShell(o Options, w, h int) *Shell {
	return paneShell(o, w, h, sampleRecs()...)
}

// noFileWrites gives m Preferences whose edit and reload fail t when
// called: a toggle writes nothing to config.toml (B4).
func noFileWrites(t *testing.T, m *Shell) {
	t.Helper()
	m.opts.Prefs = &Prefs{
		Edit:   func() (*exec.Cmd, bool, error) { t.Error("config.toml edited"); return nil, false, nil },
		Reload: func() PrefsReload { t.Error("config.toml reloaded"); return PrefsReload{} },
	}
}

// slashMouse turns capture off or on with /mouse (M4.1d1, B17).
func slashMouse(m *Shell) tea.Cmd {
	keys(m, typed("/mouse")...)
	return keys(m, "enter")
}

// C1: capture is on at the start, and the View asks for cell motion.
func TestMouseOnAtStart(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 24)
		if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
			t.Errorf("%d columns: MouseMode %v, want cell motion", w, got)
		}
	}
	// The welcome screen leaves the mouse to the terminal (M4.1d1, B19); a
	// terminal too small follows the setting (B7).
	if got := shellWith(Options{}, 72, 24, nil).View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("welcome: MouseMode %v", got)
	}
	if got := mouseShell(Options{}, 20, 5).View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("too small: MouseMode %v", got)
	}
}

// C2, B4: /mouse turns capture off and on, with its notices (M4.1d1, B17);
// with a word after it it says it takes none and changes nothing. Nothing
// but the notice's tick comes back: nothing is written.
func TestMouseToggle(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	noFileWrites(t, m)
	cmd := slashMouse(m)
	if m.View().MouseMode != tea.MouseModeNone || cmd == nil || len(m.draft) != 0 {
		t.Fatalf("/mouse: MouseMode %v, draft %q", m.View().MouseMode, string(m.draft))
	}
	if h := m.historyHere(); !slices.Equal(h, []string{"/mouse"}) {
		t.Errorf("history %q", h)
	}
	if bar := statusBar(m); !strings.Contains(bar, "mouse off · /mouse turns it back on") {
		t.Errorf("off: %q", bar)
	}
	cmd = slashMouse(m)
	if m.View().MouseMode != tea.MouseModeCellMotion || cmd == nil {
		t.Fatalf("/mouse again: MouseMode %v", m.View().MouseMode)
	}
	if bar := statusBar(m); !strings.Contains(bar, " mouse on ") {
		t.Errorf("on: %q", bar)
	}
	keys(m, typed("/mouse on")...)
	keys(m, "enter")
	if m.View().MouseMode != tea.MouseModeCellMotion || string(m.draft) != "/mouse on" {
		t.Errorf("/mouse on: MouseMode %v, draft %q", m.View().MouseMode, string(m.draft))
	}
	if bar := statusBar(m); !strings.Contains(bar, "/mouse takes nothing after it") {
		t.Errorf("/mouse on: %q", bar)
	}
}

// C3, N116: /mouse is local, never sent as a command or a message, in any
// form; //mouse sends a message.
func TestN116_MouseIsLocal(t *testing.T) {
	for _, line := range []string{"/mouse", "/mouse off"} {
		m, s := outShell(Options{}, 100, 30)
		keys(m, typed(line)...)
		keys(m, "enter")
		if len(s.posts) != 0 {
			t.Errorf("%q sent %q", line, s.texts())
		}
	}
	m, s := outShell(Options{}, 100, 30)
	keys(m, typed("//mouse")...)
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"/mouse"}) || m.mouseOff {
		t.Errorf("//mouse: sent %q, off %v", s.texts(), m.mouseOff)
	}
}

// C4, B5: the view overlay and the server panel turn capture off while
// they are open, and Ctrl+Y does nothing there; closing them brings back
// the session's setting.
func TestMouseOffInViewAndPanel(t *testing.T) {
	for _, off := range []bool{false, true} {
		want := tea.MouseModeCellMotion
		if off {
			want = tea.MouseModeNone
		}
		for name, open := range map[string][]string{"view": {"esc", "v"}, "panel": {"f3"}} {
			m := mouseShell(Options{MouseOff: off}, 100, 24)
			keys(m, open...)
			if top := m.top(); top != modeView && top != modeServer {
				t.Fatalf("%s: top %v", name, top)
			}
			if got := m.View().MouseMode; got != tea.MouseModeNone {
				t.Errorf("%s open: MouseMode %v", name, got)
			}
			keys(m, "ctrl+y")
			if m.mouseOff != off {
				t.Errorf("%s: Ctrl+Y toggled", name)
			}
			keys(m, "esc")
			if got := m.View().MouseMode; got != want || m.top() == modeView || m.top() == modeServer {
				t.Errorf("%s closed (off %v): MouseMode %v, top %v", name, off, got, m.top())
			}
		}
	}
}

// M4.1d1, B17: Ctrl+Y does nothing in the help, the Preferences, the
// switcher and the history popup, which stay open, nor under a question.
func TestMouseToggleWhere(t *testing.T) {
	for name, open := range map[string][]string{"help": {"f1"}, "prefs": {"f2"}, "switcher": {"ctrl+k"}, "history": {"ctrl+r"}} {
		m := mouseShell(Options{}, 100, 24)
		keys(m, open...)
		top := m.top()
		keys(m, "ctrl+y")
		if m.mouseOff || m.top() != top || m.View().MouseMode != tea.MouseModeCellMotion {
			t.Errorf("%s: off %v, top %v", name, m.mouseOff, m.top())
		}
	}
	m := mouseShell(Options{}, 100, 24)
	feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
	if m.top() != modeConfirm {
		t.Fatalf("no question: top %v", m.top())
	}
	keys(m, "ctrl+y")
	if m.mouseOff || m.top() != modeConfirm {
		t.Errorf("question: off %v, top %v", m.mouseOff, m.top())
	}
}

// C5, B5: the hint in WRITE, MESSAGES and ROOMS on the longest hint only,
// `/mouse select text` with capture on and `mouse off · /mouse` with it
// off; the overlays and a question show none.
func TestMouseHint(t *testing.T) {
	for _, off := range []bool{false, true} {
		want := "/mouse select text"
		if off {
			want = "mouse off · /mouse"
		}
		for name, ks := range map[string][]string{"insert": nil, "select": {"esc"}, "rooms": {"esc", "h"}} {
			m := mouseShell(Options{}, 130, 24)
			m.mouseOff = off
			keys(m, ks...)
			if bar := statusBar(m); !strings.HasSuffix(strings.TrimRight(bar, " "), want) {
				t.Errorf("%s (off %v): %q", name, off, bar)
			}
			// At 72 columns the longest hint does not fit: the mouse's
			// goes first, the mode's own keys stay.
			feed(m, tea.WindowSizeMsg{Width: 72, Height: 24})
			if bar := statusBar(m); strings.Contains(bar, "mouse") || !strings.Contains(bar, "i write") && name != "insert" {
				t.Errorf("%s at 72 (off %v): %q", name, off, bar)
			}
		}
		for name, ks := range map[string][]string{"help": {"f1"}, "prefs": {"f2"}, "switcher": {"ctrl+k"}, "history": {"ctrl+r"}, "view": {"esc", "v"}, "panel": {"f3"}} {
			m := mouseShell(Options{}, 100, 24)
			m.mouseOff = off
			keys(m, ks...)
			if bar := statusBar(m); strings.Contains(bar, "/mouse") {
				t.Errorf("%s (off %v): %q", name, off, bar)
			}
		}
		m := mouseShell(Options{}, 100, 24)
		m.mouseOff = off
		feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
		if bar := statusBar(m); strings.Contains(bar, "/mouse") {
			t.Errorf("question (off %v): %q", off, bar)
		}
	}
}

// TestMouseGolden pins the status bar's hint with capture on and off, in
// WRITE, MESSAGES and ROOMS, and the notice of /mouse (B4, B5).
func TestMouseGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		keys []string
	}{
		{"insert-on", 100, nil},
		{"insert-off", 100, []string{"/", "m", "o", "u", "s", "e", "enter", "x"}},
		{"select-on", 130, []string{"esc"}},
		{"select-off", 130, []string{"/", "m", "o", "u", "s", "e", "enter", "esc"}},
		{"select100", 100, []string{"esc"}},
		{"rooms-on", 100, []string{"esc", "h"}},
		{"rooms-off", 100, []string{"/", "m", "o", "u", "s", "e", "enter", "esc", "h"}},
		{"notice-off", 100, []string{"/", "m", "o", "u", "s", "e", "enter"}},
		{"notice-on", 100, []string{"/", "m", "o", "u", "s", "e", "enter", "/", "m", "o", "u", "s", "e", "enter"}},
		{"insert-off72", 72, []string{"/", "m", "o", "u", "s", "e", "enter", "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mouseShell(Options{}, tc.w, 24)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, 24)
			golden.RequireEqual(t, statusBar(m)+"\n")
		})
	}
}

// C1: with mouse = false the UI starts with capture off.
func TestMouseOffAtStart(t *testing.T) {
	m := mouseShell(Options{MouseOff: true}, 100, 24)
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("MouseMode %v, want none", got)
	}
	if bar := statusBar(m); !strings.Contains(bar, "mouse off · /mouse") {
		t.Errorf("%q", bar)
	}
}

// C6, B9: the Preferences show mouse in effect and where it comes from:
// the default, config.toml, or /mouse until quit.
func TestPrefsMouseRow(t *testing.T) {
	f := false
	for _, tc := range []struct {
		name   string
		file   *bool
		toggle bool
		want   string
	}{
		{"default", nil, false, "mouse true default"},
		{"file", &f, false, "mouse false config.toml"},
		{"/mouse", nil, true, "mouse false /mouse, until quit"},
		{"file then /mouse", &f, true, "mouse true /mouse, until quit"},
	} {
		p, o := samplePrefs()
		p.Mouse, o.MouseOff = tc.file, tc.file != nil && !*tc.file
		m := prefsShell(o, 100, 60)
		if tc.toggle {
			slashMouse(m)
		}
		keys(m, "f2")
		if s := strings.Join(strings.Fields(prose(m)), " "); !strings.Contains(s, tc.want) {
			t.Errorf("%s: no %q in\n%s", tc.name, tc.want, prose(m))
		}
	}
}

// C7, B9: a reload that changes mouse sets capture to it, replacing a
// /mouse toggle; one that leaves it keeps the toggle.
func TestPrefsReloadMouse(t *testing.T) {
	off, on := false, true
	reloadTo := func(v *bool) func() PrefsReload {
		return func() PrefsReload {
			p, o := samplePrefs()
			p.Mouse, o.MouseOff = v, v != nil && !*v
			return PrefsReload{Opts: o}
		}
	}
	for _, tc := range []struct {
		name    string
		to      *bool
		toggle  bool
		wantOff bool
	}{
		{"unchanged keeps the toggle", nil, true, true},
		{"unchanged, no toggle", nil, false, false},
		{"false turns it off", &off, false, true},
		{"true replaces the toggle", &on, true, false},
		{"false replaces a toggle back on", &off, true, true},
	} {
		m := prefsShell(reloadable(reloadTo(tc.to)), 100, 30)
		if tc.toggle {
			slashMouse(m)
		}
		if tc.name == "false replaces a toggle back on" {
			slashMouse(m) // off, then on again: as the file said
		}
		run(m, keys(m, "f2", "r"))
		if m.mouseOff != tc.wantOff {
			t.Errorf("%s: off %v", tc.name, m.mouseOff)
		}
		changed := slices.Contains(m.prefsApplied, "mouse")
		if changed != (tc.to != nil) {
			t.Errorf("%s: applied %q", tc.name, m.prefsApplied)
		}
		keys(m, "esc")
		if want := map[bool]tea.MouseMode{false: tea.MouseModeCellMotion, true: tea.MouseModeNone}[tc.wantOff]; m.View().MouseMode != want {
			t.Errorf("%s: MouseMode %v", tc.name, m.View().MouseMode)
		}
	}
}

// wheelAt is a wheel event of button b at cell x, y.
func wheelAt(b tea.MouseButton, x, y int) tea.MouseWheelMsg {
	return tea.MouseWheelMsg{X: x, Y: y, Button: b}
}

// tapAt is a press and a release of the left button at cell x, y.
func tapAt(x, y int) []tea.Msg {
	return []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}}
}

// paneWhere is what the pane's selection and mode are: for comparing a
// wheel with the keys it stands for.
type paneWhere struct {
	top  mode
	sel  itemKey
	has  bool
	kind int
	asks string
}

func whereOf(m *Shell, asks *[]loadAsk) paneWhere {
	return paneWhere{m.top(), m.pv.sel, m.pv.hasSel, int(selKind(m)), fmt.Sprint(*asks)}
}

// C8, B1: a wheel event acts as k (up) or j (down) in selection mode, the
// gap and older rows asking for their pages as the keys do; from the
// input the first enters selection mode on the newest message and moves
// no further, as Shift+Up does. It works wherever the pointer is: over
// the pane, the sidebar, the input or the status bar.
func TestMouseWheelActsAsKeys(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		h := 40
		cells := map[string][2]int{"pane": {w - 3, 3}, "sidebar": {1, 1}, "input": {5, h - 2}, "status": {2, h - 1}}
		for where, c := range cells {
			byKeys, keyAsks := pagingShell(w, h, gapView(true, nil))
			byWheel, wheelAsks := pagingShell(w, h, gapView(true, nil))
			step := func(k string, b tea.MouseButton) {
				keys(byKeys, k)
				feed(byWheel, wheelAt(b, c[0], c[1]))
				if a, b := whereOf(byKeys, keyAsks), whereOf(byWheel, wheelAsks); a != b {
					t.Fatalf("%d columns, over the %s, %s: keys %+v, wheel %+v", w, where, k, a, b)
				}
			}
			step("shift+up", tea.MouseWheelUp) // from the input: selection on the newest
			if byWheel.top() != modeSelection {
				t.Fatalf("%d, %s: top %v", w, where, byWheel.top())
			}
			for range 6 {
				step("k", tea.MouseWheelUp)
			}
			if selKind(byWheel) != store.RowOlder || len(*wheelAsks) == 0 {
				t.Errorf("%d, %s: selected %v, asks %+v", w, where, selKind(byWheel), *wheelAsks)
			}
			for range 3 {
				step("j", tea.MouseWheelDown)
			}
		}
		// Down from the input enters selection on the newest too.
		m, _ := pagingShell(w, h, gapView(true, nil))
		want, _ := pagingShell(w, h, gapView(true, nil))
		keys(want, "shift+down")
		feed(m, wheelAt(tea.MouseWheelDown, 2, 2))
		if m.top() != modeSelection || m.pv.sel != want.pv.sel {
			t.Errorf("%d: wheel down from the input: top %v, sel %+v, want %+v", w, m.top(), m.pv.sel, want.pv.sel)
		}
	}
}

// C8, B1: from the sidebar cursor the wheel leaves the cursor for
// selection mode, then moves as there.
func TestMouseWheelLeavesCursor(t *testing.T) {
	for _, w := range []int{100, 72} {
		m, _ := pagingShell(w, 40, gapView(true, nil))
		want, _ := pagingShell(w, 40, gapView(true, nil))
		keys(m, "esc", "h", "j")
		keys(want, "esc", "k")
		if m.top() != modeRooms {
			t.Fatalf("%d: top %v", w, m.top())
		}
		feed(m, wheelAt(tea.MouseWheelUp, 1, 1))
		if m.top() != modeSelection || m.inRooms() || m.pv.sel != want.pv.sel || m.cur != want.cur {
			t.Errorf("%d: top %v, sel %+v, want %+v", w, m.top(), m.pv.sel, want.pv.sel)
		}
	}
}

// C9, B8: a tap is a release of the left button in the cell of its
// press, with no movement between: here, on the input, from selection
// mode. A press that moved before its release, a release elsewhere, the
// middle or right button, and a click with Shift, Ctrl or Alt do nothing;
// so do the horizontal wheel and a wheel with a modifier.
func TestMouseTapRule(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		h := 24
		x, y := 4, h-2 // the input's row
		for _, tc := range []struct {
			name string
			msgs []tea.Msg
			tap  bool
		}{
			{"tap", tapAt(x, y), true},
			{"tap, the release's button unknown", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y}}, true},
			{"motion in the cell", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}}, true},
			{"moved and back", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x + 1, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}}, false},
			{"released elsewhere", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x + 1, Y: y, Button: tea.MouseLeft}}, false},
			{"release alone", []tea.Msg{tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}}, false},
			{"middle", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseMiddle}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseMiddle}}, false},
			{"right", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseRight}}, false},
			{"shift", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModShift}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModShift}}, false},
			{"ctrl", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModCtrl}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModCtrl}}, false},
			{"alt", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModAlt}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModAlt}}, false},
			{"a right press between", []tea.Msg{tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}, tea.MouseReleaseMsg{X: x, Y: y}}, false},
		} {
			m := mouseShell(Options{}, w, h)
			keys(m, "esc", "k")
			sel := m.pv.sel
			feed(m, tc.msgs...)
			if got := m.top() == modeInput; got != tc.tap {
				t.Errorf("%d, %s: back in the input %v, want %v", w, tc.name, got, tc.tap)
			}
			if !tc.tap && m.pv.sel != sel {
				t.Errorf("%d, %s: the selection moved", w, tc.name)
			}
		}
		for _, wh := range []tea.MouseWheelMsg{
			wheelAt(tea.MouseWheelLeft, 4, 3), wheelAt(tea.MouseWheelRight, 4, 3),
			{X: 4, Y: 3, Button: tea.MouseWheelUp, Mod: tea.ModShift},
			{X: 4, Y: 3, Button: tea.MouseWheelUp, Mod: tea.ModCtrl},
			{X: 4, Y: 3, Button: tea.MouseWheelDown, Mod: tea.ModAlt},
		} {
			m := mouseShell(Options{}, w, h)
			feed(m, wh)
			keys(m, "esc", "k")
			sel := m.pv.sel
			feed(m, wh)
			if m.top() != modeSelection || m.pv.sel != sel {
				t.Errorf("%d, %v: top %v, the selection moved %v", w, wh, m.top(), m.pv.sel != sel)
			}
		}
	}
}

// B7 (the part with the wheel): taps and the wheel do nothing with
// capture off, on the welcome screen, on a terminal too small, under a
// question, or under the help.
func TestMouseWhereNothing(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"capture off": func(m *Shell) { slashMouse(m) },
		"too small":   func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 20, Height: 6}) },
		"question":    func(m *Shell) { feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)}) },
		"help":        func(m *Shell) { keys(m, "f1") },
	} {
		m := mouseShell(Options{}, 72, 24)
		set(m)
		top := m.top()
		feed(m, wheelAt(tea.MouseWheelUp, 4, 3))
		feed(m, tapAt(4, 22)...)
		if m.top() != top || m.selecting() {
			t.Errorf("%s: top %v, want %v", name, m.top(), top)
		}
	}
	m := shellWith(Options{}, 72, 24, nil)
	feed(m, wheelAt(tea.MouseWheelUp, 4, 3))
	feed(m, tapAt(4, 22)...)
	if !m.welcome || m.top() != modeInput {
		t.Errorf("welcome: top %v", m.top())
	}
}

// C17, B7: on a pane still loading, or with no room, the wheel does
// nothing, and a tap on the input still goes back to it (from selection
// mode and the sidebar cursor).
func TestMouseNoPaneWheelInputTap(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"loading": func(m *Shell) {
			keys(m, "alt+2")
			feed(m, serverMsg{0, client.RoomView{RoomID: "o", Mode: store.Loading}})
		},
		"no room": func(m *Shell) { m.cur = roomRef{srv: 1} },
	} {
		for _, w := range []int{100, 72} {
			for _, ks := range [][]string{nil, {"esc"}, {"esc", "h"}} {
				m := mouseShell(Options{}, w, 30)
				set(m)
				if m.hasPane() && !m.loadingPane() {
					t.Fatalf("%s: the pane has a room, loaded", name)
				}
				keys(m, ks...)
				if len(ks) == 2 && m.top() != modeRooms {
					// h opens no cursor with no room: a heading tap does.
					tapSideText(t, m, "Example Chat")
				}
				if len(ks) == 2 && m.top() != modeRooms {
					t.Fatalf("%s at %d: ROOMS not open: top %v", name, w, m.top())
				}
				top := m.top()
				feed(m, wheelAt(tea.MouseWheelUp, w-1, 3))
				feed(m, wheelAt(tea.MouseWheelDown, w-1, 3))
				if m.top() != top || m.pv.hasSel {
					t.Errorf("%s at %d, %v: the wheel left %v for %v", name, w, ks, top, m.top())
				}
				feed(m, tapAt(4, 28)...)
				if m.top() != modeInput {
					t.Errorf("%s at %d, %v: a tap on the input left top %v", name, w, ks, m.top())
				}
			}
		}
	}
}

// B8 of M2.3f, as the cursor's Right: a wheel step that leaves the
// sidebar cursor is the user moving, so the server /add-server added does
// not take the view when its rooms come (the cursor was opened before the
// sign-in ended, so opening it did not end the wait). Found by the M2.4g
// code review (C1).
func TestMouseWheelLeavingCursorEndsFollow(t *testing.T) {
	m := followCursor(t)
	feed(m, wheelAt(tea.MouseWheelUp, m.width-1, 2))
	if m.top() != modeSelection {
		t.Fatalf("top %v", m.top())
	}
	if m.cur != (roomRef{0, "general"}) || m.following {
		t.Errorf("current %+v, following %v", m.cur, m.following)
	}
}

// B7 names no empty room, and B1 makes the wheel Shift+Up: in a loaded
// room with no rows, the wheel from the input enters selection mode, as
// Shift+Up does, and from the sidebar cursor leaves it for selection mode;
// a tap on the input still works. Found by the M2.4g code and spec
// reviews (C2, P1; C3 of the next run).
func TestMouseEmptyRoomTakesTaps(t *testing.T) {
	for _, w := range []int{100, 72} {
		for _, ks := range [][]string{nil, {"esc"}, {"esc", "h"}} {
			m := paneShell(Options{}, w, 30)
			if len(m.items()) != 0 || m.loadingPane() || !m.hasPane() {
				t.Fatalf("not an empty loaded room: %d items", len(m.items()))
			}
			keys(m, ks...)
			if m.top() == modeRooms && sidebarWidth(w) == 0 {
				t.Fatalf("%d: no sidebar cursor", w)
			}
			k := paneShell(Options{}, w, 30)
			keys(k, ks...)
			keys(k, "shift+up")
			feed(m, wheelAt(tea.MouseWheelUp, w-1, 3))
			if m.top() != modeSelection || m.inRooms() || (ks == nil && m.top() != k.top()) {
				t.Errorf("%d, %v: the wheel left top %v (Shift+Up: %v)", w, ks, m.top(), k.top())
			}
			feed(m, tapAt(4, 28)...)
			if m.top() != modeInput {
				t.Errorf("%d, %v: a tap on the input left top %v", w, ks, m.top())
			}
		}
	}
}
