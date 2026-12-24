package ui

import (
	"fmt"
	"hash/fnv"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"golang.org/x/net/idna"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Short labels for Apron links (slice M3.10f, docs/briefs/M3.10f.md).

func rrow(id, title string) client.RoomRow {
	return client.RoomRow{Room: client.Room{ID: id, Title: title}}
}

func trow(id, title, parent string) client.RoomRow {
	return client.RoomRow{Room: client.Room{ID: id, Title: title, Parent: parent}}
}

func privRow(id, title string, people ...client.Person) client.RoomRow {
	r := rrow(id, title)
	r.Private = true
	if len(people) > 0 {
		r.People = &client.People{Known: true, Others: people}
	}
	return r
}

// defaultRows are the rooms of chat.example in these tests.
func defaultRows() []client.RoomRow {
	return []client.RoomRow{
		rrow("general", "General"), rrow("ops", "ops"), trow("dep", "Friday's deploy", "ops"),
	}
}

type labelSrv struct {
	addr, title string
	rows        []client.RoomRow
}

// labelShell is a shell with #general of the first server in view, showing a
// message with text; each server is live with its rooms. The clock is at
// paneNow, in UTC.
func labelShell(o Options, w, h int, text string, servers ...labelSrv) *Shell {
	var s []Server
	for _, x := range servers {
		s = append(s, Server{Address: x.addr, Session: &client.Session{}})
	}
	m := shellWith(o, w, h, s)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	for i, x := range servers {
		feed(m, serverMsg{i, client.StateChanged{State: client.Live}},
			serverMsg{i, client.ServerChanged{Server: proto.Server{Title: x.title, Capabilities: []string{"rooms"}}}},
			serverMsg{i, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}},
			serverMsg{i, client.RoomList{Listed: true, Rooms: x.rows}})
	}
	m.goTo(roomRef{0, "general"})
	if text != "" {
		showText(m, text)
	}
	return m
}

// showText shows one message of text, its ID of the text's own: a new text is
// a new message.
func showText(m *Shell, text string) {
	h := fnv.New32a()
	h.Write([]byte(text))
	v := viewOf(rec{id: at(4, 10, 0) + int64(h.Sum32()%3600000), from: "bob", name: "Bob", text: text})
	v.RoomID = m.cur.id
	feed(m, serverMsg{0, v})
}

func chat(rows ...client.RoomRow) labelSrv {
	if rows == nil {
		rows = defaultRows()
	}
	return labelSrv{"wss://chat.example/", "Example Chat", rows}
}

func north() labelSrv {
	return labelSrv{"wss://north.example/", "North Club", []client.RoomRow{rrow("ops", "ops"), trow("dep", "Plans", "ops")}}
}

// bodyOf is the drawn body of the first message of the current pane, without
// the gutter, its lines joined by a space.
func bodyOf(m *Shell, w int) string {
	p := m.layoutPane()
	var out []string
	for i := range p.items {
		for _, l := range m.body(p, &p.items[i], w) {
			out = append(out, strings.TrimSpace(strings.TrimLeft(l.Text(), "▏│|: ")))
		}
	}
	return strings.Join(out, " ")
}

const toNorth = "apron:?server=wss%3A%2F%2Fnorth.example%2F&room="

// C1 (B1, B3): where a link leads.
func TestLabelWhereALinkLeads(t *testing.T) {
	for _, tc := range []struct{ name, link, want string }{
		{"a room", "apron:?room=ops", "↗ #ops"},
		{"the https form", "https://link.apron.chat/#room=ops", "↗ #ops"},
		{"a thread", "apron:?room=dep", "↗ #ops › Friday's deploy"},
		{"a message", "apron:?room=ops&message=1724803200042", "↗ Message in #ops"},
		{"a message not loaded", "apron:?room=ops&message=nonsense", "↗ Message in #ops"},
		{"an empty message", "apron:?room=ops&message=", "↗ #ops"},
		{"a user key", "apron:?room=ops&user=ada", "↗ #ops"},
		{"another server", toNorth + "ops", "↗ #ops on North Club"},
		{"own server named", "apron:?server=wss%3A%2F%2Fchat.example%2F&room=ops", "↗ #ops"},
		{"a token", "apron:?room=ops&token=x", ""},
		{"unread", "apron:?room=ops&server=nonsense", ""},
		{"no room", "apron:?user=ada", ""},
		{"a full-width host that opens as link.apron.chat, as `o` follows it", "[y](https://\uff4cink.apron.chat/#room=ops)", "y <↗ #ops>"},
		{"a changed host", "[y](&#27;[31mhttps://\uff4cink.apron.chat/#room=ops)", ""},
		{"not joined", "apron:?room=nope", ""},
		{"not listed", "apron:?server=wss%3A%2F%2Fnowhere.example%2F&room=ops", ""},
		{"not an Apron link", "https://chat.example/#room=ops", "https://chat.example/#room=ops"},
	} {
		text := tc.link
		if text[0] != '[' {
			text = "<" + text + ">"
		}
		m := labelShell(Options{}, 120, 30, "", chat(), north())
		v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: true, text: text})
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		got := bodyOf(m, 120)
		want := tc.want
		if want == "" && got != "" && !strings.Contains(got, "↗") {
			continue
		}
		if got != want {
			t.Errorf("%s: %q, want %q", tc.name, got, want)
		}
	}
	// A learned room is not joined; a connection down keeps the label; a
	// signed out server has no rooms.
	m := labelShell(Options{}, 120, 30, "apron:?room=away <"+toNorth+"ops>", chat(), north())
	feed(m, serverMsg{0, client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "away", Title: "Away"}}}})
	showText(m, "see https://link.apron.chat/#room=away and "+"https://link.apron.chat/#server=wss://north.example/&room=ops")
	const north1 = "↗ #ops on North Club"
	if got := bodyOf(m, 120); !strings.Contains(got, "#room=away") || !strings.Contains(got, north1) {
		t.Errorf("learned: %q", got)
	}
	for i := range 2 {
		feed(m, serverMsg{i, client.StateChanged{State: client.Backoff}})
	}
	if got := bodyOf(m, 120); !strings.Contains(got, north1) {
		t.Errorf("connection down: %q", got)
	}
	feed(m, serverMsg{1, client.RoomList{}}, serverMsg{1, client.StateChanged{State: client.SignedOut}})
	if got := bodyOf(m, 120); strings.Contains(got, "↗") {
		t.Errorf("signed out: %q", got)
	}
}

