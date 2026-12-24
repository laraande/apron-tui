package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// TestURLClosingPunctuation: a closing quote or bracket outside ASCII, or a
// `…`, at the end of a URL in running text is not part of it, after a host and
// after a path, in plain text and in markdown, where linkify finds the URLs
// that follow a space (fix-url-closing-quote, F1 to F4).
func TestURLClosingPunctuation(t *testing.T) {
	const host, path = "https://chat.example", "https://chat.example/a"
	for _, tc := range []struct {
		name, in, url, want string
	}{
		{"curly quotes", "\u201c" + host + "\u201d z", host, ""},
		{"curly quotes, after a space", "\u201csee " + host + "\u201d z", host, ""},
		{"at the end of the text", "\u201csee " + host + "\u201d", host, ""},
		{"single quotes", "\u2018see " + host + "\u2019 z", host, ""},
		{"German quotes", "\u201esee " + host + "\u201c z", host, ""},
		{"German single quotes", "\u201asee " + host + "\u2018 z", host, ""},
		{"angle quotes", "\u00absee " + host + "\u00bb z", host, ""},
		{"angle quotes inward", "\u00bbsee " + host + "\u00ab z", host, ""},
		{"single angle quotes", "\u2039see " + host + "\u203a z", host, ""},
		{"French spaces", "\u00ab\u00a0" + host + "\u00a0\u00bb z", host, ""},
		{"French narrow spaces", "\u00absee " + path + "\u202f\u00bb z", path, ""},
		{"an ellipsis", "see " + host + "\u2026 z", host, ""},
		{"a full-width bracket", "\uff08see " + host + "\uff09 z", host, ""},
		{"a corner bracket", "\u300csee " + host + "/\u300d z", host + "/", ""},
		{"after a slash", "\u201csee " + host + "/\u201d z", host + "/", ""},
		{"after a path", "\u201csee " + path + "\u201d z", path, ""},
		{"after a query", "\u201csee " + path + "?b=c\u201d z", path + "?b=c", ""},
		{"after a fragment", "\u201csee " + path + "#b\u201d z", path + "#b", ""},
		{"after a port", "\u201csee " + host + ":80\u201d z", host + ":80", ""},
		{"ASCII after it", "\u201csee " + host + "\u201d. z", host, ""},
		{"ASCII before it", "\u201csee " + host + ".\u201d z", host, ""},
		{"a semicolon after it", "\u201csee " + host + "\u201d; z", host, ""},
		{"a square bracket after it", "[\u201csee " + host + "\u201d] z", host, ""},
		{"a bracket before it", "\u201c(see " + path + ")\u201d z", path, ""},
		{"two of them", "\u201c\u2018see " + path + "\u2019\u201d z", path, ""},
		{"www.", "\u201csee www.chat.example\u201d z", "http://www.chat.example", "\u201csee http://www.chat.example\u201d z"},
		{"a pair inside, one after", "\u201csee https://en.example/\u201cHeroes\u201d\u201d z", "https://en.example/%E2%80%9CHeroes%E2%80%9D",
			"\u201csee https://en.example/%E2%80%9CHeroes%E2%80%9D\u201d z"},
	} {
		want := tc.want
		if want == "" {
			want = tc.in
		}
		for _, md := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				m := Message{Text: tc.in, Markdown: md}
				drawnIs(t, m, want)
				if got := linkTexts(m); !slices.Equal(got, []string{tc.url}) {
					t.Errorf("markdown %v: listed %q, want %q", md, got, tc.url)
				}
			})
		}
	}
}

// closingPairs are the closing marks of design §9.3 outside ASCII, each with a
// mark that opens it, one row for each pair; the `…` has none.
var closingPairs = []struct{ mark, opener string }{
	{"\u201d", "\u201c"}, {"\u201d", "\u201e"}, {"\u2019", "\u2018"}, {"\u2019", "\u201a"},
	{"\u201c", "\u201e"}, {"\u2018", "\u201a"}, {"\u00bb", "\u00ab"}, {"\u00ab", "\u00bb"},
	{"\u203a", "\u2039"}, {"\u2039", "\u203a"}, {"\u301e", "\u301d"}, {"\u301f", "\u301d"},
	{"\uff09", "\uff08"}, {"\uff3d", "\uff3b"}, {"\uff5d", "\uff5b"}, {"\uff63", "\uff62"},
	{"\u3009", "\u3008"}, {"\u300b", "\u300a"}, {"\u300d", "\u300c"}, {"\u300f", "\u300e"}, {"\u3011", "\u3010"},
	{"\u3015", "\u3014"}, {"\u3017", "\u3016"}, {"\u3019", "\u3018"}, {"\u301b", "\u301a"},
	{"\u2026", ""},
}

