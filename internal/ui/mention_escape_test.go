package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/render"
)

// N202: an @id that the pane draws inside a removed escape sequence (one ␛)
// is not sent in a message's body.mentions and is plain in the input; every
// other token is, as before (docs/briefs/fix-mention-inside-escape.md).
func TestN202_HiddenMentionNotSent(t *testing.T) {
	bob := []string{"bob"}
	long := " " + strings.Repeat("a ", render.MaxMarkdownBytes/2)
	for _, tc := range []struct {
		name, text string
		want       []string // the mentions sent
		drawn      []int    // the rune offsets of the highlighted tokens
	}{
		// Hidden: inside the sequence.
		{"OSC", "x &#27;]0;@bob&#7; y", nil, nil},
		{"C1 OSC", "x &#x9d;@bob&#x9c; y", nil, nil},
		{"open to the line's end", "use `&#27;]0;title` to set it, @bob", nil, nil},
		{"the @ is a CSI's final byte", "&#27;[@bob", nil, nil},
		{"the @ ends a two-byte escape", "&#27;@bob", nil, nil},
		{"after //", "//x &#27;]0;@bob&#7; y", nil, nil},
		{"hidden, then shown", "x &#27;]0;@bob&#7; @bob", bob, []int{19}},
		{"shown, then hidden", "@bob &#27;]0;@bob&#7;", bob, []int{0}},
		{"runes are not bytes", "é &#27;]0;é@bob&#7; é @bob", bob, []int{22}},
		// Shown, and sent as before.
		{"the reference is escaped", `\&#27;]0;@bob&#7;`, bob, []int{9}},
		{"on the line after an open one", "a &#27;]0;t\n@bob", bob, []int{12}},
		{"right after the sequence", "&#27;]0;t&#7;@bob", bob, []int{13}},
		{"a reference that starts none", "&#7; @bob", bob, []int{5}},
		// N75: drawn as written, so nothing is hidden.
		{"too long for markdown", "&#27;]0;@bob&#7;" + long, bob, []int{8}},
		{"too many table cells", "&#27;]0;@bob&#7;" + strings.Repeat("|", 900) + strings.Repeat("\n", 20) + "x", bob, []int{8}},
		// A.3: the @ follows the letter m in the text, so it is no token,
		// though the pane draws it right after the ␛.
		{"after a sequence that ends with a letter", "&#27;[1m@bob", nil, nil},
	} {
		m, s, _ := mentionShell(Options{}, 100, 30, "bob")
		m.draft, m.back = []rune(tc.text), 0
		var drawn []int
		for _, sp := range m.mentionSpans(m.draft) {
			drawn = append(drawn, sp.from)
		}
		if !slices.Equal(drawn, tc.drawn) {
			t.Errorf("%s: highlighted at %v, want %v", tc.name, drawn, tc.drawn)
		}
		// A draft that ends in an @ word opens the `@` popup, whose Enter
		// chooses; this is about what is sent.
		m.comp.closed = true
		keys(m, "enter")
		if len(s.posts) != 1 {
			t.Errorf("%s: %d posts, want 1", tc.name, len(s.posts))
			continue
		}
		if got := s.posts[0].Mentions; !slices.Equal(got, tc.want) {
			t.Errorf("%s: sent %q, want %q", tc.name, got, tc.want)
		}
	}
}

// N202 on an edit (N174: a save's mentions are the new text's).
func TestN202_EditHiddenMentionNotSent(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "x &#27;]0;@bob&#7; @cy", markdown: true, mentions: []string{"bob", "cy"}}
	m, _, l := editShell(Options{}, 100, 30, r, bobRec)
	withMembers(m, "bob", "ada", "cy")
	editOnAda(m)
	keys(m, typed(" ok")...)
	if sp := m.mentionSpans(m.draft); len(sp) != 1 || string(m.draft[sp[0].from:sp[0].to]) != "@cy" {
		t.Errorf("highlighted %v in %q, want @cy alone", sp, string(m.draft))
	}
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].mentions, []string{"cy"}) {
		t.Errorf("calls %+v, want one that mentions cy alone", l.calls)
	}
}

