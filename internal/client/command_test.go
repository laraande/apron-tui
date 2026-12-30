package client

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The command write of slice M3.1b2 (docs/DESIGN.md §5.4; spec 4.1).

// A command goes through SendCommand with its line as typed, line breaks
// kept (N144), its room, and its mentions; its entry says it is a command;
// its result ends it and is reported (C1, C6, C7).
func TestSendCommandWritesAndReportsResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, err := h.s.SendCommand(Command{RoomID: "general", Text: "/topic a\nb", Mentions: []string{"bob"}})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("command", "")
		if want := `{"room_id":"general","body":{"text":"/topic a\nb","mentions":["bob"]}}`; string(f.Params) != want {
			t.Fatalf("params %s\nwant %s", f.Params, want)
		}
		e := h.entryOf(k)
		if e.Method != proto.MethodCommand || e.Command.Text != "/topic a\nb" || e.Command.RoomID != "general" || e.Post.Text != "" {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(f.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		if len(h.commands) != 1 || h.commands[0].Key != k || h.commands[0].Err != nil || h.commands[0].Command.Text != "/topic a\nb" {
			t.Fatalf("commands %+v", h.commands)
		}
		if len(h.confirmed) != 0 {
			t.Fatalf("a command is no post: %+v", h.confirmed)
		}
		h.cancel()
		h.runEnded()
	})
}

// M3.4a1 C16 (B11): a command with a ReplyTo carries reply_to as a bare
// {message_id} beside room_id (spec 4.1); one without sends none.
func TestSendCommandReplyTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		for _, tc := range []struct{ reply, want string }{
			{"77", `{"room_id":"general","body":{"text":"/me waves"},"reply_to":{"message_id":"77"}}`},
			{"", `{"room_id":"general","body":{"text":"/me waves"}}`},
		} {
			if _, err := h.s.SendCommand(Command{RoomID: "general", Text: "/me waves", ReplyTo: tc.reply}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			f := c.Take("command", "")
			if string(f.Params) != tc.want {
				t.Errorf("params %s\nwant %s", f.Params, tc.want)
			}
			c.Reply(f.ID, `{}`)
		}
		h.cancel()
		h.runEnded()
	})
}

// A command with no room goes without room_id, in the queue of posts
// without one (C12).
func TestSendCommandWithoutRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		if _, err := h.s.SendCommand(Command{Text: "/help"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("command", "")
		if want := `{"body":{"text":"/help"}}`; string(f.Params) != want {
			t.Fatalf("params %s\nwant %s", f.Params, want)
		}
		h.cancel()
		h.runEnded()
	})
}

// An error answer ends a command: no failed entry, the error is reported
// (B6, C8). A retry_after is not that: the command waits and goes again
// with its id (N113), and its third fails it, as a post's (B3).
func TestCommandErrorEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.SendCommand(Command{RoomID: "general", Text: "/kick @bob"})
		synctest.Wait()
		f := c.Take("command", "")
		c.ReplyError(f.ID, proto.CodeDenied, "Only moderators can kick")
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the error: %+v", ob)
		}
		if len(h.commands) != 1 || h.commands[0].Key != k || h.commands[0].Err == nil || h.commands[0].Err.Message != "Only moderators can kick" || h.commands[0].OtherUser {
			t.Fatalf("commands %+v", h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// Other errors end a command too, a too_large among them; it does not hold
// its room's queue, so the post behind it goes (B6, C2).
func TestCommandErrorMovesQueueOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		if _, err := h.s.SendCommand(Command{RoomID: "general", Text: "/x"}); err != nil {
			t.Fatal(err)
		}
		pk := send(t, h, "general", "after")
		synctest.Wait()
		f := c.Take("command", "")
		noPost(t, c, "behind the command")
		c.ReplyError(f.ID, proto.CodeTooLarge, "too big")
		p := takePost(t, c, "after")
		c.Reply(p.ID, `{"message_id":"102"}`)
		h.outbox()
		if len(h.commands) != 1 || h.commands[0].Err == nil {
			t.Fatalf("commands %+v", h.commands)
		}
		if len(h.confirmed) != 1 || h.confirmed[0].Key != pk {
			t.Fatalf("confirmed %+v", h.confirmed)
		}
		h.cancel()
		h.runEnded()
	})
}

