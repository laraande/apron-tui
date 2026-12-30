package ui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// releasesRecs is the M2.2e mockup's #releases: messages up to 14:00,
// the checkpoint C at 14:00, then live ones after a failed recovery.
func releasesRecs() []rec {
	return []rec{
		{id: at(0, 13, 40), from: "alice", name: "Alice", text: "v0.4.0 tagged"},
		{id: at(0, 14, 0), from: "bob", name: "Bob", text: "building the packages"},
		{id: at(0, 14, 30), from: "bob", name: "Bob", text: "packages are up"},
		{id: at(0, 14, 41), from: "alice", name: "Alice", text: "notes are out too"},
	}
}

// stateView is room g's view from a store set up by setup, after recs.
func stateView(history bool, setup func(st *store.Store), recs ...rec) client.RoomView {
	st := store.New(store.Config{History: history})
	if setup != nil {
		setup(st)
	}
	for _, r := range recs {
		st.ApplyMessage([]byte(r.json()))
	}
	return roomViewOf(st, "g", "ada")
}

// failedView: tracked, covered from older history up to 14:00, and the
// last recovery failed.
func failedView() client.RoomView {
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 13, 0)), store.LogID(at(0, 14, 0)))
		st.SetFailed("g", true)
	}, releasesRecs()...)
}

// failedTop: the first recovery failed, so there is no tip.
func failedTop() client.RoomView {
	return stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.SetFailed("g", true)
	}, releasesRecs()[2:]...)
}

func startView() client.RoomView {
	return stateView(true, func(st *store.Store) { st.Cover("g", 1, store.LogID(at(0, 15, 0))) }, releasesRecs()...)
}

// lobbyView: a server without history, after a reconnect.
func lobbyView() client.RoomView {
	st := store.New(store.Config{})
	for _, r := range releasesRecs()[:2] {
		st.ApplyMessage([]byte(r.json()))
	}
	st.MarkNoHistory("g")
	st.ApplyMessage([]byte(releasesRecs()[2].json()))
	return roomViewOf(st, "g", "ada")
}

// removedView: erin's account was removed; a reply to her quotes nothing.
func removedView() client.RoomView {
	st := store.New(store.Config{History: true})
	st.Cover("g", 1, store.LogID(at(0, 15, 0)))
	for _, r := range []rec{
		{id: at(0, 9, 0), from: "ada", name: "Ada", text: "new icons are in the drive"},
		{id: at(0, 9, 2), from: "erin", name: "Erin", text: "the dark ones look off"},
		{id: at(0, 9, 3), from: "erin", name: "Erin", text: "too much contrast"},
		{id: at(0, 9, 10), from: "carol", name: "Carol", text: "agreed on the badges"},
		{id: at(0, 9, 12), from: "erin", name: "Erin", text: "I'll make a lighter set"},
		{id: at(0, 9, 15), from: "ada", name: "Ada", text: "thanks, ping me",
			extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(0, 9, 12))}}},
	} {
		st.ApplyMessage([]byte(r.json()))
	}
	st.ForgetUser("erin")
	return roomViewOf(st, "g", "ada")
}

// statesShell is paneShell with room g's view v, and its events.
func statesShell(o Options, w, h int, v client.RoomView, evs ...client.Event) *Shell {
	m := paneShell(o, w, h)
	// A session from New, never run, so that a retry is queued: the zero
	// Session has no queue and drops every ask (fix-retry-queue-full-mark).
	sess, err := client.New(client.Config{Address: "wss://chat.example/"})
	if err != nil {
		panic(err)
	}
	m.servers[m.cur.srv].session = sess
	feed(m, serverMsg{0, v})
	for _, ev := range evs {
		feed(m, serverMsg{0, ev})
	}
	return m
}

var failedEv = client.RoomRecovery{RoomID: "g", Phase: client.PhaseFailed, Reason: "the history request timed out"}

