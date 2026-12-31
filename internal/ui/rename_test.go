package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// /rename and /topic (slice M3.2a3; brief docs/briefs/M3.2a3.md;
// docs/DESIGN.md §8.15 and §8.7).

// changeRec is what the shell asked of its sessions' UpdateRoom.
type changeRec struct{ rec []changeAsked }

type changeAsked struct {
	room  string
	title *string
	desc  *string
}

// renameShell is createShell with UpdateRoom recorded, and a server frame
// that says apron 10: server 0 has rooms, history and commands, and the
// room in view is #general. A change gets key 600+n.
func renameShell(o Options, w, h int) (*Shell, *outbox, *changeRec) {
	m, s, _ := createShell(o, w, h)
	m.servers[0].apron = 10
	rec := &changeRec{}
	m.updateRoom = func(i int, room string, f client.RoomFields) (uint64, error) {
		rec.rec = append(rec.rec, changeAsked{room, f.Title, f.Description})
		return uint64(600 + len(rec.rec)), nil
	}
	return m, s, rec
}

func strp(s string) *string { return &s }

// changeEntry is a change's outbox entry of #general.
func changeEntry(key uint64, room string, f client.RoomFields, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodRoomSet, Room: room, Fields: f, State: st}
}

// changeEnd is the end of a change of server 0.
func changeEnd(key uint64, room string, holds bool, err *proto.Error) serverMsg {
	return serverMsg{0, client.OutboxChanged{RoomSets: []client.RoomSetDone{{Key: key, Room: room, Holds: holds, Err: err}}}}
}

// described gives room (of server 0) a description in the shell.
func described(m *Shell, room, desc string) {
	m.servers[0].rooms[room].desc = desc
}

// C1 (B1, B3): the title is the rest of the line, one # dropped; only the
// title is sent; in a thread, of the thread; the line is saved and the
// draft cleared.
func TestRenameQueues(t *testing.T) {
	for _, tc := range []struct{ room, line, title string }{
		{"general", "/rename vault", "vault"},
		{"general", "/rename #vault", "vault"},
		{"general", "/rename   ##va  ult  ", "#va  ult"},
		{"o2", "/rename rota", "rota"}, // a thread
	} {
		m, _, rec := renameShell(Options{}, 100, 30)
		m.cur = roomRef{0, tc.room}
		m.swapDraft()
		joinLineRun(m, tc.line)
		if len(rec.rec) != 1 || len(m.draft) != 0 {
			t.Fatalf("%q: changes %+v, draft %q", tc.line, rec.rec, string(m.draft))
		}
		c := rec.rec[0]
		if c.room != tc.room || c.title == nil || *c.title != tc.title || c.desc != nil {
			t.Errorf("%q: %+v", tc.line, c)
		}
		if h := m.historyHere(); len(h) != 1 || h[0] != strings.TrimSpace(tc.line) {
			t.Errorf("%q: history %q", tc.line, h)
		}
	}
}

// C2 (B2): the text is the rest of the line, # kept; none clears.
func TestTopicQueues(t *testing.T) {
	for _, tc := range []struct{ line, text string }{
		{"/topic pager rota", "pager rota"},
		{"/topic #ops rota", "#ops rota"},
		{"/topic   spaced  out  ", "spaced  out"},
		{"/topic", ""},
		{"/topic   ", ""},
	} {
		m, _, rec := renameShell(Options{}, 100, 30)
		described(m, "general", "x") // so a clear is not "already"
		joinLineRun(m, tc.line)
		if len(rec.rec) != 1 || len(m.draft) != 0 {
			t.Fatalf("%q: changes %+v, draft %q", tc.line, rec.rec, string(m.draft))
		}
		c := rec.rec[0]
		if c.room != "general" || c.desc == nil || *c.desc != tc.text || c.title != nil {
			t.Errorf("%q: %+v", tc.line, c)
		}
		if h := m.historyHere(); len(h) != 1 {
			t.Errorf("%q: history %q", tc.line, h)
		}
	}
}

// kept asserts that nothing was changed, the draft is as typed and the
// line is not in the history.
func changeKept(t *testing.T, m *Shell, rec *changeRec, draft string) {
	t.Helper()
	if len(rec.rec) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 {
		t.Errorf("changes %v, draft %q, history %q", rec.rec, string(m.draft), m.historyHere())
	}
}

