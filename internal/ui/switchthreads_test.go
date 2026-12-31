package ui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The threads not joined in the switcher (slice M3.7a3; brief
// docs/briefs/M3.7a3.md).

// thShell is joinShell, on #general, with no rooms listed, and the asks
// for a room's threads recorded.
func thShell(t *testing.T, w, h int) (*Shell, *joinRec, *[]roomRef) {
	t.Helper()
	m, _, rec := joinShell(Options{}, w, h)
	feed(m, listing(0))
	asks := &[]roomRef{}
	m.askThreads = func(i int, parent string) bool {
		*asks = append(*asks, roomRef{i, parent})
		return true
	}
	rec.asks = nil
	return m, rec, asks
}

// threadsOf is server i's answer for room parent.
func threadsOf(i int, parent string, rooms ...client.NotJoinedRoom) serverMsg {
	return serverMsg{i, client.RoomThreads{Parent: parent, Answered: true, List: client.NotJoined{Rooms: rooms}}}
}

// threadsEv is an event of server 0 about #general.
func threadsEv(answered bool, ev client.NotJoined) serverMsg {
	return serverMsg{0, client.RoomThreads{Parent: "general", Answered: answered, List: ev}}
}

// thRows are the rows after the sidebar's rooms.
func thRows(m *Shell) []string { return njItems(m)[len(m.order):] }

// liveHomeLab gives server 1 rooms.
func liveHomeLab(m *Shell) {
	feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"rooms", "history"}}}})
}

// C1, C2 (B1, B2): each open asks the server of the room in view for the
// threads of the room /thread would use, and no other.
func TestSwitchThreadsAsk(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*Shell)
		want  string // the asks
	}{
		{"a room", func(*Shell) {}, "[{0 general}]"},
		{"a thread", func(m *Shell) { m.goTo(roomRef{0, "o1"}) }, "[{0 ops}]"},
		{"a thread of a thread", func(m *Shell) {
			feed(m, roomsPut(0, client.Room{ID: "o11", Title: "deeper", Parent: "o1"}))
			m.goTo(roomRef{0, "o11"})
		}, "[{0 ops}]"},
		{"a thread whose room is not joined", func(m *Shell) {
			feed(m, roomsPut(0, client.Room{ID: "orph", Title: "orphan", Parent: "gone"}))
			m.goTo(roomRef{0, "orph"})
		}, "[{0 gone}]"},
		{"no room in view", func(m *Shell) { m.cur = roomRef{0, ""} }, "[]"},
		{"a server without rooms", func(m *Shell) { m.goTo(roomRef{1, "rm-4f2a91"}) }, "[]"},
		{"a server not live", func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) }, "[]"},
		{"the second server", func(m *Shell) {
			liveHomeLab(m)
			m.goTo(roomRef{1, "rm-4f2a91"})
		}, "[{1 rm-4f2a91}]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, asks := thShell(t, 100, 30)
			tc.setup(m)
			keys(m, "ctrl+k")
			if got := fmt.Sprint(*asks); got != tc.want {
				t.Errorf("asks %v, want %v", got, tc.want)
			}
			keys(m, "esc")
			keys(m, "ctrl+k")
			if len(*asks) != 0 && len(*asks) != 2 {
				t.Errorf("each open asks: %v", *asks)
			}
		})
	}
	t.Run("the move picker", func(t *testing.T) {
		m, _, _ := mvShell(Options{}, 100, 24)
		asked := 0
		m.askThreads = func(int, string) bool { asked++; return true }
		moveOnAda(m)
		if !m.picking() || asked != 0 {
			t.Fatalf("picking %v, asked %d", m.picking(), asked)
		}
		feed(m, threadsOf(0, "general", njRoom("t", "Deploy", 1)))
		for _, s := range njItems(m) {
			if strings.Contains(s, "Deploy") || s == "--" {
				t.Errorf("the picker lists %q", s)
			}
		}
	})
}

