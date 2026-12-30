package render

import (
	"testing"

	"github.com/rivo/uniseg"
)

// LineBreaks finds the break places StepString finds, at each grapheme
// cluster's end, so the pane's lines are as they were (M4.1c).
func FuzzLineBreaks(f *testing.F) {
	for _, s := range []string{"", "a", "hello world", "a  b\tc", "well-known, (see) $(1) 100%!", "中文。abc", "e\u0301 \u200bx\u200dy", "👨‍👩‍👧 🇫🇮🇸🇪 ok", "a.    1 2 3", "x\r\ny\vz\u2028w", "ไทยภาษา", "क्षि नमस्ते"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		want := make([]bool, len(s)+1)
		state := -1
		for rest, off := s, 0; rest != ""; {
			var c string
			var b int
			c, rest, b, state = uniseg.StepString(rest, state)
			off += len(c)
			want[off] = b&uniseg.MaskLine != uniseg.LineDontBreak
		}
		got := LineBreaks(s)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q at %d: %v, StepString %v", s, i, got[i], want[i])
			}
		}
	})
}
