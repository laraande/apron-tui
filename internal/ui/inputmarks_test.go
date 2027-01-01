package ui

import (
	"testing"
)

// markDrafts are drafts that hold a character the input draws otherwise
// than the width table counts it: a prepended concatenation mark (U+0600
// and its kind), which is not drawn while what follows it is, and U+2028
// and U+2029, each drawn as a space.
var markDrafts = map[string]string{
	"end of ayah":           "ab\u06dd12",
	"number sign":           "\u060012 ab",
	"abbreviation mark":     "a\u070f\u0710b",
	"before a wide letter":  "a\u06dd中b",
	"two in a row":          "a\u0600\u06dd1b",
	"line separator":        "ab\u2028cd",
	"paragraph separator":   "ab\u2029cd",
	"at the start of a row": "\u06dd1\n\u06dd2 a",
}

// The cursor stands right after the drawn text it is after, wherever it is
// in the draft.
func TestInputCursorAfterDrawnText(t *testing.T) {
	for name, s := range markDrafts {
		t.Run(name, func(t *testing.T) {
			m := NewShell(oneServer(), Options{})
			m.insert(s)
			if string(m.draft) != s {
				t.Fatalf("the draft holds %q of %q", string(m.draft), s)
			}
			for _, pos := range m.bounds() {
				rows, cr, cc := inputLayout(m.draft, pos, 40)
				before := inputRow{text: string(m.draft[rows[cr].off:pos])}
				if want := dimRange(before, 0, 0, nil).width(); cc != want {
					t.Errorf("cursor before rune %d: cell %d, the text before it ends at %d", pos, cc, want)
				}
			}
		})
	}
}

// A tap finds the character drawn at the tapped cell.
func TestInputTapFindsDrawnCharacter(t *testing.T) {
	for _, tc := range []struct {
		s         string
		cell, pos int
	}{
		{"ab\u06dd12", 2, 2}, // the 1, with the mark before it
		{"ab\u06dd12", 3, 4}, // the 2
		{"ab\u2028cd", 2, 2}, // the space drawn for U+2028
		{"ab\u2028cd", 3, 3}, // the c
	} {
		rows, _, _ := inputLayout([]rune(tc.s), 0, 40)
		if got := rowPlace(rows, 0, tc.cell); got != tc.pos {
			t.Errorf("%q, cell %d: rune %d, want %d", tc.s, tc.cell, got, tc.pos)
		}
	}
}

// No row is drawn wider than the input, whose last cell would be cut off.
func TestInputRowsFitAsDrawn(t *testing.T) {
	for _, s := range []string{
		"\u06dd1\u06dd2\u06dd3\u06dd4\u06dd5\u06dd6",
		"ab\u2028cd\u2028ef\u2028gh",
		"abc\u06dd1\u06dd2\u06dd3",
	} {
		rows, _, _ := inputLayout([]rune(s), 0, 4)
		for _, r := range rows {
			if n := dimRange(r, 0, 0, nil).width(); n > 4 {
				t.Errorf("%q: row %q draws %d cells of 4", s, r.text, n)
			}
		}
	}
}
