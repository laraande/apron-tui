package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The rooms not joined in the switcher (slice M3.1d5; brief
// docs/briefs/M3.1d5.md).

func njRoom(id, title string, members int) client.NotJoinedRoom {
	return client.NotJoinedRoom{ID: id, Title: title, Members: members}
}

// njShell is joinShell with the listing of server 0 replaced and, with
// two, server 1 (Home Lab) live with rooms and its own listing.
func njShell(t *testing.T, w, h int, rooms0 []client.NotJoinedRoom, rooms1 ...client.NotJoinedRoom) (*Shell, *joinRec) {
	t.Helper()
	m, _, rec := joinShell(Options{}, w, h)
	feed(m, listing(0, rooms0...))
	if rooms1 != nil {
		feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"rooms", "history"}}}}, listing(1, rooms1...))
	}
	rec.asks = nil
	return m, rec
}

// rows are the items of the switcher's list as text.
func njItems(m *Shell) []string {
	_, items := m.switchList()
	var out []string
	for _, it := range items {
		switch it.kind {
		case itStop:
			if it.mt.listed {
				out = append(out, "+"+it.mt.name.String())
			} else {
				out = append(out, m.fullName(it.mt.row).String())
			}
		case itHead:
			out = append(out, "--")
		case itNoMatch:
			out = append(out, "no match")
		default:
			out = append(out, "~"+it.text)
		}
	}
	return out
}

func eqStrs(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// C1 (B1): each open asks every live server with rooms, none other.
func TestSwitchNJAsksLiveServers(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("a", "Alpha", 3)})
	keys(m, "ctrl+k")
	if fmt.Sprint(rec.asks) != "[0]" { // server 1 is live, with no rooms
		t.Errorf("asks %v", rec.asks)
	}
	keys(m, "esc")
	feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms"}}}})
	rec.asks = nil
	keys(m, "ctrl+k")
	if fmt.Sprint(rec.asks) != "[0 1]" {
		t.Errorf("asks %v", rec.asks)
	}
	keys(m, "esc")
	feed(m, serverMsg{1, client.StateChanged{State: client.Backoff}})
	rec.asks = nil
	keys(m, "ctrl+k")
	if fmt.Sprint(rec.asks) != "[0]" {
		t.Errorf("a server not live was asked: %v", rec.asks)
	}
}

