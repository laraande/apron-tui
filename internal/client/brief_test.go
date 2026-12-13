package client

import (
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The short reason of a Backoff (slice M2.4d): for a lost connection what
// Reason holds in its parentheses, or the message of the id-less
// retry_after whose wait it ends within; for every other end Reason
// itself.
func TestStateBrief(t *testing.T) {
	for _, tt := range []struct {
		name         string
		end          func(c *fakeserver.Conn)
		reason, want string
	}{
		{"close with a reason", func(c *fakeserver.Conn) { c.CloseWith(websocket.StatusServiceRestart, "deploy") },
			`the server closed the connection (1012 service restart: "deploy")`, `1012 service restart: "deploy"`},
		{"close without one", func(c *fakeserver.Conn) { c.CloseWith(websocket.StatusServiceRestart, "") },
			"the server closed the connection (1012 service restart)", "1012 service restart"},
		{"hostile close reason", func(c *fakeserver.Conn) { c.CloseWith(4000, "x\x1b[2J\u202e") },
			`the server closed the connection (4000: "x\x1b[2J\u202e")`, `4000: "x\x1b[2J\u202e"`},
		// B4: an id-less retry_after, then the close it announces, within
		// its wait: the Brief is the retry_after's message (§1.1: words
		// for people), the Reason the close's words.
		{"id-less retry_after", func(c *fakeserver.Conn) {
			c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`)
			c.CloseWith(websocket.StatusTryAgainLater, "")
		}, "the server closed the connection (1013 try again later)", "Server at capacity"},
		// A retry_after 0 (N60) leaves no wait: the close's words.
		{"id-less retry_after 0", func(c *fakeserver.Conn) {
			c.Send(`{"error":{"code":-32002,"message":"Restarting","data":{"retry_after":0}}}`)
			c.CloseWith(websocket.StatusServiceRestart, "")
		}, "the server closed the connection (1012 service restart)", "1012 service restart"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveGuest(h, c)
				tt.end(c)
				bo := h.nextBackoff()
				if bo.Reason != tt.reason || bo.Brief != tt.want {
					t.Errorf("Reason %q, Brief %q; want %q, %q", bo.Reason, bo.Brief, tt.reason, tt.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// A connection that ends without a close frame: the Brief is what
// happened to the socket, or `connection lost` itself when nothing says.
func TestStateBriefDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		srv.ConnsDrop()
		bo := h.nextBackoff()
		want := bo.Reason
		if r, ok := cutParens(bo.Reason); ok {
			want = r
		}
		if bo.Brief != want || bo.Brief == "" {
			t.Errorf("Reason %q, Brief %q; want %q", bo.Reason, bo.Brief, want)
		}
		h.cancel()
		h.runEnded()
	})
}

// cutParens is what "connection lost (…)" holds in its parentheses.
func cutParens(s string) (string, bool) {
	const pre = "connection lost ("
	if len(s) > len(pre)+1 && s[:len(pre)] == pre && s[len(s)-1] == ')' {
		return s[len(pre) : len(s)-1], true
	}
	return "", false
}

// A dial failure's Brief is its Reason.
func TestStateBriefDial(t *testing.T) {
	h := start(t, &fakeserver.Server{URL: "ws://127.0.0.1:1/"}, nil)
	bo := h.nextBackoff()
	if bo.Reason != "connection refused" || bo.Brief != "connection refused" {
		t.Errorf("Reason %q, Brief %q", bo.Reason, bo.Brief)
	}
	h.cancel()
	h.runEnded()
}

// A sign-in result's Brief is its Reason, an id-less denied's too, empty
// message and all (B7 of slice M2.4d words that one in the UI).
func TestStateBriefSignedOut(t *testing.T) {
	for _, tt := range []struct{ name, frame, want string }{
		{"auth denied", "", "Guests are closed today"},
		{"id-less denied", `{"error":{"code":-32001,"message":"Account suspended"}}`, "Account suspended"},
		{"id-less denied, no message", `{"error":{"code":-32001,"message":""}}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			if tt.frame == "" {
				c.SendServer(guestServer)
				a := c.Expect("auth")
				c.ReplyError(a.ID, -32001, tt.want)
			} else {
				signIn(t, c, plainServer, "")
				h.waitState(Live)
				c.Send(tt.frame)
			}
			sc := h.waitState(SignedOut)
			if sc.Reason != tt.want || sc.Brief != tt.want {
				t.Errorf("Reason %q, Brief %q; want %q", sc.Reason, sc.Brief, tt.want)
			}
		})
	}
}

// A server that stops answering within the wait of an id-less
// retry_after ends the connection with that wait: the Brief is the
// retry_after's message there too (B4 of slice M2.4d), as for a close.
func TestStateBriefDeadWithinRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"],"ping":5}`, "")
		h.waitState(Live)
		c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":60}}}`)
		bo := h.nextBackoff()
		if bo.Reason != "the server stopped answering" || bo.Brief != "Server at capacity" || bo.Delay <= 0 {
			t.Errorf("Reason %q, Brief %q, Delay %v", bo.Reason, bo.Brief, bo.Delay)
		}
		h.cancel()
		h.runEnded()
	})
}
