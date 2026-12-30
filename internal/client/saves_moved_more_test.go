package client

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The other cases of docs/briefs/fix-moved-save-room-check.md, beside its
// reproducing tests (saves_moved_test.go).

// othersNext is the page of other's recovery with one record (104) that is
// not about message 102.
func othersNext() string {
	return page("104", "104", false, "104", "1", m("104", "104", "other"))
}

// movedWritten is movedOffline for an edit to "mine" that was written and
// not answered before the drop. server is the reconnect's, and snap the
// snapshot general's recovery brings.
func movedWritten(t *testing.T, server, snap string) (*harness, *fakeserver.Conn, uint64, string) {
	t.Helper()
	h, c := startEdit(t)
	k, err := editMine(h, baseOf(t, h, 102))
	if err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	c.Take("message", "")
	c.Close()
	h.outbox()
	n := h.srv.Accept()
	signInUser(t, n, server, "guest_1", movedAhead)
	h.waitState(Live)
	resumeAhead(t, n, snap)
	return h, n, k, n.Take("history", `{"room_id":"other"}`).ID
}

func wantFailed(t *testing.T, h *harness, k uint64, cause FailCause, maybe bool) {
	t.Helper()
	if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != cause || e.MayBePosted != maybe {
		t.Fatalf("entry %+v (%+v), want failed with cause %v, maybe %v", e, e.Failure, cause, maybe)
	}
}

// With nothing newer there, the edit goes once its message's room is ready,
// and the post behind it after it. While it waits it is queued, with no
// failure (F1, F4).
func TestMovedEditSentOnceItsRoomIsReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedOffline(t, editMine)
		send(t, h, "general", "behind")
		noWrite(t, n, "message", "other still recovering")
		if e := h.entryOf(k); e.State != Queued || e.Failure != nil {
			t.Fatalf("waiting: %+v", e)
		}
		n.Reply(other, othersNext())
		synctest.Wait()
		f := n.Take("message", "")
		if !jsonEq(t, f.Params, `{"message_id":"102","room_id":"other","body":{"text":"mine","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`) {
			t.Fatalf("edit %s", f.Params)
		}
		noWrite(t, n, "message", "the edit not answered yet")
		n.Reply(f.ID, `{"message_id":"102"}`)
		takePost(t, n, "behind")
		h.cancel()
		h.runEnded()
	})
}

// An unconfirmed edit waits the same way (F1).
func TestMovedUnconfirmedEditWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedWritten(t, editServer, richSnap("102", "103", "other", "original"))
		noWrite(t, n, "message", "other still recovering")
		if e := h.entryOf(k); e.State != Unconfirmed {
			t.Fatalf("waiting: %+v", e)
		}
		n.Reply(other, page("104", "104", false, "104", "1", richSnap("102", "104", "other", "theirs")))
		noWrite(t, n, "message", "after an edit in other")
		wantFailed(t, h, k, Changed, true)
		h.cancel()
		h.runEnded()
	})
}

// other's recovery shows the message moved on to third: the edit waits for
// that room too (F1).
func TestMovedTwiceWaitsForTheLastRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Close()
		h.outbox()
		k, _ := editMine(h, base)
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"103","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"104","history_log_id":"1"},{"room_id":"third","title":"Third","log_id":"100","latest_log_id":"105","history_log_id":"1"}]}`)
		h.waitState(Live)
		third := n.Take("history", `{"room_id":"third"}`)
		resumeAhead(t, n, richSnap("102", "103", "other", "original"))
		other := n.Take("history", `{"room_id":"other"}`)
		n.Reply(other.ID, page("104", "104", false, "104", "1", richSnap("102", "104", "third", "original")))
		noWrite(t, n, "message", "third still recovering")
		n.Reply(third.ID, page("105", "105", false, "105", "1", richSnap("102", "105", "third", "theirs")))
		noWrite(t, n, "message", "after an edit in third")
		wantFailed(t, h, k, Changed, false)
		h.cancel()
		h.runEnded()
	})
}

