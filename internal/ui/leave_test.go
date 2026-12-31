package ui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// /leave (slice M3.1d2; docs/DESIGN.md §8.7; brief docs/briefs/M3.1d2.md).

// leaveRec is what the shell asked of its sessions' LeaveRoom.
type leaveRec struct{ rooms []roomRef }

// leaveShell is outShell with LeaveRoom recorded: server 0 has rooms,
// history and commands, and the room in view is #general.
func leaveShell(o Options, w, h int) (*Shell, *outbox, *leaveRec) {
	m, s := outShell(o, w, h)
	rec := &leaveRec{}
	m.leaveRoom = func(i int, room string) (uint64, error) {
		rec.rooms = append(rec.rooms, roomRef{i, room})
		return uint64(300 + len(rec.rooms)), nil
	}
	return m, s, rec
}

// leaveEntry is a leave's outbox entry.
func leaveEntry(key uint64, room string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodRoomLeave, Room: room, State: st}
}

// memberMsg is the end of a leave of server 0.
func memberMsg(key uint64, room string, err *proto.Error) serverMsg {
	return serverMsg{0, client.OutboxChanged{Memberships: []client.MembershipDone{{Key: key, Room: room, Err: err}}}}
}

// kept asserts that nothing was sent, the draft is as typed and the line
// is not in the history.
func kept(t *testing.T, m *Shell, rec *leaveRec, s *outbox, draft string) {
	t.Helper()
	if len(rec.rooms) != 0 || len(s.cmds) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 {
		t.Errorf("leaves %v, commands %q, draft %q, history %q", rec.rooms, s.cmdTexts(), string(m.draft), m.historyHere())
	}
}

// C1, C4 (B1, B3): /leave in a public room, and in a thread, queues a
// leave of the room in view (a thread's own room_id) with no row, saves
// the line and clears the draft; the bar says it waits, and it counts as
// unsent.
func TestLeaveQueued(t *testing.T) {
	for _, room := range []string{"general", "o1"} {
		m, s, rec := leaveShell(Options{}, 100, 30)
		m.goTo(roomRef{0, room})
		m.swapDraft()
		enterLine(m, "/leave  ")
		if !slices.Equal(rec.rooms, []roomRef{{0, room}}) || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/leave"}) || len(s.cmds) != 0 {
			t.Fatalf("%s: leaves %v, draft %q, history %q, commands %q", room, rec.rooms, string(m.draft), m.historyHere(), s.cmdTexts())
		}
		want := "leaving " + m.roomName(0, room).String() + m.glyphs().ell
		if noteText(m) != want || m.notice.st != stPlain {
			t.Errorf("%s: bar %q (style %v), want %q in the notice style (B3)", room, noteText(m), m.notice.st, want)
		}
		feed(m, outboxOf(leaveEntry(301, room, client.Queued)))
		if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
			t.Errorf("%s: bar %q", room, bar)
		}
		if p := plainScreen(m); strings.Contains(p, "/leave") && strings.Contains(p, "queued") {
			t.Errorf("%s: a row for the leave:\n%s", room, p)
		}
		keys(m, "ctrl+c")
		if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
			t.Errorf("%s: quit question %+v", room, m.confirm)
		}
	}
}

// C2 (B1): anything after /leave warns, the draft is kept and not saved.
func TestLeaveTakesNothing(t *testing.T) {
	for _, line := range []string{"/leave x", "/leave #ops now"} {
		m, s, rec := leaveShell(Options{}, 100, 30)
		enterLine(m, line)
		if noteText(m) != "/leave takes nothing after it" || m.notice.st != stWarn {
			t.Errorf("%q: bar %q", line, noteText(m))
		}
		kept(t, m, rec, s, line)
	}
}

