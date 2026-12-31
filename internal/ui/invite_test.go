package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// /invite and /remove (slice M3.2a4; brief docs/briefs/M3.2a4.md): an add
// of someone to, or a remove from, the room in view, by user_id.

type memberAsked struct {
	room, user string
	add        bool
}

type memberRec struct{ rec []memberAsked }

// inviteShell is createShell with AddMember and RemoveMember recorded and
// a server frame that says apron 11: server 0 has rooms, history and
// commands, you are "lars", and the room in view is #general. A write gets
// key 700+n.
func inviteShell(o Options, w, h int) (*Shell, *outbox, *memberRec) {
	m, s, _ := createShell(o, w, h)
	m.servers[0].apron = 11
	rec := &memberRec{}
	m.writeMember = func(i int, room, user string, add bool) (uint64, error) {
		rec.rec = append(rec.rec, memberAsked{room, user, add})
		return uint64(700 + len(rec.rec)), nil
	}
	return m, s, rec
}

// inviteKept asserts that nothing was written, the draft is as typed and
// the line is not in the history.
func inviteKept(t *testing.T, m *Shell, rec *memberRec, draft string) {
	t.Helper()
	if len(rec.rec) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 {
		t.Errorf("writes %v, draft %q, history %q", rec.rec, string(m.draft), m.historyHere())
	}
}

// memberEntry is an add's or remove's outbox entry of room ops.
func memberEntry(key uint64, add bool, user string, st client.EntryState) client.OutboxEntry {
	method := proto.MethodRoomLeave
	if add {
		method = proto.MethodRoomJoin
	}
	return client.OutboxEntry{Key: key, Method: method, Room: "ops", User: user, State: st}
}

// memberEnd is the end of an add or remove of server 0.
func memberEnd(key uint64, add bool, user string, err *proto.Error) serverMsg {
	return serverMsg{0, client.OutboxChanged{Members: []client.MemberDone{{Key: key, Room: "ops", User: user, Add: add, Err: err}}}}
}

// inviteQueued types line in #ops and lists its entry (key 701).
func inviteQueued(t *testing.T, line string) (*Shell, *outbox, *memberRec) {
	t.Helper()
	m, s, rec := inviteShell(Options{}, 100, 30)
	m.cur = roomRef{0, "ops"}
	m.swapDraft()
	joinLineRun(m, line)
	if len(rec.rec) != 1 {
		t.Fatalf("%q: writes %+v, bar %q", line, rec.rec, noteText(m))
	}
	f := rec.rec[0]
	feed(m, outboxOf(memberEntry(701, f.add, f.user, client.Queued)))
	return m, s, rec
}

// C1, C6, C7, C15 (B2, B3, B9): the add and the remove are queued with a
// room in view, also a thread, a member, offline and before the first
// server frame; saved, the draft cleared, counted, asked about at quit,
// and no row.
func TestInviteRemoveQueues(t *testing.T) {
	for _, tc := range []struct {
		room, line, want string
		add              bool
		bar              string
	}{
		{"ops", "/invite @carol", "carol", true, "adding carol to #ops"},
		{"ops", "/remove @carol", "carol", false, "removing carol from #ops"},
		{"general", "/invite carol", "carol", true, "adding carol to #general"},
		{"o2", "/invite @carol", "carol", true, "adding carol to #ops" + "SUB" + "pager rota"}, // a thread
		{"ops", "/remove @lars2", "lars2", false, "removing lars2 from #ops"},                  // not a member held, no check (B9)
	} {
		m, _, rec := inviteShell(Options{}, 100, 30)
		m.cur = roomRef{0, tc.room}
		m.swapDraft()
		joinLineRun(m, tc.line)
		if want := []memberAsked{{tc.room, tc.want, tc.add}}; !slices.Equal(rec.rec, want) || len(m.draft) != 0 {
			t.Fatalf("%q: writes %+v, draft %q", tc.line, rec.rec, string(m.draft))
		}
		if h := m.historyHere(); len(h) != 1 || h[0] != tc.line {
			t.Errorf("%q: history %q", tc.line, h)
		}
		bar := strings.Replace(tc.bar, "SUB", m.glyphs().sub, 1) + m.glyphs().ell
		if noteText(m) != bar || m.notice.st != stPlain {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, bar)
		}
		feed(m, outboxOf(memberEntry(701, tc.add, tc.want, client.Queued)))
		if b := linePlain(m.status(100)); !strings.Contains(b, "1 unsent") {
			t.Errorf("%q: bar %q", tc.line, b)
		}
		keys(m, "ctrl+c")
		if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
			t.Errorf("%q: quit question %+v", tc.line, m.confirm)
		}
		for _, ref := range []roomRef{{0, "general"}, {0, "ops"}, {0, tc.room}, {0, ""}} {
			if got := m.postsAt(ref); len(got) != 0 {
				t.Errorf("rows at %v: %+v", ref, got)
			}
		}
	}
	// A member the shell holds, and a connection that is not live, and a
	// server whose frame is not known yet: queued as well.
	for _, mod := range []func(m *Shell){
		func(m *Shell) {
			// B9: carol is a member the shell holds; no check.
			m.roomOf(roomRef{0, "general"}).people = &client.People{Known: true, Others: []client.Person{{UserID: "carol", Name: "Carol"}}}
		},
		func(m *Shell) { m.servers[0].state = client.Connecting },
		func(m *Shell) {
			m.servers[0].hasCommandKnown, m.servers[0].hasRooms, m.servers[0].apron = false, false, 0
		},
	} {
		m, _, rec := inviteShell(Options{}, 100, 30)
		mod(m)
		joinLineRun(m, "/invite @carol")
		if len(rec.rec) != 1 || len(m.draft) != 0 {
			t.Errorf("writes %+v, bar %q", rec.rec, noteText(m))
		}
	}
}

// B8 as worded: /remove of yourself is caught by the server's youID, so
// while it is not known yet (no sign-in in this run) the line is queued as
// any remove; the server answers. No room is in view before a sign-in,
// so the case is not reached; kept as is (the user, 2026-12-19).
func TestInviteRemoveSelfYouIDUnknown(t *testing.T) {
	m, _, rec := inviteShell(Options{}, 100, 30)
	m.servers[0].youID = ""
	joinLineRun(m, "/remove @lars")
	if want := []memberAsked{{"general", "lars", false}}; !slices.Equal(rec.rec, want) || len(m.draft) != 0 {
		t.Errorf("writes %+v, draft %q, bar %q", rec.rec, string(m.draft), noteText(m))
	}
}

// C2, C3 (B1): one leading @, spaces at either end; none, or @ alone, says
// the synopsis.
func TestInviteArgument(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"/invite carol", "carol"},
		{"/invite @carol", "carol"},
		{"/invite   @carol   ", "carol"},
		{"/invite @@x", "@x"},
		{"/invite   carol_1-2:3", "carol_1-2:3"},
	} {
		m, _, rec := inviteShell(Options{}, 100, 30)
		joinLineRun(m, tc.line)
		if want := []memberAsked{{"general", tc.want, true}}; !slices.Equal(rec.rec, want) {
			t.Errorf("%q: writes %+v, bar %q", tc.line, rec.rec, noteText(m))
		}
	}
	for _, word := range []string{"/invite", "/remove"} {
		for _, arg := range []string{"", " ", " @", "  @  ", "\t@"} {
			m, _, rec := inviteShell(Options{}, 100, 30)
			line := word + arg
			joinLineRun(m, line)
			if noteText(m) != word+" @user" || m.notice.st != stWarn {
				t.Errorf("%q: bar %q (%v)", line, noteText(m), m.notice.st)
			}
			inviteKept(t, m, rec, line)
		}
	}
}

// C4, C5, C14 (B2, B8): the gates, first match wins, each with its text
// and the draft kept.
func TestInviteGates(t *testing.T) {
	for _, word := range []string{"/invite", "/remove"} {
		add := word == "/invite"
		noRoom, oldWords := "no room to add people to", "add people to rooms"
		if !add {
			noRoom, oldWords = "no room to remove people from", "remove people from rooms"
		}
		arg := " @carol"
		t.Run(word+" lacks rooms, with commands: a command", func(t *testing.T) {
			m, s, rec := inviteShell(Options{}, 100, 30)
			srvFrame(m, 0, "Example Chat", "history", "command")
			joinLineRun(m, word+"  @carol")
			if len(rec.rec) != 0 || !slices.Equal(s.cmdTexts(), []string{word + "  @carol"}) || len(m.draft) != 0 {
				t.Errorf("writes %v, commands %q, draft %q", rec.rec, s.cmdTexts(), string(m.draft))
			}
		})
		t.Run(word+" lacks rooms and commands", func(t *testing.T) {
			m, s, rec := inviteShell(Options{}, 100, 30)
			srvFrame(m, 0, "Example Chat", "history")
			joinLineRun(m, word+arg)
			if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn || len(s.cmds) != 0 {
				t.Errorf("bar %q, commands %q", noteText(m), s.cmdTexts())
			}
			inviteKept(t, m, rec, word+arg)
		})
		t.Run(word+" a line break", func(t *testing.T) {
			m, _, rec := inviteShell(Options{}, 100, 30)
			joinLineRun(m, word+" a\nb")
			if want := word + " takes one line"; noteText(m) != want || m.notice.st != stWarn {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
			inviteKept(t, m, rec, word+" a\nb")
		})
		t.Run(word+" no argument first", func(t *testing.T) {
			m, _, rec := inviteShell(Options{}, 100, 30)
			m.cur = roomRef{0, "gone"}
			m.swapDraft()
			joinLineRun(m, word)
			if noteText(m) != word+" @user" {
				t.Errorf("bar %q", noteText(m))
			}
			inviteKept(t, m, rec, word)
		})
		t.Run(word+" no room", func(t *testing.T) {
			m, _, rec := inviteShell(Options{}, 100, 30)
			m.cur = roomRef{0, "gone"}
			m.swapDraft()
			joinLineRun(m, word+arg)
			if noteText(m) != noRoom || m.notice.st != stWarn {
				t.Errorf("bar %q, want %q", noteText(m), noRoom)
			}
			inviteKept(t, m, rec, word+arg)
		})
		for name, mod := range map[string]func(s *server){
			"signed out": func(s *server) { s.signedOut = true },
			"closed":     func(s *server) { s.state = client.Closed },
		} {
			t.Run(word+" "+name, func(t *testing.T) {
				m, _, rec := inviteShell(Options{}, 100, 30)
				mod(&m.servers[0])
				joinLineRun(m, word+arg)
				if noteText(m) != "! Example Chat is not signed in: nothing sent" {
					t.Errorf("bar %q", noteText(m))
				}
				inviteKept(t, m, rec, word+arg)
			})
		}
		t.Run(word+" too old", func(t *testing.T) {
			m, s, rec := inviteShell(Options{}, 100, 30)
			m.servers[0].apron = 6
			joinLineRun(m, word+arg)
			if want := "Example Chat is too old to " + oldWords + ": nothing sent"; noteText(m) != want || m.notice.st != stWarn || len(s.cmds) != 0 {
				t.Errorf("bar %q, want %q", noteText(m), want)
			}
			inviteKept(t, m, rec, word+arg)
		})
		t.Run(word+" not a valid ID", func(t *testing.T) {
			m, _, rec := inviteShell(Options{}, 100, 30)
			joinLineRun(m, word+" @Bob Smith")
			if noteText(m) != "no one here is called @Bob Smith" || m.notice.st != stWarn {
				t.Errorf("bar %q", noteText(m))
			}
			inviteKept(t, m, rec, word+" @Bob Smith")
		})
	}
	t.Run("too old before an invalid ID", func(t *testing.T) {
		m, _, _ := inviteShell(Options{}, 100, 30)
		m.servers[0].apron = 0
		joinLineRun(m, "/invite @Bob Smith")
		if want := "Example Chat is too old to add people to rooms: nothing sent"; noteText(m) != want {
			t.Errorf("bar %q", noteText(m))
		}
	})
	t.Run("yourself", func(t *testing.T) {
		m, _, rec := inviteShell(Options{}, 100, 30)
		if m.servers[0].youID != "lars" {
			t.Fatalf("you %q", m.servers[0].youID)
		}
		joinLineRun(m, "/remove @lars")
		if noteText(m) != "/leave leaves the room" || m.notice.st != stWarn {
			t.Errorf("bar %q", noteText(m))
		}
		inviteKept(t, m, rec, "/remove @lars")
		joinLineRun(m, "/invite @lars")
		if want := []memberAsked{{"general", "lars", true}}; !slices.Equal(rec.rec, want) {
			t.Errorf("an invite of yourself: writes %+v, bar %q", rec.rec, noteText(m))
		}
	})
	t.Run("a refusal of the write", func(t *testing.T) {
		m, _, rec := inviteShell(Options{}, 100, 30)
		m.writeMember = func(int, string, string, bool) (uint64, error) { return 0, &proto.TooLargeError{} }
		joinLineRun(m, "/invite @carol")
		if !strings.HasPrefix(noteText(m), "! not sent: ") || string(m.draft) != "/invite @carol" || len(m.historyHere()) != 0 || len(rec.rec) != 0 {
			t.Errorf("bar %q, draft %q", noteText(m), string(m.draft))
		}
	})
}

// C8, C10, C11, C20 (B3, B5, B13): the done texts, dim, and the errors, a
// warning, with the message sanitized; nothing is drawn in the pane.
func TestInviteRemoveDone(t *testing.T) {
	denied := &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}
	for _, tc := range []struct {
		line string
		err  *proto.Error
		want string
		st   style
	}{
		{"/invite @carol", nil, "added carol to #ops", stFaint},
		{"/remove @carol", nil, "removed carol from #ops", stFaint},
		// A server's error is a refusal's box, not a bar's words.
		{"/invite @carol", denied, "not added: @carol|to #ops|Example Chat: Not an owner", stWarn},
		{"/remove @carol", denied, "not removed: @carol|from #ops|Example Chat: Not an owner", stWarn},
		{"/invite @carol", &proto.Error{Code: proto.CodeDenied}, "not added: @carol|to #ops|Example Chat: (" + (&proto.Error{Code: proto.CodeDenied}).Name() + ")", stWarn},
		{"/invite @carol", &proto.Error{Message: client.ErrNoRooms}, "could not add carol to #ops: Example Chat has no rooms", stWarn},
		{"/remove @carol", &proto.Error{Message: client.ErrNoRooms}, "could not remove carol from #ops: Example Chat has no rooms", stWarn},
	} {
		m, _, _ := inviteQueued(t, tc.line)
		add := strings.HasPrefix(tc.line, "/invite")
		feed(m, memberEnd(701, add, "carol", tc.err), outboxOf())
		if tc.err != nil && tc.err.Code != 0 {
			if got := refusals(m); !slices.Equal(got, []string{tc.want}) || m.notice != nil {
				t.Errorf("%q: boxes %q, bar %q, want %q", tc.line, got, noteText(m), tc.want)
			}
			m.refusals = refusalBox{} // acknowledged: the pane is checked below
		} else if noteText(m) != tc.want || m.notice.st != tc.st {
			t.Errorf("%q: bar %q (%v), want %q (%v)", tc.line, noteText(m), m.notice.st, tc.want, tc.st)
		}
		if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
			t.Errorf("%q: still counts: %q", tc.line, bar)
		}
		if len(m.servers[0].cmds) != 0 {
			t.Errorf("%q: notes %v", tc.line, m.servers[0].cmds)
		}
		if tc.err == nil {
			feed(m, noticeTick{m.notice.at})
			if m.notice != nil {
				t.Errorf("%q: the notice stays: %q", tc.line, noteText(m))
			}
		}
		// B13: nothing in any pane.
		for _, ref := range []roomRef{{0, "general"}, {0, "ops"}} {
			if got := m.postsAt(ref); len(got) != 0 {
				t.Errorf("rows at %v: %+v", ref, got)
			}
		}
		pane := strings.Join(strings.Split(plainScreen(m), "\n")[:20], "\n")
		if strings.Contains(pane, "carol") {
			t.Errorf("%q: drawn in the pane:\n%s", tc.line, pane)
		}
	}
}

