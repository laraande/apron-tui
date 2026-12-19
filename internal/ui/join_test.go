package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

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
}

// joinShell is outShell with JoinRoom and AskNotJoined recorded: server 0
// has rooms, history and commands, the room in view is #general, and its
// last listing has one room, Lab (id lab).
func joinShell(o Options, w, h int) (*Shell, *outbox, *joinRec) {
	m, s := outShell(o, w, h)
	rec := &joinRec{}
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
		m, _, rec := joinShell(Options{}, 100, 30)
		joinLineRun(m, line)
		if noteText(m) != "/join takes a room name" || m.notice.st != stWarn {
			t.Errorf("%q: bar %q", line, noteText(m))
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
		if d := m.drafts[roomRef{0, "general"}]; len(d.text) != 0 {
			t.Errorf("%q: draft left in #general: %q", tc.line, string(d.text))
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
	if noteText(m) != "no room #no such on Example Chat; Ctrl+K lists rooms to join" || m.notice.st != stWarn {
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
	if d := m.drafts[roomRef{0, "general"}]; string(d.text) != "/join zed" {
		t.Fatalf("parked draft %q", string(d.text))
	}
	feed(m, listing(0, client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}))
	if !slices.Equal(rec.rooms, []roomRef{{0, "zid"}}) || string(m.draft) != "other" || m.cur != (roomRef{0, "ops"}) {
		t.Errorf("joins %v, draft %q, view %v", rec.rooms, string(m.draft), m.cur)
	}
	if _, ok := m.drafts[roomRef{0, "general"}]; ok {
		t.Errorf("the parked draft stays: %q", string(m.drafts[roomRef{0, "general"}].text))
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
	if d := m.drafts[roomRef{0, "general"}]; string(d.text) != "/join zed!" {
		t.Errorf("an edited parked draft: %q", string(d.text))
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
	if noteText(m) != "could not join #Lab: You are banned" || m.notice.st != stWarn {
		t.Errorf("bar %q (%v)", noteText(m), m.notice.st)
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
	want := "/join #Lab failed: rate limited three times in a row; it is in the input history"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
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
	want = "/join #Lab failed: this server has no rooms now; it may have joined already; it is in the input history"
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
	check("error", noteText(m))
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
	if noteText(m) != "no room #no such on Example Chat; Ctrl+K lists rooms to join" || m.notice.st != stWarn {
		t.Errorf("bar %q (%v)", noteText(m), m.notice.st)
	}
	joinKept(t, m, rec, "/join no such")
}
