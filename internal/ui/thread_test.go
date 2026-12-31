package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// /thread (slice M3.7a1; brief docs/briefs/M3.7a1.md; docs/DESIGN.md §8.15
// and §8.7). The create is /create's (create_test.go): the server's rooms
// here are rooms_test.go's, #general in view and o1 a thread of #ops.

var (
	deployThread = client.Room{ID: "dep", Title: "Deploy", Parent: "general"}
	secretRoom   = client.Room{ID: "sec", Title: "ops", Private: true}
)

const deployName = "#general › Deploy"

// threadView is createShell with rooms added and the view on room.
func threadView(room string, more ...client.Room) (*Shell, *outbox, *createRec) {
	m, s, rec := createShell(Options{}, 100, 30)
	feed(m, roomsPut(0, more...))
	m.cur = roomRef{0, room}
	m.swapDraft()
	return m, s, rec
}

// threadEntry is a /thread's outbox entry: a create with a parent.
func threadEntry(key uint64, parent, title string, private bool, st client.EntryState) client.OutboxEntry {
	e := createEntry(key, title, private, st)
	e.Room = parent
	return e
}

// threadQueued types `/thread Deploy` in room and lists its entry (key 501).
func threadQueued(t *testing.T, room string, more ...client.Room) (*Shell, *outbox, *createRec) {
	t.Helper()
	m, s, rec := threadView(room, more...)
	joinLineRun(m, "/thread Deploy")
	if len(rec.rooms) != 1 || m.jf == nil || !m.jf.keyed || !m.jf.create {
		t.Fatalf("creates %v, follow %+v, bar %q", rec.rooms, m.jf, noteText(m))
	}
	n := rec.rooms[0]
	feed(m, outboxOf(threadEntry(501, n.Parent, "Deploy", n.Private, client.Queued)))
	return m, s, rec
}

// privateThreadQueued is threadQueued under the private room, so the create
// asks for a private thread; row is the new thread's row, private or not.
func privateThreadQueued(t *testing.T) (m *Shell, pub, priv client.Room) {
	t.Helper()
	m, _, _ = threadQueued(t, "sec", secretRoom)
	pub = client.Room{ID: "dep", Title: "Deploy", Parent: "sec"}
	priv = pub
	priv.Private = true
	return m, pub, priv
}

// C2 (B1, B2): the create's parent is the room in view and the title the
// rest of the line, a leading # kept; the line is saved, the draft cleared.
func TestThreadLineQueues(t *testing.T) {
	for _, tc := range []struct{ line, title string }{
		{"/thread Deploy", "Deploy"},
		{"/thread #412 fails", "#412 fails"},
		{"/thread   the  login   page  ", "the  login   page"},
		{"/thread ##", "##"},
	} {
		m, s, rec := threadView("general")
		joinLineRun(m, tc.line)
		if len(rec.rooms) != 1 || len(m.draft) != 0 || len(s.cmds) != 0 {
			t.Fatalf("%q: creates %+v, commands %q, draft %q", tc.line, rec.rooms, s.cmdTexts(), string(m.draft))
		}
		n := rec.rooms[0]
		if n.Title == nil || *n.Title != tc.title || n.Parent != "general" || n.Private || n.Description != nil {
			t.Errorf("%q: %+v", tc.line, n)
		}
		if h := m.historyHere(); len(h) != 1 || h[0] != strings.TrimSpace(tc.line) {
			t.Errorf("%q: history %q", tc.line, h)
		}
	}
	// A thread of the title is made again: no check (B1).
	m, _, rec := threadView("general", deployThread)
	joinLineRun(m, "/thread Deploy")
	if len(rec.rooms) != 1 {
		t.Errorf("creates %+v", rec.rooms)
	}
}

