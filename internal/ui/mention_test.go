package ui

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/client"
)

// mentionShell is outShell in #general whose people index holds the
// members of ids, and the number of times the index was read.
func mentionShell(o Options, w, h int, ids ...string) (*Shell, *outbox, **client.PeopleIndex) {
	m, s := outShell(o, w, h)
	idx := new(*client.PeopleIndex)
	set := func(ids ...string) {
		var ps []client.Person
		for _, id := range ids {
			ps = append(ps, client.Person{UserID: id, Name: strings.ToUpper(id[:1]) + id[1:]})
		}
		*idx = client.NewPeopleIndexRooms(map[string][]client.Person{"general": ps}, nil)
	}
	set(ids...)
	m.people = func(int) *client.PeopleIndex { return *idx }
	return m, s, idx
}

// withMembers makes the people index of m hold ids as #general's members.
func withMembers(m *Shell, ids ...string) {
	var ps []client.Person
	for _, id := range ids {
		ps = append(ps, client.Person{UserID: id, Name: id})
	}
	idx := client.NewPeopleIndexRooms(map[string][]client.Person{"general": ps}, nil)
	m.people = func(int) *client.PeopleIndex { return idx }
}

func tokenIDs(text string, members ...string) []string {
	ids, _ := mentionsOf([]rune(text), func(id string) bool { return slices.Contains(members, id) })
	return ids
}

// C4, C5 (B3, B5): the token rule of spec A.3 and the URLs.
func TestMentionTokens(t *testing.T) {
	all := []string{"bob", "property", "guest_1234", "ops", "bob@b.example", "a.b", "a", "carol", "Bob", "bob.", "z"}
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"plain", "@bob hi", []string{"bob"}},
		{"after a letter", "foo@bob", nil},
		{"after a digit", "9@bob", nil},
		{"after a space", "x @bob", []string{"bob"}},
		{"a period after", "@bob.", []string{"bob"}},
		{"in parentheses", "(@bob)", []string{"bob"}},
		{"a federated ID", "@bob@b.example", []string{"bob@b.example"}},
		{"starting with a period", "@.bob", nil},
		{"a lone @", "@ bob", nil},
		{"a double @", "@@bob", []string{"bob"}},
		{"a role", "@&ops", nil},
		{"a role with a member of that ID", "@&ops @ops", []string{"ops"}},
		{"an inner dot", "@a.b!", []string{"a.b"}},
		{"colon and plus ends trimmed", "@a:+- x", []string{"a"}},
		{"case is not folded", "@Bob @bobb", []string{"Bob"}},
		{"a name is not an ID", "@Carolyn", nil},
		{"each ID once, in order", "@carol @bob @carol @bob", []string{"carol", "bob"}},
		{"a URL", "https://example.com/@bob", nil},
		{"a URL in angle brackets", "<https://x.example/@bob>", nil},
		{"a URL, case ignored", "HTTP://x.example/@bob", nil},
		{"a URL after a letter", "xhttps://x.example/@bob", nil},
		{"after a URL", "https://x.example/a @bob", []string{"bob"}},
		{"after a > ends a URL", "https://x.example/a>@bob", []string{"bob"}},
		{"not a URL", "ftp://x.example/@bob", []string{"bob"}},
		{"a URL inside a run ends it", "@bobhttps://x.example/@z", []string{"bob"}},
		{"a code span counts", "`@bob`", []string{"bob"}},
		{"a code block counts", "```\n@bob\n```", []string{"bob"}},
		{"a line break is not a letter", "x\n@bob", []string{"bob"}},
		{"after an @ and a period", "@.@bob", []string{"bob"}},
		{"after an @ and a hyphen", "@-@bob", []string{"bob"}},
		{"after an underscore", "x_@bob", []string{"bob"}},
		{"nothing", "", nil},
	} {
		if got := tokenIDs(tc.text, all...); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q gives %q, want %q", tc.name, tc.text, got, tc.want)
		}
	}
	// Spec 3.5.5's example. Brief M3.3a1 asks for guest_1234 alone with bob
	// and property members, but its B5 and C5 count a code span: property,
	// a member, is sent too. The URL's @bob never is.
	ex := "@guest_1234 can you check `@property` in https://example.com/@bob?"
	if got, want := tokenIDs(ex, "guest_1234", "bob", "property"), []string{"guest_1234", "property"}; !slices.Equal(got, want) {
		t.Errorf("spec 3.5.5's example: %q, want %q", got, want)
	}
	if got, want := tokenIDs(ex, "guest_1234", "bob"), []string{"guest_1234"}; !slices.Equal(got, want) {
		t.Errorf("spec 3.5.5's example, property not a member: %q, want %q", got, want)
	}
}

