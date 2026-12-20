package sanitize

import (
	"slices"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	s := Line("ab\u200dcé")
	for _, c := range []struct {
		sizes []int
		want  []string
	}{
		{nil, []string{"ab\u200dcé"}},
		{[]int{2}, []string{"ab", "\u200dcé"}},
		{[]int{3, 0}, []string{"ab\u200d", "", "cé"}}, // inside the joiner: moves to its end
		{[]int{6, 9}, []string{"ab\u200dc", "é", ""}}, // inside é; past the end
		{[]int{-1, 2}, []string{"", "ab", "\u200dcé"}},
	} {
		var got []string
		for _, p := range Split(s, c.sizes) {
			got = append(got, p.String())
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("Split(%v) = %q, want %q", c.sizes, got, c.want)
		}
	}
}

// IdentCut (slice M3.2a5, B1): true when Ident cuts the text at
// MaxIdentWidth, or at its byte bound: 21 Hangul clusters of 60 leading
// jamo each are 62 cells but over MaxIdentWidth*maxBytesPerCell bytes
// (found by the second code review); zero-width characters and runs of
// space do not count.
func TestIdentCut(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"", false},
		{strings.Repeat("x", MaxIdentWidth), false},
		{strings.Repeat("x", MaxIdentWidth+1), true},
		{strings.Repeat("x", MaxIdentWidth) + "\u200b\u200b   ", false},
		{strings.Repeat("日", MaxIdentWidth/2), false},
		{strings.Repeat("日", MaxIdentWidth/2+1), true},
		{strings.Repeat(strings.Repeat("\u1100", 60)+"\u1161 ", 21), true},
	} {
		if got := IdentCut(tc.s); got != tc.want {
			t.Errorf("IdentCut(%q) = %v", tc.s, got)
		}
	}
}
