package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// roomServers is the M2.2c mockup's two servers: Example Chat lists its
// rooms (one recovering, one not yet), Home Lab has no rooms capability,
// so its five rooms come from messages, named by room_id.
func roomServers() ([]Server, []tea.Msg) {
	s := []Server{{Address: "wss://chat.example/", Session: &client.Session{}}, {Address: "wss://home.example/", Session: &client.Session{}}}
	ev := []tea.Msg{
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command"}}}},
		serverMsg{1, client.StateChanged{State: client.Live}},
		serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"history"}}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "general", Title: "general", Tracked: true},
			{ID: "ops", Title: "ops", Tracked: true},
			{ID: "o1", Title: "deploy friday", Parent: "ops"},
			{ID: "o2", Title: "pager rota", Parent: "ops"},
			{ID: "random", Title: "random", Tracked: true},
			{ID: "dm", Title: "ada, bob", Private: true, Tracked: true},
			{ID: "design", Title: "design-reviews", Tracked: true},
		}}},
	}
	for _, id := range []string{"general", "ops", "o2", "dm", "design"} {
		ev = append(ev, serverMsg{0, client.RoomRecovered{RoomID: id}})
	}
	for _, id := range []string{"rm-4f2a91", "rm-c07e3b", "rm-1a07d4", "rm-8c11e0", "rm-f3d2a6"} {
		ev = append(ev, serverMsg{1, client.MessageApplied{Message: proto.Message{RoomID: id}}})
	}
	return s, ev
}

// order is the sidebar's order as labels, threads after ">".
func order(m *Shell) []string {
	var out []string
	for _, r := range m.order {
		n := m.roomOf(r.ref).name().String()
		if r.thread {
			n = ">" + m.roomOf(r.ref).label(unicodeShell, true).String()
		}
		out = append(out, n)
	}
	return out
}

// The agreed order (docs/DESIGN.md §8.4): servers in file order; rooms
// alphabetically, case and a leading # ignored, then by room_id; threads
// alphabetically under their room; a thread whose parent is not joined
// (or is itself a thread) listed as a room.
func TestRoomOrder(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	want := []string{"ada, bob", "design-reviews", "general", "ops", ">deploy friday", ">pager rota", "random",
		"rm-1a07d4", "rm-4f2a91", "rm-8c11e0", "rm-c07e3b", "rm-f3d2a6"}
	if got := order(m); !slices.Equal(got, want) {
		t.Errorf("order %q\nwant  %q", got, want)
	}
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{
		{ID: "z", Title: "#Alpha"},
		{ID: "orphan", Title: "lost thread", Parent: "gone"},
		{ID: "deep", Title: "deeper", Parent: "o1"},
		{ID: "b2", Title: "alpha"},
	}}})
	want = []string{"ada, bob", "alpha", "#Alpha", "deeper", "design-reviews", "general", "lost thread", "ops", ">deploy friday", ">pager rota", "random"}
	if got := order(m)[:len(want)]; !slices.Equal(got, want) {
		t.Errorf("order %q\nwant  %q", got, want)
	}
}

// The numbers go to the first nine rows, threads included, across
// servers; the rest have none (agreed on the M2.2c mockup).
func TestRoomNumbers(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	for _, tt := range []struct {
		key, want string
	}{
		{"1", "dm"}, {"5", "o1"}, {"8", "rm-1a07d4"}, {"9", "rm-4f2a91"},
	} {
		keys(m, "esc", tt.key, "i")
		if m.cur.id != tt.want {
			t.Errorf("%s: current %q, want %q", tt.key, m.cur.id, tt.want)
		}
	}
	keys(m, "alt+3")
	if m.cur.id != "general" {
		t.Errorf("Alt+3: current %q", m.cur.id)
	}
	keys(m, "3")
	if m.cur.id != "general" || string(m.draft) != "3" {
		t.Errorf("3 in the input typed nothing: current %q, draft %q", m.cur.id, string(m.draft))
	}
	if i := m.index(roomRef{1, "rm-8c11e0"}); i != 9 || numberAt(i) != 0 {
		t.Errorf("rm-8c11e0 is row %d, number %d; want the tenth row, no number", i, numberAt(i))
	}
	if got := ansi.Strip(m.View().Content); strings.Contains(got, "0 #rm-") || !strings.Contains(got, "9 #rm-") {
		t.Errorf("the sidebar numbers the first nine rows only:\n%s", got)
	}
}

