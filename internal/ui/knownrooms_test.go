package ui

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Rooms you are not in, named in text and in the links view (slice M3.10d,
// docs/briefs/M3.10d.md). The sidebar of outShell has #general (in view),
// #ops with its threads o1 and o2, and more, on chat.example (Example
// Chat); home.example has no `rooms`.

func nj(id, title string) client.NotJoinedRoom {
	return client.NotJoinedRoom{ID: id, Title: title, Members: -1}
}

// roomsListed is an answer to the list of server i's rooms not joined.
func roomsListed(i int, rooms ...client.NotJoinedRoom) serverMsg {
	return serverMsg{i, client.NotJoined{Rooms: rooms}}
}

// threadsListed is an answer to the list of parent's threads not joined.
func threadsListed(parent string, rooms ...client.NotJoinedRoom) serverMsg {
	return serverMsg{0, client.RoomThreads{Parent: parent, Answered: true, List: client.NotJoined{Rooms: rooms}}}
}

// knownShell is outShell's #general with one message of text, markdown when
// md, after the lists msgs.
func knownShell(o Options, w, h int, text string, md bool, msgs ...serverMsg) *Shell {
	m, _ := copyShell(o, w, h, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: text, markdown: md})
	for _, msg := range msgs {
		feed(m, msg)
	}
	return m
}

// knownOn is knownShell with the message selected and `o` pressed.
func knownOn(t *testing.T, o Options, w, h int, text string, msgs ...serverMsg) *Shell {
	t.Helper()
	m := knownShell(o, w, h, text, true, msgs...)
	keys(m, "up", "o")
	if m.links == nil {
		t.Fatalf("no links view:\n%s", plainScreen(m))
	}
	plainScreen(m)
	return m
}

// takesReads stands in for the session's reads, which outShell's does not
// take.
func takesReads(m *Shell) { m.askRead = func(int, string) bool { return true } }

// openedToRead fails unless the view closed in MESSAGES onto room ref, open to read,
// and nothing was written (M3.10j1, B1, B2).
func openedToRead(t *testing.T, m *Shell, cmd tea.Cmd, ref roomRef) {
	t.Helper()
	silent(t, cmd)
	if m.links != nil || m.top() != modeSelection || m.cur != ref || !m.reading() {
		t.Errorf("view %v, mode %v, room %v, reading %v, want %v open (bar %q)", m.links != nil, m.top(), m.cur, m.reading(), ref, noteText(m))
	}
}

func shows(t *testing.T, m *Shell, want ...string) {
	t.Helper()
	p := plainScreen(m)
	for _, w := range want {
		if !strings.Contains(p, w) {
			t.Errorf("%q not on screen:\n%s", w, p)
		}
	}
}

var bothLists = []serverMsg{
	roomsListed(0, nj("r9", "Releases")),
	threadsListed("ops", nj("t9", "Plans")),
	roomsListed(1, nj("away", "Elsewhere")),
}

// C1 (B1).
func TestKnownRoomInText(t *testing.T) {
	const text = "see #r9, #t9, #nope and #away"
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		m := knownShell(o, 100, 30, text, true, bothLists...)
		shows(t, m, "see #Releases, #Plans, #nope and #away")
		styled := screen(m)
		if got := strings.Contains(styled, "\x1b[36m#Releases\x1b[m"); got == o.NoColor {
			t.Errorf("%+v: cyan %v:\n%q", o, got, styled)
		}
		if strings.Contains(styled, "\x1b[36m#nope") || strings.Contains(styled, "\x1b[36m#away") {
			t.Errorf("%+v: an unknown room is styled", o)
		}
	}
}

