package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// generalList lists one tracked room, general, with nothing past 100.
const generalList = `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`

// signInAs plays a guest sign-in as uid, and the listing when the server
// has rooms.
func signInUser(t *testing.T, c *fakeserver.Conn, server, uid, rooms string) {
	t.Helper()
	c.SendServer(server)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"`+uid+`"}}`)
	if strings.Contains(server, `"rooms"`) {
		rl := c.Expect("room_list")
		c.Reply(rl.ID, rooms)
	}
}

// generalNew lists general with one record past 100, and other as before:
// on a reconnect, general resumes, and other needs nothing.
const generalNew = `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"101","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`

// liveRooms signs uid in on c with general and other, and completes both
// recoveries.
func liveRooms(h *harness, c *fakeserver.Conn, uid string) {
	h.t.Helper()
	signInUser(h.t, c, guestServer, uid, generalList)
	h.waitState(Live)
	recoverFirst(h.t, c)
	recoverFirst(h.t, c)
}

// recoverFirst answers a first recovery with an empty last page.
func recoverFirst(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	hr := c.Take("history", "")
	var p struct {
		Before string `json:"before"`
	}
	unmarshalT(t, hr.Params, &p)
	c.Reply(hr.ID, `{"more":false,"latest_log_id":"`+p.Before+`","history_log_id":"1"}`)
}

// resumeGeneral answers general's resume after generalNew with 101.
func resumeGeneral(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	hr := c.Take("history", `{"room_id":"general","after":"101"}`)
	c.Reply(hr.ID, page("101", "101", false, "101", "1", m("101", "101", "general")))
}

// membershipsByKey is the join and leave results noted so far, by key:
// their order across rooms is not fixed by the client.
func (h *harness) membershipsByKey() map[uint64]MembershipDone {
	m := make(map[uint64]MembershipDone, len(h.memberships))
	for _, d := range h.memberships {
		m[d.Key] = d
	}
	return m
}

// outbox returns the latest OutboxChanged, once the session is idle.
func (h *harness) outbox() []OutboxEntry {
	h.t.Helper()
	synctest.Wait()
	for {
		select {
		case e, ok := <-h.events:
			if !ok {
				return h.ob
			}
			h.note(e)
		default:
			return h.ob
		}
	}
}

// entryOf is the entry with key in the latest outbox.
func (h *harness) entryOf(key uint64) OutboxEntry {
	h.t.Helper()
	for _, e := range h.outbox() {
		if e.Key == key {
			return e
		}
	}
	h.t.Fatalf("no entry %d in the outbox %+v", key, h.ob)
	return OutboxEntry{}
}

