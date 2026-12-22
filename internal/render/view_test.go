package render

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// viewText is View's lines joined with |, each placeholder in [ ].
func viewText(lines []Line) string {
	var rows []string
	for _, l := range lines {
		var b strings.Builder
		for _, s := range l.spans {
			if s.attr&attrHole != 0 {
				b.WriteString("[" + s.text + "]")
				continue
			}
			b.WriteString(s.text)
		}
		rows = append(rows, b.String())
	}
	return strings.Join(rows, "|")
}

// TestViewPlaceholders: with Placeholders, the removed characters of the
// text show, in plain text and in markdown, in a code span and a code
// block; a lone \r is a placeholder, \r\n a line end (C1, C2, B3).
func TestViewPlaceholders(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for _, c := range []struct {
		name string
		m    Message
		want string
	}{
		{"plain", Message{Text: "a\u202Eb\x1b[31mc"}, "a[⟨U+202E⟩]b[⟨ESC⟩][31mc"},
		{"markdown", Message{Text: "*a\u202Eb*", Markdown: true}, "a[⟨U+202E⟩]b"},
		{"lone CR plain", Message{Text: "before\rafter"}, "before[⟨U+000D⟩]after"},
		{"lone CR markdown", Message{Text: "before\rafter", Markdown: true}, "before[⟨U+000D⟩]after"},
		{"CRLF", Message{Text: "a\r\nb", Markdown: true}, "a|b"},
		{"code span", Message{Text: "`x\u200Fy`", Markdown: true}, "`x[⟨U+200F⟩]y`"},
		{"code block", Message{Text: "```\nx\x07y\n```", Markdown: true}, "```|x[⟨U+0007⟩]y|```"},
		{"tombstone", Message{Text: "x\u202E", Deleted: true}, "message deleted"},
	} {
		if got := viewText(View(c.m, ph)); got != c.want {
			t.Errorf("%s: View = %q, want %q", c.name, got, c.want)
		}
	}
	// Without the option, nothing changes: Body's text, the gutter kept.
	if got, want := viewText(Body(Message{Text: "a\u202Eb\rc"}, Options{Width: 60})), "▏ ab|▏ c"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestViewEntityPlaceholder: a character written as a markdown entity or
// numeric reference shows as its placeholder too (C3, B3).
func TestViewEntityPlaceholder(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for in, want := range map[string]string{
		"x&#x202E;y":    "x[⟨U+202E⟩]y",
		"x&#8238;y":     "x[⟨U+202E⟩]y",
		"&#27;[2Jclear": "[⟨ESC⟩][2Jclear",
		"a&#xFEFF;b":    "a[⟨U+FEFF⟩]b",
	} {
		if got := viewText(View(Message{Text: in, Markdown: true}, ph)); got != want {
			t.Errorf("View(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestViewPlaceholderStyle: a placeholder is drawn in reverse video, with
// and without color; in ASCII mode it reads <U+202E> and <ESC> (C5, B4).
func TestViewPlaceholderStyle(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		o := Options{Width: 60, Placeholders: true, NoColor: noColor}
		lines := View(Message{Text: "a\u202Eb"}, o)
		if len(lines) != 1 {
			t.Fatalf("NoColor %v: %d lines", noColor, len(lines))
		}
		if got := lines[0].Styled(o); !strings.Contains(got, "\x1b[7m⟨U+202E⟩") {
			t.Errorf("NoColor %v: %q has no reverse placeholder", noColor, got)
		}
	}
	o := Options{Width: 60, Placeholders: true, ASCII: true}
	if got, want := viewText(View(Message{Text: "a\u202Eb\x1b[1mc"}, o)), "a[<U+202E>]b[<ESC>][1mc"; got != want {
		t.Errorf("ASCII View = %q, want %q", got, want)
	}
}

// TestViewGutterless: View draws the reply quote, the text, the labels
// and (edited) from column 0, with no gutter span (B1).
func TestViewGutterless(t *testing.T) {
	o := Options{Width: 40, Placeholders: true}
	m := Message{Text: "hello **there**", Markdown: true, Edited: true,
		Labels: []sanitize.Safe{sanitize.Line("image: cat.png")},
		Reply:  &Reply{Author: sanitize.Line("bob"), Text: "the question"}}
	lines := View(m, o)
	if got, want := viewText(lines), "↪ bob: the question|hello there|[image: cat.png] (edited)"; got != want {
		t.Errorf("View = %q, want %q", got, want)
	}
	for _, l := range lines[1:] {
		checkGutterless(t, l, o)
	}
}

// TestViewURLPlaceholders: a URL that sanitize.URL can only give as text
// (it cannot open it) shows what the sanitizer removes from it, in plain
// text, markdown text, a link's destination and an autolink (B3).
func TestViewURLPlaceholders(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for _, c := range []struct {
		name string
		m    Message
		want string
	}{
		{"bidi in a host", Message{Text: "see https://a\u202Eb.com x"}, "see https://a[⟨U+202E⟩]b.com x"},
		{"escape in a path", Message{Text: "see https://x.com/\x1b[31mred x"}, "see https://x.com/[⟨ESC⟩][31mred x"},
		{"ftp", Message{Text: "see ftp://x\u202Ey x"}, "see ftp://x[⟨U+202E⟩]y x"},
		{"markdown text", Message{Text: "see http://a.example/\x07y z", Markdown: true}, "see http://a.example/[⟨U+0007⟩]y z"},
		{"link destination", Message{Text: "[t](http://a&#x202E;b.com)", Markdown: true}, "t <http://a[⟨U+202E⟩]b.com>"},
		{"autolink", Message{Text: "<http://a\u202Eb.com>", Markdown: true}, "http://a[⟨U+202E⟩]b.com"},
	} {
		if got := viewText(View(c.m, ph)); got != c.want {
			t.Errorf("%s: View = %q, want %q", c.name, got, c.want)
		}
	}
	// Without the option, the URL is drawn as before.
	if got, want := viewText(Body(Message{Text: "https://a\u202Eb.com"}, Options{Width: 60})), "▏ https://ab.com"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestViewURLHostPlaceholders: a URL that sanitize.URL can open, or marks
// Suspicious, whose host has a character the sanitizer removes (IDNA
// mapping drops U+FEFF silently, so the host still has an ASCII form)
// shows it too: drawn as sanitize.URL gives it, with the placeholder
// after the host, before a port, as plain text, not in the URL style (B3).
// With nothing removed from its host, it is drawn as sanitize.URL gives
// it, in the URL style.
func TestViewURLHostPlaceholders(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for _, c := range []struct {
		name string
		m    Message
		want string
	}{
		{"plain", Message{Text: "see https://exa\uFEFFmple.com x"}, "see https://example.com[⟨U+FEFF⟩] x"},
		{"suspicious", Message{Text: "see https://u@exa\uFEFFmple.com x"}, "see https://u@example.com[⟨U+FEFF⟩] [suspicious link] x"},
		{"port", Message{Text: "see https://exa\uFEFFmple.com:8080/p x"}, "see https://example.com[⟨U+FEFF⟩]:8080/p x"},
		{"link destination", Message{Text: "[t](https://exa&#xFEFF;mple.com)", Markdown: true}, "t <https://example.com[⟨U+FEFF⟩]>"},
		{"autolink", Message{Text: "<https://exa\uFEFFmple.com>", Markdown: true}, "https://example.com[⟨U+FEFF⟩]"},
		{"nothing removed", Message{Text: "see https://EXAMPLE.com/\u202E x"}, "see https://example.com/%E2%80%AE x"},
	} {
		if got := viewText(View(c.m, ph)); got != c.want {
			t.Errorf("%s: View = %q, want %q", c.name, got, c.want)
		}
	}
	for _, l := range View(Message{Text: "https://exa\uFEFFmple.com"}, ph) {
		for _, s := range l.spans {
			if s.attr&attrURL != 0 {
				t.Errorf("span %q is in the URL style", s.text)
			}
		}
	}
	// Without the option, the URL is drawn as before.
	if got, want := viewText(Body(Message{Text: "https://exa\uFEFFmple.com"}, Options{Width: 60})), "▏ https://example.com"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestViewInfoStringPlaceholders: a fenced code block's info string is
// body text: what the sanitizer removes from it shows too (B3).
func TestViewInfoStringPlaceholders(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	m := Message{Text: "```go\u202E\tx\nx\n```", Markdown: true}
	if got, want := viewText(View(m, ph)), "```go[⟨U+202E⟩] x|x|```"; got != want {
		t.Errorf("View = %q, want %q", got, want)
	}
	if got, want := viewText(Body(m, Options{Width: 60})), "▏ ```go x|▏ x|▏ ```"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestViewCRBeforeCRLF: a lone \r just before a \r\n shows as its
// placeholder, the \r\n a line end: \r\n is handled in one place,
// sanitize.BlockShown (B3).
func TestViewCRBeforeCRLF(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for _, s := range []string{"a\r\r\nb", "x https://e.com/\r\r\nb"} {
		want := strings.Split(s, "\r")[0] + "[⟨U+000D⟩]|b"
		if got := viewText(View(Message{Text: s}, ph)); got != want {
			t.Errorf("View(%q) = %q, want %q", s, got, want)
		}
	}
}

// TestViewMarkdownCRAndNUL: in markdown a lone \r shows as its
// placeholder where goldmark would trim it as white space, and a NUL as
// ⟨U+0000⟩, not U+FFFD; a reference to 0 stays U+FFFD, and a private-use
// character in the text, as itself or a reference, stays itself (B3).
func TestViewMarkdownCRAndNUL(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for in, want := range map[string]string{
		"hi\r":                   "hi[⟨U+000D⟩]",
		"\rhi":                   "[⟨U+000D⟩]hi",
		"a\r\r\nb":               "a[⟨U+000D⟩]|b",
		"- x\r":                  "• x[⟨U+000D⟩]",
		"# h\r":                  "# h[⟨U+000D⟩]",
		"a\x00b":                 "a[⟨U+0000⟩]b",
		"`a\x00b`":               "`a[⟨U+0000⟩]b`",
		"[a](http://x.com/\x00)": "a <http://x.com/[⟨U+0000⟩]>",
		"a&#0;b":                 "a�b",
		"\uE000&#xE001;x\r\x00":  "\uE000\uE001x[⟨U+000D⟩⟨U+0000⟩]",
		"x\r\ny":                 "x|y",
	} {
		if got := viewText(View(Message{Text: in, Markdown: true}, ph)); got != want {
			t.Errorf("View(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestViewURLHostPunycode: a URL whose host holds a character the
// sanitizer removes (U+FEFF, which the host's IDNA mapping drops) shows
// its host as the pane does, as punycode, never as the raw look-alike
// host, with the removed character's placeholder after the host
// (design §9.3; B3). Here the first letter is Cyrillic.
func TestViewURLHostPunycode(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	m := Message{Text: "see https://\u0430pple\uFEFF.com/login x"}
	got := viewText(View(m, ph))
	if want := "see https://xn--pple-43d.com[⟨U+FEFF⟩]/login x"; got != want {
		t.Errorf("View = %q, want %q", got, want)
	}
	if strings.Contains(got, "\u0430pple") {
		t.Errorf("View = %q shows the look-alike host", got)
	}
	if got, want := viewText(Body(m, Options{Width: 60})), "▏ see https://xn--pple-43d.com/login x"; got != want {
		t.Errorf("Body = %q, want %q", got, want)
	}
}

// TestViewLinkTextIsURL: a link whose text equals its URL is drawn once in
// the view, as in the pane, when the URL holds a character the sanitizer
// removes: the text is compared without its placeholders, an escape
// sequence's read as the pane's ␛ (design §9.3; B1, B3).
func TestViewLinkTextIsURL(t *testing.T) {
	ph := Options{Width: 100, Placeholders: true}
	for _, c := range []struct{ in, body, view string }{
		{"[https://a\u202Eb.com](https://a\u202Eb.com)", "▏ https://ab.com", "https://a[⟨U+202E⟩]b.com"},
		{"[a\u202Eb](a\u202Eb)", "▏ ab", "a[⟨U+202E⟩]b"},
		{"[a&#27;cb](a&#27;cb)", "▏ ab", "a[⟨ESC⟩]cb"},
		// The label's code ends an open string at the line end, so the text
		// after it is part of what is compared with the URL.
		{
			"[https://e.example/`a \x1b]0;t\nb`](<https://e.example/`a ␛ b`>)",
			"▏ https://e.example/%60a%20%E2%90%9B%20b%60", "https://e.example/%60a%20%E2%90%9B%20b%60",
		},
		{
			"[https://e.example/`a \x1b]0;t\név`](<https://e.example/`a ␛`>)",
			"▏ https://e.example/`a ␛ év` <https://e.example/%60a%20%E2%90%9B%60>",
			"https://e.example/`a [⟨ESC⟩]]0;t év` <https://e.example/%60a%20%E2%90%9B%60>",
		},
	} {
		m := Message{Text: c.in, Markdown: true}
		if got := viewText(Body(m, Options{Width: 100})); got != c.body {
			t.Errorf("Body(%q) = %q, want %q", c.in, got, c.body)
		}
		if got := viewText(View(m, ph)); got != c.view {
			t.Errorf("View(%q) = %q, want %q", c.in, got, c.view)
		}
	}
}

// TestViewLineJoiner: text the pane draws by sanitize.Line (a code
// block's info string, a URL it cannot open) loses a ZWJ or ZWNJ at its
// end there (sanitize step 7, Line mode); the view shows it as a
// placeholder instead of keeping it invisible (B3).
func TestViewLineJoiner(t *testing.T) {
	ph := Options{Width: 60, Placeholders: true}
	for _, c := range []struct {
		m          Message
		body, view string
	}{
		{Message{Text: "```go\u200D\nx\n```", Markdown: true}, "▏ ```go|▏ x|▏ ```", "```go[⟨U+200D⟩]|x|```"},
		{Message{Text: "see ftp://x\u200C y"}, "▏ see ftp://x y", "see ftp://x[⟨U+200C⟩] y"},
	} {
		if got := viewText(Body(c.m, Options{Width: 60})); got != c.body {
			t.Errorf("Body(%q) = %q, want %q", c.m.Text, got, c.body)
		}
		if got := viewText(View(c.m, ph)); got != c.view {
			t.Errorf("View(%q) = %q, want %q", c.m.Text, got, c.view)
		}
	}
}

// keptText is the text of lines as the pane draws it, from the view's
// lines: without what the view adds (attrShown), a placeholder where
// sanitize.Block leaves ␛ read as ␛, the lines joined with |.
func keptText(lines []Line) string {
	var rows []string
	for _, l := range lines {
		rows = append(rows, kept(l.spans))
	}
	return strings.Join(rows, "|")
}

// TestViewKeptTextIsBodys: taking out what the view adds to show what
// was removed leaves the pane's text, for text, markdown, URLs, links
// and code (B1, B3).
func TestViewKeptTextIsBodys(t *testing.T) {
	ph := Options{Width: 200, Placeholders: true}
	for _, c := range []Message{
		{Text: "a\u202Eb\x1b[31mc\x07d"},
		{Text: "*a\u202Eb* `c\u200Fd`", Markdown: true},
		{Text: "```go\u200D\nx\x07\n```", Markdown: true},
		{Text: "```go\x1b[1m\u202E\nx\n```", Markdown: true},
		{Text: "see ftp://x\u200C y"},
		{Text: "see https://a\u202Eb.com/\x1b[1m x"},
		{Text: "see https://\u0430pple\uFEFF.com/login x"},
		{Text: "[t](http://a&#x202E;b.com\u200D)", Markdown: true},
		{Text: "[https://a\u202Eb.com](https://a\u202Eb.com)", Markdown: true},
		{Text: "[a&#27;cb](a&#27;cb)", Markdown: true},
		// A sequence that is open where it ends: the text after it is kept.
		{Text: "`a \x1b]0;t\nпривет é` c", Markdown: true},
		{Text: "`a &#27;]0;t\nпривет é` c", Markdown: true},
		{Text: "`a &#x9d;t&#10;привет` \u0090u\né", Markdown: true},
		{Text: "`a &#27;\né` `b \x1b(\né` `c \x1b[1é`", Markdown: true},
		{Text: "`a &#27;[1&#x85;é` `b &#27;(&#10;é`", Markdown: true},
		{Text: "`a \x1b]0;t \x1b\né` \x1b]0;t\x07é", Markdown: true},
		{Text: "`a \x1b]0;t\n\u0301b\u200d` `c \x1b\u0301d`", Markdown: true},
		{Text: "```\na &#27;]0;t&#10;привет\n\x1b\u0301é\n```", Markdown: true},
		{Text: "    a &#27;[1&#x85;привет", Markdown: true},
		{Text: "```go &#27;]0;t&#10;é\nx\n```", Markdown: true},
		{Text: "https://e.example/\x1b]0;t&#10;привет b", Markdown: true},
		{Text: "<https://e.example/&#27;&#10;привет> b", Markdown: true},
		{Text: "[`a \x1b]0;t\né`](https://e.example/) [b \x1b\né](https://e.example/)", Markdown: true},
		{Text: "[r]\n\n[r]: https://e.example/\u009dt", Markdown: true},
	} {
		body := Body(c, Options{Width: 200})
		var rows []string
		for _, l := range body {
			rows = append(rows, strings.TrimPrefix(l.Text(), "▏ "))
		}
		if got, want := keptText(View(c, ph)), strings.Join(rows, "|"); got != want {
			t.Errorf("View(%q) kept = %q, Body = %q", c.Text, got, want)
		}
	}
}

// TestViewOpenEscape: in the view a sequence that is open where it ends
// shows its own bytes as removed, and the text after it as the pane draws
// it: kept text, its letters as letters, a mark with the base the pane
// gives it (docs/DESIGN.md §9.1). A sequence of the source that looks like
// what is put back for an open one shows its own bytes too.
func TestViewOpenEscape(t *testing.T) {
	ph := Options{Width: 100, Placeholders: true}
	for _, c := range []struct{ in, view string }{
		{"`a &#27;]0;t\nпривет é` c", "`a [⟨ESC⟩]]0;t привет é` c"},
		{"`a \u009dt é\né`", "`a [⟨U+009D⟩]t [⟨U+00E9⟩] é`"},
		{"`a \x1b\né`", "`a [⟨ESC⟩] é`"},
		{"`a \x1b(\né`", "`a [⟨ESC⟩]( é`"},
		{"`a &#27;[1&#x85;é`", "`a [⟨ESC⟩][1&#x85;é`"},
		{"```\na &#27;]0;t&#10;привет\n```", "```|a [⟨ESC⟩]]0;t&#10;привет|```"},
		{"```go &#27;]0;t&#10;é\nx\n```", "```go [⟨ESC⟩]]0;t&#10;é|x|```"},
		{"https://e.example/\x1b]0;t&#10;привет b", "https://e.example/[⟨ESC⟩]]0;t&#10;привет b"},
		{"a \x1b]0;t\né", "a [⟨ESC⟩]]0;t|é"},
		{"`a \x1b\u0301b`", "`a [⟨ESC⟩]\u25cc\u0301b`"},
		{"`a \x1b]\ue0000\x07b \x1b]0;t\né`", "`a [⟨ESC⟩]][⟨U+E000⟩]0[⟨U+0007⟩]b [⟨ESC⟩]]0;t é`"},
	} {
		if got := viewText(View(Message{Text: c.in, Markdown: true}, ph)); got != c.view {
			t.Errorf("View(%q) = %q, want %q", c.in, got, c.view)
		}
	}
}