// C3, C4 (B3): the threads first under `not joined`, in the server's order,
// above every server's rooms; with a query one ranking, a thread first on a
// tie.
func TestSwitchThreadsOrder(t *testing.T) {
	m, _, _ := thShell(t, 100, 30)
	liveHomeLab(m)
	m.goTo(roomRef{1, "rm-4f2a91"})
	feed(m, listing(0, njRoom("b", "Beta", 1)), listing(1, njRoom("h", "Hroom", 1)),
		threadsOf(1, "rm-4f2a91", njRoom("z", "Zeta", 1), njRoom("a", "Alpha", 1)))
	keys(m, "ctrl+k")
	eqStrs(t, thRows(m), []string{"--", "+#rm-4f2a91 › Zeta", "+#rm-4f2a91 › Alpha", "+#Beta", "+#Hroom"})

	// A thread whose room is not joined is named alone, so it ties a room.
	m, _, _ = thShell(t, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "orph", Title: "orphan", Parent: "gone"}))
	m.goTo(roomRef{0, "orph"})
	feed(m, listing(0, njRoom("r2", "xx deploy", 1), njRoom("r1", "deploy", 1)),
		threadsOf(0, "gone", njRoom("t3", "xxx deploy", 1), njRoom("t2", "deploy late night", 1), njRoom("t1", "deploy", 1)))
	keys(m, "ctrl+k")
	keys(m, typed("deploy")...)
	var got []string
	for _, mt := range m.matches() {
		if mt.listed {
			got = append(got, mt.room.ID)
		}
	}
	// The span and the start are the same for t2, t1 and r1: the threads
	// first, in their order. Both rooms start earlier than t3: above it.
	eqStrs(t, got, []string{"t2", "t1", "r1", "r2", "t3"})
}

// C5 (B4): a thread is named with its room in the row, in `joining …` and in
// a failed join's text; a query on the room's name finds it; a thread whose
// room is not in the sidebar has its own name.
func TestSwitchThreadsName(t *testing.T) {
	m, rec, _ := thShell(t, 100, 30)
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "general", njRoom("dep", "Deploy", 3)))
	keys(m, typed("general › dep")...)
	ms := m.matches()
	if len(ms) != 1 || ms[0].room.ID != "dep" || ms[0].name.String() != "#general › Deploy" {
		t.Fatalf("matches %+v", ms)
	}
	keys(m, "enter")
	if len(rec.rooms) != 0 || fmt.Sprint(rec.reads) != "[{0 dep}]" {
		t.Fatalf("joins %v, reads %v", rec.rooms, rec.reads)
	}
	joinLineRun(m, "/join")
	if fmt.Sprint(rec.rooms) != "[{0 dep}]" || noteText(m) != "joining #general › Deploy"+m.glyphs().ell {
		t.Fatalf("joins %v, bar %q", rec.rooms, noteText(m))
	}
	e := joinEntry(401, "dep", client.Failed)
	e.Failure = &client.Failure{Cause: client.RateLimited}
	feed(m, outboxOf(joinEntry(401, "dep", client.Queued)), outboxOf(e))
	want := []string{"not joined: #general › Deploy||rate limited three times in a row"}
	if got := refusals(m); !slices.Equal(got, want) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}

	m, _, _ = thShell(t, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "orph", Title: "orphan", Parent: "gone"}))
	m.goTo(roomRef{0, "orph"})
	feed(m, threadsOf(0, "gone", njRoom("dep", "Deploy", 3)))
	keys(m, "ctrl+k")
	eqStrs(t, thRows(m), []string{"--", "+#Deploy"})
}

// C6 (B5): the count, and its word going when the name would be cut.
func TestSwitchThreadsCount(t *testing.T) {
	m, _, _ := thShell(t, 100, 30)
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "general", njRoom("a", "Deploy", 3), njRoom("b", "Notes", 1), njRoom("c", "None", -1)))
	for _, tc := range []struct {
		w        int
		id, want string // the row's end
	}{
		{60, "a", "3 members  Example Chat"},
		{60, "b", "1 member  Example Chat"},
		{60, "c", "Example Chat"},
		{36, "a", "3  Example Chat"},
	} {
		for _, mt := range m.matches() {
			if mt.room.ID != tc.id {
				continue
			}
			got := strings.TrimRight(lineText(m.switchRow(mt, tc.w, false).fit(tc.w)), " ")
			if !strings.HasSuffix(got, tc.want) || tc.id == "c" && strings.ContainsAny(got, "0123456789") {
				t.Errorf("%s at %d: %q, want %q", tc.id, tc.w, got, tc.want)
			}
		}
	}
}

