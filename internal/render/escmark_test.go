package render

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

func mdLines(text string, ph bool) []Line {
	return Body(Message{Text: text, Markdown: true, Mentions: plain("bob")}, Options{Width: 80, Placeholders: ph})
}

func hasAttr(lines []Line, a attr) bool {
	for _, l := range lines {
		for _, s := range l.spans {
			if s.attr&a != 0 {
				return true
			}
		}
	}
	return false
}

// C2: an escape inside emphasis, a code span, a heading or a table cell is
// one ␛ in that element's style, the style of the text beside it; with
// placeholders, its ESC's placeholder and then its rest as written, in that
// style too.
func TestMarkdownEscapeInElements(t *testing.T) {
	for _, tc := range []struct {
		text, before, rest, after string
		a                         attr
	}{
		{"**a\x1b[1mb**", "a", "[1m", "b", attrBold},
		{"*a\x1b]0;*x*\x07b*", "a", "]0;*x*", "b", attrItalic},
		{"`a\x1b[1mb`", "a", "[1m", "b", attrCode},
		{"# a\x1b]0;[x](https://e.example/)\x07b", "a", "]0;[x](https://e.example/)", "b", attrHeading},
		{"| a |\n|---|\n| x\x1b[1my |", "x", "[1m", "y", 0}, // a body cell has no style
	} {
		for _, ph := range []bool{false, true} {
			lines := mdLines(tc.text, ph)
			if hasAttr(lines, attrURL|attrMention|attrLink) {
				t.Errorf("%q placeholders %v: link or mention drawn", tc.text, ph)
			}
			want := []span{{tc.before + "\u241b" + tc.after, tc.a}}
			if ph {
				want = []span{{tc.before, tc.a}, {"⟨ESC⟩", tc.a | attrHole | attrShown | attrEsc}, {tc.rest, tc.a | attrShown}}
				if strings.HasPrefix(tc.rest, "]") {
					want = append(want, span{"⟨U+0007⟩", tc.a | attrHole | attrShown})
				}
				want = append(want, span{tc.after, tc.a})
			}
			if tc.a == attrCode {
				want = append(want, span{"`", attrMark | attrCode})
			}
			sp := lines[len(lines)-1].spans
			if got := sp[max(0, len(sp)-len(want)):]; fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q placeholders %v:\ngot  %+v\nwant %+v", tc.text, ph, got, want)
			}
		}
	}
	// A marker that falls in a styled element: bold `a␛` and then `b`.
	got := Body(Message{Text: "**a\x1b[1m**b", Markdown: true}, Options{Width: 80})[0]
	if got.Text() != "▏ a\u241bb" || !strings.Contains(fmt.Sprintf("%+v", got), "{text:a␛ attr:1} {text:b attr:0}") {
		t.Errorf("drawn %+v", got)
	}
}

// C3: with placeholders the marker is drawn as sanitize.BlockShown draws
// the sequence, as plain text draws it: its placeholder (attrEsc) and then
// the rest as written, for a 7-bit and an 8-bit sequence and one that holds
// a line break.
func TestMarkdownEscapeShown(t *testing.T) {
	for _, esc := range []string{"\x1b[1;31m", "\u009b31m", "\x1b]0;a*b*\nc\x07"} {
		text := "x " + esc + " y"
		got := mdLines(text, true)
		if len(got) != 1 {
			t.Fatalf("%q: %d lines", text, len(got))
		}
		want := shown(sanitize.BlockShown(text, false), 0, true, 0)
		if spans := got[0].spans[1:]; fmt.Sprint(spans) != fmt.Sprint(want) { // after the gutter
			t.Errorf("%q:\nmarkdown %+v\nwant     %+v", text, spans, want)
		}
		if plain := Body(Message{Text: text}, Options{Width: 80, Placeholders: true}); fmt.Sprint(plain) != fmt.Sprint(got) {
			t.Errorf("%q:\nmarkdown %+v\nplain    %+v", text, got, plain)
		}
		if s := got[0].spans[2]; s.attr != attrHole|attrShown|attrEsc {
			t.Errorf("%q: the introducer's placeholder %+v, want attrEsc", text, s)
		}
	}
}

// Several distinct sequences, some repeated (A B A C B): each marker is
// put back as its own sequence, so the drawing is plain text's.
func TestMarkdownEscapeDistinctSequences(t *testing.T) {
	text := "x \x1b[1m a \x1b[31m b \x1b[1m c \x1b]0;t\x07 d \x1b[31m"
	for _, ph := range []bool{false, true} {
		got := mdLines(text, ph)
		plain := Body(Message{Text: text}, Options{Width: 80, Placeholders: ph})
		if fmt.Sprint(plain) != fmt.Sprint(got) {
			t.Errorf("placeholders %v:\nmarkdown %+v\nplain    %+v", ph, got, plain)
		}
	}
}

// C4: a bare URL, a www URL and an autolink that hold or touch an escape
// are no URL.
func TestMarkdownEscapeURLs(t *testing.T) {
	for _, text := range []string{
		"see https://x.example/\x1b[1m ok",
		"see https://x.example/\u009d0;t\u009c ok",
		"see www.x.example/\x1b]0;t\x07 ok",
		"see \x1b[1mhttps://x.example/ ok",
		"see <https://x.example/\x1b[1m> ok",
		"see <https://x.example/a\x1b]0;t\x07> ok",
		"see (https://x.example/\x1b[1m) ok",
	} {
		for _, ph := range []bool{false, true} {
			if got := mdLines(text, ph); hasAttr(got, attrURL) {
				t.Errorf("%q placeholders %v: an openable URL in %+v", text, ph, got)
			}
		}
	}
	if got := mdLines("see <https://x.example/\x1b[1m> ok", false)[0].Text(); got != "▏ see <https://x.example/\u241b> ok" {
		t.Errorf("autolink drawn %q", got)
	}
}