// C3 (B2; N80): the new thread's parent is the room, or for a thread in
// view the first room above it with no parent; a parent not held ends the
// walk by its ID; a cycle gives the direct parent.
func TestN80_NewThreadParent(t *testing.T) {
	rooms := []client.Room{
		{ID: "deep", Title: "deep", Parent: "o1"},
		{ID: "deeper", Title: "deeper", Parent: "deep"},
		{ID: "lost", Title: "lost", Parent: "gone"},
		{ID: "below", Title: "below", Parent: "lost"},
		{ID: "c1", Title: "c1", Parent: "c2"},
		{ID: "c2", Title: "c2", Parent: "c1"},
		{ID: "into", Title: "into", Parent: "c1"},
		{ID: "self", Title: "self", Parent: "self"},
	}
	for view, want := range map[string]string{
		"general": "general", "o1": "ops", "deep": "ops", "deeper": "ops",
		"lost": "gone", "below": "gone",
		"c1": "c2", "c2": "c1", "into": "c1", "self": "self",
	} {
		m, _, rec := threadView(view, rooms...)
		joinLineRun(m, "/thread Deploy")
		if len(rec.rooms) != 1 || rec.rooms[0].Parent != want {
			t.Errorf("from %s: %+v, want parent %s", view, rec.rooms, want)
		}
	}
}

// C4 (B3): private is asked for where the room in view, or any held room up
// to the parent, is private; else it is left out.
func TestThreadPrivate(t *testing.T) {
	rooms := []client.Room{
		secretRoom,
		{ID: "in-sec", Title: "in sec", Parent: "sec"},
		{ID: "priv-o", Title: "hush", Parent: "ops", Private: true},
		{ID: "under-priv", Title: "under", Parent: "priv-o"},
		{ID: "lost", Title: "lost", Parent: "gone", Private: true},
		{ID: "cp", Title: "cp", Parent: "cq"},
		{ID: "cq", Title: "cq", Parent: "cp", Private: true},
	}
	for view, want := range map[string]bool{
		"sec": true, "dm": true, "in-sec": true, "priv-o": true, "under-priv": true,
		"lost": true, "cp": true, "cq": true,
		"general": false, "ops": false, "o1": false,
	} {
		m, _, rec := threadView(view, rooms...)
		joinLineRun(m, "/thread Deploy")
		if len(rec.rooms) != 1 || rec.rooms[0].Private != want {
			t.Errorf("from %s: %+v, want private %v", view, rec.rooms, want)
		}
	}
}

// C5 (B4): the gates, first match wins.
func TestThreadGates(t *testing.T) {
	kept := func(t *testing.T, m *Shell, rec *createRec, draft string) {
		t.Helper()
		if len(rec.rooms) != 0 || string(m.draft) != draft || len(m.historyHere()) != 0 || m.jf != nil {
			t.Errorf("creates %v, draft %q, history %q, follow %+v", rec.rooms, string(m.draft), m.historyHere(), m.jf)
		}
	}
	t.Run("lacks rooms, with commands: a command", func(t *testing.T) {
		for _, line := range []string{"/thread  x", "/thread", "/thread a\nb"} {
			m, s, rec := threadView("general")
			srvFrame(m, 0, "Example Chat", "history", "command")
			joinLineRun(m, line)
			if len(rec.rooms) != 0 || !slices.Equal(s.cmdTexts(), []string{line}) || len(m.draft) != 0 {
				t.Errorf("%q: creates %v, commands %q, draft %q", line, rec.rooms, s.cmdTexts(), string(m.draft))
			}
		}
	})
	t.Run("lacks rooms and commands", func(t *testing.T) {
		m, s, rec := threadView("general")
		srvFrame(m, 0, "Example Chat", "history")
		for _, line := range []string{"/thread x", "/thread"} {
			joinLineRun(m, line)
			if noteText(m) != "Example Chat has no rooms" || m.notice.st != stWarn || len(s.cmds) != 0 {
				t.Errorf("%q: bar %q, commands %q", line, noteText(m), s.cmdTexts())
			}
			kept(t, m, rec, line)
		}
	})
	for _, tc := range []struct {
		name, line, want string
		cur              roomRef
	}{
		{"a line break", "/thread a\nb", "/thread takes one line", roomRef{0, "general"}},
		{"no title", "/thread", "/thread <title>", roomRef{0, "general"}},
		{"only hidden characters", "/thread \u202e \u202e", "/thread <title>", roomRef{0, "general"}},
		{"only a zero-width space", "/thread \u200b", "/thread <title>", roomRef{0, "general"}},
		{"only a lock", "/thread 🔒", "/thread <title>", roomRef{0, "general"}},
		{"only the muted mark", "/thread 🔕", "/thread <title>", roomRef{0, "general"}},
		{"only a lock and the muted mark", "/thread 🔕 🔒", "/thread <title>", roomRef{0, "general"}},
		{"no title before no room", "/thread", "/thread <title>", roomRef{0, ""}},
		{"no room", "/thread x", "no room to start a thread in", roomRef{0, ""}},
		{"no server", "/thread x", "no room to start a thread in", roomRef{5, ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := threadView("general")
			m.cur = tc.cur
			m.swapDraft()
			joinLineRun(m, tc.line)
			if noteText(m) != tc.want || m.notice.st != stWarn {
				t.Errorf("bar %q", noteText(m))
			}
			kept(t, m, rec, tc.line)
		})
	}
	t.Run("a mark and text: sent as typed", func(t *testing.T) {
		m, _, rec := threadView("general")
		joinLineRun(m, "/thread 🔒 keys")
		if len(rec.rooms) != 1 || *rec.rooms[0].Title != "🔒 keys" || len(m.draft) != 0 {
			t.Errorf("creates %+v, draft %q, bar %q", rec.rooms, string(m.draft), noteText(m))
		}
	})
	t.Run("signed out", func(t *testing.T) {
		m, _, rec := threadView("general")
		m.servers[0].session, m.createRoom = nil, nil
		joinLineRun(m, "/thread x")
		if want := "! " + m.servers[0].name().String() + " is not signed in: nothing sent"; noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
		kept(t, m, rec, "/thread x")
	})
	t.Run("refused by CreateRoom", func(t *testing.T) {
		m, _, _ := threadView("general")
		m.createRoom = func(int, client.NewRoom) (uint64, error) { return 0, &proto.TooLargeError{} }
		joinLineRun(m, "/thread x")
		if !strings.HasPrefix(noteText(m), "! not sent: ") || string(m.draft) != "/thread x" || m.jf != nil {
			t.Errorf("bar %q, draft %q, follow %+v", noteText(m), string(m.draft), m.jf)
		}
	})
	t.Run("offline: queued", func(t *testing.T) {
		m, _, rec := threadView("general")
		m.servers[0].live = false
		m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
		joinLineRun(m, "/thread x")
		if len(rec.rooms) != 1 || len(m.draft) != 0 {
			t.Errorf("creates %v, draft %q", rec.rooms, string(m.draft))
		}
	})
}

