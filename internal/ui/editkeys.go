package ui

import (
	"slices"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// The input's keys that move and delete further than one cluster (slice
// M4.1b, docs/briefs/M4.1b.md): by a word, to the start and end of the line
// typed and of the row on screen, and the deletions of a word and of the
// character after the cursor.

// movesDraft reports an action that moves the cursor (B1–B3).
func movesDraft(a action) bool { return a >= actLineStart && a <= actWordRight }

// editsDraft reports one of the actions of M4.1b and M4.1d1 that move or
// change the text.
func editsDraft(a action) bool {
	return a >= actLineStart && a <= actUndo || a == actDeleteToStart
}

// wordRune reports a rune of a word: a letter or digit of any script
// (B4). A cluster counts by its first rune.
func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func notWordRune(r rune) bool { return !wordRune(r) }

func notSpace(r rune) bool { return !unicode.IsSpace(r) }

// skipBack goes back from boundary i of b over the clusters that in takes,
// and gives the boundary it stops at.
func (d *draftText) skipBack(b []int, i int, in func(rune) bool) int {
	for i > 0 && in(d.draft[b[i-1]]) {
		i--
	}
	return i
}

// wordLeft is the start of the word before the cursor, or of the one it is
// in; the text's start with no word left (B3).
func (d *draftText) wordLeft() int {
	b := d.bounds()
	i, _ := slices.BinarySearch(b, d.pos())
	i = d.skipBack(b, i, notWordRune)
	return b[d.skipBack(b, i, wordRune)]
}

// wordRight is the end of the word after the cursor, or of the one it is
// in; the text's end with no word left (B3).
func (d *draftText) wordRight() int {
	b := d.bounds()
	i, found := slices.BinarySearch(b, d.pos())
	if !found {
		i-- // inside a cluster (B6): that one
	}
	for i < len(b)-1 && notWordRune(d.draft[b[i]]) {
		i++
	}
	for i < len(b)-1 && wordRune(d.draft[b[i]]) {
		i++
	}
	return b[i]
}

// spaceWordStart is where Ctrl+W deletes back to: over the spaces and line
// breaks before the cursor, then back to the next one (B5).
func (d *draftText) spaceWordStart() int {
	b := d.bounds()
	i, _ := slices.BinarySearch(b, d.pos())
	i = d.skipBack(b, i, unicode.IsSpace)
	return b[d.skipBack(b, i, notSpace)]
}

// nextBound is the end of the cluster after the cursor, or of the one it is
// in; the text's end at the end.
func (d *draftText) nextBound() int {
	for _, x := range d.bounds() {
		if x > d.pos() {
			return x
		}
	}
	return len(d.draft)
}

// rowSpan is where Home and End go: the start and end of the row on screen
// that the cursor is drawn on (B2). Where the line goes on in the next row,
// the end is short of the row's text, since the place after it is drawn
// there (rowEnds says where).
func (m *Shell) rowSpan() (start, end int) {
	rows, cr, _, _ := m.inputShape(m.width, m.height)
	return rowEnds(rows, cr)
}

// rowAim is the column a run of Up and Down aims at (M4.1c, B6), and what
// the last of them left: the next one keeps the column only when it is the
// next input of the user, on the same text in the same room, with the
// cursor still there. A new terminal width forgets it.
type rowAim struct {
	input     uint64 // Shell.inputs at the last press
	col       int
	room      roomRef
	draft     *rune
	runes, at int
}

// upDown is Up (by -1) and Down (by 1) in a draft: to the row above or
// below, of the same line or another, at the column the first of several
// presses found the cursor at; on the first row Up stays, and on the last
// Down (M4.1c, B5, B6). It never opens a completion list (B10).
func (m *Shell) upDown(by int) {
	rows, cr, col, _ := m.inputShape(m.width, m.height)
	if a := m.aim; a.input+1 == m.inputs && a.room == m.draftAt && a.draft == first(m.draft) && a.runes == len(m.draft) && a.at == m.pos() {
		col = a.col
	}
	if k := cr + by; k >= 0 && k < len(rows) {
		m.setPos(rowPlace(rows, k, col))
	}
	m.aim = rowAim{input: m.inputs, col: col, room: m.draftAt, draft: first(m.draft), runes: len(m.draft), at: m.pos()}
	m.comp.jumped = true
}

// moveDraft is a move's key (B1–B3). It never opens a completion list
// (B9; compSync).
func (m *Shell) moveDraft(a action) {
	switch a {
	case actLineStart:
		start, _ := m.lineAt(m.pos())
		m.setPos(start)
	case actLineEnd:
		_, end := m.lineAt(m.pos())
		m.setPos(end)
	case actRowStart:
		start, _ := m.rowSpan()
		m.setPos(start)
	case actRowEnd:
		_, end := m.rowSpan()
		m.setPos(end)
	case actWordLeft:
		m.setPos(m.wordLeft())
	case actWordRight:
		m.setPos(m.wordRight())
	}
	m.comp.jumped = true
}

// deleteKeyed is a deletion's key k (B5, B6). One that takes something
// counts as typing (B8); Ctrl+Y puts back what Ctrl+W and Alt+Backspace
// took (M4.1d1, B11). One that empties the command line ends it, back
// in MESSAGES or ROOMS (slashReturns), where these keys do nothing: held
// down, k never reaches the draft that comes back (B10).
func (m *Shell) deleteKeyed(a action, k string) {
	from, to := m.pos(), m.pos()
	switch {
	case a == actDeleteAfter:
		to = m.nextBound()
	case k == "ctrl+w":
		from = m.spaceWordStart()
	default: // Alt+Backspace
		from = m.wordLeft()
	}
	switch {
	case from == to:
	case a == actDeleteAfter:
		m.change(undoDel, from, to, nil)
		m.wrote = true
		m.userEmptiedSlash()
	default:
		m.kill(from, to, true)
	}
}

// spentByEsc reports that the Esc of an Alt+key stayed in the input and the
// key alone, plain, is one of those, or one of the editor's (M4.1d2, B3),
// which then does nothing (M4.1b, B7; M4.1d1, B16).
func (m *Shell) spentByEsc(plain tea.KeyPressMsg) bool {
	a := lookup(plain.String(), modeInput, len(m.draft) == 0)
	return m.top() == modeInput && (editsDraft(a) || a == actDraftEditor)
}
