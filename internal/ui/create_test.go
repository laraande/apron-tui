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

// /create and /create-private (slice M3.2a2; brief docs/briefs/M3.2a2.md;
// docs/DESIGN.md §8.15 and §8.7).

// createRec is what the shell asked of its sessions' CreateRoom.
type createRec struct{ rooms []client.NewRoom }

// createShell is outShell with CreateRoom recorded: server 0 has rooms,
// history and commands, and the room in view is #general. A create gets
// key 500+n.
func createShell(o Options, w, h int) (*Shell, *outbox, *createRec) {
	m, s := outShell(o, w, h)
	rec := &createRec{}
	m.createRoom = func(i int, n client.NewRoom) (uint64, error) {
		rec.rooms = append(rec.rooms, n)
		return uint64(500 + len(rec.rooms)), nil
	}
	return m, s, rec
}

// createEntry is a create's outbox entry.
func createEntry(key uint64, title string, private bool, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodRoomSet, Create: true, Private: private, Fields: client.RoomFields{Title: &title}, State: st}
}

// createEnd is the end of a create of server 0.
func createEnd(key uint64, room string, err *proto.Error) serverMsg {
	return serverMsg{0, client.OutboxChanged{RoomSets: []client.RoomSetDone{{Key: key, Create: true, Room: room, Err: err}}}}
}

var vaultRoom = client.Room{ID: "vault", Title: "vault"}

// queued types line and lists its entry (key 501) in the outbox.
func createQueued(t *testing.T, line string, private bool) (*Shell, *outbox, *createRec) {
	t.Helper()
	m, s, rec := createShell(Options{}, 100, 30)
	joinLineRun(m, line)
	if len(rec.rooms) != 1 || m.jf == nil || !m.jf.keyed || !m.jf.create {
		t.Fatalf("creates %v, follow %+v", rec.rooms, m.jf)
	}
	feed(m, outboxOf(createEntry(501, "vault", private, client.Queued)))
	return m, s, rec
}

// openedVault asserts the view is on vault with no text and no follow.
func openedVault(t *testing.T, m *Shell) {
	t.Helper()
	if m.cur != (roomRef{0, "vault"}) || m.notice != nil || m.jf != nil || len(m.servers[0].cmds) != 0 {
		t.Errorf("view %v, bar %q, follow %+v, notes %v", m.cur, noteText(m), m.jf, m.servers[0].cmds)
	}
}

// C1 (B1): the title is the rest of the line, one # dropped; the second
// command sends private; a thread in view makes no thread; the line is
// saved and the draft cleared.
func TestCreateLineQueues(t *testing.T) {
	for _, tc := range []struct {
		line    string
		title   string
		private bool
	}{
		{"/create ops", "ops", false},
		{"/create #ops", "ops", false},
		{"/create   ##ops  lab  ", "#ops  lab", false},
		{"/create-private ops", "ops", true},
		{"/create-private  # ops", "ops", true},
	} {
		m, _, rec := createShell(Options{}, 100, 30)
		m.cur = roomRef{0, "deploy"} // a thread in view
		m.swapDraft()
		joinLineRun(m, tc.line)
		if len(rec.rooms) != 1 || len(m.draft) != 0 {
			t.Fatalf("%q: creates %+v, draft %q", tc.line, rec.rooms, string(m.draft))
		}
		n := rec.rooms[0]
		if n.Title == nil || *n.Title != tc.title || n.Private != tc.private || n.Parent != "" || n.Description != nil {
			t.Errorf("%q: %+v", tc.line, n)
		}
		if h := m.historyHere(); len(h) != 1 || h[0] != strings.TrimSpace(tc.line) {
			t.Errorf("%q: history %q", tc.line, h)
		}
	}
}

