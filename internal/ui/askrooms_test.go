package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Asking about a `#room_id` no list has named (slice M3.10e,
// docs/briefs/M3.10e.md). The sidebar of outShell has #general (in view),
// #ops with its threads o1 and o2, and more, on chat.example (Example
// Chat); home.example is the second server.

// handed records what the sessions are handed.
type handed struct {
	calls []string    // "server:ids"
	last  [2][]string // by server
}

func askShell(o Options, w, h int, recs ...rec) (*Shell, *handed) {
	m, _ := outShell(o, w, h)
	got := &handed{}
	m.askRooms = func(i int, ids []string) {
		got.calls = append(got.calls, fmt.Sprint(i, ":", strings.Join(ids, " ")))
		got.last[i] = ids
	}
	feed(m, replyView(m, recs...))
	m.View()
	return m, got
}

func (h *handed) wants(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(h.last[0], want) {
		t.Errorf("handed %q, want %q", h.last[0], want)
	}
}

// answered is the event of an ask's answer.
func answeredRoom(id, title, parent string) serverMsg {
	return serverMsg{0, client.RoomsNamed{Teach: true, Rooms: []client.NamedRoom{{ID: id, Title: title, Parent: parent}}}}
}

// renamed is the event of a room_update's updated.
func renamedRoom(id, title, parent string) serverMsg {
	return serverMsg{0, client.RoomsNamed{Rooms: []client.NamedRoom{{ID: id, Title: title, Parent: parent}}}}
}

func said(at int64, text string) rec {
	return rec{id: at, from: "bob", name: "Bob", text: text, markdown: true}
}

// C1 (B1, B5): a message and a notice on screen with an unknown ID ask
// about it with no key pressed, a plain number too; after the answer the
// title is drawn.
func TestAskRoomsOnScreen(t *testing.T) {
	m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #r9 and #4207"))
	got.wants(t, "r9", "4207")
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("gone to #t9")}}}})
	got.wants(t, "r9", "4207", "t9")
	feed(m, answeredRoom("r9", "Releases", ""), answeredRoom("4207", "Seven", ""), answeredRoom("t9", "Plans", "ops"))
	shows(t, m, "see #r9 (Releases) and #4207 (Seven)", "gone to #t9 (Plans)")
	got.wants(t)
}