// C7, C16 (B6, B13): the threads' state rows, their places, their tag with
// two servers; `no rooms yet` and `no room matches` count a thread.
func TestSwitchThreadsStates(t *testing.T) {
	dep := []client.NotJoinedRoom{njRoom("dep", "Deploy", 1)}
	ell := "…"
	const no = "~threads not available: "
	for _, tc := range []struct {
		name     string
		answered bool
		ev       client.NotJoined
		want     []string
	}{
		{"asking", false, client.NotJoined{Waiting: true}, []string{"--", "~asking for threads" + ell}},
		{"asking with an answer", true, client.NotJoined{Waiting: true, Rooms: dep}, []string{"--", "+#general › Deploy"}},
		{"asked already", false, client.NotJoined{Waiting: true, NotSent: client.AlreadyAsked}, []string{"--", "~asking for threads" + ell}},
		{"error", true, client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: "slow down"}, Rooms: dep}, []string{"--", no + "slow down"}},
		{"timeout", false, client.NotJoined{NoAnswer: true}, []string{"--", no + "no answer"}},
		{"bad", false, client.NotJoined{Bad: true}, []string{"--", no + "the answer was not understood"}},
		{"write failed", false, client.NotJoined{NotSent: client.SendFailed}, []string{"--", no + "the request could not be sent"}},
		{"lost", true, client.NotJoined{Lost: client.LostConnection, Rooms: dep}, nil},
		{"nothing to join", true, client.NotJoined{}, nil},
		{"one more", true, client.NotJoined{Rooms: dep, More: 1}, []string{"--", "+#general › Deploy", "~and 1 more thread"}},
		{"more", true, client.NotJoined{Rooms: dep, More: 7}, []string{"--", "+#general › Deploy", "~and 7 more threads"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := thShell(t, 100, 30)
			keys(m, "ctrl+k")
			feed(m, threadsEv(tc.answered, tc.ev))
			eqStrs(t, thRows(m), tc.want)
		})
	}

	// Places: right under the threads and above the rooms; with a query
	// under every match, before the rooms' states, and no count.
	m, _, _ := thShell(t, 100, 30)
	liveHomeLab(m)
	keys(m, "ctrl+k")
	feed(m, listing(0, njRoom("a", "Depot", 1)), threadsEv(true, client.NotJoined{Rooms: dep, More: 2}),
		serverMsg{1, client.NotJoined{NoAnswer: true}})
	eqStrs(t, thRows(m), []string{"--", "+#general › Deploy", "~and 2 more threads", "+#Depot", "~not available: no answer"})
	keys(m, typed("dep")...)
	for _, s := range njItems(m) {
		if strings.Contains(s, "more") {
			t.Errorf("%q shown with a query", s)
		}
	}
	keys(m, "backspace", "backspace", "backspace")
	feed(m, threadsEv(false, client.NotJoined{NoAnswer: true}))
	eqStrs(t, thRows(m), []string{"--", no + "no answer", "+#Depot", "~not available: no answer"})
	_, items := m.switchList()
	row := lineText(m.switchItem(items[len(m.order)+1], 60, false).fit(60))
	if !strings.HasSuffix(row, "  Example Chat") || !strings.HasPrefix(row, "  threads not available: no answer") {
		t.Errorf("tagged row %q", row)
	}
	keys(m, typed("dep")...)
	got := njItems(m)
	eqStrs(t, got[len(got)-3:], []string{"+#Depot", no + "no answer", "~not available: no answer"})

	// No sidebar room: a thread is a room.
	m, _, _ = thShell(t, 100, 30)
	keys(m, "ctrl+k")
	feed(m, threadsEv(true, client.NotJoined{Rooms: dep}))
	var all []string
	for _, r := range m.order {
		all = append(all, r.ref.id)
	}
	feed(m, roomsLeave(0, all...))
	for _, s := range njItems(m) {
		if strings.Contains(s, "no rooms yet") || s == "no match" {
			t.Errorf("%q with a thread listed: %q", s, njItems(m))
		}
	}
	keys(m, typed("deploy")...)
	eqStrs(t, njItems(m), []string{"--", "+#Deploy"})
}