// A retry_after waits and writes again with the same id; the third in a
// row fails the command as a failed entry, which a retry sends again (B3, N113).
func TestCommandRetryAfterAsAPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.SendCommand(Command{RoomID: "general", Text: "/x"})
		synctest.Wait()
		f := c.Take("command", "")
		for n := 1; n <= MaxRetryAfters; n++ {
			c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":1}}}`)
			e := h.entryOf(k)
			if n < MaxRetryAfters {
				if e.State != Queued || e.RetryAt.IsZero() {
					t.Fatalf("answer %d: %+v", n, e)
				}
				time.Sleep(time.Until(e.RetryAt))
				synctest.Wait()
				g, ok := c.TryTake("command", "")
				if !ok || g.ID != f.ID {
					t.Fatalf("answer %d: not written again with its id: %+v", n, g)
				}
			}
		}
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != RateLimited {
			t.Fatalf("entry %+v", e)
		}
		if len(h.commands) != 0 {
			t.Fatalf("no result: %+v", h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// A command typed before the server frame is known waits, and one that
// would be written to a connection without the command capability is not
// written: it ends as an error result (B8, C11; N146).
func TestN146_CommandNeverWrittenWithoutCapability(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		k, _ := h.s.SendCommand(Command{RoomID: "general", Text: "/kick @bob"})
		pk := send(t, h, "general", "after")
		signInUser(t, c, `{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`, "guest_1", generalList)
		h.waitState(Live)
		recoverFirst(t, c)
		recoverFirst(t, c)
		noWrite(t, c, "command", "a server without it")
		h.outbox()
		if len(h.commands) != 1 || h.commands[0].Key != k || h.commands[0].Err == nil || h.commands[0].Err.Message != ErrNoCommands || h.commands[0].OtherUser {
			t.Fatalf("commands %+v", h.commands)
		}
		p := takePost(t, c, "after") // its queue moved on
		c.Reply(p.ID, `{"message_id":"102"}`)
		h.outbox()
		if len(h.confirmed) != 1 || h.confirmed[0].Key != pk {
			t.Fatalf("confirmed %+v", h.confirmed)
		}
		h.cancel()
		h.runEnded()
	})
}