// C3 (B1, B3): the gates, first match wins.
func TestRenameGates(t *testing.T) { changeGates(t, "/rename", "no room to rename", "rename rooms") }

func TestTopicGates(t *testing.T) {
	changeGates(t, "/topic", "no room to change the topic of", "change topics")
}

func changeGates(t *testing.T, word, noRoom, oldWords string) {
	t.Helper()
	arg := " x"
	t.Run("lacks rooms, with commands: a command", func(t *testing.T) {
		m, s, rec := renameShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "command")
		line := word + "  x"
		joinLineRun(m, line)
		if len(rec.rec) != 0 || !slices.Equal(s.cmdTexts(), []string{line}) || len(m.draft) != 0 {
			t.Errorf("changes %v, commands %q, draft %q", rec.rec, s.cmdTexts(), string(m.draft))
		}
	})
	t.Run("lacks rooms and commands", func(t *testing.T) {
		m, s, rec := renameShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history")
		joinLineRun(m, word+arg)
		if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn {
			t.Errorf("bar %q", noteText(m))
		}
		changeKept(t, m, rec, word+arg)
		if len(s.cmds) != 0 {
			t.Errorf("commands %q", s.cmdTexts())
		}
	})
	t.Run("a line break", func(t *testing.T) {
		m, _, rec := renameShell(Options{}, 100, 30)
		joinLineRun(m, word+" a\nb")
		if want := word + " takes one line"; noteText(m) != want || m.notice.st != stWarn {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		changeKept(t, m, rec, word+" a\nb")
	})
	if word == "/rename" {
		t.Run("synopsis", func(t *testing.T) {
			for _, line := range []string{"/rename", "/rename #", "/rename   # "} {
				m, _, rec := renameShell(Options{}, 100, 30)
				joinLineRun(m, line)
				if noteText(m) != "/rename <title>" || m.notice.st != stWarn {
					t.Errorf("%q: bar %q", line, noteText(m))
				}
				changeKept(t, m, rec, line)
			}
		})
	}
	t.Run("no room", func(t *testing.T) {
		m, _, rec := renameShell(Options{}, 100, 30)
		m.cur = roomRef{0, "gone"}
		m.swapDraft()
		joinLineRun(m, word+arg)
		if noteText(m) != noRoom || m.notice.st != stWarn {
			t.Errorf("bar %q, want %q", noteText(m), noRoom)
		}
		changeKept(t, m, rec, word+arg)
	})
	t.Run("signed out", func(t *testing.T) {
		m, _, rec := renameShell(Options{}, 100, 30)
		m.servers[0].signedOut = true
		joinLineRun(m, word+arg)
		if noteText(m) != "! Example Chat is not signed in: nothing sent" {
			t.Errorf("bar %q", noteText(m))
		}
		changeKept(t, m, rec, word+arg)
	})
	t.Run("too old", func(t *testing.T) {
		m, s, rec := renameShell(Options{}, 100, 30)
		m.servers[0].apron = 9
		joinLineRun(m, word+arg)
		if want := "Example Chat is too old to " + oldWords + ": nothing sent"; noteText(m) != want || m.notice.st != stWarn {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		changeKept(t, m, rec, word+arg)
		if len(s.cmds) != 0 {
			t.Errorf("sent as a command: %q", s.cmdTexts())
		}
	})
}

// changeQueued types line (a change, key 601) and lists its entry.
func changeQueued(t *testing.T, line string, f client.RoomFields) (*Shell, *outbox, *changeRec) {
	t.Helper()
	m, s, rec := renameShell(Options{}, 100, 30)
	m.cur = roomRef{0, "ops"}
	m.swapDraft()
	described(m, "ops", "pager rota")
	joinLineRun(m, line)
	if len(rec.rec) != 1 {
		t.Fatalf("%q: changes %+v, bar %q", line, rec.rec, noteText(m))
	}
	feed(m, outboxOf(changeEntry(601, "ops", f, client.Queued)))
	return m, s, rec
}

// C4 (B4): the waiting texts; counted, asked about, and no row.
func TestRoomChangeQueuedTexts(t *testing.T) {
	for _, tc := range []struct {
		line string
		f    client.RoomFields
		want string
	}{
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, "renaming #ops"},
		{"/topic on call", client.RoomFields{Description: strp("on call")}, "setting the topic of #ops"},
		{"/topic", client.RoomFields{Description: strp("")}, "clearing the topic of #ops"},
	} {
		m, _, _ := changeQueued(t, tc.line, tc.f)
		if want := tc.want + m.glyphs().ell; noteText(m) != want || m.notice.st != stPlain {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, want)
		}
		if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
			t.Errorf("%q: bar %q", tc.line, bar)
		}
		keys(m, "ctrl+c")
		if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
			t.Errorf("%q: quit question %+v", tc.line, m.confirm)
		}
		for _, ref := range []roomRef{{0, "general"}, {0, "ops"}, {0, ""}} {
			if got := m.postsAt(ref); len(got) != 0 {
				t.Errorf("rows at %v: %+v", ref, got)
			}
		}
	}
}

