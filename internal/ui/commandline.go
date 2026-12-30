package ui

import (
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The command line (docs/DESIGN.md §8.2; slice M4.1a2,
// docs/briefs/M4.1a2.md): `/` on a message or in the room list opens a
// line of its own in the input, with the list of commands above it, while
// the draft is set aside. Its text is in m.draft, so whatever works on a
// `/` draft works on it, and a command that clears the draft ends it. It
// is no mode and no draft of a room: it is never parked, and it ends in
// one place, settleSlash, at the end of an update (B4, B9).

// slashLine is the command line that is open.
type slashLine struct {
	// aside is the draft with its cursor and reply, and comp its popup's
	// state, which come back (B1, B12).
	aside draftState
	comp  completion
	// Where it began (B11): selection mode with view's selected row, or
	// with rooms the sidebar cursor on cursor.
	rooms      bool
	view       paneView
	cursor     roomRef
	cursorHead bool
	// room is the name the room in view had last, for B9's words; the
	// zero Safe where there is none.
	room sanitize.Safe
	// byUser: your Esc, Backspace, Ctrl+U or Ctrl+K emptied it (B8).
	byUser bool
}

// openSlash is `/` on a message or in the room list (B1, B2). With a line
// open already it goes back to it (B15).
func (m *Shell) openSlash() tea.Cmd {
	if m.slash != nil {
		m.toInput()
		return nil
	}
	if m.edit != nil {
		return m.editBusy()
	}
	m.slash = &slashLine{aside: draftState{m.draftText, m.reply, nil}, comp: m.comp,
		rooms: m.top() == modeRooms, view: m.pv, cursor: m.cursor, cursorHead: m.cursorHead}
	m.nameSlashRoom()
	m.replaceText([]rune("/"))
	m.inTop, m.reply = 0, nil
	m.comp = completion{}
	// B16: the user's move, which ends a follow.
	m.userMoved()
	if m.roomOf(m.cur) != nil {
		m.moved = true
	}
	m.toInput()
	return nil
}

// escSlash is your Esc on the line: its text goes, and with it the line
// (B4, B16).
func (m *Shell) escSlash() {
	m.userMoved()
	m.clearText()
	m.slash.byUser = true
}

// userEmptiedSlash notes that your key emptied the line (B8).
func (m *Shell) userEmptiedSlash() {
	if m.slash != nil && len(m.draft) == 0 {
		m.slash.byUser = true
	}
}

// nameSlashRoom keeps the name of the room in view for B9's words.
func (m *Shell) nameSlashRoom() {
	m.slash.room = sanitize.Safe{}
	if m.viewRoom(m.cur) != nil {
		m.slash.room = m.roomName(m.cur.srv, m.cur.id)
	}
}

// settleSlash ends the line when its text is empty (B4) or the view went to
// another room (B9), before the drafts are swapped: the draft set aside
// comes back, then what was opened on the line's text goes (B21), and the
// mode is where it began (B11). input says a key, a tap or a paste made
// this update.
func (m *Shell) settleSlash(input bool) tea.Cmd {
	l := m.slash
	if l == nil {
		return nil
	}
	moved := m.cur != m.draftAt
	if !moved && len(m.draft) > 0 {
		m.nameSlashRoom()
		return nil
	}
	lost := moved && !input && len(m.draft) > 0 && string(m.draft) != "/" && !m.slashWaits()
	byUser := l.byUser && !moved
	m.restoreDraft(l.aside.text)
	m.reply, m.inTop = l.aside.reply, 0
	m.comp = l.comp
	m.slash, m.wrote = nil, false // the draft that comes back was not typed
	m.stack = slices.DeleteFunc(m.stack, func(md mode) bool { return md == modeHistory })
	why := "the command ended"
	if moved {
		why = "its room is gone"
	}
	cmd := m.closePaste(why)
	if lost {
		words := "your command"
		if l.room.Width() > 0 {
			words += " in " + l.room.String()
		}
		cmd = m.say(words+" ended, not run", stWarn)
	}
	if !moved {
		m.slashReturns(l)
	}
	if !byUser {
		// B8: a key pressed now was meant for the line.
		m.ranAt = m.clock()
		m.closedAt = m.ranAt
	}
	return cmd
}

// slashWaits reports that the line holds the text of a command that ran and
// still waits, a /join's or an /add-server's sign-in, or whose question is
// open: it goes on without the line (B9).
func (m *Shell) slashWaits() bool {
	c := m.confirm
	if c != nil && c.quit {
		c = c.pasteOf // the question under Ctrl+C's, which a no brings back
	}
	// The command asks from the input; a question asked over the line, from
	// selection mode, has that mode under it.
	if c != nil && c.paste == nil && len(m.stack) == 2 && m.top() == modeConfirm {
		return true
	}
	text := strings.TrimRightFunc(string(m.draft), unicode.IsSpace)
	if a := m.signingFor; a != nil && a.at == m.draftAt && a.text == text {
		return true
	}
	w := joinWait{ref: m.draftAt, text: text}
	return slices.ContainsFunc(m.servers, func(s server) bool { return s.waitOf(w) >= 0 })
}

// slashReturns goes back to the mode the line began in, under an overlay or
// a question on top (B11). With selection mode or the sidebar cursor over
// the line, the mode stays.
func (m *Shell) slashReturns(l *slashLine) {
	if len(m.stack) > 1 && (m.stack[1] == modeSelection || m.stack[1] == modeRooms) {
		return
	}
	back := []mode{modeSelection}
	// A follow moves no view from the sidebar cursor (viewMayMove).
	if l.rooms && m.jf == nil && !m.following {
		back = append(back, modeRooms)
		m.cursor, m.cursorHead = l.cursor, l.cursorHead
	}
	m.stack = slices.Insert(m.stack, 1, back...)
	if v := l.view; v.ref == m.cur && v.hasSel {
		m.pv.sel, m.pv.hasSel = v.sel, true
		m.pv.anchor, m.pv.delta, m.pv.anchored = v.anchor, v.delta, v.anchored
		m.pv.bottom, m.pv.held = v.bottom, false
		// A page's view stays too (found by the code review: it scrolled on).
		m.pv.paged = v.paged
		// What the last move left: a selection you moved stays where it is
		// when a read state or a view comes (unread.go, open), and Enter on
		// a gap row loads from the side you came from (found by the code
		// review).
		m.pv.moved, m.pv.side, m.pv.up = m.pv.moved || v.moved, v.side, v.up
	}
	m.settleRooms()
}

// sendSlash is Enter on the line: it runs a command and never sends a
// message (B5).
func (m *Shell) sendSlash() tea.Cmd {
	text := strings.TrimRight(string(m.draft), "\n")
	switch {
	case !isCommand(text):
		return m.say("a command starts with one /", stWarn)
	case strings.TrimSpace(text) == "/":
		return nil
	}
	return m.command(text)
}

// slashBar draws the line's bar at width w (B10): the room a command acts
// on, or the server where no room is in view.
func (m *Shell) slashBar(w int) line {
	if m.viewRoom(m.cur) != nil {
		return m.asideBar(w, "command in "+m.roomName(m.cur.srv, m.cur.id).String())
	}
	text := "command"
	if s := m.current(); s != nil {
		text += " for " + s.name().String()
	}
	return m.asideBar(w, text)
}