// C2, C12 (B1, B8): the last answer shows at once; a new one replaces it
// and the ▶ stays on its room; when the room leaves the list, the ▶ goes
// to the first.
func TestSwitchNJAnswerKeepsSel(t *testing.T) {
	a, b, c := njRoom("a", "Alpha", 3), njRoom("b", "Beta", 4), njRoom("c", "Gamma", 5)
	m, _ := njShell(t, 100, 30, []client.NotJoinedRoom{a, b})
	keys(m, "ctrl+k")
	eqStrs(t, njItems(m)[len(njItems(m))-3:], []string{"--", "+#Alpha", "+#Beta"})
	n := len(m.order)
	keys(m, typed("")...)
	for range n + 1 {
		keys(m, "down")
	}
	if ms := m.matches(); ms[m.selIndex(ms)].room.ID != "b" {
		t.Fatalf("the ▶ is on %+v", ms[m.selIndex(ms)])
	}
	feed(m, listing(0, c, a, b))
	if ms := m.matches(); ms[m.selIndex(ms)].room.ID != "b" {
		t.Errorf("the ▶ moved to %+v", ms[m.selIndex(ms)])
	}
	feed(m, listing(0, c, a))
	if ms := m.matches(); m.selIndex(ms) != 0 {
		t.Errorf("the ▶ is on stop %d, want 0", m.selIndex(ms))
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	for _, s := range njItems(m) {
		if strings.HasPrefix(s, "+") {
			t.Errorf("a server not live lists %q", s)
		}
	}
}

// C3 (B2): the heading comes with a row of the group only; the ▶ skips it
// and the state rows.
func TestSwitchNJHeadingIsNoStop(t *testing.T) {
	m, _ := njShell(t, 100, 30, nil)
	keys(m, "ctrl+k")
	for _, s := range njItems(m) {
		if s == "--" {
			t.Fatal("a heading with no row under it")
		}
	}
	feed(m, listing(0, njRoom("a", "Alpha", 3)), serverMsg{1, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms"}}}},
		serverMsg{1, client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}})
	eqStrs(t, njItems(m)[len(m.order):], []string{"--", "+#Alpha", "~not available: no"})
	stops := m.matches()
	for range 3 * len(stops) {
		keys(m, "down")
	}
	if got := stops[m.selIndex(stops)].room.ID; got != "a" {
		t.Errorf("down went to %q", got)
	}
	for range 3 * len(stops) {
		keys(m, "up")
	}
	if m.selIndex(stops) != 0 {
		t.Errorf("up ended on %d", m.selIndex(stops))
	}
}

// C5 (B3): the name as the sidebar draws it, the count, and its word
// going when the name would be cut.
func TestSwitchNJRowCount(t *testing.T) {
	rooms := []client.NotJoinedRoom{
		{ID: "ops2", Title: "Ops2", Members: 12},
		{ID: "one", Title: "One", Members: 1},
		{ID: "none", Title: "None", Members: -1},
		{ID: "dm2", Title: "ada, bob", Private: true, Members: 2},
		{ID: "untitled-id", Members: 0},
	}
	m, _ := njShell(t, 100, 30, rooms)
	keys(m, "ctrl+k")
	row := func(w int, id string) string {
		for _, mt := range m.matches() {
			if mt.room.ID == id {
				return lineText(m.switchRow(mt, w, false).fit(w))
			}
		}
		return ""
	}
	// Two servers: the tag Example Chat ends each row (14 cells).
	for _, tc := range []struct {
		w          int
		id         string
		name, want string // the row's start, and the count with the tag
	}{
		{40, "ops2", "  #Ops2", "12 members  Example Chat"},
		{40, "one", "  #One", "1 member  Example Chat"},
		{40, "none", "  #None", "Example Chat"},
		{40, "dm2", "  🔒 ada, bob", "2 members  Example Chat"},
		{40, "untitled-id", "  #untitled-id", "0 members  Example Chat"},
		{24, "ops2", "  #Ops2", "12  Example…"},
		{24, "one", "  #One", "1  Example…"},
	} {
		got := row(tc.w, tc.id)
		if !strings.HasPrefix(got, tc.name) || !strings.HasSuffix(strings.TrimRight(got, " "), tc.want) || len([]rune(got)) < tc.w-2 && !strings.Contains(got, "🔒") {
			t.Errorf("%s at %d: %q, want %q ... %q", tc.id, tc.w, got, tc.name, tc.want)
		}
		if tc.id == "none" && strings.ContainsAny(got, "0123456789") {
			t.Errorf("a count for a room with none: %q", got)
		}
	}
}

// C6 (B3): a listed room that is a row of the sidebar is left out.
func TestSwitchNJLeavesOutJoined(t *testing.T) {
	m, _ := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("ops", "Ops", 3), njRoom("x", "X", 1)})
	keys(m, "ctrl+k")
	items := njItems(m)
	if got := items[len(items)-2:]; got[0] != "--" || got[1] != "+#X" {
		t.Errorf("%q", items)
	}
}

// C7 (B4): the order with no query, by server and listing; with a query,
// the joined rooms that match, then the group ranked as one list.
func TestSwitchNJOrder(t *testing.T) {
	m, _ := njShell(t, 100, 30,
		[]client.NotJoinedRoom{njRoom("z", "Zebra deploy", 1), njRoom("d", "deploy", 1)},
		njRoom("h", "Hdeploy", 1), njRoom("e", "deploy", 2))
	keys(m, "ctrl+k")
	items := njItems(m)
	eqStrs(t, items[len(m.order):], []string{"--", "+#Zebra deploy", "+#deploy", "+#Hdeploy", "+#deploy"})
	keys(m, typed("deploy")...)
	items = njItems(m)
	// the joined threads match first (deploy friday), then the group by span, ties by server then listing
	k := strings.Index(strings.Join(items, "|"), "|--|")
	if k < 0 {
		t.Fatalf("%q", items)
	}
	eqStrs(t, strings.Split(strings.Join(items, "|")[k+4:], "|"), []string{"+#deploy", "+#deploy", "+#Hdeploy", "+#Zebra deploy"})
	ms := m.matches()
	if ms[len(ms)-4].row.ref.srv != 0 || ms[len(ms)-3].row.ref.srv != 1 {
		t.Errorf("ties not in server order: %v %v", ms[len(ms)-4].row.ref, ms[len(ms)-3].row.ref)
	}
}

