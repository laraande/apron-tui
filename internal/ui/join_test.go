package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// /join (slice M3.1d3; docs/DESIGN.md §8.7; brief docs/briefs/M3.1d3.md).

// joinRec is what the shell asked of its sessions' JoinRoom and
// AskNotJoined.
type joinRec struct {
	rooms []roomRef
	asks  []int
	noAsk bool // the ask could not be made
	// reads are the ReadRoom asks (M3.10i); noRead: the queue is full.
	reads  []roomRef
	noRead bool
}

// joinShell is outShell with JoinRoom and AskNotJoined recorded: server 0
// has rooms, history and commands, the room in view is #general, and its
// last listing has one room, Lab (id lab).
func joinShell(o Options, w, h int) (*Shell, *outbox, *joinRec) {
	m, s := outShell(o, w, h)
	rec := &joinRec{}
	m.askRead = func(i int, room string) bool {
		rec.reads = append(rec.reads, roomRef{i, room})
		return !rec.noRead
	}
	m.joinRoom = func(i int, room string) (uint64, error) {
		rec.rooms = append(rec.rooms, roomRef{i, room})
		return uint64(400 + len(rec.rooms)), nil
	}
	m.askNotJoined = func(i int) bool {
		rec.asks = append(rec.asks, i)
		return !rec.noAsk
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}))
	return m, s, rec
}

// listing is a NotJoined event of server i: a snapshot, nothing waiting.
func listing(i int, rooms ...client.NotJoinedRoom) serverMsg {
	return serverMsg{i, client.NotJoined{Rooms: rooms}}
}

// joinEntry is a join's outbox entry.
func joinEntry(key uint64, room string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodRoomJoin, Room: room, State: st}
}

// joinEnd is the end of a join of server 0.
func joinEnd(key uint64, room string, err *proto.Error) serverMsg {
	return serverMsg{0, client.OutboxChanged{Memberships: []client.MembershipDone{{Key: key, Room: room, Join: true, Err: err}}}}
}

// joinLineRun runs line as Enter does, with no popup in the way: a # word
// opens the completion list, whose Enter would choose a row.
func joinLineRun(m *Shell, line string) {
	m.draft, m.back = []rune(line), 0
	m.setPos(len(m.draft))
	m.comp.closed = true
	keys(m, "enter")
}

// joinKept asserts that nothing was joined, the draft is as typed and the
// line is not in the history.
func joinKept(t *testing.T, m *Shell, rec *joinRec, draft string) {
	t.Helper()
	if len(rec.rooms) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 {
		t.Errorf("joins %v, draft %q, history %q", rec.rooms, string(m.draft), m.historyHere())
	}
}

// asked is the state of the wait: the ask is made, and its wait begins.
func askBegins(m *Shell) { feed(m, serverMsg{0, client.NotJoined{Waiting: true}}) }

// C1, C12 (B4, B6, B7): a name in the last listing queues a join of its
// room_id, saves the line and clears the draft; the bar says it waits, it
// counts as unsent, and no room shows a row for it.
func TestJoinQueuedFromListing(t *testing.T) {
	for _, line := range []string{"/join lab", "/join  #LAB  ", "/join Lab"} {
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, line)
		if !slices.Equal(rec.rooms, []roomRef{{0, "lab"}}) || len(m.draft) != 0 || len(rec.asks) != 0 {
			t.Fatalf("%q: joins %v, draft %q, asks %v", line, rec.rooms, string(m.draft), rec.asks)
		}
		if h := m.historyHere(); len(h) != 1 || h[0] != strings.TrimSpace(line) {
			t.Errorf("%q: history %q", line, h)
		}
		if want := "joining #Lab" + m.glyphs().ell; noteText(m) != want || m.notice.st != stPlain {
			t.Errorf("%q: bar %q (%v), want %q", line, noteText(m), m.notice.st, want)
		}
		if n := m.servers[0].cmds[401]; n.unsaved || n.room.String() != "#Lab" {
			t.Errorf("%q: note %+v", line, n)
		}
		feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
		if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
			t.Errorf("%q: bar %q", line, bar)
		}
		keys(m, "ctrl+c")
		if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
			t.Errorf("%q: quit question %+v", line, m.confirm)
		}
	}
}

// C12 (B7; the BACKLOG bug "A join in the outbox would show as an empty
// post"): a join entry has no row in any room, pending or failed, and
// leaves the lists of the entries that have none.
func TestJoinEntryHasNoRow(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	for _, st := range []client.EntryState{client.Queued, client.Sending, client.Failed} {
		e := joinEntry(401, "lab", st)
		if st == client.Failed {
			e.Failure = &client.Failure{Cause: client.RateLimited}
		}
		s := &m.servers[0]
		s.outbox = []client.OutboxEntry{e}
		for _, ref := range []roomRef{{0, "general"}, {0, "ops"}, {0, "lab"}, {0, ""}} {
			if got := m.postsAt(ref); len(got) != 0 {
				t.Errorf("%v: rows at %v: %+v", st, ref, got)
			}
		}
		if entryRoom(e) != "lab" {
			t.Errorf("entryRoom %q", entryRoom(e))
		}
	}
}

// C2 (B1): the name is the rest of the line, spaces at either end
// dropped and one leading # dropped, spaces inside kept; nothing left
// warns, the draft kept and not saved.
func TestJoinName(t *testing.T) {
	for line, want := range map[string]string{
		"/join ops":         "ops",
		"/join   ops  ":     "ops",
		"/join #ops":        "ops",
		"/join ##ops":       "#ops",
		"/join  # ops lab ": "ops lab",
		"/join a  b":        "a  b",
		"/join":             "",
		"/join #":           "",
		"/join   #  ":       "",
	} {
		if got := joinName(strings.TrimRight(line, " ")); got != want {
			t.Errorf("%q: name %q, want %q", line, got, want)
		}
	}
	for _, line := range []string{"/join", "/join #", "/join   #"} {
		// M3.10i B18: bare in a joined room, it is in already; with no
		// room in view, it takes a name.
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, line)
		if noteText(m) != "already in #general" || len(rec.rooms) != 0 || len(m.draft) != 0 {
			t.Errorf("%q: bar %q, joins %v", line, noteText(m), rec.rooms)
		}
		m, _, rec = joinShell(Options{}, 100, 30)
		feed(m, roomsLeave(0, "general"), roomsLeave(0, "random"), roomsLeave(0, "ops"))
		m.cur = roomRef{}
		feed(m, struct{}{}) // the draft follows the view
		joinLineRun(m, line)
		if noteText(m) != "/join takes a room name" || m.notice.st != stWarn {
			t.Errorf("%q with no room: bar %q", line, noteText(m))
		}
		joinKept(t, m, rec, line)
	}
	// A line break inside is refused as for any local command (M3.1b1).
	m, _, rec := joinShell(Options{}, 100, 30)
	m.draft = []rune("/join lab\nx")
	keys(m, "enter")
	if noteText(m) != "/join takes one line" {
		t.Errorf("bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join lab\nx")
}

// C3 (B3): the gates in order.
func TestJoinGates(t *testing.T) {
	t.Run("lacks rooms, with commands: a command", func(t *testing.T) {
		m, s, rec := joinShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "command")
		joinLineRun(m, "/join  lab")
		if len(rec.rooms) != 0 || !slices.Equal(s.cmdTexts(), []string{"/join  lab"}) || len(m.draft) != 0 {
			t.Errorf("joins %v, commands %q, draft %q", rec.rooms, s.cmdTexts(), string(m.draft))
		}
	})
	t.Run("lacks rooms and commands", func(t *testing.T) {
		m, s, rec := joinShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history")
		// It comes before the missing name (step 1 before step 2).
		for _, line := range []string{"/join lab", "/join"} {
			joinLineRun(m, line)
			if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn {
				t.Errorf("%q: bar %q", line, noteText(m))
			}
			joinKept(t, m, rec, line)
			if len(s.cmds) != 0 {
				t.Errorf("%q: commands %q", line, s.cmdTexts())
			}
		}
	})
	t.Run("no name, before the others", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		m.servers[0].session, m.joinRoom = nil, nil // step 2 before step 4
		m.cur = roomRef{}                           // M3.10i B18: no room in view
		feed(m, struct{}{})
		joinLineRun(m, "/join")
		if noteText(m) != "/join takes a room name" {
			t.Errorf("bar %q", noteText(m))
		}
		joinKept(t, m, rec, "/join")
	})
	t.Run("no server", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		m.cur = roomRef{5, ""}
		m.swapDraft()
		joinLineRun(m, "/join lab")
		if noteText(m) != "! no server to send to: nothing sent" {
			t.Errorf("bar %q", noteText(m))
		}
		joinKept(t, m, rec, "/join lab")
	})
	t.Run("signed out", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		m.servers[0].session, m.joinRoom = nil, nil
		joinLineRun(m, "/join lab")
		if want := "! " + m.servers[0].name().String() + " is not signed in: nothing sent"; noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		joinKept(t, m, rec, "/join lab")
		if len(rec.asks) != 0 {
			t.Errorf("asks %v", rec.asks)
		}
	})
	t.Run("offline and before the frame: queued", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		m.servers[0].live = false
		m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
		joinLineRun(m, "/join lab")
		if !slices.Equal(rec.rooms, []roomRef{{0, "lab"}}) || len(m.draft) != 0 {
			t.Errorf("joins %v, draft %q", rec.rooms, string(m.draft))
		}
	})
}