// C5: a link's or an image's destination, inline or in a reference
// definition, holds its escape as at the brief commit: drawn without it
// (with placeholders, as BlockShown shows it), and not openable.
func TestMarkdownEscapeInDestination(t *testing.T) {
	for _, tc := range []struct {
		text string
		ph   bool
		want string
	}{
		{"[a](https://x.example/\x1b[1m)", false, "[{spans:[{text:▏  attr:128} {text:a attr:16} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:> attr:64}]}]"},
		{"[a](https://x.example/\x1b[1m)", true, "[{spans:[{text:▏  attr:128} {text:a attr:16} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:⟨ESC⟩ attr:12288} {text:[1m attr:8192} {text:> attr:64}]}]"},
		{"![a](https://x.example/\x1b[1m)", false, "[{spans:[{text:▏  attr:128} {text:[image:  attr:64} {text:a attr:0} {text:] attr:64} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:> attr:64}]}]"},
		{"![a](https://x.example/\x1b[1m)", true, "[{spans:[{text:▏  attr:128} {text:[image:  attr:64} {text:a attr:0} {text:] attr:64} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:⟨ESC⟩ attr:12288} {text:[1m attr:8192} {text:> attr:64}]}]"},
		{"[a][x]\n\n[x]: https://x.example/\x1b[1m", false, "[{spans:[{text:▏  attr:128} {text:a attr:16} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:> attr:64}]}]"},
		{"[a][x]\n\n[x]: https://x.example/\x1b[1m", true, "[{spans:[{text:▏  attr:128} {text:a attr:16} {text:  attr:0} {text:< attr:64} {text:https://x.example/ attr:0} {text:⟨ESC⟩ attr:12288} {text:[1m attr:8192} {text:> attr:64}]}]"},
	} {
		got := mdLines(tc.text, tc.ph)
		if fmt.Sprintf("%+v", got) != tc.want {
			t.Errorf("%q placeholders %v:\ngot  %+v\nwant %s", tc.text, tc.ph, got, tc.want)
		}
		if hasAttr(got, attrURL) {
			t.Errorf("%q placeholders %v: openable", tc.text, tc.ph)
		}
	}
	// A destination whose escape holds a space or a `)`: the escape hides
	// them from the parse, as from every other element (F1), so it is a
	// link or image drawn without the escape, and not openable either.
	for _, text := range []string{
		"[a](https://x.example/\x1b]0; y\x07)",
		"![a](https://x.example/\x1b]0; y\x07)",
		"[a](https://x.example/\x1b]0;)\x07)",
		"[a][x]\n\n[x]: https://x.example/\x1b]0; y\x07",
	} {
		got := mdLines(text, false)
		if len(got) != 1 || !strings.HasSuffix(got[0].Text(), " <https://x.example/>") || hasAttr(got, attrURL) {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

// C6, C7: mentions beside an escape.
func TestMarkdownEscapeMentions(t *testing.T) {
	for _, text := range []string{"hi @bob\x1b[31m x", "hi \x1b[31m@bob x", "*x\x1b*[@bob", "\x1b[1m@bob\x1b[m", "**\x1b[1m@bob\x1b[m**"} {
		styledAs(t, Message{Text: text, Markdown: true, Mentions: plain("bob")}, attrMention, "@bob")
	}
	// `*x\x1b*[` is one escape, so no emphasis: drawn `*x␛@bob`.
	if got := mdLines("*x\x1b*[@bob", false)[0].Text(); got != "▏ *x\u241b@bob" {
		t.Errorf("drawn %q", got)
	}
	// An escape at the edge of a neighbor node: the mention reads the ␛
	// before it, as plain text reads `**a␛**@bob`.
	for _, md := range []bool{false, true} {
		styledAs(t, Message{Text: "**a\x1b[m**@bob", Markdown: md, Mentions: plain("bob")}, attrMention, "@bob")
		styledAs(t, Message{Text: "@bob**\x1b[ma**", Markdown: md, Mentions: plain("bob")}, attrMention, "@bob")
	}
	// N77: an emphasized ID beside an escape follows CommonMark.
	if got := Body(Message{Text: "@_bob_ \x1b[m", Markdown: true}, Options{Width: 80})[0].Text(); got != "▏ @bob \u241b" {
		t.Errorf("drawn %q", got)
	}
}

// C8: a source that holds the marker rune, as itself or as a reference, or
// a lone \r or NUL (hold's stand-ins), draws as at the brief commit, with
// and without placeholders; so does a marker rune inside an escape.
func TestMarkdownEscapeMarkerCollision(t *testing.T) {
	for _, tc := range []struct {
		text string
		ph   bool
		want string
	}{
		{"\ue000 **a** \ue001\x1b[m \ue000", false, "[{spans:[{text:▏  attr:128} {text:\ue000  attr:0} {text:a attr:1} {text: \ue001␛ \ue000 attr:0}]}]"},
		{"\ue000 **a** \ue001\x1b[m \ue000", true, "[{spans:[{text:▏  attr:128} {text:\ue000  attr:0} {text:a attr:1} {text: \ue001 attr:0} {text:⟨ESC⟩ attr:28672} {text:[m attr:8192} {text: \ue000 attr:0}]}]"},
		{"&#xE000;**a** \x1b[m &#57344;1&#xe000;", false, "[{spans:[{text:▏  attr:128} {text:\ue000 attr:0} {text:a attr:1} {text: ␛ \ue0001\ue000 attr:0}]}]"},
		{"&#xE000;**a** \x1b[m &#57344;1&#xe000;", true, "[{spans:[{text:▏  attr:128} {text:\ue000 attr:0} {text:a attr:1} {text:  attr:0} {text:⟨ESC⟩ attr:28672} {text:[m attr:8192} {text: \ue0001\ue000 attr:0}]}]"},
		{"\ue000\x1b[m0\ue000 x", false, "[{spans:[{text:▏  attr:128} {text:\ue000␛0\ue000 x attr:0}]}]"},
		{"\ue000\x1b[m0\ue000 x", true, "[{spans:[{text:▏  attr:128} {text:\ue000 attr:0} {text:⟨ESC⟩ attr:28672} {text:[m attr:8192} {text:0\ue000 x attr:0}]}]"},
		{"a\rb **x**\x00 \x1b[m &#xE000;", false, "[{spans:[{text:▏  attr:128} {text:a attr:0}]} {spans:[{text:▏  attr:128} {text:b  attr:0} {text:x attr:1} {text:� ␛ \ue000 attr:0}]}]"},
		{"a\rb **x**\x00 \x1b[m &#xE000;", true, "[{spans:[{text:▏  attr:128} {text:a attr:0} {text:⟨U+000D⟩ attr:12288} {text:b  attr:0} {text:x attr:1} {text:⟨U+0000⟩ attr:12288} {text:  attr:0} {text:⟨ESC⟩ attr:28672} {text:[m attr:8192} {text: \ue000 attr:0}]}]"},
		{"a\rb \x1b]0;\ue000\a", false, "[{spans:[{text:▏  attr:128} {text:a attr:0}]} {spans:[{text:▏  attr:128} {text:b ␛ attr:0}]}]"},
		{"a\rb \x1b]0;\ue000\a", true, "[{spans:[{text:▏  attr:128} {text:a attr:0} {text:⟨U+000D⟩ attr:12288} {text:b  attr:0} {text:⟨ESC⟩ attr:28672} {text:]0; attr:8192} {text:⟨U+E000⟩⟨U+0007⟩ attr:12288}]}]"},
		{"a\x00b \x1b]0;\ue000\a \ue001", false, "[{spans:[{text:▏  attr:128} {text:a�b ␛ \ue001 attr:0}]}]"},
		{"a\x00b \x1b]0;\ue000\a \ue001", true, "[{spans:[{text:▏  attr:128} {text:a attr:0} {text:⟨U+0000⟩ attr:12288} {text:b  attr:0} {text:⟨ESC⟩ attr:28672} {text:]0; attr:8192} {text:⟨U+E000⟩⟨U+0007⟩ attr:12288} {text: \ue001 attr:0}]}]"},
	} {
		if got := fmt.Sprintf("%+v", mdLines(tc.text, tc.ph)); got != tc.want {
			t.Errorf("%q placeholders %v:\ngot  %s\nwant %s", tc.text, tc.ph, got, tc.want)
		}
	}
}

// C9: text over MaxMarkdownBytes is shown as written.
func TestMarkdownEscapeOverLimit(t *testing.T) {
	text := "**a**\x1b]0;*@bob*\x07" + strings.Repeat("x", MaxMarkdownBytes)
	for _, ph := range []bool{false, true} {
		o := Options{Width: 80, Placeholders: ph}
		got := Body(Message{Text: text, Markdown: true, Mentions: plain("bob")}, o)
		want := Body(Message{Text: text, Mentions: plain("bob")}, o)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("placeholders %v: differs from plain", ph)
		}
	}
}

// C10: hostile text as a markdown body draws no raw control, and no
// mention, URL or link from inside an escape.
func TestMarkdownEscapeHostile(t *testing.T) {
	hidden := strings.ReplaceAll(hostile.All, "pwned", "*@bob* [a](https://e.example/) https://f.example/ www.g.example")
	texts := []string{hostile.All, hidden, "x " + hostile.All + " *@bob* [a](https://e.example/) y"}
	for _, text := range texts {
		for _, ph := range []bool{false, true} {
			lines := mdLines(text, ph)
			for _, l := range lines {
				if sanitize.Line(l.Text()).String() != l.Text() {
					t.Errorf("raw control in %q", l.Text())
				}
			}
			if text != texts[2] && hasAttr(lines, attrMention|attrURL|attrLink) {
				t.Errorf("%q placeholders %v: styled span from inside an escape: %+v", text, ph, lines)
			}
		}
	}
	for _, text := range []string{
		"x \x1b]0;*@bob*\x07 y", "x \x1b]0;[@bob](https://e.example/)\x07 y",
		"see https://x.example/\u009d0;title\u009c ok", "see https://x.example/\x1b]0;title\x07 ok",
		"x \x1b]0;\n\n# h\x07 y", "a\x1b]0;\n- item\x07",
	} {
		for _, ph := range []bool{false, true} {
			if got := mdLines(text, ph); hasAttr(got, attrMention|attrURL|attrLink|attrHeading) {
				t.Errorf("%q placeholders %v: styled span from inside an escape: %+v", text, ph, got)
			}
		}
	}
}

// A mention beside an angle-bracket autolink that holds an escape: the
// autolink is drawn as text with its brackets, so the mention's neighbor
// is `<` or `>`, as in plain text.
func TestMarkdownEscapeAutolinkNeighbor(t *testing.T) {
	for _, text := range []string{"@bob<https://x.example/\x1b[1m>", "<https://x.example/\x1b[1mx>@bob"} {
		for _, md := range []bool{false, true} {
			m := Message{Text: text, Markdown: md, Mentions: plain("bob")}
			styledAs(t, m, attrMention, "@bob")
		}
	}
}

// Two copies of one escape are one marker, so a reference link's label
// that holds an escape still matches its definition's.
func TestMarkdownEscapeReferenceLabel(t *testing.T) {
	for _, ph := range []bool{false, true} {
		got := mdLines("[a\x1b[1m]\n\n[a\x1b[1m]: https://e.example/", ph)
		if len(got) != 1 || !hasAttr(got, attrURL) || !hasAttr(got, attrLink) {
			t.Errorf("placeholders %v: no link in %+v", ph, got)
		}
	}
	if got := mdLines("[a\x1b[1m]\n\n[a\x1b[1m]: https://e.example/", false)[0].Text(); got != "▏ a\u241b <https://e.example/>" {
		t.Errorf("drawn %q", got)
	}
}

// hold's stand-ins for a lone \r and NUL are never a character an escape
// holds: the escape's U+E000 is drawn as U+E000.
func TestMarkdownEscapeHoldStandIn(t *testing.T) {
	for _, text := range []string{"a\rb \x1b]0;\ue000\x07", "a\x00b \x1b]0;\ue000\x07 \ue001"} {
		var joined string
		for _, l := range mdLines(text, true) {
			joined += l.Text()
		}
		if !strings.Contains(joined, "]0;⟨U+E000⟩⟨U+0007⟩") {
			t.Errorf("%q: drawn %q", text, joined)
		}
	}
}

// A bare www. or ftp:// URL that holds an escape is drawn as text, and the
// mentions in it are read with the drawn characters beside it, as plain
// text reads them: linkify cuts the `_` off the URL, and `@bob_` is no
// mention of bob. Neither URL is openable.
func TestMarkdownEscapeAutolinkMention(t *testing.T) {
	for _, text := range []string{
		"see www.x.example/\x1b[m@bob_ y",
		"see ftp://x.example/\x1b[m@bob_ y",
	} {
		for _, ph := range []bool{false, true} {
			got := mdLines(text, ph)
			plain := Body(Message{Text: text, Mentions: plain("bob")}, Options{Width: 80, Placeholders: ph})
			if hasAttr(got, attrURL) || hasAttr(got, attrMention) != hasAttr(plain, attrMention) {
				t.Errorf("%q placeholders %v:\nmarkdown %+v\nplain    %+v", text, ph, got, plain)
			}
		}
	}
}

// A URL autolink that holds an escape is drawn as text, and its mentions
// are read with the whole text run around it, as plain text reads them:
// an A.3 ID runs on through `.` and `_`, which linkify cuts off the URL,
// and an earlier token can take the `@` in (re-check of the last fix
// round). Markdown must draw these as plain text does.
func TestMarkdownEscapeAutolinkRun(t *testing.T) {
	for _, text := range []string{
		"www.x.example/\x1b[m@bob._",
		"see www.x.example/\x1b[m@bob._ y",
		"@bob_www.@bob\x1b[m.x",
		"x_www.@bob\x1b[m.x",
		"ftp://x.example/\x1b[m@bob.-",
		"see https://x.example/\x1b[m@bob._ y",
	} {
		for _, ph := range []bool{false, true} {
			o := Options{Width: 80, Placeholders: ph}
			want := Body(Message{Text: text, Mentions: plain("bob")}, o)
			got := Body(Message{Text: text, Markdown: true, Mentions: plain("bob")}, o)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nmarkdown %+v\nplain    %+v", text, ph, got, want)
			}
		}
	}
}

// An escape sequence that character references spell, in whole or in
// part, is drawn as the same sequence written as raw bytes: one ␛, or with
// placeholders its ESC's placeholder and the rest as written, with no
// markdown parsed inside it (fix-charref-escape-markdown, F1, F2).
func TestMarkdownEscapeReferenceAsRaw(t *testing.T) {
	for _, tc := range []struct{ ref, raw string }{
		{"x &#27;]0;*@bob*&#7; y", "x \x1b]0;*@bob*\x07 y"},                                            // emphasis: a mention
		{"x &#x1B;]0;[@bob](https://e.example/)&#x07; y", "x \x1b]0;[@bob](https://e.example/)\x07 y"}, // a link
		{"x &#x9d;0;*@bob*&#x9c; y", "x \u009d0;*@bob*\u009c y"},                                       // a C1 OSC
		{"x &#27;]0;*@bob*\x07 y", "x \x1b]0;*@bob*\x07 y"},                                            // a reference, then a raw BEL
		{"x \x1b]0;*@bob*&#7; y", "x \x1b]0;*@bob*\x07 y"},                                             // a raw ESC, then a reference
		{"x &#x9b;*@bob* y", "x \u009b*@bob* y"},                                                       // a C1 CSI
		{"x &#00027;]0;\n\n# h&#7; y", "x \x1b]0;\n\n# h\x07 y"},                                       // a heading inside
		{"a&#27;]0;\n- item&#7;", "a\x1b]0;\n- item\x07"},                                              // a list item inside
	} {
		for _, ph := range []bool{false, true} {
			want, got := mdLines(tc.raw, ph), mdLines(tc.ref, ph)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, got, want)
			}
		}
	}
}

