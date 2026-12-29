package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Terminal links (slice M3.10l, docs/briefs/M3.10l.md).

// linkRun is one OSC 8 link as a frame writes it: the row, its id and
// target, and the text it is around, without SGR.
type linkRun struct {
	row, col int
	id, url  string
	text     string
	// The row's text on each side of the run, without escape sequences.
	before, after string
}

var osc8RE = regexp.MustCompile("\x1b\\]8;id=([0-9]+);([^\x07]*)\x07(.*?)\x1b\\]8;;\x07")

// linkRuns is the links of a frame's content, row by row. It fails t when a
// row holds an OSC 8 sequence that is not a whole link.
func linkRuns(t testing.TB, content string) []linkRun {
	t.Helper()
	var out []linkRun
	for y, row := range strings.Split(content, "\n") {
		for _, x := range osc8RE.FindAllStringSubmatchIndex(row, -1) {
			before := ansi.Strip(row[:x[0]])
			out = append(out, linkRun{y, ansi.StringWidth(before), row[x[2]:x[3]], row[x[4]:x[5]],
				ansi.Strip(row[x[6]:x[7]]), before, ansi.Strip(row[x[1]:])})
		}
		if rest := osc8RE.ReplaceAllString(row, ""); strings.Contains(rest, "\x1b]8") {
			t.Errorf("row %d: a link not closed on its row: %q", y, rest)
		}
	}
	return out
}

// links is the frame's links: for each id, its target and the text of its
// runs together.
func frameLinks(t testing.TB, m *Shell) []linkRun {
	t.Helper()
	var out []linkRun
	at := map[string]int{}
	for _, r := range linkRuns(t, m.View().Content) {
		i, ok := at[r.id]
		if !ok {
			at[r.id] = len(out)
			out = append(out, r)
			continue
		}
		if out[i].url != r.url {
			t.Errorf("id %s on %q and %q", r.id, out[i].url, r.url)
		}
		out[i].text += r.text
	}
	for _, l := range out {
		if l.text != l.url {
			t.Errorf("link to %q shows %q", l.url, l.text)
		}
	}
	return out
}

func targets(t testing.TB, m *Shell) []string {
	t.Helper()
	var out []string
	for _, l := range frameLinks(t, m) {
		out = append(out, l.url)
	}
	return out
}

func wantTargets(t *testing.T, m *Shell, want ...string) {
	t.Helper()
	got := targets(t, m)
	slices.Sort(got)
	w := slices.Clone(want)
	slices.Sort(w)
	if !slices.Equal(got, w) {
		t.Errorf("links %q, want %q\n%s", got, w, plainScreen(m))
	}
}

func textRec(text string, markdown bool) rec {
	return rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text, markdown: markdown}
}

// longURL is an address of n bytes.
func longURL(n int) string {
	const head = "https://long.example/"
	return head + strings.Repeat("a", n-len(head))
}

// paneHolds reports whether the pane's rows, put together, hold url: every
// row's text after its gutter.
func paneHolds(m *Shell, url string) bool {
	var b strings.Builder
	for _, row := range strings.Split(plainScreen(m), "\n") {
		for _, g := range []string{"▏ ", "▶ "} {
			if _, after, ok := strings.Cut(row, "│ "+g); ok {
				b.WriteString(strings.TrimRight(after, " "))
			}
		}
	}
	return strings.Contains(b.String(), url)
}

// C1 (UX-N-b, V-UX-9, B6): wrapped over three rows, each piece has the
// whole address and one id, and the gutter is outside.
func TestTermLinksWrappedGolden(t *testing.T) {
	m := paneShell(Options{}, 60, 16, textRec(longURL(100), false))
	runs := linkRuns(t, m.View().Content)
	if len(runs) != 3 {
		t.Fatalf("%d pieces:\n%s", len(runs), plainScreen(m))
	}
	for _, r := range runs {
		if r.id != runs[0].id || r.url != longURL(100) || strings.ContainsAny(r.text, "▏│ ") {
			t.Errorf("piece %+v", r)
		}
	}
	golden.RequireEqual(t, screen(m))
}