// After a failed recovery of the message's room, a later one lets the edit
// go; an unconfirmed one past its 60 s fails as Expired (F2, N143, N4).
func TestN143_MovedSaveGoesOnAfterRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, _, other := movedOffline(t, editMine)
		n.ReplyError(other, -32603, "db down")
		noWrite(t, n, "message", "other's recovery failed")
		h.s.Retry("other")
		synctest.Wait()
		n.Reply(n.Take("history", `{"room_id":"other"}`).ID, othersNext())
		synctest.Wait()
		n.Take("message", `{"message_id":"102","room_id":"other"}`)
		h.cancel()
		h.runEnded()
	})
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedWritten(t, editServer, richSnap("102", "103", "other", "original"))
		n.ReplyError(other, -32603, "db down")
		synctest.Wait()
		time.Sleep(90 * time.Second)
		noWrite(t, n, "message", "other's recovery failed")
		h.s.Retry("other")
		synctest.Wait()
		n.Reply(n.Take("history", `{"room_id":"other"}`).ID, othersNext())
		noWrite(t, n, "message", "past the 60 s")
		wantFailed(t, h, k, Expired, true)
		h.cancel()
		h.runEnded()
	})
}

// The recovery of the queue's room failed while the message's still runs,
// and completes first when tried again: the wait counts for the 60 s all
// the same (F2).
func TestN143_WaitWithOwnRoomFailedExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := editMine(h, baseOf(t, h, 102))
		synctest.Wait()
		c.Take("message", "")
		c.Notify("message", richSnap("102", "103", "other", "original"))
		synctest.Wait()
		time.Sleep(45 * time.Second)
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", movedAhead)
		h.waitState(Live)
		general := n.Take("history", `{"room_id":"general"}`)
		other := n.Take("history", `{"room_id":"other"}`)
		n.ReplyError(general.ID, -32603, "db down")
		synctest.Wait()
		time.Sleep(20 * time.Second)
		h.s.Retry("general")
		synctest.Wait()
		resumeAhead(t, n, richSnap("102", "103", "other", "original"))
		noWrite(t, n, "message", "other still recovering")
		if e := h.entryOf(k); e.State != Unconfirmed {
			t.Fatalf("waiting: %+v", e)
		}
		n.Reply(other.ID, othersNext())
		noWrite(t, n, "message", "past the 60 s")
		wantFailed(t, h, k, Expired, true)
		h.cancel()
		h.runEnded()
	})
}

// Without edit, a save whose message's room failed is not taken as done
// from the snapshot held, though it has the edit's text (F3).
func TestN143_MovedSaveWithoutEditNotDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedWritten(t, guestServer, richSnap("102", "103", "other", "mine"))
		synctest.Wait()
		if e := h.entryOf(k); e.State != Unconfirmed {
			t.Fatalf("other still recovering: %+v", e)
		}
		n.ReplyError(other, -32603, "db down")
		noWrite(t, n, "message", "a server without edit")
		wantFailed(t, h, k, NoEdit, true)
		h.cancel()
		h.runEnded()
	})
}

// A message moved to a room that is not tracked: nothing more will come of
// it, so the edit goes as before (F1).
func TestMovedToUntrackedRoomSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Close()
		h.outbox()
		if _, err := editMine(h, base); err != nil {
			t.Fatal(err)
		}
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "103", "hidden", "original"))
		synctest.Wait()
		n.Take("message", `{"message_id":"102","room_id":"hidden"}`)
		h.cancel()
		h.runEnded()
	})
}

// A post in a room that is ready does not wait for another room (F5).
func TestPostNotHeldByAnotherRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, _ := movedOffline(t, editMine)
		h.s.DiscardSend(k)
		send(t, h, "general", "hello")
		takePost(t, n, "hello")
		h.cancel()
		h.runEnded()
	})
}

// stalledMoved is an edit with no reply for 30 s whose message another
// connection moved to other, which recovers again on the live connection;
// a retry was asked. It returns the edit's key and request, and other's.
func stalledMoved(t *testing.T) (h *harness, c *fakeserver.Conn, k uint64, edit, other string) {
	t.Helper()
	h, c = startEdit(t)
	k, _ = editMine(h, baseOf(t, h, 102))
	synctest.Wait()
	edit = c.Take("message", "").ID
	time.Sleep(StalledAfter)
	synctest.Wait()
	c.Notify("message", richSnap("102", "110", "other", "original"))
	if m := baseOf(t, h, 102); m.RoomID != "other" {
		t.Fatalf("message in %s, want other", m.RoomID)
	}
	c.Notify("room_update", `{"updated":[{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"120","history_log_id":"1"}]}`)
	synctest.Wait()
	other = c.Take("history", `{"room_id":"other"}`).ID
	h.s.RetrySend(k)
	noWrite(t, c, "message", "R, other still recovering")
	if e := h.entryOf(k); e.State != Sending {
		t.Fatalf("after R: %+v", e)
	}
	return h, c, k, edit, other
}