// C2 (B1).
func TestAskRoomsNotAsked(t *testing.T) {
	t.Run("not asked", func(t *testing.T) {
		for name, text := range map[string]string{
			"a known room":   "#r9",
			"a sidebar room": "#general #ops",
			"in code":        "`#c1`\n\n```\n#c2\n```",
			"in a URL":       "https://a.example/#u1",
		} {
			m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "x"))
			feed(m, roomsListed(0, nj("r9", "Releases")))
			feed(m, replyView(m, said(at(4, 14, 31), text)))
			if len(got.calls) != 0 {
				t.Errorf("%s: handed %q", name, got.calls)
			}
		}
		// The reply quote, the input, an outbox row (unsent, then sent with
		// its message not back), a command's row and the client's own notice.
		m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "yes"))
		quote := said(at(4, 14, 31), "yes")
		quote.extra = map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(4, 14, 30)),
			"log_id": fmt.Sprint(at(4, 14, 30)), "room_id": "g",
			"from": map[string]any{"user_id": "bob"}, "body": map[string]any{"text": "see #q1"}}}
		feed(m, replyView(m, quote))
		keys(m, typed("see #in1")...)
		shows(t, m, "see #in1")
		keys(m, "enter")
		feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{
			{Key: 1, State: client.Sending, Post: client.Post{RoomID: "general", Text: "sent #s1"}},
			{Key: 2, Method: proto.MethodCommand, Command: client.Command{RoomID: "general", Text: "/x #c1"}},
		}}})
		feed(m, serverMsg{0, client.Warning{Text: "own words #w1"}})
		m.View()
		shows(t, m, "sent #s1", "/x #c1")
		feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{
			{Key: 1, Post: client.Post{RoomID: "general", Text: "sent #s1"}, MessageID: fmt.Sprint(at(4, 14, 32))}}}})
		m.View()
		if p := m.panes[m.cur]; len(p.sent) != 1 {
			t.Fatalf("%d sent rows", len(p.sent))
		}
		shows(t, m, "sent #s1")
		if len(got.calls) != 0 {
			t.Errorf("handed %q:\n%s", got.calls, plainScreen(m))
		}
	})
	t.Run("out of view, folded, under a popup, too small", func(t *testing.T) {
		recs := []rec{said(at(4, 14, 1), "first #old")}
		for i := range 10 {
			recs = append(recs, said(at(4, 14, 2+i), "filler"))
		}
		recs = append(recs, said(at(4, 14, 30), strings.Repeat("x\n", 30)+"end #hidden"), said(at(4, 14, 31), "#now"))
		m, got := askShell(Options{}, 100, 20, recs...)
		got.wants(t, "hidden", "now") // #old is above the view; #hidden is folded
		keys(m, "esc", "?")
		m.View()
		got.wants(t, "hidden", "now")
		keys(m, "esc")
		feed(m, tea.WindowSizeMsg{Width: 10, Height: 3})
		m.View()
		got.wants(t)
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 20})
		got.wants(t, "hidden", "now")
	})
	t.Run("below the view", func(t *testing.T) {
		recs := []rec{said(at(4, 14, 1), "#first")}
		for i := range 30 {
			recs = append(recs, said(at(4, 14, 2+i), "filler"))
		}
		recs = append(recs, said(at(4, 14, 40), "#last"))
		m, got := askShell(Options{}, 100, 20, recs...)
		got.wants(t, "last")
		keys(m, "esc", "up", "g")
		m.View()
		got.wants(t, "first")
	})
}

// C3 (B2): the first 8 different IDs of a message's text, those known among
// them; an ID over 256 bytes is not asked about.
func TestAskRoomsPerMessage(t *testing.T) {
	text := "#1 #2 #3 #4 #5 #6 #7 #8 #9 #10"
	m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), text))
	got.wants(t, strings.Fields("1 2 3 4 5 6 7 8")...)
	for _, id := range strings.Fields("1 2 3 4 5 6 7 8") {
		feed(m, answeredRoom(id, "T"+id, ""))
	}
	got.wants(t)
	m, got = askShell(Options{}, 100, 30, said(at(4, 14, 30), "x"))
	feed(m, roomsListed(0, nj("2", "Two"), nj("3", "Three")))
	feed(m, replyView(m, said(at(4, 14, 31), text)))
	got.wants(t, strings.Fields("1 4 5 6 7 8")...)
	long := strings.Repeat("a", client.MaxAskID)
	_, got = askShell(Options{}, 100, 30, said(at(4, 14, 30), "#"+long+"b #"+long))
	got.wants(t, long)
}

// C5 (B3): what is on screen is handed whole, the topmost first.
func TestAskRoomsScrolled(t *testing.T) {
	recs := []rec{said(at(4, 14, 1), "#a1 #a2")}
	for i := range 30 {
		recs = append(recs, said(at(4, 14, 2+i), "filler"))
	}
	recs = append(recs, said(at(4, 14, 40), "#z1"), said(at(4, 14, 41), "#z2"))
	m, got := askShell(Options{}, 100, 20, recs...)
	got.wants(t, "z1", "z2")
	keys(m, "esc", "up", "g")
	m.View()
	got.wants(t, "a1", "a2")
	// Another server's room in view: the first gets none.
	keys(m, "esc")
	r, _ := m.firstRoom(1)
	m.goTo(roomRef{1, r.id})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 20})
	got.wants(t)
}

