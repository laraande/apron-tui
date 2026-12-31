package client

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The save write of slice M3.5a1 (docs/briefs/M3.5a1.md; spec 4.4, 4.13;
// docs/DESIGN.md §5.4).

// editServer lists the edit capability, as guestServer does not.
const editServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","edit"],"title":"Fake"}`

// liveEdit signs guest_1 in on a server with edit, and completes both
// recoveries.
func liveEdit(h *harness, c *fakeserver.Conn) {
	h.t.Helper()
	signInUser(h.t, c, editServer, "guest_1", generalList)
	h.waitState(Live)
	recoverFirst(h.t, c)
	recoverFirst(h.t, c)
}

// generalAhead lists general with a head (103) beyond the 102 the session
// holds, so that its recovery resumes and reads the newer snapshot.
const generalAhead = `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"103","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`

// resumeAhead answers general's resume with the snapshots msgs, the newest
// being log 103.
func resumeAhead(t *testing.T, c *fakeserver.Conn, msgs ...string) {
	t.Helper()
	hr := c.Take("history", `{"room_id":"general"}`)
	c.Reply(hr.ID, page("103", "103", false, "103", "1", msgs...))
}

// richSnap is a snapshot with every field a save resubmits and the ones it
// must not: a body with a format, mentions, an embed and an unknown member,
// a reply_to, an ext, and a top-level key this client does not know.
func richSnap(id, log, room, text string) string {
	return `{"message_id":"` + id + `","log_id":"` + log + `","room_id":"` + room + `","from":{"user_id":"guest_1"},` +
		`"body":{"text":"` + text + `","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},` +
		`"reply_to":{"message_id":"90","log_id":"90","room_id":"` + room + `","from":{"user_id":"bob"},"body":{"text":"q"}},` +
		`"ext":{"irc":{"msgid":"a1"}},"foo":7}`
}

// baseOf is the store's snapshot of message id.
func baseOf(t *testing.T, h *harness, id store.LogID) store.Message {
	t.Helper()
	synctest.Wait()
	var m store.Message
	var ok bool
	inspect(h, func(s *store.Store) { m, ok = s.Message(id) })
	if !ok {
		t.Fatalf("message %d not held", id)
	}
	return m
}

// jsonEq reports whether two JSON values are the same value.
func jsonEq(t *testing.T, got []byte, want string) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("params %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(g, w)
}

// startEdit is a started session with a live connection and message 102
// (richSnap) in general.
func startEdit(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	liveEdit(h, c)
	c.Notify("message", richSnap("102", "102", "general", "original"))
	synctest.Wait()
	return h, c
}

// C1 (B8): an edit sends message_id, the snapshot's room_id, its body whole
// (format, mentions, embeds with their embed_id, unknown members) with text
// replaced, and a bare reply_to; no ext, even though the snapshot has one.
func TestSaveEditBuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, err := h.s.EditMessage(baseOf(t, h, 102), "edited", nil)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("message", "")
		want := `{"message_id":"102","room_id":"general","body":{"text":"edited","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`
		if !jsonEq(t, f.Params, want) {
			t.Fatalf("params %s\nwant %s", f.Params, want)
		}
		if e := h.entryOf(k); e.Method != proto.MethodMessage || e.Save == nil || e.Save.Kind != SaveEdit || e.Save.Message != 102 || e.Save.Text != "edited" || e.Post.Text != "" {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// C2 (B7): an edit with a mentions list replaces body.mentions, an empty
// list removes it, and none keeps the snapshot's.
func TestSaveEditMentions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mentions *[]string
		want     string
	}{
		{"kept", nil, `"mentions":["bob"],`},
		{"replaced", &[]string{"carol", "dan"}, `"mentions":["carol","dan"],`},
		{"removed", &[]string{}, ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				if _, err := h.s.EditMessage(baseOf(t, h, 102), "edited", tc.mentions); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("message", "")
				want := `{"message_id":"102","room_id":"general","body":{"text":"edited","format":"markdown",` + tc.want + `"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`
				if !jsonEq(t, f.Params, want) {
					t.Fatalf("params %s\nwant %s", f.Params, want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C3 (B8): a move sends the destination's room_id with the snapshot's body
// and bare reply_to; a delete sends message_id, room_id, the bare reply_to
// and deleted: true, no body; neither sends ext.
func TestSaveMoveDeleteBuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		if _, err := h.s.MoveMessage(baseOf(t, h, 102), "other"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("message", "")
		want := `{"message_id":"102","room_id":"other","body":{"text":"original","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`
		if !jsonEq(t, f.Params, want) {
			t.Fatalf("move params %s\nwant %s", f.Params, want)
		}
		c.Reply(f.ID, `{"message_id":"102"}`)
		// The move's snapshot, then a delete from the room it is in.
		c.Notify("message", strings.Replace(richSnap("102", "103", "other", "original"), `"foo":7`, `"prev_room_id":"general"`, 1))
		synctest.Wait()
		if _, err := h.s.DeleteMessage(baseOf(t, h, 102)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		g := c.Take("message", "")
		want = `{"message_id":"102","room_id":"other","reply_to":{"message_id":"90"},"deleted":true}`
		if !jsonEq(t, g.Params, want) {
			t.Fatalf("delete params %s\nwant %s", g.Params, want)
		}
		h.cancel()
		h.runEnded()
	})
}

// C4 (B8, N172): a top-level key of the snapshot this client does not know
// is not sent, and neither are the keys that are not client fields.
func TestN172_UnknownTopLevelKeyNotSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"general","from":{"user_id":"guest_1"},"body":{"text":"x"},"foo":7,"prev_log_id":"1","ext":{"a":1},"deleted_by":"bob"}`)
		synctest.Wait()
		if _, err := h.s.EditMessage(baseOf(t, h, 103), "y", nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f := c.Take("message", "")
		var got map[string]json.RawMessage
		if err := json.Unmarshal(f.Params, &got); err != nil {
			t.Fatal(err)
		}
		keys := []string{}
		for k := range got {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"body", "message_id", "room_id"}) {
			t.Fatalf("keys %v in %s", keys, f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// C6 (B3, V-P-6): a save whose intended state holds is done with nothing
// sent and no failure: an edit to the text the snapshot has (and the
// mentions, when it sets them), a delete of a tombstone, a move to the
// room the message is in.
func TestSaveHolds(t *testing.T) {
	for _, tc := range []struct {
		name string
		save func(h *harness, base store.Message) (uint64, error)
		sent bool
	}{
		{"edit to the same text", func(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "original", nil) }, false},
		{"edit, the same mentions", func(h *harness, b store.Message) (uint64, error) {
			return h.s.EditMessage(b, "original", &[]string{"bob"})
		}, false},
		{"edit, other mentions", func(h *harness, b store.Message) (uint64, error) {
			return h.s.EditMessage(b, "original", &[]string{"carol"})
		}, true},
		{"edit, mentions removed", func(h *harness, b store.Message) (uint64, error) {
			return h.s.EditMessage(b, "original", &[]string{})
		}, true},
		{"edit, not exactly", func(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "Original", nil) }, true},
		{"move to its room", func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "general") }, false},
		{"move elsewhere", func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "other") }, true},
		{"delete", func(h *harness, b store.Message) (uint64, error) { return h.s.DeleteMessage(b) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				k, err := tc.save(h, baseOf(t, h, 102))
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f, wrote := c.TryTake("message", "")
				if wrote != tc.sent {
					t.Fatalf("sent %v (%s), want %v", wrote, f.Raw, tc.sent)
				}
				if wrote {
					c.Reply(f.ID, `{"message_id":"102"}`)
				}
				for _, e := range h.outbox() {
					if e.Key == k {
						t.Fatalf("still in the outbox: %+v", e)
					}
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
	// A delete of a tombstone.
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Notify("message", `{"message_id":"102","log_id":"103","room_id":"general","from":{"user_id":"guest_1"},"deleted":true}`)
		synctest.Wait()
		k, _ := h.s.DeleteMessage(base)
		synctest.Wait()
		noWrite(t, c, "message", "a tombstone already")
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// offlineSaves drops the connection, makes the three saves of message 102
// while it is down, and signs in again with a resume of general that brings
// the snapshot snap (newer than the base) before the saves are checked. It
// returns the keys of the edit, the delete and the move.
func offlineSaves(t *testing.T, h *harness, c *fakeserver.Conn, snap string) (*fakeserver.Conn, uint64, uint64, uint64) {
	t.Helper()
	base := baseOf(t, h, 102)
	c.Close()
	h.outbox()
	ke, err := h.s.EditMessage(base, "mine", nil)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := h.s.DeleteMessage(base)
	km, _ := h.s.MoveMessage(base, "other")
	n := h.srv.Accept()
	signInUser(t, n, editServer, "guest_1", generalAhead)
	h.waitState(Live)
	resumeAhead(t, n, snap)
	return n, ke, kd, km
}

// C5, C7 (B4, P-M2): a save queued offline, whose message got a newer
// snapshot with another text: the edit is not sent and fails Changed; the
// delete and the move are sent, built from the newer snapshot.
func TestSaveChangedMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		// The newer snapshot has no reply_to, so that the delete's params
		// show which snapshot it was built from.
		newer := noReplyTo(strings.Replace(richSnap("102", "103", "general", "theirs"), `"mentions":["bob"]`, `"mentions":["carol"]`, 1))
		n, ke, kd, km := offlineSaves(t, h, c, newer)
		synctest.Wait()
		e := h.entryOf(ke)
		if e.State != Failed || e.Failure == nil || e.Failure.Cause != Changed || e.MayBePosted {
			t.Fatalf("edit: %+v", e)
		}
		// The queue's head failed: the delete and the move wait behind it.
		h.s.DiscardSend(ke)
		synctest.Wait()
		f := n.Take("message", "")
		if !jsonEq(t, f.Params, `{"message_id":"102","room_id":"general","deleted":true}`) {
			t.Fatalf("delete %s", f.Params)
		}
		n.Reply(f.ID, `{"message_id":"102"}`)
		synctest.Wait()
		g := n.Take("message", "")
		if !jsonEq(t, g.Params, `{"message_id":"102","room_id":"other","body":{"text":"theirs","format":"markdown","mentions":["carol"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}}}`) {
			t.Fatalf("move %s", g.Params)
		}
		n.Reply(g.ID, `{"message_id":"102"}`)
		for _, e := range h.outbox() {
			if e.Key == kd || e.Key == km {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
	// The move, built from the newer snapshot: its body is theirs.
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Close()
		h.outbox()
		if _, err := h.s.MoveMessage(base, "other"); err != nil {
			t.Fatal(err)
		}
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "103", "general", "theirs"))
		synctest.Wait()
		f := n.Take("message", "")
		if !jsonEq(t, f.Params, `{"message_id":"102","room_id":"other","body":{"text":"theirs","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`) {
			t.Fatalf("move %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// C8 (B4, N171): an edit or a move whose message was deleted meanwhile
// fails Changed and is not sent, so a save never brings it back; a delete
// is done.
func TestN171_SaveOfDeletedFailsChanged(t *testing.T) {
	tomb := `{"message_id":"102","log_id":"103","room_id":"general","from":{"user_id":"guest_1"},"deleted":true}`
	for _, tc := range []struct {
		name string
		do   func(h *harness, b store.Message) (uint64, error)
		fail bool
	}{
		{"edit", func(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "mine", nil) }, true},
		{"move", func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "other") }, true},
		{"delete", func(h *harness, b store.Message) (uint64, error) { return h.s.DeleteMessage(b) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				base := baseOf(t, h, 102)
				c.Close()
				h.outbox()
				k, err := tc.do(h, base)
				if err != nil {
					t.Fatal(err)
				}
				n := h.srv.Accept()
				signInUser(t, n, editServer, "guest_1", generalAhead)
				h.waitState(Live)
				resumeAhead(t, n, tomb)
				synctest.Wait()
				noWrite(t, n, "message", "a tombstone")
				if tc.fail {
					// The edit stays; the move ends (F1).
					if e := h.failedEntry(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != Changed {
						t.Fatalf("entry %+v", e)
					}
				} else if len(h.refused) != 0 || !h.isGone(k) {
					t.Fatalf("the delete is not done: %+v %+v", h.ob, h.refused)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C9 (V-P-6, B3): an edit written, the connection dropped before its
// result, the server having applied it: after the room's recovery the
// entry is done, nothing is sent again and no failure shows.
func TestSaveLostResultDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.Take("message", "")
		if e := h.entryOf(k); e.State != Sending {
			t.Fatalf("written: %+v", e)
		}
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "103", "general", "mine"))
		synctest.Wait()
		noWrite(t, n, "message", "the edit holds")
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// C10 (B5): a save whose message the session does not hold fails
// Unavailable and is not sent.
func TestSaveUnavailable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		ghost := baseOf(t, h, 102)
		ghost.ID, ghost.Log = 555, 555
		for name, do := range map[string]func() (uint64, error){
			"edit":   func() (uint64, error) { return h.s.EditMessage(ghost, "x", nil) },
			"move":   func() (uint64, error) { return h.s.MoveMessage(ghost, "other") },
			"delete": func() (uint64, error) { return h.s.DeleteMessage(ghost) },
		} {
			k, err := do()
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			noWrite(t, c, "message", name)
			e := h.failedEntry(k) // the move and the delete end (F1)
			if e.State != Failed || e.Failure == nil || e.Failure.Cause != Unavailable || e.MayBePosted {
				t.Fatalf("%s: %+v", name, e)
			}
			nextGoes(t, h, c)
			h.s.DiscardSend(k)
		}
		h.cancel()
		h.runEnded()
	})
}

// C11 (B6): a save is never written to a connection whose server frame
// lacks edit: queued, it fails NoEdit; written on an earlier connection and
// unanswered, it fails NoEdit marked as maybe posted.
func TestSaveNeedsEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		kw, _ := h.s.EditMessage(base, "written", nil)
		synctest.Wait()
		c.Take("message", "")
		c.Close()
		h.outbox()
		kq, _ := h.s.EditMessage(base, "queued", nil)
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "102", "general", "original"))
		synctest.Wait()
		noWrite(t, n, "message", "a server without edit")
		w := h.entryOf(kw)
		if w.State != Failed || w.Failure == nil || w.Failure.Cause != NoEdit || !w.MayBePosted {
			t.Fatalf("written: %+v", w)
		}
		// The failed head holds its queue; the user discards it, and the
		// queued one is the head.
		h.s.DiscardSend(kw)
		synctest.Wait()
		noWrite(t, n, "message", "a server without edit, again")
		q := h.entryOf(kq)
		if q.State != Failed || q.Failure == nil || q.Failure.Cause != NoEdit || q.MayBePosted {
			t.Fatalf("queued: %+v", q)
		}
		if got := NoEdit.String(); got != "no edit" {
			t.Fatalf("String %q", got)
		}
		h.cancel()
		h.runEnded()
	})
	// Written and applied, its result lost: the resume shows it done, and
	// it ends with no failure, though the server lacks edit (found by the
	// code review).
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "written", nil)
		synctest.Wait()
		c.Take("message", "")
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "103", "general", "written"))
		synctest.Wait()
		noWrite(t, n, "message", "a server without edit")
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("done, still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
	// Its only write answered retry_after, which did not run (N113): it
	// fails NoEdit not marked as maybe posted (found by the code review).
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "written", nil)
		synctest.Wait()
		f := c.Take("message", "")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow down"}}`)
		synctest.Wait()
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "102", "general", "original"))
		time.Sleep(MinRetryAfter)
		synctest.Wait()
		noWrite(t, n, "message", "a server without edit")
		if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != NoEdit || e.MayBePosted {
			t.Fatalf("after retry_after: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// C12 (B2): a save waits behind the unsent posts of the room the message is
// in; a move waits in its source room's queue.
func TestSaveQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		pk := send(t, h, "general", "first")
		po := send(t, h, "other", "elsewhere")
		k, _ := h.s.MoveMessage(base, "other")
		synctest.Wait()
		p := takePost(t, c, "first")
		q := takePost(t, c, "elsewhere")
		noWrite(t, c, "message", "behind the room's unsent post")
		// Its row is routed by its source room (From), not by the
		// destination.
		if e := h.entryOf(k); e.State != Queued || e.Save == nil || e.Save.From != "general" || e.Save.Room != "other" {
			t.Fatalf("entry %+v", e)
		}
		// The move is not behind other's post: it is in general's queue.
		c.Reply(q.ID, `{"message_id":"104"}`)
		synctest.Wait()
		noWrite(t, c, "message", "still behind general's post")
		c.Reply(p.ID, `{"message_id":"105"}`)
		synctest.Wait()
		f := c.Take("message", `{"message_id":"102"}`)
		if !jsonEq(t, f.Params, `{"message_id":"102","room_id":"other","body":{"text":"original","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`) {
			t.Fatalf("move %s", f.Params)
		}
		_, _ = pk, po
		h.cancel()
		h.runEnded()
	})
}

