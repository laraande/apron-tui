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

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Copy a link with `c` in the sidebar cursor and the message menu's row
// (A.4; slice M3.10b, docs/briefs/M3.10b.md; M4.1e3).

const linkBase = "https://link.apron.chat/#server=wss://chat.example/"

func toMessage(id int64) string {
	return fmt.Sprintf("%s&room=general&message=%d", linkBase, id)
}

// linkPick copies a link as the user does: `c` in the sidebar cursor, else
// the message menu's row.
func linkPick(t *testing.T, m *Shell) tea.Cmd {
	t.Helper()
	if m.top() != modeSelection {
		return keys(m, "c")
	}
	m.menuEnter = time.Time{} // as time passing: Enter opens a menu again
	keys(m, "enter")
	cmd := choose(t, m, "Copy link to message")
	m.menuEnter = time.Time{}
	return cmd
}

// linkRefused runs the copy of a link where the menu has no row for it, so
// that its refusal is still pinned.
func linkRefused(m *Shell) tea.Cmd {
	m.notice = nil
	cmd, _ := m.do(actCopyLink, "", tea.KeyPressMsg{})
	return cmd
}

func links1(t *testing.T, m *Shell, note string) string {
	t.Helper()
	got, ok := payloadOf(t, linkPick(t, m))
	if !ok {
		t.Fatalf("nothing copied, note %q:\n%s", noteText(m), plainScreen(m))
	}
	if noteText(m) != note {
		t.Errorf("note %q, want %q", noteText(m), note)
	}
	return got
}

// noLink fails unless a copy of the link writes nothing and says note.
func noLink(t *testing.T, m *Shell, note string) {
	t.Helper()
	silent(t, linkRefused(m))
	if noteText(m) != note {
		t.Errorf("note %q, want %q", noteText(m), note)
	}
}

// C1 (B1, B5): a message, one in a thread, a system identity's and a
// deleted one.
func TestCopyLinkMessage(t *testing.T) {
	sys := rec{id: at(4, 14, 30), from: "~bridge", text: "joined"}
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for name, r := range map[string]rec{"message": bobRec, "system": sys, "deleted": gone} {
		t.Run(name, func(t *testing.T) {
			m, _ := copyShell(Options{}, 100, 30, adaRec, r)
			keys(m, "up")
			if got := links1(t, m, "copied a link to this message"); got != toMessage(r.id) {
				t.Errorf("link %q", got)
			}
			if m.top() != modeSelection {
				t.Errorf("mode %v", m.top())
			}
		})
	}
	m, _ := outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "general", Title: "General"}},
		{Room: client.Room{ID: "t1", Title: "Plans", Parent: "general"}},
	}}})
	m.goTo(roomRef{0, "t1"})
	v := viewOf(adaRec)
	v.RoomID = "t1"
	feed(m, serverMsg{0, v})
	keys(m, "up")
	want := fmt.Sprintf("%s&room=t1&message=%d", linkBase, adaRec.id)
	if got := links1(t, m, "copied a link to this message"); got != want {
		t.Errorf("thread: %q, want %q", got, want)
	}
}

// C2 (B2): each other row.
func TestCopyLinkOtherRows(t *testing.T) {
	msg := func(e client.OutboxEntry) func(m *Shell) {
		return func(m *Shell) {
			feed(m, outboxOf(e))
			keys(m, "up", "k")
			if o := m.selOut(); o == nil || !o.under {
				t.Fatalf("no row under the message selected:\n%s", plainScreen(m))
			}
		}
	}
	react := client.OutboxEntry{Key: 1, Method: proto.MethodReactions, State: client.Queued,
		React: &client.ReactInfo{Message: proto.LogID(adaRec.id), Adds: []string{"👍"}, Room: "general"}}
	move := client.OutboxEntry{Key: 1, Method: proto.MethodMessage, State: client.Queued,
		Save: &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), From: "general"}}
	for name, sel := range map[string]func(m *Shell){
		"edit": msg(saveOf(1, "new", client.Queued)), "delete": msg(delOf(1, client.Queued)),
		"move": msg(move), "reaction": msg(react),
		"failed edit": msg(failed(saveOf(1, "new", client.Queued), client.Rejected)),
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := editShell(Options{}, 100, 30)
			sel(m)
			if name == "failed edit" {
				keys(m, "k") // Enter tries it again: from the message (M4.1e3, B13)
			}
			if got := links1(t, m, "copied a link to this message"); got != toMessage(adaRec.id) {
				t.Errorf("link %q", got)
			}
		})
	}
	for name, sel := range copyOwnRows("words") {
		t.Run(name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			sel(m)
			if name == "sent" {
				if got := links1(t, m, "copied a link to this message"); got != toMessage(9999999999999) {
					t.Errorf("link %q", got)
				}
				return
			}
			noLink(t, m, "not sent yet: no link")
			if m.notice.st != stWarn {
				t.Error("not in the warning color")
			}
		})
	}
	m, _ := outShell(Options{}, 100, 30)
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, State: client.Queued,
		Command: client.Command{RoomID: "general", Text: "/kick @bob"}}
	feed(m, outboxOf(e))
	keys(m, "up")
	noLink(t, m, "a command has no link")
	keys(m, "esc")
	feed(m, outboxOf(), doneMsg(done(e, nil)))
	keys(m, "up")
	if it := m.selItem(); it == nil || it.echo == nil {
		t.Fatal("no echo selected")
	}
	noLink(t, m, "a command has no link")

	m, _ = copyShell(Options{}, 100, 30, adaRec)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up")
	noLink(t, m, "a notice has no link")
	m.addOwn(m.cur, "history unavailable: gone", true, true)
	keys(m, "esc", "up")
	noLink(t, m, "a notice has no link")
	if m.notice.st != stWarn {
		t.Error("not in the warning color")
	}
}