func send(t *testing.T, h *harness, room, text string) uint64 {
	t.Helper()
	k, err := h.s.Send(Post{RoomID: room, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// takePost takes the post of text, and fails when there is none.
func takePost(t *testing.T, c *fakeserver.Conn, text string) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake("message", `{"body":{"text":"`+text+`"}}`)
	if !ok {
		t.Fatalf("no post of %q", text)
	}
	return f
}

// noPost fails on any post written.
func noPost(t *testing.T, c *fakeserver.Conn, where string) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake("message", ""); ok {
		t.Fatalf("%s: posted %s", where, f.Raw)
	}
}

// reconnectAs drops c, and signs uid in on the next connection with
// generalNew; general's resume is left to the caller.
func reconnectAs(h *harness, c *fakeserver.Conn, uid string) *fakeserver.Conn {
	h.t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := h.srv.Accept()
	signInUser(h.t, n, guestServer, uid, generalNew)
	h.waitState(Live)
	return n
}

// The pending row's states, and the entry goes when its result comes
// (docs/DESIGN.md §12 M2 Outbox). The params are §3.5.1's, exactly.
func TestOutboxStates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signInUser(t, c, guestServer, "guest_1", generalList)
		h.waitState(Live)
		k := send(t, h, "general", "hi")
		// The room is still recovering: the post waits.
		if e := h.entryOf(k); e.State != Queued {
			t.Fatalf("while recovering: %v", e.State)
		}
		noPost(t, c, "while recovering")
		recoverFirst(t, c)
		recoverFirst(t, c)
		f := takePost(t, c, "hi")
		if string(f.Params) != `{"room_id":"general","body":{"text":"hi","format":"plain"}}` {
			t.Errorf("params %s", f.Params)
		}
		if e := h.entryOf(k); e.State != Sending || e.Written.IsZero() || e.NoReply || e.Stalled {
			t.Fatalf("after the write: %+v", e)
		}
		c.Reply(f.ID, `{"message_id":"101"}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// A reply and mentions are sent as §3.5.4 and §3.5.5 have them; a post without a room
// has no room_id.
func TestOutboxParams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		if _, err := h.s.Send(Post{RoomID: "general", Text: "**re**", Format: "markdown", ReplyTo: "101", Mentions: []string{"bob"}}); err != nil {
			t.Fatal(err)
		}
		f := takePost(t, c, "**re**")
		if want := `{"room_id":"general","body":{"text":"**re**","format":"markdown","mentions":["bob"]},"reply_to":{"message_id":"101"}}`; string(f.Params) != want {
			t.Errorf("params %s\nwant %s", f.Params, want)
		}
		c.Reply(f.ID, `{}`)
		send(t, h, "", "lobby")
		if f := takePost(t, c, "lobby"); string(f.Params) != `{"body":{"text":"lobby","format":"plain"}}` {
			t.Errorf("without a room: %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// A message queued offline is sent after a 10-minute outage (docs/DESIGN.md
// §12 M2 Outbox).
func TestOutboxQueuedSentAfterLongOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.Close()
		h.nextBackoff()
		k := send(t, h, "general", "later")
		if e := h.entryOf(k); e.State != Queued || !e.Written.IsZero() {
			t.Fatalf("offline: %+v", e)
		}
		start := time.Now()
		for time.Since(start) < 10*time.Minute {
			srv.Accept().Close() // each attempt fails
		}
		h.outbox() // past the Backoffs
		c = srv.Accept()
		signInUser(t, c, guestServer, "guest_1", generalNew)
		h.waitState(Live)
		resumeGeneral(t, c)
		f := takePost(t, c, "later")
		c.Reply(f.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// N4: a post written and not answered is sent again with the same id when
// the next sign-in, as the same user, is within 60 s of the write, after
// the room's recovery; later, it fails and is not sent, and a retry sends it
// with the same id (docs/DESIGN.md §12 M2 Outbox: 30 s and 90 s before the
// reconnect).
func TestN4_ResendOnlyWithin60s(t *testing.T) {
	for _, tc := range []struct {
		before time.Duration
		resent bool
	}{
		{30 * time.Second, true},
		{59 * time.Second, true}, // + the backoff's 0.5 s
		{61 * time.Second, false},
		{90 * time.Second, false},
	} {
		t.Run(tc.before.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k := send(t, h, "general", "once")
				id := takePost(t, c, "once").ID
				time.Sleep(tc.before)
				c.Close()
				if e := h.entryOf(k); e.State != Unconfirmed {
					t.Fatalf("after the drop: %v", e.State)
				}
				c = reconnectAs(h, c, "guest_1")
				if !tc.resent {
					if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Expired || !e.MayBePosted {
						t.Fatalf("at the sign-in: %+v", e)
					}
					resumeGeneral(t, c)
					noPost(t, c, "expired")
					h.s.RetrySend(k)
					// A retry keeps the mark: the server may have the first write.
					if e := h.entryOf(k); !e.MayBePosted {
						t.Fatalf("after R: %+v", e)
					}
				} else {
					noPost(t, c, "before the recovery")
					if e := h.entryOf(k); e.State != Unconfirmed {
						t.Fatalf("at the sign-in: %+v", e)
					}
					resumeGeneral(t, c)
				}
				if f := takePost(t, c, "once"); f.ID != id {
					t.Fatalf("sent with id %s, want %s", f.ID, id)
				} else {
					c.Reply(f.ID, `{}`)
				}
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the result: %+v", ob)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// An identity change fails every entry, and nothing is sent (docs/DESIGN.md
// §5.4, §5.7 step 2; §12 M2 Outbox); a retry sends as the new user with a new
// id, in order.
func TestOutboxIdentityChangeFailsAll(t *testing.T) {
	for _, how := range []string{"reconnect", "notification"} {
		t.Run(how, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k1 := send(t, h, "general", "one")
				id1 := takePost(t, c, "one").ID
				k2 := send(t, h, "general", "two")
				if how == "reconnect" {
					c = reconnectAs(h, c, "guest_2")
					resumeGeneral(t, c)
				} else {
					c.Notify("user", `{"you":{"user_id":"guest_2"}}`)
					rl := c.Take("room_list", "")
					c.Reply(rl.ID, generalNew)
					resumeGeneral(t, c)
					// In flight: it waits for its answer (found by the code
					// review); an error then fails it as another user's.
					if e := h.entryOf(k1); e.State != Sending {
						t.Fatalf("in flight: %+v", e)
					}
					c.ReplyError(id1, proto.CodeDenied, "No")
				}
				for _, k := range []uint64{k1, k2} {
					e := h.entryOf(k)
					if e.State != Failed || e.Failure.Cause != OtherUser || e.Failure.MadeAs != "guest_1" || e.Failure.Now != "guest_2" {
						t.Fatalf("entry %d: %+v", k, e)
					}
				}
				noPost(t, c, "after the identity change")
				h.s.RetrySend(k2)
				f := takePost(t, c, "one")
				if f.ID == id1 {
					t.Error("sent as another user with the same id")
				}
				noPost(t, c, "before the first's result")
				c.Reply(f.ID, `{}`)
				c.Reply(takePost(t, c, "two").ID, `{}`)
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the results: %+v", ob)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// A post made before the first sign-in takes its identity (agreed for
// M2.3b1).
func TestOutboxBeforeFirstSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		k := send(t, h, "", "early")
		c := srv.Accept()
		signInUser(t, c, plainServer, "guest_9", "")
		h.waitState(Live)
		c.Reply(takePost(t, c, "early").ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("entry %d after the result: %+v", k, ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// An error result fails the entry, and keeps its text; an unknown code
// too (P-M2 item 30). The post behind it waits, and a retry of either sends
// them in the original order (V-UX-7).
func TestOutboxFailedHeadHolds(t *testing.T) {
	for _, code := range []int{proto.CodeDenied, -31999} {
		for _, retryOn := range []int{0, 1} {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k1 := send(t, h, "general", "first")
				k2 := send(t, h, "general", "second")
				f := takePost(t, c, "first")
				noPost(t, c, "before the first's result")
				c.ReplyError(f.ID, code, "No")
				e := h.entryOf(k1)
				if e.State != Failed || e.Failure.Cause != Rejected || e.Failure.Err.Code != int64(code) || e.Post.Text != "first" {
					t.Fatalf("first: %+v", e)
				}
				if e := h.entryOf(k2); e.State != Queued || !e.Held {
					t.Fatalf("second: %+v", e)
				}
				noPost(t, c, "behind a failed head")
				h.s.RetrySend([]uint64{k1, k2}[retryOn])
				g := takePost(t, c, "first")
				if g.ID != f.ID {
					t.Errorf("R: id %s, want %s", g.ID, f.ID)
				}
				noPost(t, c, "before the retried first's result")
				c.Reply(g.ID, `{}`)
				c.Reply(takePost(t, c, "second").ID, `{}`)
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the results: %+v", ob)
				}
				h.cancel()
				h.runEnded()
			})
		}
	}
}

// DiscardSend takes one entry out, and the queue moves on.
func TestOutboxDiscard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k1 := send(t, h, "general", "first")
		send(t, h, "general", "second")
		c.ReplyError(takePost(t, c, "first").ID, proto.CodeDenied, "No")
		h.outbox()
		got, ok := h.s.DiscardSend(k1)
		if !ok || got.Post.Text != "first" || got.State != Failed {
			t.Fatalf("discarded %+v %v", got, ok)
		}
		if _, ok := h.s.DiscardSend(k1); ok {
			t.Error("discarded twice")
		}
		c.Reply(takePost(t, c, "second").ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// A discard of a post being sent, still without a reply: the next post goes at
// once, the discarded post's call is forgotten on the connection, and its
// late result changes nothing (docs/DESIGN.md §5.4).
func TestOutboxDiscardWhileSending(t *testing.T) {
	for name, late := range map[string]bool{"forgotten": false, "late result": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k1 := send(t, h, "general", "first")
				k2 := send(t, h, "general", "second")
				first := takePost(t, c, "first")
				noPost(t, c, "behind the first")
				got, ok := h.s.DiscardSend(k1)
				if !ok || got.Post.Text != "first" || got.State != Sending {
					t.Fatalf("discarded %+v %v", got, ok)
				}
				second := takePost(t, c, "second")
				if late {
					c.Reply(first.ID, `{"message_id":"102"}`)
					if ob := h.outbox(); len(ob) != 1 || ob[0].Key != k2 || ob[0].State != Sending {
						t.Fatalf("after the late result: %+v", ob)
					}
				} else {
					// The connection refuses another request with the id of a call
					// it still waits for.
					onLoop(h, func(l *loop) {
						if _, err := l.conn.Start(context.Background(), first.ID, "ping", nil); err != nil {
							t.Errorf("the discarded post's id: %v, want it forgotten", err)
						}
					})
				}
				c.Reply(second.ID, `{}`)
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the result: %+v", ob)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// Queues are per room, and a post without room_id has its own: a failed
// head holds only its room (docs/DESIGN.md §5.4).
func TestOutboxQueuesPerRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		send(t, h, "general", "g1")
		send(t, h, "general", "g2")
		send(t, h, "other", "o1")
		send(t, h, "", "n1")
		synctest.Wait()
		c.ReplyError(takePost(t, c, "g1").ID, proto.CodeDenied, "No")
		c.Reply(takePost(t, c, "o1").ID, `{}`)
		c.Reply(takePost(t, c, "n1").ID, `{}`)
		noPost(t, c, "behind general's failed head")
		if ob := h.outbox(); len(ob) != 2 || ob[0].Post.Text != "g1" || !ob[1].Held {
			t.Fatalf("outbox %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// A frame over 256 KiB encoded is not sent, and the text stays with the
// caller (P-m8); one of exactly 256 KiB is.
func TestOutboxTooLarge(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/ws"})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := proto.EncodeRequest(proto.NewRequestID(), proto.MethodMessage, paramsOf(Post{RoomID: "general", Format: "plain"}))
	if err != nil {
		t.Fatal(err)
	}
	fits := strings.Repeat("a", proto.MaxFrameSize-len(empty))
	if _, err := s.Send(Post{RoomID: "general", Text: fits}); err != nil {
		t.Errorf("exactly the limit: %v", err)
	}
	_, err = s.Send(Post{RoomID: "general", Text: fits + "a"})
	var tl *proto.TooLargeError
	if !errors.As(err, &tl) || tl.Size != proto.MaxFrameSize+1 {
		t.Errorf("one byte over: %v", err)
	}
	if n := len(s.ob.entries); n != 1 {
		t.Errorf("%d entries, want 1", n)
	}
}

// A too_large result fails the entry and keeps the text (P-m8).
func TestOutboxServerTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "big")
		c.ReplyError(takePost(t, c, "big").ID, proto.CodeTooLarge, "Too large")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != TooLarge || e.Post.Text != "big" {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// A post that waits 6 s shows no reply (V-UX-12); at 30 s it is stalled
// and holds its queue; a retry writes it again with the same id, and the result
// resolves it (docs/DESIGN.md §5.3, §5.4).
func TestOutboxNoReplyAndStalled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "slow")
		k2 := send(t, h, "general", "next")
		f := takePost(t, c, "slow")
		h.s.RetrySend(k) // not stalled yet: nothing
		time.Sleep(NoReplyAfter - time.Millisecond)
		if e := h.entryOf(k); e.NoReply {
			t.Fatal("no reply before 6 s")
		}
		noPost(t, c, "R before 30 s")
		time.Sleep(time.Millisecond)
		if e := h.entryOf(k); !e.NoReply || e.Stalled {
			t.Fatalf("at 6 s: %+v", e)
		}
		time.Sleep(StalledAfter - NoReplyAfter)
		if e := h.entryOf(k); !e.Stalled || e.State != Sending {
			t.Fatalf("at 30 s: %+v", e)
		}
		if e := h.entryOf(k2); !e.Held {
			t.Fatalf("behind a stalled head: %+v", e)
		}
		h.s.RetrySend(k)
		if g := takePost(t, c, "slow"); g.ID != f.ID {
			t.Fatalf("R: id %s, want %s", g.ID, f.ID)
		}
		if e := h.entryOf(k); e.Stalled || e.NoReply {
			t.Fatalf("after R: %+v", e)
		}
		c.Reply(f.ID, `{}`) // the first write's result
		c.Reply(takePost(t, c, "next").ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the results: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// N113: a retry_after reply to a post is taken as not executed. The entry
// waits the delay, clamped (an absent one is the least wait), holding its
// queue, then is written again with the same id and params; the wait is
// kept over a reconnect as the same user; the third in a row fails it, and
// a retry sends it again with the same id once that answer's delay is over.
func TestN113_RetryAfterWaitsAndResendsSameID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "limited")
		k2 := send(t, h, "general", "behind")
		f := takePost(t, c, "limited")
		retryAfter := func(id, data string) {
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down"` + data + `}}`)
		}

		// An absent delay: the least wait, 1 s.
		retryAfter(f.ID, "")
		at := time.Now()
		if e := h.entryOf(k); e.State != Queued || !e.RetryAt.Equal(at.Add(MinRetryAfter)) {
			t.Fatalf("after retry_after: %+v (now %v)", e, at)
		}
		if e := h.entryOf(k2); !e.Held {
			t.Fatalf("behind a wait: %+v", e)
		}
		h.s.RetrySend(k) // a retry does nothing during the wait
		time.Sleep(MinRetryAfter - time.Millisecond)
		noPost(t, c, "during the wait")
		time.Sleep(time.Millisecond)
		g := takePost(t, c, "limited")
		if g.ID != f.ID || string(g.Params) != string(f.Params) {
			t.Fatalf("resent %s, want %s", g.Raw, f.Raw)
		}

		// A 30 s wait is kept over a reconnect as the same user.
		retryAfter(g.ID, `,"data":{"retry_after":30}`)
		h.outbox()
		time.Sleep(10 * time.Second)
		c = reconnectAs(h, c, "guest_1")
		resumeGeneral(t, c)
		noPost(t, c, "inside the wait, after the reconnect")
		time.Sleep(time.Until(h.entryOf(k).RetryAt))
		third := takePost(t, c, "limited")
		if third.ID != f.ID {
			t.Fatalf("after the reconnect: id %s, want %s", third.ID, f.ID)
		}

		// The third in a row fails it; a retry sends it again with the same id.
		retryAfter(third.ID, `,"data":{"retry_after":5}`)
		e := h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != RateLimited || e.Failure.Err.Code != proto.CodeRetryAfter {
			t.Fatalf("third: %+v", e)
		}
		// A retry waits out the third answer's delay (agreed for M2.3b1).
		if !e.RetryAt.Equal(time.Now().Add(5 * time.Second)) {
			t.Fatalf("third: the delay was not kept: %+v", e)
		}
		h.s.RetrySend(k)
		if e := h.entryOf(k); e.State != Queued || e.RetryAt.IsZero() {
			t.Fatalf("R during the delay: %+v", e)
		}
		noPost(t, c, "R inside the third delay")
		time.Sleep(5 * time.Second)
		if r := takePost(t, c, "limited"); r.ID != f.ID {
			t.Fatalf("R: id %s, want %s", r.ID, f.ID)
		} else {
			c.Reply(r.ID, `{}`)
		}
		c.Reply(takePost(t, c, "behind").ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the results: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// N113: a delay past an hour waits an hour (docs/DESIGN.md §9.8); an
// identity change fails a waiting entry.
func TestN113_RetryAfterClampedAndIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "limited")
		f := takePost(t, c, "limited")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Later","data":{"retry_after":99999}}}`)
		if e := h.entryOf(k); !e.RetryAt.Equal(time.Now().Add(MaxRetryAfter)) {
			t.Fatalf("clamp: %+v", e)
		}
		reconnectAs(h, c, "guest_2")
		// The wait is kept, in case guest_1 comes back.
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || e.RetryAt.IsZero() {
			t.Fatalf("after the identity change: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// A room whose recovery failed does not hold its posts (agreed for
// M2.3b1): a queued post is written, and an unconfirmed one inside 60 s is
// written again with its id.
func TestOutboxFailedRecoveryDoesNotHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "sent")
		id := takePost(t, c, "sent").ID
		c.Close()
		h.outbox()
		k2 := send(t, h, "general", "queued")
		c = h.srv.Accept()
		signInUser(t, c, guestServer, "guest_1", generalNew)
		h.waitState(Live)
		noPost(t, c, "while recovering")
		hr := c.Take("history", `{"room_id":"general"}`)
		c.ReplyError(hr.ID, proto.CodeDenied, "No history for you")
		g := takePost(t, c, "sent")
		if g.ID != id {
			t.Fatalf("id %s, want %s", g.ID, id)
		}
		c.Reply(g.ID, `{}`)
		c.Reply(takePost(t, c, "queued").ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("entries %d, %d after the results: %+v", k, k2, ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// FuzzOutboxReply: whatever error a post gets, the entry is failed or
// waits a clamped delay, and its text is kept; a result removes it.
func FuzzOutboxReply(f *testing.F) {
	f.Add(int64(proto.CodeRetryAfter), []byte(`{"retry_after":5}`), 0, false)
	f.Add(int64(proto.CodeRetryAfter), []byte(`{"retry_after":-1}`), 2, false)
	f.Add(int64(proto.CodeRetryAfter), []byte(`[]`), 0, false)
	f.Add(int64(proto.CodeDenied), []byte(nil), 0, false)
	f.Add(int64(0), []byte(nil), 0, true)
	f.Fuzz(func(t *testing.T, code int64, data []byte, retries int, ok bool) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
		e := &entry{key: 1, post: Post{Text: "keep"}, reqID: "r1", state: Sending, retries: waitCount(retries % MaxRetryAfters)}
		s.ob.entries = []*entry{e}
		var err error
		if !ok {
			err = &proto.Error{Code: code, Message: "m", Data: data}
		}
		now := time.Now()
		var res jsontext.Value
		if ok {
			res = jsontext.Value(`{"message_id":"1"}`)
		}
		if !l.outboxReply("r1", res, err) {
			t.Fatal("not taken")
		}
		if ok {
			if len(s.ob.entries) != 0 || len(s.ob.confirmed) != 1 || s.ob.confirmed[0].MessageID != "1" {
				t.Fatalf("a result: entries %v, confirmed %v", s.ob.entries, s.ob.confirmed)
			}
			return
		}
		if len(s.ob.entries) != 1 || e.post.Text != "keep" {
			t.Fatalf("entries %v", s.ob.entries)
		}
		switch e.state {
		case Failed:
			if e.fail == nil || e.fail.Err == nil {
				t.Fatalf("failed without a cause: %+v", e)
			}
		case Queued:
			if code != proto.CodeRetryAfter {
				t.Fatalf("queued after code %d", code)
			}
			if d := e.retryAt.Sub(now); d < MinRetryAfter || d > MaxRetryAfter+time.Second {
				t.Fatalf("wait %v", d)
			}
		default:
			t.Fatalf("state %v", e.state)
		}
	})
}

// failingTransport fails every write.
type failingTransport struct{}

func (failingTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (failingTransport) WriteFrame(context.Context, []byte) error { return io.ErrClosedPipe }
func (failingTransport) Close() error                             { return nil }

// A post whose write failed part way may have been read: it is
// unconfirmed. One never written (the connection was closed) stays as it
// was: queued, or unconfirmed for a post written before.
func TestOutboxWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		closed bool
		prev   EntryState
		want   EntryState
		stamp  bool // Written set by this write
	}{
		{"failed write", false, Queued, Unconfirmed, true},
		{"closed, queued", true, Queued, Queued, false},
		{"closed, unconfirmed", true, Unconfirmed, Unconfirmed, false},
		{"closed, rewrite", true, Sending, Unconfirmed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
			l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
			l.life = t.Context()
			l.conn = proto.NewConn(failingTransport{}, nil, nil)
			if tc.closed {
				l.conn.Close()
			}
			e := &entry{key: 1, post: Post{Text: "x"}, params: paramsOf(Post{Text: "x", Format: "plain"}), reqID: "r1", state: tc.prev}
			s.ob.entries = []*entry{e}
			l.write(e)
			if e.state != tc.want || e.written.IsZero() == tc.stamp {
				t.Errorf("state %v written %v, want %v (stamped %v)", e.state, e.written, tc.want, tc.stamp)
			}
		})
	}
}