// C5 (B4): the done texts.
func TestRoomChangeDoneTexts(t *testing.T) {
	for _, tc := range []struct {
		line string
		f    client.RoomFields
		want string
	}{
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, "renamed #ops to #incidents"},
		{"/topic on call", client.RoomFields{Description: strp("on call")}, "set the topic of #ops to on call"},
		{"/topic", client.RoomFields{Description: strp("")}, "cleared the topic of #ops (was: pager rota)"},
	} {
		m, _, _ := changeQueued(t, tc.line, tc.f)
		feed(m, changeEnd(601, "ops", false, nil), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stFaint {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, tc.want)
		}
		feed(m, noticeTick{m.notice.at})
		if m.notice != nil {
			t.Errorf("%q: the notice stays: %q", tc.line, noteText(m))
		}
	}
	// A private room keeps its lock; the new name as the sidebar draws it.
	m, _, rec := renameShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "sec", Title: "secrets", Private: true}))
	m.cur = roomRef{0, "sec"}
	m.swapDraft()
	joinLineRun(m, "/rename vault")
	feed(m, changeEnd(601, "sec", false, nil), outboxOf())
	if want := "renamed 🔒 secrets to 🔒 vault"; noteText(m) != want || len(rec.rec) != 1 {
		t.Errorf("private: bar %q, want %q", noteText(m), want)
	}
	// A thread, with its full name.
	m, _, _ = renameShell(Options{}, 100, 30)
	m.cur = roomRef{0, "o2"}
	m.swapDraft()
	joinLineRun(m, "/rename rota")
	feed(m, changeEnd(601, "o2", false, nil), outboxOf())
	sub := m.glyphs().sub
	if want := "renamed #ops" + sub + "pager rota to #ops" + sub + "rota"; noteText(m) != want {
		t.Errorf("thread: bar %q, want %q", noteText(m), want)
	}
}

// C6 (B5): a typed value or old description over 40 cells is cut; line
// breaks become spaces; a description of a frame's size is read only up
// to a bounded prefix.
func TestRoomChangeCutTexts(t *testing.T) {
	m, _, _ := renameShell(Options{}, 100, 30)
	ell := m.glyphs().ell
	long := strings.Repeat("a", 60)
	if got := m.cutWords(long).String(); got != strings.Repeat("a", 39)+ell {
		t.Errorf("cut %q", got)
	}
	if got := m.cutWords("one\ntwo\r\nthree").String(); got != "one two  three" && got != "one two three" {
		t.Errorf("breaks %q", got)
	}
	if got := m.cutWords("short").String(); got != "short" {
		t.Errorf("short %q", got)
	}
	// A prefix is read: what lies past it never shows, and a big one
	// ends as a short one does.
	big := strings.Repeat("a", changePrefix) + "ZZZ" + strings.Repeat("b", proto.MaxFrameSize)
	got := m.cutWords(big).String()
	if strings.Contains(got, "Z") || !strings.HasSuffix(got, ell) || len([]rune(got)) > changeCut {
		t.Errorf("big %q", got)
	}
	// A multi-byte character at the cut is not split.
	got = m.cutWords(strings.Repeat("é", changePrefix)).String()
	if strings.ContainsRune(got, '�') {
		t.Errorf("split %q", got)
	}
	// Nor a three-byte one, whose cut is not on a four-byte boundary:
	// the text still fills the 40 cells.
	for _, c := range []string{"中", "…", "日a"} {
		got := m.cutWords(strings.Repeat(c, changePrefix))
		if strings.ContainsRune(got.String(), '�') || got.Width() < changeCut-1 {
			t.Errorf("%q: cut to %q, %d cells", c, got, got.Width())
		}
	}
	// In the done text, with the line's.
	m, _, _ = renameShell(Options{}, 100, 30)
	described(m, "general", big)
	joinLineRun(m, "/topic "+long)
	feed(m, outboxOf(changeEntry(601, "general", client.RoomFields{Description: &long}, client.Queued)), changeEnd(601, "general", false, nil), outboxOf())
	if want := "set the topic of #general to " + strings.Repeat("a", 39) + ell; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	m, _, _ = renameShell(Options{}, 100, 30)
	described(m, "general", big)
	joinLineRun(m, "/topic")
	feed(m, changeEnd(601, "general", false, nil), outboxOf())
	if want := "cleared the topic of #general (was: " + strings.Repeat("a", 39) + ell + ")"; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}