// A row of yours about a message whose room has left the sidebar shows at
// the bottom of the server's first room, or of its placeholder pane with no
// room left (postRoom): the link still names the message's own room (A.4: a
// message_id "in that room"). Where the pane in view holds the message, the
// row is under it, and the link names that pane's room.
func TestCopyLinkRowOfAGoneRoom(t *testing.T) {
	const id = 9999999999999
	general := []client.RoomRow{{Room: client.Room{ID: "general", Title: "General"}}}
	for name, e := range map[string]client.OutboxEntry{
		"edit":     {Method: proto.MethodMessage, Save: &client.SaveInfo{Kind: client.SaveEdit, Text: "new"}},
		"move":     {Method: proto.MethodMessage, Save: &client.SaveInfo{Kind: client.SaveMove}},
		"delete":   {Method: proto.MethodMessage, Save: &client.SaveInfo{Kind: client.SaveDelete}},
		"reaction": {Method: proto.MethodReactions, React: &client.ReactInfo{Adds: []string{"👍"}}},
	} {
		about := func(id int64) client.OutboxEntry {
			o := e
			o.Key, o.State = 1, client.Queued
			if e.Save != nil {
				sv := *e.Save
				sv.Message, sv.From = proto.LogID(id), "gone"
				o.Save = &sv
			} else {
				r := *e.React
				r.Message, r.Room = proto.LogID(id), "gone"
				o.React = &r
			}
			return o
		}
		for _, tc := range []struct {
			pane  string
			rooms []client.RoomRow
			id    int64
			under bool
			room  string
		}{
			{"first room", general, id, false, "gone"},
			{"no room", nil, id, false, "gone"},
			{"under its message", general, adaRec.id, true, "general"},
		} {
			t.Run(name+"/"+tc.pane, func(t *testing.T) {
				m, _ := copyShell(Options{}, 100, 30, adaRec)
				feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: tc.rooms}}, outboxOf(about(tc.id)))
				if tc.rooms == nil {
					feed(m, serverMsg{1, client.RoomList{Listed: true}}) // nor on the other server
				}
				keys(m, "up")
				if o := m.selOut(); o == nil || o.under != tc.under {
					t.Fatalf("the row is not selected in %+v:\n%s", m.cur, plainScreen(m))
				}
				want := fmt.Sprintf("%s&room=%s&message=%d", linkBase, tc.room, tc.id)
				if got := links1(t, m, "copied a link to this message"); got != want {
					t.Errorf("link %q, want %q", got, want)
				}
			})
		}
	}
}