// C9 (B4, B5; S-M11): an ID over 40 cells is cut in every text. hostile.All
// as the typed ID and as the server's error message is drawn sanitized
// with a marker; a valid ID that holds bidi controls (hostile.All itself
// is not a valid ID) is drawn sanitized, its controls dropped.
func TestInviteHostile(t *testing.T) {
	safe := func(what, text string) {
		t.Helper()
		hostile.Check(t, what, text, nil)
		if !strings.Contains(text, "�") {
			t.Errorf("%s: no marker in %q", what, text)
		}
	}
	// As typed: not a valid ID.
	m, _, _ := inviteShell(Options{}, 100, 30)
	joinLineRun(m, "/invite @x"+hostile.All)
	safe("no one here", noteText(m))
	// A valid ID that holds bidi controls (not control characters).
	id := "x\u202e\u2066\u200f\u061c" + strings.Repeat("y", 60)
	if !proto.ValidOpaqueID(id) {
		t.Fatal("test ID is not valid")
	}
	for _, word := range []string{"/invite", "/remove"} {
		add := word == "/invite"
		m, _, _ := inviteShell(Options{}, 100, 30)
		m.cur = roomRef{0, "ops"}
		m.swapDraft()
		joinLineRun(m, word+" @"+id)
		hostile.Check(t, word+" waiting", noteText(m), nil)
		if got := noteText(m); !strings.Contains(got, m.glyphs().ell) || strings.Contains(got, strings.Repeat("y", 50)) {
			t.Errorf("%s waiting not cut: %q", word, got)
		}
		feed(m, outboxOf(memberEntry(701, add, id, client.Queued)))
		feed(m, memberEnd(701, add, id, nil), outboxOf())
		hostile.Check(t, word+" done", noteText(m), nil)
		if ansi.StringWidth(noteText(m)) > 40+len("removed  from #ops")+2 {
			t.Errorf("%s done not cut: %q", word, noteText(m))
		}
		// The server's message.
		m, _, _ = inviteShell(Options{}, 100, 30)
		m.cur = roomRef{0, "ops"}
		m.swapDraft()
		joinLineRun(m, word+" @"+id)
		feed(m, outboxOf(memberEntry(701, add, id, client.Queued)))
		feed(m, memberEnd(701, add, id, &proto.Error{Code: proto.CodeDenied, Message: hostile.All}), outboxOf())
		safe(word+" refused", strings.Join(refusals(m), ""))
		// A failed entry.
		m, _, _ = inviteShell(Options{}, 100, 30)
		m.cur = roomRef{0, "ops"}
		m.swapDraft()
		joinLineRun(m, word+" @"+id)
		feed(m, outboxOf(failedWith(memberEntry(701, add, id, client.Failed), client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: hostile.All}}, false)))
		safe(word+" failed", noteText(m))
		if !strings.Contains(noteText(m), m.glyphs().ell) || strings.Contains(noteText(m), strings.Repeat("y", 50)) {
			t.Errorf("%s failed not cut: %q", word, noteText(m))
		}
	}
	// A huge ID is read only to a bounded prefix.
	m, _, _ = inviteShell(Options{}, 100, 30)
	huge := strings.Repeat("é", 100000)
	joinLineRun(m, "/invite @"+huge)
	if len([]rune(noteText(m))) > 100 {
		t.Errorf("a huge ID: %d characters", len([]rune(noteText(m))))
	}
}

// C12 (B6; N158): apron below 7, or none, at typing; queued before such a
// frame, it ends with ErrOldServer.
func TestN158_InviteRemoveOldServer(t *testing.T) {
	for _, apron := range []int{0, 6} {
		for _, tc := range []struct{ line, want string }{
			{"/invite @carol", "Example Chat is too old to add people to rooms: nothing sent"},
			{"/remove @carol", "Example Chat is too old to remove people from rooms: nothing sent"},
		} {
			m, s, rec := inviteShell(Options{}, 100, 30)
			m.servers[0].apron = apron
			joinLineRun(m, tc.line)
			if noteText(m) != tc.want || m.notice.st != stWarn || len(s.cmds) != 0 {
				t.Errorf("apron %d, %q: bar %q", apron, tc.line, noteText(m))
			}
			inviteKept(t, m, rec, tc.line)
		}
	}
	m, _, rec := inviteShell(Options{}, 100, 30)
	m.servers[0].apron = 7
	joinLineRun(m, "/invite @carol")
	if len(rec.rec) != 1 {
		t.Errorf("apron 7: bar %q", noteText(m))
	}
	for _, tc := range []struct{ line, want string }{
		{"/invite @carol", "could not add carol to #ops: Example Chat is too old to add people to rooms"},
		{"/remove @carol", "could not remove carol from #ops: Example Chat is too old to remove people from rooms"},
	} {
		m, _, _ := inviteQueued(t, tc.line)
		feed(m, memberEnd(701, strings.HasPrefix(tc.line, "/invite"), "carol", &proto.Error{Message: client.ErrOldServer}), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
		}
	}
}

// C13 (B7; N126): unsupported ends with its words, a warning, nothing
// sent again.
func TestN126_InviteRemoveUnsupported(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"/invite @carol", "Example Chat cannot add people to rooms"},
		{"/remove @carol", "Example Chat cannot remove people from rooms"},
	} {
		m, s, rec := inviteQueued(t, tc.line)
		feed(m, memberEnd(701, strings.HasPrefix(tc.line, "/invite"), "carol", &proto.Error{Code: proto.CodeUnsupported, Message: "Unsupported"}), outboxOf())
		if got := refusals(m); len(got) != 1 || !strings.HasSuffix(got[0], "#ops|"+tc.want) || m.notice != nil {
			t.Errorf("%q: boxes %q, bar %q, want %q", tc.line, got, noteText(m), tc.want)
		}
		if len(rec.rec) != 1 || len(s.retries) != 0 || len(s.cmds) != 0 {
			t.Errorf("%q: writes %v, retries %v", tc.line, rec.rec, s.retries)
		}
	}
}

// C16 (B10; N158): a failed member entry says its line and leaves the
// outbox; a lost reply says it may have been added already; a failure of
// no rooms on a frame with rooms says the version.
func TestInviteRemoveFailed(t *testing.T) {
	rate := client.Failure{Cause: client.RateLimited}
	for _, tc := range []struct {
		line string
		add  bool
		f    client.Failure
		may  bool
		want string
	}{
		// A lost reply (B10): written, and no answer that counts.
		{"/invite @carol", true, client.Failure{Cause: client.Expired}, true, "/invite @carol failed: it may have been added already: no answer before the connection dropped; it is in the input history"},
		{"/remove @carol", false, client.Failure{Cause: client.Expired}, true, "/remove @carol failed: it may have been removed already: no answer before the connection dropped; it is in the input history"},
		{"/invite @carol", true, client.Failure{Cause: client.InvalidReply}, true, "/invite @carol failed: it may have been added already: the server's answer was not understood; it is in the input history"},
		// Another user's sign-in fails a written entry too, which may have
		// been done (MayBePosted); an unwritten one was not.
		{"/remove @carol", false, client.Failure{Cause: client.OtherUser}, true, "/remove @carol failed: it may have been removed already: signed in as another user; it is in the input history"},
		{"/invite @carol", true, client.Failure{Cause: client.OtherUser, SameAccount: true}, true, "/invite @carol failed: it may have been added already: your account's user id changed; it is in the input history"},
		{"/remove @carol", false, client.Failure{Cause: client.OtherUser}, false, "/remove @carol failed: signed in as another user; it is in the input history"},
		{"/remove @carol", false, client.Failure{Cause: client.NoRoomsCapability}, true, "/remove @carol failed: Example Chat is too old for that now; it may have been removed already; it is in the input history"},
		{"/invite @carol", true, client.Failure{Cause: client.NoRoomsCapability}, true, "/invite @carol failed: Example Chat is too old for that now; it may have been added already; it is in the input history"},
	} {
		m, s, _ := inviteQueued(t, tc.line)
		feed(m, outboxOf(failedWith(memberEntry(701, tc.add, "carol", client.Failed), tc.f, tc.may)))
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, tc.want)
		}
		if !slices.Equal(s.discards, []uint64{701}) || len(m.servers[0].outbox) != 0 {
			t.Errorf("%q: discards %v, outbox %v", tc.line, s.discards, m.servers[0].outbox)
		}
		if bar := linePlain(m.status(100)); strings.Contains(bar, "unsent") {
			t.Errorf("%q: still counts: %q", tc.line, bar)
		}
	}
	// The third retry_after is a refusal's box.
	for _, add := range []bool{true, false} {
		line, want := "/remove @carol", "not removed: @carol|from #ops|rate limited three times in a row"
		if add {
			line, want = "/invite @carol", "not added: @carol|to #ops|rate limited three times in a row"
		}
		m, s, _ := inviteQueued(t, line)
		feed(m, outboxOf(failedWith(memberEntry(701, add, "carol", client.Failed), rate, false)))
		if got := refusals(m); !slices.Equal(got, []string{want}) || m.notice != nil || !slices.Equal(s.discards, []uint64{701}) {
			t.Errorf("%q: boxes %q, bar %q, discards %v", line, got, noteText(m), s.discards)
		}
	}
	// Without a frame that has rooms, the usual words.
	m, _, _ := inviteQueued(t, "/remove @carol")
	m.servers[0].hasRooms = false
	feed(m, outboxOf(failedWith(memberEntry(701, false, "carol", client.Failed), client.Failure{Cause: client.NoRoomsCapability}, true)))
	if want := "/remove @carol failed: this server has no rooms now; it may have been removed already; it is in the input history"; noteText(m) != want {
		t.Errorf("no rooms: bar %q, want %q", noteText(m), want)
	}
	// A line the history did not save.
	m, _, _ = inviteQueued(t, "/invite @carol")
	n := m.servers[0].cmds[701]
	n.unsaved = true
	m.servers[0].cmds[701] = n
	lost := client.Failure{Cause: client.InvalidReply}
	feed(m, outboxOf(failedWith(memberEntry(701, true, "carol", client.Failed), lost, true)))
	if want := "/invite @carol failed: it may have been added already: the server's answer was not understood"; noteText(m) != want {
		t.Errorf("unsaved: bar %q, want %q", noteText(m), want)
	}
}