// C8 (B5): the states, each with the server's tag with two servers, under
// the `not joined` heading as any row of the group (B2).
func TestSwitchNJStates(t *testing.T) {
	ell := "…"
	alpha := []client.NotJoinedRoom{njRoom("a", "Alpha", 1)}
	for _, tc := range []struct {
		name string
		ev   client.NotJoined
		had  bool     // an answer came before on this session
		want []string // after the joined rooms
	}{
		{"asking with no answer before", client.NotJoined{Waiting: true}, false, []string{"--", "~asking" + ell}},
		{"asking with an answer before shows it", client.NotJoined{Waiting: true, Rooms: alpha}, true, []string{"--", "+#Alpha"}},
		// An open while an ask waits sends nothing; the session says so
		// with the wait as it is (B1).
		{"asked already, no answer before", client.NotJoined{Waiting: true, NotSent: client.AlreadyAsked}, false, []string{"--", "~asking" + ell}},
		{"asked already, an answer before", client.NotJoined{Waiting: true, Rooms: alpha, NotSent: client.AlreadyAsked}, true, []string{"--", "+#Alpha"}},
		{"timeout", client.NotJoined{NoAnswer: true}, false, []string{"--", "~not available: no answer"}},
		{"bad", client.NotJoined{Bad: true}, false, []string{"--", "~not available: the answer was not understood"}},
		{"error", client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: "slow down"}, Rooms: alpha}, false, []string{"--", "~not available: slow down"}},
		{"lost connection", client.NotJoined{Lost: client.LostConnection}, false, nil},
		{"signed out", client.NotJoined{Lost: client.LostSignedOut}, false, nil},
		{"another account", client.NotJoined{Lost: client.LostAccount}, false, nil},
		{"no rooms", client.NotJoined{NotSent: client.NoRooms}, false, nil},
		{"not live", client.NotJoined{NotSent: client.NotLive}, false, nil},
		{"nothing to join", client.NotJoined{}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := njShell(t, 100, 30, nil)
			keys(m, "ctrl+k")
			m.servers[0].nj, m.servers[0].njHad = tc.ev, tc.had
			eqStrs(t, njItems(m)[len(m.order):], tc.want)
		})
	}
	// The event of an ask that was already on its way keeps the wait.
	t.Run("event of an open while an ask waits", func(t *testing.T) {
		m, _ := njShell(t, 100, 30, nil)
		m.servers[0].nj, m.servers[0].njHad = client.NotJoined{}, false // no answer yet
		feed(m, serverMsg{0, client.NotJoined{Waiting: true}})
		keys(m, "ctrl+k", "esc", "ctrl+k")
		feed(m, serverMsg{0, client.NotJoined{Waiting: true, NotSent: client.AlreadyAsked}})
		eqStrs(t, njItems(m)[len(m.order):], []string{"--", "~asking" + ell})
	})
	// With two servers the state carries its tag.
	m, _ := njShell(t, 100, 30, nil, njRoom("h", "Hroom", 1))
	m.servers[1].nj = client.NotJoined{NoAnswer: true}
	keys(m, "ctrl+k")
	_, items := m.switchList()
	l := lineText(m.switchItem(items[len(items)-1], 50, false).fit(50))
	if l != "  not available: no answer"+strings.Repeat(" ", 50-26-10)+"  Home Lab" {
		t.Errorf("%q", l)
	}
	// A server without rooms adds nothing.
	m.servers[1].hasRooms = false
	if got := njItems(m); strings.Contains(strings.Join(got, "|"), "not available") {
		t.Errorf("%q", got)
	}
}

// C9, C10 (B6): past the cap, `and N more`, hidden with a query; no more
// than 500 rooms of a server matched per draw.
func TestSwitchNJCap(t *testing.T) {
	var rooms []client.NotJoinedRoom
	for i := range 600 {
		rooms = append(rooms, njRoom(fmt.Sprintf("r%03d", i), fmt.Sprintf("Room %03d", i), 1))
	}
	m, _ := njShell(t, 100, 30, rooms[:500])
	m.servers[0].nj.More = 100
	keys(m, "ctrl+k")
	items := njItems(m)
	if items[len(items)-1] != "~and 100 more" || m.switchMatched != 500 {
		t.Errorf("last %q, matched %d", items[len(items)-1], m.switchMatched)
	}
	keys(m, typed("room")...)
	for _, s := range njItems(m) {
		if strings.Contains(s, "more") {
			t.Errorf("%q shown with a query", s)
		}
	}
	// A listing longer than the cap (a test feeds it whole) is cut.
	m.servers[0].nj.Rooms = rooms
	m.matches()
	if m.switchMatched != 500 {
		t.Errorf("matched %d rooms in a draw", m.switchMatched)
	}
	m.draw()
}