// Ctrl+N and Ctrl+P go to the next and previous room of the order, across
// servers, wrapping around, in the input and in selection mode.
func TestNextPreviousRoom(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	if m.cur.id != "dm" {
		t.Fatalf("first current %q, want the first row", m.cur.id)
	}
	keys(m, "ctrl+p")
	if m.cur != (roomRef{1, "rm-f3d2a6"}) {
		t.Errorf("Ctrl+P from the first: %+v", m.cur)
	}
	keys(m, "ctrl+n", "ctrl+n", "esc", "ctrl+n")
	if m.cur.id != "general" || badges(m) != "INSERT>SELECT" {
		t.Errorf("current %q, stack %s", m.cur.id, badges(m))
	}
}

// The switcher's keys (docs/DESIGN.md §8.2, the M2.2c mockup): Ctrl+K
// opens it; typing filters; Up/Down and Ctrl+P/Ctrl+N move; Enter goes and
// closes; Esc closes at once, also with text typed; Ctrl+K closes it;
// Ctrl+C quits.
func TestSwitcherKeys(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, typed("hi")...)
	keys(m, "ctrl+k")
	if badges(m) != "INSERT>SWITCH" {
		t.Fatalf("stack %s", badges(m))
	}
	keys(m, typed("dep")...)
	if ms := m.matches(); len(ms) != 1 || ms[0].row.ref.id != "o1" {
		t.Errorf("dep matches %v", ms)
	}
	keys(m, "enter")
	// The draft stays with its room (slice M2.3a; docs/DESIGN.md §8.2).
	if m.cur.id != "o1" || badges(m) != "INSERT" || string(m.draft) != "" || string(m.drafts[roomRef{0, "dm"}].text) != "hi" {
		t.Errorf("Enter: current %q, stack %s, draft %q, drafts %v", m.cur.id, badges(m), string(m.draft), m.drafts)
	}
	keys(m, "ctrl+k", "o", "p", "esc")
	if badges(m) != "INSERT" || m.cur.id != "o1" {
		t.Errorf("Esc with text: stack %s, current %q", badges(m), m.cur.id)
	}
	keys(m, "ctrl+k", "ctrl+k")
	if badges(m) != "INSERT" {
		t.Errorf("Ctrl+K: stack %s", badges(m))
	}
	keys(m, "ctrl+k", "o", "p", "down", "down", "ctrl+n", "up", "ctrl+p", "ctrl+n", "enter")
	if m.cur.id != "o1" {
		t.Errorf("moving the ▶: current %q", m.cur.id)
	}
	keys(m, "ctrl+k", "z", "z", "z", "enter")
	if badges(m) != "INSERT>SWITCH" {
		t.Errorf("Enter without a match closed the switcher: %s", badges(m))
	}
	keys(m, "backspace", "backspace", "backspace", "r", "a", "n")
	if ms := m.matches(); len(ms) == 0 || ms[0].row.ref.id != "random" {
		t.Errorf("ran: %v", ms)
	}
	if !quits(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C does not quit in the switcher")
	}
}

// With nothing typed the switcher starts on the room before the current
// one, then the others visited, then the rest in order, the current one
// last: Ctrl+K Enter flips between two rooms (agreed on the mockup).
func TestSwitcherStartsOnPreviousRoom(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "3", "4", "7", "i") // general, ops, random
	keys(m, "ctrl+k")
	var got []string
	for _, mt := range m.matches() {
		got = append(got, mt.row.ref.id)
	}
	want := []string{"ops", "general", "dm", "design", "o1", "o2", "rm-1a07d4", "rm-4f2a91", "rm-8c11e0", "rm-c07e3b", "rm-f3d2a6", "random"}
	if !slices.Equal(got, want) {
		t.Errorf("empty query %q\nwant %q", got, want)
	}
	keys(m, "enter")
	keys(m, "ctrl+k", "enter")
	keys(m, "ctrl+k", "enter")
	if m.cur.id != "ops" {
		t.Errorf("three flips: current %q, want ops", m.cur.id)
	}
}

