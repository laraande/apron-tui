package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Mentions in message text (slice M3.3a3, docs/briefs/M3.3a3.md, B1 to
// B8, C1 to C13, C17).

// withAttr is the text of the spans of lines that have every attribute in a,
// each line's runs joined and the lines joined by "|".
func withAttr(lines []Line, a attr) []string {
	var out []string
	for _, l := range lines {
		var cur strings.Builder
		for _, s := range l.spans {
			if s.attr&a == a {
				cur.WriteString(s.text)
			} else if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		}
		if cur.Len() > 0 {
			out = append(out, cur.String())
		}
	}
	return out
}

func eq(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// plain is a Mentions listing ids, with no look-alike and no name.
func plain(ids ...string) *Mentions { return &Mentions{IDs: ids} }

func styledAs(t *testing.T, m Message, a attr, want ...string) {
	t.Helper()
	got := withAttr(Body(m, Options{Width: 80}), a)
	if !eq(got, want) {
		t.Errorf("%q: spans with %b: got %q, want %q", m.Text, a, got, want)
	}
}

// C1 (B1, B2, B3): a listed @bob is a mention; an unlisted @carol is not;
// a listed ID the text does not write styles nothing; the ID is drawn as
// written.
func TestMentionStyledFromListOnly(t *testing.T) {
	styledAs(t, Message{Text: "hi @bob and @carol", Mentions: plain("bob")}, attrMention, "@bob")
	styledAs(t, Message{Text: "hi @bob and @carol", Mentions: plain("bob", "carol")}, attrMention, "@bob", "@carol")
	styledAs(t, Message{Text: "hi bob and carol", Mentions: plain("bob")}, attrMention)
	styledAs(t, Message{Text: "hi @bob"}, attrMention)
	// Text of a markdown message, too.
	styledAs(t, Message{Text: "hi **@bob**", Markdown: true, Mentions: plain("bob")}, attrMention|attrBold, "@bob")
	lines := Body(Message{Text: "@u_42 swap", Mentions: plain("u_42")}, Options{Width: 80})
	if got := lines[0].Text(); got != "▏ @u_42 swap" {
		t.Errorf("drawn %q", got)
	}
}

// C2 (B2): the token at the @ is exactly the ID.
func TestMentionTokenRule(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"@bobby", nil},
		{"foo@bob", nil},
		{"@bob.", []string{"@bob"}},
		{"é@bob", []string{"@bob"}},
		{"(@bob)", []string{"@bob"}},
		{"@bob@ho", nil},
		{"x @bob, @bob", []string{"@bob", "@bob"}},
		{"https://x.example/@bob", nil},
		{"@alice+@bob", nil},
		{"alice+@bob", []string{"@bob"}},
	} {
		styledAs(t, Message{Text: tc.text, Mentions: plain("bob")}, attrMention, tc.want...)
	}
}

// C3 (B2, B4): an ID A.3 cannot write is found by its literal @<id>, and
// is marked.
func TestMentionOddIDs(t *testing.T) {
	cyr, zw := "\u0430lice", "ali\u200bce"
	info := func(id string) MentionInfo { return MentionInfo{Alike: true} }
	m := Message{Text: "hi @" + cyr + " and @" + zw + " and @" + cyr + "x", Mentions: &Mentions{IDs: []string{cyr, zw}, Info: info}}
	lines := Body(m, Options{Width: 80})
	if got, want := withAttr(lines, attrMention), []string{"@" + cyr, "@" + zw}; !eq(got, want) {
		t.Errorf("mentions %q, want %q", got, want)
	}
	if got := withAttr(lines, attrAlike); !eq(got, []string{"[≈] ", "[≈] "}) {
		t.Errorf("marks %q", got)
	}
}