// C12 (B10): a thread known from an ask alone is listed by `o`, and /join
// takes its ID with no list asked for.
func TestAskRoomsLearned(t *testing.T) {
	m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "#t9"))
	feed(m, answeredRoom("t9", "Plans", "ops"))
	keys(m, "up", "o")
	m.View()
	shows(t, m, "#t9 · #ops › Plans in Example Chat, not joined")
	keys(m, "q", "esc")
	rec := &joinRec{}
	m.joinRoom = func(i int, room string) (uint64, error) {
		rec.rooms = append(rec.rooms, roomRef{i, room})
		return 401, nil
	}
	m.askNotJoined = func(i int) bool { rec.asks = append(rec.asks, i); return true }
	joinLineRun(m, "/join t9")
	if !slices.Equal(rec.rooms, []roomRef{{0, "t9"}}) || len(rec.asks) != 0 {
		t.Errorf("joins %v, asks %v", rec.rooms, rec.asks)
	}
	got.wants(t)
}

// C13 (B11): a room left is as written; it is handed over again, and the
// session asks about it only when it was not yet asked on the connection.
func TestAskRoomsLeft(t *testing.T) {
	m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "#r9"))
	got.wants(t, "r9")
	with := m.servers[0].roomList()
	without := with
	with.Rooms = append(slices.Clone(with.Rooms), client.RoomRow{Room: client.Room{ID: "r9", Title: "Sidebar"}})
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: with.Rooms}})
	got.wants(t)
	feed(m, serverMsg{0, without})
	if p := plainScreen(m); strings.Contains(p, "#r9 (") {
		t.Errorf("left:\n%s", p)
	}
	got.wants(t, "r9")
}

// C14 (B12).
func TestRenamedThreadTitle(t *testing.T) {
	for name, learn := range map[string][]serverMsg{
		"from a list":      {threadsListed("ops", nj("t9", "Plans"))},
		"from an old list": {threadsListed("ops", nj("t9", "Plans")), threadsListed("general", nj("g1", "x"))},
		"from an ask":      {answeredRoom("t9", "Plans", "ops")},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #t9 and #u9"))
			for _, msg := range learn {
				feed(m, msg)
			}
			shows(t, m, "see #t9 (Plans) and #u9")
			feed(m, renamedRoom("t9", "Renamed", ""), renamedRoom("u9", "Not known", "ops"))
			shows(t, m, "see #t9 (Renamed) and #u9")
			if strings.Contains(plainScreen(m), "Not known") {
				t.Errorf("learned from updated:\n%s", plainScreen(m))
			}
			keys(m, "up", "o")
			m.View()
			shows(t, m, "#ops › Renamed") // the room kept without one named
			keys(m, "q", "esc")
			feed(m, renamedRoom("t9", "", ""))
			shows(t, m, "see #t9 and #u9")
		})
	}
}