// Found by the code review: an invalid reply to a post (one that fits no
// shape of §1.1) fails it, instead of leaving it sending with no call to
// answer it, holding its room's queue.
func TestOutboxInvalidReplyFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "odd")
		f := takePost(t, c, "odd")
		c.Send(`{"id":"` + f.ID + `","error":"not an object"}`)
		e := h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != InvalidReply || e.Post.Text != "odd" {
			t.Fatalf("after an invalid reply: %+v", e)
		}
		h.s.RetrySend(k)
		if g := takePost(t, c, "odd"); g.ID != f.ID {
			t.Errorf("R: id %s, want %s", g.ID, f.ID)
		}
		h.cancel()
		h.runEnded()
	})
}

// Found by the code review: a post in flight when the identity changes
// waits for its answer, so that a retry cannot post it a second time as the
// new user. Its result removes it; an error fails it as another user's.
func TestOutboxIdentityChangeWhileSending(t *testing.T) {
	for _, ok := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			liveRooms(h, c, "guest_1")
			k := send(t, h, "general", "in flight")
			f := takePost(t, c, "in flight")
			c.Notify("user", `{"you":{"user_id":"guest_2"}}`)
			rl := c.Take("room_list", "")
			c.Reply(rl.ID, generalNew)
			resumeGeneral(t, c)
			if e := h.entryOf(k); e.State != Sending {
				t.Fatalf("in flight after the identity change: %+v", e)
			}
			h.s.RetrySend(k) // not stalled: nothing
			noPost(t, c, "R in flight")
			if ok {
				c.Reply(f.ID, `{}`)
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the result: %+v", ob)
				}
			} else {
				c.ReplyError(f.ID, proto.CodeDenied, "No")
				if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
					t.Fatalf("after an error: %+v", e)
				}
			}
			h.cancel()
			h.runEnded()
		})
	}
}

// Found by the code review: a retry_after wait that ends while the post
// cannot be written (its room is recovering) is reported: RetryAt goes,
// and the rows behind are no longer held.
func TestN113_WaitEndReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "limited")
		send(t, h, "general", "behind")
		f := takePost(t, c, "limited")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow","data":{"retry_after":5}}}`)
		h.outbox()
		c = reconnectAs(h, c, "guest_1") // general's resume is not answered
		time.Sleep(6 * time.Second)
		ob := h.outbox()
		if e := h.entryOf(k); !e.RetryAt.IsZero() || e.State != Queued {
			t.Fatalf("after the wait: %+v", e)
		}
		if ob[1].Held {
			t.Errorf("still held after the wait: %+v", ob[1])
		}
		noPost(t, c, "while recovering")
		h.cancel()
		h.runEnded()
	})
}

// Found by the code review: a retry during the write of a rewrite does not
// write it a third time.
func TestOutboxRewriteClearedOnWrite(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
	l := &loop{s: s}
	l.life = t.Context()
	e := &entry{key: 1, post: Post{Text: "x"}, params: paramsOf(Post{Text: "x", Format: "plain"}), reqID: "r1", state: Sending, stalled: true, rewrite: true}
	s.ob.entries = []*entry{e}
	l.conn = proto.NewConn(hookTransport{func() { s.RetrySend(1) }}, nil, nil)
	l.write(e)
	if e.rewrite {
		t.Error("rewrite still set after the write")
	}
}

// hookTransport runs a hook during each write, which succeeds.
type hookTransport struct{ during func() }

func (hookTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (h hookTransport) WriteFrame(context.Context, []byte) error { h.during(); return nil }
func (hookTransport) Close() error                               { return nil }

// Found by the code review: a stale due message does not orphan the timer
// armed after it, and arming for the same deadline keeps the timer.
func TestOutboxTimerGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, ctx: t.Context(), msgs: make(chan any, 4)}
		s.ob.entries = []*entry{{key: 1, state: Sending, written: time.Now()}}
		l.armOutbox(time.Now())
		first := l.obDue
		l.armOutbox(time.Now())
		if l.obDue != first {
			t.Error("armed again for the same deadline")
		}
		_ = l.handle(outboxDueMsg{gen: l.obGen - 1}) // stale
		if l.obDue == nil {
			t.Error("a stale due message dropped the current timer")
		}
		l.stopTimers()
	})
}

// Found by the code review: a wait that ends while the step writes another
// entry is due at once, not at the next frame or key, and only once.
func TestOutboxWaitEndsDuringAWrite(t *testing.T) {
	const write, left = 2 * time.Second, time.Second // the wait ends inside the write
	lab := func() *entry {
		return &entry{key: 2, post: Post{RoomID: "lab", Text: "x"}, params: paramsOf(Post{RoomID: "lab", Text: "x", Format: "plain"}), reqID: "r2", state: Queued}
	}
	tests := map[string]struct {
		wait func(l *loop) *entry
		over func(l *loop, e *entry) bool
	}{
		"retry_after": {
			func(*loop) *entry {
				e := lab()
				e.retryAt = time.Now().Add(left)
				return e
			},
			func(_ *loop, e *entry) bool { return e.state == Sending },
		},
		"the join's answer": {
			func(l *loop) *entry {
				e := lab()
				e.joinDue = true
				j := l.s.ob.join("lab")
				j.reqID, j.sent = "j1", time.Now().Add(left-StalledAfter)
				l.heard()
				return e
			},
			func(_ *loop, e *entry) bool { return e.state == Failed },
		},
		"the row": {
			func(l *loop) *entry {
				e := lab()
				e.w, e.joinDue = reactWrite{msg: 110, room: "lab", adds: []string{"x"}}, true
				l.st.side.listed = true
				l.st.joinAnsweredRooms = map[string]time.Time{"lab": time.Now().Add(left - RowAfter)}
				return e
			},
			func(l *loop, e *entry) bool { return !l.rowBy(e).After(time.Now()) && e.state != Queued },
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &Session{obPoke: make(chan struct{}, 1), events: make(chan Event, 8), log: slog.New(slog.DiscardHandler)}
				l := &loop{
					s: s, ctx: t.Context(), msgs: make(chan any, 4), state: Live,
					st:     &sessionState{store: store.New(store.Config{}), tracks: map[string]*track{}},
					server: &proto.Server{Capabilities: []string{"rooms", "reactions"}},
				}
				l.life, l.base = t.Context(), time.Now().Add(-time.Minute)
				l.conn = proto.NewConn(hookTransport{func() { time.Sleep(write) }}, nil, nil)
				defer l.stopTimers()
				// A stalled post of another room that a retry writes again.
				other := &entry{key: 1, post: Post{Text: "x"}, params: paramsOf(Post{Text: "x", Format: "plain"}), reqID: "r1", state: Sending, noReply: true, stalled: true, heard: true, rewrite: true}
				waits := tt.wait(l)
				s.ob.entries = []*entry{other, waits}

				l.outboxStep()
				synctest.Wait()
				if tt.over(l, waits) {
					t.Fatal("over before the step")
				}
				if len(l.msgs) != 1 {
					t.Fatalf("%d due messages after the write, want 1", len(l.msgs))
				}
				if err := l.handle(<-l.msgs); err != nil {
					t.Fatal(err)
				}
				l.outboxStep()
				synctest.Wait()
				if !tt.over(l, waits) {
					t.Errorf("not over: %+v", waits)
				}
				if len(l.msgs) != 0 {
					t.Error("due again at once")
				}
			})
		})
	}
}

