package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// wrapText is a random text for the wrap property tests: words longer
// than any width tried, short words, wide runes and runs of spaces.
func wrapText(r *rand.Rand, parts []string) string {
	var b strings.Builder
	for range r.IntN(30) {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	return b.String()
}

// wrapWidth is a random width, 1 and below now and then.
func wrapWidth(r *rand.Rand) int {
	if r.IntN(10) == 0 {
		return r.IntN(3) - 1
	}
	return r.IntN(25) + 1
}

// checkWidth fails when a line is wider than w (below 1 counts as 1),
// but a single cluster wider than it alone on its line.
func checkWidth(t *testing.T, fn, in string, w int, lines []string) {
	t.Helper()
	for _, l := range lines {
		n := 0
		sanitize.Clusters(l, func(string, int) bool { n++; return true })
		if sanitize.StringWidth(l) > max(w, 1) && n > 1 {
			t.Fatalf("%s width %d: %q is %d cells (from %q)", fn, w, l, sanitize.StringWidth(l), in)
		}
	}
}

// checkKept fails when the lines do not hold in, in order, leaving
// spaces aside.
func checkKept(t *testing.T, fn, in string, w int, lines []string) {
	t.Helper()
	strip := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	if got := strip(strings.Join(lines, "")); got != strip(in) {
		t.Fatalf("%s width %d: %q from %q", fn, w, lines, in)
	}
}

// checkWrapped is checkWidth and checkKept.
func checkWrapped(t *testing.T, fn, in string, w int, lines []string) {
	t.Helper()
	checkWidth(t, fn, in, w, lines)
	checkKept(t, fn, in, w, lines)
}

// checkDots fails when a dot stands alone on a line though the line
// before it has no word too wide to leave the dot room after it: the
// words would have wrapped to make that room. A line before that ends
// with a dot is breakAt's exception: the lone dot is a separator's after
// an empty part.
func checkDots(t *testing.T, in string, w int, lines []string) {
	t.Helper()
	n := max(w, 1) - 2
	for i, l := range lines {
		if l != "·" || i == 0 {
			continue
		}
		roomless := n < 1
		for _, word := range strings.Fields(lines[i-1]) {
			roomless = roomless || sanitize.StringWidth(word) > n
		}
		if !roomless && !strings.HasSuffix(lines[i-1], "·") {
			t.Fatalf("width %d: a lone dot after %q in %q (from %q)", w, lines[i-1], lines, in)
		}
	}
}

// The STANDARDS wrap property for wrapWords, wrapFirst, breakAt and wrap:
// no line wider than its width, but a single cluster wider than it; every
// character kept, in order; with words longer than the width, the
// smallest widths, and wide runes. breakAt keeps the separator's dot.
func TestWrapWordsProperty(t *testing.T) {
	parts := []string{"a", "word", "longerwordthanmost", " ", " ", "漢", "字字", "é", "🙂", "x"}
	for _, tc := range []struct {
		name  string
		parts []string
		check func(t *testing.T, in string, w, w2 int)
	}{
		{"wrapWords", parts, func(t *testing.T, in string, w, _ int) {
			checkWrapped(t, "wrapWords", in, w, wrapWords(in, w))
		}},
		{"wrapFill", parts, func(t *testing.T, in string, w, w2 int) {
			fill, brk := min(w, w2), max(w, w2)
			lines := wrapFill(in, fill, brk)
			checkWrapped(t, "wrapFill", in, brk, lines)
			for _, l := range lines {
				if sanitize.StringWidth(l) > max(fill, 1) && strings.Contains(l, " ") {
					t.Fatalf("wrapFill fill %d: %q holds two words past the fill (from %q)", fill, l, in)
				}
			}
		}},
		{"wrap", parts, func(t *testing.T, in string, w, _ int) {
			checkWrapped(t, "wrap", in, w, wrap(in, w))
		}},
		{"wrapFirst", parts, func(t *testing.T, in string, w, w2 int) {
			ls := wrapFirst(in, w, w2)
			checkWidth(t, "wrapFirst (first line)", in, w, ls[:1])
			checkWidth(t, "wrapFirst (later lines)", in, w2, ls[1:])
			checkKept(t, "wrapFirst", in, w, ls)
		}},
		{"breakAt", append(slices.Clone(parts), " · ", " · "), func(t *testing.T, in string, w, _ int) {
			lines := breakAt(in, " · ", w)
			checkWrapped(t, "breakAt", in, w, lines)
			checkDots(t, in, w, lines)
		}},
		{"endWithDot", parts, func(t *testing.T, in string, w, _ int) {
			if strings.TrimSpace(in) == "" {
				return
			}
			lines := endWithDot(in, "·", w)
			checkWrapped(t, "endWithDot", in+"·", w, lines)
			if !strings.HasSuffix(lines[len(lines)-1], "·") {
				t.Fatalf("endWithDot width %d: %q does not end with the dot (from %q)", w, lines, in)
			}
			checkDots(t, in, w, lines)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rand.New(rand.NewPCG(3, 4))
			for range 3000 {
				in := sanitize.Line(wrapText(r, tc.parts)).String()
				tc.check(t, in, wrapWidth(r), wrapWidth(r))
			}
		})
	}
}

// The BACKLOG entry's case: a server's refusal whose message is one word
// longer than the pane is drawn whole, over lines, in the outbox row;
// openView refuses outbox rows, so the row is the only place it shows.
func TestOutboxLongErrorWordReadable(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	word := strings.Repeat("q", 150)
	e := post(1, "hello", client.Sending)
	e.State = client.Failed
	e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: 4711, Message: word}}
	feed(m, outboxOf(written(e, time.Now())))
	sc := plainScreen(m)
	// The pane's part of each line, right of the sidebar, joined with its
	// spaces dropped: the word whole, no rune lost or doubled.
	var joined strings.Builder
	for l := range strings.SplitSeq(sc, "\n") {
		_, r, _ := strings.Cut(l, "│")
		joined.WriteString(strings.ReplaceAll(r, " ", ""))
	}
	if !strings.Contains(joined.String(), "failed:"+word+"(error4711)") {
		t.Errorf("the word is not drawn whole\n%s", sc)
	}
	if !strings.Contains(sc, "(error 4711)") {
		t.Errorf("the error code is not on the screen\n%s", sc)
	}
}

