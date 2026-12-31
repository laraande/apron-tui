package ui

import (
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// box is where a framed box goes on the screen and how big it is, with
// its borders: its first cell (x, y), its width bw and its height bh. The
// help's, the switcher's and the completion popup's geometry hold one;
// drawBox lays it over the shell's lines (the 2026-12-20 repo health
// review, #4).
type box struct{ x, y, bw, bh int }

// boxFrame is what differs between the boxes drawBox draws: the border's
// style, the space between the border and a row and the words in the
// edges.
type boxFrame struct {
	st     style  // the border's style
	pad    string // between the border and a row
	title  string // in the top edge, after one rule
	right  string // in the top edge, at its right end
	footer string // in the bottom edge, at its right end
	warn   bool   // the title is in the warning style, not the border's
}

// drawBox lays b over the shell's lines out, w wide: the top edge with its
// title, a row of rows at each line under it, the bottom edge with its
// footer. Lines outside out are cut: a caller that keeps lines clear
// passes out without them.
func (m *Shell) drawBox(out []line, w int, b box, f boxFrame, rows []line) {
	gl := m.glyphs()
	over := func(i int, mid line) {
		if i >= 0 && i < len(out) {
			out[i] = out[i].take(b.x).cat(mid).cat(out[i].drop(b.x + b.bw)).fit(w)
		}
	}
	width := func(s string) int { return sanitize.Line(s).Width() }
	edge := func(s string) line { return line{glyph(s, f.st)} }
	fill := max(b.bw-4-width(f.title)-width(f.right), 0)
	rest := strings.Repeat(gl.hrule, fill) + f.right + gl.hrule + gl.tr
	if f.warn {
		over(b.y, edge(gl.tl+gl.hrule).cat(line{glyph(f.title, stWarn)}).cat(edge(rest)))
	} else {
		over(b.y, edge(gl.tl+gl.hrule+f.title+rest))
	}
	for i, r := range rows {
		over(b.y+1+i, edge(gl.vrule+f.pad).cat(r).cat(edge(f.pad+gl.vrule)))
	}
	over(b.y+b.bh-1, edge(gl.bl+strings.Repeat(gl.hrule, max(b.bw-3-width(f.footer), 0))+f.footer+gl.hrule+gl.br))
}

// drawFull draws blk over the first n lines, across the screen, a space in
// from the left: the form of a box under 60 columns. Rows blk lacks are
// blank.
func drawFull(out []line, w, n int, blk []line) {
	for i := range n {
		var l line
		if i < len(blk) {
			l = blk[i]
		}
		out[i] = append(line{glyph(" ", stPlain)}, l...).fit(w)
	}
}
