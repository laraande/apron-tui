package render

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// A combining mark or a joiner just across a style edge (bold or italic
// ending, or starting, between a letter and its mark) joins the server's
// text before it: no U+25CC, one cluster, the line no wider than the text.
// After one of our own glyphs (a code tick, ~~, a link's bracket) or where
// nothing of the server's comes before it, it keeps its U+25CC (design
// §9.1 step 6, S-L8). Backlog: "A combining mark right after styled text
// shows a dotted circle".
func TestMarkAtStyleEdge(t *testing.T) {
	const circle = "\u25CC"
	join := []struct{ md, text string }{
		{"**e**\u0301 ok", "e\u0301 ok"},
		{"*e*\u0301 ok", "e\u0301 ok"},
		{"e**\u0301x** ok", "e\u0301x ok"},
		{"***e***\u0301 ok", "e\u0301 ok"},
		{"**\u0628**\u200c\u0627 ok", "\u0628\u200c\u0627 ok"},
		{"*a*\u0301**\u0302** ok", "a\u0301\u0302 ok"},
	}
	for _, pl := range []bool{false, true} {
		o := Options{Width: 40, Placeholders: pl}
		for _, c := range join {
			ls := Markdown(c.md, o)
			if len(ls) != 1 {
				t.Errorf("placeholders=%v %q: %d lines, want 1", pl, c.md, len(ls))
				continue
			}
			l := ls[0]
			if got := l.Text(); got != c.text {
				t.Errorf("placeholders=%v %q: text %q, want %q", pl, c.md, got, c.text)
			}
			if got, want := l.Width(), sanitize.StringWidth(c.text); got != want {
				t.Errorf("placeholders=%v %q: width %d, want %d", pl, c.md, got, want)
			}
		}
	}

	// Kept: the mark has no server text to join.
	keep := []string{
		"`x`\u0301 ok",                    // after the closing tick
		"~~x~~\u0301 ok",                  // after our ~~
		"[x](https://example.com/)\u0301", // after the link's bracket
		"\u0301x ok",                      // at the start
		"**&#27;**\u0301 ok",              // after a ␛ (S-M3), in one piece: bold never forms
		// After the ␛ Block leaves (S-M3) at a real edge: the link text ends in ␛ and its
		// empty destination draws no glyph, so the mark comes right after
		// the ␛ across the link's edge.
		// (`&#27;]` would start an OSC that runs to the line's end, as a raw ESC ]
		// does; ESC c is a two-byte sequence, so the label still ends in ␛.)
		"[x&#27;c]()\u0301 ok",
	}
	for _, pl := range []bool{false, true} {
		for _, md := range keep {
			ls := Markdown(md, Options{Width: 60, Placeholders: pl})
			var text string
			for _, l := range ls {
				text += l.Text()
			}
			if !strings.Contains(text, circle+"\u0301") {
				t.Errorf("placeholders=%v %q: %q, want the mark on its own U+25CC", pl, md, text)
			}
		}
	}

	// MaxMarks counts across the edge: no more than four on one base.
	md := "**e\u0301\u0302**\u0303\u0304\u0305\u0306 ok"
	for _, pl := range []bool{false, true} {
		ls := Markdown(md, Options{Width: 60, Placeholders: pl})
		if len(ls) != 1 {
			t.Fatalf("placeholders=%v %q: %d lines", pl, md, len(ls))
		}
		text := ls[0].Text()
		if strings.Contains(text, circle) {
			t.Errorf("placeholders=%v %q: %q has a U+25CC", pl, md, text)
		}
		marks := 0
		for _, r := range strings.TrimSuffix(text, " ok") {
			if r >= 0x300 && r <= 0x36f {
				marks++
			}
		}
		if marks != sanitize.MaxMarks {
			t.Errorf("placeholders=%v %q: %d marks on the base, want %d", pl, md, marks, sanitize.MaxMarks)
		}
	}
}