// C2 (B2): the gates, first match wins.
func TestCreateGates(t *testing.T) {
	kept := func(t *testing.T, m *Shell, rec *createRec, draft string) {
		t.Helper()
		if len(rec.rooms) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 {
			t.Errorf("creates %v, draft %q, history %q", rec.rooms, string(m.draft), m.historyHere())
		}
	}
	t.Run("lacks rooms, with commands: a command", func(t *testing.T) {
		for _, line := range []string{"/create  ops", "/create-private ops"} {
			m, s, rec := createShell(Options{}, 100, 30)
			srvFrame(m, 0, "Example Chat", "history", "command")
			joinLineRun(m, line)
			if len(rec.rooms) != 0 || !slices.Equal(s.cmdTexts(), []string{line}) || len(m.draft) != 0 {
				t.Errorf("%q: creates %v, commands %q, draft %q", line, rec.rooms, s.cmdTexts(), string(m.draft))
			}
		}
	})
	t.Run("lacks rooms and commands", func(t *testing.T) {
		m, s, rec := createShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history")
		for _, line := range []string{"/create ops", "/create-private", "/create"} {
			joinLineRun(m, line)
			if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn {
				t.Errorf("%q: bar %q", line, noteText(m))
			}
			kept(t, m, rec, line)
			if len(s.cmds) != 0 {
				t.Errorf("%q: commands %q", line, s.cmdTexts())
			}
		}
	})
	t.Run("a line break", func(t *testing.T) {
		m, _, rec := createShell(Options{}, 100, 30)
		joinLineRun(m, "/create ops\nlab")
		if noteText(m) != "/create takes one line" {
			t.Errorf("bar %q", noteText(m))
		}
		kept(t, m, rec, "/create ops\nlab")
	})
	t.Run("no title: the synopsis", func(t *testing.T) {
		for line, want := range map[string]string{
			"/create":                "/create <title>",
			"/create #":              "/create <title>",
			"/create-private":        "/create-private <title>",
			"/create-private  # ":    "/create-private <title>",
			"/create \u202e#\u202e ": "/create <title>",
		} {
			m, _, rec := createShell(Options{}, 100, 30)
			joinLineRun(m, line)
			if noteText(m) != want || m.notice.st != stWarn {
				t.Errorf("%q: bar %q (%v)", line, noteText(m), m.notice.st)
			}
			kept(t, m, rec, line)
		}
	})
	t.Run("no server", func(t *testing.T) {
		m, _, rec := createShell(Options{}, 100, 30)
		m.cur = roomRef{5, ""}
		m.swapDraft()
		joinLineRun(m, "/create ops")
		if noteText(m) != "! no server to send to: nothing sent" {
			t.Errorf("bar %q", noteText(m))
		}
		kept(t, m, rec, "/create ops")
	})
	t.Run("signed out", func(t *testing.T) {
		m, _, rec := createShell(Options{}, 100, 30)
		m.servers[0].session, m.createRoom = nil, nil
		joinLineRun(m, "/create-private ops")
		if want := "! " + m.servers[0].name().String() + " is not signed in: nothing sent"; noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		kept(t, m, rec, "/create-private ops")
	})
	t.Run("too large: not sent", func(t *testing.T) {
		m, _, _ := createShell(Options{}, 100, 30)
		m.createRoom = func(int, client.NewRoom) (uint64, error) { return 0, &proto.TooLargeError{} }
		joinLineRun(m, "/create ops")
		if !strings.HasPrefix(noteText(m), "! not sent: ") || string(m.draft) != "/create ops" {
			t.Errorf("bar %q, draft %q", noteText(m), string(m.draft))
		}
	})
	t.Run("offline and before the frame: queued", func(t *testing.T) {
		m, _, rec := createShell(Options{}, 100, 30)
		m.servers[0].live = false
		m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
		joinLineRun(m, "/create ops")
		if len(rec.rooms) != 1 || len(m.draft) != 0 {
			t.Errorf("creates %v, draft %q", rec.rooms, string(m.draft))
		}
	})
}

// C3 (B3): queued, the bar says `creating #ops…`, it counts as unsent and
// quitting asks, and no pane draws a row for it.
func TestCreateQueuedTexts(t *testing.T) {
	m, _, _ := createQueued(t, "/create ops", false)
	if want := "creating #ops" + m.glyphs().ell; noteText(m) != want || m.notice.st != stPlain {
		t.Errorf("bar %q (%v), want %q", noteText(m), m.notice.st, want)
	}
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
		t.Errorf("bar %q", bar)
	}
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
		t.Errorf("quit question %+v", m.confirm)
	}
	for _, ref := range []roomRef{{0, "general"}, {0, "ops"}, {0, ""}} {
		if got := m.postsAt(ref); len(got) != 0 {
			t.Errorf("rows at %v: %+v", ref, got)
		}
	}
}