// F1 (C2): a long word is broken between clusters, each line filled; a
// wide cluster stands alone at width 1; a word that fits is not broken.
func TestWrapWordsBreaksLongWord(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w    int
		want []string
	}{
		{"abcdefg", 3, []string{"abc", "def", "g"}},
		{"hi abcdefg yo", 3, []string{"hi", "abc", "def", "g", "yo"}},
		{"漢字漢", 1, []string{"漢", "字", "漢"}},
		{"漢字漢", 3, []string{"漢", "字", "漢"}},
		{"ab cd ef", 5, []string{"ab cd", "ef"}},
		{"abc", 3, []string{"abc"}},
		{"abcdefg hi", 5, []string{"abcde", "fg hi"}}, // the next word joins the last piece
	} {
		if got := wrapWords(tc.in, tc.w); !slices.Equal(got, tc.want) {
			t.Errorf("wrapWords(%q, %d) = %q, want %q", tc.in, tc.w, got, tc.want)
		}
	}
}

// F2 (C3): the first line ends inside a long word; the second starts at
// the next character, none dropped or doubled.
func TestWrapFirstEndsInsideWord(t *testing.T) {
	got := wrapFirst("ab abcdefghij", 5, 4)
	want := []string{"ab", "abcd", "efgh", "ij"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// A first word too wide for the first line that fits the others
	// starts the second line whole.
	got = wrapFirst("failed: unauthorized", 4, 37)
	want = []string{"", "failed: unauthorized"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = wrapFirst("abcdefghij", 4, 3)
	want = []string{"abcd", "efg", "hij"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// F2 (C4): at widths 1 and 2 no line is wider and the dot is kept.
func TestBreakAtNarrowKeepsDot(t *testing.T) {
	for _, w := range []int{1, 2} {
		lines := breakAt("ab · cd", " · ", w)
		checkWidth(t, "breakAt", "ab · cd", w, lines)
		if !slices.Contains(lines, "·") && !strings.Contains(strings.Join(lines, ""), "·") {
			t.Errorf("width %d: the dot is lost: %q", w, lines)
		}
	}
}

// breakAt's cases: a word that fits the line is never broken for the dot,
// which goes on a line of its own instead; a word that leaves room keeps
// the dot after it; a separator at the start, or after an empty part,
// starts a line with the dot; empty and blank parts add no line.
func TestBreakAtCases(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w    int
		want []string
	}{
		{"abcdefghi · x", 10, []string{"abcdefghi", "·", "x"}},
		{"abcdefg · x", 10, []string{"abcdefg ·", "x"}},
		{"loading earlier messages · press g", 12, []string{"loading", "earlier", "messages ·", "press g"}},
		{" · ab", 10, []string{"· ab"}},
		{"aaaa bbbb · ", 6, []string{"aaaa", "bbbb ·"}},
		{"abcdefghi aaaa bbbbb · x", 10, []string{"abcdefghi", "aaaa", "bbbbb ·", "x"}},
		{"aaaaaaaaa bb cc ddd · x", 10, []string{"aaaaaaaaa", "bb cc", "ddd ·", "x"}},
		{"aaaa bbbbb ccccccccc dd · x", 10, []string{"aaaa", "bbbbb", "ccccccccc", "dd ·", "x"}},
		{"abcdefghij ab · x", 10, []string{"abcdefghij", "ab ·", "x"}},
		{"aaaa bbbb ·    · cc", 6, []string{"aaaa", "bbbb ·", "· cc"}},
		{"", 6, []string{""}},
	} {
		if got := breakAt(tc.in, " · ", tc.w); !slices.Equal(got, tc.want) {
			t.Errorf("breakAt(%q, %d) = %q, want %q", tc.in, tc.w, got, tc.want)
		}
	}
}

// wrapSafe follows wrapWords: the next word joins a broken word's last
// piece.
func TestWrapSafeJoinsLastPiece(t *testing.T) {
	var got []string
	for _, l := range wrapSafe(sanitize.Line("abcdefg hi"), 5) {
		got = append(got, l.String())
	}
	if want := []string{"abcde", "fg hi"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Callers the fix newly reaches with a long word: the no-room screen's
// reason is drawn whole over its lines; an outbox row under a name that
// leaves no room starts its words whole on the next line.
func TestLongWordCallers(t *testing.T) {
	t.Run("no-room reason", func(t *testing.T) {
		m := shellWith(Options{}, 80, 20, []Server{{Address: "wss://b.example/"}})
		m.servers[0].signedOut = false
		word := strings.Repeat("z", 70)
		m.servers[0].problem = "refused: " + word
		var b strings.Builder
		for _, l := range m.noRoomLines(30, 20) {
			b.WriteString(strings.ReplaceAll(ansi.Strip(l.styled(true, false)), " ", ""))
		}
		if !strings.Contains(b.String(), "refused:"+word) {
			t.Errorf("the reason is not drawn whole: %q", b.String())
		}
	})
	t.Run("outbox row under a long name", func(t *testing.T) {
		m, _ := outShell(Options{}, 80, 30)
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some(strings.Repeat("N", 60))}}})
		e := post(1, "hello", client.Sending)
		e.State = client.Failed
		e.Failure = &client.Failure{Cause: client.RateLimited}
		feed(m, outboxOf(written(e, time.Now())))
		if sc := plainScreen(m); !strings.Contains(sc, "failed: rate limited") {
			t.Errorf("the words are not whole on a line\n%s", sc)
		}
	})
}

// C7: a hostile failure message with a long word stays safe when broken.
func TestOutboxLongErrorWordHostile(t *testing.T) {
	run := func(msg string) *Shell {
		m, _ := outShell(Options{}, 100, 30)
		e := post(1, "hello", client.Sending)
		e.State = client.Failed
		e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: 4711, Message: msg}}
		feed(m, outboxOf(written(e, time.Now())))
		return m
	}
	long := strings.Repeat("q", 150)
	plain := screen(run(long))
	m := run(hostile.All + long + hostile.All)
	hostile.Check(t, "long failure word in an outbox row", screen(m), hostile.Styles(plain))
}