func enterText(m *Shell, text string) {
	m.draft, m.back = []rune(text), 0
	keys(m, "enter")
}

// C1, C2, C6, C10 (B1, B3, B6): what is sent in body.mentions.
func TestSendMentions(t *testing.T) {
	m, s, idx := mentionShell(Options{}, 100, 30, "alice", "bob", "aIice")
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"@bob hi", []string{"bob"}},
		{"@Bob @bobby @carol", nil},
		{"@alice and @aIice and @bob and @alice", []string{"alice", "aIice", "bob"}},
		{"no mention", nil},
		{"//@bob", []string{"bob"}},
	} {
		enterText(m, tc.text)
		got := s.posts[len(s.posts)-1].Mentions
		if !slices.Equal(got, tc.want) || tc.want == nil && got != nil {
			t.Errorf("%q sent %q, want %q", tc.text, got, tc.want)
		}
	}
	// C2: with only alice a member, aIice (capital I) is not.
	*idx = client.NewPeopleIndexRooms(map[string][]client.Person{"general": {{UserID: "alice"}}}, nil)
	enterText(m, "@aIice @alice")
	if got := s.posts[len(s.posts)-1].Mentions; !slices.Equal(got, []string{"alice"}) {
		t.Errorf("look-alike sent %q", got)
	}
	// C10: a server command carries them; a local one and a roomless line
	// none.
	*idx = client.NewPeopleIndexRooms(map[string][]client.Person{"general": {{UserID: "bob"}}}, nil)
	enterText(m, "/kick @bob reason")
	if c := s.cmds[len(s.cmds)-1]; c.Text != "/kick @bob reason" || !slices.Equal(c.Mentions, []string{"bob"}) {
		t.Errorf("command %+v", c)
	}
	n := len(s.cmds)
	enterText(m, "/nick @bob")
	enterText(m, "/invite @bob")
	if len(s.cmds) != n {
		t.Errorf("a local command was sent: %q", s.cmdTexts())
	}
	// C10: a command carries a token that is no member (N167).
	enterText(m, "/webhook remove @otherbot")
	if c := s.cmds[len(s.cmds)-1]; !slices.Equal(c.Mentions, []string{"otherbot"}) {
		t.Errorf("/webhook remove carried %q", c.Mentions)
	}
	// C11, that a post queued offline keeps its mentions at the wire after
	// a reconnect: client.TestOutboxQueuedPostKeepsMentions. The UI hands
	// the outbox the list at Enter and never reads it again.
}

// C10: a line with no room in the pane sends none.
func TestSendMentionsNoRoom(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	m.cur = roomRef{0, ""} // a server's own row
	enterText(m, "/kick @bob")
	if len(s.cmds) != 1 || len(s.cmds[0].Mentions) != 0 || s.cmds[0].RoomID != "" {
		t.Errorf("command %+v", s.cmds)
	}
}

// C3 (B4; N21): @&role is never a mention and is sent as typed, also with a
// member whose user_id is the role's name.
func TestN21_RoleSentAsText(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "ops")
	enterText(m, "@&ops please look")
	p := s.posts[len(s.posts)-1]
	if p.Text != "@&ops please look" || len(p.Mentions) != 0 {
		t.Errorf("sent %+v", p)
	}
	m.draft, m.back = []rune("@&ops"), 0
	if sp := m.mentionSpans(m.draft); len(sp) != 0 {
		t.Errorf("@&ops is highlighted: %v", sp)
	}
}

