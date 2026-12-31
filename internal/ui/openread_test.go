package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Reading a room not joined (slice M3.10i, docs/briefs/M3.10i.md).

var labRef = roomRef{0, "lab"}

// notJoinedText is B7's refusal.
const notJoinedText = "! not joined, nothing sent · /join first"

// readingShell is joinShell with the listing's #Lab opened to read from the
// switcher.
func readingShell(t *testing.T, o Options, w, h int) (*Shell, *outbox, *joinRec) {
	t.Helper()
	m, s, rec := joinShell(o, w, h)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: 2}))
	rec.asks = nil
	openFirstNotJoined(m)
	if m.cur != labRef || !m.reading() {
		t.Fatalf("not open: view %v", m.cur)
	}
	return m, s, rec
}

// reading is what the session reports of the open room's read.
func readingEv(room string, st client.ReadState, mod ...func(*client.RoomReading)) serverMsg {
	ev := client.RoomReading{RoomID: room, State: st}
	for _, f := range mod {
		f(&ev)
	}
	return serverMsg{0, ev}
}

// leaveAll takes every joined row away.
func leaveAll(m *Shell) {
	for _, row := range slices.Clone(m.order) {
		if !row.open {
			feed(m, roomsLeave(row.ref.srv, row.ref.id))
		}
	}
}

// labView is a view of #Lab that holds a message.
func labView(text string) serverMsg {
	v := viewOf(rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: text})
	v.RoomID = "lab"
	return serverMsg{0, v}
}

// M3.10i B1, C1: Enter opens a room or thread to read, one read is asked
// once the session watches it, nothing is joined, and the mode is kept.
func TestOpenToReadEnter(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	var watched []string
	m.askRead = func(i int, room string) bool {
		watched = append(watched, m.servers[i].watching+"="+room)
		return true
	}
	openFirstNotJoined(m)
	if got := fmt.Sprint(watched); got != "[lab=lab]" || len(rec.rooms) != 0 || m.top() != modeInput || noteText(m) != "" {
		t.Errorf("asks %v, joins %v, mode %v, bar %q", got, rec.rooms, m.top(), noteText(m))
	}

	thm, threc, _ := thShell(t, 100, 30)
	keys(thm, "esc", "ctrl+k")
	feed(thm, threadsOf(0, "general", njRoom("t-dep", "Deploy", 3)))
	for range len(thm.order) {
		keys(thm, "down")
	}
	keys(thm, "enter")
	row, ok := thm.rowOfRef(roomRef{0, "t-dep"})
	if !ok || !row.open || !row.thread || thm.top() != modeSelection || fmt.Sprint(threc.reads) != "[{0 t-dep}]" || len(threc.rooms) != 0 {
		t.Errorf("row %+v %v, mode %v, reads %v", row, ok, thm.top(), threc.reads)
	}
}

// M3.10i B2, C2: the open room is listed under `not joined` and not among
// the joined rooms, the joined room before it is the first row, and Enter on
// it reads again.
func TestOpenToReadSwitcher(t *testing.T) {
	m, _, rec := readingShell(t, Options{}, 100, 30)
	keys(m, "ctrl+k")
	rows := njItems(m)
	if rows[0] != "#general" || !slices.Contains(rows, "+#Lab") || slices.Contains(rows, "#Lab") {
		t.Errorf("rows %q", rows)
	}
	for range len(m.order) - 1 {
		keys(m, "down")
	}
	keys(m, "enter")
	if len(rec.reads) != 2 || noteText(m) != "reading again"+m.glyphs().ell {
		t.Errorf("reads %v, bar %q", rec.reads, noteText(m))
	}

	// The threads of the open room.
	m, _, _ = readingShell(t, Options{}, 100, 30)
	keys(m, "ctrl+k")
	feed(m, threadsOf(0, "lab", njRoom("t-lab", "Beakers", 2)))
	if rows := njItems(m); !slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "+") && strings.Contains(r, "Beakers") }) {
		t.Errorf("an open room's threads are not listed: %q", rows)
	}

	// An open thread, with the others of its room.
	m, _, asks := thShell(t, 100, 30)
	keys(m, "ctrl+k")
	ofGeneral := threadsOf(0, "general", njRoom("t-dep", "Deploy", 3), njRoom("t-two", "Two", 3))
	feed(m, ofGeneral)
	for range len(m.order) {
		keys(m, "down")
	}
	keys(m, "enter")
	if m.cur != (roomRef{0, "t-dep"}) || !m.reading() {
		t.Fatalf("view %v", m.cur)
	}
	*asks = nil
	keys(m, "ctrl+k")
	feed(m, ofGeneral)
	rows = njItems(m)
	if fmt.Sprint(*asks) != "[{0 general}]" || rows[0] != "#general" {
		t.Errorf("asks %v, rows %q", *asks, rows)
	}
	for _, want := range []string{"+#general › Deploy", "+#general › Two"} {
		if n := len(slices.DeleteFunc(slices.Clone(rows), func(r string) bool { return r != want })); n != 1 {
			t.Errorf("%q is listed %d times: %q", want, n, rows)
		}
	}
}

// M3.10i B3, C3: another room in view, by any way, ends it; opened again it
// is asked again.
func TestOpenToReadGoesAway(t *testing.T) {
	ways := map[string]func(m *Shell){
		"switcher": func(m *Shell) { keys(m, "ctrl+k", "enter") },
		"digit":    func(m *Shell) { keys(m, "esc", "1") },
		"ctrl+n":   func(m *Shell) { keys(m, "ctrl+n") },
		"tap":      func(m *Shell) { tapSideText(t, m, "random") },
		"follow": func(m *Shell) {
			joinLineRun(m, "/join ops2")
			askBegins(m)
			feed(m, listing(0, client.NotJoinedRoom{ID: "o2", Title: "ops2"}))
			feed(m, roomsPut(0, client.Room{ID: "o2", Title: "ops2"}), joinEnd(401, "o2", nil))
		},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			m, _, rec := readingShell(t, Options{}, 100, 30)
			way(m)
			if m.peek != nil || m.index(labRef) >= 0 || m.panes[labRef] != nil || m.reading() {
				t.Fatalf("still open: view %v, peek %+v", m.cur, m.peek)
			}
			rec.reads = nil
			feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}))
			keys(m, "ctrl+l", "ctrl+k")
			for range len(m.order) {
				keys(m, "down")
			}
			keys(m, "enter")
			if fmt.Sprint(rec.reads) != "[{0 lab}]" || m.cur != labRef {
				t.Errorf("reads %v, view %v", rec.reads, m.cur)
			}
		})
	}
}

// M3.10i B4, C4: a reconnect, a new room list and the same account under a
// new user_id keep it; a sign-out and another account go to the first row.
func TestOpenToReadStays(t *testing.T) {
	keep := []tea.Msg{
		serverMsg{0, client.StateChanged{State: client.Backoff}},
		serverMsg{0, client.StateChanged{State: client.Connecting}},
		serverMsg{0, client.StateChanged{State: client.Listing}},
		serverMsg{0, client.StateChanged{State: client.Live}},
		roomsPut(0, client.Room{ID: "new", Title: "new"}),
		listing(0),
		serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}},
	}
	m, _, _ := readingShell(t, Options{}, 100, 30)
	feed(m, labView("beakers"), readingEv("lab", client.ReadUpToDate))
	for _, msg := range keep {
		feed(m, msg)
		if m.cur != labRef || !m.reading() || !strings.Contains(plainScreen(m), "beakers") {
			t.Fatalf("after %+v: view %v\n%s", msg, m.cur, plainScreen(m))
		}
	}
	for name, msg := range map[string]tea.Msg{
		"signed out":       serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}},
		"another account":  serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}},
		"another identity": serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}},
	} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, msg)
		want := roomRef{}
		if len(m.order) > 0 {
			want = m.order[0].ref
		}
		if m.peek != nil || m.cur != want || m.index(labRef) >= 0 {
			t.Errorf("%s: view %v, want %v", name, m.cur, want)
		}
		m, _, _ = readingShell(t, Options{}, 100, 30)
		leaveAll(m)
		if m.cur != labRef {
			t.Fatalf("%s: view %v with no joined row", name, m.cur)
		}
		feed(m, msg)
		if m.peek != nil || m.cur != (roomRef{}) || len(m.order) != 0 {
			t.Errorf("%s, none joined: view %v, order %v", name, m.cur, m.order)
		}
	}
}

// M3.10i B5, B6: it is not saved as the start room, and /leave in a joined
// room goes to the first row, not to it.
func TestOpenToReadNotSaved(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	if want := (roomRef{0, "general"}); m.active != want {
		t.Errorf("the start room saved is %v, want %v", m.active, want)
	}
	keys(m, "ctrl+n")
	cur := m.cur
	feed(m, roomsLeave(cur.srv, cur.id))
	if m.cur != m.order[0].ref || m.peek != nil {
		t.Errorf("view %v after leaving %v", m.cur, cur)
	}
}