// C7 (B6): the threads' failure row leaves the server's tag out when the row
// would be cut with it; every other row keeps its tag.
func TestSwitchThreadsFailedTag(t *testing.T) {
	const tag = "  Example Chat"
	const noAnswer = "  threads not available: no answer" // 34 cells
	unsent := client.NotJoined{NotSent: client.SendFailed}
	fits := len(noAnswer) + len(tag)
	for _, tc := range []struct {
		name    string
		w       int
		servers int
		threads client.NotJoined
		want    string
	}{
		{"cut with the tag, whole without", 42, 2, client.NotJoined{NoAnswer: true}, noAnswer},
		{"cut both ways", 42, 2, unsent, "  threads not available: the request coul…"},
		{"just fits with the tag", fits, 2, client.NotJoined{NoAnswer: true}, noAnswer + tag},
		{"one cell narrower", fits - 1, 2, client.NotJoined{NoAnswer: true}, noAnswer},
		{"one server, whole", 42, 1, client.NotJoined{NoAnswer: true}, noAnswer},
		{"one server, cut", 42, 1, unsent, "  threads not available: the request coul…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := thShell(t, 100, 30)
			keys(m, "ctrl+k")
			feed(m, threadsEv(false, tc.threads), serverMsg{0, unsent})
			_, items := m.switchList()
			m.servers = m.servers[:tc.servers]
			draw := func(it swItem) string {
				l := m.switchItem(it, tc.w, false).fit(tc.w)
				if l.width() != tc.w {
					t.Errorf("%d cells, want %d", l.width(), tc.w)
				}
				return strings.TrimRight(lineText(l), " ")
			}
			if got := draw(items[len(items)-2]); got != tc.want {
				t.Errorf("the threads' row %q, want %q", got, tc.want)
			}
			// The rooms' failure row beside it is cut, and keeps its tag.
			got := draw(items[len(items)-1])
			if !strings.HasPrefix(got, "  not available: the") || strings.HasSuffix(got, "…"+tag) != (tc.servers == 2) {
				t.Errorf("the rooms' row %q", got)
			}
		})
	}

	// The threads' other dim rows keep the tag when it cuts them.
	m, _, _ := thShell(t, 100, 30)
	keys(m, "ctrl+k")
	for _, ev := range []serverMsg{
		threadsEv(false, client.NotJoined{Waiting: true}),
		threadsEv(true, client.NotJoined{More: 7}),
	} {
		feed(m, ev)
		_, items := m.switchList()
		// 30 cells: 12 of them the tag's, so either text is cut.
		got := lineText(m.switchItem(items[len(items)-1], 30, false).fit(30))
		if !strings.Contains(got, "…  Example") {
			t.Errorf("tag gone: %q", got)
		}
	}
}

// C8 (B7): the view changing under the open switcher changes neither the
// list nor the ask.
func TestSwitchThreadsFixedRoom(t *testing.T) {
	m, _, asks := thShell(t, 100, 30)
	m.goTo(roomRef{0, "ops"})
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "ops", njRoom("dep", "Deploy", 1)), roomsLeave(0, "ops"))
	if m.cur.id == "ops" {
		t.Fatal("the view did not move")
	}
	ms := m.matches()
	if ms[len(ms)-1].room.ID != "dep" || fmt.Sprint(*asks) != "[{0 ops}]" {
		t.Errorf("stops %v, asks %v", ms[len(ms)-1].room, *asks)
	}
}

