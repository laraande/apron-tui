package client

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The messages the UI draws quotes of (slice M3.10m, docs/briefs/M3.10m.md).

// quoteMsg is a message of room, its log_id of its own, with extra members.
func quoteMsg(room string, id, log int, text, extra string) string {
	return fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"%s","from":{"user_id":"bob","name":"Bob"},"body":{"text":"%s"}%s}`,
		id, log, room, text, extra)
}

// quotesNow waits out the coalescing and gives the Quotes told since the
// last look.
func quotesNow(h *harness) []Quotes {
	synctest.Wait()
	time.Sleep(2 * ViewEvery)
	return eventsOf[Quotes](collect(h))
}

// heldIn is the named messages of q as `room/id:text`, in order.
func heldIn(q Quotes) []string {
	out := []string{}
	for _, m := range q.Messages {
		var p proto.Message
		_ = proto.Unmarshal(m.Msg.Raw, &p)
		text := ""
		if p.Body != nil {
			text, _ = p.Body.Text.Get()
		}
		out = append(out, fmt.Sprintf("%s/%d:%s", m.Msg.RoomID, m.Msg.ID, text))
	}
	return out
}

// wantQuotes fails unless one Quotes was told, holding want; with no want,
// nothing may be told.
func wantQuotes(t *testing.T, h *harness, want ...string) {
	t.Helper()
	got := quotesNow(h)
	switch {
	case len(want) == 0:
		if len(got) != 0 {
			t.Fatalf("told %d: %v", len(got), heldIn(got[0]))
		}
	case want[0] == "none":
		if len(got) != 1 || len(got[0].Messages) != 0 {
			t.Fatalf("want one telling of nothing, got %d", len(got))
		}
	default:
		if len(got) != 1 || !slices.Equal(heldIn(got[0]), want) {
			var h []string
			for _, q := range got {
				h = append(h, strings.Join(heldIn(q), ","))
			}
			t.Fatalf("told %q, want %q", h, want)
		}
	}
}

func ref(room string, id int) QuoteRef { return QuoteRef{Room: room, ID: store.LogID(id)} }

// C12 (B13, B14): what is held of the named messages is told with no request
// sent, an edit, a delete and a move once each; the same names again and an
// unrelated message tell nothing.
func TestQuotesTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		c.Notify("message", quoteMsg("other", 201, 201, "two", ""))
		c.Notify("message", quoteMsg("general", 202, 202, "three", ""))
		collect(h)
		names := []QuoteRef{ref("general", 200), ref("other", 201), ref("general", 999), ref("other", 202)}
		h.s.NameQuotes(names)
		// 999 is not held, and 202 is in another room than it is named in.
		wantQuotes(t, h, "general/200:one", "other/201:two")
		h.s.NameQuotes(slices.Clone(names))
		wantQuotes(t, h)
		c.Notify("message", quoteMsg("general", 203, 203, "unrelated", ""))
		wantQuotes(t, h)
		c.Notify("message", quoteMsg("general", 200, 204, "one!", ""))
		wantQuotes(t, h, "general/200:one!", "other/201:two")
		c.Notify("message", quoteMsg("general", 200, 204, "one!", ""))
		wantQuotes(t, h)
		c.Notify("message", quoteMsg("general", 200, 205, "", `,"deleted":true`))
		wantQuotes(t, h, "other/201:two")
		c.Notify("message", quoteMsg("general", 201, 206, "two", `,"prev_room_id":"other"`))
		wantQuotes(t, h, "none")
		// A message named, dropped and named again is told again.
		h.s.NameQuotes([]QuoteRef{ref("general", 202)})
		wantQuotes(t, h, "general/202:three")
		h.s.NameQuotes(nil)
		h.s.NameQuotes([]QuoteRef{ref("general", 202)})
		wantQuotes(t, h, "general/202:three")
		for _, f := range []string{"history", "room_list"} {
			if x, ok := c.TryTake(f, ""); ok {
				t.Errorf("naming sent %s", x.Raw)
			}
		}
	})
}

// C12: between connections what is held is told, and over the next one too.
func TestQuotesBetweenConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		collect(h)
		c.Close()
		h.waitState(Backoff)
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		wantQuotes(t, h, "general/200:one")
		c2 := h.srv.Accept()
		h.s.NameQuotes([]QuoteRef{ref("general", 200), ref("general", 201)})
		signInUser(t, c2, guestServer, "u1", generalList)
		h.waitState(Live)
		recoverFirst(t, c2)
		c2.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		c2.Notify("message", quoteMsg("general", 201, 201, "two", ""))
		got := quotesNow(h)
		if len(got) == 0 || !slices.Equal(heldIn(got[len(got)-1]), []string{"general/200:one", "general/201:two"}) {
			var told []string
			for _, q := range got {
				told = append(told, strings.Join(heldIn(q), ","))
			}
			t.Fatalf("told %q", told)
		}
	})
}

// C12: a message named while the session dials is told once the dial ends,
// before the server says anything new of it.
func TestQuotesNamedDuringADial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		dialing, gate, held := make(chan struct{}), make(chan struct{}), false
		h := start(t, srv, func(c *Config) {
			c.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if held {
					close(dialing)
					<-gate
				}
				return srv.Dial(ctx, network, addr)
			}
		})
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		collect(h)
		held = true
		c.Close()
		<-dialing
		held = false // the next dial of this address goes through
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		wantQuotes(t, h)
		close(gate)
		srv.Accept().SendServer(guestServer)
		wantQuotes(t, h, "general/200:one")
	})
}

// B14: a message dropped from memory is told once.
func TestQuotesDroppedFromMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Limits = store.Limits{RoomMessages: 3, RoomMessagesKeep: 2} })
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		c.Notify("message", quoteMsg("other", 200, 200, "one", ""))
		h.s.NameQuotes([]QuoteRef{ref("other", 200)})
		wantQuotes(t, h, "other/200:one")
		for i := 201; i < 206; i++ {
			c.Notify("message", quoteMsg("other", i, i, "more", ""))
		}
		wantQuotes(t, h, "none")
	})
}

// C13 (B17), N84: another account on the same connection: nothing is told until
// its rooms are listed, then what is still held; a connection lost before
// the list, and a refused list.
func TestN84_QuotesWaitForTheListing(t *testing.T) {
	switchTo := func(t *testing.T) (*harness, *fakeserver.Conn, string) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		c.Notify("message", quoteMsg("secret", 300, 300, "hidden", ""))
		collect(h)
		h.s.NameQuotes([]QuoteRef{ref("general", 200), ref("secret", 300)})
		wantQuotes(t, h, "general/200:one", "secret/300:hidden")
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		// The UI drops its quotes and names them anew.
		h.s.NameQuotes(nil)
		h.s.NameQuotes([]QuoteRef{ref("general", 200), ref("secret", 300)})
		c.Notify("message", quoteMsg("general", 200, 201, "one!", ""))
		wantQuotes(t, h)
		return h, c, rl.ID
	}
	inBubble(t, "listed", func(t *testing.T) {
		h, c, id := switchTo(t)
		c.Reply(id, generalList)
		// The account change dropped what was held: general recovers, and
		// what arrives again is told.
		recoverFirst(t, c)
		c.Notify("message", quoteMsg("general", 200, 202, "one?", ""))
		wantQuotes(t, h, "general/200:one?")
	})
	inBubble(t, "lost before the list", func(t *testing.T) {
		h, c, _ := switchTo(t)
		c.Close()
		h.waitState(Backoff)
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		wantQuotes(t, h)
	})
	inBubble(t, "the list refused", func(t *testing.T) {
		h, c, id := switchTo(t)
		c.ReplyError(id, proto.CodeUnsupported, "no list")
		// The rooms held were the previous account's and go with them.
		wantQuotes(t, h)
		// The wait is over: what is held from here on is told, and followed.
		c.Notify("message", quoteMsg("general", 200, 203, "again", ""))
		wantQuotes(t, h, "general/200:again")
		c.Notify("message", quoteMsg("general", 200, 204, "again!", ""))
		wantQuotes(t, h, "general/200:again!")
	})
	// A new sign-in as another account, over a new connection.
	inBubble(t, "a new sign-in", func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		collect(h)
		names := []QuoteRef{ref("general", 200)}
		h.s.NameQuotes(names)
		wantQuotes(t, h, "general/200:one")
		c.Close()
		c2 := h.srv.Accept()
		c2.SendServer(guestServer)
		c2.Reply(c2.Expect("auth").ID, `{"you":{"user_id":"other"}}`)
		rl := c2.Expect("room_list")
		h.s.NameQuotes(nil)
		h.s.NameQuotes(names)
		wantQuotes(t, h)
		c2.Reply(rl.ID, generalList)
		recoverFirst(t, c2)
		c2.Notify("message", quoteMsg("general", 200, 202, "mine", ""))
		wantQuotes(t, h, "general/200:mine")
	})
}

// C13, N84: a server without rooms tells what is held to the other account, as its
// pane keeps its rows.
func TestN84_QuotesWithoutRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"u1"}}`)
		h.waitState(Live)
		c.Notify("message", quoteMsg("", 200, 200, "one", ""))
		h.s.NameQuotes([]QuoteRef{ref("", 200)})
		wantQuotes(t, h, "/200:one")
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		synctest.Wait()
		h.s.NameQuotes(nil)
		h.s.NameQuotes([]QuoteRef{ref("", 200)})
		wantQuotes(t, h, "/200:one")
	})
}

