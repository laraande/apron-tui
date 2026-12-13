package client

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const plainServer = `{"apron":11,"auth":["guest"]}`

// nextBackoff skips events until a Backoff, and returns it.
func (h *harness) nextBackoff() StateChanged {
	h.t.Helper()
	for {
		if sc, ok := h.next().(StateChanged); ok {
			switch sc.State {
			case Backoff:
				return sc
			case SignedOut, Closed:
				h.t.Fatalf("state %v (%s), want a backoff", sc.State, sc.Reason)
			}
		}
	}
}

// liveGuest signs a guest in on c, without rooms, and waits for Live.
func liveGuest(h *harness, c *fakeserver.Conn) {
	h.t.Helper()
	signIn(h.t, c, plainServer, "")
	h.waitState(Live)
}

// docs/DESIGN.md §5.5: full jitter, base 1 s, factor 2, cap 60 s, at or
// above retry_after; reset after 30 s in Live; a planned restart waits only
// the jitter and does not count, once until a connection stays Live for
// 30 s (N60).
func TestBackoffNext(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		var b backoff
		var fails int
		var used bool
		for range 20 {
			live := time.Duration(r.IntN(60)) * time.Second
			least := []time.Duration{0, 0, time.Second, 30 * time.Second}[r.IntN(4)]
			planned := r.IntN(4) == 0
			if live >= BackoffReset {
				fails, used = 0, false
			}
			d := b.next(r.Float64, live, least, planned)
			if planned && least == 0 && !used {
				used = true
				if d < 0 || d >= PlannedJitter {
					t.Fatalf("planned: %v", d)
				}
				continue
			}
			ceil := min(BackoffBase<<min(fails, 6), BackoffCap)
			fails++
			if d < least || d > max(ceil, least) {
				t.Fatalf("attempt %d: %v outside [%v, %v]", fails, d, least, max(ceil, least))
			}
		}
	}
}

// docs/DESIGN.md §5.5: after a drop the session waits, connects again,
// signs in, and is Live; the delays grow while connections keep failing,
// up to the cap.
func TestReconnectBackoffSequence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		var got []time.Duration
		for range 9 {
			// Each new connection dies before its server frame.
			srv.ConnsDrop()
			got = append(got, h.nextBackoff().Delay)
			srv.Accept().Close()
		}
		// rand 0.5: half of 1, 2, 4 … 60 s.
		want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("delays %v, want %v", got, want)
				break
			}
		}
		h.nextBackoff()
		c := srv.Accept()
		liveGuest(h, c)
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.5: 30 s in Live resets the backoff.
func TestBackoffResetsAfterLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		srv.ConnsDrop()
		h.nextBackoff()
		srv.Accept().Close()
		if d := h.nextBackoff().Delay; d != time.Second {
			t.Fatalf("second delay %v", d)
		}
		c := srv.Accept()
		liveGuest(h, c)
		time.Sleep(BackoffReset)
		c.Close()
		if d := h.nextBackoff().Delay; d != 500*time.Millisecond {
			t.Errorf("after 30 s live: %v, want the first step", d)
		}
		h.cancel()
		h.runEnded()
	})
}

// N60: a close with 1012 or 1001 after Live reconnects within the jitter,
// and does not count as a failure: each restart here comes after 30 s live.
func TestN60_PlannedRestartReconnectsAtOnce(t *testing.T) {
	for _, code := range []websocket.StatusCode{websocket.StatusServiceRestart, websocket.StatusGoingAway} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			liveGuest(h, srv.Accept())
			for range 3 {
				time.Sleep(BackoffReset)
				srv.ConnsCloseWith(code, "restart")
				bo := h.nextBackoff()
				if bo.Delay != PlannedJitter/2 || !strings.Contains(bo.Reason, "restart") {
					t.Errorf("%d: %+v", code, bo)
				}
				t0 := time.Now()
				liveGuest(h, srv.Accept())
				if d := time.Since(t0); d != PlannedJitter/2 {
					t.Errorf("%d: reconnected after %v", code, d)
				}
			}
			h.cancel()
			h.runEnded()
		})
	}
}

// N60: an id-less retry_after of 0 is a planned restart too.
func TestN60_RetryAfterZeroReconnectsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveGuest(h, c)
		c.Send(`{"error":{"code":-32002,"message":"restarting","data":{"retry_after":0}}}`)
		waitFor[Notice](h)
		c.Close()
		if bo := h.nextBackoff(); bo.Delay != PlannedJitter/2 || bo.RetryAfter != 0 {
			t.Errorf("%+v", bo)
		}
		h.cancel()
		h.runEnded()
	})
}