// C4 (B2): the server is the view's; with no room in view, serverAt's.
func TestJoinCurrentServer(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	// Server 1 has rooms now, a listing of its own, and a room in view.
	srvFrame(m, 1, "Home Lab", "rooms", "history")
	feed(m, roomsPut(1, client.Room{ID: "rm-4f2a91", Title: "kitchen"}), listing(1, client.NotJoinedRoom{ID: "attic", Title: "Attic", Members: -1}))
	m.goTo(roomRef{1, "rm-4f2a91"})
	m.swapDraft()
	joinLineRun(m, "/join lab") // Lab is server 0's: no match on server 1, the ask goes to it
	if !slices.Equal(rec.asks, []int{1}) || len(rec.rooms) != 0 {
		t.Fatalf("asks %v, joins %v", rec.asks, rec.rooms)
	}
	if want := "looking for #lab" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
	joinLineRun(m, "/join attic")
	if !slices.Equal(rec.rooms, []roomRef{{1, "attic"}}) {
		t.Errorf("joins %v", rec.rooms)
	}
	// With no room in view: serverAt's server.
	m, _, rec = joinShell(Options{}, 100, 30)
	m.cur = roomRef{0, ""}
	m.swapDraft()
	joinLineRun(m, "/join lab")
	if !slices.Equal(rec.rooms, []roomRef{{0, "lab"}}) {
		t.Errorf("no room in view: joins %v", rec.rooms)
	}
	// A server without rooms in view: its own gate.
	m, _, rec = joinShell(Options{}, 100, 30)
	m.goTo(roomRef{1, "rm-4f2a91"})
	m.swapDraft()
	joinLineRun(m, "/join lab")
	if noteText(m) != "Home Lab has no rooms" || len(rec.rooms) != 0 {
		t.Errorf("bar %q, joins %v", noteText(m), rec.rooms)
	}
}

// C5 (B4): a room joined, by room_id or by name (case, # and lock
// ignored), moves the view to it, says so, and sends nothing.
func TestJoinAlreadyIn(t *testing.T) {
	for _, tc := range []struct {
		line string
		want roomRef
	}{
		{"/join ops", roomRef{0, "ops"}},
		{"/join #OPS", roomRef{0, "ops"}},
		{"/join random", roomRef{0, "random"}},
		{"/join dm", roomRef{0, "dm"}},
		{"/join Ada, Bob", roomRef{0, "dm"}},
		{"/join o2", roomRef{0, "o2"}},
		{"/join pager rota", roomRef{0, "o2"}},
	} {
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, tc.line)
		if m.cur != tc.want || len(rec.rooms) != 0 || len(rec.asks) != 0 {
			t.Errorf("%q: view %v, joins %v, asks %v", tc.line, m.cur, rec.rooms, rec.asks)
		}
		if want := "already in " + m.roomName(0, tc.want.id).String(); noteText(m) != want || m.notice.st != stFaint {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, want)
		}
		// Saved in the room it was typed in, the draft there cleared.
		k, _ := m.histKeyOf(roomRef{0, "general"})
		if h := m.history.list(k); len(h) != 1 || h[0] != tc.line {
			t.Errorf("%q: history of #general %q", tc.line, h)
		}
		if d := m.drafts[roomRef{0, "general"}]; len(d.text.draft) != 0 {
			t.Errorf("%q: draft left in #general: %q", tc.line, string(d.text.draft))
		}
	}
}

// C5 (B4): a room joined wins over the listing, and the ID over a name.
func TestJoinJoinedBeforeListing(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "ops2", Title: "ops", Members: -1}))
	joinLineRun(m, "/join ops")
	if m.cur != (roomRef{0, "ops"}) || len(rec.rooms) != 0 {
		t.Errorf("view %v, joins %v", m.cur, rec.rooms)
	}
	// A joined title with a space after its # matches as a listed one does:
	// one rule for both (found by the M3.1d3 code review).
	m, _, rec = joinShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "sp", Title: "# spaced"}))
	joinLineRun(m, "/join # spaced")
	if m.cur != (roomRef{0, "sp"}) || len(rec.rooms) != 0 || len(rec.asks) != 0 {
		t.Errorf("# spaced: view %v, joins %v, asks %v", m.cur, rec.rooms, rec.asks)
	}
	// An ID that is a title of another room: the ID is taken.
	m, _, rec = joinShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "x", Title: "random"}))
	joinLineRun(m, "/join random")
	if m.cur != (roomRef{0, "random"}) || len(rec.rooms) != 0 {
		t.Errorf("an ID first: view %v, joins %v", m.cur, rec.rooms)
	}
}

// N44 (B4): an exact room_id wins within a step, but a joined room's name
// comes before a listed room's room_id: the room not joined is not joined.
func TestN44_JoinJoinedNameBeforeListedID(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "x", Title: "zed"}))
	feed(m, listing(0, client.NotJoinedRoom{ID: "zed", Title: "Other", Members: -1}))
	joinLineRun(m, "/join zed")
	if m.cur != (roomRef{0, "x"}) || len(rec.rooms) != 0 || noteText(m) != "already in #zed" {
		t.Errorf("view %v, joins %v, bar %q", m.cur, rec.rooms, noteText(m))
	}
}

// C6 (B4): a room of the listing with no title matches by its ID only;
// two matches say so and keep the draft, among the joined rooms and among
// the listing; an ID is a single match.
func TestJoinMatches(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, listing(0,
		client.NotJoinedRoom{ID: "bare", Members: -1},
		client.NotJoinedRoom{ID: "g1", Title: "Dup", Members: -1},
		client.NotJoinedRoom{ID: "g2", Title: "#dup", Members: -1},
		client.NotJoinedRoom{ID: "dup", Title: "Other", Members: -1}))
	joinLineRun(m, "/join bare")
	if !slices.Equal(rec.rooms, []roomRef{{0, "bare"}}) {
		t.Errorf("by ID: joins %v", rec.rooms)
	}
	if want := "joining #bare" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("an untitled room: bar %q, want %q", noteText(m), want)
	}
	for _, line := range []string{"/join Dup", "/join #DUP"} {
		m2, _, rec2 := joinShell(Options{}, 100, 30)
		feed(m2, listing(0, client.NotJoinedRoom{ID: "g1", Title: "Dup", Members: -1}, client.NotJoinedRoom{ID: "g2", Title: "#dup", Members: -1}))
		joinLineRun(m2, line)
		if !strings.HasSuffix(noteText(m2), " matches 2 rooms: use the room_id") || m2.notice.st != stWarn || !strings.HasPrefix(noteText(m2), "#") {
			t.Errorf("%q: bar %q", line, noteText(m2))
		}
		joinKept(t, m2, rec2, line)
		if len(rec2.asks) != 0 {
			t.Errorf("%q: asks %v", line, rec2.asks)
		}
	}
	// The room_id wins over a title.
	m, _, rec = joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "dup", Title: "Other", Members: -1}, client.NotJoinedRoom{ID: "g1", Title: "dup", Members: -1}))
	joinLineRun(m, "/join dup")
	if !slices.Equal(rec.rooms, []roomRef{{0, "dup"}}) {
		t.Errorf("ID before title: joins %v", rec.rooms)
	}
	// An untitled room is not found by a name.
	m, _, rec = joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "r1", Members: -1}))
	joinLineRun(m, "/join r")
	if len(rec.rooms) != 0 || len(rec.asks) != 1 {
		t.Errorf("a part of an ID: joins %v, asks %v", rec.rooms, rec.asks)
	}
	// Two joined rooms of one name.
	m, _, rec = joinShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "w1", Title: "wiki"}, client.Room{ID: "w2", Title: "Wiki", Private: true}))
	joinLineRun(m, "/join wiki")
	if noteText(m) != "#wiki matches 2 rooms: use the room_id" || m.notice.st != stWarn {
		t.Errorf("joined: bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join wiki")
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("the view moved to %v", m.cur)
	}
}

