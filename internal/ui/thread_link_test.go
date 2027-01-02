package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The thread's link to its message (slice M3.7a4, docs/briefs/M3.7a4.md): a
// thread made by `t` opens with its input replying to the message.

var (
	depRef     = roomRef{0, "dep"}
	generalRef = roomRef{0, "general"}
	dep2Thread = client.Room{ID: "dep2", Title: "Second", Parent: "general"}
	bobID      = strconv.FormatInt(at(4, 14, 26), 10)
	adaID      = strconv.FormatInt(at(4, 14, 21), 10)
)

// linkOf is the reply that thread ref's draft holds, in the input or parked.
func linkOf(m *Shell, ref roomRef) *replyDraft {
	if m.draftAt == ref {
		return m.reply
	}
	return m.drafts[ref].reply
}

// wantLink reports thread ref's draft without the link to message id ("" for
// no reply at all).
func wantLink(t *testing.T, what string, m *Shell, ref roomRef, id string) {
	t.Helper()
	r := linkOf(m, ref)
	switch {
	case id == "" && r != nil:
		t.Errorf("%s: a reply to %v", what, r.id)
	case id != "" && (r == nil || !r.link || r.id.String() != id):
		t.Errorf("%s: reply %+v, want the link to %s", what, r, id)
	}
}

// asked is titleShell with `t` and Enter on bob's message: the create queued.
func asked(o Options, w, h int, recs ...rec) (*Shell, *outbox, *createRec) {
	m, s, r := titleShell(o, w, h, recs...)
	onBob(m)
	keys(m, "enter")
	return m, s, r
}

// made ends create key with room, whose row comes first.
func made(m *Shell, key uint64, row client.Room) {
	feed(m, roomsPut(0, row), createEnd(key, row.ID, nil), outboxOf())
}

// linked is the new thread #general › Deploy, open with its link and its
// empty view.
func linked(t *testing.T, o Options, w, h int) (*Shell, *outbox, *createRec) {
	t.Helper()
	m, s, r := asked(o, w, h)
	made(m, 501, deployThread)
	if m.cur != depRef || m.reply == nil || len(r.rooms) != 1 {
		t.Fatalf("view %v, reply %v, bar %q", m.cur, m.reply, noteText(m))
	}
	feed(m, replyView(m))
	return m, s, r
}

// goThread moves the view to ref, as a move by the user does.
func goThread(m *Shell, ref roomRef) {
	m.goTo(ref)
	feed(m, struct{}{})
}

// C2 (B1): the link is a reply as `r` makes it; a typed /thread makes none.
func TestThreadLinkAsReply(t *testing.T) {
	m, s, _ := linked(t, Options{}, 100, 30)
	keys(m, typed("hi")...)
	keys(m, "esc")
	if m.reply != nil || string(m.draft) != "hi" || m.top() != modeInput {
		t.Errorf("first Esc: reply %v, draft %q, mode %v", m.reply, string(m.draft), m.top())
	}
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != "" {
		t.Errorf("posts %+v", s.posts)
	}
	m, s, _ = linked(t, Options{}, 100, 30)
	feed(m, replyView(m, adaRec))
	keys(m, "up", "r")
	if m.reply == nil || m.reply.link || m.reply.id.String() != adaID {
		t.Errorf("r: reply %+v", m.reply)
	}
	keys(m, typed("yes")...)
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != adaID {
		t.Errorf("posts %+v", s.posts)
	}
	m, _, rec := titleShell(Options{}, 100, 30)
	joinLineRun(m, "/thread Deploy")
	made(m, 501, deployThread)
	if m.cur != depRef || m.reply != nil || barRow(m) != "" || len(rec.rooms) != 1 {
		t.Errorf("/thread: view %v, reply %v, bar %q", m.cur, m.reply, barRow(m))
	}
}