// M3.10i B7, C7: every write is refused, typed or by key: nothing is sent,
// no bar, picker or question opens, the draft stays and the text shows.
func TestOpenToReadRefused(t *testing.T) {
	const not = notJoinedText
	// M3.10k1, B18: a message, a // line, a reply and a reaction are not
	// among them: they join first (openjoin_test.go).
	lines := []string{"/kick bob", "/thread t", "/rename r", "/topic t", "/invite @bob", "/remove @bob", "/leave", "/mute", "/unmute", "/read"}
	state := func(st client.State) func(m *Shell) {
		return func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: st}}) }
	}
	read := func(m *Shell) { feed(m, labView("hi"), readingEv("lab", client.ReadUpToDate)) }
	// The rows of the brief's first table.
	states := map[string]func(m *Shell){
		"first read":    func(m *Shell) { feed(m, readingEv("lab", client.ReadReading)) },
		"up to date":    read,
		"reading again": func(m *Shell) { read(m); refresh(m); m.history = inputHistory{} },
		"older page": func(m *Shell) {
			v := olderViewOf("lab")
			v.Load = olderLoad(false, 0)
			feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
		},
		"failed": func(m *Shell) { read(m); feed(m, readingEv("lab", client.ReadFailed)) },
		"long wait": func(m *Shell) {
			feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.RetryIn = time.Minute }))
		},
		"not available": func(m *Shell) { feed(m, readingEv("lab", client.ReadUnavailable)) },
		"not asked":     func(m *Shell) {}, // set up below: the queue was full
		"offline":       state(client.Backoff),
		"connecting":    state(client.Connecting),
		"listing":       state(client.Listing),
		"ended":         state(client.Closed),
	}
	// What the action itself says once the session ended.
	const signedOut = "! Example Chat is not signed in: nothing sent"
	ended := map[string]string{"/mute": "! Example Chat is not connected: nothing sent.", "/unmute": "! Example Chat is not connected: nothing sent.",
		"/read": "not connected"}
	open := func(t *testing.T, sname string) (*Shell, *outbox, *joinRec) {
		t.Helper()
		if sname != "not asked" {
			m, s, rec := readingShell(t, Options{}, 100, 30)
			states[sname](m)
			return m, s, rec
		}
		m, s, rec := joinShell(Options{}, 100, 30)
		rec.noRead = true
		openFirstNotJoined(m)
		return m, s, rec
	}
	wants := func(sname, what string) string {
		if sname != "ended" {
			return not
		}
		if own, ok := ended[what]; ok {
			return own
		}
		return signedOut
	}
	for sname := range states {
		for _, line := range lines {
			t.Run(sname+" "+line, func(t *testing.T) {
				m, s, rec := open(t, sname)
				reads := len(rec.reads)
				joinLineRun(m, line)
				if got, want := noteText(m), wants(sname, line); got != want {
					t.Errorf("bar %q, want %q", got, want)
				}
				if len(s.posts)+len(s.cmds)+len(rec.rooms) != 0 || len(rec.reads) != reads || string(m.draft) != line || len(m.historyHere()) != 0 || m.confirm != nil || m.menu != nil || m.top() != modeInput {
					t.Errorf("posts %v, cmds %v, draft %q, mode %v", s.posts, s.cmds, string(m.draft), m.top())
				}
			})
		}
		// M3.10k2: t, e and d join first (joinchange_test.go). M and m
		// are no keys of the messages (M4.1e3, B8): they do nothing.
		for _, key := range []string{"M", "m"} {
			t.Run(sname+" key "+key, func(t *testing.T) {
				m, s, _ := open(t, sname)
				keys(m, "esc")
				m.notice = nil
				keys(m, key)
				if got := noteText(m); got != "" {
					t.Errorf("bar %q", got)
				}
				if m.top() != modeSelection || m.reply != nil || m.edit != nil || m.react != nil || m.confirm != nil || m.menu != nil || len(s.posts)+len(s.cmds) != 0 {
					t.Errorf("mode %v", m.top())
				}
			})
		}
	}
	t.Run("m on the sidebar row", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		keys(m, "esc", "left", "m")
		if noteText(m) != not || m.menu != nil {
			t.Errorf("bar %q", noteText(m))
		}
	})
	t.Run("a frame without rooms", func(t *testing.T) {
		for _, caps := range [][]string{{"history", "command"}, {"history"}} {
			m, s, rec := readingShell(t, Options{}, 100, 30)
			srvFrame(m, 0, "Example Chat", caps...)
			lines := []string{"/kick", "/mute", "/leave"}
			if len(caps) == 2 {
				// With no command either, it runs here and says why not.
				lines = append(lines, "/status", "/status away")
			}
			for _, line := range lines {
				joinLineRun(m, line)
				if got := noteText(m); got != not {
					t.Errorf("%v %q: bar %q", caps, line, got)
				}
			}
			// M3.10k1, B6: a message says why, as /join does.
			joinLineRun(m, "hello")
			if got := noteText(m); got != "Example Chat has no rooms" {
				t.Errorf("%v hello: bar %q", caps, got)
			}
			joinLineRun(m, "/join")
			if got := noteText(m); got != "Example Chat has no rooms" {
				t.Errorf("%v /join: bar %q", caps, got)
			}
			joinLineRun(m, "/help")
			if m.top() != modeHelp || len(s.cmds)+len(s.posts)+len(rec.rooms) != 0 {
				t.Errorf("%v /help: mode %v, cmds %v", caps, m.top(), s.cmds)
			}
		}
	})
}

// M3.10i B8, C8: what does not write works, /read all with it; with
// up_edits_last Up in an empty input goes to the selection.
func TestOpenToReadWorks(t *testing.T) {
	m, s, rec := readingShell(t, Options{UpEditsLast: true}, 100, 30)
	feed(m, labView("hi"), readingEv("lab", client.ReadUpToDate))
	keys(m, "up")
	if m.top() != modeSelection || m.edit != nil {
		t.Errorf("up: mode %v", m.top())
	}
	keys(m, "i")
	// M3.10k2, B1: with a message of yours it edits it, as in a joined room.
	own, _, _ := readingShell(t, Options{UpEditsLast: true}, 100, 30)
	srvFrame(own, 0, "Example Chat", "rooms", "history", "edit")
	feed(own, labOwn(), readingEv("lab", client.ReadUpToDate))
	if keys(own, "up"); !own.editing() || string(own.draft) != "mine" {
		t.Errorf("up on your message: mode %v, bar %q", own.top(), noteText(own))
	}
	var marks []client.MarkAsk
	m.markHook = func(_ int, a client.MarkAsk) bool { marks = append(marks, a); return true }
	joinLineRun(m, "/read all")
	if len(marks) != 1 || !marks[0].All || marks[0].Room != "" || len(m.draft) != 0 {
		t.Errorf("marks %+v, bar %q", marks, noteText(m))
	}
	m.sendName = func(int, string) (uint64, error) { return 9, nil }
	joinLineRun(m, "/nick Ada")
	if len(m.draft) != 0 {
		t.Errorf("/nick: bar %q", noteText(m))
	}
	m.createRoom = func(int, client.NewRoom) (uint64, error) { return 10, nil }
	joinLineRun(m, "/create vault")
	if len(m.draft) != 0 {
		t.Errorf("/create: bar %q", noteText(m))
	}
	for _, line := range []string{"/notify"} {
		joinLineRun(m, line)
		if !strings.Contains(noteText(m), "comes with M4") {
			t.Errorf("%q: bar %q", line, noteText(m))
		}
	}
	m.draft = nil
	joinLineRun(m, "/help")
	if got := s.cmdTexts(); !slices.Equal(got, []string{"/help"}) || m.top() != modeInput {
		t.Errorf("/help: %v, mode %v", got, m.top())
	}
	if len(rec.rooms) != 0 {
		t.Errorf("joins %v", rec.rooms)
	}
	t.Run("on a message", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		v := viewOf(bobAt0(lines(40)))
		v.RoomID = "lab"
		feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
		if s, ok := payloadOf(t, keys(m, "esc", "y")); !ok && m.confirm == nil || ok && !strings.Contains(s, "line 12") {
			t.Errorf("y copies %q, question %v", s, m.confirm)
		}
		keys(m, "esc")
		m, _, _ = readingShell(t, Options{}, 100, 30)
		feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
		keys(m, "esc")
		link, ok := payloadOf(t, linkPick(t, m))
		if !ok || !strings.Contains(link, "room=lab&message=") {
			t.Errorf("the menu copies %q", link)
		}
		folded := plainScreen(m)
		if keys(m, "enter", "1"); strings.Contains(folded, "line 12") || !strings.Contains(plainScreen(m), "line 12") {
			t.Errorf("Enter does not unfold:\n%s", plainScreen(m))
		}
		if keys(m, "v"); m.top() != modeView {
			t.Errorf("v: mode %v", m.top())
		}
		m, _, _ = readingShell(t, Options{}, 100, 30)
		feed(m, labView("see https://ci.example/2291"), readingEv("lab", client.ReadUpToDate))
		if keys(m, "esc", "o"); m.links == nil {
			t.Errorf("o opens no links view: bar %q", noteText(m))
		}
	})
	t.Run("commands", func(t *testing.T) {
		m, _, rec := readingShell(t, Options{}, 100, 30)
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}, client.NotJoinedRoom{ID: "den", Title: "Den"}))
		joinLineRun(m, "/join den")
		if fmt.Sprint(rec.rooms) != "[{0 den}]" || len(m.draft) != 0 {
			t.Errorf("/join den: joins %v, bar %q", rec.rooms, noteText(m))
		}
		var made []client.NewRoom
		m.createRoom = func(_ int, n client.NewRoom) (uint64, error) { made = append(made, n); return 10, nil }
		joinLineRun(m, "/create-private vault")
		if len(made) != 1 || !made[0].Private || made[0].Parent != "" || len(m.draft) != 0 {
			t.Errorf("/create-private: %+v, bar %q", made, noteText(m))
		}
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}, Status: []string{"dnd"}}}})
		var statuses []string
		m.setStatus = func(_ int, v string) bool { statuses = append(statuses, v); return true }
		joinLineRun(m, "/status dnd")
		if fmt.Sprint(statuses) != "[dnd]" || len(m.draft) != 0 {
			t.Errorf("/status: %v, bar %q", statuses, noteText(m))
		}
	})
}

