package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The `@` people of the completion popup, slice M3.3a2
// (docs/briefs/M3.3a2.md, B1–B14).

// roomPeople is the people of #general, "lars" (you) among them: the
// members the `@` popup lists.
var roomPeople = []client.Person{
	{UserID: "lars", Name: "Lars"},
	{UserID: "alice", Name: "Alice"},
	{UserID: "bob", Name: "Bob"},
	{UserID: "bobby", Name: "Bobby T"},
	{UserID: "u_42", Name: "Bo Peep"},
}

// atShell is outShell in #general whose people index is idx (as last
// published), and a way to publish another.
func atShell(o Options, w, h int, idx *client.PeopleIndex) (*Shell, *outbox) {
	m, s := outShell(o, w, h)
	publish(m, idx)
	return m, s
}

// publish is the session publishing idx: the index, and the event that says
// so, which the pane is drawn again for.
func publish(m *Shell, idx *client.PeopleIndex) {
	m.people = func(int) *client.PeopleIndex { return idx }
	feed(m, serverMsg{0, client.PeopleIndexed{}})
}

func generalIndex(ps ...client.Person) *client.PeopleIndex {
	return client.NewPeopleIndexRooms(map[string][]client.Person{"general": ps}, nil)
}

// personIDs are the `@` rows' user_ids and the chosen one's.
func personIDs(m *Shell) ([]string, string) {
	s := m.compSet()
	if s.kind != kindPerson {
		return nil, ""
	}
	var out []string
	for _, mt := range s.meta {
		out = append(out, mt.id)
	}
	if len(out) == 0 {
		return nil, ""
	}
	return out, out[min(m.comp.sel, len(out)-1)]
}

// atWordAt sets the draft and the cursor (-1: the end) and lets the popup
// follow.
func atWordAt(m *Shell, draft string, at int) {
	m.draft = []rune(draft)
	m.setPos(len(m.draft))
	if at >= 0 {
		m.setPos(at)
	}
	feed(m)
}

// indexed tells the shell that the session published a new people index,
// as the client does after each rebuild (B12); no key, no other message.
func indexed(m *Shell) { feed(m, serverMsg{m.cur.srv, client.PeopleIndexed{}}) }

// C3 (B2): not in `/invite` on a server known to lack rooms that has
// commands, where no local row runs /invite and the line goes to the
// server: it still wants people not in the room.
func TestCompletionPeopleInviteNoRooms(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"command"}}}})
	if m.localRow("/invite", []string{"/invite", "@b"}) != nil {
		t.Fatal("a local row runs /invite: the case is not built")
	}
	for _, tc := range []struct {
		draft string
		shown bool
	}{
		{"/invite @b", false},
		{"/kick @b", true},
		{"@b", true},
	} {
		atWordAt(m, tc.draft, -1)
		if m.compShown() != tc.shown {
			t.Errorf("%q: shown %v", tc.draft, m.compShown())
		}
	}
}

// C1, C3 (B1, B2): where `@` opens it.
func TestCompletionPeopleOpens(t *testing.T) {
	for _, tc := range []struct {
		draft string
		at    int // the cursor, -1 for the end
		shown bool
	}{
		{"@", -1, true},
		{"@b", -1, true},
		{"see @b", -1, true},
		{"(@b", -1, true},
		{"_@b", -1, true},
		{"a\n@b", -1, true},
		{"foo@b", -1, false},
		{"2@b", -1, false},
		{"@&b", -1, false},
		{"@&", -1, false}, // N21: a role
		{"@a b", -1, false},
		{"@b", 0, false},
		{"@bob tail", 4, true},
		{"https://x.example/@b", -1, false},
		{"see https://x.example/a @b", -1, true},
		{"hello", -1, false},
		{"//@b", -1, true},
		{"/kick @b", -1, true},
		{"/remove @b", -1, true},
		{"/invite @b", -1, false},
		{"/topic @b", -1, false},
		{"/nick @b", -1, false},
		{"/rename @b", -1, false},
		{"/upload @b", -1, false},
	} {
		m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
		atWordAt(m, tc.draft, tc.at)
		if m.compShown() != tc.shown {
			t.Errorf("%q at %d: shown %v", tc.draft, tc.at, m.compShown())
		}
		if tc.shown && m.compSet().kind != kindPerson {
			t.Errorf("%q: kind %q", tc.draft, m.compSet().kind)
		}
	}
	// As typed, and Tab opens it after Esc.
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("hi @b")...)
	if !m.compShown() {
		t.Fatal("not shown as typed")
	}
	cpress(m, "esc")
	if m.compShown() {
		t.Fatal("Esc did not close it")
	}
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
	// A paste never opens it, and closes an open one.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "@")
	feed(m, tea.PasteMsg{Content: "b"})
	if string(m.draft) != "@b" || m.compShown() {
		t.Errorf("after a paste: %q, shown %v", string(m.draft), m.compShown())
	}
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	feed(m, tea.PasteMsg{Content: "@b"})
	if m.compShown() {
		t.Error("a paste opened it")
	}
	// A cursor move to the word waits for typing or Tab.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("@bob x")...)
	keys(m, "left", "left")
	if m.compShown() {
		t.Error("a cursor move opened it")
	}
	keys(m, "backspace")
	if !m.compShown() {
		t.Error("typing in the word did not open it")
	}
	// Not on the welcome screen, in selection mode.
	w := shellWith(Options{}, 100, 30, nil)
	keys(w, "@")
	if w.compShown() || string(w.addr) != "@" {
		t.Errorf("welcome: shown %v, address %q", w.compShown(), string(w.addr))
	}
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "@")
	m.stack = append(m.stack, modeSelection)
	if m.compShown() {
		t.Error("shown in selection mode")
	}
	// No room in the pane: no rows.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	m.cur = roomRef{0, ""}
	atWordAt(m, "@", -1)
	if m.compShown() {
		t.Error("shown with no room in the pane")
	}
}