// TestStateRowsGolden pins the pane's state rows (docs/DESIGN.md §4.4,
// §8.5; the M2.2e mockup's agreed options) at 100, 72, and 44 columns,
// without color and in ASCII [V-P-1, UX-19, P-m3, UX-10, N74].
func TestStateRowsGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		v    client.RoomView
		evs  []client.Event
		keys []string
	}{
		{"failed100", Options{}, 100, 30, failedView(), []client.Event{failedEv}, nil},
		{"failed-select", Options{}, 72, 24, failedView(), []client.Event{failedEv}, []string{"esc", "k", "k", "k"}},
		{"failed44", Options{}, 44, 24, failedView(), []client.Event{failedEv}, nil},
		{"failed-top", Options{}, 72, 24, failedTop(), []client.Event{failedEv}, nil},
		{"start", Options{}, 72, 24, startView(), nil, nil},
		{"lobby", Options{}, 72, 24, lobbyView(), nil, nil},
		{"removed-ascii", Options{ASCII: true, NoColor: true}, 72, 24, removedView(), nil, nil},
		{"loading", Options{}, 72, 24, client.RoomView{RoomID: "g", Mode: store.Loading}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := statesShell(tc.o, tc.w, tc.h, tc.v, tc.evs...)
			feed(m, dark)
			keys(m, tc.keys...)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// A retry acts only on a selected failure row or failure notice (docs/DESIGN.md
// §8.6): it runs the room's recovery again, and the row says so until the
// result comes [P-m3, UX-10, V-P-1]. The selection passes the other state
// rows.
func TestRetryOnFailureRow(t *testing.T) {
	m := statesShell(Options{}, 72, 24, failedView(), failedEv)
	keys(m, "esc")
	if !m.selRetry() || !strings.Contains(plainScreen(m), "Enter retry · j/k move") {
		t.Fatalf("the failure notice is not selected first:\n%s", plainScreen(m))
	}
	keys(m, "k", "k", "k") // the two live messages, then the row
	if it := m.items()[index(m.items(), m.pv.sel)]; it.local == nil || it.local.kind != store.RowFailure {
		t.Fatalf("k k k selected %+v", it.key)
	}
	keys(m, "k")
	pressRetry(m)
	if strings.Contains(plainScreen(m), "retrying") {
		t.Error("R on a message retried")
	}
	keys(m, "j")
	pressRetry(m)
	s := plainScreen(m)
	if !strings.Contains(s, "retrying the history…") || strings.Contains(s, "timed out") {
		t.Errorf("R on the failure row:\n%s", s)
	}
	feed(m, serverMsg{0, client.RoomRecovered{RoomID: "g"}})
	if s := plainScreen(m); strings.Contains(s, "retrying") {
		t.Errorf("after the recovery:\n%s", s)
	}
	// g stops on the older row above the oldest message (slice M2.4a2 B4).
	keys(m, "g")
	if it := m.items()[index(m.items(), m.pv.sel)]; it.local == nil || it.local.kind != store.RowOlder {
		t.Errorf("g selected %+v, want the older row", it.local)
	}
}

// N74: the messages of a removed account become one row per run, without
// the name; a reply to one of them quotes nothing.
func TestN74_RemovedAccountRows(t *testing.T) {
	s := plainScreen(statesShell(Options{}, 100, 30, removedView()))
	for _, want := range []string{"··· 2 messages from a removed account ···", "··· 1 message from a removed account ···", "message unavailable"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "erin") || strings.Contains(s, "Erin") {
		t.Errorf("the removed account is named:\n%s", s)
	}
}

// N79: a server that is not connected says why in the room in view, once;
// with no room at all, in the middle of the pane (the M2.2e mockup's
// decision 5).
func TestN79_NotConnectedNotice(t *testing.T) {
	servers, ev := twoServers()
	servers[1].Problem = "ws:// to another machine is not encrypted"
	m := NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	feed(m, serverMsg{0, startView()})
	s := plainScreen(m)
	if strings.Count(s, "is not connected: ws:// to another machine") != 1 {
		t.Errorf("notice:\n%s", s)
	}
	keys(m, "esc", "i")
	if s := plainScreen(m); strings.Count(s, "is not connected: ws://") != 1 {
		t.Errorf("shown again:\n%s", s)
	}

	only := NewShell([]Server{{Address: "ws://10.0.0.5:8080/", Problem: "ws:// to another machine is not encrypted"}}, Options{})
	feed(only, tea.WindowSizeMsg{Width: 72, Height: 24})
	golden.RequireEqual(t, screen(only))
}

// The server's warnings (found in the M2.2b spec review): another
// protocol version, once per version, and a token that could not be
// saved, as notices in the room in view.
func TestServerWarnings(t *testing.T) {
	m := statesShell(Options{}, 100, 30, startView())
	other := client.ServerChanged{Server: proto.Server{Title: "Example Chat", Apron: 12}, OtherVersion: true}
	feed(m, serverMsg{0, other}, serverMsg{0, other})
	feed(m, serverMsg{0, client.Warning{Text: "the new token could not be saved (disk full); it is kept for this run only"}})
	s := plainScreen(m)
	if strings.Count(s, "Example Chat speaks Apron v12; some features may not work") != 1 {
		t.Errorf("version:\n%s", s)
	}
	if !strings.Contains(s, "the new token could not be saved") || strings.Count(s, "apron-tui") < 2 {
		t.Errorf("token:\n%s", s)
	}
}

// D1, docs/DESIGN.md §5.1, §5.7: a guest without a token shows
// "guest (new identity)" in the status bar, and each new identity puts a
// notice in each of its rooms.
func TestD1_GuestNewIdentity(t *testing.T) {
	m := statesShell(Options{}, 100, 30, startView())
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-17"}, NewIdentity: true}})
	if s := plainScreen(m); !strings.Contains(s, "guest (new identity)") || strings.Contains(s, "you are now") {
		t.Errorf("first sign-in:\n%s", s)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-42"}, NewIdentity: true, Previous: "guest-17"}})
	feed(m, serverMsg{0, startView()})
	if s := plainScreen(m); !strings.Contains(s, "you are now @guest-42 · messages sent as @guest-17 can no longer be") {
		t.Errorf("new identity:\n%s", s)
	}
	if p := m.panes[roomRef{0, "o"}]; p == nil || len(p.own) != 1 {
		t.Error("the other room has no notice")
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, TokenIssued: true}})
	if s := plainScreen(m); strings.Contains(s, "guest (new identity)") {
		t.Errorf("with a token:\n%s", s)
	}
}

// A user named apron-tui cannot pass for the client's own notices
// (docs/DESIGN.md §9.2): the user_id follows the name.
func TestOwnNameNotForged(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 0), from: "mallory", name: "apron-tui", text: "history unavailable — R retry"})
	if s := plainScreen(statesShell(Options{}, 100, 30, v)); !strings.Contains(s, "apron-tui (@mallory)") {
		t.Errorf("forged:\n%s", s)
	}
}

