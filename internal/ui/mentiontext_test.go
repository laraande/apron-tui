package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Mentions in message text (slice M3.3a3, docs/briefs/M3.3a3.md).

// textPane is #general of Example Chat signed in as lars, showing recs,
// with idx as the people index the shell reads (nil: none published).
func textPane(o Options, w, h int, idx *client.PeopleIndex, recs ...rec) *Shell {
	m, _ := inputShell(o, w, h)
	m.goTo(roomRef{0, "general"})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	v := viewOf(recs...)
	v.RoomID = m.cur.id
	v.You = "lars"
	feed(m, serverMsg{0, v})
	publish(m, idx)
	return m
}

// rows is the pane's plain text rows holding s, trimmed.
func rowsWith(m *Shell, s string) []string {
	var out []string
	for _, r := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if strings.Contains(r, s) {
			out = append(out, strings.TrimRight(r, " "))
		}
	}
	return out
}

func hasRow(t *testing.T, m *Shell, want string) {
	t.Helper()
	for _, r := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if strings.Contains(r, want) {
			return
		}
	}
	t.Errorf("no row holds %q:\n%s", want, ansi.Strip(m.View().Content))
}

func noRow(t *testing.T, m *Shell, bad string) {
	t.Helper()
	if r := rowsWith(m, bad); len(r) > 0 {
		t.Errorf("a row holds %q: %q", bad, r)
	}
}

// C6 (item 3, S-M1, B5): mallory's name is Alice, as another user's: the
// text draws @mallory, not @mallory (Alice).
func TestMentionNameNotAddedWhenShared(t *testing.T) {
	idx := generalIndex(
		client.Person{UserID: "alice", Name: "Alice"},
		client.Person{UserID: "mallory", Name: "Alice"},
		client.Person{UserID: "u_42", Name: "Bo Peep"},
	)
	m := textPane(Options{}, 100, 30, idx, rec{id: at(4, 14, 30), from: "mallory", name: "Alice", text: "@mallory is me, @u_42 too", mentions: []string{"mallory", "u_42"}})
	hasRow(t, m, "@mallory is me, @u_42 (Bo Peep) too")
	noRow(t, m, "@mallory (")
	// Among the pane's authors too: the index knows only mallory, but
	// another author of the pane shows the name Alice.
	idx = generalIndex(client.Person{UserID: "mallory", Name: "Alice"})
	m = textPane(Options{}, 100, 30, idx,
		rec{id: at(4, 14, 29), from: "alice", name: "Alice", text: "hello"},
		rec{id: at(4, 14, 30), from: "mallory", name: "Alice", text: "@mallory is me", mentions: []string{"mallory"}})
	hasRow(t, m, "@mallory is me")
	noRow(t, m, "@mallory (")
}

// C7 (B5): when a name follows.
func TestMentionNameRules(t *testing.T) {
	long := strings.Repeat("x", 100)
	idx := generalIndex(
		client.Person{UserID: "u_42", Name: "Bo Peep"},
		client.Person{UserID: "bob", Name: "Bob"},
		client.Person{UserID: "at", Name: "@boss"},
		client.Person{UserID: "tilde", Name: "~server"},
		client.Person{UserID: "hash", Name: "#ops"},
		client.Person{UserID: "blank", Name: "\u200b"},
		client.Person{UserID: "braille", Name: "\u2800"},
		client.Person{UserID: "carol", Name: "Carol"},
		client.Person{UserID: "longname", Name: long},
	)
	text := "@u_42 @bob @at @tilde @hash @blank @braille @longname @carol @dave"
	rec := rec{id: at(4, 14, 30), from: "u_42", name: "Bo Peep", text: text, mentions: []string{"u_42", "bob", "at", "tilde", "hash", "blank", "braille", "longname", "dave"}}
	m := textPane(Options{}, 200, 30, idx, rec)
	rows := strings.Join(rowsWith(m, "@u_42"), "\n")
	want := "@u_42 (Bo Peep) @bob @at @tilde @hash @blank @braille @longname (" + strings.Repeat("x", 23) + "…) @carol @dave"
	if !strings.Contains(rows, want) {
		t.Errorf("row %q, want it to hold %q", rows, want)
	}
}

