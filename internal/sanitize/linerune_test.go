package sanitize

import (
	"testing"
	"unicode/utf8"
)

// LineRune is what Line draws for every rune of Unicode (but ESC and the C1
// controls that start a sequence, which Line removes with what follows).
func TestLineRuneAsLine(t *testing.T) {
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if !utf8.ValidRune(r) || escapeLen(string(r)+"b", 0) > 0 {
			continue
		}
		want := "ab"
		if d, ok := LineRune(r); ok {
			want = "a" + string(d) + "b"
		}
		if got := Line("a" + string(r) + "b").String(); got != want {
			t.Fatalf("%U: Line draws %q, LineRune says %q", r, got, want)
		}
	}
}

// LineTrim drops what Line drops from a string's end.
func TestLineTrim(t *testing.T) {
	for s, want := range map[string]string{"a": "a", "a\u200d": "a", "a\u0d4e\u200c": "a", "\u25cc\u200d": "\u25cc", "a ": "a "} {
		if got := LineTrim(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}