// labOwn is a view of #Lab with a message of yours, lars.
func labOwn() serverMsg {
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(4, 15, 3), from: "lars", name: "Lars", text: "mine", room: "lab"}.json()))
	return serverMsg{0, roomViewOf(st, "lab", "lars")}
}

// bobAt0 is a message of bob's in the open room.
func bobAt0(text string) rec { return rec{id: at(4, 15, 0), from: "bob", name: "Bob", text: text} }

// bobAt1 is his next one.
func bobAt1(text string) rec { return rec{id: at(4, 15, 1), from: "bob", name: "Bob", text: text} }

// M3.10i B9, C9: nothing marks it read, no typing goes, and its row has no
// mark or count; a mention that comes live rings nothing. That the session
// sends and saves no cursor of it, and asks for no ring, is the client's
// TestReadRoomNothingCounted.
func TestOpenToReadNoMarks(t *testing.T) {
	m, _, _ := readingShell(t, Options{Bell: true}, 100, 30)
	var marks, typings int
	m.markHook = func(int, client.MarkAsk) bool { marks++; return true }
	m.setTyping = func(_ int, room string) {
		if room != "" {
			typings++
		}
	}
	feed(m, labView("@lars hi"), readingEv("lab", client.ReadUpToDate))
	keys(m, "a", "b", "esc")
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{RoomID: "lab", From: &proto.User{UserID: "bob"},
		Body: &proto.Body{Text: proto.Some("@lars hi"), Mentions: proto.Some([]string{"lars"})}}}})
	if m.rang != 0 {
		t.Errorf("rang %d times", m.rang)
	}
	k := m.index(labRef)
	row := linePlain(m.roomRow(k, 30))
	if marks != 0 || typings != 0 || strings.ContainsAny(row, "●0123456789") {
		t.Errorf("marks %d, typings %d, row %q", marks, typings, row)
	}
}

// M3.10i B10, C10: the line in the reply bar's place, short under 43 cells,
// none in the compact layout; ASCII.
func TestOpenToReadLine(t *testing.T) {
	const long, short = "not joined: new messages don't show · /join", "not joined · /join"
	for _, tc := range []struct {
		w, h int
		o    Options
		want string
	}{
		{100, 30, Options{}, long},
		{44, 22, Options{}, long},
		{43, 22, Options{}, long},
		{42, 22, Options{}, short},
		{44, 7, Options{}, ""},
		{100, 30, Options{ASCII: true}, "not joined: new messages don't show - /join"},
	} {
		m, _, _ := readingShell(t, tc.o, tc.w, tc.h)
		check := func(state string) {
			t.Helper()
			checkGrid(t, m, tc.w, tc.h)
			got := ""
			for l := range strings.SplitSeq(plainScreen(m), "\n") {
				if strings.HasPrefix(l, "not joined") {
					got = strings.TrimRight(l, " ")
				}
			}
			if got != tc.want {
				t.Errorf("%d×%d %s: line %q, want %q", tc.w, tc.h, state, got, tc.want)
			}
		}
		check("open")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		check("offline")
		feed(m, serverMsg{0, client.StateChanged{State: client.Live}}, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Reason = "no" }))
		check("failed")
		m.joinRoom = func(int, string) (uint64, error) { return 7, nil }
		joinLineRun(m, "/join")
		check("joining")
	}
}

// M3.10i B10, C10: with the line drawn the mouse keeps its place: a tap on a
// message selects it, one on the line does nothing, one on the input goes
// back to it.
func TestOpenToReadLineMouse(t *testing.T) {
	for _, w := range []int{100, 44, 42} {
		m, _, _ := readingShell(t, Options{}, w, 20)
		v := viewOf(rec{id: at(4, 15, 0), from: "bob", text: "first"}, rec{id: at(4, 15, 1), from: "bob", text: "second"}, rec{id: at(4, 15, 2), from: "bob", text: "third"})
		v.RoomID = "lab"
		feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
		y := slices.IndexFunc(strings.Split(plainScreen(m), "\n"), func(l string) bool { return strings.HasPrefix(l, "not joined") })
		if y != 17 {
			t.Fatalf("%d: the line is on row %d:\n%s", w, y, plainScreen(m))
		}
		tapText(t, m, "second")
		if m.top() != modeSelection || selText(m) != "second" {
			t.Errorf("%d: a tap selected %q, mode %v", w, selText(m), m.top())
		}
		feed(m, tapAt(4, y)...)
		if m.top() != modeSelection || selText(m) != "second" || m.cur != labRef {
			t.Errorf("%d: a tap on the line: %q, mode %v", w, selText(m), m.top())
		}
		feed(m, tapAt(4, y+1)...)
		if m.top() != modeInput {
			t.Errorf("%d: a tap on the input: mode %v", w, m.top())
		}
	}
}

// M3.10i B10, B19, C11; M3.10k1, B17: a draft holding a reply from when
// joined keeps it and shows its bar in the line's place; joined, the bar
// stays, and with the reply ended the line is back.
func TestOpenToReadReplyKept(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	m.reply = &replyDraft{id: store.LogID(at(4, 15, 0))}
	if strings.Contains(plainScreen(m), "not joined:") || !strings.Contains(barRow(m), "reply to") {
		t.Errorf("bar %q", barRow(m))
	}
	keys(m, "esc")
	if !strings.Contains(plainScreen(m), "not joined:") || barRow(m) != "" || m.reply != nil {
		t.Errorf("reply ended: bar %q", barRow(m))
	}
	m.reply = &replyDraft{id: store.LogID(at(4, 15, 0))}
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
	if m.reading() || m.peek != nil || !strings.Contains(barRow(m), "reply to") || strings.Contains(plainScreen(m), "not joined") {
		t.Errorf("after join: reading %v, bar %q", m.reading(), barRow(m))
	}
}

// M3.10i B22, changed by M3.10k2 B16: an edit kept from when joined comes
// back when the room is opened; one opened under another user_id ends, and
// the draft under it comes back.
func TestOpenToReadEndsEdit(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	if m.drafts == nil {
		m.drafts = map[roomRef]draftState{}
	}
	m.drafts[labRef] = draftState{text: textOf([]rune("changed")), edit: &editDraft{loaded: "old", aside: draftState{text: textOf([]rune("half"))}}}
	openFirstNotJoined(m)
	if !m.editing() || string(m.draft) != "changed" || m.edit.aside.text.draft == nil {
		t.Errorf("kept: draft %q, bar %q", string(m.draft), noteText(m))
	}
	for _, thread := range []bool{false, true} {
		m, _, _ := joinShell(Options{}, 100, 30)
		if m.drafts == nil {
			m.drafts = map[roomRef]draftState{}
		}
		m.drafts[labRef] = draftState{text: textOf([]rune("changed")), edit: &editDraft{loaded: "old", thread: thread, room: typedName("Lab"), user: "someone", aside: draftState{text: textOf([]rune("half"))}}}
		openFirstNotJoined(m)
		want := "your edit in #Lab ended, not saved"
		if thread {
			want = "your thread title in #Lab was not used"
		}
		if m.edit != nil || string(m.draft) != "half" || noteText(m) != want {
			t.Errorf("thread %v: draft %q, bar %q", thread, string(m.draft), noteText(m))
		}
	}
}

// M3.10i B23, C13: the input history is the room's own, a notice about its
// server's room shows in it, and Enter in an empty input signs in nowhere.
func TestOpenToReadHistoryAndNotice(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	k, ok := m.histKeyOf(labRef)
	if !ok || k.room != "lab" {
		t.Errorf("history key %+v %v", k, ok)
	}
	if !m.inSidebar(0, "lab") {
		t.Error("a notice for the room goes to the log")
	}
	// A line run there is in the room's history once it is joined.
	feed(m, labView("hi"), readingEv("lab", client.ReadUpToDate), noticeMsg("lab", "~server", "closing at noon"))
	if got := plainScreen(m); !strings.Contains(got, "closing at noon") {
		t.Errorf("no notice in the pane:\n%s", got)
	}
	m.sendName = func(int, string) (uint64, error) { return 9, nil }
	joinLineRun(m, "/nick Ada")
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
	if m.reading() || !slices.Equal(m.historyHere(), []string{"/nick Ada"}) {
		t.Errorf("reading %v, history %q", m.reading(), m.historyHere())
	}
	// With no joined row, Enter in the empty input would sign in to the
	// server signed out: not while the open row is there.
	m, _, rec := joinShell(Options{}, 100, 30)
	leaveAll(m)
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut}})
	if m.signInTarget() != 1 {
		t.Fatalf("sign in %d before the open", m.signInTarget())
	}
	openFirstNotJoined(m)
	keys(m, "enter")
	if !m.reading() || m.signInTarget() >= 0 || m.signing || m.top() != modeInput || len(rec.reads) != 1 {
		t.Errorf("view %v, sign in %d, signing %v, mode %v", m.cur, m.signInTarget(), m.signing, m.top())
	}
}