// C2 (B1, B2): which addresses are links, in plain and markdown text.
func TestTermLinksWhich(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"bare", "see https://a.example/x now", []string{"https://a.example/x"}},
		{"text <url>", "[the docs](https://a.example/d)", []string{"https://a.example/d"}},
		{"semicolon", "https://a.example/a;b;c", []string{"https://a.example/a;b;c"}},
		{"www", "www.a.example", []string{"http://www.a.example"}},
		{"upper scheme", "HTTPS://a.example/", []string{"https://a.example/"}},
		{"suspicious", "https://chat.example@evil.example/", nil},
		{"file", "file:///etc/passwd", nil},
		{"mailto", "mailto:a@b.example", nil},
		{"apron host", "https://link.apron.chat/?server=x&room_id=y", nil},
		{"apron label", "[the room](https://link.apron.chat/?server=chat.example&room_id=o)", nil},
		{"text is an address", "[https://good.example/](https://a.example/d)", []string{"https://a.example/d"}},
		{"bold text is an address", "[**https://good.example/**](https://a.example/d)", []string{"https://a.example/d"}},
		{"text is the address", "[https://a.example/d](https://a.example/d)", []string{"https://a.example/d"}},
		{"image", "![build](https://img.example/b.svg)", []string{"https://img.example/b.svg"}},
		{"image linked", "[![build](https://img.example/b.svg)](https://ci.example/x)",
			[]string{"https://img.example/b.svg", "https://ci.example/x"}},
		{"image linked, bold in it", "[**![build](https://img.example/b.svg)**](https://ci.example/x)",
			[]string{"https://img.example/b.svg", "https://ci.example/x"}},
		{"image linked, bold around it", "**[![build](https://img.example/b.svg)](https://ci.example/x)**",
			[]string{"https://img.example/b.svg", "https://ci.example/x"}},
		{"image linked, no alt", "[![](https://img.example/b.svg)](https://ci.example/x)",
			[]string{"https://img.example/b.svg", "https://ci.example/x"}},
		{"image linked to itself", "[![build](https://img.example/b.svg)](https://img.example/b.svg)",
			[]string{"https://img.example/b.svg", "https://img.example/b.svg"}},
		{"image linked, its alt an address", "[![https://good.example/](https://img.example/b.svg)](https://ci.example/x)",
			[]string{"https://img.example/b.svg", "https://ci.example/x"}},
		// Drawn after a ␛, without the look of a link; o opens it too.
		{"after an escape sequence", "\x1b[31mhttps://a.example/", []string{"https://a.example/"}},
		// Nothing else is drawn for a link with no target.
		{"text with no target", "[https://a.example/]()", []string{"https://a.example/"}},
		{"text with an empty target", "[see **https://a.example/** now](<>)", []string{"https://a.example/"}},
		{"text with a blank target", "[https://a.example/](  )", []string{"https://a.example/"}},
		{"text with a target that draws nothing", "[https://a.example/](&#8203;)", nil}, // `text <>`
		{"text with no target, an image", "[https://a.example/ ![b](https://img.example/)]()", []string{"https://a.example/", "https://img.example/"}},
		{"code span", "run `https://a.example/`", nil},
		{"code block", "```\nhttps://a.example/\n```", nil},
	} {
		for _, md := range []bool{false, true} {
			if !md && (strings.Contains(tc.name, "text") || strings.HasPrefix(tc.name, "code") || strings.HasPrefix(tc.name, "image") || tc.name == "apron label") {
				continue // markdown's forms
			}
			t.Run(fmt.Sprintf("%s markdown=%v", tc.name, md), func(t *testing.T) {
				m := paneShell(Options{}, 100, 20, textRec(tc.text, md))
				wantTargets(t, m, tc.want...)
			})
		}
	}
	// Only the address, not the text or the brackets.
	m := paneShell(Options{}, 100, 20, textRec("[the docs](https://a.example/d)", true))
	for _, r := range linkRuns(t, m.View().Content) {
		if r.text != "https://a.example/d" {
			t.Errorf("linked %q", r.text)
		}
	}
}

// C3 (B1): with and without a browser on this machine.
func TestTermLinksBrowser(t *testing.T) {
	b := &browser{}
	for name, o := range map[string]Options{"none": {}, "browser": {Browser: b.option()}} {
		m := paneShell(o, 100, 20, textRec("https://a.example/", false))
		if got := targets(t, m); !slices.Equal(got, []string{"https://a.example/"}) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if len(b.got) != 0 {
		t.Errorf("opened %q", b.got)
	}
}

// C4 (B2): a thread, a server notice, a command's answer and an unsent
// message have links; the v view, a reply quote, the status bar and the
// server panel's description have none.
func TestTermLinksWhere(t *testing.T) {
	const u = "https://a.example/"
	t.Run("thread", func(t *testing.T) {
		m, _, _ := threadView("dep", deployThread)
		feed(m, replyView(m, textRec(u, false)))
		wantTargets(t, m, u)
	})
	t.Run("server notice", func(t *testing.T) {
		m := paneShell(Options{}, 100, 20)
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			RoomID: "g", From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some("see " + u)}}}})
		wantTargets(t, m, u)
	})
	t.Run("command answer", func(t *testing.T) {
		m := paneShell(Options{}, 100, 20)
		feed(m, privateNotice("see "+u))
		wantTargets(t, m, u)
	})
	t.Run("unsent", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, outboxOf(post(1, u, client.Queued)))
		wantTargets(t, m, u)
	})
	t.Run("v view", func(t *testing.T) {
		m, _ := copyShell(Options{}, 100, 30, textRec(u, false))
		keys(m, "up", "v")
		if m.top() != modeView {
			t.Fatal("no view")
		}
		wantTargets(t, m)
	})
	t.Run("reply quote", func(t *testing.T) {
		target := textRec("root "+u, false)
		reply := rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "yes",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(target.id)}}}
		m := paneShell(Options{}, 100, 30, target, reply)
		runs := linkRuns(t, m.View().Content)
		if len(runs) != 1 || strings.Count(plainScreen(m), u) != 2 {
			t.Errorf("%d links:\n%s", len(runs), plainScreen(m))
		}
	})
	t.Run("status bar", func(t *testing.T) {
		m := paneShell(Options{}, 100, 20)
		feed(m, serverMsg{0, client.Notice{Text: "see " + u}})
		if !strings.Contains(plainScreen(m), u) {
			t.Fatalf("not drawn:\n%s", plainScreen(m))
		}
		rows := strings.Split(m.View().Content, "\n")
		if last := rows[len(rows)-1]; strings.Contains(last, "\x1b]8") {
			t.Errorf("the status bar links: %q", last)
		}
	})
	t.Run("server panel", func(t *testing.T) {
		m := paneShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example", Description: "see " + u}}})
		keys(m, "f3")
		if !strings.Contains(plainScreen(m), u) {
			t.Fatalf("not drawn:\n%s", plainScreen(m))
		}
		wantTargets(t, m)
	})
}

