package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// A save whose message another connection moved while this client was
// offline: general's recovery brings the move (log 103), and only other's
// brings what came after it (docs/briefs/fix-moved-save-room-check.md).

// movedAhead lists general with the move's record (103) and other with a
// later one (104).
const movedAhead = `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"103","history_log_id":"1"},{"room_id":"other","title":"Other","log_id":"100","latest_log_id":"104","history_log_id":"1"}]}`

// movedOffline makes a save of message 102 while offline and signs in
// again: general has recovered, with the message moved to other, whose
// recovery is still asked for. It returns the save's key and other's
// request.
func movedOffline(t *testing.T, do func(*harness, store.Message) (uint64, error)) (*harness, *fakeserver.Conn, uint64, string) {
	t.Helper()
	h, c := startEdit(t)
	base := baseOf(t, h, 102)
	c.Close()
	h.outbox()
	k, err := do(h, base)
	if err != nil {
		t.Fatal(err)
	}
	n := h.srv.Accept()
	signInUser(t, n, editServer, "guest_1", movedAhead)
	h.waitState(Live)
	resumeAhead(t, n, richSnap("102", "103", "other", "original"))
	synctest.Wait()
	if m := baseOf(t, h, 102); m.RoomID != "other" || m.Log != 103 {
		t.Fatalf("after general's recovery: message in %s at %d, want other at 103", m.RoomID, m.Log)
	}
	return h, n, k, n.Take("history", `{"room_id":"other"}`).ID
}

func editMine(h *harness, b store.Message) (uint64, error) { return h.s.EditMessage(b, "mine", nil) }

// An edit waits for the recovery of the room its message is in now, and
// fails as changed on the newer text that one brings.
func TestMovedEditWaitsForItsRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedOffline(t, editMine)
		noWrite(t, n, "message", "other still recovering")
		n.Reply(other, page("104", "104", false, "104", "1", richSnap("102", "104", "other", "theirs")))
		noWrite(t, n, "message", "after an edit in other")
		if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != Changed || e.MayBePosted {
			t.Fatalf("edit: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// A move resubmits the body, so it waits too, and is built from the newer
// text.
func TestMovedMoveWaitsForItsRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, _, other := movedOffline(t, func(h *harness, b store.Message) (uint64, error) {
			return h.s.MoveMessage(b, "third")
		})
		noWrite(t, n, "message", "other still recovering")
		n.Reply(other, page("104", "104", false, "104", "1", noReplyTo(richSnap("102", "104", "other", "theirs"))))
		synctest.Wait()
		f := n.Take("message", "")
		if !jsonEq(t, f.Params, `{"message_id":"102","room_id":"third","body":{"text":"theirs","format":"markdown","mentions":["bob"],"embeds":[{"kind":"ext:future","embed_id":"e1","data":[1,null]}],"zz":{"k":1}}}`) {
			t.Fatalf("move %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// N143: with that room's recovery failed the store may be behind there, so
// the edit waits, as it does when its own room's failed.
func TestN143_MovedSaveWaitsOnFailedRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, n, k, other := movedOffline(t, editMine)
		n.ReplyError(other, -32603, "db down")
		noWrite(t, n, "message", "other's recovery failed")
		if e := h.entryOf(k); e.State != Queued {
			t.Fatalf("edit: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}
