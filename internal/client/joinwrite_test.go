package client

import (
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

// A post or a reaction that joins first (slice M3.10k1,
// docs/briefs/M3.10k1.md). general and other are joined; lab is not.

func startJoin(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	return startReact(t)
}

func joinPost(t *testing.T, h *harness, text string) uint64 {
	t.Helper()
	k, err := h.s.Send(Post{RoomID: "lab", Text: text, Join: true})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func joinReact(t *testing.T, h *harness, adds, removes []string) uint64 {
	t.Helper()
	k, err := h.s.ReactJoining(110, "lab", adds, removes)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func takeJoin(t *testing.T, c *fakeserver.Conn) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake("room_join", `{"room_id":"lab"}`)
	if !ok {
		t.Fatal("no room_join")
	}
	return f
}

func noJoin(t *testing.T, c *fakeserver.Conn, where string) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake("room_join", ""); ok {
		t.Fatalf("%s: joined %s", where, f.Raw)
	}
}

// labRecord is the room_update that brings lab as joined.
func labRecord(c *fakeserver.Conn) {
	c.Notify("room_update", `{"joined":[{"room_id":"lab","title":"Lab","log_id":"1","latest_log_id":"1","history_log_id":"1"}]}`)
}

// labRecovers answers the history that lab's tracking asks, if any.
func labRecovers(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	synctest.Wait()
	for {
		hr, ok := c.TryTake("history", "")
		if !ok {
			return
		}
		c.Reply(hr.ID, `{"more":false,"latest_log_id":"1","history_log_id":"1"}`)
		synctest.Wait()
	}
}

func joinFail(c *fakeserver.Conn, id string) {
	c.ReplyError(id, proto.CodeDenied, "nope")
}

func (h *harness) isGone(key uint64) bool {
	return !slices.ContainsFunc(h.outbox(), func(e OutboxEntry) bool { return e.Key == key })
}

// unanswered lets StalledAfter pass with the server heard meanwhile.
func unanswered(c *fakeserver.Conn) {
	synctest.Wait()
	time.Sleep(StalledAfter - time.Second)
	c.Notify("message", m("105", "105", "general"))
	time.Sleep(2 * time.Second)
}

// labList is generalList with lab joined.
var labList = strings.Replace(generalList, `]}`, `,{"room_id":"lab","title":"Lab","log_id":"1","latest_log_id":"1","history_log_id":"1"}]}`, 1)

// asBob drops c and signs bob in on the next connection.
func asBob(h *harness, c *fakeserver.Conn) *fakeserver.Conn {
	h.t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := h.srv.Accept()
	signInUser(h.t, n, reactServer, "bob", generalList)
	h.waitState(Live)
	return n
}

// otherUsers checks that keys failed as the previous user's.
func otherUsers(t *testing.T, h *harness, keys ...uint64) {
	t.Helper()
	synctest.Wait()
	for _, k := range keys {
		if e := h.failedEntry(k); e.State != Failed || e.Failure.Cause != OtherUser {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
	}
}

// recovering has a post of lab wait for the recovery its record began.
func recovering(t *testing.T, h *harness, c *fakeserver.Conn) uint64 {
	t.Helper()
	k := joinPost(t, h, "one")
	j := takeJoin(t, c)
	labRecord(c)
	c.Reply(j.ID, `{}`)
	noPost(t, c, "before the recovery")
	return k
}

// confirmedBehind has lab's join confirmed with no row, the post sent
// written, and the post k queued behind it.
func confirmedBehind(t *testing.T, h *harness, c *fakeserver.Conn) (k, sent uint64) {
	t.Helper()
	sent = joinPost(t, h, "one")
	k = joinPost(t, h, "two")
	c.Reply(takeJoin(t, c).ID, `{}`)
	takePost(t, c, "one")
	return k, sent
}

// labRecordAt is labRecord of a room whose newest record is 112.
func labRecordAt(c *fakeserver.Conn) {
	c.Notify("room_update", `{"joined":[{"room_id":"lab","title":"Lab","log_id":"1","latest_log_id":"112","history_log_id":"1"}]}`)
}

// labRecoversSet answers lab's recovery with message 110 and my set on it,
// y, which another client of mine set.
func labRecoversSet(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	synctest.Wait()
	hr, ok := c.TryTake("history", `{"room_id":"lab"}`)
	if !ok {
		t.Fatal("no recovery of lab")
	}
	c.Reply(hr.ID, `{"messages":[`+m("110", "110", "lab")+`],"reactions":[`+
		reacRecOn("112", "110", "lab", "guest_1", "y")+`],"first_log_id":"110","last_log_id":"112","more":false,"latest_log_id":"112","history_log_id":"1"}`)
}

// reactConfirmed has a reaction to message 110 of lab wait for the room's
// row, its join just confirmed.
func reactConfirmed(t *testing.T, h *harness, c *fakeserver.Conn) uint64 {
	t.Helper()
	c.Notify("message", m("110", "110", "lab"))
	synctest.Wait()
	k := joinReact(t, h, []string{"x"}, nil)
	c.Reply(takeJoin(t, c).ID, `{}`)
	noReact(t, c, "before the room has its row")
	return k
}

// reactSends takes the reaction and checks the set it sends.
func reactSends(t *testing.T, c *fakeserver.Conn, set string) fakeserver.Frame {
	t.Helper()
	f := takeReact(t, c)
	if want := `{"message_id":"110","emojis":[` + set + `]}`; string(f.Params) != want {
		t.Errorf("params %s, want %s", f.Params, want)
	}
	return f
}

// C1 (B1): a post, a reply and a // line send room_join first and the
// message only once it is answered.
func TestPostJoinsFirst(t *testing.T) {
	for name, p := range map[string]Post{
		"post":  {Text: "hi"},
		"reply": {Text: "hi", ReplyTo: "102"},
		"slash": {Text: "/x"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				p.RoomID, p.Join = "lab", true
				k, err := h.s.Send(p)
				if err != nil {
					t.Fatal(err)
				}
				j := takeJoin(t, c)
				noPost(t, c, "before the answer")
				if e := h.entryOf(k); !e.Joins || !e.Joining || e.State != Queued {
					t.Fatalf("entry %+v", e)
				}
				c.Reply(j.ID, `{}`)
				f := takePost(t, c, p.Text)
				want := `{"room_id":"lab","body":{"text":"` + p.Text + `","format":"plain"}}`
				if p.ReplyTo != "" {
					want = `{"room_id":"lab","body":{"text":"hi","format":"plain"},"reply_to":{"message_id":"102"}}`
				}
				if string(f.Params) != want {
					t.Errorf("params %s", f.Params)
				}
				if e := h.entryOf(k); e.Joining {
					t.Errorf("still joining: %+v", e)
				}
				if len(h.memberships) != 1 || !h.memberships[0].Join || h.memberships[0].Room != "lab" {
					t.Errorf("memberships %+v", h.memberships)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C2 (B2): a reaction, added or removed, joins first.
func TestReactionJoinsFirst(t *testing.T) {
	for name, in := range map[string]struct{ adds, removes []string }{
		"add":    {adds: []string{"x"}},
		"remove": {removes: []string{"x"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				if in.removes == nil {
					c.Notify("message", m("110", "110", "lab"))
				} else {
					// My set comes with the history of the room read.
					h.s.Watch("lab")
					h.s.ReadRoom("lab")
					hr := c.Take("history", `{"room_id":"lab"}`)
					c.Reply(hr.ID, `{"messages":[`+m("110", "110", "lab")+`],"reactions":[`+
						reacRecOn("112", "110", "lab", "guest_1", "x")+`],"first_log_id":"110","last_log_id":"112","more":false,"latest_log_id":"112","history_log_id":"1"}`)
				}
				synctest.Wait()
				joinReact(t, h, in.adds, in.removes)
				j := takeJoin(t, c)
				noReact(t, c, "before the answer")
				c.Reply(j.ID, `{}`)
				time.Sleep(RowAfter) // no record comes (B5)
				takeReact(t, c)
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C3 (B3): the writes made before the answer share one join and go in
// order; a /join that waits counts; a room joined another way sends none.
func TestOneJoinForAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		c.Notify("message", m("110", "110", "lab"))
		synctest.Wait()
		joinPost(t, h, "one")
		joinPost(t, h, "two")
		joinReact(t, h, []string{"x"}, nil)
		j := takeJoin(t, c)
		noJoin(t, c, "a second")
		c.Reply(j.ID, `{}`)
		f := takePost(t, c, "one")
		c.Reply(f.ID, `{}`)
		f = takePost(t, c, "two")
		c.Reply(f.ID, `{}`)
		labRecord(c)
		labRecovers(t, c)
		takeReact(t, c)
		noJoin(t, c, "after")
		h.cancel()
		h.runEnded()
	})
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		if _, err := h.s.JoinRoom("lab"); err != nil {
			t.Fatal(err)
		}
		joinPost(t, h, "hi")
		j := takeJoin(t, c)
		noJoin(t, c, "beside /join")
		noPost(t, c, "beside /join")
		c.Reply(j.ID, `{}`)
		takePost(t, c, "hi")
		noJoin(t, c, "after /join")
		h.cancel()
		h.runEnded()
	})
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		labRecord(c)
		labRecovers(t, c)
		joinPost(t, h, "hi")
		takePost(t, c, "hi")
		noJoin(t, c, "joined elsewhere")
		h.cancel()
		h.runEnded()
	})
}

// C4 (B3, B7, B10, B13, B14): the states of a joining write against what
// comes.
func TestJoiningWriteStates(t *testing.T) {
	type env struct {
		t *testing.T
		h *harness
		c *fakeserver.Conn
	}
	// failed checks the post k failed as a refused join, not sent.
	failed := func(e env, k uint64, noReply bool) {
		got := e.h.entryOf(k)
		if got.State != Failed || got.Failure.Cause != JoinRefused || (got.Failure.Err == nil) != noReply {
			e.t.Errorf("entry %+v %+v", got, got.Failure)
		}
		noPost(e.t, e.c, "after a failed join")
	}
	tests := map[string]func(e env){
		"queued behind, the room joined": func(e env) {
			joinPost(e.t, e.h, "one")
			joinPost(e.t, e.h, "two")
			j := takeJoin(e.t, e.c)
			e.c.Reply(j.ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			takePost(e.t, e.c, "two")
			noJoin(e.t, e.c, "the second")
		},
		"queued behind a post that fails": func(e env) {
			k := joinPost(e.t, e.h, "one")
			k2 := joinPost(e.t, e.h, "two")
			joinFail(e.c, takeJoin(e.t, e.c).ID)
			failed(e, k, false)
			if got := e.h.entryOf(k2); got.State != Queued || !got.Held {
				e.t.Errorf("behind: %+v", got)
			}
			noJoin(e.t, e.c, "behind a failed one")
			// Discarded: the next has its turn and joins itself.
			e.h.s.DiscardSend(k)
			j := takeJoin(e.t, e.c)
			e.c.Reply(j.ID, `{}`)
			takePost(e.t, e.c, "two")
		},
		"sent, refused": func(e env) {
			k := joinPost(e.t, e.h, "one")
			joinFail(e.c, takeJoin(e.t, e.c).ID)
			failed(e, k, false)
			if f := e.h.joinsFailed; len(f) != 1 || !f[0].Post || f[0].Reactions != 0 || f[0].Room != "lab" {
				e.t.Errorf("joins failed %+v", f)
			}
			e.h.s.RetrySend(k)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			takePost(e.t, e.c, "one")
		},
		"sent, no answer": func(e env) {
			k := joinPost(e.t, e.h, "one")
			takeJoin(e.t, e.c)
			time.Sleep(StalledAfter - time.Second)
			if got := e.h.entryOf(k); got.State != Queued {
				e.t.Fatalf("before 30 s: %+v", got)
			}
			e.c.Notify("message", m("105", "105", "general"))
			time.Sleep(2 * time.Second)
			failed(e, k, true)
		},
		"connection lost": func(e env) {
			k := joinPost(e.t, e.h, "one")
			takeJoin(e.t, e.c)
			e.c = reconnectReact(e.h, e.c, generalList)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			takePost(e.t, e.c, "one")
			_ = k
		},
		"x while queued": func(e env) {
			k := joinPost(e.t, e.h, "one")
			takeJoin(e.t, e.c)
			e.h.s.DiscardSend(k)
			if !e.h.isGone(k) {
				e.t.Error("still there")
			}
		},
		"x while sent, then a refusal says nothing": func(e env) {
			k := joinPost(e.t, e.h, "one")
			j := takeJoin(e.t, e.c)
			e.h.s.DiscardSend(k)
			joinFail(e.c, j.ID)
			synctest.Wait()
			e.h.outbox()
			if len(e.h.joinsFailed) != 0 {
				e.t.Errorf("said %+v", e.h.joinsFailed)
			}
		},
		"x while sent, the answer is the next one's": func(e env) {
			k := joinPost(e.t, e.h, "one")
			k2 := joinPost(e.t, e.h, "two")
			j := takeJoin(e.t, e.c)
			e.h.s.DiscardSend(k)
			noJoin(e.t, e.c, "a second")
			joinFail(e.c, j.ID)
			failed(e, k2, false)
		},
		"the server's wait": func(e env) {
			k := joinPost(e.t, e.h, "one")
			j := takeJoin(e.t, e.c)
			waitReply(e.c, j.ID, 12)
			if got := e.h.entryOf(k); got.State != Queued || got.RetryAt.IsZero() || got.Joining {
				e.t.Fatalf("waiting: %+v", got)
			}
			time.Sleep(11 * time.Second)
			noJoin(e.t, e.c, "inside the wait")
			time.Sleep(2 * time.Second)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			takePost(e.t, e.c, "one")
		},
		"the third retry_after fails": func(e env) {
			k := joinPost(e.t, e.h, "one")
			for range MaxRetryAfters {
				waitReply(e.c, takeJoin(e.t, e.c).ID, 2)
				synctest.Wait()
				time.Sleep(3 * time.Second)
			}
			failed(e, k, false)
			noJoin(e.t, e.c, "after the third")
		},
		"x in the wait, the next waits it out": func(e env) {
			k := joinPost(e.t, e.h, "one")
			j := takeJoin(e.t, e.c)
			waitReply(e.c, j.ID, 12)
			synctest.Wait()
			e.h.s.DiscardSend(k)
			k2 := joinPost(e.t, e.h, "two")
			noJoin(e.t, e.c, "inside the wait")
			if got := e.h.entryOf(k2); got.RetryAt.IsZero() {
				e.t.Errorf("no wait: %+v", got)
			}
		},
		"lost in the wait": func(e env) {
			joinPost(e.t, e.h, "one")
			waitReply(e.c, takeJoin(e.t, e.c).ID, 30)
			synctest.Wait()
			e.c = reconnectReact(e.h, e.c, generalList)
			noJoin(e.t, e.c, "inside the wait")
			time.Sleep(31 * time.Second)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			takePost(e.t, e.c, "one")
		},
		"joined, a recovery runs": func(e env) {
			joinPost(e.t, e.h, "one")
			j := takeJoin(e.t, e.c)
			labRecord(e.c)
			e.c.Reply(j.ID, `{}`)
			synctest.Wait()
			noPost(e.t, e.c, "before the recovery")
			labRecovers(e.t, e.c)
			takePost(e.t, e.c, "one")
		},
		"confirmed, no row": func(e env) {
			joinPost(e.t, e.h, "one")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			joinPost(e.t, e.h, "two")
			takePost(e.t, e.c, "two")
			noJoin(e.t, e.c, "a second")
		},
		"confirmed, no row, a reaction: 30 s": func(e env) {
			reactConfirmed(e.t, e.h, e.c)
			time.Sleep(RowAfter - time.Second)
			noReact(e.t, e.c, "before 30 s")
			time.Sleep(time.Second) // with no traffic
			reactSends(e.t, e.c, `"x"`)
			noJoin(e.t, e.c, "a second")
		},
		"confirmed, no row, a reaction: picked later": func(e env) {
			e.c.Notify("message", m("110", "110", "lab"))
			joinPost(e.t, e.h, "one")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			time.Sleep(RowAfter - 5*time.Second)
			joinReact(e.t, e.h, []string{"x"}, nil)
			time.Sleep(4 * time.Second)
			noReact(e.t, e.c, "before 30 s from the answer")
			time.Sleep(time.Second)
			e.c.Reply(takeReact(e.t, e.c).ID, `{}`)
			joinReact(e.t, e.h, []string{"y"}, nil)
			takeReact(e.t, e.c) // the 30 s are over
			noJoin(e.t, e.c, "a second")
		},
		"confirmed, no row, a reaction: x, a post behind": func(e env) {
			k := reactConfirmed(e.t, e.h, e.c)
			joinPost(e.t, e.h, "one")
			noPost(e.t, e.c, "behind a reaction that waits")
			e.h.s.DiscardSend(k)
			takePost(e.t, e.c, "one")
			time.Sleep(RowAfter)
			noReact(e.t, e.c, "discarded")
		},
		"confirmed, no row, a reaction: lost, the next list has the room": func(e env) {
			reactConfirmed(e.t, e.h, e.c)
			e.c = reconnectReact(e.h, e.c, labList)
			noReact(e.t, e.c, "before the recovery")
			labRecovers(e.t, e.c)
			takeReact(e.t, e.c)
			noJoin(e.t, e.c, "joined")
		},
		"confirmed, no row, a reaction: lost, the next list lacks the room": func(e env) {
			reactConfirmed(e.t, e.h, e.c)
			time.Sleep(RowAfter - 5*time.Second)
			e.c = reconnectReact(e.h, e.c, generalList)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			time.Sleep(RowAfter - time.Second)
			noReact(e.t, e.c, "before 30 s from the new answer")
			time.Sleep(time.Second)
			takeReact(e.t, e.c)
		},
		"confirmed, no row, a reaction: left": func(e env) {
			reactConfirmed(e.t, e.h, e.c)
			e.c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			takeJoin(e.t, e.c)
			noReact(e.t, e.c, "left")
		},
		"confirmed, no row, a reaction: another account": func(e env) {
			k := reactConfirmed(e.t, e.h, e.c)
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, k)
			time.Sleep(RowAfter)
			noReact(e.t, e.c, "as the new account")
			noJoin(e.t, e.c, "for the new account")
		},
		"confirmed by a /join, no row, a reaction": func(e env) {
			e.c.Notify("message", m("110", "110", "lab"))
			if _, err := e.h.s.JoinRoom("lab"); err != nil {
				e.t.Fatal(err)
			}
			joinReact(e.t, e.h, []string{"x"}, nil)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			noReact(e.t, e.c, "before the room has its row")
			time.Sleep(RowAfter)
			takeReact(e.t, e.c)
			noJoin(e.t, e.c, "a second")
		},
		"confirmed, lost, the next list lacks the room": func(e env) {
			joinPost(e.t, e.h, "one")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			e.c = reconnectReact(e.h, e.c, generalList)
			joinPost(e.t, e.h, "two")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			takePost(e.t, e.c, "two")
		},
		"confirmed, then left": func(e env) {
			joinPost(e.t, e.h, "one")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			e.c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			synctest.Wait()
			joinPost(e.t, e.h, "two")
			takeJoin(e.t, e.c)
		},
		"written, lost: sent again with no join": func(e env) {
			joinPost(e.t, e.h, "one")
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			f := takePost(e.t, e.c, "one")
			e.c = reconnectReact(e.h, e.c, generalList)
			if g := takePost(e.t, e.c, "one"); g.ID != f.ID {
				e.t.Errorf("id %s, was %s", g.ID, f.ID)
			}
			noJoin(e.t, e.c, "a written post")
		},
		"failed join, the connection lost": func(e env) {
			k := joinPost(e.t, e.h, "one")
			joinFail(e.c, takeJoin(e.t, e.c).ID)
			synctest.Wait()
			e.c = reconnectReact(e.h, e.c, generalList)
			failed(e, k, false)
			noJoin(e.t, e.c, "a failed post")
		},
		"failed join, the room joined elsewhere": func(e env) {
			k := joinPost(e.t, e.h, "one")
			joinFail(e.c, takeJoin(e.t, e.c).ID)
			synctest.Wait()
			labRecord(e.c)
			labRecovers(e.t, e.c)
			failed(e, k, false)
			e.h.s.RetrySend(k)
			takePost(e.t, e.c, "one")
			noJoin(e.t, e.c, "joined")
		},
		"another account, the join out": func(e env) {
			k := joinPost(e.t, e.h, "one")
			takeJoin(e.t, e.c)
			e.c.Close()
			e.h.outbox()
			n := e.h.srv.Accept()
			signInUser(e.t, n, reactServer, "bob", generalList)
			e.h.waitState(Live)
			got := e.h.entryOf(k)
			if got.State != Failed || got.Failure.Cause != OtherUser {
				e.t.Errorf("entry %+v", got)
			}
			noJoin(e.t, n, "for the new account")
			e.h.s.RetrySend(k)
			n.Reply(takeJoin(e.t, n).ID, `{}`)
			takePost(e.t, n, "one")
			e.c = n
		},
		"queued behind, x": func(e env) {
			joinPost(e.t, e.h, "one")
			k2 := joinPost(e.t, e.h, "two")
			j := takeJoin(e.t, e.c)
			e.h.s.DiscardSend(k2)
			e.c.Reply(j.ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			noPost(e.t, e.c, "the discarded one")
			noJoin(e.t, e.c, "the discarded one")
		},
		"queued behind, the connection lost": func(e env) {
			joinPost(e.t, e.h, "one")
			joinPost(e.t, e.h, "two")
			takeJoin(e.t, e.c)
			e.c = reconnectReact(e.h, e.c, generalList)
			e.c.Reply(takeJoin(e.t, e.c).ID, `{}`)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			takePost(e.t, e.c, "two")
			noJoin(e.t, e.c, "the second")
		},
		"queued behind, no answer": func(e env) {
			k := joinPost(e.t, e.h, "one")
			k2 := joinPost(e.t, e.h, "two")
			takeJoin(e.t, e.c)
			unanswered(e.c)
			failed(e, k, true)
			if got := e.h.entryOf(k2); got.State != Queued || !got.Held {
				e.t.Errorf("behind: %+v", got)
			}
			noJoin(e.t, e.c, "behind a failed one")
		},
		"queued behind, another account": func(e env) {
			k := joinPost(e.t, e.h, "one")
			k2 := joinPost(e.t, e.h, "two")
			takeJoin(e.t, e.c)
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, k, k2)
			noJoin(e.t, e.c, "for the new account")
		},
		"the server's wait, joined another way": func(e env) {
			joinPost(e.t, e.h, "one")
			waitReply(e.c, takeJoin(e.t, e.c).ID, 12)
			synctest.Wait()
			labRecord(e.c)
			labRecovers(e.t, e.c)
			noPost(e.t, e.c, "inside the wait")
			time.Sleep(13 * time.Second)
			takePost(e.t, e.c, "one")
			noJoin(e.t, e.c, "joined")
		},
		"the server's wait, another account": func(e env) {
			k := joinPost(e.t, e.h, "one")
			waitReply(e.c, takeJoin(e.t, e.c).ID, 30)
			synctest.Wait()
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, k)
			// The retry is bob's own join: the old user's wait is not his.
			e.h.s.RetrySend(k)
			takeJoin(e.t, e.c)
		},
		"joined, a recovery runs, the connection lost": func(e env) {
			recovering(e.t, e.h, e.c)
			e.c = reconnectReact(e.h, e.c, labList)
			noPost(e.t, e.c, "before the next recovery")
			labRecovers(e.t, e.c)
			takePost(e.t, e.c, "one")
			noJoin(e.t, e.c, "joined")
		},
		"joined, a recovery runs, another post": func(e env) {
			recovering(e.t, e.h, e.c)
			joinPost(e.t, e.h, "two")
			noPost(e.t, e.c, "before the recovery")
			labRecovers(e.t, e.c)
			e.c.Reply(takePost(e.t, e.c, "one").ID, `{}`)
			takePost(e.t, e.c, "two")
			noJoin(e.t, e.c, "joined")
		},
		"joined, a recovery runs, x": func(e env) {
			k := recovering(e.t, e.h, e.c)
			e.h.s.DiscardSend(k)
			labRecovers(e.t, e.c)
			noPost(e.t, e.c, "discarded")
		},
		"joined, a recovery runs, another account": func(e env) {
			k := recovering(e.t, e.h, e.c)
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, k)
			noJoin(e.t, e.c, "for the new account")
		},
		"confirmed, no row, x": func(e env) {
			k, _ := confirmedBehind(e.t, e.h, e.c)
			e.h.s.DiscardSend(k)
			noPost(e.t, e.c, "discarded")
			noJoin(e.t, e.c, "discarded")
		},
		"confirmed, no row, another account": func(e env) {
			k, _ := confirmedBehind(e.t, e.h, e.c)
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, k)
			noJoin(e.t, e.c, "for the new account")
		},
		"written, x": func(e env) {
			_, sent := confirmedBehind(e.t, e.h, e.c)
			e.h.s.DiscardSend(sent)
			if !e.h.isGone(sent) {
				e.t.Error("still there")
			}
			takePost(e.t, e.c, "two")
			noJoin(e.t, e.c, "after a written one")
		},
		"written, no answer": func(e env) {
			_, sent := confirmedBehind(e.t, e.h, e.c)
			unanswered(e.c)
			synctest.Wait()
			if got := e.h.entryOf(sent); got.State != Sending || !got.Stalled {
				e.t.Errorf("entry %+v", got)
			}
			noJoin(e.t, e.c, "a written one")
		},
		"written, another account": func(e env) {
			_, sent := confirmedBehind(e.t, e.h, e.c)
			e.c = asBob(e.h, e.c)
			otherUsers(e.t, e.h, sent)
			noPost(e.t, e.c, "as the new account")
			noJoin(e.t, e.c, "for the new account")
		},
		"the same account signs in again": func(e env) {
			joinPost(e.t, e.h, "one")
			takeJoin(e.t, e.c)
			e.c = reconnectReact(e.h, e.c, generalList)
			takeJoin(e.t, e.c)
		},
		"a new user_id mid-connection": func(e env) {
			k := joinPost(e.t, e.h, "one")
			j := takeJoin(e.t, e.c)
			e.c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
			rl := e.c.Take("room_list", "")
			e.c.Reply(rl.ID, generalList)
			synctest.Wait()
			e.c.Reply(j.ID, `{}`)
			got := e.h.entryOf(k)
			if got.State != Failed || got.Failure.Cause != OtherUser {
				e.t.Errorf("entry %+v", got)
			}
			noPost(e.t, e.c, "after the change")
			noJoin(e.t, e.c, "for the new one")
		},
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				run(env{t, h, c})
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C5 (B3, B4, B5, B13): the orders of the join's events.
func TestJoinEventOrders(t *testing.T) {
	sendOne := func(t *testing.T, c *fakeserver.Conn) {
		f := takePost(t, c, "one")
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		noPost(t, c, "twice")
	}
	tests := map[string]func(t *testing.T, h *harness, c *fakeserver.Conn){
		"the record, then {}": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			j := takeJoin(t, c)
			labRecord(c)
			labRecovers(t, c)
			c.Reply(j.ID, `{}`)
			sendOne(t, c)
		},
		"{}, then the record": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			c.Reply(takeJoin(t, c).ID, `{}`)
			sendOne(t, c)
			labRecord(c)
			labRecovers(t, c)
			noPost(t, c, "after the record")
		},
		"{}, then the record, a reaction": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			reactConfirmed(t, h, c)
			labRecordAt(c)
			noReact(t, c, "before the recovery")
			labRecoversSet(t, c)
			c.Reply(reactSends(t, c, `"y","x"`).ID, `{}`)
			time.Sleep(RowAfter)
			noReact(t, c, "twice")
			noJoin(t, c, "a second")
		},
		// The recovery still runs 30 s after the join was sent.
		"the record, no answer for 30 s": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			j := takeJoin(t, c)
			time.Sleep(StalledAfter - 5*time.Second)
			if e := h.entryOf(k); !e.Joining {
				t.Errorf("before the record: %+v", e)
			}
			labRecord(c)
			if e := h.entryOf(k); e.Joining {
				t.Errorf("joined, still joining: %+v", e)
			}
			time.Sleep(6 * time.Second)
			if e := h.entryOf(k); e.State != Queued || len(h.joinsFailed) != 0 {
				t.Errorf("entry %+v %+v, said %+v", e, e.Failure, h.joinsFailed)
			}
			labRecovers(t, c)
			sendOne(t, c)
			joinFail(c, j.ID)
			noJoin(t, c, "joined")
			if len(h.joinsFailed) != 0 {
				t.Errorf("said %+v", h.joinsFailed)
			}
		},
		"another client's record, then an error": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			j := takeJoin(t, c)
			labRecord(c)
			synctest.Wait()
			joinFail(c, j.ID)
			labRecovers(t, c)
			sendOne(t, c)
			if len(h.joinsFailed) != 0 {
				t.Errorf("said %+v", h.joinsFailed)
			}
		},
		"no answer, then {}": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			j := takeJoin(t, c)
			time.Sleep(StalledAfter - time.Second)
			c.Notify("message", m("105", "105", "general"))
			time.Sleep(2 * time.Second)
			c.Reply(j.ID, `{}`)
			synctest.Wait()
			if e := h.entryOf(k); e.State != Failed {
				t.Errorf("entry %+v", e)
			}
			noPost(t, c, "without R")
			if len(h.memberships) != 1 {
				t.Errorf("memberships %+v", h.memberships)
			}
			h.s.RetrySend(k)
			sendOne(t, c)
			noJoin(t, c, "joined")
		},
		"no answer, then an error": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			j := takeJoin(t, c)
			time.Sleep(StalledAfter - time.Second)
			c.Notify("message", m("105", "105", "general"))
			time.Sleep(2 * time.Second)
			synctest.Wait()
			joinFail(c, j.ID)
			synctest.Wait()
			if e := h.entryOf(k); e.Failure.Err != nil || len(h.joinsFailed) != 1 {
				t.Errorf("entry %+v, %+v", e.Failure, h.joinsFailed)
			}
		},
		"/join, a post, the join refused": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			k := joinPost(t, h, "one")
			joinFail(c, takeJoin(t, c).ID)
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != JoinRefused {
				t.Errorf("entry %+v", e)
			}
			if len(h.memberships) != 1 || h.memberships[0].Err == nil {
				t.Errorf("memberships %+v", h.memberships)
			}
		},
		"/join with no answer, dropped": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			jk, _ := h.s.JoinRoom("lab")
			joinPost(t, h, "one")
			takeJoin(t, c)
			h.s.DiscardSend(jk)
			c.Reply(takeJoin(t, c).ID, `{}`)
			sendOne(t, c)
		},
		"/join, its third retry_after": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			jk, _ := h.s.JoinRoom("lab")
			joinPost(t, h, "one")
			for range MaxRetryAfters {
				waitReply(c, takeJoin(t, c).ID, 5)
				synctest.Wait()
				if e := h.entryOf(jk); e.State == Failed {
					break
				}
				time.Sleep(6 * time.Second)
			}
			h.s.DiscardSend(jk)
			noJoin(t, c, "inside the wait")
			time.Sleep(6 * time.Second)
			c.Reply(takeJoin(t, c).ID, `{}`)
			sendOne(t, c)
		},
		"a failed post, then /join": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			c.Reply(takeJoin(t, c).ID, `{}`)
			synctest.Wait()
			noPost(t, c, "without R")
			if e := h.entryOf(k); e.State != Failed {
				t.Errorf("entry %+v", e)
			}
		},
		"/join in the wait goes ahead": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			waitReply(c, takeJoin(t, c).ID, 12)
			synctest.Wait()
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			noJoin(t, c, "inside the wait")
			time.Sleep(13 * time.Second)
			c.Reply(takeJoin(t, c).ID, `{}`)
			noJoin(t, c, "a second")
			sendOne(t, c)
		},
		"R after no reply, the first join's error": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			first := takeJoin(t, c)
			time.Sleep(StalledAfter - time.Second)
			c.Notify("message", m("105", "105", "general"))
			time.Sleep(2 * time.Second)
			h.s.RetrySend(k)
			second := takeJoin(t, c)
			joinFail(c, first.ID)
			synctest.Wait()
			if e := h.entryOf(k); e.State != Queued || !e.Joining {
				t.Errorf("entry %+v", e)
			}
			c.Reply(second.ID, `{}`)
			sendOne(t, c)
		},
		"R after no reply, the first join's {}": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			first := takeJoin(t, c)
			time.Sleep(StalledAfter - time.Second)
			c.Notify("message", m("105", "105", "general"))
			time.Sleep(2 * time.Second)
			h.s.RetrySend(k)
			second := takeJoin(t, c)
			c.Reply(first.ID, `{}`)
			sendOne(t, c)
			c.Reply(second.ID, `{}`)
			synctest.Wait()
			noPost(t, c, "again")
		},
		// Typed from another room: the refusal ends both, with one join.
		"a post, then /join, the join refused": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			j := takeJoin(t, c)
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			joinFail(c, j.ID)
			synctest.Wait()
			if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != JoinRefused {
				t.Errorf("entry %+v", e)
			}
			if len(h.memberships) != 1 || h.memberships[0].Err == nil {
				t.Errorf("memberships %+v", h.memberships)
			}
			noJoin(t, c, "a second")
		},
		"a post, then /join, {} with no record": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			j := takeJoin(t, c)
			jk, err := h.s.JoinRoom("lab")
			if err != nil {
				t.Fatal(err)
			}
			c.Reply(j.ID, `{}`)
			sendOne(t, c)
			noJoin(t, c, "a second")
			if !h.isGone(jk) || len(h.memberships) != 2 || h.memberships[1] != (MembershipDone{Key: jk, Room: "lab", Join: true}) {
				t.Errorf("memberships %+v", h.memberships)
			}
			// So does one made later on this connection.
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			noJoin(t, c, "joined already")
		},
		"a post, then /join, the record, no answer": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			takeJoin(t, c)
			jk, err := h.s.JoinRoom("lab")
			if err != nil {
				t.Fatal(err)
			}
			labRecord(c)
			noPost(t, c, "before the recovery")
			labRecovers(t, c)
			sendOne(t, c) // no time passes
			if !h.isGone(jk) || !slices.Equal(h.memberships, []MembershipDone{{Key: jk, Room: "lab", Join: true}}) {
				t.Errorf("memberships %+v", h.memberships)
			}
			noJoin(t, c, "joined")
		},
		"a post, then /join, x on the post, the join refused": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			j := takeJoin(t, c)
			jk, err := h.s.JoinRoom("lab")
			if err != nil {
				t.Fatal(err)
			}
			h.s.DiscardSend(k)
			noJoin(t, c, "a second")
			joinFail(c, j.ID)
			synctest.Wait()
			if !h.isGone(jk) || len(h.memberships) != 1 || h.memberships[0].Key != jk || h.memberships[0].Err == nil {
				t.Errorf("memberships %+v", h.memberships)
			}
			noJoin(t, c, "after the refusal")
		},
		"a post, then /join, x on the post, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			takeJoin(t, c)
			jk, err := h.s.JoinRoom("lab")
			if err != nil {
				t.Fatal(err)
			}
			h.s.DiscardSend(k)
			c = reconnectReact(h, c, generalList)
			c.Reply(takeJoin(t, c).ID, `{}`)
			synctest.Wait()
			if !h.isGone(jk) || len(h.memberships) != 1 || h.memberships[0].Key != jk || h.memberships[0].Err != nil {
				t.Errorf("memberships %+v", h.memberships)
			}
			noJoin(t, c, "a second")
		},
		"a post, then /join, no answer": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			takeJoin(t, c)
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			unanswered(c)
			synctest.Wait()
			if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != JoinRefused || e.Failure.Err != nil {
				t.Errorf("entry %+v", e)
			}
			takeJoin(t, c) // the /join's own
			noJoin(t, c, "a third")
		},
		"x while the join runs, a post behind": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			k := joinPost(t, h, "one")
			k2 := joinPost(t, h, "two")
			j := takeJoin(t, c)
			h.s.DiscardSend(k)
			joinFail(c, j.ID)
			synctest.Wait()
			if e := h.entryOf(k2); e.State != Failed {
				t.Errorf("entry %+v", e)
			}
		},
		"written, lost, the next list lacks the room": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinPost(t, h, "one")
			c.Reply(takeJoin(t, c).ID, `{}`)
			takePost(t, c, "one")
			c = reconnectReact(h, c, generalList)
			takePost(t, c, "one")
			noJoin(t, c, "a written post")
		},
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				run(t, h, c)
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C11, C12 (B10, B11): a refused join drops the reactions up to the first
// post, which fails; one join, one event.
func TestJoinRefusedForReactionsAndAPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		c.Notify("message", m("110", "110", "lab"))
		synctest.Wait()
		for _, e := range []string{"a", "b", "c"} {
			joinReact(t, h, []string{e}, nil)
		}
		k := joinPost(t, h, "one")
		j := takeJoin(t, c)
		noJoin(t, c, "a second")
		joinFail(c, j.ID)
		if ob := h.outbox(); len(ob) != 1 || ob[0].Key != k || ob[0].State != Failed {
			t.Fatalf("outbox %+v", ob)
		}
		if f := h.joinsFailed; len(f) != 1 || f[0].Reactions != 3 || !f[0].Post {
			t.Errorf("joins failed %+v", f)
		}
		noJoin(t, c, "after")
		noPost(t, c, "after")
		noReact(t, c, "after")
		h.cancel()
		h.runEnded()
	})
}