// C13 (B1): the server's error fails the save as a post (Rejected,
// TooLarge); a retry builds it from the current state, a discard takes it
// out, and a result ends it with no event of its own.
func TestSaveFailsAsPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		k, _ := h.s.EditMessage(base, "mine", nil)
		synctest.Wait()
		f := c.Take("message", "")
		c.ReplyError(f.ID, proto.CodeDenied, "Only the author may edit")
		e := h.entryOf(k)
		if e.State != Failed || e.Failure == nil || e.Failure.Cause != Rejected || e.Failure.Err == nil || e.Failure.Err.Message != "Only the author may edit" {
			t.Fatalf("rejected: %+v", e)
		}
		// A retry: built again from the current state, under a new id.
		c.Notify("message", strings.Replace(richSnap("102", "103", "general", "original"), `"zz":{"k":1}`, `"zz":{"k":2}`, 1))
		synctest.Wait()
		h.s.RetrySend(k)
		synctest.Wait()
		g := c.Take("message", "")
		if g.ID == f.ID || !jsonEq(t, g.Params, `{"message_id":"102","room_id":"general","body":{"text":"mine","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":2}},"reply_to":{"message_id":"90"}}`) {
			t.Fatalf("retry %s (id %s, was %s)", g.Params, g.ID, f.ID)
		}
		c.ReplyError(g.ID, proto.CodeTooLarge, "too large")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != TooLarge {
			t.Fatalf("too large: %+v", e)
		}
		if out, ok := h.s.DiscardSend(k); !ok || out.Save == nil {
			t.Fatalf("discard: %+v %v", out, ok)
		}
		// A result ends the next one, with no event of its own.
		k2, _ := h.s.DeleteMessage(baseOf(t, h, 102))
		synctest.Wait()
		d := c.Take("message", "")
		c.Reply(d.ID, `{"message_id":"102"}`)
		for _, e := range h.outbox() {
			if e.Key == k2 {
				t.Fatalf("after the result: %+v", e)
			}
		}
		if len(h.commands)+len(h.roomSets)+len(h.members)+len(h.names) != 0 {
			t.Fatalf("an end event of its own: %+v %+v %+v %+v", h.commands, h.roomSets, h.members, h.names)
		}
		h.cancel()
		h.runEnded()
	})
}

