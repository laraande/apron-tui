package ui

import (
	"slices"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Undo, the keys that delete to an end of the line, and Ctrl+Y (slice
// M4.1d1, docs/briefs/M4.1d1.md). The text is changed in draft.go alone;
// here are the steps it keeps and the keys.

const (
	// undoSteps is the most steps a text keeps; its steps also hold at most
	// maxDraft deleted runes (B6).
	undoSteps = 200
	// killHold: a Ctrl+K this soon after one that deleted does nothing
	// (B9), so that the key held down opens no switcher.
	killHold = discardWait
)

// undoKind is what made a step, which says what the next change may add to
// it (B2, B3).
type undoKind uint8

const (
	undoOwn  undoKind = iota // a step of its own
	undoWord                 // a word typed, with the spaces after it
	undoBack                 // a run of Backspace
	undoDel                  // a run of Delete
)

// undoStep is one change of a text: ins runes at rune at took the place of
// del. It keeps what it changed, not a copy of the text (B6).
type undoStep struct {
	at, ins int
	// del is what was there; a run of Backspace holds it last rune first,
	// so that each press only adds to it.
	del  []rune
	pos  int // the cursor before the step
	kind undoKind
	// picks are the text's before the step (M4.4a2, B23).
	picks []string
}

// removed is the runes the step took away, in their order in the text.
func (s undoStep) removed() []rune {
	if s.kind == undoBack {
		slices.Reverse(s.del)
	}
	return s.del
}

// undoLog is a text's steps, the oldest first.
type undoLog struct {
	steps []undoStep
	held  int  // the deleted runes the steps keep
	open  bool // the last step can still take more (B2)
}

// record notes that ins runes at rune at take the place of cut, the cursor
// having been at pos. A run goes on only where the cursor is where it left
// it and nothing else changed the text since; newWord starts a word's step.
func (l *undoLog) record(k undoKind, at int, cut []rune, ins, pos int, newWord bool) {
	if n := len(l.steps); n > 0 && l.open {
		s := &l.steps[n-1]
		switch {
		case k != s.kind:
		case k == undoWord && pos == s.at+s.ins && !newWord:
			s.ins += ins
			return
		case k == undoBack && pos == s.at && at+len(cut) == s.at:
			s.at = at
			for i := len(cut) - 1; i >= 0; i-- {
				s.del = append(s.del, cut[i])
			}
			l.held += len(cut)
			l.trim()
			return
		case k == undoDel && pos == s.at && at == s.at:
			s.del = append(s.del, cut...)
			l.held += len(cut)
			l.trim()
			return
		}
	}
	del := slices.Clone(cut)
	if k == undoBack {
		slices.Reverse(del)
	}
	l.steps = append(l.steps, undoStep{at: at, ins: ins, del: del, pos: pos, kind: k})
	l.held += len(cut)
	l.open = true
	l.trim()
}

// trim drops the oldest steps past either bound; the last step stays, so it
// can always be taken back (B6).
func (l *undoLog) trim() {
	n, held := 0, l.held
	for len(l.steps)-n > 1 && (len(l.steps)-n > undoSteps || held > maxDraft) {
		held -= len(l.steps[n].del)
		n++
	}
	// Delete clears what it leaves behind, so no dropped runes are held.
	l.steps, l.held = slices.Delete(l.steps, 0, n), held
}

// pop takes the last step; no later change adds to the one before it.
func (l *undoLog) pop() (undoStep, bool) {
	n := len(l.steps)
	if n == 0 {
		return undoStep{}, false
	}
	s := l.steps[n-1]
	l.steps = slices.Delete(l.steps, n-1, n)
	l.held -= len(s.del)
	l.open = false
	return s, true
}

// canUndo reports a text with a step to take back.
func (d *draftText) canUndo() bool { return len(d.past.steps) > 0 }

// wordEnd is the length of the first word of typed text, with the spaces
// and line breaks after it (B2).
func wordEnd(s []rune) int {
	for i := 1; i < len(s); i++ {
		if unicode.IsSpace(s[i-1]) && !unicode.IsSpace(s[i]) {
			return i
		}
	}
	return len(s)
}

// undoKey is Ctrl+Z (B1). One that changes the text counts as typing (B13)
// and closes the completion popup, which it never opens (B14).
func (m *Shell) undoKey() tea.Cmd {
	if cmd, ok := m.undoAttach(); ok {
		return cmd // M4.2b1, B14
	}
	if !m.takeBack() {
		return m.say("nothing to undo", stPlain)
	}
	m.wrote = true
	m.compPasted()
	return nil
}

// kill deletes the runes from a up to b for a key whose deletion Ctrl+Y puts
// back: Ctrl+K, Ctrl+U, Ctrl+W and Alt+Backspace. One that follows another
// directly, the cursor and the text as that one left them, is put back with
// it, in their order in the text; back says it deleted before the cursor
// (B11).
func (m *Shell) kill(a, b int, back bool) {
	cut := slices.Clone(m.draft[a:b])
	// Every change makes a new array (change), so the first rune's address
	// and the length say the text is the one the last kill left.
	joined := len(m.yankLeft) > 0 && first(m.draft) == first(m.yankLeft) && len(m.draft) == len(m.yankLeft) && m.pos() == m.yankAt
	m.change(undoOwn, a, b, nil)
	switch {
	case !joined:
		m.yank = cut
	case back:
		m.yank = slices.Concat(cut, m.yank)
	default:
		m.yank = append(m.yank, cut...)
	}
	m.yankLeft, m.yankAt = m.draft, m.pos()
	m.yankPicks, m.yankRef = m.picks, m.cur
	m.wrote = true
	m.userEmptiedSlash() // B15
}

// deleteToEnd is Ctrl+K, pressed as k (B7): it deletes to the end of the
// line typed, does nothing at the end of a line with more under it, and with
// no text after the cursor opens the switcher. key holds it back after a
// deletion (B9).
func (m *Shell) deleteToEnd(k string, msg tea.KeyPressMsg) tea.Cmd {
	p := m.pos()
	if p == len(m.draft) {
		cmd, _ := m.do(actSwitcher, k, msg)
		return cmd
	}
	_, end := m.lineAt(p)
	if end == p {
		return nil
	}
	m.kill(p, end, false)
	if m.slash != nil && len(m.draft) == 0 {
		m.killedAt = m.clock()
		return nil // B8: it ended the command line
	}
	return m.sayKilled()
}

// sayKilled starts killHold and says that Ctrl+K deleted (B8): where the
// long form does not fit, the short one. The notice's time is killedAt, by
// which holdKill knows it.
func (m *Shell) sayKilled() tea.Cmd {
	const back = "Ctrl+Y puts it back"
	cmd := m.say("deleted to the end"+m.glyphs().sep+back, stPlain)
	m.notice.short = sanitize.Line(back)
	m.killedAt = m.notice.at
	return cmd
}

// holdKill is a Ctrl+K within killHold of one that deleted (B9): it starts
// the wait again, and B8's words, where the bar still has them, so that they
// stay as long as the key is held.
func (m *Shell) holdKill() tea.Cmd {
	if m.notice != nil && m.notice.at.Equal(m.killedAt) {
		return m.sayKilled()
	}
	m.killedAt = m.clock()
	return nil
}

// deleteToStart is Ctrl+U (B10): from the start of the line typed to the
// cursor; at a line's start nothing.
func (m *Shell) deleteToStart() {
	p := m.pos()
	if start, _ := m.lineAt(p); start < p {
		m.kill(start, p, true)
	}
}

// putBack is Ctrl+Y (B11): what was deleted last goes in at the cursor, as a
// paste would, but without a question; a tab that an edit loaded stays one
// in an edit (B12).
func (m *Shell) putBack() tea.Cmd {
	if len(m.yank) == 0 {
		return m.say("nothing to put back", stPlain)
	}
	var add []rune
	if m.editing() {
		add = []rune(cleanKeepTabs(string(m.yank)))
	} else {
		add = m.cleaned(string(m.yank))
	}
	n := len(m.draft)
	cmd := m.put(add, undoOwn)
	if len(m.draft) != n {
		if m.cur == m.yankRef { // M4.4a2, B23: those picked come back too
			ids, _ := mentionsOf(add, func(id string) bool { return slices.Contains(m.yankPicks, id) })
			m.pick(ids...)
		}
		m.compPasted() // B14
	}
	return cmd
}