// C5 (B4; N116): /thread is local with rooms, or while it is not known;
// //thread is a message.
func TestN116_ThreadIsLocal(t *testing.T) {
	m, s, rec := threadView("general")
	joinLineRun(m, "/thread x")
	if len(s.cmds) != 0 || len(rec.rooms) != 1 {
		t.Errorf("commands %q, creates %v", s.cmdTexts(), rec.rooms)
	}
	joinLineRun(m, "//thread x")
	if len(s.cmds) != 0 || !slices.Equal(s.texts(), []string{"/thread x"}) || len(rec.rooms) != 1 {
		t.Errorf("commands %q, posts %q, creates %v", s.cmdTexts(), s.texts(), rec.rooms)
	}
	m, s, rec = threadView("general")
	m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false
	joinLineRun(m, "/thread x")
	if len(s.cmds) != 0 || len(rec.rooms) != 1 {
		t.Errorf("unknown: commands %q, creates %v", s.cmdTexts(), rec.rooms)
	}
}

// C6 (B5): queued, the bar says `creating <name>…`, it counts as unsent and
// quitting asks, and no pane draws a row for it.
func TestThreadQueuedTexts(t *testing.T) {
	for _, tc := range []struct{ view, name string }{
		{"general", deployName},
		{"o1", "#ops › Deploy"},
		{"sec", "🔒 ops › Deploy"},
		{"lost", "gone › Deploy"},
		{"long", "#" + strings.Repeat("n", 53) + "… › Deploy"},
	} {
		m, _, _ := threadQueued(t, tc.view, secretRoom, client.Room{ID: "lost", Title: "lost", Parent: "gone"},
			client.Room{ID: "long", Title: strings.Repeat("n", 70)})
		if want := "creating " + tc.name + m.glyphs().ell; noteText(m) != want || m.notice.st != stPlain {
			t.Errorf("%s: bar %q (%v), want %q", tc.view, noteText(m), m.notice.st, want)
		}
		if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
			t.Errorf("%s: bar %q", tc.view, bar)
		}
		keys(m, "ctrl+c")
		if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "1 unsent") {
			t.Errorf("%s: quit question %+v", tc.view, m.confirm)
		}
		for _, id := range []string{"general", "ops", "o1", "sec", "lost", "gone", "long"} {
			if got := m.postsAt(roomRef{0, id}); len(got) != 0 {
				t.Errorf("%s: rows at %s: %+v", tc.view, id, got)
			}
		}
	}
}