// C2 (B1; N147): `@` after a non-ASCII letter opens it, as a1's scan
// counts such an `@` as a mention.
func TestN147_AtPopupAfterNonASCIILetter(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	atWordAt(m, "é@b", -1)
	if !m.compShown() {
		t.Fatal("é@b opens nothing")
	}
	if ids, _ := personIDs(m); !slices.Equal(ids, []string{"bob", "bobby", "u_42"}) {
		t.Errorf("rows %q", ids)
	}
	atWordAt(m, "e@b", -1)
	if m.compShown() {
		t.Error("e@b opened it")
	}
}

// C5, C6 (B4): the rows are the room's members without you, with their
// names; a thread lists its parent's members, a room with no one but you
// no popup.
func TestCompletionPeopleRows(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "@")
	ids, chosen := personIDs(m)
	if !m.compShown() || !slices.Equal(ids, []string{"alice", "bob", "bobby", "u_42"}) || chosen != "alice" {
		t.Fatalf("shown %v, rows %q, chosen %q", m.compShown(), ids, chosen)
	}
	s := plainScreen(m)
	for _, want := range []string{"┌─ people", "@alice", "@bobby", "Bobby T", "@u_42", "Bo Peep"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// @bob's name is its ID ignoring case: left out.
	for _, r := range m.compSet().rows {
		if r.name == "@bob" && r.desc != "" {
			t.Errorf("@bob shows its name %q", r.desc)
		}
	}
	// A typed @lars still counts (a1), though it is not listed.
	if got := tokenIDs("@lars", "lars"); !slices.Equal(got, []string{"lars"}) {
		t.Errorf("tokens %v", got)
	}
	// A room with no one but you.
	m, _ = atShell(Options{}, 100, 30, generalIndex(client.Person{UserID: "lars", Name: "Lars"}))
	keys(m, "@")
	if m.compShown() {
		t.Error("shown with no one but you")
	}
	// A public thread lists its parent's members too.
	idx := client.NewPeopleIndexRooms(map[string][]client.Person{
		"ops": {{UserID: "ada", Name: "Ada"}, {UserID: "bob", Name: "Bob"}},
		"o1":  {{UserID: "carol", Name: "Carol"}, {UserID: "bob", Name: "Bob"}},
	}, map[string]string{"o1": "ops"})
	m, _ = atShell(Options{}, 100, 30, idx)
	m.goTo(roomRef{0, "o1"})
	atWordAt(m, "@", -1)
	if ids, _ := personIDs(m); !slices.Equal(ids, []string{"ada", "bob", "carol"}) {
		t.Errorf("thread rows %q", ids)
	}
	// A sender the index holds no person for shows the kept name.
	idx2 := client.NewPeopleIndexRooms(map[string][]client.Person{"general": {{UserID: "ann", Name: "Annie"}}}, nil)
	m, _ = atShell(Options{}, 100, 30, idx2)
	keys(m, "@")
	if r := m.compSet().rows; len(r) != 1 || r[0].desc != "Annie" {
		t.Errorf("rows %+v", r)
	}
}

