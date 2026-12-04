package sanitize

import (
	"slices"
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