// C4 (B3): yours is bold reverse (yellow with color); the SGR of each.
func TestMentionYouStyle(t *testing.T) {
	m := Message{Text: "@bob @sam", Mentions: &Mentions{IDs: []string{"bob", "sam"}, Info: func(id string) MentionInfo { return MentionInfo{You: id == "sam"} }}}
	for _, tc := range []struct {
		o        Options
		bob, sam string
	}{
		{Options{Width: 40}, "\x1b[1;36m@bob\x1b[m", "\x1b[1;7;33m@sam\x1b[m"},
		{Options{Width: 40, NoColor: true}, "\x1b[1m@bob\x1b[m", "\x1b[1;7m@sam\x1b[m"},
		{Options{Width: 40, ASCII: true}, "\x1b[1;36m@bob\x1b[m", "\x1b[1;7;33m@sam\x1b[m"},
		{Options{Width: 40, ASCII: true, NoColor: true}, "\x1b[1m@bob\x1b[m", "\x1b[1;7m@sam\x1b[m"},
	} {
		s := Body(m, tc.o)[0].Styled(tc.o)
		if !strings.Contains(s, tc.bob) || !strings.Contains(s, tc.sam) {
			t.Errorf("%+v: %q, want %q and %q", tc.o, s, tc.bob, tc.sam)
		}
	}
	styledAs(t, m, attrMention|attrYou, "@sam")
}

// alikeOf marks the listed IDs and unlisted tokens in its set.
func alikeOf(ids []string, alike ...string) *Mentions {
	set := map[string]bool{}
	for _, a := range alike {
		set[a] = true
	}
	return &Mentions{IDs: ids,
		Info:  func(id string) MentionInfo { return MentionInfo{Alike: set[id]} },
		Alike: func(id string) bool { return set[id] }}
}

// C5 (B4): the mark before a look-alike, listed or not; the unlisted one
// has no mention style; `[~=]` in ASCII; an unlisted look-alike that no
// rule reads as an ID is drawn as written.
func TestMentionAlikeMark(t *testing.T) {
	m := Message{Text: "@alice @aIice @\u0430lice", Mentions: alikeOf([]string{"alice"}, "alice", "aIice")}
	lines := Body(m, Options{Width: 80})
	if got := lines[0].Text(); got != "▏ [≈] @alice [≈] @aIice @\u0430lice" {
		t.Errorf("drawn %q", got)
	}
	if got := withAttr(lines, attrMention); !eq(got, []string{"@alice"}) {
		t.Errorf("mentions %q", got)
	}
	a := Options{Width: 80, ASCII: true}
	if got := Body(m, a)[0].Text(); got != ": [~=] @alice [~=] @aIice @\u0430lice" {
		t.Errorf("ASCII drawn %q", got)
	}
	// Without color the mark is plain.
	nc := Options{Width: 80, NoColor: true}
	if s := Body(m, nc)[0].Styled(nc); !strings.Contains(s, "[≈] ") || strings.Contains(s, "\x1b[33m") {
		t.Errorf("NO_COLOR mark %q", s)
	}
	// Before any index (no Alike): nothing is marked.
	styledAs(t, Message{Text: "@aIice", Mentions: plain()}, attrAlike)
}

// C7 (B5): the name, dim, parentheses too, cut at 24 cells; none for an
// empty one.
func TestMentionName(t *testing.T) {
	name := func(n string) *Mentions {
		return &Mentions{IDs: []string{"u_42"}, Info: func(string) MentionInfo { return MentionInfo{Name: sanitize.Ident(n)} }}
	}
	m := Message{Text: "@u_42 swap", Mentions: name("Bo Peep")}
	lines := Body(m, Options{Width: 80})
	if got := lines[0].Text(); got != "▏ @u_42 (Bo Peep) swap" {
		t.Errorf("drawn %q", got)
	}
	if got := strings.Join(withAttr(lines, attrName), ""); got != " (Bo Peep)" {
		t.Errorf("name spans %q", got)
	}
	long := Body(Message{Text: "@u_42", Mentions: name(strings.Repeat("x", 100))}, Options{Width: 80})
	if got := long[0].Text(); got != "▏ @u_42 ("+strings.Repeat("x", 23)+"…)" {
		t.Errorf("cut name %q", got)
	}
	ascii := Body(Message{Text: "@u_42", Mentions: name(strings.Repeat("x", 100))}, Options{Width: 80, ASCII: true})
	if got := ascii[0].Text(); !strings.HasSuffix(got, "...)") || strings.Contains(got, "…") {
		t.Errorf("ASCII cut name %q", got)
	}
	if got := Body(Message{Text: "@u_42", Mentions: name("")}, Options{Width: 80})[0].Text(); got != "▏ @u_42" {
		t.Errorf("no name %q", got)
	}
}

