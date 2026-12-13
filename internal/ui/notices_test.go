package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// notice is a transient notice of server 0 from sender ("" for none), in
// room ("" for none).
func noticeMsg(room, sender, text string) serverMsg {
	msg := proto.Message{RoomID: room, Body: &proto.Body{Text: proto.Some(text)}}
	if sender != "" {
		msg.From = &proto.User{UserID: sender}
	}
	return serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: msg}}
}

// serverMessage is a logged message from ~server in room, a change of
// kind c.
func serverMessage(c client.Change, room, text string) serverMsg {
	return serverMsg{0, client.MessageApplied{Change: c, Message: proto.Message{MessageID: "m1", LogID: "m1", RoomID: room,
		From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some(text)}}}}
}

// roomsServer is a server frame of server 0 that lists rooms.
var roomsServer = serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms"}}}}

// noticesIn are the texts of every notice the panes hold.
func noticesIn(m *Shell) []string {
	var out []string
	for _, p := range m.panes {
		for _, n := range p.notices {
			t, _ := bodyText(n.m.Body)
			out = append(out, t)
		}
		for _, o := range p.own {
			out = append(out, o.text)
		}
	}
	return out
}

// C1, N89 (slice M2.4e2, B1): a transient notice without room_id, with an
// invalid one, or with one not in the sidebar is logged and put in no
// room, makes no pane and is not held: with no rooms yet it is logged at
// once, and a room listed later gets nothing.
func TestN89_RoomlessNoticeLogged(t *testing.T) {
	m, _ := logShell()
	feed(m, st(client.Connecting), st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}}, st(client.Listing),
		noticeMsg("", "~server", "no room yet"))
	if got := logTexts(m, 0); got[len(got)-1] != "09:50:00  ~server: no room yet" {
		t.Fatalf("not logged at once: %q", got)
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}, st(client.Live),
		noticeMsg("bad id with spaces", "~server", "invalid room"),
		noticeMsg("zz", "~room", "unlisted room"))
	got := logTexts(m, 0)
	for _, want := range []string{"09:50:00  ~server: invalid room", "09:50:00  ~room: unlisted room"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in the log:\n%s", want, strings.Join(got, "\n"))
		}
	}
	if n := noticesIn(m); len(n) != 0 {
		t.Errorf("put in a room: %q", n)
	}
	for ref := range m.panes {
		if ref.id != "g" {
			t.Errorf("a pane for %v", ref)
		}
	}
	for _, e := range m.servers[0].log.entries {
		if strings.HasPrefix(e.text.String(), "~") && e.st != stNoticeText {
			t.Errorf("%q: style %d, want the notice color", e.text.String(), e.st)
		}
	}
}

// C4 (B2): an entry reads `<sender>: <text>`, the sender through
// sanitize.Ident and the text through sanitize.Line (line breaks as
// spaces, markdown as its source); without a sender the text alone;
// without text the embeds' labels in brackets.
func TestNoticeLogText(t *testing.T) {
	embeds := []jsontext.Value{jsontext.Value(`{"kind":"upload","title":"notes.txt"}`), jsontext.Value(`{"kind":"image"}`)}
	for _, tc := range []struct {
		msg  proto.Message
		want string
	}{
		{proto.Message{From: &proto.User{UserID: "~server", Name: proto.Some("Bob")}, Body: &proto.Body{Text: proto.Some("restart\nat **noon**"), Format: proto.Some("markdown")}},
			"~server: restart at **noon**"},
		{proto.Message{From: &proto.User{UserID: "~priv\u200bate"}, Body: &proto.Body{Text: proto.Some("hi")}}, "~private: hi"},
		{proto.Message{Body: &proto.Body{Text: proto.Some("no sender")}}, "no sender"},
		{proto.Message{From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some(embeds)}}, "~server: [upload: notes.txt] [image]"},
	} {
		if got := logNoticeText(tc.msg).String(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.msg, got, tc.want)
		}
	}
}

