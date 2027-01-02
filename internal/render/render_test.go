package render

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/yuin/goldmark/parser"
)

// goldenCases are drawn in three modes into testdata/TestGolden/<name>.golden.
// `cat` a golden file in a terminal to see it as the pane will draw it.
var goldenCases = []struct {
	name   string
	msg    Message
	widths []int
}{
	{"plain", Message{Text: "hello *not markdown*\nsecond line\tafter a tab\n\n" +
		"a long line that wraps at the edge of the pane, word by word\n" +
		"averyveryveryverylongwordwithoutanyplacetobreakit\n" +
		"日本語のテキストは文字の間で折り返す 👩\u200D💻 ok"}, []int{40, 20}},
	{"soft-break", Message{Markdown: true, Text: "line one\nline two\n\nnew paragraph  \nafter two spaces\\\nafter a backslash"}, []int{40}},
	{"inline", Message{Markdown: true, Text: "*emphasis*, **strong**, ***both***, `code span`, ``a `tick` inside``, ~~struck~~ and plain"}, []int{40}},
	{"mark-at-style-edge", Message{Markdown: true, Text: "**e**\u0301 and *a*\u0301 and e**\u0301x** and `x`\u0301"}, []int{40}},
	{"headings", Message{Markdown: true, Text: "# One\n## Two *with emphasis*\n###### Six\n\nSetext\n======\n\nbody"}, []int{40}},
	{"lists", Message{Markdown: true, Text: "- one\n- two\n  - nested\n    - deeper\n- a long item that wraps onto the next line\n\n" +
		"3) three\n4) four\n\n1. loose\n\n2. list\n\n-\n- empty item above"}, []int{40}},
	{"quote", Message{Markdown: true, Text: "> quoted text that is long enough to wrap\n> > nested\n>\n> - a list in a quote\n\n> bob: I approve"}, []int{40}},
	{"code", Message{Markdown: true, Text: "```go\nfunc main() {\n\tfmt.Println(\"a line long enough to wrap\")\n}\n```\n\n    indented code\n\tand a tab\n\n~~~\ntilde fence\n~~~"}, []int{40}},
	{"links", Message{Markdown: true, Text: "[docs](https://example.com/docs) and <https://example.com/a> and https://example.com/bare.\n" +
		"[https://example.com/same](https://example.com/same)\n" +
		"homograph https://exаmple.com/login and [IDN](https://bücher.example/)\n" +
		"[userinfo](https://chat.example@evil.example/) and [js](javascript:alert(1))\n" +
		"![a cat](https://example.com/cat.png) mail me@example.com [](https://example.com/empty) [no dest]()\n" +
		"[ref]\n\n[ref]: https://example.com/ref \"title is not drawn\""}, []int{40}},
	{"html", Message{Markdown: true, Text: "<b>not bold</b> <script>alert(1)</script>\n\n<div>\nblock html\n</div>"}, []int{40}},
	{"table", Message{Markdown: true, Text: "| name | value |\n|---|--:|\n| a | 1 |\n| longer name | a value that has to wrap in its cell |"}, []int{40, 24}},
	{"table-too-wide", Message{Markdown: true, Text: "| a | b | c | d | e | f | g |\n|---|---|---|---|---|---|---|\n| 1 | 2 | 3 | 4 | 5 | 6 | 7 |"}, []int{20}},
	{"rule", Message{Markdown: true, Text: "above\n\n---\n\nbelow"}, []int{20}},
	{"reply", Message{Markdown: true, Text: "yes, ship it", Reply: &Reply{
		Author: sanitize.Ident("Bob"), Markdown: true, Text: "can we **ship** today?\nthe tests are green"}}, []int{40}},
	{"reply-long", Message{Text: "ok", Reply: &Reply{
		Author: sanitize.Ident("Bob"), Text: "a single line that is far too long to fit the reply quote at this width"}}, []int{40}},
	{"reply-unavailable", Message{Text: "replying to something gone", Reply: &Reply{Unavailable: true}}, []int{40}},
	{"edited", Message{Text: "a short line", Edited: true}, []int{40}},
	{"edited-full-line", Message{Text: "a line that fills the width exactly..", Edited: true}, []int{40}},
	{"deleted", Message{Text: "gone", Deleted: true, Edited: true, Reply: &Reply{Unavailable: true},
		Labels: []sanitize.Safe{sanitize.Ident("image")}}, []int{40}},
	{"labels", Message{Markdown: true, Text: "see the attachments", Edited: true,
		Labels: []sanitize.Safe{sanitize.Ident("image: cat.png"), sanitize.Ident("file: a name long enough to wrap at forty")}}, []int{40}},
	{"cards", Message{Text: "three files from today", Cards: []Card{
		{Title: sanitize.Ident("demo.mp4"), Type: sanitize.Ident("video/mp4"),
			Desc: sanitize.Ident("The sidebar switching rooms, recorded on the phone this morning")},
		{Title: sanitize.Ident("notes.txt")},
		{Title: sanitize.Ident("before.png"), Pending: true},
	}}, []int{44, 100}},
	{"cards-labels-notice", Message{Notice: true, Labels: []sanitize.Safe{sanitize.Ident("image: cat.png"), sanitize.Ident("embed")},
		Cards: []Card{{Title: sanitize.Ident("a.bin"), After: 1}, {Title: sanitize.Ident("b.bin"), Pending: true, After: 2}}}, []int{40}},
	{"cards-other", Message{Text: "cards for the rest", Cards: otherMockup}, []int{44, 72}},
	{"notice", Message{Markdown: true, Notice: true, Text: "Maintenance at **22:30**, see https://status.example/ and `ops`"}, []int{40}},
	{"hostile", Message{Markdown: true, Text: "12:04 alice  ship it\n" +
		"↪ bob: a forged reply line\n" +
		"▏ a forged gutter\n" +
		"&#27;[2J and &#x1b;]0;title&#7; and \x1b[31mred\x1b[0m\n" +
		"bidi \u202Eevil\u202C and C1 &#155;31m and NUL &#0; done"}, []int{40}},
}