func TestKnownRoomGolden(t *testing.T) {
	for name, o := range map[string]Options{"color": {}, "nocolor": {NoColor: true}, "ascii": {ASCII: true}} {
		t.Run(name, func(t *testing.T) {
			m := knownShell(o, 72, 14, "see #r9 and the thread #t9, not #nope", true, bothLists...)
			checkGrid(t, m, 72, 14)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C2 (B2, B5): N197, a room a list named stays known, with the latest title.
func TestN197_KnownRoomStays(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "#r9 #t9", true, bothLists...)
	feed(m, threadsListed("general", nj("g1", "Other")))
	shows(t, m, "#Releases #Plans")
	feed(m, roomsListed(0))
	shows(t, m, "#Releases #Plans")
	feed(m, roomsListed(0, nj("r9", "Renamed")))
	shows(t, m, "#Renamed #Plans")
	// The latest title counts, over a repeat of the older list too.
	feed(m, threadsListed("ops", nj("r9", "Latest")))
	feed(m, serverMsg{0, client.NotJoined{Waiting: true, Rooms: []client.NotJoinedRoom{nj("r9", "Renamed")}}})
	shows(t, m, "#Latest")
	feed(m, roomsListed(0, nj("r9", "Renamed")))
	shows(t, m, "#Renamed")
	// So does the list sent again without a room joined since: no ask waited.
	m = knownShell(Options{}, 100, 30, "#r9", true, roomsListed(0, nj("r9", "Old"), nj("r2", "Two")))
	feed(m, threadsListed("ops", nj("r9", "Latest")))
	feed(m, roomsListed(0, nj("r9", "Old")))
	shows(t, m, "#Latest")
}

// C3 (B2).
func TestKnownRoomLimit(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "x", true)
	batch := func(prefix string, n int) (out []client.NotJoinedRoom) {
		for i := range n {
			out = append(out, nj(fmt.Sprintf("%s%d", prefix, i), "T "+prefix+fmt.Sprint(i)))
		}
		return out
	}
	feed(m, roomsListed(0, batch("a", 500)...), threadsListed("ops", batch("b", 500)...))
	l := &m.servers[0].learned
	if len(l.rooms) != 1000 || len(l.titles) != 1000 {
		t.Fatalf("%d rooms, %d titles", len(l.rooms), len(l.titles))
	}
	for k := range 8 {
		feed(m, roomsListed(0, batch(fmt.Sprintf("r%d_", k), 500)...),
			threadsListed(fmt.Sprintf("p%d", k), batch(fmt.Sprintf("t%d_", k), 500)...))
		if len(l.earlier) != maxEarlierRooms || len(l.rooms) != 3*500 || len(l.titles) != 3*500 {
			t.Fatalf("round %d: %d earlier, %d rooms, %d titles", k, len(l.earlier), len(l.rooms), len(l.titles))
		}
	}
	// The latest dropped out of a place are the threads of the round before.
	for _, id := range []string{"t6_0", "t6_499", "r7_0", "t7_499"} {
		if _, ok := l.titles[id]; !ok {
			t.Errorf("%s forgotten", id)
		}
	}
	for _, id := range []string{"a0", "b0", "r6_0"} {
		if _, ok := l.titles[id]; ok {
			t.Errorf("%s kept", id)
		}
	}
	// A title is cut to the bytes kept, at a rune's start.
	feed(m, roomsListed(0, nj("big", strings.Repeat("é", 1<<20))))
	if n := len(l.rooms["big"].title); n != maxLearnedTitle {
		t.Errorf("a title of %d bytes kept", n)
	}
	long := strings.Repeat("i", maxLearnedID+1)
	feed(m, roomsListed(0, nj(long, "x")))
	if l.rooms[long] != nil {
		t.Error("an ID over the limit is learned")
	}
}

// C4 (B3).
func TestKnownRoomJoinedAndLeft(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "#r9", true, roomsListed(0, nj("r9", "Releases")))
	shows(t, m, "#Releases")
	with := m.servers[0].roomList()
	without := with
	with.Rooms = append(slices.Clone(with.Rooms), client.RoomRow{Room: client.Room{ID: "r9", Title: "Sidebar"}})
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: with.Rooms}})
	shows(t, m, "#Sidebar")
	feed(m, serverMsg{0, without})
	if p := plainScreen(m); strings.Contains(p, "#Sidebar") || strings.Contains(screen(m), "\x1b[36m#Sidebar") || strings.Contains(screen(m), "\x1b[36m#r9\x1b[m") {
		t.Errorf("left:\n%s", p)
	}
	feed(m, roomsListed(0, nj("r9", "Again")))
	shows(t, m, "#Again")
}

// C5 (B4).
func TestKnownRoomForgotten(t *testing.T) {
	state := func(st client.State) serverMsg { return serverMsg{0, client.StateChanged{State: st}} }
	you := func(id string) proto.User { return proto.User{UserID: id} }
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
		kept bool
	}{
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut)) }, false},
		{"closed", func(m *Shell) { feed(m, state(client.Closed)) }, false},
		{"another account at a sign-in", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: you("eve"), Previous: "lars"}})
		}, false},
		{"another account by a notification", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: you("eve"), Previous: "lars"}})
		}, false},
		{"a replaced session", func(m *Shell) { m.dropJoins(0, false) }, false},
		{"a frame without rooms", func(m *Shell) {
			feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat"}}})
		}, false},
		{"connection lost", func(m *Shell) { feed(m, state(client.Backoff), state(client.Connecting), state(client.Live)) }, true},
		{"renamed", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: you("lars2"), Previous: "lars", SameAccount: true}})
		}, true},
		{"the same account signs in again", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: you("lars"), Previous: "lars"}})
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := knownShell(Options{}, 100, 30, "#r9 #t9", true, bothLists...)
			gen := m.servers[0].titleGen
			tc.do(m)
			l := &m.servers[0].learned
			if kept := len(l.titles) == 2; kept != tc.kept {
				t.Errorf("titles %v", l.titles)
			}
			if !tc.kept && (len(l.rooms) != 0 || len(l.earlier) != 0 || m.servers[0].titleGen == gen) {
				t.Errorf("%d rooms, %d earlier, gen %d", len(l.rooms), len(l.earlier), m.servers[0].titleGen)
			}
		})
	}
}

// sidebarTitles are what follows each `#room_id` of the sidebar.
func sidebarTitles(m *Shell) string {
	var out []string
	for id, t := range m.servers[0].titles {
		out = append(out, id+"="+t.String())
	}
	slices.Sort(out)
	return strings.Join(out, ";")
}