// C6 (B5): where a room and its thread pass 64 cells together, the room's
// part is cut first, to 24 cells at the least, so the thread's title shows:
// in a new thread's texts (threadName) and in the sidebar's full name
// (nameOf), which are the same.
func TestFullNameKeepsThread(t *testing.T) {
	var names []client.Person
	for _, n := range []string{"ada", "bob", "cleo", "dora", "edith", "frank", "grace", "heidi", "ivan", "judy", "kim", "leo", "mallory"} {
		names = append(names, client.Person{UserID: "u-" + n, Name: n + " example"})
	}
	const title = "Deploy"
	longTitle := strings.Repeat("t", 50)
	for _, tc := range []struct {
		name          string
		parent        client.Room
		title         string
		uni, ascii    string // "" for the part before the thread cut to fill 64 cells
		cutsThreadToo bool
	}{
		{name: "fits", parent: client.Room{Title: "ops"}, title: title, uni: "#ops › Deploy", ascii: "#ops > Deploy"},
		{name: "exactly 64", parent: client.Room{Title: strings.Repeat("n", 54)}, title: title,
			uni: "#" + strings.Repeat("n", 54) + " › Deploy", ascii: "#" + strings.Repeat("n", 54) + " > Deploy"},
		{name: "a 64-cell private room", parent: client.Room{Title: strings.Repeat("n", 61), Private: true}, title: title,
			uni:   "🔒 " + strings.Repeat("n", 51) + "… › Deploy",
			ascii: "[p] " + strings.Repeat("n", 48) + "... > Deploy"},
		{name: "a group named after its people", parent: client.Room{Private: true, People: &client.People{Known: true, Others: names}}, title: title},
		{name: "wide characters", parent: client.Room{Title: strings.Repeat("日", 40)}, title: title,
			uni:   "#" + strings.Repeat("日", 26) + "… › Deploy",
			ascii: "#" + strings.Repeat("日", 25) + "... > Deploy"},
		{name: "a long title", parent: client.Room{Title: strings.Repeat("n", 61)}, title: longTitle,
			uni:   "#" + strings.Repeat("n", 22) + "… › " + strings.Repeat("t", 36) + "…",
			ascii: "#" + strings.Repeat("n", 20) + "... > " + strings.Repeat("t", 36) + "…", cutsThreadToo: true},
		{name: "a short room, a long title", parent: client.Room{Title: "ops"}, title: strings.Repeat("t", 64),
			uni: "#ops › " + strings.Repeat("t", 56) + "…", ascii: "#ops > " + strings.Repeat("t", 56) + "…", cutsThreadToo: true},
	} {
		for _, ascii := range []bool{false, true} {
			m, _, _ := threadView("general")
			m.opts.ASCII = ascii
			tc.parent.ID = "par"
			feed(m, roomsPut(0, tc.parent, client.Room{ID: "dep", Title: tc.title, Parent: "par"}))
			g, want := m.glyphs(), tc.uni
			if ascii {
				want = tc.ascii
			}
			row, ok := m.rowOfRef(roomRef{0, "dep"})
			if !ok || !row.thread {
				t.Fatalf("%s: the thread's row %+v, %v", tc.name, row, ok)
			}
			for caller, got := range map[string]sanitize.Safe{
				"threadName": m.threadName(0, "par", tc.title),
				"nameOf":     m.fullName(row),
			} {
				if want != "" && got.String() != want {
					t.Errorf("%s, ascii %v, %s: %q, want %q", tc.name, ascii, caller, got, want)
				}
				if got.Width() > sanitize.MaxIdentWidth {
					t.Errorf("%s, ascii %v, %s: %q is %d cells", tc.name, ascii, caller, got, got.Width())
				}
				if !tc.cutsThreadToo && !strings.HasSuffix(got.String(), g.sub+tc.title) {
					t.Errorf("%s, ascii %v, %s: %q lost the thread", tc.name, ascii, caller, got)
				}
				if want == "" && !strings.HasSuffix(got.String(), g.ell+g.sub+tc.title) {
					t.Errorf("%s, ascii %v, %s: %q, want the room's part cut", tc.name, ascii, caller, got)
				}
			}
		}
	}
}