// A retry of a stalled save whose message's room still recovers leaves it as it
// is, so the reply to its first write still ends it; once the room is ready
// it is built again (F6).
func TestMovedStalledSaveKeepsItsReply(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c, k, edit, _ := stalledMoved(t)
			c.ReplyError(edit, proto.CodeDenied, "No")
			noWrite(t, c, "message", "refused")
			wantFailed(t, h, k, Rejected, false)
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("retry_after", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c, k, edit, other := stalledMoved(t)
			c.Send(`{"id":"` + edit + `","error":{"code":-32002,"message":"Slow down"}}`)
			synctest.Wait()
			c.Reply(other, page("120", "120", false, "120", "1", m("120", "120", "other")))
			noWrite(t, c, "message", "inside the server's delay")
			if e := h.entryOf(k); e.State != Queued || !e.RetryAt.After(time.Now()) {
				t.Fatalf("after retry_after: %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("room ready", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c, _, edit, other := stalledMoved(t)
			c.Reply(other, page("120", "120", false, "120", "1", m("120", "120", "other")))
			synctest.Wait()
			if f := c.Take("message", `{"message_id":"102","room_id":"other"}`); f.ID == edit {
				t.Fatalf("written again under the same id %s", f.ID)
			}
			h.cancel()
			h.runEnded()
		})
	})
}

// A delete waits the same way, though it sends no text: it is written with
// the room the message is in by then (F1).
func TestMovedDeleteWaitsForItsRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, _, other := movedOffline(t, func(h *harness, b store.Message) (uint64, error) {
			return h.s.DeleteMessage(b)
		})
		noWrite(t, n, "message", "other still recovering")
		n.Reply(other, page("104", "104", false, "104", "1", richSnap("102", "104", "other", "theirs")))
		synctest.Wait()
		n.Take("message", `{"message_id":"102","room_id":"other","deleted":true}`)
		h.cancel()
		h.runEnded()
	})
}