func linesText(ls []Line) string {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.Text() + "\n")
	}
	return b.String()
}

func hasSpanText(ls []Line, a attr, text string) bool {
	for _, l := range ls {
		for _, s := range l.spans {
			if s.attr&a != 0 && strings.Contains(s.text, text) {
				return true
			}
		}
	}
	return false
}

// C2, F1: a backslash keeps a reference as written; a doubled one does
// not; a reference outside every sequence stays for goldmark.
func TestMarkdownEscapeReferenceBackslashAndOutside(t *testing.T) {
	got := linesText(mdLines(`\&#27;]0;*@bob*&#7;`, false))
	if !strings.Contains(got, "&#27;]0;") || !hasAttr(mdLines(`\&#27;]0;*@bob*&#7;`, false), attrMention) {
		t.Errorf("backslash reference: %q", got)
	}
	for _, ph := range []bool{false, true} {
		want, got := mdLines("\\\\\x1b]0;*@bob*\x07", ph), mdLines(`\\&#27;]0;*@bob*&#7;`, ph)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("doubled backslash, placeholders %v:\n%+v\n%+v", ph, got, want)
		}
	}
	for text, want := range map[string]string{
		"a &#10; b": "a\n▏  b\n", "a &#7; b": "a  b\n", "a &amp; b": "a & b\n",
	} {
		if got := linesText(mdLines(text, false)); !strings.HasSuffix(got, want) {
			t.Errorf("%q drew %q, want it to end %q", text, got, want)
		}
	}
}