// drawnAndListed checks, in plain text and in markdown, what in is drawn as
// and the URLs it lists.
func drawnAndListed(t *testing.T, in, drawn string, urls ...string) {
	t.Helper()
	for _, md := range []bool{false, true} {
		m := Message{Text: in, Markdown: md}
		drawnIs(t, m, drawn)
		if got := linkTexts(m); !slices.Equal(got, urls) {
			t.Errorf("%q, markdown %v: listed %q, want %q", in, md, got, urls)
		}
	}
}

// TestURLClosingEveryMark: every mark is dropped after a host and after a path
// (F1).
func TestURLClosingEveryMark(t *testing.T) {
	for _, p := range closingPairs {
		for _, u := range []string{"https://chat.example", "https://chat.example/a", "ftp://chat.example/a"} {
			for _, in := range []string{u + p.mark + " z", "see " + u + p.mark + " z"} {
				drawnAndListed(t, in, in, u)
			}
		}
	}
}

// TestURLClosingPairs: a mark stays while its opening mark is inside the URL,
// and only the one after the pair goes (F2). The URL is drawn and listed as
// sanitize gives it.
func TestURLClosingPairs(t *testing.T) {
	for _, p := range closingPairs {
		if p.opener == "" {
			continue
		}
		raw := "https://chat.example/a" + p.opener + "x" + p.mark
		u := sanitize.RunURL(raw).Text().String()
		drawnAndListed(t, "see "+raw+" z", "see "+u+" z", u)
		drawnAndListed(t, "see "+raw+p.mark+" z", "see "+u+p.mark+" z", u)
	}
	for _, raw := range []string{
		"https://en.example/\u201cHeroes\u201d",
		"https://ja.example/\u6771\u4eac\uff08\u66d6\u6627\u3055\u56de\u907f\uff09",
	} {
		u := sanitize.RunURL(raw).Text().String()
		drawnAndListed(t, "see "+raw+" z", "see "+u+" z", u)
	}
	// `“` closes `„` and opens `”`: the opening marks of a mark are counted
	// together.
	raw := "https://chat.example/\u201ea\u201c\u201d"
	u := sanitize.RunURL(raw).Text().String()
	drawnAndListed(t, "see "+raw+" z", "see "+u+" z", u)
}

// TestURLClosingSameQuote: a quote that opens and closes with the same mark, as
// in Swedish and Finnish, stays while the URL holds an even number of it and
// none of its other opening marks; a bracket or a `…` does not (F2, C11).
func TestURLClosingSameQuote(t *testing.T) {
	const quotes = "\u201d\u2019\u201c\u2018\u00bb\u00ab\u203a\u2039\u301e\u301f"
	const base = "https://sv.example/"
	for _, p := range closingPairs {
		raw := base + p.mark + "Heroes" + p.mark
		if strings.Contains(quotes, p.mark) {
			u := sanitize.RunURL(raw).Text().String()
			drawnAndListed(t, "see "+raw+" z", "see "+u+" z", u)
			drawnAndListed(t, "see "+raw+p.mark+" z", "see "+u+p.mark+" z", u)
			continue
		}
		u := sanitize.RunURL(base + p.mark + "Heroes").Text().String()
		drawnAndListed(t, "see "+raw+" z", "see "+u+p.mark+" z", u)
		drawnAndListed(t, "see "+base+p.mark+p.mark+" z", "see "+base+p.mark+p.mark+" z", base)
	}
	// The count is that of the URL as trimmed so far.
	raw := base + "\u201dHeroes\u201d"
	u := sanitize.RunURL(raw).Text().String()
	drawnAndListed(t, "see "+raw+".\u00bb\u201d z", "see "+u+".\u00bb\u201d z", u)
}

