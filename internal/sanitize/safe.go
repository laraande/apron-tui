package sanitize

import (
	"strings"

	"github.com/rivo/uniseg"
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
func (t Safe) Width() int { return uniseg.StringWidth(t.s) }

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
	return Safe{s + strings.Repeat(" ", cells-uniseg.StringWidth(s))}
}