// C8 (B4, B5): the mark and the name are shown, not kept: spans of
// render's own.
func TestMentionAddedSpansAreShown(t *testing.T) {
	m := Message{Text: "@alice", Mentions: &Mentions{IDs: []string{"alice"}, Info: func(string) MentionInfo {
		return MentionInfo{Alike: true, Name: sanitize.Ident("Al")}
	}}}
	for _, s := range Body(m, Options{Width: 80})[0].spans[1:] {
		isMention := s.attr&attrMention != 0
		if !isMention && s.attr&attrShown == 0 {
			t.Errorf("span %q (%b) of ours is not shown", s.text, s.attr)
		}
		if isMention && s.attr&attrShown != 0 {
			t.Errorf("the mention %q is not text of ours", s.text)
		}
	}
}

// C9 (B6): where the style applies.
func TestMentionWhere(t *testing.T) {
	m := plain("bob")
	styledAs(t, Message{Text: "`@bob`", Markdown: true, Mentions: m}, attrMention)
	styledAs(t, Message{Text: "```\n@bob\n```", Markdown: true, Mentions: m}, attrMention)
	styledAs(t, Message{Text: "    @bob", Markdown: true, Mentions: m}, attrMention)
	styledAs(t, Message{Text: "see https://x.example/a/@bob and http://@bob.example/", Mentions: m}, attrMention)
	styledAs(t, Message{Text: "see https://x.example/a/@bob and @bob", Markdown: true, Mentions: m}, attrMention, "@bob")
	styledAs(t, Message{Text: "*hi @bob*", Markdown: true, Mentions: m}, attrMention|attrItalic, "@bob")
	styledAs(t, Message{Text: "[hi @bob](https://x.example/)", Markdown: true, Mentions: m}, attrMention|attrLink, "@bob")
	styledAs(t, Message{Text: "# @bob", Markdown: true, Mentions: m}, attrMention, "@bob")
	styledAs(t, Message{Text: "> @bob", Markdown: true, Mentions: m}, attrMention, "@bob")
	styledAs(t, Message{Text: "| a |\n|---|\n| @bob |", Markdown: true, Mentions: m}, attrMention, "@bob")
	// A notice's text is styled.
	styledAs(t, Message{Text: "@bob joined", Notice: true, Mentions: m}, attrMention|attrNotice, "@bob")
	// The reply quote and the view overlay are not.
	q := Message{Text: "yes", Reply: &Reply{Author: sanitize.Ident("a"), Text: "@bob @&ops"}, Mentions: m}
	if got := withAttr(Body(q, Options{Width: 80}), attrMention|attrRole); len(got) != 0 {
		t.Errorf("the quote is styled: %q", got)
	}
	v := Message{Text: "@bob @&ops", Mentions: m}
	if got := withAttr(View(v, Options{Width: 80, Placeholders: true}), attrMention); len(got) != 0 {
		t.Errorf("the view is styled: %q", got)
	}
	if got := withAttr(View(v, Options{Width: 80, Placeholders: true}), attrRole); len(got) != 0 {
		t.Errorf("the view's role is styled: %q", got)
	}
	if got := withAttr(Markdown("@bob @&ops", Options{Width: 80}), attrMention|attrRole); len(got) != 0 {
		t.Errorf("Markdown() is styled: %q", got)
	}
}

// C10 (B6, N77): markdown that emphasis takes apart is not styled.
func TestN77_EmphasizedMentionNotStyled(t *testing.T) {
	m := Message{Text: "@_bob_", Markdown: true, Mentions: plain("_bob_")}
	lines := Body(m, Options{Width: 80})
	if got := lines[0].Text(); got != "▏ @bob" {
		t.Errorf("drawn %q", got)
	}
	if got := withAttr(lines, attrMention); len(got) != 0 {
		t.Errorf("styled %q", got)
	}
	if got := withAttr(lines, attrItalic); !eq(got, []string{"bob"}) {
		t.Errorf("italic %q", got)
	}
	// As plain text the same ID is a mention.
	styledAs(t, Message{Text: "@_bob_", Mentions: plain("_bob_")}, attrMention, "@_bob_")
}

