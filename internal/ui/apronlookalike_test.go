package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// alikeCases are rooms not joined whose title the message does not draw
// (docs/DESIGN.md §4.3): the line of an Apron link and the text after its
// Enter name them by their ID, as the message does (F1, F2). The sidebar
// holds `#general`, and the room `#ops` with its threads.
var alikeCases = []struct {
	name, id string
	list     serverMsg
	want     string
}{
	{"a joined room's title", "r9", roomsListed(0, nj("r9", "General")), "#r9"},
	{"another known room's title", "r9", roomsListed(0, nj("r9", "Plans"), nj("r8", "plans")), "#r9"},
	{"a title that could read as a user", "r9", roomsListed(0, nj("r9", "~bob")), "#r9"},
	{"a title that could read as a role", "r9", roomsListed(0, nj("r9", "@&ops")), "#r9"},
	{"a title that reads as two rooms", "r9", roomsListed(0, nj("r9", "#General #Ops")), "#r9"},
	{"a title with a # inside", "r9", roomsListed(0, nj("r9", "C# help")), "#r9"},
	{"another known room's ID", "r9", roomsListed(0, nj("r9", "r8"), nj("r8", "Plans")), "#r9"},
	{"a title that is only a lock", "r9", roomsListed(0, nj("r9", "🔒")), "#r9"},
	{"a title that is only a muted mark", "r9", roomsListed(0, nj("r9", "🔕")), "#r9"},
	{"a known room without a title", "r9", roomsListed(0, nj("r9", "")), "#r9"},
	{"a private room titled only a lock", "r9", roomsListed(0, client.NotJoinedRoom{ID: "r9", Title: "🔒", Private: true}), "🔒 r9"},
	{"a thread titled only a mark, after its room", "t9", threadsListed("ops", nj("t9", "🔕")), "#ops › t9"},
	{"a thread titled only a mark, without its room", "t9", threadsListed("gone", nj("t9", "🔕")), "#t9"},
	{"a private room", "r9", roomsListed(0, client.NotJoinedRoom{ID: "r9", Title: "General", Private: true}), "🔒 r9"},
	{"a thread after its room", "t9", threadsListed("ops", nj("t9", "General")), "#ops › t9"},
	{"a thread without its room", "t9", threadsListed("gone", nj("t9", "General")), "#t9"},
}

// C1 (F1).
func TestApronLineNamesLookAlikeByID(t *testing.T) {
	for _, tc := range alikeCases {
		t.Run(tc.name, func(t *testing.T) {
			m := knownOn(t, Options{}, 100, 30, "<apron:?room="+tc.id+"&message=5>", tc.list)
			want := "Apron link · not joined · " + tc.want + ", a message"
			if head, _ := rowsOfView(t, m, 0); head != want {
				t.Errorf("host line %q, want %q", head, want)
			}
		})
	}
}

// C1 (F2): the bar's text, and its short form.
func TestApronEnterNamesLookAlikeByID(t *testing.T) {
	for _, tc := range alikeCases {
		t.Run(tc.name, func(t *testing.T) {
			m := knownOn(t, Options{}, 100, 30, "<apron:?room="+tc.id+">", tc.list)
			keys(m, "enter")
			short := "copied; you are not in " + tc.want
			if want := short + ": /join " + tc.id; noteText(m) != want {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
			if m.notice.short.String() != short {
				t.Errorf("short %q, want %q", m.notice.short, short)
			}
		})
	}
}

// lineAndBar are the host line of an Apron link to room id, opened again,
// and the bar's text after Enter on it.
func lineAndBar(t *testing.T, m *Shell) (string, string) {
	t.Helper()
	if m.links != nil {
		keys(m, "q")
	}
	keys(m, "o")
	plainScreen(m)
	head, _ := rowsOfView(t, m, 0)
	step(m, time.Minute)
	keys(m, "enter")
	return head, noteText(m)
}

// C2 (F1): the name follows the title, at the next opening of the view.
func TestApronLookAlikeFollowsRename(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "<apron:?room=r9>", roomsListed(0, nj("r9", "Plans")))
	for _, tc := range []struct{ title, name string }{
		{"Plans", "#Plans"},
		{"General", "#r9"},
		{"Releases", "#Releases"},
	} {
		feed(m, serverMsg{0, client.RoomsNamed{Rooms: []client.NamedRoom{{ID: "r9", Title: tc.title}}}})
		head, said := lineAndBar(t, m)
		if want := "Apron link · not joined · " + tc.name; head != want {
			t.Errorf("%s: host line %q, want %q", tc.title, head, want)
		}
		if want := "copied; you are not in " + tc.name + ": /join r9"; said != want {
			t.Errorf("%s: bar %q, want %q", tc.title, said, want)
		}
	}
}