// C5, N89 (B3): a welcome (a room-less notice before the sign-in) removes
// the welcomes of the server's earlier connections, whatever their text,
// and is logged at the end with its time; welcomes of one connection all
// stay, and other notices stay.
func TestN89_WelcomeReplacedInLog(t *testing.T) {
	m, now := logShell()
	connect := func(welcomes ...string) {
		feed(m, st(client.Connecting), st(client.AwaitServer))
		for _, w := range welcomes {
			feed(m, noticeMsg("", "~private", w))
		}
		feed(m, st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}},
			st(client.Live), noticeMsg("", "~server", "after sign-in"))
	}
	connect("welcome, guest", "rules: be kind")
	*now = now.Add(time.Minute)
	connect("hello again")
	got := logTexts(m, 0)
	welcomes := slices.DeleteFunc(slices.Clone(got), func(l string) bool {
		return !strings.Contains(l, "~private:")
	})
	if !slices.Equal(welcomes, []string{"09:51:00  ~private: hello again"}) {
		t.Errorf("welcomes %q in:\n%s", welcomes, strings.Join(got, "\n"))
	}
	if n := strings.Count(strings.Join(got, "\n"), "~server: after sign-in"); n != 2 {
		t.Errorf("%d notices after sign-in:\n%s", n, strings.Join(got, "\n"))
	}
	if i := slices.Index(got, "09:51:00  ~private: hello again"); i < 0 || !strings.HasSuffix(got[i-1], "connecting") {
		t.Errorf("not logged in its place:\n%s", strings.Join(got, "\n"))
	}
	m, _ = logShell()
	connect("one", "two")
	if got := logTexts(m, 0); !slices.Contains(got, "09:50:00  ~private: one") || !slices.Contains(got, "09:50:00  ~private: two") {
		t.Errorf("one connection's welcomes:\n%s", strings.Join(got, "\n"))
	}
}

// C6 (B3, e1's B10): with the panel scrolled up, a welcome's removal of
// an earlier one keeps the other lines on screen where they were; only
// the removed line goes.
func TestServerPanelWelcomeKeepsPlace(t *testing.T) {
	m, _ := logShell()
	feed(m, st(client.Connecting), noticeMsg("", "~private", "first welcome"))
	for i := range 40 {
		feed(m, serverMsg{0, client.Warning{Text: "line " + string(rune('A'+i%26)) + string(rune('a'+i/26))}})
	}
	keys(m, "f3", "g")
	for i := 0; i < 20 && !strings.Contains(panelFirstRow(m), "line Ba"); i++ {
		keys(m, "j")
	}
	page := func() []string {
		s := plainScreen(m)
		var rows []string
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "warning: line") || strings.Contains(l, "welcome") {
				rows = append(rows, l)
			}
		}
		return rows
	}
	before := page()
	if len(before) < 5 || !strings.Contains(before[0], "line Ba") {
		t.Fatalf("page:\n%s", plainScreen(m))
	}
	feed(m, st(client.Connecting), noticeMsg("", "~private", "second welcome"))
	after := page()
	if !slices.Equal(before, after) {
		t.Errorf("the page moved:\n%s\nwas:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	// The welcome itself on the page's first row: it goes, and the next
	// entry takes its place.
	m, _ = logShell()
	feed(m, st(client.Connecting), noticeMsg("", "~private", "first welcome"))
	for i := range 40 {
		feed(m, serverMsg{0, client.Warning{Text: "line " + string(rune('A'+i%26)) + string(rune('a'+i/26))}})
	}
	keys(m, "f3", "g")
	for i := 0; i < 20 && !strings.Contains(panelFirstRow(m), "first welcome"); i++ {
		keys(m, "j")
	}
	feed(m, st(client.Connecting), noticeMsg("", "~private", "second welcome"))
	if r := panelFirstRow(m); !strings.Contains(r, "line Aa") {
		t.Errorf("first row %q", r)
	}
}

// panelFirstRow is the panel page's first row: the row under the blank
// one after the panel's first row.
func panelFirstRow(m *Shell) string {
	g, rows, refs := m.panelLayout(m.width, m.height)
	maxTop := max(len(rows)-max(g.rows-3, 0), 0)
	top := m.panelTop(refs, maxTop)
	if top >= len(rows) {
		return ""
	}
	return rows[top].styled(true, true)
}

// C8, N22 (B4): a ~server message whose room is not in the sidebar is
// logged on its first install as `~server: <text>` and put in the status
// bar; its edit, move or delete logs nothing; nothing is added to the
// room in view. One in a room of the sidebar is not logged.
func TestN22_UnlistedServerNoticeLogged(t *testing.T) {
	m := paneShell(Options{}, 100, 30, sampleRecs()...)
	// With rooms listed: a server without them learns a message's room
	// (docs/DESIGN.md §8.4), which is then a room of the sidebar.
	feed(m, roomsServer)
	before := len(m.servers[0].log.entries)
	feed(m, serverMessage(client.ChangeNew, "elsewhere", "maintenance tonight"),
		serverMessage(client.ChangeEdited, "elsewhere", "maintenance tonight (edited)"),
		serverMessage(client.ChangeDeleted, "elsewhere", ""),
		serverMessage(client.ChangeNew, "g", "in a listed room"),
		serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{MessageID: "m2", LogID: "m2", RoomID: "zz",
			From: &proto.User{UserID: "bob"}, Body: &proto.Body{Text: proto.Some("not from ~server")}}}})
	got := logTexts(m, 0)[before:]
	if !slices.Equal(got, []string{"09:50:00  ~server: maintenance tonight"}) {
		t.Errorf("logged: %q", got)
	}
	s := plainScreen(m)
	cut := strings.LastIndex(s, "\n")
	if strings.Contains(s[:cut], "maintenance tonight") || !strings.Contains(s[cut:], "~server: maintenance tonight") {
		t.Errorf("shown in the room in view, or not in the status bar:\n%s", s)
	}
}