// C13 (B8, N21): a role, whatever the list holds.
func TestMentionRole(t *testing.T) {
	styledAs(t, Message{Text: "cc @&ops, @& and @&ops.x"}, attrRole, "@&ops", "@&ops.x")
	// A bare `@&`, with no A.3 ID after it, is no role (B8).
	styledAs(t, Message{Text: "x @& y @&- @&. @&"}, attrRole)
	styledAs(t, Message{Text: "cc @&ops", Mentions: plain("&ops", "ops")}, attrRole, "@&ops")
	styledAs(t, Message{Text: "cc @&ops", Mentions: plain("&ops", "ops")}, attrMention)
	styledAs(t, Message{Text: "`@&ops` x@&ops https://x.example/@&ops", Markdown: true}, attrRole)
	styledAs(t, Message{Text: "**@&ops**", Markdown: true}, attrRole|attrBold, "@&ops")
	o := Options{Width: 80}
	if s := Body(Message{Text: "@&ops"}, o)[0].Styled(o); !strings.Contains(s, "\x1b[2;3;35m@&ops\x1b[m") {
		t.Errorf("role %q", s)
	}
	o.NoColor = true
	if s := Body(Message{Text: "@&ops"}, o)[0].Styled(o); !strings.Contains(s, "\x1b[2;3m@&ops\x1b[m") {
		t.Errorf("NO_COLOR role %q", s)
	}
}

// C16 (S-M11): a hostile ID and name draw nothing unsafe.
func TestMentionHostile(t *testing.T) {
	for _, h := range []string{"\x1b[2J", "\x1b]52;c;x\x07", "a\u202eb", "\x00\x9b", "a\u200bb", "\u0430\u0301"} {
		m := Message{Text: "@" + h + " @a" + h + " @&" + h, Markdown: true, Mentions: &Mentions{IDs: []string{h, "a" + h},
			Info: func(string) MentionInfo { return MentionInfo{Alike: true, Name: sanitize.Ident(h + "n")} }}}
		for _, o := range goldenModes {
			o.o.Width = 40
			for _, l := range Body(m, o.o) {
				checkLine(t, l, o.o)
				checkSpans(t, l)
			}
		}
	}
}

// C17: no panic, every styled range is an @ and a listed ID, every line
// safe.
func FuzzMentions(f *testing.F) {
	f.Add("hi @bob and @carol @&ops", "bob", "Bob", uint8(30))
	f.Add("@\u0430lice @ali\u200bce @_bob_", "\u0430lice", "ali\u200bce", uint8(12))
	f.Add("https://x/@bob `@bob` @@bob", "bob", "\x1b[2J", uint8(8))
	f.Add("#ops.@bob ##r_82 `#ops` **#ops**x &#35;ops \x1b]0;#ops\x07", "bob", "a long title of a room here", uint8(20))
	f.Add("#0\u06ec", "bob", "t", uint8(40))
	f.Add("[#r_82](#r_82) [#r_83](https://a.example) ![#r_84](x) #r_85#r_86\n\n| #r_87 |\n|---|\n| #r_88 | #r_89 |", "bob", "t", uint8(40))
	f.Fuzz(func(t *testing.T, text, id, name string, width uint8) {
		men := &Mentions{IDs: []string{id}, Info: func(string) MentionInfo {
			return MentionInfo{Alike: true, Name: sanitize.Ident(name)}
		}, Alike: func(s string) bool { return len(s)%2 == 0 }}
		// M3.10b: with a room lookup, and without one.
		bare := *men
		men.Room = func(s string) (sanitize.Safe, bool) { return sanitize.Ident(name), len(s)%3 != 0 }
		// The same rooms, each titled by its own ID, so that a title in place
		// of the ID draws the same text (M3.10g).
		byID := *men
		byID.Room = func(s string) (sanitize.Safe, bool) {
			if sanitize.StringWidth(s) > MaxRoomTitle {
				return sanitize.Safe{}, len(s)%3 != 0
			}
			return sanitize.Ident(s), len(s)%3 != 0
		}
		// added is the text of m's lines without the spans we added, and
		// without spaces, which a title's wrapping moves.
		added := func(m Message, o Options) string {
			o.Width = 1 << 14
			var b strings.Builder
			for _, l := range Body(m, o) {
				for _, s := range l.spans {
					if s.attr&attrName == 0 {
						b.WriteString(s.text)
					}
				}
			}
			// A title between a base and its combining mark puts a ◌ there.
			return strings.NewReplacer(" ", "", "\u25cc", "").Replace(b.String())
		}
		for _, mode := range goldenModes {
			o := mode.o
			o.Width = int(width)
			for _, md := range []bool{true, false} {
				m := Message{Text: text, Markdown: md, Mentions: men}
				same := Message{Text: text, Markdown: md, Mentions: &byID}
				// A table's columns may move with a title.
				if !md || !strings.Contains(text, "|") {
					plainly := Message{Text: text, Markdown: md, Mentions: &bare}
					if got, want := added(same, o), added(plainly, o); got != want {
						t.Fatalf("with rooms %q, without %q (text %q)", got, want, text)
					}
				}
				for _, l := range Body(m, o) {
					checkLine(t, l, o)
					checkSpans(t, l)
				}
				// M3.10d C18: the rooms Links gives are those styled as
				// rooms, in the order drawn, each once.
				big := o
				big.Width = 1 << 14
				var styled, listed []string
				seen := map[string]bool{}
				for _, s := range withAttr(Body(same, big), attrRoom) {
					for id := range strings.SplitSeq(s, "#") {
						// A mark that joins the last character is drawn
						// in its style.
						if end := strings.IndexFunc(id, func(r rune) bool { return !IsIDRune(r) }); end >= 0 {
							id = id[:end]
						}
						if id != "" && !seen[id] {
							seen[id] = true
							styled = append(styled, id)
						}
					}
				}
				for _, f := range Links(same) {
					if f.Room != "" {
						listed = append(listed, f.Room)
					}
				}
				if !slices.Equal(styled, listed) {
					t.Fatalf("rooms styled %q, listed %q (text %q, markdown %v)", styled, listed, text, md)
				}
				// Unwrapped, each styled range is the @ and the listed ID,
				// as drawn (a line drops the spaces it ends with, so an ID
				// that ends in one may lose them there).
				wide := o
				wide.Width = 1 << 14
				want := strings.TrimRight(sanitize.Block("@"+id).String(), " ")
				for _, s := range withAttr(Body(m, wide), attrMention) {
					if strings.TrimRight(s, " ") != want {
						t.Fatalf("styled %q, want %q (id %q, text %q)", s, want, id, text)
					}
				}
			}
		}
	})
}