// C3, F2: with placeholders the references are read in the sequence's
// bytes, and every other byte stays as written.
func TestMarkdownEscapeReferencePlaceholders(t *testing.T) {
	ls := mdLines("&#27;]0;*@bob*&#7;", true)
	if got := linesText(ls); !strings.Contains(got, "⟨ESC⟩]0;*@bob*⟨U+0007⟩") {
		t.Errorf("got %q", got)
	}
	if !hasSpanText(ls, attrEsc, "⟨ESC⟩") || hasAttr(ls, attrMention) {
		t.Errorf("ESC placeholder or mention wrong: %+v", ls)
	}
	if got := linesText(mdLines("&#27;]0;a&amp;b&#7;", true)); !strings.Contains(got, "]0;a&amp;b⟨U+0007⟩") {
		t.Errorf("got %q", got)
	}
}

// C4, F3: code and bare URLs.
func TestMarkdownEscapeReferenceInCodeAndURLs(t *testing.T) {
	for _, md := range []string{"`&#27;[1m`", "```\n&#27;[1m\n```", "    &#27;[1m"} {
		ls := mdLines(md, false)
		if got := linesText(ls); !strings.Contains(got, "␛") || strings.Contains(got, "&#27;") || !hasSpanText(ls, attrCode, "␛") {
			t.Errorf("%q drew %q", md, got)
		}
	}
	if got := linesText(mdLines("`&#7;`", false)); !strings.Contains(got, "&#7;") {
		t.Errorf("lone reference in code: %q", got)
	}
	for _, md := range []string{"see https://x.example/&#27;[1m ok", "www.x.example/&#27;[1m ok", "<https://x.example/&#27;[1m>"} {
		for _, ph := range []bool{false, true} {
			if hasAttr(mdLines(md, ph), attrURL) {
				t.Errorf("%q, placeholders %v: an openable URL", md, ph)
			}
		}
	}
}