// C3 (F1, F2): on another server, the clash is looked for among that server's
// rooms, not the message's.
func TestApronLookAlikeOnAnotherServer(t *testing.T) {
	const link = "<apron:?server=wss://home.example/&room=r9>"
	for _, tc := range []struct {
		title, name string
		others      []client.NotJoinedRoom
	}{
		{"General", "#General", nil}, // the message's server has one, this one none
		{"Plans", "#r9", []client.NotJoinedRoom{nj("r8", "plans")}},
	} {
		m := knownShell(Options{}, 100, 30, link, true)
		feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab",
			Capabilities: []string{"rooms"}}}},
			roomsListed(1, append(tc.others, nj("r9", tc.title))...))
		m.servers[1].state, m.servers[1].hasRooms = client.Live, true
		keys(m, "up")
		head, said := lineAndBar(t, m)
		if want := "Apron link · not joined · " + tc.name + " in Home Lab"; head != want {
			t.Errorf("%s: host line %q, want %q", tc.title, head, want)
		}
		if want := "copied; you are not in " + tc.name + " on Home Lab"; said != want {
			t.Errorf("%s: bar %q, want %q", tc.title, said, want)
		}
	}
}

// F3: a title that is the ID ignoring case stays, and one only one room has.
func TestApronTitleThatIsTheIDStays(t *testing.T) {
	for id, title := range map[string]string{"lab": "Lab", "r9": "Plans"} {
		m := knownOn(t, Options{}, 100, 30, "<apron:?room="+id+">", roomsListed(0, nj(id, title)))
		head, said := lineAndBar(t, m)
		if want := "Apron link · not joined · #" + title; head != want {
			t.Errorf("host line %q, want %q", head, want)
		}
		if want := "copied; you are not in #" + title + ": /join " + id; said != want {
			t.Errorf("bar %q, want %q", said, want)
		}
	}
}

// F3, as the user decided on 2026-12-24: a title that is the ID ignoring case
// stays also beside a joined room with the same title. The address under the
// line tells them apart; that room's name takes the ID's place after /join
// (N44).
func TestApronTitleThatIsTheIDStaysBesideItsTwin(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "<apron:?room=GENERAL>", roomsListed(0, nj("GENERAL", "General")))
	feed(m, roomsPut(0, client.Room{ID: "general", Title: "General"}))
	head, said := lineAndBar(t, m)
	if want := "Apron link · not joined · #General"; head != want {
		t.Errorf("host line %q, want %q", head, want)
	}
	if want := "copied; you are not in #General: /join it first"; said != want {
		t.Errorf("bar %q, want %q", said, want)
	}
	shows(t, m, "apron:?room=GENERAL")
}