var goldenModes = []struct {
	name string
	o    Options
}{
	{"color", Options{}},
	{"NO_COLOR", Options{NoColor: true}},
	{"ascii, NO_COLOR", Options{ASCII: true, NoColor: true}},
}

func TestGolden(t *testing.T) {
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			var b strings.Builder
			for _, w := range c.widths {
				for _, m := range goldenModes {
					o := m.o
					o.Width = w
					fmt.Fprintf(&b, "── %s, width %d %s\n", m.name, w, strings.Repeat("─", max(0, w-len(m.name)-14)))
					for _, l := range Body(c.msg, o) {
						checkLine(t, l, o)
						b.WriteString(l.Styled(o))
						b.WriteString("\n")
					}
				}
			}
			golden.RequireEqual(t, b.String())
		})
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// checkLine holds the invariants of every rendered line: it fits, it starts
// with the gutter, it holds no control character but our own SGR, and no
// bidi control.
func checkLine(t *testing.T, l Line, o Options) {
	t.Helper()
	if w := l.Width(); w > o.width() {
		t.Errorf("line %q is %d cells, more than %d", l.Text(), w, o.width())
	}
	g := o.glyphs()
	first := span{}
	if len(l.spans) > 0 {
		first = l.spans[0]
	}
	isGutter := first.attr == attrGutter && (first.text == g.gutter || first.text == strings.TrimRight(g.gutter, " "))
	isReply := first.attr == attrGutter|attrReply && first.text == g.reply
	if !isGutter && !isReply {
		t.Errorf("line %q does not start with the gutter", l.Text())
	}
	for i, s := range l.spans {
		if i > 0 && s.attr&attrGutter != 0 {
			t.Errorf("line %q has a gutter span inside", l.Text())
		}
	}
	styled := l.Styled(o)
	if o.NoColor && regexp.MustCompile("\x1b\\[[0-9;]*(3[0-9]|9[0-7])[;m]").MatchString(styled) {
		t.Errorf("NO_COLOR line %q has a color", styled)
	}
	for _, s := range []string{l.Text(), sgr.ReplaceAllString(styled, "")} {
		for _, r := range s {
			if unicode.IsControl(r) || isBidi(r) {
				t.Errorf("line %q holds %U", s, r)
			}
		}
	}
}

