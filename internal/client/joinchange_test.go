package client

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// An edit, a deletion or a new thread that joins first (slice M3.10k2,
// docs/briefs/M3.10k2.md). general and other are joined; lab is not.

const changeServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","reactions","edit"],"title":"Fake"}`

// startChange is startJoin with edit and message 110 of lab held.
func startChange(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	h, c := startJoin(t)
	c.SendServer(changeServer)
	c.Notify("message", m("110", "110", "lab"))
	synctest.Wait()
	return h, c
}

func joinEdit(t *testing.T, h *harness, text string) uint64 {
	t.Helper()
	k, err := h.s.EditMessageJoining(baseOf(t, h, 110), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func joinDelete(t *testing.T, h *harness) uint64 {
	t.Helper()
	k, err := h.s.DeleteMessageJoining(baseOf(t, h, 110))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func joinThread(t *testing.T, h *harness, title string) uint64 {
	t.Helper()
	k, err := h.s.CreateRoomJoining(NewRoom{Parent: "lab", RoomFields: RoomFields{Title: &title}})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// changes are the three, each with the request it ends in.
var changes = map[string]struct {
	do     func(t *testing.T, h *harness) uint64
	method string
}{
	"edit":     {func(t *testing.T, h *harness) uint64 { t.Helper(); return joinEdit(t, h, "new") }, proto.MethodMessage},
	"deletion": {joinDelete, proto.MethodMessage},
	"thread":   {func(t *testing.T, h *harness) uint64 { t.Helper(); return joinThread(t, h, "Plan") }, proto.MethodRoomSet},
}

// taken takes the one request of method, and checks that it is the only one.
func taken(t *testing.T, c *fakeserver.Conn, method string) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake(method, "")
	if !ok {
		t.Fatalf("no %s", method)
	}
	return f
}

func none(t *testing.T, c *fakeserver.Conn, method, where string) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake(method, ""); ok {
		t.Fatalf("%s: wrote %s", where, f.Raw)
	}
}

// labRecovery answers lab's recovery with the records.
func labRecovery(t *testing.T, c *fakeserver.Conn, msgs ...string) {
	t.Helper()
	synctest.Wait()
	hr, ok := c.TryTake("history", `{"room_id":"lab"}`)
	if !ok {
		t.Fatal("no recovery of lab")
	}
	c.Reply(hr.ID, page("110", "112", false, "112", "1", msgs...))
}

const labTombstone = `{"message_id":"110","log_id":"112","room_id":"lab","from":{"user_id":"u"},"deleted":true}`

// M3.10k2 C10 (B7): an edit and a deletion are written once, after the
// join's answer, the row and the recovery, whichever comes first.
func TestChangeJoinsFirst(t *testing.T) {
	orders := map[string]func(t *testing.T, c *fakeserver.Conn, join string){
		"{}, then the record": func(t *testing.T, c *fakeserver.Conn, join string) {
			c.Reply(join, `{}`)
			none(t, c, "message", "before the row")
			labRecordAt(c)
			none(t, c, "message", "before the recovery")
			labRecovery(t, c, m("110", "110", "lab"))
		},
		"the record, then {}": func(t *testing.T, c *fakeserver.Conn, join string) {
			labRecordAt(c)
			// Joined by the row: the save goes, the answer changes nothing.
			labRecovery(t, c, m("110", "110", "lab"))
			synctest.Wait()
			c.Reply(join, `{}`)
		},
		"no row for 30 s": func(t *testing.T, c *fakeserver.Conn, join string) {
			c.Reply(join, `{}`)
			synctest.Wait()
			time.Sleep(RowAfter - time.Second)
			none(t, c, "message", "before 30 s")
			time.Sleep(2 * time.Second)
		},
	}
	for name, order := range orders {
		for _, what := range []string{"edit", "deletion"} {
			t.Run(name+" "+what, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, c := startChange(t)
					k := changes[what].do(t, h)
					j := takeJoin(t, c)
					none(t, c, "message", "before the answer")
					if e := h.entryOf(k); !e.Joins || !e.Joining || e.State != Queued {
						t.Fatalf("entry %+v", e)
					}
					order(t, c, j.ID)
					f := taken(t, c, "message")
					c.Reply(f.ID, `{}`)
					none(t, c, "message", "twice")
					noJoin(t, c, "twice")
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
	t.Run("the room list refused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			c.SendServer(changeServer)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"guest_1"}}`)
			c.ReplyError(c.Expect("room_list").ID, proto.CodeUnsupported, "no lists")
			h.waitState(Live)
			c.Notify("message", m("110", "110", "lab"))
			joinDelete(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			taken(t, c, "message")
			h.cancel()
			h.runEnded()
		})
	})
}

// M3.10k2 C11 (B7): the check reads what the recovery brought: another text
// or a tombstone fails as changed, the same text or a deletion of a
// tombstone is done; a failed recovery holds it; a message moved meanwhile
// is changed where it is, only its old room joined.
func TestChangeChecksAfterTheRecovery(t *testing.T) {
	other := m("110", "112", "lab")
	same := `{"message_id":"110","log_id":"112","room_id":"lab","from":{"user_id":"u"},"body":{"text":"new"}}`
	for name, tc := range map[string]struct {
		what, record string
		failed       bool
	}{
		"edit, another text": {"edit", other, true},
		"edit, the same":     {"edit", same, false},
		"edit, deleted":      {"edit", labTombstone, true},
		"deletion, deleted":  {"deletion", labTombstone, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				k := changes[tc.what].do(t, h)
				c.Reply(takeJoin(t, c).ID, `{}`)
				labRecordAt(c)
				labRecovery(t, c, tc.record)
				none(t, c, "message", "written from the old snapshot")
				switch {
				case tc.failed:
					if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Changed {
						t.Errorf("entry %+v %+v", e, e.Failure)
					}
				case !h.isGone(k):
					t.Errorf("not done: %+v", h.entryOf(k))
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
	t.Run("a failed recovery holds it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startChange(t)
			k := joinEdit(t, h, "new")
			c.Reply(takeJoin(t, c).ID, `{}`)
			labRecordAt(c)
			synctest.Wait()
			c.ReplyError(taken(t, c, "history").ID, proto.CodeDenied, "no history")
			none(t, c, "message", "after a failed recovery")
			if e := h.entryOf(k); e.State != Queued {
				t.Errorf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("moved meanwhile", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startChange(t)
			joinDelete(t, h)
			c.Notify("message", `{"message_id":"110","log_id":"111","room_id":"general","from":{"user_id":"u"},"body":{"text":"m110@110"}}`)
			c.Reply(takeJoin(t, c).ID, `{}`)
			labRecordAt(c)
			synctest.Wait()
			if hr, ok := c.TryTake("history", `{"room_id":"lab"}`); ok {
				c.Reply(hr.ID, page("110", "112", false, "112", "1"))
			}
			taken(t, c, "message")
			noJoin(t, c, "the room it is in now")
			h.cancel()
			h.runEnded()
		})
	})
}

// M3.10k2 C13 (B9): a new thread goes at the join's answer without the row,
// once, also after a drop.
func TestThreadJoinsFirst(t *testing.T) {
	t.Run("at the answer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startChange(t)
			joinThread(t, h, "Plan")
			j := takeJoin(t, c)
			none(t, c, "room_set", "before the answer")
			c.Reply(j.ID, `{}`)
			c.Reply(taken(t, c, "room_set").ID, `{"room_id":"t1"}`)
			none(t, c, "room_set", "twice")
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("after a drop", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startChange(t)
			joinThread(t, h, "Plan")
			takeJoin(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, changeServer, "guest_1", generalList)
			h.waitState(Live)
			c = n
			j := takeJoin(t, c)
			c.Reply(j.ID, `{}`)
			taken(t, c, "room_set")
			noJoin(t, c, "a second")
			h.cancel()
			h.runEnded()
		})
	})
}

// M3.10k2 C14 (B10): a new thread whose join is refused, unanswered or on a
// server without rooms ends, with no entry left.
func TestThreadJoinFails(t *testing.T) {
	for name, tc := range map[string]struct {
		fail    func(c *fakeserver.Conn, join string)
		message string
		noReply bool
	}{
		"refused":   {joinFail, "nope", false},
		"no answer": {func(c *fakeserver.Conn, _ string) { unanswered(c) }, "", true},
		// An answer with no code and no words is an answer all the same.
		"an empty error": {func(c *fakeserver.Conn, id string) { c.ReplyError(id, 0, "") }, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				k := joinThread(t, h, "Plan")
				tc.fail(c, takeJoin(t, c).ID)
				if !h.isGone(k) || len(h.roomSets) != 1 {
					t.Fatalf("outbox %+v, sets %+v", h.ob, h.roomSets)
				}
				d := h.roomSets[0]
				if d.Key != k || !d.Create || d.JoinRoom != "lab" || d.JoinNoReply != tc.noReply || d.Err == nil || d.Err.Message != tc.message {
					t.Errorf("done %+v %+v", d, d.Err)
				}
				if f := h.joinsFailed; len(f) != 1 || f[0].Creates != 1 || f[0].Post || f[0].Edit || f[0].Delete {
					t.Errorf("joins failed %+v", f)
				}
				none(t, c, "room_set", "after")
				h.cancel()
				h.runEnded()
			})
		})
	}
	t.Run("no rooms", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startChange(t)
			joinThread(t, h, "Plan")
			takeJoin(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, `{"apron":11,"auth":["guest"],"capabilities":["history","edit"],"title":"Fake"}`, "guest_1", "")
			h.waitState(Live)
			synctest.Wait()
			h.outbox()
			if len(h.roomSets) != 1 || h.roomSets[0].JoinRoom != "" || h.roomSets[0].Err.Message != ErrNoRooms {
				t.Errorf("sets %+v, outbox %+v", h.roomSets, h.ob)
			}
			none(t, n, "room_join", "a server without rooms")
			h.cancel()
			h.runEnded()
		})
	})
}

