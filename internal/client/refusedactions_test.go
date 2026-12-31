package client

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// action is a move, a deletion or a reaction on message 102 of general.
type action struct {
	name, method, server string
	do                   func(h *harness) (uint64, error)
}

var actions = []action{
	{"move", "message", editServer, func(h *harness) (uint64, error) { return h.s.MoveMessage(baseOf(h.t, h, 102), "other") }},
	{"deletion", "message", editServer, func(h *harness) (uint64, error) { return h.s.DeleteMessage(baseOf(h.t, h, 102)) }},
	{"reaction", "reactions", reactServer, func(h *harness) (uint64, error) { return h.s.React(102, "general", []string{"👍"}, nil) }},
}

func (a action) start(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	if a.method == "reactions" {
		return startReact(t)
	}
	return startEdit(t)
}

// each runs f for each action.
func each(t *testing.T, f func(t *testing.T, a action, h *harness, c *fakeserver.Conn)) {
	for _, a := range actions {
		t.Run(a.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := a.start(t)
				f(t, a, h, c)
				h.cancel()
				h.runEnded()
			})
		})
	}
}

func queue(t *testing.T, a action, h *harness) uint64 {
	t.Helper()
	k, err := a.do(h)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return k
}

// back signs uid in on the next connection to a's server.
func back(t *testing.T, a action, h *harness, c *fakeserver.Conn, uid string) *fakeserver.Conn {
	t.Helper()
	c.Close()
	h.outbox()
	n := h.srv.Accept()
	signInUser(t, n, a.server, uid, generalList)
	h.waitState(Live)
	answerHistory(t, n)
	return n
}

// cause checks that the action with k ended with want, reported once.
func (h *harness) cause(k uint64, want FailCause) {
	h.t.Helper()
	synctest.Wait()
	if e := h.endedOf(k); e.Failure.Cause != want {
		h.t.Errorf("ended with %v, want %v", e.Failure.Cause, want)
	}
}

// kept checks that the action with k stayed, failed with want.
func (h *harness) kept(k uint64, want FailCause) {
	h.t.Helper()
	synctest.Wait()
	if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != want || e.HoldsNothing {
		h.t.Errorf("entry %+v %+v", e, e.Failure)
	}
	for _, e := range h.refused {
		if e.Key == k {
			h.t.Errorf("reported as ended: %+v", e)
		}
	}
}

// nextGoes checks that a new thread of general is written with nothing
// discarded, and answers it.
func nextGoes(t *testing.T, h *harness, c *fakeserver.Conn) {
	t.Helper()
	if _, err := h.s.CreateRoom(NewRoom{Parent: "general", RoomFields: RoomFields{Title: new("pager rota")}}); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	f, ok := c.TryTake("room_set", `{"parent_room_id":"general"}`)
	if !ok {
		t.Error("the next write was not sent")
		return
	}
	c.Reply(f.ID, `{"room_id":"t9"}`)
	synctest.Wait()
}

// relisted answers what the client reads again after its user changed on the
// connection, so that a queue that is not held goes on.
func relisted(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	synctest.Wait()
	if rl, ok := c.TryTake("room_list", ""); ok {
		c.Reply(rl.ID, generalList)
	}
	answerHistory(t, c)
	synctest.Wait()
}

// waits checks that a new thread of general is not written.
func waits(t *testing.T, h *harness, c *fakeserver.Conn) {
	t.Helper()
	if threadBehind(t, h, c) {
		t.Error("the write behind it was sent")
	}
}

// F1: a refusal by the server ends an action, whatever may have run, and so
// does the third retry_after (N113), also with an older write of it
// unanswered.
func TestActionRefused(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		c.ReplyError(c.Take(a.method, "").ID, proto.CodeInvalidParams, "no")
		h.cause(k, Rejected)
	})
}

func TestN113_ThirdRetryAfterEndsAction(t *testing.T) {
	for _, older := range []bool{false, true} {
		each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
			k := queue(t, a, h)
			f := c.Take(a.method, "")
			if older {
				time.Sleep(StalledAfter)
				h.outbox()
				h.s.RetrySend(k)
				synctest.Wait()
				f = c.Take(a.method, "")
			}
			for range 2 {
				slowDown(c, f.ID)
				time.Sleep(5 * time.Second)
				synctest.Wait()
				f = c.Take(a.method, "")
			}
			slowDown(c, f.ID)
			h.cause(k, RateLimited)
			nextGoes(t, h, c)
		})
	}
}