// C7 (B5): no match asks for the listing once, `looking for #ops…` while it
// waits and the line stays in the input; a match in its answer queues the
// join and ends the line as a queued one.
func TestJoinAsksListing(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	if !slices.Equal(rec.asks, []int{0}) || len(rec.rooms) != 0 {
		t.Fatalf("asks %v, joins %v", rec.asks, rec.rooms)
	}
	if want := "looking for #zed" + m.glyphs().ell; noteText(m) != want || m.notice.st != stFaint {
		t.Errorf("bar %q (%v), want %q", noteText(m), m.notice.st, want)
	}
	joinKept(t, m, rec, "/join zed")
	askBegins(m)
	// A second line while it waits: no second ask.
	joinLineRun(m, "/join Zed2")
	if len(rec.asks) != 1 {
		t.Errorf("asks %v", rec.asks)
	}
	if len(m.servers[0].joins) != 2 {
		t.Fatalf("waits %v", m.servers[0].joins)
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}, client.NotJoinedRoom{ID: "z2", Title: "zed2", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}, {0, "z2"}}) || len(m.servers[0].joins) != 0 {
		t.Errorf("joins %v, waits %v", rec.rooms, m.servers[0].joins)
	}
	if want := "joining #zed2" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
	k, _ := m.histKeyOf(roomRef{0, "general"})
	if h := m.history.list(k); !slices.Equal(h, []string{"/join Zed2", "/join zed"}) {
		t.Errorf("history %q", h)
	}
	if len(m.draft) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
	// An event from before the ask does not end the wait.
	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	feed(m, listing(0))
	if len(m.servers[0].joins) != 1 || len(rec.rooms) != 0 {
		t.Errorf("an old event ended it: waits %v, joins %v", m.servers[0].joins, rec.rooms)
	}
}

// C8 (B5): after the answer, no match: a valid room_id is queued as typed,
// anything else says `no room #x on <server>`, the draft kept.
func TestJoinNoMatchAfterAnswer(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join Nope")
	askBegins(m)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "Nope"}}) || len(m.draft) != 0 {
		t.Errorf("joins %v, draft %q", rec.rooms, string(m.draft))
	}
	if want := "joining #Nope" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join no such")
	askBegins(m)
	feed(m, listing(0))
	if noteText(m) != "no room #no such on Example Chat; Ctrl+O lists the others" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join no such")
	// The answer has it as a room now joined: the view moves.
	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join late")
	askBegins(m)
	feed(m, roomsPut(0, client.Room{ID: "late", Title: "late"}), listing(0))
	if m.cur != (roomRef{0, "late"}) || len(rec.rooms) != 0 || noteText(m) != "already in #late" {
		t.Errorf("view %v, joins %v, bar %q", m.cur, rec.rooms, noteText(m))
	}
}

// C9 (B5): each reason a listing failed says why with a name that is no
// valid room_id, and a valid room_id is queued instead; a listing that
// waits already is waited for.
func TestJoinListingFails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ev     client.NotJoined
		reason string
	}{
		{"not live", client.NotJoined{NotSent: client.NotLive}, "not connected"},
		{"not written", client.NotJoined{NotSent: client.SendFailed}, "the request could not be sent"},
		{"no answer", client.NotJoined{NoAnswer: true}, "no answer"},
		{"bad", client.NotJoined{Bad: true}, "the answer was not understood"},
		{"lost", client.NotJoined{Lost: client.LostConnection}, "the connection ended before it answered"},
		{"error", client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: "no listing for you"}}, "no listing for you"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			joinLineRun(m, "/join no such")
			if tc.ev.NotSent == client.Sent {
				askBegins(m)
			}
			feed(m, serverMsg{0, tc.ev})
			want := "could not look up #no such on Example Chat: " + tc.reason
			if noteText(m) != want || m.notice.st != stWarn {
				t.Errorf("bar %q (%v), want %q", noteText(m), m.notice.st, want)
			}
			joinKept(t, m, rec, "/join no such")
			// A valid ID is queued instead.
			m, _, rec = joinShell(Options{}, 100, 30)
			joinLineRun(m, "/join zed")
			if tc.ev.NotSent == client.Sent {
				askBegins(m)
			}
			feed(m, serverMsg{0, tc.ev})
			if !slices.Equal(rec.rooms, []roomRef{{0, "zed"}}) || len(m.draft) != 0 {
				t.Errorf("an ID: joins %v, draft %q", rec.rooms, string(m.draft))
			}
		})
	}
	t.Run("could not ask", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		rec.noAsk = true
		joinLineRun(m, "/join no such")
		if want := "could not look up #no such on Example Chat: the request could not be sent"; noteText(m) != want || m.notice.st != stWarn {
			t.Errorf("bar %q", noteText(m))
		}
		joinKept(t, m, rec, "/join no such")
		if len(m.servers[0].joins) != 0 {
			t.Errorf("waits %v", m.servers[0].joins)
		}
		joinLineRun(m, "/join zed")
		if !slices.Equal(rec.rooms, []roomRef{{0, "zed"}}) {
			t.Errorf("an ID: joins %v", rec.rooms)
		}
	})
	t.Run("a listing waits already", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		askBegins(m)
		joinLineRun(m, "/join zed")
		if len(rec.asks) != 0 || len(m.servers[0].joins) != 1 || len(rec.rooms) != 0 {
			t.Fatalf("asks %v, waits %v, joins %v", rec.asks, m.servers[0].joins, rec.rooms)
		}
		feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
		if !slices.Equal(rec.rooms, []roomRef{{0, "zid"}}) {
			t.Errorf("joins %v", rec.rooms)
		}
	})
	t.Run("the ask found it already waiting", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, "/join zed")
		feed(m, serverMsg{0, client.NotJoined{Waiting: true, NotSent: client.AlreadyAsked}})
		if !m.servers[0].joins[0].begun || len(rec.rooms) != 0 {
			t.Errorf("waits %v, joins %v", m.servers[0].joins, rec.rooms)
		}
	})
}

// C3, C10 (B5): a frame without rooms or a sign-out while the listing
// waits is B3's gate, from the cause the NotJoined event carries: the
// session sends it before the ServerChanged or StateChanged that says so
// (applyServer, Run's sign-out), so the shell's own state is one event
// behind (found by the M3.1d3 code and spec reviews). A valid ID is not
// queued.
func TestJoinGatesAgain(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Lost: client.LostNoRooms}})
	srvFrame(m, 0, "Example Chat", "history")
	if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join zed")

	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Lost: client.LostSignedOut}})
	if noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join zed")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if len(rec.rooms) != 0 || len(m.servers[0].joins) != 0 {
		t.Errorf("waits %v", m.servers[0].joins)
	}
}

// B5: a listing wait that another account ended (a user notification on
// a live connection) queues no join, a valid ID included: the line was
// typed as the account before, as /leave refuses (found by the second
// M3.1d3 code review). It says the reason a lost wait gives until the
// user gives this case its own text.
func TestJoinLostToAnotherAccount(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Lost: client.LostAccount}})
	want := "could not look up #zed on Example Chat: you are signed in as another account now"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q (%v), want %q", noteText(m), m.notice.st, want)
	}
	joinKept(t, m, rec, "/join zed")
	if len(m.servers[0].joins) != 0 {
		t.Errorf("waits %v", m.servers[0].joins)
	}
}