// C3 (B2): the gates in order.
func TestLeaveGates(t *testing.T) {
	t.Run("lacks rooms, with commands: a command", func(t *testing.T) {
		m, s, rec := leaveShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "command")
		enterLine(m, "/leave")
		if len(rec.rooms) != 0 || !slices.Equal(s.cmdTexts(), []string{"/leave"}) || len(m.draft) != 0 {
			t.Errorf("leaves %v, commands %q, draft %q", rec.rooms, s.cmdTexts(), string(m.draft))
		}
	})
	t.Run("lacks rooms and commands", func(t *testing.T) {
		m, s, rec := leaveShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history")
		// It comes before the words after it (step 1 before step 2).
		for _, line := range []string{"/leave", "/leave x"} {
			enterLine(m, line)
			if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn {
				t.Errorf("%q: bar %q", line, noteText(m))
			}
			kept(t, m, rec, s, line)
		}
	})
	t.Run("words after it", func(t *testing.T) {
		m, s, rec := leaveShell(Options{}, 100, 30)
		m.servers[0].session, m.leaveRoom = nil, nil // step 2 before step 4
		enterLine(m, "/leave x")
		if noteText(m) != "/leave takes nothing after it" {
			t.Errorf("bar %q", noteText(m))
		}
		kept(t, m, rec, s, "/leave x")
	})
	t.Run("no room in view", func(t *testing.T) {
		m, s, rec := leaveShell(Options{}, 100, 30)
		m.servers[0].session, m.leaveRoom = nil, nil // step 3 before step 4
		m.cur = roomRef{0, ""}
		m.swapDraft()
		enterLine(m, "/leave")
		if noteText(m) != "no room to leave" || m.notice.st != stWarn {
			t.Errorf("bar %q", noteText(m))
		}
		kept(t, m, rec, s, "/leave")
	})
	t.Run("signed out", func(t *testing.T) {
		m, s, rec := leaveShell(Options{}, 100, 30)
		m.servers[0].session, m.leaveRoom = nil, nil
		enterLine(m, "/leave")
		if want := "! " + m.servers[0].name().String() + " is not signed in: nothing sent"; noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		kept(t, m, rec, s, "/leave")
	})
	t.Run("offline and before the frame: queued", func(t *testing.T) {
		m, _, rec := leaveShell(Options{}, 100, 30)
		m.servers[0].live = false
		m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
		enterLine(m, "/leave")
		if !slices.Equal(rec.rooms, []roomRef{{0, "general"}}) || len(m.draft) != 0 {
			t.Errorf("leaves %v, draft %q", rec.rooms, string(m.draft))
		}
	})
}

// C10 (B9; N116): /leave with rooms sends no command, and //leave sends a
// message.
func TestN116_LeaveIsLocal(t *testing.T) {
	m, s, rec := leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	if len(s.cmds) != 0 || len(rec.rooms) != 1 {
		t.Errorf("commands %q, leaves %v", s.cmdTexts(), rec.rooms)
	}
	enterLine(m, "//leave")
	if !slices.Equal(s.texts(), []string{"/leave"}) || len(rec.rooms) != 1 {
		t.Errorf("posts %q, leaves %v", s.texts(), rec.rooms)
	}
}

// askLeave opens the question of /leave in room.
func askLeave(t *testing.T, m *Shell, room string) {
	t.Helper()
	m.goTo(roomRef{0, room})
	m.swapDraft()
	enterLine(m, "/leave")
	if m.confirm == nil || !m.asking() {
		t.Fatalf("%s: no question; bar %q", room, noteText(m))
	}
}