// openedThread asserts the view is on the thread with no text and no follow.
func openedThread(t *testing.T, m *Shell) {
	t.Helper()
	if m.cur != (roomRef{0, "dep"}) || m.notice != nil || m.jf != nil || len(m.servers[0].cmds) != 0 {
		t.Errorf("view %v, bar %q, follow %+v, notes %v", m.cur, noteText(m), m.jf, m.servers[0].cmds)
	}
}

// C7 (B6, B8, B9): the thread opens once answered and a row, in either
// order, keeping the mode, with no text; under help it opens once that
// closes, and N124's warning does not wait.
func TestThreadOpens(t *testing.T) {
	for _, order := range [][]any{
		{roomsPut(0, deployThread), createEnd(501, "dep", nil), outboxOf()},
		{createEnd(501, "dep", nil), outboxOf(), roomsPut(0, deployThread)},
	} {
		m, _, _ := threadQueued(t, "general")
		for _, msg := range order {
			feed(m, msg)
		}
		openedThread(t, m)
	}
	m, _, _ := threadQueued(t, "general")
	m.enterSelect()
	feed(m, roomsPut(0, deployThread), createEnd(501, "dep", nil))
	if m.cur != (roomRef{0, "dep"}) || m.top() != modeSelection {
		t.Errorf("view %v, mode %v", m.cur, m.top())
	}
	m, _, _ = threadQueued(t, "general")
	keys(m, "f1")
	feed(m, roomsPut(0, deployThread), createEnd(501, "dep", nil), outboxOf())
	if m.cur != (roomRef{0, "general"}) {
		t.Fatalf("view %v under help", m.cur)
	}
	keys(m, "esc")
	openedThread(t, m)
	m, pub, _ := privateThreadQueued(t)
	keys(m, "f1")
	feed(m, roomsPut(0, pub), createEnd(501, "dep", nil), outboxOf())
	if !strings.Contains(noteText(m), "was created public") || m.jf != nil {
		t.Errorf("under help: bar %q, follow %+v", noteText(m), m.jf)
	}
	keys(m, "esc")
	if m.cur != (roomRef{0, "sec"}) {
		t.Errorf("a public thread opened: %v", m.cur)
	}
}