// C5, F4: a destination holding a reference escape is as before.
func TestMarkdownEscapeReferenceInDestination(t *testing.T) {
	ls := mdLines("[a](https://x.example/&#27;[1m)", false)
	if got := linesText(ls); !strings.Contains(got, "<https://x.example/>") {
		t.Errorf("got %q", got)
	}
	if got := linesText(mdLines("[a](https://x.example/&#27;[1m)", true)); !strings.Contains(got, "<https://x.example/⟨ESC⟩[1m>") {
		t.Errorf("placeholders: %q", got)
	}
}

// C6, F5: the mention rule reads a marker from references as a raw one.
func TestMarkdownEscapeReferenceMention(t *testing.T) {
	for _, md := range []string{"&#27;[@bob", "&#x9b;@bob"} {
		if hasAttr(mdLines(md, false), attrMention) {
			t.Errorf("%q: a mention", md)
		}
	}
	for _, md := range []string{"hi @bob&#27;[31m x", "&#27;[1m@bob&#27;[m"} {
		if !hasAttr(mdLines(md, false), attrMention) {
			t.Errorf("%q: no mention", md)
		}
	}
}

// C8, C9, F6: the marker character as itself and as a reference, a lone
// \r and NUL (the stand-ins of hold), and text over MaxMarkdownBytes. Each
// text draws span for span as the same text with its reference escapes
// written as raw bytes, which draw as at the brief commit; the marker
// character stays, and with placeholders the \r and the NUL show as
// theirs; without them the \r breaks the line and the NUL is U+FFFD.
func TestMarkdownEscapeReferenceMarkerAndLimits(t *testing.T) {
	for _, tc := range []struct{ ref, raw string }{
		{"\ue000 &#xE000; &#27;]0;x&#7; \ue001", "\ue000 &#xE000; \x1b]0;x\x07 \ue001"},
		{"&#27;]0;x&#7;\r a\x00b &#27;[1m", "\x1b]0;x\x07\r a\x00b \x1b[1m"},
	} {
		for _, ph := range []bool{false, true} {
			ls := mdLines(tc.ref, ph)
			if want := mdLines(tc.raw, ph); fmt.Sprint(ls) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, ls, want)
			}
			got := linesText(ls)
			if strings.Contains(tc.ref, "\ue000") && strings.Count(got, "\ue000") != 2 {
				t.Errorf("%q, placeholders %v: U+E000 not drawn twice: %q", tc.ref, ph, got)
			}
			if !strings.Contains(tc.ref, "\r") {
				continue
			}
			want := "a\uFFFDb" // CommonMark 2.3
			if ph {
				want = "a⟨U+0000⟩b"
			}
			if !strings.Contains(got, want) || ph != strings.Contains(got, "⟨U+000D⟩") || strings.ContainsAny(got, "\r\x00") {
				t.Errorf("%q, placeholders %v: the \\r or NUL drawn wrong: %q", tc.ref, ph, got)
			}
		}
	}
	big := strings.Repeat("a ", MaxMarkdownBytes) + "&#27;]0;*@bob*&#7;"
	if got := linesText(mdLines(big, false)); !strings.Contains(got, "*@bob*") {
		t.Errorf("over the limit is not shown as written: %q", got[len(got)-40:])
	}
}

// F1: a backslash that ends an escape sequence (ST, a CSI's final byte, a
// C1 CSI's) is part of it, so it escapes nothing: a reference right after
// it is read, as the raw form's ESC is.
func TestMarkdownEscapeReferenceBackslashInEscape(t *testing.T) {
	for _, tc := range []struct{ ref, raw string }{
		{"&#27;\\&#27;]0;*@bob*&#7;", "\x1b\\\x1b]0;*@bob*\x07"},                                        // ST
		{"\x1b\\&#27;]0;[@bob](https://e.example/)&#7;", "\x1b\\\x1b]0;[@bob](https://e.example/)\x07"}, // a raw ST
		{"&#27;[\\&#27;]0;*@bob*&#7;", "\x1b[\\\x1b]0;*@bob*\x07"},                                      // a CSI's final byte
		{"&#x9b;\\&#27;]0;*@bob*&#7;", "\u009b\\\x1b]0;*@bob*\x07"},                                     // a C1 CSI's final byte
		{"&#27;]0;x&#27;\\&#27;]0;*@bob*&#7;", "\x1b]0;x\x1b\\\x1b]0;*@bob*\x07"},                       // an OSC that ST ends
		{"&#27;\\&#27;\\&#27;]0;*@bob*&#7; ok", "\x1b\\\x1b\\\x1b]0;*@bob*\x07 ok"},                     // a chain
	} {
		for _, ph := range []bool{false, true} {
			want, got := mdLines(tc.raw, ph), mdLines(tc.ref, ph)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, got, want)
			}
		}
	}
}