// C7 (B6; N142): the value held already says so, nothing queued, the line
// saved; a change that ended with Holds says the same.
func TestN142_RenameAlreadyHeld(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"/rename general", "#general already has that name; nothing sent"},
		{"/rename #general", "#general already has that name; nothing sent"},
		{"/topic on call", "#general already has that topic; nothing sent"},
		{"/topic", "#general already has no topic; nothing sent"},
	} {
		m, _, rec := renameShell(Options{}, 100, 30)
		described(m, "general", "on call")
		if tc.line == "/topic" {
			described(m, "general", "")
		}
		joinLineRun(m, tc.line)
		if noteText(m) != tc.want || m.notice.st != stFaint || len(rec.rec) != 0 || len(m.draft) != 0 || len(m.historyHere()) != 1 {
			t.Errorf("%q: bar %q (%v), changes %v, draft %q, history %q", tc.line, noteText(m), m.notice.st, rec.rec, string(m.draft), m.historyHere())
		}
	}
	// An exact comparison.
	m, _, rec := renameShell(Options{}, 100, 30)
	joinLineRun(m, "/rename General")
	if len(rec.rec) != 1 {
		t.Errorf("a different case was held: %v", rec.rec)
	}
	// Holds at the end.
	for _, tc := range []struct{ line, want string }{
		{"/rename incidents", "#ops already has that name; nothing sent"},
		{"/topic on call", "#ops already has that topic; nothing sent"},
		{"/topic", "#ops already has no topic; nothing sent"},
	} {
		m, _, _ := changeQueued(t, tc.line, client.RoomFields{})
		feed(m, changeEnd(601, "ops", true, nil), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stFaint {
			t.Errorf("%q: Holds: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
	}
}

// C7 (B6; N142): the check at typing trusts the value held only while the
// server is live and its room list came on this connection, as the
// client's own check does; otherwise the change is queued, even with the
// value held, and that check decides when its turn comes.
func TestN142_RenameQueuedWhenNotListed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		state  client.State
		listed bool
	}{
		{"offline", client.Backoff, true},
		{"connecting", client.Connecting, false},
		{"live, not listed yet", client.Live, false},
	} {
		for _, line := range []string{"/rename general", "/topic on call", "/topic"} {
			m, _, rec := renameShell(Options{}, 100, 30)
			described(m, "general", "on call")
			if line == "/topic" {
				described(m, "general", "")
			}
			m.servers[0].state, m.servers[0].listed = tc.state, tc.listed
			joinLineRun(m, line)
			if len(rec.rec) != 1 || strings.Contains(noteText(m), "already") || len(m.draft) != 0 {
				t.Errorf("%s, %q: changes %v, bar %q, draft %q", tc.name, line, rec.rec, noteText(m), string(m.draft))
			}
		}
	}
}