// A query matches the rooms whose name holds its letters in order, case
// ignored; the more compact the match, the better; a thread is matched
// by #room › thread.
func TestSwitcherMatch(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"OPS", []string{"ops", "o1", "o2"}},
		{"op", []string{"ops", "o1", "o2"}},
		{"pr", []string{"o2", "o1"}},                 // "pager rota" before "#ops › deploy friday"
		{"rm-f", []string{"rm-f3d2a6", "rm-4f2a91"}}, // the compact match first
		{"#gen", []string{"general"}},
		{"xyz", nil},
	} {
		m.query = []rune(tt.query)
		var got []string
		for _, mt := range m.matches() {
			got = append(got, mt.row.ref.id)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q: %q, want %q", tt.query, got, tt.want)
		}
	}
}

// A paste goes into the query, its first line only, capped.
func TestSwitcherPaste(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "ctrl+k")
	feed(m, tea.PasteMsg{Content: "ops\r\nmore"})
	if string(m.query) != "ops" {
		t.Errorf("query %q", string(m.query))
	}
	feed(m, tea.PasteMsg{Content: strings.Repeat("y", 200)})
	if len(m.query) != maxQuery {
		t.Errorf("query of %d runes", len(m.query))
	}
}

// Typing edits the switcher's query with Caps Lock or Num Lock on, as in
// the input (keys.go).
func TestSwitcherQueryWithLocks(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "ctrl+k")
	feed(m, tea.KeyPressMsg{Code: 'O', Text: "O", Mod: tea.ModCapsLock},
		tea.KeyPressMsg{Code: 'p', Text: "p", Mod: tea.ModNumLock},
		tea.KeyPressMsg{Code: 'S', Text: "S", Mod: tea.ModCapsLock | tea.ModShift})
	if string(m.query) != "OpS" {
		t.Errorf("query %q, want %q", string(m.query), "OpS")
	}
}

// The session's room events: a full listing replaces the rooms and keeps
// the … of none that recovered; a partial one adds; a room_update joins,
// updates and leaves; a room learned from a message only without a full
// listing; signed out clears; a current room that goes makes the first
// current.
func TestRoomEvents(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	keys(m, "esc", "3", "i")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}, {ID: "new", Title: "new", Tracked: true}}}})
	if r := m.roomOf(roomRef{0, "general"}); r == nil || !r.ready {
		t.Errorf("general lost its recovery: %+v", r)
	}
	if r := m.roomOf(roomRef{0, "new"}); r == nil || r.ready || !r.tracked {
		t.Errorf("new: %+v", r)
	}
	if m.roomOf(roomRef{0, "ops"}) != nil {
		t.Error("a full listing kept ops")
	}
	feed(m, serverMsg{0, client.MessageApplied{Message: proto.Message{RoomID: "learned"}}})
	if m.roomOf(roomRef{0, "learned"}) != nil {
		t.Error("a listed server learned a room from a message")
	}
	feed(m, serverMsg{1, client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "rm-4f2a91", Title: "kept"}, {ID: "p1"}}}})
	if r := m.roomOf(roomRef{1, "p1"}); r == nil || r.tracked {
		t.Errorf("partial: %+v", r)
	}
	feed(m, serverMsg{1, client.MessageApplied{Message: proto.Message{RoomID: "bad id"}}})
	if m.roomOf(roomRef{1, "bad id"}) != nil {
		t.Error("a room with an invalid id")
	}
	feed(m, serverMsg{0, client.RoomsUpdated{
		Joined:  []client.Room{{ID: "t", Title: "thread", Parent: "general"}},
		Updated: []client.Room{{ID: "general", Title: "General Chat"}, {ID: "unknown", Title: "x"}},
		Left:    []string{"new"},
	}})
	if r := m.roomOf(roomRef{0, "general"}); r == nil || r.title != "General Chat" || !r.ready {
		t.Errorf("updated general: %+v", r)
	}
	if m.roomOf(roomRef{0, "unknown"}) != nil || m.roomOf(roomRef{0, "new"}) != nil {
		t.Error("an update added a room, or a left room stayed")
	}
	feed(m, serverMsg{0, client.RoomRecovered{RoomID: "t"}})
	if r := m.roomOf(roomRef{0, "t"}); r == nil || !r.ready {
		t.Errorf("t: %+v", r)
	}
	if m.cur.id != "general" {
		t.Errorf("current %q", m.cur.id)
	}
	feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}})
	if m.cur.id != "t" {
		t.Errorf("after the current room left: %q, want the first row", m.cur.id)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if len(m.servers[0].rooms) != 0 || m.cur.srv != 1 {
		t.Errorf("signed out: rooms %d, current %+v", len(m.servers[0].rooms), m.cur)
	}
}