// F1, design §9.1: a backslash that ends a sequence is part of it, so the
// backslashes after it pair from the one after it, as markdown reads them.
// After an even run the reference is read, and the text draws as its
// raw-byte form; after an odd run the last backslash escapes the `&` and
// the reference stays as written, and markdown parses what follows it.
func TestMarkdownEscapeReferenceBackslashRunAfterEscape(t *testing.T) {
	for _, pre := range []struct{ ref, raw string }{
		{"&#27;\\", "\x1b\\"},    // ST
		{"\x1b\\", "\x1b\\"},     // a raw ST
		{"&#27;[\\", "\x1b[\\"},  // a CSI's final byte
		{"\x1b[\\", "\x1b[\\"},   // a raw CSI's final byte
		{"&#x9b;\\", "\u009b\\"}, // a C1 CSI's final byte
	} {
		for k := 1; k <= 3; k++ {
			run := strings.Repeat("\\", k)
			md := "x " + pre.ref + run + "&#27;]0;*@bob*&#7;"
			for _, ph := range []bool{false, true} {
				got := mdLines(md, ph)
				if k%2 == 0 {
					raw := "x " + pre.raw + run + "\x1b]0;*@bob*\x07"
					if want := mdLines(raw, ph); fmt.Sprint(got) != fmt.Sprint(want) {
						t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", md, ph, got, want)
					}
					continue
				}
				if text := linesText(got); !strings.Contains(text, "&#27;]0;@bob") {
					t.Errorf("%q, placeholders %v: drew %q, want the reference as written and *@bob* parsed", md, ph, text)
				}
			}
		}
	}
}

// F1, Out of scope: the named references `&Tab;` and `&NewLine;` stay
// unread in the view, whatever else the text holds, so an unrelated `&#65;`
// does not end an OSC at a `&NewLine;`.
func TestMarkdownEscapeNamedReferenceUnread(t *testing.T) {
	for _, md := range []string{"x \x1b]0;hidden&NewLine;*@bob*", "x \x1b]0;hidden&NewLine;*@bob* &#65;"} {
		ls := mdLines(md, false)
		if hasAttr(ls, attrMention) || strings.Contains(linesText(ls), "bob") {
			t.Errorf("%q drew %q", md, linesText(ls))
		}
	}
}

// F1, design §9.1: copies of a reference escape spelled differently are
// different markers, so a link label matches its definition only when
// both spell the sequence the same way (CommonMark 4.7).
func TestMarkdownEscapeReferenceLabelSpelling(t *testing.T) {
	for md, link := range map[string]bool{
		"[x&#x1b;[1m]\n\n[x&#x1b;[1m]: https://e.example/": true,
		"[x&#x1b;[1m]\n\n[x&#X1B;[1m]: https://e.example/": false,
		"[x&#27;[1m]\n\n[x\x1b[1m]: https://e.example/":    false,
	} {
		if got := hasAttr(mdLines(md, false), attrURL); got != link {
			t.Errorf("%q: a link %v, want %v", md, got, link)
		}
	}
}

// F1, design §9.1: a backslash inside a control string is part of the
// sequence and escapes nothing, so a reference after it is read and can end
// the string, as the raw byte would. Each control string form, and an nF
// escape whose final byte is a backslash.
func TestMarkdownEscapeReferenceBackslashInString(t *testing.T) {
	for _, tc := range []struct{ ref, raw string }{
		{"x &#27;]0;a\\&#7; *@bob* y", "x \x1b]0;a\\\x07 *@bob* y"},         // OSC, BEL
		{"x \x1b]0;a\\&#7; *@bob* y", "x \x1b]0;a\\\x07 *@bob* y"},          // a raw OSC
		{"x &#x9d;0;a\\&#x9c; *@bob* y", "x \u009d0;a\\\u009c *@bob* y"},    // C1 OSC, C1 ST
		{"x &#27;Pa\\&#27;\\ *@bob* y", "x \x1bPa\\\x1b\\ *@bob* y"},        // DCS, ST
		{"x &#27;Xa\\&#7; *@bob* y", "x \x1bXa\\\x07 *@bob* y"},             // SOS
		{"x &#27;^a\\&#7; *@bob* y", "x \x1b^a\\\x07 *@bob* y"},             // PM
		{"x &#27;_a\\&#7; *@bob* y", "x \x1b_a\\\x07 *@bob* y"},             // APC
		{"x &#27;]0;a\\\\\\&#7; *@bob* y", "x \x1b]0;a\\\\\\\x07 *@bob* y"}, // a run of three
		{"x &#27;(\\&#27;]0;*@bob*&#7; y", "x \x1b(\\\x1b]0;*@bob*\x07 y"},  // an nF final byte
		{"x \x1b(\\&#27;]0;*@bob*&#7; y", "x \x1b(\\\x1b]0;*@bob*\x07 y"},   // a raw nF final byte
	} {
		for _, ph := range []bool{false, true} {
			want, got := mdLines(tc.raw, ph), mdLines(tc.ref, ph)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, got, want)
			}
		}
	}
}

// Design §9.10: finding the escape sequences of a source is one pass over
// it, whatever follows a backslash that ends a sequence: twice the copies
// of a sequence cost about twice the bytes allocated, not four times (a
// pass, and its range list, per sequence over the rest of the source).
func TestMarkdownEscapeSpansOnePass(t *testing.T) {
	for _, unit := range []string{"\x1b\\&", "&#27;\\", "\x1b\\&#7;", "&#27;]a\\&#7;"} {
		n := 4096 / len(unit)
		small := allocated(func() { escapeSpans(strings.Repeat(unit, n)) })
		big := allocated(func() { escapeSpans(strings.Repeat(unit, 2*n)) })
		if big > 3*small {
			t.Errorf("%q: %d copies allocate %d bytes, %d copies %d: more than linear", unit, n, small, 2*n, big)
		}
	}
}

