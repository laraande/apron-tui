package render

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// probe is the mention FuzzMarkdownHidesNothing puts into a text, and
// probeID its ID, which no other text holds.
const (
	probeID = "qzbobzq"
	probe   = "@" + probeID
)

// numRef is a numeric character reference (CommonMark 6.2).
var numRef = regexp.MustCompile(`^&#(?:[xX]([0-9a-fA-F]{1,6})|([0-9]{1,7}));`)

// controlRef is the C0 control, DEL or C1 control that the numeric
// reference at s[i] names, and the reference's length; 0 for none.
func controlRef(s string, i int) (string, int) {
	m := numRef.FindStringSubmatch(s[i:])
	if m == nil {
		return "", 0
	}
	digits, base := m[1], 16
	if digits == "" {
		digits, base = m[2], 10
	}
	n, err := strconv.ParseUint(digits, base, 32)
	if err != nil || n == 0 || n >= 0x20 && n < 0x7f || n > 0x9f {
		return "", 0
	}
	return string(rune(n)), len(m[0])
}

// rawForm reads the control references of markdown s by the rule of
// docs/DESIGN.md §9.1, written apart from escapeSpans so that the two
// check each other, and in no hurry (it takes quadratic time):
//
//   - raw is s with those references as raw bytes: what plain text needs to
//     draw s as its raw form. A backslash escapes a reference outside an
//     escape sequence only.
//   - shown is s with each escape sequence as a plain ␛, which hides
//     nothing around it.
//   - cut reports the accepted difference: a control string that ends at an
//     escaped reference past a line end, which markdown cuts at the line end
//     (TestMarkdownEscapeReferenceCutReadLater).
func rawForm(s string) (raw, shown string, cut bool) {
	var rb, sb strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] > ' ' && s[i+1] < 0x7f && !IsASCIIAlnum(rune(s[i+1])) {
			rb.WriteString(s[i : i+2])
			sb.WriteString(s[i : i+2])
			i += 2
			continue
		}
		// view is s[i:] with every control reference read; at is each of its
		// bytes' offset in s, escaped whether a backslash is before it.
		var vb strings.Builder
		var at []int
		var escaped []bool
		for j := i; j < len(s); {
			c, n := controlRef(s, j)
			odd := false
			if n == 0 {
				c, n = s[j:j+1], 1
			} else {
				for k := j - 1; k >= i && s[k] == '\\'; k-- {
					odd = !odd
				}
			}
			for range len(c) {
				at, escaped = append(at, j), append(escaped, odd)
			}
			vb.WriteString(c)
			j += n
		}
		at = append(at, len(s))
		view := vb.String()
		n := sanitize.EscapeLen(view, 0)
		if n == 0 {
			c, k := controlRef(s, i)
			if k == 0 {
				c, k = s[i:i+1], 1
			}
			rb.WriteString(c)
			sb.WriteString(s[i : i+k])
			i += k
			continue
		}
		if k := sanitize.StringIntro(view, 0); k > 0 {
			// A terminator may be empty: the start of another sequence.
			for t := k; t <= n && t < len(view); t++ {
				if sanitize.TermLen(view, t) >= 0 {
					cut = cut || escaped[t] && strings.Contains(view[k:t], "\n")
					break
				}
			}
		}
		rb.WriteString(view[:n])
		sb.WriteString("␛")
		i = at[n]
	}
	return rb.String(), sb.String(), cut
}

// screen is s as Body draws it, on lines too wide to wrap a probe.
func screen(s string, markdown bool) string {
	return linesText(Body(Message{Text: s, Markdown: markdown}, Options{Width: 60000}))
}