// C15 (B13): the latest to arrive counts.
func TestN197_AskOrders(t *testing.T) {
	list := threadsListed("ops", nj("t9", "Listed"))
	again := serverMsg{0, client.RoomThreads{Parent: "ops", Answered: true, List: client.NotJoined{Rooms: []client.NotJoinedRoom{nj("t9", "Listed")}}}}
	waiting := serverMsg{0, client.RoomThreads{Parent: "ops", List: client.NotJoined{Waiting: true, Rooms: []client.NotJoinedRoom{nj("t9", "Listed")}}}}
	for _, tc := range []struct {
		name string
		msgs []serverMsg
		want string
	}{
		{"updated, then the answer", []serverMsg{renamedRoom("t9", "Updated", ""), answeredRoom("t9", "Answer", "ops")}, "Answer"},
		{"the answer, then updated", []serverMsg{answeredRoom("t9", "Answer", "ops"), renamedRoom("t9", "Updated", "")}, "Updated"},
		{"updated while not known, then the answer", []serverMsg{renamedRoom("t9", "Updated", "ops"), answeredRoom("t9", "Answer", "ops")}, "Answer"},
		// B13, spec 2.3: for an answer with an older log_id than updated's,
		// the session tells the title of updated (client,
		// TestN197_AskAnswerOlder), known before the answer or not.
		{"updated, then an older answer", []serverMsg{list, renamedRoom("t9", "Updated", ""), answeredRoom("t9", "Updated", "ops")}, "Updated"},
		{"updated while not known, then an older answer", []serverMsg{renamedRoom("t9", "Updated", "ops"), answeredRoom("t9", "Updated", "ops")}, "Updated"},
		{"updated, then the list sent again", []serverMsg{list, renamedRoom("t9", "Updated", ""), again}, "Updated"},
		{"updated, then a new answer to the list", []serverMsg{list, renamedRoom("t9", "Updated", ""), waiting, again}, "Listed"},
		{"the same updated twice", []serverMsg{list, renamedRoom("t9", "Updated", ""), renamedRoom("t9", "Updated", "")}, "Updated"},
		{"listed, then an ask's answer on its way", []serverMsg{list, answeredRoom("t9", "Answer", "ops"), again}, "Answer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #t9"))
			for _, msg := range tc.msgs {
				feed(m, msg)
			}
			shows(t, m, "see #t9 ("+tc.want+")")
		})
	}
	// The same updated twice draws nothing again.
	m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #t9"))
	feed(m, list, renamedRoom("t9", "Updated", ""))
	gen := m.servers[0].titleGen
	feed(m, renamedRoom("t9", "Updated", ""))
	if m.servers[0].titleGen != gen {
		t.Error("drawn again")
	}
}

// C16 (B14): after a rename the Ctrl+K rows and /join with a title go by
// the last list, and after a new list both have the new title.
func TestRenameListRows(t *testing.T) {
	m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #r9"))
	rec := &joinRec{}
	m.joinRoom = func(i int, room string) (uint64, error) {
		rec.rooms = append(rec.rooms, roomRef{i, room})
		return uint64(400 + len(rec.rooms)), nil
	}
	m.askNotJoined = func(i int) bool { return true }
	m.askThreads = func(int, string) bool { return true }
	feed(m, roomsListed(0, nj("r9", "Old")))
	feed(m, renamedRoom("r9", "New", ""))
	shows(t, m, "see #r9 (New)")
	// Only a row writes a title with its #: the query and the pane don't.
	keys(m, "ctrl+k")
	keys(m, typed("Old")...)
	m.View()
	shows(t, m, "#Old")
	if strings.Contains(plainScreen(m), "#New") {
		t.Errorf("a row took the rename:\n%s", plainScreen(m))
	}
	keys(m, "esc")
	joinLineRun(m, "/join Old")
	if !slices.Equal(rec.rooms, []roomRef{{0, "r9"}}) {
		t.Errorf("joins %v", rec.rooms)
	}
	feed(m, roomsListed(0, nj("r9", "New")))
	keys(m, "ctrl+k")
	keys(m, typed("New")...)
	m.View()
	shows(t, m, "#New")
	keys(m, "esc", "ctrl+k")
	keys(m, typed("Old")...)
	m.View()
	if strings.Contains(plainScreen(m), "#Old") {
		t.Errorf("the old title stays:\n%s", plainScreen(m))
	}
	keys(m, "esc")
	joinLineRun(m, "/join New")
	if len(rec.rooms) != 2 {
		t.Errorf("joins %v", rec.rooms)
	}
}

// C17 (B2, B5): asked rooms count among the 500 of earlier lists; an ID
// pushed out is handed again, and the session does not ask it twice.
func TestAskedRoomsLimit(t *testing.T) {
	m, got := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #a0"))
	feed(m, roomsListed(0, nj("list", "In place")))
	for i := range 600 {
		feed(m, answeredRoom(fmt.Sprint("a", i), "T", ""))
	}
	l := &m.servers[0].learned
	if len(l.earlier) != maxEarlierRooms || len(l.rooms) != maxEarlierRooms+1 || l.rooms["list"] == nil {
		t.Errorf("%d earlier, %d rooms", len(l.earlier), len(l.rooms))
	}
	got.wants(t, "a0")
	// The latest answer counts as the latest of them.
	feed(m, answeredRoom("a100", "T", ""), answeredRoom("b", "T", ""))
	if l.rooms["a100"] == nil || l.rooms["a101"] != nil {
		t.Error("an answer again does not move its room to the end")
	}
	// A room a list in place names is not counted.
	feed(m, answeredRoom("list", "Again", ""))
	if slices.Contains(l.earlier, "list") {
		t.Error("a room of a list in place is among the earlier")
	}
}

