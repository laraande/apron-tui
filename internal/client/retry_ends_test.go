package client

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const capacityFrame = `{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":600}}}`

// retryEnds are the Closed ends of a connection, other than a close or a
// failed write, that N61 gives the wait of an id-less retry_after too: each
// plays the server up to the point where the retry_after comes (ra), then
// causes its end, and names the end's Reason (a part of it).
var retryEnds = []struct {
	name, reason string
	play         func(c *fakeserver.Conn, ra func())
}{
	{"auth timeout", "no reply to sign-in", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		c.Expect("auth")
		ra()
	}},
	{"room_list timeout", "no room list from the server", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
		c.Expect("room_list")
		ra()
	}},
	{"server timeout", "within 10 s", func(c *fakeserver.Conn, ra func()) {
		ra()
	}},
	{"invalid auth reply", "invalid reply to sign-in", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		ra()
		c.Send(`{"id":"` + a.ID + `","result":"not an object"}`)
	}},
	{"invalid room_list reply", "no room list from the server", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
		rl := c.Expect("room_list")
		ra()
		c.Send(`{"id":"` + rl.ID + `","result":"not an object"}`)
	}},
	{"invalid room list", "room list is invalid", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
		rl := c.Expect("room_list")
		ra()
		c.Reply(rl.ID, `{"joined":5}`)
	}},
	{"auth error with no case", "boom", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		ra()
		c.ReplyError(a.ID, -32603, "boom")
	}},
	{"room_list error with no case", "the server refused the room list: boom", func(c *fakeserver.Conn, ra func()) {
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
		rl := c.Expect("room_list")
		ra()
		c.ReplyError(rl.ID, -32603, "boom")
	}},
}