// B5, B3 step 4: a line whose ask is not begun when the session signs out
// (entered between the session's end and its StateChanged) ends there with
// step 4's text, and the next /join asks again: no wait outlives its
// session, nor the listing it kept (found by the M3.1d3 spec review).
func TestJoinSignedOutEndsWaits(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("bar %q", noteText(m))
	}
	if len(rec.rooms) != 0 {
		t.Errorf("joins %v", rec.rooms)
	}
	s := &m.servers[0]
	if len(s.joins) != 0 || len(s.nj.Rooms) != 0 {
		t.Errorf("waits %v, listing %v", s.joins, s.nj.Rooms)
	}
	// A new session: the next line asks again.
	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	m.connect(0, Server{Session: m.servers[0].session})
	if len(m.servers[0].joins) != 0 || len(m.servers[0].nj.Rooms) != 0 {
		t.Errorf("connect: waits %v, listing %v", m.servers[0].joins, m.servers[0].nj.Rooms)
	}
	joinLineRun(m, "/join zed")
	if len(rec.asks) != 2 {
		t.Errorf("asks %v", rec.asks)
	}
}

// B5, B6: Enter again on a line that waits (it stays in the input) waits
// with it: one join, one history entry (found by the M3.1d3 reviews).
func TestJoinSameLineWaitsOnce(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	keys(m, "enter")
	if len(m.servers[0].joins) != 1 || len(rec.asks) != 1 {
		t.Fatalf("waits %v, asks %v", m.servers[0].joins, rec.asks)
	}
	if want := "looking for #zed" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zid"}}) {
		t.Errorf("joins %v", rec.rooms)
	}
	if h := m.historyHere(); !slices.Equal(h, []string{"/join zed"}) {
		t.Errorf("history %q", h)
	}
}

// C11 (B6): a draft edited while the listing waits is left as it is, and
// the line goes to its room's history; so does a line whose room is no
// longer in view, and the draft parked in its room clears.
func TestJoinWhileWaiting(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	keys(m, typed(" and more")...)
	feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zid"}}) || string(m.draft) != "/join zed and more" {
		t.Errorf("joins %v, draft %q", rec.rooms, string(m.draft))
	}
	if h := m.historyHere(); !slices.Equal(h, []string{"/join zed"}) {
		t.Errorf("history %q", h)
	}

	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	// Moved to #ops, where something else is being typed.
	m.goTo(roomRef{0, "ops"})
	m.swapDraft()
	keys(m, typed("other")...)
	if d := m.drafts[roomRef{0, "general"}]; string(d.text.draft) != "/join zed" {
		t.Fatalf("parked draft %q", string(d.text.draft))
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zid"}}) || string(m.draft) != "other" || m.cur != (roomRef{0, "ops"}) {
		t.Errorf("joins %v, draft %q, view %v", rec.rooms, string(m.draft), m.cur)
	}
	if _, ok := m.drafts[roomRef{0, "general"}]; ok {
		t.Errorf("the parked draft stays: %q", string(m.drafts[roomRef{0, "general"}].text.draft))
	}
	k, _ := m.histKeyOf(roomRef{0, "general"})
	if h := m.history.list(k); !slices.Equal(h, []string{"/join zed"}) {
		t.Errorf("history of #general %q", h)
	}
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("history of #ops %q", h)
	}
	// A parked draft that was edited stays.
	m, _, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	keys(m, typed("!")...)
	m.goTo(roomRef{0, "ops"})
	m.swapDraft()
	feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
	if d := m.drafts[roomRef{0, "general"}]; string(d.text.draft) != "/join zed!" {
		t.Errorf("an edited parked draft: %q", string(d.text.draft))
	}
}

// C13 (B8): the end says `joined #ops` dim, or the server's error as a
// warning, ErrNoRooms too; each goes after 10 s or at the next key. M3.1d4
// (B10, C12): when the follow ended first (here by an edit of the draft)
// the view stays; with it lasting the room opens and nothing is said
// (TestJoinFollowOpens).
func TestJoinEnd(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
	keys(m, "x", "backspace") // an edit ends the follow (B2)
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), joinEnd(401, "lab", nil), outboxOf())
	if noteText(m) != "joined #Lab" || m.notice.st != stFaint {
		t.Errorf("bar %q (%v)", noteText(m), m.notice.st)
	}
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("the view moved to %v", m.cur)
	}
	if len(m.servers[0].cmds) != 0 {
		t.Errorf("notes left: %v", m.servers[0].cmds)
	}
	feed(m, noticeTick{m.notice.at})
	if m.notice != nil {
		t.Errorf("the notice stays after its 10 s: %q", noteText(m))
	}
	for _, err := range []*proto.Error{nil, {Code: proto.CodeDenied, Message: "You are banned"}} {
		m, _, _ := joinShell(Options{}, 100, 30)
		joinLineRun(m, "/join lab")
		feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), joinEnd(401, "lab", err), outboxOf())
		keys(m, "right")
		if m.notice != nil {
			t.Errorf("err %v: the notice stays after a key: %q", err, noteText(m))
		}
	}
	m, _, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), joinEnd(401, "lab", &proto.Error{Code: proto.CodeDenied, Message: "You are banned"}), outboxOf())
	if got := refusals(m); !slices.Equal(got, []string{"not joined: #Lab||Example Chat: You are banned"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	m, _, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), joinEnd(401, "lab", &proto.Error{Message: client.ErrNoRooms}), outboxOf())
	if want := "could not join #Lab: " + client.ErrNoRooms; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}

// C14 (B9): a join that fails as any entry fails says so with the line's
// name, and the entry leaves the outbox; one written before a reconnect
// whose frame lacks rooms says it may have joined already.
func TestJoinFailed(t *testing.T) {
	m, s, _ := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	e := joinEntry(401, "lab", client.Failed)
	e.Failure = &client.Failure{Cause: client.RateLimited}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), outboxOf(e))
	if got := refusals(m); !slices.Equal(got, []string{"not joined: #Lab||rate limited three times in a row"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	if !slices.Equal(s.discards, []uint64{401}) || len(m.servers[0].outbox) != 0 {
		t.Errorf("discards %v, outbox %v", s.discards, m.servers[0].outbox)
	}
	if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
		t.Errorf("still counts: %q", bar)
	}

	m, s, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	e = joinEntry(401, "lab", client.Failed)
	e.Written, e.MayBePosted = time.Now(), true
	e.Failure = &client.Failure{Cause: client.NoRoomsCapability}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)), outboxOf(e))
	want := "/join #Lab failed: this server has no rooms now; it may have joined already; it is in the input history"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	if !slices.Equal(s.discards, []uint64{401}) || len(m.servers[0].outbox) != 0 {
		t.Errorf("discards %v, outbox %v", s.discards, m.servers[0].outbox)
	}
	// An unsaved line (no user_id yet) says so by its words.
	if m.did(e) != "joined" {
		t.Errorf("did %q", m.did(e))
	}
}

// C15, C16 (B10; S-M11): a listing title and a server error of
// hostile.All are drawn sanitized, with a marker, in the texts; a private
// room of the listing is named with its lock, an untitled one with its ID.
func TestJoinHostileName(t *testing.T) {
	title := "x" + hostile.All
	check := func(what, text string) {
		t.Helper()
		if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "\ufffd") {
			t.Errorf("%s: %q", what, text)
		}
	}
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "bad", Title: title, Members: -1}, client.NotJoinedRoom{ID: "bad2", Title: title, Private: true, Members: -1}))
	joinLineRun(m, "/join bad")
	check("joining", noteText(m))
	feed(m, outboxOf(joinEntry(401, "bad", client.Queued)))
	keys(m, "x") // an edit ends the follow: the answer says `joined` (M3.1d4, B10)
	feed(m, joinEnd(401, "bad", nil))
	check("joined", noteText(m))
	joinLineRun(m, "/join bad2")
	if !strings.Contains(noteText(m), m.glyphs().lock) {
		t.Errorf("a private room has no lock: %q", noteText(m))
	}
	feed(m, outboxOf(joinEntry(402, "bad2", client.Queued)), joinEnd(402, "bad2", &proto.Error{Code: proto.CodeDenied, Message: hostile.All}))
	check("error", strings.Join(refusals(m), ""))
	m.refusals = refusalBox{}
	if len(rec.rooms) != 2 {
		t.Errorf("joins %v", rec.rooms)
	}
	// A name typed: the line and the reasons.
	m, _, _ = joinShell(Options{}, 100, 30)
	line := "/join " + hostile.All
	joinLineRun(m, line)
	check("looking for", noteText(m))
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: hostile.All}}})
	check("could not look up", noteText(m))
	joinLineRun(m, line)
	askBegins(m)
	feed(m, listing(0))
	check("no room", noteText(m))
	joinLineRun(m, "/join a b"+hostile.Escapes+" c")
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Err: &proto.Error{Code: proto.CodeDenied, Message: hostile.All}}})
	check("a title as typed", noteText(m))
	// A title with no # and a room with a title of its own.
	m, _, _ = joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "r9", Members: -1}, client.NotJoinedRoom{ID: "h", Title: "#hash", Members: -1}))
	joinLineRun(m, "/join r9")
	if want := "joining #r9" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("untitled: bar %q, want %q", noteText(m), want)
	}
	joinLineRun(m, "/join hash")
	if want := "joining #hash" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("a title with its #: bar %q, want %q (N82)", noteText(m), want)
	}
}