// C2 (B2): where a link stands.
func TestLabelWhereALinkStands(t *testing.T) {
	const link = "https://link.apron.chat/#room=ops"
	for k, tc := range []struct {
		name, text string
		md, label  bool
	}{
		{"running text", "see " + link + " now", false, true},
		{"markdown running text", "see " + link + " now", true, true},
		{"markdown link", "[here](" + link + ")", true, true},
		{"autolink", "<apron:?room=ops>", true, true},
		{"image", "![pic](" + link + ")", true, true},
		{"heading", "# " + link, true, true},
		{"table", "| a |\n|---|\n| " + link + " |", true, true},
		{"code span", "`" + link + "`", true, false},
		{"code block", "```\n" + link + "\n```", true, false},
		{"a bare apron link", "see apron:?room=ops", false, false},
		{"after an escape", "\x1b[m" + link, false, false},
	} {
		m := labelShell(Options{}, 120, 30, "", chat())
		v := viewOf(rec{id: at(4, 14, 30+k), from: "bob", name: "Bob", markdown: tc.md, text: tc.text})
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		got := bodyOf(m, 120)
		if strings.Contains(got, "↗ #ops") != tc.label {
			t.Errorf("%s: %q, label %v", tc.name, got, tc.label)
		}
		if tc.label && strings.Contains(got, "room=ops") {
			t.Errorf("%s: the address stays: %q", tc.name, got)
		}
	}
	// A server's description in the server panel has none.
	m := labelShell(Options{}, 120, 40, "", chat())
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms"}, Description: "read " + link}}})
	keys(m, "f3")
	if got := topRow(m, "Description"); got != "read "+link {
		t.Errorf("the description: %q", got)
	}
	// A notice and an unsent post have labels; a command's row does not.
	m = labelShell(Options{}, 120, 30, "hello", chat())
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{RoomID: "general", Body: &proto.Body{Text: proto.Some("note " + link)}}}})
	feed(m, outboxOf(post(101, "unsent "+link, client.Queued), command(102, "/topic "+link, client.Queued)))
	p := plainScreen(m)
	for _, want := range []string{"note ↗ #ops", "unsent ↗ #ops", "/topic https://link.apron.chat/#room=ops"} {
		if !strings.Contains(p, want) {
			t.Errorf("%q not on screen:\n%s", want, p)
		}
	}
}

// C3 (B5): the form follows the link's own text, and what is beside a link is
// read as with the address drawn.
func TestLabelForms(t *testing.T) {
	m := labelShell(Options{}, 120, 30, "", chat())
	for _, addr := range []string{"https://link.apron.chat/#room=ops", "apron:?room=ops"} {
		for k, tc := range []struct{ text, want string }{
			{"<" + addr + ">", "↗ #ops"},
			{"[" + addr + "](<" + addr + ">)", "↗ #ops"},
			{"[](<" + addr + ">)", "<↗ #ops>"},
			{"[text](<" + addr + ">)", "text <↗ #ops>"},
		} {
			v := viewOf(rec{id: at(4, 14, 30+k), from: "bob", name: "Bob", markdown: true, text: tc.text})
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			if got := bodyOf(m, 120); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.text, got, tc.want)
			}
		}
	}
	for _, text := range []string{"@bob[x](apron:?room=ops)#ops", "#ops <apron:?room=ops>@bob", "**#ops**<https://link.apron.chat/#room=ops>"} {
		rm := render.Message{Text: text, Markdown: true, Mentions: &render.Mentions{
			IDs: []string{"bob"}, Room: m.roomLookup(m.layoutPane()),
		}}
		plain := render.Body(rm, render.Options{Width: 200})
		var written []string
		rm.Mentions.Written = &written
		var apron bool
		rm.Link = m.linkLabel(0, &apron)
		lab := render.Body(rm, render.Options{Width: 200})
		replace := strings.NewReplacer("apron:?room=ops", "↗ #ops", "https://link.apron.chat/#room=ops", "↗ #ops")
		if got, want := lab[0].Text(), replace.Replace(plain[0].Text()); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

const goldenText = "rooms: https://link.apron.chat/#room=platform and https://link.apron.chat/#room=dep and " +
	"https://link.apron.chat/#room=ops&message=1724803200042 and " +
	"https://link.apron.chat/#server=wss://north.example/&room=ops"

// C4 (B4, B12).
func TestLabelGolden(t *testing.T) {
	rows := append(defaultRows(), rrow("platform", "platform-engineering-weekly-reviews"))
	for name, o := range map[string]Options{"color": {}, "nocolor": {NoColor: true}, "ascii": {ASCII: true}} {
		for _, w := range []int{44, 100} {
			t.Run(fmt.Sprintf("%s%d", name, w), func(t *testing.T) {
				m := labelShell(o, w, 24, goldenText, chat(rows...), north())
				checkGrid(t, m, w, 24)
				golden.RequireEqual(t, screen(m))
			})
		}
	}
}

// C5 (B4).
func TestLabelRoomNames(t *testing.T) {
	ada, bob := client.Person{UserID: "ada", Name: "Ada"}, client.Person{UserID: "bob", Name: "Bob"}
	m := labelShell(Options{}, 120, 30, "<apron:?room=sec> <apron:?room=dm> <apron:?room=lost>", chat(
		rrow("general", "General"), privRow("sec", "secrets"), privRow("dm", "", ada, bob), trow("lost", "Orphan", "gone")))
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: true, text: "<apron:?room=sec> <apron:?room=dm> <apron:?room=lost>"})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	if got, want := bodyOf(m, 120), "↗ 🔒 secrets ↗ 🔒 Ada, Bob ↗ #Orphan"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// labelsOf is the label of a link to each of ids, on a server with rows;
// "" for one that keeps its address.
func labelsOf(t *testing.T, rows []client.RoomRow, ids ...string) []string {
	t.Helper()
	m := labelShell(Options{}, 200, 30, "", chat(append([]client.RoomRow{rrow("general", "General")}, rows...)...))
	table := m.labelRooms(0)
	var out []string
	for _, id := range ids {
		out = append(out, table[id].String())
	}
	return out
}