// C4 (B4): the room opens once its result came and it is a row, either
// order, keeping the mode, with no text; under help it waits.
func TestCreateOpens(t *testing.T) {
	for _, tc := range []struct {
		name string
		msgs []tea.Msg
	}{
		{"row, then result", []tea.Msg{roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf()}},
		{"result, then row", []tea.Msg{createEnd(501, "vault", nil), outboxOf(), roomsPut(0, vaultRoom)}},
	} {
		m, _, _ := createQueued(t, "/create vault", false)
		feed(m, tc.msgs...)
		openedVault(t, m)
		if !m.moved || !m.chosen {
			t.Errorf("%s: moved %v, chosen %v", tc.name, m.moved, m.chosen)
		}
	}
	m, _, _ := createQueued(t, "/create vault", false)
	m.enterSelect()
	feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil))
	if m.cur != (roomRef{0, "vault"}) || m.top() != modeSelection {
		t.Errorf("view %v, mode %v", m.cur, m.top())
	}
	m, _, _ = createQueued(t, "/create vault", false)
	keys(m, "f1")
	feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
	if m.cur != (roomRef{0, "general"}) {
		t.Fatalf("view %v under help", m.cur)
	}
	keys(m, "esc")
	openedVault(t, m)
}

// C5 (B4, B5): an edit or a move before the result ends the follow: the
// room does not open and the bar says `created #vault`; a /join replaces a
// /create's follow, and the reverse.
func TestCreateFollowEnds(t *testing.T) {
	for name, end := range map[string]func(m *Shell){
		"edit": func(m *Shell) { keys(m, "x", "backspace") },
		"move": func(m *Shell) { m.goTo(roomRef{0, "ops"}) },
	} {
		m, _, _ := createQueued(t, "/create vault", false)
		end(m)
		if m.jf != nil {
			t.Fatalf("%s: follow %+v", name, m.jf)
		}
		cur := m.cur
		feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
		if m.cur != cur || noteText(m) != "created #vault" || m.notice.st != stFaint {
			t.Errorf("%s: view %v, bar %q (%v)", name, m.cur, noteText(m), m.notice.st)
		}
	}
	// An edit or a move after the result, before the row (found by the
	// code review): the bar still says `created #vault`.
	for name, end := range map[string]func(m *Shell){
		"edit": func(m *Shell) { keys(m, "x") },
		"move": func(m *Shell) { keys(m, "ctrl+n") },
	} {
		m, _, _ := createQueued(t, "/create vault", false)
		feed(m, createEnd(501, "vault", nil), outboxOf())
		if m.jf == nil {
			t.Fatalf("%s: no follow after the result", name)
		}
		end(m)
		if m.jf != nil || noteText(m) != "created #vault" || m.notice.st != stFaint {
			t.Errorf("%s after the result: follow %+v, bar %q", name, m.jf, noteText(m))
		}
		cur := m.cur
		feed(m, roomsPut(0, vaultRoom))
		if m.cur != cur {
			t.Errorf("%s after the result: opened %v", name, m.cur)
		}
	}
	// A /join after a /create.
	m, _, _ := createQueued(t, "/create vault", false)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}))
	m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
	joinLineRun(m, "/join lab")
	if m.jf == nil || m.jf.create {
		t.Fatalf("follow %+v", m.jf)
	}
	// The create's result while the /join waits leaves the /join's
	// `joining #Lab…` on the bar: the newer line says its own text (B5).
	feed(m, createEnd(501, "vault", nil))
	if want := "joining #Lab" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("a /join after a /create, at the create's result: bar %q, want %q", noteText(m), want)
	}
	feed(m, roomsPut(0, vaultRoom, labRoom), joinEnd(601, "lab", nil), outboxOf())
	if m.cur != (roomRef{0, "lab"}) {
		t.Errorf("a /join after a /create: view %v", m.cur)
	}
	// A /create after a /join.
	m, _, _ = joinShell(Options{}, 100, 30)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 501, nil }
	joinLineRun(m, "/join lab")
	joinLineRun(m, "/create vault")
	if m.jf == nil || !m.jf.create {
		t.Fatalf("follow %+v", m.jf)
	}
	feed(m, roomsPut(0, vaultRoom, labRoom), joinEnd(401, "lab", nil), createEnd(501, "vault", nil), outboxOf())
	if m.cur != (roomRef{0, "vault"}) {
		t.Errorf("a /create after a /join: view %v", m.cur)
	}
	// A /create after a /create: the first's result leaves the second's
	// `creating #ops…` on the bar.
	m, _, _ = createQueued(t, "/create vault", false)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	joinLineRun(m, "/create ops")
	feed(m, createEnd(501, "vault", nil))
	if want := "creating #ops" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("a /create after a /create, at the first's result: bar %q, want %q", noteText(m), want)
	}
}

