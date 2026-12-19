package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// logShell is a shell of one server at an address with a query, on a
// clock the test moves, with no event fed yet.
func logShell() (*Shell, *time.Time) {
	now := paneNow
	m := NewShell([]Server{{Address: "wss://chat.example/ws?token=s3cr3t", Session: &client.Session{}}}, Options{})
	m.now, m.loc = func() time.Time { return now }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	return m, &now
}

// logTexts is server i's log, an entry a line: its time and its text.
func logTexts(m *Shell, i int) []string {
	var out []string
	for _, e := range m.servers[i].log.entries {
		out = append(out, e.at.Format("15:04:05")+"  "+e.text.String())
	}
	return out
}

func st(s client.State) serverMsg { return serverMsg{0, client.StateChanged{State: s}} }

// The two reasons client.lostReason gives (internal/client/wire.go) for a
// 1012 close and for a reset (B7).
const (
	reason1012  = `the server closed the connection (1012 service restart: "deploy")`
	reasonReset = "connection lost (reset)"
)

func backoffWhy(reason string, d time.Duration) serverMsg {
	return serverMsg{0, client.StateChanged{State: client.Backoff, Reason: reason, Brief: "brief", Delay: d}}
}

// C10, B6: each event logs its line, one entry per event; AwaitServer,
// SigningIn and a re-list on a live connection log nothing.
func TestServerLogLines(t *testing.T) {
	m, now := logShell()
	rooms := client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general", Tracked: true}, {ID: "o", Title: "ops", Tracked: true}}}
	step := func(d time.Duration, evs ...tea.Msg) {
		*now = now.Add(d)
		feed(m, evs...)
	}
	step(0, st(client.Connecting), st(client.AwaitServer),
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Apron: 11, Agent: "apron-go/11"}}},
		st(client.SigningIn), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}}},
		st(client.Listing), serverMsg{0, rooms})
	step(time.Second, st(client.Live))
	step(time.Second, st(client.Listing), serverMsg{0, rooms}, st(client.Live)) // a re-list
	step(time.Second, backoffWhy(reason1012, 2*time.Second))
	step(2*time.Second, st(client.Connecting), backoffWhy("connection refused", 0))
	step(time.Second, st(client.Connecting), serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}, Previous: "alice"}},
		st(client.Listing), serverMsg{0, rooms}, st(client.Live))
	step(time.Second, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "alice"}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "carol"}, Previous: "bob"}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-2"}, Previous: "guest-1", NewIdentity: true}},
		serverMsg{0, client.Warning{Text: "the token was not saved"}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 12}, OtherVersion: true}},
		serverMsg{0, client.RoomRecovery{RoomID: "g", Phase: client.PhaseFailed, Reason: "rate limited"}},
		serverMsg{0, client.RoomRecovery{RoomID: "g", Phase: client.PhaseLive}},
		serverMsg{0, client.RoomRecovered{RoomID: "g"}},
		serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "Account suspended"}},
		serverMsg{0, client.StateChanged{State: client.SignedOut}},
		serverMsg{0, client.StateChanged{State: client.Closed, Reason: "no Apron server answered within 10 s"}})
	want := []string{
		"09:50:00  connecting",
		"09:50:00  server: Example Chat, apron 11",
		"09:50:00  signed in as @alice",
		"09:50:00  rooms listed: 2 joined",
		"09:50:01  live",
		"09:50:03  " + reason1012,
		"09:50:03  next try in 2s (09:50:05)",
		"09:50:05  connecting",
		"09:50:05  connection refused",
		"09:50:05  next try now",
		"09:50:06  connecting",
		"09:50:06  signed in as @alice",
		"09:50:06  rooms listed: 2 joined",
		"09:50:06  live · reconnected after 3s",
		"09:50:07  identity changed: now @bob (was @alice)",
		"09:50:07  signed in as @carol",
		"09:50:07  identity changed: now @carol (was @bob)",
		"09:50:07  signed in as @guest-2",
		"09:50:07  new guest identity: @guest-2 (was @guest-1)",
		"09:50:07  warning: the token was not saved",
		"09:50:07  server: wss://chat.example/ws, apron 12",
		"09:50:07  warning: wss://chat.example/ws speaks Apron v12; some features may not work",
		"09:50:07  #general: history unavailable: rate limited",
		"09:50:07  signed out: Account suspended",
		"09:50:07  signed out: " + signedOutWhy,
		"09:50:07  disconnected: no Apron server answered within 10 s",
	}
	if got := logTexts(m, 0); !slices.Equal(got, want) {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The styles: a connection's end in the warning color, the next try
	// dim, a reconnect green.
	styles := map[string]style{}
	for _, e := range m.servers[0].log.entries {
		styles[e.text.String()] = e.st
	}
	for text, want := range map[string]style{
		reason1012: stWarn, "next try in 2s (09:50:05)": stFaint, "next try now": stFaint,
		"live · reconnected after 3s": stGood, "signed out: Account suspended": stWarn,
		"disconnected: no Apron server answered within 10 s": stWarn, "live": stPlain, "connecting": stPlain,
	} {
		if styles[text] != want {
			t.Errorf("%q: style %d, want %d", text, styles[text], want)
		}
	}
}