// C17 (B11; N116): /invite and /remove run locally with rooms or before
// the frame, never as a command; without rooms they go as a command.
func TestN116_InviteRemoveLocal(t *testing.T) {
	for _, word := range []string{"/invite", "/remove"} {
		m, s, rec := inviteShell(Options{}, 100, 30)
		joinLineRun(m, word+" @carol")
		if len(s.cmds) != 0 || len(rec.rec) != 1 {
			t.Errorf("%s: commands %q, writes %v", word, s.cmdTexts(), rec.rec)
		}
		m, s, rec = inviteShell(Options{}, 100, 30)
		m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
		joinLineRun(m, word+" @carol")
		if len(s.cmds) != 0 || len(rec.rec) != 1 {
			t.Errorf("%s, unknown: commands %q, writes %v", word, s.cmdTexts(), rec.rec)
		}
		m, s, rec = inviteShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "command")
		joinLineRun(m, word+" @carol")
		if len(rec.rec) != 0 || !slices.Equal(s.cmdTexts(), []string{word + " @carol"}) {
			t.Errorf("%s, no rooms: commands %q, writes %v", word, s.cmdTexts(), rec.rec)
		}
		// // sends a message.
		m, s, rec = inviteShell(Options{}, 100, 30)
		joinLineRun(m, "/"+word+" @carol")
		if len(rec.rec) != 0 || len(s.cmds) != 0 || len(s.posts) != 1 {
			t.Errorf("/%s: commands %q, posts %v, writes %v", word, s.cmdTexts(), s.texts(), rec.rec)
		}
	}
}

// C19 (B12; N116): `/invite` typed in full, then Enter, with the popup
// open and the server listing a longer name that starts with it, runs the
// local command and does not complete to that name.
func TestN116_InviteTypedInFull(t *testing.T) {
	for _, word := range []string{"/invite", "/remove"} {
		m, s, a := cmdShell(Options{}, 100, 30)
		m.servers[0].apron = 11
		rec := &memberRec{}
		m.writeMember = func(i int, room, user string, add bool) (uint64, error) {
			rec.rec = append(rec.rec, memberAsked{room, user, add})
			return 701, nil
		}
		keys(m, "/")
		answer(m, 0, a.n, sc("invite-device", "<name>", "Invite a device"), sc("remove-device", "", "Remove a device"))
		keys(m, typed(word[1:])...)
		if !m.compShown() {
			t.Fatalf("%s: no popup", word)
		}
		keys(m, "enter")
		if string(m.draft) != word || len(rec.rec) != 0 || len(s.cmds) != 0 {
			t.Errorf("%s: draft %q, commands %q, writes %v", word, string(m.draft), s.cmdTexts(), rec.rec)
		}
		if noteText(m) != word+" @user" || m.notice.st != stWarn {
			t.Errorf("%s: bar %q", word, noteText(m))
		}
	}
}

// C22: the add and the remove that succeed, over a WebSocket against the
// scripted fake server, end with the done texts; a server's error ends
// with its message.
func TestInviteRemoveFakeserver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fs := fakeserver.StartMem(t)
		sess, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
		if err != nil {
			t.Fatal(err)
		}
		m := shellWith(Options{}, 100, 30, []Server{{Address: fs.URL, Session: sess}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := readEvents(sess)
		go func() { _ = sess.Run(ctx) }()
		pump := func() {
			synctest.Wait()
			for {
				select {
				case e := <-events:
					feed(m, serverMsg{0, e})
				default:
					return
				}
			}
		}
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command"],"title":"Fake"}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"ops","title":"ops","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
		hr := c.Take("history", "")
		c.Reply(hr.ID, `{"more":false,"latest_log_id":"100","history_log_id":"1"}`)
		pump()
		m.goTo(roomRef{0, "ops"})
		run := func(line, method, params string, errMsg string) {
			t.Helper()
			joinLineRun(m, line)
			synctest.Wait()
			f := c.Take(method, params)
			if errMsg != "" {
				c.ReplyError(f.ID, proto.CodeDenied, errMsg)
			} else {
				c.Reply(f.ID, `{}`)
			}
			pump()
		}
		run("/invite @carol", "room_join", `{"room_id":"ops","user_id":"carol"}`, "")
		if want := "added carol to #ops"; noteText(m) != want || m.notice.st != stFaint {
			t.Errorf("add: bar %q, want %q", noteText(m), want)
		}
		run("/remove @carol", "room_leave", `{"room_id":"ops","user_id":"carol"}`, "")
		if want := "removed carol from #ops"; noteText(m) != want {
			t.Errorf("remove: bar %q, want %q", noteText(m), want)
		}
		run("/invite @nobody", "room_join", `{"room_id":"ops","user_id":"nobody"}`, `Unknown user "nobody"`)
		if got := refusals(m); len(got) != 1 || !strings.HasPrefix(got[0], "not added: @nobody|to #ops|") || !strings.HasSuffix(got[0], `: Unknown user "nobody"`) {
			t.Errorf("error: boxes %q, bar %q", got, noteText(m))
		}
		if n, _, _, _ := m.unsent(); n != 0 {
			t.Errorf("%d unsent", n)
		}
	})
}

// peopleShell is inviteShell in #ops with the people index of ps, and the
// number of reads of it.
func peopleShell(ps ...client.Person) (*Shell, *memberRec, *int) {
	m, _, rec := inviteShell(Options{}, 100, 30)
	m.cur = roomRef{0, "ops"}
	m.swapDraft()
	reads := new(int)
	idx := client.NewPeopleIndex(ps)
	m.people = func(int) *client.PeopleIndex { *reads++; return idx }
	return m, rec, reads
}

// runYes runs line and answers y to the question a name match asks
// (fix typed-id-name-question; TestInviteByNameAsks pins which lines
// ask), once it has settled.
func runYes(m *Shell, line string) {
	joinLineRun(m, line)
	if m.confirm != nil {
		step(m, settleTime)
		keys(m, "y")
	}
}

// C1, C2, C3, C11, C12 (a5 B1, B5, B6): a person is found by user_id, then
// by name (case ignored, a space in it), and the write goes to the user_id.
func TestInviteByName(t *testing.T) {
	people := []client.Person{
		{UserID: "u_17", Name: "Carol"},
		{UserID: "Carol", Name: "Not Carol"}, // the ID wins over a name
		{UserID: "u_30", Name: "Bob Smith"},
		{UserID: "lars", Name: "Lars"},
		{UserID: "x\u200by", Name: "Zed"}, // an ID Ident would change
	}
	for _, tc := range []struct {
		line, user, bar string
		add             bool
	}{
		{"/invite @Carol", "Carol", "adding Not Carol to #ops", true},                 // C2: the ID first
		{"/invite @u_17", "u_17", "adding Carol (@u_17) to #ops", true},               // by ID; the name is another's ID (N86)
		{"/remove @carol", "", "", false},                                             // no ID "carol", and Carol is the ID of another: the name
		{"/invite @bob smith", "u_30", "adding Bob Smith (@u_30) to #ops", true},      // C3
		{"/remove @BOB SMITH", "u_30", "removing Bob Smith (@u_30) from #ops", false}, // C1
		{"/invite @Zed", "x\u200by", "adding Zed (@xy [≈]) to #ops", true},            // C11
		{"/invite @lars", "lars", "adding Lars to #ops", true},                        // C12: an invite of yourself is sent
		{"/invite @nobody_1", "nobody_1", "adding nobody_1 to #ops", true},            // a valid ID is sent as typed
	} {
		m, rec, _ := peopleShell(people...)
		runYes(m, tc.line)
		if tc.user == "" {
			// "carol" matches no user_id and no name (the name Carol is
			// u_17's): u_17 by name.
			if want := []memberAsked{{"ops", "u_17", false}}; !slices.Equal(rec.rec, want) {
				t.Errorf("%q: writes %+v, bar %q", tc.line, rec.rec, noteText(m))
			}
			if want := "removing Carol (@u_17) from #ops" + m.glyphs().ell; noteText(m) != want {
				t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), want)
			}
			continue
		}
		if want := []memberAsked{{"ops", tc.user, tc.add}}; !slices.Equal(rec.rec, want) {
			t.Errorf("%q: writes %+v, bar %q", tc.line, rec.rec, noteText(m))
		}
		if want := tc.bar + m.glyphs().ell; noteText(m) != want {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), want)
		}
	}
	// C12: /remove of yourself by name.
	m, rec, _ := peopleShell(people...)
	runYes(m, "/remove @Lars")
	if noteText(m) != "/leave leaves the room" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	inviteKept(t, m, rec, "/remove @Lars")
	// C3: no one called it, a name with a space.
	m, rec, _ = peopleShell(people...)
	runYes(m, "/invite @Dan Smith")
	if noteText(m) != "no one here is called @Dan Smith" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	inviteKept(t, m, rec, "/invite @Dan Smith")
	// No index: a4's path.
	m, _, rec2 := inviteShell(Options{}, 100, 30)
	runYes(m, "/invite @carol")
	if want := []memberAsked{{"general", "carol", true}}; !slices.Equal(rec2.rec, want) {
		t.Errorf("no index: writes %+v", rec2.rec)
	}
}

// C16 (a5 B9): the gates answer before any lookup.
func TestInviteGatesBeforeLookup(t *testing.T) {
	for name, mod := range map[string]func(m *Shell){
		"no room":    func(m *Shell) { m.cur = roomRef{0, "gone"}; m.swapDraft() },
		"signed out": func(m *Shell) { m.servers[0].signedOut = true },
		"too old":    func(m *Shell) { m.servers[0].apron = 6 },
		"no rooms":   func(m *Shell) { srvFrame(m, 0, "Example Chat", "history") },
	} {
		m, rec, reads := peopleShell(client.Person{UserID: "u_1", Name: "Carol"})
		mod(m)
		joinLineRun(m, "/invite @Carol")
		if *reads != 0 || len(rec.rec) != 0 {
			t.Errorf("%s: %d reads, writes %v, bar %q", name, *reads, rec.rec, noteText(m))
		}
	}
	m, _, reads := peopleShell(client.Person{UserID: "u_1", Name: "Carol"})
	joinLineRun(m, "/invite")
	if *reads != 0 {
		t.Errorf("no argument: %d reads", *reads)
	}
}

// C8, C9 (a5 B4): two or more matches say the count and the first three
// user_ids, sorted; each ID cut to 20 cells, [≈] after one Ident changes.
func TestInviteMatches(t *testing.T) {
	bob := func(ids ...string) []client.Person {
		var out []client.Person
		for _, id := range ids {
			out = append(out, client.Person{UserID: id, Name: "Bob"})
		}
		return out
	}
	for _, tc := range []struct {
		ps   []client.Person
		line string
		want string
	}{
		{bob("u_42", "u_17"), "/invite @Bob", "@Bob matches 2 people: use the user_id (u_17, u_42)"},
		{bob("u_4", "u_2", "u_5", "u_1", "u_3"), "/remove @bob", "@bob matches 5 people: use the user_id (u_1, u_2, u_3, …)"},
		{bob("u_1", "u_2", "u_3"), "/invite @BOB", "@BOB matches 3 people: use the user_id (u_1, u_2, u_3)"},
		{bob("a_"+strings.Repeat("z", 30), "b\u200bc"), "/invite @Bob", "@Bob matches 2 people: use the user_id (a_" + strings.Repeat("z", 17) + "…, bc [≈])"},
	} {
		m, rec, _ := peopleShell(tc.ps...)
		joinLineRun(m, tc.line)
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q (%v), want %q", tc.line, noteText(m), m.notice.st, tc.want)
		}
		inviteKept(t, m, rec, tc.line)
	}
}

// C7 (a5 B3; N86): the texts name the person as the pane names an author:
// the name, with the user_id when another person has the same collision
// key or the name starts with ~, @ or #; the ID when no name is held; in
// the waiting, done and error texts (the failed line shows the line as
// typed, B7: TestInviteRemoveFailedByName).
func TestN86_InviteNamesToldApart(t *testing.T) {
	people := []client.Person{
		{UserID: "u_1", Name: "Ann"}, {UserID: "u_2", Name: "ann"}, // look alike
		{UserID: "u_3", Name: "~server"},
		{UserID: "u_4", Name: "Dee"},
		{UserID: "u_5"}, // a cleared name
		{UserID: "u_6", Name: "Eve " + strings.Repeat("e", 60)},
	}
	for _, tc := range []struct{ line, user, name string }{
		{"/invite @u_1", "u_1", "Ann (@u_1)"},
		{"/invite @u_2", "u_2", "ann (@u_2)"},
		{"/invite @u_3", "u_3", "~server (@u_3)"},
		{"/invite @Dee", "u_4", "Dee (@u_4)"}, // B10: found by a name
		{"/invite @u_5", "u_5", "u_5"},
		{"/invite @u_9", "u_9", "u_9"},
		{"/invite @Eve " + strings.Repeat("e", 60), "u_6", ""},
	} {
		m, rec, _ := peopleShell(people...)
		runYes(m, tc.line)
		if len(rec.rec) != 1 || rec.rec[0].user != tc.user {
			t.Fatalf("%q: writes %+v, bar %q", tc.line, rec.rec, noteText(m))
		}
		wait := noteText(m)
		if tc.name != "" && wait != "adding "+tc.name+" to #ops"+m.glyphs().ell {
			t.Errorf("%q: waiting %q", tc.line, wait)
		}
		if tc.name == "" && (!strings.HasPrefix(wait, "adding Eve ee") || !strings.Contains(wait, m.glyphs().ell+" (@u_6) to #ops")) {
			t.Errorf("%q: not cut: %q", tc.line, wait)
		}
		feed(m, outboxOf(memberEntry(701, true, tc.user, client.Queued)))
		feed(m, memberEnd(701, true, tc.user, nil), outboxOf())
		if want := strings.Replace(wait, "adding", "added", 1); tc.name != "" && noteText(m) != strings.TrimSuffix(want, m.glyphs().ell) {
			t.Errorf("%q: done %q, want %q", tc.line, noteText(m), want)
		}
	}
	// The error and failed texts.
	m, _, _ := peopleShell(people...)
	runYes(m, "/remove @u_1")
	feed(m, outboxOf(memberEntry(701, false, "u_1", client.Queued)))
	feed(m, memberEnd(701, false, "u_1", &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}), outboxOf())
	if got := refusals(m); !slices.Equal(got, []string{"not removed: @Ann (@u_1)|from #ops|Example Chat: Not an owner"}) {
		t.Errorf("error: boxes %q, bar %q", got, noteText(m))
	}
}