// F2: an action whose answer is not understood may have been done: it keeps
// its row and holds its queue; retried and then refused, it ends.
func TestActionMayHaveRunStays(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		c.Send(`{"id":"` + c.Take(a.method, "").ID + `","error":"odd"}`)
		h.kept(k, InvalidReply)
		waits(t, h, c)
		h.s.RetrySend(k)
		synctest.Wait()
		c.ReplyError(c.Take(a.method, "").ID, proto.CodeDenied, "no")
		h.cause(k, Rejected)
	})
}

// F1 (N114): one never written ends as another user signs in, and is not
// sent when its own user is back.
func TestN114_ActionNeverWrittenEnds(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		c.Close()
		h.outbox()
		k := queue(t, a, h)
		n := h.srv.Accept()
		signInUser(t, n, a.server, "bob", generalList)
		h.waitState(Live)
		answerHistory(t, n)
		h.cause(k, OtherUser)
		nextGoes(t, h, n)
		n = back(t, a, h, n, "guest_1")
		noWrite(t, n, a.method, "one that ended")
	})
}

// N113, N114: one answered only with retry_after did not run: it ends.
func TestN114_ActionWaitingEnds(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		slowDown(c, c.Take(a.method, "").ID)
		n := back(t, a, h, c, "bob")
		h.cause(k, OtherUser)
		nextGoes(t, h, n)
	})
}

// F2: one written with no answer stays as another user signs in; one still
// in flight waits, and ends by its error, but not by a retry_after once
// another write of it went unanswered.
func TestActionWrittenAsAnother(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		c.Take(a.method, "")
		n := back(t, a, h, c, "bob")
		h.kept(k, OtherUser)
		waits(t, h, n)
	})
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		f := c.Take(a.method, "")
		c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		c.ReplyError(f.ID, proto.CodeDenied, "no")
		synctest.Wait()
		h.cause(k, Rejected) // the error is still its cause
		relisted(t, c)
		nextGoes(t, h, c)
	})
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		f := c.Take(a.method, "")
		c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		c.Send(`{"id":"` + f.ID + `","error":"odd"}`)
		h.kept(k, OtherUser) // it may have been done
		relisted(t, c)
		waits(t, h, c)
	})
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		f := c.Take(a.method, "")
		c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		slowDown(c, f.ID) // the first: the client's own count, not the third
		h.cause(k, OtherUser)
		relisted(t, c)
		nextGoes(t, h, c)
	})
}

// F2 (N4): one written whose next sign-in came too late stays.
func TestActionExpiredStays(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		c.Take(a.method, "")
		time.Sleep(2 * time.Minute)
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, a.server, "guest_1", generalList)
		h.waitState(Live)
		answerHistory(t, n)
		// Expired, or, its message not reloaded, Unavailable: either may
		// have been done, so it stays.
		synctest.Wait()
		if e := h.entryOf(k); e.State != Failed || !e.MayBePosted {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
		if len(h.refused) != 0 {
			t.Errorf("reported as ended: %+v", h.refused)
		}
		waits(t, h, n)
	})
}

// N198: an action with two frames out under one id ends at the first error;
// the reply to the other one is dropped, and nothing is reported twice.
func TestN198_ActionEndsAtFirstError(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		k := queue(t, a, h)
		f := c.Take(a.method, "")
		time.Sleep(StalledAfter)
		h.outbox()
		h.s.RetrySend(k)
		synctest.Wait()
		if g := c.Take(a.method, ""); g.ID != f.ID {
			t.Fatalf("written again as %s, want %s", g.ID, f.ID)
		}
		c.ReplyError(f.ID, proto.CodeDenied, "no")
		h.cause(k, Rejected)
		nextGoes(t, h, c)
		c.Reply(f.ID, `{}`)
		h.cause(k, Rejected)
		noWrite(t, c, a.method, "after both replies")
	})
}