// C8 (B7): behind a waiting change of the same field of the same room, the
// held value is queued; another field or room does not hold the check.
func TestRoomChangeQueuedBehindWaiting(t *testing.T) {
	m, _, rec := renameShell(Options{}, 100, 30)
	described(m, "general", "on call")
	joinLineRun(m, "/topic other") // waits in the shell's notes
	joinLineRun(m, "/topic on call")
	if len(rec.rec) != 2 || *rec.rec[1].desc != "on call" {
		t.Errorf("a line behind a waiting one: %+v", rec.rec)
	}
	// The same in the outbox.
	m, _, rec = renameShell(Options{}, 100, 30)
	described(m, "general", "on call")
	m.servers[0].outbox = []client.OutboxEntry{changeEntry(1, "general", client.RoomFields{Description: strp("x")}, client.Queued)}
	joinLineRun(m, "/topic on call")
	if len(rec.rec) != 1 {
		t.Errorf("outbox: %+v", rec.rec)
	}
	// Another field, another room: the check holds.
	m, _, rec = renameShell(Options{}, 100, 30)
	described(m, "general", "on call")
	m.servers[0].outbox = []client.OutboxEntry{
		changeEntry(1, "general", client.RoomFields{Title: strp("x")}, client.Queued),
		changeEntry(2, "ops", client.RoomFields{Description: strp("x")}, client.Queued),
	}
	joinLineRun(m, "/topic on call")
	if len(rec.rec) != 0 || noteText(m) != "#general already has that topic; nothing sent" {
		t.Errorf("changes %+v, bar %q", rec.rec, noteText(m))
	}
}

// C9, C10 (B8 to B10; N146): the server's error, no rooms, unsupported.
func TestRoomChangeErrors(t *testing.T) {
	for _, tc := range []struct {
		line string
		f    client.RoomFields
		err  *proto.Error
		want string
	}{
		// A server's error is a refusal's box, `title||reason`.
		{"/rename x", client.RoomFields{Title: strp("x")}, &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}, "not renamed: #ops||Example Chat: Not an owner"},
		{"/topic x", client.RoomFields{Description: strp("x")}, &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}, "topic not changed: #ops||Example Chat: Not an owner"},
		{"/topic", client.RoomFields{Description: strp("")}, &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}, "topic not changed: #ops||Example Chat: Not an owner"},
		{"/rename x", client.RoomFields{Title: strp("x")}, &proto.Error{Message: client.ErrNoRooms}, "could not rename #ops: Example Chat has no rooms"},
		{"/topic x", client.RoomFields{Description: strp("x")}, &proto.Error{Message: client.ErrNoRooms}, "could not set the topic of #ops: Example Chat has no rooms"},
		{"/topic", client.RoomFields{Description: strp("")}, &proto.Error{Message: client.ErrNoRooms}, "could not clear the topic of #ops: Example Chat has no rooms"},
		{"/rename x", client.RoomFields{Title: strp("x")}, &proto.Error{Code: proto.CodeUnsupported}, "not renamed: #ops||Example Chat cannot rename rooms"},
		{"/topic x", client.RoomFields{Description: strp("x")}, &proto.Error{Code: proto.CodeUnsupported}, "topic not changed: #ops||Example Chat cannot change topics"},
		{"/topic", client.RoomFields{Description: strp("")}, &proto.Error{Code: proto.CodeUnsupported}, "topic not changed: #ops||Example Chat cannot change topics"},
	} {
		m, _, rec := changeQueued(t, tc.line, tc.f)
		feed(m, changeEnd(601, "ops", false, tc.err), outboxOf())
		if tc.err.Code != 0 {
			if got := refusals(m); !slices.Equal(got, []string{tc.want}) || m.notice != nil || len(rec.rec) != 1 {
				t.Errorf("%q: boxes %q, bar %q, want %q", tc.line, got, noteText(m), tc.want)
			}
		} else if noteText(m) != tc.want || m.notice.st != stWarn || len(rec.rec) != 1 {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
	}
}