// allocated is the fewest bytes f allocates in three runs.
func allocated(f func()) uint64 {
	least := uint64(math.MaxUint64)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		least = min(least, after.TotalAlloc-before.TotalAlloc)
	}
	return least
}

// N173 (the user's decision, 2026-12-20; spec 3.5.2 reads "markdown" text
// as CommonMark, which keeps references as written in code, and goldmark,
// the parser here, keeps them in autolinks and bare URLs too): an escape
// spelled with control references is taken out there too, so a code span
// draws one ␛ where CommonMark draws the reference, and an autolink
// holding one is no link; after a backslash the reference stays as written.
func TestN173_ReferenceEscapeTakenOutInCode(t *testing.T) {
	ls := mdLines("use `&#27;]0;title&#7;` to set it", false)
	if got := linesText(ls); !strings.Contains(got, "use `␛` to set it") || !hasSpanText(ls, attrCode, "␛") {
		t.Errorf("code span drew %q, want %q", got, "use `␛` to set it")
	}
	if got := linesText(mdLines("use `\\&#27;]0;title&#7;` here", false)); !strings.Contains(got, "\\&#27;]0;title&#7;") {
		t.Errorf("escaped reference in a code span drew %q", got)
	}
	if hasAttr(mdLines("<https://x.example/&#27;[1m>", false), attrURL) {
		t.Error("an autolink holding a reference escape is openable")
	}
}

// F1, design §9.1: a backslash escapes a reference unless it lies inside
// a sequence, and a control string with no terminator ends before the next
// \n. So a backslash-escaped reference on a later line stays as written and
// ends no control string before it: the string ends at the line break, as
// it would with the reference unread. Each control string form, spelled
// with a raw introducer and with a reference, against each terminator
// spelled as an escaped reference (BEL, ST in both forms, CAN, SUB, an ESC
// that ends a string unread), and in a code span; the two spellings draw
// alike. On the same line the escaped reference is inside the string and
// ends it (TestMarkdownEscapeReferenceBackslashInString).
func TestMarkdownEscapeReferenceEscapedAfterOpenString(t *testing.T) {
	intros := []struct{ raw, ref string }{
		{"\x1b]0;", "&#27;]0;"}, // OSC
		{"\x1bP", "&#27;P"},     // DCS
		{"\x1bX", "&#27;X"},     // SOS
		{"\x1b^", "&#27;^"},     // PM
		{"\x1b_", "&#27;_"},     // APC
		{"\u009d", "&#x9d;"},    // C1 OSC
		{"\u0090", "&#x90;"},    // C1 DCS
		{"\u0098", "&#152;"},    // C1 SOS
		{"\u009e", "&#x9e;"},    // C1 PM
		{"\u009f", "&#x9F;"},    // C1 APC
	}
	terms := []struct{ md, drawn string }{
		{"\\&#7;", "&#7;"},         // BEL
		{"\\&#27;\\", "&#27;\\"},   // ST
		{"\\&#x9c;", "&#x9c;"},     // C1 ST
		{"\\&#24;", "&#24;"},       // CAN
		{"\\&#26;", "&#26;"},       // SUB
		{"\\&#27;[1m", "&#27;[1m"}, // an ESC
	}
	for _, in := range intros {
		for _, tm := range terms {
			for _, ph := range []bool{false, true} {
				rest := "title\nmore text " + tm.md + " end"
				ref, raw := mdLines(in.ref+rest, ph), mdLines(in.raw+rest, ph)
				if got, want := linesText(ref), "more text "+tm.drawn+" end"; !strings.Contains(got, want) {
					t.Errorf("%q, placeholders %v: drew %q, want a line %q", in.ref+rest, ph, got, want)
				}
				if fmt.Sprint(ref) != fmt.Sprint(raw) {
					t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", in.ref+rest, ph, ref, raw)
				}
			}
		}
		for _, ph := range []bool{false, true} {
			// A terminator further on that no backslash escapes puts the
			// escaped reference inside the string, which then ends there.
			rest := "title\nmore \\&#7; end &#7; after"
			ref, raw := mdLines(in.ref+rest, ph), mdLines(in.raw+"title\nmore \\\x07 end &#7; after", ph)
			if fmt.Sprint(ref) != fmt.Sprint(raw) || !strings.Contains(linesText(ref), " end ") {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", in.ref+rest, ph, ref, raw)
			}
		}
		for _, ph := range []bool{false, true} {
			rest := "title\nsee `\\&#27;` here *@bob*"
			ls := mdLines(in.ref+rest, ph)
			if got := linesText(ls); !strings.Contains(got, "see `\\&#27;` here @bob") || !hasSpanText(ls, attrCode, "\\&#27;") {
				t.Errorf("%q, placeholders %v: drew %q, want the code span as written", in.ref+rest, ph, got)
			}
		}
	}
}

// Design §9.1 (the user's decision, 2026-12-20): inside a sequence only
// control references are read, and any other stays as written, as its
// bytes do in the raw form: `&#65;` is five bytes of a CSI's parameters,
// so the CSI ends at the `b` after it, in the text and in a link
// destination alike.
func TestMarkdownEscapeReferenceOtherReferenceInside(t *testing.T) {
	for _, tc := range []struct{ ref, raw, want string }{
		{"x &#27;[&#65;bc y", "x \x1b[&#65;bc y", "x ␛c y"},
		{"[a](https://x.example/&#27;[&#65;bc)", "[a](https://x.example/\x1b[&#65;bc)", "<https://x.example/c>"},
	} {
		for _, ph := range []bool{false, true} {
			got, want := mdLines(tc.ref, ph), mdLines(tc.raw, ph)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, got, want)
			}
			if text := linesText(got); !ph && !strings.Contains(text, tc.want) {
				t.Errorf("%q drew %q, want %q in it", tc.ref, text, tc.want)
			}
		}
	}
	if got := linesText(mdLines("[a](https://x.example/&#27;[&#65;bc)", true)); !strings.Contains(got, "<https://x.example/⟨ESC⟩[&#65;bc>") {
		t.Errorf("placeholders: %q", got)
	}
}