// C6 (B1, B2): the o view: a wrapped address is one link; an Apron link, a
// #room_id and a [suspicious link] have none.
func TestTermLinksOView(t *testing.T) {
	long := longURL(150)
	m := linksOn(t, Options{}, 60, 30, mdRec(long+" https://link.apron.chat/?server=x&room_id=y https://chat.example@evil.example/ #o"))
	wantTargets(t, m, long)
	runs := linkRuns(t, m.View().Content)
	if len(runs) < 3 {
		t.Errorf("%d pieces:\n%s", len(runs), plainScreen(m))
	}
	for _, r := range runs {
		if r.id != runs[0].id {
			t.Errorf("ids differ: %+v", runs)
		}
	}
}

// C7 (B3): an address scrolled partly out at the top and the bottom of the
// pane and of the o view, folded, or partly under a popup has no link on
// any row; with all of it shown it has.
func TestTermLinksPartly(t *testing.T) {
	long := longURL(300)
	t.Run("pane scroll", func(t *testing.T) {
		recs := []rec{textRec(long, false)}
		for i := range 20 {
			recs = append(recs, rec{id: at(4, 15, i), from: "ada", name: "Ada", text: "filler"})
		}
		before := []rec{{id: at(4, 14, 0), from: "ada", name: "Ada", text: "first"}}
		for i := range 20 {
			before = append(before, rec{id: at(4, 14, 1+i), from: "ada", name: "Ada", text: "filler"})
		}
		m := paneShell(Options{}, 60, 14, append(before, recs...)...)
		seen := map[bool]bool{} // partly on screen, with and without its start
		// Down from the oldest, then up from the newest: each way shows
		// the address from another side.
		walk := append([]string{"esc", "g"}, slices.Repeat([]string{"j"}, 45)...)
		walk = append(walk, "G")
		walk = append(walk, slices.Repeat([]string{"k"}, 45)...)
		for _, k := range walk {
			keys(m, k)
			all := paneHolds(m, long)
			if !all && strings.Contains(plainScreen(m), "aaaaaaaa") {
				seen[strings.Contains(plainScreen(m), "https://long")] = true
			}
			got := targets(t, m)
			if all != (len(got) == 1) {
				t.Errorf("whole %v, links %q\n%s", all, got, plainScreen(m))
				return
			}
		}
		if !seen[true] || !seen[false] {
			t.Errorf("never partly or whole: %v", seen)
		}
	})
	t.Run("o view scroll", func(t *testing.T) {
		m := linksOn(t, Options{}, 60, 8, mdRec("https://a.example/ "+long))
		wantTargets(t, m, "https://a.example/") // the long one is cut below
		keys(m, "space")
		m.links.top = m.links.starts[1] + 1 // scrolled past the host line
		wantTargets(t, m, long)
		m.links.top = m.links.starts[1] + 2 // the first piece is above
		wantTargets(t, m)
	})
	t.Run("folded", func(t *testing.T) {
		// The fold ends in the middle of the address.
		u := longURL(600)
		text := strings.Repeat("line\n", 8) + u + strings.Repeat("\nline", 30)
		m := paneShell(Options{}, 100, 60, textRec(text, false))
		if !strings.Contains(plainScreen(m), "long.example") || paneHolds(m, u) {
			t.Fatalf("not folded inside it:\n%s", plainScreen(m))
		}
		wantTargets(t, m)
		keys(m, "esc", "enter", "1")
		wantTargets(t, m, u)
	})
	t.Run("popup", func(t *testing.T) {
		u := longURL(70)
		m := paneShell(Options{}, 100, 14, textRec(u, false))
		wantTargets(t, m, u)
		keys(m, "esc", "?")
		if !strings.Contains(plainScreen(m), "aaaa") {
			t.Fatalf("the popup covers all of it:\n%s", plainScreen(m))
		}
		wantTargets(t, m)
		keys(m, "esc", "esc")
		wantTargets(t, m, u)
	})
}

// C8 (B3): a whole address beside an open popup, and under a question in
// the bar, keeps its link.
func TestTermLinksBeside(t *testing.T) {
	const u = "https://a.example/"
	t.Run("popup", func(t *testing.T) {
		m := paneShell(Options{}, 200, 14, textRec(u, false))
		keys(m, "esc", "?")
		if m.top() != modeHelp {
			t.Fatal("no help")
		}
		wantTargets(t, m, u)
	})
	t.Run("question", func(t *testing.T) {
		m, _, _ := delShell(Options{}, 100, 30, rec{id: at(4, 14, 40), from: adaRec.from, name: adaRec.name, text: u})
		keys(m, "up", "d")
		if !m.asking() {
			t.Fatalf("no question:\n%s", plainScreen(m))
		}
		wantTargets(t, m, u)
	})
}