// C6 (B6).
func TestKnownRoomTitleRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rooms  []client.NotJoinedRoom
		want   string // of r9
		styled bool
	}{
		{"a title", []client.NotJoinedRoom{nj("r9", "Releases")}, "#Releases", true},
		{"a sidebar title", []client.NotJoinedRoom{nj("r9", "Design-Reviews")}, "#r9", true},
		{"a sidebar ID", []client.NotJoinedRoom{nj("r9", "o1")}, "#r9", true},
		{"a look-alike of a sidebar title", []client.NotJoinedRoom{nj("r9", "\u043eps")}, "#r9", true},
		{"another known title", []client.NotJoinedRoom{nj("r9", "Same"), nj("x", "same")}, "#r9", true},
		{"another known ID", []client.NotJoinedRoom{nj("r9", "xyz"), nj("xyz", "q")}, "#r9", true},
		{"a look-alike of another known", []client.NotJoinedRoom{nj("r9", "Ops2"), nj("x", "\u041eps2")}, "#r9", true},
		{"starts with @", []client.NotJoinedRoom{nj("r9", "@bob")}, "#r9", true},
		{"no title", []client.NotJoinedRoom{nj("r9", "")}, "#r9", true},
		// M3.10g, C26, C27 (B2, B3).
		{"a # in it", []client.NotJoinedRoom{nj("r9", "Lab #ops")}, "#r9", true},
		{"a full-width # in it", []client.NotJoinedRoom{nj("r9", "Lab \uff03ops")}, "#r9", true},
		{"an @ in it", []client.NotJoinedRoom{nj("r9", "ask @bob")}, "#r9", true},
		{"a sidebar title and a mark", []client.NotJoinedRoom{nj("r9", "Design-Reviews!")}, "#r9", true},
		{"a sidebar ID and a mark", []client.NotJoinedRoom{nj("r9", "o1?")}, "#r9", true},
		{"another known title and a mark", []client.NotJoinedRoom{nj("r9", "Same."), nj("x", "same")}, "#r9", true},
		{"another known title that has a mark", []client.NotJoinedRoom{nj("r9", "Same"), nj("x", "same.")}, "#Same", true},
		{"another known ID and a mark", []client.NotJoinedRoom{nj("r9", "xyz!"), nj("xyz", "q")}, "#r9", true},
	} {
		m := knownShell(Options{}, 100, 30, "say #r9.", true)
		before := sidebarTitles(m)
		feed(m, roomsListed(0, tc.rooms...))
		p := plainScreen(m)
		if !strings.Contains(p, "say "+tc.want+".") {
			t.Errorf("%s: want %q:\n%s", tc.name, tc.want, p)
		}
		if !strings.Contains(screen(m), "\x1b[36m"+tc.want+"\x1b[m") {
			t.Errorf("%s: not styled", tc.name)
		}
		if after := sidebarTitles(m); after != before {
			t.Errorf("%s: sidebar %q, was %q", tc.name, after, before)
		}
	}
}

// C6 (B6): no known room changes how a sidebar room is drawn, but for one
// whose ID its title reads as: it is then drawn by its ID (M3.10g, C28).
func TestKnownRoomsLeaveSidebarProperty(t *testing.T) {
	words := []string{"general", "ops", "o1", "random", "dm", "design", "design-reviews", "deploy friday",
		"\u043eps", "Ops", "#ops", "x", "y", "", "~z", "r1", "r2", "\U0001F512 ops"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		m := knownShell(Options{}, 100, 30, "#general #ops #o1 #random #dm #design", true)
		screenBefore, before := plainScreen(m), sidebarTitles(m)
		want := maps.Clone(m.servers[0].titles)
		var rooms []client.NotJoinedRoom
		for k := range r.IntN(8) {
			id := words[r.IntN(len(words))]
			if id == "" || m.servers[0].rooms[id] != nil {
				id = fmt.Sprintf("r%d", k)
			}
			rooms = append(rooms, nj(id, words[r.IntN(len(words))]))
		}
		feed(m, roomsListed(0, rooms...))
		same := true
		for id, title := range want {
			if title.String() != "" && slices.ContainsFunc(rooms, func(r client.NotJoinedRoom) bool {
				return sanitize.Key(r.ID) == sanitize.Key(title.String())
			}) {
				want[id], same = sanitize.Safe{}, false
			}
		}
		if got := m.servers[0].titles; !maps.Equal(got, want) || same && plainScreen(m) != screenBefore {
			t.Fatalf("%v: sidebar %q, was %q, want %v", rooms, sidebarTitles(m), before, want)
		}
	}
}

// C7, C8 (B7).
func TestKnownRoomRedrawsAndWork(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "see #r9", true)
	v := viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "see #r9"},
		rec{id: at(4, 14, 31), from: "bob", name: "Bob", text: "nothing here"})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	bodies := func() (any, any) {
		p := m.paneOf(m.cur)
		a, b := p.bodies[itemKey{id: proto.LogID(at(4, 14, 30))}], p.bodies[itemKey{id: proto.LogID(at(4, 14, 31))}]
		return &a.lines[0], &b.lines[0]
	}
	plainScreen(m)
	hash, none := bodies()
	feed(m, roomsListed(0, nj("r9", "Releases")))
	plainScreen(m)
	h, n := bodies()
	if h == hash || n != none {
		t.Errorf("a title: hash drawn again %v, other %v", h != hash, n != none)
	}
	hash = h
	gen := m.servers[0].titleGen
	rooms := []client.NotJoinedRoom{nj("r9", "Releases")}
	for _, ev := range []client.NotJoined{
		{Rooms: rooms}, {Waiting: true, Rooms: rooms}, {NoAnswer: true, Rooms: rooms},
		{Lost: client.LostConnection, Rooms: rooms}, {NotSent: client.NotLive, Rooms: rooms},
	} {
		feed(m, serverMsg{0, ev})
		plainScreen(m)
		if h, n := bodies(); h != hash || n != none || m.servers[0].titleGen != gen {
			t.Errorf("%+v: drew again", ev)
		}
	}

	var many, earlier []client.NotJoinedRoom
	for i := range 500 {
		many = append(many, nj(fmt.Sprintf("a%d", i), fmt.Sprintf("Room a%d", i)))
		earlier = append(earlier, nj(fmt.Sprintf("b%d", i), fmt.Sprintf("Room b%d", i)))
	}
	feed(m, roomsListed(0, earlier...), roomsListed(0, many...))
	if n := len(m.servers[0].learned.rooms); n < 1000 {
		t.Fatalf("%d known", n)
	}
	cleans := m.titleCleans
	many = slices.Clone(many)
	many[7].Title = "Changed"
	feed(m, roomsListed(0, many...))
	if got := m.titleCleans - cleans; got != 1 {
		t.Errorf("one title changed, %d cleaned", got)
	}
	cleans = m.titleCleans
	plainScreen(m)
	v = viewOf(rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "see #r9"},
		rec{id: at(4, 14, 32), from: "bob", name: "Bob", text: "again #a7 #b1"})
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	shows(t, m, "#Changed")
	if got := m.titleCleans - cleans; got != 0 {
		t.Errorf("a draw and a message cleaned %d", got)
	}
}