// N202, N75, N76: a message that is not markdown is drawn as written, and a
// save keeps its format, so an edit of one mentions every token it shows.
func TestN202_PlainEditKeepsEveryMention(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "x &#27;]0;@bob&#7; @cy", mentions: []string{"bob", "cy"}}
	m, _, l := editShell(Options{}, 100, 30, r, bobRec)
	withMembers(m, "bob", "ada", "cy")
	editOnAda(m)
	keys(m, typed(" ok")...)
	if sp := m.mentionSpans(m.draft); len(sp) != 2 {
		t.Errorf("highlighted %v in %q, want @bob and @cy", sp, string(m.draft))
	}
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].mentions, []string{"bob", "cy"}) {
		t.Errorf("calls %+v, want one that mentions bob and cy", l.calls)
	}
}

// N202: a save sends the format of the latest snapshot held, so one that
// another client changed while the edit is open decides, as the pane draws
// the message by it: the highlight and the mentions sent follow it.
func TestN202_EditFollowsFormatChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after bool // the format after the change is markdown
		want  []string
	}{
		{"markdown to plain", false, []string{"bob"}},
		{"plain to markdown", true, nil},
	} {
		r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "x &#27;]0;@bob&#7; y", markdown: !tc.after}
		m, _, l := editShell(Options{}, 100, 30, r, bobRec)
		withMembers(m, "bob", "ada")
		editOnAda(m)
		keys(m, typed(" ok")...)
		if sp := m.mentionSpans(m.draft); len(sp) != 1-len(tc.want) {
			t.Errorf("%s: highlighted %v before the change", tc.name, sp)
		}
		r.log, r.markdown = at(4, 14, 50), tc.after
		feed(m, replyView(m, r, bobRec))
		if sp := m.mentionSpans(m.draft); len(sp) != len(tc.want) {
			t.Errorf("%s: highlighted %v, want %d", tc.name, sp, len(tc.want))
		}
		keys(m, "enter")
		if len(l.calls) != 1 || !slices.Equal(l.calls[0].mentions, tc.want) {
			t.Errorf("%s: calls %+v, want one that mentions %q", tc.name, l.calls, tc.want)
		}
	}
}

// N202: a deleted snapshot says nothing about the format, so an edit still
// open on the message keeps the one it had.
func TestN202_DeletedEditKeepsItsFormat(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "x &#27;]0;@bob&#7; y", markdown: true}
	m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
	withMembers(m, "bob", "ada")
	editOnAda(m)
	keys(m, typed(" ok")...)
	r.log, r.extra = at(4, 14, 50), map[string]any{"deleted": true, "body": nil}
	feed(m, replyView(m, r, bobRec))
	if !m.editing() || !m.editGone() {
		t.Fatalf("editing %v, want an edit of a deleted message", m.editing())
	}
	if sp := m.mentionSpans(m.draft); len(sp) != 0 {
		t.Errorf("highlighted %v, want none", sp)
	}
}

// N202: an ID picked in the `@` list inside a sequence is written in the
// text and is no mention either, as one typed in full.
func TestN202_PickedHiddenMentionNotSent(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	keys(m, typed("x &#27;]0;@bo")...)
	keys(m, "enter") // the list's choice
	if got := string(m.draft); got != "x &#27;]0;@bob " || len(s.posts) != 0 {
		t.Fatalf("after the choice: draft %q, %d posts", got, len(s.posts))
	}
	if sp := m.mentionSpans(m.draft); len(sp) != 0 {
		t.Errorf("highlighted %v, want none", sp)
	}
	keys(m, "enter")
	if len(s.posts) != 1 || len(s.posts[0].Mentions) != 0 {
		t.Errorf("posts %+v, want one that mentions no one", s.posts)
	}
}