// A command written on a connection with the capability, and dropped with
// no answer, may have run: when the next connection lacks the capability
// it fails as an entry that says so (MayBePosted), not as an error result
// that reads as never sent (N146; found by the code and spec reviews). A
// command with no room fails the same way. A retry of it, while the server still
// lacks the capability, ends it as the error result: it is a new write,
// never written to this connection (found by the re-check of the fixes).
func TestN146_CommandWrittenThenCapabilityGone(t *testing.T) {
	for _, room := range []string{"general", ""} {
		t.Run("room="+room, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k, _ := h.s.SendCommand(Command{RoomID: room, Text: "/ban @x"})
				synctest.Wait()
				c.Take("command", "")
				c.Close()
				if e := h.entryOf(k); e.State != Unconfirmed {
					t.Fatalf("after the drop: %v", e.State)
				}
				h.outbox() // past the Backoff
				n := srv.Accept()
				signInUser(t, n, `{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`, "guest_1", generalNew)
				h.waitState(Live)
				resumeGeneral(t, n)
				noWrite(t, n, "command", "a server without it")
				e := h.entryOf(k)
				if e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoCommands || e.Command.RoomID != room {
					t.Fatalf("entry %+v", e)
				}
				if len(h.commands) != 0 {
					t.Fatalf("ended as a result: %+v", h.commands)
				}
				h.s.RetrySend(k)
				noWrite(t, n, "command", "R on a server without it")
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after R: %+v", ob)
				}
				if len(h.commands) != 1 || h.commands[0].Key != k || h.commands[0].Err == nil || h.commands[0].Err.Message != ErrNoCommands || h.commands[0].OtherUser {
					t.Fatalf("after R: commands %+v", h.commands)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N146: a retry of a stalled command rewrites it only while the connection's
// server frame still has command; a later server frame that drops it fails
// the entry as one that may have run, with nothing written (found by the
// second code review).
func TestN146_StalledCommandRetryAfterCapabilityGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.SendCommand(Command{RoomID: "general", Text: "/ban @x"})
		synctest.Wait()
		f := c.Take("command", "")
		time.Sleep(StalledAfter)
		if e := h.entryOf(k); !e.Stalled || e.State != Sending {
			t.Fatalf("at 30 s: %+v", e)
		}
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
		synctest.Wait()
		h.s.RetrySend(k)
		noWrite(t, c, "command", "R after the server frame dropped command")
		e := h.entryOf(k)
		if e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoCommands {
			t.Fatalf("entry %+v", e)
		}
		if e.Stalled || e.NoReply {
			t.Fatalf("a failed entry reports no stall: %+v", e)
		}
		c.Reply(f.ID, `{}`) // the first write's late result: it ran
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after its result: %+v", ob)
		}
		if len(h.commands) != 1 || h.commands[0].Key != k || h.commands[0].Err != nil {
			t.Fatalf("after its result: commands %+v", h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// N146: after the failure the first write is still pending on the live
// connection. A second retry, with the server still lacking command, writes
// nothing and leaves it failed (it may have run); the first write's late
// result, or error, then resolves it as a done command (B6).
func TestN146_StalledCommandSecondRetryKeepsPendingCall(t *testing.T) {
	for _, late := range []string{"result", "error"} {
		t.Run(late, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k, _ := h.s.SendCommand(Command{RoomID: "general", Text: "/ban @x"})
				synctest.Wait()
				f := c.Take("command", "")
				time.Sleep(StalledAfter)
				c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
				synctest.Wait()
				h.s.RetrySend(k)
				noWrite(t, c, "command", "first R")
				h.s.RetrySend(k)
				noWrite(t, c, "command", "second R")
				h.outbox()
				e := h.entryOf(k)
				if e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoCommands {
					t.Fatalf("after the second R: %+v", e)
				}
				if len(h.commands) != 0 {
					t.Fatalf("ended early: %+v", h.commands)
				}
				if late == "result" {
					c.Reply(f.ID, `{}`)
				} else {
					c.ReplyError(f.ID, -32000, "no such user")
				}
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the late reply: %+v", ob)
				}
				if len(h.commands) != 1 || h.commands[0].Key != k {
					t.Fatalf("commands %+v", h.commands)
				}
				if (late == "error") != (h.commands[0].Err != nil) {
					t.Fatalf("commands %+v", h.commands)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// Found by the re-check: the late error of a command's first write that
// comes between a second retry and the loop's next step, while the entry is
// Queued again with its call still pending, ends the command with that
// error (N146) instead of being dropped.
func TestN146_LateErrorAfterSecondRetryBeforeStep(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	e := &entry{key: 1, user: "a", reqID: "r1", w: commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}}, written: time.Now(), state: Failed, fail: &Failure{Cause: NoCommands}, maybe: true, pending: true}
	s.ob.entries = []*entry{e}
	s.ob.user = "a"
	s.RetrySend(1)
	if e.state != Queued || !e.pending {
		t.Fatalf("after R: %v pending %v", e.state, e.pending)
	}
	l.outboxReply("r1", nil, &proto.Error{Code: -32000, Message: "no such user"})
	if len(s.ob.entries) != 0 {
		t.Fatalf("still in the outbox: %+v", s.ob.entries[0])
	}
	if len(s.ob.commands) != 1 || s.ob.commands[0].Key != 1 || s.ob.commands[0].Err == nil {
		t.Fatalf("commands %+v", s.ob.commands)
	}
}

// N146: a command a retry gave a new id (the user changed) that failed again as
// NoCommands, its new call pending: the late error of its write under the
// old id is ignored, and the entry stays failed for a retry (found by the second
// code review: the join and leave rule must not reach commands).
func TestN146_CommandLateErrorUnderReplacedIDIgnored(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	e := &entry{key: 1, user: "b", reqID: "r2", prevIDs: []string{"r1"}, w: commandWrite{c: Command{RoomID: "general", Text: "/ban @x"}}, written: time.Now(), state: Failed, fail: &Failure{Cause: NoCommands}, maybe: true, pending: true}
	s.ob.entries = []*entry{e}
	s.ob.user = "b"
	l.outboxReply("r1", nil, &proto.Error{Code: -32000, Message: "no such user"})
	if len(s.ob.entries) != 1 || e.state != Failed || len(s.ob.commands) != 0 {
		t.Fatalf("entries %+v commands %+v", s.ob.entries, s.ob.commands)
	}
}