// The reactions row: totals two spaces apart, each whole on a line, your
// own in brackets, a key that is not an emoji as its text, one too wide
// cut, and the users not counted (N37) last (design §8.5).
func TestReactionsGolden(t *testing.T) {
	rs := []Reaction{
		{Emoji: sanitize.Ident("👍"), Count: 2}, {Emoji: sanitize.Ident("🎉"), Count: 1, Mine: true},
		{Emoji: sanitize.Ident(":partyparrot:"), Count: 12}, {Emoji: sanitize.Ident("👀"), Count: 3},
		{Emoji: sanitize.Ident(strings.Repeat("x", 60)), Count: 1},
	}
	var b strings.Builder
	for _, w := range []int{40, 20} {
		for _, m := range goldenModes {
			o := m.o
			o.Width = w
			fmt.Fprintf(&b, "── %s, width %d\n", m.name, w)
			for _, l := range Reactions(rs, 4, o) {
				checkLine(t, l, o)
				b.WriteString(l.Styled(o) + "\n")
			}
		}
	}
	if len(Reactions(nil, 0, Options{Width: 40})) != 0 {
		t.Error("no reactions drew a row")
	}
	golden.RequireEqual(t, b.String())
}

// The reactions row wraps to the width (docs/review/STANDARDS.md, "Go"):
// over random totals, with keys wider than the width and wide ones, from
// widths below the smallest it takes up, no line is wider than the width,
// every total shows once and in order, whole on one line unless it is wider
// than a line, and no line ends early: the next total would not have fit.
func TestReactionsWidthProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 7))
	keys := []string{"👍", "👩\u200d💻", "👍🏽", "日本語", "e\u0301", "x", ":partyparrot:",
		strings.Repeat("x", 60), strings.Repeat("語", 30)}
	for range 5000 {
		var rs []Reaction
		var want []string
		for range r.IntN(12) {
			e := Reaction{Emoji: sanitize.Ident(keys[r.IntN(len(keys))]), Count: 1 + r.IntN(2000), Mine: r.IntN(3) == 0}
			rs = append(rs, e)
			s := fmt.Sprintf("%s %d", e.Emoji, e.Count)
			if e.Mine {
				s = "[" + s + "]"
			}
			want = append(want, s)
		}
		notKept := max(0, r.IntN(200)-100)
		if notKept > 0 {
			want = append(want, fmt.Sprintf("+%d more", notKept))
		}
		o := goldenModes[r.IntN(len(goldenModes))].o
		o.Width = r.IntN(50)
		g := o.glyphs()
		room := o.width() - sanitize.StringWidth(g.gutter)
		i := 0
		for n, l := range Reactions(rs, notKept, o) {
			checkLine(t, l, o)
			row := strings.TrimPrefix(l.Text(), g.gutter)
			if n > 0 && i < len(want) {
				before := strings.TrimPrefix(Reactions(rs, notKept, o)[n-1].Text(), g.gutter)
				if sanitize.StringWidth(before)+2+sanitize.StringWidth(want[i]) <= room {
					t.Fatalf("width %d: %q fits after %q", o.Width, want[i], before)
				}
			}
			items := strings.Split(row, "  ")
			for k, got := range items {
				if i == len(want) {
					t.Fatalf("width %d: %q is no total", o.Width, got)
				}
				if sanitize.StringWidth(want[i]) > room {
					head, cut := strings.CutSuffix(got, g.ellipsis)
					// It fills the line, but for half of a wide character.
					if !cut || k > 0 || len(items) > 1 || !strings.HasPrefix(want[i], head) || sanitize.StringWidth(got) < room-1 {
						t.Fatalf("width %d: %q, want %q cut, on its own line", o.Width, got, want[i])
					}
				} else if got != want[i] {
					t.Fatalf("width %d: %q, want %q", o.Width, got, want[i])
				}
				i++
			}
		}
		if i != len(want) {
			t.Fatalf("width %d: %d totals drawn, want %d", o.Width, i, len(want))
		}
	}
}

// Spans gives the line's runs as Safe text with their styles, so the UI can
// draw them in its own frame: the same text, the gutter marked, the same
// SGR as Styled.
func TestSpans(t *testing.T) {
	o := Options{Width: 40}
	// A joiner at a run's end stays: the code review found Spans dropped it.
	for _, l := range Body(Message{Markdown: true, Text: "**bold** and `code` *a\u200d* b **a\u200c**b", Edited: true,
		Reply: &Reply{Author: sanitize.Ident("Bob"), Text: "hi"}}, o) {
		var text, styled strings.Builder
		for i, s := range l.Spans() {
			if s.Style.Gutter() != (i == 0) {
				t.Errorf("line %q span %d: Gutter() = %v", l.Text(), i, s.Style.Gutter())
			}
			text.WriteString(s.Text.String())
			if st := s.Style.SGR(false); s.Style.a != 0 {
				styled.WriteString(st.Styled(s.Text.String()))
			} else {
				styled.WriteString(s.Text.String())
			}
		}
		if text.String() != l.Text() || styled.String() != l.Styled(o) {
			t.Errorf("spans draw %q, line %q", styled.String(), l.Styled(o))
		}
	}
}