// B12, N87: the kept name of the author, and the newest user_id of their
// account.
func TestN87_QuotedAuthorNewestID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		if got := quotesNow(h); len(got) != 1 || got[0].Messages[0].Newest != "" {
			t.Fatalf("told %+v", got)
		}
		c.Notify("user", `{"new":{"user_id":"bob2","name":"Robert"},"old":{"user_id":"bob"}}`)
		got := quotesNow(h)
		if len(got) != 1 {
			t.Fatalf("a rename: told %d", len(got))
		}
		if m := got[0].Messages[0]; !m.Named || m.Name != "Robert" || m.Newest != "bob2" {
			t.Errorf("author %q %v newest %q", m.Name, m.Named, m.Newest)
		}
	})
}

// B12, N168: an author kept without a name field has no kept name, so the
// recorded one shows; a cleared name is a kept one.
func TestN168_QuotedAuthorAbsentName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		c.Notify("room_update", `{"users":[{"user_id":"bob","name":"Bobby"}]}`)
		collect(h)
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		if got := quotesNow(h); len(got) != 1 || got[0].Messages[0].Name != "Bobby" {
			t.Fatalf("told %+v", got)
		}
		for _, tc := range []struct {
			user  string
			named bool
		}{{`{"user_id":"bob"}`, false}, {`{"user_id":"bob","name":""}`, true}} {
			c.Notify("room_update", `{"users":[`+tc.user+`]}`)
			got := quotesNow(h)
			if len(got) != 1 {
				t.Fatalf("%s: told %d", tc.user, len(got))
			}
			if m := got[0].Messages[0]; m.Named != tc.named || m.Name != "" {
				t.Errorf("%s: named %v %q, want %v", tc.user, m.Named, m.Name, tc.named)
			}
		}
	})
}