// TestSidebarGolden pins the sidebar of slice M2.2c (docs/DESIGN.md §8.4):
// rooms, threads, the lock, numbers, …, and the current room, at the
// mockup's sizes, in ASCII and without color, in selection mode, and
// scrolled to a current room below the screen.
func TestSidebarGolden(t *testing.T) {
	servers, ev := roomServers()
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"full", Options{}, 100, 26, []string{"ctrl+n", "ctrl+n", "ctrl+n", "ctrl+n"}},
		{"narrow", Options{}, 72, 22, nil},
		{"phone", Options{}, 44, 22, []string{"ctrl+n", "ctrl+n", "ctrl+n", "ctrl+n"}},
		{"phone-room", Options{}, 44, 22, nil},
		{"select", Options{}, 100, 20, []string{"esc"}},
		{"ascii", Options{ASCII: true}, 72, 22, []string{"ctrl+n", "ctrl+n", "ctrl+n", "ctrl+n"}},
		{"nocolor", Options{NoColor: true}, 72, 22, nil},
		{"scrolled", Options{}, 72, 10, []string{"ctrl+p"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// TestSwitcherGolden pins the switcher (UX-4): the box near the top with a
// query, the whole screen on a phone, no match, no rooms, ASCII, and
// without color.
func TestSwitcherGolden(t *testing.T) {
	servers, ev := roomServers()
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		query string
		none  bool
	}{
		{"box", Options{}, 100, 24, "op", false},
		{"empty", Options{}, 72, 22, "", false},
		{"phone", Options{}, 44, 22, "", false},
		{"nomatch", Options{}, 72, 16, "zz", false},
		{"norooms", Options{}, 72, 16, "", true},
		{"ascii", Options{ASCII: true}, 72, 16, "dep", false},
		{"nocolor", Options{NoColor: true}, 72, 16, "dep", false},
		{"short", Options{}, 72, 10, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m *Shell
			if tc.none {
				s, e := twoServers()
				m = shellWith(tc.o, tc.w, tc.h, s, e...)
			} else {
				m = shellWith(tc.o, tc.w, tc.h, servers, ev...)
			}
			keys(m, "ctrl+k")
			keys(m, typed(tc.query)...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The switcher's list scrolls with the ▶; every size draws a whole grid.
func TestSwitcherSizes(t *testing.T) {
	servers, ev := roomServers()
	for w := minWidth; w <= 110; w += 7 {
		for h := minHeight; h <= 30; h += 3 {
			m := shellWith(Options{}, w, h, servers, ev...)
			keys(m, "ctrl+k")
			for range 15 {
				keys(m, "down")
				checkGrid(t, m, w, h)
			}
			if !strings.Contains(ansi.Strip(m.View().Content), "Go to") {
				t.Errorf("%d×%d: no query line", w, h)
			}
		}
	}
}

// The … follows what the session tracks (client.Room.Tracked; found by
// the M2.2c hand check, code review and spec review: the UI worked it out
// itself and disagreed with the session, so rooms kept their … for good).
// A thread that was never opened, and every room of a server without
// history, is direct (docs/DESIGN.md §6.3) and never shows it.
func TestEllipsisFollowsTracked(t *testing.T) {
	dots := func(m *Shell) int { return strings.Count(ansi.Strip(m.View().Content), "…") }
	listed := serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "ops", Tracked: true}, {ID: "t", Title: "thread", Parent: "ops"}, {ID: "self", Title: "self"}}}}
	joined := serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "t2", Title: "later", Parent: "ops"}, {ID: "new", Title: "new", Tracked: true}}}}
	live := serverMsg{0, client.StateChanged{State: client.Live}}
	m := shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), listed, live, joined)
	for id, want := range map[string]bool{"ops": true, "t": false, "self": false, "t2": false, "new": true} {
		if r := m.roomOf(roomRef{0, id}); r == nil || r.tracked != want {
			t.Errorf("%s: %+v, want tracked %v", id, r, want)
		}
	}
	if n := dots(m); n != 2 {
		t.Errorf("want … on ops and new, got %d", n)
	}
	// A recovery that fails takes the … away too (its mark comes later).
	m.Update(serverMsg{0, client.RoomRecovery{RoomID: "new", Phase: client.PhaseLive}})
	m.Update(serverMsg{0, client.RoomRecovery{RoomID: "ops", Phase: client.PhaseFailed}})
	if n := dots(m); n != 1 {
		t.Errorf("after ops failed: %d …", n)
	}

	// A reconnect that goes live without a listing (no rooms, or N62):
	// the session tracks nothing, so nothing waits.
	m = shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), listed, live,
		serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Connecting}},
		frame("history"), live)
	if n := dots(m); n != 0 {
		t.Errorf("live without a listing: %d …", n)
	}
	// History removed by a later server frame (P-M3).
	m = shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), listed, live, frame("rooms"))
	if n := dots(m); n != 0 {
		t.Errorf("history removed: %d …", n)
	}
	// Another identity: the … comes back on what is tracked.
	m = shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), listed, live, serverMsg{0, client.RoomRecovered{RoomID: "ops"}})
	m.Update(serverMsg{0, client.IdentityChanged{SameAccount: true}})
	if n := dots(m); n != 0 {
		t.Errorf("same account: %d …", n)
	}
	m.Update(serverMsg{0, client.IdentityChanged{}})
	if n := dots(m); n != 1 {
		t.Errorf("another account: %d …", n)
	}
}