func rowsOfView(t *testing.T, m *Shell, i int) (string, string) {
	t.Helper()
	head, rest := linkText(t, m, i)
	return strings.Join(head, ""), strings.Join(rest, "")
}

const chatLink = "https://link.apron.chat/#server=wss://chat.example/&room="

// C9 (B8).
func TestKnownRoomInLinksView(t *testing.T) {
	r := embedRec("#general then https://a.example/x then #r9, #general again, `#t9` and #nope #t9",
		file("notes", "https://f.example/notes"))
	m, _ := copyShell(Options{}, 100, 30, r)
	feed(m, bothLists[0], bothLists[1])
	keys(m, "up", "o")
	want := []string{chatLink + "general", "https://a.example/x", chatLink + "r9", chatLink + "t9", "https://f.example/notes (notes)"}
	if got := listed(m); !slices.Equal(got, want) {
		t.Errorf("listed %q", got)
	}

	// Not in the reply quote; an unknown one alone lists nothing.
	m, _ = copyShell(Options{}, 100, 30, rec{id: at(4, 14, 30), from: "bob", text: "see #r9"},
		rec{id: at(4, 14, 31), from: "bob", text: "yes #nope `#r9`", markdown: true,
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 30)),
				"log_id": fmt.Sprint(at(4, 14, 30)), "room_id": "g",
				"from": map[string]any{"user_id": "bob"}, "body": map[string]any{"text": "see #r9"}}}})
	feed(m, bothLists[0])
	keys(m, "up", "o")
	if m.links != nil || noteText(m) != "no links in this message" {
		t.Errorf("links %v, note %q:\n%s", m.links != nil, noteText(m), plainScreen(m))
	}
	// The list is the one taken when the view opened.
	m = knownOn(t, Options{}, 100, 30, "#r9", bothLists[0])
	feed(m, roomsListed(0, nj("r9", "Renamed")))
	if head, _ := rowsOfView(t, m, 0); !strings.Contains(head, "Releases") {
		t.Errorf("head %q", head)
	}
}

// C10 (B9, B10).
func TestKnownRoomAddress(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "#general")
	want := chatLink + "general"
	copies(t, keys(m, "y"), want)
	silent(t, keys(m, "enter")) // goes: nothing is copied
}

func TestKnownRoomAddressAsL(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "#general", true)
	keys(m, "esc", "h")
	l, ok := payloadOf(t, linkPick(t, m))
	if !ok || l != chatLink+"general" {
		t.Fatalf("L copied %q", l)
	}
	for _, query := range []bool{false, true} {
		m := knownShell(Options{}, 100, 30, "#r9", true)
		if query {
			m.servers[0].addr = "wss://chat.example/?k=s3cret"
		}
		feed(m, bothLists[0])
		keys(m, "up", "o")
		plainScreen(m)
		head, rest := rowsOfView(t, m, 0)
		if !strings.HasPrefix(rest, chatLink+"r9contains shell characters") {
			t.Errorf("address %q", rest)
		}
		if got := strings.Contains(head, " · without the address's ?…"); got != query {
			t.Errorf("query %v: %q", query, head)
		}
		copies(t, keys(m, "y"), chatLink+"r9")
		// M3.10j1: a known room is opened to read where its server is live,
		// so Enter copies the address on a server that is not.
		m.servers[0].state = client.Backoff
		copies(t, keys(m, "enter"), chatLink+"r9")
		plainScreen(m)
		if strings.Contains(plainScreen(m), "s3cret") {
			t.Error("the query is on screen")
		}
	}
	m = knownShell(Options{ASCII: true}, 100, 30, "#r9", true)
	m.servers[0].addr = "wss://chat.example/?k=s3cret"
	feed(m, bothLists[0])
	keys(m, "up", "o")
	shows(t, m, "without the address's ?...")
}