// C5 (B4): a private room, and a thread of one, ask first, in the long
// form and the short; y queues, any other key answers no.
func TestLeavePrivateQuestion(t *testing.T) {
	for _, room := range []string{"dm", "dmt"} {
		m, s, rec := leaveShell(Options{}, 100, 30)
		feed(m, roomsPut(0, client.Room{ID: "dmt", Title: "plans", Parent: "dm"}))
		askLeave(t, m, room)
		name := m.roomName(0, room).String()
		if !strings.Contains(name, "ada, bob") || !strings.Contains(name, m.glyphs().lock) {
			t.Fatalf("%s: name %q", room, name)
		}
		c := m.confirm
		if c.question != "leave "+name+"? you can only come back if a member adds you y/N" || c.short != "leave "+name+"? y/N" {
			t.Errorf("%s: question %q, short %q", room, c.question, c.short)
		}
		if len(rec.rooms) != 0 {
			t.Fatalf("%s: left before the answer", room)
		}
		keys(m, "y")
		if !slices.Equal(rec.rooms, []roomRef{{0, room}}) || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/leave"}) || m.confirm != nil {
			t.Errorf("%s: leaves %v, draft %q, history %q", room, rec.rooms, string(m.draft), m.historyHere())
		}
		if !strings.HasPrefix(noteText(m), "leaving ") {
			t.Errorf("%s: bar %q", room, noteText(m))
		}
		_ = s
	}
	for _, k := range []string{"n", "N", "esc", "ctrl+c", "enter", "x", "left"} {
		m, s, rec := leaveShell(Options{}, 100, 30)
		askLeave(t, m, "dm")
		keys(m, k)
		if m.confirm != nil || m.asking() {
			t.Errorf("%s: still asking", k)
		}
		if noteText(m) != "nothing sent" {
			t.Errorf("%s: bar %q", k, noteText(m))
		}
		kept(t, m, rec, s, "/leave")
	}
	// A public room asks nothing.
	m, _, rec := leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	if m.confirm != nil || len(rec.rooms) != 1 {
		t.Errorf("public: question %+v, leaves %v", m.confirm, rec.rooms)
	}
}

// The short question is what a narrow status bar shows.
func TestLeaveQuestionFits(t *testing.T) {
	m, _, _ := leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	long := linePlain(m.status(100))
	if !strings.Contains(long, "you can only come back if a member adds you y/N") {
		t.Errorf("wide bar %q", long)
	}
	short := linePlain(m.status(34))
	if !strings.Contains(short, "? y/N") || strings.Contains(short, "only come back") {
		t.Errorf("narrow bar %q", short)
	}
}

// C6 (B5): y leaves the room asked about, though the view moved or the
// room left the sidebar meanwhile (the draft and the history:
// TestLeaveAnswerKeepsOtherDraft).
func TestLeaveAnswerKeepsItsRoom(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	m.goTo(roomRef{0, "general"})
	if m.confirm == nil {
		t.Fatal("the question closed with the view")
	}
	keys(m, "y")
	if !slices.Equal(rec.rooms, []roomRef{{0, "dm"}}) {
		t.Errorf("leaves %v", rec.rooms)
	}
	m, _, rec = leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	feed(m, roomsLeave(0, "dm"))
	if m.confirm == nil {
		t.Fatal("the question closed with the room")
	}
	keys(m, "y")
	if !slices.Equal(rec.rooms, []roomRef{{0, "dm"}}) {
		t.Errorf("after the room left: leaves %v", rec.rooms)
	}
}