// C11 (B11; N158): apron 9, or none, refuses at typing; 10 queues; a change
// ended with ErrOldServer has words.
func TestN158_RenameTopicOldServer(t *testing.T) {
	for _, apron := range []int{0, 9} {
		for _, line := range []string{"/rename x", "/topic x"} {
			m, s, rec := renameShell(Options{}, 100, 30)
			m.servers[0].apron = apron
			joinLineRun(m, line)
			want := "Example Chat is too old to rename rooms: nothing sent"
			if strings.HasPrefix(line, "/topic") {
				want = "Example Chat is too old to change topics: nothing sent"
			}
			if noteText(m) != want || m.notice.st != stWarn || len(s.cmds) != 0 {
				t.Errorf("apron %d %q: bar %q", apron, line, noteText(m))
			}
			changeKept(t, m, rec, line)
		}
	}
	m, _, rec := renameShell(Options{}, 100, 30)
	joinLineRun(m, "/rename x")
	if len(rec.rec) != 1 {
		t.Errorf("apron 10: %+v", rec.rec)
	}
	for _, tc := range []struct {
		line string
		f    client.RoomFields
		want string
	}{
		{"/rename x", client.RoomFields{Title: strp("x")}, "could not rename #ops: Example Chat is too old to rename rooms"},
		{"/topic x", client.RoomFields{Description: strp("x")}, "could not set the topic of #ops: Example Chat is too old to change topics"},
		{"/topic", client.RoomFields{Description: strp("")}, "could not clear the topic of #ops: Example Chat is too old to change topics"},
	} {
		m, _, _ := changeQueued(t, tc.line, tc.f)
		feed(m, changeEnd(601, "ops", false, &proto.Error{Message: client.ErrOldServer}), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
	}
}

// C12 (B12): a failed change entry.
func TestRoomChangeFailed(t *testing.T) {
	rate := client.Failure{Cause: client.RateLimited}
	for _, tc := range []struct {
		line  string
		f     client.RoomFields
		fail  client.Failure
		maybe bool
		want  string
	}{
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, client.Failure{Cause: client.NoRoomsCapability}, true,
			"/rename #incidents failed: Example Chat is too old for that now; it may have changed already; it is in the input history"},
		// Written, and unknown whether it was done: that comes first, so the
		// bar shows it before it cuts the line.
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, client.Failure{Cause: client.InvalidReply}, true,
			"/rename #incidents failed: it may have changed already: the server's answer was not understood; it is in the input history"},
		{"/topic x", client.RoomFields{Description: strp("x")}, client.Failure{Cause: client.OtherUser}, true,
			"/topic x failed: it may have changed already: signed in as another user; it is in the input history"},
		{"/topic", client.RoomFields{Description: strp("")}, client.Failure{Cause: client.OtherUser, SameAccount: true}, true,
			"/topic failed: it may have changed already: your account's user id changed; it is in the input history"},
		// Never written: not done.
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, client.Failure{Cause: client.OtherUser}, false,
			"/rename #incidents failed: signed in as another user; it is in the input history"},
		// Expired only after the check did not find exactly that value.
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, client.Failure{Cause: client.Expired}, true,
			"/rename #incidents failed: may not have been sent: no answer before the connection dropped; it is in the input history"},
	} {
		m, s, _ := changeQueued(t, tc.line, tc.f)
		e := failedWith(changeEntry(601, "ops", tc.f, client.Failed), tc.fail, tc.maybe)
		feed(m, outboxOf(e))
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
		if !slices.Equal(s.discards, []uint64{601}) || len(m.servers[0].outbox) != 0 {
			t.Errorf("%q: discards %v, outbox %v", tc.line, s.discards, m.servers[0].outbox)
		}
		if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
			t.Errorf("%q: still counts: %q", tc.line, bar)
		}
		if bar := linePlain(m.status(80)); strings.Contains(tc.want, "failed: it may") && !strings.Contains(bar, "it may have changed already") {
			t.Errorf("%q: cut at 80 columns: %q", tc.line, bar)
		}
		if p := m.postsAt(roomRef{0, "ops"}); len(p) != 0 {
			t.Errorf("%q: rows %v", tc.line, p)
		}
	}
	// The third retry_after is a refusal's box.
	for _, tc := range []struct {
		line  string
		f     client.RoomFields
		title string
	}{
		{"/rename incidents", client.RoomFields{Title: strp("incidents")}, "not renamed: #ops"},
		{"/topic x", client.RoomFields{Description: strp("pager rota")}, "topic not changed: #ops"},
		{"/topic", client.RoomFields{Description: strp("")}, "topic not changed: #ops"},
	} {
		m, s, _ := changeQueued(t, tc.line, tc.f)
		feed(m, outboxOf(failedWith(changeEntry(601, "ops", tc.f, client.Failed), rate, false)))
		want := []string{tc.title + "||rate limited three times in a row"}
		if got := refusals(m); !slices.Equal(got, want) || m.notice != nil || !slices.Equal(s.discards, []uint64{601}) {
			t.Errorf("%q: boxes %q, bar %q, discards %v", tc.line, got, noteText(m), s.discards)
		}
	}
	// A lost reply, and the server without rooms now.
	m, _, _ := changeQueued(t, "/topic x", client.RoomFields{Description: strp("x")})
	m.servers[0].hasRooms = false
	feed(m, outboxOf(failedWith(changeEntry(601, "ops", client.RoomFields{Description: strp("x")}, client.Failed), client.Failure{Cause: client.NoRoomsCapability}, true)))
	if want := "/topic x failed: this server has no rooms now; it may have changed already; it is in the input history"; noteText(m) != want {
		t.Errorf("no rooms: bar %q, want %q", noteText(m), want)
	}
	if m.did(changeEntry(1, "ops", client.RoomFields{Title: strp("x")}, client.Failed)) != "changed" {
		t.Error("did")
	}
	// A member entry has its own line since M3.2a4 (TestInviteRemoveFailed).
	m, s, _ := renameShell(Options{}, 100, 30)
	add := client.OutboxEntry{Key: 701, Method: proto.MethodRoomJoin, Room: "ops", User: "u_bob", State: client.Failed, Failure: &rate}
	feed(m, outboxOf(add))
	if got := refusals(m); !slices.Equal(s.discards, []uint64{701}) || len(got) != 1 || !strings.HasPrefix(got[0], "not added: @u_bob|to #ops|") {
		t.Errorf("member: discards %v, boxes %q", s.discards, got)
	}
}