// C6, C7 (B7, B8).
func TestLabelLookAlikes(t *testing.T) {
	ada := client.Person{UserID: "ada", Name: "Ada"}
	long1, long2 := "aaaaaaaaaaaaaaaaaaaa-one-zzzzzzzzzzzzzzz", "aaaaaaaaaaaaaaaaaaaa-two-zzzzzzzzzzzzzzz"
	long3, long4 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-one", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-two"
	for _, tc := range []struct {
		name string
		rows []client.RoomRow
		ids  []string
		want []string
	}{
		{"a shared title", []client.RoomRow{rrow("d1", "deploys"), rrow("d2", "Deploys")}, []string{"d1", "d2"}, []string{"#deploys (d1)", "#Deploys (d2)"}},
		{"a title that is another's ID", []client.RoomRow{rrow("r1", "x2"), rrow("x2", "Other")}, []string{"r1", "x2"}, []string{"#x2 (r1)", "#Other"}},
		{"two private rooms with the same people", []client.RoomRow{privRow("p1", "", ada), privRow("p2", "", ada)}, []string{"p1", "p2"}, []string{"🔒 Ada (p1)", "🔒 Ada (p2)"}},
		{"ops and #ops", []client.RoomRow{rrow("a", "ops"), rrow("b", "#ops")}, []string{"a", "b"}, []string{"#ops (a)", "#ops (b)"}},
		{"threads", []client.RoomRow{rrow("o", "ops"), trow("t1", "X", "o"), trow("t2", "X", "o")}, []string{"t1", "t2"}, []string{"#ops › X (t1)", "#ops › X (t2)"}},
		{"threads with long names, their IDs alike to the end", []client.RoomRow{rrow("o", "platform engineering weekly"),
			trow("01JF8Z3K7QAAAAAAAAAAAAAAA1", "Friday's deploy of everything", "o"), trow("01JF8Z3K7QAAAAAAAAAAAAAAA2", "Friday's deploy of everything", "o")},
			[]string{"01JF8Z3K7QAAAAAAAAAAAAAAA1", "01JF8Z3K7QAAAAAAAAAAAAAAA2"},
			[]string{"#platform engineering w… › Friday's deploy of ever… (01JF8Z3K7QA…AAAAAAAAAAA1)", "#platform engineering w… › Friday's deploy of ever… (01JF8Z3K7QA…AAAAAAAAAAA2)"}},
		{"threads of a room with a very long name", []client.RoomRow{rrow("o", strings.Repeat("long name ", 8)), trow("t1", "Apples", "o"), trow("t2", "Pears", "o")},
			[]string{"t1", "t2"}, []string{"#long name long name lo… › Apples", "#long name long name lo… › Pears"}},
		{"a room that reads as a thread", []client.RoomRow{rrow("o", "ops"), trow("t", "X", "o"), rrow("r", "ops › X")},
			[]string{"t", "r"}, []string{"#ops › X (t)", "#ops › X (r)"}},
		{"a long ID", []client.RoomRow{rrow(long1, "same"), rrow("b", "same")}, []string{long1}, []string{"#same (aaaaaaaaaaa…zzzzzzzzzzzz)"}},
		{"named by its ID", []client.RoomRow{rrow("x", ""), rrow("y", "x")}, []string{"x", "y"}, []string{"#x", "#x (y)"}},
		{"a title refused for starting with #", []client.RoomRow{rrow("a", "#solo")}, []string{"a"}, []string{"#solo"}},
		{"a title that is its ID", []client.RoomRow{rrow("solo", "solo")}, []string{"solo"}, []string{"#solo"}},
		{"titles that differ after the cut", []client.RoomRow{rrow("a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1"), rrow("b", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa2")}, []string{"a", "b"}, []string{"#aaaaaaaaaaaaaaaaaaaaaa…", "#aaaaaaaaaaaaaaaaaaaaaa…"}},
		{"look-alike IDs", []client.RoomRow{rrow("ops", ""), rrow("оps", "")}, []string{"ops", "оps"}, []string{"", ""}},
		{"long IDs the same once cut", []client.RoomRow{rrow(long3, ""), rrow(long4, "")}, []string{long3, long4}, []string{"", ""}},
		{"shared title, look-alike IDs", []client.RoomRow{rrow("ab", "t"), rrow("аb", "t")}, []string{"ab", "аb"}, []string{"", ""}},
		{"shared title, IDs the same once cut", []client.RoomRow{rrow(long1, "t"), rrow(long2, "t")}, []string{long1, long2}, []string{"", ""}},
		{"a title that reads as another's with its ID", []client.RoomRow{rrow("r2", "ops"), rrow("r3", "ops"), rrow("z", "ops (r2)")}, []string{"r2", "r3", "z"}, []string{"", "#ops (r3)", ""}},
	} {
		got := labelsOf(t, tc.rows, tc.ids...)
		if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// C8 (B9).
func TestLabelServers(t *testing.T) {
	rows := []client.RoomRow{rrow("general", "General"), rrow("ops", "ops")}
	srv := func(addr, title string) labelSrv { return labelSrv{addr, title, rows} }
	longHost := strings.Repeat("abcdefghij.", 8) + "example"
	// About as long as a DNS name can be, each letter two cells wide.
	wideTitle := strings.Repeat(strings.Repeat("語", 50)+".", 3) + "example"
	longWide, err := idna.ToASCII(wideTitle)
	if err != nil || len(longWide) > 253 {
		t.Fatalf("%d bytes, %v", len(longWide), err)
	}
	for _, tc := range []struct {
		name    string
		servers []labelSrv
		want    []string // of the servers after the first
	}{
		{"one name each", []labelSrv{srv("wss://a.example/", "A"), srv("wss://b.example/", "B")}, []string{"B"}},
		{"one name, the message's own counts", []labelSrv{srv("wss://a.example/", "Chat"), srv("wss://b.example/", "chat")}, []string{"chat (b.example)"}},
		{"look-alike names", []labelSrv{srv("wss://x.example/", "Other"), srv("wss://a.example/", "Chat"), srv("wss://b.example/", "Сhat")}, []string{"Chat (a.example)", "Сhat (b.example)"}},
		{"the same host", []labelSrv{srv("wss://a.example/one", "Chat"), srv("wss://a.example/two", "Chat")}, []string{"Chat (a.example/two)"}},
		{"an untitled server", []labelSrv{srv("wss://a.example/", "A"), srv("wss://a-very-long-host-name.north.example/ws", "")}, []string{"…t-name.north.example/ws"}},
		{"two still alike", []labelSrv{srv("wss://x.example/", "X"), srv("wss://a.example/ws", "Chat"), srv("ws://a.example/ws", "Chat")}, []string{"", ""}},
		{"a host cut from the left", []labelSrv{srv("wss://x.example/", "Chat"), srv("wss://a-very-long-host-name.north.example/", "Chat")}, []string{"Chat (…host-name.north.example)"}},
		// A title must not pass for another listed server.
		{"titled with another's host", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", "chat.example")}, []string{"chat.example (evil.example)"}},
		{"with another's name and host", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", "Example (chat.example)")}, []string{"Example (chat.example) (evil.example)"}},
		{"with another's address", []labelSrv{srv("wss://chat.example/ws", "Example Chat"), srv("wss://evil.example/", "chat.example/ws")}, []string{"chat.example/ws (evil.example)"}},
		{"with another's host without its port", []labelSrv{srv("wss://chat.example:8443/", "Example Chat"), srv("wss://evil.example/", "chat.example")}, []string{"chat.example (evil.example)"}},
		{"with the host of one that is untitled", []labelSrv{srv("wss://x.example/", "X"), srv("wss://chat.example/", ""), srv("wss://evil.example/", "chat.example")}, []string{"chat.example", "chat.example (evil.example)"}},
		{"in capitals and look-alike letters", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", "СНАТ.Exаmple")}, []string{"СНАТ.Exаmple (evil.example)"}},
		{"in full-width letters", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", "ｃｈａｔ．ｅ")}, []string{"ｃｈａｔ．ｅ"}},
		{"in full-width letters, whole", []labelSrv{srv("wss://a.example/", "A"), srv("wss://evil.example/", "ａ．ｅｘａｍｐｌｅ")}, []string{"ａ．ｅｘａｍｐｌｅ (evil.example)"}},
		{"with white space in it", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", "chat .\u2003 example")}, []string{"chat . example (evil.example)"}},
		{"past what a key reads", []labelSrv{srv("wss://chat.example/", "Example Chat"), srv("wss://evil.example/", strings.Repeat("x", 70)+" chat.example")}, []string{strings.Repeat("x", 23) + "… (evil.example)"}},
		{"a host longer than what a key reads", []labelSrv{srv("wss://"+longHost+"/", "Example Chat"), srv("wss://evil.example/", longHost)}, []string{longHost[:23] + "… (evil.example)"}},
		{"the Unicode spelling of its host", []labelSrv{srv("wss://xn--bcher-kva.example/", "Books"), srv("wss://evil.example/", "bücher.example")}, []string{"bücher.example (evil.example)"}},
		{"decomposed, in capitals", []labelSrv{srv("wss://xn--bcher-kva.example/", "Books"), srv("wss://evil.example/", "Shop BU\u0308CHER.example")}, []string{"Shop BU\u0308CHER.example (evil.example)"}},
		{"with a look-alike letter", []labelSrv{srv("wss://xn--bcher-kva.example:8443/", "Books"), srv("wss://evil.example/", "büсher.example")}, []string{"büсher.example (evil.example)"}},
		{"the stored spelling of such a host", []labelSrv{srv("wss://xn--bcher-kva.example/", "Books"), srv("wss://evil.example/", "xn--bcher-kva.example")}, []string{"xn--bcher-kva.example (evil.example)"}},
		{"its own host in Unicode", []labelSrv{srv("wss://a.example/", "A"), srv("wss://xn--bcher-kva.example/", "bücher.example")}, []string{"bücher.example"}},
		{"an ordinary title beside such a host", []labelSrv{srv("wss://xn--bcher-kva.example/", "Books"), srv("wss://evil.example/", "Bücher & Co")}, []string{"Bücher & Co"}},
		{"a host that does not decode", []labelSrv{srv("wss://xn--a.example/", "Books"), srv("wss://evil.example/", "xn--a.example"), srv("wss://c.example/", "Plain")}, []string{"xn--a.example (evil.example)", "Plain"}},
		{"a long Unicode host at the end of the drawn part", []labelSrv{srv("wss://"+longWide+"/", "Books"), srv("wss://evil.example/", strings.Repeat("x", 22)+wideTitle)}, []string{strings.Repeat("x", 22) + "… (evil.example)"}},
		{"another path of its own host", []labelSrv{srv("wss://a.example/one", "One"), srv("wss://a.example/two", "a.example/one")}, []string{"a.example/one (a.example/two)"}},
		{"a parenthesis", []labelSrv{srv("wss://a.example/", "A"), srv("wss://b.example/", "Friends (EU)")}, []string{"Friends (EU) (b.example)"}},
		{"look-alike parentheses", []labelSrv{srv("wss://a.example/", "A"), srv("wss://b.example/", "B （x）"), srv("wss://c.example/", "C ❨x❩"), srv("wss://d.example/", "D ⟮x⟯"), srv("wss://e.example/", "E ⁽x⁾")},
			[]string{"B （x） (b.example)", "C ❨x❩ (c.example)", "D ⟮x⟯ (d.example)", "E ⁽x⁾ (e.example)"}},
		{"its own host", []labelSrv{srv("wss://a.example/", "A"), srv("wss://b.example/", "b.example")}, []string{"b.example"}},
		{"ordinary titles", []labelSrv{srv("wss://a.example/", "A"), srv("wss://b.example/", "Friends) of [Go] & Co., example"), srv("wss://c.example/", "Chat: North/South")}, []string{"Friends) of [Go] & Co.,…", "Chat: North/South"}},
	} {
		m := labelShell(Options{}, 200, 30, "", tc.servers...)
		var got []string
		for _, s := range m.labelServers()[1:] {
			got = append(got, s.String())
		}
		if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// A server with no name to show keeps the address.
	m := labelShell(Options{}, 200, 30, "x", srv("wss://x.example/", "X"), srv("wss://a.example/ws", "Chat"), srv("ws://a.example/ws", "Chat"))
	showText(m, "https://link.apron.chat/#server=wss://a.example/ws&room=ops")
	if got := bodyOf(m, 200); strings.Contains(got, "↗") {
		t.Errorf("alike servers: %q", got)
	}
}

// FuzzLabelNames feeds the names of labels two titles, an ID and a person's
// name (server bytes) and checks what follows the arrow: safe, each part
// within its cells, none shared by two rooms or servers that the client can
// tell are alike, and no title that holds another listed server's host
// without its own server's host (B7 to B9).
func FuzzLabelNames(f *testing.F) {
	for _, s := range [][4]string{
		{"ops", "#ops", "r2", "Ada"}, {"chat.example", "Example Chat (chat.example)", "ops", ""},
		{strings.Repeat("x", 70) + "chat.example", "ＣＨＡＴ.example", strings.Repeat("日本", 20), "Bob"},
		{"", "", "оps", hostile.All}, {hostile.All, hostile.All + "x", "id" + hostile.All, "👩‍👩‍👧"},
		{strings.Repeat("a", 30) + "1", strings.Repeat("a", 30) + "2", strings.Repeat("e\u0301", 40), "a (r2)"},
		{"chat .\u3000 example", "Friends ❨EU❩", "🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺🇸🇺", "x > y"},
	} {
		f.Add(s[0], s[1], s[2], s[3])
	}
	f.Fuzz(func(t *testing.T, one, two, id, person string) {
		if id == "" || id == "general" || id == "a" || id == "b" || len(one)+len(two)+len(id)+len(person) > 4<<10 {
			t.Skip()
		}
		for _, ell := range []string{"…", "..."} {
			if got := cutMiddle(id, labelName, ell); got.Width() > labelName {
				t.Errorf("%q is %d cells", got, got.Width())
			}
		}
		who := client.Person{UserID: "u", Name: person}
		rows := []client.RoomRow{rrow("general", "General"), rrow("a", one), rrow(id, two), trow("b", two, "a"),
			privRow("p1", "", who), privRow("p2", one, who)}
		hosts := []string{"chat.example", "evil.example", "third.example", "fourth.example"}
		m := labelShell(Options{}, 80, 24, "", labelSrv{"wss://chat.example/", "Example Chat", rows},
			labelSrv{"wss://evil.example/", one, nil}, labelSrv{"wss://third.example/", two, nil},
			labelSrv{"wss://fourth.example/", "", nil})
		// Two names that read alike are only ever two that differ after the
		// cut, and neither has something of ours to tell it apart.
		alike := func(kind, a, b string) {
			if a != "" && labelKey(a) == labelKey(b) && (!strings.HasSuffix(a, "…") || !strings.HasSuffix(b, "…")) {
				t.Errorf("two %s are %q and %q", kind, a, b)
			}
		}
		var rooms []string
		for id, name := range m.labelRooms(0) {
			hostile.Check(t, "room "+id, name.String(), nil)
			if w := name.Width(); w > 3*labelName+len(" ›  ()") {
				t.Errorf("room %q is %d cells", name, w)
			}
			for _, other := range rooms {
				alike("rooms", name.String(), other)
			}
			rooms = append(rooms, name.String())
		}
		servers := m.labelServers()
		for i, name := range servers {
			hostile.Check(t, "server", name.String(), nil)
			if w := name.Width(); w > 2*labelName+len(" ()") {
				t.Errorf("server %q is %d cells", name, w)
			}
			for _, other := range servers[:i] {
				alike("servers", name.String(), other.String())
			}
			title := strings.ToLower(m.servers[i].name().String())
			for j, h := range hosts {
				if i != j && strings.Contains(title, h) && name.Width() > 0 && !strings.HasSuffix(name.String(), " ("+hosts[i]+")") {
					t.Errorf("server %s titled %q is %q", hosts[i], title, name)
				}
			}
		}
	})
}

// N78: a label shows a server's title without its host, unless the title could
// pass for another listed server; an untitled one by its address, its end kept.
func TestN78_LabelNamesServer(t *testing.T) {
	ops := []client.RoomRow{rrow("ops", "ops")}
	const long = "a-very-long-host-name.north.example/ws"
	for _, tc := range []struct{ addr, title, want string }{
		{"evil.example/", "North Club", "↗ #ops on North Club"},
		{"evil.example/", "chat.example", "↗ #ops on chat.example (evil.example)"},
		{"evil.example/", "Example Chat (chat.example)", "↗ #ops on Example Chat (chat.exam… (evil.example)"},
		{"evil.example/", "Example Chat", "↗ #ops on Example Chat (evil.example)"},
		{"chat.example/two", "Example Chat", "↗ #ops on Example Chat (chat.example/two)"},
		{long, "", "↗ #ops on …t-name.north.example/ws"},
	} {
		m := labelShell(Options{}, 200, 30, "", chat(), labelSrv{"wss://" + tc.addr, tc.title, ops})
		showText(m, "https://link.apron.chat/#server=wss://"+tc.addr+"&room=ops")
		if got := bodyOf(m, 200); got != tc.want {
			t.Errorf("%s titled %q: %q, want %q", tc.addr, tc.title, got, tc.want)
		}
	}
}

// showQuoted shows a message of Bob's with text and a reply to it in #general
// of the first server, and starts a reply to Bob's.
func showQuoted(m *Shell, text string) {
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text},
		rec{id: at(4, 14, 31), from: "ada", name: "Ada", text: "reply",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 30))}}})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	keys(m, "up", "up", "r")
}

// quotedAs is what is wrong when the message of showQuoted, its quote and the
// reply bar are not all drawn as want; "" when they are.
func quotedAs(m *Shell, want string) string {
	if got := bodyOf(m, 200); got != fmt.Sprintf("%s ↪ Bob: %s reply", want, want) {
		return fmt.Sprintf("the message and quote %q, want %q", got, want)
	}
	if bar := barRow(m); !strings.Contains(bar, "“"+want+"”") {
		return fmt.Sprintf("the bar %q, want %q", bar, want)
	}
	return ""
}

// The ascii setting reloaded in the Preferences changes the glyphs of labels
// drawn before it, both ways (B4, B12).
func TestLabelFollowsASCII(t *testing.T) {
	rows := append(defaultRows(), rrow("long", "platform-engineering-weekly"), privRow("p", "", client.Person{UserID: "ada", Name: "Ada"}))
	far := labelSrv{"wss://a-very-long-host-name.north.example/ws", "", []client.RoomRow{rrow("ops", "ops")}}
	m := labelShell(Options{}, 200, 30, "", chat(rows...), far)
	showText(m, "https://link.apron.chat/#room=dep https://link.apron.chat/#room=long https://link.apron.chat/#room=p "+
		"https://link.apron.chat/#server=wss://a-very-long-host-name.north.example/ws&room=ops")
	const uni = "↗ #ops › Friday's deploy ↗ #platform-engineering-w… ↗ 🔒 Ada ↗ #ops on …t-name.north.example/ws"
	const ascii = "link: #ops > Friday's deploy link: #platform-engineering... link: [p] Ada link: #ops on ...name.north.example/ws"
	for k, want := range []string{uni, ascii, uni} {
		o := m.opts
		o.ASCII = k == 1
		m.applyOptions(o)
		if got := bodyOf(m, 200); got != want {
			t.Errorf("ascii %v: %q, want %q", o.ASCII, got, want)
		}
	}
}

// A client's own note holds another server's title and no link to follow: it
// has no label, which would name a room of the pane's server (B2).
func TestLabelNotInOwnNotes(t *testing.T) {
	const title = "https://link.apron.chat/#room=ops"
	m := labelShell(Options{}, 120, 30, "hello", chat(), labelSrv{"wss://north.example/", title, nil})
	m.pend(pendNote{srv: 1, anyRoom: true, text: m.servers[1].name().String() + " is not connected: bad token"})
	m.placePending()
	if got := bodyOf(m, 120); !strings.Contains(got, title+" is not connected: bad token") {
		t.Errorf("%q", got)
	}
}

// B1: a link is named as Enter in the `o` view follows it: a listed server
// whose address has a query is found without it.
func TestN125_LabelFindsServerWithAQuery(t *testing.T) {
	m := labelShell(Options{}, 200, 30, "", chat(), labelSrv{"wss://north.example/ws?key=1", "North Club", []client.RoomRow{rrow("ops", "ops")}})
	showText(m, "https://link.apron.chat/#server=wss://north.example/ws&room=ops")
	if got, want := bodyOf(m, 200), "↗ #ops on North Club"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	const other = "https://link.apron.chat/#server=wss://north.example/ws?key=2&room=ops"
	showText(m, other)
	if got := bodyOf(m, 200); got != other {
		t.Errorf("another query: %q, want %q", got, other)
	}
}

// C9 (B10): the message, its quote and the reply bar are right at the next
// draw, whatever server the pane is on.
func TestLabelRedraws(t *testing.T) {
	base := func() []client.RoomRow {
		return []client.RoomRow{rrow("ops", "ops"), rrow("side", "side")}
	}
	with := func(r ...client.RoomRow) []client.RoomRow { return r }
	ada := client.Person{UserID: "ada", Name: "Ada"}
	eve := client.Person{UserID: "ada", Name: "Eve"}
	type step struct {
		name       string
		rows       []client.RoomRow
		link, want string
	}
	steps := []step{
		{"join", with(rrow("ops", "ops"), rrow("side", "side"), rrow("new", "new")), "new", "↗ #new"},
		{"leave", with(rrow("side", "side")), "ops", ""},
		{"rename", with(rrow("ops", "Ops2"), rrow("side", "side")), "ops", "↗ #Ops2"},
		{"move", with(rrow("ops", "ops"), trow("side", "side", "ops")), "side", "↗ #ops › side"},
		{"private", with(privRow("ops", "ops"), rrow("side", "side")), "ops", "↗ 🔒 ops"},
		{"becomes shared", with(rrow("ops", "ops"), rrow("side", "ops")), "ops", "↗ #ops (ops)"},
		{"a person's name", with(privRow("ops", "", eve), rrow("side", "side")), "ops", "↗ 🔒 Eve"},
		{"ends shared", with(rrow("ops", "ops"), rrow("side", "side")), "ops", "↗ #ops"},
		{"public", with(rrow("ops", "ops"), rrow("side", "side")), "ops", "↗ #ops"},
	}
	for _, home := range []bool{true, false} {
		for _, st := range steps {
			start := base()
			switch st.name {
			case "a person's name":
				start = with(privRow("ops", "", ada), rrow("side", "side"))
			case "ends shared":
				start = with(rrow("ops", "ops"), rrow("side", "ops"))
			case "public":
				start = with(privRow("ops", "ops"), rrow("side", "side"))
			}
			changed := 1
			if home {
				changed = 0
			}
			servers := []labelSrv{chat(append([]client.RoomRow{rrow("general", "General")}, start...)...),
				{"wss://north.example/", "North", start}}
			link := "https://link.apron.chat/#room=" + st.link
			on := ""
			if !home {
				link = "https://link.apron.chat/#server=wss://north.example/&room=" + st.link
				on = " on North"
			}
			m := labelShell(Options{}, 200, 30, "", servers...)
			showQuoted(m, link)
			before := plainScreen(m)
			rows := st.rows
			if home {
				rows = append([]client.RoomRow{rrow("general", "General")}, rows...)
			}
			feed(m, serverMsg{changed, client.RoomList{Listed: true, Rooms: rows}})
			want := link
			if st.want != "" {
				want = st.want + on
			}
			if err := quotedAs(m, want); err != "" {
				t.Errorf("%s home %v: %s\nbefore:\n%s", st.name, home, err, before)
			}
		}
	}
	// A server added, its rooms listed, retitled, signed out; and the pane's
	// own server retitled to another's name and back. (The pane's own server
	// can't be added or signed out under a message on screen.)
	link := "https://link.apron.chat/#server=wss://late.example/&room=ops"
	m := labelShell(Options{}, 200, 30, "", chat(), north())
	showQuoted(m, link)
	check := func(step, want string) {
		t.Helper()
		if err := quotedAs(m, want); err != "" {
			t.Errorf("%s: %s", step, err)
		}
	}
	retitle := func(i int, title string) {
		feed(m, serverMsg{i, client.ServerChanged{Server: proto.Server{Title: title, Capabilities: []string{"rooms"}}}})
	}
	check("not listed", link)
	i := m.addServer(Server{Address: "wss://late.example/", Session: &client.Session{}})
	feed(m, serverMsg{i, client.StateChanged{State: client.Live}})
	check("no rooms listed", link)
	feed(m, serverMsg{i, client.RoomList{Listed: true, Rooms: []client.RoomRow{rrow("ops", "ops")}}})
	check("listed", "↗ #ops on late.example")
	retitle(i, "Late")
	check("retitled", "↗ #ops on Late")
	retitle(1, "Late")
	check("a second of one name", "↗ #ops on Late (late.example)")
	retitle(1, "North Club")
	check("no second of the name", "↗ #ops on Late")
	retitle(0, "Late")
	check("the message's own server has the name", "↗ #ops on Late (late.example)")
	retitle(0, "Example Chat")
	check("the message's own server retitled again", "↗ #ops on Late")
	feed(m, serverMsg{i, client.RoomList{}}, serverMsg{i, client.StateChanged{State: client.SignedOut}})
	check("signed out", link)
}

// C10 (B11): the quote and the bar are dim and cut; a `#room_id` there has no
// title; the title from `t` and the text of an edit have the address.
func TestLabelQuoteAndBar(t *testing.T) {
	const link = "https://link.apron.chat/#room=ops"
	m := labelShell(Options{}, 100, 30, "x", chat())
	v := viewOf(rec{id: at(4, 14, 30), from: "ada", name: "Ada", text: link + " and #ops"},
		rec{id: at(4, 14, 31), from: "ada", name: "Ada", text: "reply",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 30))}}})
	v.RoomID = "general"
	v.You = "ada"
	feed(m, serverMsg{0, v})
	p := plainScreen(m)
	if !strings.Contains(p, "↪ Ada: ↗ #ops and #ops\n") && !strings.Contains(p, "↪ Ada: ↗ #ops and #ops ") {
		t.Errorf("the quote:\n%s", p)
	}
	if q := bodyOf(m, 18); !strings.Contains(q, "↪ Ada: ↗ #ops and…") {
		t.Errorf("cut quote: %q", q)
	}
	keys(m, "up", "up", "r")
	if bar := barRow(m); !strings.Contains(bar, "“↗ #ops and #ops”") || !strings.Contains(screen(m), "\x1b[2;3m↪ reply to") {
		t.Errorf("the bar %q", bar)
	}
	golden.RequireEqual(t, screen(m))
	if got := m.threadPrefill(m.selOrLast()); !strings.HasPrefix(string(got), "https://link.apron.chat/#room=ops") {
		t.Errorf("a thread's title %q", string(got))
	}
	// Of a message that is read in part, no link in the quote or the bar has
	// a label; the message has its labels.
	m = labelShell(Options{}, 100, 30, "", chat())
	showQuoted(m, link+" "+strings.Repeat("x", 1024))
	if got := bodyOf(m, 200); !strings.Contains(got, "↪ Bob: "+link) || !strings.Contains(got, "↗ #ops x") {
		t.Errorf("a long message and its quote: %q", got)
	}
	if bar := barRow(m); !strings.Contains(bar, "“"+link) {
		t.Errorf("the bar of a long message %q", bar)
	}
}

func (m *Shell) selOrLast() *item {
	p := m.layoutPane()
	return &p.items[0]
}

// The text an edit loads has the address.
func TestLabelNotInAnEdit(t *testing.T) {
	const link = "https://link.apron.chat/#room=ops"
	m := labelShell(Options{}, 100, 30, "", chat())
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "edit"}}}})
	v := viewOf(rec{id: at(4, 14, 30), from: "lars", name: "Lars", text: link})
	v.RoomID, v.You = "general", "lars"
	feed(m, serverMsg{0, v})
	keys(m, "up", "e")
	if m.edit == nil || string(m.draft) != link {
		t.Errorf("edit %v draft %q", m.edit != nil, string(m.draft))
	}
}

