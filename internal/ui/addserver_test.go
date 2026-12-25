package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Slice M2.3f: /add-server <address>, the sign-in to a new server while
// the UI runs (docs/briefs/M2.3f.md).

// addShell is outShell (#general of Example Chat in view, signed in as
// lars; Home Lab live, its rooms learned) with fake accounts whose
// sign-ins end with out.
func addShell(t *testing.T, out SignInOutcome) (*Shell, *outbox, *fakeAccounts) {
	t.Helper()
	m, s := outShell(Options{}, 100, 24)
	fa := withAccounts(m, out)
	return m, s, fa
}

// addLineCmd types line in the input and presses Enter.
func addLineCmd(m *Shell, line string) tea.Cmd {
	keys(m, typed(line)...)
	return keys(m, "enter")
}

// bar is the status bar's text, without styles.
func bar(m *Shell, w int) string { return ansi.Strip(m.status(w).styled(false, true)) }

// C1, C3, C9, C10, C12: a new address runs the sign-in to its normalized
// form; on success the server is last in the sidebar, its session starts,
// the status bar says who signed in with the notices' count, and the line
// leaves the input and is saved in the room's input history as typed.
func TestAddServerNew(t *testing.T) {
	m, s, fa := addShell(t, SignInOutcome{User: ada(), Notes: []string{"This token is the only way back."}})
	finish(t, m, addLineCmd(m, "/add-server chat2.example"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://chat2.example/" || fa.runs[0].insecure {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	if len(m.servers) != 3 || m.servers[2].addr != "wss://chat2.example/" || m.servers[2].signedOut {
		t.Fatalf("servers %+v", m.servers)
	}
	if !slices.Equal(fa.connects, []string{"wss://chat2.example/"}) || !slices.Equal(fa.started, []int{2}) {
		t.Errorf("connects %q, started %v", fa.connects, fa.started)
	}
	if got := m.notice.text.String(); got != "signed in as Ada (@ada) · 1 notice" {
		t.Errorf("notice %q", got)
	}
	if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/add-server chat2.example"}) {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	// C11: the notice is in the room in view.
	if sc := plainScreen(m); !strings.Contains(sc, "This token is the only way back.") {
		t.Errorf("the notice is not in #general:\n%s", sc)
	}
	if len(s.posts) != 0 {
		t.Errorf("sent %q", s.texts())
	}
}

// C3: the address is read as the welcome screen reads it (addr.Normalize
// of the trimmed text).
func TestAddServerReadsAddress(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"chat2.example", "wss://chat2.example/"},
		{"  chat2.example  ", "wss://chat2.example/"},
		{"WSS://Chat2.Example:443/ws", "wss://chat2.example/ws"},
		{"ws://localhost:8080/ws", "ws://localhost:8080/ws"}, // this machine: no question
	} {
		m, _, fa := addShell(t, SignInOutcome{Cancelled: true})
		finish(t, m, addLineCmd(m, "/add-server "+tc.typed))
		if len(fa.runs) != 1 || fa.runs[0].addr != tc.want || fa.runs[0].insecure {
			t.Errorf("%q: sign-ins %+v", tc.typed, fa.runs)
		}
	}
}

// C2, C8: no address, more than one word, or one that does not normalize
// is a warning; nothing runs, and the line stays in the input, unsaved.
func TestAddServerWarnings(t *testing.T) {
	_, errScheme := addr.Normalize("http://chat2.example")
	for _, tc := range []struct{ line, want string }{
		{"/add-server", addUsage},
		{"/add-server   ", addUsage},
		{"/add-server a.example b.example", addUsage},
		{"/add-server http://chat2.example", "not an address: " + errScheme.Error()},
		// An Apron link in either form (A.4): no sign-in to a host named
		// apron, and its token goes nowhere.
		{"/add-server apron:?server=wss://chat2.example/ws&token=abc", "not an address: " + errScheme.Error()},
		{"/add-server https://link.apron.chat/#server=wss://chat2.example/ws&token=abc", "not an address: " + errScheme.Error()},
	} {
		m, s, fa := addShell(t, SignInOutcome{User: ada()})
		if cmd := addLineCmd(m, tc.line); cmd == nil {
			t.Errorf("%q: no notice timer", tc.line)
		}
		if m.notice == nil || m.notice.text.String() != tc.want || m.notice.st != stWarn {
			t.Errorf("%q: notice %+v", tc.line, m.notice)
		}
		if len(fa.runs) != 0 || m.asking() || len(s.posts) != 0 {
			t.Errorf("%q: runs %d, asking %v, posts %q", tc.line, len(fa.runs), m.asking(), s.texts())
		}
		if string(m.draft) != tc.line || len(m.historyHere()) != 0 {
			t.Errorf("%q: draft %q, history %q", tc.line, string(m.draft), m.historyHere())
		}
	}
}

// M3.1b1 B3: a line break between the command and a word is `takes one
// line` (command refuses it), and nothing runs.
func TestAddServerLineBreakIsOneLine(t *testing.T) {
	for _, line := range []string{"/add-server\nchat2.example", "/add-server chat2.example\nmore"} {
		m, s, fa := addShell(t, SignInOutcome{User: ada()})
		m.draft = []rune(line)
		keys(m, "enter")
		if m.notice == nil || m.notice.text.String() != "/add-server takes one line" || len(fa.runs) != 0 || m.asking() || len(s.posts) != 0 {
			t.Errorf("%q: notice %+v, runs %d, asking %v", line, m.notice, len(fa.runs), m.asking())
		}
		if string(m.draft) != line || len(m.historyHere()) != 0 {
			t.Errorf("%q: draft %q, history %q", line, string(m.draft), m.historyHere())
		}
	}
}

// C8, C10, C11: a failure says the reason, a cancel `sign-in cancelled`;
// the line stays, unsaved; login's notices go in the room in view, for an
// address that is not listed; no server is added.
func TestAddServerFailsKeepsLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		out    SignInOutcome
		notice string
	}{
		{"cancelled", SignInOutcome{Cancelled: true, Notes: []string{"a note from login"}}, "sign-in cancelled"},
		{"failed", SignInOutcome{Reason: "connection refused", Notes: []string{"a note from login"}}, "! connection refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, fa := addShell(t, tc.out)
			finish(t, m, addLineCmd(m, "/add-server chat2.example"))
			if m.notice == nil || m.notice.text.String() != tc.notice {
				t.Errorf("notice %+v", m.notice)
			}
			if string(m.draft) != "/add-server chat2.example" || len(m.historyHere()) != 0 {
				t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
			}
			if len(m.servers) != 2 || len(fa.connects) != 0 || len(m.welcomeSays) != 0 {
				t.Errorf("servers %d, connects %q, welcome says %q", len(m.servers), fa.connects, m.welcomeSays)
			}
			if sc := plainScreen(m); !strings.Contains(sc, "a note from login") {
				t.Errorf("the note is not in #general:\n%s", sc)
			}
		})
	}
}