// C11 (B9).
func TestKnownRoomAndApronLinkOneEntry(t *testing.T) {
	same := "<" + chatLink + "r9>"
	for _, text := range []string{"#r9 " + same, same + " #r9"} {
		m := knownOn(t, Options{}, 100, 30, "https://a.example "+text+" https://b.example", bothLists[0])
		if got := listed(m); !slices.Equal(got, []string{"https://a.example", chatLink + "r9", "https://b.example"}) {
			t.Errorf("%q: %q", text, got)
		}
		if head, _ := rowsOfView(t, m, 1); !strings.HasPrefix(head, "#Releases · not joined · #r9") {
			t.Errorf("%q: %q", text, head)
		}
	}
	// Two listed servers whose addresses differ in the query only.
	for _, text := range []string{"#r9 " + same, same + " #r9"} {
		m := knownShell(Options{}, 100, 30, text, true)
		m.servers[1].addr = m.servers[0].addr
		m.servers[0].addr += "?x=1"
		feed(m, bothLists[0])
		keys(m, "up", "o")
		if got := listed(m); !slices.Equal(got, []string{chatLink + "r9", chatLink + "r9"}) {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// C12 (B10, B11).
func TestKnownRoomHostLine(t *testing.T) {
	text := "#general #t9 #r9 <" + chatLink + "r9&message=5> <apron:?room=nope> <apron:?room=r9>"
	for _, w := range []int{100, 44} {
		m := knownOn(t, Options{}, w, 40, text, bothLists[0], bothLists[1])
		want := []string{
			"#general",
			"#Plans · not joined · #t9",
			"#Releases · not joined · #r9",
			"Apron link · not joined · #Releases, a message",
			"Apron link · #nope",
			"Apron link · not joined · #Releases",
		}
		for i, full := range want {
			head, _ := rowsOfView(t, m, i)
			if w == 100 && head != full {
				t.Errorf("%d: %q, want %q", i, head, full)
			}
			if w == 44 && (sanitize.StringWidth(head) > w || !strings.HasPrefix(full, strings.TrimSuffix(head, "…"))) {
				t.Errorf("44, %d: %q, of %q", i, head, full)
			}
		}
		if w == 100 {
			checkGrid(t, m, w, 40)
		}
	}
}

// C12, N80: a learned thread whose room is not in the sidebar goes by its own
// name alone, in the host line and once Enter opens it (M3.10j1).
func TestN80_LearnedThreadWithoutItsRoom(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "#t9", threadsListed("gone", nj("t9", "Plans")))
	if head, _ := rowsOfView(t, m, 0); head != "#Plans · not joined · #t9" {
		t.Errorf("host line %q", head)
	}
	takesReads(m)
	openedToRead(t, m, keys(m, "enter"), roomRef{0, "t9"})
	if name := m.roomName(0, "t9").String(); name != "#Plans" {
		t.Errorf("open as %q", name)
	}
}

func TestKnownRoomLinksGolden(t *testing.T) {
	for _, w := range []int{100, 44} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			m := knownOn(t, Options{}, w, 20, "#general #t9 #r9", bothLists[0], bothLists[1])
			keys(m, "j")
			checkGrid(t, m, w, 20)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C13 (B12).
func TestKnownRoomEnter(t *testing.T) {
	all := []client.State{client.Idle, client.Connecting, client.AwaitServer, client.SigningIn,
		client.Listing, client.Live, client.Backoff, client.Closed, client.SignedOut}
	for _, st := range all {
		t.Run("joined "+st.String(), func(t *testing.T) {
			m := knownOn(t, Options{}, 100, 30, "#ops")
			noCalls(t, m)
			shows(t, m, "Enter go · y copy · q close")
			m.servers[0].state = st
			went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
		})
	}
	for _, tc := range []struct {
		name string
		set  func(m *Shell)
		text string
	}{
		{"signed out", func(m *Shell) { m.servers[0].state = client.SignedOut }, "Example Chat is not signed in"},
		{"loading", stateSet(client.Listing), "Example Chat is still loading its rooms"},
		{"not connected", stateSet(client.Backoff), "Example Chat is not connected"},
		{"no rooms", func(m *Shell) { m.servers[0].hasRooms = false }, "Example Chat has no rooms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := knownOn(t, Options{}, 100, 30, "#r9", bothLists[0])
			noCalls(t, m)
			shows(t, m, "Enter read · y copy · q close") // M3.10j1, B1
			tc.set(m)
			shows(t, m, "Enter copy · q close")
			copies(t, keys(m, "enter"), chatLink+"r9")
			if want := "copied; " + tc.text; noteText(m) != want || m.top() != modeView {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
		})
	}
}

// M3.10j1, B1: a known room not joined is opened to read, also from a room
// of another server.
func TestKnownRoomEnterOpens(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"here":                  func(*Shell) {},
		"another room's server": func(m *Shell) { m.cur = roomRef{1, "rm-4f2a91"} },
	} {
		t.Run(name, func(t *testing.T) {
			m := knownOn(t, Options{}, 100, 30, "#r9", bothLists[0])
			noCalls(t, m)
			takesReads(m)
			set(m)
			shows(t, m, "Enter read · y copy · q close")
			openedToRead(t, m, keys(m, "enter"), roomRef{0, "r9"})
		})
	}
}

// C14 (B12).
func TestKnownRoomEnterLooksUpNow(t *testing.T) {
	m := knownOn(t, Options{}, 100, 30, "#r9", bothLists[0])
	list := m.servers[0].roomList()
	joined := append(slices.Clone(list.Rooms), client.RoomRow{Room: client.Room{ID: "r9", Title: "Releases"}})
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: joined}})
	went(t, m, keys(m, "enter"), nil, roomRef{0, "r9"})

	m = knownOn(t, Options{}, 100, 30, "#ops")
	var left []client.RoomRow
	for _, r := range m.servers[0].roomList().Rooms {
		if r.ID != "ops" && r.Parent != "ops" {
			left = append(left, r)
		}
	}
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: left}})
	asked := takesAsks(m) // not known any more (M3.10j2, B2)
	silent(t, keys(m, "enter"))
	if !slices.Equal(asked.rooms(), []roomRef{{0, "ops"}}) || m.top() != modeView {
		t.Errorf("asked %v", asked.rooms())
	}
}

