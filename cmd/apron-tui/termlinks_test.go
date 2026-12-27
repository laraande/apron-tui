package main

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// C5 (slice M3.10l, B2): tail and the sign-in write no terminal link.
func TestTermLinksNotInTailOrSignIn(t *testing.T) {
	const u = "https://a.example/x"
	t.Run("tail", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startTail(t, "", "--guest", srv.URL)
		c := srv.Accept()
		c.SendServer(tailServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_7"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"1"}]}`)
		waitFor(t, r.stderr, "tail: live")
		c.Notify("message", msg("10", "10", "general", `{"user_id":"ada"}`, `,"body":{"text":"see `+u+`","format":"markdown"}`))
		waitFor(t, r.stdout, u)
		r.cancel()
		r.wait(t)
		if got := r.stdout.String() + r.stderr.String(); strings.Contains(got, "\x1b]8") {
			t.Errorf("tail links: %q", got)
		}
	})
	t.Run("sign-in", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{env: map[string]string{"LANG": "en_US.UTF-8"}}, srv.URL)
		begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat","welcome":"see `+u+`"}`)
		r.link(t, 1)
		got := r.stderr.String()
		if !strings.Contains(got, u) || strings.Contains(got, "\x1b]8") {
			t.Errorf("sign-in: %q", got)
		}
	})
}

// C19 (B9): terminal_links is on unless the file says false, and is what
// the Preferences are given.
func TestTermLinksOption(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name string
		set  *bool
		off  bool
	}{{"unset", nil, false}, {"true", &yes, false}, {"false", &no, true}} {
		o := uiOptions(uiEnv{getenv: func(string) string { return "" }}, t.TempDir(), config.Config{TerminalLinks: tc.set})
		if o.LinksOff != tc.off || o.Prefs.TerminalLinks != tc.set {
			t.Errorf("%s: off %v, prefs %v", tc.name, o.LinksOff, o.Prefs.TerminalLinks)
		}
	}
}