// C5 (B5): every other end of the follow after the result, before the
// row, also says `created #vault` (found by the re-check): the result
// took the `creating` text down, and the room was created.
func TestCreateFollowEndsAfterResult(t *testing.T) {
	for name, end := range map[string][]tea.Msg{
		"disconnect":                {serverMsg{0, client.StateChanged{State: client.Connecting}}},
		"backoff":                   {serverMsg{0, client.StateChanged{State: client.Backoff, Delay: time.Second}}},
		"signed out":                {serverMsg{0, client.StateChanged{State: client.SignedOut}}},
		"closed":                    {serverMsg{0, client.StateChanged{State: client.Closed}}},
		"identity":                  {serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}}},
		"another account's sign-in": {serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "lars"}}},
		"no rooms":                  {serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "x"}}}},
	} {
		m, _, _ := createQueued(t, "/create vault", false)
		feed(m, createEnd(501, "vault", nil), outboxOf())
		feed(m, end...)
		if m.jf != nil || noteText(m) != "created #vault" || m.notice.st != stFaint {
			t.Errorf("%s: follow %+v, bar %q", name, m.jf, noteText(m))
		}
	}
	// The row there at the drop, gone in the reconnect's room list: the
	// follow ends at Live, and says so.
	m, _, _ := createQueued(t, "/create vault", false)
	keys(m, "f1") // the open waits under an overlay (B5 of M3.1d4)
	feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf(),
		serverMsg{0, client.StateChanged{State: client.Connecting}})
	if m.jf == nil {
		t.Fatalf("the row there at the drop ends the follow")
	}
	feed(m, roomsLeave(0, "vault"), serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf != nil || noteText(m) != "created #vault" {
		t.Errorf("reconnect without the row: follow %+v, bar %q", m.jf, noteText(m))
	}
	// A new command replaces the follow: its own text takes the bar, as
	// it would replace a `created #vault` said just before.
	m, _, _ = createQueued(t, "/create vault", false)
	feed(m, createEnd(501, "vault", nil), outboxOf())
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	joinLineRun(m, "/create lab")
	if want := "creating #lab" + m.glyphs().ell; m.jf == nil || m.jf.key != 502 || noteText(m) != want {
		t.Errorf("replaced: follow %+v, bar %q, want %q", m.jf, noteText(m), want)
	}
}

// C5 (B4): a /create that CreateRoom refuses ends the follow before it,
// as /join's line does, and leaves none (found by the re-check).
func TestCreateRefusedEndsFollow(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	if m.jf == nil || len(rec.rooms) != 1 {
		t.Fatalf("joins %v, follow %+v", rec.rooms, m.jf)
	}
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 0, &proto.TooLargeError{} }
	joinLineRun(m, "/create ops")
	if !strings.HasPrefix(noteText(m), "! not sent: ") || m.jf != nil {
		t.Fatalf("bar %q, follow %+v", noteText(m), m.jf)
	}
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf())
	if m.cur == (roomRef{0, "lab"}) {
		t.Errorf("the ended /join's room opened")
	}
}