// TestCodeSpanLineBreakAfterOpenEscape: a control string with no
// terminator ends at the line end, inside a code span too, where the line
// end is drawn as a space (CommonMark 6.1): the code after it is drawn, as
// plain text draws it (docs/briefs/fix-markdown-hides-nothing.md, F1).
func TestCodeSpanLineBreakAfterOpenEscape(t *testing.T) {
	for _, tc := range []struct{ md, want, view string }{
		{"`a \x1b]0;t\n@bob b` c", "▏ `a ␛ @bob b` c\n", "▏ `a ⟨ESC⟩]0;t @bob b` c\n"},
		{"`a &#27;]0;t\n@bob b` c", "▏ `a ␛ @bob b` c\n", "▏ `a ⟨ESC⟩]0;t @bob b` c\n"},
		{"`a \u009dt\nb \u0090u\nc`", "▏ `a ␛ b ␛ c`\n", ""},
		{"[`a \x1b]0;t\nb`](https://e.example/)", "▏ `a ␛ b` <https://e.example/>\n", ""},
		// A sequence that ends past the line end takes it in, as before.
		{"`a \x1b]0;t\nu\x07 b`", "▏ `a ␛ b`\n", ""},
	} {
		if got := linesText(mdLines(tc.md, false)); got != tc.want {
			t.Errorf("%q: drew %q, want %q", tc.md, got, tc.want)
		}
		if got := linesText(mdLines(tc.md, true)); tc.view != "" && got != tc.view {
			t.Errorf("%q with placeholders: drew %q, want %q", tc.md, got, tc.view)
		}
	}
}

// TestCodeSpanLineBreakUnchanged: ending an open sequence at the line end
// of a code span keeps what else the span draws (brief F1, F2): a combining mark that
// starts a line of code joins that space, a terminated string or one whose
// line end it takes in draws as before, and a string cut at a line end by
// an escaped reference ends there too.
func TestCodeSpanLineBreakUnchanged(t *testing.T) {
	for _, tc := range []struct{ md, want string }{
		{"`a\n\u0301b`", "▏ `a \u0301b`\n"},
		{"`a \x1b]0;t\n\u0301b`", "▏ `a ␛ \u0301b`\n"},
		{"`a \x1b]0;t\x07\n\u0301b`", "▏ `a ␛ \u0301b`\n"},
		{"`a \x1b]0;t\nu\x07\n\u0301b`", "▏ `a ␛ \u0301b`\n"},
		{"`a \x1b[31m\nb`", "▏ `a ␛ b`\n"},
		{"`a &#27;]0;t\nb \\&#7; c`", "▏ `a ␛ b \\&#7; c`\n"},
		{"> `a \x1b]0;t\n> b`", "▏ │ `a ␛ b`\n"},
	} {
		if got := linesText(mdLines(tc.md, false)); got != tc.want {
			t.Errorf("%q: drew %q, want %q", tc.md, got, tc.want)
		}
	}
}

// TestOpenEscapeHidesNothingAfterIt: each other form of a sequence that is
// open where it ends (a lone ESC, an unfinished nF escape or CSI, a string
// that a lone ESC ends), and a line end or a C1 control written as a
// reference, which code and a URL draw as written, hides nothing after the
// ␛ (docs/DESIGN.md §9.1).
func TestOpenEscapeHidesNothingAfterIt(t *testing.T) {
	for _, tc := range []struct{ md, want string }{
		{"`x \x1b\n$(rm)`", "▏ `x ␛ $(rm)`\n"},
		{"`x &#27;\n-- --force`", "▏ `x ␛ -- --force`\n"},
		{"`x \x1b(\n@bob y`", "▏ `x ␛ @bob y`\n"},
		{"`a \x1b]0;t \x1b\nb c`", "▏ `a ␛␛ b c`\n"},
		{"[`a \x1b\n@bob`](https://e.example/)", "▏ `a ␛ @bob` <https://e.example/>\n"},
		{"`a &#27;]0;t&#10;@bob b`", "▏ `a ␛&#10;@bob b`\n"},
		{"`a &#27;]0;t&#x0a;\n@bob b`", "▏ `a ␛&#x0a; @bob b`\n"},
		{"`a &#27;(&#10;@bob b`", "▏ `a ␛&#10;@bob b`\n"},
		{"`a &#27;[1&#x85;@bob b`", "▏ `a ␛&#x85;@bob b`\n"},
		{"```\na &#27;]0;t&#10;@bob b\n```", "▏ ```\n▏ a ␛&#10;@bob b\n▏ ```\n"},
		{"https://e.example/\x1b]0;t&#10;@bob b", "▏ https://e.example/␛&#10;@bob b\n"},
		{"a &#27;]0;t&#10;@bob b", "▏ a ␛\n▏ @bob b\n"},
		// A fence's info line is drawn by sanitize.Line, which leaves no ␛.
		{"```go \x1b]0;t\ncode\n```", "▏ ```go \n▏ code\n▏ ```\n"},
		{"```go &#27;]0;t&#10;x\ncode\n```", "▏ ```go &#10;x\n▏ code\n▏ ```\n"},
		// Closed ones, and one that takes the line end in, draw as before.
		{"`x \x1b(B\nb`", "▏ `x ␛ b`\n"},
		{"`x \x1b[1\nmb`", "▏ `x ␛b`\n"},
	} {
		if got := linesText(mdLines(tc.md, false)); got != tc.want {
			t.Errorf("%q: drew %q, want %q", tc.md, got, tc.want)
		}
	}
}