func isBidi(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 || r == 0x200E || r == 0x200F || r == 0x061C
}

func texts(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text())
	}
	return out
}

func md40(src string) []string {
	return texts(Body(Message{Text: src, Markdown: true}, Options{Width: 40}))
}

// §3.5.2: "Clients that render CommonMark MUST render a soft line break as a
// hard break."
func TestSoftBreakIsHardBreak(t *testing.T) {
	got := md40("one\ntwo")
	want := []string{"▏ one", "▏ two"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
}

// §3.5.2: "Clients MUST disable raw HTML in CommonMark". The HTML parsers are
// left out by priority; this fails if goldmark renumbers them.
func TestNoRawHTML(t *testing.T) {
	for _, p := range parser.DefaultBlockParsers() {
		if strings.Contains(fmt.Sprintf("%T", p.Value), "html") != (p.Priority == htmlBlockPriority) {
			t.Errorf("block parser %T has priority %d; htmlBlockPriority is %d", p.Value, p.Priority, htmlBlockPriority)
		}
	}
	for _, p := range parser.DefaultInlineParsers() {
		if strings.Contains(fmt.Sprintf("%T", p.Value), "rawHTML") != (p.Priority == rawHTMLPriority) {
			t.Errorf("inline parser %T has priority %d; rawHTMLPriority is %d", p.Value, p.Priority, rawHTMLPriority)
		}
	}
	got := strings.Join(md40("<b>x</b>\n\n<div>\ny\n</div>"), "|")
	if want := "▏ <b>x</b>|▏|▏ <div>|▏ y|▏ </div>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// design §9.1: CommonMark turns &#27; into ESC after parsing, so every leaf
// is sanitized after the references are resolved.
func TestEntityEncodedEscape(t *testing.T) {
	for _, src := range []string{"&#27;[2J", "&#x1B;]0;t&#7;", "&#155;31m", "\\\x1b[31m", "`\x1b[31m`", "```\n\x1b]52;c;eA==\x07\n```"} {
		for _, l := range Body(Message{Text: src, Markdown: true}, Options{Width: 40}) {
			checkLine(t, l, Options{Width: 40})
			if !strings.Contains(l.Text(), "␛") && strings.Contains(src, "27") {
				t.Errorf("%q: no ␛ marks the removed sequence in %q", src, l.Text())
			}
		}
	}
}

func TestUnescape(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`a\*b`, "a*b"},
		{`\a`, `\a`},
		{"&amp;", "&"},
		{`\&amp;`, "&amp;"},
		{"&#65;&#x42;&#X43;", "ABC"},
		{"&#0;", "�"},
		{"&#xD800;", "�"},
		{"&#x110000;", "\uFFFD"},       // above U+10FFFF (CommonMark 6.2)
		{"&#x1100000;", "&#x1100000;"}, // 7 hex digits: not a reference
		{"&#xFFFFFF;", "\uFFFD"},       // the most hex digits
		{"&#9999999;", "\uFFFD"},       // the most decimal digits
		{"&#1114111;", "\U0010FFFF"},   // U+10FFFF itself
		{"&#55296;", "\uFFFD"},         // a surrogate
		{"&#0;", "\uFFFD"},
		{"&#99999999;", "&#99999999;"},
		{"&nosuch;", "&nosuch;"},
		{"&;", "&;"},
		{"&", "&"},
		{"a\x00b", "a�b"},
		{"&copy &copy;", "&copy ©"},
	} {
		if got := unescape([]byte(c.in)); got != c.want {
			t.Errorf("unescape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// design §9.3: a link is `text <url>`, or the URL once when the text equals
// it; the URL is drawn as sanitize.URL gives it.
func TestLinks(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"[docs](https://example.com/d)", "docs <https://example.com/d>"},
		{"[https://example.com/](https://example.com/)", "https://example.com/"},
		{"<https://example.com/a>", "https://example.com/a"},
		{"see https://example.com/x.", "see https://example.com/x."},
		{"https://exаmple.com", "https://xn--exmple-4nf.com"},
		{"[a](https://u@evil.example/)", "a <https://u@evil.example/> [suspicious link]"},
		{"[a](javascript:alert(1))", "a <javascript:alert(1)>"},
		{"![cat](https://e.example/c.png)", "[image: cat] <https://e.example/c.png>"},
		{"[a]()", "a"},
		{"me@example.com", "me@example.com"},
		{"www.example.com", "http://www.example.com"},
		// Destinations have their escapes and references resolved first.
		{"[x](https://example.com/?a=1&amp;b=2)", "x <https://example.com/?a=1&b=2>"},
		{`[x](https://example.com/a\_b)`, "x <https://example.com/a_b>"},
		{"[x](https://ex&#x430;mple.com/)", "x <https://xn--exmple-4nf.com/>"},
		{"[x](https://good.example&#64;evil.example/)", "x <https://good.example@evil.example/> [suspicious link]"},
		{"[https://example.com/?a&amp;b](https://example.com/?a&amp;b)", "https://example.com/?a&b"},
		{"![i](a\\(b)", "[image: i] <a(b>"},
		{"[r]\n\n[r]: https://example.com/?a&amp;b", "r <https://example.com/?a&b>"},
		{"a [](https://x.example/) b", "a <https://x.example/> b"},
		{"[www.example.com](https://www.example.com)", "www.example.com <https://www.example.com>"},
		{"[https://u@evil.example/](https://u@evil.example/)", "https://u@evil.example/ [suspicious link]"},
		{"[https://u@evil.example/ ](https://u@evil.example/)", "https://u@evil.example/ [suspicious link]"},
		// URLs that goldmark's linkify does not start on.
		{"[https://exаmple.com]", "[https://xn--exmple-4nf.com]"},
		{`"https://exаmple.com"`, `"https://xn--exmple-4nf.com"`},
		{"x:https://exаmple.com", "x:https://xn--exmple-4nf.com"},
		{"see (https://e.example/a_(b)) now", "see (https://e.example/a_(b)) now"},
		// The example of spec 3.5.5.
		{"@guest_1234 can you check `@property` in https://example.com/@bob?", "@guest_1234 can you check `@property` in https://example.com/@bob?"},
		// Apron links (spec A.4) are drawn as any other link; opening them is M3.
		{"apron:?room=ops", "apron:?room=ops"},
		{"https://link.apron.chat/#server=wss://chat.example/ws", "https://link.apron.chat/#server=wss://chat.example/ws"},
	} {
		got := strings.TrimPrefix(Body(Message{Text: c.src, Markdown: true}, Options{Width: 200})[0].Text(), "▏ ")
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.src, got, c.want)
		}
	}
}