// C17 (B11; N116): /join with rooms sends no command, and //join sends a
// message.
func TestN116_JoinIsLocal(t *testing.T) {
	m, s, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	if len(s.cmds) != 0 || len(rec.rooms) != 1 {
		t.Errorf("commands %q, joins %v", s.cmdTexts(), rec.rooms)
	}
	joinLineRun(m, "//join lab")
	if len(s.cmds) != 0 || !slices.Equal(s.texts(), []string{"/join lab"}) || len(rec.rooms) != 1 {
		t.Errorf("commands %q, posts %q, joins %v", s.cmdTexts(), s.texts(), rec.rooms)
	}
}

// C23 (B12): a session that ended before any sign-in (Closed) counts as
// signed out: /join says step 4's text and asks nothing, and a line that
// waits for the listing when the session closes ends the same way.
func TestJoinClosedIsSignedOut(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed, Brief: "not an Apron server"}})
	joinLineRun(m, "/join zed")
	if noteText(m) != "! Example Chat is not signed in: nothing sent" || len(rec.asks) != 0 {
		t.Errorf("bar %q, asks %v", noteText(m), rec.asks)
	}
	joinKept(t, m, rec, "/join zed")

	m, _, rec = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
	if noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("waiting line: bar %q", noteText(m))
	}
	joinKept(t, m, rec, "/join zed")
	if len(m.servers[0].joins) != 0 {
		t.Errorf("waits %v", m.servers[0].joins)
	}
}

// N153, B14: the listing may be partial without saying so (spec 4.2.1);
// a name it lacks still says `no room #x on <server>`, with More > 0.
func TestN153_PartialListingNoRoom(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join no such")
	askBegins(m)
	feed(m, serverMsg{0, client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "lab", Title: "Lab", Members: -1}}, More: 40}})
	if noteText(m) != "no room #no such on Example Chat; Ctrl+O lists the others" || m.notice.st != stWarn {
		t.Errorf("bar %q (%v)", noteText(m), m.notice.st)
	}
	joinKept(t, m, rec, "/join no such")
}

// fix-join-leave-signed-out, F1: a /join typed while the connection syncs
// (Listing) waits for Live and looks up then: a name that is a valid
// room_id is not queued as typed, a name with spaces does not say `not
// connected`, and a room the room list brings meanwhile is found among the
// joined rooms. The stub's ask answers NotLive outside Live, as the session
// does (notJoinedCmd).
func TestJoinWhileSyncingWaitsForLive(t *testing.T) {
	at := func(st client.State) (*Shell, *joinRec) {
		m, _, rec := joinShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		return m, rec
	}
	syncing := func() (*Shell, *joinRec) { return at(client.Listing) }
	// run enters line; an ask made outside Live gets the session's NotLive.
	run := func(t *testing.T, m *Shell, rec *joinRec, line string) {
		n := len(rec.asks)
		joinLineRun(m, line)
		if len(rec.asks) > n && m.servers[0].state != client.Live {
			t.Errorf("%q: asked while %v", line, m.servers[0].state)
			feed(m, serverMsg{0, client.NotJoined{NotSent: client.NotLive}})
		}
	}
	live := func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Live}}) }

	// The connection is up but not Live yet: each such state waits (the
	// user, 2026-12-20).
	for _, st := range []client.State{client.AwaitServer, client.SigningIn, client.Listing} {
		t.Run(st.String()+": a valid room_id waits and finds the title", func(t *testing.T) {
			m, rec := at(st)
			waitsForLive(t, m, rec, run, live)
		})
	}
	t.Run("a name with spaces waits", func(t *testing.T) {
		m, rec := syncing()
		run(t, m, rec, "/join my room")
		if strings.Contains(noteText(m), "not connected") || len(m.servers[0].joins) != 1 {
			t.Fatalf("bar %q, waits %v", noteText(m), m.servers[0].joins)
		}
		live(m)
		askBegins(m)
		feed(m, listing(0, client.NotJoinedRoom{ID: "r1", Title: "my room", Members: -1}))
		if !slices.Equal(rec.rooms, []roomRef{{0, "r1"}}) {
			t.Errorf("joins %v, want r1", rec.rooms)
		}
	})
	t.Run("a room listed meanwhile is joined already", func(t *testing.T) {
		m, rec := syncing()
		run(t, m, rec, "/join Zed")
		feed(m, roomsPut(0, client.Room{ID: "zed", Title: "Zed"}))
		live(m)
		if len(rec.asks) != 0 || len(rec.rooms) != 0 || noteText(m) != "already in #Zed" {
			t.Errorf("asks %v, joins %v, bar %q", rec.asks, rec.rooms, noteText(m))
		}
	})
}

// waitsForLive is TestJoinWhileSyncingWaitsForLive's first case on m, at a
// state before Live: /join Zed waits, then asks at Live and joins zed-id.
func waitsForLive(t *testing.T, m *Shell, rec *joinRec, run func(*testing.T, *Shell, *joinRec, string), live func(*Shell)) {
	t.Helper()
	run(t, m, rec, "/join Zed")
	if len(rec.rooms) != 0 || len(m.servers[0].joins) != 1 {
		t.Fatalf("joins %v, waits %v", rec.rooms, m.servers[0].joins)
	}
	if want := "looking for #Zed" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	joinKept(t, m, rec, "/join Zed")
	live(m)
	if len(rec.asks) != 1 {
		t.Fatalf("asks at Live %v", rec.asks)
	}
	askBegins(m)
	feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}}) {
		t.Errorf("joins %v, want zed-id", rec.rooms)
	}
}