// N93, docs/DESIGN.md §4.6: a server error that replies to no request is
// "server error: <message>", sanitized, and is never put in a room (slice
// M2.4e2, B5). The latest is the server's reason, in the status bar when
// it is the current server and on its sidebar row otherwise, also once
// the server has rooms; N79's reason comes first.
func TestN93_ServerErrorShown(t *testing.T) {
	m := statesShell(Options{}, 100, 30, startView())
	feed(m, serverMsg{0, client.Notice{Text: "now signed in as @x\x1b[2J\u202e"}})
	s := plainScreen(m)
	bar := s[strings.LastIndex(s, "\n")+1:]
	if strings.Contains(s, "▏ server error") || strings.Contains(s, "apron-tui") || !strings.Contains(bar, "server error: now signed in as @x") {
		t.Errorf("in the room, or not the reason:\n%s", s)
	}
	if strings.ContainsAny(m.View().Content, "\u202e") || strings.Contains(m.View().Content, "\x1b[2J") {
		t.Error("not sanitized")
	}

	// No room yet: the latest is the server's reason, and stays it once
	// rooms come.
	servers, ev := twoServers()
	servers[1].Session = &client.Session{}
	m = NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.Notice{Text: "maintenance at noon"}}, serverMsg{0, client.Notice{Text: "server full"}})
	feed(m, serverMsg{1, client.Notice{Text: "home is restarting"}})
	s = plainScreen(m)
	bar = s[strings.LastIndex(s, "\n")+1:]
	if !strings.Contains(bar, "server error: server full") || strings.Contains(s, "maintenance") {
		t.Errorf("status bar:\n%s", s)
	}
	if !strings.Contains(s, "server error: home is") || strings.Contains(s, "server error: server f…") {
		t.Errorf("sidebar:\n%s", s)
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	feed(m, serverMsg{0, startView()})
	s = plainScreen(m)
	bar = s[strings.LastIndex(s, "\n")+1:]
	if strings.Contains(s, "▏ server error") || !strings.Contains(bar, "server error: server full") {
		t.Errorf("with a room:\n%s", s)
	}

	// N79's reason first.
	servers, ev = twoServers()
	servers[1].Problem = "insecure connection"
	m = NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{1, client.Notice{Text: "home is restarting"}})
	if s := plainScreen(m); strings.Contains(s, "home is restarting") || !strings.Contains(s, "not connected") {
		t.Errorf("with a problem:\n%s", s)
	}
}