// C7: a new ws:// address of another machine asks first; a no says why in
// the status bar and keeps the line; a yes signs in with insecure.
func TestN79_AddServerInsecureAsks(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server ws://lab.example/ws")
	if !m.asking() || len(fa.runs) != 0 || !strings.Contains(bar(m, 200), "insecure connection to ws://lab.example/ws: sign in? y/N") {
		t.Fatalf("asking %v, runs %d, bar %q", m.asking(), len(fa.runs), bar(m, 200))
	}
	keys(settled(m), "n")
	if m.notice == nil || m.notice.text.String() != "not connected: "+insecureNo || len(fa.runs) != 0 {
		t.Errorf("no: notice %+v, runs %d", m.notice, len(fa.runs))
	}
	if string(m.draft) != "/add-server ws://lab.example/ws" || len(m.welcomeSays) != 0 || len(m.historyHere()) != 0 {
		t.Errorf("no: draft %q, welcome says %q", string(m.draft), m.welcomeSays)
	}
	keys(m, "enter")
	finish(t, m, keys(settled(m), "y"))
	if len(fa.runs) != 1 || !fa.runs[0].insecure || !slices.Equal(fa.connects, []string{"ws://lab.example/ws+insecure"}) {
		t.Fatalf("yes: runs %+v, connects %q", fa.runs, fa.connects)
	}
	if len(m.servers) != 3 || !m.servers[2].insecureYes || len(m.draft) != 0 {
		t.Errorf("yes: servers %d, draft %q", len(m.servers), string(m.draft))
	}
}

// C7 (B4): a yes to a new address holds for the run, also when its
// sign-in was cancelled or failed: Enter again signs in, not asked again.
func TestN79_AddServerInsecureYesHolds(t *testing.T) {
	for _, out := range []SignInOutcome{{Cancelled: true}, {Reason: "refused"}} {
		m, _, fa := addShell(t, out)
		addLineCmd(m, "/add-server ws://lab.example/ws")
		finish(t, m, keys(settled(m), "y"))
		cmd := keys(m, "enter")
		if m.asking() {
			t.Fatalf("%+v: asked again after a yes", out)
		}
		finish(t, m, cmd)
		if len(fa.runs) != 2 || !fa.runs[1].insecure {
			t.Errorf("%+v: sign-ins %+v", out, fa.runs)
		}
	}
}