// N60: a 1012 before the connection reached Live takes the normal backoff,
// so a server that closes every new connection is not dialed in a loop;
// 1013 always does.
func TestN60_PlannedBeforeLiveBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		srv.ConnsCloseWith(websocket.StatusServiceRestart, "")
		h.nextBackoff()
		var got []time.Duration
		for range 3 {
			c := srv.Accept()
			c.SendServer(plainServer)
			c.CloseWith(websocket.StatusServiceRestart, "")
			got = append(got, h.nextBackoff().Delay)
		}
		if want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second}; got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Errorf("delays %v, want %v", got, want)
		}
		c := srv.Accept()
		liveGuest(h, c)
		c.CloseWith(websocket.StatusTryAgainLater, "")
		if d := h.nextBackoff().Delay; d == PlannedJitter/2 {
			t.Errorf("1013 reconnected at once")
		}
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.5: a retry_after from the server is the least wait.
func TestRetryAfterIsLeastDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Send(`{"id":"` + a.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":30}}}`)
		bo := h.nextBackoff()
		if bo.Delay != 30*time.Second || bo.RetryAfter != 30*time.Second {
			t.Errorf("%+v", bo)
		}
		t0 := time.Now()
		srv.Accept()
		if d := time.Since(t0); d != 30*time.Second {
			t.Errorf("connected again after %v", d)
		}
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.5: ReconnectNow skips the wait.
func TestReconnectNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Send(`{"id":"` + a.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":600}}}`)
		h.nextBackoff()
		t0 := time.Now()
		h.s.ReconnectNow()
		srv.Accept()
		if d := time.Since(t0); d != 0 {
			t.Errorf("connected after %v", d)
		}
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.5: denied ends the session; nothing reconnects.
func TestDeniedEndsSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.ReplyError(a.ID, -32001, "no")
		if sc := h.waitState(SignedOut); sc.Reason != "no" {
			t.Errorf("%+v", sc)
		}
		_ = h.waitEnd(SignedOut)
		synctest.Wait()
		if srv.Pending() != 0 {
			t.Error("connected again after denied")
		}
	})
}

// docs/DESIGN.md §5.5: before the first sign-in, an address that is not an
// Apron server ends the session; after one, the same failure retries.
func TestPermanentOnlyBeforeFirstSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		srv.Accept().Notify("message", `{"body":{"text":"hello"}}`)
		if sc := h.waitState(Closed); !strings.Contains(sc.Reason, "not an Apron server") {
			t.Errorf("%+v", sc)
		}
		_ = h.waitEnd(Closed)
	})
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		srv.ConnsDrop()
		h.nextBackoff()
		srv.Accept().Notify("message", `{"body":{"text":"hello"}}`)
		if bo := h.nextBackoff(); !strings.Contains(bo.Reason, "not an Apron server") {
			t.Errorf("%+v", bo)
		}
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.5: which dial failures a retry cannot fix.
func TestDialPermanent(t *testing.T) {
	resp := func(code int) *http.Response { return &http.Response{StatusCode: code} }
	for _, tt := range []struct {
		err  error
		resp *http.Response
		want bool
	}{
		{errRedirect, nil, true},
		{errors.New("x"), resp(404), true},
		{errors.New("x"), resp(401), true},
		{errors.New("x"), resp(429), false},
		{errors.New("x"), resp(408), false},
		{errors.New("x"), resp(502), false},
		{errors.New("http: server gave HTTP response to HTTPS client"), nil, true},
		{context.DeadlineExceeded, nil, false},
		{errors.New("connection refused"), nil, false},
	} {
		if got := dialPermanent(tt.err, tt.resp); got != tt.want {
			t.Errorf("dialPermanent(%v, %v) = %v", tt.err, tt.resp, got)
		}
	}
}

// V-P-9: no room list within the timeout backs off and lists again.
func TestRoomListTimeoutBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
		c.Expect("room_list")
		if bo := h.nextBackoff(); bo.Reason != "no room list from the server" {
			t.Errorf("%+v", bo)
		}
		signIn(t, srv.Accept(), guestServer, `{"joined":[]}`)
		h.waitState(Live)
		h.cancel()
		h.runEnded()
	})
}