// C9 (B4): two addresses side by side have no link, on one row and where
// the row breaks between them, nor with only punctuation between them; with a
// space between them both do. With a > alone, or another bracket or a quote,
// the first has the second's letters past it, and none (B11).
func TestTermLinksSideBySide(t *testing.T) {
	const a, b = "https://good.example/?u=", "https://evil.example/"
	for _, w := range []int{200, 46, 30} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			m := paneShell(Options{}, w, 30, textRec("<"+a+"><"+b+">", true))
			wantTargets(t, m)
			m = paneShell(Options{}, w, 30, textRec("<"+a+"> <"+b+">", true))
			wantTargets(t, m, a, b)
			m = paneShell(Options{}, w, 30, textRec(a+">"+b, false))
			wantTargets(t, m, b)
		})
	}
	// Where the row breaks right between the two.
	const c = "https://good.example/"
	broken := 0
	for w := 30; w <= 60; w++ {
		m := paneShell(Options{}, w, 30, textRec("<"+c+"><"+b+">", true))
		rows := strings.Split(plainScreen(m), "\n")
		for i, row := range rows[:len(rows)-1] {
			if strings.HasSuffix(strings.TrimRight(row, " │"), " "+c) && strings.Contains(rows[i+1], " "+b) {
				broken++
				wantTargets(t, m)
			}
		}
	}
	if broken == 0 {
		t.Error("no width breaks the row between the two")
	}
	// With only characters that draw nothing between them they still read
	// as one.
	for _, inv := range invisible {
		// In the second the first address ends in none of B11's characters.
		for _, text := range []string{"<" + a + ">" + inv + "<" + b + ">", "<https://good.example/->" + inv + "<" + b + ">"} {
			for _, w := range []int{100, 46} {
				if got := targets(t, paneShell(Options{}, w, 30, textRec(text, true))); len(got) != 0 {
					t.Errorf("%q at %d: links %q", text, w, got)
				}
			}
		}
	}
	// Nor does ASCII punctuation between them part them, or a run of it, or
	// what looks like it (B12); a bracket or a quote leaves the second its link.
	for _, tc := range []struct {
		between string // as markdown
		want    []string
	}{
		{"-", nil}, {".", nil}, {"\\_", nil}, {"\\~", nil}, {"+", nil}, {":", nil}, {";", nil}, {",", nil},
		{"\\*", nil}, {"!", nil}, {"$", nil}, {"|", nil}, {"^", nil}, {"\\\\", nil},
		{":;,", nil}, {"-:", nil}, {":-", nil}, {"/:", nil}, {strings.Repeat(":", 40), nil},
		{":\u200b;", nil}, {":\u0301", nil}, {"**:**", nil}, {"：", nil}, {"；，", nil}, {"。", nil}, {"\u2024", nil}, {"\uff61", nil}, {"－", nil},
		{"(", []string{b}}, {")", []string{b}}, {"\\[", []string{b}}, {"\\]", []string{b}}, {"{", []string{b}}, {"}", []string{b}},
		{"\\>", []string{b}}, {"\"", []string{b}}, {"'", []string{b}}, {"\\`", []string{b}},
		{"):", []string{b}}, {":(", []string{b}}, {"＞", []string{b}}, {"）：", []string{b}},
		{"\\<", nil}, {":\\<", nil}, {"＜", nil}, // looked past before the second
		{" ", []string{c, b}}, {": ", []string{c, b}}, {" :", []string{c, b}}, {" -", []string{c}}, {"\u2215", []string{c, b}},
	} {
		text := "<" + c + ">" + tc.between + "<" + b + ">"
		for _, w := range []int{120, 46, 30} {
			got := targets(t, paneShell(Options{}, w, 30, textRec(text, true)))
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q at %d: links %q, want %q", text, w, got, tc.want)
			}
		}
	}
	// Nor does a link with no target, whose text alone is drawn.
	for _, text := range []string{
		"[https://good.example/login:]()<" + b + ">", "[https://good.example/login;]()<" + b + ">",
		"[" + c + "]():<" + b + ">", "[https://good.example/login:](<>)<" + b + ">",
		"[https://good.example/login:]()**<" + b + ">**", "[**https://good.example/login:**]()<" + b + ">",
		"<" + c + ">:[" + b + "]()", "[" + c + "]()[" + b + "]()",
		"| [https://good.example/login:]()<" + b + "> |\n|---|",
	} {
		if got := targets(t, paneShell(Options{}, 120, 30, textRec(text, true))); len(got) != 0 {
			t.Errorf("%q: links %q", text, got)
		}
	}
	wantTargets(t, paneShell(Options{}, 120, 30, textRec("["+c+"]() <"+b+">", true)), c, b)
	wantTargets(t, paneShell(Options{}, 120, 30, textRec("<"+c+">-<"+b+">", false)))
	wantTargets(t, paneShell(Options{}, 120, 30, textRec("<"+c+">:<"+b+">", false)), b)
	// Three in a row, and the one apart from them.
	wantTargets(t, paneShell(Options{}, 120, 30, textRec("<"+c+">:<"+b+">,<"+c+"> <"+a+">", true)), a)
	// o still lists both.
	m := linksOn(t, Options{}, 100, 30, mdRec("<"+a+"><"+b+">"))
	if got := listed(m); !slices.Equal(got, []string{a, b}) {
		t.Errorf("listed %q", got)
	}
}

// invisible are characters that the sanitizer keeps and that take no cell,
// raw and as markdown's references.
var invisible = []string{
	"\u200b", "\u2060", "\u00ad", "\u180e", "\u206a", "\u200b\u2060\u200b", "&#8203;", "&#x2060;",
}

