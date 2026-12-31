package render

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// M4.3a C17 (B17): the first row by width with a reason: the type goes
// first, then `o: link`, then the reason, and only then is the title cut.
// The cells of the hint hold it with its reason, or alone once that went.
// M4.3a2 C8 (B7): the same for `your network`.
func TestCardPreviewReasonByWidth(t *testing.T) {
	const name, typ = "photo-of-the-lab.png", "image/png"
	for _, tc := range []struct {
		ascii bool
		why   string
	}{{false, "large"}, {true, "large"}, {false, "your network"}, {true, "your network"}} {
		ascii, why := tc.ascii, tc.why
		o := Options{ASCII: ascii}
		g := o.glyphs()
		for _, hint := range []string{"p: preview", "p: try again"} {
			head := g.gutter + g.file
			one := "  " + hint
			whole := one + g.cardSep + why
			width := sanitize.StringWidth
			for w := width(head+name+g.cardSep+typ+whole+g.cardSep+cardHint) + 2; w >= width(head)+1; w-- {
				o.Width = w
				row, _ := cardParts(Card{Title: sanitize.Ident(name), Type: sanitize.Ident(typ), Preview: hint, Why: why}, o)
				_, span := cardLines(Card{Title: sanitize.Ident(name), Type: sanitize.Ident(typ), Preview: hint, Why: why}, o, []span{{g.gutter, 0}})
				room := w - width(head)
				var want, words string
				switch {
				case room >= width(name+g.cardSep+typ+whole+g.cardSep+cardHint):
					want, words = head+name+g.cardSep+typ+whole+g.cardSep+cardHint, strings.TrimPrefix(whole, "  ")
				case room >= width(name+whole+g.cardSep+cardHint):
					want, words = head+name+whole+g.cardSep+cardHint, strings.TrimPrefix(whole, "  ")
				case room >= width(name+whole):
					want, words = head+name+whole, strings.TrimPrefix(whole, "  ")
				case room >= width(name+one):
					want, words = head+name+one, hint
				case room-width(one) >= cardTitleMin:
					if !strings.HasSuffix(row, one) || !strings.Contains(row, g.ellipsis) {
						t.Errorf("ascii %v, %d: %q, want a cut title and the hint alone", ascii, w, row)
					}
					words = hint
				default:
					if strings.Contains(row, hint) || strings.Contains(row, why) {
						t.Errorf("ascii %v, %d: %q, want the title alone", ascii, w, row)
					}
				}
				if want != "" && row != want {
					t.Errorf("ascii %v, %d: %q, want %q", ascii, w, row, want)
				}
				if span.Hint != words || words != "" && span.To-span.From != width(words) {
					t.Errorf("ascii %v, %d: cells %+v, want %q", ascii, w, span, words)
				}
			}
		}
	}
}
