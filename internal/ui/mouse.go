package ui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/store"
)

// The mouse (docs/DESIGN.md §8.1 "Mouse", decision D2; slice M2.4g,
// docs/briefs/M2.4g.md): capture is on by default (config.toml's mouse),
// and Ctrl+Y or /mouse turns it off and on until apron-tui quits, so that
// the terminal's own text selection works. The view overlay and the
// server panel turn it off while they are open: they hold text worth
// copying.
//
// The wheel (B1) acts as k or j in selection mode, wherever the pointer
// is. A tap (B8) is a release of the left button, with no movement since
// its press, in the cell of the press; a tap on the input goes back to
// it. Hit tests read the rows shellLines draws (DESIGN §8.1: no second
// layout). Taps and the wheel do nothing where B7 says (mouseTakes).

// mousePress is the left button's press a tap may end, kept from the press to
// its release (B8).
type mousePress struct {
	x, y  int
	moved bool // the pointer left the cell since the press
}

// mouse handles a mouse message: the wheel at once, a tap at its
// release. Taps and the wheel go to apron-tui only while capturing; a
// terminal may still send one after capture went off.
func (m *Shell) mouse(msg tea.MouseMsg) tea.Cmd {
	mo := msg.Mouse()
	plain := mo.Mod&(tea.ModShift|tea.ModCtrl|tea.ModAlt) == 0
	switch msg.(type) {
	case tea.MouseClickMsg:
		m.pressed = nil
		if mo.Button == tea.MouseLeft && plain {
			m.pressed = &mousePress{x: mo.X, y: mo.Y}
		}
	case tea.MouseMotionMsg:
		if p := m.pressed; p != nil && (mo.X != p.x || mo.Y != p.y) {
			p.moved = true
		}
	case tea.MouseReleaseMsg:
		// The release's button is not always known (X10 reports none):
		// the press says which it was.
		p := m.pressed
		m.pressed = nil
		if p != nil && !p.moved && mo.X == p.x && mo.Y == p.y && plain && m.capturing() && m.mouseTakes() {
			return m.tap(mo.X, mo.Y)
		}
	case tea.MouseWheelMsg:
		if plain && m.capturing() && m.mouseTakes() {
			switch mo.Button {
			case tea.MouseWheelUp:
				m.wheel(actScrollUp)
			case tea.MouseWheelDown:
				m.wheel(actScrollDown)
			}
		}
	}
	return nil
}

// mouseTakes reports whether taps and the wheel do anything now (B7): not
// on the welcome screen, a terminal too small to draw, while a question
// is open, or while an overlay or a menu is open; only in INSERT, SELECT
// and ROOMS. On a pane with no room or still loading, only the pane
// ignores them (wheel, tap): taps on the sidebar and the input work.
func (m *Shell) mouseTakes() bool {
	if m.welcome || m.width < minWidth || m.height < minHeight || m.menu != nil || m.asking() {
		return false
	}
	switch m.top() {
	case modeInput, modeSelection, modeRooms:
		return true
	}
	return false
}

// paneIdle reports whether the pane has no room or is still loading: its
// rows take no taps and the wheel does nothing (B7).
func (m *Shell) paneIdle() bool {
	return !m.hasPane() || m.loadingPane()
}

// wheel is one wheel event (B1): a in selection mode, with all that a
// key does there; from the input it enters selection mode on the newest
// message and moves no further, as Shift+Up does; from the sidebar cursor
// it leaves the cursor for selection mode, then moves. Leaving the cursor
// is the user moving, as its Right is: a server /add-server added no
// longer takes the view (B8 of M2.3f; do). On a pane with no room or
// still loading (B7) it does nothing; in a loaded room with no rows it
// still enters selection mode, as Shift+Up does.
func (m *Shell) wheel(a action) {
	if m.paneIdle() {
		return // nothing to select
	}
	switch m.top() {
	case modeInput:
		m.enterSelect()
		return
	case modeRooms:
		m.pop() // the cursor's Right: the selection where it was
		m.following = false
	}
	m.scroll(a)
}

// tap is a tap at cell x, y (B8). On the input's rows it goes back to the
// input.
func (m *Shell) tap(x, y int) tea.Cmd {
	if top := m.height - 1 - m.inputHeight(); y >= top && y < m.height-1 {
		m.toInput()
	}
	return nil
}

// loadingPane reports whether the pane shows `loading…` alone: the room's
// view is still loading and holds no rows, and no post of yours waits
// in it.
func (m *Shell) loadingPane() bool {
	p := m.panes[m.cur]
	return p != nil && p.view != nil && p.view.Mode == store.Loading && len(p.view.Rows) == 0 && len(m.postsAt(m.cur)) == 0
}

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