// C5 (N143): an action whose room's recovery failed waits at its turn: it
// neither goes nor ends, and what is behind it waits too.
func TestN143_ActionWaitsOnFailedRecovery(t *testing.T) {
	each(t, func(t *testing.T, a action, h *harness, c *fakeserver.Conn) {
		c.Close()
		h.outbox()
		k := queue(t, a, h)
		n := h.srv.Accept()
		signInUser(t, n, a.server, "guest_1", generalAhead)
		h.waitState(Live)
		synctest.Wait()
		n.ReplyError(n.Take("history", `{"room_id":"general"}`).ID, -32603, "db down")
		noWrite(t, n, a.method, "after a failed recovery")
		if e := h.entryOf(k); e.State != Queued {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
		if len(h.refused) != 0 {
			t.Errorf("reported as ended: %+v", h.refused)
		}
		waits(t, h, n)
	})
}

// C6, C7 (F3, F4): a refused edit holds nothing, also as another user signs
// in; its retry goes alone, after what is in flight and what waits.
func TestEditRefusedHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.ReplyError(c.Take("message", "").ID, proto.CodeDenied, "no")
		if e := h.entryOf(k); !e.HoldsNothing {
			t.Fatalf("refused: %+v", e)
		}
		first := send(t, h, "general", "one")
		f1 := takePost(t, c, "one")
		second := send(t, h, "general", "two")
		h.s.RetrySend(k)
		synctest.Wait()
		noWrite(t, c, "message", "a write of the queue is in flight")
		c.Reply(f1.ID, `{}`)
		f2 := takePost(t, c, "two")
		noWrite(t, c, "message", "behind what waited")
		c.Reply(f2.ID, `{}`)
		synctest.Wait()
		c.ReplyError(c.Take("message", "").ID, proto.CodeDenied, "no")
		if e := h.entryOf(k); !e.HoldsNothing || e.Save.Text != "mine" {
			t.Errorf("refused again: %+v", e)
		}
		if !h.isGone(first) || !h.isGone(second) {
			t.Errorf("outbox %+v", h.ob)
		}
		c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		if e := h.entryOf(k); e.Failure.Cause != OtherUser || !e.HoldsNothing {
			t.Errorf("as another: %+v %+v", e, e.Failure)
		}
		relisted(t, c)
		nextGoes(t, h, c)
		// Its own user back: failed as before, and still holding nothing.
		c.Notify("user", `{"you":{"user_id":"guest_1"},"old":{"user_id":"guest_2"}}`)
		synctest.Wait()
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Rejected || !e.HoldsNothing || e.Save.Text != "mine" {
			t.Errorf("back: %+v %+v", e, e.Failure)
		}
		relisted(t, c)
		nextGoes(t, h, c)
		noWrite(t, c, "message", "a failed edit")
		h.cancel()
		h.runEnded()
	})
}

// C6 (F3): whether a failed edit holds its queue is decided by its own
// failure: the same before another user signs in, after, and with its own
// user back.
func TestEditHoldsAcrossUserRoundTrip(t *testing.T) {
	no := &proto.Error{Code: proto.CodeDenied, Message: "No"}
	for way, signIn := range roundTripWays {
		for _, tc := range []struct {
			fail  Failure
			maybe bool
			free  bool
		}{
			{Failure{Cause: Rejected, Err: no}, false, true},
			{Failure{Cause: Rejected, Err: no}, true, true},
			{Failure{Cause: TooLarge}, false, true},
			{Failure{Cause: RateLimited}, true, true},
			{Failure{Cause: Changed}, false, true},
			{Failure{Cause: Changed}, true, false},
			{Failure{Cause: NoEdit}, true, false},
			{Failure{Cause: Expired}, true, false},
			{Failure{Cause: InvalidReply}, true, false},
			{Failure{Cause: JoinRefused, Err: no}, false, false},
			{Failure{Cause: JoinRefused, Err: no}, true, false},
		} {
			t.Run(fmt.Sprintf("%s/%s/maybe=%v", way, tc.fail.Cause, tc.maybe), func(t *testing.T) {
				s := &Session{obPoke: make(chan struct{}, 1)}
				l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
				fail := tc.fail
				e := &entry{key: 1, user: "a", reqID: "r1", w: saveWrite{kind: SaveEdit, id: 5, baseLog: 5, room: "general"}, state: Failed, fail: &fail, maybe: tc.maybe}
				if tc.maybe {
					e.written, e.writtenWall = time.Now(), time.Now()
				}
				s.ob.entries, s.ob.user = []*entry{e}, "a"
				check := func(when string, cause FailCause) {
					t.Helper()
					if e.state != Failed || e.fail.Cause != cause || e.free() != tc.free || e.view(false).HoldsNothing != tc.free {
						t.Errorf("%s: %v %+v, holds nothing %v, want %v", when, e.state, e.fail, e.free(), tc.free)
					}
				}
				check("failed", tc.fail.Cause)
				signIn(l, "b")
				check("another user", OtherUser)
				signIn(l, "a")
				check("back", tc.fail.Cause)
			})
		}
	}
}

