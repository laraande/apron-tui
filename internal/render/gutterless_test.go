package render

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
)

// checkGutterless: a line of Markdown fits the width, has no gutter span,
// and holds no control or bidi character but our own SGR.
func checkGutterless(t *testing.T, l Line, o Options) {
	t.Helper()
	if w := l.Width(); w > o.width() {
		t.Errorf("line %q is %d cells, more than %d", l.Text(), w, o.width())
	}
	for _, s := range l.spans {
		if s.attr&attrGutter != 0 {
			t.Errorf("line %q has a gutter span", l.Text())
		}
	}
	for _, s := range []string{l.Text(), sgr.ReplaceAllString(l.Styled(o), "")} {
		for _, r := range s {
			if unicode.IsControl(r) || isBidi(r) {
				t.Errorf("line %q holds %U", s, r)
			}
		}
	}
}

// C2, B2 (slice M2.4e3): Markdown renders CommonMark as Body's text does,
// without the gutter: emphasis styled, a raw HTML tag shown as its text.
func TestMarkdownGutterless(t *testing.T) {
	lines := Markdown("*Friendly* chat for **examples**, <b>no</b> HTML\nsecond line", Options{Width: 60})
	got := strings.Join(texts(lines), "|")
	if want := "Friendly chat for examples, <b>no</b> HTML|second line"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	var italic, bold, tag bool
	for _, l := range lines {
		checkGutterless(t, l, Options{Width: 60})
		for _, s := range l.spans {
			italic = italic || s.text == "Friendly" && s.attr&attrItalic != 0
			bold = bold || s.text == "examples" && s.attr&attrBold != 0
			tag = tag || strings.Contains(s.text, "<b>") && s.attr == 0
		}
	}
	if !italic || !bold || !tag {
		t.Errorf("styles: italic %v, bold %v, the tag as plain text %v: %#v", italic, bold, tag, lines)
	}
	// A block of HTML is text too.
	if got := strings.Join(texts(Markdown("<div>\nx\n</div>", Options{Width: 40})), "|"); got != "<div>|x|</div>" {
		t.Errorf("an HTML block: %q", got)
	}
}

// B2: a text that renders to no line with text renders to nil, so that
// the panel leaves its row out.
func TestMarkdownNothing(t *testing.T) {
	for _, s := range []string{"", "   ", "\n\n", "[ref]: https://example.com/", "---", "***\n\n___"} {
		if got := Markdown(s, Options{Width: 40}); got != nil {
			t.Errorf("%q: %q", s, texts(got))
		}
	}
}

// Markdown wraps to the width (docs/review/STANDARDS.md, "Go"): over
// random text with words longer than the width, wide runes and markdown
// marks, at widths from below the smallest it takes (8) up, no line is
// wider than the width, or than 8 below it.
func TestMarkdownWidthProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 13))
	words := []string{"a", "word", "日本語", "👩‍💻", "*em*", "**strong**", "`code`", "> quote", "- item", "#",
		"averyveryveryverylongwordwithoutanyplacetobreakit", "語語語語語語語語語語語語", "\n", "\n\n", "| a | b |\n|---|---|\n| 1 | 2 |"}
	for range 400 {
		var b strings.Builder
		for range r.IntN(30) {
			b.WriteString(words[r.IntN(len(words))])
			b.WriteString(" ")
		}
		for _, mode := range goldenModes {
			o := mode.o
			o.Width = r.IntN(50)
			for _, l := range Markdown(b.String(), o) {
				checkGutterless(t, l, o)
			}
		}
	}
}

// FuzzMarkdown renders server text (a server's description): every line
// fits, has no gutter, and holds no control character but our own SGR.
func FuzzMarkdown(f *testing.F) {
	for _, c := range goldenCases {
		f.Add(c.msg.Text, uint8(40))
	}
	f.Add("&#27;[2J *a* <b>b</b>", uint8(3))
	f.Fuzz(func(t *testing.T, text string, width uint8) {
		for _, mode := range goldenModes {
			o := mode.o
			o.Width = int(width)
			for _, l := range Markdown(text, o) {
				checkGutterless(t, l, o)
				checkSpans(t, l)
			}
		}
	})
}
