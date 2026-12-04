package sanitize

import (
	"strings"
	"testing"
)

// A terminal that measures each code point on its own and draws flags as
// two wide letters: it agrees with the client's table on a cluster of one
// code point that is not a regional indicator.
func perCodePoint(c string) bool {
	n := 0
	for _, r := range c {
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			return false
		}
		n++
	}
	return n == 1
}

func TestStandIns(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"plain ascii", "plain ascii"},
		{"中文 é", "中文 e"},                         // é decomposed below: its first code point
		{"\U0001F1FA\U0001F1F8 flag", "US flag"}, // letters
		{"\U0001F468\u200d\U0001F469\u200d\U0001F467!", "\U0001F468!"},
		{"❤️", "❤ "}, // first code point, padded to the cluster's 2 cells
		{"#️⃣", "# "},
		{"\U0001F44D\U0001F3FD", "\U0001F44D"},
		{"a\nb", "a\nb"},
	} {
		in := Block(tt.in)
		if tt.in == "中文 é" {
			in = Block("中文 é")
		}
		got := StandIns(in, perCodePoint)
		if got.String() != tt.want {
			t.Errorf("StandIns(%q) = %q, want %q", in, got, tt.want)
		}
		if got.Width() != in.Width() {
			t.Errorf("StandIns(%q) = %q: %d cells, not %d", in, got, got.Width(), in.Width())
		}
	}
}

// FuzzStandIns: the same width as the text, every cluster accepted, and
// the text unchanged where every cluster already was.
func FuzzStandIns(f *testing.F) {
	seeds(f)
	for _, s := range widthCorpus {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		in := Block(s)
		out := StandIns(in, perCodePoint)
		checkSafe(t, "StandIns", s, out.String(), modeBlock)
		for i, l := range strings.Split(out.String(), "\n") {
			if want := StringWidth(strings.Split(in.String(), "\n")[i]); StringWidth(l) != want {
				t.Fatalf("StandIns(%q) line %d = %q: %d cells, not %d", in, i, l, StringWidth(l), want)
			}
		}
		Clusters(out.String(), func(c string, _ int) bool {
			if c != "\n" && c != "\t" && !perCodePoint(c) {
				t.Fatalf("StandIns(%q) = %q keeps %q", in, out, c)
			}
			return true
		})
	})
}