// C3 (B2): a thread that does not open by itself keeps its link; the draft of
// the room left holds none.
func TestThreadLinkWaits(t *testing.T) {
	join := func(m *Shell) {
		m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
		m.queueJoin(0, "lab", typedName("Lab"), joinWait{ref: m.cur, f: m.startJoinFollow(0)})
		feed(m, struct{}{})
	}
	for name, tc := range map[string]struct {
		do  func(m *Shell)
		bar string
	}{
		"a key":         {func(m *Shell) { keys(m, "x") }, "created " + "#general › " + bobTitle},
		"a switch":      {func(m *Shell) { keys(m, "ctrl+n") }, "created " + "#general › " + bobTitle},
		"a newer /join": {join, "joining #Lab…"},
	} {
		for _, answered := range []bool{false, true} {
			m, _, _ := titleShell(Options{}, 100, 30)
			keys(m, typed("half")...)
			onBob(m)
			keys(m, "enter")
			if answered {
				feed(m, createEnd(501, "dep", nil), outboxOf())
			}
			tc.do(m)
			said := noteText(m)
			here := m.cur
			if !answered {
				feed(m, createEnd(501, "dep", nil), outboxOf())
				said = noteText(m)
			}
			feed(m, roomsPut(0, deployThread))
			what := fmt.Sprintf("%s, answered %v", name, answered)
			if m.cur != here || (name != "a newer /join" || !answered) && said != tc.bar {
				t.Errorf("%s: view %v, bar %q, want %q", what, m.cur, said, tc.bar)
			}
			if d := linkOf(m, generalRef); d != nil {
				t.Errorf("%s: the old draft replies to %v", what, d.id)
			}
			wantLink(t, what, m, depRef, bobID)
			goThread(m, depRef)
			if m.reply == nil || len(m.draft) != 0 || !strings.Contains(barRow(m), "reply to Bob") {
				t.Errorf("%s: opened later: reply %v, draft %q, bar %q", what, m.reply, string(m.draft), barRow(m))
			}
		}
	}
}