// C13 (a5 B7): a failed entry typed by name says the line as typed; the
// ID form when no note is held.
func TestInviteRemoveFailedByName(t *testing.T) {
	rate := client.Failure{Cause: client.RateLimited}
	m, _, _ := peopleShell(client.Person{UserID: "u_17", Name: "Carol"})
	runYes(m, "/invite @carol")
	feed(m, outboxOf(memberEntry(701, true, "u_17", client.Queued)))
	feed(m, outboxOf(failedWith(memberEntry(701, true, "u_17", client.Failed), rate, false)))
	if got := refusals(m); !slices.Equal(got, []string{"not added: @Carol (@u_17)|to #ops|rate limited three times in a row"}) {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
	// Without a note (the entry came from elsewhere): the ID.
	m, _, _ = peopleShell(client.Person{UserID: "u_17", Name: "Carol"})
	feed(m, outboxOf(failedWith(memberEntry(702, false, "u_17", client.Failed), rate, false)))
	if got := refusals(m); !slices.Equal(got, []string{"not removed: @u_17|from #ops|rate limited three times in a row"}) {
		t.Errorf("no note: boxes %q", got)
	}
	// A long name is cut.
	m, _, _ = peopleShell(client.Person{UserID: "u_17", Name: "Carol " + strings.Repeat("c", 50)})
	runYes(m, "/invite @Carol "+strings.Repeat("c", 50))
	feed(m, outboxOf(memberEntry(701, true, "u_17", client.Queued)))
	feed(m, outboxOf(failedWith(memberEntry(701, true, "u_17", client.Failed), rate, false)))
	if got := strings.Join(refusals(m), ""); !strings.Contains(got, m.glyphs().ell) || strings.Contains(got, strings.Repeat("c", 50)) {
		t.Errorf("not cut: %q", got)
	}
}

// C10 (a5 B3, B4; S-M11): hostile.All as a kept name, as a user_id in the
// matches text and as the argument is drawn safe, with a marker.
func TestInviteHostileByName(t *testing.T) {
	// A name.
	m, _, _ := peopleShell(client.Person{UserID: "u_1", Name: "x" + hostile.All})
	joinLineRun(m, "/invite @u_1")
	hostile.Check(t, "waiting", noteText(m), nil)
	if !strings.Contains(noteText(m), "�") {
		t.Errorf("no marker: %q", noteText(m))
	}
	feed(m, outboxOf(memberEntry(701, true, "u_1", client.Queued)))
	feed(m, memberEnd(701, true, "u_1", &proto.Error{Code: proto.CodeDenied, Message: hostile.All}), outboxOf())
	hostile.Check(t, "refused", strings.Join(refusals(m), ""), nil)
	// The user_ids of the matches, and the argument.
	m, _, _ = peopleShell(client.Person{UserID: "u_1" + hostile.All, Name: "Bob"}, client.Person{UserID: "u_2", Name: "Bob"})
	joinLineRun(m, "/invite @Bob")
	hostile.Check(t, "matches", noteText(m), nil)
	if !strings.Contains(noteText(m), "[≈]") || !strings.Contains(noteText(m), "�") {
		t.Errorf("no marker: %q", noteText(m))
	}
	m, _, _ = peopleShell(client.Person{UserID: "u_1", Name: "Bob"}, client.Person{UserID: "u_2", Name: "Bob"})
	joinLineRun(m, "/invite @Bob"+hostile.All)
	hostile.Check(t, "argument", noteText(m), nil)
}

// C21 (a5 B10): a person found by name whose user_id is not the argument
// is named `Name (@user_id)` in the waiting, done, error and failed texts,
// also when the two differ only by case; one found by ID is named as B3
// says.
func TestInviteByNameShowsID(t *testing.T) {
	people := []client.Person{
		{UserID: "u_99", Name: "u_42"},
		{UserID: "Carol", Name: "Carol"},
		{UserID: "u_17", Name: "Dan"},
		{UserID: "u_18", Name: strings.Repeat("W", 60)},
		{UserID: "u_\u200b42", Name: "Hostile"},
	}
	denied := &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}
	rate := client.Failure{Cause: client.RateLimited}
	for _, tc := range []struct {
		line, id, who string
	}{
		{"/invite @u_42", "u_99", "u_42 (@u_99)"},
		{"/invite @carol", "Carol", "Carol (@Carol)"},
		{"/invite @Dan", "u_17", "Dan (@u_17)"},
	} {
		m, rec, _ := peopleShell(people...)
		ell := m.glyphs().ell
		runYes(m, tc.line)
		if want := []memberAsked{{"ops", tc.id, true}}; !slices.Equal(rec.rec, want) {
			t.Fatalf("%q: writes %+v, bar %q", tc.line, rec.rec, noteText(m))
		}
		if want := "adding " + tc.who + " to #ops" + ell; noteText(m) != want {
			t.Errorf("%q: waiting %q, want %q", tc.line, noteText(m), want)
		}
		feed(m, outboxOf(memberEntry(701, true, tc.id, client.Queued)))
		feed(m, memberEnd(701, true, tc.id, nil), outboxOf())
		if want := "added " + tc.who + " to #ops"; noteText(m) != want {
			t.Errorf("%q: done %q, want %q", tc.line, noteText(m), want)
		}
		m, _, _ = peopleShell(people...)
		runYes(m, tc.line)
		feed(m, outboxOf(memberEntry(701, true, tc.id, client.Queued)))
		feed(m, memberEnd(701, true, tc.id, denied), outboxOf())
		if got, want := refusals(m), "not added: @"+tc.who+"|to #ops|Example Chat: Not an owner"; !slices.Equal(got, []string{want}) {
			t.Errorf("%q: error %q, want %q", tc.line, got, want)
		}
		// Rate limited: the person as the texts name them.
		m, _, _ = peopleShell(people...)
		runYes(m, tc.line)
		feed(m, outboxOf(memberEntry(701, true, tc.id, client.Queued)))
		e := failedWith(memberEntry(701, true, tc.id, client.Failed), rate, false)
		feed(m, outboxOf(e))
		if got, want := refusals(m), "not added: @"+tc.who+"|to #ops|rate limited three times in a row"; !slices.Equal(got, []string{want}) {
			t.Errorf("%q: rate limited %q, want %q", tc.line, got, want)
		}
	}
	// An ID Ident would change is marked, as in the matches text.
	m, _, _ := peopleShell(people...)
	runYes(m, "/invite @hostile")
	if want := "adding Hostile (@u_42 [≈]) to #ops" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("hostile: %q, want %q", noteText(m), want)
	}
	// The name is cut to 40 cells before the ID follows.
	m, _, _ = peopleShell(people...)
	runYes(m, "/invite @"+strings.Repeat("W", 60))
	got := noteText(m)
	if !strings.HasSuffix(got, " (@u_18) to #ops"+m.glyphs().ell) || strings.Contains(got, strings.Repeat("W", 41)) {
		t.Errorf("long name: %q", got)
	}
}

// C22 (a5 B11): you are listed under your new user_id, which youID holds:
// /remove of yourself by name says /leave leaves the room, nothing queued.
func TestN87_RemoveYourselfByNameNewID(t *testing.T) {
	m, rec, _ := peopleShell(client.Person{UserID: "ada2", Name: "Me"}, client.Person{UserID: "bob", Name: "Bob"})
	m.servers[0].youID = "ada2"
	joinLineRun(m, "/remove @Me")
	if noteText(m) != "/leave leaves the room" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	inviteKept(t, m, rec, "/remove @Me")
}

// fix-typed-id-name-question, F1 to F3: a person found by a name that is
// not their user_id is asked about before anything is sent: a valid ID
// can't be told from a name, so `/invite @u_42` may have found someone
// else named u_42. y sends to the user_id the question named; any other
// key sends nothing and keeps the line, once the question has settled. One
// found by user_id, and an ID no one held has, are sent at once.
func TestInviteByNameAsks(t *testing.T) {
	people := []client.Person{
		{UserID: "u_99", Name: "u_42"},
		{UserID: "u_17", Name: "Dan"},
		{UserID: "carol", Name: "Carol"},
	}
	for _, tc := range []struct {
		line, question, short, waiting string
		want                           memberAsked
	}{
		{"/invite @u_42", "add u_42 (@u_99) to #ops? y/N", "add @u_99? y/N", "adding u_42 (@u_99) to #ops", memberAsked{"ops", "u_99", true}},
		{"/remove @u_42", "remove u_42 (@u_99) from #ops? y/N", "remove @u_99? y/N", "removing u_42 (@u_99) from #ops", memberAsked{"ops", "u_99", false}},
		{"/invite @dan", "add Dan (@u_17) to #ops? y/N", "add @u_17? y/N", "adding Dan (@u_17) to #ops", memberAsked{"ops", "u_17", true}},
		{"/remove @Carol", "remove Carol (@carol) from #ops? y/N", "remove @carol? y/N", "removing Carol (@carol) from #ops", memberAsked{"ops", "carol", false}},
	} {
		m, rec, _ := peopleShell(people...)
		joinLineRun(m, tc.line)
		if m.confirm == nil || !m.asking() {
			t.Errorf("%q: no question; writes %+v, bar %q", tc.line, rec.rec, noteText(m))
			continue
		}
		if m.confirm.question != tc.question || m.confirm.short != tc.short {
			t.Errorf("%q: question %q, short %q", tc.line, m.confirm.question, m.confirm.short)
		}
		inviteKept(t, m, rec, tc.line)
		step(m, settleTime) // the question takes no earlier key
		keys(m, "y")
		if !slices.Equal(rec.rec, []memberAsked{tc.want}) || m.confirm != nil {
			t.Errorf("%q, y: writes %+v, question %+v", tc.line, rec.rec, m.confirm)
		}
		if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{tc.line}) {
			t.Errorf("%q, y: draft %q, history %q", tc.line, string(m.draft), m.historyHere())
		}
		if want := tc.waiting + m.glyphs().ell; noteText(m) != want {
			t.Errorf("%q, y: bar %q, want %q", tc.line, noteText(m), want)
		}
		for _, k := range []string{"n", "N", "esc", "ctrl+c", "enter", "x", "left"} {
			m, rec, _ := peopleShell(people...)
			joinLineRun(m, tc.line)
			step(m, settleTime)
			keys(m, k)
			if m.confirm != nil || noteText(m) != "nothing sent" {
				t.Errorf("%q, %s: question %+v, bar %q", tc.line, k, m.confirm, noteText(m))
			}
			inviteKept(t, m, rec, tc.line)
		}
	}
	// No question: found by user_id, or not held.
	for line, id := range map[string]string{"/invite @u_99": "u_99", "/remove @carol": "carol", "/invite @u_50": "u_50"} {
		m, rec, _ := peopleShell(people...)
		joinLineRun(m, line)
		if m.confirm != nil || len(rec.rec) != 1 || rec.rec[0].user != id {
			t.Errorf("%q: question %+v, writes %+v", line, m.confirm, rec.rec)
		}
	}
}

// fix-typed-id-name-question, C15 (F1, F4): an ID that differs from the
// argument only by case is another person's to the server, so a name that
// found it is asked about, and the texts name the ID. The ID typed exactly
// asks nothing, though the name differs from it by case.
func TestInviteAsksIDOtherCase(t *testing.T) {
	alice := client.Person{UserID: "Alice", Name: "alice"}
	for _, tc := range []struct {
		word, question, waiting, done, exact string
		add                                  bool
	}{
		{"/invite", "add alice (@Alice) to #ops? y/N", "adding alice (@Alice) to #ops", "added alice (@Alice) to #ops", "adding alice to #ops", true},
		{"/remove", "remove alice (@Alice) from #ops? y/N", "removing alice (@Alice) from #ops", "removed alice (@Alice) from #ops", "removing alice from #ops", false},
	} {
		line := tc.word + " @alice"
		m, rec, _ := peopleShell(alice)
		joinLineRun(m, line)
		if !m.asking() || m.confirm.question != tc.question {
			t.Errorf("%q: question %+v, want %q; writes %+v, bar %q", line, m.confirm, tc.question, rec.rec, noteText(m))
			continue
		}
		inviteKept(t, m, rec, line)
		step(m, settleTime)
		keys(m, "y")
		want := []memberAsked{{"ops", "Alice", tc.add}}
		if !slices.Equal(rec.rec, want) || noteText(m) != tc.waiting+m.glyphs().ell {
			t.Errorf("%q, y: writes %+v, bar %q", line, rec.rec, noteText(m))
		}
		feed(m, outboxOf(memberEntry(701, tc.add, "Alice", client.Queued)))
		feed(m, memberEnd(701, tc.add, "Alice", nil), outboxOf())
		if noteText(m) != tc.done {
			t.Errorf("%q: done %q, want %q", line, noteText(m), tc.done)
		}

		m, rec, _ = peopleShell(alice)
		joinLineRun(m, tc.word+" @Alice")
		if m.confirm != nil || !slices.Equal(rec.rec, want) || noteText(m) != tc.exact+m.glyphs().ell {
			t.Errorf("%s @Alice: question %+v, writes %+v, bar %q", tc.word, m.confirm, rec.rec, noteText(m))
		}
	}
}