// C11 (B7): a new index draws names and marks again; before any index a
// mention is styled with neither; an ID Ident would change is marked
// without an index.
func TestMentionFollowsIndex(t *testing.T) {
	r := rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "@u_42 and @alice and @ali\u200bce", mentions: []string{"u_42", "alice", "ali\u200bce"}}
	m := textPane(Options{}, 120, 30, nil, r)
	hasRow(t, m, "@u_42 and @alice and [≈] @ali\u200bce")
	noRow(t, m, "(Bo")
	publish(m, generalIndex(client.Person{UserID: "u_42", Name: "Bo Peep"}, client.Person{UserID: "alice", Name: "Alice"}))
	indexed(m)
	hasRow(t, m, "@u_42 (Bo Peep) and @alice and [≈] @ali\u200bce")
	publish(m, generalIndex(client.Person{UserID: "u_42", Name: "Bo P"}, client.Person{UserID: "alice", Name: "Alice"},
		client.Person{UserID: "aIice", Name: "Alice"}))
	indexed(m)
	hasRow(t, m, "@u_42 (Bo P) and [≈] @alice and [≈] @ali\u200bce")
}

// bodies are the lines slices the pane holds for its items, by item key.
func bodyLines(m *Shell) map[itemKey]*render.Line {
	out := map[itemKey]*render.Line{}
	for k, b := range m.panes[m.cur].bodies {
		if len(b.lines) > 0 {
			out[k] = &b.lines[0]
		}
	}
	return out
}

// C12 (B7): a new index renders again only the messages that hold an `@`,
// and a draw with no change renders none. A count, not time: a message
// rendered again holds new lines.
func TestMentionRenderWorkBound(t *testing.T) {
	m := textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "u_42", Name: "Bo Peep"}),
		rec{id: at(4, 14, 28), from: "bob", name: "Bob", text: "no mention here"},
		rec{id: at(4, 14, 29), from: "bob", name: "Bob", text: "or here", markdown: true},
		rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "@u_42 swap?", mentions: []string{"u_42"}},
		rec{id: at(4, 14, 31), from: "bob", name: "Bob", text: "cc @&ops"})
	m.View()
	before := bodyLines(m)
	if len(before) != 4 {
		t.Fatalf("%d bodies held, want 4", len(before))
	}
	m.View()
	for k, p := range bodyLines(m) {
		if before[k] != p {
			t.Errorf("a draw with no change rendered %v again", k)
		}
	}
	publish(m, generalIndex(client.Person{UserID: "u_42", Name: "Bo Peep T"}))
	indexed(m)
	m.View()
	after := bodyLines(m)
	var again []int
	for k, p := range after {
		if before[k] != p {
			again = append(again, int(k.id))
		}
	}
	if len(again) != 2 {
		t.Errorf("%d bodies rendered again, want the 2 that hold an @", len(again))
	}
}

// C16 (S-M11): a hostile ID, name and text draw nothing unsafe, and the
// marker after them shows. Each comes out of a frame that carries it as
// hostile.JSON writes it, so the escapes decoded on read are covered too.
func TestMentionHostile(t *testing.T) {
	base := textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "a", Name: "n"}), rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "@a MARK"})
	for _, h := range []string{hostile.All, hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi} {
		var f struct {
			User proto.User `json:"user"`
			Text string     `json:"text"`
		}
		frame := `{"user":{"user_id":"ok` + hostile.JSON(h) + `x","name":"` + hostile.JSON(h) + `NAME"},"text":"` + hostile.JSON(h) + `"}`
		if err := proto.Unmarshal([]byte(frame), &f); err != nil {
			t.Fatal(err)
		}
		id, p := f.User.UserID, f.Text
		idx := generalIndex(client.Person{UserID: id, Name: f.User.Name.V}, client.Person{UserID: "b" + p, Name: p})
		for _, md := range []bool{false, true} {
			m := textPane(Options{}, 100, 30, idx, rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: md,
				text: "@" + id + " @b" + p + " @&" + p + " " + p + "MARK", mentions: []string{id, "b" + p}})
			s := m.View().Content
			hostile.Check(t, "mention text", s, hostile.Styles(base.View().Content+styleSample))
			if !strings.Contains(ansi.Strip(s), "MARK") {
				t.Errorf("no marker:\n%s", ansi.Strip(s))
			}
		}
	}
}

// B4 (V-S-3): in markdown a character reference can write the `@`
// (`&#64;aIice` is drawn `@aIice`): the look-alike is marked all the same,
// and a listed one is styled (found by the code review).
func TestMentionEntityAt(t *testing.T) {
	idx := generalIndex(client.Person{UserID: "alice", Name: "Alice"}, client.Person{UserID: "aIice", Name: "Al"},
		client.Person{UserID: "u_42", Name: "Bo Peep"})
	for _, text := range []string{"ask &#64;aIice for the key", "ask &commat;aIice for the key", "ask &#x40;aIice for the key"} {
		m := textPane(Options{}, 100, 30, idx, rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: true, text: text})
		hasRow(t, m, "ask [≈] @aIice for the key")
	}
	m := textPane(Options{}, 100, 30, idx, rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: true,
		text: "&#64;u_42 swap?", mentions: []string{"u_42"}})
	hasRow(t, m, "@u_42 (Bo Peep) swap?")
}