// C4 (B2, B5): the other states of the create against the server and the
// connection.
func TestThreadLinkStates(t *testing.T) {
	lost := serverMsg{0, client.StateChanged{State: client.Connecting}}
	out := serverMsg{0, client.StateChanged{State: client.SignedOut}}
	other := serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}}
	none := func(what string, m *Shell) {
		t.Helper()
		for ref, d := range m.drafts {
			if d.reply != nil {
				t.Errorf("%s: a reply parked in %v", what, ref)
			}
		}
		if m.reply != nil || len(m.servers[0].cmds) != 0 || len(m.createChecks) != 0 {
			t.Errorf("%s: reply %v, notes %v, checks %v", what, m.reply, m.servers[0].cmds, m.createChecks)
		}
	}
	// The row after the result: it opens with the link.
	m, _, _ := asked(Options{}, 100, 30)
	feed(m, createEnd(501, "dep", nil), outboxOf())
	wantLink(t, "result first", m, depRef, bobID)
	feed(m, roomsPut(0, deployThread))
	if m.cur != depRef {
		t.Errorf("view %v", m.cur)
	}
	wantLink(t, "opened", m, depRef, bobID)
	// An error, a discard and a result with no room_id: no link.
	m, _, _ = asked(Options{}, 100, 30)
	feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: "no"}), outboxOf())
	none("error", m)
	m, _, _ = asked(Options{}, 100, 30)
	n := threadEntry(501, "general", bobTitle, false, client.Failed)
	feed(m, outboxOf(failedWith(n, client.Failure{Cause: client.RateLimited}, false)))
	none("discarded", m)
	m, _, _ = asked(Options{}, 100, 30)
	feed(m, createEnd(501, "", nil), outboxOf())
	none("no room_id", m)
	if want := "created #general › " + bobTitle; noteText(m) != want {
		t.Errorf("bar %q", noteText(m))
	}
	// A lost connection with the create queued: its note stays.
	m, _, _ = asked(Options{}, 100, 30)
	feed(m, lost, serverMsg{0, client.StateChanged{State: client.Live}})
	made(m, 501, deployThread)
	wantLink(t, "lost, queued", m, depRef, bobID)
	// Parked, and in the input: a lost connection and a sign-out leave it.
	for name, end := range map[string]serverMsg{"lost": lost, "signed out": out} {
		m, _, _ = asked(Options{}, 100, 30)
		feed(m, createEnd(501, "dep", nil), outboxOf(), end)
		wantLink(t, name+", parked", m, depRef, bobID)
		m, _, _ = linked(t, Options{}, 100, 30)
		feed(m, end)
		wantLink(t, name+", in the input", m, depRef, bobID)
	}
	// Signed out with the create queued: the link goes with its note; at a
	// result that still comes it is parked.
	m, _, _ = asked(Options{}, 100, 30)
	feed(m, out, createEnd(501, "dep", nil), outboxOf())
	wantLink(t, "signed out, then the result", m, depRef, bobID)
	// Another user_id with the create in flight: the check of a private one
	// starts at the result.
	sec := func() (*Shell, client.Room, client.Room) {
		t.Helper()
		m, _, _ := titleShell(Options{}, 100, 30)
		feed(m, roomsPut(0, secretRoom))
		m.cur = roomRef{0, "sec"}
		feed(m, struct{}{}, replyView(m, adaRec, bobRec))
		onBob(m)
		keys(m, "enter")
		pub := client.Room{ID: "dep", Title: "Deploy", Parent: "sec"}
		priv := pub
		priv.Private = true
		return m, pub, priv
	}
	m, _, priv := sec()
	feed(m, other, createEnd(501, "dep", nil), outboxOf())
	if len(m.createChecks) != 1 || m.createChecks[0].link == nil {
		t.Fatalf("checks %+v", m.createChecks)
	}
	feed(m, roomsPut(0, priv))
	wantLink(t, "another user_id", m, depRef, bobID)
	// The check pending: a lost connection, a sign-out and another user_id
	// end it, and the link with it.
	for name, end := range map[string]serverMsg{"lost": lost, "signed out": out, "another user_id": other} {
		m, _, priv = sec()
		feed(m, createEnd(501, "dep", nil), outboxOf())
		wantLink(t, name+", check pending", m, depRef, "")
		feed(m, end)
		if len(m.createChecks) != 0 {
			t.Errorf("%s: checks %v", name, m.createChecks)
		}
		feed(m, roomsPut(0, priv))
		wantLink(t, name+", row after", m, depRef, "")
	}
	// A frame without rooms ends no check.
	m, _, _ = sec()
	feed(m, createEnd(501, "dep", nil), outboxOf())
	srvFrame(m, 0, "Example Chat", "history", "command")
	if len(m.createChecks) != 1 || m.createChecks[0].link == nil {
		t.Errorf("no rooms: checks %+v", m.createChecks)
	}
	// `t` in the thread and back, by Esc and by Enter: the link comes back,
	// and the new create has its own.
	m, _, r := linked(t, Options{}, 100, 30)
	first := m.reply
	feed(m, replyView(m, adaRec))
	m.enterSelect()
	keys(m, "G", "t")
	if m.reply != nil || !m.titling() {
		t.Fatalf("reply %v, titling %v", m.reply, m.titling())
	}
	keys(m, "esc")
	if m.reply != first {
		t.Errorf("Esc: reply %v", m.reply)
	}
	m.enterSelect()
	keys(m, "G", "t", "enter")
	if m.reply != first || len(r.rooms) != 2 || m.servers[0].cmds[502].link.id.String() != adaID {
		t.Errorf("Enter: reply %v, creates %v", m.reply, r.rooms)
	}
}

