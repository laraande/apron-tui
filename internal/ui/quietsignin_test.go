package ui

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// signInAgain signs in to server 0 of m again as user, in place of its
// session that ended signed out, against a fake server that is Live with
// the room ops and sends notes, status notifications, after the auth result. you is the auth result's you.
// before runs once the sign-in is in and the listing is not answered.
func signInAgain(t *testing.T, m *Shell, user, you string, before func(), notes ...string) {
	t.Helper()
	s := &m.servers[0]
	fs := fakeserver.StartMem(t)
	next, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
	if err != nil {
		t.Fatal(err)
	}
	srv := Server{Address: s.addr, Session: next}
	m.dropOtherUsers(0, srv, SignInOutcome{User: &proto.User{UserID: user}})
	m.connect(0, srv)
	ctx, cancel := context.WithCancel(t.Context())
	events := readEvents(next)
	done := make(chan struct{})
	go func() { defer close(done); _ = next.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	drain := func() {
		for {
			synctest.Wait()
			select {
			case e := <-events:
				m.Update(serverMsg{0, e})
			default:
				return
			}
		}
	}
	c := fs.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","status"],"status":["dnd","invisible"]}`)
	c.Reply(c.Expect("auth").ID, `{"you":`+you+`}`)
	for _, n := range notes {
		c.Notify("status", n)
	}
	rl := c.Expect("room_list")
	drain()
	if before != nil {
		before()
	}
	c.Reply(rl.ID, `{"joined":[{"room_id":"ops","title":"ops","log_id":"1","latest_log_id":"1","history_log_id":"1"}]}`)
	drain()
	if s.state != client.Live {
		t.Fatalf("state %v, want Live", s.state)
	}
}

// silenced is a shell whose server 0, signed in as bob, sent ev and then
// ended signed out.
func silenced(t *testing.T, ev ...client.Event) *Shell {
	t.Helper()
	servers, evs := roomServers()
	m := shellWith(Options{}, 100, 22, servers, evs...)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob"}}}, serverMsg{0, client.StateChanged{State: client.Live}})
	for _, e := range ev {
		feed(m, serverMsg{0, e})
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	m.servers[0].session = ended(t, m.servers[0].addr)
	return m
}

var signInUsers = []struct{ name, user, you string }{
	{"the same user", "bob", `{"user_id":"bob"}`},
	{"another user", "ada", `{"user_id":"ada"}`},
}

// A pause or dnd that ended elsewhere while you were signed out is gone
// after a new sign-in from the UI: a new session sends its first Quiet only
// when something is silenced.
func TestQuietForgottenAtNewSignIn(t *testing.T) {
	for _, u := range signInUsers {
		for _, q := range []struct {
			name string
			q    client.Quiet
		}{
			{"paused", client.Quiet{On: true, Paused: true}},
			{"dnd", client.Quiet{On: true, DND: true}},
		} {
			t.Run(u.name+", "+q.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					m := silenced(t, q.q)
					signInAgain(t, m, u.user, u.you, nil)
					if got := m.servers[0].quiet; got != (client.Quiet{}) {
						t.Errorf("quiet %+v after the sign-in, want none", got)
					}
					if got := m.pausedText(); got != "" {
						t.Errorf("the status bar says %q, want nothing", got)
					}
				})
			})
		}
	}
}

// The same for the status you chose: a new session sends YourStatus only
// when the server says one.
func TestStatusForgottenAtNewSignIn(t *testing.T) {
	for _, u := range signInUsers {
		t.Run(u.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := silenced(t, client.YourStatus{Value: client.StatusDND, Known: true})
				signInAgain(t, m, u.user, u.you, nil)
				if s := &m.servers[0]; s.statusKnown || s.status != "" {
					t.Errorf("status %q, known %v, want not known", s.status, s.statusKnown)
				}
			})
		})
	}
}

// What the new session is told counts: a pause or dnd still in force on
// the server shows once it is Live (F4, N102).
func TestN102_QuietToldAtNewSignIn(t *testing.T) {
	for _, u := range signInUsers {
		for _, q := range []struct {
			name, note, status, bar string
			want                    client.Quiet
		}{
			{"paused", `{"mute":true}`, "", "paused", client.Quiet{On: true, Paused: true}},
			{"dnd", "", `,"status":"dnd"`, "dnd", client.Quiet{On: true, DND: true}},
		} {
			t.Run(u.name+", "+q.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					m := silenced(t, client.Quiet{On: true, DND: true})
					var notes []string
					if q.note != "" {
						notes = []string{q.note}
					}
					signInAgain(t, m, u.user, strings.TrimSuffix(u.you, "}")+q.status+"}", nil, notes...)
					s := &m.servers[0]
					if s.quiet != q.want {
						t.Errorf("quiet %+v, want %+v", s.quiet, q.want)
					}
					if got := m.quietText(); got != q.bar {
						t.Errorf("the status bar says %q, want %q", got, q.bar)
					}
					if q.status != "" && (!s.statusKnown || s.status != client.StatusDND) {
						t.Errorf("status %q, known %v, want dnd", s.status, s.statusKnown)
					}
				})
			})
		}
	}
}

