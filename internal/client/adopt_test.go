package client

import (
	"context"
	"runtime"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// A session started after a signed-out one takes its outbox over (slice
// M2.3d2): a failed post stays failed, with its key, until R; a queued
// one goes once its room is ready; a new post gets a key of its own.
func TestAdoptKeepsOutbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k1 := send(t, h, "general", "one")
		c.ReplyError(takePost(t, c, "one").ID, proto.CodeInvalidParams, "no")
		k2 := send(t, h, "general", "two")
		if e := h.entryOf(k2); e.State != Queued || !e.Held {
			t.Fatalf("behind the failed one: %+v", e)
		}
		// Signed out on the next connection.
		c.Close()
		h.outbox()
		n := srv.Accept()
		n.SendServer(guestServer)
		n.ReplyError(n.Expect("auth").ID, proto.CodeDenied, "signed out")
		h.waitState(SignedOut)
		h.runEnded()

		h2 := adopt(t, h)
		c = srv.Accept()
		liveRooms(h2, c, "guest_1")
		if e := h2.entryOf(k1); e.State != Failed || e.Failure.Cause != Rejected {
			t.Fatalf("the failed post: %+v", e)
		}
		noPost(t, c, "before R")
		k3 := send(t, h2, "general", "three")
		if k3 <= k2 {
			t.Fatalf("new key %d after %d", k3, k2)
		}
		h2.s.RetrySend(k1)
		c.Reply(takePost(t, c, "one").ID, `{}`)
		c.Reply(takePost(t, c, "two").ID, `{}`)
		c.Reply(takePost(t, c, "three").ID, `{}`)
		if ob := h2.outbox(); len(ob) != 0 {
			t.Fatalf("after the results: %+v", ob)
		}
		h2.cancel()
		h2.runEnded()
	})
}

// Adopt refuses a session that still runs, one that ran, and one that
// has posts of its own.
func TestAdoptRefuses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		fresh := func() *Session {
			s, err := New(h.s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		if err := fresh().Adopt(h.s); err == nil {
			t.Error("adopted a running session")
		}
		h.cancel()
		h.runEnded()
		if err := h.s.Adopt(h.s); err == nil {
			t.Error("adopted itself after Run")
		}
		busy := fresh()
		if _, err := busy.Send(Post{RoomID: "general", Text: "x"}); err != nil {
			t.Fatal(err)
		}
		if err := busy.Adopt(h.s); err == nil {
			t.Error("adopted into a session with posts")
		}
		if err := fresh().Adopt(h.s); err != nil {
			t.Errorf("an ended session: %v", err)
		}
	})
}

