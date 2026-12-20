package render

import (
	"fmt"
	"strings"
	"testing"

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