// C12 (B13): work bounds.
func TestLabelWork(t *testing.T) {
	text := strings.Repeat("https://link.apron.chat/#room=ops ", 2000)
	m := labelShell(Options{}, 100, 30, "x", chat())
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text},
		rec{id: at(4, 14, 31), from: "bob", name: "Bob", text: "nothing here"},
		rec{id: at(4, 14, 32), from: "bob", name: "Bob", text: "re",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 33))}}},
		rec{id: at(4, 14, 33), from: "bob", name: "Bob", text: strings.Repeat("https://link.apron.chat/#room=ops ", 20)})
	v.RoomID = "general"
	m.labels.reads, m.labels.works = 0, 0 // each message with links reads once, the quote once
	feed(m, serverMsg{0, v})
	p := m.layoutPane()
	first := func(k int) *render.Line { return &p.bodies[p.items[k].key].lines[0] }
	w, _ := m.paneSize()
	draw := func() {
		p = m.layoutPane()
		for k := range p.items {
			m.body(p, &p.items[k], w)
		}
	}
	draw()
	reads, works := m.labels.reads, m.labels.works
	if works != 1 || reads != 3 {
		t.Errorf("reads %d, tables %d", reads, works)
	}
	big, none, quote := first(0), first(1), first(2)
	rows := defaultRows()
	rows[1].Ready = true
	feed(m, serverMsg{0, client.Unread{RoomID: "ops", Count: 4}}, serverMsg{0, client.RoomList{Listed: true, Rooms: rows}})
	draw()
	if first(0) != big || first(1) != none || first(2) != quote || m.labels.reads != reads {
		t.Error("an unread count drew again")
	}
	rows[1].Title = "Ops2"
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: rows}})
	draw()
	if first(0) == big || first(2) == quote || first(1) != none {
		t.Errorf("a rename drew: %v %v %v", first(0) != big, first(2) != quote, first(1) != none)
	}
}