// The room of the link is the one the message is in now: a row of yours at
// the bottom of the room the message left links to the room it went to, as
// the session said (MessageApplied), also when the move came while the edit
// was still open.
func TestCopyLinkRowOfAMovedMessage(t *testing.T) {
	msg := func(room string) serverMsg {
		return serverMsg{0, client.MessageApplied{Change: client.ChangeMoved, Message: proto.Message{
			MessageID: fmt.Sprint(adaRec.id), LogID: fmt.Sprint(bobRec.id + 1), RoomID: room}}}
	}
	other := msg("elsewhere")
	ev := other.ev.(client.MessageApplied)
	ev.Message.MessageID = fmt.Sprint(bobRec.id)
	other.ev = ev
	elsewhere := msg("elsewhere") // the same message_id on the other server
	elsewhere.i = 1
	react := client.OutboxEntry{Key: 1, Method: proto.MethodReactions, State: client.Queued,
		React: &client.ReactInfo{Message: proto.LogID(adaRec.id), Adds: []string{"👍"}, Room: "general"}}
	move := client.OutboxEntry{Key: 1, Method: proto.MethodMessage,
		Save: &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), Room: "ops", From: "general"}}
	edit := saveOf(1, "new", client.Queued)
	for name, tc := range map[string]struct {
		e     client.OutboxEntry
		open  []tea.Msg // while the edit was open
		sent  []tea.Msg // before its row is in the outbox
		after []tea.Msg
		room  string
	}{
		"edit":              {e: edit, after: []tea.Msg{msg("ops")}, room: "ops"},
		"delete":            {e: delOf(1, client.Queued), after: []tea.Msg{msg("ops")}, room: "ops"},
		"move, reply lost":  {e: failed(move, client.Expired), after: []tea.Msg{msg("ops")}, room: "ops"},
		"reaction":          {e: react, after: []tea.Msg{msg("ops")}, room: "ops"},
		"moved twice":       {e: edit, after: []tea.Msg{msg("ops"), msg("t1")}, room: "t1"},
		"outbox sent again": {e: edit, after: []tea.Msg{msg("ops"), outboxOf(edit)}, room: "ops"},
		"while it was open": {e: edit, open: []tea.Msg{msg("ops")}, room: "ops"},
		"before its row":    {e: edit, sent: []tea.Msg{msg("ops")}, room: "ops"},
		"another server":    {e: edit, open: []tea.Msg{elsewhere}, room: "general"},
		"another message":   {e: edit, after: []tea.Msg{other}, room: "general"},
		"nothing said":      {e: edit, room: "general"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := editShell(Options{}, 100, 30)
			if tc.open != nil || tc.sent != nil {
				keys(m, "up", "k", "e")
				if !m.editing() {
					t.Fatalf("not editing: %q", noteText(m))
				}
				feed(m, tc.open...)
				if n := len(m.servers[1].homes); n != 0 {
					t.Errorf("%d rooms kept on the other server", n)
				}
				keys(m, typed("x")...)
				keys(m, "enter")
				feed(m, tc.sent...)
			}
			feed(m, outboxOf(tc.e))
			feed(m, tc.after...)
			feed(m, replyView(m, bobRec)) // the message has left the room
			keys(m, "up")
			if o := m.selOut(); o == nil || o.under {
				t.Fatalf("the row is not selected at the bottom:\n%s", plainScreen(m))
			}
			want := fmt.Sprintf("%s&room=%s&message=%d", linkBase, tc.room, adaRec.id)
			if got := links1(t, m, "copied a link to this message"); got != want {
				t.Errorf("link %q, want %q", got, want)
			}
			feed(m, outboxOf())
			if n := len(m.servers[0].homes); n != 0 {
				t.Errorf("%d rooms kept with no row left", n)
			}
		})
	}
}

// A sent row whose message moved before the room's view held it (N115) links
// to the room it went to; one whose message did not move, to the room in
// view.
func TestCopyLinkSentRowOfAMovedMessage(t *testing.T) {
	const id = 9999999999999
	said := func(srv int, id int64, room string) serverMsg {
		return serverMsg{srv, client.MessageApplied{Message: proto.Message{
			MessageID: fmt.Sprint(id), LogID: fmt.Sprint(id), RoomID: room}}}
	}
	for name, tc := range map[string]struct {
		in    string // where you posted
		after []tea.Msg
		room  string
	}{
		"moved":            {"general", []tea.Msg{said(0, id, "ops")}, "ops"},
		"posted and moved": {"general", []tea.Msg{said(0, id, "general"), said(0, id, "ops")}, "ops"},
		"moved twice":      {"general", []tea.Msg{said(0, id, "ops"), said(0, id, "t1")}, "t1"},
		"outbox again":     {"general", []tea.Msg{said(0, id, "ops"), outboxOf()}, "ops"},
		"not moved":        {"general", []tea.Msg{said(0, id, "general")}, "general"},
		"nothing said":     {"general", nil, "general"},
		"in a thread":      {"t1", nil, "t1"},
		"out of a thread":  {"t1", []tea.Msg{said(0, id, "general")}, "general"},
		"another message":  {"general", []tea.Msg{said(0, id-1, "ops")}, "general"},
		"another server":   {"general", []tea.Msg{said(1, id, "ops")}, "general"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := linkRooms(Options{}, 100, 30)
			m.goTo(roomRef{0, tc.in})
			feed(m, replyView(m, adaRec), serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1,
				Post: client.Post{RoomID: tc.in, Text: "hi", Format: "markdown"}, User: "lars", MessageID: fmt.Sprint(id)}}}})
			feed(m, tc.after...)
			keys(m, "up")
			if it := m.selItem(); it == nil || it.out == nil || !it.out.sent {
				t.Fatalf("no sent row selected:\n%s", plainScreen(m))
			}
			want := fmt.Sprintf("%s&room=%s&message=%d", linkBase, tc.room, id)
			if got := links1(t, m, "copied a link to this message"); got != want {
				t.Errorf("link %q, want %q", got, want)
			}
			if n := len(m.servers[1].homes); n != 0 {
				t.Errorf("%d rooms kept on the other server", n)
			}
		})
	}
}