// B2 across markdown's inline nodes: emphasis draws its text next to its
// neighbors', so the mention rule reads the drawn text (`@bob*by*` is
// drawn `@bobby`, `a*b*@bob` is drawn `ab@bob`: neither is a mention).
func TestMentionAcrossInlines(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"@bob*by*", nil},
		{"@bob**by**", nil},
		{"a*b*@bob", nil},
		{"foo**@bob**", []string{"@bob"}}, // no emphasis: drawn as written
		{"*@bob*by", nil},
		{"@bob`by`", []string{"@bob"}},                     // the tick is drawn between
		{"*@bob*, hi", []string{"@bob"}},                   // a comma follows
		{"x *@bob* y", []string{"@bob"}},                   // spaces around
		{"[@bob](https://x.example/)by", []string{"@bob"}}, // the URL follows the text
		{"**a** @bob*.*", []string{"@bob"}},
		{"@bob\\\nby", []string{"@bob"}}, // a hard line break
		// A link draws what link() draws: `<url>` for an empty label, the
		// URL alone when the label is the URL.
		{"@bob[](https://x.example/)y", []string{"@bob"}},
		{"y[](https://x.example/)@bob", []string{"@bob"}},
		{"[https://x.example](https://x.example)@bob", nil},
		{"@bob[https://x.example](https://x.example)", nil}, // drawn @bobhttps://...
		{"[x](https://x.example/)@bob", []string{"@bob"}},
		{"@bob[`x`](https://x.example/)", []string{"@bob"}}, // the tick follows
		{"@bob[`https://x.example`](https://x.example)", []string{"@bob"}},
		{"[`https://x.example`](https://x.example)@bob", []string{"@bob"}},
		{"@bob[~~https://x.example~~](https://x.example)", []string{"@bob"}},
	} {
		styledAs(t, Message{Text: tc.text, Markdown: true, Mentions: plain("bob")}, attrMention, tc.want...)
	}
	// An odd ID too: an ASCII letter after it in the drawn text.
	styledAs(t, Message{Text: "@\u0430lice*x*", Markdown: true, Mentions: plain("\u0430lice")}, attrMention)
	styledAs(t, Message{Text: "@\u0430lice* x*", Markdown: true, Mentions: plain("\u0430lice")}, attrMention, "@\u0430lice")
}