// C13 (B6, B9): hostile names stay sanitized, inside the brackets and the
// label's style.
func TestLabelHostile(t *testing.T) {
	// A link can't name an ID with controls or white space (spec 2.4): the ID
	// of the room linked to holds the hostile characters it may have, and that
	// of s1 all of them.
	bidi := func(h string) string {
		if h == "" {
			return ""
		}
		return hostile.Bidi
	}
	rows := func(h string) []client.RoomRow {
		return []client.RoomRow{
			rrow("general", "General"), rrow("ops", "a> on Real"+h+"END"), trow("t", "T"+h, "ops"),
			privRow("p", "", client.Person{UserID: "eve", Name: "E" + h}), rrow("s1"+h, "dup"+h), rrow("s2", "dup"+h),
			rrow("s3"+bidi(h), "dup"+h),
		}
	}
	hostileID := "apron:?room=" + url.QueryEscape("s3"+hostile.Bidi)
	shell := func(o Options, h string) *Shell {
		idLink := hostileID
		if h == "" {
			idLink = "apron:?room=s3"
		}
		m := labelShell(o, 160, 40, "x", chat(rows(h)...), labelSrv{"wss://north.example/", "N" + h, rows(h)})
		v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", markdown: true,
			text: "[x](<apron:?room=ops>) marker <" + idLink + "> <apron:?room=t> <apron:?room=p> <apron:?room=s2> <" + toNorth + "ops> done"},
			rec{id: at(4, 14, 31), from: "ada", name: "Ada", text: "re",
				extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 30))}}})
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		keys(m, "up", "up", "r")
		return m
	}
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		m := shell(o, hostile.All)
		out := screen(m)
		name := m.labelRooms(0)["s1"+hostile.All].String()
		hostile.Check(t, "the name of a room with a hostile ID", name, nil)
		if !strings.Contains(name, " (s1") {
			t.Errorf("%+v: no ID in %q", o, name)
		}
		hostile.Check(t, "screen", out, hostile.Styles(screen(shell(o, ""))))
		plain := ansi.Strip(out)
		lead := "↗ "
		if o.ASCII {
			lead = "link: "
		}
		label := lead + "#a> on Real\uFFFDEND"
		// The message's row, the quote's and the bar's all have the label,
		// and what follows it is ours.
		if got := strings.Count(plain, label+"> marker"); got != 3 {
			t.Errorf("%+v: %q %d times:\n%s", o, label+"> marker", got, plain)
		}
		if got := strings.Count(plain, "(s3)"); got != 3 {
			t.Errorf("%+v: the hostile ID %d times:\n%s", o, got, plain)
		}
		if !strings.Contains(plain, "done") {
			t.Errorf("%+v: no end:\n%s", o, plain)
		}
		styled := screen(shell(o, hostile.All))
		if o == (Options{}) && !strings.Contains(styled, "\x1b[34m"+label+"\x1b[m") {
			t.Errorf("the title leaves the label's style:\n%q", styled)
		}
	}
}

// C14 (B12): no OSC 8, and a click on a label selects the message.
func TestLabelClick(t *testing.T) {
	m := labelShell(Options{}, 100, 30, "see https://link.apron.chat/#room=ops", chat())
	out := screen(m)
	if strings.Contains(out, "\x1b]8") {
		t.Errorf("OSC 8: %q", out)
	}
	lines := strings.Split(ansi.Strip(out), "\n")
	for y, l := range lines {
		if x := strings.Index(l, "↗"); x >= 0 {
			feed(m, tapAt(ansi.StringWidth(l[:x])+1, y)...)
			if !m.selecting() || m.cur != (roomRef{0, "general"}) {
				t.Errorf("selecting %v in %v", m.selecting(), m.cur)
			}
			return
		}
	}
	t.Fatal("no label")
}