// TestOpenEscapeInDestination: a destination that ends in an open sequence
// is read by sanitize.URL with the sequence's own bytes, as main has it, so
// one with an ESC is text and not openable, and one with a C1 introducer
// opens the URL that is drawn, its bytes percent-encoded
// (docs/DESIGN.md §9.1, §9.3).
func TestOpenEscapeInDestination(t *testing.T) {
	for _, tc := range []struct {
		md, want, view string
		open           bool
	}{
		{"[r]\n\n[r]: https://x.example/\x1b]0;t", "r <https://x.example/>", "r <https://x.example/⟨ESC⟩]0;t>", false},
		{"[r]\n\n[r]: https://x.example/&#27;]0;t", "r <https://x.example/>", "r <https://x.example/⟨ESC⟩]0;t>", false},
		{"[r]\n\n[r]: https://x.example/\x1b", "r <https://x.example/>", "r <https://x.example/⟨ESC⟩>", false},
		{"[r](<https://x.example/&#27;&#10;>)", "r <https://x.example/ >", "r <https://x.example/⟨ESC⟩ >", false},
		{"[r](https://x.example/&#27;[1&#x85;y)", "r <https://x.example/y>", "r <https://x.example/⟨ESC⟩[1⟨U+0085⟩y>", false},
		{"![r](https://x.example/&#27;&#10;y)", "[image: r] <https://x.example/ y>", "[image: r] <https://x.example/⟨ESC⟩ y>", false},
		{"[r]\n\n[r]: https://x.example/\u009dt", "r <https://x.example/%C2%9Dt>", "r <https://x.example/%C2%9Dt>", true},
		{"[r](https://x.example/\u009b1é)", "r <https://x.example/%C2%9B1%C3%A9>", "r <https://x.example/%C2%9B1%C3%A9>", true},
	} {
		for _, ph := range []bool{false, true} {
			want := tc.want
			if ph {
				want = tc.view
			}
			got := mdLines(tc.md, ph)
			if linesText(got) != "▏ "+want+"\n" || hasAttr(got, attrURL) != tc.open {
				t.Errorf("%q, placeholders %v: drew %q, openable %v; want %q, %v", tc.md, ph, linesText(got), hasAttr(got, attrURL), want, tc.open)
			}
		}
	}
}