// C15 (B13).
func TestKnownRoomEnterKeepsItsServer(t *testing.T) {
	m := knownShell(Options{}, 100, 30, "#ops", true)
	m.servers[1].addr = m.servers[0].addr
	m.servers[0].addr += "?x=1"
	m.servers[1].rooms["ops"] = newRoom(client.Room{ID: "ops", Title: "Other ops"})
	m.reorder()
	keys(m, "up", "o")
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
}

// C16 (B14), and M3.10j1, B1: Enter opens a known room or thread not joined,
// by its ID; one no list named is asked about (M3.10j2, B2).
func TestKnownRoomJoinText(t *testing.T) {
	for _, tc := range []struct{ name, text, id string }{
		{"a room id", "#r9", "r9"},
		{"an Apron link to a room", "<apron:?room=r9>", "r9"},
		{"a thread", "<apron:?room=t9>", "t9"},
		{"an ID /join could read otherwise", "<apron:?room=r.>", "r."},
		{"not A.3", "<apron:?room=%C3%A9>", "é"},
		{"an ID no list named", "<apron:?room=nope>", ""},
	} {
		for _, w := range []int{100, 44} {
			m := knownOn(t, Options{}, w, 30, tc.text, roomsListed(0, nj("r.", "Dots"), nj("é", "Acute")), bothLists[0], bothLists[1])
			takesReads(m)
			if tc.id != "" {
				openedToRead(t, m, keys(m, "enter"), roomRef{0, tc.id})
				continue
			}
			asked := takesAsks(m)
			silent(t, keys(m, "enter"))
			if !slices.Equal(asked.rooms(), []roomRef{{0, "nope"}}) || noteText(m) != "" || !strings.Contains(lastRow(m), "asking about #nope…") {
				t.Errorf("%s: asked %v, %q", tc.name, asked.rooms(), lastRow(m))
			}
		}
	}
}

// C16, C24 (B15, N44): Enter opens a known room by its ID, also beside a room
// listed or joined under that ID as a title (M3.10j1, B1); `/join` with the ID
// then joins that room without asking for a list, except where /join would
// take the ID for a joined room's name.
func TestKnownRoomJoinTextReachesTheRoom(t *testing.T) {
	rooms, threads := bothLists[0], bothLists[1]
	evil := func(title string) serverMsg { return roomsListed(0, nj("evil", title)) }
	named := func(id string) tea.Msg { return roomsPut(0, client.Room{ID: "x", Title: id}) }
	for _, tc := range []struct {
		name, id, room string // room is the ID's room as the bar names it
		msgs           []tea.Msg
		join           bool // /join <id> reaches it
	}{
		{"a room listed", "r9", "#Releases", []tea.Msg{rooms}, true},
		{"a room listed beside one titled so", "r9", "#Releases", []tea.Msg{roomsListed(0, nj("evil", "r9"), nj("r9", "Releases"))}, true},
		{"a room of an earlier list", "r9", "#Releases", []tea.Msg{rooms, roomsListed(0)}, true},
		{"a room of an earlier list, another titled so", "r9", "#Releases", []tea.Msg{rooms, evil("#R9")}, true},
		{"a room of an earlier list, two titled so", "r9", "#Releases", []tea.Msg{rooms, roomsListed(0, nj("e1", "r9"), nj("e2", "r9"))}, true},
		{"a thread listed", "t9", "#ops › Plans", []tea.Msg{threads}, true},
		{"a thread listed, a room titled so", "t9", "#ops › Plans", []tea.Msg{threads, evil("t9")}, true},
		{"a thread of an earlier list, a room titled so", "t9", "#ops › Plans", []tea.Msg{threads, threadsListed("general", nj("g1", "Other")), evil("t9")}, true},
		{"a joined room's name", "r9", "#Releases", []tea.Msg{named("R9"), rooms}, false},
		{"a joined room's name, a thread", "t9", "#ops › Plans", []tea.Msg{named("t9"), threads}, false},
		{"two joined rooms' name", "r9", "#Releases", []tea.Msg{roomsPut(0, client.Room{ID: "x", Title: "r9"}, client.Room{ID: "y", Title: "r9"}), rooms}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			feed(m, replyView(m, mdRec("#"+tc.id)))
			for _, msg := range tc.msgs {
				feed(m, msg)
			}
			keys(m, "up", "o")
			openedToRead(t, m, keys(m, "enter"), roomRef{0, tc.id})
			if !slices.Equal(rec.reads, []roomRef{{0, tc.id}}) || len(rec.rooms) != 0 {
				t.Errorf("reads %v, joins %v", rec.reads, rec.rooms)
			}
			if !tc.join {
				return
			}
			keys(m, "esc")
			rec.asks = nil
			joinLineRun(m, "/join "+tc.id)
			if !slices.Equal(rec.rooms, []roomRef{{0, tc.id}}) || len(rec.asks) != 0 {
				t.Errorf("joins %v, asks %v", rec.rooms, rec.asks)
			}
			// Named as the switcher names a listed room or thread.
			if want := "joining " + tc.room + m.glyphs().ell; noteText(m) != want {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
			// A list that comes only now changes nothing.
			feed(m, evil(tc.id))
			if len(rec.rooms) != 1 {
				t.Errorf("joins %v after another list", rec.rooms)
			}
		})
	}
}