// Rooms are learned from messages while the server has no rooms, or went
// live without a listing (§3.4, N62), and not from notices of rooms not
// joined, nor before the first listing of a server with rooms.
func TestRoomsLearnedFromMessages(t *testing.T) {
	msg := func(id string, ch client.Change) serverMsg {
		return serverMsg{0, client.MessageApplied{Message: proto.Message{RoomID: id}, Change: ch}}
	}
	live := serverMsg{0, client.StateChanged{State: client.Live}}
	m := shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), msg("early", client.ChangeNew))
	if m.roomOf(roomRef{0, "early"}) != nil {
		t.Error("a message before the listing made a room")
	}
	m.Update(live) // N62: the listing was refused
	m.Update(msg("late", client.ChangeNew))
	m.Update(msg("notice", client.ChangeNotice))
	if m.roomOf(roomRef{0, "late"}) == nil || m.roomOf(roomRef{0, "notice"}) != nil {
		t.Errorf("live without a listing: %v", order(m))
	}
	// rooms disappears in a later server frame (docs/DESIGN.md §5.6).
	m = shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"),
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "a"}}}}, live, frame("history"), msg("b", client.ChangeNew))
	if m.roomOf(roomRef{0, "b"}) == nil {
		t.Errorf("rooms removed: %v", order(m))
	}
	// Signing out forgets the listing, also with no rooms joined.
	m = shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"),
		serverMsg{0, client.RoomsListed{}}, live, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if m.servers[0].listed {
		t.Error("listed after sign-out")
	}
}