// N4, found by the spec review: the 60 s rule reads the wall clock too,
// since the monotonic clock stops while the machine sleeps; an hour asleep
// is not 5 s.
func TestN4_SleepCountsOnTheWallClock(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	now := time.Now()
	asleep := &entry{key: 1, user: "u", state: Unconfirmed, written: now.Add(-5 * time.Second), writtenWall: now.Round(0).Add(-time.Hour)}
	awake := &entry{key: 2, user: "u", state: Unconfirmed, written: now.Add(-5 * time.Second), writtenWall: now.Round(0).Add(-5 * time.Second)}
	s.ob.entries = []*entry{asleep, awake}
	l.outboxSignedIn("u")
	if asleep.state != Failed || asleep.fail.Cause != Expired {
		t.Errorf("an hour on the wall clock: %v %+v", asleep.state, asleep.fail)
	}
	if awake.state != Unconfirmed {
		t.Errorf("5 s on both clocks: %v", awake.state)
	}
}

// A post without text is invalid_params (§3.5.1): Send refuses it, so it
// cannot hold its room's queue as a failed head.
func TestOutboxEmptyPost(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/ws"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(Post{RoomID: "general"}); !errors.Is(err, ErrEmptyPost) {
		t.Errorf("Send = %v", err)
	}
	if len(s.ob.entries) != 0 {
		t.Error("queued")
	}
}

// N114: the same account under a new user_id (§3.3.3 old) fails the
// entries as another identity's, and says it is the same account.
func TestN114_SameAccountRenameFailsEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "ada")
		c.Close()
		h.outbox()
		k := send(t, h, "general", "queued")
		c = h.srv.Accept()
		signInUser(t, c, guestServer, "ada", generalNew)
		h.waitState(Live)
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		e := h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != OtherUser || !e.Failure.SameAccount || e.Failure.MadeAs != "ada" || e.Failure.Now != "ada2" {
			t.Fatalf("after the rename: %+v %+v", e, e.Failure)
		}
		h.cancel()
		h.runEnded()
	})
}

