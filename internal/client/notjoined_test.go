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

// The rooms not joined of slice M3.1d1 (docs/briefs/M3.1d1.md; spec
// 4.2.1; docs/DESIGN.md §3, §8.4).

// njTake returns the NotJoined events so far, and forgets them.
func njTake(h *harness) []NotJoined {
	h.t.Helper()
	h.outbox() // reads the events
	out := h.notJoined
	h.notJoined = nil
	return out
}

// njAsk asks and answers with result, and returns the snapshot it made.
func njAsk(t *testing.T, h *harness, c *fakeserver.Conn, result string) NotJoined {
	t.Helper()
	if !h.s.AskNotJoined() {
		t.Fatal("not queued")
	}
	synctest.Wait()
	f := c.Take("room_list", "")
	c.Reply(f.ID, result)
	got := njTake(h)
	if len(got) != 2 || !got[0].Waiting || got[1].Waiting {
		t.Fatalf("events %+v", got)
	}
	return got[1]
}

func njIDs(n NotJoined) []string {
	var out []string
	for _, r := range n.Rooms {
		out = append(out, r.ID)
	}
	return out
}

const njAnswer = `{"not_joined":[
{"room_id":"ops","title":"Ops","private":true,"members":[{"user_id":"bob"},{"user_id":"cy"}],"member_count":50},
{"room_id":"lab","title":"Lab","members":[{"user_id":"bob"}]},
{"room_id":"bare","title":"Bare"},
{"room_id":"bad id","title":"Bad"},
{"title":"no id"},
5,
{"room_id":"lab","title":"Again"},
{"room_id":"odd","title":7,"private":"yes","members":[],"member_count":3}
],"users":[{"user_id":"bob","name":"Bob"}]}`

// C5 (B3): the ask sends one room_list with the not_joined filter and
// members; while it waits a second sends nothing and says so. Not live,
// or without rooms, nothing is sent and the event says why.
func TestNotJoinedAsk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		njTake(h)
		if !h.s.AskNotJoined() {
			t.Fatal("not queued")
		}
		synctest.Wait()
		f := c.Take("room_list", "")
		if string(f.Params) != `{"filter":"not_joined","members":true}` {
			t.Fatalf("params %s", f.Params)
		}
		if got := njTake(h); len(got) != 1 || !got[0].Waiting || got[0].NotSent != Sent || len(got[0].Rooms) != 0 {
			t.Fatalf("events %+v", got)
		}
		// A second ask while one waits.
		h.s.AskNotJoined()
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked again: %s", g.Raw)
		}
		if got := njTake(h); len(got) != 1 || got[0].NotSent != AlreadyAsked || !got[0].Waiting {
			t.Fatalf("events %+v", got)
		}
		c.Reply(f.ID, `{"not_joined":[]}`)
		if got := njTake(h); len(got) != 1 || got[0].Waiting || got[0].NotSent != Sent {
			t.Fatalf("events %+v", got)
		}
		// A later server frame without rooms: nothing is asked.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		synctest.Wait()
		njTake(h)
		h.s.AskNotJoined()
		synctest.Wait()
		if g, ok := c.TryTake("room_list", ""); ok {
			t.Fatalf("asked without rooms: %s", g.Raw)
		}
		if got := njTake(h); len(got) != 1 || got[0].NotSent != NoRooms {
			t.Fatalf("events %+v", got)
		}
		// Not live: the connection is down.
		c.Close()
		h.outbox()
		njTake(h)
		h.s.AskNotJoined()
		synctest.Wait()
		if got := njTake(h); len(got) != 1 || got[0].NotSent != NotLive {
			t.Fatalf("events %+v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// C6 (B4): the answer is the snapshot, in the server's order: title,
// private flag, member count (the length of members, member_count when
// larger, none without members); a record with an invalid room_id, one
// that is no object, and a repeated room_id are skipped; a field of the
// wrong type is left empty. An error keeps the rooms of the last answer.
func TestNotJoinedSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		njTake(h)
		got := njAsk(t, h, c, njAnswer)
		want := []NotJoinedRoom{
			{ID: "ops", Title: "Ops", Private: true, Members: 50},
			{ID: "lab", Title: "Lab", Members: 1},
			{ID: "bare", Title: "Bare", Members: -1},
			{ID: "odd", Members: 3},
		}
		if !slices.Equal(got.Rooms, want) || got.More != 0 || got.Err != nil || got.NoAnswer || got.Bad || got.NotSent != Sent {
			t.Fatalf("snapshot %+v\nwant %+v", got, want)
		}
		// An error keeps the rooms, and says it.
		h.s.AskNotJoined()
		synctest.Wait()
		f := c.Take("room_list", "")
		w := njTake(h)
		if len(w) != 1 || !w[0].Waiting || w[0].Err != nil || !slices.Equal(w[0].Rooms, want) {
			t.Fatalf("waiting %+v", w)
		}
		c.ReplyError(f.ID, proto.CodeDenied, "not for you")
		e := njTake(h)
		if len(e) != 1 || e[0].Waiting || e[0].Err == nil || e[0].Err.Message != "not for you" || !slices.Equal(e[0].Rooms, want) {
			t.Fatalf("error %+v", e)
		}
		// A result that is no object is bad, and keeps the rooms too.
		h.s.AskNotJoined()
		synctest.Wait()
		f = c.Take("room_list", "")
		njTake(h)
		c.Reply(f.ID, `[1]`)
		b := njTake(h)
		if len(b) != 1 || !b[0].Bad || b[0].Err != nil || !slices.Equal(b[0].Rooms, want) {
			t.Fatalf("bad %+v", b)
		}
		// The next ask that is answered clears the failure.
		// A field the listing does not read may be of any type.
		if g := njAsk(t, h, c, `{"not_joined":[{"room_id":"x"}],"users":{}}`); g.Bad || g.Err != nil || !slices.Equal(njIDs(g), []string{"x"}) {
			t.Fatalf("after %+v", g)
		}
		h.cancel()
		h.runEnded()
	})
}