// joiners are characters that take no cell but join the one before them.
// Where that is an address, the sanitizer draws a ◌ for them to join
// (NeedsBase), so there the two are visibly apart.
var joiners = []string{"\u200c", "\u200d", "\u034f", "\ufe0f", "\U000e0041", "&#8204;"}

// C10 (B11): an address with text against it that could read as part of it
// has no link, whatever the style of that text; other text beside it changes
// nothing. o still lists it.
func TestTermLinksAgainst(t *testing.T) {
	const u = "https://a.example/x"
	type c struct {
		text   string
		md     bool
		linked bool
	}
	var cases []c
	// Each character the rule names, before and after. In markdown the
	// brackets of <url> are not drawn, so the two stand together.
	for _, ch := range []string{"a", "Z", "7", "/", "?", "#", "=", "&", "@", "%"} {
		cases = append(cases, c{ch + "<" + u + ">", true, false}, c{"<" + u + ">" + ch, true, false},
			c{"<" + u + ">" + ch, false, false}, c{"<" + u + ">)." + ch, false, false})
	}
	for _, md := range []bool{false, true} {
		for _, text := range []string{
			"<" + u + ">.evil.example", "<" + u + ">).evil.example",
			"good.example/?u=<" + u + ">",
		} {
			cases = append(cases, c{text, md, false})
		}
		for _, text := range []string{
			u + ".", u, "(" + u + ")", "[" + u + "]", "\"" + u + "\"", "'" + u + "'",
			"see:<" + u + ">", "see <" + u + "> now", "see\n<" + u + ">\nnow", "<" + u + ">, then",
			"é<" + u + ">é", "<" + u + ">…then", "“<" + u + ">”",
		} {
			cases = append(cases, c{text, md, true})
		}
	}
	for _, ch := range []string{"/", "?", "#", "=", "&", "@", "%"} {
		cases = append(cases, c{ch + u, false, false})
	}
	// These join only what comes after them.
	for _, ch := range []string{"-", ".", "\\_", "\\~", "+"} {
		cases = append(cases, c{"good.example/a" + ch + "<" + u + ">", true, false}, c{"see " + ch + "<" + u + ">", true, false},
			c{"<" + u + ">" + ch, true, true}, c{"<" + u + ">" + ch + " evil", true, true})
	}
	cases = append(cases, c{"good.example/a-<" + u + ">", false, false}, c{"a-:<" + u + ">", true, true},
		c{"good.example/;<" + u + ">", true, true})
	// What looks like an ASCII character is judged as it (B12).
	for _, md := range []bool{false, true} {
		cases = append(cases,
			c{"good.example\uff0f?u\uff1d<" + u + ">", md, false}, c{"good.example/a\uff0d<" + u + ">", md, false},
			c{"\uff21<" + u + ">", md, false}, c{"\uff1d\u0301<" + u + ">", md, false}, c{"\uff1d\u200b<" + u + ">", md, false},
			c{"good.example/?u=\uff1c<" + u + ">", md, false},
			c{"good.example\u3002<" + u + ">", md, false}, c{"good.example\u2024<" + u + ">", md, false},
			c{"<" + u + ">\uff0eevil.example", md, false}, c{"<" + u + ">\u3002evil.example", md, false},
			c{"good.example\uff61<" + u + ">", md, false}, c{"<" + u + ">\uff61evil.example", md, false}, c{"<" + u + ">\uff61", md, true},
			c{"<" + u + ">\u2024evil.example", md, false}, c{"<" + u + ">.\uff45vil", md, false},
			c{"<" + u + ">\uff09evil", md, false}, c{"<" + u + ">\uff0f", md, false},
			c{"see\uff1a<" + u + ">", md, true}, c{"\uff08<" + u + ">\uff09", md, true},
			c{"<" + u + ">\uff0e", md, true}, c{"<" + u + ">\u3002", md, true}, c{"<" + u + ">\u3002 evil", md, true},
			c{"good.example\u2215<" + u + ">", md, true}, c{"<" + u + ">\u2215evil", md, true})
	}
	cases = append(cases, c{"good.example/?u\uff1d" + u, false, false})
	// Across styles, with the marks as drawn: the ~~ of a struck one too.
	cases = append(cases,
		c{"**good**<" + u + ">", true, false}, c{"<" + u + ">**.evil**", true, false},
		c{"<" + u + ">*evil*", true, false}, c{"<" + u + ">`evil`", true, false},
		c{"**<" + u + ">**.evil", true, false}, c{"`good`<" + u + ">", true, true},
		c{"**(**<" + u + ">**)**", true, true}, c{"**-**<" + u + ">", true, false},
		c{"~~<" + u + ">~~", true, false}, c{"~~see <" + u + ">~~", true, true},
	)
	// What draws nothing between the two hides none of it.
	for i, inv := range append(slices.Clone(invisible), joiners...) {
		dotted := i >= len(invisible) // a ◌ is drawn after the address
		cases = append(cases,
			c{"good.example/?u=" + inv + "<" + u + ">", true, false},
			c{"good.example/?u=<" + inv + "<" + u + ">", true, false},
			c{"<" + u + ">" + inv + ".evil.example", true, dotted},
			c{"<" + u + ">." + inv + "evil.example", true, false},
			c{"**good**" + inv + "<" + u + ">", true, false},
			c{"see " + inv + "<" + u + ">" + inv + " now", true, true})
		if !strings.HasPrefix(inv, "&") {
			cases = append(cases, c{"good.example/?u=" + inv + "<" + u + ">", false, false})
		}
	}
	// A character with a mark on it is judged by the character.
	cases = append(cases,
		c{"good.example/?u=\u0301<" + u + ">", true, false}, c{"good.example/?u=\u0301<" + u + ">", false, false},
		c{"<" + u + ">.\u0301evil", true, false}, c{"see:\u0301<" + u + ">", true, true},
		c{"\u05d0\u05b0<" + u + ">", true, true})
	for _, tc := range cases {
		m := paneShell(Options{}, 100, 30, textRec(tc.text, tc.md))
		want := []string(nil)
		if tc.linked {
			want = []string{u}
		}
		if got := targets(t, m); !slices.Equal(got, want) {
			t.Errorf("%q markdown=%v: links %q, want %q\n%s", tc.text, tc.md, got, want, plainScreen(m))
		}
	}
	// Where the row breaks between the two.
	for _, w := range []int{46, 30} {
		wantTargets(t, paneShell(Options{}, w, 30, textRec("<"+u+">.evil.example", false)))
		wantTargets(t, paneShell(Options{}, w, 30, textRec("good.example/?u=<"+u+">", true)))
	}
	m := linksOn(t, Options{}, 100, 30, mdRec("<"+u+">.evil.example"))
	if got := listed(m); !slices.Equal(got, []string{u}) {
		t.Errorf("listed %q", got)
	}
}