// C7 (B6): the end event says `left #ops`, dim, or the server's error as
// a warning, with the name as the line ran, and the notice goes after
// 10 s.
func TestLeaveEnd(t *testing.T) {
	m, _, _ := leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	m.swapDraft()
	enterLine(m, "/leave")
	feed(m, outboxOf(leaveEntry(301, "ops", client.Queued)))
	// The row is gone when the end comes.
	feed(m, roomsLeave(0, "ops"), memberMsg(301, "ops", nil), outboxOf())
	if noteText(m) != "left #ops" || m.notice.st != stFaint {
		t.Errorf("bar %q (%v)", noteText(m), m.notice)
	}
	at := m.notice.at
	feed(m, noticeTick{at})
	if m.notice != nil {
		t.Errorf("the notice stays after its 10 s: %q", noteText(m))
	}

	m, _, _ = leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	m.swapDraft()
	enterLine(m, "/leave")
	feed(m, outboxOf(leaveEntry(301, "ops", client.Queued)), memberMsg(301, "ops", &proto.Error{Code: proto.CodeDenied, Message: "You are the only owner"}), outboxOf())
	if got := refusals(m); !slices.Equal(got, []string{"not left: #ops||Example Chat: You are the only owner"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	if len(m.servers[0].cmds) != 0 {
		t.Errorf("notes left: %v", m.servers[0].cmds)
	}
	// The view moves as it does when the room in view leaves.
	m, _, _ = leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, roomsLeave(0, "ops"))
	if got := m.cur; got.id == "ops" || m.roomOf(got) == nil {
		t.Errorf("view at %v", got)
	}
	// A server without rooms: d1's end is the error.
	m, _, _ = leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	feed(m, outboxOf(leaveEntry(301, "general", client.Queued)), memberMsg(301, "general", &proto.Error{Message: client.ErrNoRooms}), outboxOf())
	if want := "could not leave #general: " + client.ErrNoRooms; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}

// C8 (B7): a leave that fails as any entry fails says so with the line's
// name, and the entry leaves the outbox.
func TestLeaveFailed(t *testing.T) {
	m, s, _ := leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	e := leaveEntry(301, "general", client.Failed)
	e.Failure = &client.Failure{Cause: client.RateLimited}
	feed(m, outboxOf(leaveEntry(301, "general", client.Queued)), outboxOf(e))
	if got := refusals(m); !slices.Equal(got, []string{"not left: #general||rate limited three times in a row"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	if !slices.Equal(s.discards, []uint64{301}) || len(m.servers[0].outbox) != 0 {
		t.Errorf("discards %v, outbox %v", s.discards, m.servers[0].outbox)
	}
	if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
		t.Errorf("still counts: %q", bar)
	}
}

// C8 (B7; N146): a leave written on an earlier connection fails when the
// next server frame lacks rooms, and the bar says it may have left
// already (found by the second code review).
func TestLeaveFailedWithoutRooms(t *testing.T) {
	m, s, _ := leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	e := leaveEntry(301, "general", client.Failed)
	e.Written, e.MayBePosted = time.Now(), true
	e.Failure = &client.Failure{Cause: client.NoRoomsCapability}
	feed(m, outboxOf(leaveEntry(301, "general", client.Queued)), outboxOf(e))
	want := "/leave #general failed: this server has no rooms now; it may have left already; it is in the input history"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	if !slices.Equal(s.discards, []uint64{301}) || len(m.servers[0].outbox) != 0 {
		t.Errorf("discards %v, outbox %v", s.discards, m.servers[0].outbox)
	}
}

// C9 (B8; S-M11): a hostile room name is drawn sanitized, with a marker,
// in the question and the end texts.
func TestLeaveHostileName(t *testing.T) {
	title := "x" + hostile.All
	m, _, _ := leaveShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "bad", Title: title, Private: true}, client.Room{ID: "bad2", Title: title}))
	askLeave(t, m, "bad")
	check := func(what, text string) {
		t.Helper()
		if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "\ufffd") {
			t.Errorf("%s: %q", what, text)
		}
	}
	check("question", m.confirm.question)
	check("short", m.confirm.short)
	keys(m, "y")
	check("leaving", noteText(m))
	feed(m, outboxOf(leaveEntry(301, "bad", client.Queued)), memberMsg(301, "bad", nil))
	check("left", noteText(m))
	m.goTo(roomRef{0, "bad2"})
	m.swapDraft()
	enterLine(m, "/leave")
	feed(m, outboxOf(leaveEntry(302, "bad2", client.Queued)), memberMsg(302, "bad2", &proto.Error{Code: proto.CodeDenied, Message: hostile.All}))
	check("error", strings.Join(refusals(m), ""))
	if strings.Contains(noteText(m), "\x1b") {
		t.Errorf("bar %q", noteText(m))
	}
	hostile.Check(t, "box", screen(m), hostile.Styles(screen(m)))
}