// again drops c and signs guest_1 in on the next connection, with rooms.
func again(t *testing.T, h *harness, c *fakeserver.Conn, rooms string) *fakeserver.Conn {
	t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := h.srv.Accept()
	signInUser(t, n, changeServer, "guest_1", rooms)
	h.waitState(Live)
	return n
}

// goes answers what a change waits for once its join is answered, and takes
// its request, which is written once.
func goes(t *testing.T, c *fakeserver.Conn, what string) {
	t.Helper()
	if what != "thread" {
		none(t, c, "message", "before the row")
		labRecordAt(c)
		labRecovery(t, c, m("110", "110", "lab"))
	}
	c.Reply(taken(t, c, changes[what].method).ID, `{"room_id":"t1"}`)
	none(t, c, changes[what].method, "twice")
	noJoin(t, c, "a second")
}

// written has the change what written, its room with no row, and gives its
// key and its request.
func written(t *testing.T, h *harness, c *fakeserver.Conn, what string) (uint64, fakeserver.Frame) {
	t.Helper()
	k := changes[what].do(t, h)
	c.Reply(takeJoin(t, c).ID, `{}`)
	synctest.Wait()
	if what != "thread" {
		time.Sleep(RowAfter + time.Second)
	}
	return k, taken(t, c, changes[what].method)
}