// C10 (B6, B8, B14): the states on screen.
func TestSwitchThreadsKept(t *testing.T) {
	a, b := njRoom("a", "Alpha", 1), njRoom("b", "Beta", 1)
	open := func(t *testing.T) (*Shell, *[]roomRef) {
		m, _, asks := thShell(t, 100, 30)
		keys(m, "ctrl+k")
		feed(m, threadsOf(0, "general", a, b))
		return m, asks
	}
	sel := func(m *Shell) string {
		ms := m.matches()
		return ms[m.selIndex(ms)].room.ID
	}
	down := func(m *Shell) {
		for range len(m.order) + 1 {
			keys(m, "down")
		}
	}
	t.Run("kept at once, the ▶ stays", func(t *testing.T) {
		m, _ := open(t)
		keys(m, "esc", "ctrl+k")
		eqStrs(t, thRows(m), []string{"--", "+#general › Alpha", "+#general › Beta"})
		down(m)
		if sel(m) != "b" {
			t.Fatalf("the ▶ is on %q", sel(m))
		}
		feed(m, threadsOf(0, "general", njRoom("c", "Gamma", 1), a, b))
		if sel(m) != "b" {
			t.Errorf("the ▶ moved to %q", sel(m))
		}
	})
	t.Run("after typing the first row", func(t *testing.T) {
		m, _ := open(t)
		keys(m, typed("general")...)
		feed(m, threadsOf(0, "general", b))
		ms := m.matches()
		if m.selIndex(ms) != 0 {
			t.Errorf("the ▶ is on %d", m.selIndex(ms))
		}
	})
	t.Run("another room's event", func(t *testing.T) {
		m, _ := open(t)
		feed(m, threadsOf(0, "ops", njRoom("x", "X", 1)))
		eqStrs(t, thRows(m), nil)
	})
	for name, away := range map[string]func(m *Shell){
		"another server": func(m *Shell) { m.goTo(roomRef{1, "rm-4f2a91"}) },
		"no room":        func(m *Shell) { m.cur = roomRef{0, ""} },
		"not live":       func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) },
	} {
		t.Run("open with "+name+" then back", func(t *testing.T) {
			m, asks := open(t)
			keys(m, "esc")
			away(m)
			*asks = nil
			keys(m, "ctrl+k")
			eqStrs(t, thRows(m), nil)
			if len(*asks) != 0 {
				t.Fatalf("asked %v", *asks)
			}
			keys(m, "esc")
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
			m.goTo(roomRef{0, "general"})
			keys(m, "ctrl+k")
			eqStrs(t, thRows(m), []string{"--", "+#general › Alpha", "+#general › Beta"})
		})
	}
	t.Run("an ask that finds it not live", func(t *testing.T) {
		m, _ := open(t)
		feed(m, serverMsg{0, client.RoomThreads{Parent: "other", List: client.NotJoined{NotSent: client.NotLive}}})
		eqStrs(t, thRows(m), []string{"--", "+#general › Alpha", "+#general › Beta"})
	})
	t.Run("a failure with an answer kept", func(t *testing.T) {
		m, _ := open(t)
		feed(m, threadsEv(true, client.NotJoined{NoAnswer: true, Rooms: []client.NotJoinedRoom{a}}))
		eqStrs(t, thRows(m), []string{"--", "~threads not available: no answer"})
	})
	t.Run("a full queue", func(t *testing.T) {
		m, _ := open(t)
		keys(m, "esc")
		m.askThreads = func(int, string) bool { return false }
		keys(m, "ctrl+k")
		eqStrs(t, thRows(m), []string{"--", "~threads not available: the request could not be sent"})
	})
	t.Run("live again with no new ask", func(t *testing.T) {
		m, asks := open(t)
		*asks = nil
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		eqStrs(t, thRows(m), nil)
		feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
		eqStrs(t, thRows(m), []string{"--", "+#general › Alpha", "+#general › Beta"})
		if len(*asks) != 0 {
			t.Errorf("asked %v", *asks)
		}
	})
	forgot := serverMsg{0, client.RoomThreads{List: client.NotJoined{}}}
	for name, end := range map[string]func(m *Shell){
		"a sign-out": func(m *Shell) {
			feed(m, forgot, serverMsg{0, client.StateChanged{State: client.SignedOut}},
				serverMsg{0, client.StateChanged{State: client.Live}},
				roomsPut(0, client.Room{ID: "general", Title: "general"}))
		},
		"another account or no rooms": func(m *Shell) { feed(m, forgot) },
		"a new session":               func(m *Shell) { m.forgetJoins(0) },
	} {
		t.Run("asking again after "+name, func(t *testing.T) {
			m, _ := open(t)
			keys(m, "esc")
			end(m)
			m.goTo(roomRef{0, "general"})
			keys(m, "ctrl+k")
			// Before the new ask's event: the kept threads are gone.
			eqStrs(t, thRows(m), nil)
			feed(m, threadsEv(false, client.NotJoined{Waiting: true}))
			got := njItems(m)
			if got[len(got)-1] != "~asking for threads…" {
				t.Errorf("%q", got)
			}
		})
	}
}