// C11 (B5): 2,048 bytes is a link, 2,049 is not.
func TestTermLinksLongest(t *testing.T) {
	for n, linked := range map[int]bool{2048: true, 2049: false} {
		m := paneShell(Options{}, 200, 60, textRec(longURL(n), false))
		if !paneHolds(m, longURL(n)) {
			t.Fatalf("%d: not shown whole:\n%s", n, plainScreen(m))
		}
		if got := targets(t, m); (len(got) == 1) != linked {
			t.Errorf("%d bytes: %d links", n, len(got))
		}
	}
}

// C12 (B6): the same address twice in a message, and in two messages, has
// its own id each; no id holds a room, message or user ID.
func TestTermLinksIDs(t *testing.T) {
	const u = "https://a.example/"
	first, second := textRec(u+" and "+u, false), rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: u}
	m := paneShell(Options{}, 100, 30, first, second)
	got := frameLinks(t, m)
	ids := map[string]bool{}
	for _, l := range got {
		ids[l.id] = true
		if _, err := strconv.Atoi(l.id); err != nil || len(l.id) > 4 {
			t.Errorf("id %q is not our counter's", l.id)
		}
	}
	if len(got) != 3 || len(ids) != 3 {
		t.Errorf("links %+v", got)
	}
}

// C13 (B6): two draws with nothing changed give the same bytes.
func TestTermLinksStable(t *testing.T) {
	m := paneShell(Options{}, 60, 20, textRec(longURL(100)+" https://b.example/", false))
	first := m.View().Content
	if second := m.View().Content; second != first {
		t.Errorf("changed:\n%q\n%q", first, second)
	}
	m2, _ := outShell(Options{}, 100, 30)
	feed(m2, outboxOf(post(1, "https://c.example/", client.Queued)))
	first = m2.View().Content
	if second := m2.View().Content; second != first {
		t.Errorf("an unsent row's link changed:\n%q\n%q", first, second)
	}
}

// C16 (B5): on a screen full of the longest linked addresses, one below the
// other or side by side in a table, the links' bytes stay under the rows
// times one address and its id.
func TestTermLinksBytes(t *testing.T) {
	const w, h = 200, 60
	table := func(cols, n int) string {
		cell := strings.Repeat("| "+longURL(n)+" ", cols) + "|\n"
		return strings.Repeat("| a ", cols) + "|\n" + strings.Repeat("|---", cols) + "|\n" + cell
	}
	for _, tc := range []struct {
		name, text string
		md         bool
		links      int // the fewest there are
	}{
		{"a paragraph", strings.Repeat(longURL(maxTermLink)+"\n", 4), false, 4},
		{"a table of four", table(4, 1950), true, 1},
		{"a table of six", table(6, 900), true, 1},
		{"a table of short ones", table(6, 60), true, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := paneShell(Options{}, w, h, textRec(tc.text, tc.md))
			keys(m, "esc")
			if m.foldHint() != "" {
				keys(m, "enter", "1") // M4.1e2: Unfold
			}
			content := m.View().Content
			if got := targets(t, m); len(got) < tc.links {
				t.Errorf("%d links, want %d or more:\n%s", len(got), tc.links, plainScreen(m))
			}
			plain := len(osc8RE.ReplaceAllString(content, "$3"))
			if extra, bound := len(content)-plain, h*(maxTermLink+40); extra > bound {
				t.Errorf("%d bytes of links, bound %d", extra, bound)
			}
			if again := m.View().Content; again != content {
				t.Error("a second draw differs")
			}
		})
	}
}

// fuzzLinks draws text in a shell of the given size, scrolled and with a
// popup, with links on or off.
func fuzzLinks(text string, w, h, scroll, popup int, md, off bool) *Shell {
	m := paneShell(Options{LinksOff: off}, w, h, textRec(text, md), rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "after"})
	switch popup % 5 {
	case 1:
		keys(m, "esc", "?")
	case 2:
		keys(m, "ctrl+k")
	case 3:
		keys(m, "esc", "g", "o")
	case 4:
		keys(m, "esc", "g", "space")
	}
	for range scroll % 8 {
		keys(m, "j")
	}
	return m
}