// C10: an untitled server's line names its address without the query
// (B6, C8), and an untitled one in ASCII uses ASCII's separator.
func TestServerLogUntitled(t *testing.T) {
	m, _ := logShell()
	m.opts.ASCII = true
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11}}},
		st(client.Live), backoffWhy(reasonReset, time.Second), st(client.Live))
	got := logTexts(m, 0)
	if got[0] != "09:50:00  server: wss://chat.example/ws, apron 11" {
		t.Errorf("untitled: %q", got[0])
	}
	if got[len(got)-1] != "09:50:00  live - reconnected after 0s" {
		t.Errorf("ASCII: %q", got[len(got)-1])
	}
	for _, l := range got {
		if strings.Contains(l, "s3cr3t") || strings.Contains(l, "token") {
			t.Errorf("the query in the log: %q", l)
		}
	}
}

// C9, B7: a 1012 close and a reset are different lines, each with its
// local time and the next try after it.
func TestServerLogRestartAndDrop(t *testing.T) {
	m, now := logShell()
	feed(m, st(client.Live))
	*now = now.Add(time.Minute)
	feed(m, backoffWhy(reason1012, time.Second))
	*now = now.Add(time.Second)
	feed(m, st(client.Connecting), st(client.Live))
	*now = now.Add(time.Hour)
	feed(m, backoffWhy(reasonReset, 4*time.Second))
	got := logTexts(m, 0)
	for _, want := range []string{
		"09:51:00  " + reason1012, "09:51:00  next try in 1s (09:51:01)",
		"10:51:01  " + reasonReset, "10:51:01  next try in 4s (10:51:05)",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, strings.Join(got, "\n"))
		}
	}
}

// B6: the next try past ten minutes is its clock time alone.
func TestServerLogNextTryLate(t *testing.T) {
	m, _ := logShell()
	feed(m, backoffWhy("connection refused", 62*time.Minute))
	if got := logTexts(m, 0); got[len(got)-1] != "09:50:00  next try at 10:52:00" {
		t.Errorf("late try: %q", got[len(got)-1])
	}
}

// C11, B12: `reconnected after` counts from the Backoff that ended the
// live connection, not from the failed tries after it, in the status
// bar's duration words.
func TestServerLogReconnectedAfter(t *testing.T) {
	for _, tt := range []struct {
		took time.Duration
		want string
	}{
		{5 * time.Second, "5s"},
		{2 * time.Minute, "2m 00s"},
		{10 * time.Minute, "10m 00s"},
		{25*time.Minute + 10*time.Second, "25m 10s"},
		{65 * time.Minute, "1h 05m"},
		{26 * time.Hour, "26h 00m"},
	} {
		m, now := logShell()
		start := *now
		feed(m, st(client.Live), backoffWhy(reason1012, time.Second))
		for range 3 {
			*now = now.Add(time.Second)
			feed(m, st(client.Connecting), backoffWhy("connection refused", time.Second))
		}
		*now = start.Add(tt.took)
		feed(m, st(client.Connecting), st(client.Live))
		got := logTexts(m, 0)
		if want := "live · reconnected after " + tt.want; !strings.HasSuffix(got[len(got)-1], want) {
			t.Errorf("%v: %q, want %q", tt.took, got[len(got)-1], want)
		}
	}
}

