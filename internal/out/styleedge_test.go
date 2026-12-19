package out

import (
	"bytes"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Lines draws a mark or a joiner just after a style edge with no U+25CC,
// as on the sign-in screen's welcome. End to end: render keeps the mark
// in its base's span, so this pins render's half of the fix through out;
// out's whole-line pass is a second guard no render output is known to
// need (TestDrawSpansWholeLineAndFallback pins it). Backlog: "A combining mark right after styled text shows a dotted
// circle".
func TestLinesMarkAtStyleEdge(t *testing.T) {
	o := render.Options{Width: 40}
	for _, md := range []string{"**e**\u0301 ok", "**\u0628**\u200c\u0627 ok"} {
		for _, styled := range []bool{true, false} {
			var b bytes.Buffer
			New(&b).Lines(render.Markdown(md, o), o, styled)
			if strings.Contains(b.String(), "\u25CC") {
				t.Errorf("%q styled=%v: %q has a U+25CC", md, styled, b.String())
			}
		}
	}
}

// drawSpans makes the line safe as a whole and cuts it by span, so a span
// that starts with a mark gets no U+25CC; if Block would change the whole
// line, each span is made safe alone. render makes neither line, so the
// spans are built here, in render's bold and plain styles.
func TestDrawSpansWholeLineAndFallback(t *testing.T) {
	ls := render.Markdown("**ab**cd", render.Options{Width: 40})
	if len(ls) != 1 || len(ls[0].Spans()) < 2 {
		t.Fatalf("want one line of two spans, got %d lines", len(ls))
	}
	bold, plain := ls[0].Spans()[0].Style, ls[0].Spans()[1].Style
	cut := func(s string, sizes ...int) []sanitize.Safe { return sanitize.Split(sanitize.Block(s), sizes) }
	draw := func(st render.Style, s string) string { return st.SGR(false).Styled(s) }

	t.Run("whole line", func(t *testing.T) {
		p := cut("e\u0301 o\u0301k", 1, 4)
		spans := []render.Span{{Text: p[0], Style: bold}, {Text: p[1], Style: plain}, {Text: p[2], Style: bold}}
		want := draw(bold, "e") + draw(plain, "\u0301 o") + draw(bold, "\u0301k")
		if got := drawSpans(spans, false); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("fallback", func(t *testing.T) {
		// Four marks and a fifth after the edge: Block would change the
		// whole line, so each span is made safe alone.
		first := sanitize.Block("e\u0305\u0305\u0305\u0305")
		second := cut("x\u0305 ok", 1)[1]
		spans := []render.Span{{Text: first, Style: bold}, {Text: second, Style: plain}}
		want := draw(bold, first.String()) + draw(plain, sanitize.Block(second.String()).String())
		if got := drawSpans(spans, false); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("no spans", func(t *testing.T) {
		if got := drawSpans(nil, false); got != "" {
			t.Errorf("got %q, want nothing", got)
		}
	})
}