// The question of a private room, at 100 columns and narrow.
func TestLeaveQuestionGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
	}{
		{"wide", Options{}, 100, 30},
		{"narrow", Options{}, 44, 26},
		{"ascii", Options{ASCII: true, NoColor: true}, 72, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := leaveShell(tc.o, tc.w, tc.h)
			m.now = func() time.Time { return time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC) }
			askLeave(t, m, "dm")
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C7 (B6): the end's notice goes at the next key too, not only after
// its 10 s.
func TestLeaveEndGoesAtNextKey(t *testing.T) {
	for _, err := range []*proto.Error{nil, {Message: client.ErrNoRooms}} {
		m, _, _ := leaveShell(Options{}, 100, 30)
		m.goTo(roomRef{0, "ops"})
		m.swapDraft()
		enterLine(m, "/leave")
		feed(m, outboxOf(leaveEntry(301, "ops", client.Queued)), memberMsg(301, "ops", err), outboxOf())
		if !strings.Contains(noteText(m), "left #ops") && !strings.Contains(noteText(m), "could not leave") {
			t.Fatalf("bar %q", noteText(m))
		}
		keys(m, "right")
		if m.notice != nil {
			t.Errorf("err %v: the notice stays after a key: %q", err, noteText(m))
		}
	}
}

// B5: y after the view moved to another room through Update saves the
// line in the history of the room asked about and clears only that
// room's parked draft; the room now in view keeps its draft and history.
func TestLeaveAnswerKeepsOtherDraft(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	other := roomRef{0, "design"} // the first row: where the view goes
	m.goTo(other)
	m.swapDraft()
	m.draft = []rune("half typed")
	askLeave(t, m, "dm")
	// The room in view leaves (from another client): the view moves to
	// the first row, through Update, and loads its draft.
	feed(m, roomsLeave(0, "dm"))
	if m.cur != other {
		t.Fatalf("view at %v, want %v", m.cur, other)
	}
	if m.confirm == nil {
		t.Fatal("the question closed with the room")
	}
	keys(m, "y")
	if !slices.Equal(rec.rooms, []roomRef{{0, "dm"}}) {
		t.Errorf("leaves %v", rec.rooms)
	}
	if string(m.draft) != "half typed" || len(m.historyHere()) != 0 {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	if d, ok := m.drafts[roomRef{0, "dm"}]; ok {
		t.Errorf("the line stays parked in dm: %q", string(d.text.draft))
	}
	k, ok := m.histKeyAs(other, m.servers[0].youID)
	if !ok {
		t.Fatal("no history key for the server")
	}
	k.room = "dm"
	if h := m.history.list(k); !slices.Equal(h, []string{"/leave"}) {
		t.Errorf("dm's history %q", h)
	}
}

// B4: a \n that is no Return (return_key cr: the late half of a \r\n)
// does not answer the question.
func TestLeaveQuestionIgnoresStrayLF(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	step(m, 100*time.Millisecond) // past crlfWindow, as on a slow Pi
	m.View()
	step(m, 100*time.Millisecond)
	keys(m, "ctrl+j")
	if m.confirm == nil || !m.asking() || len(rec.rooms) != 0 {
		t.Fatalf("question %+v, leaves %v, bar %q", m.confirm, rec.rooms, noteText(m))
	}
	keys(m, "y")
	if !slices.Equal(rec.rooms, []roomRef{{0, "dm"}}) {
		t.Errorf("leaves %v", rec.rooms)
	}
	// Where Return sends \n, the \n of the \r\n that asked is no answer
	// either: only key's drop keeps it from the question (no settle here).
	m, _, _ = leaveShell(Options{ReturnLF: true}, 100, 30)
	askLeave(t, m, "dm")
	keys(m, "ctrl+j")
	if m.confirm == nil || !m.asking() {
		t.Fatalf("lf: the \\n of \\r\\n answered; bar %q", noteText(m))
	}
	// One later than crlfWindow is Return: no.
	m, s, rec := leaveShell(Options{ReturnLF: true}, 100, 30)
	askLeave(t, m, "dm")
	m.View()
	step(m, 100*time.Millisecond)
	keys(m, "ctrl+j")
	if m.confirm != nil || noteText(m) != "nothing sent" {
		t.Errorf("lf: question %+v, bar %q", m.confirm, noteText(m))
	}
	kept(t, m, rec, s, "/leave")
}

// B4: the question was asked for the account signed in then; when the
// server's user changed while it was up (a sign-in as another account,
// or a guest's new identity), y sends nothing and says why.
func TestLeaveQuestionKeepsItsAccount(t *testing.T) {
	for name, you := range map[string]client.SignedIn{
		"another account": {You: proto.User{UserID: "someone-else"}},
		"new identity":    {You: proto.User{UserID: "someone-else"}, NewIdentity: true, Previous: "lars"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, rec := leaveShell(Options{}, 100, 30)
			askLeave(t, m, "dm")
			feed(m, serverMsg{0, you})
			if m.confirm == nil {
				t.Fatal("the sign-in closed the question")
			}
			keys(m, "y")
			want := "nothing sent: you are signed in as another account now"
			if len(rec.rooms) != 0 || noteText(m) != want || m.confirm != nil {
				t.Errorf("leaves %v, bar %q", rec.rooms, noteText(m))
			}
		})
	}
}

// fix-join-leave-signed-out, F2: a private room's question still open when
// the session signs out (the UI keeps the ended session; here its
// stand-in, the leaveRoom stub): y queues nothing and says the signed-out
// text, as /join does. (A /leave typed after the sign-out meets no room:
// the server's rooms leave the sidebar with it.)
func TestLeaveAnsweredAfterSignOut(t *testing.T) {
	m, s, rec := leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if m.confirm == nil {
		t.Fatal("the question closed at the sign-out")
	}
	keys(m, "y")
	if len(rec.rooms) != 0 || noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("y after the sign-out: leaves %v, bar %q", rec.rooms, noteText(m))
	}
	if len(s.cmds) != 0 {
		t.Errorf("commands %q", s.cmdTexts())
	}
}

