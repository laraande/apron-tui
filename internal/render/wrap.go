package render

import (
	"strings"

	"github.com/rivo/uniseg"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// minContent is the fewest cells left for content on a line: a prefix that
// would leave less is cut, so a deep nesting cannot push a line past its
// width.
const minContent = 4

// TabStop is the distance between tab stops. A tab is expanded to spaces
// here, from our own width table, since the terminal's tab stops would not
// match the gutter.
const TabStop = 4

type wrapMode int

const (
	wordWrap wrapMode = iota // break at UAX #14 opportunities; drop spaces at a break
	charWrap                 // break anywhere, keep every space (code)
)

// cluster is one grapheme cluster of the text being wrapped.
type cluster struct {
	start, end int // byte offsets
	width      int
	breakAfter bool // a line may break after this cluster (UAX #14)
	space      bool
	attr       attr
}

// wrap lays out runs (which may hold \n, a hard break) in width cells. The
// first line starts with first, every other line with rest.
func wrap(runs []span, width int, first, rest []span, mode wrapMode) []Line {
	if width == noWrap {
		return unwrapped(runs, first, rest)
	}
	var out []Line
	pre := first
	for i, logical := range splitLines(runs) {
		if i > 0 {
			pre = rest
		}
		for _, l := range wrapLogical(logical, width, pre, rest, mode) {
			out = append(out, l)
			pre = rest
		}
	}
	return out
}

// unwrapped is wrap at noWrap (CopyText): one line for each of the runs'
// own lines, never broken. It takes no grapheme clusters apart, so a span
// of ours stays apart from the text beside it.
func unwrapped(runs, first, rest []span) []Line {
	var out []Line
	pre := first
	for _, l := range splitLines(runs) {
		out = append(out, Line{spans: append(clone(pre), expandTabs(l)...)})
		pre = rest
	}
	return out
}

// splitLines splits runs at each \n.
func splitLines(runs []span) [][]span {
	lines := [][]span{nil}
	for _, r := range runs {
		parts := strings.Split(r.text, "\n")
		for j, p := range parts {
			if j > 0 {
				lines = append(lines, nil)
			}
			if p != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], span{p, r.attr})
			}
		}
	}
	return lines
}

// expandTabs replaces each tab with spaces to the next tab stop, counting
// columns from the start of the logical line.
func expandTabs(runs []span) []span {
	col := 0
	out := make([]span, 0, len(runs))
	for _, r := range runs {
		if !strings.ContainsRune(r.text, '\t') {
			col += sanitize.StringWidth(r.text)
			out = append(out, r)
			continue
		}
		var b strings.Builder
		sanitize.Clusters(r.text, func(c string, w int) bool {
			if c == "\t" {
				n := TabStop - col%TabStop
				b.WriteString(strings.Repeat(" ", n))
				col += n
				return true
			}
			b.WriteString(c)
			col += w
			return true
		})
		out = append(out, span{b.String(), r.attr})
	}
	return out
}

func wrapLogical(runs []span, width int, first, rest []span, mode wrapMode) []Line {
	runs = expandTabs(runs)
	var sb strings.Builder
	for _, r := range runs {
		sb.WriteString(r.text)
	}
	s := sb.String()
	cl := clusters(s, runs)

	var out []Line
	pre := fitPrefix(first, width)
	if len(cl) == 0 {
		return []Line{blank(first, width)}
	}
	// A logical line keeps its leading spaces (plain text is shown as
	// written); only a line that wrap breaks drops the spaces at the break.
	start := 0
	for start < len(cl) {
		avail := width - spansWidth(pre)
		w, cut, lastBreak := 0, len(cl), -1
		for i := start; i < len(cl); i++ {
			c := cl[i]
			if w+c.width > avail && i > start && !(mode == wordWrap && c.space) {
				cut = i
				if mode == wordWrap && lastBreak >= start {
					cut = lastBreak + 1
				}
				break
			}
			w += c.width
			if c.breakAfter {
				lastBreak = i
			}
		}
		out = append(out, emit(s, cl[start:cut], pre, mode))
		start = cut
		if mode == wordWrap {
			for start < len(cl) && cl[start].space {
				start++
			}
		}
		pre = fitPrefix(rest, width)
	}
	return out
}

// clusters splits s into grapheme clusters with their widths, break
// opportunities, and attributes. The clusters and widths come from the
// client's table (sanitize), so a line measures what the layout and the
// renderer measure; uniseg gives only the line-break opportunities (UAX
// #14), taken where they fall on one of the table's cluster ends.
func clusters(s string, runs []span) []cluster {
	breaks := map[int]bool{}
	state := -1
	for rest, off := s, 0; rest != ""; {
		var c string
		var b int
		c, rest, b, state = uniseg.StepString(rest, state)
		off += len(c)
		if b&uniseg.MaskLine != uniseg.LineDontBreak {
			breaks[off] = true
		}
	}
	var cl []cluster
	off := 0
	ri, runEnd := 0, 0
	if len(runs) > 0 {
		runEnd = len(runs[0].text)
	}
	sanitize.Clusters(s, func(c string, w int) bool {
		for ri < len(runs)-1 && off >= runEnd {
			ri++
			runEnd += len(runs[ri].text)
		}
		a := attr(0)
		if ri < len(runs) {
			a = runs[ri].attr
		}
		cl = append(cl, cluster{
			start:      off,
			end:        off + len(c),
			width:      w,
			breakAfter: breaks[off+len(c)],
			space:      c == " ",
			attr:       a,
		})
		off += len(c)
		return true
	})
	return cl
}

// emit builds one line from its prefix and clusters, merging clusters with
// the same attributes into one span. A word-wrapped line drops its trailing
// spaces.
func emit(s string, cl []cluster, pre []span, mode wrapMode) Line {
	if mode == wordWrap {
		for len(cl) > 0 && cl[len(cl)-1].space {
			cl = cl[:len(cl)-1]
		}
	}
	spans := append([]span(nil), pre...)
	for i := 0; i < len(cl); {
		j := i + 1
		for j < len(cl) && cl[j].attr == cl[i].attr {
			j++
		}
		spans = append(spans, span{s[cl[i].start:cl[j-1].end], cl[i].attr})
		i = j
	}
	return Line{spans: spans}
}

func spansWidth(p []span) int {
	w := 0
	for _, s := range p {
		w += sanitize.StringWidth(s.text)
	}
	return w
}

// fitPrefix cuts a prefix so that at least minContent cells are left. It
// keeps whole spans from the left: the gutter, then the outer containers.
func fitPrefix(p []span, width int) []span {
	limit := width - minContent
	if spansWidth(p) <= limit {
		return p
	}
	var out []span
	w := 0
	for _, s := range p {
		sw := sanitize.StringWidth(s.text)
		if w+sw > limit {
			break
		}
		out = append(out, s)
		w += sw
	}
	return out
}