// B10: a server without rooms at the write's turn refuses the join.
func TestJoinWithoutRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`)
		synctest.Wait()
		k := joinPost(t, h, "one")
		e := h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != JoinRefused || e.Failure.Err.Message != ErrNoRooms {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
		noJoin(t, c, "no rooms")
		noPost(t, c, "no rooms")
		h.cancel()
		h.runEnded()
	})
}

// RetryJoining: a post left unsent from when the room was joined joins
// first.
func TestRetryJoining(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		k := send(t, h, "lab", "one")
		f := takePost(t, c, "one")
		c.ReplyError(f.ID, proto.CodeDenied, "not a member")
		synctest.Wait()
		h.s.RetryJoining(k)
		c.Reply(takeJoin(t, c).ID, `{}`)
		takePost(t, c, "one")
		h.cancel()
		h.runEnded()
	})
}

// B18, C17: no typing is sent for a room before its join.
func TestNoTypingBeforeJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.h.s.Watch("lab")
		x.h.s.ReadRoom("lab")
		hr := x.c.Take("history", `{"room_id":"lab"}`)
		x.c.Reply(hr.ID, page("110", "110", false, "110", "1", from("110", "lab", "bob")))
		x.says("lab")
		wantOwn(t, &x, "read only")
		if _, err := x.h.s.Send(Post{RoomID: "lab", Text: "hi", Join: true}); err != nil {
			t.Fatal(err)
		}
		takeJoin(t, x.c)
		tick(time.Minute)
		x.says("lab")
		wantOwn(t, &x, "the join is out")
		x.h.cancel()
		x.h.runEnded()
	})
}

// N199: a join answered with neither a result nor an error fails the write
// that waited for it, which is not sent.
func TestN199_OddJoinAnswerFailsTheWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		k := joinPost(t, h, "one")
		c.Send(`{"id":"` + takeJoin(t, c).ID + `"}`)
		e := h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != JoinRefused || e.Failure.Err == nil ||
			e.Failure.Err.Message != "the server's answer was not understood" {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
		noPost(t, c, "after an odd answer")
		h.cancel()
		h.runEnded()
	})
}

// N113, spec 1.2: a write's join is sent again with its id, after a
// server's wait and after a reconnect; a retry, and a write made once none
// waited, send a new one.
func TestN113_WriteJoinKeepsItsID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		k := joinPost(t, h, "one")
		first := takeJoin(t, c).ID
		waitReply(c, first, 2)
		synctest.Wait()
		time.Sleep(3 * time.Second)
		if id := takeJoin(t, c).ID; id != first {
			t.Errorf("after the wait: %s, was %s", id, first)
		}
		c = reconnectReact(h, c, generalList)
		again := takeJoin(t, c).ID
		if again != first {
			t.Errorf("after the reconnect: %s, was %s", again, first)
		}
		joinFail(c, again)
		synctest.Wait()
		h.s.RetrySend(k)
		second := takeJoin(t, c).ID
		if second == first {
			t.Error("R kept the id")
		}
		waitReply(c, second, 2)
		synctest.Wait()
		h.s.DiscardSend(k)
		synctest.Wait()
		time.Sleep(3 * time.Second)
		joinPost(t, h, "two")
		if id := takeJoin(t, c).ID; id == second {
			t.Error("a later write's join kept the id")
		}
		h.cancel()
		h.runEnded()
	})
}

// B13: the three waits are those of the writes that wait: a join whose
// writes are gone, or whose room was joined, leaves no count behind.
func TestJoinWaitsCountAfresh(t *testing.T) {
	twice := func(t *testing.T, h *harness, c *fakeserver.Conn) uint64 {
		k := joinPost(t, h, "one")
		for range MaxRetryAfters - 1 {
			waitReply(c, takeJoin(t, c).ID, 2)
			synctest.Wait()
			time.Sleep(3 * time.Second)
		}
		takeJoin(t, c)
		return k
	}
	for name, between := range map[string]func(t *testing.T, h *harness, c *fakeserver.Conn, k uint64) *fakeserver.Conn{
		"x": func(t *testing.T, h *harness, c *fakeserver.Conn, k uint64) *fakeserver.Conn {
			h.s.DiscardSend(k)
			return reconnectReact(h, c, generalList)
		},
		// The write still waits, for the recovery.
		"joined another way, then left before its turn": func(t *testing.T, h *harness, c *fakeserver.Conn, k uint64) *fakeserver.Conn {
			labRecord(c)
			noPost(t, c, "before the recovery")
			c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			c = reconnectReact(h, c, generalList)
			waitReply(c, takeJoin(t, c).ID, 2)
			if e := h.entryOf(k); e.State != Queued {
				t.Errorf("failed at its first wait since: %+v %+v", e, e.Failure)
			}
			h.s.DiscardSend(k)
			time.Sleep(3 * time.Second)
			return c
		},
		"joined another way, then left": func(t *testing.T, h *harness, c *fakeserver.Conn, k uint64) *fakeserver.Conn {
			labRecord(c)
			labRecovers(t, c)
			c.Reply(takePost(t, c, "one").ID, `{}`)
			c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			return reconnectReact(h, c, generalList)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				c = between(t, h, c, twice(t, h, c))
				synctest.Wait()
				k := joinPost(t, h, "two")
				waitReply(c, takeJoin(t, c).ID, 2)
				synctest.Wait()
				if e := h.entryOf(k); e.State != Queued {
					t.Errorf("failed at its first wait: %+v %+v", e, e.Failure)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// B7: the answer to a /join of the user before changes nothing of the new
// one's joins.
func TestOldUsersJoinAnswer(t *testing.T) {
	for name, answer := range map[string]func(c *fakeserver.Conn, id string){
		"a wait":   func(c *fakeserver.Conn, id string) { waitReply(c, id, 600) },
		"a result": func(c *fakeserver.Conn, id string) { c.Reply(id, `{}`) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				if _, err := h.s.JoinRoom("lab"); err != nil {
					t.Fatal(err)
				}
				j := takeJoin(t, c)
				c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
				rl := c.Take("room_list", "")
				c.Reply(rl.ID, generalList)
				synctest.Wait()
				answer(c, j.ID)
				synctest.Wait()
				for _, e := range h.outbox() {
					h.s.DiscardSend(e.Key) // the old user's /join, failed
				}
				joinPost(t, h, "one")
				takeJoin(t, c)
				noPost(t, c, "before its own join")
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// B15: a retry in a room not joined sends no move left from when it was joined,
// also from a post held behind one. Since M3.10k2 (B14) an edit or a deletion
// joins on a retry; a move still does not.
func TestRetryJoiningLeavesTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","edit"],"title":"Fake"}`)
		c.Notify("message", m("110", "110", "lab"))
		base := baseOf(t, h, 110)
		left, err := h.s.MoveMessage(base, "general")
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		// A refused move would end (F1): one with no usable answer stays.
		c.Send(`{"id":"` + c.Take("message", "").ID + `","error":"not an object"}`)
		k := joinPost(t, h, "one")
		if e := h.entryOf(left); e.State != Failed {
			t.Fatalf("the move: %+v", e)
		}
		for _, key := range []uint64{k, left} {
			h.s.RetryJoining(key)
			noPost(t, c, "R sent the move")
			if e := h.entryOf(left); e.State != Failed {
				t.Errorf("R on %d: %+v", key, e)
			}
			if e := h.entryOf(k); e.State != Queued || !e.Held {
				t.Errorf("R on %d, the post: %+v", key, e)
			}
		}
		h.s.DiscardSend(left)
		takeJoin(t, c)
		h.cancel()
		h.runEnded()
	})
}

