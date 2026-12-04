package sanitize

import (
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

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

// RUNEWIDTH_EASTASIAN counts East Asian Ambiguous characters as wide, as
// x/ansi reads it for the renderer (the environment is the user's).
func init() {
	if ea, err := strconv.ParseBool(os.Getenv("RUNEWIDTH_EASTASIAN")); err == nil && ea {
		dw.EastAsianWidth = true
	}
}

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

// StandIns is t with each grapheme cluster that alike rejects replaced by a
// stand-in of the same width that alike accepts: the letters of a flag
// (🇺🇸 → "US"), else the cluster's first code point (👨\u200d👩\u200d👧 → 👨, ❤️ → ❤),
// else "?", padded with spaces. A terminal that measures some clusters
// differently from the client's table (one without Unicode mode 2027)
// then draws every row as wide as the layout made it, which no rule or
// border can move (design §9.1). The layout is unchanged: every stand-in
// is as wide as its cluster by the client's table.
func StandIns(t Safe, alike func(cluster string) bool) Safe {
	s := t.s
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return t
	}
	var b strings.Builder
	changed := false
	Clusters(s, func(c string, w int) bool {
		if c == "\n" || c == "\t" || alike(c) {
			b.WriteString(c)
			return true
		}
		changed = true
		b.WriteString(standIn(c, w, alike))
		return true
	})
	if !changed {
		return t
	}
	return Safe{b.String()}
}

// standIn is the stand-in for cluster c, w cells wide.
func standIn(c string, w int, alike func(string) bool) string {
	fits := func(s string) bool {
		if s == "" || StringWidth(s) > w {
			return false
		}
		ok := true
		Clusters(s, func(c string, _ int) bool { ok = alike(c); return ok })
		return ok
	}
	pad := func(s string) string { return s + strings.Repeat(" ", w-StringWidth(s)) }
	var letters strings.Builder
	for _, r := range c {
		if r < 0x1f1e6 || r > 0x1f1ff {
			letters.Reset()
			break
		}
		letters.WriteRune('A' + r - 0x1f1e6)
	}
	if l := letters.String(); fits(l) {
		return pad(l)
	}
	r, _ := utf8.DecodeRuneInString(c)
	if first := string(r); !attaches(r) && !joinsForward(r) && fits(first) {
		return pad(first)
	}
	if fits("?") {
		return pad("?")
	}
	return strings.Repeat(" ", w)
}
