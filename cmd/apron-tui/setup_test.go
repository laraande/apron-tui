package main

import (
	"bytes"
	"testing"

	"github.com/laraande/apron-tui/internal/out"
)

func TestCheckName(t *testing.T) {
	cases := []struct {
		prog, in, want, stderr string
		code                   int
	}{
		{"tail", "Ada", "Ada", "", 0},
		{"login", "", "", "", 0},
		{"login", "A\u202eda", "Ada", "", 0}, // N1: bidi controls are not sent
		{"tail", "A\x1bda", "", "tail: --name must not contain control characters\n", 2},
		{"login", "A\u0085", "", "login: --name must not contain control characters\n", 2},
	}
	for _, c := range cases {
		var b bytes.Buffer
		got, code := checkName(c.prog, c.in, out.New(&b))
		if got != c.want || code != c.code || b.String() != c.stderr {
			t.Errorf("checkName(%q, %q) = %q, %d, stderr %q; want %q, %d, %q", c.prog, c.in, got, code, b.String(), c.want, c.code, c.stderr)
		}
	}
}
