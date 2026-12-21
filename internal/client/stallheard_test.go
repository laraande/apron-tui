package client

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// fix-stalled-command-no-row, F8 (C13): an entry stalled with nothing heard
// from the server since its write has HeardSince unset, so the UI keeps it
// (a silently dead link drops nothing); a frame heard after the 30 s mark
// sets it at the loop's next step, and a new write clears it.
func TestStalledHeardSinceWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.StopPongs() // nothing heard from here on, not even a pong
		k, _ := h.s.SendCommand(Command{Text: "/help"})
		synctest.Wait()
		f := c.Take("command", "")
		time.Sleep(StalledAfter)
		if e := h.entryOf(k); e.State != Sending || !e.Stalled || e.HeardSince {
			t.Fatalf("at 30 s, nothing heard: %+v", e)
		}
		c.Send(`{"error":{"code":-32000,"message":"tick"}}`)
		waitFor[Notice](h)
		if e := h.entryOf(k); e.State != Sending || !e.Stalled || !e.HeardSince {
			t.Fatalf("after a frame: %+v", e)
		}
		h.s.RetrySend(k)
		if g := c.Take("command", ""); g.ID != f.ID {
			t.Fatalf("R: id %s, want %s", g.ID, f.ID)
		}
		if e := h.entryOf(k); e.Stalled || e.HeardSince {
			t.Fatalf("after R: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// fix-stalled-command-no-row, F8 (C13): on a server with no ping (WebSocket
// pings every WSPingInterval), a pong is the only thing heard after the 30 s
// mark: it alone sets HeardSince, with no frame or command to run a step
// (found by the spec review: the flag stayed unset).
func TestStalledHeardSincePongOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.StopPongs()
		k, _ := h.s.SendCommand(Command{Text: "/help"})
		synctest.Wait()
		c.Take("command", "")
		time.Sleep(StalledAfter)
		if e := h.entryOf(k); e.State != Sending || !e.Stalled || e.HeardSince {
			t.Fatalf("at 30 s, nothing heard: %+v", e)
		}
		c.StartPongs()
		time.Sleep(WSPingInterval) // the next WebSocket ping, and its pong
		if e := h.entryOf(k); e.State != Sending || !e.Stalled || !e.HeardSince {
			t.Fatalf("after a pong: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// fix-stalled-command-no-row, F8 (C13): a frame between the write and the
// 30 s mark sets HeardSince in the step that sets Stalled.
func TestStalledHeardSinceFrameBeforeMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.StopPongs()
		k, _ := h.s.SendCommand(Command{Text: "/help"})
		synctest.Wait()
		c.Take("command", "")
		time.Sleep(time.Second)
		c.Send(`{"error":{"code":-32000,"message":"tick"}}`)
		waitFor[Notice](h)
		if e := h.entryOf(k); e.Stalled || e.HeardSince {
			t.Fatalf("at 1 s: %+v", e)
		}
		time.Sleep(StalledAfter - time.Second)
		if e := h.entryOf(k); e.State != Sending || !e.Stalled || !e.HeardSince {
			t.Fatalf("at 30 s, heard at 1 s: %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// fix-stalled-command-no-row, F8 (C13); N4: a rowless entry stalled on a
// connection that drops before the server is heard again becomes
// Unconfirmed, and after the reconnect, within 60 s of the write, it is
// written again with the same id.
func TestN4_StalledRowlessResentAfterDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		c.StopPongs()
		k, _ := h.s.SendCommand(Command{Text: "/help"})
		synctest.Wait()
		f := c.Take("command", "")
		time.Sleep(StalledAfter)
		if e := h.entryOf(k); !e.Stalled || e.HeardSince {
			t.Fatalf("at 30 s, nothing heard: %+v", e)
		}
		c.Close()
		if e := h.entryOf(k); e.State != Unconfirmed || e.Stalled || e.HeardSince {
			t.Fatalf("after the drop: %+v", e)
		}
		h.outbox() // past the Backoff
		n := srv.Accept()
		signInUser(t, n, guestServer, "guest_1", generalNew)
		h.waitState(Live)
		resumeGeneral(t, n)
		if g := n.Take("command", ""); g.ID != f.ID {
			t.Fatalf("after the reconnect: id %s, want %s", g.ID, f.ID)
		}
		h.cancel()
		h.runEnded()
	})
}