// C13 (B7): over any draft and member set, the highlighted runs are the
// tokens that are sent, in order; a local command has neither.
func TestMentionsHighlightIsSent(t *testing.T) {
	alphabet := []string{"@", "@", "@&", "bob", "carol", "a", "_", ".", "-", "+", ":", " ", "\n", "x", "9", "https://", "http://", ">", "`", "/", "/kick ", "/nick ", "é", "@bob", "@carol", "&#27;]0;", "&#7;", "&#27;[", `\`}
	members := []string{"bob", "carol", "a", "a.b", "x9", "bob@carol"}
	rng := rand.New(rand.NewPCG(1, 2))
	for k := range 2000 {
		var b strings.Builder
		for range rng.IntN(14) {
			b.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		text := b.String()
		if k == 0 {
			text = "/my\u00a0@bob/x" // M4.2b1, B23: a path, not sent
		}
		m, s, _ := mentionShell(Options{}, 100, 30, members...)
		m.draft, m.back = []rune(text), 0
		spans := m.mentionSpans(m.draft)
		var drawn []string
		for _, sp := range spans {
			if id := string(m.draft[sp.from+1 : sp.to]); !slices.Contains(drawn, id) {
				drawn = append(drawn, id)
			}
		}
		// M3.3a2: a draft ending in an @ word opens the `@` popup, whose
		// Enter chooses; this test is about the scan, so it is closed.
		m.comp.closed = true
		keys(m, "enter")
		var sent []string
		switch {
		case len(s.posts) == 1:
			sent = s.posts[0].Mentions
		case len(s.cmds) == 1:
			sent = s.cmds[0].Mentions
		}
		if !slices.Equal(drawn, sent) {
			t.Fatalf("%q: highlighted %q, sent %q", text, drawn, sent)
		}
	}
}

// C14: the scanner never panics and returns only IDs that occur in the
// text after an @, with spans inside the text.
func FuzzMentionTokens(f *testing.F) {
	for _, s := range []string{"", "@", "@bob", "@&ops", "@@a@b", "foo@bob.", "https://x/@a", "`@a`", "@guest_1234 can you check `@property` in https://example.com/@bob?", "\u202e@a", "@a@", "@é"} {
		f.Add(s, "bob")
	}
	f.Fuzz(func(t *testing.T, text, member string) {
		rs := []rune(text)
		ids, spans := mentionsOf(rs, func(id string) bool { return id == member || len(id) < 3 })
		for _, sp := range spans {
			if sp.from < 0 || sp.to > len(rs) || sp.to-sp.from < 2 || rs[sp.from] != '@' {
				t.Fatalf("%q: span %v", text, sp)
			}
			if id := string(rs[sp.from+1 : sp.to]); !strings.Contains(text, "@"+id) || !utf8.ValidString(id) || !slices.Contains(ids, id) {
				t.Fatalf("%q: id %q from span %v, ids %q", text, id, sp, ids)
			}
		}
		for _, id := range ids {
			if !strings.Contains(text, "@"+id) {
				t.Fatalf("%q: id %q does not follow an @", text, id)
			}
		}
	})
}

// C15 (B8): a draw scans nothing; the draft, the room in view and the
// index published each bring one scan.
func TestMentionScanBound(t *testing.T) {
	m, _, idx := mentionShell(Options{}, 100, 30, "bob")
	m.draft = []rune(strings.Repeat("@bob @x ", maxDraft/8))
	for range 50 {
		m.mentionSpans(m.draft)
	}
	if n := m.mentions.scans; n != 1 {
		t.Errorf("%d scans over 50 draws, want 1", n)
	}
	// A real draw is the same.
	for range 20 {
		_ = m.View()
	}
	if n := m.mentions.scans; n != 1 {
		t.Errorf("%d scans after drawing, want 1", n)
	}
	m.draft = append(m.draft[:len(m.draft):len(m.draft)], 'x')
	m.mentionSpans(m.draft)
	*idx = client.NewPeopleIndexRooms(map[string][]client.Person{"general": {{UserID: "bob"}}}, nil)
	m.mentionSpans(m.draft)
	m.cur = roomRef{0, "ops"}
	m.mentionSpans(m.draft)
	m.mentionSpans(m.draft)
	if n := m.mentions.scans; n != 4 {
		t.Errorf("%d scans after a change of draft, index and room, want 4", n)
	}
}

// N166: a token in a code span counts as one anywhere else does (the
// user's B5), though spec 3.5.5's example leaves `@property` out without
// saying whether for the code span or because no such user.
func TestN166_CodeSpanTokenCounts(t *testing.T) {
	if got := tokenIDs("see `@property` here", "property"); !slices.Equal(got, []string{"property"}) {
		t.Errorf("a member in a code span: %q, want property", got)
	}
	if got := tokenIDs("see `@property` here", "bob"); len(got) != 0 {
		t.Errorf("a non-member in a code span: %q", got)
	}
}

// N148: a legal user_id with a character outside A.3's set has no @ form
// and is never a mention; and in @alice+@bob, one A.3 run `alice+@bob`, the
// inner @bob is not a token.
func TestN148_UserIDWithNoAtFormNotMentioned(t *testing.T) {
	for _, text := range []string{"@bob!x", "@bob x", "@bob/x", "@bob\u00e9"} {
		if got := tokenIDs(text, "bob!x", "bob x", "bob/x", "bobé"); len(got) != 0 {
			t.Errorf("%q gives %q: an ID outside A.3's set was mentioned", text, got)
		}
	}
}

func TestN148_RunSwallowsInnerAt(t *testing.T) {
	if got := tokenIDs("@alice+@bob", "alice", "bob"); len(got) != 0 {
		t.Errorf("@alice+@bob gives %q, want none: the run is alice+@bob", got)
	}
	if got := tokenIDs("@alice+@bob", "alice+@bob"); !slices.Equal(got, []string{"alice+@bob"}) {
		t.Errorf("a member named alice+@bob: %q", got)
	}
}

// N147: an @ after a non-ASCII letter is a mention; only an ASCII letter or
// digit before it is not.
func TestN147_AtAfterNonASCIILetterIsMention(t *testing.T) {
	if got := tokenIDs("é@bob", "bob"); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("é@bob gives %q, want bob", got)
	}
	if got := tokenIDs("e@bob", "bob"); len(got) != 0 {
		t.Errorf("e@bob gives %q, want none", got)
	}
}

// N167 (B6): a line sent as a command carries every A.3 token, member or
// not (not @&role, not an @ in a URL); a message the members' only; a line a
// local row runs in the client sends none, one it hands to the server is a
// command. The input highlights what is sent.
func TestN167_CommandSendsEveryToken(t *testing.T) {
	m, s, _ := mentionShell(Options{}, 100, 30, "bob")
	enterText(m, "/webhook remove @otherbot @bob @&ops https://x.example/@z @otherbot")
	c := s.cmds[len(s.cmds)-1]
	if want := []string{"otherbot", "bob"}; !slices.Equal(c.Mentions, want) {
		t.Errorf("command carried %q, want %q", c.Mentions, want)
	}
	m.draft = []rune("/webhook remove @otherbot @bob @&ops")
	if sp := m.mentionSpans(m.draft); len(sp) != 2 || string(m.draft[sp[0].from:sp[0].to]) != "@otherbot" {
		t.Errorf("highlighted %v, want @otherbot and @bob", sp)
	}
	// A message (//) keeps the room-member rule.
	enterText(m, "//webhook @otherbot @bob")
	if p := s.posts[len(s.posts)-1]; !slices.Equal(p.Mentions, []string{"bob"}) {
		t.Errorf("message carried %q, want bob", p.Mentions)
	}
	// A line a local row runs in the client sends none and is plain.
	n := len(s.cmds)
	m.draft = []rune("/nick @otherbot")
	if sp := m.mentionSpans(m.draft); len(sp) != 0 {
		t.Errorf("a local line is highlighted: %v", sp)
	}
	enterText(m, "/nick @otherbot")
	if len(s.cmds) != n {
		t.Errorf("a local row's line was sent as a command: %q", s.cmdTexts())
	}
	// One a local row hands to the server (a server without rooms) is a
	// command, and carries them.
	srvFrame(m, 0, "Example Chat", "history", "command")
	enterText(m, "/invite @carol")
	if c := s.cmds[len(s.cmds)-1]; c.Text != "/invite @carol" || !slices.Equal(c.Mentions, []string{"carol"}) {
		t.Errorf("a line handed to the server: %+v", c)
	}
	m.draft = []rune("/invite @carol")
	if sp := m.mentionSpans(m.draft); len(sp) != 1 {
		t.Errorf("a command handed to the server is not highlighted: %v", sp)
	}
}

// B8: the scan is linear in the text, in counts of runes moved over and
// tokens kept, whatever the runs: a run of @ and ID runes that starts no
// token is walked once, not once for each @ in it.
func TestMentionScanLinear(t *testing.T) {
	for _, unit := range []string{"@.", "@@", ":@", "@.@-", "a@.", "@+"} {
		rs := []rune(strings.Repeat(unit, maxDraft/len(unit)))
		for _, member := range []func(string) bool{nil, func(string) bool { return true }} {
			steps := 0
			scanMentions(rs, member, true, &steps)
			if bound := 4 * len(rs); steps > bound {
				t.Errorf("%q x %d: %d steps, want at most %d (linear)", unit, len(rs)/len(unit), steps, bound)
			}
		}
	}
}

// B3, B8: a command line of maxDraft runes of distinct tokens is scanned in
// counts linear in its length, each ID once, and the draw path (spans only)
// builds no ID list.
func TestMentionsOfDistinctTokensLinear(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < maxDraft-12; i++ {
		b.WriteString("@u" + strconv.Itoa(i) + " ")
	}
	rs := []rune(b.String())
	steps := 0
	ids, spans := scanMentions(rs, nil, true, &steps)
	if len(ids) != len(spans) || len(ids) < 5000 {
		t.Fatalf("%d IDs and %d spans of %d runes, want one each, thousands", len(ids), len(spans), len(rs))
	}
	if bound := 4 * len(rs); steps > bound {
		t.Errorf("%d steps for %d runes, want at most %d", steps, len(rs), bound)
	}
	if got, spans2 := scanMentions(rs, nil, false, nil); got != nil || len(spans2) != len(spans) {
		t.Errorf("spans only: %d IDs and %d spans, want none and %d", len(got), len(spans2), len(spans))
	}
	if got := spansOf(rs, nil); len(got) != len(spans) {
		t.Errorf("spansOf: %d spans, want %d", len(got), len(spans))
	}
}