// C13 (B13): a room's description is drawn nowhere.
func TestRoomDescriptionNotDrawn(t *testing.T) {
	m, _, _ := renameShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "general", Title: "general", Description: "UNIQUE-DESC"}))
	if r := m.roomOf(roomRef{0, "general"}); r == nil || r.desc != "UNIQUE-DESC" {
		t.Fatalf("room %+v", r)
	}
	for _, f := range []func(){func() {}, func() { keys(m, "ctrl+k") }, func() { keys(m, "esc"); keys(m, "?") }} {
		f()
		if strings.Contains(plainScreen(m), "UNIQUE-DESC") {
			t.Fatalf("drawn:\n%s", plainScreen(m))
		}
	}
}

// C14 (B14; N116): /rename and /topic run here with rooms and while it is
// not known; //topic sends a message.
func TestN116_RenameTopicLocal(t *testing.T) {
	m, s, rec := renameShell(Options{}, 100, 30)
	joinLineRun(m, "/rename ops")
	joinLineRun(m, "/topic about ops")
	if len(s.cmds) != 0 || len(rec.rec) != 2 {
		t.Errorf("commands %q, changes %v", s.cmdTexts(), rec.rec)
	}
	joinLineRun(m, "//topic about ops")
	if len(s.cmds) != 0 || !slices.Equal(s.texts(), []string{"/topic about ops"}) || len(rec.rec) != 2 {
		t.Errorf("commands %q, posts %q, changes %v", s.cmdTexts(), s.texts(), rec.rec)
	}
	m, s, rec = renameShell(Options{}, 100, 30)
	m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
	joinLineRun(m, "/rename ops")
	joinLineRun(m, "/topic about ops")
	if len(s.cmds) != 0 || len(rec.rec) != 2 {
		t.Errorf("unknown: commands %q, changes %v", s.cmdTexts(), rec.rec)
	}
}