// C11: a new session's first Live is `live`, as in the status bar.
func TestServerLogNewSessionLive(t *testing.T) {
	m, _ := logShell()
	feed(m, st(client.Live), backoffWhy(reason1012, time.Second), serverMsg{0, client.StateChanged{State: client.SignedOut}})
	m.connect(0, Server{Address: m.servers[0].addr, Session: &client.Session{}})
	feed(m, st(client.Live))
	if got := logTexts(m, 0); got[len(got)-1] != "09:50:00  live" {
		t.Errorf("a new session: %q", got[len(got)-1])
	}
}

// C12, B5: the ring keeps 500 entries: the 501st drops the oldest. A new
// session for the same server keeps the log.
func TestServerLogRing(t *testing.T) {
	m, _ := logShell()
	for i := range logMax + 1 {
		feed(m, serverMsg{0, client.Warning{Text: fmt.Sprint(i)}})
	}
	l := m.servers[0].log
	if len(l.entries) != logMax || l.dropped != 1 || l.entries[0].text.String() != "warning: 1" ||
		l.entries[logMax-1].text.String() != fmt.Sprintf("warning: %d", logMax) {
		t.Fatalf("ring: %d entries, %d dropped, first %q", len(l.entries), l.dropped, l.entries[0].text.String())
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	m.connect(0, Server{Address: m.servers[0].addr, Session: &client.Session{}})
	feed(m, st(client.Connecting))
	l = m.servers[0].log
	if len(l.entries) != logMax || l.dropped != 3 || l.entries[logMax-1].text.String() != "connecting" {
		t.Errorf("after a new session: %d entries, %d dropped, last %q", len(l.entries), l.dropped, l.entries[logMax-1].text.String())
	}
}

// C14, B6: a warning and a history failure are logged, and still show
// where they did: the notice in the room, the failure row.
func TestServerLogKeepsNotices(t *testing.T) {
	servers, ev := twoServers()
	m := shellWith(Options{}, 100, 24, servers, ev...)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general", Tracked: true}}}},
		serverMsg{0, client.Warning{Text: "the token was not saved"}},
		serverMsg{0, client.RoomRecovery{RoomID: "g", Phase: client.PhaseFailed, Reason: "rate limited"}})
	got := logTexts(m, 0)
	for _, want := range []string{"09:50:00  warning: the token was not saved", "09:50:00  #general: history unavailable: rate limited"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in the log:\n%s", want, strings.Join(got, "\n"))
		}
	}
	s := screen(m)
	for _, want := range []string{"the token was not saved", "history unavailable: rate limited"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q no longer shows in the room:\n%s", want, s)
		}
	}
}

// C15, B8: every line kind, fed hostile text in each server-supplied
// string, logs no control, escape or bidi character, and the marker after
// the payload is kept. (TestServerPanelHostile draws them.)
func TestServerLogHostile(t *testing.T) {
	m, _ := logShell()
	for _, ev := range hostileEvents(hostile.All + "END") {
		feed(m, ev)
	}
	got := m.servers[0].log.entries
	if len(got) < 15 {
		t.Fatalf("%d entries", len(got))
	}
	for _, e := range got {
		hostile.Check(t, "log entry", e.text.String(), nil)
		fixed := slices.Contains([]string{"connecting", "rooms listed: 1 joined", "live", "live · reconnected after 0s"}, e.text.String()) ||
			strings.HasPrefix(e.text.String(), "next try")
		if !fixed && !strings.Contains(e.text.String(), "END") {
			t.Errorf("marker lost: %q", e.text.String())
		}
	}
	// C13 (slice M2.4e3, B6, B7): a capability name and a guest's
	// user_id in the new lines.
	m, _ = logShell()
	p := hostile.All + "END"
	feed(m, st(client.Live), serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms"}}}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{p}}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: p + "2"}, Previous: p, NewIdentity: true}})
	var lines int
	for _, e := range m.servers[0].log.entries {
		text := e.text.String()
		if !strings.HasPrefix(text, "capabilities: ") && !strings.HasPrefix(text, "new guest identity: ") {
			continue
		}
		lines++
		hostile.Check(t, "log entry", text, nil)
		want := 1 // the capability added
		if strings.HasPrefix(text, "new guest identity: ") {
			want = 2 // the new user_id and the old one
		}
		if strings.Count(text, "END") != want {
			t.Errorf("marker lost: %q", text)
		}
	}
	if lines != 2 {
		t.Errorf("%d new lines, want 2:\n%s", lines, strings.Join(logTexts(m, 0), "\n"))
	}
}

// hostileEvents is an event of each line kind, with p in each of its
// server-supplied strings (B6, B8).
func hostileEvents(p string) []tea.Msg {
	return []tea.Msg{
		st(client.Connecting),
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: p, Apron: 11, Agent: p}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: p}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: p, Tracked: true}}}},
		st(client.Live),
		backoffWhy(p, time.Second),
		st(client.Live),
		serverMsg{0, client.SignedIn{You: proto.User{UserID: p + "2"}, Previous: p}},
		serverMsg{0, client.IdentityChanged{You: proto.User{UserID: p + "3"}, Previous: p + "2"}},
		serverMsg{0, client.Warning{Text: p}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: p, Apron: 12}, OtherVersion: true}},
		serverMsg{0, client.RoomRecovery{RoomID: "g", Phase: client.PhaseFailed, Reason: p}},
		serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: p}},
		serverMsg{0, client.StateChanged{State: client.Closed, Reason: p}},
	}
}

