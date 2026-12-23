package render

import (
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// CopyText, what `y` copies (slice M3.10a1, docs/briefs/M3.10a1.md, B1 to
// B5).

// copyMd is CopyText of markdown s.
func copyMd(s string, ascii bool) string {
	return CopyText(Message{Text: s, Markdown: true}, Options{ASCII: ascii})
}

type copyCase struct {
	name, in, want string
}

func runCopyCases(t *testing.T, markdown, ascii bool, cases []copyCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := CopyText(Message{Text: c.in, Markdown: markdown}, Options{ASCII: ascii})
			if got != c.want {
				t.Errorf("CopyText(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// C5: what the pane does not draw is not copied.
func TestCopyNotDrawn(t *testing.T) {
	runCopyCases(t, true, false, []copyCase{
		{"definition", "see [it][r]\n\n[r]: https://e.example/ \"secret title\"", "see it <https://e.example/>"},
		{"title", `[it](https://e.example/ "secret title")`, "it <https://e.example/>"},
		{"escape", "a\x1b]52;c;c2VjcmV0\x07b", "ab"},
		{"escape in code", "`a\x1b]0;secret\x07b`", "ab"},
		{"reference escape", "a&#27;]0;secret&#7;b", "ab"},
		{"bidi", "a\u202eb", "ab"},
		{"only an escape", "\x1b[2J", ""},
		{"written symbol kept", "␛ is ␛", "␛ is ␛"},
		{"written and removed", "␛\x1b[1m ⑀ `␛\x1b[1m`", "␛ ⑀ ␛"},
		{"written as a reference", "&#x241B; a &#9243;", "␛ a ␛"},
		{"another symbol as a reference", "a &#x2440; b", "a ⑀ b"},
		{"written in a URL's path", "https://e.example/␛", "https://e.example/%E2%90%9B"},
		{"written in a URL's query", "<https://e.example/?q=␛>", "https://e.example/?q=%E2%90%9B"},
		{"written in a URL's host", "http://a␛b.example/ x", "http://xn--ab-llw.example/ x"},
		{"written in a link's URL", "[x](https://e.example/␛)", "x <https://e.example/%E2%90%9B>"},
		{"written before a mark", "a ␛\u0301x", "a ␛◌\u0301x"},
		{"removed before a mark", "a\x1b[1m\u0301x", "a◌\u0301x"},
		{"removed character in a cluster", "e\u202e\u0301\x1b[1mx", "e\u0301x"},
	})
	runCopyCases(t, false, false, []copyCase{
		{"plain escape", "a\x1b]0;secret\x07b\x1b[1m", "ab"},
		{"plain written symbol", "␛ \x1b[1mhttp://a␛b.example/␛", "␛ http://xn--ab-llw.example/%E2%90%9B"},
		{"plain only a definition", "[r]: https://e.example/", "[r]: https://e.example/"},
	})
}

// C6 (B3): no fence lines, no language, no backticks of a span; those the
// text draws as text stay.
func TestCopyCode(t *testing.T) {
	runCopyCases(t, true, false, []copyCase{
		{"fence", "```sh\nmake check\n```", "make check"},
		{"tilde fence", "~~~\n$ rm -r x\n~~~", "$ rm -r x"},
		{"span", "run `make` now", "run make now"},
		{"span of ticks", "`` a ` b ``", "a ` b"},
		{"written ticks", "\\`not code\\`", "`not code`"},
		{"ticks inside a fence", "````\n```\nx\n```\n````", "```\nx\n```"},
		{"fence in a list", "- ```\n  a\n  b\n  ```", "• a\n  b"},
		{"empty first line in a list", "- ```\n\n  b\n  ```", "•\n  b"},
		{"empty fence in a list", "- ```\n  ```", "•"},
		{"empty fence", "```\n```", ""},
		{"fence in a quote", "> ```\n> x\n> ```", "│ x"},
		{"between paragraphs", "a\n\n```\nb\n```\n\nc", "a\n\nb\n\nc"},
		{"indented code keeps its indent", "a\n\n    b", "a\n\n    b"},
		{"span as a link's label", "[`http://a.example`](http://a.example)", "http://a.example <http://a.example>"},
	})
	runCopyCases(t, false, false, []copyCase{
		{"plain text keeps them", "```\n`a`\n```", "```\n`a`\n```"},
	})
}

// C26 (B3, B5): a ␛ of a removed escape, or a code span's backticks, that
// the joined text's URL would run across is copied as drawn, so that a
// look-alike host the pane draws broken is not copied whole; any other is
// left out.
func TestCopyKeepsMarksInURL(t *testing.T) {
	const esc = "\x1b[m"
	both := []copyCase{
		{"escape in the host", "https://b" + esc + "\u0430nk.example/login", "https://b␛\u0430nk.example/login"},
		{"escape in a plain host", "https://ba" + esc + "nk.example/", "https://ba␛nk.example/"},
		{"escape in the path", "https://bank.example/a" + esc + "b", "https://bank.example/a␛b"},
		{"escape in the scheme", "htt" + esc + "ps://bank.example/", "htt␛ps://bank.example/"},
		{"escape in www", "ww" + esc + "w.b\u0430nk.example", "ww␛w.b\u0430nk.example"},
		{"www after _", "_www.b" + esc + "\u0430nk.example/x", "_www.b␛\u0430nk.example/x"},
		{"escape between _ and www", "_" + esc + "www.bank.example/x", "_www.bank.example/x"},
		{"escape after the slashes", "ftp://" + esc + "bank.example", "ftp://␛bank.example"},
		{"upper-case scheme", "HTTPS://b" + esc + "\u0430nk.example/", "HTTPS://b␛\u0430nk.example/"},
		{"scheme after a letter", "xhttps://b" + esc + "\u0430nk.example/", "xhttps://b␛\u0430nk.example/"},
		{"escape at each end of the text's URL", "a " + esc + "https://bank.example/" + esc + " b", "a https://bank.example/ b"},
		{"escape before a sentence's end", "see https://bank.example/" + esc + ".", "see https://bank.example/."},
		{"several in one URL", "https://b" + esc + "a" + esc + esc + "nk.example/ x" + esc + "y", "https://b␛a␛␛nk.example/ xy"},
		{"one in each of two URLs", "https://a" + esc + "b.example/ https://c" + esc + "d.example/", "https://a␛b.example/ https://c␛d.example/"},
		{"mention", "@bob" + esc + "by", "@bobby"},
		{"other text", "a" + esc + "b.example c" + esc + "d", "ab.example cd"},
		{"another line's URL", "https://bank.example/\na" + esc + "b", "https://bank.example/\nab"},
		// The text's own ␛ and backtick are text, kept as ever.
		{"written symbol", "␛https://b" + esc + "ank.example/", "␛https://b␛ank.example/"},
	}
	runCopyCases(t, false, false, both)
	runCopyCases(t, true, false, append(both, []copyCase{
		{"span ends the host", "https://b`\u0430nk.example/`", "https://b`\u0430nk.example/`"},
		{"span after a whole URL", "https://good.example`.evil.example/`", "https://good.example`.evil.example/`"},
		{"span starts the host", "`https://b`\u0430nk.example/", "`https://b`\u0430nk.example/"},
		{"span in the path", "https://bank.example/`a`/b", "https://bank.example/`a`/b"},
		{"span in the scheme", "ht`tps`://bank.example/", "ht`tps`://bank.example/"},
		{"span in www after _", "_WWW.b`\u0430`nk.example/", "_WWW.b`\u0430`nk.example/"},
		{"span starts in www after _", "_ww`w.b\u0430nk.example/x`", "_ww`w.b\u0430nk.example/x`"},
		{"span after _ holds a whole www URL", "_`www.bank.example/x`", "_www.bank.example/x"},
		{"span holds a whole URL", "(see `https://bank.example/`), `x`", "(see https://bank.example/), x"},
		{"span of a URL and more", "`curl https://bank.example/`", "curl https://bank.example/"},
		{"span beside a URL", "`a` https://bank.example/ `b`", "a https://bank.example/ b"},
		{"tick and escape", "https://b`\u0430" + esc + "nk`.example/", "https://b`\u0430␛nk`.example/"},
		{"escape in a span", "`https://b" + esc + "\u0430nk.example/`", "https://b␛\u0430nk.example/"},
		{"escape beside a tick", "https://b`" + esc + "\u0430nk.example/`", "https://b`␛\u0430nk.example/`"},
		{"bold in a URL", "x **https://b" + esc + "\u0430nk.example/**", "x https://b␛\u0430nk.example/"},
		{"a link's label", "[https://b" + esc + "\u0430nk.example/](https://e.example/)", "https://b␛\u0430nk.example/ <https://e.example/>"},
		// A tick kept for its partner starts a word, and so a URL.
		{"a kept tick makes a URL", "x`www.b" + esc + "ank.example https://q`r", "x`www.b␛ank.example https://q`r"},
	}...))
}

// C10, C26: many marks in one long URL cost work and bytes in proportion.
func TestCopyManyMarksInURL(t *testing.T) {
	const n = 20_000
	in := "https://a" + strings.Repeat("\x1b[mb", n)
	if got, want := CopyText(Message{Text: in}, Options{}), "https://a"+strings.Repeat("␛b", n); got != want {
		t.Errorf("%d bytes, want %d", len(got), len(want))
	}
	in = "https://a" + strings.Repeat("`b`c", 1000)
	if got := copyMd(in, false); got != in {
		t.Errorf("%d bytes, want %d", len(got), len(in))
	}
}

// C7 (B3): the other marks are copied as drawn.
func TestCopyMarks(t *testing.T) {
	const in = "# Head\n\n- one\n- two\n  1. in\n\n3. three\n\n> said\n\n~~no~~ <https://e.example/a> ![cat](https://e.example/c.png)\n\n[bank](https://bank.example@evil.example/)"
	for _, c := range []struct {
		ascii         bool
		bullet, quote string
	}{
		{false, "• ", "│ "},
		{true, "* ", "> "},
	} {
		want := "# Head\n\n" + c.bullet + "one\n" + c.bullet + "two\n  1. in\n\n3. three\n\n" + c.quote + "said\n\n" +
			"~~no~~ https://e.example/a [image: cat] <https://e.example/c.png>\n\n" +
			"bank <https://bank.example@evil.example/> [suspicious link]"
		if got := copyMd(in, c.ascii); got != want {
			t.Errorf("ascii %v:\n%q, want\n%q", c.ascii, got, want)
		}
	}
}

// C8 (B4): one line per row, the separator between cells, no padding, no
// rule under the header.
func TestCopyTable(t *testing.T) {
	const in = "| name | n |\n|---|--:|\n| a very long cell indeed | 1 |\n| b | |"
	for ascii, want := range map[bool]string{
		false: "name │ n\na very long cell indeed │ 1\nb",
		true:  "name | n\na very long cell indeed | 1\nb",
	} {
		if got := copyMd(in, ascii); got != want {
			t.Errorf("ascii %v: %q, want %q", ascii, got, want)
		}
	}
	if got, want := copyMd("- | a | b |\n  |---|---|\n  | 1 | 2 |", false), "• a │ b\n  1 │ 2"; got != want {
		t.Errorf("in a list: %q, want %q", got, want)
	}
}

// C9 (B5): a mention, tabs, a thematic break, the blank lines and spaces at
// the ends.
func TestCopyAsDrawn(t *testing.T) {
	m := Message{Text: "hi @bob and @&ops", Markdown: true, Mentions: &Mentions{
		IDs:   []string{"bob"},
		Info:  func(string) MentionInfo { return MentionInfo{Alike: true, Name: sanitize.Ident("Bob")} },
		Alike: func(string) bool { return true },
	}}
	if got := CopyText(m, Options{}); got != "hi @bob and @&ops" {
		t.Errorf("mention: %q", got)
	}
	runCopyCases(t, true, false, []copyCase{
		{"tab in code", "```\na\tb\n\tc\n```", "a   b\n    c"},
		{"break", "a\n\n***\n\nb", "a\n\n───\n\nb"},
		{"break in a quote", "> ---", "│ ───"},
		{"spaces at ends", "a   \nb  ", "a\nb"},
		{"trailing blank code lines", "```\n\n\nx  \n\n\n```", "x"},
		{"inner blank lines", "```\nx\n\n\ny\n```", "x\n\n\ny"},
	})
	runCopyCases(t, true, true, []copyCase{{"ascii break", "---", "---"}})
	runCopyCases(t, false, false, []copyCase{
		{"plain", "\n\n  a\tb  \n\nc  \n\n", "  a b\n\nc"},
		{"crlf", "a\r\nb\rc", "a\nb\nc"},
	})
}

// C4 (B2): a long paragraph is one line, whatever the width.
func TestCopyNotWrapped(t *testing.T) {
	long := strings.Repeat("word ", 200) + "end"
	for _, md := range []bool{true, false} {
		for _, w := range []int{0, 30, 200} {
			if got := CopyText(Message{Text: long, Markdown: md}, Options{Width: w}); got != long {
				t.Errorf("markdown %v width %d: %d lines, %d bytes", md, w, strings.Count(got, "\n")+1, len(got))
			}
		}
	}
}

// C10: the copy stays in proportion to the text: a table is never padded to
// its widest cell and a thematic break never drawn to a width.
func TestCopySizeBounded(t *testing.T) {
	rows := strings.Repeat("|a|\n", 1000)
	for _, c := range []struct{ name, in string }{
		{"wide cell, many rows", "|h|\n|-|\n|" + strings.Repeat("w", 3000) + "|\n" + rows},
		{"wide cell, many rows, over the markdown limit", "|h|\n|-|\n|" + strings.Repeat("w", 100_000) + "|\n" + strings.Repeat(rows, 10)},
		{"many columns", strings.Repeat("|x", 100) + "|\n" + strings.Repeat("|-", 100) + "|\n" + strings.Repeat("|a|\n", 100)},
		{"breaks", strings.Repeat("***\n", 2000)},
		{"deep quote", strings.Repeat(">", 16) + " a\n" + strings.Repeat("a\n", 3000)},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := copyMd(c.in, false)
			if len(got) > 40*len(c.in) {
				t.Errorf("%d bytes from %d", len(got), len(c.in))
			}
			if strings.HasPrefix(c.name, "wide") && len(got) > 2*len(c.in) {
				t.Errorf("padded: %d bytes from %d", len(got), len(c.in))
			}
		})
	}
}

// bidiControl reports the bidi overrides and isolates (§3.5.2, §5.4).
func bidiControl(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }

// C11 (S-M10, S-M11, B2): no control character but \n, no bidi control, no
// other line end, the same text at every width, and no blank line or space
// at an end, so the number of lines the question says is the number pasted.
func FuzzCopyText(f *testing.F) {
	for _, c := range goldenCases {
		f.Add(c.msg.Text, true)
		f.Add(c.msg.Text, false)
	}
	for _, s := range []string{
		"a\u2028b\u2029c\u0085d\ve\ff", "```\n\x1b]52;c;eA==\x07\n```", "&#13;&#10;&#x2028;&#x202e;x",
		"| a\t| b |\n|--|--|\n| `\u0600` | \u0600`x`\u0600 |", "- ```\n\n  x\n  ```", "> - ***\n\n\t@bob  \n\n",
		"␛ &#x241B; http://a␛b.example/␛ \x1b[1m\u0301 e\u202e\u0301\x1b]0;x*y*\u0301", "[\x1b[1m␛](http://e.example/\x1b[1m␛)",
		"https://b\x1b[m\u0430nk.example/ x", "https://b`\u0430nk.example/`", "x`www.b\x1b[mank.example https://q`r",
		"_\x1b[mwww.b\x1b[mank.example/ _`www.a.example`",
		"https://a/)(https://b/(x\x1b[m) ht`tp`s://c`\x1b[m`",
	} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, md bool) {
		m := Message{Text: s, Markdown: md}
		got := CopyText(m, Options{Width: 30})
		if again := CopyText(m, Options{Width: 200, NoColor: true}); again != got {
			t.Fatalf("width: %q and %q", got, again)
		}
		for _, r := range got {
			if r != '\n' && (unicode.IsControl(r) || bidiControl(r) || r == 0x2028 || r == 0x2029) {
				t.Fatalf("%q in the copy %q of %q", strconv.QuoteRune(r), got, s)
			}
		}
		// Marking the ␛ of removed escapes changes nothing that is drawn.
		o := Options{Width: noWrap}
		drawn := linesText(bodyText(s, md, o, nil))
		o.markEsc = true
		if marked := linesText(bodyText(s, md, o, nil)); marked != drawn {
			t.Fatalf("marked %q, drawn %q", marked, drawn)
		}
		// C26: no URL of the copy runs across a mark that was left out: with
		// every mark of a line put back, each URL is there whole.
		all := map[string]string{}
		for _, l := range bodyText(s, md, o, nil) {
			with, _ := joinMarks(l.spans, func(int) bool { return true })
			all[strings.TrimRight(copyLine(l.spans), " ")] += with + "\n"
		}
		if got == "" {
			return
		}
		lines := strings.Split(got, "\n")
		for _, l := range lines {
			for _, m := range pasteURLs(l) {
				if u := l[m[0]:m[1]]; !strings.Contains(all[l], u) {
					t.Fatalf("the URL %q of the copy %q is not whole in %q", u, l, all[l])
				}
			}
		}
		if lines[0] == "" || lines[len(lines)-1] == "" {
			t.Fatalf("blank line at an end: %q", got)
		}
		for _, l := range lines {
			if strings.HasSuffix(l, " ") {
				t.Fatalf("space at a line's end: %q", got)
			}
		}
	})
}