// fix-join-leave-signed-out, C2-C8, C13: the other cases of a line that
// waits for Live.
func TestJoinWaitsForLiveCases(t *testing.T) {
	at := func(st client.State) (*Shell, *joinRec) {
		m, _, rec := joinShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		return m, rec
	}
	live := func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Live}}) }
	t.Run("C2 before the connection is up the ask goes as today", func(t *testing.T) {
		for _, st := range []client.State{client.Idle, client.Connecting, client.Backoff} {
			m, rec := at(st)
			joinLineRun(m, "/join Qux")
			if len(rec.asks) != 1 {
				t.Fatalf("%v: asks %v", st, rec.asks)
			}
			feed(m, serverMsg{0, client.NotJoined{NotSent: client.NotLive}})
			if !slices.Equal(rec.rooms, []roomRef{{0, "Qux"}}) {
				t.Errorf("%v: joins %v", st, rec.rooms)
			}
			m, _ = at(st)
			joinLineRun(m, "/join my room")
			feed(m, serverMsg{0, client.NotJoined{NotSent: client.NotLive}})
			if want := "could not look up #my room on Example Chat: not connected"; noteText(m) != want {
				t.Errorf("%v: bar %q", st, noteText(m))
			}
		}
	})
	t.Run("C3 N44 order at Live", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join zed")
		feed(m, roomsPut(0, client.Room{ID: "x", Title: "zed"}), listing(0, client.NotJoinedRoom{ID: "zed", Title: "Other", Members: -1}))
		live(m)
		if len(rec.rooms) != 0 || noteText(m) != "already in #zed" {
			t.Errorf("joins %v, bar %q", rec.rooms, noteText(m))
		}
		m, _ = at(client.Listing)
		feed(m, listing(0, client.NotJoinedRoom{ID: "a", Title: "Dup", Members: -1}, client.NotJoinedRoom{ID: "b", Title: "dup", Members: -1}))
		joinLineRun(m, "/join dup")
		live(m)
		if noteText(m) != "#dup matches 2 rooms: use the room_id" {
			t.Errorf("bar %q", noteText(m))
		}
	})
	t.Run("C4 one ask for several lines, Enter again waits once", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join one")
		joinLineRun(m, "/join one")
		joinLineRun(m, "/join two")
		if n := len(m.servers[0].joins); n != 2 {
			t.Fatalf("waits %d", n)
		}
		live(m)
		if len(rec.asks) != 1 || len(m.servers[0].joins) != 2 {
			t.Errorf("asks %v, waits %d", rec.asks, len(m.servers[0].joins))
		}
	})
	t.Run("C5 backoff ends the wait", func(t *testing.T) {
		// Idle and Connecting end it as Backoff does (joinsState).
		for _, st := range []client.State{client.Backoff, client.Idle, client.Connecting} {
			m, rec := at(client.Listing)
			joinLineRun(m, "/join Qux")
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			if !slices.Equal(rec.rooms, []roomRef{{0, "Qux"}}) || len(m.servers[0].joins) != 0 {
				t.Errorf("%v: joins %v", st, rec.rooms)
			}
			m, rec = at(client.Listing)
			joinLineRun(m, "/join my room")
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			want := "could not look up #my room on Example Chat: the connection ended before it answered"
			if noteText(m) != want || len(rec.rooms) != 0 || len(m.servers[0].joins) != 0 {
				t.Errorf("%v: bar %q", st, noteText(m))
			}
		}
	})
	t.Run("one room listed during the wait is queued at Live with no ask", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join Zed")
		feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
		if len(rec.rooms) != 0 || len(m.servers[0].joins) != 1 {
			t.Fatalf("before Live: joins %v, waits %v", rec.rooms, m.servers[0].joins)
		}
		live(m)
		if len(rec.asks) != 0 || !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}}) || len(m.servers[0].joins) != 0 {
			t.Errorf("asks %v, joins %v, waits %v", rec.asks, rec.rooms, m.servers[0].joins)
		}
	})
	t.Run("Live while an earlier ask waits asks no second time", func(t *testing.T) {
		m, rec := at(client.Listing)
		askBegins(m)
		joinLineRun(m, "/join Zed")
		live(m)
		if w := m.servers[0].joins; len(rec.asks) != 0 || len(w) != 1 || !w[0].begun || w[0].forLive {
			t.Fatalf("asks %v, waits %+v", rec.asks, w)
		}
		feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
		if !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}}) || len(m.servers[0].joins) != 0 {
			t.Errorf("joins %v, waits %v", rec.rooms, m.servers[0].joins)
		}
	})
	t.Run("a frame without rooms during the wait ends it as an ask's end does", func(t *testing.T) {
		// DESIGN 8.7: the gates are checked again after a wait (joinEnded).
		for _, st := range []client.State{client.Backoff, client.Live} {
			m, rec := at(client.AwaitServer)
			joinLineRun(m, "/join Qux")
			srvFrame(m, 0, "Example Chat", "history")
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			if noteText(m) != "Example Chat has no rooms" || len(rec.rooms) != 0 || len(rec.asks) != 0 || len(m.servers[0].joins) != 0 {
				t.Errorf("%v: bar %q, joins %v, asks %v, waits %v", st, noteText(m), rec.rooms, rec.asks, m.servers[0].joins)
			}
		}
	})
	t.Run("C6 sign-out and Closed end it", func(t *testing.T) {
		for _, st := range []client.State{client.SignedOut, client.Closed} {
			m, rec := at(client.Listing)
			joinLineRun(m, "/join Qux")
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			if noteText(m) != "! Example Chat is not signed in: nothing sent" || len(rec.rooms) != 0 || len(m.servers[0].joins) != 0 {
				t.Errorf("%v: bar %q", st, noteText(m))
			}
		}
	})
	t.Run("C6 a new session drops it", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join Qux")
		m.connect(0, Server{Session: m.servers[0].session})
		if len(m.servers[0].joins) != 0 || strings.Contains(noteText(m), "Qux") || strings.Contains(noteText(m), "not signed in") {
			t.Fatalf("connect: waits %v, bar %q", m.servers[0].joins, noteText(m))
		}
		feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
		live(m)
		if len(rec.asks) != 0 || len(rec.rooms) != 0 {
			t.Errorf("asks %v, joins %v", rec.asks, rec.rooms)
		}
	})
	t.Run("an earlier ask's events leave it waiting", func(t *testing.T) {
		// A relist takes Live back to Listing with an ask in flight: its
		// Waiting and its answer are not this line's, which asked nothing.
		m, rec := at(client.Listing)
		joinLineRun(m, "/join Zed")
		askBegins(m)
		if w := m.servers[0].joins; len(w) != 1 || w[0].begun {
			t.Fatalf("Waiting marks the line begun: %+v", w)
		}
		feed(m, listing(0, client.NotJoinedRoom{ID: "other", Title: "Other", Members: -1}))
		if len(m.servers[0].joins) != 1 || len(rec.rooms) != 0 {
			t.Fatalf("an earlier answer ended the line: waits %v, joins %v, bar %q", m.servers[0].joins, rec.rooms, noteText(m))
		}
		live(m)
		if len(rec.asks) != 1 {
			t.Fatalf("asks at Live %v", rec.asks)
		}
		askBegins(m)
		feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
		if !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}}) {
			t.Errorf("joins %v, want zed-id", rec.rooms)
		}
	})
	t.Run("C7 a user notification as another account queues nothing", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join Qux")
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "ada"}})
		want := "could not look up #Qux on Example Chat: you are signed in as another account now"
		if noteText(m) != want || len(m.servers[0].joins) != 0 {
			t.Errorf("bar %q, waits %v", noteText(m), m.servers[0].joins)
		}
		live(m)
		if len(rec.asks) != 0 || len(rec.rooms) != 0 {
			t.Errorf("asks %v, joins %v", rec.asks, rec.rooms)
		}
		// N70: the same account under a new user_id keeps the wait.
		m, rec = at(client.Listing)
		joinLineRun(m, "/join Qux")
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada", SameAccount: true}})
		if len(m.servers[0].joins) != 1 {
			t.Fatalf("same account: waits %v, bar %q", m.servers[0].joins, noteText(m))
		}
		live(m)
		if len(rec.asks) != 1 {
			t.Errorf("same account: asks at Live %v", rec.asks)
		}
	})
	t.Run("C7 another account queues nothing", func(t *testing.T) {
		m, rec := at(client.Listing)
		m.servers[0].youID = "ada"
		joinLineRun(m, "/join Qux")
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob"}, Previous: "ada"}})
		want := "could not look up #Qux on Example Chat: you are signed in as another account now"
		if noteText(m) != want || len(rec.rooms) != 0 || len(m.servers[0].joins) != 0 {
			t.Errorf("bar %q, joins %v", noteText(m), rec.rooms)
		}
	})
	t.Run("C8 the follow opens the room after the wait", func(t *testing.T) {
		m, rec := at(client.Listing)
		joinLineRun(m, "/join Zed")
		if m.jf == nil {
			t.Fatal("no follow at Enter")
		}
		live(m)
		askBegins(m)
		feed(m, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
		if len(rec.rooms) != 1 {
			t.Fatalf("joins %v", rec.rooms)
		}
		feed(m, outboxOf(joinEntry(401, "zed-id", client.Queued)), roomsPut(0, client.Room{ID: "zed-id", Title: "Zed"}), joinEnd(401, "zed-id", nil), outboxOf())
		if m.cur != (roomRef{0, "zed-id"}) {
			t.Errorf("view %v after the wait for Live, want zed-id; follow %+v", m.cur, m.jf)
		}
		m2, _ := at(client.Listing)
		joinLineRun(m2, "/join Zed")
		keys(m2, typed(" x")...)
		if m2.jf != nil {
			t.Errorf("an edit during the wait leaves the follow")
		}
	})
	t.Run("C13 a hostile name is sanitized", func(t *testing.T) {
		name := "my " + hostile.All
		typed := typedName(name).String()
		check := func(what, text, want string) {
			t.Helper()
			if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "\ufffd") || text != want {
				t.Errorf("%s: bar %q, want %q", what, text, want)
			}
		}
		m, _ := at(client.Listing)
		joinLineRun(m, "/join "+name)
		check("looking for", noteText(m), "looking for "+typed+m.glyphs().ell)
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		check("F3", noteText(m), "could not look up "+typed+" on Example Chat: the connection ended before it answered")
		// F4: another account.
		m, _ = at(client.Listing)
		joinLineRun(m, "/join "+name)
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "ada"}})
		check("F4", noteText(m), "could not look up "+typed+" on Example Chat: you are signed in as another account now")
		// At Live: the lookup asks, and its answer lacks the room.
		m, _ = at(client.Listing)
		joinLineRun(m, "/join "+name)
		live(m)
		check("at Live", noteText(m), "looking for "+typed+m.glyphs().ell)
		askBegins(m)
		feed(m, listing(0))
		check("no room", noteText(m), "no room "+typed+" on Example Chat; Ctrl+O lists the others")
	})
}