// B8 (the code and spec reviews' C1, P1): the `speaks Apron vN` warning
// names the server as the `server:` line does, its title through
// sanitize.Ident (no zero-width or tag characters, at most 64 cells),
// and an invisible title by the address without its query.
func TestServerLogVersionTitleIdent(t *testing.T) {
	m, _ := logShell()
	long := "Exa\u200bmple\U000E0041" + strings.Repeat("x", 200)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: long, Apron: 12}, OtherVersion: true}})
	want := sanitize.Ident(long).String()
	got := logTexts(m, 0)
	if len(got) != 2 || !strings.HasSuffix(got[1], "  warning: "+want+" speaks Apron v12; some features may not work") {
		t.Errorf("the warning's title is not Ident's %q: %q", want, got)
	}
	m, _ = logShell()
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "\u200b\u2060", Apron: 12}, OtherVersion: true}})
	if got := logTexts(m, 0); len(got) != 2 || !strings.HasSuffix(got[1], "  warning: wss://chat.example/ws speaks Apron v12; some features may not work") {
		t.Errorf("an invisible title is not named by the address: %q", got)
	}
}

// B8 (the code review's C6): a user_id with nothing visible is logged as
// `?`, as sanitize.Name shows it elsewhere, not as a bare `@`.
func TestServerLogInvisibleUserID(t *testing.T) {
	m, _ := logShell()
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "\u200b\u2060"}, Previous: "alice"}})
	got := logTexts(m, 0)
	want := []string{"09:50:00  signed in as @?", "09:50:00  identity changed: now @? (was @alice)"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A partial listing (a history probe's rooms, N6) is not a room_list:
// it logs no `rooms listed:` line, even before the connection is live.
func TestServerLogPartialListing(t *testing.T) {
	m, _ := logShell()
	feed(m, st(client.Connecting), st(client.Listing),
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g"}}, Partial: true}})
	for _, l := range logTexts(m, 0) {
		if strings.Contains(l, "rooms listed") {
			t.Errorf("a partial listing logged: %q", l)
		}
	}
}

// F18: a listing that left joined rooms without a row says how many; the
// first count is every joined room.
func TestServerLogCountsJoinedRoomsWithoutRow(t *testing.T) {
	m, _ := logShell()
	rooms := client.RoomsListed{
		Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}, {ID: "p", Title: "pit"}},
		NoRow:  []string{"o", "p"},
	}
	feed(m, st(client.Connecting), st(client.Listing), serverMsg{0, rooms})
	var got string
	for _, l := range logTexts(m, 0) {
		if strings.Contains(l, "rooms listed") {
			got = l
		}
	}
	if want := "09:50:00  rooms listed: 3 joined, 2 without a row"; got != want {
		t.Errorf("log %q, want %q", got, want)
	}
}