// B6, B8: a full queue's row goes with what the listing forgets, also when
// the session kept nothing and so sends no RoomThreads.
func TestSwitchThreadsUnsentForgotten(t *testing.T) {
	const row = "~threads not available: the request could not be sent"
	identity := client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}
	for name, tc := range map[string]struct {
		end  func(m *Shell)
		want []string
	}{
		"forgotten by the session": {func(m *Shell) { feed(m, serverMsg{0, client.RoomThreads{}}) }, nil},
		"another account":          {func(m *Shell) { feed(m, serverMsg{0, identity}) }, nil},
		"a frame without rooms, then with": {func(m *Shell) {
			feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"history"}}}},
				serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms", "history"}}}})
		}, nil},
		"a new session": {func(m *Shell) { m.forgetJoins(0) }, nil},
		"the same account renamed": {func(m *Shell) {
			ev := identity
			ev.SameAccount = true
			feed(m, serverMsg{0, ev})
		}, []string{"--", row}},
		"another server's": {func(m *Shell) { feed(m, serverMsg{1, client.RoomThreads{}}) }, []string{"--", row}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := thShell(t, 100, 30)
			m.askThreads = func(int, string) bool { return false }
			keys(m, "ctrl+k")
			eqStrs(t, thRows(m), []string{"--", row})
			tc.end(m)
			eqStrs(t, thRows(m), tc.want)
		})
	}
}

// The box keeps its height once a query is typed: the `not joined` heading
// counts, for threads, a state row and rooms alike.
func TestSwitchThreadsHeight(t *testing.T) {
	dep, notes := njRoom("dep", "Deploy", 1), njRoom("rel", "Notes", 1)
	for name, ev := range map[string][]tea.Msg{
		"nothing listed": {threadsOf(0, "general")},
		"threads":        {threadsOf(0, "general", dep, notes)},
		"a state":        {threadsEv(false, client.NotJoined{Waiting: true})},
		"rooms":          {listing(0, dep, notes)},
		"both":           {threadsOf(0, "general", dep), listing(0, notes)},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := thShell(t, 100, 30)
			keys(m, "ctrl+k")
			feed(m, ev...)
			want := m.switchHeight(len(njItems(m)))
			keys(m, typed("dep")...)
			if got := m.switchHeight(len(njItems(m))); got != want {
				t.Errorf("%d rows once typed, %d before", got, want)
			}
		})
	}
}

// The room's title is cleaned once per list, not once per thread: the
// bytes a list allocates do not grow with title length × threads.
func TestSwitchThreadsRoomTitleOnce(t *testing.T) {
	const titleLen = 1 << 20
	var threads []client.NotJoinedRoom
	for i := range client.MaxNotJoined {
		threads = append(threads, njRoom(fmt.Sprintf("t%03d", i), fmt.Sprintf("Thread %03d", i), 1))
	}
	m, _, _ := thShell(t, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "general", Title: strings.Repeat("a\x01", titleLen/2)}))
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "general", threads...))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	stops := m.matches()
	runtime.ReadMemStats(&after)
	if len(stops) < client.MaxNotJoined {
		t.Fatalf("%d stops", len(stops))
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 50*titleLen {
		t.Errorf("one list allocates %d MiB for a title of 1 MiB", got>>20)
	}
}

// C11 (B9): at most 500 threads are matched per draw beside the rooms' 500.
func TestSwitchThreadsBound(t *testing.T) {
	var threads, rooms []client.NotJoinedRoom
	for i := range 600 {
		threads = append(threads, njRoom(fmt.Sprintf("t%03d", i), fmt.Sprintf("Thread %03d", i), 1))
		rooms = append(rooms, njRoom(fmt.Sprintf("r%03d", i), fmt.Sprintf("Room %03d", i), 1))
	}
	m, _, _ := thShell(t, 100, 30)
	keys(m, "ctrl+k")
	feed(m, listing(0, rooms...), threadsOf(0, "general", threads...))
	for _, q := range []string{"", "0"} {
		keys(m, typed(q)...)
		m.matches()
		if m.switchMatched != 1000 {
			t.Errorf("query %q: matched %d", q, m.switchMatched)
		}
	}
	m.draw()
}