// C6 (B5): the end texts.
func TestCreateEndTexts(t *testing.T) {
	// A result with no valid room_id.
	m, _, _ := createQueued(t, "/create vault", false)
	feed(m, createEnd(501, "", nil), outboxOf())
	if noteText(m) != "created #vault" || m.notice.st != stFaint || m.cur != (roomRef{0, "general"}) || m.jf != nil {
		t.Errorf("bar %q, view %v, follow %+v", noteText(m), m.cur, m.jf)
	}
	// The server's error; the text goes after 10 s.
	m, _, _ = createQueued(t, "/create vault", false)
	feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: "Too many rooms"}), outboxOf())
	// A refusal: its box, and the waiting words go.
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||Example Chat: Too many rooms"}) || m.notice != nil || m.jf != nil {
		t.Errorf("boxes %q, bar %q, follow %+v", got, noteText(m), m.jf)
	}
	// Written, but only ever answered retry_after: not MayBePosted (N113).
	rateLimitedOther := failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.OtherUser}, false)
	rateLimitedOther.Written = time.Now()
	// An outbox failure, and a lost reply.
	for _, tc := range []struct {
		line    string
		private bool
		e       client.OutboxEntry
		want    string
	}{
		{"/create-private vault", true, failedWith(createEntry(501, "vault", true, client.Failed), client.Failure{Cause: client.NoRoomsCapability}, true),
			"/create-private #vault failed: this server has no rooms now; it may have been created already; it is in the input history"},
		{"/create vault", false, failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.Expired}, true),
			"/create #vault failed: it may have been created already: no answer before the connection dropped; it is in the input history"},
		{"/create-private vault", true, failedWith(createEntry(501, "vault", true, client.Failed), client.Failure{Cause: client.InvalidReply}, true),
			"/create-private #vault failed: it may have been created already: the server's answer was not understood; it is in the input history"},
		{"/create vault", false, failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.OtherUser}, true),
			"/create #vault failed: it may have been created already: signed in as another user; it is in the input history"},
		{"/create vault", false, failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.OtherUser}, false),
			"/create #vault failed: signed in as another user; it is in the input history"},
		{"/create vault", false, rateLimitedOther,
			"/create #vault failed: may not have been sent: signed in as another user; it is in the input history"},
	} {
		m, s, _ := createQueued(t, tc.line, tc.private)
		feed(m, outboxOf(tc.e))
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
		if !slices.Equal(s.discards, []uint64{501}) || len(m.servers[0].outbox) != 0 || m.jf != nil {
			t.Errorf("%q: discards %v, outbox %v, follow %+v", tc.line, s.discards, m.servers[0].outbox, m.jf)
		}
		if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
			t.Errorf("%q: still counts: %q", tc.line, bar)
		}
		if m.did(tc.e) != "been created" {
			t.Errorf("did %q", m.did(tc.e))
		}
	}
	// The third retry_after is a refusal.
	m, s, _ := createQueued(t, "/create vault", false)
	feed(m, outboxOf(failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.RateLimited}, false)))
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||rate limited three times in a row"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	if !slices.Equal(s.discards, []uint64{501}) || len(m.servers[0].outbox) != 0 || m.jf != nil {
		t.Errorf("discards %v, outbox %v, follow %+v", s.discards, m.servers[0].outbox, m.jf)
	}
	// A discarded entry ends the follow with no text.
	m, _, _ = createQueued(t, "/create vault", false)
	feed(m, outboxOf())
	if m.jf != nil {
		t.Errorf("a discarded entry leaves the follow %+v", m.jf)
	}
}

func failedWith(e client.OutboxEntry, f client.Failure, maybe bool) client.OutboxEntry {
	e.Failure, e.MayBePosted = &f, maybe
	if maybe {
		e.Written = time.Now()
	}
	return e
}

// C7 (B6; N124): a /create-private whose row lacks private: true is not
// opened and is warned about; nothing leaves the room and a post in it is
// sent; a row with private: true opens, and so does a /create's private
// room.
func TestN124_PublicRoomNotOpened(t *testing.T) {
	want := "#vault was created public on Example Chat; not opened: open it and /leave"
	for _, order := range [][]tea.Msg{
		{roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf()},
		{createEnd(501, "vault", nil), outboxOf(), roomsPut(0, vaultRoom)},
	} {
		m, s, _ := createQueued(t, "/create-private vault", true)
		left := false
		m.leaveRoom = func(int, string) (uint64, error) { left = true; return 0, nil }
		feed(m, order...)
		if m.cur != (roomRef{0, "general"}) || noteText(m) != want || m.notice.st != stWarn || m.jf != nil {
			t.Fatalf("view %v, bar %q (%v), follow %+v", m.cur, noteText(m), m.notice.st, m.jf)
		}
		if len(m.createChecks) != 0 || left {
			t.Errorf("checks %v, left %v", m.createChecks, left)
		}
		m.goTo(roomRef{0, "vault"})
		m.draft = []rune("hello")
		keys(m, "enter")
		if !slices.Equal(s.texts(), []string{"hello"}) {
			t.Errorf("posts %q", s.texts())
		}
	}
	priv := vaultRoom
	priv.Private = true
	m, _, _ := createQueued(t, "/create-private vault", true)
	feed(m, roomsPut(0, priv), createEnd(501, "vault", nil), outboxOf())
	openedVault(t, m)
	m, _, _ = createQueued(t, "/create vault", false)
	feed(m, createEnd(501, "vault", nil), outboxOf(), roomsPut(0, priv))
	openedVault(t, m)
	// A /create's public room has no check.
	m, _, _ = createQueued(t, "/create vault", false)
	feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
	openedVault(t, m)
}