// C4: a listed signed-out server's address runs its sign-in; its new
// session takes over the old one's outbox, and no row is added.
func TestAddServerSignedOut(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	old := ended(t, "wss://home.example/")
	m.servers[1].session = old
	m.servers[1].outbox = []client.OutboxEntry{denied(post(7, "from before", client.Sending))}
	var made *client.Session
	fa.server = func(addr string) Server {
		s, err := client.New(client.Config{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		made = s
		return Server{Address: addr, Session: s}
	}
	finish(t, m, addLineCmd(m, "/add-server home.example"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://home.example/" {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	s := m.servers[1]
	if len(m.servers) != 2 || s.session != made || s.signedOut || len(s.outbox) != 1 || !slices.Equal(fa.started, []int{1}) {
		t.Errorf("servers %d, replaced %v, signed out %v, outbox %+v, started %v", len(m.servers), s.session == made, s.signedOut, s.outbox, fa.started)
	}
	if len(m.draft) != 0 || m.notice.text.String() != "signed in as Ada (@ada)" {
		t.Errorf("draft %q, notice %q", string(m.draft), m.notice.text)
	}
}

// N79: a bad servers.toml entry's row, shown wss://…@a.example/, is
// never matched by /add-server a.example: the sign-in is a new server's,
// the bad row stays as it was and no sign-in runs on it.
func TestN79_AddServerNeverMatchesABadRow(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	problem := "servers.toml: wss://…@a.example/: the address holds a user name or password"
	m.addServer(Server{Address: "wss://…@a.example/", Problem: problem})
	if len(m.servers) != 3 {
		t.Fatalf("servers %d, want the bad row listed", len(m.servers))
	}
	finish(t, m, addLineCmd(m, "/add-server a.example"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://a.example/" {
		t.Fatalf("sign-ins %+v: want one, to a new server", fa.runs)
	}
	if len(m.servers) != 4 || m.servers[3].addr != "wss://a.example/" || m.servers[3].problem != "" {
		t.Fatalf("servers %+v: want a new last row", m.servers)
	}
	bad := m.servers[2]
	if bad.addr != "wss://…@a.example/" || bad.problem != problem || bad.session != nil || bad.signedOut {
		t.Errorf("bad row %+v: changed", bad)
	}
	if !slices.Equal(fa.started, []int{3}) {
		t.Errorf("started %v, want the new row only", fa.started)
	}
}

// insecureShell is addShell with a third server, ws:// of another machine
// with an account, waiting for the start's N79 question.
func insecureShell(t *testing.T) (*Shell, *fakeAccounts) {
	t.Helper()
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	m.addServer(Server{Address: "ws://lab.example/", Ask: true})
	return m, fa
}

// C5: a server not connected by an N79 no this run is asked again; a no
// leaves it as it was, the line kept; a yes connects it with its stored
// account, no sign-in, and the line goes.
func TestN79_AddServerAsksAgain(t *testing.T) {
	m, fa := insecureShell(t)
	m.nextAsk()
	keys(settled(m), "n") // the start's question
	if m.servers[2].problem != insecureNo {
		t.Fatalf("problem %q", m.servers[2].problem)
	}
	addLineCmd(m, "/add-server ws://lab.example/")
	if !m.asking() || !strings.Contains(bar(m, 200), "insecure connection to ws://lab.example/: connect? y/N") {
		t.Fatalf("asking %v, bar %q", m.asking(), bar(m, 200))
	}
	keys(settled(m), "n")
	if m.servers[2].problem != insecureNo || len(fa.connects) != 0 || string(m.draft) != "/add-server ws://lab.example/" {
		t.Errorf("no: %+v, connects %q, draft %q", m.servers[2], fa.connects, string(m.draft))
	}
	if m.notice == nil || m.notice.text.String() != "not connected: "+insecureNo {
		t.Errorf("no: notice %+v", m.notice)
	}
	keys(m, "enter")
	keys(settled(m), "y")
	if len(fa.runs) != 0 || !slices.Equal(fa.connects, []string{"ws://lab.example/+insecure"}) || !slices.Equal(fa.started, []int{2}) {
		t.Errorf("yes: runs %d, connects %q, started %v", len(fa.runs), fa.connects, fa.started)
	}
	if m.servers[2].problem != "" || m.servers[2].session == nil || len(m.draft) != 0 ||
		!slices.Equal(m.historyHere(), []string{"/add-server ws://lab.example/"}) {
		t.Errorf("yes: %+v, draft %q, history %q", m.servers[2], string(m.draft), m.historyHere())
	}
	if len(m.servers) != 3 {
		t.Errorf("servers %d", len(m.servers))
	}
}

// C5, C8 (B5, B6): a yes to the question asked again whose account does
// not connect is a failure: the reason in the status bar, and the line
// stays in the input, unsaved.
func TestAddServerAskAgainYesFails(t *testing.T) {
	m, fa := insecureShell(t)
	fa.server = func(addr string) Server {
		return Server{Address: addr, Problem: "the account file is newer than this apron-tui"}
	}
	m.nextAsk()
	keys(settled(m), "n")
	addLineCmd(m, "/add-server ws://lab.example/")
	keys(settled(m), "y")
	if len(fa.connects) != 1 || m.servers[2].session != nil {
		t.Fatalf("connects %q, session %v", fa.connects, m.servers[2].session)
	}
	if string(m.draft) != "/add-server ws://lab.example/" || len(m.historyHere()) != 0 {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	if m.notice == nil || m.notice.text.String() != "! the account file is newer than this apron-tui" {
		t.Errorf("notice %+v", m.notice)
	}
}

// C21: a server whose start-up N79 question still waits in the queue gets
// it now, taken out of the queue.
func TestN79_AddServerAsksQueuedNow(t *testing.T) {
	m, fa := insecureShell(t)
	if !slices.Equal(m.asks, []int{2}) {
		t.Fatalf("asks %v", m.asks)
	}
	addLineCmd(m, "/add-server ws://lab.example/")
	if !m.asking() || len(m.asks) != 0 || !strings.Contains(bar(m, 200), "connect? y/N") {
		t.Fatalf("asking %v, asks %v, bar %q", m.asking(), m.asks, bar(m, 200))
	}
	keys(settled(m), "y")
	if m.asking() || !slices.Equal(fa.connects, []string{"ws://lab.example/+insecure"}) || len(m.draft) != 0 {
		t.Errorf("asking %v, connects %q, draft %q", m.asking(), fa.connects, string(m.draft))
	}
}

// C6: any other listed server says it is listed, as the sidebar names it,
// adds no row, runs nothing, and moves the view to its first room.
func TestAddServerAlreadyListed(t *testing.T) {
	m, s, fa := addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server wss://home.example")
	if m.notice == nil || m.notice.text.String() != "Home Lab (home.example) is already listed" {
		t.Errorf("notice %+v", m.notice)
	}
	if len(fa.runs) != 0 || m.asking() || len(m.servers) != 2 || len(s.posts) != 0 {
		t.Errorf("runs %d, asking %v, servers %d, posts %q", len(fa.runs), m.asking(), len(m.servers), s.texts())
	}
	first, _ := m.firstRoom(1)
	if m.cur != first || first.srv != 1 {
		t.Errorf("current %+v, want Home Lab's first room %+v", m.cur, first)
	}
	// B5: a success: the line left #general's input and is in its history.
	keys(m, "ctrl+k", "esc")
	m.goTo(roomRef{0, "general"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/add-server wss://home.example"}) {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
}

// fix-already-listed-host (F1): the notice names the listed server's host
// after its title (§3.1), so that two servers with one title can be told
// apart.
func TestAddServerAlreadyListedNamesHost(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server wss://home.example")
	if m.notice == nil || m.notice.text.String() != "Home Lab (home.example) is already listed" {
		t.Errorf("notice %+v, want Home Lab (home.example) is already listed", m.notice)
	}
	if got := bar(m, 100); !strings.Contains(got, "Home Lab (home.example) is already listed") {
		t.Errorf("status bar %q", got)
	}
	if len(fa.runs) != 0 {
		t.Errorf("sign-ins %d, want none", len(fa.runs))
	}
}

// C21 (B10): a listed server connecting, waiting for its server frame,
// signing in, listing, waiting to retry, or closed for good before its
// first sign-in is already listed; one not connected for another reason
// runs its sign-in.
func TestAddServerOtherStates(t *testing.T) {
	for _, st := range []client.State{client.Idle, client.Connecting, client.AwaitServer, client.SigningIn,
		client.Listing, client.Live, client.Backoff, client.Closed} {
		m, _, fa := addShell(t, SignInOutcome{User: ada()})
		feed(m, serverMsg{1, client.StateChanged{State: st}})
		addLineCmd(m, "/add-server home.example")
		if len(fa.runs) != 0 || m.notice == nil || m.notice.text.String() != "Home Lab (home.example) is already listed" {
			t.Errorf("%s: runs %d, notice %+v", st, len(fa.runs), m.notice)
		}
	}
	m := shellWith(Options{}, 100, 24, []Server{{Address: "wss://chat.example/", Session: &client.Session{}},
		{Address: "wss://home.example/", Problem: "the account file is newer"}})
	fa := withAccounts(m, SignInOutcome{Reason: "the account file is newer than this apron-tui"})
	finish(t, m, addLineCmd(m, "/add-server home.example"))
	if len(fa.runs) != 1 || fa.runs[0].addr != "wss://home.example/" {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	if m.notice == nil || m.notice.text.String() != "! the account file is newer than this apron-tui" ||
		string(m.draft) != "/add-server home.example" {
		t.Errorf("notice %+v, draft %q", m.notice, string(m.draft))
	}
}

// addedShell is addShell after /add-server signed in to chat2.example,
// whose rooms have not come yet.
func addedShell(t *testing.T) *Shell {
	t.Helper()
	m, _, _ := addShell(t, SignInOutcome{User: ada()})
	finish(t, m, addLineCmd(m, "/add-server chat2.example"))
	if len(m.servers) != 3 || m.cur != (roomRef{0, "general"}) {
		t.Fatalf("servers %d, current %+v", len(m.servers), m.cur)
	}
	return m
}

// newRooms are chat2.example's rooms arriving.
func newRooms() []tea.Msg {
	return []tea.Msg{
		serverMsg{2, client.ServerChanged{Server: proto.Server{Title: "Second", Capabilities: []string{"rooms"}}}},
		serverMsg{2, client.StateChanged{State: client.Listing}},
		serverMsg{2, client.RoomsListed{Joined: []client.Room{{ID: "lobby", Title: "lobby", Tracked: true}, {ID: "zz", Title: "zz", Tracked: true}}}},
		serverMsg{2, client.StateChanged{State: client.Live}},
	}
}

// lobby is chat2.example's room list holding lobby.
var lobby = []client.Room{{ID: "lobby", Title: "lobby", Tracked: true}}

// C23 (B11): the move waits only for the first room list after the
// sign-in. When that list has no room, or the connection goes live
// without one (N62; so a server without rooms), the view stays, and rooms
// that come later do not take it.
func TestN62_AddServerFollowsOnlyFirstList(t *testing.T) {
	withRooms := serverMsg{2, client.ServerChanged{Server: proto.Server{Title: "Second", Capabilities: []string{"rooms"}}}}
	for _, tc := range []struct {
		name  string
		first []tea.Msg
		later []tea.Msg
	}{
		{"empty list",
			[]tea.Msg{withRooms, serverMsg{2, client.RoomsListed{}}, serverMsg{2, client.StateChanged{State: client.Live}}},
			[]tea.Msg{roomsPut(2, lobby...)},
		},
		{"empty list, then a new connection's",
			[]tea.Msg{withRooms, serverMsg{2, client.RoomsListed{}}, serverMsg{2, client.StateChanged{State: client.Live}}},
			append([]tea.Msg{serverMsg{2, client.StateChanged{State: client.Backoff}}, withRooms}, newRooms()[1:]...),
		},
		{"no rooms",
			[]tea.Msg{serverMsg{2, client.ServerChanged{Server: proto.Server{Title: "Second"}}}, serverMsg{2, client.StateChanged{State: client.Live}}},
			[]tea.Msg{serverMsg{2, client.RoomsListed{Joined: lobby, Partial: true}}},
		},
		{"no rooms, then a server frame with rooms",
			[]tea.Msg{serverMsg{2, client.ServerChanged{Server: proto.Server{Title: "Second"}}}, serverMsg{2, client.StateChanged{State: client.Live}}},
			newRooms(),
		},
		{"live without a list",
			[]tea.Msg{withRooms, serverMsg{2, client.StateChanged{State: client.Live}}},
			append([]tea.Msg{serverMsg{2, client.StateChanged{State: client.Backoff}}}, newRooms()...),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := addedShell(t)
			feed(m, tc.first...)
			feed(m, tc.later...)
			if m.cur != (roomRef{0, "general"}) {
				t.Errorf("current %+v", m.cur)
			}
			if _, ok := m.firstRoom(2); !ok {
				t.Error("chat2.example has no room: the test proves nothing")
			}
		})
	}
}

// C23 (B11): a room list that comes while an overlay, a popup or a
// question is on top moves the view once that closes and the input or
// selection mode is on top again; not while it is open.
func TestAddServerFollowWaitsForOverlay(t *testing.T) {
	for _, tc := range []struct {
		name        string
		open, close func(m *Shell)
	}{
		{"help", func(m *Shell) { keys(m, "f1") }, func(m *Shell) { keys(m, "esc") }},
		{"history", func(m *Shell) { keys(m, "ctrl+r") }, func(m *Shell) { keys(m, "esc") }},
		{"preferences", func(m *Shell) { keys(m, "f2") }, func(m *Shell) { keys(m, "esc") }},
		{"confirm", func(m *Shell) {
			m.ask(&confirmState{question: "really? y/N", short: "really? y/N", no: func() tea.Cmd { return nil }})
		}, func(m *Shell) { keys(m, "n") }},
		{"menu", func(m *Shell) { m.menu = &muteMenu{title: line{glyph("Menu", stBold)}} }, func(m *Shell) { keys(m, "esc") }},
		{"selection mode", func(m *Shell) { keys(m, "esc", "f1") }, func(m *Shell) { keys(m, "esc") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := addedShell(t)
			tc.open(m)
			if m.top() == modeInput || m.top() == modeSelection {
				if m.menu == nil {
					t.Fatalf("nothing open: %v", m.top())
				}
			}
			feed(m, newRooms()...)
			if m.cur != (roomRef{0, "general"}) {
				t.Fatalf("moved under it: %+v", m.cur)
			}
			tc.close(m)
			if m.top() != modeInput && m.top() != modeSelection || m.menu != nil {
				t.Fatalf("still open: %v", m.top())
			}
			if m.cur != (roomRef{2, "lobby"}) {
				t.Errorf("current %+v", m.cur)
			}
		})
	}
}

// C23 (B11), decision 4B: the move that waited under an overlay is not
// the user choosing the new room, though the key that closed the overlay
// was input: the room is not read until the user's next input there.
func TestAddServerFollowAfterOverlayNotChosen(t *testing.T) {
	m := addedShell(t)
	keys(m, "f1")
	feed(m, newRooms()...)
	keys(m, "esc")
	if m.cur != (roomRef{2, "lobby"}) {
		t.Fatalf("current %+v", m.cur)
	}
	if m.chosen || m.inView() {
		t.Errorf("chosen %v, in view %v: the room would be read", m.chosen, m.inView())
	}
}

// C23 (B11): while the move waits under an overlay, the server ending
// without a session still cancels it. (The user's own move cancels it
// when it starts: the switcher and the sidebar cursor are keys of the
// input and selection modes, TestAddServerUserMovedFirst.)
func TestAddServerFollowWaitingCancelled(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  tea.Msg
	}{
		{"signed out", serverMsg{2, client.StateChanged{State: client.SignedOut, Reason: "denied"}}},
		{"closed", serverMsg{2, client.StateChanged{State: client.Closed, Reason: "version"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := addedShell(t)
			keys(m, "f1")
			feed(m, newRooms()...)
			feed(m, tc.end)
			keys(m, "esc")
			// Then rooms again: nothing takes the view.
			feed(m, newRooms()...)
			if m.cur.srv == 2 {
				t.Errorf("current %+v", m.cur)
			}
		})
	}
}

// C12, C13: the new server's rooms are last in the sidebar, and the view
// moves to its first room when it arrives, once.
func TestAddServerFollowsFirstRoom(t *testing.T) {
	m := addedShell(t)
	feed(m, newRooms()...)
	if m.cur != (roomRef{2, "lobby"}) {
		t.Fatalf("current %+v", m.cur)
	}
	if last := m.order[len(m.order)-1].ref; last.srv != 2 {
		t.Errorf("last row %+v", last)
	}
	// Once: a later room does not take the view again.
	m.goTo(roomRef{0, "general"})
	feed(m, serverMsg{2, client.RoomsListed{Joined: []client.Room{{ID: "aa", Title: "aa", Tracked: true}, {ID: "lobby", Title: "lobby", Tracked: true}}}})
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("moved again: %+v", m.cur)
	}
}

// B8 (§3.1): a server may send a server frame without rooms before
// the sign-in and add rooms only in the frame after it; that first frame
// does not end the wait for the first room list.
func TestAddServerFollowsAfterFrameWithoutRooms(t *testing.T) {
	m := addedShell(t)
	feed(m, serverMsg{2, client.ServerChanged{Server: proto.Server{Title: "Second"}}})
	feed(m, newRooms()...)
	if m.cur != (roomRef{2, "lobby"}) {
		t.Fatalf("current %+v", m.cur)
	}
}

// C13: not if the user moved in between: to another room, or into the
// sidebar cursor or the switcher.
func TestAddServerUserMovedFirst(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want roomRef
	}{
		{"next room", []string{"ctrl+n"}, roomRef{0, "ops"}},
		{"switcher", []string{"ctrl+k", "esc"}, roomRef{0, "general"}},
		{"sidebar cursor", []string{"esc", "left", "esc"}, roomRef{0, "general"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := addedShell(t)
			keys(m, tc.keys...)
			cur := m.cur
			feed(m, newRooms()...)
			if m.cur != cur || cur.srv != 0 {
				t.Errorf("current %+v, was %+v", m.cur, cur)
			}
		})
	}
}

// C13 (B8): a room key that moves nothing (the number of the room in
// view) is not the user moving: the view still follows.
func TestAddServerRoomKeyMovesNothing(t *testing.T) {
	m := addedShell(t)
	n := numberAt(m.index(m.cur))
	if n == 0 {
		t.Fatalf("the room in view has no number: %+v", m.cur)
	}
	keys(m, "alt+"+strconv.Itoa(n))
	if m.cur != (roomRef{0, "general"}) || m.top() != modeInput {
		t.Fatalf("moved: %+v, %v", m.cur, m.top())
	}
	feed(m, newRooms()...)
	if m.cur != (roomRef{2, "lobby"}) {
		t.Errorf("current %+v", m.cur)
	}
}

// C25 (B13): after the sign-in, a key that changes the draft, a paste, or
// a send in the room in view ends the wait: the room list that comes
// later moves nothing, and the typed line stays in its room. A key that
// changes nothing in the draft (a cursor key with nothing to move,
// Backspace in an empty input, Esc into the selection mode) does not.
func TestAddServerTypingEndsFollow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		do    func(m *Shell)
		draft string // #general's draft after the list came
		sent  []string
		moves bool
	}{
		{"typed key", func(m *Shell) { keys(m, "h", "i") }, "hi", nil, false},
		{"paste", func(m *Shell) { feed(m, tea.PasteMsg{Content: "hi"}) }, "hi", nil, false},
		{"send", func(m *Shell) {
			// Held before the sign-in, so only Enter comes after it.
			m.draft = []rune("hi")
			keys(m, "enter")
		}, "", []string{"hi"}, false},
		{"cursor key, nothing to move", func(m *Shell) { keys(m, "left", "right") }, "", nil, true},
		{"backspace, empty input", func(m *Shell) { keys(m, "backspace") }, "", nil, true},
		{"esc into selection", func(m *Shell) { keys(m, "esc") }, "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := addShell(t, SignInOutcome{User: ada()})
			finish(t, m, addLineCmd(m, "/add-server chat2.example"))
			if len(m.draft) != 0 || m.cur != (roomRef{0, "general"}) {
				t.Fatalf("draft %q, current %+v", string(m.draft), m.cur)
			}
			tc.do(m)
			feed(m, newRooms()...)
			if moved := m.cur == (roomRef{2, "lobby"}); moved != tc.moves {
				t.Fatalf("current %+v, want moved %v", m.cur, tc.moves)
			}
			if tc.moves {
				m.goTo(roomRef{0, "general"})
				feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
			}
			if string(m.draft) != tc.draft {
				t.Errorf("#general's draft %q, want %q", string(m.draft), tc.draft)
			}
			if !slices.Equal(s.texts(), tc.sent) {
				t.Errorf("sent %q, want %q", s.texts(), tc.sent)
			}
		})
	}
}

// C13 (B8): the view follows only the session /add-server started: when
// that one never starts or ends before its first room, the rooms of a
// later session (a sign-in from its row) do not take the view.
func TestAddServerFollowEndsWithSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		prep func(m *Shell, fa *fakeAccounts)
		end  []tea.Msg
	}{
		{"not connected", func(_ *Shell, fa *fakeAccounts) {
			fa.server = func(addr string) Server { return Server{Address: addr, Problem: "refused"} }
		}, nil},
		{"signed out", nil, []tea.Msg{serverMsg{2, client.StateChanged{State: client.SignedOut, Reason: "denied"}}}},
		{"closed", nil, []tea.Msg{serverMsg{2, client.StateChanged{State: client.Closed}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, fa := addShell(t, SignInOutcome{User: ada()})
			if tc.prep != nil {
				tc.prep(m, fa)
			}
			finish(t, m, addLineCmd(m, "/add-server chat2.example"))
			feed(m, tc.end...)
			// Later, its sign-in from its row: a new session, whose rooms come.
			m.servers[2].session, m.servers[2].signedOut = nil, true
			m.connect(2, Server{Address: "wss://chat2.example/", Session: &client.Session{}})
			feed(m, newRooms()...)
			if m.cur != (roomRef{0, "general"}) {
				t.Errorf("current %+v", m.cur)
			}
		})
	}
}

// C14: /add-server lines are never sent, as a message or a command,
// whatever they hold and however they end.
func TestAddServerNeverSent(t *testing.T) {
	for _, out := range []SignInOutcome{{User: ada()}, {Cancelled: true}, {Reason: "refused"}} {
		for _, line := range []string{"/add-server", "/add-server chat2.example", "/add-server a b", "/add-server home.example"} {
			m, s, fa := addShell(t, out)
			if cmd := addLineCmd(m, line); len(fa.runs) > 0 {
				// The sign-in runs (a notice's timer is not run: it waits).
				finish(t, m, cmd)
			}
			if len(s.posts) != 0 {
				t.Errorf("%q: sent %q", line, s.texts())
			}
		}
	}
}

// C17 (S-M11): a hostile server title in `already listed`, and a hostile
// address typed in the input, reach the screen only through sanitize.
func TestAddServerSanitizes(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, h string) *Shell
		want []string
	}{
		{"listed title", func(t *testing.T, h string) *Shell {
			m, _, _ := addShell(t, SignInOutcome{})
			feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home" + h + "END", Capabilities: []string{"history"}}}})
			addLineCmd(m, "/add-server home.example")
			return m
		}, []string{"Home", "END (home.example) is already listed"}},
		{"typed address", func(t *testing.T, h string) *Shell {
			// Without hostile's CR: a line break makes the line a usage
			// error (TestAddServerLineBreakIsUsage), not an address.
			m, _, _ := addShell(t, SignInOutcome{})
			feed(m, tea.PasteMsg{Content: "/add-server http://x" + strings.ReplaceAll(h, "\r", "") + "END"})
			keys(m, "enter")
			return m
		}, []string{"not an address:", "END"}},
		{"insecure question", func(t *testing.T, h string) *Shell {
			bidi := ""
			if h != "" {
				bidi = "\u202e\u2066"
			}
			m, _, _ := addShell(t, SignInOutcome{})
			feed(m, tea.PasteMsg{Content: "/add-server ws://lab.example/" + bidi + "ab"})
			keys(m, "enter")
			if !m.asking() {
				t.Fatal("did not ask")
			}
			return m
		}, []string{"insecure connection to ws://lab.example/"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain := screen(tc.run(t, ""))
			for _, w := range tc.want {
				if !strings.Contains(ansi.Strip(plain), w) {
					t.Errorf("%q not on screen:\n%s", w, ansi.Strip(plain))
				}
			}
			s := screen(tc.run(t, hostile.All))
			hostile.Check(t, tc.name, s, hostile.Styles(plain))
			for _, w := range tc.want {
				if !strings.Contains(ansi.Strip(s), w) {
					t.Errorf("hostile: %q not on screen:\n%s", w, ansi.Strip(s))
				}
			}
		})
	}
}