// C9, N93 (B5): each client.Notice logs `server error: <message>` in the
// warning color, above the Backoff lines of a close that follows it.
func TestN93_ServerErrorLogged(t *testing.T) {
	m, _ := logShell()
	feed(m, st(client.Connecting), st(client.Live),
		serverMsg{0, client.Notice{Text: "Server is shutting down;\nreconnect shortly"}},
		backoffWhy("connection lost (closed without a close frame)", time.Second))
	got := logTexts(m, 0)
	want := []string{
		"09:50:00  connecting",
		"09:50:00  live",
		"09:50:00  server error: Server is shutting down; reconnect shortly",
		"09:50:00  connection lost (closed without a close frame)",
		"09:50:00  next try in 1s (09:50:01)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if e := m.servers[0].log.entries[2]; e.st != stWarn {
		t.Errorf("style %d, want the warning color", e.st)
	}
}

// C19 (S-M11, B2, B5): hostile data in a notice's sender, text and embed
// labels, and in an error's message, logs no control, escape or bidi
// character, with the marker after the payload kept.
func TestNoticeLogHostile(t *testing.T) {
	p := hostile.All + "END"
	m, _ := logShell()
	embed := jsontext.Value(`{"kind":"` + hostile.JSON(p) + `","title":"` + hostile.JSON(p) + `"}`)
	feed(m, roomsServer, st(client.Connecting), noticeMsg("", "~x"+p, p),
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}, st(client.Live),
		serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			From: &proto.User{UserID: "~server"}, Body: &proto.Body{Embeds: proto.Some([]jsontext.Value{embed})}}}},
		serverMessage(client.ChangeNew, "zz", p),
		serverMsg{0, client.Notice{Text: p}})
	got := slices.DeleteFunc(slices.Clone(m.servers[0].log.entries), func(e logEntry) bool {
		return e.st != stNoticeText && e.st != stWarn
	})
	if len(got) != 4 {
		t.Fatalf("%d entries: %q", len(got), logTexts(m, 0))
	}
	for _, e := range got {
		hostile.Check(t, "log entry", e.text.String(), nil)
		if !strings.Contains(e.text.String(), "END") {
			t.Errorf("marker lost: %q", e.text.String())
		}
	}
}