// failedRecovery has the edit or deletion what wait in its room, joined,
// whose recovery failed.
func failedRecovery(t *testing.T, h *harness, c *fakeserver.Conn, what string) uint64 {
	t.Helper()
	k := changes[what].do(t, h)
	c.Reply(takeJoin(t, c).ID, `{}`)
	labRecordAt(c)
	c.ReplyError(taken(t, c, "history").ID, proto.CodeDenied, "no history")
	none(t, c, "message", "after a failed recovery")
	return k
}

// M3.10k2 C16 (B7, B9, B11): the states an edit, a deletion and a new thread
// share.
func TestEveryChangeJoinStates(t *testing.T) {
	tests := map[string]func(t *testing.T, h *harness, c *fakeserver.Conn, what string){
		"behind a post, joined": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			joinPost(t, h, "one")
			changes[what].do(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			c.Reply(takePost(t, c, "one").ID, `{}`)
			goes(t, c, what)
		},
		"behind a post, refused": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			p := joinPost(t, h, "one")
			k := changes[what].do(t, h)
			joinFail(c, takeJoin(t, c).ID)
			if e := h.entryOf(p); e.State != Failed {
				t.Errorf("the post: %+v", e)
			}
			if e := h.entryOf(k); e.State != Queued || !e.Held {
				t.Errorf("behind: %+v", e)
			}
			noJoin(t, c, "behind a failed one")
		},
		"behind a post, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			joinPost(t, h, "one")
			changes[what].do(t, h)
			takeJoin(t, c)
			c = again(t, h, c, generalList)
			c.Reply(takeJoin(t, c).ID, `{}`)
			c.Reply(takePost(t, c, "one").ID, `{}`)
			goes(t, c, what)
		},
		"behind a post, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			joinPost(t, h, "one")
			k := changes[what].do(t, h)
			takeJoin(t, c)
			c = asBob(h, c)
			otherUsers(t, h, k)
			noJoin(t, c, "for the new account")
		},
		"joined another way, the join out": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			takeJoin(t, c)
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			taken(t, c, changes[what].method)
			noJoin(t, c, "joined")
		},
		"the join out, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			takeJoin(t, c)
			c = again(t, h, c, generalList)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, what)
		},
		"the join out, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			takeJoin(t, c)
			c = asBob(h, c)
			otherUsers(t, h, k)
			noJoin(t, c, "for the new account")
		},
		"the server's wait": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			waitReply(c, takeJoin(t, c).ID, 5)
			noJoin(t, c, "in the wait")
			time.Sleep(6 * time.Second)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, what)
		},
		"the server's wait, joined another way": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			waitReply(c, takeJoin(t, c).ID, 5)
			synctest.Wait()
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			none(t, c, changes[what].method, "in the wait")
			time.Sleep(6 * time.Second)
			taken(t, c, changes[what].method)
			noJoin(t, c, "joined")
		},
		"the server's wait, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			waitReply(c, takeJoin(t, c).ID, 30)
			synctest.Wait()
			c = again(t, h, c, generalList)
			noJoin(t, c, "in the wait")
			time.Sleep(31 * time.Second)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, what)
		},
		"the server's wait, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			waitReply(c, takeJoin(t, c).ID, 30)
			synctest.Wait()
			c = asBob(h, c)
			otherUsers(t, h, k)
			time.Sleep(31 * time.Second)
			noJoin(t, c, "for the new account")
		},
		"written, joined": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			written(t, h, c, what)
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			none(t, c, changes[what].method, "twice")
			noJoin(t, c, "a written one")
		},
		"written, no answer: R sends it with no join": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k, _ := written(t, h, c, what)
			unanswered(c)
			if e := h.entryOf(k); e.State != Sending || !e.Stalled {
				t.Fatalf("entry %+v", e)
			}
			c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			synctest.Wait()
			h.s.RetryJoining(k)
			taken(t, c, changes[what].method)
			noJoin(t, c, "a written one")
		},
		"written, lost: sent again with no join": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			written(t, h, c, what)
			c = again(t, h, c, generalList) // which lacks the room
			taken(t, c, changes[what].method)
			noJoin(t, c, "a written one")
		},
		"written, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k, _ := written(t, h, c, what)
			c = asBob(h, c)
			otherUsers(t, h, k)
			none(t, c, changes[what].method, "as the new account")
			noJoin(t, c, "for the new account")
		},
	}
	for name, run := range tests {
		for what := range changes {
			t.Run(name+" "+what, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, c := startChange(t)
					run(t, h, c, what)
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// M3.10k2 C20 (B14): an edit and a deletion queued in a joined room that is
// left before their turn go once, with no join.
func TestLeftChangeGoesWithoutAJoin(t *testing.T) {
	for _, what := range []string{"edit", "deletion"} {
		t.Run(what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				send(t, h, "general", "one")
				var err error
				if what == "edit" {
					_, err = h.s.EditMessage(baseOf(t, h, 102), "new", nil)
				} else {
					_, err = h.s.DeleteMessage(baseOf(t, h, 102))
				}
				if err != nil {
					t.Fatal(err)
				}
				f := takePost(t, c, "one")
				none(t, c, "message", "before its turn")
				c.Notify("room_update", `{"left":[{"room_id":"general","log_id":"109"}]}`)
				synctest.Wait()
				// Opened to read, which holds the message again.
				h.s.Watch("general")
				h.s.ReadRoom("general")
				hr := c.Take("history", `{"room_id":"general"}`)
				c.Reply(hr.ID, page("102", "102", false, "102", "1", m("102", "102", "general")))
				synctest.Wait()
				c.Reply(f.ID, `{}`)
				c.Reply(taken(t, c, "message").ID, `{}`)
				none(t, c, "message", "twice")
				noJoin(t, c, "a left one")
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// M3.10k2 C15, C16 (B11, B13): the states of an edit and a deletion that
// join, which a new thread does not have: it has no row, and does not wait
// for the room's.
func TestChangeJoinStates(t *testing.T) {
	refused := func(t *testing.T, h *harness, k uint64, noReply bool) {
		t.Helper()
		e := h.failedEntry(k)
		if e.State != Failed || e.Failure.Cause != JoinRefused || (e.Failure.Err == nil) != noReply {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
	}
	tests := map[string]func(t *testing.T, h *harness, c *fakeserver.Conn, what string){
		"refused, behind waits, R sends once": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			behind := joinPost(t, h, "one")
			joinFail(c, takeJoin(t, c).ID)
			refused(t, h, k, false)
			if what == "deletion" {
				// It ended (F6), so the post behind had its turn at the
				// same join, and failed with it.
				if e := h.entryOf(behind); e.State != Failed || e.Failure.Cause != JoinRefused {
					t.Errorf("behind: %+v", e)
				}
				noJoin(t, c, "a failed head")
				h.s.RetryJoining(behind)
				c.Reply(takeJoin(t, c).ID, `{}`)
				takePost(t, c, "one")
				none(t, c, "message", "twice")
				return
			}
			if e := h.entryOf(behind); e.State != Queued || !e.Held {
				t.Errorf("behind: %+v", e)
			}
			noJoin(t, c, "a failed head")
			h.s.RetryJoining(k)
			c.Reply(takeJoin(t, c).ID, `{}`)
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			c.Reply(taken(t, c, "message").ID, `{}`)
			takePost(t, c, "one")
			none(t, c, "message", "twice")
		},
		"refused, x lets the next have its turn": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			behind := joinPost(t, h, "one")
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait() // the refusal is read before the discard
			refused(t, h, k, false)
			_, ok := h.s.DiscardSend(k)
			if what == "deletion" {
				// It ended (F1): x finds nothing, and the post failed with
				// the same join.
				if ok {
					t.Error("discarded one that ended")
				}
				h.s.RetryJoining(behind)
			}
			c.Reply(takeJoin(t, c).ID, `{}`)
			takePost(t, c, "one")
		},
		"no answer": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			j := takeJoin(t, c)
			unanswered(c)
			refused(t, h, k, true)
			c.Reply(j.ID, `{}`)
			synctest.Wait()
			refused(t, h, k, true)
			h.s.RetrySend(k)
			if what == "deletion" {
				noWrite(t, c, "message", "one that ended")
				return
			}
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			taken(t, c, "message")
			noJoin(t, c, "joined meanwhile")
		},
		"x behind a post": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			joinPost(t, h, "one")
			k := changes[what].do(t, h)
			j := takeJoin(t, c)
			h.s.DiscardSend(k)
			c.Reply(j.ID, `{}`)
			c.Reply(takePost(t, c, "one").ID, `{}`)
			time.Sleep(RowAfter + time.Second)
			none(t, c, "message", "after x")
			noJoin(t, c, "after x")
		},
		"behind a reaction, refused": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			joinReact(t, h, []string{"x"}, nil)
			k := changes[what].do(t, h)
			joinFail(c, takeJoin(t, c).ID)
			refused(t, h, k, false)
		},
		"x in the server's wait": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			waitReply(c, takeJoin(t, c).ID, 5)
			synctest.Wait()
			h.s.DiscardSend(k)
			time.Sleep(6 * time.Second)
			noJoin(t, c, "after x")
		},
		"no row yet, x": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			none(t, c, "message", "before the row")
			h.s.DiscardSend(k)
			time.Sleep(RowAfter + time.Second)
			none(t, c, "message", "after x")
		},
		"no row yet, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			none(t, c, "message", "before the row")
			c = again(t, h, c, generalList)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, what)
		},
		"no row yet, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			none(t, c, "message", "before the row")
			c = asBob(h, c)
			otherUsers(t, h, k)
			noJoin(t, c, "for the new account")
		},
		"the recovery failed, x": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := failedRecovery(t, h, c, what)
			h.s.DiscardSend(k)
			time.Sleep(RowAfter + time.Second)
			none(t, c, "message", "after x")
		},
		"the recovery failed, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			failedRecovery(t, h, c, what)
			c = again(t, h, c, labList)
			none(t, c, "message", "before the next recovery")
			labRecovers(t, c)
			taken(t, c, "message")
			noJoin(t, c, "joined")
		},
		"the recovery failed, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := failedRecovery(t, h, c, what)
			c = asBob(h, c)
			otherUsers(t, h, k)
			noJoin(t, c, "for the new account")
		},
		"written, x": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k, _ := written(t, h, c, what)
			h.s.DiscardSend(k)
			if !h.isGone(k) {
				t.Error("still there")
			}
			none(t, c, "message", "after x")
		},
		"refused, the connection lost": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			c = again(t, h, c, generalList)
			refused(t, h, k, false)
			noJoin(t, c, "a failed one")
		},
		"refused, another account": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			c = asBob(h, c)
			if what == "deletion" {
				refused(t, h, k, false) // ended before the change, and once
			} else {
				otherUsers(t, h, k)
			}
			noJoin(t, c, "a failed one")
		},
		"x while the join is out": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			j := takeJoin(t, c)
			h.s.DiscardSend(k)
			c.Reply(j.ID, `{}`)
			none(t, c, "message", "after x")
		},
		"a reconnect to a server without edit": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			takeJoin(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, reactServer, "guest_1", generalList)
			h.waitState(Live)
			noJoin(t, n, "a server without edit")
			if e := h.failedEntry(k); e.State != Failed || e.Failure.Cause != NoEdit {
				t.Errorf("entry %+v %+v", e, e.Failure)
			}
		},
		"a reconnect to a server without rooms": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			k := changes[what].do(t, h)
			takeJoin(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, `{"apron":11,"auth":["guest"],"capabilities":["history","edit"],"title":"Fake"}`, "guest_1", "")
			h.waitState(Live)
			synctest.Wait()
			refused(t, h, k, false)
			none(t, n, "room_join", "a server without rooms")
		},
		"written, lost: sent again with no join": func(t *testing.T, h *harness, c *fakeserver.Conn, what string) {
			changes[what].do(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			time.Sleep(RowAfter + time.Second)
			taken(t, c, "message")
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, changeServer, "guest_1", labList)
			h.waitState(Live)
			labRecovers(t, n)
			taken(t, n, "message")
			noJoin(t, n, "a written one")
		},
	}
	for name, run := range tests {
		for _, what := range []string{"edit", "deletion"} {
			t.Run(name+" "+what, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, c := startChange(t)
					run(t, h, c, what)
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// M3.10k2 C17 (B7, B10, B11, B13): the orders of the third table that are
// the client's.
func TestChangeJoinOrders(t *testing.T) {
	failed := func(t *testing.T, h *harness, k uint64) {
		t.Helper()
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != JoinRefused {
			t.Errorf("entry %+v %+v", e, e.Failure)
		}
	}
	waits := func(t *testing.T, h *harness, k uint64) {
		t.Helper()
		if e := h.entryOf(k); e.State != Queued {
			t.Errorf("entry %+v", e)
		}
	}
	tests := map[string]func(t *testing.T, h *harness, c *fakeserver.Conn){
		"a post, then an edit": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			p, e := joinPost(t, h, "one"), joinEdit(t, h, "new")
			joinFail(c, takeJoin(t, c).ID)
			failed(t, h, p)
			waits(t, h, e)
		},
		"an edit, then a post": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			e, p := joinEdit(t, h, "new"), joinPost(t, h, "one")
			joinFail(c, takeJoin(t, c).ID)
			failed(t, h, e)
			waits(t, h, p)
		},
		"an edit, then a create": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			e, n := joinEdit(t, h, "new"), joinThread(t, h, "Plan")
			joinFail(c, takeJoin(t, c).ID)
			failed(t, h, e)
			waits(t, h, n)
			h.s.DiscardSend(e)
			c.Reply(takeJoin(t, c).ID, `{}`)
			taken(t, c, "room_set")
		},
		"a create, then an edit": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			n, e := joinThread(t, h, "Plan"), joinEdit(t, h, "new")
			joinFail(c, takeJoin(t, c).ID)
			failed(t, h, e)
			if !h.isGone(n) {
				t.Errorf("the thread stays")
			}
		},
		"a reaction, a create, then an edit": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			r, n, e := joinReact(t, h, []string{"x"}, nil), joinThread(t, h, "Plan"), joinEdit(t, h, "new")
			joinFail(c, takeJoin(t, c).ID)
			failed(t, h, e)
			if !h.isGone(n) || !h.isGone(r) {
				t.Errorf("outbox %+v", h.ob)
			}
			if f := h.joinsFailed; len(f) != 1 || f[0].Reactions != 1 || f[0].Creates != 1 || !f[0].Edit {
				t.Errorf("joins failed %+v", f)
			}
		},
		"two creates": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinThread(t, h, "Plan")
			joinThread(t, h, "Next")
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			h.outbox()
			if len(h.ob) != 0 || len(h.roomSets) != 2 {
				t.Errorf("outbox %+v, sets %+v", h.ob, h.roomSets)
			}
		},
		"a /join ahead, answered": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			joinEdit(t, h, "new")
			c.Reply(takeJoin(t, c).ID, `{}`)
			labRecordAt(c)
			labRecovery(t, c, m("110", "110", "lab"))
			taken(t, c, "message")
			noJoin(t, c, "one join")
		},
		"a /join ahead, refused": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			if _, err := h.s.JoinRoom("lab"); err != nil {
				t.Fatal(err)
			}
			joinEdit(t, h, "new")
			joinFail(c, takeJoin(t, c).ID)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, "edit")
		},
		"a /join ahead, discarded in the server's wait": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			j, err := h.s.JoinRoom("lab")
			if err != nil {
				t.Fatal(err)
			}
			joinEdit(t, h, "new")
			waitReply(c, takeJoin(t, c).ID, 5)
			synctest.Wait()
			h.s.DiscardSend(j)
			noJoin(t, c, "in the wait")
			time.Sleep(6 * time.Second)
			c.Reply(takeJoin(t, c).ID, `{}`)
			goes(t, c, "edit")
		},
		"answered, then left elsewhere before the turn": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			joinDelete(t, h)
			c.Reply(takeJoin(t, c).ID, `{}`)
			synctest.Wait()
			c.Notify("room_update", `{"left":[{"room_id":"lab","log_id":"9"}]}`)
			takeJoin(t, c)
		},
		"a failed edit, then a deletion": func(t *testing.T, h *harness, c *fakeserver.Conn) {
			e := joinEdit(t, h, "new")
			joinFail(c, takeJoin(t, c).ID)
			synctest.Wait()
			h.s.DiscardSend(e) // as deleteNow does
			joinDelete(t, h)
			takeJoin(t, c)
		},
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startChange(t)
				run(t, h, c)
				h.cancel()
				h.runEnded()
			})
		})
	}
}
