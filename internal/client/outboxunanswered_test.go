package client

import (
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// slowDown answers request id with retry_after, 5 s.
func slowDown(c *fakeserver.Conn, id string) {
	c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":5}}}`)
	synctest.Wait()
}

// N145: OutboxEntry.OpenWrite over a real exchange: set while a write on
// this connection has no answer, not the state.
func TestN145_OpenWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		var k uint64
		want := func(when string, st EntryState, open, maybe bool) {
			t.Helper()
			if e := h.entryOf(k); e.State != st || e.OpenWrite != open || e.MayBePosted != maybe {
				t.Fatalf("%s: %v, open %v, may be posted %v; want %v, %v, %v", when, e.State, e.OpenWrite, e.MayBePosted, st, open, maybe)
			}
		}
		c.Close()
		h.outbox()
		k = send(t, h, "general", "one")
		want("never written", Queued, false, false)
		c = srv.Accept()
		signInUser(t, c, guestServer, "guest_1", generalNew)
		h.waitState(Live)
		resumeGeneral(t, c)
		id := takePost(t, c, "one").ID
		want("written", Sending, true, false)
		slowDown(c, id)
		want("its answer", Queued, false, false)
		time.Sleep(5 * time.Second)
		takePost(t, c, "one")
		want("written again", Sending, true, false)
		c.Close()
		want("the connection ended", Unconfirmed, false, false)
		c = reconnectAs(h, c, "guest_1")
		answerHistory(t, c)
		takePost(t, c, "one")
		want("written there", Sending, true, false)
		time.Sleep(StalledAfter)
		h.outbox()
		h.s.RetrySend(k)
		takePost(t, c, "one")
		slowDown(c, id)
		want("R, one retry_after", Queued, true, true)
		slowDown(c, id)
		want("the second retry_after", Queued, false, true)
		time.Sleep(5 * time.Second)
		takePost(t, c, "one")
		time.Sleep(StalledAfter)
		h.outbox()
		h.s.RetrySend(k)
		takePost(t, c, "one")
		slowDown(c, id)
		want("R, the third retry_after in a row", Failed, true, true)
		c.Close()
		want("failed, the connection ended", Failed, false, true)
		h.cancel()
		h.runEnded()
	})
}