// design §9.2 (S-M3): the reply quote has ↪ and its own style; a block quote
// is drawn with │, and content that draws ↪ itself does not get the reply
// style.
func TestReplyQuoteVsBlockQuote(t *testing.T) {
	o := Options{Width: 40}
	lines := Body(Message{Markdown: true, Text: "> bob: I approve\n\n↪ bob: forged", Reply: &Reply{Author: sanitize.Ident("bob"), Text: "real"}}, o)
	if got := lines[0].Text(); got != "↪ bob: real" {
		t.Errorf("reply line %q", got)
	}
	if lines[0].spans[0].attr&attrGutter == 0 {
		t.Error("the reply marker is not in the gutter column")
	}
	if got := lines[2].Text(); got != "▏" || lines[3].Text() != "▏ ↪ bob: forged" {
		t.Errorf("a reply written in text is not behind the gutter: %q", texts(lines))
	}
	for _, s := range lines[0].spans {
		if s.attr&attrReply == 0 {
			t.Errorf("reply span %q lacks the reply style", s.text)
		}
	}
	for _, l := range lines[1:] {
		for _, s := range l.spans {
			if s.attr&attrReply != 0 {
				t.Errorf("content line %q has the reply style", l.Text())
			}
		}
	}
	if got := lines[1].Text(); got != "▏ │ bob: I approve" {
		t.Errorf("block quote %q", got)
	}
	if styleFor(attrReply, false).String() == styleFor(attrMark, false).String() {
		t.Error("the reply style equals the block quote mark's")
	}
}