// A late result to an id that a retry replaced means the post was posted: the
// entry goes, and the new id's result is ignored (found by the code
// review).
func TestOutboxLateResultToReplacedID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "slow")
		old := takePost(t, c, "slow").ID
		c.Notify("user", `{"you":{"user_id":"guest_2"}}`)
		c.Reply(c.Take("room_list", "").ID, generalNew)
		resumeGeneral(t, c)
		time.Sleep(StalledAfter)
		h.outbox()       // the loop marked it stalled
		h.s.RetrySend(k) // stalled as another user: it fails
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
			t.Fatalf("R on a stalled post of another user: %+v", e)
		}
		h.s.RetrySend(k)
		nw := takePost(t, c, "slow")
		if nw.ID == old {
			t.Fatal("sent as another user with the same id")
		}
		c.Reply(old, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the old id's result: %+v", ob)
		}
		c.Reply(nw.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the new id's result: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// N115: a result reports the post with its message_id, and whether it was
// written more than once: a deduplicated resend's result has no broadcast
// of its own, so the UI can tell when the message is not in the store.
func TestN115_ConfirmedCarriesMessageID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "once")
		c.Reply(takePost(t, c, "once").ID, `{"message_id":"101"}`)
		confirmed := func() []Confirmed {
			synctest.Wait()
			var all []Confirmed
			for {
				select {
				case e := <-h.events:
					h.note(e)
					if oc, ok := e.(OutboxChanged); ok {
						all = append(all, oc.Confirmed...)
					}
				default:
					return all
				}
			}
		}
		if got := confirmed(); len(got) != 1 || got[0].Key != k || got[0].MessageID != "101" || got[0].Resent || got[0].Held || got[0].Post.Text != "once" {
			t.Fatalf("confirmed %+v", got)
		}

		k2 := send(t, h, "general", "twice")
		takePost(t, c, "twice")
		c = reconnectAs(h, c, "guest_1")
		resumeGeneral(t, c)
		c.Reply(takePost(t, c, "twice").ID, `{"message_id":"bad id"}`)
		if got := confirmed(); len(got) != 1 || got[0].Key != k2 || got[0].MessageID != "" || !got[0].Resent {
			t.Fatalf("after a resend: %+v", got)
		}
		// Its broadcast came first: the store holds it (Held), so the UI
		// has no sent row to show.
		kb := send(t, h, "general", "seen")
		id := takePost(t, c, "seen").ID
		c.Notify("message", m("102", "102", "general"))
		c.Reply(id, `{"message_id":"102"}`)
		if got := confirmed(); len(got) != 1 || got[0].Key != kb || !got[0].Held {
			t.Fatalf("after its broadcast: %+v", got)
		}
		// Only embedded in a reply that came first (found in the M2.3b2
		// code review): no row of the room (N25), so not Held.
		ke := send(t, h, "general", "quoted")
		id = takePost(t, c, "quoted").ID
		c.Notify("message", `{"message_id":"104","log_id":"104","room_id":"general","from":{"user_id":"u"},"body":{"text":"re"},"reply_to":`+m("103", "103", "general")+`}`)
		c.Reply(id, `{"message_id":"103"}`)
		if got := confirmed(); len(got) != 1 || got[0].Key != ke || got[0].Held {
			t.Fatalf("only embedded: %+v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// A post failed as another user's goes back to where it was when its user
// signs in again (agreed in the M2.3b1 spec review): never written, it is
// sent; written, the 60 s rule decides.
func TestOutboxUserComesBack(t *testing.T) {
	for _, away := range []time.Duration{10 * time.Second, 70 * time.Second} {
		t.Run(away.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				kw := send(t, h, "general", "written")
				id := takePost(t, c, "written").ID
				c.Close()
				h.outbox()
				kq := send(t, h, "other", "queued")
				c = h.srv.Accept()
				signInUser(t, c, guestServer, "guest_2", generalNew)
				h.waitState(Live)
				resumeGeneral(t, c)
				for _, k := range []uint64{kw, kq} {
					if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
						t.Fatalf("as guest_2: %+v", e)
					}
				}
				time.Sleep(away)
				c = reconnectAs(h, c, "guest_1")
				c.Reply(takePost(t, c, "queued").ID, `{}`)
				// general is at 101 already: no resume on this connection.
				if away < ResendWindow {
					if g := takePost(t, c, "written"); g.ID != id {
						t.Errorf("resent with id %s, want %s", g.ID, id)
					}
				} else {
					if e := h.entryOf(kw); e.State != Failed || e.Failure.Cause != Expired {
						t.Fatalf("back after %v: %+v", away, e)
					}
					noPost(t, c, "expired")
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// countTransport counts the writes, which succeed.
type countTransport struct{ n *int }

func (countTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (c countTransport) WriteFrame(context.Context, []byte) error { *c.n++; return nil }
func (countTransport) Close() error                               { return nil }

// Found by the re-check: a post discarded after the loop picked it, while
// another post was being written, is not written.
func TestOutboxDiscardedNotWritten(t *testing.T) {
	var n int
	s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
	l := &loop{s: s}
	l.life = t.Context()
	l.conn = proto.NewConn(countTransport{&n}, nil, nil)
	e := &entry{key: 1, post: Post{Text: "x"}, params: paramsOf(Post{Text: "x", Format: "plain"}), reqID: "r1", state: Queued}
	s.ob.entries = []*entry{e}
	s.DiscardSend(1)
	l.write(e)
	if n != 0 {
		t.Errorf("%d writes of a discarded post", n)
	}
}

// Found by the re-check: a retry that came just before an identity change
// does not write the post again as the new user; it then fails as the
// previous user's, keeping that it is the same account (N114).
func TestOutboxRewriteAcrossIdentityChange(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
	e := &entry{key: 1, user: "a", reqID: "r1", state: Sending, stalled: true, rewrite: true}
	s.ob.entries = []*entry{e}
	s.ob.user = "a"
	l.outboxIdentity("a2", true)
	s.ob.mu.Lock()
	todo := l.writable(time.Now())
	s.ob.mu.Unlock()
	if len(todo) != 0 {
		t.Fatalf("rewrites %v as the new user", todo)
	}
	l.outboxReply("r1", nil, &proto.Error{Code: proto.CodeDenied, Message: "No"})
	if e.state != Failed || e.fail.Cause != OtherUser || !e.fail.SameAccount {
		t.Errorf("after its error: %v %+v", e.state, e.fail)
	}
}

// Found by the re-check: an entry back with its user keeps a retry_after
// wait that has not ended.
func TestN113_WaitKeptAcrossIdentityRoundTrip(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	at := time.Now().Add(time.Minute)
	e := &entry{key: 1, user: "a", reqID: "r1", state: Queued, retryAt: at}
	s.ob.entries = []*entry{e}
	l.outboxSignedIn("b")
	l.outboxSignedIn("a")
	if e.state != Queued || !e.retryAt.Equal(at) {
		t.Errorf("back: %v, wait %v, want %v", e.state, e.retryAt, at)
	}
}

// roundTripWays are the two ways a user other than an entry's own is
// signed in on a session and its own user comes back: a sign-in
// (outboxSignedIn), and an identity change on the connection
// (outboxIdentity), another account's or the same account's new user_id
// (N114).
var roundTripWays = map[string]func(l *loop, user string){
	"sign-in":      func(l *loop, user string) { l.outboxSignedIn(user) },
	"identity":     func(l *loop, user string) { l.outboxIdentity(user, false) },
	"same account": func(l *loop, user string) { l.outboxIdentity(user, true) },
}

// allCauses is every FailCause, read from its String table, which a new
// cause has to extend.
func allCauses() []FailCause {
	var cs []FailCause
	for c := Rejected; ; c++ {
		ok := func() (ok bool) {
			defer func() { ok = recover() == nil }()
			_ = c.String()
			return
		}()
		if !ok {
			return cs
		}
		cs = append(cs, c)
	}
}

// BACKLOG "A failed post is sent again on its own after a sign-in round
// trip": an entry that failed for its own user (any cause but OtherUser)
// fails as another user's while someone else is signed in, and shows its
// own failure again, still failed, when its user comes back: never queued
// or written again without a retry, and MayBePosted as it was. Each cause on the
// kind of entry outbox.go gives it, with the maybe and pending it sets: a
// post's Rejected, TooLarge, RateLimited, Expired and InvalidReply, written
// (and TooLarge never written: too large to build); a write that sets
// state's Changed (written or not), TooLarge (built, never written) and
// Expired; a command's NoCommands and a join's NoRoomsCapability, written,
// their call pending (N146).
func TestOutboxFailedStaysFailedAcrossUserRoundTrip(t *testing.T) {
	errNo := &proto.Error{Code: proto.CodeDenied, Message: "No"}
	errBig := &proto.Error{Code: proto.CodeTooLarge, Message: "Big"}
	errWait := &proto.Error{Code: proto.CodeRetryAfter, Message: "Wait"}
	cmd := commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}}
	join := membershipWrite{room: "ops", join: true}
	type shape struct {
		kind    string
		w       write
		fail    Failure
		maybe   bool
		written bool
		pending bool
		shown   FailCause // the cause the UI sees, when failView words it; 0: as stored
	}
	shapes := []shape{
		{"post", nil, Failure{Cause: Rejected, Err: errNo}, false, true, false, 0},
		{"post", nil, Failure{Cause: TooLarge, Err: errBig}, false, true, false, 0},
		{"post", nil, Failure{Cause: TooLarge}, false, false, false, 0},
		{"post", nil, Failure{Cause: RateLimited, Err: errWait}, false, true, false, 0},
		{"post", nil, Failure{Cause: Expired}, true, true, false, 0},
		{"post", nil, Failure{Cause: InvalidReply}, true, true, false, 0},
		{"name", nameWrite{name: "x"}, Failure{Cause: Changed}, true, true, false, 0},
		{"name", nameWrite{name: "x"}, Failure{Cause: Changed}, false, false, false, 0},
		{"leave", membershipWrite{room: "ops"}, Failure{Cause: TooLarge}, false, false, false, 0},
		{"room_set", roomSetWrite{room: "ops", title: sp("x")}, Failure{Cause: Expired}, true, true, false, 0},
		{"command", cmd, Failure{Cause: NoCommands}, true, true, true, 0},
		{"join", join, Failure{Cause: NoRoomsCapability}, true, true, true, 0},
		{"command", cmd, Failure{Cause: InvalidReply}, true, true, false, 0},
		// Slice M3.5a1: a save's Unavailable (never written), and its NoEdit
		// after a write, which sets no pending call (B5, B6).
		// An edit: a deletion with it ends at once (F1).
		{"save", saveWrite{kind: SaveEdit, id: 5, baseLog: 5, room: "general"}, Failure{Cause: Unavailable}, false, false, false, 0},
		{"save", saveWrite{kind: SaveDelete, id: 5, baseLog: 5, room: "general"}, Failure{Cause: NoEdit}, true, true, false, 0},
		// Slice M3.6a1: a reaction stores the steps' causes, which the UI
		// sees as its own: a cut set's Unavailable as SetCut (B4; kept only
		// where a write may have run, F2), a stalled one's NoCommands on a retry as NoReactions; and the
		// NoReactions its lost gives, written before (B8).
		{"react", reactWrite{msg: 5, room: "general", adds: []string{"x"}}, Failure{Cause: Unavailable}, true, true, false, SetCut},
		{"react", reactWrite{msg: 5, room: "general", adds: []string{"x"}}, Failure{Cause: NoCommands}, true, true, false, NoReactions},
		{"react", reactWrite{msg: 5, room: "general", adds: []string{"x"}}, Failure{Cause: NoReactions}, true, true, false, 0},
		// A set that may be behind (N179), written before.
		{"react", reactWrite{msg: 5, room: "general", adds: []string{"x"}}, Failure{Cause: SetBehind}, true, true, false, 0},
		// Slice M3.10k1: a post whose join was refused, never written.
		{"post", nil, Failure{Cause: JoinRefused, Err: errNo}, false, false, false, 0},
		{"post", nil, Failure{Cause: NoUploads}, true, true, false, 0},
		{"post", nil, Failure{Cause: FileRefused, Limit: proto.ErrUploadType}, false, false, false, 0},
	}
	shownOf := func(sh shape) FailCause {
		if sh.shown != 0 {
			return sh.shown
		}
		return sh.fail.Cause
	}
	covered := map[FailCause]bool{}
	for _, sh := range shapes {
		covered[shownOf(sh)] = true
	}
	for _, c := range allCauses() {
		if c != OtherUser && !covered[c] {
			t.Errorf("no case for %v", c)
		}
	}
	for way, signIn := range roundTripWays {
		for _, sh := range shapes {
			name := fmt.Sprintf("%s/%s/%s/maybe=%v/written=%v", way, sh.kind, sh.fail.Cause, sh.maybe, sh.written)
			t.Run(name, func(t *testing.T) {
				s := &Session{obPoke: make(chan struct{}, 1)}
				l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
				fail := sh.fail
				e := &entry{key: 1, user: "a", reqID: "r1", w: sh.w, state: Failed, fail: &fail, maybe: sh.maybe, pending: sh.pending}
				if sh.written {
					e.written, e.writtenWall = time.Now(), time.Now()
				}
				s.ob.entries = []*entry{e}
				s.ob.user = "a"
				signIn(l, "b")
				if e.state != Failed || e.fail.Cause != OtherUser || e.fail.MadeAs != "a" || e.fail.Now != "b" {
					t.Fatalf("as b: %v %+v, want failed as a's, b signed in", e.state, e.fail)
				}
				signIn(l, "a")
				if e.state != Failed || e.fail == nil || *e.fail != sh.fail {
					t.Errorf("back as a: %v %+v, want failed %+v", e.state, e.fail, sh.fail)
				}
				if v := e.view(false); v.Failure == nil || v.Failure.Cause != shownOf(sh) {
					t.Errorf("back as a: shown %+v, want %v", v.Failure, shownOf(sh))
				}
				// Written, another user's failure says it may have been
				// posted; back, its own failure says what it said before.
				if e.reqID != "r1" || e.maybe != sh.maybe || e.pending != sh.pending || fmt.Sprintf("%T", e.w) != fmt.Sprintf("%T", sh.w) {
					t.Errorf("back as a: id %q maybe %v pending %v %T, want r1 %v %v %T",
						e.reqID, e.maybe, e.pending, e.w, sh.maybe, sh.pending, sh.w)
				}
				s.ob.mu.Lock()
				todo := l.writable(time.Now())
				s.ob.mu.Unlock()
				if len(todo) != 0 {
					t.Errorf("back as a: writes %v before R", todo)
				}
				if sh.pending {
					// N146: the pending call's late error still ends it.
					l.outboxReply("r1", nil, errNo)
					if len(s.ob.entries) != 0 {
						t.Errorf("after the late error: %v %+v, want ended", e.state, e.fail)
					}
				}
			})
		}
	}
}

// A write failed for its own user before another user's sign-in, restored
// when its user is back, then retried as a: a command keeps its id (the same
// user), a write that sets state gets a new id and is built again (§5.4),
// and neither keeps what was restored. A retry as b, after another round
// trip, makes it b's with a new id.
func TestOutboxRestoredWriteThenR(t *testing.T) {
	for way, signIn := range roundTripWays {
		for _, c := range []struct {
			kind   string
			w      write
			cause  FailCause
			sameID bool
		}{
			{"command", commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}}, NoCommands, true},
			{"name", nameWrite{name: "x"}, Changed, false},
			{"join", membershipWrite{room: "ops", join: true}, NoRoomsCapability, false},
			{"room_set", roomSetWrite{room: "ops", title: sp("x")}, Changed, false},
		} {
			t.Run(way+"/"+c.kind, func(t *testing.T) {
				s := &Session{obPoke: make(chan struct{}, 1)}
				l := &loop{s: s}
				e := &entry{key: 1, user: "a", reqID: "r1", w: c.w, state: Failed, fail: &Failure{Cause: c.cause},
					maybe: true, written: time.Now(), writtenWall: time.Now(), built: []byte(`{}`)}
				s.ob.entries = []*entry{e}
				s.ob.user = "a"
				signIn(l, "b")
				signIn(l, "a")
				s.RetrySend(e.key)
				if e.state != Queued || e.fail != nil || e.own != nil || e.user != "a" || !e.maybe {
					t.Fatalf("R as a: %v %+v own %+v %q maybe %v, want queued, a's, maybe kept", e.state, e.fail, e.own, e.user, e.maybe)
				}
				if (e.reqID == "r1") != c.sameID {
					t.Errorf("R as a: id %q, same id %v", e.reqID, c.sameID)
				}
				if e.intent() && e.built != nil {
					t.Errorf("R as a: built %s kept, want built again", e.built)
				}
				e.state, e.fail = Failed, &Failure{Cause: c.cause}
				signIn(l, "b")
				s.RetrySend(e.key)
				if e.state != Queued || e.user != "b" || e.own != nil || e.reqID == "r1" {
					t.Errorf("R as b: %v %q own %+v id %q, want queued b's with a new id", e.state, e.user, e.own, e.reqID)
				}
			})
		}
	}
}

// N114: a post in flight when the identity changed, refused by the server
// after it, keeps that refusal as its own failure (found by the code
// review of the fix), so it is not written again with the same id when
// its user comes back, by any way back. A retry_after answer is no
// refusal (N113): it goes back, and is written once its wait is over.
func TestN114_RefusedInFlightStaysFailedAcrossIdentityRoundTrip(t *testing.T) {
	for back, signIn := range roundTripWays {
		for _, same := range []bool{false, true} {
			for _, pe := range []*proto.Error{
				{Code: proto.CodeDenied, Message: "No"},
				{Code: proto.CodeTooLarge, Message: "Big"},
				{Code: proto.CodeRetryAfter, Message: "Wait"},
			} {
				t.Run(fmt.Sprintf("back by %s/same=%v/%s", back, same, pe.Message), func(t *testing.T) {
					refusedInFlight(t, signIn, same, pe)
				})
			}
		}
	}
}

// refusedInFlight is one case of
// TestN114_RefusedInFlightStaysFailedAcrossIdentityRoundTrip.
func refusedInFlight(t *testing.T, signIn func(*loop, string), same bool, pe *proto.Error) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
	e := &entry{key: 1, user: "a", reqID: "r1", state: Sending,
		written: time.Now(), writtenWall: time.Now()}
	s.ob.entries = []*entry{e}
	s.ob.user = "a"
	l.outboxIdentity("b", same)
	l.outboxReply("r1", nil, pe)
	if e.state != Failed || e.fail.Cause != OtherUser || e.fail.MadeAs != "a" {
		t.Fatalf("as b: %v %+v, want failed as a's", e.state, e.fail)
	}
	signIn(l, "a")
	s.ob.mu.Lock()
	todo := l.writable(time.Now())
	later := l.writable(time.Now().Add(2 * MinRetryAfter))
	s.ob.mu.Unlock()
	if pe.Code == proto.CodeRetryAfter {
		if e.state != Unconfirmed || e.fail != nil || len(todo) != 0 || len(later) != 1 {
			t.Errorf("back as a: %v %+v, %d writable, %d after the wait, want unconfirmed, written again then", e.state, e.fail, len(todo), len(later))
		}
		return
	}
	want := Rejected
	if pe.Code == proto.CodeTooLarge {
		want = TooLarge
	}
	if e.state != Failed || e.fail == nil || e.fail.Cause != want || e.fail.Err != pe || e.maybe {
		t.Errorf("back as a: %v %+v maybe %v, want failed %v with its error", e.state, e.fail, e.maybe, want)
	}
	if len(todo) != 0 {
		t.Errorf("writes %v again", todo)
	}
}

// F7: a command, name write, join or leave, or room write refused in
// flight across an identity change ends as its own refusal ends it (B6,
// B3, B2, and room writes' B3, B4): its done record with the server's
// error, and no entry left, so nothing is written again when its user is
// back. Which user the server ran it as is open (N114): taken as its own
// user's. A retry_after is no refusal (N113): failed as another user's, as
// before.
func TestN114_RefusedWriteInFlightEndsAcrossIdentityChange(t *testing.T) {
	writes := map[string]write{
		"command":    commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}},
		"name":       nameWrite{name: "x"},
		"join":       membershipWrite{room: "ops", join: true},
		"leave":      membershipWrite{room: "ops", join: false},
		"room_set":   roomSetWrite{room: "ops", title: sp("x")},
		"member_add": memberWrite{room: "ops", user: "u", add: true},
		"member_del": memberWrite{room: "ops", user: "u", add: false},
	}
	// done reads the done records, each as its kind and key, with its error.
	type rec struct {
		kind  string
		key   uint64
		err   *proto.Error
		other bool
	}
	done := func(ob *outbox) []rec {
		var out []rec
		for _, d := range ob.commands {
			out = append(out, rec{"command", d.Key, d.Err, d.OtherUser})
		}
		for _, d := range ob.names {
			out = append(out, rec{"name", d.Key, d.Err, false})
		}
		for _, d := range ob.memberships {
			k := "leave"
			if d.Join {
				k = "join"
			}
			out = append(out, rec{k, d.Key, d.Err, false})
		}
		for _, d := range ob.roomSets {
			out = append(out, rec{"room_set", d.Key, d.Err, false})
		}
		for _, d := range ob.members {
			k := "member_del"
			if d.Add {
				k = "member_add"
			}
			out = append(out, rec{k, d.Key, d.Err, false})
		}
		return out
	}
	for name, w := range writes {
		for _, same := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/same=%v", name, same), func(t *testing.T) {
				if !endsOnError(w) {
					t.Fatalf("%T does not end on an error", w)
				}
				pe := &proto.Error{Code: proto.CodeDenied, Message: "No"}
				s := &Session{obPoke: make(chan struct{}, 1)}
				l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
				e := &entry{key: 1, user: "a", reqID: "r1", w: w, state: Sending,
					written: time.Now(), writtenWall: time.Now()}
				s.ob.entries = []*entry{e}
				s.ob.user = "a"
				l.outboxIdentity("b", same)
				l.outboxReply("r1", nil, pe)
				if len(s.ob.entries) != 0 {
					t.Fatalf("as b: entry left %v %+v, want it ended", e.state, e.fail)
				}
				// A command's record says it was another user's, so that the
				// UI does not put its line back into that user's input.
				want := rec{name, 1, pe, name == "command"}
				if got := done(&s.ob); len(got) != 1 || got[0] != want {
					t.Fatalf("as b: done %+v, want %+v", got, want)
				}
			})
		}
		t.Run(name+"/retry_after", func(t *testing.T) {
			// The guard does not read same: one way is enough.
			pe := &proto.Error{Code: proto.CodeRetryAfter, Message: "Wait"}
			s := &Session{obPoke: make(chan struct{}, 1)}
			l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
			e := &entry{key: 1, user: "a", reqID: "r1", w: w, state: Sending,
				written: time.Now(), writtenWall: time.Now()}
			s.ob.entries = []*entry{e}
			s.ob.user = "a"
			l.outboxIdentity("b", false)
			l.outboxReply("r1", nil, pe)
			if e.state != Failed || e.fail == nil || e.fail.Cause != OtherUser || e.own != nil || len(done(&s.ob)) != 0 {
				t.Errorf("as b: %v %+v own %+v done %+v, want failed as a's, nothing kept, not ended",
					e.state, e.fail, e.own, done(&s.ob))
			}
		})
	}
}