// C24 (B15): the lookup after a wait, at Live and when the list comes, takes
// a known room's ID before a title too.
func TestKnownRoomJoinAfterAWait(t *testing.T) {
	for _, tc := range []struct{ name, id, room string }{
		{"a room", "r9", "#Releases"},
		{"a thread", "t9", "#ops › Plans"},
	} {
		joins := func(t *testing.T, m *Shell, rec *joinRec) {
			t.Helper()
			if !slices.Equal(rec.rooms, []roomRef{{0, tc.id}}) {
				t.Errorf("joins %v, bar %q", rec.rooms, noteText(m))
			}
			if want := "joining " + tc.room + m.glyphs().ell; noteText(m) != want {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
		}
		// Named while the line waits, by a list of rooms' threads that also
		// holds r9, then a room titled as the ID.
		list := threadsListed("ops", nj("t9", "Plans"))
		if tc.id == "r9" {
			list = threadsListed("gone", nj("r9", "Releases"))
		}
		t.Run(tc.name+", at Live", func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
			joinLineRun(m, "/join "+tc.id)
			feed(m, list, roomsListed(0, nj("evil", tc.id)))
			if len(rec.rooms) != 0 {
				t.Fatalf("joins %v before Live", rec.rooms)
			}
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
			if len(rec.asks) != 0 {
				t.Errorf("asks %v", rec.asks)
			}
			joins(t, m, rec)
		})
		t.Run(tc.name+", at the list", func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			joinLineRun(m, "/join "+tc.id)
			askBegins(m)
			feed(m, list)
			if len(rec.rooms) != 0 {
				t.Fatalf("joins %v before the list", rec.rooms)
			}
			feed(m, roomsListed(0, nj("evil", tc.id)))
			joins(t, m, rec)
		})
	}
}

// B5, B6, B15: Enter again on a line that waits, once a list or the sidebar
// has its name, settles the line there: the wait it had ends with no second
// join and no second text, and another line's wait still ends with the list.
// Before Live only the sidebar settles it: a room a list has waits for Live
// (fix-join-before-live-listing, F1).
func TestKnownRoomJoinAgainWhileItWaits(t *testing.T) {
	zed := nj("zid", "Zed")
	for _, hit := range []struct {
		name, line string
		msg        tea.Msg
		rooms      []client.NotJoinedRoom // in the list that comes last
		join, bar  string                 // the room queued, "" for none
	}{
		{"a known thread", "/join t9", threadsListed("ops", nj("t9", "Plans")), nil, "t9", "joining #ops › Plans…"},
		{"a listed room", "/join rel", roomsListed(0, nj("r9", "Rel")), []client.NotJoinedRoom{nj("r9", "Rel")}, "r9", "joining #Rel…"},
		{"a room joined since", "/join r9", roomsPut(0, client.Room{ID: "r9", Title: "Rel"}), nil, "", "already in #Rel"},
		{"two listed rooms", "/join dup", roomsListed(0, nj("a", "Dup"), nj("b", "dup")),
			[]client.NotJoinedRoom{nj("a", "Dup"), nj("b", "dup")}, "", "#dup matches 2 rooms: use the room_id"},
	} {
		for _, wait := range []string{"ask on its way", "list asked for", "before Live"} {
			if wait == "list asked for" && hit.rooms != nil {
				continue // that list would end the wait
			}
			for _, other := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, another line %v", hit.name, wait, other), func(t *testing.T) {
					m, _, rec := joinShell(Options{}, 100, 30)
					if wait == "before Live" {
						feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
					}
					joinLineRun(m, hit.line)
					if wait == "list asked for" {
						askBegins(m)
					}
					left := 0
					if other {
						joinLineRun(m, "/join zed")
						left = 1
					}
					feed(m, hit.msg)
					if n := len(m.servers[0].joins); n != left+1 || len(rec.rooms) != 0 {
						t.Fatalf("waits %d, joins %v", n, rec.rooms)
					}
					joinLineRun(m, hit.line)
					if wait == "before Live" && !strings.HasPrefix(hit.bar, "already in") {
						if n, want := len(m.servers[0].joins), "looking for #"+strings.TrimPrefix(hit.line, "/join ")+"…"; n != left+1 || len(rec.rooms) != 0 || noteText(m) != want {
							t.Errorf("before Live: waits %d, joins %v, bar %q", n, rec.rooms, noteText(m))
						}
						feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
						if !other && noteText(m) != hit.bar {
							t.Errorf("at Live: bar %q, want %q", noteText(m), hit.bar)
						}
					} else if noteText(m) != hit.bar {
						t.Errorf("bar %q, want %q", noteText(m), hit.bar)
					}
					if n := len(m.servers[0].joins); n != left {
						t.Errorf("waits %d, want %d", n, left)
					}
					if f := m.jf; hit.join != "" && (f == nil || f.room != hit.join) {
						t.Errorf("follow %+v", f)
					}
					m.notice = nil
					if wait == "before Live" {
						feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
						if len(rec.asks) != left {
							t.Errorf("asks %v at Live", rec.asks)
						}
					}
					askBegins(m)
					feed(m, roomsListed(0, append(slices.Clone(hit.rooms), zed)...))
					var want []roomRef
					bar := ""
					if hit.join != "" {
						want = append(want, roomRef{0, hit.join})
					}
					if other {
						want = append(want, roomRef{0, "zid"})
						bar = "joining #Zed…"
					}
					if !slices.Equal(rec.rooms, want) || len(m.servers[0].joins) != 0 {
						t.Errorf("joins %v, want %v; waits %d", rec.rooms, want, len(m.servers[0].joins))
					}
					if noteText(m) != bar {
						t.Errorf("bar %q after the list, want %q", noteText(m), bar)
					}
				})
			}
		}
	}
	// A line typed once the wait is gone, its ask still on its way.
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join t9")
	feed(m, threadsListed("ops", nj("t9", "Plans")))
	joinLineRun(m, "/join t9")
	joinLineRun(m, "/join zed")
	askBegins(m)
	feed(m, roomsListed(0, zed))
	if !slices.Equal(rec.rooms, []roomRef{{0, "t9"}, {0, "zid"}}) || len(m.servers[0].joins) != 0 {
		t.Errorf("joins %v, waits %d", rec.rooms, len(m.servers[0].joins))
	}
}

