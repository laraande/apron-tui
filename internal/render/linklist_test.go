package render

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// Links, what `o` lists of a message's text (slice M3.10a2,
// docs/briefs/M3.10a2.md).

func linkTexts(m Message) []string {
	var out []string
	for _, l := range Links(m) {
		out = append(out, l.Text().String())
	}
	return out
}

func TestLinksText(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		plain      bool
		want       []string
	}{
		// C1 (B2, B3): in the pane's order, each once; one alone too.
		{name: "the five", text: "[docs](https://a.example/x) ![cat](https://b.example/c.png) <https://c.example/> " +
			"https://d.example/y. www.e.example and https://a.example/x again",
			want: []string{"https://a.example/x", "https://b.example/c.png", "https://c.example/", "https://d.example/y", "http://www.e.example"}},
		{name: "one alone", text: "see https://a.example", want: []string{"https://a.example"}},
		{name: "plain format", text: "[a](https://a.example/x) www.b.example, https://c.example/(1).", plain: true,
			want: []string{"https://a.example/x", "http://www.b.example", "https://c.example/(1)"}},
		{name: "label and destination", text: "[see https://l.example](https://d.example)",
			want: []string{"https://l.example", "https://d.example"}},
		// The label that equals the URL is not drawn.
		{name: "label is the URL", text: "[https://a.example/.](https://a.example/.)", want: []string{"https://a.example/."}},
		{name: "a label inside emphasis", text: "**[x](https://a.example)** ~~[y](https://b.example)~~",
			want: []string{"https://a.example", "https://b.example"}},
		{name: "reference", text: "[x][r]\n\n[r]: https://r.example/", want: []string{"https://r.example/"}},
		{name: "a table", text: "| a | b |\n|---|---|\n| https://a.example | [x](https://b.example) |",
			want: []string{"https://a.example", "https://b.example"}},
		{name: "not web links", text: "[m](mailto:a@b.example) [j](javascript:alert(1)) <ftp://f.example/x>",
			want: []string{"mailto:a@b.example", "javascript:alert(1)", "ftp://f.example/x"}},
		// C2 (B3): not listed.
		{name: "email", text: "a@b.example <c@d.example> me@www.e.example"},
		{name: "unused reference", text: "text\n\n[r]: https://r.example/"},
		{name: "a cell past the header's", text: "| a |\n|---|\n| x | https://past.example |"},
		{name: "empty destination", text: "[x]() ![y]()"},
		{name: "blank destination", text: "[x](< >) ![y](<\u00a0>)"},
		{name: "a www. address in a label", text: "[www.a.example](https://b.example)", want: []string{"https://b.example"}},
		{name: "a fence line", text: "```sh https://x.example/setup\nls\n```"},
		// C3 (B4): code, in place, trailing punctuation trimmed.
		{name: "code", text: "a https://1.example `curl https://2.example/x.` b https://3.example\n\n```\nwget https://4.example/y, now\n```\n\n    www.5.example)\n\n> `https://6.example`",
			want: []string{"https://1.example", "https://2.example/x", "https://3.example", "https://4.example/y", "http://www.5.example", "https://6.example"}},
		{name: "an escape inside code", text: "`https://a.exa\x1b[1mmple/` and\n\n```\nhttps://b.example/\x1b]0;t\x07x\n```"},
		// B4: right after one, it is listed.
		{name: "after an escape", text: "see \x1b[1mhttps://a.example/x and `\x1b[1mhttps://b.example/y`",
			want: []string{"https://a.example/x", "https://b.example/y"}},
		{name: "look-alike host in code", text: "`https://ex\u0430mple.com/`", want: []string{"https://xn--exmple-4nf.com/"}},
		{name: "over the markdown limit", text: strings.Repeat("x ", MaxMarkdownBytes) + "`https://big.example/`",
			want: []string{"https://big.example/"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := linkTexts(Message{Text: tc.text, Markdown: !tc.plain})
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q:\ngot  %q\nwant %q", tc.text, got, tc.want)
			}
		})
	}
}

// C2 (B3) and B2: the reply quote's links and a tombstone's are not listed.
func TestLinksNotListed(t *testing.T) {
	reply := &Reply{Text: "https://quoted.example", Markdown: true}
	if got := linkTexts(Message{Text: "yes", Markdown: true, Reply: reply}); got != nil {
		t.Errorf("reply: %q", got)
	}
	if got := linkTexts(Message{Text: "https://a.example", Deleted: true}); got != nil {
		t.Errorf("deleted: %q", got)
	}
}

// C11 (S-M4, B2, B3): every Text() is free of controls and bidi, one that
// can be opened is printable ASCII on http or https, none is listed twice,
// and each from outside code is drawn in the pane's text.
func FuzzLinks(f *testing.F) {
	for _, s := range []string{
		"[docs](https://a.example/x) ![c](https://b.example) <https://c.example> www.d.example",
		"`https://e.example` ```\nhttps://f.example\n```",
		"[https://a.example)](https://a.example)) [www.b](www.b) [x](mailto:a@b)",
		"| a |\n|---|\n| https://a.example | https://b.example |",
		"https://ex\u0430mple.com/\u202e\x1b[1m https://a@b.example/ [t](<https://x.example/a b>)",
		"**https://a.example**_ ~~www.b.example~~ &#27;[1mhttps://c.example",
		// Closing marks, no-break spaces and pairs at a URL's end.
		"see https://a.example" + strings.Repeat("\uff09", 40) + " https://b.example" + strings.Repeat("\u00a0", 40) + "\u201d",
		"see https://c.example/" + strings.Repeat("\u201cx\u201d", 40) + "\u201d **see www.d.example/&amp;\u201d**",
		"see https://a.example/\u201dx\u201d https://b.example/" + strings.Repeat("\u201d", 40),
	} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, text string, md bool) {
		if len(text) > 2000 {
			return
		}
		m := Message{Text: text, Markdown: md}
		seen := map[string]bool{}
		for _, l := range Links(m) {
			s := l.Text().String()
			if strings.ContainsFunc(s, func(r rune) bool {
				return unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
			}) {
				t.Errorf("%q: unsafe %q", text, s)
			}
			if l.CanOpen() && (!(strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")) ||
				strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || r >= 0x7f })) {
				t.Errorf("%q: openable %q", text, s)
			}
			if seen[s] {
				t.Errorf("%q: %q twice", text, s)
			}
			seen[s] = true
		}
		var drawn []string
		for _, l := range Body(m, Options{Width: 20*len(text) + 100}) {
			drawn = append(drawn, l.Text())
		}
		all := strings.Join(drawn, "\n")
		for _, l := range links(m, true) {
			if !strings.Contains(all, l.Text().String()) {
				t.Errorf("%q (markdown %v): %q is not drawn:\n%s", text, md, l.Text(), all)
			}
		}
	})
}