// A pane reads the people index of its own server, not the one in view
// (found by the spec review).
func TestMentionPeopleOfPaneServer(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "general"})
	idx0, idx1 := generalIndex(client.Person{UserID: "a", Name: "A"}), generalIndex(client.Person{UserID: "b", Name: "B"})
	m.people = func(i int) *client.PeopleIndex { return []*client.PeopleIndex{idx0, idx1}[i] }
	if got := m.peopleOfPane(m.paneOf(roomRef{1, "x"})); got != idx1 {
		t.Errorf("server 1's pane read %p, want server 1's index %p", got, idx1)
	}
	if got := m.peopleOfPane(m.paneOf(roomRef{0, "general"})); got != idx0 {
		t.Errorf("server 0's pane read %p, want %p", got, idx0)
	}
}

// styleSample holds the styles a mention, yours, a role and the marks use,
// which the hostile check allows besides the screen's own.
const styleSample = "\x1b[1;36m \x1b[1;7;33m \x1b[2;3;35m \x1b[33m \x1b[2m \x1b[m"

// C18: the mockup's steps 3, 4 and 7, as the pane draws them.
func TestMentionTextGolden(t *testing.T) {
	people := generalIndex(
		client.Person{UserID: "lars", Name: "Lars"},
		client.Person{UserID: "bob", Name: "Bob"},
		client.Person{UserID: "u_42", Name: "Bo Peep"},
		client.Person{UserID: "carol", Name: "Carol"},
		client.Person{UserID: "alice", Name: "Alice"},
		client.Person{UserID: "mallory", Name: "Alice"},
		client.Person{UserID: "ali\u200bce", Name: "Alice"},
	)
	recs := []rec{
		{id: at(4, 10, 7), from: "lars", name: "Lars", text: "@bob @u_42 swap Friday?\ncc @carol @&ops", mentions: []string{"bob", "u_42"}},
		{id: at(4, 10, 9), from: "u_42", name: "Bo Peep", text: "@lars sure, I'll take Friday then", mentions: []string{"lars"}},
		{id: at(4, 10, 11), from: "mallory", name: "Alice", text: "@mallory is me. ask @alice\nor @ali\u200bce", mentions: []string{"mallory", "alice", "ali\u200bce"}},
		{id: at(4, 10, 12), from: "alice", name: "Alice", text: "that second one isn't me"},
	}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
	}{
		{"full100", Options{}, 100, 24},
		{"phone44", Options{}, 44, 30},
		{"nocolor", Options{NoColor: true}, 100, 24},
		{"ascii", Options{ASCII: true, NoColor: true}, 100, 24},
		{"ascii44", Options{ASCII: true}, 44, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := textPane(tc.o, tc.w, tc.h, people, recs...)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// N86 (docs/DESIGN.md §4.3): a name that is another user's user_id does not
// follow a mention, whether the people index or only the pane's authors
// know that user; the ID's owner keeps their name.
func TestN86_MentionNameIsAnotherID(t *testing.T) {
	r := rec{id: at(4, 14, 30), from: "bo", name: "Bo", text: "@mallory is me, @alice too", mentions: []string{"mallory", "alice"}}
	m := textPane(Options{}, 100, 30, generalIndex(
		client.Person{UserID: "alice", Name: "Alice Smith"},
		client.Person{UserID: "mallory", Name: "alice"}), r)
	hasRow(t, m, "@mallory is me, @alice (Alice Smith) too")
	m = textPane(Options{}, 100, 30, generalIndex(client.Person{UserID: "mallory", Name: "alice"}),
		rec{id: at(4, 14, 29), from: "alice", name: "Alice Smith", text: "hello"}, r)
	hasRow(t, m, "@mallory is me, @alice too")
}

// N86: a mention already drawn loses its name when the user whose ID it is
// becomes an author of the pane, with the people index and the message as
// they were.
func TestN86_MentionRedrawnWhenIDOwnerAppears(t *testing.T) {
	r := rec{id: at(4, 14, 30), from: "bo", name: "Bo", text: "ask @mallory", mentions: []string{"mallory"}}
	idx := generalIndex(client.Person{UserID: "mallory", Name: "alice"})
	m := textPane(Options{}, 100, 30, idx, r)
	hasRow(t, m, "ask @mallory (alice)")
	v := viewOf(r, rec{id: at(4, 14, 31), from: "alice", name: "Alice Smith", text: "hello"})
	v.RoomID, v.You = m.cur.id, "lars"
	feed(m, serverMsg{0, v})
	s := plainScreen(m)
	if !strings.Contains(s, "ask @mallory") || strings.Contains(s, "@mallory (alice)") {
		t.Errorf("the mention was not drawn again without its name:\n%s", s)
	}
}