// C12 (B10): a thread in the sidebar is not listed, one joined elsewhere
// goes, one listed among the rooms too shows once.
func TestSwitchThreadsOnce(t *testing.T) {
	m, _, _ := thShell(t, 100, 30)
	m.goTo(roomRef{0, "ops"})
	keys(m, "ctrl+k")
	dep := njRoom("dep", "Deploy", 1)
	feed(m, threadsOf(0, "ops", njRoom("o1", "deploy friday", 1), dep), listing(0, dep, njRoom("x", "X", 1)))
	eqStrs(t, thRows(m), []string{"--", "+#ops › Deploy", "+#X"})
	keys(m, typed("deploy")...)
	n := 0
	for _, mt := range m.matches() {
		if mt.room.ID == "dep" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("listed %d times", n)
	}
	feed(m, roomsPut(0, client.Room{ID: "dep", Title: "Deploy", Parent: "ops"}))
	for _, s := range njItems(m) {
		if s == "+#ops › Deploy" {
			t.Errorf("a joined thread is listed: %q", njItems(m))
		}
	}
}

// M3.10i B1, B18: Enter opens the thread to read; a bare /join then joins
// it as a room. The draft of the room left is its own.
func TestSwitchThreadsEnter(t *testing.T) {
	open := func(t *testing.T, parent string) (*Shell, *joinRec) {
		m, rec, _ := thShell(t, 100, 30)
		if parent == "gone" {
			feed(m, roomsPut(0, client.Room{ID: "orph", Title: "orphan", Parent: "gone"}))
			m.goTo(roomRef{0, "orph"})
		}
		keys(m, "ctrl+l") // the input is the room's now
		keys(m, typed("half")...)
		keys(m, "ctrl+k")
		feed(m, threadsOf(0, parent, njRoom("lab", "Lab", 2)))
		for range len(m.order) {
			keys(m, "down")
		}
		screen(m)
		return m, rec
	}
	for _, parent := range []string{"general", "gone"} {
		t.Run("opens then joins, room "+parent, func(t *testing.T) {
			m, rec := open(t, parent)
			from := m.cur
			keys(m, "enter")
			if len(rec.rooms) != 0 || fmt.Sprint(rec.reads) != "[{0 lab}]" || m.top() == modeSwitch || len(m.historyHere()) != 0 || len(m.draft) != 0 {
				t.Fatalf("joins %v, reads %v, mode %v", rec.rooms, rec.reads, m.top())
			}
			joinLineRun(m, "/join")
			feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), roomsPut(0, client.Room{ID: "lab", Title: "Lab", Parent: parent}), joinEnd(401, "lab", nil), outboxOf())
			opened(t, m)
			m.goTo(from) // the draft is its room's
			keys(m, "ctrl+l")
			if string(m.draft) != "half" {
				t.Errorf("draft %q back in the room", string(m.draft))
			}
		})
	}
	t.Run("gone since the last frame", func(t *testing.T) {
		m, rec := open(t, "general")
		feed(m, threadsOf(0, "general"))
		keys(m, "enter")
		if len(rec.rooms) != 0 || m.top() != modeSwitch || string(m.draft) != "half" {
			t.Errorf("joins %v, mode %v, draft %q", rec.rooms, m.top(), string(m.draft))
		}
	})
	t.Run("signed out since", func(t *testing.T) {
		m, rec := open(t, "general")
		feed(m, serverMsg{0, client.RoomThreads{}}, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
		keys(m, "enter")
		if len(rec.rooms) != 0 || noteText(m) != "! Example Chat is not signed in: nothing sent" {
			t.Errorf("joins %v, bar %q", rec.rooms, noteText(m))
		}
	})
	t.Run("the connection lost after", func(t *testing.T) {
		m, rec := open(t, "general")
		keys(m, "enter")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		if len(rec.rooms) != 0 || m.cur != (roomRef{0, "lab"}) || !m.openLineShown() {
			t.Errorf("joins %v, view %v", rec.rooms, m.cur)
		}
	})
}