// D1, docs/DESIGN.md §5.7 step 4: a guest gets a new identity on each
// connection; rooms the new one is not in go, with their messages.
func TestGuestNewIdentityDropsRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, guestServer, `{"joined":[{"room_id":"a","title":"A"},{"room_id":"b","title":"B"}]}`)
		h.waitState(Live)
		c.Notify("message", `{"message_id":"5","log_id":"5","room_id":"b","from":{"user_id":"bob"},"body":{"text":"hi"}}`)
		waitFor[MessageApplied](h)
		srv.ConnsDrop()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(guestServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_2"}}`)
		if si := waitFor[SignedIn](h); si.Previous != "guest_1" || si.You.UserID != "guest_2" {
			t.Errorf("%+v", si)
		}
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		h.cancel()
		h.runEnded()
		st := h.s.st.store
		if got := st.RoomIDs(true); len(got) != 1 || got[0] != "a" {
			t.Errorf("joined %v", got)
		}
		if _, ok := st.Message(5); ok {
			t.Error("the message of room b is still kept")
		}
	})
}

// V-P-1, docs/DESIGN.md §6.7: without history, the live messages stay
// across a reconnect, above the "no history" row; with and without rooms.
func TestNoHistoryKeepsMessagesAcrossReconnect(t *testing.T) {
	for _, tt := range []struct{ name, server, rooms string }{
		{"rooms", `{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`, `{"joined":[{"room_id":"r","title":"R"}]}`},
		{"no rooms", plainServer, ""},
		// N6: with history but without rooms, nothing recovers either.
		{"history, no rooms", histOnly, ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			signIn(t, c, tt.server, tt.rooms)
			h.waitState(Live)
			for _, id := range []string{"1", "2", "3"} {
				c.Notify("message", `{"message_id":"`+id+`","log_id":"`+id+`","room_id":"r","from":{"user_id":"bob"},"body":{"text":"m`+id+`"}}`)
				waitFor[MessageApplied](h)
			}
			srv.ConnsDrop()
			h.nextBackoff()
			signIn(t, srv.Accept(), tt.server, tt.rooms)
			h.waitState(Live)
			h.cancel()
			h.runEnded()
			_, rows := h.s.st.store.View("r")
			var kinds []store.RowKind
			for _, r := range rows {
				kinds = append(kinds, r.Kind)
			}
			want := []store.RowKind{store.RowMessage, store.RowMessage, store.RowMessage, store.RowNoHistory}
			if tt.server != histOnly {
				// The top row of a room on a server without history.
				want = append([]store.RowKind{store.RowNoHistoryTop}, want...)
			}
			if len(kinds) != len(want) {
				t.Fatalf("%s: rows %v", tt.name, kinds)
			}
			for i := range want {
				if kinds[i] != want[i] {
					t.Errorf("%s: rows %v, want %v", tt.name, kinds, want)
				}
			}
		})
	}
}

// docs/DESIGN.md §5.5: a token lock that another process keeps for
// LockWait is not a sign-out: the session backs off and tries again.
func TestLockBusyRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		st, _ := storeWith(t, srv.URL, auth.Account{Scheme: "token", Token: "tok"})
		held, err := st.Lock(t.Context(), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		h := start(t, srv, func(c *Config) { c.Credentials = auth.Stored(st, srv.URL) })
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["token"]}`)
		if bo := h.nextBackoff(); !strings.Contains(bo.Reason, "another apron-tui process") {
			t.Errorf("%+v", bo)
		}
		held.Unlock()
		c = srv.Accept()
		c.SendServer(`{"apron":11,"auth":["token"]}`)
		a := c.Expect("auth")
		if p := authParams(t, a); p["token"] != "tok" {
			t.Errorf("auth %v", p)
		}
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		h.waitState(Live)
		h.cancel()
		h.runEnded()
	})
}

// docs/DESIGN.md §5.2 step 3, §5.5: a server that stops answering pings
// after Live is reconnected with backoff, and the session signs in again.
func TestDeadConnectionReconnects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"],"ping":5}`, "")
		h.waitState(Live)
		bo := h.nextBackoff()
		if bo.Reason != "the server stopped answering" || bo.Brief != bo.Reason || bo.Delay != 500*time.Millisecond {
			t.Errorf("%+v", bo)
		}
		liveGuest(h, srv.Accept())
		h.cancel()
		h.runEnded()
	})
}

// N60: a server that restarts again within 30 s of Live gets the normal
// backoff after the first quick reconnect, not a dial every second.
func TestN60_RepeatedRestartBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		var got []time.Duration
		for range 4 {
			srv.ConnsCloseWith(websocket.StatusServiceRestart, "restart")
			got = append(got, h.nextBackoff().Delay)
			liveGuest(h, srv.Accept())
		}
		want := []time.Duration{PlannedJitter / 2, 500 * time.Millisecond, time.Second, 2 * time.Second}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("delays %v, want %v", got, want)
				break
			}
		}
		// 30 s live: the next restart is quick again.
		time.Sleep(BackoffReset)
		srv.ConnsCloseWith(websocket.StatusServiceRestart, "restart")
		if d := h.nextBackoff().Delay; d != PlannedJitter/2 {
			t.Errorf("after 30 s live: %v", d)
		}
		h.cancel()
		h.runEnded()
	})
}