// C14, C15 (B1, B3, B7, B9, B11): every link is an openable web address of
// printable ASCII that shows as it is, closed on its row, with nothing on its
// rows that reads as part of it; and without the links the screen is the one
// with terminal_links = false.
func FuzzTermLinks(f *testing.F) {
	f.Add("see https://a.example/x now", 60, 16, 0, 0, false)
	f.Add(longURL(300), 40, 10, 3, 1, false)
	f.Add("<https://a.example/><https://b.example/> [d](https://c.example/;x)", 44, 12, 1, 2, true)
	f.Add("https://a.example/ "+longURL(200), 50, 9, 2, 3, true)
	f.Add("https://chat.example@evil.example/ https://link.apron.chat/?a=b https://exаmple.com/", 72, 20, 0, 4, false)
	f.Add("https://a.example/"+hostile.All+" www.b.example", 60, 14, 0, 0, true)
	f.Add("a.example/?u=\u200b<https://b.example/> <https://c.example/>\u2060.d e=\u0301<https://f.example/>", 100, 30, 0, 0, true)
	f.Add("| <https://a.example/>\u200d<https://b.example/> | https://c.example/ |\n|---|---|\n| a\u00adhttps://d.example/ | b |", 100, 30, 0, 0, true)
	f.Add("a.example/?u=<https://b.example/> <https://c.example/>).d **e**<https://f.example/>", 46, 30, 0, 0, true)
	f.Add("<https://a.example/>-<https://b.example/> <https://c.example/>:;,<https://d.example/> x-<https://e.example/>", 120, 30, 0, 0, true)
	f.Add("a.example\uff0f?u\uff1d<https://b.example/> <https://c.example/>\uff0ed <https://e.example/>\u3002f \uff1c<https://g.example/>\uff1e", 120, 30, 0, 0, false)
	f.Add("[![b](https://a.example/b.svg)](https://b.example/x) \x1b[31mhttps://c.example/ ~~<https://d.example/>~~", 100, 30, 0, 0, true)
	f.Add("[https://a.example/x:]()<https://b.example/>", 100, 30, 0, 0, true)
	f.Add("a\uff61<https://b.example/> <https://c.example/>\uff61d", 100, 30, 0, 0, false)
	f.Fuzz(func(t *testing.T, text string, w, h, scroll, popup int, md bool) {
		w, h = 30+abs(w)%120, 8+abs(h)%40
		if len(text) > 4096 {
			return
		}
		m := fuzzLinks(text, w, h, abs(scroll), abs(popup), md, false)
		content := m.View().Content
		for _, r := range linkRuns(t, content) {
			// B4, B11 and B12, as far as the row shows it: a piece's
			// neighbors, but for what draws nothing.
			before := strings.TrimRight(lookAlike(r.before), "<")
			after := strings.TrimLeft(lookAlike(r.after), "!\"$'()*+,-.:;<>[\\]^_`{|}~")
			if beforeRE.MatchString(before) || afterRE.MatchString(after) {
				t.Errorf("text against %q: %q", r.url, r.before+r.text+r.after)
			}
		}
		for _, l := range frameLinks(t, m) {
			if !strings.HasPrefix(l.url, "http://") && !strings.HasPrefix(l.url, "https://") {
				t.Errorf("target %q", l.url)
			}
			for _, b := range []byte(l.url) {
				if b < 0x21 || b > 0x7e {
					t.Errorf("target %q has byte %#x", l.url, b)
				}
			}
			if !mayOpen(sanitize.URL(l.url)) {
				t.Errorf("target %q may not be opened", l.url)
			}
		}
		off := fuzzLinks(text, w, h, abs(scroll), abs(popup), md, true).View().Content
		if got := osc8RE.ReplaceAllString(content, "$3"); got != off {
			t.Errorf("without links:\n%q\nwith the setting off:\n%q", got, off)
		}
	})
}

// drawsNothing reports whether c takes no cell of its own.
func drawsNothing(c rune) bool {
	return unicode.Is(unicode.M, c) || sanitize.ClusterWidth(string(c)) == 0
}

// lookAlike is s without what draws nothing, and with each character that B12
// counts as an ASCII one as that one.
func lookAlike(s string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case drawsNothing(c):
			return -1
		case c >= '\uff01' && c <= '\uff5e':
			return c - '\uff01' + '!'
		case c == '\u3002' || c == '\uff61' || c == '\u2024':
			return '.'
		}
		return c
	}, s)
}

// beforeRE is text whose end reads as one with an address right after it: a
// character of B11, or another address with only punctuation after it (B4).
// afterRE is the same for the text after one, past its punctuation.
var (
	beforeRE = regexp.MustCompile("[a-zA-Z0-9/?#=&@%._~+-]$|\\bhttps?://[a-zA-Z0-9][^\\s<>\"'`()\\[\\]{}\\x7f-\\x{10ffff}]*$")
	afterRE  = regexp.MustCompile(`^[a-zA-Z0-9/?#=&@%]`)
)

func abs(n int) int {
	if n < 0 {
		return -(n + 1) // no overflow
	}
	return n
}