// C8 (B9, B12): the follow of a /thread ends as /create's does, in each
// state: not answered, answered with no row, and the row there while an
// overlay holds the open.
func TestThreadFollowEnds(t *testing.T) {
	created := "created " + deployName
	const (
		queued = iota // or written: no answer yet
		answered
		overlay // the row there, the open waiting
	)
	setup := func(t *testing.T, state int, open string) *Shell {
		m, _, _ := threadQueued(t, "general")
		switch state {
		case answered:
			feed(m, createEnd(501, "dep", nil), outboxOf())
		case overlay:
			keys(m, open)
			feed(m, roomsPut(0, deployThread), createEnd(501, "dep", nil), outboxOf())
			if m.cur != (roomRef{0, "general"}) || m.jf == nil {
				t.Fatalf("view %v, follow %+v under the overlay", m.cur, m.jf)
			}
		}
		return m
	}
	// after feeds what is left of the create and reports whether the thread
	// opened.
	after := func(m *Shell, state int) bool {
		switch state {
		case queued:
			feed(m, roomsPut(0, deployThread), createEnd(501, "dep", nil), outboxOf())
		case answered:
			feed(m, roomsPut(0, deployThread))
		}
		return m.cur == (roomRef{0, "dep"})
	}
	ends := map[string]func(m *Shell){
		"edit": func(m *Shell) { keys(m, "x") },
		"move": func(m *Shell) { keys(m, "ctrl+n") },
		"sign-out": func(m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
		},
		"another user_id": func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		},
		"another account": func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		},
	}
	for name, end := range ends {
		for _, state := range []int{queued, answered, overlay} {
			open := "f1"
			switch name {
			case "edit":
				open = "ctrl+r" // a line from the history popup is an edit
			case "move":
				open = "ctrl+k" // the switcher's Enter moves
			}
			m := setup(t, state, open)
			switch {
			case name == "edit" && state == overlay:
				keys(m, "enter")
			case name == "move" && state == overlay:
				keys(m, typed("ops")...)
				keys(m, "enter")
			default:
				end(m)
			}
			if m.jf != nil {
				t.Errorf("%s, state %d: follow %+v", name, state, m.jf)
				continue
			}
			said := noteText(m)
			if opened := after(m, state); opened {
				t.Errorf("%s, state %d: opened", name, state)
			}
			if state == queued {
				said = noteText(m)
			}
			if said != created {
				t.Errorf("%s, state %d: bar %q", name, state, said)
			}
		}
	}
	// A lost connection: an unanswered create's follow lasts, an answered
	// one with no row ends, and one with the row waits for Live.
	lose := serverMsg{0, client.StateChanged{State: client.Connecting}}
	live := serverMsg{0, client.StateChanged{State: client.Live}}
	m := setup(t, queued, "")
	feed(m, lose)
	if m.jf == nil {
		t.Errorf("queued: the follow ended")
	}
	feed(m, live)
	if !after(m, queued) {
		t.Errorf("queued, live again: view %v", m.cur)
	}
	m = setup(t, answered, "")
	feed(m, lose)
	if m.jf != nil || noteText(m) != created {
		t.Errorf("answered: follow %+v, bar %q", m.jf, noteText(m))
	}
	m = setup(t, overlay, "f1")
	feed(m, lose)
	if m.jf == nil {
		t.Fatalf("overlay: the follow ended at the drop")
	}
	feed(m, live)
	keys(m, "esc")
	openedThread(t, m)
	m = setup(t, overlay, "f1")
	feed(m, lose, roomsLeave(0, "dep"), live)
	if m.jf != nil || noteText(m) != created {
		t.Errorf("overlay, gone at Live: follow %+v, bar %q", m.jf, noteText(m))
	}
	// A newer /thread takes over, its waiting text stays; the switcher's
	// join takes over with no `created` text.
	m = setup(t, queued, "")
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 502, nil }
	keys(m, typed("/thread Second")...)
	keys(m, "enter")
	want := "creating #general › Second" + m.glyphs().ell
	feed(m, createEnd(501, "dep", nil))
	if m.jf == nil || m.jf.key != 502 || noteText(m) != want {
		t.Errorf("newer line: follow %+v, bar %q", m.jf, noteText(m))
	}
	for _, state := range []int{queued, answered, overlay} {
		m = setup(t, state, "f1")
		m.joinRoom = func(int, string) (uint64, error) { return 601, nil }
		m.queueJoin(0, "lab", typedName("Lab"), joinWait{ref: m.cur, f: m.startJoinFollow(0)})
		// `created` is said at the end of an update (createdSay): run one.
		feed(m, struct{}{})
		if want := "joining #Lab" + m.glyphs().ell; m.jf == nil || m.jf.create || noteText(m) != want {
			t.Errorf("/join, state %d: follow %+v, bar %q, want %q", state, m.jf, noteText(m), want)
		}
	}
}

// C8 (B8, B12): N124's check of a private /thread, answered with no row
// yet: a lost connection, a sign-out and another account end it with no
// text; an edit and a move leave it, and its warning comes with the row.
func TestThreadCheckEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(m *Shell)
		kept bool
	}{
		{"edit", func(m *Shell) { keys(m, "x") }, true},
		{"move", func(m *Shell) { keys(m, "ctrl+n") }, true},
		{"lost connection", func(m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
		}, false},
		{"sign-out", func(m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
		}, false},
		{"another user_id", func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		}, false},
		{"another account", func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		}, false},
	} {
		m, pub, _ := privateThreadQueued(t)
		feed(m, createEnd(501, "dep", nil), outboxOf())
		if len(m.createChecks) != 1 {
			t.Fatalf("%s: checks %v before the end", tc.name, m.createChecks)
		}
		tc.end(m)
		if got := len(m.createChecks) == 1; got != tc.kept {
			t.Errorf("%s: checks %v, want kept %v", tc.name, m.createChecks, tc.kept)
		}
		feed(m, roomsPut(0, pub))
		if got := strings.Contains(noteText(m), "was created public"); got != tc.kept || len(m.createChecks) != 0 {
			t.Errorf("%s: bar %q, checks %v after the row", tc.name, noteText(m), m.createChecks)
		}
	}
}