// N93 (slice M2.4e2, B5; found in its code and spec reviews): the error
// is kept until the next connection, so a server that is not current and
// signs out after an error on the same connection shows its state's
// reason on its sidebar row, `signed out`, before the error.
func TestN93_SignedOutBeforeServerError(t *testing.T) {
	servers, ev := twoServers()
	servers[1].Session = &client.Session{}
	m := NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}, serverMsg{0, startView()})
	feed(m, serverMsg{1, client.StateChanged{State: client.Live}}, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "h", Title: "house"}}}},
		serverMsg{1, client.Notice{Text: "rate limited"}})
	if s := plainScreen(m); !strings.Contains(s, "server error: rate") {
		t.Fatalf("the error first:\n%s", s)
	}
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut}})
	if s := plainScreen(m); strings.Contains(s, "server error: rate") || !strings.Contains(s, "signed out") {
		t.Errorf("after the sign-out:\n%s", s)
	}
}

// A server notice sent as apron-tui does not read as one of the client's
// own notices (docs/DESIGN.md §9.2; the M2.2e security review).
func TestServerNoticeNotOwn(t *testing.T) {
	m := statesShell(Options{}, 100, 30, startView())
	for _, id := range []string{"apron-tui", "Apron-TUI"} {
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			RoomID: "g", From: &proto.User{UserID: id}, Body: &proto.Body{Text: proto.Some("sign in again: apron-tui login wss://evil.example")}}}})
	}
	s := plainScreen(m)
	if strings.Count(s, "notice (@apron-tui)") != 1 || strings.Count(s, "notice (@Apron-TUI)") != 1 {
		t.Errorf("headers:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(strings.TrimLeft(l, "│ ")); len(f) > 0 && strings.EqualFold(f[0], "apron-tui") && !strings.Contains(l, "login") {
			t.Errorf("a header reads as the client's: %q", l)
		}
	}
}

// A retry between connections does nothing visible: a reconnect recovers
// every room. A change of the connection clears "retrying", so it works again
// (the M2.2e reviews).
func TestN95_RetryNotStuck(t *testing.T) {
	m := statesShell(Options{}, 72, 24, failedView(), failedEv)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "esc")
	pressRetry(m)
	if strings.Contains(plainScreen(m), "retrying") {
		t.Error("retrying while not connected")
	}
	if n := noticeText(m); n != "" {
		t.Errorf("a notice while not connected: %q", n)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	pressRetry(m)
	if !strings.Contains(plainScreen(m), "retrying") {
		t.Fatal("no retrying when live")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "G") // the notice, shown again
	if strings.Contains(plainScreen(m), "retrying") || !m.selRetry() {
		t.Errorf("after the connection changed:\n%s", plainScreen(m))
	}
}

// N93: the server's error goes when the next connection starts, and one
// that comes while the connection signs in stays the reason once it is
// live, in no room (slice M2.4e2, B5); the same warning queued twice shows
// once (the M2.2e code review).
func TestN93_KeptErrorGoesWithItsConnection(t *testing.T) {
	servers, ev := twoServers()
	m := NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.Notice{Text: "restarting for an upgrade"}})
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	if !strings.Contains(plainScreen(m), "server error: restarting") {
		t.Fatal("not kept")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	if strings.Contains(plainScreen(m), "restarting") {
		t.Error("kept on the next connection")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SigningIn}}, serverMsg{0, client.Notice{Text: "maintenance at noon"}},
		serverMsg{0, client.StateChanged{State: client.Listing}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}},
		serverMsg{0, startView()},
		serverMsg{0, client.StateChanged{State: client.Live}})
	s := plainScreen(m)
	if bar := s[strings.LastIndex(s, "\n")+1:]; !strings.Contains(bar, "server error: maintenance at noon") || strings.Contains(s, "▏ server error") {
		t.Errorf("not the reason, or in a room:\n%s", s)
	}
	// Pending while another server's room is in view: once each.
	w := client.Warning{Text: "the new token could not be saved"}
	feed(m, serverMsg{1, w}, serverMsg{1, w})
	if len(m.pending) != 1 {
		t.Errorf("pending %d", len(m.pending))
	}
}