// C5 (B4): each line apron-tui runs itself leaves the link, /leave aside; a
// server command and a post end it.
func TestThreadLinkCommands(t *testing.T) {
	lines := map[string]string{
		"/set": "/set return lf", "/add-server": "/add-server wss://chat.example/", "/read": "/read",
		"/reconnect": "/reconnect", "/refresh": "/refresh", "/prefs": "/prefs", "/mouse": "/mouse", "/keys": "/keys", "/help": "/help", "/quit": "/quit",
		"/nick": "/nick larry", "/join": "/join general", "/create": "/create Ops room",
		"/create-private": "/create-private Ops room", "/thread": "/thread Next", "/leave": "/leave",
		"/rename": "/rename Other", "/topic": "/topic words", "/invite": "/invite @bob",
		"/remove": "/remove @bob", "/log": "/log", "/mute": "/mute", "/unmute": "/unmute", "/status": "/status dnd",
		"/upload": "/upload a.png", "/notify": "/notify test", "/members": "/members",
	}
	setup := func(t *testing.T, word string, reply bool) *Shell {
		t.Helper()
		m, _, _ := linked(t, Options{}, 100, 30)
		caps := []string{"rooms", "history", "command", "status"}
		if word == "/help" {
			caps = []string{"rooms", "history"} // else the server's command
		}
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Title: "Example Chat", Capabilities: caps, Status: []string{"dnd"}}}})
		m.sendName = func(int, string) (uint64, error) { return 201, nil }
		m.setStatus = func(int, string) bool { return true }
		m.setMute = func(int, string, client.Mute) bool { return true }
		m.updateRoom = func(int, string, client.RoomFields) (uint64, error) { return 301, nil }
		m.writeMember = func(int, string, string, bool) (uint64, error) { return 302, nil }
		m.leaveRoom = func(int, string) (uint64, error) { return 303, nil }
		m.markHook = func(int, client.MarkAsk) bool { return true }
		m.reconnect = func(int) {}
		if word == "/reconnect" {
			feed(m, serverMsg{1, client.StateChanged{State: client.Backoff}})
		}
		if !reply {
			m.reply = nil
		}
		return m
	}
	walked := 0
	for _, row := range bindings {
		if row.run == nil {
			continue
		}
		for _, c := range row.commands {
			word, _, _ := strings.Cut(c, " ")
			line, ok := lines[word]
			if !ok {
				t.Errorf("%s: no line here: add it, so that its effect on a thread's link is checked", word)
				continue
			}
			walked++
			for _, reply := range []bool{true, false} {
				m := setup(t, word, reply)
				if !reply {
					m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
				}
				joinLineRun(m, line)
				// /refresh is refused in a room I have joined, so its line and
				// any reply stay (M4.1e1, B7). /upload's line stays until its
				// question's y, and the reply with it (M4.2a4, B3, B15).
				refused := word == "/refresh" || word == "/upload"
				if d := linkOf(m, depRef); word != "/leave" && reply {
					wantLink(t, word, m, depRef, bobID)
				} else if d != nil && !refused {
					t.Errorf("%s, link %v: reply %+v", word, reply, d)
				}
				if m.draftAt == depRef && len(m.draft) != 0 && !refused {
					t.Errorf("%s: not taken: draft %q, bar %q", word, string(m.draft), noteText(m))
				}
			}
		}
	}
	if walked < len(lines) {
		t.Errorf("walked %d of %d", walked, len(lines))
	}
	// A private thread's /leave asks; the view may move; yes ends the link.
	for _, moved := range []bool{false, true} {
		m := setup(t, "/leave", true)
		m.roomOf(depRef).private = true
		joinLineRun(m, "/leave")
		if moved {
			goThread(m, generalRef)
			m.confirm.yes()
		} else {
			keys(m, "y")
		}
		wantLink(t, "private /leave", m, depRef, "")
	}
	// /invite accepted after the view moved.
	m := setup(t, "/invite", true)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11, Title: "Example Chat", Capabilities: []string{"rooms", "command"}}}})
	ref := m.cur
	joinLineRun(m, "/invite @bob")
	goThread(m, generalRef)
	m.queueMember(ref, "bob", m.roomName(0, "dep"), &memberNote{add: true, user: "bob"}, "/invite @bob")
	wantLink(t, "/invite, moved", m, depRef, bobID)
	if m.drafts[depRef].text.draft != nil {
		t.Errorf("/invite, moved: draft %q", string(m.drafts[depRef].text.draft))
	}
	// A /join that waited, and a line stripped at a sign-in's end: in the
	// input, parked, and in the draft a title set aside, there and parked.
	for _, end := range []struct {
		word, line string
		run        func(m *Shell, line string)
	}{
		{"/join", "/join lab", func(m *Shell, line string) { m.joinAccepted(joinWait{ref: depRef, text: line}) }},
		{"/add-server", "/add-server x", func(m *Shell, line string) {
			m.addDone(&addLine{text: line, at: depRef}, -1, SignInOutcome{})
		}},
	} {
		for _, aside := range []bool{false, true} {
			for _, parked := range []bool{false, true} {
				for _, above := range []string{"", "note\n"} {
					if above != "" && end.word == "/join" {
						continue // a draft that is more than the line is left as it is
					}
					what := fmt.Sprintf("%s, aside %v, parked %v, text above %q", end.word, aside, parked, above)
					m := setup(t, end.word, true)
					m.draft = []rune(above + end.line)
					if aside {
						feed(m, replyView(m, adaRec))
						m.enterSelect()
						keys(m, "G", "t")
						if !m.titling() {
							t.Fatalf("%s: no title: bar %q", what, noteText(m))
						}
					}
					if parked {
						goThread(m, generalRef)
					}
					end.run(m, end.line)
					goThread(m, depRef)
					if aside {
						keys(m, "esc")
					}
					wantLink(t, what, m, depRef, bobID)
					if got, want := string(m.draft), strings.TrimSuffix(above, "\n"); strings.TrimSuffix(got, "\n") != want {
						t.Errorf("%s: draft %q, want %q", what, got, want)
					}
				}
			}
		}
	}
	// A server command and a post end it.
	for _, line := range []string{"/approve", "hello", "//x"} {
		m := setup(t, "", true)
		joinLineRun(m, line)
		wantLink(t, line, m, depRef, "")
	}
	// An ordinary reply ends with a local command, as before.
	m = setup(t, "/topic", true)
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	joinLineRun(m, "/topic words")
	wantLink(t, "ordinary reply", m, depRef, "")
}