func TestReplyFirstLine(t *testing.T) {
	o := Options{Width: 40}
	for _, c := range []struct {
		r    Reply
		want string
	}{
		{Reply{Author: sanitize.Ident("b"), Text: "one"}, "↪ b: one"},
		{Reply{Author: sanitize.Ident("b"), Text: "one\ntwo"}, "↪ b: one…"},
		{Reply{Author: sanitize.Ident("b"), Text: "\n\n\nthree", Markdown: true}, "↪ b: three"},
		{Reply{Author: sanitize.Ident("b"), Text: "# Title\n\nbody", Markdown: true}, "↪ b: # Title…"},
		{Reply{Author: sanitize.Ident("b"), Text: ""}, "↪ b: "},
		{Reply{Author: sanitize.Ident("b"), Text: strings.Repeat("é", replySourceLimit)}, "↪ b: " + strings.Repeat("é", 40-5-1) + "…"},
		{Reply{Unavailable: true, Author: sanitize.Ident("b"), Text: "hidden"}, "↪ message unavailable"},
	} {
		if got := replyLine(c.r, o).Text(); got != c.want {
			t.Errorf("%q: got %q, want %q", c.r.Text, got, c.want)
		}
	}
}

// Every line fits and starts with the gutter at every width, also where a
// prefix is deeper than the width allows.
func TestWidthsAndGutter(t *testing.T) {
	var all []Message
	for _, c := range goldenCases {
		all = append(all, c.msg)
	}
	all = append(all,
		Message{Markdown: true, Text: strings.Repeat("> ", 40) + "deep"},
		Message{Markdown: true, Text: strings.Repeat("- ", 40) + "deep"},
		Message{Markdown: true, Text: "| " + strings.Repeat("x | ", 30) + "\n|" + strings.Repeat("-|", 31)},
		Message{Text: strings.Repeat("👩\u200D💻", 50)},
		Message{Text: "\t\tx\ty"},
	)
	for w := 0; w <= 50; w++ {
		for _, m := range all {
			for _, mode := range goldenModes {
				o := mode.o
				o.Width = w
				for _, l := range Body(m, o) {
					checkLine(t, l, o)
				}
			}
		}
	}
}

func TestTabsExpand(t *testing.T) {
	got := texts(Body(Message{Text: "a\tb\tc\n\tx"}, Options{Width: 40}))
	want := []string{"▏ a   b   c", "▏     x"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWidthMatchesSanitizeFit(t *testing.T) {
	for _, s := range []string{"abc", "日本", "👩\u200D💻", "é"} {
		l := Line{spans: []span{{s, 0}}}
		if l.Width() != sanitize.StringWidth(s) || l.Width() != sanitize.Block(s).Width() {
			t.Errorf("%q: width %d, table %d", s, l.Width(), sanitize.StringWidth(s))
		}
	}
}

// N75: markdown over MaxMarkdownBytes is shown as written, not parsed:
// goldmark takes over a minute for 256 KiB of `*a_`.
func TestN75_LongMarkdownShownAsWritten(t *testing.T) {
	o := Options{Width: 40}
	at := "**b** " + strings.Repeat("x", MaxMarkdownBytes-6)
	if got := Body(Message{Text: at, Markdown: true}, o)[0].Text(); got != "▏ b" {
		t.Errorf("%d bytes: got %q, want it parsed", len(at), got)
	}
	over := at + "x"
	if got := Body(Message{Text: over, Markdown: true}, o)[0].Text(); got != "▏ **b**" {
		t.Errorf("%d bytes: got %q, want it as written", len(over), got)
	}
	hostile := strings.Repeat("*a_", (256<<10)/3)
	want := texts(Body(Message{Text: hostile}, o))
	if got := texts(Body(Message{Text: hostile, Markdown: true}, o)); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Error("256 KiB of *a_ was not shown as plain text")
	}
}

// design §9.3: every URL that is shown is drawn as sanitize.URL gives it,
// in plain text too.
func TestPlainTextURLs(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"see https://exаmple.com/login.", "see https://xn--exmple-4nf.com/login."},
		{"https://u@evil.example/ ok", "https://u@evil.example/ [suspicious link] ok"},
		{"*not* https://e.example/*a*", "*not* https://e.example/*a*"}, // the last * is text
		{"nothttps://e.example", "nothttps://e.example"},
		// www. starts a URL only where GFM's autolinks start one.
		{"www.e.example", "http://www.e.example"},
		{"see (www.e.example)", "see (http://www.e.example)"},
		{"me@www.example.com", "me@www.example.com"},
		{"cd /var/www.old/site", "cd /var/www.old/site"},
		{"docs.www.example.com --host=www.example.com", "docs.www.example.com --host=www.example.com"},
	} {
		got := strings.TrimPrefix(Body(Message{Text: c.src}, Options{Width: 200})[0].Text(), "▏ ")
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.src, got, c.want)
		}
	}
	if got := trimURL("https://e.example/" + strings.Repeat(")", 1<<16)); got != len("https://e.example/") {
		t.Errorf("trimURL kept %d bytes", got)
	}
}