// C7 (F4): the retry of a post held behind a failed one sends those two, and
// leaves the edit ahead of them, which holds nothing.
func TestEditHoldingNothingNotRetriedWithHeldPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.ReplyError(c.Take("message", "").ID, proto.CodeDenied, "no")
		send(t, h, "general", "one")
		held := send(t, h, "general", "two")
		c.ReplyError(takePost(t, c, "one").ID, proto.CodeDenied, "no")
		if e := h.entryOf(held); e.State != Queued || !e.Held {
			t.Fatalf("behind the failed post: %+v", e)
		}
		h.s.RetrySend(held)
		c.Reply(takePost(t, c, "one").ID, `{}`)
		c.Reply(takePost(t, c, "two").ID, `{}`)
		noWrite(t, c, "message", "the edit was not asked for")
		if e := h.entryOf(k); e.State != Failed || !e.HoldsNothing {
			t.Errorf("the edit: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// F4: the retry of a failed post leaves an edit that holds nothing alone.
func TestEditHoldingNothingNotRetriedWithPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.ReplyError(c.Take("message", "").ID, proto.CodeDenied, "no")
		p := send(t, h, "general", "one")
		c.ReplyError(takePost(t, c, "one").ID, proto.CodeDenied, "no")
		synctest.Wait()
		h.s.RetrySend(p)
		c.Reply(takePost(t, c, "one").ID, `{}`)
		synctest.Wait()
		noWrite(t, c, "message", "the edit was not asked for")
		if e := h.entryOf(k); e.State != Failed || !e.HoldsNothing {
			t.Errorf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// F3: an edit with no usable answer may have been applied: it holds its
// queue.
func TestEditUnknownAnswerHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.Send(`{"id":"` + c.Take("message", "").ID + `","error":"odd"}`)
		if e := h.entryOf(k); e.State != Failed || e.HoldsNothing {
			t.Fatalf("entry %+v", e)
		}
		if threadBehind(t, h, c) {
			t.Error("the thread behind it was sent")
		}
		h.cancel()
		h.runEnded()
	})
}