// C6 (B4, B10): a link that comes back with a failed post, or a failed server
// command, is still a link.
func TestThreadLinkComesBack(t *testing.T) {
	refused := &proto.Error{Code: proto.CodeDenied, Message: "A reply cannot quote a message that fewer people can see"}
	topic := func(t *testing.T, m *Shell) {
		t.Helper()
		m.updateRoom = func(int, string, client.RoomFields) (uint64, error) { return 301, nil }
		keys(m, "ctrl+u")
		joinLineRun(m, "/topic words")
		wantLink(t, "after /topic", m, depRef, bobID)
	}
	m, s, _ := linked(t, Options{}, 100, 30)
	keys(m, typed("hello")...)
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != bobID || m.reply != nil {
		t.Fatalf("posts %+v, reply %v", s.posts, m.reply)
	}
	e := client.OutboxEntry{Key: 1, Post: s.posts[0], State: client.Failed,
		Failure: &client.Failure{Cause: client.Rejected, Err: refused}}
	feed(m, outboxOf(e))
	keys(m, "up", "e")
	if string(m.draft) != "hello" {
		t.Fatalf("e: draft %q, bar %q", string(m.draft), noteText(m))
	}
	wantLink(t, "e", m, depRef, bobID)
	topic(t, m)
	m, s, _ = linked(t, Options{}, 100, 30)
	joinLineRun(m, "/approve")
	if len(s.cmds) != 1 || s.cmds[0].ReplyTo != bobID || m.reply != nil {
		t.Fatalf("cmds %+v, reply %v", s.cmds, m.reply)
	}
	feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: s.cmds[0], Err: refused}}}})
	if string(m.draft) != "/approve" {
		t.Fatalf("draft %q", string(m.draft))
	}
	wantLink(t, "a failed command", m, depRef, bobID)
	topic(t, m)
}

// C7 (B5): a thread asked for as private gets its link once its row is
// private.
func TestThreadLinkPrivate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		private    bool
		unanswered bool
	}{{"private", true, false}, {"public", false, false}, {"unanswered", true, true}} {
		m, s, _ := titleShell(Options{}, 100, 30)
		feed(m, roomsPut(0, secretRoom))
		m.cur = roomRef{0, "sec"}
		feed(m, struct{}{}, replyView(m, adaRec, bobRec))
		onBob(m)
		keys(m, "enter")
		feed(m, createEnd(501, "dep", nil), outboxOf())
		wantLink(t, tc.name+", before the row", m, depRef, "")
		if tc.unanswered {
			feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}},
				serverMsg{0, client.StateChanged{State: client.Live}})
		}
		feed(m, roomsPut(0, client.Room{ID: "dep", Title: "Deploy", Parent: "sec", Private: tc.private}))
		switch {
		case !tc.private:
			if !strings.Contains(noteText(m), "was created public") || m.cur.id != "sec" {
				t.Errorf("%s: view %v, bar %q", tc.name, m.cur, noteText(m))
			}
			wantLink(t, tc.name, m, depRef, "")
			goThread(m, depRef)
			wantLink(t, tc.name+", opened", m, depRef, "")
		case tc.unanswered:
			wantLink(t, tc.name, m, depRef, "")
		default:
			if m.cur != depRef {
				t.Fatalf("%s: view %v", tc.name, m.cur)
			}
			wantLink(t, tc.name, m, depRef, bobID)
		}
		if len(s.posts) != 0 {
			t.Errorf("posts %+v", s.posts)
		}
	}
}

