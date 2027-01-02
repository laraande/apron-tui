package ui

import (
	"fmt"
	"slices"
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
	// past is what Ctrl+Z takes back (undo.go). It goes with the text, and
	// a text put in place of it starts with none (M4.1d1, B4, B5).
	past undoLog
	// picks are the user_ids of those you picked in the member list to
	// mention in this text (§3.5.5; M4.4a2, B23). A change makes a new array.
	picks []string
	// walks counts the walks over the text's clusters (M4.1b: a key makes a
	// fixed number).
	walks int
}

// textOf is text as a draft, the cursor at its end.
func textOf(text []rune) draftText { return draftText{draft: text} }

// replaceText puts text in place of the draft, the cursor at its end.
func (d *draftText) replaceText(text []rune) { *d = textOf(text) }

// with is text, which holds d's own or is the part of it that stays, as a
// draft of its own, the cursor at its end: those picked into d stay picked
// (M4.4a2, B23). Where no text stays, they go with it.
func (d *draftText) with(text []rune) draftText {
	if len(text) == 0 {
		return draftText{}
	}
	return draftText{draft: text, picks: d.picks}
}

// pick adds ids to those picked into the text, after the change that put them
// there, which Ctrl+Z takes back with them (M4.4a2, B23).
func (d *draftText) pick(ids ...string) {
	for _, id := range ids {
		if !slices.Contains(d.picks, id) {
			d.picks = append(slices.Clip(d.picks), id)
		}
	}
}

// clearText empties the draft.
func (d *draftText) clearText() { *d = draftText{} }

// restoreDraft puts a draft that was kept aside back, with its cursor.
func (d *draftText) restoreDraft(kept draftText) { *d = kept }

// pos is the cursor's place in the draft, in runes.
func (d *draftText) pos() int { return len(d.draft) - min(max(d.back, 0), len(d.draft)) }

// setPos puts the cursor at rune p of the draft.
func (d *draftText) setPos(p int) { d.back = len(d.draft) - min(max(p, 0), len(d.draft)) }

// change puts add in place of the runes from a up to b, in a new array; the
// cursor goes after add. It is a step Ctrl+Z takes back, of kind k (undo.go;
// M4.1d1, B2, B3). Where add is what was there, nothing is done.
func (d *draftText) change(k undoKind, a, b int, add []rune) {
	cut := d.draft[a:b]
	if slices.Equal(cut, add) {
		return
	}
	// B2: a word of typing starts at the first other character after a
	// space or line break.
	newWord := a > 0 && len(add) > 0 && unicode.IsSpace(d.draft[a-1]) && !unicode.IsSpace(add[0])
	d.past.record(k, a, cut, len(add), d.pos(), newWord)
	d.past.steps[len(d.past.steps)-1].picks = d.picks
	d.draft = slices.Concat(d.draft[:a], add, d.draft[b:])
	d.setPos(a + len(add))
}

// takeBack takes the last step back, text and cursor, and reports whether
// there was one (M4.1d1, B1).
func (d *draftText) takeBack() bool {
	s, ok := d.past.pop()
	if !ok {
		return false
	}
	d.draft = slices.Concat(d.draft[:s.at], s.removed(), d.draft[s.at+s.ins:])
	d.setPos(s.pos)
	d.picks = s.picks
	return true
}

// startAnew forgets the steps: Ctrl+Z stops at the text as it is (M4.1d1,
// B5).
func (d *draftText) startAnew() { d.past = undoLog{} }

// cleanTyped is typed or pasted text as the draft holds it (S-M11; the
// widget's part of docs/DESIGN.md §9.1): each of \r\n, \r and \n is one
// \n (V-UX-3), a tab is a space, and other control characters and the
// bidirectional controls (N1, which sanitize.Outgoing removes anyway when
// it is sent) are dropped, so that the draft is drawn as it is measured.
func cleanTyped(s string) string { return strings.ReplaceAll(cleanKeepTabs(s), "\t", " ") }

// cleanKeepTabs is cleanTyped, but a tab stays: for Ctrl+Y in an edit, whose
// text may hold tabs (M4.1d1, B12).
func cleanKeepTabs(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t':
			return r
		case unicode.IsControl(r), sanitize.Outgoing(string(r)) == "":
			return -1
		}
		return r
	}, s)
}

// insert puts pasted text at the cursor, a step of its own (M4.1d1, B3);
// the draft holds at most maxDraft runes, and the status bar says when text
// was left out.
func (m *Shell) insert(s string) tea.Cmd { return m.put(m.cleaned(s), undoOwn) }

// typeIn puts typed text at the cursor, as insert does, a step for each of
// its words (M4.1d1, B2), however many one key event brings.
func (m *Shell) typeIn(s string) tea.Cmd { return m.put(m.cleaned(s), undoWord) }

// cleaned is typed or pasted text as the input in view takes it.
func (m *Shell) cleaned(s string) []rune {
	s = cleanTyped(s)
	if m.titling() {
		s = oneTitleLine(s) // M3.7a2, B5
	}
	return []rune(s)
}

// put inserts the clean text add at the cursor, in steps of kind k.
func (m *Shell) put(add []rune, k undoKind) tea.Cmd {
	room := max(maxDraft-len(m.draft), 0)
	cut := len(add) > room
	add = add[:min(len(add), room)]
	for len(add) > 0 {
		n := len(add)
		if k == undoWord {
			n = wordEnd(add)
		}
		p := m.pos()
		m.change(k, p, p, add[:n])
		add = add[n:]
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
	a := m.pos()
	m.setPos(p) // the step keeps the cursor from before it
	m.change(undoBack, a, p, nil)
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