// N61: an id-less retry_after counts from when it came: a drop long after
// it does not wait for it, and does not count as a planned restart.
func TestN61_RetryAfterExpires(t *testing.T) {
	for _, data := range []string{`{"retry_after":600}`, `{"retry_after":0}`} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			liveGuest(h, c)
			c.Send(`{"error":{"code":-32002,"message":"later","data":` + data + `}}`)
			waitFor[Notice](h)
			time.Sleep(time.Hour)
			c.Close()
			if bo := h.nextBackoff(); bo.Delay != 500*time.Millisecond || bo.RetryAfter != 0 {
				t.Errorf("%s: %+v", data, bo)
			}
			h.cancel()
			h.runEnded()
		})
	}
}

// N61: the latest id-less retry_after wins; the rest of an earlier one is
// what is left of it.
func TestN61_LatestRetryAfterWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveGuest(h, c)
		c.Send(`{"error":{"code":-32002,"message":"busy","data":{"retry_after":30}}}`)
		waitFor[Notice](h)
		c.Send(`{"error":{"code":-32002,"message":"restarting","data":{"retry_after":0}}}`)
		waitFor[Notice](h)
		c.Close()
		if bo := h.nextBackoff(); bo.Delay != PlannedJitter/2 {
			t.Errorf("retry_after 30 then 0: %+v", bo)
		}
		c = srv.Accept()
		liveGuest(h, c)
		c.Send(`{"error":{"code":-32002,"message":"busy","data":{"retry_after":30}}}`)
		waitFor[Notice](h)
		time.Sleep(10 * time.Second)
		c.Close()
		if bo := h.nextBackoff(); bo.Delay != 20*time.Second {
			t.Errorf("10 s into retry_after 30: %+v", bo)
		}
		h.cancel()
		h.runEnded()
	})
}

// N62: denied in reply to room_list signs out, with no reconnect;
// unsupported goes live without a listing, as a server without rooms.
func TestN62_RoomListDeniedSignsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Expect("room_list")
		c.ReplyError(rl.ID, -32001, "no rooms for you")
		if sc := h.waitState(SignedOut); !strings.Contains(sc.Reason, "no rooms for you") {
			t.Errorf("%+v", sc)
		}
		_ = h.waitEnd(SignedOut)
	})
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Expect("room_list")
		c.ReplyError(rl.ID, -32601, "no")
		h.waitState(Live)
		h.cancel()
		h.runEnded()
	})
}

// N19, docs/DESIGN.md §6.7: a later server frame that adds rooms enters
// Live a second time on the same connection; that is not a reconnect, so
// no "no history" row is added.
func TestSecondLiveIsNotReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveGuest(h, c)
		c.Notify("message", `{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"bob"},"body":{"text":"hi"}}`)
		waitFor[MessageApplied](h)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"r"}]}`)
		h.waitState(Live)
		h.cancel()
		h.runEnded()
		_, rows := h.s.st.store.View("r")
		for _, r := range rows {
			if r.Kind == store.RowNoHistory {
				t.Errorf("a no-history row after a second Live: %v", rows)
			}
		}
	})
}

// docs/DESIGN.md §5.7 step 4: after a change of identity, a room that holds
// messages but was never listed as joined goes too.
func TestNewIdentityDropsUnjoinedRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, guestServer, `{"joined":[{"room_id":"a"}]}`)
		h.waitState(Live)
		c.Notify("message", `{"message_id":"7","log_id":"7","room_id":"x","from":{"user_id":"bob"},"body":{"text":"hi"}}`)
		waitFor[MessageApplied](h)
		srv.ConnsDrop()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(guestServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_2"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"a"}]}`)
		h.waitState(Live)
		h.cancel()
		h.runEnded()
		if _, ok := h.s.st.store.Message(7); ok {
			t.Error("the message of the unjoined room is still kept")
		}
	})
}

// docs/DESIGN.md §5.5: a ReconnectNow made in answer to the Backoff event
// counts, even before the wait starts.
func TestReconnectNowInAnswerToBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		liveGuest(h, srv.Accept())
		srv.ConnsCloseWith(websocket.StatusTryAgainLater, "")
		sc := h.nextBackoff()
		h.s.ReconnectNow()
		t0 := time.Now()
		srv.Accept()
		if d := time.Since(t0); d != 0 {
			t.Errorf("waited %v of %v", d, sc.Delay)
		}
		h.cancel()
		h.runEnded()
	})
}