// beforeLive is a joinShell in state st whose server has listed the rooms
// before: a name typed now meets them, not yet the joined rooms of this
// connection's room list.
func beforeLive(t *testing.T, st client.State, lists ...serverMsg) (*Shell, *joinRec) {
	t.Helper()
	m, _, rec := joinShell(Options{}, 100, 30)
	for _, l := range lists {
		feed(m, l)
	}
	feed(m, serverMsg{0, client.StateChanged{State: st}})
	return m, rec
}

// waitsBeforeLive runs line, which must wait for Live: nothing joined,
// asked or cleared.
func waitsBeforeLive(t *testing.T, m *Shell, rec *joinRec, name string) {
	t.Helper()
	joinLineRun(m, "/join "+name)
	joinKept(t, m, rec, "/join "+name)
	if len(rec.asks) != 0 || len(m.servers[0].joins) != 1 {
		t.Fatalf("asks %v, waits %v", rec.asks, m.servers[0].joins)
	}
	if want := "looking for #" + name + m.glyphs().ell; noteText(m) != want {
		t.Fatalf("bar %q, want %q", noteText(m), want)
	}
}

// fix-join-before-live-listing, F1, F2 (N44): while the connection is up
// but not live, a room the last listing or an earlier one has is not joined
// at once: a joined room of the name, which the room list may still bring,
// comes first.
func TestN44_JoinBeforeLiveWaitsForTheRoomList(t *testing.T) {
	zed := client.NotJoinedRoom{ID: "zed", Title: "Other", Members: -1}
	for _, src := range []struct {
		name  string
		lists []serverMsg
	}{
		{"in the last listing", []serverMsg{listing(0, zed)}},
		{"known from an earlier listing", []serverMsg{listing(0, zed), listing(0)}},
	} {
		for _, st := range []client.State{client.AwaitServer, client.SigningIn, client.Listing} {
			t.Run(src.name+", "+st.String(), func(t *testing.T) {
				m, rec := beforeLive(t, st, src.lists...)
				waitsBeforeLive(t, m, rec, "zed")
				feed(m, roomsPut(0, client.Room{ID: "x", Title: "zed"}), serverMsg{0, client.StateChanged{State: client.Live}})
				if len(rec.rooms) != 0 || len(rec.asks) != 0 || noteText(m) != "already in #zed" || len(m.servers[0].joins) != 0 {
					t.Errorf("a joined room zed: joins %v, asks %v, bar %q", rec.rooms, rec.asks, noteText(m))
				}

				m, rec = beforeLive(t, st, src.lists...)
				waitsBeforeLive(t, m, rec, "zed")
				feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
				if !slices.Equal(rec.rooms, []roomRef{{0, "zed"}}) || len(rec.asks) != 0 || len(m.servers[0].joins) != 0 {
					t.Errorf("no joined room zed: joins %v, asks %v, bar %q", rec.rooms, rec.asks, noteText(m))
				}
			})
		}
	}
}

// fix-join-before-live-listing, F3: a connection that ends while the line
// waits leaves the room the listing has for the name, which is joined by
// its ID, not by the name as typed.
func TestJoinBeforeLiveDropUsesTheListing(t *testing.T) {
	for _, st := range []client.State{client.Backoff, client.Idle, client.Connecting} {
		m, rec := beforeLive(t, client.Listing, listing(0, client.NotJoinedRoom{ID: "zed-id", Title: "Zed", Members: -1}))
		waitsBeforeLive(t, m, rec, "Zed")
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		if !slices.Equal(rec.rooms, []roomRef{{0, "zed-id"}}) || len(m.servers[0].joins) != 0 {
			t.Errorf("%v: joins %v, waits %v, bar %q", st, rec.rooms, m.servers[0].joins, noteText(m))
		}
	}
}

// fix-join-before-live-listing, F1 (N44): a joined room's name acts at once
// before Live, also when a listed or known room has that ID; two joined
// matches warn. Offline, the listing is still used at once.
func TestJoinBeforeLiveJoinedRoomActsAtOnce(t *testing.T) {
	zed := client.NotJoinedRoom{ID: "zed", Title: "Other", Members: -1}
	for _, lists := range [][]serverMsg{{listing(0, zed)}, {listing(0, zed), listing(0)}} {
		for _, st := range []client.State{client.AwaitServer, client.SigningIn, client.Listing} {
			m, rec := beforeLive(t, st, lists...)
			feed(m, roomsPut(0, client.Room{ID: "x", Title: "zed"}))
			joinLineRun(m, "/join zed")
			if m.cur != (roomRef{0, "x"}) || noteText(m) != "already in #zed" || len(rec.rooms)+len(rec.asks)+len(m.servers[0].joins) != 0 {
				t.Errorf("%v: view %v, bar %q, joins %v", st, m.cur, noteText(m), rec.rooms)
			}
			feed(m, roomsPut(0, client.Room{ID: "y", Title: "Zed"}))
			joinLineRun(m, "/join zed")
			if noteText(m) != "#zed matches 2 rooms: use the room_id" || len(rec.rooms)+len(rec.asks)+len(m.servers[0].joins) != 0 {
				t.Errorf("%v, two: bar %q, waits %v", st, noteText(m), m.servers[0].joins)
			}
		}
	}
	for _, st := range []client.State{client.Backoff, client.Idle, client.Connecting} {
		m, rec := beforeLive(t, st, listing(0, zed))
		joinLineRun(m, "/join zed")
		if !slices.Equal(rec.rooms, []roomRef{{0, "zed"}}) || len(m.servers[0].joins) != 0 {
			t.Errorf("%v: joins %v, bar %q", st, rec.rooms, noteText(m))
		}
	}
}

// fix-join-before-live-listing, F2 (N44): at Live two listed matches of a
// waiting line warn and join nothing, and lines settle in the order typed.
// The follow of a line that waited opens its room, unless an edit ended it.
func TestJoinBeforeLiveAtLive(t *testing.T) {
	lists := listing(0, nj("a", "Dup"), nj("b", "dup"), nj("r1", "One"), nj("r2", "Two"))
	live := serverMsg{0, client.StateChanged{State: client.Live}}
	m, rec := beforeLive(t, client.Listing, lists)
	waitsBeforeLive(t, m, rec, "dup")
	feed(m, live)
	if len(rec.rooms)+len(rec.asks)+len(m.servers[0].joins) != 0 || noteText(m) != "#dup matches 2 rooms: use the room_id" {
		t.Errorf("joins %v, asks %v, bar %q", rec.rooms, rec.asks, noteText(m))
	}

	m, rec = beforeLive(t, client.Listing, lists)
	joinLineRun(m, "/join two")
	joinLineRun(m, "/join one")
	if len(rec.rooms) != 0 || len(m.servers[0].joins) != 2 {
		t.Fatalf("before Live: joins %v, waits %v", rec.rooms, m.servers[0].joins)
	}
	feed(m, live)
	if !slices.Equal(rec.rooms, []roomRef{{0, "r2"}, {0, "r1"}}) || len(rec.asks) != 0 {
		t.Errorf("order: joins %v", rec.rooms)
	}

	// A warning stays in the bar past a later line that joins, and past one
	// that asks.
	for _, tc := range []struct {
		later string
		joins []roomRef
		asks  int
	}{{"one", []roomRef{{0, "r1"}}, 0}, {"nope", nil, 1}} {
		m, rec = beforeLive(t, client.Listing, lists)
		joinLineRun(m, "/join dup")
		joinLineRun(m, "/join "+tc.later)
		feed(m, live)
		if !slices.Equal(rec.rooms, tc.joins) || len(rec.asks) != tc.asks || noteText(m) != "#dup matches 2 rooms: use the room_id" {
			t.Errorf("dup, then %s: joins %v, asks %v, bar %q", tc.later, rec.rooms, rec.asks, noteText(m))
		}
	}

	m, rec = beforeLive(t, client.Listing, lists)
	waitsBeforeLive(t, m, rec, "one")
	feed(m, live)
	feed(m, outboxOf(joinEntry(401, "r1", client.Queued)), roomsPut(0, client.Room{ID: "r1", Title: "One"}), joinEnd(401, "r1", nil), outboxOf())
	if m.cur != (roomRef{0, "r1"}) {
		t.Errorf("view %v, want r1; follow %+v", m.cur, m.jf)
	}

	m, rec = beforeLive(t, client.Listing, lists)
	waitsBeforeLive(t, m, rec, "one")
	keys(m, typed(" x")...)
	if m.jf != nil {
		t.Errorf("an edit during the wait leaves the follow")
	}
	// Its room is still joined at Live, and does not open.
	was := m.cur
	feed(m, live)
	if !slices.Equal(rec.rooms, []roomRef{{0, "r1"}}) {
		t.Errorf("after an edit: joins %v", rec.rooms)
	}
	feed(m, outboxOf(joinEntry(401, "r1", client.Queued)), roomsPut(0, client.Room{ID: "r1", Title: "One"}), joinEnd(401, "r1", nil), outboxOf())
	if m.cur != was || noteText(m) != "joined #One" {
		t.Errorf("after an edit: view %v, want %v, bar %q", m.cur, was, noteText(m))
	}
}