// C7 (B6): the check runs after an edit or a move ended the follow.
func TestN124_CheckAfterFollowEnds(t *testing.T) {
	want := "#vault was created public on Example Chat; not opened: open it and /leave"
	for name, end := range map[string]func(m *Shell){
		"edit": func(m *Shell) { keys(m, "x", "backspace") },
		"move": func(m *Shell) { m.goTo(roomRef{0, "ops"}) },
	} {
		for _, afterResult := range []bool{false, true} {
			m, _, _ := createQueued(t, "/create-private vault", true)
			if afterResult {
				feed(m, createEnd(501, "vault", nil), outboxOf())
			}
			end(m)
			cur := m.cur
			if afterResult {
				feed(m, roomsPut(0, vaultRoom))
			} else {
				feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
			}
			if m.cur != cur || noteText(m) != want {
				t.Errorf("%s (after the result %v): view %v, bar %q", name, afterResult, m.cur, noteText(m))
			}
		}
	}
}

// C8 (B6): the check ends with no text when the connection, the session or
// the account ends before the row came.
func TestN124_CheckEnds(t *testing.T) {
	for name, end := range map[string]func(m *Shell){
		"disconnect": func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}}) },
		"sign-out":   func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}) },
		"account":    func(m *Shell) { m.dropJoins(0, false) },
		// Another user_id on a live connection, with no state change
		// (found by the code review).
		"identity": func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		},
		"another account's sign-in": func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		},
	} {
		m, _, _ := createQueued(t, "/create-private vault", true)
		feed(m, createEnd(501, "vault", nil), outboxOf())
		if len(m.createChecks) != 1 {
			t.Fatalf("%s: checks %v", name, m.createChecks)
		}
		end(m)
		m.notice = nil
		feed(m, roomsPut(0, vaultRoom))
		// No warning: the follow's own end may say `created #vault`
		// (TestCreateFollowEndsAfterResult).
		if len(m.createChecks) != 0 || (m.notice != nil && m.notice.st == stWarn) || m.cur == (roomRef{0, "vault"}) {
			t.Errorf("%s: checks %v, bar %q, view %v", name, m.createChecks, noteText(m), m.cur)
		}
	}
}

// C9 (B7, B12; N146): the client's own error says the server has no rooms;
// a server's error with a code and the same message is shown as it is;
// ErrOldServer is left as it is.
func TestN146_CreateNoRooms(t *testing.T) {
	for _, tc := range []struct {
		err  *proto.Error
		want string
	}{
		{&proto.Error{Message: client.ErrNoRooms}, "could not create #vault: Example Chat has no rooms"},
		{&proto.Error{Message: client.ErrOldServer}, "could not create #vault: " + client.ErrOldServer},
	} {
		m, _, _ := createQueued(t, "/create vault", false)
		feed(m, createEnd(501, "", tc.err), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%+v: bar %q, want %q", tc.err, noteText(m), tc.want)
		}
		if got := refusals(m); got != nil {
			t.Errorf("%+v: a box for the client's own error: %q", tc.err, got)
		}
	}
	// A server's error has a code, whatever it says.
	m, _, _ := createQueued(t, "/create vault", false)
	feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: client.ErrNoRooms}), outboxOf())
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||Example Chat: " + client.ErrNoRooms}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
}

// C10 (B8, B9): unsupported has words of its own, per command.
func TestCreateUnsupported(t *testing.T) {
	for _, tc := range []struct {
		line    string
		private bool
		want    string
	}{
		{"/create-private vault", true, "Example Chat has no private rooms: nothing created"},
		{"/create vault", false, "Example Chat cannot create rooms: nothing created"},
	} {
		m, _, rec := createQueued(t, tc.line, tc.private)
		feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeUnsupported, Message: "no such method"}), outboxOf())
		if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||" + tc.want}) || m.notice != nil || len(rec.rooms) != 1 || m.jf != nil {
			t.Errorf("%q: boxes %q, bar %q, creates %v", tc.line, got, noteText(m), rec.rooms)
		}
	}
}