// B15: a retry of a failed post queues only what can join again: a move that
// failed behind it stays failed (M3.10k2, B14).
func TestRetryJoiningStopsAtTheRest(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1)}
	nope := func() *Failure { return &Failure{Cause: OtherUser, MadeAs: "b", Now: "a"} }
	post := &entry{key: 1, user: "b", reqID: "r1", post: Post{RoomID: "lab"}, state: Failed, fail: nope()}
	del := &entry{key: 2, user: "b", reqID: "r2", w: saveWrite{kind: SaveMove, id: 5, baseLog: 5, room: "lab"}, state: Failed, fail: nope()}
	s.ob.user, s.ob.entries = "a", []*entry{post, del}
	s.RetryJoining(1)
	if post.state != Queued || !post.joinDue || del.state != Failed {
		t.Errorf("post %v (joins %v), move %v", post.state, post.joinDue, del.state)
	}
}

// N156 (B5, C28): a reaction whose join was answered before the room's record
// waits for it and for the recovery, and is built from the set that brought,
// a change made in another client kept; a post goes at once.
func TestN156_ReactionWaitsForTheRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		c.Notify("message", m("110", "110", "lab"))
		joinPost(t, h, "one")
		joinReact(t, h, []string{"x"}, nil)
		c.Reply(takeJoin(t, c).ID, `{}`)
		c.Reply(takePost(t, c, "one").ID, `{}`)
		noReact(t, c, "before the record")
		labRecordAt(c)
		noReact(t, c, "before the recovery")
		labRecoversSet(t, c)
		reactSends(t, c, `"y","x"`)
		h.cancel()
		h.runEnded()
	})
}