// TestURLAfterEscape: a URL after an escape sequence, open or whole, is
// drawn as any bare URL in text: a look-alike host (a Cyrillic а) as
// punycode, though linkify takes a URL that runs into the sequence and all
// that follows it as one (docs/DESIGN.md §9.1, §9.3). The URL that runs
// into the sequence is no URL, as before.
func TestURLAfterEscape(t *testing.T) {
	wide := func(s string, markdown, ph bool) []Line {
		return Body(Message{Text: s, Markdown: markdown}, Options{Width: 200, Placeholders: ph})
	}
	const evil, safe = "https://ex\u0430mple.com/", "https://xn--exmple-4nf.com/"
	for _, tc := range []struct{ in, pane, view string }{
		// Markdown: `&#10;` in a URL is drawn as written.
		{"https://e.example/\x1b]0;t&#10;" + evil + " b", "https://e.example/␛&#10;" + safe + " b", "https://e.example/⟨ESC⟩]0;t&#10;" + safe + " b"},
		{"https://e.example/&#27;]0;t&#10;" + evil + " b", "https://e.example/␛&#10;" + safe + " b", "https://e.example/⟨ESC⟩]0;t&#10;" + safe + " b"},
		{"https://e.example/&#27;&#10;" + evil + " b", "https://e.example/␛&#10;" + safe + " b", "https://e.example/⟨ESC⟩&#10;" + safe + " b"},
		{"https://e.example/&#27;[1&#x85;" + evil + " b", "https://e.example/␛&#x85;" + safe + " b", "https://e.example/⟨ESC⟩[1&#x85;" + safe + " b"},
		{"https://e.example/&#27;(&#10;" + evil + " b", "https://e.example/␛&#10;" + safe + " b", "https://e.example/⟨ESC⟩(&#10;" + safe + " b"},
		// Several in one match: each URL that runs into the next is none.
		{"https://e.example/&#27;&#10;" + safe + "&#27;&#10;" + evil + " b", "https://e.example/␛&#10;" + safe + "␛&#10;" + safe + " b", ""},
		// Punctuation at its end is no part of it.
		{"https://e.example/&#27;&#10;" + evil + ". b", "https://e.example/␛&#10;" + safe + ". b", ""},
		// www. as GFM has it: after ( it starts a URL, after ; it is text.
		{"https://e.example/&#27;&#10;(www.ex\u0430mple.com b", "https://e.example/␛&#10;(http://www.xn--exmple-4nf.com b", ""},
		{"www.e.example/&#27;&#10;" + evil + " b", "www.e.example/␛&#10;" + safe + " b", "www.e.example/⟨ESC⟩&#10;" + safe + " b"},
		{"<https://e.example/&#27;]0;t&#10;" + evil + "> b", "<https://e.example/␛&#10;" + safe + "> b", "<https://e.example/⟨ESC⟩]0;t&#10;" + safe + "> b"},
		{"[&#27;[1m" + evil + "](https://e.example/)", "␛" + safe + " <https://e.example/>", "⟨ESC⟩[1m" + safe + " <https://e.example/>"},
		// A whole sequence, also when its last byte is a letter.
		{"https://e.example/\x1b]0;t\x07" + evil + " b", "https://e.example/␛" + safe + " b", "https://e.example/⟨ESC⟩]0;t⟨U+0007⟩" + safe + " b"},
		{"https://e.example/\x1b[31m" + evil + " b", "https://e.example/␛" + safe + " b", "https://e.example/⟨ESC⟩[31m" + safe + " b"},
		{"\x1b[31m" + evil + " b", "␛" + safe + " b", "⟨ESC⟩[31m" + safe + " b"},
	} {
		if got := linesText(wide(tc.in, true, false)); got != "▏ "+tc.pane+"\n" || strings.Contains(got, "\u0430") {
			t.Errorf("%q: drew %q, want %q", tc.in, got, tc.pane)
		}
		if got := linesText(wide(tc.in, true, true)); tc.view != "" && got != "▏ "+tc.view+"\n" || strings.Contains(got, "\u0430") {
			t.Errorf("%q with placeholders: drew %q, want %q", tc.in, got, tc.view)
		}
	}
	// It is openable but right after a byte of a sequence that \b takes for
	// a word's (TestMarkdownEscapeURLs).
	for in, open := range map[string]bool{
		"https://e.example/&#27;]0;t&#10;https://f.example/ b": true,
		"see \x1b]0;t\x07https://f.example/ b":                 true,
		"see \x1b[31mhttps://f.example/ b":                     false,
	} {
		for _, ph := range []bool{false, true} {
			if got := wide(in, true, ph); hasAttr(got, attrURL) != open {
				t.Errorf("%q, placeholders %v: openable %v, want %v", in, ph, !open, open)
			}
		}
	}
	// The same text as plain text, where a raw \n ends an open sequence.
	for _, tc := range []struct{ in, pane, view string }{
		{"https://e.example/\x1b]0;t\n" + evil + " b", "▏ https://e.example/␛\n▏ " + safe + " b\n", "▏ https://e.example/⟨ESC⟩]0;t\n▏ " + safe + " b\n"},
		{"https://e.example/\x1b]0;t\x07" + evil + " b", "▏ https://e.example/␛" + safe + " b\n", "▏ https://e.example/⟨ESC⟩]0;t⟨U+0007⟩" + safe + " b\n"},
		{"https://e.example/\x1b[31m" + evil + " b", "▏ https://e.example/␛" + safe + " b\n", "▏ https://e.example/⟨ESC⟩[31m" + safe + " b\n"},
		{"\x1b[31m" + evil + "\x1b[m " + evil, "▏ ␛" + evil + "␛ " + safe + "\n", ""}, // the first runs into a sequence
	} {
		for _, ph := range []bool{false, true} {
			want := tc.pane
			if ph {
				want = tc.view
			}
			got := linesText(wide(tc.in, false, ph))
			if want != "" && got != want {
				t.Errorf("plain %q, placeholders %v: drew %q, want %q", tc.in, ph, got, want)
			}
		}
	}
}

