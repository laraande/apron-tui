package sanitize

import (
	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// The client's width table (design §9.1) is the one Bubble Tea's renderer
// uses in grapheme mode, which it turns on when the terminal grants Unicode
// mode 2027: grapheme clusters from uax29, each measured by displaywidth
// without East Asian Ambiguous as wide, as x/ansi's GraphemeWidth does. The
// layout and the renderer then measure every row alike; one go.mod version
// of each library serves both. (This package may not import Charm, §2, so
// it uses the two libraries x/ansi is built on.)
var dw = displaywidth.Options{EastAsianWidth: false}

// StringWidth is the width of s in cells by the client's width table. s is
// text without escape sequences: what this package returns.
func StringWidth(s string) int {
	w := 0
	g := graphemes.FromString(s)
	for g.Next() {
		w += dw.String(g.Value())
	}
	return w
}

// Clusters calls f with each grapheme cluster of s and its width by the
// client's table, until f returns false.
func Clusters(s string, f func(c string, w int) bool) {
	g := graphemes.FromString(s)
	for g.Next() {
		c := g.Value()
		if !f(c, dw.String(c)) {
			return
		}
	}
}

// ClusterWidth is the width of one grapheme cluster by the client's table.
func ClusterWidth(c string) int { return dw.String(c) }
