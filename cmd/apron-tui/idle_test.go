package main

import (
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// M3.9a B11: tail reports nothing yet (M4 adds its status {idle: 0}).
func TestTailSendsNoIdle(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTail(t, "", "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_7","name":"Guest 7"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"}]}`)
	waitFor(t, r.stderr, "tail: live")
	time.Sleep(200 * time.Millisecond) // a report would have come with the sign-in
	if f, ok := c.TryTake("status", ""); ok {
		t.Errorf("tail sent %s", f.Raw)
	}
	r.cancel()
	r.wait(t)
}
