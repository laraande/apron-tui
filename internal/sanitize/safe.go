package sanitize

import (
	"strings"
	"unicode/utf8"
)

// Safe is text that this package made safe to draw. Its field is unexported,
// so only this package can make one (design §9.1); the zero value is the
// empty string.
type Safe struct{ s string }

// String returns the text. It is for drawing, copying, and the input widgets;
// nothing else may turn it back into Safe.
func (t Safe) String() string { return t.s }

// Width is the display width of the text in cells, from the client's own
// width table. For Block text it is the sum over all lines.
func (t Safe) Width() int { return StringWidth(t.s) }

// Fit pads or cuts single-line text to exactly cells cells, by grapheme
// cluster, from the client's own width table (design §9.1). A cut ends in …;
// a wide cluster that does not fit is replaced by spaces. So a cluster whose
// width the terminal disagrees about cannot shift a border or the gutter.
func Fit(t Safe, cells int) Safe {
	if cells <= 0 {
		return Safe{}
	}
	w := t.Width()
	if w <= cells && len(t.s) <= cells*maxBytesPerCell {
		return Safe{t.s + strings.Repeat(" ", cells-w)}
	}
	s := cut(t.s, cells)
	return Safe{s + strings.Repeat(" ", cells-StringWidth(s))}
}

// Tail makes single-line text safe as Line does, without Line's width cap,
// and keeps the end of it that fits in cells cells, by grapheme cluster:
// an input line shows the end of its text, where the cursor is. Its work
// is linear in the length of s.
func Tail(s string, cells int) Safe { return tail(s, modeLine, cells) }

// IdentTail is Tail for an identifier: cleaned as Ident is, without Ident's
// width cap, keeping the end that fits. A host's end is the part a copycat
// cannot share, so the UI keeps it when a host is too long (N78).
func IdentTail(s string, cells int) Safe { return tail(s, modeIdent, cells) }

func tail(s string, m mode, cells int) Safe {
	if cells <= 0 {
		return Safe{}
	}
	t := clean(s, m, 0)
	if len(t) <= cells*maxBytesPerCell && StringWidth(t) <= cells {
		return Safe{t}
	}
	type cluster struct{ end, width int }
	var cs []cluster
	off := 0
	Clusters(t, func(c string, w int) bool {
		off += len(c)
		cs = append(cs, cluster{off, w})
		return true
	})
	start, w := len(t), 0
	for i := len(cs) - 1; i >= 0; i-- {
		begin := 0
		if i > 0 {
			begin = cs[i-1].end
		}
		if w+cs[i].width > cells || len(t)-begin > cells*maxBytesPerCell {
			break
		}
		w += cs[i].width
		start = begin
	}
	out := tailStart(t[start:], m)
	// Trimming a space can leave what was the rest of its cluster on its
	// own, and wider: an emoji modifier is 1 cell after a space and 2 alone.
	for StringWidth(out) > cells {
		Clusters(out, func(c string, _ int) bool { out = out[len(c):]; return false })
		out = tailStart(out, m)
	}
	return Safe{out}
}

// tailStart drops what a cut may leave at the start that clean never
// does: a cluster that starts with a mark (its base, or a ◌, was in the
// cluster before), and for an identifier, white space (Ident trims it).
// Dropping, not adding a ◌ base, keeps within the width asked for.
func tailStart(s string, m mode) string {
	for {
		if m == modeIdent {
			s = strings.TrimLeft(s, " ")
		}
		r, _ := utf8.DecodeRuneInString(s)
		if s == "" || !attaches(r) {
			return s
		}
		Clusters(s, func(c string, _ int) bool { s = s[len(c):]; return false })
	}
}

// Split cuts t into pieces of the given lengths in bytes, the last piece
// taking the rest: the runs of a line that is drawn in several styles.
// Each piece is part of text that is safe as a whole, and is drawn next to
// the others, so it stays safe. A cut inside a character moves to the
// character's end.
func Split(t Safe, sizes []int) []Safe {
	out := make([]Safe, 0, len(sizes)+1)
	s := t.s
	for _, n := range sizes {
		n = min(max(n, 0), len(s))
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n++
		}
		out = append(out, Safe{s[:n]})
		s = s[n:]
	}
	return append(out, Safe{s})
}
