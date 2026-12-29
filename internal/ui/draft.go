package ui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// draftText is a text being written in the input and the cursor's place in
// it: the draft in view, which Shell embeds, and each one kept aside
// (draftState). This file alone assigns the two (TestDraftChangedInOneFile).
//
// The text is never changed in place: each edit makes a new array or a
// shorter slice of the old one, so the layout cache can tell drafts apart
// by their first rune's address and their length (inputKey).
type draftText struct {
	draft []rune
	back  int // the cursor, as runes after it
	// walks counts the walks over the text's clusters (M4.1b: a key makes a
	// fixed number).
	walks int
}

// textOf is text as a draft, the cursor at its end.
func textOf(text []rune) draftText { return draftText{draft: text} }

// replaceText puts text in place of the draft, the cursor at its end.
func (d *draftText) replaceText(text []rune) { *d = textOf(text) }

// clearText empties the draft.
func (d *draftText) clearText() { *d = draftText{} }

// restoreDraft puts a draft that was kept aside back, with its cursor.
func (d *draftText) restoreDraft(kept draftText) { *d = kept }

// pos is the cursor's place in the draft, in runes.
func (d *draftText) pos() int { return len(d.draft) - min(max(d.back, 0), len(d.draft)) }

// setPos puts the cursor at rune p of the draft.
func (d *draftText) setPos(p int) { d.back = len(d.draft) - min(max(p, 0), len(d.draft)) }

// addText inserts text at the cursor, which goes after it.
func (d *draftText) addText(text []rune) {
	p := d.pos()
	out := make([]rune, 0, len(d.draft)+len(text))
	d.draft = append(append(append(out, d.draft[:p]...), text...), d.draft[p:]...)
}

// cutRange deletes the runes from a up to b; the cursor goes to a.
func (d *draftText) cutRange(a, b int) {
	d.draft = append(d.draft[:a:a], d.draft[b:]...)
	d.setPos(a)
}

// cleanTyped is typed or pasted text as the draft holds it (S-M11; the
// widget's part of docs/DESIGN.md §9.1): each of \r\n, \r and \n is one
// \n (V-UX-3), a tab is a space, and other control characters and the
// bidirectional controls (N1, which sanitize.Outgoing removes anyway when
// it is sent) are dropped, so that the draft is drawn as it is measured.
func cleanTyped(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), sanitize.Outgoing(string(r)) == "":
			return -1
		}
		return r
	}, s)
}

// insert puts typed or pasted text at the cursor; the draft holds at most
// maxDraft runes, and the status bar says when text was left out.
func (m *Shell) insert(s string) tea.Cmd {
	s = cleanTyped(s)
	if m.titling() {
		s = oneTitleLine(s) // M3.7a2, B5
	}
	add := []rune(s)
	room := max(maxDraft-len(m.draft), 0)
	cut := len(add) > room
	add = add[:min(len(add), room)]
	if len(add) > 0 {
		m.addText(add)
		m.wrote = true
	}
	if cut {
		return m.sayErr(fmt.Sprintf("the input holds at most %d KiB: the rest was left out", maxDraft/1024))
	}
	return nil
}

// bounds are the rune offsets at which the draft's grapheme clusters start,
// and its length: where the cursor may stand.
func (d *draftText) bounds() []int {
	d.walks++
	b := []int{0}
	n := 0
	sanitize.Clusters(string(d.draft), func(c string, _ int) bool {
		n += utf8.RuneCountInString(c)
		b = append(b, n)
		return true
	})
	return b
}

// left and right move the cursor one cluster.
func (d *draftText) left() {
	p := d.pos()
	b := d.bounds()
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < p {
			d.setPos(b[i])
			return
		}
	}
}

func (d *draftText) right() { d.setPos(d.nextBound()) }

// deleteBack deletes the cluster before the cursor (Backspace, Ctrl+H).
func (m *Shell) deleteBack() {
	p := m.pos()
	if p == 0 {
		return
	}
	m.left()
	m.cutRange(m.pos(), p)
	m.wrote = true
}

// lineAt is the start and end (before its \n) of the draft's line that
// holds rune p.
func (d *draftText) lineAt(p int) (int, int) {
	a := p
	for a > 0 && d.draft[a-1] != '\n' {
		a--
	}
	b := p
	for b < len(d.draft) && d.draft[b] != '\n' {
		b++
	}
	return a, b
}

// lineUp and lineDown move the cursor to the same column of the line above
// or below, or to that line's end; on the first or last line nothing
// moves (the mockup's smaller choices: by the draft's lines, not by the
// rows they wrap into).
func (d *draftText) lineUp() {
	a, _ := d.lineAt(d.pos())
	if a == 0 {
		return
	}
	col := d.pos() - a
	pa, pb := d.lineAt(a - 1)
	d.setPos(min(pa+col, pb))
	d.snap()
}

func (d *draftText) lineDown() {
	a, b := d.lineAt(d.pos())
	if b >= len(d.draft) {
		return
	}
	col := d.pos() - a
	na, nb := d.lineAt(b + 1)
	d.setPos(min(na+col, nb))
	d.snap()
}

// snap moves the cursor back to the start of the cluster it is in.
func (d *draftText) snap() {
	p := d.pos()
	at := 0
	for _, x := range d.bounds() {
		if x <= p {
			at = x
		}
	}
	d.setPos(at)
}

// deleteLine is Ctrl+U on a draft: the cursor's line goes, with a line
// break next to it; a draft of one line becomes empty.
func (m *Shell) deleteLine() {
	a, b := m.lineAt(m.pos())
	switch {
	case b < len(m.draft):
		b++ // its \n
	case a > 0:
		a-- // the last line: the \n before it
	}
	m.wrote = m.wrote || b > a
	m.cutRange(a, b)
}
