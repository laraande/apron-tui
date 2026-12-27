package render

import (
	"strconv"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The parts of a message row around its text (design §8.5; slice M2.2d's
// mockup): "(edited)" at the end of the text, a deleted message's
// placeholder, a notice's text style, and the reactions row. Each line
// starts in the gutter, as the text's lines do.

// Reaction is one emoji's total under a message (§4.7).
type Reaction struct {
	// Emoji is the key as drawn: the emoji, or the text of a key that is
	// not one, such as ":partyparrot:" (design §8.5).
	Emoji sanitize.Safe
	Count int
	// Mine marks a reaction of your own: in brackets, a glyph rather than
	// color (design §8.1).
	Mine bool
}

// Text of the parts. "(edited)" and the tombstone are ours, not content.
const (
	editedMark  = "(edited)"
	deletedText = "message deleted"
)

// tombstone is the body of a deleted message, behind the gutter (§4.4).
func tombstone(o Options, gutter []span) []Line {
	return wrap([]span{{deletedText, attrItalic | attrMark}}, o.width(), gutter, gutter, wordWrap)
}

// addEdited puts "(edited)", dim, at the end of the last line when it fits
// there, else on a line of its own (agreed on the M2.2d mockup).
func addEdited(lines []Line, o Options, gutter []span) []Line {
	mark := span{editedMark, attrMark}
	if n := len(lines); n > 0 {
		last := lines[n-1]
		if last.Width()+1+spansWidth([]span{mark}) <= o.width() {
			spans := append(append([]span(nil), last.spans...), span{" ", 0}, mark)
			lines[n-1] = Line{spans: spans}
			return lines
		}
	}
	own := Line{spans: append(append([]span(nil), gutter...), mark)}
	return append(lines, cut(own, o.width(), o.glyphs().ellipsis))
}

// asNotice draws a notice's text in the notice style (italic, a color of
// its own); the gutter keeps its own.
func asNotice(lines []Line) []Line {
	for i, l := range lines {
		spans := append([]span(nil), l.spans...)
		for j := range spans {
			if spans[j].attr&attrGutter == 0 {
				spans[j].attr |= attrNotice
			}
		}
		lines[i] = Line{spans: spans}
	}
	return lines
}

// Reactions lays a message's totals out behind the gutter, two spaces
// apart, each whole on one line: `👍 2  [🎉 1]` (design §8.5). A total
// wider than a line is cut. notKept users whose sets were not kept (N37)
// show as "+N more".
func Reactions(rs []Reaction, notKept int, o Options) []Line {
	gutter := []span{{o.glyphs().gutter, attrGutter}}
	var items [][]span
	for _, r := range rs {
		t := r.Emoji.String() + " " + strconv.Itoa(r.Count)
		if r.Mine {
			items = append(items, []span{{"[" + t + "]", attrBold}})
		} else {
			items = append(items, []span{{t, 0}})
		}
	}
	if notKept > 0 {
		items = append(items, []span{{"+" + strconv.Itoa(notKept) + " more", attrMark}})
	}
	g := o.glyphs()
	room := o.width() - spansWidth(gutter)
	var out []Line
	var cur []span
	used := 0
	for _, it := range items {
		w := spansWidth(it)
		if used > 0 && used+2+w > room {
			out = append(out, Line{spans: cur})
			cur, used = nil, 0
		}
		if used == 0 {
			cur = append([]span(nil), gutter...)
		} else {
			cur = append(cur, span{"  ", 0})
			used += 2
		}
		if w > room {
			it = cut(Line{spans: it}, room, g.ellipsis).spans
			w = spansWidth(it)
		}
		cur = append(cur, it...)
		used += w
	}
	if used > 0 {
		out = append(out, Line{spans: cur})
	}
	return out
}

// Span is a run of a Line in one style, for a caller that draws the line in
// a frame of its own (the UI's pane, which marks the selected message).
type Span struct {
	Text  sanitize.Safe
	Style Style
}

// Style is how a Span is drawn.
type Style struct{ a attr }

// Gutter reports a span in the gutter column: the gutter, the reply
// quote's ↪, or a link quote's ↗. The UI draws its selection mark there (design §8.6).
func (s Style) Gutter() bool { return s.a&attrGutter != 0 }

// SGR is the span's style, as Line.Styled draws it.
func (s Style) SGR(noColor bool) ansi.Style { return styleFor(s.a, noColor) }

// Spans are the line's runs, their text the line's. The line is made a
// sanitize.Safe as a whole and then split, because a run alone is not what
// is drawn: sanitize.Line would drop a joiner at a run's end (found by the
// code review). The line was built from Safe text and our glyphs, so it
// comes back unchanged; if it ever did not, each run is made safe alone.
func (l Line) Spans() []Span {
	out := make([]Span, len(l.spans))
	if len(l.spans) == 0 {
		return out
	}
	text := l.Text()
	if whole := sanitize.Line(text); whole.String() == text {
		sizes := make([]int, len(l.spans)-1)
		for i := range sizes {
			sizes[i] = len(l.spans[i].text)
		}
		for i, t := range sanitize.Split(whole, sizes) {
			out[i] = Span{t, Style{l.spans[i].attr}}
		}
		return out
	}
	for i, s := range l.spans {
		out[i] = Span{sanitize.Line(s.text), Style{s.attr}}
	}
	return out
}