// Info is asked once per distinct listed ID in one render, however often
// the text writes it (a name is cleaned once, not at each place).
func TestMentionInfoOncePerID(t *testing.T) {
	calls := map[string]int{}
	men := &Mentions{IDs: []string{"bob", "\u0430lice"}, Info: func(id string) MentionInfo {
		calls[id]++
		return MentionInfo{Name: sanitize.Ident("Bo")}
	}}
	text := strings.Repeat("@bob @\u0430lice ", 500)
	for _, md := range []bool{false, true} {
		clear(calls)
		Body(Message{Text: text, Markdown: md, Mentions: men}, Options{Width: 80})
		if calls["bob"] != 1 || calls["\u0430lice"] != 1 || len(calls) != 2 {
			t.Errorf("markdown %v: Info calls %v, want one each", md, calls)
		}
	}
}

// The odd IDs looked for are capped in number and length
// (maxOddMentions, maxOddMentionBytes; docs/DESIGN.md §4.3): the 65th,
// and one longer than the cap, are not styled; the scan of a text of `@`
// with IDs made of `@` (one of them longer than the cap) stays within
// maxOddMentionBytes trie steps per `@`, counted in oddAt itself.
func TestMentionOddCaps(t *testing.T) {
	var ids []string
	for i := range maxOddMentions + 1 {
		ids = append(ids, "\u0430"+strings.Repeat("b", i+1))
	}
	last := ids[maxOddMentions]
	styledAs(t, Message{Text: "@" + ids[0] + " @" + last, Mentions: plain(ids...)}, attrMention, "@"+ids[0])
	long := "\u0430" + strings.Repeat("x", maxOddMentionBytes)
	styledAs(t, Message{Text: "@" + long, Mentions: plain(long)}, attrMention)
	fit := "\u0430" + strings.Repeat("x", maxOddMentionBytes-2)
	m := Message{Text: "@" + fit, Mentions: plain(fit)}
	if got := withAttr(Body(m, Options{Width: 400}), attrMention); !eq(got, []string{"@" + fit}) {
		t.Errorf("an odd ID of %d bytes: styled %q", len(fit), got)
	}

	// A sender who lists IDs of `@` and writes a text of `@`: each `@`
	// starts a walk down the trie. The over-long ID is dropped, so no walk
	// is longer than maxOddMentionBytes.
	hostile := []string{strings.Repeat("@", 4*maxOddMentionBytes) + "\u00e9"}
	for i := range maxOddMentions {
		hostile = append(hostile, strings.Repeat("@", maxOddMentionBytes-1-i)+"\u00e9")
	}
	c := newMentionCtx(plain(hostile...))
	const n = 20000
	if got := c.find(strings.Repeat("@", n), 0, 0); len(got) != 0 {
		t.Errorf("a text of @ with no \u00e9: %d marks, want none", len(got))
	}
	if c.steps == 0 || c.steps > n*maxOddMentionBytes {
		t.Errorf("%d trie steps for %d @, want 1 to %d", c.steps, n, n*maxOddMentionBytes)
	}
}

// B2, B8 (N21, N148): a role's run ends where the token scan the input
// fills body.mentions by (ScanTokens) starts a token, so `@&ops+@bob`
// mentions bob in the text as in the list.
func TestMentionRoleEndsAtToken(t *testing.T) {
	for _, tc := range []struct{ text, role, mention string }{
		{"@&ops+@bob", "@&ops", "@bob"},
		{"@&ops_@bob", "@&ops_", "@bob"},
		{"@&ops.@bob", "@&ops", "@bob"},
		{"@&ops@bob", "@&ops@bob", ""}, // an @ after a letter starts no token
	} {
		var mention []string
		if tc.mention != "" {
			mention = []string{tc.mention}
		}
		m := Message{Text: tc.text, Mentions: plain("bob")}
		styledAs(t, m, attrRole, tc.role)
		styledAs(t, m, attrMention, mention...)
		var tokens []string
		rs := []rune(tc.text)
		ScanTokens(rs, func(id string, _, _ int) { tokens = append(tokens, id) }, nil)
		if got := slices.Contains(tokens, "bob"); got != (tc.mention != "") {
			t.Errorf("%q: ScanTokens finds bob %v, the text styles it %v", tc.text, got, tc.mention != "")
		}
	}
}