// fix-typed-id-name-question, F1: the question comes in a private room and
// in a thread too, names that room, and y writes to it.
func TestInviteAsksPrivateRoomAndThread(t *testing.T) {
	for _, tc := range []struct{ room, name string }{
		{"dm", "🔒 ada, bob"},
		{"o2", "#opsSUBpager rota"},
	} {
		for _, add := range []bool{true, false} {
			line, question := "/invite @u_42", "add u_42 (@u_99) to "
			if !add {
				line, question = "/remove @u_42", "remove u_42 (@u_99) from "
			}
			m, rec, _ := peopleShell(client.Person{UserID: "u_99", Name: "u_42"})
			m.cur = roomRef{0, tc.room}
			m.swapDraft()
			question += strings.Replace(tc.name, "SUB", m.glyphs().sub, 1) + "? y/N"
			joinLineRun(m, line)
			if !m.asking() || m.confirm.question != question {
				t.Errorf("%s, %q: question %+v, want %q", tc.room, line, m.confirm, question)
			}
			inviteKept(t, m, rec, line)
			step(m, settleTime)
			keys(m, "y")
			if want := []memberAsked{{tc.room, "u_99", add}}; !slices.Equal(rec.rec, want) {
				t.Errorf("%s, %q: writes %+v, want %+v", tc.room, line, rec.rec, want)
			}
		}
	}
}

// askedShell is peopleShell with line run and its question open and
// settled: a person of u_42 held as u_99, and whatever ps adds.
func askedShell(t *testing.T, line string, ps ...client.Person) (*Shell, *memberRec) {
	t.Helper()
	m, rec, _ := peopleShell(append([]client.Person{{UserID: "u_99", Name: "u_42"}}, ps...)...)
	joinLineRun(m, line)
	if !m.asking() {
		t.Fatalf("%q: no question; writes %+v, bar %q", line, rec.rec, noteText(m))
	}
	step(m, settleTime)
	return m, rec
}

// fix-typed-id-name-question, F1: the question's long form at 100 columns
// and its short one at 44, the name and the ID at their widest; the short
// one is whole at 44.
func TestInviteQuestionGolden(t *testing.T) {
	name := strings.Repeat("W", 60)
	p := client.Person{UserID: strings.Repeat("i", 30) + "\u200b", Name: name}
	for _, tc := range []struct {
		name, line string
		o          Options
		w, h       int
	}{
		{"wide", "/invite @", Options{}, 100, 30},
		{"narrow", "/invite @", Options{}, 44, 26},
		{"removenarrow", "/remove @", Options{}, 44, 26},
		{"ascii", "/remove @", Options{ASCII: true, NoColor: true}, 72, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := peopleShell(p)
			m.opts.ASCII, m.opts.NoColor = tc.o.ASCII, tc.o.NoColor
			feed(m, tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			m.now = func() time.Time { return time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC) }
			m.lastInput = m.now()
			joinLineRun(m, tc.line+name)
			if !m.asking() {
				t.Fatalf("no question: %q", noteText(m))
			}
			if tc.w == 44 && !strings.Contains(lastRow(m), m.confirm.short) {
				t.Errorf("short not whole: %q in %q", m.confirm.short, lastRow(m))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// fix-typed-id-name-question, F2: y after the view moved, and after the
// room left the sidebar, writes to the room asked about, saves the line
// there and clears its parked draft; the room in view keeps its input.
func TestInviteAnswerAfterViewMoved(t *testing.T) {
	other := roomRef{0, "general"}
	for name, move := range map[string]func(m *Shell){
		"moved": func(m *Shell) { m.goTo(other); m.swapDraft() },
		"left":  func(m *Shell) { feed(m, roomsLeave(0, "ops")) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := peopleShell(client.Person{UserID: "u_99", Name: "u_42"})
			m.drafts = map[roomRef]draftState{other: {text: textOf([]rune("half typed"))}}
			joinLineRun(m, "/invite @u_42")
			var rooms []string
			m.writeMember = func(_ int, room, _ string, _ bool) (uint64, error) {
				rooms = append(rooms, room)
				return 701, nil
			}
			step(m, settleTime)
			move(m)
			if m.cur == (roomRef{0, "ops"}) || !m.asking() {
				t.Fatalf("view %v, question %+v", m.cur, m.confirm)
			}
			draft, history := string(m.draft), len(m.historyHere())
			keys(m, "y")
			if !slices.Equal(rooms, []string{"ops"}) {
				t.Errorf("writes to %v", rooms)
			}
			if string(m.draft) != draft || len(m.historyHere()) != history {
				t.Errorf("in view: draft %q, history %q", string(m.draft), m.historyHere())
			}
			if d, ok := m.drafts[roomRef{0, "ops"}]; ok {
				t.Errorf("the line stays parked: %q", string(d.text.draft))
			}
			k, ok := m.histKeyOf(other)
			if !ok {
				t.Fatal("no history key")
			}
			k.room = "ops"
			if h := m.history.list(k); !slices.Equal(h, []string{"/invite @u_42"}) {
				t.Errorf("history of ops %q", h)
			}
		})
	}
}

// fix-typed-id-name-question, F3: a no after the view moved keeps the
// parked draft; a \n that is no Return answers nothing; a paste while it
// asks is left out.
func TestInviteQuestionNoAndIgnored(t *testing.T) {
	m, rec := askedShell(t, "/invite @u_42")
	m.goTo(roomRef{0, "general"})
	m.swapDraft()
	keys(m, "n")
	if d := m.drafts[roomRef{0, "ops"}]; string(d.text.draft) != "/invite @u_42" || len(rec.rec) != 0 {
		t.Errorf("parked %q, writes %v", string(d.text.draft), rec.rec)
	}

	m, rec = askedShell(t, "/invite @u_42")
	keys(m, "ctrl+j")
	feed(m, tea.PasteMsg{Content: "y"})
	if !m.asking() || string(m.draft) != "/invite @u_42" || len(rec.rec) != 0 {
		t.Errorf("question %+v, draft %q, writes %v", m.confirm, string(m.draft), rec.rec)
	}
}

// fix-typed-id-name-question, F3: for its first 500 ms the question takes
// no answer but Ctrl+C's no; while you are idle it answers as ever.
func TestInviteQuestionSettlesAndIdle(t *testing.T) {
	m, rec, _ := peopleShell(client.Person{UserID: "u_99", Name: "u_42"})
	joinLineRun(m, "/invite @u_42")
	step(m, settleTime-time.Millisecond)
	for _, k := range []string{"y", "Y", "enter", "n", "esc", "x", "backspace"} {
		keys(m, k)
		if !m.asking() || string(m.draft) != "/invite @u_42" || len(rec.rec) != 0 {
			t.Fatalf("%s: question %+v, draft %q, writes %v", k, m.confirm, string(m.draft), rec.rec)
		}
	}
	step(m, time.Millisecond)
	keys(m, "y")
	if len(rec.rec) != 1 {
		t.Errorf("after it settled: writes %v", rec.rec)
	}

	m, rec, _ = peopleShell(client.Person{UserID: "u_99", Name: "u_42"})
	joinLineRun(m, "/invite @u_42")
	keys(m, "ctrl+c")
	if m.asking() || noteText(m) != "nothing sent" || len(rec.rec) != 0 {
		t.Errorf("early Ctrl+C: question %+v, bar %q", m.confirm, noteText(m))
	}

	for k, writes := range map[string]int{"y": 1, "x": 0} {
		m, rec := askedShell(t, "/invite @u_42")
		step(m, time.Hour)
		if m.away() == "" {
			t.Fatal("not idle")
		}
		keys(m, k)
		if m.asking() || len(rec.rec) != writes {
			t.Errorf("idle, %s: question %+v, writes %v", k, m.confirm, rec.rec)
		}
	}
}

// fix-typed-id-name-question, F2: y writes to the user_id the question
// named, whatever the people index holds by then.
func TestInviteAnswerAfterIndexChanged(t *testing.T) {
	for name, people := range map[string][]client.Person{
		"someone has the typed ID": {{UserID: "u_42", Name: "Real"}, {UserID: "u_99", Name: "u_42"}},
		"the person is gone":       {},
		"the person was renamed":   {{UserID: "u_99", Name: "Other"}},
	} {
		m, rec := askedShell(t, "/invite @u_42")
		idx := client.NewPeopleIndex(people)
		m.people = func(int) *client.PeopleIndex { return idx }
		keys(m, "y")
		if want := []memberAsked{{"ops", "u_99", true}}; !slices.Equal(rec.rec, want) {
			t.Errorf("%s: writes %+v", name, rec.rec)
		}
		if want := "adding u_42 (@u_99) to #ops" + m.glyphs().ell; noteText(m) != want {
			t.Errorf("%s: bar %q", name, noteText(m))
		}
	}
}

// fix-typed-id-name-question, F4: no question for a line that another
// text answers.
func TestInviteNoQuestion(t *testing.T) {
	people := []client.Person{
		{UserID: "u_1", Name: "Bob"}, {UserID: "u_2", Name: "Bob"},
		{UserID: "lars", Name: "Me"}, {UserID: "carol", Name: "Carol"},
	}
	for line, want := range map[string]string{
		"/invite @Bob":     "@Bob matches 2 people: use the user_id (u_1, u_2)",
		"/invite @No One":  "no one here is called @No One",
		"/remove @Me":      "/leave leaves the room",
		"/remove @lars":    "/leave leaves the room",
		"/invite @u_50 ":   "adding u_50 to #ops…",
		"/invite @carol":   "adding Carol to #ops…", // the ID, her name apart from it by case
		"/remove @u_2":     "removing Bob (@u_2) from #ops…",
		"/invite @nobody1": "adding nobody1 to #ops…",
	} {
		m, _, _ := peopleShell(people...)
		joinLineRun(m, line)
		if m.confirm != nil || noteText(m) != want {
			t.Errorf("%q: question %+v, bar %q, want %q", line, m.confirm, noteText(m), want)
		}
	}
}

// fix-typed-id-name-question, F5: what changed while it asked sends
// nothing and keeps the draft, the account before the sign-out; an ID of
// yours learned meanwhile that is not the person's queues.
func TestInviteAnswerRechecks(t *testing.T) {
	state := func(st client.State) func(m *Shell) {
		return func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: st}}) }
	}
	as := func(id string) func(m *Shell) {
		return func(m *Shell) { feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: id}}}) }
	}
	const account = "nothing sent: you are signed in as another account now"
	const signedOut = "Example Chat is not signed in: nothing sent"
	unknown := func(m *Shell) { m.servers[0].youID = "" }
	for _, tc := range []struct {
		name, line    string
		before, after []func(m *Shell)
		want          string
	}{
		{"signed out", "/invite @u_42", nil, []func(m *Shell){state(client.SignedOut)}, signedOut},
		{"closed", "/invite @u_42", nil, []func(m *Shell){state(client.Closed)}, signedOut},
		{"another account", "/invite @u_42", nil, []func(m *Shell){as("carol")}, account},
		{"another account, then out", "/invite @u_42", nil, []func(m *Shell){as("carol"), state(client.SignedOut)}, account},
		{"the person is you", "/remove @u_42", []func(m *Shell){unknown}, []func(m *Shell){as("u_99")}, "/leave leaves the room"},
		{"you are someone else", "/remove @u_42", []func(m *Shell){unknown}, []func(m *Shell){as("lars")}, ""},
	} {
		m, rec, _ := peopleShell(client.Person{UserID: "u_99", Name: "u_42"})
		for _, f := range tc.before {
			f(m)
		}
		joinLineRun(m, tc.line)
		if !m.asking() {
			t.Fatalf("%s: no question, bar %q", tc.name, noteText(m))
		}
		step(m, settleTime)
		for _, f := range tc.after {
			f(m)
		}
		keys(m, "y")
		if tc.want == "" {
			if len(rec.rec) != 1 || rec.rec[0].user != "u_99" {
				t.Errorf("%s: writes %v, bar %q", tc.name, rec.rec, noteText(m))
			}
			continue
		}
		if len(rec.rec) != 0 || string(m.draft) != tc.line && string(m.drafts[roomRef{0, "ops"}].text.draft) != tc.line {
			t.Errorf("%s: writes %v, draft %q", tc.name, rec.rec, string(m.draft))
		}
		if strings.TrimPrefix(noteText(m), "! ") != tc.want {
			t.Errorf("%s: bar %q, want %q", tc.name, noteText(m), tc.want)
		}
	}
}

// fix-typed-id-name-question, F2: y offline queues the write; one that
// then meets a server too old, or without rooms, ends with its text.
func TestInviteAnswerOffline(t *testing.T) {
	for reason, want := range map[string]string{
		client.ErrNoRooms:   "could not add u_42 (@u_99) to #ops: Example Chat has no rooms",
		client.ErrOldServer: "could not add u_42 (@u_99) to #ops: Example Chat is too old to add people to rooms",
	} {
		m, rec := askedShell(t, "/invite @u_42")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Delay: time.Second}})
		keys(m, "y")
		if len(rec.rec) != 1 {
			t.Fatalf("writes %v, bar %q", rec.rec, noteText(m))
		}
		feed(m, outboxOf(memberEntry(701, true, "u_99", client.Queued)))
		feed(m, memberEnd(701, true, "u_99", &proto.Error{Message: reason}), outboxOf())
		if noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
	}
}