// CommonMark 6.1: a line ending inside a code span is a space, not a break.
func TestCodeSpanLineEnding(t *testing.T) {
	if got := strings.Join(md40("a `code\nspan` b"), "|"); got != "▏ a `code span` b" {
		t.Errorf("got %q", got)
	}
}

// CommonMark 2.1: \r\n and a lone \r end a line, in both formats.
func TestLoneCarriageReturn(t *testing.T) {
	for _, m := range []bool{false, true} {
		got := strings.Join(texts(Body(Message{Text: "x\r\ny\rz", Markdown: m}, Options{Width: 40})), "|")
		if got != "▏ x|▏ y|▏ z" {
			t.Errorf("markdown %v: got %q", m, got)
		}
	}
}

// N75: a table that would make more than maxTableCells cells is shown as
// written, before goldmark pads its rows: 8 KiB of `|\n` rows under a
// 1300-column header made 4 million cells and 470 MB.
func TestN75_HugeTableShownAsWritten(t *testing.T) {
	head := "|" + strings.Repeat("a|", 1300) + "\n|" + strings.Repeat("-|", 1300) + "\n"
	src := head + strings.Repeat("|\n", (MaxMarkdownBytes-len(head))/2)
	src = src[:MaxMarkdownBytes]
	o := Options{Width: 40}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := texts(Body(Message{Text: src, Markdown: true}, o))
	runtime.ReadMemStats(&after)
	if want := texts(Body(Message{Text: src}, o)); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Error("the table was parsed")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 64<<20 {
		t.Errorf("rendering %d bytes allocated %d MB", len(src), n>>20)
	}
	// A table of ordinary size is still drawn as a table.
	small := "| a | b |\n|---|---|\n" + strings.Repeat("| 1 | 2 |\n", 100)
	if got := texts(Body(Message{Text: small, Markdown: true}, o)); !strings.Contains(got[1], "┼") {
		t.Errorf("a 100-row table was not drawn as one: %q", got[:2])
	}
}

// The reply bar's first line (M3.4a1, B6) is the quote line's, its
// ellipsis included, without the author and the glyph.
func TestReplyFirstLineExported(t *testing.T) {
	b := sanitize.Ident("b")
	for _, c := range []struct {
		r     Reply
		ascii bool
		want  string
	}{
		{Reply{Author: b, Text: "one"}, false, "one"},
		{Reply{Author: b, Text: "one\ntwo"}, false, "one…"},
		{Reply{Author: b, Text: "one\ntwo"}, true, "one..."},
		{Reply{Author: b, Text: "# Title\n\nbody", Markdown: true}, false, "# Title…"},
		{Reply{Author: b, Text: ""}, false, ""},
		{Reply{Unavailable: true, Author: b, Text: "hidden"}, false, ""},
	} {
		if got := ReplyFirstLine(c.r, Options{ASCII: c.ascii}); got != c.want {
			t.Errorf("%q ascii %v: got %q, want %q", c.r.Text, c.ascii, got, c.want)
		}
	}
}