func (m *Shell) draw() { _ = m.View() }

// C11 (B7): `no rooms yet` and `no room matches` only with no room in
// either list; the states still show.
func TestSwitchNJNoRoomsRows(t *testing.T) {
	servers, ev := twoServers()
	m := shellWith(Options{}, 80, 20, servers, ev...)
	m.askNotJoined = func(int) bool { return true }
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms"}}}},
		serverMsg{0, client.NotJoined{NoAnswer: true}})
	keys(m, "ctrl+k")
	eqStrs(t, njItems(m), []string{"~no rooms yet", "--", "~not available: no answer"})
	feed(m, listing(0, njRoom("a", "Alpha", 1)))
	keys(m, typed("zz")...)
	eqStrs(t, njItems(m), []string{"no match"})
	keys(m, "backspace", "backspace")
	eqStrs(t, njItems(m), []string{"--", "+#Alpha"})
	// Rooms only in the group: no `no room matches` while one matches.
	keys(m, typed("alp")...)
	eqStrs(t, njItems(m), []string{"--", "+#Alpha"})
}

// goldens for the group: C3, C4, C5, C8, C9.
func TestSwitchNJGolden(t *testing.T) {
	var many []client.NotJoinedRoom
	for i := range 14 {
		many = append(many, njRoom(fmt.Sprintf("m%02d", i), fmt.Sprintf("Team %02d", i), i+1))
	}
	for _, tc := range []struct {
		name  string
		w, h  int
		setup func(*Shell)
		keys  []string
	}{
		{"box", 100, 24, func(m *Shell) {
			feed(m, listing(0, njRoom("ops2", "Ops2", 12), njRoom("one", "One", 1), njRoom("none", "None", -1)),
				serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"rooms"}}}}, serverMsg{1, client.NotJoined{Waiting: true}})
		}, nil},
		{"scroll", 100, 24, func(m *Shell) { feed(m, listing(0, many...)) }, []string{"up", "up"}},
		{"more", 100, 24, func(m *Shell) {
			feed(m, serverMsg{0, client.NotJoined{Rooms: many[:3], More: 100}})
		}, nil},
		{"phone", 44, 22, func(m *Shell) {
			feed(m, listing(0, many[:4]...), serverMsg{0, client.NotJoined{Rooms: many[:4], NoAnswer: true}})
		}, nil},
		{"narrowcount", 44, 22, func(m *Shell) { feed(m, listing(0, njRoom("long", "A fairly long room title here", 120))) }, nil},
		{"query", 100, 24, func(m *Shell) { feed(m, listing(0, many...)) }, typed("team 1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := njShell(t, tc.w, tc.h, nil)
			tc.setup(m)
			keys(m, "ctrl+k")
			if tc.name != "query" {
				for range 40 { // the ▶ on the last room: the group in view
					keys(m, "down")
				}
			}
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C13 (B9): Enter on a room not joined queues room_join to its server,
// closes the switcher, says `joining #Lab…`, and the room opens.
func TestSwitchNJEnterJoinsAndOpens(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
	keys(m, "ctrl+k")
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	if fmt.Sprint(rec.rooms) != "[{0 lab}]" || m.top() == modeSwitch || noteText(m) != "joining #Lab"+m.glyphs().ell {
		t.Fatalf("joins %v, mode %v, bar %q", rec.rooms, m.top(), noteText(m))
	}
	if m.jf == nil || !m.jf.keyed {
		t.Fatalf("follow %+v", m.jf)
	}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), joinEnd(401, "lab", nil), outboxOf())
	opened(t, m)
}

// C14 (B9): opened from the sidebar cursor, the cursor closes too, and the
// room opens in the mode on top.
func TestSwitchNJEnterFromCursor(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
	keys(m, "esc", "left")
	if !m.inRooms() {
		t.Fatal("no sidebar cursor")
	}
	keys(m, "ctrl+k")
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	if m.inRooms() || m.top() != modeSelection || len(rec.rooms) != 1 {
		t.Fatalf("cursor %v, mode %v, joins %v", m.inRooms(), m.top(), rec.rooms)
	}
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), joinEnd(401, "lab", nil), outboxOf())
	if m.cur != (roomRef{0, "lab"}) || m.top() != modeSelection {
		t.Errorf("view %v, mode %v", m.cur, m.top())
	}
}