// C7 (B5): `@bo` lists bob, bobby, then u_42 (by name); `@pe` lists
// nothing; case is ignored; a row matching both ways is listed once.
func TestCompletionPeopleMatch(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"", []string{"alice", "bob", "bobby", "u_42"}},
		{"bo", []string{"bob", "bobby", "u_42"}},
		{"Bo", []string{"bob", "bobby", "u_42"}},
		{"bob", []string{"bob", "bobby"}},
		{"pe", nil}, // a later word of a name
		{"eep", nil},
		{"u_", []string{"u_42"}},
		{"ice", nil}, // contains: no
		{"zzz", nil},
	} {
		atWordAt(m, "@"+tc.text, -1)
		ids, _ := personIDs(m)
		if !slices.Equal(ids, tc.want) && !(len(ids) == 0 && len(tc.want) == 0) {
			t.Errorf("@%s: rows %q, want %q", tc.text, ids, tc.want)
		}
	}
	// Exact ID first, then ID starts, then name starts; byte order within.
	ps := []client.Person{
		{UserID: "zed", Name: "bo"}, {UserID: "bo1", Name: "x"}, {UserID: "bo", Name: "x"},
		{UserID: "aaa", Name: "Bonny"}, {UserID: "Bo2", Name: "x"},
	}
	m, _ = atShell(Options{}, 100, 30, generalIndex(ps...))
	atWordAt(m, "@bo", -1)
	ids, chosen := personIDs(m)
	if want := []string{"bo", "Bo2", "bo1", "aaa", "zed"}; !slices.Equal(ids, want) || chosen != "bo" {
		t.Errorf("order %q chosen %q, want %q", ids, chosen, want)
	}
	// The ▶ starts on the exact ID wherever it is listed.
	atWordAt(m, "@Bo2", -1)
	if _, c := personIDs(m); c != "Bo2" {
		t.Errorf("chosen %q", c)
	}
	atWordAt(m, "@BO1", -1)
	if _, c := personIDs(m); c != "bo1" {
		t.Errorf("fold: chosen %q", c)
	}
}

// C8 (B6): at most 200 rows; past them the edge says `+`.
func TestCompletionPeopleCap(t *testing.T) {
	var ps []client.Person
	for i := range compPeople + 1 { // one past the cap
		ps = append(ps, client.Person{UserID: "m" + strconv.Itoa(1000+i)})
	}
	m, _ := atShell(Options{}, 100, 30, generalIndex(ps...))
	keys(m, "@")
	s := m.compSet()
	if len(s.rows) != compPeople || !s.more {
		t.Fatalf("%d rows, more %v", len(s.rows), s.more)
	}
	if scr := plainScreen(m); !strings.Contains(scr, "1–8 of 200+") {
		t.Errorf("edge:\n%s", scr)
	}
	atWordAt(m, "@m"+strconv.Itoa(1000+compPeople), -1)
	if s := m.compSet(); len(s.rows) != 1 || s.more {
		t.Errorf("one row: %d, more %v", len(s.rows), s.more)
	}
}

// C9 (B7): the rows are worked out once per change of the word, the room
// or the index, whatever the draws and the ▶'s moves; a work-out visits
// each person of the room once.
func TestCompletionPeopleBounds(t *testing.T) {
	var ps []client.Person
	for i := range 500 {
		ps = append(ps, client.Person{UserID: "m" + strconv.Itoa(1000+i), Name: "N" + strconv.Itoa(i)})
	}
	m, _ := atShell(Options{}, 100, 30, generalIndex(ps...))
	keys(m, "@m1")
	c := &m.persons
	if c.builds < 1 {
		t.Fatal("never worked out")
	}
	b0, v0 := c.builds, c.visits
	for range 20 {
		m.View()
		cpress(m, "down", "up", "down")
	}
	if c.builds != b0 || c.visits != v0 {
		t.Errorf("draws and moves worked the rows out again: builds %d→%d, visits %d→%d", b0, c.builds, v0, c.visits)
	}
	keys(m, "0")
	if c.builds != b0+1 || c.visits-v0 != 500 {
		t.Errorf("a new word: builds %d, visits %d", c.builds-b0, c.visits-v0)
	}
	b1 := c.builds
	publish(m, generalIndex(append(slices.Clone(ps), client.Person{UserID: "extra"})...))
	m.View()
	if c.builds != b1+1 {
		t.Errorf("a new index: builds %d", c.builds-b1)
	}
	m.goTo(roomRef{0, "ops"})
	m.draft = []rune("@m10")
	m.setPos(4)
	feed(m)
	m.View()
	if c.builds != b1+2 {
		t.Errorf("another room: builds %d", c.builds-b1)
	}
}