// TestCodeSpanLineBreakInReplyQuote: a reply's quote of a code span with an
// open control string shows the code after it (brief F1).
func TestCodeSpanLineBreakInReplyQuote(t *testing.T) {
	r := Reply{Author: sanitize.Ident("x"), Text: "`a &#27;]0;t\nb` c", Markdown: true}
	if got, want := ReplyFirstLine(r, Options{Width: 80}), "`a ␛ b` c"; got != want {
		t.Errorf("ReplyFirstLine = %q, want %q", got, want)
	}
	got := linesText(Body(Message{Text: "ok", Reply: &r}, Options{Width: 80}))
	if !strings.Contains(got, "`a ␛ b` c") {
		t.Errorf("Body drew %q", got)
	}
}

// TestCodeSpanLineBreakInLinkLabel: a mention right after a link whose
// label ends with such a code span is read with the character drawn before
// it (brief F1; M3.3a3 B2): the URL alone, ending in a percent-encoded
// digit, when the label is the URL; our `>` or closing tick otherwise.
func TestCodeSpanLineBreakInLinkLabel(t *testing.T) {
	for _, tc := range []struct {
		md, drawn string
		want      []string
	}{
		{
			"[https://e.example/`a \x1b]0;t\nb`](<https://e.example/`a ␛ b`>)@bob",
			"▏ https://e.example/%60a%20%E2%90%9B%20b%60@bob", nil,
		},
		{"[`a \x1b]0;t\nb`](https://e.example/)@bob", "▏ `a ␛ b` <https://e.example/>@bob", []string{"@bob"}},
		{"[`a \x1b]0;t\nb`]()@bob", "▏ `a ␛ b`@bob", []string{"@bob"}},
		// Markdown trims a line end at both ends of the code.
		{
			"[https://e.example/`\na \x1b]0;t\n`](<https://e.example/`a ␛`>)@bob",
			"▏ https://e.example/%60a%20%E2%90%9B%60@bob", nil,
		},
	} {
		m := Message{Text: tc.md, Markdown: true, Mentions: plain("bob")}
		if got := Body(m, Options{Width: 80})[0].Text(); got != tc.drawn {
			t.Errorf("%q: drew %q, want %q", tc.md, got, tc.drawn)
		}
		styledAs(t, m, attrMention, tc.want...)
	}
}

// TestMentionAfterLinkLabelOverTwoLines: a link whose label is its URL but
// for a line break is drawn as the label, then `<url>`, so the mention
// after it follows our `>` and is styled (M3.3a3 B2).
func TestMentionAfterLinkLabelOverTwoLines(t *testing.T) {
	for _, md := range []string{
		"[https://e.\nexample/x](https://e.example/x)@bob",
		"[https://e.\\\nexample/x](https://e.example/x)@bob",
	} {
		m := Message{Text: md, Markdown: true, Mentions: plain("bob")}
		if got, want := linesText(Body(m, Options{Width: 80})), "▏ https://e.\n▏ example/x <https://e.example/x>@bob\n"; got != want {
			t.Errorf("%q: drew %q, want %q", md, got, want)
		}
		styledAs(t, m, attrMention, "@bob")
	}
}

// TestMarkdownOwnHiddenText pins the text that markdown's own syntax
// leaves undrawn (docs/DESIGN.md §9.3), which FuzzMarkdownHidesNothing
// leaves out: a link's or image's title, a link reference definition, and
// a table row's cells past the header's (GFM); and our own cut of a code
// fence's info line (sanitize.MaxLineWidth cells).
func TestMarkdownOwnHiddenText(t *testing.T) {
	for _, s := range []string{
		`[a](https://e.example/ "` + probe + `")`,
		`![a](https://e.example/ "` + probe + `")`,
		"a\n\n[" + probe + "]: https://e.example/",
		"| a |\n|---|\n| b | " + probe + " |",
		"```" + strings.Repeat("x", sanitize.MaxLineWidth) + " " + probe + "\ncode\n```",
	} {
		if got := screen(s, true); strings.Contains(got, probeID) {
			t.Errorf("%q: drew %q", s, got)
		}
	}
}