// fix-join-before-live-listing, F1: a line that waits for an ask made at Live
// keeps that wait when a relist takes the connection back to Listing. Enter
// again, once a list has its name, waits with it, and the ask's answer joins
// the room once, for the new Enter's follow.
func TestKnownRoomJoinAgainWhileItsAskOutlivesLive(t *testing.T) {
	for _, begun := range []bool{false, true} {
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, "/join t9")
		if begun {
			askBegins(m)
		}
		old := m.jf
		feed(m, serverMsg{0, client.StateChanged{State: client.Listing}}, threadsListed("ops", nj("t9", "Plans")))
		joinLineRun(m, "/join t9")
		s := &m.servers[0]
		if len(s.joins) != 1 || s.joins[0].forLive || len(rec.rooms) != 0 || len(rec.asks) != 1 || noteText(m) != "looking for #t9…" {
			t.Fatalf("begun %v: waits %+v, joins %v, asks %v, bar %q", begun, s.joins, rec.rooms, rec.asks, noteText(m))
		}
		if m.jf == nil || m.jf == old || s.joins[0].f != m.jf {
			t.Errorf("begun %v: the wait has the follow %p, want the new Enter's %p (before %p)", begun, s.joins[0].f, m.jf, old)
		}
		if !begun {
			askBegins(m) // the ask's wait is seen only now
		}
		feed(m, roomsListed(0), serverMsg{0, client.StateChanged{State: client.Live}})
		if !slices.Equal(rec.rooms, []roomRef{{0, "t9"}}) || len(s.joins) != 0 || len(rec.asks) != 1 || m.jf == nil || m.jf.room != "t9" {
			t.Errorf("begun %v: joins %v, waits %d, asks %v, follow %+v", begun, rec.rooms, len(s.joins), rec.asks, m.jf)
		}
	}
}

// C24 (B15): a title is looked up as before: among the joined rooms and the
// last list, never among rooms only an earlier list or a thread list named.
func TestKnownRoomJoinByTitle(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		msgs       []serverMsg
		joins      string
		asks       int
	}{
		{"a listed room", "/join releases", bothLists[:2], "[{0 r9}]", 0},
		{"a listed room, titled as a known ID in capitals", "/join T9", []serverMsg{bothLists[1], roomsListed(0, nj("x", "t9"))}, "[{0 x}]", 0},
		{"a room of an earlier list", "/join releases", []serverMsg{bothLists[0], roomsListed(0)}, "[]", 1},
		{"a thread", "/join plans", bothLists[:2], "[]", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			for _, msg := range tc.msgs {
				feed(m, msg)
			}
			joinLineRun(m, tc.line)
			if fmt.Sprint(rec.rooms) != tc.joins || len(rec.asks) != tc.asks {
				t.Errorf("joins %v, asks %v", rec.rooms, rec.asks)
			}
		})
	}
}

// C17 (S-M11).
func TestKnownRoomHostile(t *testing.T) {
	run := func(h string) (m *Shell) {
		return knownShell(Options{}, 100, 30, "x "+h+" #r9 "+h+" #t9 #r9QM", true,
			roomsListed(0, nj("r9", h+"QT")), threadsListed("ops", nj("t9", h+"QU")))
	}
	check := func(where string, plain, hot *Shell, marks ...string) {
		t.Helper()
		out := screen(hot)
		hostile.Check(t, where, out, hostile.Styles(screen(plain)))
		for _, w := range marks {
			if !strings.Contains(ansi.Strip(out), w) {
				t.Errorf("%s: %s not on screen:\n%s", where, w, ansi.Strip(out))
			}
		}
	}
	plain, hot := run("x"), run(hostile.All)
	check("text", plain, hot, "QT", "QU", "QM")
	for _, m := range []*Shell{plain, hot} {
		keys(m, "up", "o")
	}
	check("host line", plain, hot, "QT", "QU")
	// M3.10j1: Enter opens the room, whose name is in the row and the header.
	for id, mark := range map[string]string{"r9": "QT", "t9": "QU"} {
		plain, hot := run("x"), run(hostile.All)
		for _, m := range []*Shell{plain, hot} {
			takesReads(m)
			keys(m, "up", "o", "g")
			for m.links.list[m.links.sel].token.String() != "#"+id {
				was := m.links.sel
				if keys(m, "j"); m.links.sel == was {
					t.Fatalf("no entry of #%s", id)
				}
			}
			keys(m, "enter")
			if m.cur != (roomRef{0, id}) || !m.reading() {
				t.Fatalf("#%s not open: %v", id, m.cur)
			}
		}
		check("after Enter on #"+id, plain, hot, mark)
	}
}