// C17 (S-M11): hostile text in and around an address, in the pane, the o
// view and a notice, passes hostile.Check.
func TestTermLinksHostile(t *testing.T) {
	text := "MARK1 https://a.example/" + hostile.All + "x " + hostile.All + " https://b.example/ " + hostile.All + " MARK2"
	m := paneShell(Options{}, 100, 40, textRec(text, false))
	plain := paneShell(Options{LinksOff: true}, 100, 40, textRec("x", false))
	allowed := hostile.Styles(plain.View().Content)
	check := func(where string, m *Shell) {
		t.Helper()
		ref := paneShell(Options{LinksOff: true}, 100, 40, textRec("https://a.example/", false))
		feed(ref, privateNotice("x https://c.example/"))
		keys(ref, "esc", "k")
		for s := range hostile.Styles(ref.View().Content) {
			allowed[s] = true
		}
		hostile.Check(t, where, m.View().Content, allowed)
		if !strings.Contains(plainScreen(m), "MARK") {
			t.Errorf("%s: no marker:\n%s", where, plainScreen(m))
		}
	}
	feed(m, privateNotice("https://c.example/"+hostile.All+" MARK3"))
	keys(m, "esc")
	if m.foldHint() != "" {
		keys(m, "enter", "1") // M4.1e2: Unfold
	}
	if len(targets(t, m)) == 0 {
		t.Fatalf("no links:\n%s", plainScreen(m))
	}
	check("pane", m)
	keys(m, "k", "o")
	if m.links == nil {
		t.Fatalf("no o view:\n%s", plainScreen(m))
	}
	for s := range hostile.Styles(m.View().Content) {
		allowed[s] = true
	}
	hostile.Check(t, "o view", m.View().Content, allowed)
	if !strings.Contains(plainScreen(m), "b.example") {
		t.Errorf("o view:\n%s", plainScreen(m))
	}
}

// C18 (B8): a click on a linked address selects its message.
func TestTermLinksClick(t *testing.T) {
	m := paneShell(Options{}, 100, 30, textRec("https://a.example/", false))
	runs := linkRuns(t, m.View().Content)
	if len(runs) != 1 {
		t.Fatalf("%d links", len(runs))
	}
	feed(m, tapAt(runs[0].col+3, runs[0].row)...)
	it := m.selItem()
	if it == nil || it.m.Body == nil || it.m.Body.Text == (proto.Body{}).Text {
		t.Fatalf("nothing selected:\n%s", plainScreen(m))
	}
}

// C20 (B9): links are there with the mouse off, without color and in ASCII.
func TestTermLinksOptions(t *testing.T) {
	for name, o := range map[string]Options{"mouse off": {MouseOff: true}, "no color": {NoColor: true}, "ascii": {ASCII: true, NoColor: true}} {
		m := paneShell(o, 100, 20, textRec("https://a.example/", false))
		if got := targets(t, m); !slices.Equal(got, []string{"https://a.example/"}) {
			t.Errorf("%s: %q", name, got)
		}
	}
	m := paneShell(Options{LinksOff: true}, 100, 20, textRec("https://a.example/", false))
	if c := m.View().Content; strings.Contains(c, "\x1b]8") {
		t.Errorf("off, but %q", c)
	}
}

// C19 (B9): r applies terminal_links at once, both ways, and the
// Preferences show it after mouse.
func TestPrefsReloadTerminalLinks(t *testing.T) {
	off, on := false, true
	val := &off
	next := func() PrefsReload {
		p, o := samplePrefs()
		p.TerminalLinks = val
		o.LinksOff, o.Prefs = !*val, p
		return PrefsReload{Opts: o}
	}
	m := prefsShell(reloadable(next), 100, 60)
	keys(m, "f2")
	s := text(m)
	mouse, links := strings.Index(s, " mouse "), strings.Index(s, "terminal_links")
	if mouse < 0 || links < mouse || !strings.Contains(s, "terminal_links true") {
		t.Fatalf("not after mouse as true:\n%s", s)
	}
	for _, v := range []*bool{&off, &on} {
		val = v
		run(m, keys(m, "r"))
		if m.opts.LinksOff == *v || !slices.Equal(m.prefsApplied, []string{"terminal_links"}) {
			t.Errorf("to %v: off %v, marked %q", *v, m.opts.LinksOff, m.prefsApplied)
		}
	}
}

// C21 (B10): the help's note, whole at 44 and 100 columns, under the group
// that lists o, and gone with the setting off; o's entry is as before.
func TestTermLinksHelp(t *testing.T) {
	const note = "Cmd-click or tap a web address to open it"
	for _, w := range []int{44, 100} {
		for _, off := range []bool{false, true} {
			m := paneShell(Options{LinksOff: off}, w, 200)
			keys(m, "esc", "?")
			var all []string
			for _, l := range m.helpRows(m.helpGeom(w, 200).inner) {
				all = append(all, strings.TrimSpace(ansi.Strip(l.styled(true, true))))
			}
			s := strings.Join(all, "\n")
			group := s[strings.Index(s, "Messages (Esc)"):]
			group, _, _ = strings.Cut(group, "\n\n")
			if !strings.Contains(group, "List the links") || strings.Contains(s, "List the links;") {
				t.Errorf("%d, off %v: o's entry:\n%s", w, off, group)
			}
			joined := strings.Join(strings.Fields(group), " ")
			if strings.Contains(joined, note) == off || strings.Contains(plainScreen(m), "Cmd-click") == off {
				t.Errorf("%d, off %v:\n%s", w, off, plainScreen(m))
			}
		}
	}
}
