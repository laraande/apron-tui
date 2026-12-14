package ui

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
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

// C1: capture is on at the start, and the View asks for cell motion.
func TestMouseOnAtStart(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 24)
		if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
			t.Errorf("%d columns: MouseMode %v, want cell motion", w, got)
		}
	}
	// The welcome screen and a terminal too small follow the setting too
	// (B7).
	if got := shellWith(Options{}, 72, 24, nil).View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("welcome: MouseMode %v", got)
	}
	if got := mouseShell(Options{}, 20, 5).View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("too small: MouseMode %v", got)
	}
}

// C2, B4: Ctrl+Y and /mouse turn capture off and on, with their notices;
// /mouse with a word after it says it takes none and changes nothing.
// Nothing but the notice's tick comes back: nothing is written.
func TestMouseToggle(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	noFileWrites(t, m)
	cmd := keys(m, "ctrl+y")
	if m.View().MouseMode != tea.MouseModeNone || cmd == nil {
		t.Fatalf("Ctrl+Y: MouseMode %v", m.View().MouseMode)
	}
	if bar := statusBar(m); !strings.Contains(bar, "mouse off · Ctrl+Y turns it back on") {
		t.Errorf("off: %q", bar)
	}
	cmd = keys(m, "ctrl+y")
	if m.View().MouseMode != tea.MouseModeCellMotion || cmd == nil {
		t.Fatalf("Ctrl+Y again: MouseMode %v", m.View().MouseMode)
	}
	if bar := statusBar(m); !strings.Contains(bar, " mouse on ") {
		t.Errorf("on: %q", bar)
	}

	keys(m, typed("/mouse")...)
	cmd = keys(m, "enter")
	if m.View().MouseMode != tea.MouseModeNone || cmd == nil || len(m.draft) != 0 {
		t.Fatalf("/mouse: MouseMode %v, draft %q", m.View().MouseMode, string(m.draft))
	}
	if h := m.historyHere(); !slices.Equal(h, []string{"/mouse"}) {
		t.Errorf("history %q", h)
	}
	if bar := statusBar(m); !strings.Contains(bar, "mouse off · Ctrl+Y turns it back on") {
		t.Errorf("/mouse off: %q", bar)
	}
	keys(m, typed("/mouse on")...)
	keys(m, "enter")
	if m.View().MouseMode != tea.MouseModeNone || string(m.draft) != "/mouse on" {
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
			m := mouseShell(Options{}, 100, 24)
			if off {
				keys(m, "ctrl+y")
			}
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

// B5: Ctrl+Y works in the help, the Preferences, the switcher and the
// history popup, which stay open; while a question is open it does
// nothing.
func TestMouseToggleWhere(t *testing.T) {
	for name, open := range map[string][]string{"help": {"f1"}, "prefs": {"f2"}, "switcher": {"ctrl+k"}, "history": {"ctrl+r"}} {
		m := mouseShell(Options{}, 100, 24)
		keys(m, open...)
		top := m.top()
		keys(m, "ctrl+y")
		if !m.mouseOff || m.top() != top || m.View().MouseMode != tea.MouseModeNone {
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

// C5, B5: the hint in INSERT, SELECT and ROOMS on the longest hint only,
// `Ctrl+Y select text` with capture on and `mouse off · Ctrl+Y` with it
// off; the overlays and a question show none.
func TestMouseHint(t *testing.T) {
	for _, off := range []bool{false, true} {
		want := "Ctrl+Y select text"
		if off {
			want = "mouse off · Ctrl+Y"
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
			if bar := statusBar(m); strings.Contains(bar, "Ctrl+Y") || !strings.Contains(bar, "i back") && name != "insert" {
				t.Errorf("%s at 72 (off %v): %q", name, off, bar)
			}
		}
		for name, ks := range map[string][]string{"help": {"f1"}, "prefs": {"f2"}, "switcher": {"ctrl+k"}, "history": {"ctrl+r"}, "view": {"esc", "v"}, "panel": {"f3"}} {
			m := mouseShell(Options{}, 100, 24)
			m.mouseOff = off
			keys(m, ks...)
			if bar := statusBar(m); strings.Contains(bar, "Ctrl+Y") {
				t.Errorf("%s (off %v): %q", name, off, bar)
			}
		}
		m := mouseShell(Options{}, 100, 24)
		m.mouseOff = off
		feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
		if bar := statusBar(m); strings.Contains(bar, "Ctrl+Y") {
			t.Errorf("question (off %v): %q", off, bar)
		}
	}
}

// TestMouseGolden pins the status bar's hint with capture on and off, in
// INSERT, SELECT and ROOMS, and the notice of Ctrl+Y (B4, B5).
func TestMouseGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		keys []string
	}{
		{"insert-on", 100, nil},
		{"insert-off", 100, []string{"ctrl+y", "x"}},
		{"select-on", 130, []string{"esc"}},
		{"select-off", 130, []string{"ctrl+y", "esc"}},
		{"select100", 100, []string{"esc"}},
		{"rooms-on", 100, []string{"esc", "h"}},
		{"rooms-off", 100, []string{"ctrl+y", "esc", "h"}},
		{"notice-off", 100, []string{"ctrl+y"}},
		{"notice-on", 100, []string{"ctrl+y", "ctrl+y"}},
		{"insert-off72", 72, []string{"ctrl+y", "x"}},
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
	if bar := statusBar(m); !strings.Contains(bar, "mouse off · Ctrl+Y") {
		t.Errorf("%q", bar)
	}
}

// C6, B9: the Preferences show mouse in effect and where it comes from:
// the default, config.toml, or Ctrl+Y or /mouse until quit.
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
		{"ctrl+y", nil, true, "mouse false Ctrl+Y or /mouse, until quit"},
		{"file then ctrl+y", &f, true, "mouse true Ctrl+Y or /mouse, until quit"},
	} {
		p, o := samplePrefs()
		p.Mouse, o.MouseOff = tc.file, tc.file != nil && !*tc.file
		m := prefsShell(o, 100, 60)
		if tc.toggle {
			keys(m, "ctrl+y")
		}
		keys(m, "f2")
		if s := strings.Join(strings.Fields(prose(m)), " "); !strings.Contains(s, tc.want) {
			t.Errorf("%s: no %q in\n%s", tc.name, tc.want, prose(m))
		}
	}
}

// C7, B9: a reload that changes mouse sets capture to it, replacing a
// Ctrl+Y toggle; one that leaves it keeps the toggle.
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
			keys(m, "ctrl+y")
		}
		if tc.name == "false replaces a toggle back on" {
			keys(m, "ctrl+y") // off, then on again: as the file said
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