// C9 (B6, B7): the end texts; nothing is sent again.
func TestThreadEndTexts(t *testing.T) {
	for _, tc := range []struct {
		view, room string
		err        *proto.Error
		want       string
	}{
		{"general", "", nil, "created " + deployName},
		// A server's error is a refusal's box, `title||reason`.
		{"general", "", &proto.Error{Code: proto.CodeDenied, Message: "Too many"}, "not created: " + deployName + "||Example Chat: Too many"},
		{"general", "", &proto.Error{Message: client.ErrNoRooms}, "could not create " + deployName + ": Example Chat has no rooms"},
		{"general", "", &proto.Error{Code: proto.CodeUnsupported, Message: "x"}, "not created: " + deployName + "||Example Chat cannot create threads: nothing created"},
		{"sec", "", &proto.Error{Code: proto.CodeUnsupported, Message: "x"}, "not created: 🔒 ops › Deploy||Example Chat cannot create a private thread here: nothing created"},
	} {
		m, _, rec := threadQueued(t, tc.view, secretRoom)
		feed(m, createEnd(501, tc.room, tc.err), outboxOf())
		said := noteText(m)
		if tc.err != nil && tc.err.Code != 0 {
			if got := refusals(m); len(got) == 1 && said == "" {
				said = got[0]
			}
		}
		if said != tc.want || m.jf != nil || len(rec.rooms) != 1 || m.cur.id != tc.view {
			t.Errorf("%+v: bar %q, want %q; creates %v, view %v", tc.err, noteText(m), tc.want, rec.rooms, m.cur)
		}
	}
	for _, tc := range []struct {
		f     client.Failure
		maybe bool
		want  string
	}{
		{client.Failure{Cause: client.NoRoomsCapability}, true, "/thread Deploy failed: this server has no rooms now; it may have been created already; it is in the input history"},
		{client.Failure{Cause: client.Expired}, true, "/thread Deploy failed: it may have been created already: no answer before the connection dropped; it is in the input history"},
		{client.Failure{Cause: client.InvalidReply}, true, "/thread Deploy failed: it may have been created already: the server's answer was not understood; it is in the input history"},
		{client.Failure{Cause: client.OtherUser, SameAccount: true}, true, "/thread Deploy failed: it may have been created already: your account's user id changed; it is in the input history"},
	} {
		m, s, rec := threadQueued(t, "general")
		e := failedWith(threadEntry(501, "general", "Deploy", false, client.Failed), tc.f, tc.maybe)
		feed(m, outboxOf(e))
		if noteText(m) != tc.want || m.notice.st != stWarn || m.jf != nil || len(rec.rooms) != 1 {
			t.Errorf("bar %q, want %q", noteText(m), tc.want)
		}
		if !slices.Equal(s.discards, []uint64{501}) || len(m.servers[0].outbox) != 0 {
			t.Errorf("discards %v, outbox %v", s.discards, m.servers[0].outbox)
		}
	}
}

// B6: a long title is cut in the refusal of the third retry_after, so the
// box still says why.
func TestThreadFailedLongTitle(t *testing.T) {
	m, _, rec := threadView("general")
	title := strings.Repeat("long title ", 11) + "end"
	joinLineRun(m, "/thread "+title)
	if len(rec.rooms) != 1 || *rec.rooms[0].Title != title {
		t.Fatalf("creates %+v", rec.rooms)
	}
	e := threadEntry(501, "general", title, false, client.Failed)
	feed(m, outboxOf(failedWith(e, client.Failure{Cause: client.RateLimited}, false)))
	if got := refusals(m); len(got) != 1 || !strings.HasPrefix(got[0], "not created: ") || !strings.HasSuffix(got[0], "||rate limited three times in a row") || strings.Contains(got[0], "end") {
		t.Errorf("boxes %q", got)
	}
	if p := plainScreen(m); !strings.Contains(p, "rate limited three times in a row") {
		t.Errorf("not drawn:\n%s", p)
	}
}