// The message moves while its edit is open, and again once the edit has
// ended with nothing saved: a later edit's row links to the last room.
func TestCopyLinkMovedAgainAfterTheEdit(t *testing.T) {
	msg := func(room string) serverMsg {
		return serverMsg{0, client.MessageApplied{Change: client.ChangeMoved, Message: proto.Message{
			MessageID: fmt.Sprint(adaRec.id), LogID: fmt.Sprint(bobRec.id + 1), RoomID: room}}}
	}
	for _, end := range []string{"esc", "enter"} {
		t.Run(end, func(t *testing.T) {
			m, _, l := editShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
				{Room: client.Room{ID: "general", Title: "General"}},
				{Room: client.Room{ID: "t1", Title: "Plans", Parent: "general"}}}}})
			keys(m, "up", "k", "e")
			feed(m, msg("ops"))
			keys(m, end)
			if m.editing() || len(l.calls) != 0 {
				t.Fatalf("editing %v, saves %+v", m.editing(), l.calls)
			}
			feed(m, msg("t1"))
			m.goTo(roomRef{0, "t1"})
			feed(m, replyView(m, adaRec))
			keys(m, "up", "e")
			keys(m, typed("x")...)
			keys(m, "enter")
			if len(l.calls) != 1 {
				t.Fatalf("not saved: %q\n%s", noteText(m), plainScreen(m))
			}
			e := saveOf(1, "x", client.Queued)
			e.Save.From = "t1"
			feed(m, outboxOf(e), replyView(m, bobRec))
			keys(m, "up")
			if o := m.selOut(); o == nil || o.under {
				t.Fatalf("the row is not selected at the bottom:\n%s", plainScreen(m))
			}
			want := fmt.Sprintf("%s&room=t1&message=%d", linkBase, adaRec.id)
			if got := links1(t, m, "copied a link to this message"); got != want {
				t.Errorf("link %q, want %q", got, want)
			}
		})
	}
}

// The message moves while its edit waits in the draft of a room not in view.
func TestCopyLinkMovedWhileParked(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "general", Title: "General"}}, {Room: client.Room{ID: "ops", Title: "Ops"}}}}})
	keys(m, "up", "k", "e")
	keys(m, typed("x")...)
	m.goTo(roomRef{0, "ops"})
	feed(m, serverMsg{0, client.YourStatus{}}) // any event: the draft is parked
	if m.edit != nil || m.drafts[roomRef{0, "general"}].edit == nil {
		t.Fatal("the edit is not parked")
	}
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeMoved, Message: proto.Message{
		MessageID: fmt.Sprint(adaRec.id), LogID: fmt.Sprint(bobRec.id + 1), RoomID: "ops"}}})
	m.goTo(roomRef{0, "general"})
	feed(m, replyView(m, bobRec))
	keys(m, "enter")
	feed(m, outboxOf(saveOf(1, "x", client.Queued)))
	keys(m, "up")
	want := fmt.Sprintf("%s&room=ops&message=%d", linkBase, adaRec.id)
	if got := links1(t, m, "copied a link to this message"); got != want {
		t.Errorf("link %q, want %q", got, want)
	}
}