// M3.10i B11, C14: what a failed read says.
func TestOpenToReadFailed(t *testing.T) {
	fail := func(mod func(*client.RoomReading)) serverMsg { return readingEv("lab", client.ReadFailed, mod) }
	// Each keeps the messages.
	for name, msg := range map[string]serverMsg{
		"refused":       fail(func(r *client.RoomReading) { r.Message = "no such room" }),
		"unanswered":    fail(func(r *client.RoomReading) { r.Reason = "no answer" }),
		"wait":          fail(func(r *client.RoomReading) { r.RetryIn = 30 * time.Second }),
		"not available": readingEv("lab", client.ReadUnavailable),
	} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, labView("beakers"), readingEv("lab", client.ReadUpToDate), msg)
		if got := plainScreen(m); noteText(m) == "" || !strings.Contains(got, "beakers") {
			t.Errorf("%s: bar %q\n%s", name, noteText(m), got)
		}
	}
	m, _, rec := readingShell(t, Options{}, 100, 30)
	feed(m, fail(func(r *client.RoomReading) { r.Reason, r.Message = "denied: no", "no such room" }))
	if got := noteText(m); got != "can't read #Lab: no such room · /refresh tries again" {
		t.Errorf("refused: %q", got)
	}
	feed(m, fail(func(r *client.RoomReading) { r.Reason = "no answer" }))
	if got := noteText(m); got != "can't read #Lab: no answer · /refresh tries again" {
		t.Errorf("reason: %q", got)
	}
	now := time.Now()
	m.now = func() time.Time { return now }
	feed(m, fail(func(r *client.RoomReading) { r.RetryIn = 30 * time.Second }))
	if got := noteText(m); got != "#Lab: the server asks to wait 30s" {
		t.Errorf("wait: %q", got)
	}
	now = now.Add(12 * time.Second)
	rec.reads = nil
	keys(m, "esc")
	refresh(m)
	if got := noteText(m); got != "#Lab: the server asks to wait 18s" || len(rec.reads) != 0 {
		t.Errorf("asked while waiting: %q, reads %v", got, rec.reads)
	}
	if p := m.panes[labRef]; p != nil && p.retrying {
		t.Error("a row reads retrying")
	}
	feed(m, readingEv("lab", client.ReadUnavailable))
	const unavail = "this server can't show rooms you haven't joined"
	if got := noteText(m); got != unavail || !strings.Contains(plainScreen(m), unavail) || strings.Contains(plainScreen(m), "loading") {
		t.Errorf("unavailable: %q\n%s", got, plainScreen(m))
	}
	before := noteText(m)
	feed(m, readingEv("other", client.ReadFailed))
	if noteText(m) != before {
		t.Errorf("another room's event: %q", noteText(m))
	}
}

// M3.10i B11 (S-M11), C15: hostile text is drawn safe.
func TestOpenToReadHostile(t *testing.T) {
	bad := "x" + hostile.Bidi + hostile.C0 + hostile.Escapes
	for name, ev := range map[string]client.RoomReading{
		"message": {Message: bad + "WHY", Reason: "other"},
		"reason":  {Reason: bad + "WHY"},
	} {
		m, _, _ := joinShell(Options{}, 200, 30)
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: bad + "NAME"}))
		openFirstNotJoined(m)
		feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message, r.Reason = ev.Message, ev.Reason }))
		out := screen(m)
		hostile.Check(t, name, out, hostile.Styles(out))
		_, _, side := sideCell(m, "NAME")
		if bar := lastRow(m); !side || !strings.Contains(bar, "NAME") || !strings.Contains(bar, "WHY") {
			t.Errorf("%s: row %v, bar %q", name, side, bar)
		}
		// The header names it under 60 columns; the pane has no text of it.
		feed(m, tea.WindowSizeMsg{Width: 44, Height: 24})
		out = screen(m)
		hostile.Check(t, name+" 44", out, hostile.Styles(out))
		if head, _, _ := strings.Cut(plainScreen(m), "\n"); !strings.Contains(head, "NAME") {
			t.Errorf("%s: header %q", name, head)
		}
	}
}

// M3.10i B12, B13, C16, C17 (M4.1e3, B13): /refresh reads again from any row
// or none, and says how it went.
func TestOpenToReadAgain(t *testing.T) {
	m, _, rec := readingShell(t, Options{}, 100, 30)
	keys(m, "esc")
	rec.reads = nil
	refresh(m) // an empty room, before the first read
	if len(rec.reads) != 1 || noteText(m) != "reading again"+m.glyphs().ell {
		t.Fatalf("reads %v, bar %q", rec.reads, noteText(m))
	}
	refresh(m)
	if len(rec.reads) != 1 || noteText(m) != "reading again"+m.glyphs().ell {
		t.Errorf("a second R: asks %v, bar %q", rec.reads, noteText(m))
	}
	feed(m, readingEv("lab", client.ReadUpToDate))
	if noteText(m) != "nothing new" {
		t.Errorf("bar %q", noteText(m))
	}
	for _, newer := range []bool{true, false} {
		feed(m, labView("hi"))
		refresh(m)
		want := ""
		if !newer {
			want = "nothing new"
		}
		feed(m, readingEv("lab", client.ReadUpToDate, func(r *client.RoomReading) { r.Newer = newer }))
		if noteText(m) != want {
			t.Errorf("newer %v: bar %q", newer, noteText(m))
		}
	}
	// A read nobody asked for says nothing.
	m.notice = nil
	feed(m, readingEv("lab", client.ReadReading), readingEv("lab", client.ReadUpToDate))
	if noteText(m) != "" {
		t.Errorf("own read: bar %q", noteText(m))
	}
	// The new message comes before the report, or after it.
	for _, first := range []bool{true, false} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, labView("hi"), readingEv("lab", client.ReadUpToDate))
		keys(m, "esc")
		refresh(m)
		v := viewOf(bobAt0("hi"), bobAt1("beakers"))
		v.RoomID = "lab"
		msgs := []tea.Msg{serverMsg{0, v}, readingEv("lab", client.ReadUpToDate, func(r *client.RoomReading) { r.Newer = true })}
		if !first {
			slices.Reverse(msgs)
		}
		feed(m, msgs...)
		if noteText(m) != "" || !strings.Contains(plainScreen(m), "beakers") {
			t.Errorf("view first %v: bar %q\n%s", first, noteText(m), plainScreen(m))
		}
	}
	rec.reads = nil
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	refresh(m)
	if noteText(m) != "reads again once connected" || len(rec.reads) != 1 {
		t.Errorf("offline: bar %q, reads %v", noteText(m), rec.reads)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	rec.noRead = true
	refresh(m)
	if noteText(m) != busyText {
		t.Errorf("full: bar %q", noteText(m))
	}
	rec.reads = nil
	m.clearText() // the refused line stayed
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
	refresh(m)
	if noteText(m) != "! Example Chat is not signed in: nothing sent" || len(rec.reads) != 0 {
		t.Errorf("ended: bar %q, reads %v", noteText(m), rec.reads)
	}
}

// M3.10i B12, C16: /refresh reads again also from a gap row and from the failure
// row.
func TestOpenToReadAgainFromRows(t *testing.T) {
	st := store.New(store.Config{History: true})
	st.SetTracked("lab", true)
	st.Cover("lab", store.LogID(at(0, 7, 0)), gapFrom-1)
	st.Cover("lab", gapTo+1, store.LogID(at(0, 9, 45)))
	for _, r := range gapRecs() {
		r.room = "lab"
		st.ApplyMessage([]byte(r.json()))
	}
	st.SetFailed("lab", true)
	for _, kind := range []store.RowKind{store.RowGap, store.RowFailure, -1} {
		m, _, rec := readingShell(t, Options{}, 100, 40)
		m.loadPage = func(int, loadAsk) {}
		feed(m, serverMsg{0, roomViewOf(st, "lab", "lars")}, readingEv("lab", client.ReadFailed))
		keys(m, "esc")
		for range 20 {
			if selKind(m) == kind {
				break
			}
			keys(m, "k")
		}
		if selKind(m) != kind {
			t.Fatalf("no row of kind %v:\n%s", kind, plainScreen(m))
		}
		rec.reads = nil
		refresh(m)
		if fmt.Sprint(rec.reads) != "[{0 lab}]" || noteText(m) != "reading again"+m.glyphs().ell {
			t.Errorf("kind %v: reads %v, bar %q", kind, rec.reads, noteText(m))
		}
	}
}

// M3.10i B13: with the queue full at the open, the pane keeps `loading…` and
// /refresh asks.
func TestOpenToReadQueueFull(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	rec.noRead = true
	openFirstNotJoined(m)
	if noteText(m) != busyText || !strings.Contains(plainScreen(m), "loading") {
		t.Fatalf("bar %q\n%s", noteText(m), plainScreen(m))
	}
	rec.noRead, rec.reads = false, nil
	keys(m, "esc")
	refresh(m)
	if len(rec.reads) != 1 {
		t.Errorf("reads %v", rec.reads)
	}
}