// C8 (B6): at Enter the link takes the message as the view holds it then.
func TestThreadLinkSource(t *testing.T) {
	edited := bobRec
	edited.log, edited.text = at(4, 14, 40), "changed words"
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	open := func() (*Shell, *createRec) {
		m, _, r := titleShell(Options{}, 100, 30)
		onBob(m)
		return m, r
	}
	enter := func(m *Shell) {
		keys(m, "enter")
		made(m, 501, deployThread)
		feed(m, replyView(m))
	}
	for name, tc := range map[string]struct {
		view []rec
		bar  string
	}{
		"edited":        {[]rec{adaRec, edited}, "↪ reply to Bob: “changed words” (Esc cancels)"},
		"gone the view": {[]rec{adaRec}, "↪ reply to Bob: “all quiet on #ops…” (Esc cancels)"},
		"deleted":       {[]rec{adaRec, gone}, ""},
	} {
		m, r := open()
		feed(m, replyView(m, tc.view...))
		enter(m)
		if len(r.rooms) != 1 || m.cur != depRef || barRow(m) != tc.bar {
			t.Errorf("%s: creates %d, view %v, bar %q, want %q", name, len(r.rooms), m.cur, barRow(m), tc.bar)
		}
		if tc.bar == "" {
			wantLink(t, name, m, depRef, "")
		}
	}
	// Deleted after Enter: the thread's view holds no copy of it, or does.
	m, _ := open()
	keys(m, "enter")
	feed(m, replyView(m, adaRec, gone))
	made(m, 501, deployThread)
	feed(m, replyView(m))
	if got := barRow(m); !strings.Contains(got, "all quiet on #ops") {
		t.Errorf("the copy: bar %q", got)
	}
	feed(m, replyView(m, gone))
	if got := barRow(m); !strings.Contains(got, "message unavailable") {
		t.Errorf("held there: bar %q", got)
	}
}

// C9 (B7): the link never goes under something of yours.
func TestThreadLinkUnderDraft(t *testing.T) {
	// openByHand: the thread's row there and the user in it, before the
	// result.
	openByHand := func(t *testing.T) (*Shell, *outbox) {
		t.Helper()
		m, s, _ := asked(Options{}, 100, 30)
		feed(m, roomsPut(0, deployThread))
		goThread(m, depRef)
		feed(m, replyView(m, adaRec))
		return m, s
	}
	result := createEnd(501, "dep", nil)
	for name, tc := range map[string]struct {
		do   func(m *Shell)
		link bool
	}{
		"empty":         {func(*Shell) {}, true},
		"after a post":  {func(m *Shell) { joinLineRun(m, "first") }, true},
		"text":          {func(m *Shell) { keys(m, typed("mine")...) }, false},
		"a reply":       {func(m *Shell) { keys(m, "up", "r") }, false},
		"a title":       {func(m *Shell) { m.enterSelect(); keys(m, "G", "t") }, false},
		"parked text":   {func(m *Shell) { keys(m, typed("mine")...); goThread(m, generalRef) }, false},
		"parked reply":  {func(m *Shell) { keys(m, "up", "r"); goThread(m, generalRef) }, false},
		"parked title":  {func(m *Shell) { m.enterSelect(); keys(m, "G", "t"); goThread(m, generalRef) }, false},
		"parked, empty": {func(m *Shell) { goThread(m, generalRef) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := openByHand(t)
			tc.do(m)
			before := string(m.draft)
			feed(m, result, outboxOf())
			r := linkOf(m, depRef)
			if got := r != nil && r.link; got != tc.link {
				t.Errorf("link %v, reply %+v", got, r)
			}
			if string(m.draft) != before {
				t.Errorf("draft %q, was %q", string(m.draft), before)
			}
			if m.titling() || m.drafts[depRef].edit != nil {
				goThread(m, depRef)
				keys(m, "esc")
				wantLink(t, name+", after the title", m, depRef, "")
			}
		})
	}
	// Parked by the result while the view has no room: text typed there goes
	// under it when the thread opens.
	m, _, _ := asked(Options{}, 100, 30)
	for i := range m.servers {
		feed(m, serverMsg{i, client.RoomsListed{}})
	}
	feed(m, createEnd(501, "dep", nil), outboxOf())
	wantLink(t, "parked with no room in view", m, depRef, bobID)
	keys(m, typed("typed")...)
	if m.draftAt.id != "" || string(m.draft) != "typed" {
		t.Fatalf("no room in view: draft of %v, %q", m.draftAt, string(m.draft))
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{deployThread}}})
	if m.cur != depRef || string(m.draft) != "typed" {
		t.Errorf("view %v, draft %q", m.cur, string(m.draft))
	}
	wantLink(t, "typed with no room", m, depRef, bobID)
	// A failed server command that had no reply leaves it alone.
	m, s := openByHand(t)
	joinLineRun(m, "/approve")
	feed(m, result, outboxOf())
	feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: s.cmds[0],
		Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}}}})
	if len(m.draft) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
	wantLink(t, "a failed command", m, depRef, bobID)
}