// Refused when asked for: no message, no text, a bad room, a frame over the
// limit.
func TestSaveRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := startEdit(t)
		base := baseOf(t, h, 102)
		if _, err := h.s.EditMessage(store.Message{}, "x", nil); !errors.Is(err, ErrNoBase) {
			t.Errorf("no base: %v", err)
		}
		if _, err := h.s.EditMessage(base, "", nil); !errors.Is(err, ErrEmptyPost) {
			t.Errorf("no text: %v", err)
		}
		if _, err := h.s.MoveMessage(base, "a b"); !errors.Is(err, ErrBadRoomID) {
			t.Errorf("bad room: %v", err)
		}
		var tl *proto.TooLargeError
		if _, err := h.s.EditMessage(base, strings.Repeat("x", proto.MaxFrameSize), nil); !errors.As(err, &tl) {
			t.Errorf("too large: %v", err)
		}
		h.cancel()
		h.runEnded()
	})
}

// C16: building a save from arbitrary snapshot bytes never panics, the
// params are valid JSON, and never hold ext or a key that is no client
// field.
func FuzzSaveBuild(f *testing.F) {
	f.Add(richSnap("102", "102", "general", "original"))
	f.Add(`{"message_id":"1","log_id":"1","deleted":true}`)
	f.Add(`{"message_id":"1","log_id":"1","body":null,"reply_to":null,"ext":null}`)
	f.Add(`{"message_id":"1","log_id":"1","body":{"text":null,"mentions":null,"embeds":[null]}}`)
	f.Add(`{"message_id":"1","log_id":"1","body":[1],"reply_to":{"message_id":"x"}}`)
	f.Add(`{"message_id":"1","log_id":"1","body":{"ext":1,"text":"a"},"ext":{"a":1},"foo":1}`)
	f.Add(`{"message_id":"1","log_id":"1","body":{"text":"a","format":7,"mentions":["x"]}}`)
	f.Add(`{"message_id":"1","log_id":"1","body":{"text":"\ud800","embeds":[{"og":{"title":"\ud800"}}],"zz":"\udc00"}}`)
	f.Fuzz(func(t *testing.T, raw string) {
		var head struct {
			MessageID string `json:"message_id"`
			LogID     string `json:"log_id"`
		}
		_ = json.Unmarshal([]byte(raw), &head)
		id, err1 := proto.ParseLogID(head.MessageID)
		lg, err2 := proto.ParseLogID(head.LogID)
		if err1 != nil || err2 != nil {
			return
		}
		base := store.Message{ID: id, Log: lg, RoomID: "general", Raw: []byte(raw)}
		for _, kind := range []SaveKind{SaveEdit, SaveMove, SaveDelete} {
			w, err := newSave(kind, base)
			if errors.Is(err, ErrNoBase) && kind != SaveDelete {
				// A body that does not decode whole: refused, never sent
				// cut down.
				if json.Unmarshal([]byte(raw), new(any)) == nil {
					if _, ok := readSnap(base.Raw); ok {
						t.Fatalf("%s: refused, but it decodes", raw)
					}
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			w.text, w.dest = "t", "other"
			b, err := proto.EncodeRequest("id", proto.MethodMessage, w.build(nil))
			var tl *proto.TooLargeError
			if errors.As(err, &tl) {
				continue
			}
			if err != nil {
				// A base readSnap takes encodes again (found by the second
				// code review).
				t.Fatalf("%s: %v", raw, err)
			}
			var fr struct {
				Params map[string]json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(b, &fr); err != nil {
				t.Fatalf("invalid JSON %s: %v", b, err)
			}
			for k := range fr.Params {
				switch k {
				case "message_id", "room_id", "body", "reply_to", "deleted":
				default:
					t.Fatalf("%s: key %q in %s", raw, k, b)
				}
			}
			if kind == SaveDelete {
				if _, ok := fr.Params["body"]; ok {
					t.Fatalf("a delete with a body: %s", b)
				}
			}
		}
	})
}

// A snapshot whose body does not decode whole (json/v2 fills the body up to
// the bad member) is no base for an edit or a move: its body would be sent
// cut down, and the save would remove the rest (§4.4). The save is refused;
// a delete sends no body and is made (found by the code review).
func TestSaveUndecodableBodyRefused(t *testing.T) {
	raw := `{"message_id":"102","log_id":"102","room_id":"general","body":{"text":"a","format":7,"mentions":["bob"]}}`
	base := store.Message{ID: 102, Log: 102, RoomID: "general", Raw: []byte(raw)}
	for _, kind := range []SaveKind{SaveEdit, SaveMove} {
		if _, err := newSave(kind, base); !errors.Is(err, ErrNoBase) {
			t.Errorf("kind %d: %v, want ErrNoBase", kind, err)
		}
	}
	if _, err := newSave(SaveDelete, base); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// noReplyTo is snap without its reply_to member.
func noReplyTo(snap string) string {
	i := strings.Index(snap, `"reply_to":`)
	j := strings.Index(snap, `"ext":`)
	return snap[:i] + snap[j:]
}

// A save written and not confirmed (the connection dropped, or a
// retry_after answer) is built again under a new id when the latest
// snapshot is newer than the one it was built from, so that its old params
// do not undo another connection's change (§4.4: a save replaces every
// client field; §1.2: new params are a new operation). With no newer
// snapshot it goes again unchanged, under its id (N141). Found by the code
// and spec reviews.
func TestSaveStaleParamsRebuilt(t *testing.T) {
	newerBody := strings.Replace(richSnap("102", "103", "general", "original"), `"mentions":["bob"]`, `"mentions":["carol"]`, 1)
	for _, tc := range []struct {
		name  string
		do    func(h *harness, b store.Message) (uint64, error)
		newer string // "": no newer snapshot
		want  string
	}{
		{"edit", func(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "mine", nil) }, newerBody,
			`{"message_id":"102","room_id":"general","body":{"text":"mine","format":"markdown","mentions":["carol"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`},
		{"move", func(h *harness, b store.Message) (uint64, error) { return h.s.MoveMessage(b, "other") }, richSnap("102", "103", "general", "theirs"),
			`{"message_id":"102","room_id":"other","body":{"text":"theirs","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`},
		{"delete", func(h *harness, b store.Message) (uint64, error) { return h.s.DeleteMessage(b) }, noReplyTo(richSnap("102", "103", "general", "theirs")),
			`{"message_id":"102","room_id":"general","deleted":true}`},
		{"unchanged", func(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "mine", nil) }, "", ""},
	} {
		t.Run(tc.name+"/unconfirmed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				if _, err := tc.do(h, baseOf(t, h, 102)); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("message", "")
				c.Close()
				h.outbox()
				n := h.srv.Accept()
				signInUser(t, n, editServer, "guest_1", generalAhead)
				h.waitState(Live)
				if tc.newer == "" {
					resumeAhead(t, n, richSnap("102", "102", "general", "original"))
				} else {
					resumeAhead(t, n, tc.newer)
				}
				synctest.Wait()
				g := n.Take("message", "")
				if tc.newer == "" {
					if g.ID != f.ID || string(g.Params) != string(f.Params) {
						t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
					}
				} else if g.ID == f.ID || !jsonEq(t, g.Params, tc.want) {
					t.Fatalf("sent again as %s %s (was %s)\nwant a new id and %s", g.ID, g.Params, f.ID, tc.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
		t.Run(tc.name+"/retry_after", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startEdit(t)
				if _, err := tc.do(h, baseOf(t, h, 102)); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("message", "")
				c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow down"}}`)
				if tc.newer != "" {
					c.Notify("message", tc.newer)
				}
				synctest.Wait()
				time.Sleep(MinRetryAfter)
				synctest.Wait()
				g := c.Take("message", "")
				if tc.newer == "" {
					if g.ID != f.ID || string(g.Params) != string(f.Params) {
						t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
					}
				} else if g.ID == f.ID || !jsonEq(t, g.Params, tc.want) {
					t.Fatalf("sent again as %s %s (was %s)\nwant a new id and %s", g.ID, g.Params, f.ID, tc.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// A second edit of a message made while the user's first edit of it waits
// is not failed as changed meanwhile by the snapshot the first one makes:
// both are based on the snapshot the user saw (found by the code review).
func TestSaveEditAfterOwnEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		c.Close()
		h.outbox()
		ka, _ := h.s.EditMessage(base, "A", nil)
		kb, _ := h.s.EditMessage(base, "B", nil)
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "102", "general", "original"))
		synctest.Wait()
		a := n.Take("message", "")
		n.Notify("message", richSnap("102", "103", "general", "A"))
		n.Reply(a.ID, `{"message_id":"102"}`)
		synctest.Wait()
		b, ok := n.TryTake("message", `{"body":{"text":"B"}}`)
		if !ok {
			t.Fatalf("the second edit not sent: %+v", h.outbox())
		}
		n.Reply(b.ID, `{"message_id":"102"}`)
		for _, e := range h.outbox() {
			if e.Key == ka || e.Key == kb {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// An earlier edit of the message that failed is no base for the next one:
// the next edit, made from the snapshot, is judged against that snapshot's
// text, so a newer snapshot that changes only the mentions is no change
// (found by the re-check of the fixes).
func TestSaveEditAfterFailedEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		ka, _ := h.s.EditMessage(base, "A", nil)
		synctest.Wait()
		a := c.Take("message", "")
		c.ReplyError(a.ID, proto.CodeDenied, "no")
		if e := h.entryOf(ka); e.State != Failed || e.Failure == nil || e.Failure.Cause != Rejected {
			t.Fatalf("first edit: %+v", e)
		}
		kb, _ := h.s.EditMessage(baseOf(t, h, 102), "B", nil)
		c.Notify("message", strings.Replace(richSnap("102", "103", "general", "original"), `"mentions":["bob"]`, `"mentions":["carol"]`, 1))
		synctest.Wait()
		h.s.DiscardSend(ka)
		synctest.Wait()
		b, ok := c.TryTake("message", `{"body":{"text":"B"}}`)
		if !ok {
			t.Fatalf("the second edit not sent: %+v", h.entryOf(kb))
		}
		c.Reply(b.ID, `{"message_id":"102"}`)
		h.cancel()
		h.runEnded()
	})
}

// An edit made from a newer snapshot while an earlier edit of the message
// is still unconfirmed: the snapshot the earlier one makes is no change
// for it (found by the re-check of the fixes).
func TestSaveEditAfterOwnEditNewerBase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		ka, _ := h.s.EditMessage(baseOf(t, h, 102), "A", nil)
		synctest.Wait()
		a := c.Take("message", "")
		c.Notify("message", strings.Replace(richSnap("102", "103", "general", "original"), `"mentions":["bob"]`, `"mentions":["carol"]`, 1))
		kb, _ := h.s.EditMessage(baseOf(t, h, 102), "B", nil)
		c.Notify("message", richSnap("102", "104", "general", "A"))
		c.Reply(a.ID, `{"message_id":"102"}`)
		synctest.Wait()
		b, ok := c.TryTake("message", `{"body":{"text":"B"}}`)
		if !ok {
			t.Fatalf("the second edit not sent: %+v", h.outbox())
		}
		c.Reply(b.ID, `{"message_id":"102"}`)
		for _, e := range h.outbox() {
			if e.Key == ka || e.Key == kb {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// check, on a latest snapshot whose body does not decode whole: an edit
// and a move are unavailable, since their body would be sent cut down; a
// delete, which sends no body, is sent. The session drops such a message
// before the store (messageFrame, applyMessage), so only the store can hold
// one (found by the re-check of the fixes).
func TestSaveCheckLatestUndecodable(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	st.store.ApplyMessage([]byte(`{"message_id":"102","log_id":"103","room_id":"general","from":{"user_id":"guest_1"},"body":{"text":"a","format":7}}`))
	if m, ok := st.store.Message(102); !ok || m.Log != 103 {
		t.Fatalf("not held: %+v %v", m, ok)
	}
	for _, c := range []struct {
		w    saveWrite
		want verdict
	}{
		{saveWrite{kind: SaveEdit, id: 102, baseLog: 102, baseText: "a", text: "x", room: "general"}, unavailable},
		{saveWrite{kind: SaveMove, id: 102, baseLog: 102, room: "general", dest: "other"}, unavailable},
		{saveWrite{kind: SaveDelete, id: 102, baseLog: 102, room: "general"}, sendIt},
	} {
		if got := c.w.check(st); got != c.want {
			t.Errorf("kind %d: %v, want %v", c.w.kind, got, c.want)
		}
	}
}

// A snapshot whose embed or unknown body member holds a lone surrogate
// escape or invalid UTF-8, which decoding keeps as raw bytes (N29), is no
// base for an edit or a move: its body cannot be encoded in a request. The
// save is refused when asked for, and check finds it unavailable when the
// latest snapshot is one; a delete, which sends no body, is made (found by
// the second code review).
func TestSaveBodyNotEncodable(t *testing.T) {
	for name, body := range map[string]string{
		"embed surrogate": `{"text":"a","embeds":[{"kind":"og","og":{"title":"\ud800"}}]}`,
		"unknown invalid": "{\"text\":\"a\",\"zz\":\"\xff\"}",
	} {
		raw := `{"message_id":"102","log_id":"103","room_id":"general","from":{"user_id":"guest_1"},"body":` + body + `}`
		base := store.Message{ID: 102, Log: 103, RoomID: "general", Raw: []byte(raw)}
		for _, kind := range []SaveKind{SaveEdit, SaveMove} {
			if _, err := newSave(kind, base); !errors.Is(err, ErrNoBase) {
				t.Errorf("%s, kind %d: %v, want ErrNoBase", name, kind, err)
			}
		}
		if _, err := newSave(SaveDelete, base); err != nil {
			t.Errorf("%s, delete: %v", name, err)
		}
		st := &sessionState{store: store.New(store.Config{})}
		st.store.ApplyMessage([]byte(raw))
		if m, ok := st.store.Message(102); !ok || m.Log != 103 {
			t.Fatalf("%s: not held: %+v %v", name, m, ok)
		}
		for _, c := range []struct {
			w    saveWrite
			want verdict
		}{
			{saveWrite{kind: SaveEdit, id: 102, baseLog: 102, baseText: "a", text: "x", room: "general"}, unavailable},
			{saveWrite{kind: SaveMove, id: 102, baseLog: 102, room: "general", dest: "other"}, unavailable},
			{saveWrite{kind: SaveDelete, id: 102, baseLog: 102, room: "general"}, sendIt},
		} {
			if got := c.w.check(st); got != c.want {
				t.Errorf("%s, kind %d: %v, want %v", name, c.w.kind, got, c.want)
			}
		}
	}
}

// A retry of a stalled save whose message has a newer snapshot than the one it
// was built from is no rewrite of its old params, which would undo that
// change (§4.4): it is checked, and built again under a new id; found done,
// it ends with nothing sent (found by the second code review).
func TestSaveStalledRewriteRebuilt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		f := c.Take("message", "")
		time.Sleep(StalledAfter)
		synctest.Wait()
		if e := h.entryOf(k); !e.Stalled {
			t.Fatalf("not stalled: %+v", e)
		}
		// Another client moves 102 to other.
		c.Notify("message", richSnap("102", "110", "other", "original"))
		synctest.Wait()
		h.s.RetrySend(k)
		synctest.Wait()
		g := c.Take("message", "")
		want := `{"message_id":"102","room_id":"other","body":{"text":"mine","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}},"reply_to":{"message_id":"90"}}`
		if g.ID == f.ID || !jsonEq(t, g.Params, want) {
			t.Fatalf("written again as %s %s (was %s)\nwant a new id and %s", g.ID, g.Params, f.ID, want)
		}
		c.Reply(g.ID, `{"message_id":"102"}`)
		h.cancel()
		h.runEnded()
	})
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		synctest.Wait()
		c.Take("message", "")
		time.Sleep(StalledAfter)
		synctest.Wait()
		// Applied; its result is slow.
		c.Notify("message", richSnap("102", "110", "general", "mine"))
		synctest.Wait()
		h.s.RetrySend(k)
		synctest.Wait()
		noWrite(t, c, "message", "the edit holds")
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("done, still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// An edit made while an earlier edit of the message is failed for good
// reason (its answer unknown, so it holds): a retry of the earlier one sends
// it ahead of this one, and the snapshot it makes is no change meanwhile for
// this one (found by the second code review).
func TestSaveEditAfterFailedEditRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		base := baseOf(t, h, 102)
		ka, _ := h.s.EditMessage(base, "A", nil)
		synctest.Wait()
		c.Send(`{"id":"` + c.Take("message", "").ID + `","error":"not an object"}`)
		if e := h.entryOf(ka); e.State != Failed || e.HoldsNothing {
			t.Fatalf("first edit: %+v", e)
		}
		kb, _ := h.s.EditMessage(baseOf(t, h, 102), "B", nil)
		synctest.Wait()
		h.s.RetrySend(ka)
		synctest.Wait()
		a2 := c.Take("message", `{"body":{"text":"A"}}`)
		c.Notify("message", richSnap("102", "110", "general", "A"))
		c.Reply(a2.ID, `{"message_id":"102"}`)
		synctest.Wait()
		b, ok := c.TryTake("message", `{"body":{"text":"B"}}`)
		if !ok {
			t.Fatalf("the second edit not sent: %+v", h.entryOf(kb))
		}
		c.Reply(b.ID, `{"message_id":"102"}`)
		h.cancel()
		h.runEnded()
	})
}

// N142: an edit that sets mentions, applied with the server's own form of
// them and its result lost, is not changed meanwhile: the snapshot holds
// its text. It is sent again (found by the second code review).
func TestN142_EditMentionsNormalizedNotChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "mine", &[]string{"bob", "bob"})
		synctest.Wait()
		c.Take("message", "")
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, editServer, "guest_1", generalAhead)
		h.waitState(Live)
		resumeAhead(t, n, richSnap("102", "103", "general", "mine"))
		synctest.Wait()
		g, ok := n.TryTake("message", `{"body":{"text":"mine"}}`)
		if !ok {
			t.Fatalf("not sent again: %+v", h.entryOf(k))
		}
		n.Reply(g.ID, `{"message_id":"102"}`)
		synctest.Wait()
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("still in the outbox: %+v", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// generalAhead104 is generalAhead with a head of 104.
const generalAhead104 = `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"104","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`

// A save on a connection without edit, in a room whose recovery failed:
// the store is from before the drop, so step 1 does not read it; the save
// fails NoEdit, maybe posted, and is not ended as done (N143, B6; found by
// the second code review).
func TestN143_SaveWithoutEditNotDoneOnFailedRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, _ := h.s.EditMessage(baseOf(t, h, 102), "written", nil)
		synctest.Wait()
		c.Take("message", "")
		c.Notify("message", richSnap("102", "103", "general", "written"))
		synctest.Wait()
		c.Close()
		h.outbox()
		n := h.srv.Accept()
		signInUser(t, n, guestServer, "guest_1", generalAhead104)
		h.waitState(Live)
		hr := n.Take("history", `{"room_id":"general"}`)
		n.ReplyError(hr.ID, -32603, "db down")
		synctest.Wait()
		noWrite(t, n, "message", "a server without edit")
		e := h.entryOf(k)
		if e.State != Failed || e.Failure == nil || e.Failure.Cause != NoEdit || !e.MayBePosted {
			t.Fatalf("on a failed recovery: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}