// C10, C11 (B8, B9; V-S-3): look-alikes are marked and say what they look
// like, also where the other is in another room of the server; a narrow
// box keeps `looks like @…`; each inserts its own ID.
func TestCompletionPeopleLookAlike(t *testing.T) {
	idx := client.NewPeopleIndexRooms(map[string][]client.Person{
		"general": {{UserID: "alice", Name: "Alice"}, {UserID: "bob", Name: "Bob"}, {UserID: "carol", Name: "Carol Danvers"}},
		"ops":     {{UserID: "aIice", Name: "Mallory"}, {UserID: "caroI", Name: "Carol Danvers"}},
	}, nil)
	for _, o := range []Options{{}, {ASCII: true}} {
		m, _ := atShell(o, 100, 30, idx)
		keys(m, "@")
		s := plainScreen(m)
		mark := "[≈] "
		if o.ASCII {
			mark = "[~=] "
		}
		for _, want := range []string{mark + "@alice", "looks like @aIice", mark + "@carol", "looks like @caroI"} {
			if !strings.Contains(s, want) {
				t.Errorf("ascii %v: no %q:\n%s", o.ASCII, want, s)
			}
		}
		if strings.Contains(s, mark+"@bob") {
			t.Errorf("bob marked:\n%s", s)
		}
		// The name follows `looks like`, after the separator.
		for _, r := range m.compSet().rows {
			if strings.HasPrefix(strings.TrimPrefix(strings.TrimPrefix(r.name, mark), "@"), "carol") && !strings.HasSuffix(r.desc, "Carol Danvers") {
				t.Errorf("desc %q", r.desc)
			}
		}
	}
	// Narrow: `looks like @<other>` stays whole, the name goes first.
	m, _ := atShell(Options{}, 44, 24, idx)
	keys(m, "@car")
	s := plainScreen(m)
	if !strings.Contains(s, "looks like @caroI") || strings.Contains(s, "Danvers") {
		t.Errorf("44 wide:\n%s", s)
	}
	// A look-alike that can be typed inserts exactly that user.
	m, _ = atShell(Options{}, 100, 30, idx)
	publish(m, generalIndex(client.Person{UserID: "alice"}, client.Person{UserID: "aIice"}))
	keys(m, "@")
	ids, _ := personIDs(m)
	if !slices.Equal(ids, []string{"aIice", "alice"}) {
		t.Fatalf("rows %q", ids)
	}
	cpress(m, "enter")
	if string(m.draft) != "@aIice " {
		t.Errorf("draft %q", string(m.draft))
	}
	if sp := m.mentionSpans(m.draft); len(sp) != 1 {
		t.Errorf("spans %v", sp)
	}
}

// C12, C13 (B10; V-S-3; N148): an ID that cannot be typed safely, or is no
// whole A.3 ID, is marked, inserts nothing, keeps the popup open and says
// why.
func TestCompletionPeopleUnsafe(t *testing.T) {
	ps := []client.Person{
		{UserID: "ali\u200bce", Name: "Zero"},
		{UserID: "alicе", Name: "Cyr"}, // a Cyrillic е
		{UserID: "fine.id", Name: "Fine"},
		{UserID: "bidi\u202eid", Name: "Bidi"},
	}
	for _, o := range []Options{{}, {ASCII: true}} {
		m, _ := atShell(o, 100, 30, generalIndex(ps...))
		keys(m, "@")
		bad := map[string]int{}
		for _, mt := range m.compSet().meta {
			bad[mt.id] = mt.bad
		}
		want := map[string]int{"ali\u200bce": compUnsafe, "alicе": compNotAnID, "fine.id": compOK, "bidi\u202eid": compUnsafe}
		for id, w := range want {
			if bad[id] != w {
				t.Errorf("%q: mark %d, want %d", id, bad[id], w)
			}
		}
		mark := "[≈] "
		if o.ASCII {
			mark = "[~=] "
		}
		if s := plainScreen(m); !strings.Contains(s, mark+"@") || strings.Contains(s, "\u202e") || strings.Contains(s, "\u200b") {
			t.Errorf("ascii %v: no %q or a raw control:\n%s", o.ASCII, mark, s)
		}
		ids, _ := personIDs(m)
		for _, tc := range []struct {
			id, note string
		}{
			{"ali\u200bce", "this ID holds characters that cannot be typed safely; not inserted"},
			{"alicе", "this user's ID cannot be written as @id; not inserted"},
		} {
			m.notice = nil
			m.comp.sel, m.comp.selID = slices.Index(ids, tc.id), tc.id
			cmd := cpress(m, "enter")
			if string(m.draft) != "@" || !m.compShown() || m.comp.sel != slices.Index(ids, tc.id) {
				t.Errorf("%q: draft %q, shown %v, sel %d", tc.id, string(m.draft), m.compShown(), m.comp.sel)
			}
			if m.notice == nil || !strings.Contains(m.notice.text.String(), tc.note) || cmd == nil {
				t.Errorf("%q: notice %+v", tc.id, m.notice)
			}
		}
		m.comp.sel, m.comp.selID = slices.Index(ids, "fine.id"), "fine.id"
		cpress(m, "enter")
		if string(m.draft) != "@fine.id " {
			t.Errorf("draft %q", string(m.draft))
		}
	}
	// A row never matches on the characters Ident removed.
	m, _ := atShell(Options{}, 100, 30, generalIndex(client.Person{UserID: "ab\u202ecd", Name: "t"}))
	atWordAt(m, "@ab\u202ec", -1)
	if ids, _ := personIDs(m); len(ids) != 0 {
		t.Errorf("matched the removed character: %q", ids)
	}
	// A twin of a safe ID is marked too, and says what it looks like.
	idx := generalIndex(client.Person{UserID: "alice"}, client.Person{UserID: "ali\u200bce"})
	m, _ = atShell(Options{}, 100, 30, idx)
	keys(m, "@")
	if s := plainScreen(m); strings.Count(s, "looks like") != 2 || !strings.Contains(s, "looks like @alice") {
		t.Errorf("no look-alike on the unsafe row:\n%s", s)
	}
}