// adopt starts a session that takes over the outbox of h's, which ended.
func adopt(t *testing.T, h *harness) *harness {
	t.Helper()
	s2, err := New(h.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	s2.rand = h.s.rand
	if err := s2.Adopt(h.s); err != nil {
		t.Fatal(err)
	}
	h2 := &harness{t: t, srv: h.srv, s: s2, events: make(chan Event, 1<<10), done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	h2.cancel = cancel
	go func() { h2.done <- s2.Run(ctx) }()
	see, seen := watchRooms(t, ctx, cancel)
	go func() {
		defer seen()
		for e := range s2.Events() {
			see(e)
			h2.events <- e
		}
		close(h2.events)
	}()
	return h2
}

// signedOutWith posts text on a live connection of uid, leaves it
// unanswered, and ends the session signed out on the next connection. It
// returns the post's key and request id.
func signedOutWith(t *testing.T, h *harness, srv *fakeserver.Server, uid, text string, wait time.Duration) (uint64, string) {
	t.Helper()
	c := srv.Accept()
	liveRooms(h, c, uid)
	k := send(t, h, "general", text)
	id := takePost(t, c, text).ID
	time.Sleep(wait)
	c.Close()
	if e := h.entryOf(k); e.State != Unconfirmed {
		t.Fatalf("after the drop: %+v", e)
	}
	n := srv.Accept()
	n.SendServer(guestServer)
	n.ReplyError(n.Expect("auth").ID, proto.CodeDenied, "signed out")
	h.waitState(SignedOut)
	h.runEnded()
	return k, id
}

// N4 across Adopt: a post written and not answered before the sign-out
// is sent again with the same id when the new session signs in as the
// same user within 60 s of the write; later, it fails as Expired and is
// not sent (spec 1.2: the id holds across reconnects).
func TestAdoptUnconfirmed(t *testing.T) {
	for _, tc := range []struct {
		before time.Duration
		resent bool
	}{
		{30 * time.Second, true},
		{90 * time.Second, false},
	} {
		t.Run(tc.before.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				k, id := signedOutWith(t, h, srv, "guest_1", "once", tc.before)
				h2 := adopt(t, h)
				c := srv.Accept()
				liveRooms(h2, c, "guest_1")
				if tc.resent {
					if f := takePost(t, c, "once"); f.ID != id {
						t.Fatalf("resent with id %s, was %s", f.ID, id)
					}
				} else {
					if e := h2.entryOf(k); e.State != Failed || e.Failure.Cause != Expired || !e.MayBePosted {
						t.Fatalf("at the sign-in: %+v", e)
					}
					noPost(t, c, "expired")
				}
				h2.cancel()
				h2.runEnded()
			})
		})
	}
}

// A new session that signs in as another user than the adopted one's
// reports the identity it replaces (SignedIn.Previous), so the UI drops
// the previous account's rooms (docs/DESIGN.md §5.7, N84); the post made
// as the previous user fails as OtherUser, and R sends it with a new id
// (spec 1.2: deduplication is per user).
func TestAdoptOtherUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		k, id := signedOutWith(t, h, srv, "guest_1", "mine", 0)
		h2 := adopt(t, h)
		c := srv.Accept()
		signInUser(t, c, guestServer, "guest_2", generalList)
		if si := waitFor[SignedIn](h2); si.Previous != "guest_1" {
			t.Fatalf("Previous = %q, want guest_1", si.Previous)
		}
		h2.waitState(Live)
		recoverFirst(t, c)
		recoverFirst(t, c)
		if e := h2.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || !e.MayBePosted {
			t.Fatalf("at the sign-in: %+v", e)
		}
		noPost(t, c, "another user's post")
		h2.s.RetrySend(k)
		if f := takePost(t, c, "mine"); f.ID == id {
			t.Fatalf("R kept the id %s of another user", id)
		}
		h2.cancel()
		h2.runEnded()
	})
}

// A session counts as ended (Adopt) once it says it is signed out: the
// UI starts the sign-in from that event, and a new session that cannot
// adopt the old one loses its outbox (found by the M2.3d2 code review).
// Run waits in each emit (no buffer), and the test adopts as soon as it
// has the event, before Run can go on: with one P, Run, made runnable by
// the receive, does not run until the test goroutine blocks.
func TestAdoptAtSignedOutEvent(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		cfg := Config{Address: srv.URL, Agent: "apron-tui/test", DialContext: srv.Dial}
		s, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.events = make(chan Event)
		done := make(chan error, 1)
		go func() { done <- s.Run(t.Context()) }()
		go func() {
			c := srv.Accept()
			c.SendServer(guestServer)
			c.ReplyError(c.Expect("auth").ID, proto.CodeDenied, "signed out")
		}()
		for {
			synctest.Wait() // Run waits to emit the next event
			e, ok := <-s.events
			if !ok {
				t.Fatal("events closed before SignedOut")
			}
			if sc, ok := e.(StateChanged); ok && sc.State == SignedOut {
				n, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := n.Adopt(s); err != nil {
					t.Errorf("Adopt at the SignedOut event: %v", err)
				}
				break
			}
		}
		for range s.events {
		}
		if err := <-done; err != nil {
			t.Logf("Run: %v", err) // signed out: the test checks Adopt, not this
		}
	})
}
