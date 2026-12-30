package client

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The join and leave writes of slice M3.1d1 (docs/briefs/M3.1d1.md; spec
// 4.2.2; docs/DESIGN.md §5.4).

// joinParams is what room_join and room_leave send (B1).
func roomParams(room string) string { return `{"room_id":"` + room + `"}` }

// C1 (B1, B2): a join of a room not joined sends room_join once live, as
// an entry that says so, and ends with its result; the row of the room
// comes only with room_update (the end event changes no row).
func TestJoinWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		k, err := h.s.JoinRoom("ops")
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("room_join", "")
		if string(f.Params) != roomParams("ops") {
			t.Fatalf("params %s", f.Params)
		}
		if e := h.entryOf(k); e.Method != proto.MethodRoomJoin || e.Room != "ops" || e.State != Sending || e.Post.Text != "" || e.Command.Text != "" {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(f.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		if len(h.memberships) != 1 || h.memberships[0] != (MembershipDone{Key: k, Room: "ops", Join: true}) {
			t.Fatalf("memberships %+v", h.memberships)
		}
		if len(h.confirmed) != 0 || len(h.commands) != 0 || len(h.names) != 0 {
			t.Fatalf("a join is no post, command or name: %+v %+v %+v", h.confirmed, h.commands, h.names)
		}
		h.cancel()
		h.runEnded()
	})
}

// B2: an error ends a join or leave with the server's error, as the
// message of aprond's invalid_params for a room it does not show; no
// failed entry.
func TestJoinLeaveErrorEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		kj, _ := h.s.JoinRoom("nope")
		synctest.Wait()
		f := c.Take("room_join", "")
		c.ReplyError(f.ID, proto.CodeInvalidParams, `Unknown room "nope"`)
		kl, _ := h.s.LeaveRoom("general")
		synctest.Wait()
		f = c.Take("room_leave", "")
		c.ReplyError(f.ID, proto.CodeDenied, "no")
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the errors: %+v", ob)
		}
		if len(h.memberships) != 2 {
			t.Fatalf("memberships %+v", h.memberships)
		}
		if d := h.memberships[0]; d.Key != kj || !d.Join || d.Err == nil || d.Err.Code != proto.CodeInvalidParams || d.Err.Message != `Unknown room "nope"` {
			t.Fatalf("join %+v", d)
		}
		if d := h.memberships[1]; d.Key != kl || d.Join || d.Room != "general" || d.Err == nil || d.Err.Code != proto.CodeDenied {
			t.Fatalf("leave %+v", d)
		}
		h.cancel()
		h.runEnded()
	})
}