// F4 of fix-retry-after-write-wait: every other Closed end inside the wait
// of an id-less retry_after keeps what is left of it, with its own Reason
// and the server's message as the Brief; outside a wait it is as before.
func TestN61_OtherEndsWithinRetryAfterWait(t *testing.T) {
	for _, tc := range retryEnds {
		for _, within := range []bool{true, false} {
			name := tc.name + "/outside"
			if within {
				name = tc.name + "/within"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					srv := fakeserver.StartMem(t)
					h := start(t, srv, nil)
					c := srv.Accept()
					tc.play(c, func() {
						if within {
							c.Send(capacityFrame)
						}
					})
					bo := h.nextBackoff()
					if !strings.Contains(bo.Reason, tc.reason) {
						t.Errorf("Reason %q, want it to hold %q", bo.Reason, tc.reason)
					}
					if within {
						if bo.Brief != "Server at capacity" || bo.RetryAfter <= 0 || bo.RetryAfter > 600*time.Second {
							t.Errorf("Brief %q, RetryAfter %v; want the server's message and the wait left", bo.Brief, bo.RetryAfter)
						}
					} else if bo.Brief != bo.Reason || bo.RetryAfter != 0 {
						t.Errorf("Brief %q, RetryAfter %v; want no wait and the Reason", bo.Brief, bo.RetryAfter)
					}
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// F5: an id'd retry_after reply to auth or room_list waits the longer of
// its own wait and what is left of the id-less one, with the longer one's
// message as the Brief.
func TestN157_IdRetryAfterWaitsTheLonger(t *testing.T) {
	for _, req := range []string{"auth", "room_list"} {
		for _, tc := range []struct {
			name         string
			idless, own  int
			wantWait     time.Duration
			wantBrief    string
			wantReasonIs string
		}{
			{"id-less longer", 60, 10, 60 * time.Second, "Server at capacity", "slow down"},
			{"own longer", 10, 60, 60 * time.Second, "slow down", "slow down"},
			{"same", 30, 30, 30 * time.Second, "slow down", "slow down"},
		} {
			t.Run(req+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					srv := fakeserver.StartMem(t)
					h := start(t, srv, nil)
					c := srv.Accept()
					c.SendServer(guestServer)
					a := c.Expect("auth")
					id := a.ID
					if req == "room_list" {
						c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
						id = c.Expect("room_list").ID
					}
					c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":` + strconv.Itoa(tc.idless) + `}}}`)
					c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":` + strconv.Itoa(tc.own) + `}}}`)
					bo := h.nextBackoff()
					if bo.RetryAfter != tc.wantWait || bo.Brief != tc.wantBrief || !strings.Contains(bo.Reason, tc.wantReasonIs) {
						t.Errorf("Reason %q, Brief %q, RetryAfter %v; want Brief %q, wait %v", bo.Reason, bo.Brief, bo.RetryAfter, tc.wantBrief, tc.wantWait)
					}
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// F6: a busy account lock inside the wait waits what is left of it, with
// its own message as the Brief; outside a wait, no wait.
func TestN61_LockBusyWithinRetryAfterWait(t *testing.T) {
	const why = "Server at capacity"
	for _, within := range []bool{true, false} {
		l := newWriteFailLoop(t)
		if within {
			l.retry, l.retryAt, l.retryWhy = 30*time.Second, time.Now(), why
		}
		var ee *EndError
		if err := l.granted(nil, auth.ErrLockBusy); !errors.As(err, &ee) {
			t.Fatalf("end %v, want an *EndError", err)
		}
		own := auth.ErrLockBusy.Error()
		if ee.State != Closed || ee.Reason != own || ee.brief() != own {
			t.Errorf("within %v: State %v, Reason %q, Brief %q; want Closed, its own message", within, ee.State, ee.Reason, ee.Brief)
		}
		if within && (ee.RetryAfter <= 0 || ee.RetryAfter > 30*time.Second) {
			t.Errorf("within: Brief %q, RetryAfter %v; want the wait left", ee.Brief, ee.RetryAfter)
		}
		if !within && ee.RetryAfter != 0 {
			t.Errorf("outside: RetryAfter %v, want none", ee.RetryAfter)
		}
	}
}

// N61: a "not an Apron server" end on a session that has signed in before
// keeps what is left of an id-less retry_after's wait, with the server's
// message as the Brief and its own Reason; outside a wait, as before.
func TestN61_NotAnApronServerWithinRetryAfterWait(t *testing.T) {
	for _, within := range []bool{true, false} {
		name := "outside"
		if within {
			name = "within"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				liveGuest(h, srv.Accept())
				srv.ConnsDrop()
				h.nextBackoff()
				c := srv.Accept()
				if within {
					c.Send(capacityFrame)
				}
				c.Notify("message", `{"body":{"text":"hello"}}`)
				bo := h.nextBackoff()
				if !strings.Contains(bo.Reason, "not an Apron server") {
					t.Errorf("Reason %q, want not an Apron server", bo.Reason)
				}
				if within {
					if bo.Brief != "Server at capacity" || bo.RetryAfter <= 0 || bo.RetryAfter > 600*time.Second {
						t.Errorf("Brief %q, RetryAfter %v; want the server's message and the wait left", bo.Brief, bo.RetryAfter)
					}
				} else if bo.RetryAfter != 0 {
					t.Errorf("RetryAfter %v, want none", bo.RetryAfter)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// Before the first sign-in a "not an Apron server" end ends the session:
// the server's wait is no part of it, and the last state says why it
// ended, not "Server at capacity" (found by the re-check of the fixes).
func TestN61_NotAnApronServerBeforeSignInEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.Send(capacityFrame)
		c.Notify("message", `{"body":{"text":"hello"}}`)
		sc := h.waitState(Closed)
		if !strings.Contains(sc.Reason, "not an Apron server") || sc.Brief != sc.Reason {
			t.Errorf("Reason %q, Brief %q; want the end's own words in both", sc.Reason, sc.Brief)
		}
		if ee := h.waitEnd(Closed); ee.RetryAfter != 0 || ee.brief() != ee.Reason {
			t.Errorf("end Reason %q, Brief %q, RetryAfter %v; want its own words, no wait", ee.Reason, ee.Brief, ee.RetryAfter)
		}
	})
}

// An error reply with no message still says why: its name, else its code,
// as internal/ui's errText does.
func TestN61_EmptyErrorMessageStillSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		req  string
		code int
		msg  string // JSON string body
		want string
	}{
		{"auth", -32603, "", "internal_error"},
		{"auth", -32099, "", "error -32099"},
		{"room_list", -32603, "", "the server refused the room list: internal_error"},
		{"room_list", -32099, "", "the server refused the room list: error -32099"},
		// Nothing visible: sanitize would draw it as empty (found by the
		// re-check of the fixes).
		{"auth", -32603, `\u001b \u202e`, "internal_error"},
		{"room_list", -32603, `\u001b \u202e`, "the server refused the room list: internal_error"},
	} {
		t.Run(tc.req+"/"+tc.want, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				c.SendServer(guestServer)
				a := c.Expect("auth")
				id := a.ID
				if tc.req == "room_list" {
					c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
					id = c.Expect("room_list").ID
				}
				c.Send(fmt.Sprintf(`{"id":%q,"error":{"code":%d,"message":"%s"}}`, id, tc.code, tc.msg))
				bo := h.nextBackoff()
				if bo.Reason != tc.want {
					t.Errorf("Reason %q, want %q", bo.Reason, tc.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}