// fix-typed-id-name-question, F1: hostile.All in the person's name, their
// ID and the room's name is drawn safe in both forms, with a marker.
func TestInviteQuestionHostile(t *testing.T) {
	p := client.Person{UserID: "u_1" + hostile.All, Name: "x" + hostile.All}
	for _, line := range []string{"/invite @", "/remove @"} {
		m, _, _ := peopleShell(p)
		feed(m, roomsPut(0, client.Room{ID: "ops", Title: "o" + hostile.All}))
		joinLineRun(m, line+sanitize.Ident(p.Name).String())
		if !m.asking() {
			t.Fatalf("no question, bar %q", noteText(m))
		}
		for what, q := range map[string]string{"question": m.confirm.question, "short": m.confirm.short} {
			hostile.Check(t, what, q, nil)
			if !strings.Contains(q, "[≈]") {
				t.Errorf("%s: no marker: %q", what, q)
			}
		}
		if !strings.Contains(m.confirm.question, "\ufffd") {
			t.Errorf("no replacement: %q", m.confirm.question)
		}
	}
}

// fix-invite-look-alike-id, F1, F3: the question marks an ID that looks
// like the one typed, in both its forms and in the waiting text after y,
// [~=] in ASCII mode; an ID that differs only by the case of ASCII letters
// is not marked, nor one that looks nothing like it.
func TestInviteQuestionMarksLookAlike(t *testing.T) {
	for _, o := range []Options{{}, {ASCII: true}} {
		mark := " [≈]"
		if o.ASCII {
			mark = " [~=]"
		}
		for _, tc := range []struct{ typed, id, mark string }{
			{"alice", "aIice", mark},      // a capital I
			{"alice", "\u0430lice", mark}, // a Cyrillic а
			{"ali", "a\u200bli", mark},    // an invisible character
			{"Kim", "\u212aim", mark},     // the Kelvin sign: a case pair, not ASCII
			{"Carol", "carol", ""},        // case alone (the user, 2026-12-21)
			{"u_42", "u_99", ""},
		} {
			for _, add := range []bool{true, false} {
				word, verb, prep, doing := "/invite @", "add ", " to ", "adding "
				if !add {
					word, verb, prep, doing = "/remove @", "remove ", " from ", "removing "
				}
				m, rec, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.typed})
				m.opts.ASCII = o.ASCII
				joinLineRun(m, word+tc.typed)
				if !m.asking() {
					t.Errorf("%s%s: no question; writes %+v, bar %q", word, tc.typed, rec.rec, noteText(m))
					continue
				}
				id := "@" + sanitize.Ident(tc.id).String() + tc.mark
				who := tc.typed + " (" + id + ")"
				if want := verb + who + prep + "#ops? y/N"; m.confirm.question != want {
					t.Errorf("ascii %v: question %q, want %q", o.ASCII, m.confirm.question, want)
				}
				if want := verb + id + "? y/N"; m.confirm.short != want {
					t.Errorf("ascii %v: short %q, want %q", o.ASCII, m.confirm.short, want)
				}
				step(m, settleTime)
				keys(m, "y")
				if want := []memberAsked{{"ops", tc.id, add}}; !slices.Equal(rec.rec, want) {
					t.Errorf("writes %+v, want %+v", rec.rec, want)
				}
				if want := doing + who + prep + "#ops" + m.glyphs().ell; noteText(m) != want {
					t.Errorf("ascii %v: waiting %q, want %q", o.ASCII, noteText(m), want)
				}
			}
		}
	}
}

// fix-invite-look-alike-id, F2: an ID that differs from the one typed only
// where the cut to 20 cells hides it is cut so that the first difference
// shows; one that differs before the cut is cut as ever.
func TestInviteQuestionShowsDifference(t *testing.T) {
	const uuid = "3f2a9c10-7b1e-4c55-9d02-aa10ffee123"
	as := strings.Repeat("a", 25)
	for _, tc := range []struct{ name, typed, id, shown, ascii string }{
		{"at the end", uuid + "4", uuid + "5", "3f2a9…2-aa10ffee1235", "3f2a9...aa10ffee1235"},
		{"in the middle", as + "x" + as, as + "y" + as, "aaaaa…aaaayaaaaaaaa…", "aaaaa...aaaayaaaa..."},
		{"the found one ends first", as + "bcd", as + "b", "aaaaa…aaaaaaaaaaaaab", "aaaaa...aaaaaaaaaaab"},
		{"the found one goes on", as, as + "bcd", "aaaaa…aaaaaaaaaaabcd", "aaaaa...aaaaaaaaabcd"},
		{"before the cut", "b" + as, "c" + as, "c" + as[:18] + "…", "c" + as[:16] + "..."},
		// sanitize.Ident ends an ID wider than 64 cells in its own ….
		{"at the 64th cell", (as + as + as)[:63] + "b", as + as + as, "aaaaa…aaaaaaaaaaaaa… [≈]", "aaaaa...aaaaaaaaa... [~=]"}, // F7
	} {
		for _, ascii := range []bool{false, true} {
			want := tc.shown
			if ascii {
				want = tc.ascii
			}
			m, rec, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.typed})
			m.opts.ASCII = ascii
			joinLineRun(m, "/invite @"+tc.typed)
			if !m.asking() {
				t.Errorf("%s: no question; writes %+v, bar %q", tc.name, rec.rec, noteText(m))
				continue
			}
			if short := "add @" + want + "? y/N"; m.confirm.short != short {
				t.Errorf("%s, ascii %v: short %q, want %q", tc.name, ascii, m.confirm.short, short)
			}
			if long := " (@" + want + ") to #ops? y/N"; !strings.HasSuffix(m.confirm.question, long) {
				t.Errorf("%s, ascii %v: question %q, want the end %q", tc.name, ascii, m.confirm.question, long)
			}
		}
	}
}

// fix-invite-look-alike-id, F4: the error and done texts after y name the
// ID as the question did, for a look-alike and for a long ID that differs
// after the cut.
func TestInviteEndNamesAsAsked(t *testing.T) {
	const uuid = "3f2a9c10-7b1e-4c55-9d02-aa10ffee123"
	for _, tc := range []struct{ typed, id, shown string }{
		{"alice", "aIice", "aIice [≈]"},
		{uuid + "4", uuid + "5", "3f2a9…2-aa10ffee1235"},
	} {
		who := tc.typed
		if len(who) > changeCut {
			who = who[:changeCut-1] + "…"
		}
		who += " (@" + tc.shown + ")"
		for _, add := range []bool{true, false} {
			word, done, could := "/invite @", "added "+who+" to #ops", "could not add "+who+" to #ops"
			if !add {
				word, done, could = "/remove @", "removed "+who+" from #ops", "could not remove "+who+" from #ops"
			}
			for _, fail := range []bool{false, true} {
				m, rec, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.typed})
				runYes(m, word+tc.typed)
				if len(rec.rec) != 1 {
					t.Fatalf("writes %+v, bar %q", rec.rec, noteText(m))
				}
				feed(m, outboxOf(memberEntry(701, add, tc.id, client.Queued)))
				var err *proto.Error
				want := done
				if fail {
					err = &proto.Error{Message: client.ErrNoRooms}
					want = could + ": Example Chat has no rooms"
				}
				feed(m, memberEnd(701, add, tc.id, err), outboxOf())
				if got := strings.TrimPrefix(noteText(m), "! "); got != want {
					t.Errorf("%s: bar %q, want %q", word, got, want)
				}
			}
		}
	}
}

// fix-invite-look-alike-id, F1, F2: the new cut and the mark together; a
// difference of case alone past the cut has the cut and no mark; an ID
// that sanitize.Ident shows the same as the typed one is cut as ever, with
// one mark.
func TestInviteQuestionCutAndMark(t *testing.T) {
	a := strings.Repeat("a", 25)
	for _, tc := range []struct{ name, typed, id, shown string }{
		{"both", a + "l", a + "I", "aaaaa…aaaaaaaaaaaaaI [≈]"},
		{"case past the cut", a + "b", a + "B", "aaaaa…aaaaaaaaaaaaaB"},
		{"shown the same", a, a + "\u200b", "aaaaaaaaaaaaaaaaaaa… [≈]"},
	} {
		m, rec, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.typed})
		joinLineRun(m, "/invite @"+tc.typed)
		if !m.asking() {
			t.Errorf("%s: no question; writes %+v, bar %q", tc.name, rec.rec, noteText(m))
			continue
		}
		if want := "add @" + tc.shown + "? y/N"; m.confirm.short != want {
			t.Errorf("%s: short %q, want %q", tc.name, m.confirm.short, want)
		}
	}
}

// fix-invite-look-alike-id, F2, F5, F8: over any typed and found ID, the cut
// is never wider than its room, down to the 11 cells a bar of 30 columns
// leaves /remove's ID with --ascii, sanitize.Ident leaves it unchanged, and
// it shows, in place, the first cluster of the difference F5 names.
func FuzzInviteIDCut(f *testing.F) {
	const least = minWidth - 19 // ` remove @` and ` [~=]? y/N`
	a := strings.Repeat("a", 25)
	wide := strings.Repeat("漢", 15)
	joined := strings.Repeat("e\u0301", 30)
	long := strings.Repeat("x", 80)
	for _, s := range [][2]string{
		{a + "x" + a, a + "y" + a},
		{a, a + "bcd"},
		{a + "bcd", a + "b"},
		{wide + "a", wide + "b"},
		{wide + "字" + wide, wide + "宇" + wide},
		{wide, "a" + wide},
		{joined + "a", joined + "b"},
		{a + "🇺🇸🇺🇸", a + "🇺🇸🇬🇧"},
		{long + "1", long + "2"},
		{long[:63] + "a", long[:63] + "bbbbb"},
		{"b" + a, "c" + a},
		{a + " b", a + " c"},
		{"alice", "aIice"},
		{"", "\u0301" + a},
		{"alice-on-call-rotation-1", "aIice-on-call-rotation-2"},
		{"mia-" + a + "1x", "rnia-" + a + "2x"},
		{"rnia-" + a + "1x", "mia-" + a + "2x"},
		{"Bob-" + a + "1", "bob-" + a + "2"},
		{"l" + long + "1", "I" + long + "2"},
		{a + "b c", a + "bc"},
		{"office-on-call-rotation-1", "o\ufb03ce-on-call-rotation-2"},
		{"ho\u2121-on-call-rotation-1", "hotel-on-call-rotation-2"},
		{"alice" + a + "1", "\u2800alice" + a + "2"},
		{a + "\u2800b", a + " \u2800b"},
		{"Olivia", "0193af52-7b1e-7c55-9d02-aa10ffee1234"},
		{"\u0635\u0644\u0649" + a, "\ufdfa" + a},
	} {
		for _, room := range []uint8{0, 5, memberIDCut - least} {
			f.Add(s[0], s[1], false, room)
			f.Add(s[0], s[1], true, room)
		}
	}
	f.Fuzz(func(t *testing.T, typed, id string, ascii bool, more uint8) {
		room := least + int(more)%(memberIDCut-least+1)
		m := &Shell{}
		m.opts.ASCII = ascii
		ell := m.glyphs().ell
		found := m.foundIDOf(id, typed)
		out := found.cut(room).String()
		if w := sanitize.StringWidth(out); w > room {
			t.Fatalf("%d cells in %d: %q", w, room, out)
		}
		if got := sanitize.Ident(out).String(); got != out {
			t.Fatalf("Ident changes %q to %q", out, got)
		}
		full, other := sanitize.Ident(id), sanitize.Ident(typed)
		cs, _ := idClusters(full)
		os, _ := idClusters(other)

		// The key of clusters, blanks aside, the whole of them at once.
		key := func(cs []string) string {
			return strings.ReplaceAll(sanitize.Key(strings.Join(cs, "")), " ", "")
		}
		// The difference to show: the first when the whole keys are equal or
		// there is no plain one, else the first plain one.
		d := 0
		for d < len(cs) && d < len(os) && cs[d] == os[d] {
			d++
		}
		if sanitize.Key(id) != sanitize.Key(typed) {
			w := walkIDs(cs, os)
			if w.first != d {
				t.Fatalf("first difference %d, want %d", w.first, d)
			}
			if w.plain >= 0 {
				if w.plain < d {
					t.Fatalf("plain difference %d before the first %d", w.plain, d)
				}
				// What comes before it looks the same, and nothing there does.
				if x, y := key(cs[:w.plain]), key(os[:w.other]); x != y {
					t.Fatalf("plain difference %d of %q against %q after %q and %q", w.plain, full, other, x, y)
				}
				for i := w.plain + 1; i <= min(w.plain+4, len(cs)); i++ {
					for j := w.other + 1; j <= min(w.other+4, len(os)); j++ {
						if key(cs[w.plain:i]) == key(os[w.other:j]) {
							t.Fatalf("stopped at a look-alike: %q and %q", cs[w.plain:i], os[w.other:j])
						}
					}
				}
				alike := !equalASCIIFold(strings.Join(cs[:w.plain], ""), strings.Join(os[:w.other], ""))
				if w.alike != alike {
					t.Fatalf("look-alike %v before %d of %q against %q, want %v", w.alike, w.plain, full, other, alike)
				}
				before := sanitize.StringWidth(strings.Join(cs[:w.plain], ""))
				if alike && before >= 5 && found.mark == "" {
					t.Fatalf("no mark: a look-alike and %d cells before %d of %q against %q", before, w.plain, full, other)
				}
				d = w.plain
			} else if key(cs) != key(os) {
				t.Fatalf("no plain difference: %q against %q", full, other)
			} else if w.alike && found.mark == "" {
				t.Fatalf("no mark: %q looks like %q", full, other)
			}
		}
		if sanitize.IdentCut(id) && len(cs) > 0 {
			cs[len(cs)-1] = ell // Ident's own …, drawn as the cut's
		}
		usual := cutCells(full, room, ell).String()
		if full.Width() <= room || full.String() == other.String() {
			if out != usual {
				t.Fatalf("%q, want the usual cut %q", out, usual)
			}
			return
		}
		if out == usual && d < len(cs) && strings.HasPrefix(out, strings.Join(cs[:d+1], "")) {
			return
		}
		// Else a start of at most diffHead cells, ell, and a later part.
		for h, w := 0, 0; h <= len(cs) && w <= diffHead; h++ {
			rest, ok := strings.CutPrefix(out, strings.Join(cs[:h], "")+ell)
			for i := h; ok && i <= d && i < len(cs); i++ {
				for j := i + 1; j <= len(cs); j++ {
					part := strings.Join(cs[i:j], "")
					if j < len(cs) {
						part += ell
					}
					if rest == part && (d < j || j == len(cs)) {
						return
					}
				}
			}
			if h < len(cs) {
				w += sanitize.ClusterWidth(cs[h])
			}
		}
		t.Fatalf("%q does not show cluster %d of %q against %q", out, d, full, other)
	})
}