// C10 (B8): each create has its own message's link.
func TestThreadLinkTwo(t *testing.T) {
	for name, second := range map[string]string{"one message": bobID, "two messages": adaID} {
		for _, reversed := range []bool{false, true} {
			m, _, _ := asked(Options{}, 100, 30)
			m.enterSelect()
			keys(m, "G")
			if second == adaID {
				keys(m, "k")
			}
			keys(m, "t", "enter")
			ends := []serverMsg{createEnd(501, "dep", nil), createEnd(502, "dep2", nil)}
			if reversed {
				slices.Reverse(ends)
			}
			feed(m, ends[0], ends[1], outboxOf())
			wantLink(t, name+", first", m, depRef, bobID)
			wantLink(t, name+", second", m, roomRef{0, "dep2"}, second)
			if linkOf(m, depRef) == linkOf(m, roomRef{0, "dep2"}) {
				t.Errorf("%s: one link for two threads", name)
			}
		}
	}
}

// threadWithQuote is the thread #general › Deploy whose view holds a reply,
// `answer`, to target (nil: a bare reply_to).
func threadWithQuote(o Options, w, h int, target *rec, more ...client.Room) *Shell {
	m, _, _ := threadView("general", append([]client.Room{deployThread, dep2Thread}, more...)...)
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	goThread(m, depRef)
	st := store.New(store.Config{History: true})
	to := at(4, 14, 26)
	if target != nil {
		st.ApplyMessage([]byte(target.json()))
		to = target.id
	}
	st.ApplyMessage([]byte(rec{id: at(4, 15, 0), from: "ada", name: "Ada", text: "answer", room: "dep",
		extra: map[string]any{"reply_to": map[string]any{"message_id": strconv.FormatInt(to, 10)}}}.json()))
	feed(m, serverMsg{0, roomViewOf(st, "dep", "lars")})
	return m
}

// C11 (B9; N25): a tap on the quote of a message in another room that is held
// says which.
func TestQuoteTapOtherRoom(t *testing.T) {
	in := func(room string) *rec {
		r := bobRec
		r.room = room
		return &r
	}
	deleted := in("general")
	deleted.log, deleted.extra = at(4, 14, 40), map[string]any{"deleted": true}
	const notLoaded = "quoted message not loaded"
	for name, tc := range map[string]struct {
		target *rec
		tap    string
		want   string
	}{
		"a room":        {in("general"), "↪ Bob:", "quoted message is in #general"},
		"a thread":      {in("dep2"), "↪ Bob:", "quoted message is in #general › Second"},
		"deleted":       {deleted, "↪", notLoaded},
		"not held":      {nil, "↪", notLoaded},
		"room not held": {in("elsewhere"), "↪ Bob:", notLoaded},
	} {
		m := threadWithQuote(Options{}, 100, 30, tc.target)
		var asks []loadAsk
		m.loadPage = func(_ int, a loadAsk) { asks = append(asks, a) }
		tapText(t, m, tc.tap)
		if m.top() != modeSelection || selText(m) != "answer" || len(asks) != 0 || noteText(m) != tc.want {
			t.Errorf("%s: mode %v, selected %q, asks %v, bar %q, want %q", name, m.top(), selText(m), asks, noteText(m), tc.want)
		}
	}
	// A post not yet delivered: a tap on its quote selects the row and says
	// nothing, as before (docs/BACKLOG.md, "A tap on an unsent reply's quote
	// says nothing").
	m, _, _ := linked(t, Options{}, 100, 30)
	joinLineRun(m, "hello")
	e := client.OutboxEntry{Key: 1, Post: client.Post{RoomID: "dep", Text: "hello", ReplyTo: bobID}, State: client.Queued}
	feed(m, outboxOf(e))
	before := noteText(m)
	tapText(t, m, "↪ Bob:")
	if it := m.selItem(); it == nil || it.out == nil || noteText(m) != before {
		t.Errorf("not delivered: bar %q", noteText(m))
	}
}