// Until the user chooses a room, the first row is current, whichever
// server lists first.
func TestFirstRowCurrentUntilMoved(t *testing.T) {
	servers, ev := roomServers()
	// Home Lab's rooms arrive first.
	m := shellWith(Options{}, 100, 26, servers)
	for _, e := range ev {
		if sm, ok := e.(serverMsg); ok && sm.i == 1 {
			m.Update(e)
		}
	}
	for _, e := range ev {
		if sm, ok := e.(serverMsg); ok && sm.i == 0 {
			m.Update(e)
		}
	}
	if m.cur != m.order[0].ref {
		t.Errorf("current %+v, want the first row %+v", m.cur, m.order[0].ref)
	}
	keys(m, "ctrl+n")
	m.Update(serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "aaa", Title: "aaa"}}}})
	if m.cur.id == "aaa" {
		t.Error("a new first row took the current room after the user moved")
	}
}

// N82: a room title that starts with # is shown as written, not ##.
func TestN82_TitleWithHashNotDoubled(t *testing.T) {
	r := &room{id: "x", title: "#ops"}
	if got := r.label(unicodeShell, false).String(); got != "#ops" {
		t.Errorf("label %q", got)
	}
}

// The switcher ranks by the fewest cells between the first matched letter
// and the last (docs/DESIGN.md §8.4), wherever in the name they are.
func TestSwitcherShortestSpan(t *testing.T) {
	m := shellWith(Options{}, 100, 20, oneServer(), frame("rooms"), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "a", Title: "o-p-stuff ops"}, {ID: "b", Title: "oxpxs"}, {ID: "c", Title: "日o本p語s"}}}})
	keys(m, "ctrl+k")
	m.addQuery("ops")
	var got []string
	for _, mt := range m.matches() {
		got = append(got, mt.row.ref.id)
	}
	if want := []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

// Keys in the help: Ctrl+K puts the switcher in the help's place, and the
// room keys do not change the room behind it (the M2.2c code review).
func TestHelpAndRooms(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 26, servers, ev...)
	cur := m.cur
	keys(m, "f1", "ctrl+n", "alt+3")
	if m.cur != cur {
		t.Errorf("the room changed behind the help: %+v", m.cur)
	}
	keys(m, "ctrl+k", "enter")
	if len(m.stack) != 1 || m.top() != modeInput || m.cur == cur {
		t.Errorf("after Ctrl+K Enter from the help: stack %v, current %+v", m.stack, m.cur)
	}
}

// frame is server 0's server frame with capabilities caps.
func frame(caps ...string) serverMsg {
	return serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: caps}}}
}

// A public thread cannot pass for a private one: a title that starts with
// the lock (or ASCII's [p], or another lock) loses it, and a private
// thread keeps its lock in the switcher and the header too (found by the
// M2.2c security review).
func TestThreadCannotForgeLock(t *testing.T) {
	for _, g := range []glyphs{unicodeShell, asciiShell} {
		for _, title := range []string{"\U0001F512 plans", "[p] plans", "\U0001F510plans", " \U0001F512\U0001F512 plans"} {
			pub := &room{id: "a", title: title, parent: "p"}
			priv := &room{id: "b", title: "plans", parent: "p", private: true}
			if pub.label(g, true).String() == priv.label(g, true).String() {
				t.Errorf("%q: the public thread draws as %q, like the private one", title, pub.label(g, true).String())
			}
			if strings.Contains(pub.label(g, true).String(), strings.TrimSpace(g.lock)) {
				t.Errorf("%q: public thread %q shows the lock", title, pub.label(g, true).String())
			}
		}
	}
	m := shellWith(Options{}, 50, 12, oneServer(), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "p", Title: "general"}, {ID: "s", Title: "secret", Parent: "p", Private: true}}}})
	row, _ := m.rowOfRef(roomRef{0, "s"})
	if got := m.fullName(row).String(); !strings.Contains(got, "\U0001F512") {
		t.Errorf("a private thread's full name %q has no lock", got)
	}
}

// N80: a thread whose parent is not joined, or is itself a thread, is
// listed as a room (with its own name); no row is lost to a cycle.
func TestN80_ThreadWithoutJoinedParentIsARoom(t *testing.T) {
	m := shellWith(Options{}, 100, 20, oneServer(), frame("rooms"), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "a", Title: "a"}, {ID: "t", Title: "t", Parent: "a"}, {ID: "tt", Title: "tt", Parent: "t"},
		{ID: "o", Title: "orphan", Parent: "gone"}, {ID: "x", Title: "x", Parent: "y"}, {ID: "y", Title: "y", Parent: "x"}}}})
	if got, want := order(m), []string{"a", ">t", "orphan", "tt", "x", "y"}; !slices.Equal(got, want) {
		t.Errorf("order %q, want %q", got, want)
	}
}