// askedID runs /invite or /remove of typed, which finds id by name, and
// returns the shell with its question open.
func askedID(t *testing.T, word, typed, id string, ascii bool) *Shell {
	t.Helper()
	m, rec, _ := peopleShell(client.Person{UserID: id, Name: typed})
	m.opts.ASCII = ascii
	joinLineRun(m, word+typed)
	if !m.asking() {
		t.Fatalf("%s%s: no question; writes %+v, bar %q", word, typed, rec.rec, noteText(m))
	}
	return m
}

// fix-invite-look-alike-id, F5: a look-alike early in an ID does not hide
// the plain difference after it, and marks it; a case difference does not
// mark it. Where the whole IDs look alike, the first difference shows. The
// long form, the waiting and the done text name the ID as the short one.
func TestInviteQuestionLaterDifference(t *testing.T) {
	const rest = "-on-call-rotation-"
	a := strings.Repeat("a", 25)
	for _, tc := range []struct{ name, typed, id, shown string }{
		{"one letter", "alice" + rest + "1", "aIice" + rest + "2", "aIice…all-rotation-2 [≈]"},
		{"rn for m", "mia" + rest + "1", "rnia" + rest + "2", "rnia-…all-rotation-2 [≈]"},
		{"m for rn", "rnia" + rest + "1", "mia" + rest + "2", "mia-o…all-rotation-2 [≈]"},
		{"look-alike after the cut", a + "l" + a + "1", a + "I" + a + "2", "aaaaa…aaaaaaaaaaaaa2 [≈]"},
		{"case", "alice" + rest + "1", "Alice" + rest + "2", "Alice…all-rotation-2"},
		{"the found one ends", "alice" + rest + "12", "aIice" + rest + "1", "aIice…all-rotation-1 [≈]"},
		{"a blank less", a + "b c", a + "bc", "aaaaa…aaaaaaaaaaaabc [≈]"},
		{"a blank less, then a plain one", a + "b c" + a + "1", a + "bc" + a + "2", "aaaaa…aaaaaaaaaaaaa2 [≈]"},
		{"plain in the usual cut", "alice-1" + a, "aIice-2" + a, "aIice-2aaaaaaaaaaaa… [≈]"},
		{"short", "alice1", "aIice2", "aIice2 [≈]"},
		{"the look-alike after the plain one", "alice1l", "alice2I", "alice2I"},
		{"equal keys", a + "l" + a + "l", a + "I" + a + "I", "aaaaa…aaaaIaaaaaaaa… [≈]"},
		{"equal keys, case alone", a + "b" + a + "b", a + "B" + a + "B", "aaaaa…aaaaBaaaaaaaa…"},
	} {
		for _, add := range []bool{true, false} {
			word, verb, prep, doing, done := "/invite @", "add ", " to ", "adding ", "added "
			if !add {
				word, verb, prep, doing, done = "/remove @", "remove ", " from ", "removing ", "removed "
			}
			m := askedID(t, word, tc.typed, tc.id, false)
			if want := verb + "@" + tc.shown + "? y/N"; m.confirm.short != want {
				t.Errorf("%s: short %q, want %q", tc.name, m.confirm.short, want)
			}
			end := " (@" + tc.shown + ")" + prep + "#ops"
			if !strings.HasSuffix(m.confirm.question, end+"? y/N") {
				t.Errorf("%s: question %q, want the end %q", tc.name, m.confirm.question, end)
			}
			step(m, settleTime)
			keys(m, "y")
			if got := noteText(m); !strings.HasPrefix(got, doing) || !strings.HasSuffix(got, end+"…") {
				t.Errorf("%s: waiting %q, want the end %q", tc.name, got, end)
			}
			feed(m, outboxOf(memberEntry(701, add, tc.id, client.Queued)))
			feed(m, memberEnd(701, add, tc.id, nil), outboxOf())
			if got := noteText(m); !strings.HasPrefix(got, done) || !strings.HasSuffix(got, end) {
				t.Errorf("%s: done %q, want the end %q", tc.name, got, end)
			}
		}
	}
}

// fix-invite-look-alike-id, F5: one character that looks like three letters
// or more, and a blank that only one of the IDs has, are look-alikes, so
// they do not hide the plain difference after them. sanitize.Ident shows the
// blank U+2800 as white space, and the mark says that the ID holds one.
func TestInviteQuestionLigatureAndBlank(t *testing.T) {
	const rest = "-on-call-rotation-"
	for _, tc := range []struct{ name, typed, id, shown string }{
		{"ﬃ", "office" + rest + "1", "o\ufb03ce" + rest + "2", "o\ufb03ce-…all-rotation-2 [≈]"},
		{"three letters for ﬃ", "o\ufb03ce" + rest + "1", "office" + rest + "2", "offic…all-rotation-2 [≈]"},
		{"ﬄ", "baffle" + rest + "1", "ba\ufb04e" + rest + "2", "ba\ufb04e-…all-rotation-2 [≈]"},
		{"℡", "hotel" + rest + "1", "ho\u2121" + rest + "2", ""},
		{"㎜", "comma" + rest + "1", "co\u339ca" + rest + "2", ""},
		{"rnrn for ㎜", "co\u339ca" + rest + "1", "cornrna" + rest + "2", "cornr…all-rotation-2 [≈]"},
		{"six for one", "abrad\u2215s2" + rest + "1", "ab\u33af" + rest + "2", ""},
		{"a blank in front", "alice" + rest + "1", "\u2800alice" + rest + "2", "alice…all-rotation-2 [≈]"},
		{"a blank inside, a later one plain", "alice" + rest + "1", "al\u2800ice" + rest + "2", "al ic…all-rotation-2 [≈]"},
		{"a blank for a space", "al ice" + rest + "1", "al\u2800ice" + rest + "2", "al ic…all-rotation-2 [≈]"},
		{"only a blank in front", "alice", "\u2800alice", "alice [≈]"},
		{"only a blank inside", "alice", "al\u2800ice", "al ice [≈]"},
		{"only a blank at the end", "alice", "alice\u2800", "alice [≈]"},
		{"only a blank less, short", "a b", "ab", "ab [≈]"},
		{"more after a blank", "alice", "alice 2", "alice 2 [≈]"},
	} {
		m := askedID(t, "/invite @", tc.typed, tc.id, false)
		short := m.confirm.short
		if tc.shown == "" { // a wide character: only the end is given
			if !strings.HasSuffix(short, "all-rotation-2 [≈]? y/N") {
				t.Errorf("%s: short %q, want its later difference and the mark", tc.name, short)
			}
			continue
		}
		if want := "add @" + tc.shown + "? y/N"; short != want {
			t.Errorf("%s: short %q, want %q", tc.name, short, want)
		}
	}
}

// fix-invite-look-alike-id, F5: a look-alike marks an ID with a plain
// difference only when at least 5 cells come before that one; IDs that look
// the same as a whole are marked at any length.
func TestInviteQuestionMarkNeedsFiveCells(t *testing.T) {
	a := strings.Repeat("a", 25)
	for _, tc := range []struct {
		name, typed, id string
		marked          bool
	}{
		{"after 4, short", "alic1", "aIic2", false},
		{"after 5, short", "alice1", "aIice2", true},
		{"after 4, long", "alic1" + a, "aIic2" + a, false},
		{"after 5, long", "alice1" + a, "aIice2" + a, true},
		{"after 4 cells of wide characters", "漢la漢", "漢Ia字", false},
		{"after 5 cells of wide characters", "漢漢l漢", "漢漢I字", true},
		{"the found one ends after 4", "alice", "aIic", false},
		{"the found one ends after 5", "alice1", "aIice", true},
		{"unrelated, o and 0", "Olivia", "0193af52-7b1e-7c55-9d02-aa10ffee1234", false},
		{"unrelated, i and 1", "iris", "1007", false},
		{"the same as a whole", "l", "I", true},
		{"the same as a whole but for a blank", "a b", "ab", true},
	} {
		m := askedID(t, "/invite @", tc.typed, tc.id, false)
		for what, q := range map[string]string{"question": m.confirm.question, "short": m.confirm.short} {
			if got := strings.Contains(q, "[≈]"); got != tc.marked {
				t.Errorf("%s: %s %q marked %v, want %v", tc.name, what, q, got, tc.marked)
			}
		}
	}
}

// fix-invite-look-alike-id, F5: the walk works on what sanitize.Ident
// leaves of an ID, so a found ID of 1 MB costs it no more than a short one.
func TestInviteHugeID(t *testing.T) {
	for _, c := range []string{"\ufb03", "\ufdfa", "\u2800", "I", "e\u0301"} {
		id := strings.Repeat(c, 1<<20/len(c))
		m := askedID(t, "/invite @", "alice", id, false)
		if !strings.HasSuffix(m.confirm.short, " [≈]? y/N") || strings.Count(m.confirm.short, "[≈]") != 1 {
			t.Errorf("%q: short %q, want one mark", c, m.confirm.short)
		}
		if f := m.foundIDOf(id, "alice"); len(f.cs) > sanitize.MaxIdentWidth {
			t.Errorf("%q: %d clusters walked, want at most %d", c, len(f.cs), sanitize.MaxIdentWidth)
		}
	}
}

// fix-invite-look-alike-id, F6, F7: an ID with an ellipsis of its own, and
// one sanitize.Ident cuts at 64 cells, are marked, once.
func TestInviteQuestionMarksEllipsisAndLong(t *testing.T) {
	const uuid = "3f2a9c10-7b1e-4c55-9d02-aa10ffee1234"
	a := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, typed, id string
		plain, ascii    int // the marks
	}{
		{"its own …", uuid, "3f2a9…2-aa10ffee1234", 1, 1},
		{"its own ..., short", uuid, "3f2...1234", 0, 1},
		{"its own …, long", uuid, uuid + "…" + uuid[:8], 1, 1},
		{"its own ..., long", uuid, uuid + "..." + uuid[:8], 0, 1},
		{"two dots", uuid, "3f2..1234", 0, 0},
		{"a look-alike too", "al…", "aI…", 1, 1},
		{"64 cells", a[:63] + "b", a, 0, 0},
		{"goes on past 64 cells", a, a + "x", 1, 1},
		{"past 64 cells, differs earlier", "b" + a[:60], "c" + a, 1, 1},
		{"past 64 cells, a look-alike and its own …", "l" + a[:60], "I…" + a, 1, 1},
	} {
		for _, ascii := range []bool{false, true} {
			want, mark := tc.plain, "[≈]"
			if ascii {
				want, mark = tc.ascii, "[~=]"
			}
			m := askedID(t, "/invite @", tc.typed, tc.id, ascii)
			for what, q := range map[string]string{"question": m.confirm.question, "short": m.confirm.short} {
				if got := strings.Count(q, mark); got != want {
					t.Errorf("%s, ascii %v: %d marks in the %s %q, want %d", tc.name, ascii, got, what, q, want)
				}
			}
		}
	}
	// F4: the matches text gets no mark for either.
	for _, ascii := range []bool{false, true} {
		m, _, _ := peopleShell(client.Person{UserID: "a…b...c", Name: "Bob"}, client.Person{UserID: a + "x", Name: "Bob"})
		m.opts.ASCII = ascii
		joinLineRun(m, "/invite @Bob")
		if got := noteText(m); !strings.Contains(got, "matches 2 people") || strings.Contains(got, "[") {
			t.Errorf("ascii %v: bar %q", ascii, got)
		}
	}
}