// FuzzMarkdownHidesNothing: markdown hides nothing that plain text shows,
// and shows nothing that plain text hides
// (docs/briefs/fix-markdown-hides-nothing.md, F4). The mention probe goes
// into a text at pos; the text's raw form drawn as plain text says whether
// an escape sequence hides it.
// Markdown must agree, but for the accepted differences: rawForm's cut;
// what markdown's own syntax leaves undrawn (TestMarkdownOwnHiddenText),
// which stays undrawn with each sequence a plain ␛; and a code fence's info
// line past 512 cells (sanitize.MaxLineWidth), which the pane cuts and the
// `v` view draws whole (the same test pins the cut; no seed is that long).
// It does not see a string that runs past a \r written as a reference
// (docs/BACKLOG.md, "A carriage return reference does not end an open
// escape"): rawForm reads the sequence as escapeSpans does. Text that is
// drawn as written, having too many table cells, is left out.
func FuzzMarkdownHidesNothing(f *testing.F) {
	for _, s := range []string{
		"x &#27;]0;&#7; y", "x \x1b]0;\x07 y", "&#x9d;title\nmore \\&#7; end &#x9d;\\&#7; *a*",
		"&#27;[\\&#27;]0;*b*&#7;", "a **b** `c` [d](https://e.example/ \"t\") <https://f.example/>",
		"> q\n\n- a\n- b\n\n1. c\n\n| a | b |\n|---|---|\n| 1 | 2 | 3 |", "```go x\ncode\n```\n\n# h\n\n[r]: https://x.example/ 'title'\n\n[r]",
		"![alt](https://i.example/a.png \"t\")", "x\x1b]0;\n\n# h\x07 y", "`&#27;[1m` ~~s~~ \\&#27;]0;", "&amp; &NewLine; &Tab; &#0; \\\\&#27;[1m",
		"[a](https://x.example/&#27;[1m \"t\") [b&#x9d;\nc]: \\&#7; <https://x.example/&#27;]0;>&#7;", "&#x9d;a\n&#x9d;b\nc &#x9b;\\&#27;]0;x", "| a&#27;[ | b\x1bP |\n|---|---|\n| \\&#7; | \\\\&#x9c; |", "```\n&#27;]0;\n```\nh&#7;", "&#x9d;\\&#10;\n\\&#7;", "\r\x1b]0;\r\n&#13;&#10;&#7;",
		// Found while the test was written: a code span's line break after an
		// open string, a lone \r as a line end, a reference in a destination.
		"`x \x1b\nb`", "`x &#27;(\nb`", "`a \x1b]0;t \x1b\nb c`", "`a &#27;]0;t&#10;b`", "`a &#27;]0;t&#x0a;\nb`",
		"```\na &#27;]0;t&#10;b\n```", "https://e.example/\x1b]0;t&#10;b", "`a &#27;[1&#x85;b`",
		"`0&#27;X00000\n`", "&#X90;000000\r0000000\\&#7;", "[](00000000000&#09;0000000000 \"0\")0",
	} {
		for p := 0; p <= len(s); p++ {
			f.Add(s, uint16(p))
		}
	}
	f.Fuzz(func(t *testing.T, s string, pos uint16) {
		p := int(pos)
		if p > len(s) || len(s) > 2000 || !utf8.ValidString(s[:p]) || !utf8.ValidString(s[p:]) || strings.Contains(s, probeID) {
			return
		}
		s = s[:p] + probe + s[p:]
		if !parseAsMarkdown(normalizeEOL(s), true) {
			return
		}
		raw, shown, cut := rawForm(normalizeEOL(s))
		if cut {
			return
		}
		plain, md, open := screen(raw, false), screen(s, true), screen(shown, true)
		if strings.Contains(md, probeID) && !strings.Contains(plain, probeID) {
			t.Errorf("markdown shows what plain text hides: %q\nmarkdown %q\nplain    %q", s, md, plain)
		}
		// The ID alone too: a URL's host is drawn without the @ before it.
		for _, p := range []string{probe, probeID} {
			if strings.Contains(plain, p) && !strings.Contains(md, p) && strings.Contains(open, p) {
				t.Errorf("markdown hides what plain text shows: %q\nmarkdown %q\nplain    %q", s, md, plain)
				break
			}
		}
	})
}
