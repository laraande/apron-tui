package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// threadBehind queues a thread of general, behind what waits there, and
// reports whether it is written with nothing discarded first.
func threadBehind(t *testing.T, h *harness, c *fakeserver.Conn) bool {
	t.Helper()
	if _, err := h.s.CreateRoom(NewRoom{Parent: "general", RoomFields: RoomFields{Title: new("pager rota")}}); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	_, ok := c.TryTake("room_set", `{"parent_room_id":"general"}`)
	return ok
}

// A move, a deletion or a reaction that the server refuses ends there: its
// entry leaves the outbox, and the room's next write goes without a discard.
func TestRefusedActionEnds(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		do           func(h *harness) (uint64, error)
	}{
		{"move", "message", func(h *harness) (uint64, error) { return h.s.MoveMessage(baseOf(h.t, h, 102), "other") }},
		{"deletion", "message", func(h *harness) (uint64, error) { return h.s.DeleteMessage(baseOf(h.t, h, 102)) }},
		{"reaction", "reactions", func(h *harness) (uint64, error) { return h.s.React(102, "general", []string{"👍"}, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := startEdit
				if tc.method == "reactions" {
					start = startReact
				}
				h, c := start(t)
				k, err := tc.do(h)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				c.ReplyError(c.Take(tc.method, "").ID, proto.CodeDenied, "no")
				for _, e := range h.outbox() {
					if e.Key == k {
						t.Errorf("still in the outbox: %v, failure %+v", e.State, e.Failure)
					}
				}
				if !threadBehind(t, h, c) {
					t.Error("the thread behind it was not sent")
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// An edit that the server refuses keeps its entry and its text, and holds
// nothing behind it.
func TestRefusedEditHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startEdit(t)
		k, err := h.s.EditMessage(baseOf(t, h, 102), "mine", nil)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		c.ReplyError(c.Take("message", "").ID, proto.CodeDenied, "no")
		if e := h.entryOf(k); e.State != Failed || e.Save == nil || e.Save.Text != "mine" {
			t.Fatalf("the edit: %+v", e)
		}
		if !threadBehind(t, h, c) {
			t.Error("the thread behind it was not sent")
		}
		if e := h.entryOf(k); e.State != Failed || e.Save.Text != "mine" {
			t.Errorf("the edit after the thread: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}