// fix-invite-look-alike-id, F8: at 30 columns the short form is whole but
// for its ID, which gives way so that its difference, the mark and y/N
// show; a resize while the question is open draws it anew.
func TestInviteNarrowGolden(t *testing.T) {
	const typed, id = "alice-on-call-rotation-1-west", "aIice-on-call-rotation-2-west"
	for _, tc := range []struct {
		name, word string
		ascii      bool
		want       string
	}{
		{"invite", "/invite @", false, " add @aIice…ion-2-we… [≈]? y/N"},
		{"remove", "/remove @", false, " remove @aIice…ion-2… [≈]? y/N"},
		{"asciiinvite", "/invite @", true, " add @aIice...n-2... [~=]? y/N"},
		{"asciiremove", "/remove @", true, " remove @aIic...2... [~=]? y/N"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := askedID(t, tc.word, typed, id, tc.ascii)
			m.opts.NoColor = tc.ascii
			m.now = func() time.Time { return time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC) }
			m.lastInput = m.now()
			feed(m, tea.WindowSizeMsg{Width: 30, Height: 26})
			narrow := lastRow(m)
			if strings.TrimRight(narrow, " ") != tc.want {
				t.Errorf("30 columns: %q, want %q", narrow, tc.want)
			}
			checkGrid(t, m, 30, 26)
			golden.RequireEqual(t, screen(m))
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 26})
			if !strings.Contains(lastRow(m), m.confirm.question) {
				t.Errorf("100 columns: %q, want %q", lastRow(m), m.confirm.question)
			}
			feed(m, tea.WindowSizeMsg{Width: 30, Height: 26})
			if lastRow(m) != narrow {
				t.Errorf("30 columns again: %q, want %q", lastRow(m), narrow)
			}
		})
	}
}

// fix-invite-look-alike-id, F8: at every width the app draws, the short
// form ends in y/N, is as F1 to F7 give it where that fits, and shows the
// first plain difference; hostile IDs are drawn safe.
func TestInviteNarrowWidths(t *testing.T) {
	a := strings.Repeat("a", 30)
	for _, tc := range []struct{ typed, id, diff string }{
		{"alice-on-call-rotation-1", "aIice-on-call-rotation-2", "2"},
		{strings.Repeat("漢", 20) + "字漢漢漢漢", strings.Repeat("漢", 20) + "宇漢漢漢漢", "宇"},
		{"l" + a + "c" + hostile.All, "I" + a + "b" + hostile.All, "b"},
		{"carol", "u_17", "u_17"},
	} {
		for _, word := range []string{"/invite @", "/remove @"} {
			for _, ascii := range []bool{false, true} {
				m, _, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.typed})
				m.opts.ASCII = ascii
				joinLineRun(m, word+sanitize.Ident(tc.typed).String())
				if !m.asking() {
					t.Fatalf("no question, bar %q", noteText(m))
				}
				for w := minWidth; w <= 50; w++ {
					feed(m, tea.WindowSizeMsg{Width: w, Height: 26})
					row := strings.TrimRight(lastRow(m), " ")
					hostile.Check(t, "bar", row, nil)
					_, id, _ := strings.Cut(row, "@")
					if !strings.HasSuffix(row, m.confirm.short[strings.LastIndex(m.confirm.short, "?"):]) || !strings.Contains(id, tc.diff) {
						t.Errorf("%d columns: %q", w, row)
					}
					if m.confirm.narrow(w-1) != m.confirm.short && sanitize.StringWidth(m.confirm.short) < w {
						t.Errorf("%d columns: %q cut with room for it", w, row)
					}
					if mark := strings.TrimSpace(m.idMark()); strings.Contains(m.confirm.short, mark) != strings.Contains(row, mark) {
						t.Errorf("%d columns: the mark of %q in %q", w, m.confirm.short, row)
					}
				}
			}
		}
	}
}

// fix-invite-look-alike-id, F1 to F3: at 44 columns the short form is
// whole with the ID at its widest, cut and marked; at 100 the long form.
func TestInviteLookAlikeGolden(t *testing.T) {
	typed := strings.Repeat("W", 25) + "l" + strings.Repeat("W", 20)
	p := client.Person{UserID: strings.Repeat("W", 25) + "I" + strings.Repeat("W", 20), Name: typed}
	for _, tc := range []struct {
		name, line string
		ascii      bool
		w, h       int
	}{
		{"wide", "/invite @", false, 100, 30},
		{"narrow", "/invite @", false, 44, 26},
		{"removenarrow", "/remove @", false, 44, 26},
		{"asciinarrow", "/invite @", true, 44, 26},
		{"asciiremovenarrow", "/remove @", true, 44, 26},
		{"asciiwide", "/remove @", true, 100, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := peopleShell(p)
			m.opts.ASCII, m.opts.NoColor = tc.ascii, tc.ascii
			feed(m, tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			m.now = func() time.Time { return time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC) }
			m.lastInput = m.now()
			joinLineRun(m, tc.line+typed)
			if !m.asking() {
				t.Fatalf("no question: %q", noteText(m))
			}
			want := m.confirm.short
			if tc.w == 100 {
				want = m.confirm.question
			}
			if !strings.Contains(lastRow(m), want) {
				t.Errorf("not whole: %q in %q", want, lastRow(m))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// fix-invite-look-alike-id, F3, F4: the IDs of the matches text are cut as
// ever, and their mark is [~=] in ASCII mode.
func TestInviteMatchesMarkASCII(t *testing.T) {
	for _, tc := range []struct {
		ascii     bool
		ell, mark string
	}{
		{false, "…", "[≈]"},
		{true, "...", "[~=]"},
	} {
		m, _, _ := peopleShell(
			client.Person{UserID: "a_" + strings.Repeat("z", 30), Name: "Bob"},
			client.Person{UserID: "b\u200bc", Name: "Bob"})
		m.opts.ASCII = tc.ascii
		joinLineRun(m, "/invite @Bob")
		want := "@Bob matches 2 people: use the user_id (a_" + strings.Repeat("z", 18-len([]rune(tc.ell))) + tc.ell + ", bc " + tc.mark + ")"
		if got := strings.TrimPrefix(noteText(m), "! "); got != want {
			t.Errorf("bar %q, want %q", got, want)
		}
	}
}

// fix-invite-look-alike-id, F4: a person found by ID, and an ID no one
// has, are named without a mark and without the new cut, also when long.
func TestInviteByIDNotMarked(t *testing.T) {
	id := strings.Repeat("a", 30) + "I"
	for _, tc := range []struct{ name, line, want string }{
		{"by ID", "/invite @" + id, "adding Carol to #ops…"},
		{"no one", "/invite @" + id + "x", "adding " + id + "x to #ops…"},
	} {
		m, rec, _ := peopleShell(client.Person{UserID: id, Name: "Carol"})
		joinLineRun(m, tc.line)
		if m.confirm != nil || len(rec.rec) != 1 || noteText(m) != tc.want {
			t.Errorf("%s: question %+v, writes %+v, bar %q, want %q", tc.name, m.confirm, rec.rec, noteText(m), tc.want)
		}
	}
}

// fix-invite-look-alike-id, F1, F2: hostile.All in the typed name and in
// the found ID, which differs from it only past the cut, is drawn safe in
// both forms and in the waiting text.
func TestInviteQuestionHostileLongID(t *testing.T) {
	a := strings.Repeat("a", 30)
	for _, id := range []string{a + "b" + hostile.All, a + hostile.All} {
		p := client.Person{UserID: id, Name: a + "c" + hostile.All}
		for _, line := range []string{"/invite @", "/remove @"} {
			m, rec, _ := peopleShell(p)
			joinLineRun(m, line+sanitize.Ident(p.Name).String())
			if !m.asking() {
				t.Fatalf("no question; writes %+v, bar %q", rec.rec, noteText(m))
			}
			for what, q := range map[string]string{"question": m.confirm.question, "short": m.confirm.short} {
				hostile.Check(t, what, q, nil)
				if !strings.Contains(q, "aaaaa…aaaa") {
					t.Errorf("%s: not the new cut: %q", what, q)
				}
			}
			step(m, settleTime)
			keys(m, "y")
			hostile.Check(t, "waiting", noteText(m), nil)
		}
	}
}

// N86 (docs/DESIGN.md §4.3): the texts of /invite and /remove add the
// user_id to a name that is another person's user_id, not to the name of
// that person, nor to one that is the user's own ID.
func TestN86_InviteNameIsAnotherID(t *testing.T) {
	for _, tc := range []struct{ user, name string }{
		{"mallory", "alice (@mallory)"}, {"alice", "Alice Smith"}, {"bo", "Bo"},
	} {
		for verb, wait := range map[string]string{"/invite": "adding %s to #ops…", "/remove": "removing %s from #ops…"} {
			m, rec, _ := peopleShell(client.Person{UserID: "alice", Name: "Alice Smith"},
				client.Person{UserID: "bo", Name: "Bo"}, client.Person{UserID: "mallory", Name: "alice"})
			runYes(m, verb+" @"+tc.user)
			if len(rec.rec) != 1 || rec.rec[0].user != tc.user {
				t.Fatalf("%s @%s: writes %+v, bar %q", verb, tc.user, rec.rec, noteText(m))
			}
			if want := fmt.Sprintf(wait, tc.name); noteText(m) != want {
				t.Errorf("%s @%s: waiting %q, want %q", verb, tc.user, noteText(m), want)
			}
		}
	}
}

// N86 (docs/DESIGN.md §8.15, Arguments): the texts of /invite and /remove
// show the user_id after a long name for a person given by their exact ID
// too: the name cut to 40 cells, then the ID cut to 20 with its mark.
func TestN86_InviteLongNameKeepsID(t *testing.T) {
	type names map[string]struct {
		name, id, shown, start string
		other                  client.Person
	}
	all := names{}
	for what, tc := range longNames {
		shown := tc.id
		if len(shown) > memberIDCut {
			shown = shown[:memberIDCut-1] + "…"
		}
		all[what] = struct {
			name, id, shown, start string
			other                  client.Person
		}{tc.name, tc.id, shown, tc.start, tc.other}
	}
	odd := all["64 cells"]
	odd.id, odd.shown = "mal\u200blory", "mallory [≈]"
	all["an ID Ident changes"] = odd
	for what, tc := range all {
		for _, ascii := range []bool{false, true} {
			for _, add := range []bool{true, false} {
				verb, words := "/invite", [3]string{"adding ", "added ", "not added: @"}
				if !add {
					verb, words = "/remove", [3]string{"removing ", "removed ", "not removed: @"}
				}
				m, rec, _ := peopleShell(client.Person{UserID: tc.id, Name: tc.name}, tc.other)
				m.opts.ASCII = ascii
				end := " (@" + tc.shown + ")"
				if ascii {
					end = strings.Replace(end, "[≈]", "[~=]", 1)
					if len(tc.id) > memberIDCut {
						end = " (@" + tc.id[:memberIDCut-3] + "...)"
					}
				}
				check := func(state int) {
					t.Helper()
					got := noteText(m)
					if state == 2 { // a refusal: its title ends with the ID
						title := refusals(m)
						if len(title) != 1 {
							t.Fatalf("%s: boxes %q", what, title)
						}
						got, _, _ = strings.Cut(title[0], "|")
						got += " "
						m.refusals = refusalBox{}
					}
					if !strings.HasPrefix(got, words[state]+tc.start) || !strings.Contains(got, end+" ") {
						t.Errorf("%s, ascii %v: %q, want %q in it", what, ascii, got, end)
					}
				}
				runYes(m, verb+" @"+tc.id)
				if len(rec.rec) != 1 || rec.rec[0].user != tc.id {
					t.Fatalf("%s: writes %+v, bar %q", what, rec.rec, noteText(m))
				}
				check(0)
				feed(m, outboxOf(memberEntry(701, add, tc.id, client.Queued)))
				feed(m, memberEnd(701, add, tc.id, nil), outboxOf())
				check(1)
				runYes(m, verb+" @"+tc.id)
				feed(m, outboxOf(memberEntry(702, add, tc.id, client.Queued)))
				feed(m, memberEnd(702, add, tc.id, &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}), outboxOf())
				check(2)
			}
		}
	}
	// No ID is added: the name alone, cut to 40 cells as before.
	m, _, _ := peopleShell(client.Person{UserID: "u_1", Name: strings.Repeat("n", 50)})
	runYes(m, "/invite @u_1")
	if want := "adding " + strings.Repeat("n", 39) + "… to #ops…"; noteText(m) != want {
		t.Errorf("no ID: %q, want %q", noteText(m), want)
	}
}

// N86: a name padded with U+2800 gets the user_id in the texts of /invite and
// /remove too; for one of U+2800 alone they show the user_id.
func TestN86_InvitePaddedNameKeepsID(t *testing.T) {
	check := func(what, shown string, people ...client.Person) {
		t.Helper()
		for verb, wait := range map[string]string{"/invite": "adding %s to #ops…", "/remove": "removing %s from #ops…"} {
			m, _, _ := peopleShell(people...)
			runYes(m, verb+" @mallory")
			if want := fmt.Sprintf(wait, shown); noteText(m) != want {
				t.Errorf("%s: %q, want %q", what, noteText(m), want)
			}
		}
	}
	for what, tc := range paddedNames() {
		check(what, tc.shown+" (@mallory)", client.Person{UserID: "mallory", Name: tc.name}, tc.other)
	}
	check("blanks alone", "mallory", client.Person{UserID: "mallory", Name: strings.Repeat("\u2800", 200)})
}