// The user's decision of 2026-12-24 for M3.10i: a look-alike room open to
// read keeps its title, as its sidebar row does, and is named by its ID again
// once it is no longer open.
func TestApronLookAlikeOpenToReadKeepsTitle(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "<apron:?room=r9>", roomsListed(0, nj("r9", "General")))
	keys(m, "q")
	keys(m, append([]string{"ctrl+k"}, typed("general")...)...)
	keys(m, "down", "enter")
	if !m.reading() {
		t.Fatalf("not open to read:\n%s", plainScreen(m))
	}
	check := func(name string) {
		t.Helper()
		k := apronKeys{room: "r9"}
		where, ref := m.apronWhere(k, 0)
		if lead, _, _ := m.apronLead(k, 0, &apronNames{}); lead.String() != name {
			t.Errorf("lead %q, want %q", lead, name)
		}
		short := "you are not in " + name
		if text, _ := m.apronWhy(where, k, ref); text != short+": /join r9" {
			t.Errorf("Enter text %q, want %q", text, short+": /join r9")
		}
	}
	check("#General")
	keys(m, append([]string{"ctrl+k"}, typed("ops")...)...)
	keys(m, "enter")
	if m.reading() {
		t.Fatalf("still open to read:\n%s", plainScreen(m))
	}
	check("#r9")
}

// F4: /join keeps the title.
func TestJoinLookAlikeKeepsTitle(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	feed(m, roomsListed(0, nj("r9", "General")))
	joinLineRun(m, "/join r9")
	if want := "joining #General" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	feed(m, outboxOf(joinEntry(401, "r9", client.Queued)))
	keys(m, "x", "backspace") // an edit ends the follow
	feed(m, roomsPut(0, client.Room{ID: "r9", Title: "General"}), joinEnd(401, "r9", nil), outboxOf())
	if noteText(m) != "joined #General" {
		t.Errorf("bar %q", noteText(m))
	}
}

// F5 (S-M11): a look-alike room's ID, as hostile as a link that can be read
// allows, draws nothing unsafe in the line or the bar, and neither is wider
// than the screen.
func TestApronLookAlikeHostileID(t *testing.T) {
	id := hostile.Bidi + "\u200b\u200d\u2060\ufeff" + strings.Repeat("漢", 700) + "QQ"
	if !proto.ValidOpaqueID(id) || len(id) > maxLearnedID {
		t.Fatal("not an ID a link and a list can name")
	}
	var link strings.Builder
	link.WriteString("apron:?room=")
	for i := range len(id) {
		fmt.Fprintf(&link, "%%%02X", id[i])
	}
	for _, w := range []int{100, 44} {
		plain := knownOn(t, Options{}, w, 30, "<apron:?room=r9>", roomsListed(0, nj("r9", "General")))
		m := knownOn(t, Options{}, w, 30, "<"+link.String()+">", roomsListed(0, nj(id, "General")))
		allowed := hostile.Styles(plain.View().Content)
		keys(plain, "enter")
		for sgr := range hostile.Styles(plain.View().Content) {
			allowed[sgr] = true
		}
		check := func() {
			t.Helper()
			hostile.Check(t, "look-alike ID", m.View().Content, allowed)
			checkGrid(t, m, w, 30)
		}
		check()
		head, _ := rowsOfView(t, m, 0)
		if !strings.HasPrefix(head, "Apron link · not joined · #漢") || sanitize.StringWidth(head) > w {
			t.Errorf("%d: host line %q", w, head)
		}
		keys(m, "enter")
		check()
		if !strings.HasPrefix(noteText(m), "copied; you are not in #漢") {
			t.Errorf("%d: bar %q", w, noteText(m))
		}
		if !strings.Contains(lastRow(m), "you are not in #漢") {
			t.Errorf("%d: drawn %q", w, lastRow(m))
		}
	}
}

// F1, F5: at 44 columns the ID is whole.
func TestApronLookAlikeGolden(t *testing.T) {
	const id = "1724803200042"
	m := knownOn(t, Options{}, 44, 24, "<apron:?room="+id+">", roomsListed(0, nj(id, "General")))
	checkGrid(t, m, 44, 24)
	golden.RequireEqual(t, screen(m))
}