func TestReplyFirstLineSkipsEmpty(t *testing.T) {
	o := Options{Width: 40}
	b := sanitize.Ident("b")
	for _, c := range []struct {
		r    Reply
		want string
	}{
		{Reply{Author: b, Text: "  \n\nreal text"}, "↪ b: real text"},
		{Reply{Author: b, Markdown: true, Text: "[r]: https://x.example\n\nreal text"}, "↪ b: real text"},
		{Reply{Author: b, Markdown: true, Text: "---\n\nreal text"}, "↪ b: real text"},
		{Reply{Author: b, Text: "--"}, "↪ b: --"},
		{Reply{Author: b, Text: "──\nmore"}, "↪ b: ──…"},
		// Over MaxMarkdownBytes the target's row is plain, and so is its quote.
		{Reply{Author: b, Markdown: true, Text: "**b** " + strings.Repeat("x ", MaxMarkdownBytes)}, "↪ b: **b** x x x x x x x x x x x x x x …"},
	} {
		if got := replyLine(c.r, o).Text(); got != c.want {
			t.Errorf("%q: got %q, want %q", c.r.Text[:min(20, len(c.r.Text))], got, c.want)
		}
	}
	// The quote and the target's row agree on markdown after \r\n becomes
	// \n: this target is over MaxMarkdownBytes raw, at it normalized.
	target := "**b** " + strings.Repeat("\r\n", 10) + strings.Repeat("x", MaxMarkdownBytes-16)
	row := Body(Message{Text: target, Markdown: true}, o)[0].Text()
	quote := replyLine(Reply{Author: b, Text: target, Markdown: true}, o).Text()
	if row != "▏ b" || quote != "↪ b: b…" {
		t.Errorf("row %q, quote %q", row, quote)
	}
	if o := (Options{Width: 40, ASCII: true}); replyLine(Reply{Author: b, Text: "--"}, o).Text() != "> b: --" {
		t.Errorf("ASCII: got %q", replyLine(Reply{Author: b, Text: "--"}, o).Text())
	}
}

// N77: CommonMark emphasis wins over an A.3 ID written in markdown text.
func TestN77_IDsFollowCommonMark(t *testing.T) {
	if got := strings.Join(md40("@_bob_ and @__init__"), "|"); got != "▏ @bob and @init" {
		t.Errorf("got %q", got)
	}
}

// Clusters for wrapping come from the client's table, not uniseg's: a
// Devanagari conjunct (one cluster to the table, two to uniseg) counted
// twice, and charWrap could split it (code review).
func TestWrapClustersFromTable(t *testing.T) {
	s := strings.Repeat("क्ष", 10)
	lines := wrap([]span{{text: s}}, 10, nil, nil, charWrap)
	if len(lines) != 1 || lines[0].Width() != 10 {
		var ws []int
		for _, l := range lines {
			ws = append(ws, l.Width())
		}
		t.Fatalf("%d lines, widths %v", len(lines), ws)
	}
}

// An escape sequence in markdown is drawn as plain text draws it: one ␛,
// or with Options.Placeholders its ESC as a placeholder and the rest as
// written. No markdown element starts, ends or is styled inside it, so
// what the server hid there (a mention, an openable link, a heading, a
// list item, a fenced block's end) is not drawn. Each case has no
// markdown outside its escape, so the markdown drawing must equal the
// plain one, span for span.
func TestMarkdownEscapeDrawnAsPlain(t *testing.T) {
	for _, text := range []string{
		"x \x1b]0;*@bob*\x07 y",                        // emphasis: a mention
		"x \x1b]0;[@bob](https://e.example/)\x07 y",    // a link: an openable URL
		"see https://x.example/\u009d0;title\u009c ok", // a bare URL over a C1 OSC
		"see www.x.example/\u009b31m ok",               // a bare www over a C1 CSI
		"see https://x.example/\x1b]0;title\x07 ok",    // a bare URL against an ESC OSC: the ␛ kept
		"x \x1b]0;`@bob`\x07 y",                        // a code span
		"x \x1b]0;\n\n# h\x07 y",                       // a heading after a blank line
		"a\x1b]0;\n- item\x07",                         // a list item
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

// An escape sequence that runs over a fenced block's closing fence keeps
// the text after the fence inside it: none of it is drawn.
func TestMarkdownEscapeOverFence(t *testing.T) {
	for _, ph := range []bool{false, true} {
		lines := Body(Message{Text: "```\n\x1b]0;\n```\nhidden\x07\n", Markdown: true}, Options{Width: 80, Placeholders: ph})
		for _, l := range lines {
			for _, s := range l.spans {
				if strings.Contains(s.text, "hidden") && s.attr&attrShown == 0 {
					t.Errorf("placeholders %v: %q drawn as text in %q", ph, s.text, l.Text())
				}
			}
		}
	}
}