// N145: a reply of no known shape is no answer, also once a retry queued the
// entry again; a second write's result still ends a queued entry.
func TestN145_OpenWriteOddReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := send(t, h, "general", "odd")
		id := takePost(t, c, "odd").ID
		c.Send(`{"id":"` + id + `","error":"not an object"}`)
		if e := h.entryOf(k); e.State != Failed || !e.OpenWrite {
			t.Fatalf("no known shape: %+v", e)
		}
		h.s.RetrySend(k)
		takePost(t, c, "odd")
		slowDown(c, id)
		if e := h.entryOf(k); e.State != Queued || !e.OpenWrite {
			t.Fatalf("R, then retry_after: %+v", e)
		}
		h.s.DiscardSend(k)

		k = send(t, h, "general", "twice")
		id = takePost(t, c, "twice").ID
		time.Sleep(StalledAfter)
		h.outbox()
		h.s.RetrySend(k)
		takePost(t, c, "twice")
		slowDown(c, id)
		c.Reply(id, `{"message_id":"101"}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the other write's result: %+v", ob)
		}
		time.Sleep(5 * time.Second)
		noPost(t, c, "posted already")
		h.cancel()
		h.runEnded()
	})
}

// N198: of an entry written twice, a reply of no known shape is no answer to
// the client. After the other's error one write stays open until the
// connection ends; the other's result ends the entry as done.
func TestN198_OddReplyThenOtherReply(t *testing.T) {
	for _, result := range []bool{false, true} {
		name := "then an error"
		if result {
			name = "then a result"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k := send(t, h, "general", "odd")
				id := takePost(t, c, "odd").ID
				time.Sleep(StalledAfter)
				h.outbox()
				h.s.RetrySend(k)
				takePost(t, c, "odd")
				c.Send(`{"id":"` + id + `","error":"not an object"}`)
				synctest.Wait()
				if e := h.entryOf(k); e.State != Failed || !e.OpenWrite {
					t.Fatalf("no known shape: %+v", e)
				}
				if result {
					c.Reply(id, `{"message_id":"101"}`)
					synctest.Wait()
					if ob := h.outbox(); len(ob) != 0 {
						t.Fatalf("after the other write's result: %+v", ob)
					}
				} else {
					c.ReplyError(id, proto.CodeDenied, "No")
					synctest.Wait()
					if e := h.entryOf(k); e.State != Failed || !e.OpenWrite {
						t.Fatalf("after the other write's error: %+v", e)
					}
					c.Close()
					synctest.Wait()
					if e := h.entryOf(k); e.State != Failed || e.OpenWrite {
						t.Fatalf("the connection ended: %+v", e)
					}
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N145: an entry discarded while it is written has an open write; one the
// closed connection never took has none.
func TestN145_OpenWriteWhileWritten(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
	l := &loop{s: s}
	l.life = t.Context()
	e := &entry{key: 1, w: testCommand("general", "/x"), reqID: "r1"}
	s.ob.entries = []*entry{e}
	var got OutboxEntry
	l.conn = proto.NewConn(hookTransport{func() { got, _ = s.DiscardSend(1) }}, nil, nil)
	l.write(e)
	if got.Key != 1 || !got.OpenWrite || !got.Written.IsZero() {
		t.Errorf("discarded while written: %+v", got)
	}

	e = &entry{key: 2, w: testCommand("general", "/x"), reqID: "r2"}
	s.ob.entries = []*entry{e}
	l.conn.Close()
	l.write(e)
	if v := e.view(false); v.State != Queued || v.OpenWrite {
		t.Errorf("never written: %+v", v)
	}
}

// N113: a write answered retry_after marks its entry MayBePosted when an
// earlier one, since the entry was made or last failed, has no answer: for
// every kind of entry.
func TestN113_RetryAfterWithAnOpenWriteMayHaveRun(t *testing.T) {
	kinds := append(maybeWrites[:len(maybeWrites):len(maybeWrites)], struct {
		name, method, server string
		write                func(t *testing.T, h *harness) (uint64, error)
	}{"command", "command", guestServer, func(_ *testing.T, h *harness) (uint64, error) {
		return h.s.SendCommand(Command{RoomID: "general", Text: "/x"})
	}})
	for _, w := range kinds {
		for _, tc := range []struct {
			name string
			// steps: w a write taken, r it answered retry_after, d denied, s
			// 5 s over, S the stall, R a retry, c a reconnect as the same
			// user, u another user_id on this connection
			steps string
			maybe bool
			fails bool // only for a write whose denied fails its entry
		}{
			{"R on a stalled one", "wSRwr", true, false},
			{"and the first one's later", "wSRwrr", true, false},
			{"written on two connections", "wcwr", true, false},
			{"one write", "wr", false, false},
			{"each answered", "wrswr", false, false},
			{"refused, then R", "wdRwr", false, true},
			{"refused, then R as another user", "wduRwr", false, true},
			{"refused with one open, then R", "wSRwdRwr", false, true},
			{"refused with one open, then R as another user", "wSRwduRwr", false, true},
		} {
			// A refused reaction ends (F1): no retry follows.
			if tc.fails && w.name != "post" && w.name != "save" {
				continue
			}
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
							slowDown(c, id)
						case 'd':
							c.ReplyError(id, proto.CodeDenied, "No")
						case 's':
							time.Sleep(5 * time.Second)
						case 'S':
							time.Sleep(StalledAfter)
							h.outbox()
						case 'R':
							h.s.RetrySend(k)
						case 'c':
							c.Close()
							h.outbox()
							c = srv.Accept()
							signInUser(t, c, w.server, "guest_1", strings.Replace(generalList, `"100","latest_log_id":"100"`, `"102","latest_log_id":"102"`, 1))
							h.waitState(Live)
							answerHistory(t, c)
						case 'u':
							identityTo(t, c, "guest_2", "guest_1")
						}
					}
					if e := h.entryOf(k); e.State != Queued || e.RetryAt.IsZero() || e.MayBePosted != tc.maybe {
						t.Errorf("%+v, want queued with a wait, MayBePosted %v", e, tc.maybe)
					}
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// N113: the retry_after of a write under an id a retry or a rebuild replaced
// answers that write: with the current one's too, none may have run.
func TestN113_RetryAfterUnderReplacedID(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	e := &entry{key: 1, reqID: "r2", prevIDs: []string{"r1"}, state: Sending}
	e.sent("r1")
	e.sent("r2")
	s.ob.entries = []*entry{e}
	pe := &proto.Error{Code: proto.CodeRetryAfter, Message: "Wait"}
	l.outboxReply("r1", nil, pe)
	if v := e.view(false); v.State != Sending || !v.OpenWrite {
		t.Fatalf("after r1's: %+v", v)
	}
	l.outboxReply("r2", nil, pe)
	if v := e.view(false); v.State != Queued || v.OpenWrite || v.MayBePosted {
		t.Errorf("after both: %+v", v)
	}
}