// TestURLClosingNoBreakSpace: the no-break spaces before a dropped mark go
// with it, and no others (F3).
func TestURLClosingNoBreakSpace(t *testing.T) {
	const u = "https://chat.example/"
	for _, tail := range []string{
		"\u00a0\u00a0\u202f\u00bb", "\u00a0\u203a\u202f\u00bb", "\u00a0\u2026",
	} {
		drawnAndListed(t, "see "+u+tail+" z", "see "+u+tail+" z", u)
	}
	// None follows, one that stays follows, or ASCII punctuation is between.
	for _, raw := range []string{
		u + "\u00a0",
		u + "\u00ab\u00a0x\u00a0\u00bb",
		u + "a\u00a0",
	} {
		s := sanitize.RunURL(raw).Text().String()
		drawnAndListed(t, "see "+raw+" z", "see "+s+" z", s)
	}
	s := sanitize.RunURL(u + "\u00a0").Text().String()
	drawnAndListed(t, "see "+u+"\u00a0.\u201d z", "see "+s+".\u201d z", s)
}

// TestURLClosingMarkdown: what follows the URL that linkify found is parsed
// as markdown still, and a reference is not cut in two (F4).
func TestURLClosingMarkdown(t *testing.T) {
	const u = "https://chat.example/"
	md := func(in, drawn string, urls ...string) {
		t.Helper()
		m := Message{Text: in, Markdown: true}
		drawnIs(t, m, drawn)
		if got := linkTexts(m); !slices.Equal(got, urls) {
			t.Errorf("%q: listed %q, want %q", in, got, urls)
		}
	}
	for _, c := range []struct {
		mark string
		a    attr
		draw string
	}{
		{"**", attrBold, "see " + u + "\u201d"},
		{"*", attrItalic, "see " + u + "\u201d"},
		{"~~", attrStrike, "~~see " + u + "\u201d~~"},
	} {
		in := c.mark + "see " + u + "\u201d" + c.mark
		md(in, c.draw, u)
		got := strings.Join(withAttr(Body(Message{Text: in, Markdown: true}, Options{Width: 80}), c.a), "")
		if !strings.Contains(got, "\u201d") {
			t.Errorf("%q: the quote is not in the emphasis: %q", in, got)
		}
	}
	md("see "+u+"&amp;\u201d z", "see "+u+"&\u201d z", u)
	md("see "+u+"&rdquo;\u201d z", "see "+u+"\u201d\u201d z", u)
	md("see "+u+"a\u2019&amp;\u201d z", "see "+u+"a\u2019&\u201d z", u+"a")
	md("see "+u+strings.Repeat("&amp;\uff09", 3), "see "+u+"&\uff09&\uff09&\uff09", u)
	// A numeric reference stays whole, as linkify has it.
	s := sanitize.RunURL(u + "&#38;").Text().String()
	md("see "+u+"&#38;\u201d z", "see "+s+"\u201d z", s)
	// A `;` or a `]` that no reference ends goes with the mark.
	md("see "+u+"\u201d;] z", "see "+u+"\u201d;] z", u)
	md("see "+u+";\u201d z", "see "+u+";\u201d z", u)
	// What only looks like a reference is none: the `;` goes, as in plain text.
	drawnAndListed(t, "see "+u+"?a=1&b;\u201d z", "see "+u+"?a=1&b;\u201d z", u+"?a=1&b")
	drawnAndListed(t, "see "+u+"&#zz;\u201d z", "see "+u+"&#zz;\u201d z", u+"&#zz")
	// `www` alone is what both formats make of `www.…`.
	drawnAndListed(t, "see www.\u2026 z", "see www.\u2026 z", "www")

	md("see "+u+"\u201d @bob https://b.example/x", "see "+u+"\u201d @bob https://b.example/x", u, "https://b.example/x")
	styledAs(t, Message{Text: "see " + u + "\u201d @bob", Markdown: true, Mentions: plain("bob")}, attrMention, "@bob")
}