// TestN148_UserIDWithNoAtFormNotInserted: a user_id outside A.3's set
// inserts nothing and the notice says why (C13).
func TestN148_UserIDWithNoAtFormNotInserted(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(client.Person{UserID: "аlice", Name: "Cyr"})) // a Cyrillic а
	keys(m, "@")
	if ids, _ := personIDs(m); len(ids) != 1 {
		t.Fatalf("rows %q", ids)
	}
	cpress(m, "enter")
	if string(m.draft) != "@" || m.notice == nil || !strings.Contains(m.notice.text.String(), "this user's ID cannot be written as @id; not inserted") {
		t.Errorf("draft %q, notice %+v", string(m.draft), m.notice)
	}
}

// C14 (B11): Enter puts `@id ` in place of the word, keeps the text after
// the cursor, sends nothing, holds the popup closed, and a1 highlights it;
// the ID typed in full sends; `@Bob` puts `@bob `.
func TestCompletionPeopleChoose(t *testing.T) {
	m, s := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	m.draft = []rune("hi @al now")
	m.setPos(6)
	feed(m)
	cpress(m, "enter")
	if string(m.draft) != "hi @alice  now" || m.pos() != 10 || len(s.posts) != 0 || m.compShown() {
		t.Errorf("draft %q, pos %d, posts %d, shown %v", string(m.draft), m.pos(), len(s.posts), m.compShown())
	}
	if sp := m.mentionSpans(m.draft); len(sp) != 1 || sp[0] != (runSpan{3, 9}) {
		t.Errorf("highlight %v", sp)
	}
	// `@bo`: bob is listed first (typed in full); Down goes to bobby.
	m, s = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("@bo")...)
	cpress(m, "down", "enter")
	if string(m.draft) != "@bobby " || len(s.posts) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
	// Typed in full: Enter sends.
	m, s = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("hi @bob")...)
	cpress(m, "enter")
	if len(s.posts) != 1 || s.posts[0].Text != "hi @bob" || !slices.Equal(s.posts[0].Mentions, []string{"bob"}) {
		t.Errorf("sent %v", s.posts)
	}
	// @Bob puts @bob.
	m, s = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("@Bob")...)
	cpress(m, "enter")
	if string(m.draft) != "@bob " || len(s.posts) != 0 {
		t.Errorf("draft %q, posts %d", string(m.draft), len(s.posts))
	}
	// A choice that would pass the limit inserts nothing.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	m.draft = []rune("@a" + strings.Repeat("x", maxDraft-2))
	m.setPos(2)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	before := string(m.draft)
	cpress(m, "enter")
	if string(m.draft) != before {
		t.Errorf("limit: draft changed")
	}
	// In a command line: /remove and /kick.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("/remove @al")...)
	cpress(m, "enter")
	if string(m.draft) != "/remove @alice " {
		t.Errorf("draft %q", string(m.draft))
	}
}