// A command's error says whose it was by the user signed in when it comes:
// back with its user (a, b, a) before the answer, it is a's own and its
// line may go back into the input (UX-10); refused late after it failed
// as NoCommands (N146) and the user changed, it is another user's.
func TestN114_CommandErrorOtherUserFlag(t *testing.T) {
	pe := &proto.Error{Code: proto.CodeDenied, Message: "No"}
	cw := commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}}
	t.Run("a b a", func(t *testing.T) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
		e := &entry{key: 1, user: "a", reqID: "r1", w: cw, state: Sending,
			written: time.Now(), writtenWall: time.Now()}
		s.ob.entries = []*entry{e}
		s.ob.user = "a"
		l.outboxIdentity("b", false)
		l.outboxIdentity("a", false)
		l.outboxReply("r1", nil, pe)
		if len(s.ob.commands) != 1 || s.ob.commands[0].Err != pe || s.ob.commands[0].OtherUser {
			t.Errorf("commands %+v, want a's own refusal", s.ob.commands)
		}
	})
	t.Run("a b a, late error", func(t *testing.T) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
		e := &entry{key: 1, user: "a", reqID: "r1", w: cw, state: Failed,
			fail: &Failure{Cause: NoCommands}, maybe: true, pending: true,
			written: time.Now(), writtenWall: time.Now()}
		s.ob.entries = []*entry{e}
		s.ob.user = "a"
		l.outboxIdentity("b", false)
		l.outboxIdentity("a", false)
		l.outboxReply("r1", nil, pe)
		if len(s.ob.commands) != 1 || s.ob.commands[0].Err != pe || s.ob.commands[0].OtherUser {
			t.Errorf("commands %+v, want a's own refusal", s.ob.commands)
		}
	})
	t.Run("late error", func(t *testing.T) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
		e := &entry{key: 1, user: "a", reqID: "r1", w: cw, state: Failed,
			fail: &Failure{Cause: NoCommands}, maybe: true, pending: true,
			written: time.Now(), writtenWall: time.Now()}
		s.ob.entries = []*entry{e}
		s.ob.user = "a"
		l.outboxIdentity("b", false)
		l.outboxReply("r1", nil, pe)
		if len(s.ob.commands) != 1 || s.ob.commands[0].Err != pe || !s.ob.commands[0].OtherUser {
			t.Errorf("commands %+v, want another user's refusal", s.ob.commands)
		}
	})
}

// F3: an entry Sending when it failed as another user's (a retry of a stalled
// write across an identity change) had no failure of its own: when its
// user comes back it goes back to unconfirmed, as before the fix.
func TestOutboxStalledFailedByOtherUserGoesBack(t *testing.T) {
	for way, signIn := range roundTripWays {
		t.Run(way, func(t *testing.T) {
			s := &Session{obPoke: make(chan struct{}, 1)}
			l := &loop{s: s}
			e := &entry{key: 1, user: "a", reqID: "r1", state: Sending, stalled: true,
				written: time.Now(), writtenWall: time.Now()}
			s.ob.entries = []*entry{e}
			s.ob.user = "a"
			l.outboxIdentity("b", false)
			s.RetrySend(e.key)
			if e.state != Failed || e.fail.Cause != OtherUser || e.own != nil {
				t.Fatalf("after R as b: %v %+v own %+v", e.state, e.fail, e.own)
			}
			signIn(l, "a")
			if e.state != Unconfirmed || e.fail != nil || e.reqID != "r1" {
				t.Errorf("back as a: %v %+v %q, want unconfirmed r1", e.state, e.fail, e.reqID)
			}
		})
	}
}

// F2: a queued post behind a restored failed head stays queued, behind it,
// and neither is written until a retry or a discard of the head.
// F4: through a, b, c and back to a, the failure kept is a's own.
// F5: a retry as b sends it as b's, not posted before (the server refused a's
// write); nothing is restored when a returns.
func TestOutboxFailedKeptThroughOtherUsers(t *testing.T) {
	errNo := &proto.Error{Code: proto.CodeDenied, Message: "No"}
	setup := func() (*loop, *entry, *entry, *Failure) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
		fail := &Failure{Cause: Rejected, Err: errNo}
		head := &entry{key: 1, user: "a", reqID: "r1", state: Failed, fail: fail,
			written: time.Now(), writtenWall: time.Now()}
		next := &entry{key: 2, user: "a", reqID: "r2", state: Queued}
		s.ob.entries = []*entry{head, next}
		s.ob.user = "a"
		return l, head, next, fail
	}
	writable := func(l *loop) []*entry {
		l.s.ob.mu.Lock()
		defer l.s.ob.mu.Unlock()
		return l.writable(time.Now())
	}
	for way, signIn := range roundTripWays {
		t.Run(way+"/follower held", func(t *testing.T) {
			l, head, next, fail := setup()
			signIn(l, "b")
			signIn(l, "a")
			if head.state != Failed || *head.fail != *fail {
				t.Errorf("head %v %+v, want failed %+v", head.state, head.fail, fail)
			}
			if next.state != Queued || next.reqID != "r2" || next.fail != nil {
				t.Errorf("follower %v %q %+v, want queued r2", next.state, next.reqID, next.fail)
			}
			if todo := writable(l); len(todo) != 0 {
				t.Errorf("writes %v before R", todo)
			}
			l.s.RetrySend(head.key)
			if todo := writable(l); len(todo) != 1 || todo[0] != head {
				t.Errorf("after R writes %v, want the head", todo)
			}
		})
		t.Run(way+"/follower after x", func(t *testing.T) {
			l, head, next, _ := setup()
			signIn(l, "b")
			signIn(l, "a")
			if todo := writable(l); len(todo) != 0 {
				t.Fatalf("writes %v before x", todo)
			}
			if _, ok := l.s.DiscardSend(head.key); !ok {
				t.Fatal("x found no head")
			}
			if todo := writable(l); len(todo) != 1 || todo[0] != next || next.reqID != "r2" {
				t.Errorf("after x writes %v, want the follower with r2", todo)
			}
		})
		t.Run(way+"/a b c a", func(t *testing.T) {
			l, head, _, fail := setup()
			for _, u := range []string{"b", "c", "a"} {
				signIn(l, u)
			}
			if head.state != Failed || *head.fail != *fail || head.maybe {
				t.Errorf("head %v %+v maybe %v, want failed %+v", head.state, head.fail, head.maybe, fail)
			}
		})
		t.Run(way+"/R as b", func(t *testing.T) {
			l, head, _, _ := setup()
			signIn(l, "b")
			l.s.RetrySend(head.key)
			if head.user != "b" || head.reqID == "r1" || head.state != Queued {
				t.Fatalf("after R: user %q id %q %v", head.user, head.reqID, head.state)
			}
			if head.maybe {
				t.Errorf("after R: maybe, though the server refused a's write")
			}
			signIn(l, "a")
			if head.user != "b" || head.state != Failed || head.fail.Cause != OtherUser {
				t.Errorf("back as a: %q %v %+v, want b's, failed as another user's", head.user, head.state, head.fail)
			}
			if head.own != nil {
				t.Errorf("kept failure not cleared: %+v", head.own)
			}
		})
	}
}