// The status bar's outcomes of /add-server (UX-4), C2, C6, C7, C10.
func TestAddServerGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  SignInOutcome
		line string
		keys []string
		run  bool // the sign-in runs
	}{
		{"usage", SignInOutcome{}, "/add-server", nil, false},
		{"not-an-address", SignInOutcome{}, "/add-server http://chat2.example", nil, false},
		{"listed", SignInOutcome{}, "/add-server home.example", nil, false},
		{"insecure", SignInOutcome{}, "/add-server ws://lab.example/ws", nil, false},
		{"insecure-no", SignInOutcome{}, "/add-server ws://lab.example/ws", []string{"n"}, false},
		{"failed", SignInOutcome{Reason: "connection refused"}, "/add-server chat2.example", nil, true},
		{"cancelled", SignInOutcome{Cancelled: true}, "/add-server chat2.example", nil, true},
		{"signed-in", SignInOutcome{User: ada(), Notes: []string{"a", "b"}}, "/add-server chat2.example", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 12)
			withAccounts(m, tc.out)
			cmd := addLineCmd(m, tc.line)
			if tc.run {
				finish(t, m, cmd)
			}
			keys(settled(m), tc.keys...)
			checkGrid(t, m, 100, 12)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C8, C10 (B5, B6; review C1, P3): a yes to the question asked again where
// the UI has no Accounts to connect with is a failure that says why in the
// status bar, as runSignIn does, keeps the line, and leaves no yes held.
func TestAddServerAskAgainNoAccounts(t *testing.T) {
	m, _ := outShell(Options{}, 100, 24)
	m.addServer(Server{Address: "ws://lab.example/", Ask: true})
	m.nextAsk()
	keys(settled(m), "n")
	addLineCmd(m, "/add-server ws://lab.example/")
	keys(settled(m), "y")
	want := "! signing in from here is not available: run apron-tui login ws://lab.example/"
	if m.notice == nil || m.notice.text.String() != want {
		t.Errorf("notice %+v, want %q", m.notice, want)
	}
	if string(m.draft) != "/add-server ws://lab.example/" || len(m.historyHere()) != 0 || m.servers[2].insecureYes {
		t.Errorf("draft %q, history %q, yes held %v", string(m.draft), m.historyHere(), m.servers[2].insecureYes)
	}
}

// C4, C5 (B3; review C2): a yes to the question asked again whose stored
// account is gone leaves the server signed out, so its sign-in runs, as
// for a signed-out server, with the yes passed on (no "not connected").
func TestAddServerAskAgainYesSignedOut(t *testing.T) {
	m, fa := insecureShell(t)
	fa.server = func(addr string) Server { return Server{Address: addr} }
	m.nextAsk()
	keys(settled(m), "n")
	addLineCmd(m, "/add-server ws://lab.example/")
	cmd := keys(settled(m), "y")
	if m.notice != nil {
		t.Errorf("notice %q", m.notice.text)
	}
	if len(fa.runs) != 1 || fa.runs[0].addr != "ws://lab.example/" || !fa.runs[0].insecure {
		t.Fatalf("sign-ins %+v", fa.runs)
	}
	fa.server = nil
	finish(t, m, cmd)
	if m.servers[2].session == nil || m.servers[2].signedOut || len(m.draft) != 0 || len(m.servers) != 3 {
		t.Errorf("server %+v, draft %q", m.servers[2], string(m.draft))
	}
	if m.notice == nil || m.notice.text.String() != "signed in as Ada (@ada)" {
		t.Errorf("notice %+v", m.notice)
	}
}

// C5, C7 (B4, as amended to follow #145): /add-server's N79 questions,
// sign in? for a new address and connect? asked again, ignore keys for
// their first 500 ms, as every N79 question does (B8 of M2.3d2). So where
// return_key = "lf" and Return arrives as \r\n, its \n answers nothing,
// even one later than crlfWindow, which key does not drop.
func TestN79_AddServerQuestionsSettle(t *testing.T) {
	m, fa := insecureShell(t)
	m.nextAsk()
	keys(settled(m), "n") // the start's question
	addLineCmd(m, "/add-server ws://lab.example/")
	keys(m, "y")
	step(m, 499*time.Millisecond)
	keys(m, "y")
	if !m.asking() || len(fa.connects) != 0 {
		t.Fatalf("connect? answered in the first 500 ms: asking %v, connects %q", m.asking(), fa.connects)
	}
	step(m, time.Millisecond)
	keys(m, "y")
	if m.asking() || !slices.Equal(fa.connects, []string{"ws://lab.example/+insecure"}) {
		t.Errorf("connect? after 500 ms: asking %v, connects %q", m.asking(), fa.connects)
	}

	m, _, fa = addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server ws://lab2.example/ws")
	keys(m, "n")
	step(m, 499*time.Millisecond)
	keys(m, "y")
	if !m.asking() || len(fa.runs) != 0 || m.notice != nil {
		t.Fatalf("sign in? answered in the first 500 ms: asking %v, runs %d, notice %+v", m.asking(), len(fa.runs), m.notice)
	}
	step(m, time.Millisecond)
	keys(m, "n")
	if m.asking() || m.notice == nil || m.notice.text.String() != "not connected: "+insecureNo {
		t.Errorf("sign in? after 500 ms: asking %v, notice %+v", m.asking(), m.notice)
	}

	m, _, fa = addShell(t, SignInOutcome{User: ada()})
	m.returnSet = returnLF
	addLineCmd(m, "/add-server ws://lab3.example/ws")
	m.View()
	step(m, 100*time.Millisecond) // past crlfWindow, as on a slow Pi
	keys(m, "ctrl+j")
	if !m.asking() || m.notice != nil {
		t.Fatalf("the \\n of \\r\\n answered: asking %v, notice %+v", m.asking(), m.notice)
	}
	step(m, 400*time.Millisecond)
	keys(m, "ctrl+j") // a Return of its own: no
	if m.asking() || m.notice == nil || m.notice.text.String() != "not connected: "+insecureNo || len(fa.runs) != 0 {
		t.Errorf("a later \\n: asking %v, notice %+v, runs %d", m.asking(), m.notice, len(fa.runs))
	}
}

// C4 (B3, with #145's B10 of M2.3d2): /add-server to a listed signed-out
// server signs in as Enter on its row does, so a sign-in as another user
// drops the old user's queued messages, with the notice that says so,
// and the line still leaves the input.
func TestAddServerSignedOutOtherUser(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	s := &m.servers[1]
	s.session, s.youID = ended(t, "wss://home.example/"), "bob"
	s.outbox = []client.OutboxEntry{denied(post(7, "from before", client.Sending))}
	fa.server = func(addr string) Server {
		n, err := client.New(client.Config{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		return Server{Address: addr, Session: n}
	}
	finish(t, m, addLineCmd(m, "/add-server home.example"))
	const note = "1 queued message of @bob was dropped: signed in as another user"
	var got []string
	if p := m.panes[m.cur]; p != nil {
		for _, o := range p.own {
			got = append(got, o.text)
		}
	}
	for _, n := range m.pending {
		got = append(got, n.text)
	}
	if len(s.outbox) != 0 || !slices.Contains(got, note) {
		t.Errorf("outbox %+v, notices %q", s.outbox, got)
	}
	if m.notice == nil || m.notice.text.String() != "signed in as Ada (@ada) · 1 notice" || len(m.draft) != 0 {
		t.Errorf("notice %+v, draft %q", m.notice, string(m.draft))
	}
}

// C9 (B5): an /add-server line typed on a signed-out server's own row,
// that signs in to it as another user, is saved in the new user's input
// history, not in the old user's.
func TestAddServerOtherUserHistory(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	s := &m.servers[1]
	s.session, s.youID = ended(t, "wss://home.example/"), "bob"
	fa.server = func(addr string) Server {
		n, err := client.New(client.Config{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		return Server{Address: addr, Session: n}
	}
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
	finish(t, m, addLineCmd(m, "/add-server home.example"))
	const line = "/add-server home.example"
	bob := m.history.list(histKey{"wss://home.example/", "bob", ""})
	ada := m.history.list(histKey{"wss://home.example/", "ada", ""})
	if slices.Contains(bob, line) || !slices.Equal(ada, []string{line}) {
		t.Errorf("@bob's history %q, @ada's %q", bob, ada)
	}
}

// N118 (B5): an /add-server line typed on a signed-out server's own row,
// that signs in to it as a guest, is not saved in the input history: the
// guest is named only by the session's SignedIn, which comes later, and
// the old user's history is not the guest's.
func TestN118_AddServerGuestLineNotSaved(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada(), Guest: true})
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	s := &m.servers[1]
	s.session, s.youID = ended(t, "wss://home.example/"), "bob"
	fa.server = func(addr string) Server {
		n, err := client.New(client.Config{Address: addr})
		if err != nil {
			t.Fatal(err)
		}
		return Server{Address: addr, Session: n}
	}
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
	finish(t, m, addLineCmd(m, "/add-server home.example"))
	const line = "/add-server home.example"
	for _, u := range []string{"bob", "ada", ""} {
		if h := m.history.list(histKey{"wss://home.example/", u, ""}); slices.Contains(h, line) {
			t.Errorf("saved for %q: %q", u, h)
		}
	}
	if len(m.draft) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
}

// B5, B6: a sign-in that succeeds, but whose server then cannot start
// (Connect's problem: an unreadable state, say), is a failure, as
// askConnect's yes that cannot connect: the problem in the status bar,
// the line kept and not saved. The new server is listed with its
// problem, so the line, run again, signs in to it (B3, B10).
func TestAddServerSignedInNotConnected(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	fa.server = func(addr string) Server { return Server{Address: addr, Problem: "state not readable"} }
	finish(t, m, addLineCmd(m, "/add-server chat2.example"))
	if m.notice == nil || m.notice.text.String() != "! state not readable" {
		t.Errorf("notice %+v", m.notice)
	}
	if string(m.draft) != "/add-server chat2.example" || len(m.historyHere()) != 0 {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	if len(m.servers) != 3 || m.servers[2].problem != "state not readable" {
		t.Fatalf("servers %+v", m.servers)
	}
	if m.following {
		t.Error("still waiting for the first room of a server that did not start")
	}
}

// fix-already-listed-host (F1 to F3): a title that shows is followed by
// the host, with a port that is not the default; no title that shows, and
// the address is the name, its host once.
func TestAddServerAlreadyListedHostForms(t *testing.T) {
	for _, tc := range []struct{ name, title, addr, line, want string }{
		{"port", "Lab", "wss://home.example:8443/", "/add-server wss://home.example:8443", "Lab (home.example:8443) is already listed"},
		{"untitled", "", "wss://home.example/", "/add-server home.example", "home.example is already listed"},
		{"controls only", "\x1b[31m\u202e\x07", "wss://home.example/", "/add-server home.example", "home.example is already listed"},
		{"hostile title", "Lab\x1b]0;x\x07\u202e", "wss://home.example/", "/add-server home.example", "Lab (home.example) is already listed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, fa := addShell(t, SignInOutcome{User: ada()})
			i := slices.IndexFunc(m.servers, func(s server) bool { return s.addr == "wss://home.example/" })
			if i < 0 {
				t.Fatal("no home.example server")
			}
			m.servers[i].title, m.servers[i].addr = tc.title, tc.addr
			addLineCmd(m, tc.line)
			if len(fa.runs) != 0 || len(m.servers) != 2 || m.notice == nil {
				t.Fatalf("runs %d, servers %d, notice %v", len(fa.runs), len(m.servers), m.notice)
			}
			got := m.notice.text.String()
			if got != tc.want {
				t.Errorf("notice %q, want %q", got, tc.want)
			}
			if j := strings.IndexFunc(got, unsafeRune); j >= 0 {
				t.Errorf("control at %d in %q", j, got)
			}
			if !strings.Contains(bar(m, 100), got) {
				t.Errorf("bar %q lacks %q", bar(m, 100), got)
			}
		})
	}
}

// fix-already-listed-host: two servers with one title, each named by
// /add-server, give two notices, told apart by the host (§3.1, N78).
func TestAddServerAlreadyListedSameTitle(t *testing.T) {
	m, _, fa := addShell(t, SignInOutcome{User: ada()})
	m.servers[0].title = "Home Lab"
	var got []string
	for _, line := range []string{"/add-server chat.example", "/add-server home.example"} {
		addLineCmd(m, line)
		if m.notice == nil {
			t.Fatalf("%s: no notice", line)
		}
		got = append(got, m.notice.text.String())
	}
	want := []string{"Home Lab (chat.example) is already listed", "Home Lab (home.example) is already listed"}
	if !slices.Equal(got, want) {
		t.Errorf("notices %q, want %q", got, want)
	}
	if len(fa.runs) != 0 || len(m.servers) != 2 {
		t.Errorf("sign-ins %d, servers %d", len(fa.runs), len(m.servers))
	}
}

// fix-already-listed-host (F3, C4): a titled server's host reaches the
// notice only through sanitize, also when its address is hostile and does
// not parse (host's addr.Label fallback): no control, ESC, C1 or bidi
// control survives, and the query is left out.
func TestAddServerAlreadyListedHostileHost(t *testing.T) {
	for _, addr := range []string{
		"wss://ho\x1b]0;x\x07st\u202e.example/?token=secret",
		"wss://home\u0085\u2066.example:8443/\x9b31m?token=secret",
		"\x1b[2J\u202dhome.example?token=secret",
	} {
		s := server{title: "Lab\x1b[31m\u202e", addr: addr}
		got := s.nameWithHost(maxHost).String()
		if !strings.HasPrefix(got, "Lab (") || !strings.HasSuffix(got, ")") {
			t.Errorf("%q: name %q, want Lab (<host>)", addr, got)
		}
		if j := strings.IndexFunc(got, unsafeRune); j >= 0 || strings.Contains(got, "\x1b") {
			t.Errorf("%q: control at %d in %q", addr, j, got)
		}
		if strings.Contains(got, "secret") {
			t.Errorf("%q: query in %q", addr, got)
		}
		m, _, _ := addShell(t, SignInOutcome{User: ada()})
		m.say(got+" is already listed", stPlain)
		if b := bar(m, 200); !strings.Contains(b, got) || strings.IndexFunc(b, unsafeRune) >= 0 {
			t.Errorf("%q: bar %q", addr, b)
		}
	}
}

// The UI's ws:// questions name the server without its query, and its
// "run apron-tui login" commands show ?… in the query's place with the
// note (fix-address-secret-query-labels, found by the code and spec
// reviews): the query may be a secret.
func TestAddServerHidesAddressQuery(t *testing.T) {
	const secret = "s3cret"
	const note = "(the address's query is hidden: type it in place of ?…)"
	m, _, _ := addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server ws://lab.example/ws?key="+secret)
	if b := bar(m, 300); !strings.Contains(b, "insecure connection to ws://lab.example/ws: sign in? y/N") || strings.Contains(b, secret) {
		t.Errorf("sign-in question: %q", b)
	}

	m, _ = outShell(Options{}, 300, 24)
	m.addServer(Server{Address: "ws://lab.example/?key=" + secret, Ask: true})
	m.nextAsk()
	if b := bar(m, 300); !strings.Contains(b, "insecure connection to ws://lab.example/: connect? y/N") || strings.Contains(b, secret) {
		t.Errorf("connect question: %q", b)
	}
	keys(settled(m), "n")
	addLineCmd(m, "/add-server ws://lab.example/?key="+secret)
	keys(settled(m), "y")
	want := "! signing in from here is not available: run apron-tui login ws://lab.example/?… " + note
	if m.notice == nil || m.notice.text.String() != want {
		t.Errorf("notice %+v, want %q", m.notice, want)
	}

	m, _ = outShell(Options{}, 300, 24)
	addLineCmd(m, "/add-server wss://lab.example/?key="+secret)
	if m.notice == nil || m.notice.text.String() != "! signing in from here is not available: run apron-tui login wss://lab.example/?… "+note {
		t.Errorf("notice %+v", m.notice)
	}

	// The welcome screen says it under the field, not in the bar.
	m = shellWith(Options{}, 300, 18, nil)
	keys(m, typed("wss://lab.example/?key="+secret)...)
	keys(m, "enter")
	want = "signing in from here is not available: run apron-tui login wss://lab.example/?… " + note
	if !m.welcome || len(m.welcomeSays) != 1 || m.welcomeSays[0] != want {
		t.Errorf("welcome %v, says %q, want %q", m.welcome, m.welcomeSays, want)
	}
	// The field above still holds what was typed, secret and all.
	v := ansi.Strip(screen(m))
	_, says, ok := strings.Cut(v, "not available")
	if !ok || !strings.Contains(says, "login wss://lab.example/?…") || strings.Contains(says, secret) {
		t.Errorf("welcome screen:\n%s", v)
	}
}

// M3.1b1 B4: a successful /add-server with spaces or a line break at its
// end leaves the input as one without them does, and the history saves
// the line without them.
func TestAddServerTrailingSpaceClears(t *testing.T) {
	for _, line := range []string{"/add-server chat2.example ", "/add-server chat2.example\n "} {
		m, _, fa := addShell(t, SignInOutcome{User: ada()})
		m.draft = []rune(line)
		finish(t, m, keys(m, "enter"))
		if len(fa.runs) != 1 || len(m.servers) != 3 {
			t.Fatalf("%q: sign-ins %+v, servers %d", line, fa.runs, len(m.servers))
		}
		if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/add-server chat2.example"}) {
			t.Errorf("%q: draft %q, history %q", line, string(m.draft), m.historyHere())
		}
	}
}