// N25 (M3.7a4, B9): a target held only as the snapshot its reply brought, in
// another room, is no row of the pane: the tap selects the reply, asks for no
// page and says the room, at each width.
func TestN25_QuoteTapOtherRoomSaysWhich(t *testing.T) {
	target := bobRec
	target.room = "general"
	for _, w := range []int{100, 72, 44} {
		m := threadWithQuote(Options{}, w, 30, &target)
		var asks []loadAsk
		m.loadPage = func(_ int, a loadAsk) { asks = append(asks, a) }
		tapText(t, m, "↪ Bob:")
		if selText(m) != "answer" || len(asks) != 0 || !strings.Contains(statusBar(m), "quoted message is in #general") {
			t.Errorf("%d: selected %q, asks %v, bar %q", w, selText(m), asks, statusBar(m))
		}
	}
}

// C12 (S-M11; B9): the message's text and author, and the quoted message's
// room title, drawn clean.
func TestThreadLinkHostile(t *testing.T) {
	run := func(h string) (*Shell, *Shell) {
		t.Helper()
		var f struct {
			From proto.User `json:"from"`
			Text string     `json:"text"`
		}
		frame := `{"from":{"user_id":"mal","name":"` + hostile.JSON(h) + `MARK"},"text":"` + hostile.JSON(h) + `MARK"}`
		if err := proto.Unmarshal([]byte(frame), &f); err != nil {
			t.Fatal(err)
		}
		target := rec{id: at(4, 14, 28), from: "mal", name: f.From.Name.V, text: f.Text}
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, target)
		onBob(m)
		keys(m, "ctrl+u")
		keys(m, typed("Deploy")...)
		keys(m, "enter")
		made(m, 501, deployThread)
		feed(m, replyView(m))
		target.room = "bad"
		q := threadWithQuote(Options{}, 100, 30, &target, client.Room{ID: "bad", Title: h + "ROOM"})
		tapText(t, q, "↪")
		return m, q
	}
	cm, cq := run("")
	plain, quoted := screen(cm), screen(cq)
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m, q := run(h)
		if m.cur != depRef || !strings.Contains(lastRow(m), "REPLY") {
			t.Fatalf("view %v, badge %q", m.cur, lastRow(m))
		}
		if got := ansi.Strip(barRow(m)); h != hostile.All && !strings.Contains(got, "MARK") {
			t.Errorf("bar %q", got)
		}
		hostile.Check(t, "link", screen(m), hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
		if got := noteText(q); !strings.HasPrefix(got, "quoted message is in ") || h != hostile.All && !strings.Contains(got, "ROOM") {
			t.Errorf("tap: bar %q", got)
		}
		hostile.Check(t, "tap words", noteText(q), nil)
		hostile.Check(t, "tap", screen(q), hostile.Styles(quoted))
		checkGrid(t, q, 100, 30)
	}
}

// C13 (B1, B3): the new thread with its link.
func TestThreadLinkGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
	}{
		{"link100", Options{}, 100, 30},
		{"link44", Options{}, 44, 24},
		{"link100ascii", Options{ASCII: true, NoColor: true}, 100, 30},
		{"link44ascii", Options{ASCII: true, NoColor: true}, 44, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := linked(t, tc.o, tc.w, tc.h)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}