// C4 (B3): the `/` word comes first; Esc on a `#` word carries over to an
// `@` word the rows move the popup to, and back.
func TestCompletionPeopleWithOtherWords(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "/")
	if s := m.compSet(); s.kind != kindCommand {
		t.Errorf("kind %q", s.kind)
	}
	// `#@b` lists people; Esc closes; backing out to `#` lists rooms, and
	// stays closed: one word for the popup's state.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("#@b")...)
	if s := m.compSet(); !m.compShown() || s.kind != kindPerson {
		t.Fatalf("kind %q, shown %v", s.kind, m.compShown())
	}
	cpress(m, "esc")
	keys(m, "backspace", "backspace")
	if s := m.compSet(); s.kind != kindRoom || m.compShown() {
		t.Errorf("after Esc: kind %q, shown %v", s.kind, m.compShown())
	}
	// The other way: Esc on `#`, then `@` makes it people, still closed.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "#")
	cpress(m, "esc")
	keys(m, "@")
	if s := m.compSet(); s.kind != kindPerson || m.compShown() {
		t.Errorf("after Esc on #: kind %q, shown %v", s.kind, m.compShown())
	}
	// An `@` word alone, after Esc, is its own word: another opens afresh.
	m, _ = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("@b")...)
	cpress(m, "esc")
	keys(m, typed(" @b")...)
	if !m.compShown() {
		t.Error("another @ word stayed closed")
	}
}

// C15 (B12): the rows follow the index; the ▶ stays on its user_id, else
// goes to the first row; no row left hides the popup.
func TestCompletionPeopleFollow(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "@")
	cpress(m, "down", "down") // bobby
	if _, c := personIDs(m); c != "bobby" {
		t.Fatalf("chosen %q", c)
	}
	publish(m, generalIndex(append(slices.Clone(roomPeople), client.Person{UserID: "aaron"})...))
	indexed(m)
	cpress(m, "esc")
	cpress(m, "tab") // reopen: the word is the same
	ids, c := personIDs(m)
	if c != "bobby" || ids[0] != "aaron" {
		t.Errorf("a change elsewhere: rows %q chosen %q", ids, c)
	}
	// bobby leaves: the ▶ goes to the first row.
	publish(m, generalIndex(roomPeople[:3]...))
	indexed(m)
	if ids, c := personIDs(m); c != ids[0] {
		t.Errorf("bobby left: rows %q chosen %q", ids, c)
	}
	// Everyone leaves: nothing shown.
	publish(m, generalIndex(roomPeople[0]))
	indexed(m)
	if m.compShown() {
		t.Error("shown with no row")
	}
}

// C16 (B13): the box stands at the `@`'s column.
func TestCompletionPeoplePlace(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	atWordAt(m, strings.Repeat("a", 33)+" @a", -1)
	var col int
	for _, r := range strings.Split(plainScreen(m), "\n") {
		if i := strings.Index(r, "┌─ people"); i >= 0 {
			col = len([]rune(r[:i]))
		}
	}
	want := -1
	for _, r := range strings.Split(plainScreen(m), "\n") {
		if i := strings.Index(r, "› aaaa"); i >= 0 {
			want = len([]rune(r[:i])) + len([]rune("› "+strings.Repeat("a", 33)+" "))
		}
	}
	if want < 0 || col != want {
		t.Errorf("box at %d, the @ at %d", col, want)
	}
}

// C18 (S-M11): hostile IDs and names draw nothing unsafe, a marker after
// them shows, and what Enter inserts holds no control.
func TestCompletionPeopleHostile(t *testing.T) {
	base, _ := atShell(Options{}, 100, 30, generalIndex(client.Person{UserID: "a", Name: "n"}))
	keys(base, "@")
	plain := screen(base)
	for _, p := range []string{hostile.All, hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi} {
		m, _ := atShell(Options{}, 100, 30, generalIndex(
			client.Person{UserID: "ok" + p + "MARK", Name: p},
			client.Person{UserID: "b", Name: p + "MARK"},
		))
		keys(m, "@")
		if !m.compShown() {
			t.Fatal("not shown")
		}
		s := screen(m)
		hostile.Check(t, "people popup", s, hostile.Styles(plain))
		if !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker:\n%s", ansi.Strip(s))
		}
		for range 3 {
			cpress(m, "enter")
			cpress(m, "down")
		}
		for _, r := range string(m.draft) {
			if unicode.IsControl(r) || strings.ContainsRune(hostile.Bidi, r) {
				t.Errorf("draft %q holds %U", string(m.draft), r)
			}
		}
	}
}