// M3.10i B13, C16: a row that reads `retrying` after /refresh stops at every
// report but ReadReading.
func TestOpenToReadRetrying(t *testing.T) {
	for _, st := range []client.ReadState{client.ReadUpToDate, client.ReadFailed, client.ReadUnavailable} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, labView("hi"), readingEv("lab", client.ReadFailed))
		keys(m, "esc")
		refresh(m)
		p := m.panes[labRef]
		if p == nil || !p.retrying {
			t.Fatal("R after a failure marks no retry")
		}
		feed(m, readingEv("lab", client.ReadReading))
		if !p.retrying {
			t.Errorf("%v: reading ended it", st)
		}
		feed(m, readingEv("lab", st))
		if p.retrying {
			t.Errorf("%v: still retrying", st)
		}
	}
}

// M3.10i B12: in a joined room a retry on a message does nothing, as before.
func TestOpenToReadJoinedR(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	keys(m, "esc")
	if selText(m) == "" {
		t.Fatal("no message selected")
	}
	pressRetry(m)
	if len(rec.reads) != 0 || noteText(m) != "" {
		t.Errorf("reads %v, bar %q", rec.reads, noteText(m))
	}
}

// M3.10i B14, B15, C18, C19: the row has no number and the joined rows keep
// theirs; Ctrl+N and Ctrl+P go to its neighbors, the cursor stops on it, and
// digits skip it.
func TestOpenToReadRow(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	k := m.index(labRef)
	n := m.numberOf(k - 1)
	if m.order[k-1].ref.id != "random" || m.numberOf(k) != 0 || m.numberOf(k+1) != n+1 {
		t.Fatalf("row %d of %v: numbers %d, %d", k, m.order, n, m.numberOf(k+1))
	}
	row := m.roomRow(k, 30)
	if st := row[1].st; st != stOpenCur || row[len(row)-1].st != stCurrent {
		t.Errorf("row style %v: %+v", st, row)
	}
	before := m.order[k-1].ref
	keys(m, "ctrl+p")
	if m.cur != before || m.peek != nil {
		t.Errorf("ctrl+p: view %v", m.cur)
	}
	m, _, _ = readingShell(t, Options{}, 100, 30)
	after := m.order[m.index(labRef)+1].ref
	keys(m, "ctrl+n")
	if m.cur != after || m.peek != nil {
		t.Errorf("ctrl+n: view %v", m.cur)
	}
	// At an end of the order they wrap around.
	for _, key := range []string{"ctrl+n", "ctrl+p"} {
		m, _, _ = readingShell(t, Options{}, 100, 30)
		for _, row := range slices.Clone(m.order) {
			if row.ref.srv == 1 {
				feed(m, roomsLeave(1, row.ref.id))
			}
		}
		last := len(m.order) - 1
		if m.index(labRef) != last {
			t.Fatalf("the row is at %d of %v", m.index(labRef), m.order)
		}
		want := m.order[0].ref
		if key == "ctrl+p" {
			want = m.order[last-1].ref
		}
		if keys(m, key); m.cur != want || m.peek != nil {
			t.Errorf("%s from the last row: view %v, want %v", key, m.cur, want)
		}
	}
	m, _, _ = joinShell(Options{}, 100, 30)
	leaveAll(m)
	feed(m, roomsPut(1, client.Room{ID: "den", Title: "den"}))
	openFirstNotJoined(m)
	if m.index(labRef) != 0 || len(m.order) != 2 {
		t.Fatalf("order %v", m.order)
	}
	if keys(m, "ctrl+p"); m.cur != (roomRef{1, "den"}) {
		t.Errorf("ctrl+p from the first row: view %v", m.cur)
	}
	m, _, _ = readingShell(t, Options{}, 100, 30)
	keys(m, "esc", "left")
	if m.cursor != labRef {
		t.Fatalf("cursor %v", m.cursor)
	}
	keys(m, "enter")
	if m.cur != labRef || m.inRooms() || m.top() != modeSelection {
		t.Errorf("enter on the row: view %v, mode %v", m.cur, m.top())
	}
	m, _, _ = readingShell(t, Options{}, 100, 30)
	tapSideText(t, m, "#Lab")
	if m.cur != labRef || m.peek == nil {
		t.Errorf("tap on the row: view %v", m.cur)
	}
	// Under 60 columns the header names it, a thread with its room.
	m, _, _ = readingShell(t, Options{}, 44, 14)
	m.peek.room = newRoom(client.Room{ID: "lab", Title: "Lab", Parent: "general"})
	m.reorder()
	if head, _, _ := strings.Cut(plainScreen(m), "\n"); !strings.Contains(head, "Lab") || !strings.Contains(head, "general") {
		t.Errorf("header %q", head)
	}
	// Digits count the joined rows alone.
	m, _, _ = readingShell(t, Options{}, 100, 30)
	keys(m, "esc")
	nine := m.order[9].ref
	keys(m, "9")
	if m.cur != nine {
		t.Errorf("9 went to %v, want %v", m.cur, nine)
	}
}

// M3.10i B14, C18: a thread goes under its joined room, after that room's
// joined threads; any other row goes after its server's last joined row, or
// alone.
func TestOpenToReadRowPlace(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	feed(m, roomsPut(0, client.Room{ID: "kid", Title: "kid", Parent: "general"}))
	for _, tc := range []struct {
		parent string
		thread bool
		after  string
	}{{"general", true, "kid"}, {"gone", false, ""}, {"", false, ""}} {
		m.peek = &openRead{ref: labRef, room: newRoom(client.Room{ID: "lab", Title: "Lab", Parent: tc.parent})}
		m.reorder()
		k := m.index(labRef)
		after := tc.after
		if after == "" {
			after = "random" // server 0's last joined row
		}
		if m.order[k].thread != tc.thread || m.order[k-1].ref.id != after {
			t.Errorf("parent %q: order %v", tc.parent, m.order)
		}
		_, rooms, focus := m.sideRows(sidebarFull - 1)
		shape, at := m.sideShape(nil)
		if !slices.Equal(rooms, shape) || focus != at {
			t.Errorf("parent %q: shape %v %d, rows %v %d", tc.parent, shape, at, rooms, focus)
		}
	}
}

// M3.10i B14, C18: with no joined row left, it stands alone.
func TestOpenToReadRowAlone(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	leaveAll(m)
	if len(m.order) != 1 || m.order[0].ref != labRef || m.cur != labRef || m.numberOf(0) != 0 {
		t.Errorf("order %v, view %v", m.order, m.cur)
	}
}

// M3.10i B17, C21: it is no move destination and no `#` completion.
func TestOpenToReadNoDestination(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	for _, mt := range m.moveStops(roomRef{0, "general"}, nil) {
		if mt.row.ref == labRef {
			t.Errorf("a move destination: %+v", mt)
		}
	}
	keys(m, "#")
	_, rows, ok := m.compState()
	if !ok || len(rows) == 0 {
		t.Fatal("no # completion")
	}
	for _, r := range rows {
		if strings.Contains(r.name, "Lab") {
			t.Errorf("completion offers it: %+v", r)
		}
	}
}

// M3.10i B18, C22: bare /join joins the open room, its title or ID joins it
// too, a second /join while one waits queues nothing, and offline it waits.
func TestOpenToReadJoin(t *testing.T) {
	for _, line := range []string{"/join", "/join lab", "/join Lab", "/join #Lab"} {
		for _, offline := range []bool{false, true} {
			m, _, rec := readingShell(t, Options{}, 100, 30)
			if offline {
				feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
			}
			feed(m, listing(0)) // no longer known
			rec.asks = nil
			joinLineRun(m, line)
			if fmt.Sprint(rec.rooms) != "[{0 lab}]" || noteText(m) != "joining #Lab"+m.glyphs().ell || len(m.draft) != 0 || len(rec.asks) != 0 {
				t.Errorf("%q offline %v: joins %v, bar %q", line, offline, rec.rooms, noteText(m))
			}
			m.notice = nil
			joinLineRun(m, line)
			if len(rec.rooms) != 1 || noteText(m) != "joining #Lab"+m.glyphs().ell {
				t.Errorf("%q again: joins %v, bar %q", line, rec.rooms, noteText(m))
			}
		}
	}
}

// joinOrder is an order of the events of a join of the open room: whether
// the line shows after it, and the status bar's text.
type joinOrder struct {
	name string
	msgs []tea.Msg
	line bool
	bar  string
}

// open reports the row still the open one: no record of the joined room
// came.
func (o joinOrder) open() bool {
	return !slices.ContainsFunc(o.msgs, func(m tea.Msg) bool { _, ok := m.(roomEdit); return ok })
}

