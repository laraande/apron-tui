package client

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The room writes of slice M3.2a1 (docs/briefs/M3.2a1.md; spec 4.2.2,
// 4.2.4; docs/DESIGN.md §5.4).

func sp(s string) *string { return &s }

// describedList lists general with a title and a description, and other.
const describedList = `{"joined":[{"room_id":"general","title":"General","description":"Chat","log_id":"100","latest_log_id":"100","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`

// liveDescribed signs guest_1 in with describedList and completes both
// recoveries.
func liveDescribed(h *harness, c *fakeserver.Conn) {
	h.t.Helper()
	signInUser(h.t, c, guestServer, "guest_1", describedList)
	h.waitState(Live)
	recoverFirst(h.t, c)
	recoverFirst(h.t, c)
}

// C1 (B1, B4): a create sends room_set with only the fields given, no
// room_id and no ext, and ends with an event carrying the result's room_id,
// empty when the result's is not a valid ID; an error ends it with the
// server's error.
func TestCreateRoomWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		n      NewRoom
		params string
		reply  string // a result; "" for an error
		want   RoomSetDone
	}{
		{"a title", NewRoom{RoomFields: RoomFields{Title: sp("Ops")}}, `{"title":"Ops"}`, `{"room_id":"108"}`, RoomSetDone{Create: true, Room: "108"}},
		{"private", NewRoom{Private: true, RoomFields: RoomFields{Title: sp("Ops")}}, `{"title":"Ops","private":true}`, `{"room_id":"108"}`, RoomSetDone{Create: true, Room: "108"}},
		{"a thread", NewRoom{Parent: "general", RoomFields: RoomFields{Title: sp("Deploy"), Description: sp("Deploy?")}}, `{"parent_room_id":"general","title":"Deploy","description":"Deploy?"}`, `{"room_id":"102"}`, RoomSetDone{Create: true, Room: "102"}},
		{"nothing given", NewRoom{}, `{}`, `{"room_id":"7"}`, RoomSetDone{Create: true, Room: "7"}},
		{"an invalid room_id", NewRoom{RoomFields: RoomFields{Title: sp("Ops")}}, `{"title":"Ops"}`, `{"room_id":"a b"}`, RoomSetDone{Create: true}},
		{"no room_id", NewRoom{RoomFields: RoomFields{Title: sp("Ops")}}, `{"title":"Ops"}`, `{}`, RoomSetDone{Create: true}},
		{"an error", NewRoom{RoomFields: RoomFields{Title: sp("Ops")}}, `{"title":"Ops"}`, "", RoomSetDone{Create: true, Err: &proto.Error{Code: proto.CodeDenied, Message: "Only threads may be created"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k, err := h.s.CreateRoom(tc.n)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("room_set", "")
				if string(f.Params) != tc.params {
					t.Fatalf("params %s\nwant %s", f.Params, tc.params)
				}
				e := h.entryOf(k)
				if e.Method != proto.MethodRoomSet || !e.Create || e.Room != tc.n.Parent || e.Private != tc.n.Private || e.State != Sending || e.Post.Text != "" || e.Command.Text != "" {
					t.Fatalf("entry %+v", e)
				}
				if tc.reply != "" {
					c.Reply(f.ID, tc.reply)
				} else {
					c.ReplyError(f.ID, int(tc.want.Err.Code), tc.want.Err.Message)
				}
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the end: %+v", ob)
				}
				tc.want.Key = k
				if len(h.roomSets) != 1 || h.roomSets[0].Key != k || h.roomSets[0].Create != tc.want.Create || h.roomSets[0].Room != tc.want.Room || h.roomSets[0].Holds {
					t.Fatalf("roomSets %+v, want %+v", h.roomSets, tc.want)
				}
				if got := h.roomSets[0].Err; (got == nil) != (tc.want.Err == nil) || (got != nil && (got.Code != tc.want.Err.Code || got.Message != tc.want.Err.Message)) {
					t.Fatalf("error %+v, want %+v", got, tc.want.Err)
				}
				if len(h.memberships)+len(h.members)+len(h.commands)+len(h.names)+len(h.confirmed) != 0 {
					t.Fatal("a create is no other write")
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C2 (B1): a create written and not answered is sent again with its id and
// params after a drop; one that waited past the 60 s rule is a failed entry
// (it may have run), and a retry sends it again with the same id and params.
func TestCreateRoomResent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.CreateRoom(NewRoom{Private: true, RoomFields: RoomFields{Title: sp("Ops")}})
		synctest.Wait()
		f := c.Take("room_set", "")
		c = reconnectWith(h, c, "guest_1", generalList)
		g := c.Take("room_set", "")
		if g.ID != f.ID || string(g.Params) != string(f.Params) {
			t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
		}
		// Lost again, and the next sign-in comes too late (N4).
		time.Sleep(ResendWindow + time.Second)
		n := reconnectWith(h, c, "guest_1", generalList)
		noWrite(t, n, "room_set", "past the 60 s rule")
		e := h.entryOf(k)
		if e.State != Failed || e.Failure == nil || e.Failure.Cause != Expired || !e.MayBePosted {
			t.Fatalf("entry %+v", e)
		}
		h.s.RetrySend(k)
		synctest.Wait()
		r := n.Take("room_set", "")
		if r.ID != f.ID || string(r.Params) != string(f.Params) {
			t.Fatalf("R sent %s %s, want %s %s", r.ID, r.Params, f.ID, f.Params)
		}
		n.Reply(r.ID, `{"room_id":"108"}`)
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Room != "108" {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// C3 (B1): a top-level create waits behind no room's posts; a thread's
// waits behind its parent's unsent posts.
func TestCreateRoomQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		send(t, h, "general", "first")
		synctest.Wait()
		p := takePost(t, c, "first") // written, no result yet
		_, _ = h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Ops")}})
		kt, _ := h.s.CreateRoom(NewRoom{Parent: "general", RoomFields: RoomFields{Title: sp("Deploy")}})
		_, _ = h.s.CreateRoom(NewRoom{Parent: "other", RoomFields: RoomFields{Title: sp("Else")}})
		synctest.Wait()
		top := c.Take("room_set", `{"title":"Ops"}`)
		c.Take("room_set", `{"parent_room_id":"other"}`)
		noWrite(t, c, "room_set", "a thread behind its parent's unsent post")
		if e := h.entryOf(kt); e.State != Queued {
			t.Fatalf("thread %+v", e)
		}
		c.Reply(top.ID, `{"room_id":"1"}`)
		c.Reply(p.ID, `{"message_id":"102"}`)
		synctest.Wait()
		c.Take("room_set", `{"parent_room_id":"general"}`)
		h.cancel()
		h.runEnded()
	})
}

// C4 (B2, B4): a change sends room_set with room_id and only the fields
// given, "" for a cleared one, never parent_room_id, after the room's
// unsent posts; an error ends it with the server's error.
func TestUpdateRoomWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		f      RoomFields
		params string
	}{
		{"a title", RoomFields{Title: sp("Ops")}, `{"room_id":"general","title":"Ops"}`},
		{"a description", RoomFields{Description: sp("Ops chat")}, `{"room_id":"general","description":"Ops chat"}`},
		{"both", RoomFields{Title: sp("Ops"), Description: sp("Ops chat")}, `{"room_id":"general","title":"Ops","description":"Ops chat"}`},
		{"cleared", RoomFields{Title: sp("")}, `{"room_id":"general","title":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveDescribed(h, c)
				send(t, h, "general", "first")
				k, err := h.s.UpdateRoom("general", tc.f)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				p := takePost(t, c, "first")
				noWrite(t, c, "room_set", "behind the room's unsent post")
				if e := h.entryOf(k); e.State != Queued || e.Method != proto.MethodRoomSet || e.Create || e.Room != "general" {
					t.Fatalf("entry %+v", e)
				}
				c.Reply(p.ID, `{"message_id":"102"}`)
				synctest.Wait()
				f := c.Take("room_set", "")
				if string(f.Params) != tc.params {
					t.Fatalf("params %s\nwant %s", f.Params, tc.params)
				}
				c.Reply(f.ID, `{"room_id":"general"}`)
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the result: %+v", ob)
				}
				if len(h.roomSets) != 1 || h.roomSets[0] != (RoomSetDone{Key: k, Room: "general"}) {
					t.Fatalf("roomSets %+v", h.roomSets)
				}
				// An error ends the next one with the server's error.
				k2, _ := h.s.UpdateRoom("other", RoomFields{Title: sp("No")})
				synctest.Wait()
				g := c.Take("room_set", "")
				c.ReplyError(g.ID, proto.CodeTooLarge, "Title too long")
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("after the error: %+v", ob)
				}
				if len(h.roomSets) != 2 || h.roomSets[1].Key != k2 || h.roomSets[1].Err == nil || h.roomSets[1].Err.Message != "Title too long" || h.roomSets[1].Room != "other" {
					t.Fatalf("roomSets %+v", h.roomSets)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C5 (B2): a change whose fields the record has already, compared exactly,
// sends nothing and ends as done, marked as holding; an absent field counts
// as ""; a record changed to another value before it is written is sent; a
// room the session does not hold is sent.
func TestUpdateRoomHolds(t *testing.T) {
	for _, tc := range []struct {
		name string
		room string
		f    RoomFields
		sent bool
	}{
		{"the title", "general", RoomFields{Title: sp("General")}, false},
		{"both", "general", RoomFields{Title: sp("General"), Description: sp("Chat")}, false},
		{"one of two differs", "general", RoomFields{Title: sp("General"), Description: sp("More")}, true},
		{"not exactly", "general", RoomFields{Title: sp("general")}, true},
		{"no description, cleared", "other", RoomFields{Description: sp("")}, false},
		{"a room not held", "nowhere", RoomFields{Title: sp("X")}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveDescribed(h, c)
				k, _ := h.s.UpdateRoom(tc.room, tc.f)
				synctest.Wait()
				f, wrote := c.TryTake("room_set", "")
				if wrote != tc.sent {
					t.Fatalf("sent %v (%s), want %v", wrote, f.Raw, tc.sent)
				}
				if wrote {
					c.Reply(f.ID, `{"room_id":"`+tc.room+`"}`)
				}
				h.outbox()
				if len(h.roomSets) != 1 || h.roomSets[0].Key != k || h.roomSets[0].Holds == tc.sent || h.roomSets[0].Err != nil {
					t.Fatalf("roomSets %+v", h.roomSets)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C5 (B2): the check reads the record as it is when the write is due: one
// that held when it was asked for is sent when the record changed behind a
// post, and one that differed is not when the record caught up.
func TestUpdateRoomChecksWhenWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveDescribed(h, c)
		send(t, h, "general", "first")
		kHeld, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("General")})
		synctest.Wait()
		p := takePost(t, c, "first")
		c.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"101","title":"Renamed","description":"Chat"}]}`)
		c.Reply(p.ID, `{"message_id":"102"}`)
		synctest.Wait()
		f := c.Take("room_set", "")
		if string(f.Params) != `{"room_id":"general","title":"General"}` {
			t.Fatalf("params %s", f.Params)
		}
		c.Reply(f.ID, `{"room_id":"general"}`)
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != kHeld || h.roomSets[0].Holds {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// C6 (B3, B4, N126): an add and a remove send room_join and room_leave with
// room_id and user_id, after the room's unsent posts, also for a member the
// session holds; they end with an event naming the room and the user; an
// unsupported server's error ends one as the server's error and it is not
// sent again.
func TestMemberWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signInUser(t, c, guestServer, "guest_1", `{"joined":[{"room_id":"general","log_id":"100","latest_log_id":"100","history_log_id":"1","members":[{"user_id":"guest_1"},{"user_id":"bob"}]},{"room_id":"other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
		h.waitState(Live)
		recoverFirst(t, c)
		recoverFirst(t, c)
		send(t, h, "general", "first")
		ka, err := h.s.AddMember("general", "bob") // bob is a member already
		if err != nil {
			t.Fatal(err)
		}
		kr, _ := h.s.RemoveMember("general", "bob")
		synctest.Wait()
		p := takePost(t, c, "first")
		noWrite(t, c, "room_join", "behind the room's unsent post")
		if e := h.entryOf(ka); e.Method != proto.MethodRoomJoin || e.Room != "general" || e.User != "bob" || e.State != Queued {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(p.ID, `{"message_id":"102"}`)
		synctest.Wait()
		f := c.Take("room_join", "")
		if string(f.Params) != `{"room_id":"general","user_id":"bob"}` {
			t.Fatalf("params %s", f.Params)
		}
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		g := c.Take("room_leave", "")
		if string(g.Params) != `{"room_id":"general","user_id":"bob"}` {
			t.Fatalf("params %s", g.Params)
		}
		c.ReplyError(g.ID, proto.CodeUnsupported, "Unsupported")
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the ends: %+v", ob)
		}
		if len(h.members) != 2 || h.members[0] != (MemberDone{Key: ka, Room: "general", User: "bob", Add: true}) {
			t.Fatalf("members %+v", h.members)
		}
		if d := h.members[1]; d.Key != kr || d.Add || d.Room != "general" || d.User != "bob" || d.Err == nil || d.Err.Code != proto.CodeUnsupported {
			t.Fatalf("remove %+v", d)
		}
		noWrite(t, c, "room_leave", "an unsupported error is final")
		if len(h.memberships) != 0 {
			t.Fatalf("an add is no join: %+v", h.memberships)
		}
		h.cancel()
		h.runEnded()
	})
}

// C7 (B4): queued while not connected, the writes count as unsent, are sent
// once live and signed in, and a lost reply fails them as any outbox entry.
func TestRoomWritesQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		kc, _ := h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Ops")}})
		ku, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")})
		ka, _ := h.s.AddMember("general", "bob")
		kr, _ := h.s.RemoveMember("other", "bob")
		synctest.Wait()
		keys := []uint64{kc, ku, ka, kr}
		for _, k := range keys {
			if e := h.entryOf(k); e.State != Queued {
				t.Fatalf("entry %+v", e)
			}
		}
		signInUser(t, c, guestServer, "guest_1", generalList)
		h.waitState(Live)
		recoverFirst(t, c)
		recoverFirst(t, c)
		synctest.Wait()
		// Each queue's head goes: the create, the change, and the remove
		// in other's; the add waits behind the change in general's.
		c.Take("room_set", `{"title":"Ops"}`)
		fu := c.Take("room_set", `{"room_id":"general"}`)
		c.Take("room_leave", `{"room_id":"other","user_id":"bob"}`)
		noWrite(t, c, "room_join", "behind the change")
		for _, k := range []uint64{kc, ku, kr} {
			if e := h.entryOf(k); e.State != Sending {
				t.Fatalf("entry %+v", e)
			}
		}
		if e := h.entryOf(ka); e.State != Queued {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(fu.ID, `{"room_id":"general"}`)
		synctest.Wait()
		c.Take("room_join", `{"room_id":"general","user_id":"bob"}`)
		// The connection drops, and the next sign-in is too late: each is
		// a failed entry that may have run (N4), as any outbox entry.
		time.Sleep(ResendWindow + time.Second)
		reconnectWith(h, c, "guest_1", generalList)
		synctest.Wait()
		for _, k := range []uint64{kc, kr, ka} {
			if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != Expired || !e.MayBePosted {
				t.Fatalf("entry %+v", e)
			}
		}
		if len(h.roomSets) != 1 || h.roomSets[0].Key != ku {
			t.Fatalf("the change ended with its result: %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// C8 (B4): an invalid room_id, parent_room_id or user_id is refused when
// asked for, and a write over the frame limit is not queued.
func TestRoomWritesRefused(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/ws"})
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", proto.MaxFrameSize)
	for _, tc := range []struct {
		name string
		do   func() error
		want error
	}{
		{"create, parent", func() error { _, e := s.CreateRoom(NewRoom{Parent: "a b"}); return e }, ErrBadRoomID},
		{"update, room", func() error { _, e := s.UpdateRoom("", RoomFields{Title: sp("x")}); return e }, ErrBadRoomID},
		{"update, control", func() error { _, e := s.UpdateRoom("a\x00b", RoomFields{Title: sp("x")}); return e }, ErrBadRoomID},
		{"update, no field", func() error { _, e := s.UpdateRoom("general", RoomFields{}); return e }, ErrNoRoomFields},
		{"add, room", func() error { _, e := s.AddMember("a b", "bob"); return e }, ErrBadRoomID},
		{"add, user", func() error { _, e := s.AddMember("general", ""); return e }, ErrBadUserID},
		{"remove, user", func() error { _, e := s.RemoveMember("general", "a\nb"); return e }, ErrBadUserID},
		{"remove, room", func() error { _, e := s.RemoveMember("", "bob"); return e }, ErrBadRoomID},
	} {
		if err := tc.do(); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	var tl *proto.TooLargeError
	for name, do := range map[string]func() error{
		"create": func() error { _, e := s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: &big}}); return e },
		"update": func() error { _, e := s.UpdateRoom("general", RoomFields{Description: &big}); return e },
		"add":    func() error { _, e := s.AddMember("general", big); return e },
		"remove": func() error { _, e := s.RemoveMember(big, "bob"); return e },
	} {
		if err := do(); !errors.As(err, &tl) {
			t.Errorf("%s: %v, want too large", name, err)
		}
	}
	if len(s.ob.entries) != 0 {
		t.Fatalf("queued: %+v", s.ob.entries)
	}
}

// C9 (B4): the writes are sent for a room whose recovery failed: their
// checks read no history (N143).
func TestN143_RoomWritesSentOnFailedRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c = reconnectWith(h, c, "guest_1", generalNew)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.ReplyError(hr.ID, proto.CodeDenied, "No history for you")
		// One queue: each goes after the one before has its result.
		_, _ = h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")})
		_, _ = h.s.AddMember("general", "bob")
		_, _ = h.s.RemoveMember("general", "cy")
		_, _ = h.s.CreateRoom(NewRoom{Parent: "general", RoomFields: RoomFields{Title: sp("T")}})
		synctest.Wait()
		for _, w := range []struct{ method, params string }{
			{"room_set", `{"room_id":"general","title":"Mine"}`},
			{"room_join", `{"room_id":"general","user_id":"bob"}`},
			{"room_leave", `{"room_id":"general","user_id":"cy"}`},
			{"room_set", `{"parent_room_id":"general","title":"T"}`},
		} {
			f := c.Take(w.method, w.params)
			c.Reply(f.ID, `{"room_id":"7"}`)
			synctest.Wait()
		}
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("outbox %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// C10 (B5; N146): queued before the server frame, on a frame without
// rooms, each write ends with the client's own error, never written and
// never sent as a command.
func TestN146_RoomWritesNeedRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		kc, _ := h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Ops")}})
		ku, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")})
		ka, _ := h.s.AddMember("general", "bob")
		kr, _ := h.s.RemoveMember("general", "bob")
		pk := send(t, h, "general", "after")
		signInUser(t, c, noRoomsServer, "guest_1", "")
		h.waitState(Live)
		for _, m := range []string{"room_set", "room_join", "room_leave", "command"} {
			noWrite(t, c, m, "a server without rooms")
		}
		p := takePost(t, c, "after")
		c.Reply(p.ID, `{"message_id":"102"}`)
		h.outbox()
		if len(h.roomSets) != 2 || len(h.members) != 2 {
			t.Fatalf("roomSets %+v, members %+v", h.roomSets, h.members)
		}
		for _, d := range h.roomSets {
			if (d.Key != kc && d.Key != ku) || d.Err == nil || d.Err.Message != ErrNoRooms || d.Room != "" && d.Create {
				t.Fatalf("room set %+v", d)
			}
		}
		for _, d := range h.members {
			if (d.Key != ka && d.Key != kr) || d.Err == nil || d.Err.Message != ErrNoRooms {
				t.Fatalf("member %+v", d)
			}
		}
		if len(h.confirmed) != 1 || h.confirmed[0].Key != pk || len(h.commands) != 0 {
			t.Fatalf("confirmed %+v, commands %+v", h.confirmed, h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// N146: a create written on a connection with rooms and not answered may
// have run: on a next connection without rooms it fails as an entry that
// says so, and a retry ends it with the client's error.
func TestN146_RoomSetWrittenThenRoomsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Ops")}})
		synctest.Wait()
		c.Take("room_set", "")
		c.Close()
		h.outbox()
		n := srv.Accept()
		signInUser(t, n, noRoomsServer, "guest_1", "")
		h.waitState(Live)
		noWrite(t, n, "room_set", "a server without rooms")
		if e := h.entryOf(k); e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability {
			t.Fatalf("entry %+v", e)
		}
		h.s.RetrySend(k)
		noWrite(t, n, "room_set", "R on a server without rooms")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Err == nil || h.roomSets[0].Err.Message != ErrNoRooms {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// N158 (C19, B9): a change is never written to a server whose frame says
// an apron below 10, an add or remove never to one below 7: each ends with
// the client's own error, never written; a create is written whatever the
// version, a change at 10 and an add at 7 are written.
func TestN158_OldServerRoomWrites(t *testing.T) {
	frame := func(v int) string {
		if v == 0 { // no apron: a missing required field (spec 3.1)
			return `{"auth":["guest"],"capabilities":["rooms","history","command"]}`
		}
		return fmt.Sprintf(`{"apron":%d,"auth":["guest"],"capabilities":["rooms","history","command"]}`, v)
	}
	cases := []struct {
		name    string
		apron   int
		queue   func(h *harness) uint64
		method  string
		written bool
	}{
		{"change at 9 refused", 9, func(h *harness) uint64 { k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")}); return k }, "room_set", false},
		{"add at 6 refused", 6, func(h *harness) uint64 { k, _ := h.s.AddMember("general", "bob"); return k }, "room_join", false},
		{"remove at 6 refused", 6, func(h *harness) uint64 { k, _ := h.s.RemoveMember("general", "bob"); return k }, "room_leave", false},
		{"change without apron refused", 0, func(h *harness) uint64 { k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")}); return k }, "room_set", false},
		{"add without apron refused", 0, func(h *harness) uint64 { k, _ := h.s.AddMember("general", "bob"); return k }, "room_join", false},
		{"remove at 7 written", 7, func(h *harness) uint64 { k, _ := h.s.RemoveMember("general", "bob"); return k }, "room_leave", true},
		{"create at 9 written", 9, func(h *harness) uint64 {
			k, _ := h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Ops")}})
			return k
		}, "room_set", true},
		{"change at 10 written", 10, func(h *harness) uint64 { k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Mine")}); return k }, "room_set", true},
		{"add at 7 written", 7, func(h *harness) uint64 { k, _ := h.s.AddMember("general", "bob"); return k }, "room_join", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				k := tc.queue(h)
				signInUser(t, c, frame(tc.apron), "guest_1", generalList)
				h.waitState(Live)
				recoverFirst(t, c)
				recoverFirst(t, c)
				if tc.written {
					f := c.Take(tc.method, "")
					c.Reply(f.ID, `{"room_id":"general"}`)
					h.outbox()
					var err *proto.Error
					if len(h.roomSets)+len(h.members) != 1 {
						t.Fatalf("roomSets %+v, members %+v", h.roomSets, h.members)
					}
					for _, d := range h.roomSets {
						err = d.Err
					}
					for _, d := range h.members {
						err = d.Err
					}
					_ = k
					if err != nil {
						t.Fatalf("written, ended with %+v", err)
					}
				} else {
					for _, m := range []string{"room_set", "room_join", "room_leave", "command"} {
						noWrite(t, c, m, "a server too old")
					}
					h.outbox()
					var err *proto.Error
					if len(h.roomSets)+len(h.members) != 1 {
						t.Fatalf("roomSets %+v, members %+v", h.roomSets, h.members)
					}
					for _, d := range h.roomSets {
						err = d.Err
					}
					for _, d := range h.members {
						err = d.Err
					}
					if len(h.roomSets) == 1 && h.roomSets[0].Key != k || len(h.members) == 1 && h.members[0].Key != k {
						t.Fatalf("another entry ended: %+v %+v", h.roomSets, h.members)
					}
					if err == nil || err.Message != ErrOldServer || len(h.commands) != 0 {
						t.Fatalf("err %+v, commands %+v", err, h.commands)
					}
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N158: a write already sent, then a server frame whose apron is too old
// for it though it lists rooms: it is not written again, and fails as one
// that may have run (NoRoomsCapability, as N146's), on a reconnect and
// for a retry of a stalled entry.
func TestN158_SentThenOldServer(t *testing.T) {
	old := `{"apron":9,"auth":["guest"],"capabilities":["rooms","history","command"]}`
	t.Run("reconnect", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			liveDescribed(h, c)
			k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
			synctest.Wait()
			c.Take("room_set", "")
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, old, "guest_1", describedList)
			h.waitState(Live)
			answerHistory(t, n)
			noWrite(t, n, "room_set", "a server too old")
			if e := h.entryOf(k); e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability {
				t.Fatalf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("stalled then R", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			liveDescribed(h, c)
			k, _ := h.s.AddMember("general", "bob")
			synctest.Wait()
			c.Take("room_join", "")
			time.Sleep(StalledAfter)
			c.SendServer(strings.Replace(old, `"apron":9`, `"apron":6`, 1))
			synctest.Wait()
			h.s.RetrySend(k)
			noWrite(t, c, "room_join", "R after a frame too old")
			if e := h.entryOf(k); e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoRoomsCapability {
				t.Fatalf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
}

// C14 (B1): the result's room_id is empty or a valid ID.
func FuzzRoomSetResult(f *testing.F) {
	f.Add([]byte(`{"room_id":"1724803312001"}`))
	f.Add([]byte(`{"room_id":"general"}`))
	f.Add([]byte(`{"room_id":""}`))
	f.Add([]byte(`{"room_id":"a b"}`))
	f.Add([]byte(`{"room_id":"\u001b[31m"}`))
	f.Add([]byte("{\"room_id\":\"\\u202e\"}"))
	f.Add([]byte(`{"room_id":5}`))
	f.Add([]byte(`{"room_id":null}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"room_id":"\ud800"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		id := roomResultID(data)
		if id != "" && !proto.ValidOpaqueID(id) {
			t.Fatalf("room_id %q is not valid", id)
		}
		// The event the loop builds carries the same.
		ob := &outbox{}
		e := &entry{key: 1, w: roomSetWrite{title: sp("x")}}
		if !ob.roomsEnded(e, data, nil, false) || len(ob.roomSets) != 1 || ob.roomSets[0].Room != id {
			t.Fatalf("event %+v for %q", ob.roomSets, id)
		}
	})
}

// B2 (found by the code and spec reviews): a change that was written, whose
// reply was lost, and whose record holds its fields on the next connection
// ran on the server: it ends as done, not as holding already, so that a3
// does not say "already" of the user's own change.
func TestUpdateRoomWrittenThenHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		c.Take("room_set", "")
		c = reconnectWith(h, c, "guest_1", generalWith("Ops", "101"))
		resumeGeneral(t, c)
		synctest.Wait()
		noWrite(t, c, "room_set", "its record holds it")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != k || h.roomSets[0].Holds || h.roomSets[0].Err != nil {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// B2 (found by the re-check of the fixes): a change answered retry_after
// was not run (N113), so a record that holds it when the wait ends holds
// it already: nothing is sent, and it ends with Holds true.
func TestUpdateRoomRetryAfterThenHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveDescribed(h, c)
		k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		f := c.Take("room_set", "")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":1}}}`)
		e := h.entryOf(k)
		if e.State != Queued || e.RetryAt.IsZero() {
			t.Fatalf("entry %+v", e)
		}
		c.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"101","title":"Ops","description":"Chat"}]}`)
		synctest.Wait()
		time.Sleep(time.Until(e.RetryAt))
		synctest.Wait()
		noWrite(t, c, "room_set", "its record holds it")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != k || !h.roomSets[0].Holds || h.roomSets[0].Err != nil {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// N113, N114: as above, the retry_after coming after the user_id changed:
// none of the change's writes ran, so with its user back and the room's
// record holding it, it already holds.
func TestN113_LateRetryAfterThenHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		id := c.Take("room_set", "").ID
		identityTo(t, c, "guest_2", "guest_1")
		c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down","data":{"retry_after":5}}}`)
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
			t.Fatalf("as guest_2: %+v", e)
		}
		identityTo(t, c, "guest_1", "guest_2")
		c.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"102","title":"Ops"}]}`)
		time.Sleep(5 * time.Second)
		noWrite(t, c, "room_set", "its record holds it")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != k || !h.roomSets[0].Holds || h.roomSets[0].Err != nil {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// B2 (found by the spec review): a record the session no longer keeps
// current is not read as holding: live without this connection's listing
// (N62), the rows may be the last connection's; after a leave, the record
// is kept but no longer updated (spec 4.2.3); a room never joined is no
// row, whatever record the store holds for it (found by the re-check of
// the fixes). The change is sent.
func TestUpdateRoomStaleRecordSent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		room  string
		stale func(h *harness, c *fakeserver.Conn) *fakeserver.Conn
	}{
		{"not listed", "general", func(h *harness, c *fakeserver.Conn) *fakeserver.Conn {
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			n.SendServer(guestServer)
			a := n.Expect("auth")
			n.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
			rl := n.Expect("room_list")
			n.ReplyError(rl.ID, -32601, "no")
			h.waitState(Live)
			return n
		}},
		{"left", "general", func(h *harness, c *fakeserver.Conn) *fakeserver.Conn {
			c.Notify("room_update", `{"left":[{"room_id":"general"}]}`)
			synctest.Wait()
			return c
		}},
		// A record held for a room never joined, which is no row.
		{"never joined", "side", func(h *harness, c *fakeserver.Conn) *fakeserver.Conn {
			c.Notify("room_update", `{"updated":[{"room_id":"side","log_id":"5","title":"General","description":"Chat"}]}`)
			synctest.Wait()
			return c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveDescribed(h, c)
				c = tc.stale(h, c)
				if info, ok := h.s.st.store.Room(tc.room); !ok || info.Record == nil {
					t.Fatal("the record is not kept: the case tests nothing")
				}
				k, _ := h.s.UpdateRoom(tc.room, RoomFields{Title: sp("General")})
				synctest.Wait()
				f := c.Take("room_set", "")
				c.Reply(f.ID, `{"room_id":"`+tc.room+`"}`)
				h.outbox()
				if len(h.roomSets) != 1 || h.roomSets[0].Key != k || h.roomSets[0].Holds {
					t.Fatalf("roomSets %+v", h.roomSets)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// N142's interim answer for a change of a room (B2): compared exactly, so
// a title that differs from the record "General" only in case is sent; and
// never "changed meanwhile": a record another member changed after the
// change was asked for does not fail it, and it is sent (the newest change
// wins).
func TestN142_RoomSetExactNeverChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveDescribed(h, c)
		kCase, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("general")})
		synctest.Wait()
		f := c.Take("room_set", "")
		if string(f.Params) != `{"room_id":"general","title":"general"}` {
			t.Fatalf("params %s, want the title %q", f.Params, "general")
		}
		c.Reply(f.ID, `{"room_id":"general"}`)
		synctest.Wait()
		send(t, h, "general", "first")
		kOps, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		p := takePost(t, c, "first")
		c.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"101","title":"Theirs","description":"Chat"}]}`)
		c.Reply(p.ID, `{"message_id":"102"}`)
		synctest.Wait()
		f = c.Take("room_set", "")
		if string(f.Params) != `{"room_id":"general","title":"Ops"}` {
			t.Fatalf("params %s, want the title %q", f.Params, "Ops")
		}
		c.Reply(f.ID, `{"room_id":"general"}`)
		synctest.Wait()
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("no failed entry: %+v", ob)
		}
		if len(h.roomSets) != 2 || h.roomSets[0].Key != kCase || h.roomSets[1].Key != kOps || h.roomSets[0].Holds || h.roomSets[1].Holds {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// N126's interim answer, the client's half (B3): a server that answers an
// add with unsupported ends it as the server's error, no failed entry, and
// it is not sent again, also after a reconnect. The words are a4's.
func TestN126_UnsupportedEndsMemberWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k, _ := h.s.AddMember("general", "bob")
		synctest.Wait()
		f := c.Take("room_join", "")
		c.ReplyError(f.ID, proto.CodeUnsupported, "Unsupported")
		synctest.Wait()
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("a failed entry: %+v", ob)
		}
		if len(h.members) != 1 || h.members[0].Key != k || h.members[0].Err == nil || h.members[0].Err.Code != proto.CodeUnsupported {
			t.Fatalf("members %+v", h.members)
		}
		c = reconnectWith(h, c, "guest_1", generalList)
		synctest.Wait()
		noWrite(t, c, "room_join", "an unsupported error is final")
		h.cancel()
		h.runEnded()
	})
}