// C19 (B4, B10): over any ID, name and text, no panic, every row is a
// person of the room, and no row inserts an ID IdentUnchanged refuses.
func FuzzCompletionPeople(f *testing.F) {
	for _, s := range []string{"ops", "a b", "ab\u202ecd", "x\x1b[2J", "\u2066id\u2069", "-", "_a_", "é", "a\nb", "\x9b", "ali\u200bce"} {
		f.Add(s, s, s)
	}
	f.Add(hostile.All, hostile.Bidi, hostile.CSI)
	f.Fuzz(func(t *testing.T, id, name, text string) {
		if id == "" {
			t.Skip("the client never lists a member with no user_id")
		}
		m, _ := atShell(Options{}, 100, 30, generalIndex(
			client.Person{UserID: id, Name: name}, client.Person{UserID: "alice", Name: "Alice"}))
		text = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '\n' {
				return -1
			}
			return r
		}, text)
		atWordAt(m, "@"+text, -1)
		ids, _ := personIDs(m) // `@#` lists rooms: none of the people's
		for _, got := range ids {
			if got != id && got != "alice" {
				t.Fatalf("row %q is no member", got)
			}
		}
		keys(m, "ctrl+u")
		keys(m, "@")
		before := string(m.draft)
		ids, _ = personIDs(m)
		m.compSync()
		for i := range ids {
			m.comp.sel, m.comp.selID = i, ids[i]
			cpress(m, "enter")
			got := string(m.draft)
			for _, r := range got {
				if unicode.IsControl(r) || strings.ContainsRune(hostile.Bidi, r) {
					t.Fatalf("id %q: draft %q holds %U", id, got, r)
				}
			}
			if got != before && (!sanitize.IdentUnchanged(ids[i]) || !render.IsA3ID(ids[i]) || got != "@"+ids[i]+" ") {
				t.Fatalf("id %q: draft %q inserted", ids[i], got)
			}
			// A choice is a token a1 sends (B1, N148).
			if sent, _ := mentionsOf([]rune(got), nil); got != before && !slices.Contains(sent, ids[i]) {
				t.Fatalf("id %q: draft %q mentions %q", ids[i], got, sent)
			}
			m.draft, m.back = []rune(before), 0
			m.comp = completion{}
			m.compSync()
		}
		checkGrid(t, m, 100, 30)
	})
}