// M3.10i B19, B20, C23: the line goes at the join's answer or the row, and
// the view stays as it was.
func TestOpenToReadJoinOrders(t *testing.T) {
	row := roomsPut(0, client.Room{ID: "lab", Title: "Lab"})
	answer := joinEnd(401, "lab", nil)
	refused := joinEnd(401, "lab", &proto.Error{Code: proto.CodeDenied, Message: "no"})
	joined := []client.Room{{ID: "general", Title: "general"}, {ID: "ops", Title: "ops"}, {ID: "random", Title: "random"}}
	for _, tc := range []joinOrder{
		{"answer, row", []tea.Msg{answer, row}, false, ""},
		{"row, answer", []tea.Msg{row, answer}, false, ""},
		{"fails", []tea.Msg{refused}, true, ""},
		{"answer, no row", []tea.Msg{answer}, false, ""},
		{"answer, no row, relisted without it", []tea.Msg{answer, serverMsg{0, client.RoomsListed{}}}, true, ""},
		{"answer, no row, a reconnect whose list lacks it", []tea.Msg{answer,
			serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Connecting}},
			serverMsg{0, client.StateChanged{State: client.Listing}}, serverMsg{0, client.RoomsListed{Joined: joined}},
			serverMsg{0, client.StateChanged{State: client.Live}}}, true, ""},
	} {
		// The view scrolled up: in the input, and with a message selected.
		for _, sel := range []bool{false, true} {
			t.Run(fmt.Sprint(tc.name, ", selecting ", sel), func(t *testing.T) {
				m, _, _ := readingShell(t, Options{}, 100, 16)
				var recs []rec
				for i := range 20 {
					recs = append(recs, rec{id: at(4, 15, i), from: "bob", text: fmt.Sprint("line ", i)})
				}
				v := viewOf(recs...)
				v.RoomID = "lab"
				feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
				joinLineRun(m, "/join")
				keys(m, typed("next")...)
				if sel {
					keys(m, "esc")
					for range 14 {
						keys(m, "k")
					}
				} else {
					keys(m, "pgup")
				}
				topRow := func() string {
					c, top, _, _ := m.paneWindow(m.paneSize())
					return linePlain(c.rows[top].l)
				}
				was, selWas := topRow(), selText(m)
				if !m.pv.anchored || sel && selWas != "line 5" {
					t.Fatalf("view %+v, selected %q", m.pv, selWas)
				}
				for _, msg := range tc.msgs {
					feed(m, msg)
				}
				if got := strings.Contains(plainScreen(m), "not joined:"); got != tc.line {
					t.Errorf("line %v, want %v\n%s", got, tc.line, plainScreen(m))
				}
				if m.cur != labRef || string(m.draft) != "next" || noteText(m) != tc.bar {
					t.Errorf("view %v, draft %q, bar %q", m.cur, string(m.draft), noteText(m))
				}
				if got := topRow(); got != was || selText(m) != selWas {
					t.Errorf("scrolled from %q to %q, selected %q, was %q", was, got, selText(m), selWas)
				}
				var box []string
				if tc.name == "fails" {
					box = []string{"not joined: #Lab||Example Chat: no"}
				}
				if got := refusals(m); !slices.Equal(got, box) {
					t.Errorf("boxes %q, want %q", got, box)
				}
				k := m.index(labRef)
				if k < 0 || m.order[k].open != tc.open() || (m.numberOf(k) == 0) != tc.open() {
					t.Errorf("row %+v, want open %v", m.order, tc.open())
				}
			})
		}
	}
	t.Run("not listed yet", func(t *testing.T) {
		m, s, rec := readingShell(t, Options{}, 100, 30)
		joinLineRun(m, "/join")
		feed(m, answer)
		joinLineRun(m, "hello")
		// M3.10k1, B5: a message goes, and needs no second join.
		if got := noteText(m); got != "" || len(s.posts) != 1 || !s.posts[0].Join || s.posts[0].RoomID != "lab" {
			t.Errorf("bar %q, posts %+v", got, s.posts)
		}
		m.draft = nil
		joinLineRun(m, "/join")
		if got := noteText(m); got != "already in #Lab" || len(rec.rooms) != 1 {
			t.Errorf("bar %q", got)
		}
		keys(m, "ctrl+n", "ctrl+p")
		if m.peek == nil && m.cur != labRef {
			// It left the view, as any open room does; opened again it
			// still has no line.
			keys(m, "ctrl+k")
			for range len(m.order) {
				keys(m, "down")
			}
			keys(m, "enter")
		}
		if strings.Contains(plainScreen(m), "not joined:") {
			t.Errorf("line back:\n%s", plainScreen(m))
		}
	})
	t.Run("another room in view", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		joinLineRun(m, "/join")
		keys(m, "ctrl+n")
		feed(m, row, answer)
		if noteText(m) != "joined #Lab" || m.cur == labRef {
			t.Errorf("bar %q, view %v", noteText(m), m.cur)
		}
	})
	t.Run("left elsewhere", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		joinLineRun(m, "/join")
		feed(m, row, answer, roomsLeave(0, "lab"))
		if m.cur != m.order[0].ref {
			t.Errorf("view %v", m.cur)
		}
	})
}

// M3.10i B21, C24: help says what Enter in the switcher does; the
// box holds the words whole, framed or not, and the phone's cuts them as any
// long ones.
func TestOpenToReadHelp(t *testing.T) {
	for _, w := range []int{100, 72, 59} {
		m, _, _ := joinShell(Options{}, w, 80)
		keys(m, "f1")
		got := plainScreen(m)
		for _, want := range []string{"Go to a room, or read it "} {
			if !strings.Contains(got, want) {
				t.Errorf("%d: help lacks %q:\n%s", w, want, got)
			}
		}
	}
}

// M3.10i B14, B16: the sidebar and the narrow header, drawn.
func TestOpenToReadGolden(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		o     Options
		setup func(m *Shell)
	}{
		{"wide", 100, 14, Options{}, func(m *Shell) {
			feed(m, labView("deploy 42 is out"), readingEv("lab", client.ReadUpToDate))
		}},
		{"phone", 44, 14, Options{}, func(m *Shell) {
			feed(m, labView("deploy 42 is out"), readingEv("lab", client.ReadUpToDate))
		}},
		{"phonethread", 44, 10, Options{}, func(m *Shell) {
			m.peek.room = newRoom(client.Room{ID: "lab", Title: "Lab", Parent: "general"})
			m.reorder()
			feed(m, labView("deploy 42 is out"), readingEv("lab", client.ReadUpToDate))
		}},
		{"phoneunread", 44, 10, Options{}, func(m *Shell) {
			feed(m, labView("deploy 42 is out"), readingEv("lab", client.ReadUpToDate),
				serverMsg{0, client.Unread{RoomID: "ops", R: 10, Count: 5, Mentions: 2}})
		}},
		{"narrowascii", 42, 10, Options{ASCII: true}, func(*Shell) {}},
		{"nocolor", 100, 10, Options{NoColor: true}, func(*Shell) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := readingShell(t, tc.o, tc.w, tc.h)
			tc.setup(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// M3.10i B18, B20, C23: a room joined with the answer before its row, then
// left elsewhere, is open to read again as any other: the line, a post that
// joins (M3.10k1, after y at its question, M3.10k3) and /join say so.
func TestOpenToReadJoinedThenLeft(t *testing.T) {
	m, s, rec := readingShell(t, Options{}, 100, 30)
	joinLineRun(m, "/join")
	feed(m, joinEnd(401, "lab", nil), roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), roomsLeave(0, "lab"),
		listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}))
	openFirstNotJoined(m)
	if m.cur != labRef || !m.openLineShown() {
		t.Fatalf("view %v, line %v", m.cur, m.openLineShown())
	}
	joinSay(m, "hello")
	if got := noteText(m); got != "" || len(s.posts) != 1 || !s.posts[0].Join {
		t.Errorf("bar %q, posts %v", got, s.posts)
	}
	joinLineRun(m, "/join")
	if len(rec.rooms) != 2 || noteText(m) != "joining #Lab"+m.glyphs().ell {
		t.Errorf("joins %v, bar %q", rec.rooms, noteText(m))
	}
}

// M3.10i, the state table: a read's text goes when the connection is lost
// and when the room is joined; what /refresh says while not live stays
// through the steps of the reconnect.
func TestOpenToReadTextGoes(t *testing.T) {
	texts := map[string]func(m *Shell){
		"reading again": func(m *Shell) { keys(m, "esc"); refresh(m) },
		"failed":        func(m *Shell) { feed(m, readingEv("lab", client.ReadFailed)) },
		"wait": func(m *Shell) {
			feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.RetryIn = time.Minute }))
		},
		"not available": func(m *Shell) { feed(m, readingEv("lab", client.ReadUnavailable)) },
	}
	ends := map[string]tea.Msg{
		"connection lost": serverMsg{0, client.StateChanged{State: client.Backoff}},
		"joined":          roomsPut(0, client.Room{ID: "lab", Title: "Lab"}),
	}
	for name, say := range texts {
		for end, msg := range ends {
			m, _, _ := readingShell(t, Options{}, 100, 30)
			say(m)
			if noteText(m) == "" {
				t.Fatalf("%s: no text", name)
			}
			feed(m, msg)
			if got := noteText(m); got != "" {
				t.Errorf("%s, %s: bar %q", name, end, got)
			}
			// Another text is not the read's to take away.
			m, _, _ = readingShell(t, Options{}, 100, 30)
			say(m)
			m.say("mine", stPlain)
			feed(m, msg)
			if got := noteText(m); got != "mine" {
				t.Errorf("%s, %s: bar %q, want the other text", name, end, got)
			}
		}
	}
	m, _, _ := readingShell(t, Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "esc")
	refresh(m)
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	if got := noteText(m); got != "reads again once connected" {
		t.Errorf("while connecting: bar %q", got)
	}
}