// B2 (found by the second code review): a retry gives a change made as another
// user a new operation (§1.2), so the other user's writes are not its own.
// guest_1's change ran before guest_2 signed in; at the retry, the record holds
// it, and none of guest_2's writes ran: it already holds.
func TestUpdateRoomOtherUserThenHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveDescribed(h, c)
		k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		c.Take("room_set", "")
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_2", describedList)
		h.waitState(Live)
		n.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"101","title":"Ops","description":"Chat"}]}`)
		synctest.Wait()
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
			t.Fatalf("after the identity change: %+v", e)
		}
		h.s.RetrySend(k)
		synctest.Wait()
		noWrite(t, n, "room_set", "its record holds it")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != k || !h.roomSets[0].Holds || h.roomSets[0].Err != nil {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}

// answerHistory answers each history request that has come, as an empty
// last page, so a reconnected room is ready.
func answerHistory(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	synctest.Wait()
	for {
		hr, ok := c.TryTake("history", "")
		if !ok {
			return
		}
		var p struct {
			Before string `json:"before"`
			After  string `json:"after"`
		}
		unmarshalT(t, hr.Params, &p)
		latest := p.Before
		if latest == "" {
			latest = p.After
		}
		c.Reply(hr.ID, `{"more":false,"latest_log_id":"`+latest+`","history_log_id":"1"}`)
		synctest.Wait()
	}
}

// N146: the other side of the identity change: guest_2's write of the
// change is sent and the connection drops with no reply; the room's record
// then shows the change, so it ran: it ends as a result that holds, with
// no error (found by the re-check).
func TestUpdateRoomOtherUserWrittenThenHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveDescribed(h, c)
		k, _ := h.s.UpdateRoom("general", RoomFields{Title: sp("Ops")})
		synctest.Wait()
		c.Take("room_set", "")
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_2", describedList)
		h.waitState(Live)
		answerHistory(t, n)
		n.Notify("room_update", `{"updated":[{"room_id":"general","log_id":"101","title":"Mine","description":"Chat"}]}`)
		synctest.Wait()
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
			t.Fatalf("after the identity change: %+v", e)
		}
		h.s.RetrySend(k)
		synctest.Wait()
		n.Take("room_set", "")
		n.Close()
		h.outbox()
		m := h.srv.Accept()
		signInUser(t, m, guestServer, "guest_2", strings.Replace(describedList, `"title":"General","description":"Chat","log_id":"100"`, `"title":"Ops","description":"Chat","log_id":"102"`, 1))
		h.waitState(Live)
		answerHistory(t, m)
		noWrite(t, m, "room_set", "its record holds it")
		h.outbox()
		if len(h.roomSets) != 1 || h.roomSets[0].Key != k || h.roomSets[0].Holds || h.roomSets[0].Err != nil {
			t.Fatalf("roomSets %+v", h.roomSets)
		}
		h.cancel()
		h.runEnded()
	})
}