// C10, C16 (B8, B13): the popup at 100 and 44 columns, with look-alikes and
// an ID that cannot be inserted, without color and in ASCII.
func TestCompletionPeopleGolden(t *testing.T) {
	idx := client.NewPeopleIndexRooms(map[string][]client.Person{
		"general": {
			{UserID: "lars", Name: "Lars"},
			{UserID: "alice", Name: "Alice"},
			{UserID: "aIice", Name: "Mallory the Look-alike"},
			{UserID: "bob", Name: "Bob"},
			{UserID: "bobby", Name: "Bobby T"},
			{UserID: "u_42", Name: "Bo Peep"},
			{UserID: "ali\u200bce", Name: "Zero"},
			{UserID: "аlex", Name: "Cyr"},
			{UserID: "a-person-with-a-very-long-user-id-that-is-cut", Name: "Long"},
		},
	}, nil)
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		draft string
		keys  []string
	}{
		{"people_100x30", Options{}, 100, 30, "hi @a", nil},
		{"people_44x24", Options{}, 44, 24, "hi @a", []string{"down"}},
		{"people_bo100", Options{}, 100, 30, "@bo", nil},
		{"people_nocolor", Options{NoColor: true}, 72, 24, "@", []string{"down", "down"}},
		{"people_ascii", Options{ASCII: true}, 72, 24, "@a", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := atShell(tc.o, tc.w, tc.h, idx)
			atWordAt(m, tc.draft, -1)
			cpress(m, tc.keys...)
			if !m.compShown() {
				t.Fatal("not shown")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// B1: the `@` word starts where a1's scan starts a token, so an ID with an
// inner `@` completes, and an inner `@` a1 reads as part of a run opens no
// popup on itself (found by the code and spec reviews; N148).
func TestCompletionPeopleTokenStart(t *testing.T) {
	ps := append(slices.Clone(roomPeople), client.Person{UserID: "bob@host", Name: "Fed"})
	for _, tc := range []struct {
		draft string
		at    int
		want  []string // the rows; nil: not shown
	}{
		{"@bob@ho", -1, []string{"bob@host"}},
		{"hi @bob@", -1, []string{"bob@host"}},
		{"@alice+@bo", -1, nil},
		{"@alice_@bo", -1, nil},
		{"@alice:@bo", -1, nil},
		{"@.@bo", -1, []string{"bob", "bob@host", "bobby", "u_42"}},
		{"@&ops", 1, nil}, // N21: the & after the cursor
	} {
		m, _ := atShell(Options{}, 100, 30, generalIndex(ps...))
		atWordAt(m, tc.draft, tc.at)
		ids, _ := personIDs(m)
		if m.compShown() != (tc.want != nil) || tc.want != nil && !slices.Equal(ids, tc.want) {
			t.Errorf("%q at %d: shown %v, rows %q, want %q", tc.draft, tc.at, m.compShown(), ids, tc.want)
		}
	}
	// A choice is a token a1 sends.
	m, s := atShell(Options{}, 100, 30, generalIndex(ps...))
	keys(m, typed("hi @bob@h")...)
	cpress(m, "enter", "enter")
	if len(s.posts) != 1 || !slices.Equal(s.posts[0].Mentions, []string{"bob@host"}) {
		t.Errorf("sent %+v", s.posts)
	}
}

// B1, B11 (a1's B1): your own user_id typed in full lists no row, so the
// popup is not shown and Enter sends, even when another member's ID
// starts with it; no ▶ is ever on a row that Enter would not insert
// (found by the code reviews). One character less lists that member, and
// Enter inserts it.
func TestCompletionPeopleSelfTyped(t *testing.T) {
	ps := append(slices.Clone(roomPeople), client.Person{UserID: "larsen", Name: "Larsen"})
	m, s := atShell(Options{}, 100, 30, generalIndex(ps...))
	keys(m, typed("ping @lar")...)
	if ids, _ := personIDs(m); !slices.Equal(ids, []string{"larsen"}) || !m.compShown() {
		t.Fatalf("@lar: rows %q, shown %v", ids, m.compShown())
	}
	keys(m, "s")
	if ids, _ := personIDs(m); ids != nil || m.compShown() {
		t.Fatalf("@lars: rows %q, shown %v", ids, m.compShown())
	}
	cpress(m, "down", "enter")
	if len(s.posts) != 1 || s.posts[0].Text != "ping @lars" || !slices.Equal(s.posts[0].Mentions, []string{"lars"}) {
		t.Errorf("draft %q, sent %+v", string(m.draft), s.posts)
	}
	m, s = atShell(Options{}, 100, 30, generalIndex(ps...))
	keys(m, typed("ping @lar")...)
	cpress(m, "enter")
	if string(m.draft) != "ping @larsen " || len(s.posts) != 0 {
		t.Errorf("draft %q, sent %+v", string(m.draft), s.posts)
	}
}

// B4: a name with nothing visible after sanitizing is left out (found by
// the code review).
func TestCompletionPeopleInvisibleName(t *testing.T) {
	m, _ := atShell(Options{}, 100, 30, generalIndex(
		client.Person{UserID: "alice", Name: "\u2800\u2800"},
		client.Person{UserID: "aIice", Name: "\u200b"},
		client.Person{UserID: "bob", Name: " \u2800 "},
	))
	keys(m, "@")
	for _, r := range m.compSet().rows {
		if strings.Contains(r.desc, "\u2800") || strings.HasSuffix(r.desc, " · ") || strings.Contains(r.name, "bob") && r.desc != "" {
			t.Errorf("row %q shows the name: %q", r.name, r.desc)
		}
	}
}

// B5: an ID wider than sanitize.MaxIdentWidth still matches past the
// width Ident cuts it to (found by the code review).
func TestCompletionPeopleLongID(t *testing.T) {
	long := strings.Repeat("a", 70)
	m, _ := atShell(Options{}, 100, 30, generalIndex(client.Person{UserID: long}))
	atWordAt(m, "@"+long[:66], -1)
	if ids, _ := personIDs(m); !slices.Equal(ids, []string{long}) {
		t.Errorf("rows %q", ids)
	}
}

// B8: a narrow box keeps `looks like @<other>` whole, the ID column giving
// way, so each row says which user it looks like (found by the code
// review); a name that reads like the notice changes no layout.
func TestCompletionPeopleLookAlikeNarrow(t *testing.T) {
	m, _ := atShell(Options{}, 44, 24, generalIndex(
		client.Person{UserID: "alice"}, client.Person{UserID: "aIice"},
		client.Person{UserID: "a-person-with-a-very-long-id", Name: "Long"},
	))
	keys(m, typed("hi @a")...)
	s := plainScreen(m)
	for _, want := range []string{"looks like @aIice", "looks like @alice"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, mt := range m.compSet().meta {
		if (mt.id == "alice") != (mt.alike == "aIice") {
			t.Errorf("%q: alike %q", mt.id, mt.alike)
		}
	}
	m, _ = atShell(Options{}, 44, 24, generalIndex(client.Person{UserID: "mallory", Name: "looks like @bob"}))
	keys(m, "@")
	if mt := m.compSet().meta; len(mt) != 1 || mt[0].alike != "" {
		t.Errorf("a name made a look-alike: %+v", mt)
	}
}
