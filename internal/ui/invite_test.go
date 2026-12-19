package ui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/charmbracelet/x/ansi"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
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
		{"/invite @carol", denied, "could not add carol to #ops: Not an owner", stWarn},
		{"/remove @carol", denied, "could not remove carol from #ops: Not an owner", stWarn},
		{"/invite @carol", &proto.Error{Code: proto.CodeDenied}, "could not add carol to #ops: " + (&proto.Error{Code: proto.CodeDenied}).Name(), stWarn},
		{"/invite @carol", &proto.Error{Message: client.ErrNoRooms}, "could not add carol to #ops: Example Chat has no rooms", stWarn},
		{"/remove @carol", &proto.Error{Message: client.ErrNoRooms}, "could not remove carol from #ops: Example Chat has no rooms", stWarn},
	} {
		m, _, _ := inviteQueued(t, tc.line)
		add := strings.HasPrefix(tc.line, "/invite")
		feed(m, memberEnd(701, add, "carol", tc.err), outboxOf())
		if noteText(m) != tc.want || m.notice.st != tc.st {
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
		safe(word+" error", noteText(m))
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
		{"/invite @carol", "Example Chat cannot add people to rooms: nothing changed"},
		{"/remove @carol", "Example Chat cannot remove people from rooms: nothing changed"},
	} {
		m, s, rec := inviteQueued(t, tc.line)
		feed(m, memberEnd(701, strings.HasPrefix(tc.line, "/invite"), "carol", &proto.Error{Code: proto.CodeUnsupported, Message: "Unsupported"}), outboxOf())
		if noteText(m) != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: bar %q, want %q", tc.line, noteText(m), tc.want)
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
		{"/invite @carol", true, rate, false, "/invite @carol failed: rate limited three times in a row; it is in the input history"},
		{"/remove @carol", false, rate, false, "/remove @carol failed: rate limited three times in a row; it is in the input history"},
		// A lost reply (B10): written, and no answer that counts.
		{"/invite @carol", true, client.Failure{Cause: client.Expired}, true, "/invite @carol failed: may not have been sent: no answer before the connection dropped; it may have been added already; it is in the input history"},
		{"/remove @carol", false, client.Failure{Cause: client.Expired}, true, "/remove @carol failed: may not have been sent: no answer before the connection dropped; it may have been removed already; it is in the input history"},
		{"/invite @carol", true, client.Failure{Cause: client.InvalidReply}, true, "/invite @carol failed: may not have been sent: the server's answer was not understood; it may have been added already; it is in the input history"},
		// Another user's sign-in fails a written entry too, which may have
		// been done (MayBePosted); an unwritten one was not.
		{"/remove @carol", false, client.Failure{Cause: client.OtherUser}, true, "/remove @carol failed: may not have been sent: signed in as another user; it may have been removed already; it is in the input history"},
		{"/invite @carol", true, client.Failure{Cause: client.OtherUser, SameAccount: true}, true, "/invite @carol failed: may not have been sent: your account's user id changed; it may have been added already; it is in the input history"},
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
	feed(m, outboxOf(failedWith(memberEntry(701, true, "carol", client.Failed), rate, false)))
	if want := "/invite @carol failed: rate limited three times in a row"; noteText(m) != want {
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
		go func() { _ = sess.Run(ctx) }()
		pump := func() {
			synctest.Wait()
			for {
				select {
				case e := <-sess.Events():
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
		if want := `could not add nobody to #ops: Unknown user "nobody"`; noteText(m) != want || m.notice.st != stWarn {
			t.Errorf("error: bar %q, want %q", noteText(m), want)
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
		{"/invite @u_17", "u_17", "adding Carol to #ops", true},                       // by ID, the name shown
		{"/remove @carol", "", "", false},                                             // no ID "carol", and Carol is the ID of another: the name
		{"/invite @bob smith", "u_30", "adding Bob Smith (@u_30) to #ops", true},      // C3
		{"/remove @BOB SMITH", "u_30", "removing Bob Smith (@u_30) from #ops", false}, // C1
		{"/invite @Zed", "x\u200by", "adding Zed (@xy [≈]) to #ops", true},            // C11
		{"/invite @lars", "lars", "adding Lars to #ops", true},                        // C12: an invite of yourself is sent
		{"/invite @nobody_1", "nobody_1", "adding nobody_1 to #ops", true},            // a valid ID is sent as typed
	} {
		m, rec, _ := peopleShell(people...)
		joinLineRun(m, tc.line)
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
	joinLineRun(m, "/remove @Lars")
	if noteText(m) != "/leave leaves the room" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	inviteKept(t, m, rec, "/remove @Lars")
	// C3: no one called it, a name with a space.
	m, rec, _ = peopleShell(people...)
	joinLineRun(m, "/invite @Dan Smith")
	if noteText(m) != "no one here is called @Dan Smith" || m.notice.st != stWarn {
		t.Errorf("bar %q", noteText(m))
	}
	inviteKept(t, m, rec, "/invite @Dan Smith")
	// No index: a4's path.
	m, _, rec2 := inviteShell(Options{}, 100, 30)
	joinLineRun(m, "/invite @carol")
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
		joinLineRun(m, tc.line)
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
	joinLineRun(m, "/remove @u_1")
	feed(m, outboxOf(memberEntry(701, false, "u_1", client.Queued)))
	feed(m, memberEnd(701, false, "u_1", &proto.Error{Code: proto.CodeDenied, Message: "Not an owner"}), outboxOf())
	if want := "could not remove Ann (@u_1) from #ops: Not an owner"; noteText(m) != want {
		t.Errorf("error: bar %q, want %q", noteText(m), want)
	}
}

// C13 (a5 B7): a failed entry typed by name says the line as typed; the
// ID form when no note is held.
func TestInviteRemoveFailedByName(t *testing.T) {
	rate := client.Failure{Cause: client.RateLimited}
	m, _, _ := peopleShell(client.Person{UserID: "u_17", Name: "Carol"})
	joinLineRun(m, "/invite @carol")
	feed(m, outboxOf(memberEntry(701, true, "u_17", client.Queued)))
	feed(m, outboxOf(failedWith(memberEntry(701, true, "u_17", client.Failed), rate, false)))
	if want := "/invite @carol failed: rate limited three times in a row; it is in the input history"; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	// Without a note (the entry came from elsewhere): the ID.
	m, _, _ = peopleShell(client.Person{UserID: "u_17", Name: "Carol"})
	feed(m, outboxOf(failedWith(memberEntry(702, false, "u_17", client.Failed), rate, false)))
	if !strings.HasPrefix(noteText(m), "/remove @u_17 failed: rate limited three times in a row") {
		t.Errorf("no note: bar %q", noteText(m))
	}
	// A long argument is cut.
	m, _, _ = peopleShell(client.Person{UserID: "u_17", Name: "Carol " + strings.Repeat("c", 50)})
	joinLineRun(m, "/invite @Carol "+strings.Repeat("c", 50))
	feed(m, outboxOf(memberEntry(701, true, "u_17", client.Queued)))
	feed(m, outboxOf(failedWith(memberEntry(701, true, "u_17", client.Failed), rate, false)))
	if got := noteText(m); !strings.Contains(got, m.glyphs().ell+" failed") || strings.Contains(got, strings.Repeat("c", 50)) {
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
	hostile.Check(t, "error", noteText(m), nil)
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
// (case ignored) is named `Name (@user_id)` in the waiting, done, error
// and failed texts; one found by ID, or whose ID is the argument in other
// case, is named as B3 says.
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
		{"/invite @carol", "Carol", "Carol"},
		{"/invite @Dan", "u_17", "Dan (@u_17)"},
	} {
		m, rec, _ := peopleShell(people...)
		ell := m.glyphs().ell
		joinLineRun(m, tc.line)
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
		joinLineRun(m, tc.line)
		feed(m, outboxOf(memberEntry(701, true, tc.id, client.Queued)))
		feed(m, memberEnd(701, true, tc.id, denied), outboxOf())
		if want := "could not add " + tc.who + " to #ops: Not an owner"; noteText(m) != want {
			t.Errorf("%q: error %q, want %q", tc.line, noteText(m), want)
		}
		// Failed: the line as typed (it names no one else).
		m, _, _ = peopleShell(people...)
		joinLineRun(m, tc.line)
		feed(m, outboxOf(memberEntry(701, true, tc.id, client.Queued)))
		e := failedWith(memberEntry(701, true, tc.id, client.Failed), rate, false)
		feed(m, outboxOf(e))
		if want := tc.line + " failed: rate limited three times in a row"; !strings.HasPrefix(noteText(m), want) {
			t.Errorf("%q: failed %q, want prefix %q", tc.line, noteText(m), want)
		}
	}
	// An ID Ident would change is marked, as in the matches text.
	m, _, _ := peopleShell(people...)
	joinLineRun(m, "/invite @hostile")
	if want := "adding Hostile (@u_42 [≈]) to #ops" + m.glyphs().ell; noteText(m) != want {
		t.Errorf("hostile: %q, want %q", noteText(m), want)
	}
	// The name is cut to 40 cells before the ID follows.
	m, _, _ = peopleShell(people...)
	joinLineRun(m, "/invite @"+strings.Repeat("W", 60))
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