// N4, N114: a post failed by an identity change after a write may have
// been posted (MayBePosted); one never written was not.
func TestN114_OtherUserMayBePosted(t *testing.T) {
	ob := &outbox{user: "guest_2"}
	written := &entry{key: 1, user: "guest_1", state: Unconfirmed, written: time.Now(), writes: 1}
	never := &entry{key: 2, user: "guest_1", state: Queued}
	ob.otherUser(written, false)
	ob.otherUser(never, false)
	if !written.view(false).MayBePosted || never.view(false).MayBePosted {
		t.Errorf("written %v, never %v", written.maybe, never.maybe)
	}
}

// maybeWrites are the kinds of write the tests of MayBePosted below take:
// creating and state-setting room writes, a post, a save and a reaction.
var maybeWrites = []struct {
	name, method, server string
	write                func(t *testing.T, h *harness) (uint64, error)
}{
	{"create", "room_set", editServer, func(_ *testing.T, h *harness) (uint64, error) {
		return h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Vault")}})
	}},
	{"rename", "room_set", editServer, func(_ *testing.T, h *harness) (uint64, error) {
		return h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
	}},
	{"post", "message", editServer, func(_ *testing.T, h *harness) (uint64, error) {
		return h.s.Send(Post{RoomID: "general", Text: "hi"})
	}},
	{"save", "message", editServer, func(t *testing.T, h *harness) (uint64, error) {
		return h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
	}},
	{"reaction", "reactions", reactServer, func(_ *testing.T, h *harness) (uint64, error) {
		return h.s.React(102, "general", []string{"x"}, nil)
	}},
}

// N113, N114: a write answered only with retry_after did not run, so one
// failed by an identity change is not marked MayBePosted; one with a write
// that got no answer is. Another user signs in on the next connection, or
// the account's user_id changes on this one, during the wait or with the
// write still in flight (its retry_after then comes after the change).
func TestN113_RateLimitedNotMaybeForOtherUser(t *testing.T) {
	const wait = `,"error":{"code":-32002,"message":"Slow down","data":{"retry_after":5}}}`
	for _, w := range maybeWrites {
		for _, tc := range []struct {
			name  string
			steps string // of the write: w taken, r answered retry_after, s its wait over
			how   string
			maybe bool
		}{
			{"refused, sign-in", "wr", "sign-in", false},
			{"refused twice, sign-in", "wrswr", "sign-in", false},
			{"refused, user_id", "wr", "user_id", false},
			{"refused after the change", "w", "in flight", false},
			{"no answer", "w", "sign-in", true},
			{"refused, then no answer", "wrsw", "sign-in", true},
			{"refused, then refused after the change", "wrsw", "in flight", false},
		} {
			t.Run(w.name+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					srv := fakeserver.StartMem(t)
					h := start(t, srv, nil)
					c := srv.Accept()
					signInUser(t, c, w.server, "guest_1", generalList)
					h.waitState(Live)
					recoverFirst(t, c)
					recoverFirst(t, c)
					c.Notify("message", richSnap("102", "102", "general", "original"))
					synctest.Wait()
					k, err := w.write(t, h)
					if err != nil {
						t.Fatal(err)
					}
					id := ""
					for _, s := range tc.steps {
						synctest.Wait()
						switch s {
						case 'w':
							id = c.Take(w.method, "").ID
						case 'r':
							c.Send(`{"id":"` + id + `"` + wait)
							if e := h.entryOf(k); e.State != Queued || e.RetryAt.IsZero() {
								t.Fatalf("after retry_after: %+v", e)
							}
						case 's':
							time.Sleep(5 * time.Second)
						}
					}
					same := tc.how != "sign-in"
					if same {
						c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
						synctest.Wait()
					} else {
						c.Close()
						h.outbox()
						c = h.srv.Accept()
						signInUser(t, c, w.server, "guest_2", generalList)
						h.waitState(Live)
					}
					if tc.how == "in flight" {
						if e := h.entryOf(k); e.State != Sending {
							t.Fatalf("in flight: %+v", e)
						}
						c.Send(`{"id":"` + id + `"` + wait)
					}
					e := h.failedEntry(k) // the reaction ends (F1)
					if e.State != Failed || e.Failure == nil || e.Failure.Cause != OtherUser || e.Failure.SameAccount != same {
						t.Fatalf("after the change: %+v %+v", e, e.Failure)
					}
					if e.MayBePosted != tc.maybe {
						t.Errorf("MayBePosted %v, want %v", e.MayBePosted, tc.maybe)
					}
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// identityTo gives the account on c the user_id uid (§3.3.3), and answers
// the listing and the recoveries that follow.
func identityTo(t *testing.T, c *fakeserver.Conn, uid, old string) {
	t.Helper()
	c.Notify("user", `{"you":{"user_id":"`+uid+`"},"old":{"user_id":"`+old+`"}}`)
	c.Reply(c.Take("room_list", "").ID, generalNew)
	answerHistory(t, c)
}

// N113: a retry_after holds across an identity change whether it came
// before the change or after it, to a post still in flight: back with its
// user inside the wait, the post is written again when the wait ends, with
// its id, by the outbox's own timer, also when that is past the 60 s rule's
// window (N4 runs at the sign-in); back past that window it expires. By
// both ways back.
func TestN113_WaitHoldsAcrossIdentityChange(t *testing.T) {
	for _, order := range []string{"before", "after"} {
		for _, back := range []string{"user_id", "sign-in"} {
			for _, tc := range []struct {
				wait, away int // seconds
				expired    bool
			}{{50, 10, false}, {100, 10, false}, {100, 70, true}} {
				t.Run(fmt.Sprintf("%s the change/back by %s/%d s, back at %d s", order, back, tc.wait, tc.away), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						srv := fakeserver.StartMem(t)
						h := start(t, srv, nil)
						c := srv.Accept()
						liveRooms(h, c, "guest_1")
						k := send(t, h, "general", "limited")
						id := takePost(t, c, "limited").ID
						refuse := func() {
							c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"Slow down","data":{"retry_after":%d}}}`, id, tc.wait))
							synctest.Wait()
						}
						if order == "before" {
							refuse()
						}
						identityTo(t, c, "guest_2", "guest_1")
						if order == "after" {
							refuse()
						}
						ends := time.Now().Add(time.Duration(tc.wait) * time.Second)
						if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || !e.RetryAt.Equal(ends) {
							t.Fatalf("as guest_2: %+v, want the wait until %v", e, ends)
						}
						time.Sleep(time.Duration(tc.away) * time.Second)
						if back == "user_id" {
							identityTo(t, c, "guest_1", "guest_2")
						} else {
							c = reconnectAs(h, c, "guest_1")
							answerHistory(t, c)
						}
						if tc.expired {
							if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Expired {
								t.Fatalf("back past the window: %+v", e)
							}
							noPost(t, c, "expired")
						} else {
							noPost(t, c, "back, inside the wait")
							time.Sleep(time.Until(ends) - time.Millisecond)
							noPost(t, c, "just before the wait ends")
							time.Sleep(time.Millisecond)
							if f := takePost(t, c, "limited"); f.ID != id {
								t.Errorf("id %s, want %s", f.ID, id)
							}
						}
						h.cancel()
						h.runEnded()
					})
				})
			}
		}
	}
}

// N113, N114: a retry as the new user drops the old user's wait, also one whose
// retry_after came after the change: sent at once, with a new id.
func TestN113_RetryAsNewUserDropsLateWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "limited")
		id := takePost(t, c, "limited").ID
		identityTo(t, c, "guest_2", "guest_1")
		c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":50}}}`)
		if e := h.entryOf(k); e.State != Failed || e.RetryAt.IsZero() {
			t.Fatalf("as guest_2: %+v", e)
		}
		h.s.RetrySend(k)
		if f := takePost(t, c, "limited"); f.ID == id {
			t.Error("sent as guest_2 with guest_1's id")
		}
		h.cancel()
		h.runEnded()
	})
}

// N113: a retry_after after the identity change counts as one in a row:
// the third fails the post for its own user, shown when that user is back,
// and a retry then waits out its delay.
func TestN113_ThirdRetryAfterLateFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "limited")
		refuse := func(id string) {
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":5}}}`)
			synctest.Wait()
		}
		for range MaxRetryAfters - 1 {
			refuse(takePost(t, c, "limited").ID)
			time.Sleep(5 * time.Second)
		}
		id := takePost(t, c, "limited").ID
		identityTo(t, c, "guest_2", "guest_1")
		refuse(id)
		ends := time.Now().Add(5 * time.Second)
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || e.MayBePosted {
			t.Fatalf("as guest_2: %+v", e)
		}
		identityTo(t, c, "guest_1", "guest_2")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != RateLimited || !e.RetryAt.Equal(ends) || e.MayBePosted {
			t.Fatalf("back: %+v, want rate limited until %v", e, ends)
		}
		h.s.RetrySend(k)
		noPost(t, c, "R inside the delay")
		time.Sleep(time.Until(ends))
		if f := takePost(t, c, "limited"); f.ID != id {
			t.Errorf("id %s, want %s", f.ID, id)
		}
		h.cancel()
		h.runEnded()
	})
}