// A move or a delete whose snapshot held shows it applied has nothing left
// to send, so it ends once its queue's room is ready, whatever the room its
// message is in now does; the post behind it goes.
func TestMovedAppliedSaveIsDone(t *testing.T) {
	deleted := `{"message_id":"102","log_id":"103","room_id":"other","from":{"user_id":"guest_1"},"deleted":true}`
	for _, tc := range []struct {
		name, server, snap string
		do                 func(*harness, store.Message) (uint64, error)
	}{
		{"move", editServer, richSnap("102", "103", "other", "original"), func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "other") }},
		{"move, no edit", guestServer, richSnap("102", "103", "other", "original"), func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "other") }},
		{"delete", editServer, deleted, func(h *harness, b store.Message) (uint64, error) { return h.s.DeleteMessage(b) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				k, err := tc.do(h, baseOf(t, h, 102))
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				c.Take("message", "")
				c.Close()
				h.outbox()
				send(t, h, "general", "behind")
				n := h.srv.Accept()
				signInUser(t, n, tc.server, "guest_1", movedAhead)
				h.waitState(Live)
				n.ReplyError(n.Take("history", `{"room_id":"other"}`).ID, -32603, "db down")
				resumeAhead(t, n, tc.snap)
				synctest.Wait()
				for _, e := range h.outbox() {
					if e.Key == k {
						t.Fatalf("still there: %+v", e)
					}
				}
				takePost(t, n, "behind")
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// stalledIn is an edit with no reply for 30 s whose message has a newer
// snapshot, in room.
func stalledIn(t *testing.T, room string) (h *harness, c *fakeserver.Conn, k uint64, edit string) {
	t.Helper()
	h, c = startEdit(t)
	k, _ = editMine(h, baseOf(t, h, 102))
	synctest.Wait()
	edit = c.Take("message", "").ID
	time.Sleep(StalledAfter)
	synctest.Wait()
	c.Notify("message", richSnap("102", "110", room, "original"))
	synctest.Wait()
	return h, c, k, edit
}

// recoverAgain makes room recover again on the live connection, and returns
// its request.
func recoverAgain(c *fakeserver.Conn, room string) string {
	c.Notify("room_update", `{"updated":[{"room_id":"`+room+`","title":"R","log_id":"100","latest_log_id":"120","history_log_id":"1"}]}`)
	synctest.Wait()
	return c.Take("history", `{"room_id":"`+room+`"}`).ID
}

// A retry leaves a stalled save as it is, so that an error reply still ends it,
// while either of its two rooms recovers or failed to (F6).
func TestStalledSaveKeepsItsReplyByRoom(t *testing.T) {
	for _, tc := range []struct {
		name, in, recovers string
		fails              bool
	}{
		{"the message's room failed", "other", "other", true},
		{"the queue's room recovers", "other", "general", false},
		{"the queue's room failed", "other", "general", true},
		{"not moved, its room recovers", "general", "general", false},
		{"not moved, its room failed", "general", "general", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c, k, edit := stalledIn(t, tc.in)
				req := recoverAgain(c, tc.recovers)
				if tc.fails {
					c.ReplyError(req, -32603, "db down")
					synctest.Wait()
				}
				h.s.RetrySend(k)
				noWrite(t, c, "message", "after R")
				c.ReplyError(edit, proto.CodeDenied, "No")
				noWrite(t, c, "message", "refused")
				wantFailed(t, h, k, Rejected, false)
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// The message's room is left while a retry waits for it, which drops its
// messages: the save can't be checked, so its old params are not written.
func TestMovedStalledSaveRoomLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, k, _, _ := stalledMoved(t)
		c.Notify("room_update", `{"left":[{"room_id":"other"}]}`)
		noWrite(t, c, "message", "other left")
		wantFailed(t, h, k, Unavailable, true)
		h.cancel()
		h.runEnded()
	})
}

// A retry of a stalled save that waited for no room writes the same frame again,
// also when its message was dropped from the store meanwhile (F6, as today).
func TestStalledSaveTrimmedWrittenAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := editMine(h, baseOf(t, h, 102))
		synctest.Wait()
		edit := c.Take("message", "").ID
		time.Sleep(StalledAfter)
		c.Notify("room_update", `{"updated":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"108","history_log_id":"108"}]}`)
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(102); ok {
				t.Error("message 102 still held")
			}
		})
		h.s.RetrySend(k)
		synctest.Wait()
		if f := c.Take("message", ""); f.ID != edit {
			t.Fatalf("written under %s, want the same id %s", f.ID, edit)
		}
		h.cancel()
		h.runEnded()
	})
}

// A retry's wait on a failed recovery counts for the 60 s, as any save's does
// (N143, N4); a retry_after answer meanwhile says the first write did not
// run, so nothing expires (N113).
func TestN143_StalledSaveWaitExpires(t *testing.T) {
	for _, room := range []string{"general", "other"} {
		t.Run(room, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c, k, _ := stalledIn(t, room)
				c.ReplyError(recoverAgain(c, room), -32603, "db down")
				synctest.Wait()
				h.s.RetrySend(k)
				time.Sleep(50 * time.Second)
				noWrite(t, c, "message", "recovery failed")
				h.s.Retry(room)
				synctest.Wait()
				c.Reply(c.Take("history", `{"room_id":"`+room+`"}`).ID, page("120", "120", false, "120", "1", m("120", "120", room)))
				noWrite(t, c, "message", "past the 60 s")
				wantFailed(t, h, k, Expired, true)
				h.cancel()
				h.runEnded()
			})
		})
	}
	t.Run("retry_after", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c, k, edit := stalledIn(t, "other")
			c.ReplyError(recoverAgain(c, "other"), -32603, "db down")
			synctest.Wait()
			h.s.RetrySend(k)
			synctest.Wait()
			time.Sleep(50 * time.Second)
			c.Send(`{"id":"` + edit + `","error":{"code":-32002,"message":"Slow down"}}`)
			synctest.Wait()
			h.s.Retry("other")
			synctest.Wait()
			c.Reply(c.Take("history", `{"room_id":"other"}`).ID, page("120", "120", false, "120", "1", m("120", "120", "other")))
			synctest.Wait()
			time.Sleep(time.Minute)
			synctest.Wait()
			c.Take("message", `{"message_id":"102","room_id":"other"}`)
			h.cancel()
			h.runEnded()
		})
	})
}
