package main

import (
	"strings"
	"testing"
)

// FuzzReadToken feeds any bytes as stdin to --token-stdin: the token is one
// line, trimmed, never empty, and within the limit.
func FuzzReadToken(f *testing.F) {
	for _, seed := range []string{"tok\n", "tok\r\n", " tok \nmore", "", "\n", "\x1b[2J\n", strings.Repeat("x", maxToken+1)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		tok, err := readToken(strings.NewReader(in))
		if err != nil {
			return
		}
		if tok == "" || len(tok) > maxToken || strings.ContainsAny(tok, "\n") || tok != strings.TrimSpace(tok) {
			t.Errorf("readToken(%q) = %q", in, tok)
		}
	})
}