// The record counts a mention unread in the new session, whatever the old
// one was silenced by (F1).
func TestRecordCountsAfterNewSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := silenced(t, client.Quiet{On: true, Paused: true})
		signInAgain(t, m, "bob", `{"user_id":"bob"}`, nil)
		feed(m, roomScope("ops", false, true, false), unread("ops", 1, 1, 0))
		if got := m.statusCounts().String(); got != "1 mention" {
			t.Errorf("record %q, want 1 mention", got)
		}
	})
}

// From a new session taking a server's place until it is Live, the
// Preferences say its status and mutes are not known (F3, N102).
func TestPrefsNotKnownAfterNewSignIn(t *testing.T) {
	const want = "Not known until the connection is live."
	for _, u := range signInUsers {
		t.Run(u.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := silenced(t, client.Quiet{On: true, Paused: true})
				section := func() string { return prefsSection(m) }
				// Before the new session's sign-in is in.
				srv := Server{Address: m.servers[0].addr, Session: ended(t, m.servers[0].addr)}
				m.dropOtherUsers(0, srv, SignInOutcome{User: &proto.User{UserID: u.user}})
				m.connect(0, srv)
				if s := section(); !strings.Contains(s, want) {
					t.Errorf("after connect:\n%s", s)
				}
				// Between the sign-in and Live.
				signInAgain(t, m, u.user, u.you, func() {
					if s := section(); !strings.Contains(s, want) {
						t.Errorf("signed in, not Live:\n%s", s)
					}
				})
				if s := section(); !strings.Contains(s, "notifications  on") {
					t.Errorf("live:\n%s", s)
				}
			})
		})
	}
}

// prefsSection is server 0's section of the Preferences: after the first
// server heading, whose name a new session may change.
func prefsSection(m *Shell) string {
	var b strings.Builder
	for _, l := range m.prefsRows(70) {
		b.WriteString(strings.TrimRight(linePlain(l), " ") + "\n")
	}
	return strings.Split(b.String(), "on the server")[1]
}

// A server this run never signed in to says so after connect, until its
// first sign-in is in (F3's exception).
func TestPrefsNotSignedInUntilFirstSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		servers, evs := roomServers()
		m := shellWith(Options{}, 100, 22, servers, evs...)
		srv := Server{Address: m.servers[0].addr, Session: ended(t, m.servers[0].addr)}
		m.connect(0, srv)
		if s := prefsSection(m); !strings.Contains(s, "Not known until signed in.") {
			t.Errorf("after connect:\n%s", s)
		}
		signInAgain(t, m, "bob", `{"user_id":"bob"}`, func() {
			if s := prefsSection(m); !strings.Contains(s, "Not known until the connection is live.") {
				t.Errorf("signed in, not Live:\n%s", s)
			}
		})
	})
}

// A reconnect of one session keeps the last Quiet and status (N102), and
// so does a sign-in that ends with no session to take over (F5).
func TestQuietKeptWithoutNewSession(t *testing.T) {
	quiet := client.Quiet{On: true, Paused: true}
	status := client.YourStatus{Value: client.StatusDND, Known: true}
	check := func(t *testing.T, m *Shell) {
		t.Helper()
		if s := &m.servers[0]; s.quiet != quiet || s.status != status.Value || !s.statusKnown {
			t.Errorf("quiet %+v, status %q, known %v, want them kept", s.quiet, s.status, s.statusKnown)
		}
	}
	t.Run("a reconnect", func(t *testing.T) {
		servers, evs := roomServers()
		m := shellWith(Options{}, 100, 22, servers, evs...)
		signedIn := client.SignedIn{You: proto.User{UserID: "bob"}, Previous: "bob"}
		live := client.StateChanged{State: client.Live}
		feed(m, serverMsg{0, signedIn}, serverMsg{0, live}, serverMsg{0, quiet}, serverMsg{0, status})
		// The session's order: the new Quiet comes after Live.
		for _, e := range []client.Event{
			client.StateChanged{State: client.Backoff},
			client.StateChanged{State: client.Connecting},
			client.StateChanged{State: client.SigningIn},
			signedIn,
			client.StateChanged{State: client.Listing},
			live,
		} {
			feed(m, serverMsg{0, e})
			check(t, m)
		}
		feed(m, serverMsg{0, client.Quiet{}})
		if got := m.servers[0].quiet; got != (client.Quiet{}) {
			t.Errorf("quiet %+v after the new Quiet, want none", got)
		}
	})
	t.Run("no session to take over", func(t *testing.T) {
		m := silenced(t, quiet, status)
		m.connect(0, Server{Address: m.servers[0].addr})
		check(t, m)
	})
}