// The bound of a learned thread's room (docs/DESIGN.md §4.6; found by the
// second code review): an ID past maxLearnedID is taken as none, from an
// ask's answer and from updated, and a known thread keeps the room it has.
func TestLearnedParentLimit(t *testing.T) {
	m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #t9"))
	most := strings.Repeat("p", maxLearnedID)
	long := most + "p"
	l := &m.servers[0].learned
	for _, tc := range []struct {
		name string
		msg  serverMsg
		want string
	}{
		{"an answer past the bound", answeredRoom("t9", "One", long), ""},
		{"updated past the bound", renamedRoom("t9", "Two", long), ""},
		{"an answer at the bound", answeredRoom("t9", "Three", most), most},
		{"an answer past it, with a room held", answeredRoom("t9", "Four", long), most},
		{"updated past it, with a room held", renamedRoom("t9", "Five", long), most},
	} {
		feed(m, tc.msg)
		if e := l.rooms["t9"]; e == nil || e.parent != tc.want || e.title != tc.msg.ev.(client.RoomsNamed).Rooms[0].Title {
			t.Errorf("%s: %.40v", tc.name, e)
		}
	}
}

// C18 (B1, B2): an update that changes nothing on screen hands nothing over
// and scans no text again, and at most 8 IDs come from each message.
func TestAskRoomsWork(t *testing.T) {
	var recs []rec
	for i := range 5 {
		var b strings.Builder
		for k := range 50 {
			fmt.Fprintf(&b, "#m%d_%d ", i, k)
		}
		recs = append(recs, said(at(4, 14, 1+i), b.String()))
	}
	m, got := askShell(Options{}, 100, 60, recs...)
	if n := len(got.last[0]); n != 5*8 {
		t.Errorf("handed %d IDs", n)
	}
	calls, scans := len(got.calls), m.askScans
	for range 20 {
		feed(m, serverMsg{0, client.Typing{}})
		keys(m, "a")
		keys(m, "backspace")
		m.View()
	}
	if len(got.calls) != calls || m.askScans != scans {
		t.Errorf("%d more calls, %d more looks", len(got.calls)-calls, m.askScans-scans)
	}
}

// C19 (S-M11; B5, B6, B12): hostile titles from an ask and from updated, and
// a hostile error message.
func TestAskRoomsHostile(t *testing.T) {
	for name, msgs := range map[string]func(title string) []serverMsg{
		"an answer": func(s string) []serverMsg { return []serverMsg{answeredRoom("t9", s, "ops")} },
		"updated": func(s string) []serverMsg {
			return []serverMsg{answeredRoom("t9", "Plans", "ops"), renamedRoom("t9", s, "")}
		},
		"an error": func(s string) []serverMsg {
			return []serverMsg{answeredRoom("t9", "Plans", "ops"), {0, client.Notice{Text: s}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(title string) (*Shell, string) {
				m, _ := askShell(Options{}, 100, 30, said(at(4, 14, 30), "see #t9 MARKER"))
				for _, msg := range msgs(title) {
					feed(m, msg)
				}
				shows(t, m, "MARKER")
				pane := screen(m)
				keys(m, "up", "o")
				m.View()
				return m, pane + screen(m)
			}
			_, plain := run("x")
			_, hot := run(hostile.All)
			hostile.Check(t, name, hot, hostile.Styles(plain))
		})
	}
}
