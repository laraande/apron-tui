package render

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// FuzzBody renders server text as markdown and as plain text, as a message
// and as a reply target: every line fits, starts with the gutter, and holds
// no control character but our own SGR, in every mode; and so do View's
// lines with placeholders, without the gutter.
func FuzzBody(f *testing.F) {
	for _, c := range goldenCases {
		f.Add(c.msg.Text, uint8(40))
	}
	f.Add("&#27;[2J\x1b]8;;https://e.example\x07x\x1b]8;;\x07", uint8(12))
	f.Add("**e**\u0301 *\u200d*\u200c**\u0301x** `x`\u0301 &#27;**\u0301** \u0085**\u0301**", uint8(20))
	for _, c := range []string{
		"x \x1b]0;*@bob*\x07 y", "x \x1b]0;[@bob](https://e.example/)\x07 y",
		"see https://x.example/\u009d0;title\u009c ok", "see https://x.example/\x1b]0;title\x07 ok",
		"x \x1b]0;\n\n# h\x07 y", "a\x1b]0;\n- item\x07", "```\n\x1b]0;\n```\nhidden\x07\n",
		"[a](https://x.example/\x1b[1m) <https://x.example/\x1b[1m> \ue000\x1b[m",
	} {
		f.Add(c, uint8(30))
	}
	f.Add("| a | b |\n|---|---|\n| 1 | 2 |", uint8(5))
	f.Add("> - > - > 1. ```\ncode\n```", uint8(7))
	f.Fuzz(func(t *testing.T, text string, width uint8) {
		used := usedRunes(text)
		for _, mode := range goldenModes {
			o := mode.o
			o.Width = int(width)
			for _, markdown := range []bool{true, false} {
				m := Message{Text: text, Markdown: markdown, Reply: &Reply{Author: sanitize.Ident("x"), Text: text, Markdown: markdown}}
				for _, l := range Body(m, o) {
					checkLine(t, l, o)
					checkSpans(t, l)
					checkPrivateUse(t, l, used)
				}
				// The reply bar's quote (slice M3.4a1, B6): one line that
				// sanitize leaves as it is (LineShown, as Line cuts a long one),
				// but for a joiner at its end, which Line drops.
				first := ReplyFirstLine(*m.Reply, o)
				if strings.ContainsAny(first, "\n\r") || !lineUntouched(strings.TrimRight(first, "\u200d\u200c")) {
					t.Errorf("ReplyFirstLine(%q) = %q: not one safe line", text, first)
				}
				// The view overlay's lines: no gutter, placeholders shown
				// (slice M2.4f2).
				v := o
				v.Placeholders = true
				for _, l := range View(m, v) {
					checkGutterless(t, l, v)
					checkSpans(t, l)
					checkPrivateUse(t, l, used)
				}
			}
		}
	})
}

// checkPrivateUse: the line holds no private-use character that the text
// does not hold, as itself or as a character reference, so no marker of
// markEscapes or stand-in of hold is drawn in place of what it stands for.
func checkPrivateUse(t *testing.T, l Line, used map[rune]bool) {
	t.Helper()
	for _, r := range l.Text() {
		if r >= 0xE000 && r <= 0xF8FF && !used[r] {
			t.Errorf("private-use %U drawn, not in the text: %q", r, l.Text())
		}
	}
}

// checkSpans: the runs draw the line's text, when it is safe as a whole.
func checkSpans(t *testing.T, l Line) {
	t.Helper()
	if sanitize.Line(l.Text()).String() != l.Text() {
		return
	}
	var b strings.Builder
	for _, s := range l.Spans() {
		b.WriteString(s.Text.String())
	}
	if b.String() != l.Text() {
		t.Errorf("spans %q, line %q", b.String(), l.Text())
	}
}

// lineUntouched reports whether sanitize's Line rules remove nothing from
// s: a control, escape sequence or bidi override left in it shows as a
// removed piece. (Line itself would also cut s at MaxLineWidth.)
func lineUntouched(s string) bool {
	var kept strings.Builder
	for _, p := range sanitize.LineShown(s, false) {
		if p.Removed || p.Hole || p.Esc || p.Base {
			return false
		}
		kept.WriteString(p.Text.String())
	}
	return kept.String() == s
}