// M3.10i B11 (S-M11): a server's message is cut as any other, one with
// nothing to show gives way to the reason, and /refresh is named.
func TestOpenToReadFailedWords(t *testing.T) {
	for _, tc := range []struct{ message, reason, want string }{
		{strings.Repeat("x", 600), "denied", strings.Repeat("x", serverTextMax-1) + "…"},
		{hostile.Bidi, "denied", "denied"},
		{"", strings.Repeat("y", 600), strings.Repeat("y", serverTextMax-1) + "…"},
	} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message, r.Reason = tc.message, tc.reason }))
		if got, want := noteText(m), "can't read #Lab: "+tc.want+" · /refresh tries again"; got != want {
			t.Errorf("bar %q, want %q", got, want)
		}
	}
}

// M3.10i B11, B23: what the client and the server say in a room with
// nothing loaded shows under the pane's own text, also when no read will
// come.
func TestOpenToReadNotesWhileEmpty(t *testing.T) {
	for _, w := range []int{100, 44} {
		m, _, _ := readingShell(t, Options{}, w, 30)
		feed(m, readingEv("lab", client.ReadUnavailable))
		joinLineRun(m, "/set return lf")
		feed(m, noticeMsg("lab", "~server", "closing at noon"))
		m.notice = nil // the bar says it too
		got := plainScreen(m)
		for _, want := range []string{"this server can't show rooms", "Return sends now", "closing at noon"} {
			if !strings.Contains(got, want) {
				t.Errorf("%d: no %q:\n%s", w, want, got)
			}
		}
		checkGrid(t, m, w, 30)
	}
	m, _, _ := readingShell(t, Options{}, 100, 30)
	feed(m, noticeMsg("lab", "~server", "closing at noon"))
	if got := plainScreen(m); !strings.Contains(got, "loading") || !strings.Contains(got, "closing at noon") {
		t.Errorf("first read:\n%s", got)
	}
}

// M3.10i B18: a link to another room of the server of the room open to read
// is asked about, as from a joined one (M3.10j2, B2).
func TestOpenToReadLinkHint(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	v := viewOf(rec{id: at(4, 15, 0), from: "bob", markdown: true, text: "see <apron:?room=nope>"})
	v.RoomID = "lab"
	feed(m, serverMsg{0, v}, readingEv("lab", client.ReadUpToDate))
	asked := takesAsks(m)
	keys(m, "esc", "o", "enter")
	if !slices.Equal(asked.rooms(), []roomRef{{0, "nope"}}) || !strings.Contains(lastRow(m), "asking about #nope…") {
		t.Errorf("asked %v, %q", asked.rooms(), lastRow(m))
	}
}

// M3.10i B12: /refresh reads the room there, and Enter on an unsent post
// retries it, so the post's hint names only what works on it.
func TestOpenToReadUnsentHint(t *testing.T) {
	m, s, rec := readingShell(t, Options{}, 100, 30)
	e := post(1, "hello", client.Queued)
	e.Post.RoomID = "lab"
	feed(m, outboxOf(denied(e)))
	if bar := lastRow(m); !strings.Contains(bar, "↑ retry or discard") {
		t.Errorf("bar %q", bar)
	}
	keys(m, "up")
	if bar := lastRow(m); !strings.Contains(bar, "Enter retry · d discard · e edit") {
		t.Errorf("selected: bar %q", bar)
	}
	// M3.10k1, B15: a retry joins first, and reads nothing.
	var joined []uint64
	m.retryJoin = func(_ int, key uint64, _ client.RetryFor) bool { joined = append(joined, key); return true }
	rec.reads = nil
	pressRetry(m)
	if !slices.Equal(joined, []uint64{1}) || len(rec.reads) != 0 || len(s.retries) != 0 {
		t.Errorf("Enter: joining retries %v, reads %v, retries %v", joined, rec.reads, s.retries)
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1}) || len(s.retries) != 0 {
		t.Errorf("d: discards %v, retries %v, bar %q", s.discards, s.retries, noteText(m))
	}
}

// M3.10i B2, C2: a second room opened straight from the first: with nothing
// typed the switcher still starts on the joined room before both, and the
// first open room is none of the recent ones.
func TestOpenToReadSecondRoom(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}, client.NotJoinedRoom{ID: "zed", Title: "Zed"}))
	goRoom := func(name string) {
		keys(m, append([]string{"ctrl+k"}, append(typed(name), "enter")...)...)
	}
	goRoom("random")
	from := roomRef{0, "random"}
	recent := slices.Clone(m.recent)
	if m.cur != from || m.order[0].ref == from {
		t.Fatalf("view %v, order %v", m.cur, m.order)
	}
	goRoom("lab")
	feed(m, readingEv("lab", client.ReadFailed))
	goRoom("zed")
	zed := roomRef{0, "zed"}
	if m.cur != zed || !m.reading() || m.index(labRef) >= 0 || m.panes[labRef] != nil || noteText(m) != "" {
		t.Fatalf("view %v, order %v, bar %q", m.cur, m.order, noteText(m))
	}
	if fmt.Sprint(rec.reads) != "[{0 lab} {0 zed}]" {
		t.Errorf("reads %v", rec.reads)
	}
	if want := append([]roomRef{from}, recent...); !slices.Equal(m.recent, want) {
		t.Errorf("recent %v, want %v", m.recent, want)
	}
	if keys(m, "ctrl+k", "enter"); m.cur != from {
		t.Errorf("Ctrl+K Enter went to %v, want %v", m.cur, from)
	}
}

// M3.10i, the title of the room open to read: the newest a list or `updated`
// gave it, in every place that names it, sanitized; a server that forgets the
// rooms not joined leaves the last one.
func TestOpenToReadRenamed(t *testing.T) {
	named := func(title string, private bool) serverMsg {
		return serverMsg{0, client.RoomsNamed{Rooms: []client.NamedRoom{{ID: "lab", Title: title, Private: private}}}}
	}
	places := func(t *testing.T, m *Shell, want, query string) {
		t.Helper()
		if row := linePlain(m.roomRow(m.index(labRef), 30)); !strings.Contains(row, want) {
			t.Errorf("sidebar row %q, want %q", row, want)
		}
		if got := m.apronRoom(labRef, &apronNames{}).String(); !strings.HasSuffix(got, want) {
			t.Errorf("the o view names it %q, want %q", got, want)
		}
		feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Reason = "no" }))
		if got := noteText(m); !strings.Contains(got, want+": no") {
			t.Errorf("bar %q, want %q", got, want)
		}
		feed(m, tea.WindowSizeMsg{Width: 44, Height: 30})
		if head, _, _ := strings.Cut(plainScreen(m), "\n"); !strings.Contains(head, want) {
			t.Errorf("header %q, want %q", head, want)
		}
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		keys(m, append([]string{"ctrl+k"}, typed(query)...)...)
		if rows := njItems(m); !slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "+") && strings.HasSuffix(r, want) }) {
			t.Errorf("the switcher finds no %q for %q: %q", want, query, rows)
		}
		keys(m, "esc")
	}
	t.Run("updated", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, named("Lab 43", false))
		places(t, m, "#Lab 43", "43")
		// The same list again takes no rename back.
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: 2}))
		places(t, m, "#Lab 43", "43")
		feed(m, named("Vault", true))
		places(t, m, "🔒 Vault", "vault")
	})
	t.Run("a new list", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab 43", Private: true}))
		places(t, m, "🔒 Lab 43", "43")
	})
	t.Run("before the open", func(t *testing.T) {
		m, _, _ := joinShell(Options{}, 100, 30)
		feed(m, named("Lab 43", false))
		openFirstNotJoined(m)
		places(t, m, "#Lab 43", "43")
	})
	t.Run("a thread", func(t *testing.T) {
		m, _, _ := thShell(t, 100, 30)
		keys(m, "ctrl+k")
		of := threadsOf(0, "general", njRoom("lab", "Kestrel", 3))
		feed(m, of)
		keys(m, append(typed("kestrel"), "enter")...)
		if m.cur != labRef || !m.reading() {
			t.Fatalf("view %v", m.cur)
		}
		feed(m, named("Kestrel 43", false))
		if row, _ := m.rowOfRef(labRef); !row.thread {
			t.Errorf("no more under its room: %+v", m.order)
		}
		places(t, m, "Kestrel 43", "43")
	})
	t.Run("its room", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, serverMsg{0, client.RoomsNamed{Teach: true, Rooms: []client.NamedRoom{{ID: "lab", Title: "Lab", Parent: "general"}}}})
		if row, _ := m.rowOfRef(labRef); !row.thread || m.cur != labRef {
			t.Errorf("view %v, order %+v", m.cur, m.order)
		}
	})
	t.Run("hostile", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, named(hostile.All+"NAME", false))
		checkGrid(t, m, 100, 30)
		if row := linePlain(m.roomRow(m.index(labRef), 30)); !strings.Contains(row, "NAME") {
			t.Errorf("row %q", row)
		}
		if s := screen(m); strings.ContainsAny(s, hostile.Bidi+"\a") || strings.Contains(s, "pwned\a") {
			t.Errorf("raw text on screen: %q", s)
		}
	})
	t.Run("forgotten", func(t *testing.T) {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		feed(m, named("Lab 43", false))
		srvFrame(m, 0, "Example Chat", "history")
		if row := linePlain(m.roomRow(m.index(labRef), 30)); m.servers[0].learned.rooms["lab"] != nil || !strings.Contains(row, "#Lab 43") {
			t.Errorf("row %q", row)
		}
	})
}