// F3, F4: an edit never written fails as another user signs in, holds
// nothing, and goes, at the end of its queue, when its own user is back.
func TestEditNeverWrittenWaitsForItsUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Close()
		h.outbox()
		k, _ := h.s.EditMessage(base, "mine", nil)
		n := h.srv.Accept()
		signInUser(t, n, editServer, "bob", generalList)
		h.waitState(Live)
		answerHistory(t, n)
		synctest.Wait()
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || !e.HoldsNothing {
			t.Fatalf("as another: %+v %+v", e, e.Failure)
		}
		n.Close()
		h.outbox()
		n = h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		// The room's reload brings the message back.
		resumeAhead(t, n, richSnap("102", "103", "general", "original"))
		synctest.Wait()
		f, ok := n.TryTake("message", "")
		if !ok {
			e := h.entryOf(k)
			t.Fatalf("not sent: %+v %+v", e, e.Failure)
		}
		n.Reply(f.ID, `{}`)
		if !h.isGone(k) {
			t.Errorf("outbox %+v", h.ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// F6: the third retry_after of the join, or an answer of unknown shape, ends
// each deletion and reaction that waited for it; a post stays.
func TestJoinFailsActions(t *testing.T) {
	for name, fail := range map[string]func(t *testing.T, c *fakeserver.Conn){
		"third retry_after": func(t *testing.T, c *fakeserver.Conn) {
			for range 2 {
				waitReply(c, takeJoin(t, c).ID, 5)
				time.Sleep(5 * time.Second)
			}
			waitReply(c, takeJoin(t, c).ID, 5)
		},
		"unknown shape": func(t *testing.T, c *fakeserver.Conn) {
			c.Send(`{"id":"` + takeJoin(t, c).ID + `","error":"odd"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				del := changes["deletion"].do(t, h)
				react := joinReact(t, h, []string{"x"}, nil)
				p := joinPost(t, h, "one")
				fail(t, c)
				h.cause(del, JoinRefused)
				h.cause(react, JoinRefused)
				if e := h.entryOf(p); e.State != Failed {
					t.Errorf("the post: %+v", e)
				}
				noJoin(t, c, "one join for all of them")
				// What the two ended would have held goes with the post's
				// retry.
				h.s.RetryJoining(p)
				if e := h.entryOf(p); !e.RetryAt.IsZero() {
					time.Sleep(time.Until(e.RetryAt) + time.Second)
				}
				c.Reply(takeJoin(t, c).ID, `{}`)
				takePost(t, c, "one")
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C9 (F6): a deletion and a reaction that wait for a join each end with one
// report when it is refused, gets no answer in 30 s, or the server has no
// rooms.
func TestJoinEndsEachAction(t *testing.T) {
	noRooms := `{"apron":11,"auth":["guest"],"capabilities":["history","edit","reactions"],"title":"Fake"}`
	for name, tc := range map[string]struct {
		fail func(t *testing.T, h *harness, c *fakeserver.Conn)
		err  string // the error's words, "" for none
	}{
		"error":     {func(t *testing.T, _ *harness, c *fakeserver.Conn) { joinFail(c, takeJoin(t, c).ID) }, "nope"},
		"no answer": {func(t *testing.T, _ *harness, c *fakeserver.Conn) { takeJoin(t, c); unanswered(c) }, ""},
		"no rooms": {func(t *testing.T, h *harness, c *fakeserver.Conn) {
			takeJoin(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, noRooms, "guest_1", "")
			h.waitState(Live)
		}, ErrNoRooms},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				keys := []uint64{changes["deletion"].do(t, h), joinReact(t, h, []string{"x"}, nil), joinReact(t, h, []string{"y"}, nil)}
				tc.fail(t, h, c)
				for _, k := range keys {
					h.cause(k, JoinRefused)
					got := ""
					if err := h.endedOf(k).Failure.Err; err != nil {
						got = err.Message
					}
					if got != tc.err {
						t.Errorf("error %q, want %q", got, tc.err)
					}
				}
				if ob := h.outbox(); len(ob) != 0 {
					t.Errorf("outbox %+v", ob)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C9 (F2, F6): one that may have been done keeps its row when the join its
// retry waits for is refused, and holds its queue.
func TestJoinRefusedMayHaveRunStays(t *testing.T) {
	for name, tc := range map[string]struct {
		method string
		do     func(t *testing.T, h *harness) uint64
	}{
		"deletion": {"message", joinDelete},
		"reaction": {"reactions", func(t *testing.T, h *harness) uint64 { t.Helper(); return joinReact(t, h, []string{"x"}, nil) }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				k := tc.do(t, h)
				c.Reply(takeJoin(t, c).ID, `{}`)
				synctest.Wait()
				time.Sleep(RowAfter + time.Second)
				c.Send(`{"id":"` + taken(t, c, tc.method).ID + `","error":"odd"}`)
				h.kept(k, InvalidReply)
				// On a new connection the room is not joined.
				c = again(t, h, c, generalList)
				h.s.RetryJoining(k)
				joinFail(c, takeJoin(t, c).ID)
				h.kept(k, JoinRefused)
				if e := h.entryOf(k); !e.MayBePosted {
					t.Errorf("entry %+v", e)
				}
				p := joinPost(t, h, "one")
				noJoin(t, c, "behind one that stayed")
				if e := h.entryOf(p); e.State != Queued || !e.Held {
					t.Errorf("behind it: %+v", e)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C9 (F3): two edits that wait for one join send one room_join; refused, the
// first fails and holds the second, which asks for no join of its own.
func TestJoinOnceForTwoEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startChange(t)
		first, second := joinEdit(t, h, "new"), joinEdit(t, h, "newer")
		j := takeJoin(t, c)
		noJoin(t, c, "one for both")
		joinFail(c, j.ID)
		noJoin(t, c, "after the refusal")
		if e := h.entryOf(first); e.State != Failed || e.Failure.Cause != JoinRefused || e.HoldsNothing {
			t.Errorf("first %+v %+v", e, e.Failure)
		}
		if e := h.entryOf(second); e.State != Queued || !e.Held {
			t.Errorf("second %+v", e)
		}
		if len(h.joinsFailed) != 1 || !h.joinsFailed[0].Edit {
			t.Errorf("joins failed %+v", h.joinsFailed)
		}
		h.cancel()
		h.runEnded()
	})
}