// C11 (B10): an add or remove is no join or leave of yours, and a
// room_set entry draws no row: the readers tell them apart.
func TestRoomWriteEntriesNotOwn(t *testing.T) {
	add := client.OutboxEntry{Key: 701, Method: proto.MethodRoomJoin, Room: "ops", User: "u_bob", State: client.Queued}
	rm := client.OutboxEntry{Key: 702, Method: proto.MethodRoomLeave, Room: "ops", User: "u_bob", State: client.Queued}
	set := client.OutboxEntry{Key: 703, Method: proto.MethodRoomSet, Room: "ops", State: client.Queued}
	mk := createEntry(704, "vault", false, client.Queued)
	if isJoinEntry(add) || isLeaveEntry(rm) || !isJoinEntry(joinEntry(1, "ops", client.Queued)) {
		t.Errorf("join %v, leave %v", isJoinEntry(add), isLeaveEntry(rm))
	}
	m, s, _ := createShell(Options{}, 100, 30)
	s.discards = nil
	m.servers[0].outbox = []client.OutboxEntry{add, rm, set, mk}
	for _, ref := range []roomRef{{0, "general"}, {0, "ops"}, {0, ""}} {
		if got := m.postsAt(ref); len(got) != 0 {
			t.Errorf("rows at %v: %+v", ref, got)
		}
	}
	// A failed add says its own failure (M3.2a4, B10), not a `/join` or
	// `/leave` failure, and the follow of a /join stays.
	m, s, _ = createShell(Options{}, 100, 30)
	m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}))
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(601, "lab", client.Queued), add, rm))
	failed := add
	failed.State, failed.Failure = client.Failed, &client.Failure{Cause: client.RateLimited}
	feed(m, outboxOf(joinEntry(601, "lab", client.Queued), failed, rm))
	want := []string{"not added: @u_bob|to #ops|rate limited three times in a row"}
	if got := refusals(m); !slices.Equal(got, want) || !slices.Equal(s.discards, []uint64{701}) || m.jf == nil {
		t.Errorf("boxes %q, discards %v, follow %+v", got, s.discards, m.jf)
	}
}

// C13 (B11; N116): /create and /create-private with rooms, or while it is
// not known, send no command; //create sends a message.
func TestN116_CreateIsLocal(t *testing.T) {
	m, s, rec := createShell(Options{}, 100, 30)
	joinLineRun(m, "/create ops")
	joinLineRun(m, "/create-private ops")
	if len(s.cmds) != 0 || len(rec.rooms) != 2 {
		t.Errorf("commands %q, creates %v", s.cmdTexts(), rec.rooms)
	}
	joinLineRun(m, "//create ops")
	if len(s.cmds) != 0 || !slices.Equal(s.texts(), []string{"/create ops"}) || len(rec.rooms) != 2 {
		t.Errorf("commands %q, posts %q, creates %v", s.cmdTexts(), s.texts(), rec.rooms)
	}
	m, s, rec = createShell(Options{}, 100, 30)
	m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
	joinLineRun(m, "/create ops")
	if len(s.cmds) != 0 || len(rec.rooms) != 1 {
		t.Errorf("unknown: commands %q, creates %v", s.cmdTexts(), rec.rooms)
	}
}

// C15 (S-M11): hostile.All in the title typed and in the server's error
// message is drawn sanitized, with a marker, in every text.
func TestCreateHostileText(t *testing.T) {
	check := func(what, text string) {
		t.Helper()
		if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "\ufffd") {
			t.Errorf("%s: %q", what, text)
		}
	}
	title := "x" + hostile.All
	m, _, _ := createShell(Options{}, 100, 30)
	joinLineRun(m, "/create-private "+title)
	check("creating", noteText(m))
	feed(m, outboxOf(createEntry(501, title, true, client.Queued)))
	keys(m, "x", "backspace") // an edit ends the follow: the result says `created`
	feed(m, createEnd(501, "vault", nil), outboxOf())
	check("created", noteText(m))
	// The N124 warning.
	m, _, _ = createShell(Options{}, 100, 30)
	joinLineRun(m, "/create-private "+title)
	feed(m, outboxOf(createEntry(501, title, true, client.Queued)), roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
	check("N124", noteText(m))
	if !strings.Contains(noteText(m), "was created public") {
		t.Errorf("bar %q", noteText(m))
	}
	// The server's error, and a failed entry.
	m, _, _ = createShell(Options{}, 100, 30)
	joinLineRun(m, "/create "+title)
	feed(m, outboxOf(createEntry(501, title, false, client.Queued)), createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: hostile.All}), outboxOf())
	check("not created", strings.Join(refusals(m), ""))
	m, _, _ = createShell(Options{}, 100, 30)
	joinLineRun(m, "/create "+title)
	feed(m, outboxOf(failedWith(createEntry(501, title, false, client.Failed), client.Failure{Cause: client.RateLimited}, false)))
	check("rate limited", strings.Join(refusals(m), ""))
}