// C16 (S-M11): hostile.All in the typed title and topic, in the room's held
// description and title and in the server's error is drawn sanitized, with
// a marker, in every text.
func TestRoomChangeHostileText(t *testing.T) {
	check := func(what, text string) {
		t.Helper()
		if strings.ContainsAny(text, "\x1b\x07\u202e\u009b") || !strings.Contains(text, "�") {
			t.Errorf("%s: %q", what, text)
		}
	}
	h := "x" + hostile.All
	for _, tc := range []struct {
		name, line string
		f          client.RoomFields
	}{
		{"rename", "/rename " + h, client.RoomFields{Title: &h}},
		{"topic", "/topic " + h, client.RoomFields{Description: &h}},
		{"clear", "/topic", client.RoomFields{Description: strp("")}},
	} {
		m, _, _ := renameShell(Options{}, 100, 30)
		feed(m, roomsPut(0, client.Room{ID: "general", Title: h, Description: h}))
		joinLineRun(m, tc.line)
		if tc.name != "rename" {
			check(tc.name+": waiting", noteText(m))
		}
		feed(m, outboxOf(changeEntry(601, "general", tc.f, client.Queued)))
		feed(m, changeEnd(601, "general", false, nil), outboxOf())
		check(tc.name+": done", noteText(m))
		// Held already: the room's own value.
		m, _, _ = renameShell(Options{}, 100, 30)
		feed(m, roomsPut(0, client.Room{ID: "general", Title: h, Description: h}))
		joinLineRun(m, tc.line)
		feed(m, changeEnd(601, "general", true, nil), outboxOf())
		check(tc.name+": held", noteText(m))
		// The server's error, and the failed entry.
		m, _, _ = renameShell(Options{}, 100, 30)
		feed(m, roomsPut(0, client.Room{ID: "general", Title: h, Description: h}))
		joinLineRun(m, tc.line)
		feed(m, outboxOf(changeEntry(601, "general", tc.f, client.Queued)),
			changeEnd(601, "general", false, &proto.Error{Code: proto.CodeDenied, Message: hostile.All}), outboxOf())
		check(tc.name+": refused", strings.Join(refusals(m), ""))
		m, _, _ = renameShell(Options{}, 100, 30)
		joinLineRun(m, tc.line)
		feed(m, outboxOf(failedWith(changeEntry(601, "general", tc.f, client.Failed), client.Failure{Cause: client.RateLimited}, false)))
		// The third retry_after's box names the room, not the line typed.
		hostile.Check(t, tc.name+": rate limited", strings.Join(refusals(m), ""), nil)
	}
}

// B5 (STANDARDS, Go: a cut to a width has a property test): cutWords over
// random text of every length around changePrefix, with wide and
// multi-byte runes and line breaks: never wider than changeCut, never a
// split character, unchanged when it fits, a prefix of the text, and
// when cut, ending in the ellipsis with the cells filled but for a wide
// rune's.
func TestCutWordsProperty(t *testing.T) {
	m, _, _ := renameShell(Options{}, 100, 30)
	ell := m.glyphs().ell
	r := rand.New(rand.NewPCG(3, 2))
	parts := []string{"a", "ops", "日本語", "🙂", "é", " ", "\n", "…", "ｗｉｄｅ", strings.Repeat("z", 40)}
	for range 3000 {
		var b strings.Builder
		for range r.IntN(80) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		raw := b.String()
		text := sanitize.Line(raw)
		got := m.cutWords(raw)
		cut := strings.TrimSuffix(got.String(), ell)
		switch {
		case got.Width() > changeCut:
			t.Fatalf("%q: %q is %d cells", raw, got, got.Width())
		case strings.ContainsRune(got.String(), '\uFFFD'):
			t.Fatalf("%q: %q splits a character", raw, got)
		case len(raw) <= changePrefix && text.Width() <= changeCut && got != text:
			t.Fatalf("%q: changed to %q", raw, got)
		case !strings.HasPrefix(text.String(), cut):
			t.Fatalf("%q: %q is no prefix", raw, got)
		case text.Width() > changeCut && (!strings.HasSuffix(got.String(), ell) || got.Width() < changeCut-1):
			t.Fatalf("%q: cut to %q, %d cells", raw, got, got.Width())
		}
	}
}

// nameOf draws a thread whose parent the shell does not hold with its
// own name, as roomNameTitled did before it shared nameOf (B4).
func TestNameOfThreadWithoutParent(t *testing.T) {
	m, _, _ := renameShell(Options{}, 100, 30)
	r := &room{id: "t1", title: "standup", parent: "gone"}
	got := m.nameOf(0, r, true).String()
	if want := r.label(m.glyphs(), false).String(); got != want {
		t.Errorf("name %q, want %q", got, want)
	}
}