// fix-join-leave-signed-out, C9: a Closed session counts as signed out for
// a private room's y, as for /join.
func TestLeaveAnsweredAfterClosed(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	askLeave(t, m, "dm")
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
	if m.confirm == nil {
		t.Fatal("the question closed with the session")
	}
	keys(m, "y")
	if len(rec.rooms) != 0 || noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("leaves %v, bar %q", rec.rooms, noteText(m))
	}
}

// fix-join-leave-signed-out, C9: /leave typed after StateChanged{Closed},
// the room still in view, sends nothing and says F6's text (the leaveRoom
// stub stands in for the kept session). After {SignedOut} the server's
// rooms leave the view with it, so /leave meets no room and sends nothing.
func TestLeaveTypedAfterSignOut(t *testing.T) {
	m, s, rec := leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "general"})
	m.swapDraft()
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
	if m.cur != (roomRef{0, "general"}) {
		t.Fatalf("Closed: view %v", m.cur)
	}
	enterLine(m, "/leave")
	if len(rec.rooms) != 0 || m.confirm != nil || noteText(m) != "! Example Chat is not signed in: nothing sent" {
		t.Errorf("Closed: leaves %v, question %v, bar %q", rec.rooms, m.confirm != nil, noteText(m))
	}
	if len(s.cmds) != 0 {
		t.Errorf("Closed: commands %q", s.cmdTexts())
	}

	m, s, rec = leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "general"})
	m.swapDraft()
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if m.roomOf(roomRef{0, "general"}) != nil {
		t.Fatal("SignedOut: the room stays")
	}
	enterLine(m, "/leave")
	if len(rec.rooms) != 0 || m.confirm != nil || len(s.cmds) != 0 {
		t.Errorf("SignedOut: leaves %v, question %v, commands %q", rec.rooms, m.confirm != nil, s.cmdTexts())
	}
}

// The quit question that closes by itself, its last entry refused, keeps the
// timer that ends the refusal's words.
func TestQuitClosedByRefusalKeepsTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _, _ := leaveShell(Options{}, 100, 30)
		m.goTo(roomRef{0, "ops"})
		m.swapDraft()
		enterLine(m, "/leave")
		feed(m, outboxOf(leaveEntry(301, "ops", client.Queued)))
		m.quit()
		if m.confirm == nil {
			t.Fatal("not asked")
		}
		ev := client.OutboxChanged{Last: 301}
		ev.Memberships = memberMsg(301, "ops", &proto.Error{Message: client.ErrNoRooms}).ev.(client.OutboxChanged).Memberships
		cmd := m.outboxEvent(0, ev)
		if m.confirm != nil || !strings.HasPrefix(noteText(m), "could not leave #ops") {
			t.Fatalf("asked %v, bar %q", m.confirm, noteText(m))
		}
		ended := false
		var run func(tea.Cmd)
		run = func(c tea.Cmd) {
			if c == nil {
				return
			}
			switch msg := c().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case noticeTick:
				ended = ended || msg.at.Equal(m.notice.at)
			}
		}
		run(cmd)
		if !ended {
			t.Error("nothing ends the notice")
		}
	})
}
