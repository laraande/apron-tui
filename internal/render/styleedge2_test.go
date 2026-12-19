package render

import (
	"strings"
	"testing"
)

// A mark after a list item's or quote's prefix, or on the line after a soft
// break, has no server text before it on its line: it keeps its U+25CC.
func TestMarkAtStyleEdgeKeepsCircleAtLineStart(t *testing.T) {
	for _, pl := range []bool{false, true} {
		for _, md := range []string{
			"- \u0301x ok",
			"> \u0301x ok",
			"**e**\n\u0301x ok",
			"**e**\n**\u0301x** ok",
		} {
			var text string
			for _, l := range Markdown(md, Options{Width: 40, Placeholders: pl}) {
				text += l.Text() + "\n"
			}
			if !strings.Contains(text, "\u25CC\u0301") {
				t.Errorf("placeholders=%v %q: %q, want the mark on its own U+25CC", pl, md, text)
			}
		}
	}
}

// Wrap at a width that falls at the joined cluster keeps it whole, in the
// style of its base (bold from `**e**`).
func TestMarkAtStyleEdgeWrap(t *testing.T) {
	for w := 3; w <= 8; w++ {
		ls := Markdown("ab **e**\u0301 cd", Options{Width: w})
		var text string
		for _, l := range ls {
			text += l.Text()
			if strings.HasPrefix(l.Text(), "\u0301") {
				t.Errorf("width %d: line %q starts with the mark", w, l.Text())
			}
		}
		if strings.Contains(text, "\u25CC") {
			t.Errorf("width %d: %q has a U+25CC", w, text)
		}
	}
	l := Markdown("**e**\u0301", Options{Width: 20})[0]
	if got := l.Styled(Options{Width: 20}); !strings.Contains(got, "e\u0301\x1b[m") {
		t.Errorf("styled %q: the cluster is not drawn whole in bold", got)
	}
}

// A character Block removes right after a style edge (C1, a bidi override)
// comes out as it does with no style: dropped, or with Placeholders its
// placeholder after the letter. With Placeholders the piece that holds
// only the letter before it is skipped (shown), not drawn twice.
func TestMarkAtStyleEdgeRemovedAfterEdge(t *testing.T) {
	for _, pl := range []bool{false, true} {
		o := Options{Width: 40, Placeholders: pl}
		for _, c := range []string{"\u0085", "\u202e"} {
			got := Markdown("**e**"+c+" ok", o)
			want := Markdown("e"+c+" ok", o)
			if len(got) != 1 || len(want) != 1 {
				t.Fatalf("placeholders=%v %+q: %d and %d lines, want 1", pl, c, len(got), len(want))
			}
			if got[0].Text() != want[0].Text() || got[0].Width() != want[0].Width() {
				t.Errorf("placeholders=%v %+q: got %q, want %q", pl, c, got[0].Text(), want[0].Text())
			}
		}
	}
}