// linkSession is a shell over a real WebSocket. connect takes the client's
// next connection, with #general's newest log_id and its history page;
// pump gives the shell what the session said.
func linkSession(t *testing.T) (m *Shell, connect func(latest, page string) *fakeserver.Conn, pump func()) {
	t.Helper()
	fs := fakeserver.StartMem(t)
	sess, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
	if err != nil {
		t.Fatal(err)
	}
	m = shellWith(Options{}, 100, 30, []Server{{Address: fs.URL, Session: sess}})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	events := readEvents(sess)
	go func() { _ = sess.Run(ctx) }()
	pump = func() {
		for range 3 {
			time.Sleep(time.Second)
			synctest.Wait()
			for more := true; more; {
				select {
				case e := <-events:
					m.Update(serverMsg{0, e})
				default:
					more = false
				}
			}
		}
	}
	connect = func(latest, page string) *fakeserver.Conn {
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","edit"],"title":"Fake"}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1","latest_log_id":"`+latest+`","history_log_id":"1"}]}`)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, page)
		pump()
		return c
	}
	return m, connect, pump
}

// The same over a real WebSocket: the message moves while the client is
// away, and only the history of the reconnect says so.
func TestCopyLinkMovedWhileAwayFakeserver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, connect, pump := linkSession(t)
		const from = `"from":{"user_id":"ada"},"body":{"text":"hello"}`
		c := connect("42", `{"messages":[{"message_id":"42","log_id":"42","room_id":"general",`+from+`}],`+
			`"first_log_id":"42","last_log_id":"42","more":false,"latest_log_id":"42","history_log_id":"1"}`)
		keys(m, "up", "e")
		keys(m, typed(" x")...)
		c.Close()
		pump()
		keys(m, "enter")
		connect("50", `{"messages":[{"message_id":"42","log_id":"50","prev_log_id":"42","prev_room_id":"general","room_id":"ops",`+from+`}],`+
			`"first_log_id":"42","last_log_id":"50","more":false,"latest_log_id":"50","history_log_id":"1"}`)
		keys(m, "up")
		if o := m.selOut(); o == nil || o.under || o.e.Save == nil {
			t.Fatalf("the edit's row is not selected at the bottom:\n%s", plainScreen(m))
		}
		if got := links1(t, m, "copied a link to this message"); !strings.HasSuffix(got, "&room=ops&message=42") {
			t.Errorf("link %q", got)
		}
	})
}

// A sent row over a real WebSocket: the result comes before the message, and
// the message moves before the room's view held it, while the client is away
// or right behind its broadcast.
func TestCopyLinkSentThenMovedFakeserver(t *testing.T) {
	const from = `"from":{"user_id":"ada"},"body":{"text":"hi"}`
	const moved = `{"message_id":"50","log_id":"51","prev_log_id":"50","prev_room_id":"general","room_id":"ops",` + from + `}`
	for name, move := range map[string]func(c *fakeserver.Conn, connect func(latest, page string) *fakeserver.Conn, pump func()){
		"while away": func(c *fakeserver.Conn, connect func(latest, page string) *fakeserver.Conn, pump func()) {
			pump()
			c.Close()
			pump()
			connect("51", `{"messages":[`+moved+`],"first_log_id":"42","last_log_id":"51","more":false,"latest_log_id":"51","history_log_id":"1"}`)
		},
		"back to back": func(c *fakeserver.Conn, _ func(latest, page string) *fakeserver.Conn, pump func()) {
			c.Notify("message", `{"message_id":"50","log_id":"50","room_id":"general",`+from+`}`)
			c.Notify("message", moved)
			pump()
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, connect, pump := linkSession(t)
				c := connect("42", `{"messages":[{"message_id":"42","log_id":"42","room_id":"general",`+from+`}],`+
					`"first_log_id":"42","last_log_id":"42","more":false,"latest_log_id":"42","history_log_id":"1"}`)
				keys(m, typed("hi")...)
				keys(m, "enter")
				c.Reply(c.Expect("message").ID, `{"message_id":"50"}`)
				move(c, connect, pump)
				keys(m, "up")
				if it := m.selItem(); it == nil || it.out == nil || !it.out.sent {
					t.Fatalf("no sent row selected:\n%s", plainScreen(m))
				}
				if got := links1(t, m, "copied a link to this message"); !strings.HasSuffix(got, "&room=ops&message=50") {
					t.Errorf("link %q", got)
				}
			})
		})
	}
}

// C2 (B2): gap, older and failure rows, and no row, do nothing.
func TestCopyLinkNothing(t *testing.T) {
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _ := copyShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if it := m.selItem(); it == nil || it.local == nil {
			t.Fatalf("row %v not selected", k)
		}
		noLink(t, m, "")
	}
	m, _ := outShell(Options{}, 100, 30)
	feed(m, replyView(m))
	keys(m, "esc")
	noLink(t, m, "")
}

// linkRooms is outShell with a room, a thread under it, and #ops.
func linkRooms(o Options, w, h int) (*Shell, *outbox) {
	m, s := outShell(o, w, h)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Chat Example", Capabilities: []string{"rooms", "history", "command"}}}})
	feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "general", Title: "General"}},
		{Room: client.Room{ID: "t1", Title: "Plans", Parent: "general"}},
		{Room: client.Room{ID: "r_82", Title: "Operations"}},
	}}})
	return m, s
}

// C3 (B3): the sidebar cursor on a room, a thread and a heading.
func TestCopyLinkFromSidebar(t *testing.T) {
	m, _ := linkRooms(Options{}, 100, 30)
	keys(m, "esc", "h")
	for _, tc := range []struct {
		ref  roomRef
		head bool
		note string
		link string
	}{
		{roomRef{0, "general"}, false, "copied a link to #General", linkBase + "&room=general"},
		{roomRef{0, "t1"}, false, "copied a link to #General › Plans", linkBase + "&room=t1"},
		{roomRef{0, "r_82"}, false, "copied a link to #Operations", linkBase + "&room=r_82"},
		{roomRef{srv: 0}, true, "copied a link to Chat Example", linkBase},
	} {
		m.cursor, m.cursorHead = tc.ref, tc.head
		if got := links1(t, m, tc.note); got != tc.link {
			t.Errorf("%s: %q", tc.note, got)
		}
		if m.cursor != tc.ref || m.cursorHead != tc.head || m.top() != modeRooms {
			t.Errorf("%s: the cursor moved: %+v %v %v", tc.note, m.cursor, m.cursorHead, m.top())
		}
	}
}

// C4 (B4): every connection state, no session calls, and other modes.
func TestCopyLinkAnyState(t *testing.T) {
	for _, st := range []client.State{client.Live, client.Backoff, client.SignedOut} {
		m, s := linkRooms(Options{}, 100, 30)
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		if st != client.SignedOut { // the server's rooms go with a sign-out
			keys(m, "esc", "up")
			if _, ok := payloadOf(t, linkPick(t, m)); !ok {
				t.Errorf("%v: message: nothing copied, %q", st, noteText(m))
			}
			keys(m, "h")
		} else {
			keys(m, "esc", "h")
		}
		m.cursor, m.cursorHead = roomRef{srv: 0}, true
		if got := links1(t, m, "copied a link to Chat Example"); got != linkBase {
			t.Errorf("%v: %q", st, got)
		}
		if len(s.posts)+len(s.cmds)+len(s.discards) != 0 {
			t.Errorf("%v: calls %+v", st, s)
		}
	}
	m, _ := linkRooms(Options{}, 100, 30)
	noLink(t, m, "")
	silent(t, keys(m, "L"))
	if string(m.draft) != "L" {
		t.Errorf("draft %q", string(m.draft))
	}
	for name, open := range map[string][]string{
		"help": {"esc", "?"}, "panel": {"f3"}, "switcher": {"ctrl+k"}, "view": {"esc", "up", "v"}, "links": {"esc", "up", "o"},
		"prefs": {"f2"},
	} {
		m, _ := linkRooms(Options{}, 100, 30)
		v := viewOf(linkMsg("https://x.example/"))
		v.RoomID = m.cur.id
		feed(m, serverMsg{0, v})
		keys(m, open...)
		silent(t, linkRefused(m))
		if strings.HasPrefix(noteText(m), "copied") {
			t.Errorf("%s: %q", name, noteText(m))
		}
	}
}

// C6 (B6; N125): the query is left out, and said, never shown.
func TestN125_LinkLeavesTheQueryOut(t *testing.T) {
	for _, addr := range []string{"wss://chat.example/ws?key=s3cret", "wss://chat.example/ws?"} {
		for _, o := range []Options{{}, {ASCII: true}} {
			for _, w := range []int{100, 44} {
				t.Run(fmt.Sprint(addr, o.ASCII, w), func(t *testing.T) {
					m, _ := linkRooms(o, w, 30)
					m.servers[0].addr = addr
					ell := "…"
					if o.ASCII {
						ell = "..."
					}
					note := "copied a link to #General, without the address's ?" + ell
					keys(m, "esc", "h")
					if w == 44 { // no sidebar: from the message instead
						keys(m, "esc", "esc", "up")
						note = "copied a link to this message, without the address's ?" + ell
					} else {
						m.cursor, m.cursorHead = roomRef{0, "general"}, false
					}
					got := links1(t, m, note)
					if !strings.HasPrefix(got, "https://link.apron.chat/#server=wss://chat.example/ws&room=general") ||
						strings.Contains(got, "?") || strings.Contains(got, "s3cret") {
						t.Errorf("link %q", got)
					}
					if m.notice.st != stWarn {
						t.Error("not in the warning color")
					}
					screen := plainScreen(m)
					want := note
					if w == 44 {
						want = "copied, without the address's ?" + ell
						if o.ASCII {
							// M4.1a1: MESSAGES' badge leaves 33 cells
							// here, one fewer than the ASCII note takes.
							want = "copied, without the address's ?"
						}
					}
					if !strings.Contains(screen, want) {
						t.Errorf("the bar lacks %q:\n%s", want, screen)
					}
					if strings.Contains(noteText(m), "s3cret") || strings.Contains(m.notice.short.String(), "s3cret") {
						t.Error("the query is in a notice")
					}
				})
			}
		}
	}
	m, _ := linkRooms(Options{}, 100, 30)
	m.servers[0].addr = "wss://chat.example/ws?key=s3cret"
	keys(m, "esc", "h")
	m.cursorHead, m.cursor = true, roomRef{srv: 0}
	if got := links1(t, m, "copied a link to Chat Example, without the address's ?…"); got != "https://link.apron.chat/#server=wss://chat.example/ws" {
		t.Errorf("heading: %q", got)
	}
}

// B5: a link over the copy limit.
func TestCopyLinkTooLarge(t *testing.T) {
	m, _ := linkRooms(Options{}, 100, 30)
	m.servers[0].addr = "wss://chat.example/" + strings.Repeat("a", notify.MaxCopy)
	keys(m, "esc", "up")
	noLink(t, m, "too large to copy")
	silent(t, linkPick(t, m))
}

// C5 (B5, B6): what is written is read back.
func FuzzWriteApron(f *testing.F) {
	f.Add("chat.example", "general", int64(1))
	f.Add("ws://[::1]:8080/a b?key=x&y=1", "r&token=1 #+%3A:/", int64(at(4, 14, 30)))
	f.Add("wss://é.example/é?", "r_82", int64(0))
	f.Fuzz(func(t *testing.T, raw, room string, id int64) {
		addr, err := addr.Normalize(raw)
		if err != nil || !proto.ValidOpaqueID(room) || strings.ContainsRune(room, '\u2800') {
			t.Skip() // N195
		}
		message := proto.LogID(id).String()
		link, dropped := writeApron(addr, room, message)
		bare, _, had := strings.Cut(addr, "?")
		if dropped != had {
			t.Errorf("%q: dropped %v", addr, dropped)
		}
		k, ok := readApron(link)
		if !ok || k.bad || k.token || k.noRoom || k.server != bare || k.room != room || k.message != message {
			t.Errorf("%q %q: %q read as %+v, %v", addr, room, link, k, ok)
		}
		for _, r := range link {
			if r <= ' ' || r >= 0x7f {
				t.Errorf("%q is not ASCII", link)
				break
			}
		}
		if strings.Contains(link, "%3A") || strings.Contains(link, "%2F") || strings.Contains(link, "&token=") {
			t.Errorf("link %q", link)
		}
		server, _ := writeApron(addr, "", "")
		if k, ok := readApron(server); !ok || k.bad || !k.noRoom || k.server != bare {
			t.Errorf("%q: %+v, %v", server, k, ok)
		}
	})
}

// C7 (B7; N125): a link without a query finds a listed server that has one.
func TestN125_LinkFindsServerWithAQuery(t *testing.T) {
	const bare = "wss://chat.example/ws"
	const q1, q2, q3 = bare + "?key=1", bare + "?key=2", bare + "?"
	build := func(addrs []string, rooms map[int]string) *Shell {
		servers := make([]Server, len(addrs))
		for i, a := range addrs {
			servers[i] = Server{Address: a}
		}
		m := shellWith(Options{}, 100, 30, servers)
		for i, id := range rooms {
			feed(m, serverMsg{i, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: id}}}}})
		}
		return m
	}
	for _, tc := range []struct {
		name   string
		addrs  []string
		rooms  map[int]string
		server string
		home   int
		want   int
	}{
		{"one with a query", []string{"wss://other.example/", q1}, nil, bare, 0, 1},
		{"a bare ?", []string{q3}, nil, bare, 0, 0},
		{"the message's own", []string{q1, q2, q3}, map[int]string{0: "r"}, bare, 2, 2},
		{"the one with the room", []string{"wss://other.example/", q1, q2}, map[int]string{2: "r"}, bare, 0, 2},
		{"the first", []string{"wss://other.example/", q1, q2}, nil, bare, 0, 1},
		{"an exact address wins", []string{q1, bare}, map[int]string{0: "r"}, bare, 0, 1},
		{"another query", []string{q1}, nil, q2, 0, -1},
		{"a query, the listed has none", []string{bare}, nil, q1, 0, -1},
		{"nothing", []string{"wss://other.example/"}, nil, bare, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := build(tc.addrs, tc.rooms)
			if got := m.apronServerOf(tc.server, "r", tc.home); got != tc.want {
				t.Errorf("server %d, want %d", got, tc.want)
			}
		})
	}
	m := build([]string{q1}, map[int]string{0: "r"})
	k, _ := readApron("apron:?server=" + bare + "&room=r")
	if where, ref := m.apronWhere(k, 0); where != apronGo || ref != (roomRef{0, "r"}) {
		t.Errorf("where %v %+v", where, ref)
	}
	k, _ = readApron("apron:?server=" + q2 + "&room=r")
	if where, _ := m.apronWhere(k, 0); where != apronNotListed {
		t.Errorf("another query: %v", where)
	}
	// /add-server still tells the two apart.
	if m.serverWith(bare) >= 0 || m.serverWith(q2) >= 0 || m.serverWith(q1) != 0 {
		t.Error("serverWith is not exact")
	}
}

// C17 (S-M11): a hostile room name and server title that `L` says.
func TestCopyLinkHostile(t *testing.T) {
	run := func(h string) *Shell {
		m, _ := linkRooms(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: h + "QS", Capabilities: []string{"rooms", "history"}}}})
		feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
			{Room: client.Room{ID: "general", Title: h + "QR"}},
		}}})
		keys(m, "esc", "h")
		return m
	}
	for _, head := range []bool{false, true} {
		marker := "QR"
		if head {
			marker = "QS"
		}
		var screens []string
		for _, h := range []string{"x", hostile.All} {
			m := run(h)
			m.cursor, m.cursorHead = roomRef{0, "general"}, head
			if head {
				m.cursor = roomRef{srv: 0}
			}
			if _, ok := payloadOf(t, linkPick(t, m)); !ok {
				t.Fatal("nothing copied")
			}
			screens = append(screens, screen(m))
		}
		hostile.Check(t, marker, screens[1], hostile.Styles(screens[0]))
		if !strings.Contains(ansi.Strip(screens[1]), marker) {
			t.Errorf("%s not on screen:\n%s", marker, ansi.Strip(screens[1]))
		}
	}
}

// C8 (M4.1e1, B5, docs/briefs/M4.1e1.md): c in the sidebar cursor copies
// the link, with its words, and nothing with no row; L does nothing there
// (M4.1e3, B8); on a message c still copies the text.
func TestRoomListCopyLink(t *testing.T) {
	m, _ := linkRooms(Options{}, 100, 30)
	keys(m, "esc", "h")
	for _, tc := range []struct {
		ref  roomRef
		head bool
		note string
		link string
	}{
		{roomRef{0, "general"}, false, "copied a link to #General", linkBase + "&room=general"},
		{roomRef{0, "t1"}, false, "copied a link to #General › Plans", linkBase + "&room=t1"},
		{roomRef{srv: 0}, true, "copied a link to Chat Example", linkBase},
		{roomRef{0, "gone"}, false, "", ""},
	} {
		m.cursor, m.cursorHead, m.notice = tc.ref, tc.head, nil
		got, ok := payloadOf(t, keys(m, "c"))
		if ok != (tc.link != "") || got != tc.link || noteText(m) != tc.note {
			t.Errorf("c on %+v: %q %q", tc.ref, got, noteText(m))
		}
		m.notice = nil
		silent(t, keys(m, "L"))
		if m.top() != modeRooms || m.notice != nil {
			t.Fatalf("L: %v %q", m.top(), noteText(m))
		}
	}

	open, _, _ := readingShell(t, Options{}, 100, 30)
	keys(open, "esc", "h")
	open.cursor, open.cursorHead = labRef, false
	byC, _ := payloadOf(t, keys(open, "c"))
	if byC == "" || !strings.HasSuffix(byC, "&room=lab") {
		t.Errorf("open to read: c %q, %q", byC, noteText(open))
	}

	text, _ := copyShell(Options{}, 100, 30, adaRec)
	got, ok := payloadOf(t, keys(text, "esc", "up", "c"))
	if !ok || strings.Contains(got, "link.apron.chat") {
		t.Errorf("c on a message copies %q", got)
	}

	// C9: help lists c in the sidebar's group.
	var listed []string
	for _, e := range helpGroups()[4].entries {
		if e.name == "Copy a link" {
			for _, b := range e.keys {
				listed = append(listed, b.key)
			}
		}
	}
	if !slices.Equal(listed, []string{"c"}) {
		t.Errorf("help lists %q in the sidebar", listed)
	}
}