// C6 (B3): no reply within 30 s ends the wait as an error, keeping the
// rooms; the late reply is dropped.
func TestNotJoinedTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		njTake(h)
		first := njAsk(t, h, c, `{"not_joined":[{"room_id":"x","title":"X"}]}`)
		h.s.AskNotJoined()
		synctest.Wait()
		f := c.Take("room_list", "")
		njTake(h)
		time.Sleep(NotJoinedTimeout - time.Second)
		if got := njTake(h); len(got) != 0 {
			t.Fatalf("before the timeout: %+v", got)
		}
		time.Sleep(2 * time.Second)
		got := njTake(h)
		if len(got) != 1 || got[0].Waiting || !got[0].NoAnswer || !slices.Equal(got[0].Rooms, first.Rooms) {
			t.Fatalf("at the timeout: %+v", got)
		}
		c.Reply(f.ID, `{"not_joined":[{"room_id":"late"}]}`)
		if got := njTake(h); len(got) != 0 {
			t.Fatalf("the late reply was taken: %+v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// bigAnswer is a result of n rooms with m members each.
func bigAnswer(n, m int) string {
	var b strings.Builder
	b.WriteString(`{"not_joined":[`)
	mem := strings.Repeat(`{"user_id":"u"},`, m-1) + `{"user_id":"u"}`
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"room_id":"r` + strconv.Itoa(i) + `","title":"Room","members":[` + mem + `]}`)
	}
	b.WriteString(`]}`)
	return b.String()
}

// C7 (B4): 1,000 rooms with 1,000 members each keep 500 rooms and say 500
// more; only 500 records are read in full, and each member count is the
// length of its list.
func TestNotJoinedCap(t *testing.T) {
	var nj notJoined
	rooms, more, ok := nj.parse([]byte(bigAnswer(1000, 1000)))
	if !ok || len(rooms) != MaxNotJoined || more != 1000-MaxNotJoined {
		t.Fatalf("ok %v, %d rooms, %d more", ok, len(rooms), more)
	}
	if nj.decoded != MaxNotJoined {
		t.Errorf("%d records read in full, want %d", nj.decoded, MaxNotJoined)
	}
	for i, r := range rooms {
		if r.ID != "r"+strconv.Itoa(i) || r.Members != 1000 {
			t.Fatalf("room %d: %+v", i, r)
		}
	}
	// Over the wire: one room past the cap.
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		njTake(h)
		got := njAsk(t, h, c, bigAnswer(MaxNotJoined+1, 2))
		if len(got.Rooms) != MaxNotJoined || got.More != 1 {
			t.Fatalf("%d rooms, %d more", len(got.Rooms), got.More)
		}
		h.cancel()
		h.runEnded()
	})
}

// C8 (B5): a room_update joined takes a room out of the snapshot, which is
// sent again; a reconnect as the same user_id keeps it; another user_id
// empties it; a connection lost while it waits ends the wait with no
// error.
func TestNotJoinedKept(t *testing.T) {
	asked := func(t *testing.T) (*harness, *fakeserver.Conn) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		njTake(h)
		njAsk(t, h, c, `{"not_joined":[{"room_id":"ops","title":"Ops"},{"room_id":"lab","title":"Lab"}]}`)
		return h, c
	}
	t.Run("joined", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			c.Notify("room_update", `{"joined":[{"room_id":"ops","log_id":"110","title":"Ops","latest_log_id":"110"}]}`)
			got := njTake(h)
			if len(got) != 1 || !slices.Equal(njIDs(got[0]), []string{"lab"}) || got[0].Waiting {
				t.Fatalf("events %+v", got)
			}
			// A room that is not in it changes nothing.
			c.Notify("room_update", `{"joined":[{"room_id":"zed","log_id":"111","title":"Z","latest_log_id":"111"}]}`)
			if got := njTake(h); len(got) != 0 {
				t.Fatalf("events %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
	// Found by the re-check of the fixes: the RoomList that adds the row
	// goes before the NotJoined that drops the room, so the room is never
	// in neither list.
	t.Run("joined: the row first", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			c.Notify("room_update", `{"joined":[{"room_id":"ops","log_id":"110","title":"Ops","latest_log_id":"110"}]}`)
			synctest.Wait()
			row, dropped := -1, -1
			for i := 0; ; i++ {
				var e Event
				select {
				case e = <-h.events:
				default:
				}
				if e == nil {
					break
				}
				h.note(e)
				switch e := e.(type) {
				case RoomList:
					if row < 0 && slices.ContainsFunc(e.Rooms, func(r RoomRow) bool { return r.ID == "ops" }) {
						row = i
					}
				case NotJoined:
					if dropped < 0 && !slices.Contains(njIDs(e), "ops") {
						dropped = i
					}
				}
			}
			if row < 0 || dropped < 0 || row > dropped {
				t.Fatalf("the RoomList with ops at %d, the NotJoined without it at %d", row, dropped)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("same user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			n := reconnectAs(h, c, "u1")
			resumeGeneral(t, n)
			for _, e := range njTake(h) {
				if len(e.Rooms) != 2 || e.Err != nil || e.Waiting {
					t.Fatalf("event %+v", e)
				}
			}
			h.s.AskNotJoined()
			synctest.Wait()
			n.Take("room_list", "")
			got := njTake(h)
			if len(got) != 1 || !got[0].Waiting || !slices.Equal(njIDs(got[0]), []string{"ops", "lab"}) {
				t.Fatalf("events %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("another user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			reconnectAs(h, c, "u2")
			var last *NotJoined
			for _, e := range njTake(h) {
				last = &e
			}
			if last == nil || len(last.Rooms) != 0 || last.More != 0 || last.Err != nil {
				t.Fatalf("last event %+v", last)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("lost while it waits", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			h.s.AskNotJoined()
			synctest.Wait()
			c.Take("room_list", "")
			njTake(h)
			c.Close()
			got := njTake(h)
			if len(got) != 1 || got[0].Waiting || got[0].Err != nil || got[0].NoAnswer || got[0].Bad || len(got[0].Rooms) != 2 {
				t.Fatalf("events %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("server without rooms", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := asked(t)
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
			got := njTake(h)
			if len(got) != 1 || len(got[0].Rooms) != 0 || got[0].Err != nil {
				t.Fatalf("events %+v", got)
			}
			h.cancel()
			h.runEnded()
		})
	})
}

// B5: the sidebar's hooks: a sign-out empties the snapshot, a lost
// connection only ends its wait, and another account empties it.
func TestNotJoinedSidebarHooks(t *testing.T) {
	filled := func() *sidebar {
		sb := &sidebar{}
		sb.nj.rooms = []NotJoinedRoom{{ID: "a"}}
		sb.nj.waiting = true
		sb.nj.err = &proto.Error{Message: "x"}
		return sb
	}
	collect := func(sb *sidebar) []NotJoined {
		var out []NotJoined
		sb.send(func(e Event) {
			if n, ok := e.(NotJoined); ok {
				out = append(out, n)
			}
		})
		return out
	}
	sb := filled()
	sb.state(Backoff)
	if got := collect(sb); len(got) != 1 || got[0].Waiting || len(got[0].Rooms) != 1 || got[0].Err == nil {
		t.Errorf("backoff: %+v", got)
	}
	sb = filled()
	sb.state(SignedOut)
	if got := collect(sb); len(got) != 1 || got[0].Waiting || len(got[0].Rooms) != 0 || got[0].Err != nil {
		t.Errorf("signed out: %+v", got)
	}
	sb = filled()
	sb.newAccount()
	if got := collect(sb); len(got) != 1 || len(got[0].Rooms) != 0 || got[0].Waiting {
		t.Errorf("new account: %+v", got)
	}
	if got := collect(sb); len(got) != 0 {
		t.Errorf("sent twice: %+v", got)
	}
}

// C9: the listing result's decoding takes whatever a server sends: no
// panic, at most MaxNotJoined rooms, each with a valid room_id and
// nothing counted twice.
func FuzzNotJoined(f *testing.F) {
	f.Add([]byte(njAnswer))
	f.Add([]byte(`{"not_joined":[{"room_id":"a","members":null,"member_count":-1},{"room_id":"b","members":[1,[2],{"x":3}],"member_count":9223372036854775807}]}`))
	f.Add([]byte(`{"not_joined":[{"room_id":"\u001b[31m","title":"\u202e"},{"room_id":"a\u0000b"}]}`))
	f.Add([]byte(`{"not_joined":{"room_id":"a"}}`))
	f.Add([]byte(`{"not_joined":null,"users":5}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(bigAnswer(MaxNotJoined+2, 1)))
	f.Fuzz(func(t *testing.T, res []byte) {
		var nj notJoined
		rooms, more, ok := nj.parse(res)
		if !ok {
			if rooms != nil || more != 0 {
				t.Fatalf("not ok, but %d rooms and %d more", len(rooms), more)
			}
			return
		}
		if len(rooms) > MaxNotJoined || more < 0 || nj.decoded != len(rooms) || (more > 0 && len(rooms) != MaxNotJoined) {
			t.Fatalf("%d rooms, %d more, %d decoded", len(rooms), more, nj.decoded)
		}
		seen := map[string]bool{}
		for _, r := range rooms {
			if !proto.ValidOpaqueID(r.ID) || seen[r.ID] || r.Members < -1 {
				t.Fatalf("room %+v", r)
			}
			seen[r.ID] = true
		}
	})
}

// N35 for the rooms not joined (slice M3.1d1, B4): the member count is
// the length of members, or member_count when larger (the size of a
// truncated list); a room without members has none, whatever its
// member_count.
func TestN35_NotJoinedCount(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`{"members":[{"user_id":"a"},{"user_id":"b"}],"member_count":5}`, 5},
		{`{"members":[{"user_id":"a"},{"user_id":"b"},{"user_id":"c"}],"member_count":1}`, 3},
		{`{"members":[{"user_id":"a"}]}`, 1},
		{`{"member_count":7}`, -1},
		{`{"members":null,"member_count":7}`, -1},
	} {
		if got := notJoinedRoom("x", jsontext.Value(tc.raw)).Members; got != tc.want {
			t.Errorf("%s: %d, want %d", tc.raw, got, tc.want)
		}
	}
}
