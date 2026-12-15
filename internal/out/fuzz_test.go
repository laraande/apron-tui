package out

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// sgr matches one SGR sequence as render's styles write it.
var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// FuzzLines: whatever markdown a server sends, Lines writes on a
// terminal no escape sequence but the SGR of render's own styles for the
// spans it draws, and off a terminal none at all; no control other than
// the line end, and no bidirectional control, reaches the output
// (docs/DESIGN.md §2, §7.2; V-S-5).
func FuzzLines(f *testing.F) {
	f.Add("**bold** and [a link](https://example.org/x)\n\n- item\n# head", uint8(40), uint8(0))
	f.Add("**W"+hostile.All+"~**\n\n- [L"+hostile.Bidi+"](https://e.example/"+hostile.C1+")", uint8(30), uint8(3))
	f.Add("&#27;[2J &#x9b;31m `code\x1b[31m` ~~s~~ *i*\u0301 **a**\u200d", uint8(8), uint8(1))
	f.Add("| a | b |\n|---|---|\n| 1 | 2 |\n\n> quote\n\n```\nfenced\x07\n```", uint8(12), uint8(2))
	f.Fuzz(func(t *testing.T, md string, width, flags uint8) {
		o := render.Options{Width: int(width), ASCII: flags&1 != 0, NoColor: flags&2 != 0}
		lines := render.Markdown(md, o)
		allowed := map[string]bool{"\x1b[m": true}
		for _, l := range lines {
			for _, s := range l.Spans() {
				st := s.Style.SGR(o.NoColor).Styled("x")
				if i := strings.Index(st, "x"); i > 0 {
					allowed[st[:i]] = true
				}
			}
		}
		for _, styled := range []bool{true, false} {
			var b bytes.Buffer
			New(&b).Lines(lines, o, styled)
			got := b.String()
			for _, seq := range sgr.FindAllString(got, -1) {
				if !styled || !allowed[seq] {
					t.Fatalf("styled=%v: SGR %q not render's: %q", styled, seq, got)
				}
			}
			rest := sgr.ReplaceAllString(got, "")
			if !utf8.ValidString(rest) {
				t.Fatalf("styled=%v: invalid UTF-8: %q", styled, got)
			}
			for _, r := range rest {
				switch {
				case r == '\n':
				case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0,
					r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
					t.Fatalf("styled=%v: control %U in %q", styled, r, got)
				}
			}
		}
	})
}
