package client

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The threads not joined of one room (slice M3.7a3, docs/briefs/M3.7a3.md;
// spec 4.2.1, 4.2.2).

// ntTake returns the RoomThreads events so far, and forgets them.
func ntTake(h *harness) []RoomThreads {
	h.t.Helper()
	h.outbox() // reads the events
	out := h.roomThreads
	h.roomThreads = nil
	return out
}

// ntLive is a live session with nothing asked yet.
func ntLive(t *testing.T) (*harness, *fakeserver.Conn) {
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	namedLive(h, c, "u1", "Ada")
	ntTake(h)
	return h, c
}

// ntAsk asks for parent's threads and returns the request and the event.
func ntAsk(t *testing.T, h *harness, c *fakeserver.Conn, parent string) (string, RoomThreads) {
	t.Helper()
	if !h.s.AskThreads(parent) {
		t.Fatal("not queued")
	}
	synctest.Wait()
	f := c.Take("room_list", "")
	got := ntTake(h)
	if len(got) != 1 || !got[0].List.Waiting || got[0].Parent != parent {
		t.Fatalf("events %+v", got)
	}
	return f.ID, got[0]
}

// ntReply answers id and returns the one event that follows.
func ntReply(t *testing.T, h *harness, c *fakeserver.Conn, id, result string) RoomThreads {
	t.Helper()
	c.Reply(id, result)
	got := ntTake(h)
	if len(got) != 1 || got[0].List.Waiting {
		t.Fatalf("events %+v", got)
	}
	return got[0]
}

func threadsAnswer(parent string, ids ...string) string {
	var out []string
	for _, id := range ids {
		out = append(out, `{"room_id":"`+id+`","parent_room_id":"`+parent+`","title":"`+id+`"}`)
	}
	return `{"not_joined":[` + strings.Join(out, ",") + `]}`
}

// C1 (B1, B8): one room_list with the parent, the filter and members; while
// it waits a second for the same room sends nothing. Not live, or without
// rooms, nothing is sent, and what is kept stays.
func TestNotJoinedThreadsAsk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := ntLive(t)
		h.s.AskThreads("general")
		synctest.Wait()
		f := c.Take("room_list", "")
		if string(f.Params) != `{"parent_room_id":"general","filter":"not_joined","members":true}` {
			t.Fatalf("params %s", f.Params)
		}
		if got := ntTake(h); len(got) != 1 || !got[0].List.Waiting || got[0].Answered || got[0].Parent != "general" {
			t.Fatalf("events %+v", got)
		}
		h.s.AskThreads("general")
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked again: %s", g.Raw)
		}
		if got := ntTake(h); len(got) != 1 || got[0].List.NotSent != AlreadyAsked || !got[0].List.Waiting {
			t.Fatalf("events %+v", got)
		}
		ntReply(t, h, c, f.ID, threadsAnswer("general", "t1"))
		// No room: nothing is asked, and what is kept stays (without a
		// parent the request would list the server's rooms, spec 4.2.1).
		if h.s.AskThreads("") {
			t.Error("an ask with no room was taken")
		}
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked with no room: %s", g.Raw)
		}
		if got := ntTake(h); len(got) != 0 {
			t.Fatalf("events %+v", got)
		}
		// Without rooms: nothing is asked.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		ntTake(h)
		h.s.AskThreads("general")
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked without rooms: %s", g.Raw)
		}
		if got := ntTake(h); len(got) != 1 || got[0].List.NotSent != NoRooms {
			t.Fatalf("events %+v", got)
		}
		c.Close()
		h.outbox()
		ntTake(h)
		h.s.AskThreads("general")
		synctest.Wait()
		if got := ntTake(h); len(got) != 1 || got[0].List.NotSent != NotLive {
			t.Fatalf("events %+v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// C9 (B8, B14): the states of the threads' listing against its inputs.
func TestNotJoinedThreadsStates(t *testing.T) {
	bubble := func(name string, run func(t *testing.T, h *harness, c *fakeserver.Conn)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := ntLive(t)
				run(t, h, c)
				h.cancel()
				h.runEnded()
			})
		})
	}
	// kept asks and answers once, and returns the event.
	kept := func(t *testing.T, h *harness, c *fakeserver.Conn) RoomThreads {
		id, _ := ntAsk(t, h, c, "general")
		return ntReply(t, h, c, id, threadsAnswer("general", "t1", "t2"))
	}
	t.Run("a write fails", threadsWriteFails)
	bubble("answered, same room", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		id, w := ntAsk(t, h, c, "general")
		if !w.Answered || !slices.Equal(njIDs(w.List), []string{"t1", "t2"}) {
			t.Fatalf("waiting %+v", w)
		}
		if got := ntReply(t, h, c, id, threadsAnswer("general", "t3")); !slices.Equal(njIDs(got.List), []string{"t3"}) {
			t.Fatalf("answer %+v", got)
		}
	})
	bubble("asking with an answer kept, same room", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		ntAsk(t, h, c, "general")
		h.s.AskThreads("general")
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked again: %s", g.Raw)
		}
		got := ntTake(h)
		if len(got) != 1 || got[0].List.NotSent != AlreadyAsked || !got[0].List.Waiting || !got[0].Answered || !slices.Equal(njIDs(got[0].List), []string{"t1", "t2"}) {
			t.Fatalf("events %+v", got)
		}
	})
	bubble("asking with an answer kept, other room", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		first, _ := ntAsk(t, h, c, "general")
		second, w := ntAsk(t, h, c, "other")
		if w.Answered || len(w.List.Rooms) != 0 {
			t.Fatalf("waiting %+v", w)
		}
		c.Reply(first, threadsAnswer("general", "t3"))
		if got := ntTake(h); len(got) != 0 {
			t.Fatalf("the late reply was taken: %+v", got)
		}
		if got := ntReply(t, h, c, second, threadsAnswer("other", "o1")); got.Parent != "other" || !slices.Equal(njIDs(got.List), []string{"o1"}) {
			t.Fatalf("answer %+v", got)
		}
	})
	bubble("failed, other room", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		id, _ := ntAsk(t, h, c, "general")
		c.ReplyError(id, proto.CodeDenied, "not for you")
		ntTake(h)
		_, w := ntAsk(t, h, c, "other")
		if w.Answered || w.List.Err != nil || len(w.List.Rooms) != 0 {
			t.Fatalf("waiting %+v", w)
		}
	})
	bubble("answered, other room", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		_, w := ntAsk(t, h, c, "other")
		if w.Answered || len(w.List.Rooms) != 0 {
			t.Fatalf("waiting %+v", w)
		}
	})
	bubble("asking, other room: the late reply", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		first, _ := ntAsk(t, h, c, "general")
		second, _ := ntAsk(t, h, c, "other")
		c.Reply(first, threadsAnswer("general", "t1"))
		if got := ntTake(h); len(got) != 0 {
			t.Fatalf("the late reply was taken: %+v", got)
		}
		if got := ntReply(t, h, c, second, threadsAnswer("other", "o1")); got.Parent != "other" || !slices.Equal(njIDs(got.List), []string{"o1"}) {
			t.Fatalf("answer %+v", got)
		}
	})
	bubble("an error keeps the answer", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		id, _ := ntAsk(t, h, c, "general")
		c.ReplyError(id, proto.CodeDenied, "not for you")
		got := ntTake(h)
		if len(got) != 1 || got[0].List.Err == nil || !got[0].Answered || len(got[0].List.Rooms) != 2 {
			t.Fatalf("events %+v", got)
		}
		_, w := ntAsk(t, h, c, "general")
		if w.List.Err != nil || !w.Answered {
			t.Fatalf("after the error %+v", w)
		}
	})
	bubble("the time limit", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		id, _ := ntAsk(t, h, c, "general")
		time.Sleep(NotJoinedTimeout + time.Second)
		got := ntTake(h)
		if len(got) != 1 || !got[0].List.NoAnswer || got[0].List.Waiting || got[0].Answered {
			t.Fatalf("events %+v", got)
		}
		c.Reply(id, threadsAnswer("general", "late"))
		if got := ntTake(h); len(got) != 0 {
			t.Fatalf("the late reply was taken: %+v", got)
		}
	})
	bubble("a reply not understood", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		id, _ := ntAsk(t, h, c, "general")
		if got := ntReply(t, h, c, id, `[1]`); !got.List.Bad || got.Answered {
			t.Fatalf("event %+v", got)
		}
	})
	bubble("an empty answer is kept", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		id, _ := ntAsk(t, h, c, "general")
		if got := ntReply(t, h, c, id, `{"not_joined":[]}`); !got.Answered {
			t.Fatalf("event %+v", got)
		}
		if _, w := ntAsk(t, h, c, "general"); !w.Answered {
			t.Fatalf("waiting %+v", w)
		}
	})
	for _, withAnswer := range []bool{false, true} {
		bubble("connection lost, answer kept "+strconv.FormatBool(withAnswer), func(t *testing.T, h *harness, c *fakeserver.Conn) {
			if withAnswer {
				kept(t, h, c)
			}
			ntAsk(t, h, c, "general")
			c.Close()
			got := ntTake(h)
			if len(got) != 1 || got[0].List.Waiting || got[0].List.Lost != LostConnection || got[0].Answered != withAnswer || got[0].List.Err != nil {
				t.Fatalf("events %+v", got)
			}
			// Between connections an ask drops nothing, also for
			// another room.
			h.s.AskThreads("other")
			synctest.Wait()
			got = ntTake(h)
			if len(got) != 1 || got[0].List.NotSent != NotLive || got[0].Parent != "general" || got[0].Answered != withAnswer {
				t.Fatalf("not live %+v", got)
			}
		})
	}
	bubble("a thread joined goes", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		kept(t, h, c)
		c.Notify("room_update", `{"joined":[{"room_id":"t1","parent_room_id":"general","log_id":"110","title":"T","latest_log_id":"110"}]}`)
		got := ntTake(h)
		if len(got) != 1 || !slices.Equal(njIDs(got[0].List), []string{"t2"}) {
			t.Fatalf("events %+v", got)
		}
	})
	bubble("a frame without rooms", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		id, _ := ntAsk(t, h, c, "general")
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		got := ntTake(h)
		if len(got) != 1 || got[0].Parent != "" || got[0].Answered || got[0].List.Lost != LostNoRooms || got[0].List.Waiting {
			t.Fatalf("events %+v", got)
		}
		c.Reply(id, threadsAnswer("general", "late"))
		if got := ntTake(h); len(got) != 0 {
			t.Fatalf("the late reply was taken: %+v", got)
		}
	})
	bubble("the rooms' listing is apart", func(t *testing.T, h *harness, c *fakeserver.Conn) {
		th, _ := ntAsk(t, h, c, "general")
		h.s.AskNotJoined()
		synctest.Wait()
		rooms := c.Take("room_list", "")
		njTake(h)
		c.Reply(rooms.ID, `{"not_joined":[{"room_id":"r1"}]}`)
		if got := njTake(h); len(got) != 1 || !slices.Equal(njIDs(got[0]), []string{"r1"}) {
			t.Fatalf("rooms %+v", got)
		}
		if got := ntReply(t, h, c, th, threadsAnswer("general", "t1")); !slices.Equal(njIDs(got.List), []string{"t1"}) {
			t.Fatalf("threads %+v", got)
		}
		if got := njTake(h); len(got) != 0 {
			t.Fatalf("the rooms' event %+v", got)
		}
	})
	t.Run("another account forgets", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, nil)
			ntTake(h)
			id, _ := ntAsk(t, h, c, "a")
			ntReply(t, h, c, id, threadsAnswer("a", "t1"))
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			got := ntTake(h)
			if len(got) != 1 || got[0].Parent != "" || got[0].Answered || len(got[0].List.Rooms) != 0 {
				t.Errorf("events %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("renamed keeps the threads and the ask", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, nil)
			ntTake(h)
			id, _ := ntAsk(t, h, c, "a")
			c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
			c.Take("room_list", "")
			if got := ntTake(h); len(got) != 0 {
				t.Fatalf("events %+v", got)
			}
			if got := ntReply(t, h, c, id, threadsAnswer("a", "t1")); !got.Answered {
				t.Errorf("event %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
	// The hooks that need no connection: a relist on one that stays up, a
	// sign-out.
	answered := func() *sidebar {
		sb := &sidebar{}
		sb.threads = threadList{parent: "general", answered: true}
		sb.threads.waiting = true
		return sb
	}
	collect := func(sb *sidebar) (out []RoomThreads) {
		sb.send(func(e Event) {
			if n, ok := e.(RoomThreads); ok {
				out = append(out, n)
			}
		})
		return out
	}
	sb := answered()
	sb.state(Listing)
	sb.state(Live)
	if got := collect(sb); len(got) != 0 || !sb.threads.waiting {
		t.Errorf("relist: %+v", got)
	}
	sb = answered()
	sb.state(SignedOut)
	if got := collect(sb); len(got) != 1 || got[0].Answered || got[0].Parent != "" || got[0].List.Lost != LostSignedOut {
		t.Errorf("signed out: %+v", got)
	}
	// An empty answer kept is forgotten too, and told.
	sb = &sidebar{threads: threadList{parent: "general", answered: true}}
	sb.newAccount()
	if got := collect(sb); len(got) != 1 || got[0].Answered {
		t.Errorf("another account, empty answer: %+v", got)
	}
}

// threadsWriteFails is C9's ask the session can't write (B6): it fails as
// such, also for a room not asked about before, and stays failed in later
// snapshots.
func threadsWriteFails(t *testing.T) {
	t.Helper()
	l := newWriteFailLoop(t)
	l.server, l.state = &proto.Server{Capabilities: []string{"rooms"}}, Live
	l.st.side.threads = threadList{parent: "old", answered: true}
	l.st.side.threads.rooms = []NotJoinedRoom{{ID: "t1"}}
	l.s.st = l.st
	l.s.threadsCmd(l, "general")
	got := (<-l.s.events).(RoomThreads)
	if got.Parent != "general" || got.List.NotSent != SendFailed || got.Answered || got.List.Waiting || len(got.List.Rooms) != 0 {
		t.Fatalf("event %+v", got)
	}
	if again := l.st.side.threads.event(Sent); again.List.NotSent != SendFailed {
		t.Errorf("a later snapshot: %+v", again)
	}
}

// C11 (B9): only a record whose parent is the room asked about counts; 500
// are kept and read in full, the rest of them counted.
func TestNotJoinedThreadsParse(t *testing.T) {
	var nj notJoined
	rooms, more, _, ok := nj.parseUnder(jsontext.Value(`{"not_joined":[
{"room_id":"t1","parent_room_id":"p","title":"One"},
{"room_id":"top","title":"Top"},
{"room_id":"x","parent_room_id":"q"},
{"room_id":"n","parent_room_id":7},
5,
{"room_id":"bad id","parent_room_id":"p"},
{"room_id":"t1","parent_room_id":"p"},
{"room_id":"x","parent_room_id":"p"}
]}`), "p", nil)
	var ids []string
	for _, r := range rooms {
		ids = append(ids, r.ID)
	}
	if !ok || more != 0 || !slices.Equal(ids, []string{"t1", "x"}) {
		t.Fatalf("ok %v, %v, %d more", ok, ids, more)
	}
	var b strings.Builder
	b.WriteString(`{"not_joined":[{"room_id":"top"}`)
	for i := range MaxNotJoined + 3 {
		b.WriteString(`,{"room_id":"t` + strconv.Itoa(i) + `","parent_room_id":"p"}`)
	}
	b.WriteString(`,{"room_id":"other","parent_room_id":"q"}]}`)
	nj = notJoined{}
	rooms, more, _, ok = nj.parseUnder(jsontext.Value(b.String()), "p", nil)
	if !ok || len(rooms) != MaxNotJoined || more != 3 || nj.decoded != MaxNotJoined {
		t.Fatalf("ok %v, %d rooms, %d more, %d decoded", ok, len(rooms), more, nj.decoded)
	}
}

// C11: the threads' answer takes whatever a server sends.
func FuzzNotJoinedThreads(f *testing.F) {
	f.Add([]byte(`{"not_joined":[{"room_id":"a","parent_room_id":"p","members":[{}]}]}`))
	f.Add([]byte(`{"not_joined":[{"room_id":"a","parent_room_id":"\u001b"},{"room_id":"b","parent_room_id":null}]}`))
	f.Add([]byte(`{"not_joined":null,"users":5}`))
	f.Add([]byte(`[]`))
	f.Fuzz(func(t *testing.T, res []byte) {
		var nj notJoined
		rooms, more, _, ok := nj.parseUnder(res, "p", nil)
		if !ok {
			return
		}
		if len(rooms) > MaxNotJoined || more < 0 || nj.decoded != len(rooms) {
			t.Fatalf("%d rooms, %d more, %d decoded", len(rooms), more, nj.decoded)
		}
		seen := map[string]bool{}
		for _, r := range rooms {
			if !proto.ValidOpaqueID(r.ID) || seen[r.ID] {
				t.Fatalf("room %+v", r)
			}
			seen[r.ID] = true
		}
	})
}

// N35 for a thread not joined (F1): a user listed twice, an entry with no
// valid user_id and an account the server removed (N74) are not counted.
func TestN35_NotJoinedThreadCountsUsers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		c.Notify("user", `{"new":{},"old":{"user_id":"erin"}}`)
		ntTake(h)
		id, _ := ntAsk(t, h, c, "general")
		got := ntReply(t, h, c, id, `{"not_joined":[{"room_id":"t1","parent_room_id":"general",`+
			`"members":[{"user_id":"a"},{"user_id":"b"},{"user_id":"a"},{},{"user_id":"bad id"},{"user_id":"erin"}]}]}`)
		if len(got.List.Rooms) != 1 || got.List.Rooms[0].Members != 2 {
			t.Errorf("threads not joined: %+v, want 2 members", got.List.Rooms)
		}
		h.cancel()
		h.runEnded()
	})
}