// N114: a post the server refused, queued again by a retry while offline and not
// written since, is not marked by another user's sign-in, though its count
// of writes outlives the retry.
func TestN114_RefusedThenQueuedNotMaybe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "refused")
		c.ReplyError(takePost(t, c, "refused").ID, proto.CodeDenied, "No")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Rejected {
			t.Fatalf("refused: %+v", e)
		}
		c.Close()
		h.outbox()
		h.s.RetrySend(k)
		if e := h.entryOf(k); e.State != Queued {
			t.Fatalf("R: %+v", e)
		}
		c = h.srv.Accept()
		signInUser(t, c, guestServer, "guest_2", generalNew)
		h.waitState(Live)
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser || e.MayBePosted {
			t.Fatalf("after the sign-in: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// C11 (slice M3.3a1, B6): a post queued offline keeps the mentions it was
// given, though the caller reuses and changes its list before it is written
// after the reconnect (the client does not look the members up again).
func TestOutboxQueuedPostKeepsMentions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.Close()
		h.nextBackoff()
		ms := []string{"bob"}
		if _, err := h.s.Send(Post{RoomID: "general", Text: "@bob later", Format: "markdown", Mentions: ms}); err != nil {
			t.Fatal(err)
		}
		ms[0] = "carol" // the caller reuses its list
		h.outbox()      // past the Backoff
		c = srv.Accept()
		signInUser(t, c, guestServer, "guest_1", generalNew)
		h.waitState(Live)
		resumeGeneral(t, c)
		f := takePost(t, c, "@bob later")
		if want := `{"room_id":"general","body":{"text":"@bob later","format":"markdown","mentions":["bob"]}}`; string(f.Params) != want {
			t.Errorf("params %s\nwant %s", f.Params, want)
		}
		c.Reply(f.ID, `{}`)
		h.cancel()
		h.runEnded()
	})
}

// N114 (M4.1e4, B17): a retry pressed for a user who is no longer the one
// signed in, or on failures not yet shown as another user's, sends and
// queues nothing of another's; pressed on what is so, it sends as before.
func TestRetryForAnotherUserSendsNothing(t *testing.T) {
	retries := map[string]func(s *Session, key uint64, on RetryFor) bool{
		"RetrySend":    func(s *Session, k uint64, on RetryFor) bool { return s.RetrySend(k, on) },
		"RetryJoining": func(s *Session, k uint64, on RetryFor) bool { return s.RetryJoining(k, on) },
	}
	outbox := func(es ...*entry) (*Session, *loop) {
		s := &Session{obPoke: make(chan struct{}, 1)}
		s.ob.entries, s.ob.user = es, "a"
		return s, &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
	}
	for name, retry := range retries {
		for _, key := range []uint64{1, 2} { // the failed post, and the one behind it
			one := &entry{key: 1, user: "a", reqID: "r1", state: Failed, fail: &Failure{Cause: Rejected}}
			two := &entry{key: 2, user: "a", state: Queued}
			s, l := outbox(one, two)
			l.outboxSignedIn("b")
			before := []EntryState{one.state, two.state}
			for _, on := range []RetryFor{
				{User: "a"},
				{User: "b"},                      // SignedIn is shown, the OutboxChanged after it not yet
				{User: "b", Others: []uint64{1}}, // each of the two fails as another's
				{User: "b", Others: []uint64{2}},
				{User: "c", Others: []uint64{1, 2}},
			} {
				if retry(s, key, on) {
					t.Errorf("%s(%d) on %+v, as b: retried", name, key, on)
				}
				if got := []EntryState{one.state, two.state}; !slices.Equal(got, before) || one.user != "a" || two.user != "a" {
					t.Errorf("%s(%d) on %+v, as b: states %v users %q %q, were %v", name, key, on, got, one.user, two.user, before)
				}
			}
			if !retry(s, key, RetryFor{User: "b", Others: []uint64{1, 2}}) || one.state != Queued || one.user != "b" {
				t.Errorf("%s(%d) for b: state %v user %q", name, key, one.state, one.user)
			}
		}

		// Two of them, one not yet shown as another's: neither is sent, nor
		// is your own beside them; with both shown, all are.
		for _, key := range []uint64{1, 2, 3} {
			var es []*entry
			for k, u := range []string{"g", "a", "b"} {
				es = append(es, &entry{key: uint64(k + 1), user: u, reqID: u, state: Failed, fail: &Failure{Cause: Rejected}})
			}
			s, l := outbox(es...)
			l.outboxSignedIn("b")
			for _, others := range [][]uint64{nil, {1}, {2}, {3}, {1, 3}} {
				if retry(s, key, RetryFor{User: "b", Others: others}) {
					t.Errorf("%s(%d) with %v shown: retried", name, key, others)
				}
				for k, u := range []string{"g", "a", "b"} {
					if es[k].state != Failed || es[k].user != u || es[k].reqID != u {
						t.Errorf("%s(%d) with %v shown: %d is %v as %q", name, key, others, k+1, es[k].state, es[k].user)
					}
				}
			}
			ok := retry(s, key, RetryFor{User: "b", Others: []uint64{1, 2}})
			for _, e := range es {
				if !ok || e.state != Queued || e.user != "b" {
					t.Errorf("%s(%d) with both shown: %v, %d is %v as %q", name, key, ok, e.key, e.state, e.user)
				}
			}
		}

		// Made as b and refused, shown as another's to a, then b is signed in
		// again and it is b's own failure: not sent for a, who was offered it.
		back := &entry{key: 1, user: "b", reqID: "r1", state: Failed, fail: &Failure{Cause: Rejected}}
		s, l := outbox(back)
		l.outboxSignedIn("a")
		l.outboxSignedIn("b")
		if back.fail.Cause != Rejected {
			t.Fatalf("not b's own failure again: %+v", back.fail)
		}
		if retry(s, 1, RetryFor{User: "a", Others: []uint64{1}}) || back.state != Failed || back.reqID != "r1" {
			t.Errorf("%s of one offered as a, as b again: %v %q", name, back.state, back.reqID)
		}
		if !retry(s, 1, RetryFor{User: "b"}) || back.state != Queued || back.user != "b" {
			t.Errorf("%s for b again: %v as %q", name, back.state, back.user)
		}

		// Before the first sign-in there is no user to be another of.
		early := &entry{key: 1, state: Failed, fail: &Failure{Cause: TooLarge}}
		s, _ = outbox(early)
		s.ob.user = ""
		if !retry(s, 1, RetryFor{}) || early.state != Queued {
			t.Errorf("%s before a sign-in: %v", name, early.state)
		}

		// Your own failure is sent whatever was shown.
		mine := &entry{key: 1, user: "a", reqID: "r1", state: Failed, fail: &Failure{Cause: Rejected}}
		s, _ = outbox(mine)
		if !retry(s, 1, RetryFor{User: "b"}) || mine.state != Queued || mine.reqID != "r1" {
			t.Errorf("%s of your own: %v %q", name, mine.state, mine.reqID)
		}

		// In flight across the change and stalled: refused for the user
		// before; for the one signed in it fails as another's, as before,
		// and is not written.
		stalled := &entry{key: 1, user: "a", reqID: "r1", state: Sending, stalled: true}
		s, l = outbox(stalled)
		l.outboxIdentity("b", false)
		if retry(s, 1, RetryFor{User: "a"}) || stalled.state != Sending || !stalled.stalled || stalled.rewrite {
			t.Errorf("%s of a stalled one for a: %v, rewrite %v", name, stalled.state, stalled.rewrite)
		}
		if !retry(s, 1, RetryFor{User: "b"}) || stalled.state != Failed || stalled.fail.Cause != OtherUser || stalled.user != "a" {
			t.Errorf("%s of a stalled one for b: %v %+v", name, stalled.state, stalled.fail)
		}
	}

	// A move and a command stay in a room that is not joined, so
	// RetryJoining sends nothing of them and refuses nothing.
	for name, w := range map[string]write{
		"move":    saveWrite{kind: SaveMove, room: "general"},
		"command": commandWrite{c: Command{RoomID: "general", Text: "/me waves"}},
	} {
		e := &entry{key: 1, user: "a", reqID: "r1", state: Failed, fail: &Failure{Cause: Rejected}, w: w}
		s, l := outbox(e)
		l.outboxSignedIn("b")
		if !s.RetryJoining(1, RetryFor{User: "a"}) || e.state != Failed || e.user != "a" || e.reqID != "r1" {
			t.Errorf("%s: %v as %q", name, e.state, e.user)
		}
		// Beside another's post that goes, one that stays need not have
		// been shown.
		p := &entry{key: 2, user: "a", reqID: "r2", state: Failed, fail: &Failure{Cause: Rejected}}
		s, l = outbox(e, p)
		l.outboxSignedIn("b")
		if s.RetryJoining(2, RetryFor{User: "b"}) || p.state != Failed {
			t.Errorf("%s, the post not shown: %v", name, p.state)
		}
		if !s.RetryJoining(2, RetryFor{User: "b", Others: []uint64{2}}) || p.state != Queued || p.user != "b" || e.state != Failed || e.user != "a" {
			t.Errorf("%s stays, the post shown: %v as %q, %v as %q", name, e.state, e.user, p.state, p.user)
		}
	}
}

// N114: a write in flight across an identity change whose answer can't be
// read fails as another user's, as a refused one does, so that no retry
// sends it as the new user unasked; back as its own user it has its own
// failure again.
func TestN114_InvalidReplyInFlightIsAnotherUsers(t *testing.T) {
	for back, signIn := range roundTripWays {
		for _, same := range []bool{false, true} {
			s := &Session{obPoke: make(chan struct{}, 1)}
			l := &loop{s: s, st: &sessionState{tracks: map[string]*track{}}, state: Live}
			e := &entry{key: 1, user: "a", reqID: "r1", state: Sending,
				written: time.Now(), writtenWall: time.Now()}
			s.ob.entries, s.ob.user = []*entry{e}, "a"
			l.outboxIdentity("b", same)
			l.outboxReply("r1", nil, proto.ErrInvalidReply)
			if e.state != Failed || e.fail.Cause != OtherUser || e.fail.MadeAs != "a" || e.fail.SameAccount != same || !e.maybe {
				t.Fatalf("as b: %v %+v maybe %v, want failed as a's", e.state, e.fail, e.maybe)
			}
			signIn(l, "a")
			if e.state != Failed || e.fail.Cause != InvalidReply || !e.maybe {
				t.Errorf("back by %s: %v %+v maybe %v, want its own failure", back, e.state, e.fail, e.maybe)
			}
		}
	}
}