// N202: what is parsed as markdown is the text sent, so the line ends that
// Enter cuts from the draft's end do not stop an escape from hiding a token,
// however long they make the draft.
func TestN202_SentTextDecidesMarkdown(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	m.draft, m.back = []rune("&#27;]0;@bob&#7;"+strings.Repeat("\n", render.MaxMarkdownBytes)), 0
	if sp := m.mentionSpans(m.draft); len(sp) != 0 {
		t.Errorf("highlighted %v, want none", sp)
	}
	keys(m, "enter")
	if len(s.posts) != 1 || len(s.posts[0].Mentions) != 0 {
		t.Errorf("posts %d, want one that mentions no one", len(s.posts))
	}
}

// N202: only an escape hides a token. One in a link's title, which the pane
// leaves out too, is highlighted and sent.
func TestN202_LinkTitleMentionSent(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	m.draft, m.back = []rune(`see [it](https://e.example/ "@bob")`), 0
	if sp := m.mentionSpans(m.draft); len(sp) != 1 {
		t.Errorf("highlighted %v, want @bob", sp)
	}
	keys(m, "enter")
	if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"bob"}) {
		t.Errorf("posts %+v, want one that mentions bob", s.posts)
	}
}

// N202, N167: a command carries and highlights every token.
func TestN202_CommandKeepsEveryMention(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	const line = "/kick &#27;]0;@bob&#7; @cy"
	m.draft, m.back = []rune(line), 0
	if sp := m.mentionSpans(m.draft); len(sp) != 2 {
		t.Errorf("highlighted %v, want @bob and @cy", sp)
	}
	m.comp.closed = true
	keys(m, "enter")
	if len(s.cmds) != 1 || !slices.Equal(s.cmds[0].Mentions, []string{"bob", "cy"}) {
		t.Errorf("commands %+v, want one that carries bob and cy", s.cmds)
	}
}

// N202: the scan of a text with many sequences and tokens takes steps in
// proportion to its length. TestN202_RuneRangesLinear (internal/render)
// bounds the work of finding the ranges.
func TestN202_HiddenScanLinear(t *testing.T) {
	for _, unit := range []string{"&#27;]0;@a&#7; @b ", "&#27;[1m @a ", "&#27;]0;@a @a\n"} {
		rs := []rune(strings.Repeat(unit, render.MaxMarkdownBytes/len(unit)))
		hidden := hiddenFrom(rs, true)
		if len(hidden) < 100 {
			t.Fatalf("%q: %d ranges, want hundreds", unit, len(hidden))
		}
		steps := 0
		scanOutside(rs, hidden, nil, true, &steps)
		if bound := 4 * len(rs); steps > bound {
			t.Errorf("%q: %d steps for %d runes, want at most %d", unit, steps, len(rs), bound)
		}
	}
}

// N202: for any text the hidden ranges are in order, apart and inside the
// text in runes, and no token kept starts in one.
func FuzzMentionHidden(f *testing.F) {
	for _, s := range []string{
		"x &#27;]0;@bob&#7; @cy", "é\r\n&#27;]0;@bob\r\n@bob", "a\r&#x9d;@a&#x9c;",
		"\x1b]0;@a\x07@a", "\u009d@a", "&#27;[@a &#27;@a", `\&#27;]0;@a&#7;`, "\xff&#27;]0;@a", "&#27;]0;a\\&#7;\n\\&#7; @a",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		rs := []rune(text)
		hidden := render.EscapeRuneRanges(text, true)
		end := 0
		for _, h := range hidden {
			if h[0] < end || h[1] <= h[0] || h[1] > len(rs) {
				t.Fatalf("%q: ranges %v over %d runes", text, hidden, len(rs))
			}
			end = h[1]
		}
		_, spans := scanOutside(rs, hidden, nil, false, nil)
		for _, sp := range spans {
			for _, h := range hidden {
				if h[0] <= sp.from && sp.from < h[1] {
					t.Fatalf("%q: token %v kept inside %v", text, sp, h)
				}
			}
		}
	})
}