// C7 (B6): a check of one server ends no create follow of another whose
// outbox key is the same: keys are per session (found by the reviews).
func TestN124_CheckKeepsOtherServersFollow(t *testing.T) {
	m, _, _ := createQueued(t, "/create-private vault", true)
	feed(m, createEnd(501, "vault", nil), outboxOf())
	other := &joinFollow{srv: 1, create: true, keyed: true, key: 501}
	m.jf = other
	feed(m, roomsPut(0, vaultRoom))
	if m.jf != other {
		t.Errorf("server 1's follow ended: %+v", m.jf)
	}
	if want := "#vault was created public on Example Chat; not opened: open it and /leave"; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
}

// C5 (B5): a newer line typed key by key ends the create's follow by its
// first key (an edit), so no follow is replaced at its Enter; the
// create's result still leaves that line's waiting text on the bar
// (found by the re-check of the fixes). A replaced create's error still
// warns.
func TestCreateResultKeepsTypedLineText(t *testing.T) {
	// A typed /join after a /create.
	m, _, _ := createQueued(t, "/create vault", false)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}))
	m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
	keys(m, typed("/join lab")...)
	keys(m, "enter")
	feed(m, createEnd(501, "vault", nil))
	if want := "joining #Lab" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("typed /join: bar %q, want %q", noteText(m), want)
	}
	// A typed /create after a /create.
	m, _, _ = createQueued(t, "/create vault", false)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	keys(m, typed("/create ops")...)
	keys(m, "enter")
	feed(m, createEnd(501, "vault", nil))
	if want := "creating #ops" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("typed /create: bar %q, want %q", noteText(m), want)
	}
	// The replaced create's server error still warns.
	m, _, _ = createQueued(t, "/create vault", false)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	keys(m, typed("/create ops")...)
	keys(m, "enter")
	feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: "no"}))
	waiting := "creating #ops" + m.glyphs().ell
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||Example Chat: no"}) || noteText(m) != waiting {
		t.Errorf("replaced create's error: boxes %q, bar %q", got, noteText(m))
	}
	// Its unsupported still says its words.
	m, _, _ = createQueued(t, "/create vault", false)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	keys(m, typed("/create ops")...)
	keys(m, "enter")
	feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeUnsupported, Message: "x"}))
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||Example Chat cannot create rooms: nothing created"}) || noteText(m) != waiting {
		t.Errorf("replaced create's unsupported: boxes %q, bar %q", got, noteText(m))
	}
	// Its outbox failure still says its line.
	m, _, _ = createQueued(t, "/create vault", false)
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	keys(m, typed("/create ops")...)
	keys(m, "enter")
	feed(m, outboxOf(failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.RateLimited}, false)))
	if got := refusals(m); !slices.Equal(got, []string{"not created: #vault||rate limited three times in a row"}) || noteText(m) != waiting {
		t.Errorf("replaced create's failure: boxes %q, bar %q", got, noteText(m))
	}
	// A /join that waits for the listing: its `looking for #zed…` stays.
	m, _, _ = createQueued(t, "/create vault", false)
	m.askNotJoined = func(int) bool { return true } // the listing waits
	keys(m, typed("/join zed")...)
	keys(m, "enter")
	feed(m, createEnd(501, "vault", nil))
	if want := "looking for #zed" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("/join looking for the listing: bar %q, want %q", noteText(m), want)
	}
	// A /join of a room not joined: its `joining #Lab…` stays.
	m, _, _ = createQueued(t, "/create vault", false)
	m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
	m.queueJoin(0, "lab", typedName("Lab"), joinWait{ref: m.cur, f: m.startJoinFollow(0)})
	feed(m, createEnd(501, "vault", nil))
	if want := "joining #Lab" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("/join: bar %q, want %q", noteText(m), want)
	}
}