// C2 (B1): a leave waits in its room's queue, behind the room's unsent
// posts, and ends with its result.
func TestLeaveWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		send(t, h, "general", "first")
		k, err := h.s.LeaveRoom("general")
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		post := takePost(t, c, "first")
		if _, ok := c.TryTake("room_leave", ""); ok {
			t.Fatal("left before the post has its result")
		}
		if e := h.entryOf(k); e.State != Queued || e.Method != proto.MethodRoomLeave || e.Room != "general" {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(post.ID, `{"message_id":"101"}`)
		synctest.Wait()
		f := c.Take("room_leave", "")
		if string(f.Params) != roomParams("general") {
			t.Fatalf("params %s", f.Params)
		}
		// Another room's queue is no part of it.
		kj, _ := h.s.JoinRoom("ops")
		synctest.Wait()
		jf := c.Take("room_join", "")
		c.Reply(jf.ID, `{}`)
		c.Reply(f.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the results: %+v", ob)
		}
		got := h.membershipsByKey()
		if len(h.memberships) != 2 || got[kj].Key != kj || got[k] != (MembershipDone{Key: k, Room: "general"}) {
			t.Fatalf("memberships %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// C3 (B1): a join of a joined room and a leave of a room not joined are
// done at their check: nothing is sent, and each ends as a result.
func TestJoinLeaveHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		kj, _ := h.s.JoinRoom("general")
		kl, _ := h.s.LeaveRoom("ops")
		synctest.Wait()
		for _, m := range []string{"room_join", "room_leave"} {
			if f, ok := c.TryTake(m, ""); ok {
				t.Fatalf("sent %s", f.Raw)
			}
		}
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("entries left: %+v", ob)
		}
		got := h.membershipsByKey()
		if len(h.memberships) != 2 || got[kj] != (MembershipDone{Key: kj, Room: "general", Join: true}) || got[kl] != (MembershipDone{Key: kl, Room: "ops"}) {
			t.Fatalf("memberships %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// C3 (B1): a join waits while its room still recovers, and a leave of a
// room not tracked ends at once: the leave's result comes first. Each
// result is found by its key, since their order across rooms means
// nothing. general's recovery is held open so the order is certain.
func TestJoinLeaveHoldWhileRoomRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"u1","name":"Ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, generalList)
		h.waitState(Live)
		synctest.Wait()
		hg := c.Take("history", `{"room_id":"general"}`)
		ho := c.Take("history", `{"room_id":"other"}`)
		c.Reply(ho.ID, `{"more":false,"latest_log_id":"100","history_log_id":"1"}`)
		kj, _ := h.s.JoinRoom("general")
		kl, _ := h.s.LeaveRoom("ops")
		synctest.Wait()
		c.Reply(hg.ID, `{"more":false,"latest_log_id":"100","history_log_id":"1"}`)
		synctest.Wait()
		for _, m := range []string{"room_join", "room_leave"} {
			if f, ok := c.TryTake(m, ""); ok {
				t.Fatalf("sent %s", f.Raw)
			}
		}
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("entries left: %+v", ob)
		}
		got := h.membershipsByKey()
		if len(h.memberships) != 2 || got[kj] != (MembershipDone{Key: kj, Room: "general", Join: true}) || got[kl] != (MembershipDone{Key: kl, Room: "ops"}) {
			t.Fatalf("memberships %+v", h.memberships)
		}
		if h.memberships[0].Key != kl {
			t.Fatalf("the join ended before general recovered: %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// A room that is not a valid room_id (spec 2.1) is not queued.
func TestJoinLeaveBadRoom(t *testing.T) {
	s, err := New(Config{Address: "wss://example.test/ws"})
	if err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{"", "a b", "a\x1bb"} {
		if _, err := s.JoinRoom(room); !errors.Is(err, ErrBadRoomID) {
			t.Errorf("JoinRoom(%q) = %v", room, err)
		}
		if _, err := s.LeaveRoom(room); !errors.Is(err, ErrBadRoomID) {
			t.Errorf("LeaveRoom(%q) = %v", room, err)
		}
	}
}

// C4 (B2): written while not connected, a join counts as an unsent entry
// (queued), and is sent once live. A reply that never came: within
// ResendWindow it is sent again with its id; later it fails as expired,
// as any outbox entry does (N4).
func TestJoinLeaveQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		k, err := h.s.JoinRoom("ops")
		if err != nil {
			t.Fatal(err)
		}
		if e := h.entryOf(k); e.State != Queued || e.Room != "ops" {
			t.Fatalf("before the connection: %+v", e)
		}
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		synctest.Wait()
		f := c.Take("room_join", "")
		if e := h.entryOf(k); e.State != Sending {
			t.Fatalf("written: %+v", e)
		}
		// The connection drops with no reply: within 60 s it goes again,
		// with the same id.
		c.Close()
		h.outbox()
		n := srv.Accept()
		signInUser(t, n, guestServer, "u1", generalList)
		h.waitState(Live)
		synctest.Wait()
		g := n.Take("room_join", "")
		if g.ID != f.ID || string(g.Params) != roomParams("ops") {
			t.Fatalf("sent again %s, first %s", g.Raw, f.Raw)
		}
		n.Reply(g.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		// A leave whose reply is lost, the sign-in past the window.
		kl, _ := h.s.LeaveRoom("general")
		synctest.Wait()
		n.Take("room_leave", "")
		time.Sleep(ResendWindow + time.Second)
		n.Close()
		h.outbox()
		m := srv.Accept()
		signInUser(t, m, guestServer, "u1", generalList)
		h.waitState(Live)
		synctest.Wait()
		if _, ok := m.TryTake("room_leave", ""); ok {
			t.Fatal("sent again past the window")
		}
		if e := h.entryOf(kl); e.State != Failed || e.Failure.Cause != Expired || !e.MayBePosted {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// noRoomsServer is a server frame without rooms (or anything else).
const noRoomsServer = `{"apron":11,"auth":["guest"],"capabilities":[]}`

// Spec 4: room_join and room_leave are never written to a connection
// whose server frame lacks rooms. Never written, each ends with the
// client's own error, and the posts behind it go (N146, as for a command;
// found by the code and spec reviews).
func TestN146_JoinLeaveNeverWrittenWithoutRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		kj, _ := h.s.JoinRoom("ops")
		kl, _ := h.s.LeaveRoom("general")
		pk := send(t, h, "general", "after")
		signInUser(t, c, noRoomsServer, "guest_1", "")
		h.waitState(Live)
		noWrite(t, c, "room_join", "a server without rooms")
		noWrite(t, c, "room_leave", "a server without rooms")
		p := takePost(t, c, "after") // its queue moved on
		c.Reply(p.ID, `{"message_id":"102"}`)
		h.outbox()
		if len(h.memberships) != 2 {
			t.Fatalf("memberships %+v", h.memberships)
		}
		got := h.membershipsByKey()
		for i, k := range []uint64{kj, kl} {
			if d, ok := got[k]; !ok || d.Err == nil || d.Err.Message != ErrNoRooms {
				t.Fatalf("membership %d: %+v", i, d)
			}
		}
		if len(h.confirmed) != 1 || h.confirmed[0].Key != pk {
			t.Fatalf("confirmed %+v", h.confirmed)
		}
		h.cancel()
		h.runEnded()
	})
}

// A join written on a connection with rooms, and dropped with no answer,
// may have run: on a next connection without rooms it fails as an entry
// that says so (MayBePosted). A retry of it, the server still without rooms,
// ends it with the client's error: it is a new write (N146).
func TestN146_JoinWrittenThenRoomsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.JoinRoom("ops")
		synctest.Wait()
		c.Take("room_join", "")
		c.Close()
		h.outbox() // past the Backoff
		n := srv.Accept()
		signInUser(t, n, noRoomsServer, "guest_1", "")
		h.waitState(Live)
		noWrite(t, n, "room_join", "a server without rooms")
		e := h.entryOf(k)
		if e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability || e.Room != "ops" {
			t.Fatalf("entry %+v", e)
		}
		if len(h.memberships) != 0 {
			t.Fatalf("ended as a result: %+v", h.memberships)
		}
		h.s.RetrySend(k)
		noWrite(t, n, "room_join", "R on a server without rooms")
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after R: %+v", ob)
		}
		if len(h.memberships) != 1 || h.memberships[0].Key != k || h.memberships[0].Err == nil || h.memberships[0].Err.Message != ErrNoRooms {
			t.Fatalf("after R: memberships %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// A retry of a stalled leave, after a server frame dropped rooms, writes
// nothing: it fails as one that may have run, and the first write's late
// result then ends it as done (N146).
func TestN146_StalledLeaveRetryAfterRoomsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.LeaveRoom("other")
		synctest.Wait()
		f := c.Take("room_leave", "")
		time.Sleep(StalledAfter)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		synctest.Wait()
		h.s.RetrySend(k)
		noWrite(t, c, "room_leave", "R after the server frame dropped rooms")
		if e := h.entryOf(k); e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(f.ID, `{}`) // the first write's late result: it ran
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after its result: %+v", ob)
		}
		if len(h.memberships) != 1 || h.memberships[0] != (MembershipDone{Key: k, Room: "other"}) {
			t.Fatalf("after its result: memberships %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// N143: a join or leave of a room whose recovery failed is written, not
// held: its check reads only the sidebar rows, no history (M3.1d1, B1;
// the user, 2026-12-17). Other writes that set state keep the hold.
func TestN143_JoinLeaveSentOnFailedRecovery(t *testing.T) {
	for _, join := range []bool{false, true} {
		name := "leave"
		if join {
			name = "join"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				c = reconnectWith(h, c, "guest_1", generalNew)
				hr := c.Take("history", `{"room_id":"general"}`)
				c.ReplyError(hr.ID, proto.CodeDenied, "No history for you")
				if join {
					// general is joined, so its join is done with nothing
					// sent: the check ran though its recovery failed.
					k, _ := h.s.JoinRoom("general")
					noWrite(t, c, "room_join", "a join of a joined room")
					h.outbox()
					if len(h.memberships) != 1 || h.memberships[0] != (MembershipDone{Key: k, Room: "general", Join: true}) {
						t.Fatalf("memberships %+v", h.memberships)
					}
				} else {
					k, _ := h.s.LeaveRoom("general")
					f := c.Take("room_leave", "")
					c.Reply(f.ID, `{}`)
					h.outbox()
					if len(h.memberships) != 1 || h.memberships[0] != (MembershipDone{Key: k, Room: "general"}) {
						t.Fatalf("memberships %+v", h.memberships)
					}
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N146, as for a command (TestN146_StalledCommandSecondRetryKeepsPendingCall;
// found by the re-check of the fixes): after a leave fails as
// NoRoomsCapability its first write is still pending on the live
// connection. A second retry, the server still without rooms, writes nothing
// and leaves it failed (it may have run); the first write's late result,
// or error, then ends it as done, with that error.
func TestN146_StalledLeaveSecondRetryKeepsPendingCall(t *testing.T) {
	for _, late := range []string{"result", "error"} {
		t.Run(late, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k, _ := h.s.LeaveRoom("other")
				synctest.Wait()
				f := c.Take("room_leave", "")
				time.Sleep(StalledAfter)
				c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
				synctest.Wait()
				h.s.RetrySend(k)
				noWrite(t, c, "room_leave", "first R")
				h.s.RetrySend(k)
				noWrite(t, c, "room_leave", "second R")
				e := h.entryOf(k)
				if e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability {
					t.Fatalf("after the second R: %+v", e)
				}
				if len(h.memberships) != 0 {
					t.Fatalf("ended early: %+v", h.memberships)
				}
				if late == "result" {
					c.Reply(f.ID, `{}`)
				} else {
					c.ReplyError(f.ID, proto.CodeInvalidParams, "Unknown room")
				}
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the late reply: %+v", ob)
				}
				if len(h.memberships) != 1 || h.memberships[0].Key != k || h.memberships[0].Room != "other" || h.memberships[0].Join {
					t.Fatalf("memberships %+v", h.memberships)
				}
				if err := h.memberships[0].Err; (late == "error") != (err != nil) || (err != nil && err.Message != "Unknown room") {
					t.Fatalf("memberships %+v", h.memberships)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N146, as for a command (TestN146_LateErrorAfterSecondRetryBeforeStep;
// found by the re-check of the fixes): the late error of a join's first
// write that comes between a second retry and the loop's next step, while the
// entry is Queued again with its call still pending, ends the join with
// that error instead of being dropped.
func TestN146_JoinLateErrorAfterSecondRetryBeforeStep(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	e := &entry{key: 1, user: "a", reqID: "r1", w: membershipWrite{room: "ops", join: true}, written: time.Now(), state: Failed, fail: &Failure{Cause: NoRoomsCapability}, maybe: true, pending: true}
	s.ob.entries = []*entry{e}
	s.ob.user = "a"
	s.RetrySend(1)
	if e.state != Queued || !e.pending {
		t.Fatalf("after R: %v pending %v", e.state, e.pending)
	}
	l.outboxReply("r1", nil, &proto.Error{Code: proto.CodeInvalidParams, Message: "Unknown room"})
	if len(s.ob.entries) != 0 {
		t.Fatalf("still in the outbox: %+v", s.ob.entries[0])
	}
	if len(s.ob.memberships) != 1 {
		t.Fatalf("memberships %+v", s.ob.memberships)
	}
	if d := s.ob.memberships[0]; d.Key != 1 || d.Room != "ops" || !d.Join || d.Err == nil || d.Err.Message != "Unknown room" {
		t.Fatalf("memberships %+v", s.ob.memberships)
	}
}

// N62: a connection that went live without a listing (room_list
// unsupported) holds rows from the last connection or from messages, so
// a join or leave is not checked against them: it is sent and the server
// decides (found by the second code review: a leave was dropped as done).
func TestN62_JoinLeaveSentWithoutListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.ReplyError(rl.ID, -32601, "no")
		synctest.Wait()
		if _, err := h.s.JoinRoom("a"); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.LeaveRoom("ops"); err != nil {
			t.Fatal(err)
		}
		j := c.Take("room_join", roomParams("a"))
		c.Reply(j.ID, `{}`)
		l := c.Take("room_leave", roomParams("ops"))
		c.Reply(l.ID, `{}`)
		synctest.Wait()
		h.outbox()
		if len(h.memberships) != 2 {
			t.Fatalf("memberships %+v", h.memberships)
		}
	})
}

// N84: after a change to another account, until its listing comes, the
// rows are the previous account's: a leave of a room not among them is
// sent.
func TestN84_LeaveSentUntilListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		if _, err := h.s.LeaveRoom("ops"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if f, ok := c.TryTake("room_leave", ""); ok {
			t.Fatalf("sent before the listing: %s", f.Raw)
		}
		c.ReplyError(rl.ID, -32601, "unsupported")
		l := c.Take("room_leave", roomParams("ops"))
		c.Reply(l.ID, `{}`)
		synctest.Wait()
		h.outbox()
		if len(h.memberships) != 1 || h.memberships[0].Err != nil {
			t.Fatalf("memberships %+v", h.memberships)
		}
	})
}

// N146, N84 (found by the re-check of the fixes): a join written as user
// a, which a retry then gave a new id as user b: the late error of a's write
// under the replaced id is not b's. It must not end b's join, which
// still has to be sent.
func TestN146_JoinLateErrorUnderReplacedIDIgnored(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	l := &loop{s: s}
	e := &entry{key: 1, user: "a", reqID: "r1", w: membershipWrite{room: "ops", join: true}, written: time.Now(), state: Failed, fail: &Failure{Cause: OtherUser}, maybe: true, pending: true}
	s.ob.entries = []*entry{e}
	s.ob.user = "b"
	s.RetrySend(1)
	if e.state != Queued || e.user != "b" || e.reqID == "r1" {
		t.Fatalf("after R: %+v", e)
	}
	l.outboxReply("r1", nil, &proto.Error{Code: proto.CodeInvalidParams, Message: "Unknown room"})
	if len(s.ob.entries) != 1 || e.state != Queued || len(s.ob.memberships) != 0 {
		t.Fatalf("entries %+v memberships %+v", s.ob.entries, s.ob.memberships)
	}
}

// N84, N62: a re-listing for another account that the server refuses as
// unsupported leaves the session as a first connection without a
// listing: the sidebar is unlisted, its rows untracked, and a room
// comes from its first message.
func TestN84_RefusedRelistingLearnsFromMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		collect(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.ReplyError(rl.ID, -32601, "unsupported")
		rls := eventsOf[RoomList](collect(h))
		if len(rls) == 0 || rls[len(rls)-1].Listed || slices.ContainsFunc(rls[len(rls)-1].Rooms, func(r RoomRow) bool { return r.Tracked }) {
			t.Fatalf("after the refusal: %+v", rls)
		}
		c.Notify("message", m("200", "200", "b"))
		rls = eventsOf[RoomList](collect(h))
		if len(rls) == 0 || rls[len(rls)-1].Listed || !slices.Contains(rowsOf(rls[len(rls)-1]), "b:") {
			t.Fatalf("after a message: %+v", rls)
		}
	})
}

// N84, N62: after that refusal a room_update joined tracks and recovers
// nothing, as on a first connection without a listing.
func TestN84_RefusedRelistingTracksNoJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.ReplyError(rl.ID, -32601, "unsupported")
		synctest.Wait()
		collect(h)
		c.Notify("room_update", `{"joined":[`+roomRec("x", "310", "300")+`]}`)
		synctest.Wait()
		if f, ok := c.TryTake("history", ""); ok {
			t.Fatalf("recovering a joined room: %s", f.Raw)
		}
		for _, r := range eventsOf[RoomList](collect(h)) {
			for _, row := range r.Rooms {
				if row.ID == "x" && row.Tracked {
					t.Fatalf("tracked: %+v", r)
				}
			}
		}
	})
}