// C14 (B13): naming a message keeps nothing in memory and views no room.
// Two rooms not in view are trimmed by who was viewed last, then by
// room_id: general goes first, though its messages are the ones named.
func TestQuotesEvictionOrder(t *testing.T) {
	long := strings.Repeat("x", 500)
	for _, name := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, func(c *Config) { c.Limits = store.Limits{RecordBytes: 80_000, EvictKeep: 2} })
			c := srv.Accept()
			namedLive(h, c, "u1", "Ada")
			for i := range 20 {
				c.Notify("message", quoteMsg("general", 200+2*i, 200+2*i, long, ""))
				c.Notify("message", quoteMsg("other", 201+2*i, 201+2*i, long, ""))
			}
			collect(h)
			if name {
				h.s.NameQuotes([]QuoteRef{ref("general", 200), ref("general", 202)})
				wantQuotes(t, h, "general/200:"+long, "general/202:"+long)
			}
			held := func() (general, other bool) {
				onLoop(h, func(l *loop) {
					general, other = l.store.HasRow("general", 200), l.store.HasRow("other", 201)
				})
				return general, other
			}
			// One long message at a time, until one room is trimmed.
			for i := 300; i < 400; i++ {
				if g, o := held(); !g || !o {
					break
				}
				c.Notify("message", quoteMsg("other", i, i, long, ""))
				synctest.Wait()
			}
			if g, o := held(); g || !o {
				t.Errorf("named %v: general keeps its old end: %v, other: %v; want general trimmed first", name, g, o)
			}
		})
	}
}