// M3.10i B7, B8: /status on a server that lacks status and has commands is a
// command there, as in a joined room; its echo is in the room.
func TestOpenToReadStatusCommand(t *testing.T) {
	m, s, _ := readingShell(t, Options{}, 100, 30)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command")
	joinLineRun(m, "/status away")
	if got := s.cmdTexts(); !slices.Equal(got, []string{"/status away"}) || s.cmds[0].RoomID != "lab" || len(m.draft) != 0 {
		t.Errorf("commands %q, bar %q", got, noteText(m))
	}
	// /mute there stays refused: it is a write of the room.
	joinLineRun(m, "/mute")
	if len(s.cmds) != 1 || noteText(m) != notJoinedText {
		t.Errorf("/mute: %d commands, bar %q", len(s.cmds), noteText(m))
	}
	// Without commands it runs here.
	m, s, _ = readingShell(t, Options{}, 100, 30)
	srvFrame(m, 0, "Example Chat", "rooms", "history")
	joinLineRun(m, "/status dnd")
	if len(s.cmds) != 0 || noteText(m) != "! Example Chat has no status." {
		t.Errorf("no commands: %d commands, bar %q", len(s.cmds), noteText(m))
	}
}

// M3.10i B19: the text of a /join of the open room, the first or a repeated
// one, goes at the answer or the row, whichever comes first; another text
// stays.
func TestOpenToReadJoiningTextGoes(t *testing.T) {
	row := roomsPut(0, client.Room{ID: "lab", Title: "Lab"})
	answer := joinEnd(401, "lab", nil)
	for name, msg := range map[string]tea.Msg{"answer": answer, "row": row} {
		for _, lines := range [][]string{{"/join"}, {"/join", "/join"}, {"/join", "/join Lab"}} {
			for _, paste := range []bool{false, true} {
				m, _, rec := readingShell(t, Options{}, 100, 30)
				for _, l := range lines {
					joinLineRun(m, l)
				}
				if paste { // it edits the draft, which ends the follow
					feed(m, tea.PasteMsg{Content: "next"})
				}
				if len(rec.rooms) != 1 || noteText(m) != "joining #Lab"+m.glyphs().ell {
					t.Fatalf("%q: joins %v, bar %q", lines, rec.rooms, noteText(m))
				}
				feed(m, msg)
				if got := noteText(m); got != "" {
					t.Errorf("%q, paste %v, %s: bar %q", lines, paste, name, got)
				}
			}
		}
		m, _, _ := readingShell(t, Options{}, 100, 30)
		joinLineRun(m, "/join")
		joinLineRun(m, "/join")
		m.say("mine", stPlain)
		if feed(m, msg); noteText(m) != "mine" {
			t.Errorf("%s: bar %q, want the other text", name, noteText(m))
		}
	}
	// It fails: the failure's text takes the place.
	m, _, _ := readingShell(t, Options{}, 100, 30)
	joinLineRun(m, "/join")
	joinLineRun(m, "/join")
	feed(m, joinEnd(401, "lab", &proto.Error{Code: proto.CodeDenied, Message: "no"}))
	if got := refusals(m); !slices.Equal(got, []string{"not joined: #Lab||Example Chat: no"}) || noteText(m) != "" {
		t.Errorf("fails: boxes %q, bar %q", got, noteText(m))
	}
}

// M3.10k1, B17, C16: in the open room as in a joined one, a line apron-tui
// runs ends the reply, and /help sent to the server carries it; this
// changes M3.10i's B10.
func TestOpenToReadReplyKeptByLines(t *testing.T) {
	id := store.LogID(at(4, 15, 0))
	for _, line := range []string{"/help", "/nick Ada", "/read all", "/set return cr", "/create vault", "/join den", "/join"} {
		t.Run(line, func(t *testing.T) {
			m, s, _ := readingShell(t, Options{}, 100, 30)
			feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}, client.NotJoinedRoom{ID: "den", Title: "Den"}))
			m.sendName = func(int, string) (uint64, error) { return 9, nil }
			m.createRoom = func(int, client.NewRoom) (uint64, error) { return 10, nil }
			m.markHook = func(int, client.MarkAsk) bool { return true }
			m.reply = &replyDraft{id: id}
			joinLineRun(m, line)
			if len(m.draft) != 0 || m.reply != nil {
				t.Fatalf("draft %q, reply %v, bar %q", string(m.draft), m.reply, noteText(m))
			}
			for _, c := range s.cmds {
				if c.ReplyTo != id.String() {
					t.Errorf("the command replies to %q", c.ReplyTo)
				}
			}
			if line != "/help" {
				return
			}
			if len(s.cmds) != 1 || s.cmds[0].ReplyTo != id.String() {
				t.Fatalf("cmds %+v", s.cmds)
			}
			// Refused, the line comes back with its reply, as in a joined
			// room.
			feed(m, cmdEnd(m, s, &proto.Error{Code: proto.CodeDenied, Message: "no"}))
			if string(m.draft) != "/help" || m.reply == nil || m.reply.id != id {
				t.Errorf("refused: draft %q, reply %v", string(m.draft), m.reply)
			}
		})
	}
	// /join of a name that waits for the listing, typed there and ended
	// with another room in view.
	m, _, rec := readingShell(t, Options{}, 100, 30)
	m.reply = &replyDraft{id: id}
	joinLineRun(m, "/join den")
	askBegins(m)
	keys(m, "ctrl+n")
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab"}, client.NotJoinedRoom{ID: "den", Title: "Den"}))
	if d := m.drafts[labRef]; len(rec.rooms) != 1 || len(d.text.draft) != 0 || d.reply != nil {
		t.Errorf("joins %v, parked %+v", rec.rooms, d)
	}
	// /add-server, whose sign-in ends later, here or with another room in
	// view.
	for _, away := range []bool{false, true} {
		m, _, _ := readingShell(t, Options{}, 100, 30)
		m.reply = &replyDraft{id: id}
		m.draft = []rune("/add-server chat.example")
		if away {
			keys(m, "ctrl+n")
		}
		m.addDone(&addLine{at: labRef, text: "/add-server chat.example"}, -1, SignInOutcome{})
		if away {
			keys(m, "ctrl+p")
			openFirstNotJoined(m)
		}
		if m.cur != labRef || len(m.draft) != 0 || m.reply != nil {
			t.Errorf("/add-server, away %v: view %v, draft %q, reply %v", away, m.cur, string(m.draft), m.reply)
		}
	}
}

// cmdEnd is the end of the last command sent to server 0.
func cmdEnd(m *Shell, s *outbox, err *proto.Error) serverMsg {
	key := uint64(0)
	for k := range m.servers[0].cmds {
		key = max(key, k)
	}
	return serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: key, Command: s.cmds[len(s.cmds)-1], Err: err}}}}
}

// M3.10i B8, B9 of M3.1b2: a command sent from the open room that ends once
// another room is in view is said in the status bar, and puts nothing into
// a room it was not typed in.
func TestOpenToReadHelpAfterSwitch(t *testing.T) {
	first := roomRef{0, "dm"}
	for _, err := range []*proto.Error{nil, {Code: proto.CodeDenied, Message: "no"}} {
		m, s, _ := readingShell(t, Options{}, 100, 30)
		if m.order[0].ref != first {
			t.Fatalf("order %v", m.order)
		}
		joinLineRun(m, "/help")
		keys(m, "esc", "1", "i")
		feed(m, cmdEnd(m, s, err))
		want := "› /help"
		if err != nil {
			want += " — no"
		}
		if p := m.panes[first]; m.cur != first || len(m.draft) != 0 || p != nil && len(p.echoes)+len(p.notices) != 0 || noteText(m) != want {
			t.Errorf("err %v: view %v, draft %q, bar %q\n%s", err, m.cur, string(m.draft), noteText(m), plainScreen(m))
		}

		// Still in view, open again, or joined meanwhile: in its room.
		for name, act := range map[string]func(m *Shell){
			"in view": func(*Shell) {},
			"open again": func(m *Shell) {
				keys(m, "ctrl+n")
				openFirstNotJoined(m)
			},
			"joined": func(m *Shell) {
				feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
				keys(m, "ctrl+n")
			},
		} {
			m, s, _ := readingShell(t, Options{}, 100, 30)
			joinLineRun(m, "/help")
			act(m)
			feed(m, cmdEnd(m, s, err))
			if p := m.panes[labRef]; p == nil || len(p.echoes) != 1 {
				t.Errorf("%s, err %v: no echo in its room, bar %q", name, err, noteText(m))
			}
		}
	}
}

// refresh types /refresh and Enter: the way to read a room open to read
// again from any row, or none (M4.1e3, B13).
func refresh(m *Shell) tea.Cmd {
	m.ranAt = time.Time{} // as time passing: Enter runs a command again
	keys(m, typed("/refresh")...)
	return keys(m, "enter")
}
