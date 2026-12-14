package ui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// The mouse (docs/DESIGN.md §8.1 "Mouse", decision D2; slice M2.4g,
// docs/briefs/M2.4g.md): capture is on by default (config.toml's mouse),
// and Ctrl+Y or /mouse turns it off and on until apron-tui quits, so that
// the terminal's own text selection works. The view overlay and the
// server panel turn it off while they are open: they hold text worth
// copying.

// capturing reports whether the View asks for mouse events: the session's
// setting, unless the view overlay or the server panel is on the stack.
func (m *Shell) capturing() bool {
	return !m.mouseOff && !slices.Contains(m.stack, modeView) && !slices.Contains(m.stack, modeServer)
}

// mouseMode is the View's mouse mode (capturing).
func (m *Shell) mouseMode() tea.MouseMode {
	if m.capturing() {
		return tea.MouseModeCellMotion
	}
	return tea.MouseModeNone
}

// toggleMouse is Ctrl+Y (B4): capture off or on for the session, never
// written to config.toml, and a notice that says which.
func (m *Shell) toggleMouse() tea.Cmd {
	m.mouseOff = !m.mouseOff
	if m.mouseOff {
		return m.say("mouse off"+m.glyphs().sep+"Ctrl+Y turns it back on", stPlain)
	}
	return m.say("mouse on", stPlain)
}

// mouseLine is /mouse (B4): a local command, never sent as a command, now
// or after M3 (N116). It toggles as Ctrl+Y does, saved to the input
// history and the draft cleared; with a word after it, it says it takes
// none, and changes nothing.
func (m *Shell) mouseLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/mouse takes nothing after it", stWarn)
	}
	m.remember(text) // it ran: saved (history.go, B1 of M2.3e)
	m.draft, m.back, m.inTop = nil, 0, 0
	return m.toggleMouse()
}

// mouseHint is what the mode's longest hint ends with in INSERT, SELECT
// and ROOMS (B5): how to select text while capture is on, and that it is
// off while it is off.
func (m *Shell) mouseHint() string {
	g := m.glyphs()
	if m.mouseOff {
		return g.sep + "mouse off" + g.sep + "Ctrl+Y"
	}
	return g.sep + "Ctrl+Y select text"
}