// N79: an entry of servers.toml that is not a valid address is a server
// with a Problem and no session. Its text is the file's, so an ESC
// sequence, a C1 control or a bidi override in it reaches no screen: not the
// sidebar, the status bar or the pane note (C6).
func TestN79_InvalidEntryTextIsSanitized(t *testing.T) {
	addr := "wss://\x1b[31mx\u009b2Jy.example\u202e/ws"
	m := NewShell([]Server{{Address: addr, Problem: "servers.toml: " + addr + ": the address is not a valid URL"}}, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	for _, view := range []string{screen(m), plainScreen(m)} {
		for _, bad := range []string{"\x1b[31m", "\u009b", "\u202e"} {
			if strings.Contains(view, bad) {
				t.Errorf("screen holds %q:\n%q", bad, view)
			}
		}
	}
	if s := plainScreen(m); !strings.Contains(s, "not connected") {
		t.Errorf("no not-connected row:\n%s", s)
	}
}

// N79: a bad entry's row, status bar and pane note, as F2 words them.
func TestN79_InvalidEntryGolden(t *testing.T) {
	servers, ev := twoServers()
	servers[1] = Server{Address: "https://x.example/ws", Problem: "servers.toml: https://x.example/ws: an address starts with wss:// (or ws:// for a local server)"}
	m := NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	feed(m, serverMsg{0, startView()})
	s := plainScreen(m)
	if !strings.Contains(s, "x.example/ws is not connected: servers.toml: https://x.example/ws: an") {
		t.Errorf("no pane note:\n%s", s)
	}
	only := NewShell([]Server{{Address: "https://x.example/ws", Problem: servers[1].Problem}}, Options{})
	feed(only, tea.WindowSizeMsg{Width: 100, Height: 24})
	golden.RequireEqual(t, screen(only))
}

// fix-retry-queue-full-mark, F2, F3: Enter on the failure notice or on the
// failure row, when the session's command queue is full, sends nothing,
// so the row is not marked "retrying the history…": it still offers a retry,
// and the status bar says, in the plain style, to press it again, live
// and between connections. statesShell's session is never run, so Retry
// calls fill its queue, whatever its depth, and the shell's own reaches
// the dropped ask.
func TestRetryQueueFullLeavesRowRetryable(t *testing.T) {
	for _, state := range []client.State{client.Live, client.Backoff} {
		for _, form := range []string{"notice", "row"} {
			t.Run(state.String()+"/"+form, func(t *testing.T) {
				m := statesShell(Options{}, 72, 24, failedView(), failedEv)
				if state != client.Live {
					feed(m, serverMsg{0, client.StateChanged{State: state}})
				}
				sess := m.servers[m.cur.srv].session
				n := 0
				for ; sess.Retry("g"); n++ {
					if n > 1000 {
						t.Fatal("Retry never found the queue full")
					}
				}
				if n == 0 {
					t.Fatal("the queue took no Retry at all")
				}
				keys(m, "esc")
				if !m.selRetry() {
					t.Fatalf("the failure notice is not selected first:\n%s", plainScreen(m))
				}
				if form == "row" {
					keys(m, "k", "k", "k") // the two live messages, then the row
					if it := m.items()[index(m.items(), m.pv.sel)]; it.local == nil || it.local.kind != store.RowFailure {
						t.Fatalf("k k k selected %+v", it.key)
					}
				}
				pressRetry(m)
				if s := plainScreen(m); strings.Contains(s, "retrying") {
					t.Errorf("R with a full queue marked the row:\n%s", s)
				}
				if !m.selRetry() {
					t.Error("the row no longer offers R")
				}
				if got, want := noticeText(m), "not retried: too busy; press Enter again"; got != want {
					t.Errorf("notice %q, want %q", got, want)
				} else if m.notice.st != stPlain {
					t.Errorf("notice style %v, want stPlain", m.notice.st)
				}
				// M4.1e4: the notice says Enter, so each one asks again at
				// once: a refused one holds none, nor a tap.
				for range 2 {
					m.notice = nil
					keys(m, "enter")
					if got, want := noticeText(m), "not retried: too busy; press Enter again"; got != want {
						t.Errorf("Enter again: notice %q, want %q", got, want)
					}
				}
				m.notice = nil
				tapSel(m)
				if got, want := noticeText(m), "not retried: too busy; press Enter again"; got != want || m.msgMenu != nil {
					t.Errorf("a tap after it: notice %q, want %q", got, want)
				}
				if state == client.Live && form == "notice" {
					// Where the line sits beside the selection's hint.
					golden.RequireEqual(t, screen(m))
				}
			})
		}
	}
}
