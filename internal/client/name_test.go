package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The name write of slice M3.1b3 (docs/DESIGN.md §5.4; spec 3.3.2).

// namedLive signs uid in as name on c with general and other, and
// completes both recoveries.
func namedLive(h *harness, c *fakeserver.Conn, uid, name string) {
	h.t.Helper()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"`+uid+`","name":"`+name+`"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, generalList)
	h.waitState(Live)
	recoverFirst(h.t, c)
	recoverFirst(h.t, c)
}

// C1, C5 (B1, B3): SetName sends me {name}; its entry says it is a name
// write; the result's you is applied and reported, and the entry ends.
func TestSetNameWritesAndAppliesTheResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Old")
		k, err := h.s.SetName("Ada")
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("me", "")
		if want := `{"name":"Ada"}`; string(f.Params) != want {
			t.Fatalf("params %s\nwant %s", f.Params, want)
		}
		if e := h.entryOf(k); e.Method != proto.MethodMe || e.Name != "Ada" || e.Post.Text != "" || e.Command.Text != "" {
			t.Fatalf("entry %+v", e)
		}
		c.Reply(f.ID, `{"you":{"user_id":"u1","name":"Ada Lovelace"}}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		if len(h.names) != 1 || h.names[0].Key != k || h.names[0].Name != "Ada" || h.names[0].Got != "Ada Lovelace" || !h.names[0].Named || h.names[0].Err != nil {
			t.Fatalf("names %+v", h.names)
		}
		if len(h.youUpd) != 1 || h.youUpd[0].You.Name.V != "Ada Lovelace" {
			t.Fatalf("you updated %+v", h.youUpd)
		}
		if len(h.confirmed) != 0 || len(h.commands) != 0 {
			t.Fatalf("a name write is no post or command: %+v %+v", h.confirmed, h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// B3: a result without a you says nothing more; one for another user_id
// is not applied.
func TestSetNameResultWithoutYou(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Old")
		_, _ = h.s.SetName("Ada")
		synctest.Wait()
		f := c.Take("me", "")
		c.Reply(f.ID, `{}`)
		_, _ = h.s.SetName("Bea")
		synctest.Wait()
		f = c.Take("me", "")
		c.Reply(f.ID, `{"you":{"user_id":"other","name":"Bea"}}`)
		h.outbox()
		if len(h.names) != 2 || h.names[0].Named || h.names[1].Named || len(h.youUpd) != 0 {
			t.Fatalf("names %+v, you updated %+v", h.names, h.youUpd)
		}
		h.cancel()
		h.runEnded()
	})
}

// B3, spec 3.3.1: a result whose you has no name clears the name kept for
// you, and says so to the UI, which shows the user_id: the client and the
// screen hold the same name (found by the code and spec reviews).
func TestSetNameResultWithoutAName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Old")
		_, _ = h.s.SetName("Ada")
		synctest.Wait()
		f := c.Take("me", "")
		c.Reply(f.ID, `{"you":{"user_id":"u1"}}`)
		h.outbox()
		if len(h.names) != 1 || h.names[0].Named {
			t.Fatalf("names %+v", h.names)
		}
		if len(h.youUpd) != 1 || h.youUpd[0].You.UserID != "u1" || h.youUpd[0].You.Name.Set {
			t.Fatalf("you updated %+v", h.youUpd)
		}
		h.cancel()
		h.runEnded()
	})
}

// C2 (B1): a name write waits behind no room's posts: with a post in
// flight and unanswered, it still goes.
func TestSetNameWaitsBehindNoRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Old")
		send(t, h, "general", "first")
		send(t, h, "general", "second")
		if _, err := h.s.SetName("Ada"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		takePost(t, c, "first")
		noPost(t, c, "behind the first")
		f := c.Take("me", "")
		if string(f.Params) != `{"name":"Ada"}` {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// B3: an error ends the write: no failed entry, the error is reported.
func TestSetNameErrorEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Old")
		k, _ := h.s.SetName("Ada")
		synctest.Wait()
		f := c.Take("me", "")
		c.ReplyError(f.ID, proto.CodeDenied, "names are taken")
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the error: %+v", ob)
		}
		if len(h.names) != 1 || h.names[0].Key != k || h.names[0].Err == nil || h.names[0].Err.Message != "names are taken" || len(h.youUpd) != 0 {
			t.Fatalf("names %+v", h.names)
		}
		h.cancel()
		h.runEnded()
	})
}

// C8 (B4, N142): the name held for you, exactly, is done: nothing is sent
// and nothing said; another form of it (case) is sent; and a write
// queued before the sign-in that brings the name is done when its turn
// comes, never failed as changed meanwhile.
func TestN142_NickComparesExact(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		// Queued while the connection is not up; the sign-in brings the
		// name it asks for.
		k, err := h.s.SetName("Ada")
		if err != nil {
			t.Fatal(err)
		}
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		synctest.Wait()
		if _, ok := c.TryTake("me", ""); ok {
			t.Fatal("sent a name that already holds")
		}
		for _, e := range h.outbox() {
			t.Fatalf("entry %d left: %+v", k, e)
		}
		// Done with nothing to say: no name, no error.
		if len(h.names) != 1 || h.names[0] != (NameDone{Key: k, Name: "Ada"}) || len(h.youUpd) != 0 {
			t.Fatalf("said something: %+v %+v", h.names, h.youUpd)
		}
		// Not the same name exactly: sent again, and the answer shown.
		_, _ = h.s.SetName("ada")
		synctest.Wait()
		f := c.Take("me", "")
		c.Reply(f.ID, `{"you":{"user_id":"u1","name":"Ada"}}`)
		h.outbox()
		if len(h.names) != 2 || h.names[1].Got != "Ada" {
			t.Fatalf("names %+v", h.names)
		}
		h.cancel()
		h.runEnded()
	})
}

// A name write made while not live waits, and goes once signed in; it is
// built from the state then.
func TestSetNameQueuedOffline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		if _, err := h.s.SetName("Bea"); err != nil {
			t.Fatal(err)
		}
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		synctest.Wait()
		f := c.Take("me", "")
		if string(f.Params) != `{"name":"Bea"}` {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// Your name changed by a room_update's users, a joined room's members or
// a membership's joiner reaches the UI as YouUpdated, as a user
// notification's does: the name /nick compares with is the name kept
// (B4; found by the second code review). The same name again sends
// nothing.
func TestYourNameFromARoomUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada"}`)
		youUpdates(h)
		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"Bob"}]}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.UserID != "ada" || y[0].You.Name.V != "Bob" {
			t.Fatalf("users: %+v", y)
		}
		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"Bob"}]}`)
		if y := youUpdates(h); len(y) != 0 {
			t.Fatalf("same name: %+v", y)
		}
		c.Notify("room_update", `{"memberships":[{"room_id":"a","log_id":"101","members":[{"user":{"user_id":"ada","name":"Cy"},"joined":true}]}]}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.Name.V != "Cy" {
			t.Fatalf("memberships: %+v", y)
		}
		c.Notify("room_update", `{"users":[{"user_id":"bea","name":"Bea"}]}`)
		if y := youUpdates(h); len(y) != 0 {
			t.Fatalf("another user: %+v", y)
		}
		// A joined room's members merge into the kept users (found by
		// the re-check of the fixes).
		c.Notify("room_update", `{"joined":[{"room_id":"dm","log_id":"102","private":true,"members":[{"user_id":"ada","name":"Di"},{"user_id":"bea"}]}]}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.Name.V != "Di" {
			t.Fatalf("joined members: %+v", y)
		}
		// users is complete: you without a name clears it (N85), and the
		// UI shows the user_id.
		c.Notify("room_update", `{"users":[{"user_id":"ada"}]}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.Name.V != "" {
			t.Fatalf("no name: %+v", y)
		}
	})
}

// A listing that names you otherwise than auth's you sends YouUpdated
// after SignedIn (found by the second code review).
func TestYourNameFromAListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"u1","name":"Ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[],"users":[{"user_id":"u1","name":"Bob"}]}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.UserID != "u1" || y[0].You.Name.V != "Bob" {
			t.Fatalf("listing: %+v", y)
		}
	})
}