// C15 (B10): no history entry, the draft as it is, an older follow
// replaced.
func TestSwitchNJEnterIsNoLine(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
	keys(m, typed("half a thought")...)
	old := m.startJoinFollow(0)
	old.room, old.key, old.keyed = "elsewhere", 77, true
	keys(m, "ctrl+k")
	if m.jf != old {
		t.Fatal("opening the switcher ended the older follow")
	}
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	if string(m.draft) != "half a thought" || m.jf == old || len(rec.rooms) != 1 {
		t.Errorf("draft %q, follow replaced %v, joins %v", string(m.draft), m.jf != old, rec.rooms)
	}
	if k, ok := m.histKeyOf(roomRef{0, "general"}); ok {
		if h := m.history.list(k); len(h) != 0 {
			t.Errorf("history %q", h)
		}
	}
	if n := m.servers[0].cmds[401]; !n.unsaved {
		t.Errorf("note %+v: it says the line is in the history", n)
	}
}

// C16 (B11): signed out by Enter: nothing sent, and the view stays; the
// session ends signed out as it does (the listing lost, then the state),
// so the room has left the list by then. With nothing typed, with a query
// that only the room not joined matches, and with the room still listed
// and a session that cannot send (Closed).
func TestSwitchNJEnterSignedOut(t *testing.T) {
	signOut := []tea.Msg{serverMsg{0, client.NotJoined{Lost: client.LostSignedOut}}, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}}}
	for _, tc := range []struct {
		name string
		pick func(m *Shell)
		end  []tea.Msg
	}{
		{"no query", func(m *Shell) {
			for range len(m.order) {
				keys(m, "down")
			}
		}, signOut},
		{"query", func(m *Shell) { keys(m, typed("lab")...) }, signOut},
		{"still listed", func(m *Shell) {
			for range len(m.order) {
				keys(m, "down")
			}
		}, []tea.Msg{serverMsg{0, client.StateChanged{State: client.Closed}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
			keys(m, "ctrl+k")
			tc.pick(m)
			screen(m)
			if ms := m.matches(); len(ms) == 0 || ms[m.selIndex(ms)].room.ID != "lab" {
				t.Fatalf("the ▶ is not on Lab: %+v", ms)
			}
			feed(m, tc.end...)
			cur := m.cur
			keys(m, "enter")
			if len(rec.rooms) != 0 || m.cur != cur || m.top() == modeSwitch || noteText(m) != "! Example Chat is not signed in: nothing sent" {
				t.Errorf("joins %v, view %v, mode %v, bar %q", rec.rooms, m.cur, m.top(), noteText(m))
			}
		})
	}
}

// C16 (B11): the connection ending after Enter: the join waits in the
// outbox and counts in `N unsent`.
func TestSwitchNJEnterThenOffline(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
	keys(m, "ctrl+k")
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), serverMsg{0, client.StateChanged{State: client.Backoff}})
	if fmt.Sprint(rec.rooms) != "[{0 lab}]" {
		t.Fatalf("joins %v", rec.rooms)
	}
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
		t.Errorf("bar %q", bar)
	}
	if m.jf == nil || !m.jf.keyed {
		t.Errorf("follow %+v", m.jf)
	}
}

// B8, B11: the ▶'s room left the list after the last frame (no frame
// between the listing and Enter): Enter joins nothing the user did not
// choose; it puts the ▶ on the first room, and the next Enter goes there.
func TestSwitchNJEnterRoomGone(t *testing.T) {
	m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("alpha", "Alpha", 2), njRoom("dep", "Deploy", 3)})
	keys(m, "ctrl+k")
	for range len(m.order) + 1 {
		keys(m, "down")
	}
	screen(m)
	if ms := m.matches(); ms[m.selIndex(ms)].room.ID != "dep" {
		t.Fatalf("the ▶ is on %+v", ms[m.selIndex(ms)])
	}
	cur := m.cur
	feed(m, listing(0, njRoom("alpha", "Alpha", 2)))
	keys(m, "enter")
	if len(rec.rooms) != 0 || m.top() != modeSwitch || m.cur != cur {
		t.Fatalf("joins %v, mode %v, view %v", rec.rooms, m.top(), m.cur)
	}
	if ms := m.matches(); m.selIndex(ms) != 0 || !m.switchKeyed {
		t.Errorf("the ▶ is on %d (keyed %v)", m.selIndex(ms), m.switchKeyed)
	}
	keys(m, "enter")
	if m.top() == modeSwitch {
		t.Error("the second Enter did nothing")
	}
}