// S-M3, CLAUDE.md Security rules: what sanitize removes as part of an
// escape sequence is never drawn as a mention, in an OSC or as a CSI's
// final byte.
func TestMentionNotInEscape(t *testing.T) {
	for _, text := range []string{"hi \x1b]0;@bob\x07 there", "hi \x1b[@bob there", "hi \u009d0;@bob\u009c x", "\x1bP@bob\x1b\\"} {
		for _, md := range []bool{false, true} {
			m := Message{Text: text, Markdown: md, Mentions: &Mentions{IDs: []string{"bob"},
				Info: func(string) MentionInfo { return MentionInfo{Name: sanitize.Ident("Bob")} }}}
			styledAs(t, m, attrMention)
			styledAs(t, m, attrName)
		}
	}
	// A mention beside an escape is still one.
	styledAs(t, Message{Text: "\x1b[1m@bob\x1b[m", Mentions: plain("bob")}, attrMention, "@bob")
	// ... also in markdown, where `\x1b*[` is one escape and makes no
	// emphasis (TestMarkdownEscapeMentions checks the drawing).
	styledAs(t, Message{Text: "*x\x1b*[@bob", Markdown: true, Mentions: plain("bob")}, attrMention, "@bob")
	// A CSI that takes `@` as its final byte takes it in markdown too: the
	// escape is read as in plain text, `*x\u009b*@` and then `bob`
	// (F4, 2026-12-20).
	for _, md := range []bool{false, true} {
		m := Message{Text: "*x\u009b*@bob", Markdown: md, Mentions: plain("bob")}
		styledAs(t, m, attrMention)
		if got := Body(m, Options{Width: 80})[0].Text(); got != "▏ *x\u241bbob" {
			t.Errorf("markdown %v: drawn %q", md, got)
		}
	}
}

// Character references that make an escape in markdown are removed as
// one, and the text after it is no mention.
func TestMentionNotInEscapeReference(t *testing.T) {
	for _, text := range []string{"&#27;[@bob", "&#x9b;@bob", "&#27;]0;@bob&#7;"} {
		m := Message{Text: text, Markdown: true, Mentions: plain("bob")}
		styledAs(t, m, attrMention)
		if got := Body(m, Options{Width: 80})[0].Text(); !strings.Contains(got, "\u241b") {
			t.Errorf("%q drawn %q, want a ␛", text, got)
		}
	}
}

// An OSC whose payload holds a URL is removed whole: the URL is not
// drawn, not openable, and no mention is in it.
func TestMentionURLInEscape(t *testing.T) {
	for _, md := range []bool{false, true} {
		m := Message{Text: "\x1b]0;https://x.example/ @bob\x07z", Markdown: md, Mentions: plain("bob")}
		lines := Body(m, Options{Width: 80})
		if got := lines[0].Text(); got != "▏ \u241bz" {
			t.Errorf("markdown %v: drawn %q", md, got)
		}
		styledAs(t, m, attrMention)
	}
}

// Alike is asked once per distinct unlisted token in one render, however
// often the text writes it (docs/DESIGN.md §9.10, the people index row).
func TestMentionAlikeOncePerID(t *testing.T) {
	calls := map[string]int{}
	men := &Mentions{Alike: func(id string) bool { calls[id]++; return id == "a" }}
	text := strings.Repeat("@a @b ", 500)
	for _, md := range []bool{false, true} {
		clear(calls)
		Body(Message{Text: text, Markdown: md, Mentions: men}, Options{Width: 80})
		if calls["a"] != 1 || calls["b"] != 1 || len(calls) != 2 {
			t.Errorf("markdown %v: Alike calls %v, want one each", md, calls)
		}
	}
}

// The listed IDs read are capped (maxListedMentions; docs/DESIGN.md §4.3):
// one listed past the cap is not styled, and a list of any length costs
// at most the cap at each render.
func TestMentionListedCap(t *testing.T) {
	ids := make([]string, 0, 4*maxListedMentions)
	for i := range maxListedMentions - 1 {
		ids = append(ids, "u"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/182))
	}
	ids = append(ids, "bob", "carol")
	for len(ids) < 4*maxListedMentions {
		ids = append(ids, "z"+strings.Repeat("q", len(ids)%50))
	}
	styledAs(t, Message{Text: "@bob @carol", Mentions: plain(ids...)}, attrMention, "@bob")
	if c := newMentionCtx(plain(ids...)); c.read > maxListedMentions {
		t.Errorf("read %d listed IDs, want at most %d", c.read, maxListedMentions)
	}
}