// C10 (B8; N124): a thread asked for as private whose row lacks
// private: true is not opened and is warned about, also after an edit; one
// with it opens, and one asked for without it opens either way.
func TestN124_PublicThreadNotOpened(t *testing.T) {
	want := "🔒 ops › Deploy was created public on Example Chat; not opened: open it and /leave"
	for _, edit := range []bool{false, true} {
		m, pub, _ := privateThreadQueued(t)
		if edit {
			keys(m, "x", "backspace")
		}
		feed(m, createEnd(501, "dep", nil), outboxOf(), roomsPut(0, pub))
		if m.cur != (roomRef{0, "sec"}) || noteText(m) != want || m.notice.st != stWarn || m.jf != nil || len(m.createChecks) != 0 {
			t.Errorf("edit %v: view %v, bar %q, checks %v", edit, m.cur, noteText(m), m.createChecks)
		}
	}
	// What the warning says works: the thread is a row, the view moves to
	// it, and /leave there leaves it (asked first, under a private room).
	m, pub, _ := privateThreadQueued(t)
	left := ""
	m.leaveRoom = func(_ int, room string) (uint64, error) { left = room; return 0, nil }
	feed(m, createEnd(501, "dep", nil), outboxOf(), roomsPut(0, pub))
	keys(m, "ctrl+n") // the row under the room in view
	if m.cur != (roomRef{0, "dep"}) {
		t.Fatalf("view %v, want the thread", m.cur)
	}
	joinLineRun(m, "/leave")
	keys(m, "y")
	if left != "dep" {
		t.Errorf("left %q, bar %q", left, noteText(m))
	}
	m, _, priv := privateThreadQueued(t)
	feed(m, roomsPut(0, priv), createEnd(501, "dep", nil), outboxOf())
	openedThread(t, m)
	private := deployThread
	private.Private = true
	for _, row := range []client.Room{deployThread, private} {
		m, _, _ = threadQueued(t, "general")
		feed(m, createEnd(501, "dep", nil), outboxOf(), roomsPut(0, row))
		openedThread(t, m)
	}
}

// C11 (S-M11): hostile.All in the title typed, the parent's title and the
// server's error is drawn sanitized in every text, the marker after each
// drawn too.
func TestThreadHostileText(t *testing.T) {
	const inTitle, inParent, inError = "TITLE-END", "PARENT-END", "ERROR-END"
	check := func(what, text string, markers ...string) {
		t.Helper()
		hostile.Check(t, what, text, nil)
		if strings.Contains(text, "\n") {
			t.Errorf("%s: a line break in %q", what, text)
		}
		for _, mark := range markers {
			if !strings.Contains(text, mark) {
				t.Errorf("%s: marker %s lost: %q", what, mark, text)
			}
		}
	}
	title := "x" + hostile.All + inTitle
	parent := client.Room{ID: "bad", Title: "p" + hostile.All + inParent, Private: true}
	// run types /thread with title in view and returns the create's entry.
	run := func(t *testing.T, view, title string) (*Shell, client.OutboxEntry) {
		t.Helper()
		m, _, rec := threadView(view, parent, secretRoom)
		joinLineRun(m, "/thread "+title)
		if len(rec.rooms) != 1 {
			t.Fatalf("creates %v, bar %q", rec.rooms, noteText(m))
		}
		n := rec.rooms[0]
		return m, threadEntry(501, n.Parent, *n.Title, n.Private, client.Queued)
	}
	for _, tc := range []struct{ view, title, mark string }{
		{"general", title, inTitle},
		{"bad", "Deploy", inParent},
	} {
		m, e := run(t, tc.view, tc.title)
		check(tc.view+" creating", noteText(m), tc.mark)
		feed(m, outboxOf(e))
		keys(m, "x", "backspace")
		feed(m, createEnd(501, "dep", nil), outboxOf())
		check(tc.view+" created", noteText(m), "created ", tc.mark)
		m, e = run(t, tc.view, tc.title)
		err := &proto.Error{Code: proto.CodeDenied, Message: hostile.All + inError}
		feed(m, outboxOf(e), createEnd(501, "", err), outboxOf())
		check(tc.view+" not created", strings.Join(refusals(m), ""), "not created: ", tc.mark, inError)
	}
	m, e := run(t, "bad", title)
	feed(m, outboxOf(e), createEnd(501, "dep", nil), outboxOf(), roomsPut(0, client.Room{ID: "dep", Title: title, Parent: "bad"}))
	check("N124", noteText(m), inParent, inTitle, "was created public")
	// The failure line reads a bounded prefix of the title (cutWords), which
	// hostile.All fills: a shorter payload shows the marker after it.
	for _, p := range []struct{ title, mark string }{
		{title, " failed: "},
		{"x" + hostile.C1 + hostile.C0[2:] + hostile.Bidi + inTitle, inTitle + " failed: "},
	} {
		m, e = run(t, "general", p.title)
		e.State = client.Failed
		feed(m, outboxOf(failedWith(e, client.Failure{Cause: client.RateLimited}, false)))
		check("rate limited", strings.Join(refusals(m), ""), strings.TrimSuffix(p.mark, " failed: "), "rate limited")
	}
}