// C15 (B12): /join does not look among the threads, and their events end no
// wait.
func TestJoinIgnoresThreads(t *testing.T) {
	dep := njRoom("t-dep", "Deploy", 1)
	for _, tc := range []struct{ line, joins string }{
		{"/join Deploy", "[{0 Deploy}]"},
		{"/join t-dep", "[{0 t-dep}]"},
	} {
		m, rec, _ := thShell(t, 100, 30)
		keys(m, "ctrl+k")
		feed(m, threadsOf(0, "general", dep))
		keys(m, "esc")
		joinLineRun(m, tc.line)
		askBegins(m)
		feed(m, listing(0))
		if got := fmt.Sprint(rec.rooms); got != tc.joins {
			t.Errorf("%q: joins %v, bar %q", tc.line, got, noteText(m))
		}
	}
	m, rec, _ := thShell(t, 100, 30)
	spaced := njRoom("t-now", "Deploy now", 1)
	joinLineRun(m, "/join Deploy now")
	askBegins(m)
	for _, ev := range []client.NotJoined{
		{Waiting: true}, {Rooms: []client.NotJoinedRoom{spaced}}, {NoAnswer: true}, {Bad: true},
		{Err: &proto.Error{Code: proto.CodeDenied}}, {Lost: client.LostConnection}, {NotSent: client.SendFailed}, {},
	} {
		feed(m, threadsEv(true, ev))
	}
	feed(m, threadsOf(0, "general", spaced)) // listed when the lookup ends
	if len(m.servers[0].joins) != 1 || len(rec.rooms) != 0 {
		t.Fatalf("waits %+v, joins %v", m.servers[0].joins, rec.rooms)
	}
	feed(m, listing(0))
	if got := noteText(m); !strings.HasPrefix(got, "no room #Deploy now") {
		t.Errorf("bar %q", got)
	}
}

// C17 (S-M11): a hostile thread title, room title and error message are
// drawn safe.
func TestSwitchThreadsHostile(t *testing.T) {
	m, _, _ := thShell(t, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "general", Title: hostile.C0 + "ROOMMARK", Tracked: true}))
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "general", client.NotJoinedRoom{ID: "h1", Title: "x" + hostile.Bidi + hostile.C0 + "THREADEND", Members: 2}))
	for _, ev := range []client.NotJoined{{}, {Err: &proto.Error{Code: proto.CodeDenied, Message: hostile.Escapes + "ERRMARK"}}} {
		marks := []string{"ROOMMARK", "THREADEND"}
		if ev.Err != nil {
			feed(m, threadsEv(true, ev))
			marks = []string{"ERRMARK"}
		}
		for range 30 {
			keys(m, "down")
		}
		for _, w := range []int{100, 44} {
			feed(m, tea.WindowSizeMsg{Width: w, Height: 24})
			out := screen(m)
			hostile.Check(t, fmt.Sprint("switcher ", w), out, hostile.Styles(out))
			for _, mark := range marks {
				// The error's row is cut on the narrow screen.
				if (w == 100 || ev.Err == nil) && !strings.Contains(ansi.Strip(out), mark) {
					t.Errorf("%d: no %s after the hostile text", w, mark)
				}
			}
		}
	}
}

// goldens of the threads' rows: C3, C6, C7.
func TestSwitchThreadsGolden(t *testing.T) {
	threads := []client.NotJoinedRoom{njRoom("dep", "Deploy", 3), njRoom("rel", "Release notes", 1)}
	for _, tc := range []struct {
		name string
		w, h int
		ev   []tea.Msg
	}{
		{"box", 100, 24, []tea.Msg{threadsOf(0, "general", threads...), listing(0, njRoom("ops2", "Ops2", 12))}},
		{"more", 100, 24, []tea.Msg{threadsEv(true, client.NotJoined{Rooms: threads, More: 4})}},
		{"asking", 100, 24, []tea.Msg{threadsEv(false, client.NotJoined{Waiting: true}), listing(0, njRoom("ops2", "Ops2", 12))}},
		{"phone", 44, 22, []tea.Msg{threadsOf(0, "general", njRoom("long", "A fairly long thread title here", 120)), listing(0, njRoom("ops2", "Ops2", 12))}},
		{"failed", 44, 22, []tea.Msg{threadsEv(false, client.NotJoined{NoAnswer: true})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := thShell(t, tc.w, tc.h)
			keys(m, "ctrl+k")
			feed(m, tc.ev...)
			for range 40 { // the ▶ on the last room: the group in view
				keys(m, "down")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}