// TestMarkAtStyleEdge's first input (styleedge_test.go now uses a two-byte
// escape there): `&#27;]` starts an OSC that has no terminator, so it hides
// the rest of the line, as the raw ESC ] does: the label's `[x`, then one
// ␛ and nothing after it on that line.
func TestMarkdownEscapeReferenceOpenOSCInLabel(t *testing.T) {
	for _, ph := range []bool{false, true} {
		got, want := mdLines("[x&#27;]()\u0301 ok", ph), mdLines("[x\x1b]()\u0301 ok", ph)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("placeholders %v:\nreference %+v\nraw       %+v", ph, got, want)
		}
		if text := linesText(got); !ph && !strings.HasSuffix(text, "[x␛\n") {
			t.Errorf("drew %q, want the line to end %q", text, "[x␛")
		}
	}
}

// Design §9.1: a control string cut at a \n because the escaped reference
// it would end at stays unread is no longer cut once a later sequence takes
// in that reference or its backslash: a C1 OSC on the next line that the
// reference ends, a CSI or nF escape whose final byte is the backslash
// (the reference then starts an OSC), ST. The reference counts as read for
// both strings, so the text draws as the raw form does, which hides the
// mention between them.
func TestMarkdownEscapeReferenceCutReadLater(t *testing.T) {
	for _, tc := range []struct{ ref, raw string }{
		{"&#x9d;title\n*@bob* &#x9d;\\&#7; end", "\u009dtitle\n*@bob* \u009d\\\x07 end"},
		{"&#x9d;title\n*@bob* &#x9b;\\&#27;]0;x", "\u009dtitle\n*@bob* \u009b\\\x1b]0;x"},
		{"&#27;]0;title\n*@bob* &#27;]\\&#7; end", "\x1b]0;title\n*@bob* \x1b]\\\x07 end"},
		{"&#x9d;title\n*@bob* &#27;[\\&#7; end", "\u009dtitle\n*@bob* \x1b[\\\x07 end"},
		{"&#x9d;title\n*@bob* &#27;(\\&#7; end", "\u009dtitle\n*@bob* \x1b(\\\x07 end"},
		{"&#x9d;title\n*@bob* &#x9d;\\&#27;\\ end", "\u009dtitle\n*@bob* \u009d\\\x1b\\ end"},
		{"&#x9d;a\n&#x9d;b\n*@bob* &#x9d;\\&#7; end", "\u009da\n\u009db\n*@bob* \u009d\\\x07 end"},
		{"&#x9d;title\n*@bob* \\\\&#7; end", "\u009dtitle\n*@bob* \\\\\x07 end"},
	} {
		for _, ph := range []bool{false, true} {
			got, want := mdLines(tc.ref, ph), mdLines(tc.raw, ph)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", tc.ref, ph, got, want)
			}
			if !ph && (hasAttr(got, attrMention) || strings.Contains(linesText(got), "bob")) {
				t.Errorf("%q, placeholders %v: drew %q, want *@bob* hidden", tc.ref, ph, linesText(got))
			}
		}
	}
	// A cut stands when the reference it would end at stays escaped, though
	// a later sequence reads another escaped terminator: the second line
	// shows, as with no sequence after it, where the raw form hides it.
	md := "&#x9d;title\nmore \\&#7; end &#x9d;\\&#7; *@bob*"
	for _, ph := range []bool{false, true} {
		ls := mdLines(md, ph)
		if got, want := linesText(ls), "more &#7; end "; !strings.Contains(got, want) || (!ph && !hasAttr(ls, attrMention)) {
			t.Errorf("%q, placeholders %v: drew %q, want a line with %q and the mention", md, ph, got, want)
		}
	}
}

// Design §9.10: finding the escape sequences of a source takes work linear
// in it, counted in bytes read and steps, for control strings cut at a \n
// and those whose cut a later sequence undoes: twice the copies cost about
// twice the work, and at most a few steps per byte.
func TestMarkdownEscapeSpansLinearWork(t *testing.T) {
	for _, tc := range []struct{ unit, tail string }{
		{"&#x9d;\\&#7;", ""},
		{"&#x9d;title\n*@bob* &#x9d;\\&#7; end ", ""},
		{"&#x9d;title\n*@bob* &#x9b;\\&#27;]0;x\n", ""},
		{"&#x9d;title\nmore \\&#7; end ", ""},
		{"&#x9d;\\&#10;", "\n\\&#7;"},
		{"&#x9d;\n", ""},
		{"&#27;]a\\&#7;", ""},
		{"&#x9d;&#13;", ""},
		{"&#x9d;\\&#13;", "&#13;\\&#7;"},
		{"&#x9d;t&#13;b\\&#7; ", ""},
		{"&#x9d;\r", "&#13;"},
		{"\r&#13;", "&#x9d;"},
	} {
		n := 8192 / len(tc.unit)
		small := strings.Repeat(tc.unit, n) + tc.tail
		big := strings.Repeat(tc.unit, 2*n) + tc.tail
		_, ws := scanEscapes(small)
		_, wb := scanEscapes(big)
		if wb > 3*ws || wb > 8*len(big) {
			t.Errorf("%q: %d bytes take %d steps, %d bytes %d: more than linear", tc.unit, len(small), ws, len(big), wb)
		}
	}
}

// N202: EscapeRuneRanges reads each rune of its text at most once, however
// many sequences it holds: the input asks for them on each change of the
// draft.
func TestN202_RuneRangesLinear(t *testing.T) {
	for _, unit := range []string{"&#27;]0;@a&#7; é ", "&#27;[1m\r\n", "&#27;]0;é\n"} {
		s := strings.Repeat(unit, MaxMarkdownBytes/len(unit))
		out, steps := escapeRuneRanges(s, true)
		if n := utf8.RuneCountInString(s); len(out) < 100 || steps == 0 || steps > n {
			t.Errorf("%q: %d ranges, %d steps for %d runes, want hundreds in 1 to %d", unit, len(out), steps, n, n)
		}
	}
}