// A room whose recovery failed keeps no … after another identity: the
// session reports a failure once, until a recovery completes (found by the
// M2.2c re-check).
func TestFailedRoomNoEllipsisAfterIdentityChange(t *testing.T) {
	listed := serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}, {ID: "y", Title: "y", Tracked: true}}}}
	m := shellWith(Options{}, 100, 12, oneServer(), frame("rooms", "history"), listed, serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.RoomRecovery{RoomID: "x", Phase: client.PhaseFailed}}, serverMsg{0, client.RoomRecovered{RoomID: "y"}},
		serverMsg{0, client.IdentityChanged{}})
	if got := ansi.Strip(m.View().Content); strings.Count(got, "…") != 1 {
		t.Errorf("want … on y only:\n%s", got)
	}
	// A completed recovery ends the failure: the next identity brings … back.
	m.Update(serverMsg{0, client.RoomRecovered{RoomID: "x"}})
	m.Update(serverMsg{0, client.RoomRecovered{RoomID: "y"}})
	m.Update(serverMsg{0, client.IdentityChanged{}})
	if got := ansi.Strip(m.View().Content); strings.Count(got, "…") != 2 {
		t.Errorf("want … on x and y:\n%s", got)
	}
}

// A public thread sorts by the name shown, without the lock its title
// starts with (found by the M2.2c hand check: it sorted last).
func TestThreadSortsByShownName(t *testing.T) {
	m := shellWith(Options{}, 100, 20, oneServer(), frame("rooms"), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "a", Title: "a"}, {ID: "t1", Title: "pager rota", Parent: "a"}, {ID: "t2", Title: "\U0001F512 leadership-only", Parent: "a"},
		{ID: "b0", Title: "\U0001F512", Parent: "a"}}}})
	if got, want := order(m), []string{"a", ">b0", ">leadership-only", ">pager rota"}; !slices.Equal(got, want) {
		t.Errorf("order %q, want %q", got, want)
	}
}

// N85: an untitled top-level private room is named after its members other
// than you, as the web client does: names sorted and joined, "You" alone,
// "Private room" until they are known. A member without a name shows the
// user_id; a name that starts as an id or a room would shows it too; a
// hostile name is sanitized.
func TestN85_UntitledPrivateRoomNamedByPeople(t *testing.T) {
	p := func(known bool, others ...client.Person) *client.People {
		return &client.People{Known: known, Others: others}
	}
	for _, c := range []struct {
		people *client.People
		want   string
	}{
		{p(true), "\U0001F512 You"},
		{p(false), "\U0001F512 Private room"},
		{p(true, client.Person{UserID: "ken", Name: "ken"}), "\U0001F512 ken"},
		{p(true, client.Person{UserID: "zed", Name: "Zed"}, client.Person{UserID: "bo", Name: "bo"}, client.Person{UserID: "ada", Name: "Ada"}), "\U0001F512 Ada, bo, Zed"},
		{p(true, client.Person{UserID: "u_1"}), "\U0001F512 u_1"},
		{p(true, client.Person{UserID: "x", Name: "#general"}), "\U0001F512 #general (@x)"},
		{p(true, client.Person{UserID: "e", Name: "Eve\x1b[2J\u202Emallory"}), "\U0001F512 Evemallory"},
		{p(true, client.Person{UserID: "k1", Name: "Ken"}, client.Person{UserID: "k2", Name: "ken"}), "\U0001F512 Ken (@k1), ken (@k2)"},
		{p(true, client.Person{UserID: "b", Name: "  ⠀ "}), "\U0001F512 b"},
		{p(true, client.Person{UserID: "f", Name: "＃ops"}), "\U0001F512 ＃ops (@f)"},
		{&client.People{Known: true, Others: []client.Person{{UserID: "ken", Name: "Ken"}}, More: 37}, "\U0001F512 Ken, +37"},
	} {
		r := &room{id: "private_1796191450270", private: true, people: c.people}
		if got := r.label(unicodeShell, false).String(); got != c.want {
			t.Errorf("%+v: label %q, want %q", c.people, got, c.want)
		}
	}
	// A titled room keeps its title; one without people keeps its room_id.
	titled := &room{id: "t", title: "Ops", private: true, people: p(true)}
	bare := &room{id: "p1", private: true}
	if got := titled.label(unicodeShell, false).String() + "|" + bare.label(unicodeShell, false).String(); got != "\U0001F512 Ops|\U0001F512 p1" {
		t.Errorf("labels %q", got)
	}
	// The sidebar and the switcher show it, sorted by it.
	m := shellWith(Options{}, 100, 12, oneServer(), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "general", Title: "general"},
		{ID: "private_1", Private: true, People: p(true)},
		{ID: "dm", Private: true, People: p(true, client.Person{UserID: "ken", Name: "ken"})},
	}}})
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "\U0001F512 You") || !strings.Contains(s, "\U0001F512 ken") || strings.Contains(s, "private_1") {
		t.Errorf("sidebar:\n%s", s)
	}
}