// fix-join-before-live-listing, F3 (N44): at a drop the name is looked up in
// what is kept, a known room by its ID first, a room joined meanwhile
// before both; the view moves only while the line's follow lasts.
func TestJoinBeforeLiveDropLooksUp(t *testing.T) {
	drop := serverMsg{0, client.StateChanged{State: client.Backoff}}
	m, rec := beforeLive(t, client.Listing, listing(0, nj("r9", "Rel")), listing(0, nj("evil", "r9")))
	waitsBeforeLive(t, m, rec, "r9")
	feed(m, drop)
	if !slices.Equal(rec.rooms, []roomRef{{0, "r9"}}) || noteText(m) != "joining #Rel"+m.glyphs().ell {
		t.Errorf("known: joins %v, bar %q", rec.rooms, noteText(m))
	}

	m, rec = beforeLive(t, client.Listing, listing(0, nj("a", "Dup"), nj("b", "dup")))
	waitsBeforeLive(t, m, rec, "dup")
	feed(m, drop)
	if len(rec.rooms)+len(m.servers[0].joins) != 0 || noteText(m) != "#dup matches 2 rooms: use the room_id" {
		t.Errorf("two: joins %v, bar %q", rec.rooms, noteText(m))
	}

	for _, edit := range []bool{false, true} {
		m, rec = beforeLive(t, client.Listing, listing(0, nj("zed", "Other")))
		was := m.cur
		waitsBeforeLive(t, m, rec, "zed")
		if edit {
			keys(m, typed(" x")...)
		}
		feed(m, roomsPut(0, client.Room{ID: "x", Title: "zed"}), drop)
		want := roomRef{0, "x"}
		if edit {
			want = was
		}
		if m.cur != want || noteText(m) != "already in #zed" || len(rec.rooms)+len(m.servers[0].joins) != 0 {
			t.Errorf("edit %v: view %v, bar %q, joins %v", edit, m.cur, noteText(m), rec.rooms)
		}
	}

	// Several lines settle in the order typed, also past one nothing has.
	for _, tc := range []struct {
		names []string
		joins []roomRef
		bar   string
	}{
		{[]string{"two", "one"}, []roomRef{{0, "r2"}, {0, "r1"}}, "joining #One…"},
		{[]string{"two", "nope", "one"}, []roomRef{{0, "r2"}, {0, "nope"}, {0, "r1"}}, "joining #One…"},
		// A warning stays in the bar past a later line's text.
		{[]string{"two", "no such", "one"}, []roomRef{{0, "r2"}, {0, "r1"}}, "could not look up #no such on Example Chat: the connection ended before it answered"},
		{[]string{"one", "no such"}, []roomRef{{0, "r1"}}, "could not look up #no such on Example Chat: the connection ended before it answered"},
	} {
		m, rec = beforeLive(t, client.Listing, listing(0, nj("r1", "One"), nj("r2", "Two")))
		for _, name := range tc.names {
			joinLineRun(m, "/join "+name)
		}
		if len(rec.rooms) != 0 || len(m.servers[0].joins) != len(tc.names) {
			t.Fatalf("%q before the drop: joins %v, waits %v", tc.names, rec.rooms, m.servers[0].joins)
		}
		feed(m, drop)
		if !slices.Equal(rec.rooms, tc.joins) || len(m.servers[0].joins) != 0 || noteText(m) != tc.bar {
			t.Errorf("%q: joins %v, waits %v, bar %q", tc.names, rec.rooms, m.servers[0].joins, noteText(m))
		}
	}
}

// fix-join-before-live-listing, F1, F3: what ends a waiting line queues
// nothing, though the listing has its name: a frame without rooms then a
// drop, a sign-out, a Closed session, another account and a new session.
func TestJoinBeforeLiveEndsQueueNothing(t *testing.T) {
	state := func(st client.State) tea.Msg { return serverMsg{0, client.StateChanged{State: st}} }
	changed := "could not look up #zed on Example Chat: you are signed in as another account now"
	signedOut := "! Example Chat is not signed in: nothing sent"
	for _, tc := range []struct {
		name string
		end  func(*Shell)
		bar  string
	}{
		{"no rooms then a drop", func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "history")
			feed(m, state(client.Backoff))
		}, "Example Chat has no rooms"},
		{"signed out", func(m *Shell) { feed(m, state(client.SignedOut)) }, signedOut},
		{"closed", func(m *Shell) { feed(m, state(client.Closed)) }, signedOut},
		{"another account told", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "lars"}})
		}, changed},
		{"another account signed in", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob"}, Previous: "lars"}})
		}, changed},
		{"a new session", func(m *Shell) { m.connect(0, Server{Session: m.servers[0].session}) }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rec := beforeLive(t, client.Listing, listing(0, nj("zed", "Other")))
			waitsBeforeLive(t, m, rec, "zed")
			tc.end(m)
			if len(rec.rooms) != 0 || len(m.servers[0].joins) != 0 {
				t.Errorf("joins %v, waits %v", rec.rooms, m.servers[0].joins)
			}
			if tc.bar != "" && noteText(m) != tc.bar {
				t.Errorf("bar %q, want %q", noteText(m), tc.bar)
			}
			feed(m, state(client.Live))
			if len(rec.rooms) != 0 {
				t.Errorf("at Live: joins %v", rec.rooms)
			}
		})
	}
}

// fix-join-before-live-listing, F4: quitting while a line waits for Live
// asks nothing, though the listing has its name.
func TestJoinBeforeLiveQuitAsksNothing(t *testing.T) {
	m, rec := beforeLive(t, client.Listing, listing(0, nj("zed", "Other")))
	waitsBeforeLive(t, m, rec, "zed")
	if cmd := keys(m, "ctrl+c"); !quits(cmd) || m.confirm != nil || len(rec.rooms) != 0 {
		t.Errorf("quit %v, question %v, joins %v", quits(cmd), m.confirm, rec.rooms)
	}
}

// fix-join-before-live-listing, F2, F3: a listed room's hostile title is
// sanitized in the bar, settled at Live and at a drop.
func TestJoinBeforeLiveHostileTitle(t *testing.T) {
	title := "my " + hostile.All
	for _, st := range []client.State{client.Live, client.Backoff} {
		m, rec := beforeLive(t, client.Listing, listing(0, nj("h1", title)))
		waitsBeforeLive(t, m, rec, "h1")
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		text := noteText(m)
		want := "joining " + m.listedName(nj("h1", title)).String() + m.glyphs().ell
		if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "\ufffd") || text != want {
			t.Errorf("%v: bar %q, want %q", st, text, want)
		}
	}
}