// TestURLClosingUnchanged: what stays as it was (F5): drawn and listed as
// before the fix.
func TestURLClosingUnchanged(t *testing.T) {
	const u = "https://chat.example/"
	for _, raw := range []string{
		u + "\u201d\u2014see",
		u + "\u3002", u + "\uff0c", u + "\uff01", u + "\uff1f", u + "\u2122", u + "\U0001F600",
		u + "\u201d\u200b",
	} {
		s := sanitize.RunURL(raw).Text().String()
		drawnAndListed(t, "see "+raw+" z", "see "+s+" z", s)
	}
	for _, in := range []string{
		"see " + u + "\u201d\x1b[m z",
		"see https://chat.example\u201d\x1b[m z",
		"see " + u + "\x1b[1ma\u201d z",
		// Markdown would read what was dropped here: a reference, emphasis.
		"see " + u + "\x1b[m&amp;\u201d z",
		"see " + u + "\x1b[m*\u2026_;_ z",
	} {
		drawnAndListed(t, in, strings.NewReplacer("\x1b[m", "\u241b", "\x1b[1m", "\u241b").Replace(in))
	}
	// So would it after a lone \r, which ends the URL in the `v` view.
	for in, want := range map[string]string{
		"see https://chat.example/\r&amp;\u201d z": "&amp;\u201d z",
		"see https://chat.example/\r*\u2026_;_ z":  "*\u2026_;_ z",
	} {
		got := linesText(Body(Message{Text: in, Markdown: true}, Options{Width: 300, Placeholders: true}))
		if !strings.HasSuffix(got, want+"\n") {
			t.Errorf("%q in the view: drew %q, want it to end in %q", in, got, want)
		}
	}
	for _, in := range []string{
		"see wss://chat.example\u201d z",
		"see wss://chat.example/\u201d z",
		"see apron:?server=chat.example\u201d z",
	} {
		drawnAndListed(t, in, in)
	}
	// Markdown's own link forms keep the destination as written.
	dest := sanitize.URL(u + "\u201d").Text().String()
	for in, drawn := range map[string]string{
		"[a](" + u + "\u201d) z":  "a <" + dest + "> z",
		"![a](" + u + "\u201d) z": "[image: a] <" + dest + "> z",
		"see <" + u + "\u201d> z": "see " + dest + " z",
	} {
		m := Message{Text: in, Markdown: true}
		drawnIs(t, m, drawn)
		if got := linkTexts(m); !slices.Equal(got, []string{dest}) {
			t.Errorf("%q: listed %q, want %q", in, got, dest)
		}
	}
}

// TestURLClosingApronLink: the https form of an Apron link in quotes is listed
// without the quote, so `o` reads it as the link to the room (C7).
func TestURLClosingApronLink(t *testing.T) {
	const u = "https://link.apron.chat/#server=chat.example&room=ops"
	in := "\u201csee " + u + "\u201d z"
	drawnAndListed(t, in, in, u)
}

// TestURLClosingHostile: what trimEnd keeps of a URL with 65536 marks, spaces,
// pairs or references at its end or in it. It bounds no work: that each is
// counted and passed once (design §9.10) is trimEnd's to keep.
func TestURLClosingHostile(t *testing.T) {
	const u, n = "https://e.example/", 1 << 16
	pairs := u + strings.Repeat("\u201cx\u201d", n)
	for _, c := range []struct {
		name, in string
		want     int
		refs     bool
	}{
		{"marks", u + strings.Repeat("\uff09", n), len(u), false},
		{"an even number of a quote", u + strings.Repeat("\u201d", n), len(u) + n*len("\u201d"), false},
		{"spaces", u + strings.Repeat("\u00a0", n) + "\u201d", len(u), false},
		{"pairs", pairs + "\u201d", len(pairs), false},
		{"references", u + strings.Repeat("&amp;\uff09", n), len(u), true},
		{"no references", u + strings.Repeat("&;\u201d", n) + "&a;\u201d", len(u) + n*len("&;\u201d") + len("&a"), true},
		{"too long for a reference", u + "&" + strings.Repeat("a", n) + ";\u201d", len(u) + 1 + n, true},
		{"semicolons", u + strings.Repeat(";", n) + "\u201d", len(u), true},
	} {
		if got := trimEnd(c.in, c.refs); got != c.want {
			t.Errorf("%s: kept %d bytes, want %d", c.name, got, c.want)
		}
	}
}