// N86: a room's people are told apart from the people of the server's
// other rooms named after their people, and from you (§3.3.1 MUST: "when
// they know another user_id with the same name"; found by the reviews).
func TestN86_PeopleToldApartAcrossRooms(t *testing.T) {
	ken := func(id string) *client.People {
		return &client.People{Known: true, Others: []client.Person{{UserID: id, Name: "Ken"}}}
	}
	m := shellWith(Options{}, 100, 12, oneServer(),
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "r1", Private: true, People: ken("ken")},
			{ID: "r2", Private: true, People: ken("k3n")},
			{ID: "r3", Private: true, People: &client.People{Known: true, Others: []client.Person{{UserID: "ada2", Name: "ada"}}}},
			{ID: "r4", Private: true, People: &client.People{Known: true, Others: []client.Person{{UserID: "bo", Name: "Bo"}}}},
		}}})
	want := map[string]string{"r1": "Ken (@ken)", "r2": "Ken (@k3n)", "r3": "ada (@ada2)", "r4": "Bo"}
	for id, w := range want {
		if got := m.servers[0].rooms[id].name().String(); got != w {
			t.Errorf("%s: %q, want %q", id, got, w)
		}
	}
}

// N86: after you rename yourself, a member with your new name is told
// apart (found by the re-check of the review fixes).
func TestN86_YourNewName(t *testing.T) {
	m := shellWith(Options{}, 100, 12, oneServer(),
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{
			{ID: "r", Private: true, People: &client.People{Known: true, Others: []client.Person{{UserID: "x", Name: "Zed"}}}},
		}}})
	if got := m.servers[0].rooms["r"].name().String(); got != "Zed" {
		t.Fatalf("before: %q", got)
	}
	feed(m, serverMsg{0, client.YouUpdated{You: proto.User{UserID: "ada", Name: proto.Some("Zed")}}})
	if got := m.servers[0].rooms["r"].name().String(); got != "Zed (@x)" {
		t.Errorf("after your rename: %q", got)
	}
}

// N29, C7: a room title as the client hands it on for a record that held a
// lone surrogate, an ESC sequence, a C1 control and U+202E (see
// TestN29_RoomTitleWithLoneSurrogate in internal/client) is drawn in the
// sidebar with U+FFFD and none of the controls.
func TestN29_SidebarDrawsOddTitle(t *testing.T) {
	m := shellWith(Options{NoColor: true}, 100, 12, oneServer(), frame("rooms"), serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "odd", Title: "a\uFFFDb\x1b[31m\u0085\u202eZ", Tracked: true}}}})
	row := screenRow(m, "a\uFFFDbZ")
	if row == "" {
		t.Fatalf("no sidebar row with the title:\n%s", plainScreen(m))
	}
	for _, bad := range []string{"\x1b[31m", "[31m", "\u0085", "\u202e"} {
		if strings.Contains(m.View().Content, bad) {
			t.Errorf("the view keeps %q", bad)
		}
	}
}
