package ui

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// A sign-in from the UI as another user starts a new session; when it
// signs out before its first listing, the old user's rooms go from the
// sidebar: the session was seeded with them (connect, SeedRooms), so its
// sign-out sends no rooms. Its real events, not feed's (client.RoomRules).
func TestSignInAnotherUserSignedOutBeforeListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		servers, ev := roomServers()
		m := shellWith(Options{}, 100, 22, servers, ev...)
		if len(m.servers[0].rooms) == 0 {
			t.Fatal("no rooms to start with")
		}
		s := &m.servers[0]
		s.session, s.youID = ended(t, s.addr), "bob"
		fs := fakeserver.StartMem(t)
		next, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
		if err != nil {
			t.Fatal(err)
		}
		srv := Server{Address: s.addr, Session: next}
		m.dropOtherUsers(0, srv, SignInOutcome{User: ada()})
		m.connect(0, srv)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := readEvents(next)
		go func() { _ = next.Run(ctx) }()
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
		a := c.Expect("auth")
		c.ReplyError(a.ID, -32001, "no")
		for e := range events {
			m.Update(serverMsg{0, e})
		}
		if n := len(m.servers[0].rooms); n != 0 {
			t.Errorf("%d rooms of the old user stayed", n)
		}
	})
}