// B5: where the server refused the room list no row can come, so a reaction
// goes at its join's answer.
func TestReactionWithoutARoomList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(reactServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"guest_1"}}`)
		c.ReplyError(c.Expect("room_list").ID, proto.CodeUnsupported, "no lists")
		h.waitState(Live)
		c.Notify("message", m("110", "110", "lab"))
		joinReact(t, h, []string{"x"}, nil)
		c.Reply(takeJoin(t, c).ID, `{}`)
		takeReact(t, c)
		h.cancel()
		h.runEnded()
	})
}

// N113: after the third wait a retry, and the join of a write behind the
// failed one, take a new id.
func TestN113_WriteJoinNewIDAfterTheThirdWait(t *testing.T) {
	for name, then := range map[string]func(h *harness, k uint64){
		"R": func(h *harness, k uint64) { h.s.RetryJoining(k) },
		"x": func(h *harness, k uint64) { h.s.DiscardSend(k) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startJoin(t)
				k := joinPost(t, h, "one")
				joinPost(t, h, "two")
				var last string
				for range MaxRetryAfters {
					last = takeJoin(t, c).ID
					waitReply(c, last, 2)
					synctest.Wait()
					time.Sleep(3 * time.Second)
				}
				if e := h.entryOf(k); e.State != Failed {
					t.Fatalf("entry %+v", e)
				}
				then(h, k)
				if id := takeJoin(t, c).ID; id == last {
					t.Error("the refused join's id again")
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// B15: a retry in a room open to read sends a /join that failed there again.
func TestRetryJoiningAFailedJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		k, err := h.s.JoinRoom("lab")
		if err != nil {
			t.Fatal(err)
		}
		for range MaxRetryAfters {
			waitReply(c, takeJoin(t, c).ID, 2)
			synctest.Wait()
			time.Sleep(3 * time.Second)
		}
		if e := h.entryOf(k); e.State != Failed {
			t.Fatalf("entry %+v", e)
		}
		h.s.RetryJoining(k)
		takeJoin(t, c)
		h.cancel()
		h.runEnded()
	})
}

// B13: the posts behind a /join, which has no row, say its wait, not that
// they wait for a message above, whose retry would do nothing.
func TestPostsBehindAWaitingJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startJoin(t)
		if _, err := h.s.JoinRoom("lab"); err != nil {
			t.Fatal(err)
		}
		waitReply(c, takeJoin(t, c).ID, 12)
		synctest.Wait()
		for _, k := range []uint64{joinPost(t, h, "one"), joinPost(t, h, "two")} {
			if e := h.entryOf(k); e.Held || time.Until(e.RetryAt) != 12*time.Second {
				t.Errorf("in the wait: %+v", e)
			}
		}
		time.Sleep(13 * time.Second)
		takeJoin(t, c)
		for _, e := range h.outbox() {
			if e.Held || !e.RetryAt.IsZero() {
				t.Errorf("after the wait: %+v", e)
			}
		}
		time.Sleep(StalledAfter) // the /join has no answer
		for _, e := range h.outbox() {
			if e.Held {
				t.Errorf("the /join stalled: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// A room_join never written, the connection gone first, is sent on the next
// one with its id (N113).
func TestJoinNeverWritten(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
	l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
	l.life = t.Context()
	l.conn = proto.NewConn(failingTransport{}, nil, nil)
	l.conn.Close()
	j := s.ob.join("lab")
	j.reqID = "r1"
	l.sendJoin("lab")
	if j.reqID != "" || j.again != "r1" {
		t.Errorf("join %+v", j)
	}
}