// C14 (B13, B14): one look reads as many messages as are named, however many
// are held; looks come at most every ViewEvery.
func TestQuotesWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		for i := 200; i < 700; i++ {
			c.Notify("message", quoteMsg("general", i, i, "x", ""))
		}
		collect(h)
		var before quotesSent
		onLoop(h, func(l *loop) { before = l.st.quotes })
		h.s.NameQuotes([]QuoteRef{ref("general", 200), ref("general", 201)})
		quotesNow(h)
		onLoop(h, func(l *loop) {
			looks, reads := l.st.quotes.looks-before.looks, l.st.quotes.reads-before.reads
			if reads != 2*looks || looks > 2 {
				t.Errorf("%d looks, %d reads", looks, reads)
			}
			before = l.st.quotes
		})
		// A burst of messages in less than ViewEvery: one more look.
		for i := 700; i < 800; i++ {
			c.Notify("message", quoteMsg("general", i, i, "x", ""))
		}
		quotesNow(h)
		onLoop(h, func(l *loop) {
			if n := l.st.quotes.looks - before.looks; n > 3 {
				t.Errorf("%d looks for a burst", n)
			}
		})
	})
}

func TestQuotesNoView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.NoView = true })
		c := srv.Accept()
		namedLive(h, c, "u1", "Ada")
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		wantQuotes(t, h)
	})
}

// B14: a change that still waits out ViewEvery when the connection drops is
// told between connections, with nothing else to wake the session.
func TestQuotesWaitingAtADrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		c.Notify("message", quoteMsg("general", 200, 200, "one", ""))
		collect(h)
		h.s.NameQuotes([]QuoteRef{ref("general", 200)})
		wantQuotes(t, h, "general/200:one")
		// The first edit is told at once, the second waits.
		c.Notify("message", quoteMsg("general", 200, 201, "two", ""))
		c.Notify("message", quoteMsg("general", 200, 202, "three", ""))
		synctest.Wait()
		if got := eventsOf[Quotes](collect(h)); len(got) != 1 || !slices.Equal(heldIn(got[0]), []string{"general/200:two"}) {
			t.Fatalf("told %d before the drop, want the first edit alone", len(got))
		}
		c.Close()
		h.waitState(Backoff)
		wantQuotes(t, h, "general/200:three")
	})
}

// B14: between connections too the named messages are looked at at most
// every ViewEvery, however often the names change, and the last names are
// looked at.
func TestQuotesWorkBetweenConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		for i := 200; i < 240; i++ {
			c.Notify("message", quoteMsg("general", i, i, "x", ""))
		}
		collect(h)
		c.Close()
		h.waitState(Backoff)
		time.Sleep(2 * ViewEvery)
		looks := func() (n int) {
			synctest.Wait()
			onIdle(h, func(st *sessionState) { n = st.quotes.looks })
			return n
		}
		before := looks()
		for i := 200; i < 240; i++ {
			h.s.NameQuotes([]QuoteRef{ref("general", i)})
			synctest.Wait()
		}
		if n := looks() - before; n > 1 {
			t.Errorf("%d looks in no time", n)
		}
		time.Sleep(ViewEvery)
		if n := looks() - before; n > 2 {
			t.Errorf("%d looks within ViewEvery", n)
		}
		got := eventsOf[Quotes](collect(h))
		if len(got) == 0 || !slices.Equal(heldIn(got[len(got)-1]), []string{"general/239:x"}) {
			t.Fatalf("told %d, the last names not among them", len(got))
		}
	})
}

// onIdle runs fn between connections, where commands get no loop.
func onIdle(h *harness, fn func(*sessionState)) {
	done := make(chan struct{})
	h.s.cmds <- func(*loop) { fn(h.s.st); close(done) }
	<-done
}
