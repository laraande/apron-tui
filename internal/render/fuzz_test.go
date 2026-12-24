package render

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// FuzzBody renders server text as markdown and as plain text, as a message
// and as a reply target: every line fits, starts with the gutter, and holds
// no control character but our own SGR, in every mode; and so do View's
// lines with placeholders, without the gutter.
func FuzzBody(f *testing.F) {
	for _, c := range goldenCases {
		f.Add(c.msg.Text, uint8(40), uint8(0))
		f.Add(c.msg.Text, uint8(20), uint8(partEdited|partNotice|partLabel))
		f.Add(c.msg.Text, uint8(9), uint8(partEdited|partLabel|partDeleted))
		f.Add(c.msg.Text, uint8(30), uint8(partNotice|partLabel))
	}
	f.Add("&#27;[2J\x1b]8;;https://e.example\x07x\x1b]8;;\x07", uint8(12), uint8(0))
	f.Add("**e**\u0301 *\u200d*\u200c**\u0301x** `x`\u0301 &#27;**\u0301** \u0085**\u0301**", uint8(20), uint8(0))
	for _, c := range []string{
		"x \x1b]0;*@bob*\x07 y", "x \x1b]0;[@bob](https://e.example/)\x07 y",
		"see https://x.example/\u009d0;title\u009c ok", "see https://x.example/\x1b]0;title\x07 ok",
		"x \x1b]0;\n\n# h\x07 y", "a\x1b]0;\n- item\x07", "```\n\x1b]0;\n```\nhidden\x07\n",
		"[a](https://x.example/\x1b[1m) <https://x.example/\x1b[1m> \ue000\x1b[m",
		"x &#27;]0;*@bob*&#7; y", "x &#x1B;]0;[@bob](https://e.example/)&#x07; y", "x &#x9d;0;*@bob*&#x9c; y",
		"x &#27;]0;*@bob*\x07 y", "`&#27;[1m` see https://x.example/&#27;[1m \\&#27;]0;*@bob*&#7;", "[a](https://x.example/&#27;[1m)",
		"&#27;\\&#27;]0;*@bob*&#7;", "\x1b\\&#27;]0;[@bob](https://e.example/)&#7;", "&#27;[\\&#27;]0;*@bob*&#7;",
		"&#x9b;\\&#27;]0;*@bob*&#7;", "x \x1b]0;hidden&NewLine;*@bob* &#65;",
		"&#27;\\\\&#27;]0;*@bob*&#7;", "&#27;\\\\\\&#27;]0;*@bob*&#7;", "\x1b[\\\\\\\\&#27;]0;*@bob*&#7;",
		"&#27;]0;title\nmore text \\&#7; end *@bob*", "\x1b]0;title\nmore text \\&#7; end",
		"&#x9d;title\nsee `\\&#27;` here", "&#27;Ptitle\nx \\&#x9c; y \\&#24; z", "\u009ftitle\nx \\&#27;\\ y",
		"&#27;]0;title\nmore \\&#7; end &#7; after",
		"&#x9d;title\n*@bob* &#x9d;\\&#7; end", "&#x9d;title\n*@bob* &#x9b;\\&#27;]0;x",
		"&#x9d;title\nmore \\&#7; end &#x9d;\\&#7; *@bob*", "&#x9d;\\&#7;&#x9d;\\&#7;&#x9d;\\&#7;",
		"&#x9d;\\&#10;&#x9d;\\&#10;\n\\&#7;",
		"`a \x1b]0;t\n@bob b` c", "`a &#27;]0;t\n@bob b` c", "`a \u009dt\nb \u0090u\nc`",
		"[`a \x1b]0;t\nb`](https://e.example/)", "`a \x1b]0;t\nu\x07 b`",
		"`x \x1b\n$(rm)`", "`x &#27;(\n@bob y`", "`a \x1b]0;t \x1b\nb c`", "`a &#27;]0;t&#10;@bob b`",
		"```\na &#27;]0;t&#10;@bob b\n```", "https://e.example/\x1b]0;t&#10;@bob b", "`a &#27;[1&#x85;@bob b`",
		"a &#27;]0;t&#13;@bob b", "`a &#x9d;t&#x0d;@bob b`", "```\na &#27;]0;t&#13;@bob b\n```", "https://e.example/&#27;]0;t&#13;https://ex\u0430mple.com/ b",
		"[x &#27;]0;t&#13;y](https://e.example/&#x9d;t&#13;y)", "a &#x9d;t&#13;&#10;b\\&#7; c", "a &#27;]0;t\r@bob&#13;b",
		"[a](https://e.example/#&#x9d;t&#13;y) [a](https://e.example/#&#x9d;%zz&#13;y)",
		"[x](https://e.example/&#x9d;t&#10;b\\&#7;c&#x9d;\\&#7;d)",
	} {
		f.Add(c, uint8(30), uint8(0))
	}
	f.Add("| a | b |\n|---|---|\n| 1 | 2 |", uint8(5), uint8(0))
	f.Add("> - > - > 1. ```\ncode\n```", uint8(7), uint8(0))
	f.Add("ten cells.", uint8(20), uint8(partEdited)) // one cell too long for " (edited)"
	f.Add("nine cell", uint8(20), uint8(partEdited))  // just fits
	f.Add("0\n", uint8(18), uint8(partEdited))        // at the end of the blank last line
	f.Add("x", uint8(8), uint8(partEdited))           // no line holds "(edited)"
	f.Add("x", uint8(9), uint8(partEdited|partNotice|partLabel))
	f.Fuzz(func(t *testing.T, text string, width, parts uint8) {
		used := usedRunes(text)
		for _, mode := range goldenModes {
			o := mode.o
			o.Width = int(width)
			for _, markdown := range []bool{true, false} {
				m := Message{Text: text, Markdown: markdown, Reply: &Reply{Author: sanitize.Ident("x"), Text: text, Markdown: markdown},
					Edited: parts&partEdited != 0, Notice: parts&partNotice != 0, Deleted: parts&partDeleted != 0}
				if parts&partLabel != 0 {
					m.Labels = []sanitize.Safe{sanitize.Ident(text), sanitize.Ident("image: cat.png")}
				}
				lines := Body(m, o)
				checkParts(t, m, lines, o)
				for _, l := range lines {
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

// The parts of a message that FuzzBody draws around the text, as bits.
const (
	partEdited = 1 << iota
	partNotice
	partLabel
	partDeleted
)

// checkParts: a tombstone is "message deleted" and nothing else (§4.4);
// "(edited)" ends the last line of any other edited message, cut only where
// no line holds it; the last label is the last thing before it; and the
// text and the labels, not the quote or "(edited)", have a notice's style
// when the message is a notice, and only then.
func checkParts(t *testing.T, m Message, lines []Line, o Options) {
	t.Helper()
	g := o.glyphs()
	var all strings.Builder
	for _, l := range lines {
		all.WriteString(strings.TrimPrefix(l.Text(), g.gutter))
	}
	drawn := strings.ReplaceAll(all.String(), " ", "")
	if m.Deleted {
		if want := strings.ReplaceAll(deletedText, " ", ""); drawn != want {
			t.Errorf("tombstone drawn as %q", all.String())
		}
		return
	}
	for i, l := range lines {
		if l.spans[0].attr&attrReply != 0 || m.Edited && i == len(lines)-1 {
			continue
		}
		for _, s := range l.spans {
			if s.attr&attrGutter == 0 && (s.attr&attrNotice != 0) != m.Notice {
				t.Errorf("notice %v, and %q in %q has the other style", m.Notice, s.text, l.Text())
			}
		}
	}
	if m.Edited {
		mark := editedMark
		if room := o.width() - sanitize.StringWidth(g.gutter); sanitize.StringWidth(mark) > room {
			mark = mark[:room-sanitize.StringWidth(g.ellipsis)] + g.ellipsis
		}
		rest, ok := strings.CutSuffix(drawn, mark)
		if !ok {
			t.Errorf("edited message ends %q, want %q", lines[len(lines)-1].Text(), mark)
		}
		drawn = rest
		// A line added for it (the gutter and the mark, no space between, as
		// on the text's own blank last line) only where the last had no room.
		if n := len(lines); n > 1 && len(lines[n-1].spans) == 2 && lines[n-1].spans[1].text == editedMark {
			before := lines[n-2]
			quote := before.spans[0].attr&attrReply != 0
			if !quote && before.Width()+1+sanitize.StringWidth(editedMark) <= o.width() {
				t.Errorf("%q is on a line of its own, and fits after %q", editedMark, before.Text())
			}
		}
	}
	if len(m.Labels) > 0 && !strings.HasSuffix(drawn, "[image:cat.png]") {
		t.Errorf("the last label is not at the end of %q", all.String())
	}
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

// FuzzMarkdownEscapeReference: an escape sequence spelled with character
// references draws as the same sequence written as raw bytes, whatever
// markdown is around it and inside it, so no mention, URL or link comes
// from inside one (fix-charref-escape-markdown, C10). The text around and
// inside holds no `&`, `\` or control, so the raw drawing is exact.
func FuzzMarkdownEscapeReference(f *testing.F) {
	forms := [][4]string{
		{"&#27;]0;", "&#7;", "\x1b]0;", "\x07"},
		{"&#x9d;", "&#x9c;", "\u009d", "\u009c"},
		{"&#27;]0;", "&#27;\\", "\x1b]0;", "\x1b\\"},
		{"&#0027;]0;", "&#X07;", "\x1b]0;", "\x07"},
		// A CSI whose final byte is a backslash, an escaped backslash, an OSC.
		{"&#27;[\\\\\\&#27;]0;", "&#7;", "\x1b[\\\\\\\x1b]0;", "\x07"},
	}
	for _, c := range [][3]string{
		{"x ", "*@bob*", " y"}, {"x ", "[@bob](https://e.example/)", " y"}, {"`", "a", "`"},
		{"[", "a", "](https://x.example/)"}, {"see https://x.example/", "t", " ok"}, {"**", "a** b", ""},
		{"x ", "a\\", " *@bob* y"}, {"x ", "\\\\*a", "* y"},
	} {
		for form := range uint8(len(forms)) {
			f.Add(c[0], c[1], c[2], form)
		}
	}
	f.Fuzz(func(t *testing.T, before, inside, after string, form uint8) {
		// A backslash inside the sequence is part of it and escapes
		// nothing, so inside may hold one (design §9.1).
		if !plainPart(before, false) || !plainPart(inside, true) || !plainPart(after, false) {
			return
		}
		fm := forms[int(form)%len(forms)]
		ref := before + fm[0] + inside + fm[1] + after
		raw := before + fm[2] + inside + fm[3] + after
		for _, ph := range []bool{false, true} {
			if want, got := mdLines(raw, ph), mdLines(ref, ph); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%q, placeholders %v:\nreference %+v\nraw       %+v", ref, ph, got, want)
			}
		}
	})
}

// plainPart reports whether p is valid UTF-8 with no `&`, C0 or C1
// control or DEL, and no `\` unless backslash, so it neither starts nor
// ends a reference or an escape.
func plainPart(p string, backslash bool) bool {
	if !utf8.ValidString(p) || len(p) > 200 {
		return false
	}
	for _, r := range p {
		if r == '&' || (r == '\\' && !backslash) || r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return false
		}
	}
	return true
}