// B8: once a frame has shown the ▶ on the first room after its room left
// the list, Enter goes to the room drawn, at once: a room not joined
// (joined), and a joined room (opened).
func TestSwitchNJEnterGoesToDrawn(t *testing.T) {
	t.Run("not joined", func(t *testing.T) {
		m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("alpha", "Alpha", 2), njRoom("dep", "Deploy", 3)})
		keys(m, "ctrl+k")
		for range len(m.order) + 1 {
			keys(m, "down")
		}
		screen(m)
		feed(m, listing(0, njRoom("alpha", "Alpha", 2)))
		screen(m) // the ▶ on the first room
		first := m.matches()[0].row.ref
		keys(m, "enter")
		if m.top() == modeSwitch || len(rec.rooms) != 0 || m.cur != first {
			t.Errorf("mode %v, joins %v, view %v (first %v)", m.top(), rec.rooms, m.cur, first)
		}
	})
	for _, frame := range []bool{true, false} {
		t.Run(fmt.Sprint("joined, frame ", frame), func(t *testing.T) {
			m, rec := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("alpha", "Alpha", 2)})
			keys(m, "ctrl+k", "down")
			screen(m)
			gone := m.matches()[1].row.ref
			feed(m, roomsLeave(gone.srv, gone.id))
			if m.index(gone) >= 0 {
				t.Fatalf("%v still in the sidebar", gone)
			}
			cur, first := m.cur, m.matches()[0].row.ref
			if frame {
				screen(m) // the ▶ on the first room
			} else {
				keys(m, "enter") // the ▶ the user saw is gone: nothing
				if m.top() != modeSwitch || len(rec.rooms) != 0 || m.cur != cur {
					t.Fatalf("mode %v, joins %v, view %v", m.top(), rec.rooms, m.cur)
				}
			}
			keys(m, "enter")
			if m.top() == modeSwitch || m.cur != first {
				t.Errorf("mode %v, view %v (first %v)", m.top(), m.cur, first)
			}
		})
	}
}

// C17 (B12): the hint on `no room` only.
func TestSwitchNJHintOnlyOnNoRoom(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	rec.noAsk = true
	joinLineRun(m, "/join no such")
	if got := noteText(m); !strings.HasPrefix(got, "could not look up") || strings.Contains(got, "Ctrl+K") {
		t.Errorf("bar %q", got)
	}
}

// C19 (S-M11): a hostile title and error message are drawn safe.
func TestSwitchNJHostile(t *testing.T) {
	title := "x" + hostile.Bidi + hostile.C0 + "MARK"
	m, _ := njShell(t, 100, 30, []client.NotJoinedRoom{{ID: "h1", Title: title, Members: 2}}, njRoom("h", "H", 1))
	m.servers[1].nj = client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: hostile.Escapes + "MARK"}}
	keys(m, "ctrl+k")
	for range 30 {
		keys(m, "down")
	}
	for _, w := range []int{100, 44} {
		feed(m, tea.WindowSizeMsg{Width: w, Height: 24})
		out := screen(m)
		hostile.Check(t, fmt.Sprint("switcher ", w), out, hostile.Styles(out))
		if !strings.Contains(ansi.Strip(out), "MARK") {
			t.Errorf("%d: no marker after the hostile text", w)
		}
	}
}

// B14: a join a switcher Enter queued that fails in the outbox names no
// typed line: `join #Lab failed: …`, without the `/`, and nothing about
// the input history.
func TestSwitchNJEnterJoinFailed(t *testing.T) {
	m, _ := njShell(t, 100, 30, []client.NotJoinedRoom{njRoom("lab", "Lab", 2)})
	keys(m, "ctrl+k")
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	e := joinEntry(401, "lab", client.Failed)
	e.Failure = &client.Failure{Cause: client.RateLimited}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), outboxOf(e))
	want := "join #Lab failed: rate limited three times in a row"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}
