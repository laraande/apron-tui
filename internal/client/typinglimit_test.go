package client

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// How often your own typing is told (docs/briefs/fix-typing-send-limit.md):
// a start is 15 s, again at the first change 12 s after it, and at most 8
// updates, starts and stops together, go in any 60 s.

// short is n short messages at once: each a start and a stop, where they go.
func (x *actSession) short(n int) {
	for range n {
		x.says("a")
		x.says("")
	}
}

// shorts is what n short messages send.
func shorts(n int) []string {
	var out []string
	for range n {
		out = append(out, "a 15", "a 0")
	}
	return out
}

// F1: the times of a start.
func TestTypingLimitStartTimes(t *testing.T) {
	bubble(t, "again after 12 s", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		wantOwn(t, &x, "first", "a 15")
		for range 11 {
			tick(time.Second)
			x.says("a")
		}
		tick(time.Second - time.Millisecond)
		x.says("a")
		wantOwn(t, &x, "just under 12 s")
		tick(time.Millisecond)
		wantOwn(t, &x, "no timer")
		x.says("a")
		wantOwn(t, &x, "at 12 s", "a 15")
	})
	bubble(t, "told for 15 s", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		tick(15*time.Second - time.Millisecond)
		x.says("")
		wantOwn(t, &x, "a stop just under 15 s", "a 15", "a 0")
		x.says("a")
		tick(15 * time.Second)
		x.says("")
		wantOwn(t, &x, "no stop at 15 s", "a 15")
	})
}

// F2, F3: a start goes only where its stop fits too, and a held one is
// dropped, not sent later.
func TestTypingLimitCap(t *testing.T) {
	bubble(t, "short messages", func(t *testing.T) {
		x := ownStart(t)
		x.short(1)
		tick(10 * time.Second)
		x.short(5)
		wantOwn(t, &x, "four of six", shorts(4)...)
		tick(50*time.Second - time.Millisecond)
		x.says("a")
		wantOwn(t, &x, "just under 60 s after the first")
		tick(time.Millisecond)
		wantOwn(t, &x, "no timer")
		x.says("a")
		x.says("")
		wantOwn(t, &x, "at 60 s", shorts(1)...)
		x.says("a")
		wantOwn(t, &x, "full again")
	})
	bubble(t, "a held repeat still gets its stop", func(t *testing.T) {
		x := ownStart(t)
		x.short(3)
		x.says("a")
		ownSent(t, &x)
		tick(12 * time.Second)
		x.says("a")
		wantOwn(t, &x, "a repeat with room for one")
		tick(2 * time.Second)
		x.says("")
		wantOwn(t, &x, "the stop, within the first start's 15 s", "a 0")
	})
	bubble(t, "a held repeat, the 15 s over", func(t *testing.T) {
		x := ownStart(t)
		x.short(3)
		x.says("a")
		ownSent(t, &x)
		tick(12 * time.Second)
		x.says("a")
		tick(3 * time.Second)
		x.says("")
		wantOwn(t, &x, "nothing told")
		tick(45 * time.Second)
		x.short(4)
		wantOwn(t, &x, "60 s after all", shorts(4)...)
	})
	bubble(t, "an end and a change in one look", func(t *testing.T) {
		x := ownStart(t)
		x.short(3)
		x.says("a")
		ownSent(t, &x)
		atOnce(&x, "", "b")
		wantOwn(t, &x, "the stop, not the other room's start", "a 0")
	})
	bubble(t, "the same with place for two", func(t *testing.T) {
		x := ownStart(t)
		x.short(2)
		x.says("a")
		tick(12 * time.Second)
		x.says("a")
		ownSent(t, &x)
		atOnce(&x, "", "b")
		wantOwn(t, &x, "the stop counts first", "a 0")
	})
}

// F2: a writer who never pauses, and one who also sends now and then, stay
// under the cap; the first is shown as typing all the time.
func TestTypingLimitSteady(t *testing.T) {
	for _, tc := range []struct {
		name  string
		every int // a message is sent at each every-th change; 0: never
	}{{"one long draft", 0}, {"a message every 5 s", 10}, {"a message every 20 s", 40}} {
		bubble(t, tc.name, func(t *testing.T) {
			x := ownStart(t)
			var sent []time.Time
			var last time.Time
			look := func() {
				now := time.Now()
				for _, f := range ownSent(t, &x) {
					sent = append(sent, now)
					if f != "a 0" {
						last = now
					}
				}
				for len(sent) > 0 && now.Sub(sent[0]) >= time.Minute {
					sent = sent[1:]
				}
				if len(sent) > 8 {
					t.Fatalf("%d updates in 60 s, want at most 8", len(sent))
				}
			}
			for i := range 600 {
				x.says("a")
				look()
				if tc.every == 0 && time.Since(last) >= 15*time.Second {
					t.Fatalf("change %d: no start for %v", i, time.Since(last))
				}
				if tc.every > 0 && i%tc.every == tc.every-1 {
					x.says("")
					look()
				}
				tick(500 * time.Millisecond)
			}
		})
	}
}

// F4: the server may count by user or by address, so what was sent counts
// on the next connection and for another account.
func TestTypingLimitOutlivesConnection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event func(t *testing.T, x *actSession)
	}{
		{"reconnect", func(t *testing.T, x *actSession) {
			x.drop(t)
			x.again(t, ownServer, listing(roomRec("a", "120", "1")))
		}},
		{"another account", func(t *testing.T, x *actSession) {
			x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
			synctest.Wait()
			rl := x.c.Take("room_list", "")
			x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
			synctest.Wait()
		}},
	} {
		bubble(t, tc.name, func(t *testing.T) {
			x := ownStart(t)
			begin := time.Now()
			x.short(4)
			wantOwn(t, &x, "before", shorts(4)...)
			tc.event(t, &x)
			x.says("a")
			wantOwn(t, &x, "after it, full")
			tick(time.Minute - time.Since(begin))
			x.says("a")
			wantOwn(t, &x, "60 s after", "a 15")
		})
	}
}

// N196: at most 8 updates in 60 s, counted for one session (F2, F4). One
// started after a sign-out starts at 0, also when it takes over the outbox.
func TestN196_TypingUpdatesAreCappedPerSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.short(5)
		wantOwn(t, &x, "the first session", shorts(4)...)
		x.drop(t)
		x.h.waitState(Backoff)
		x.c = x.srv.Accept()
		x.c.SendServer(ownServer)
		x.c.ReplyError(x.c.Expect("auth").ID, proto.CodeDenied, "signed out")
		x.h.waitState(SignedOut)
		x.h.runEnded()

		x.h = adopt(t, x.h)
		x.again(t, ownServer, listing(roomRec("a", "120", "1")))
		x.short(5)
		wantOwn(t, &x, "the next one, within the minute", shorts(4)...)
		x.h.cancel()
		x.h.runEnded()
	})
}

// F2: only the last 8 times are kept, however many updates were written.
func TestTypingLimitTimesKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		var at []time.Time
		for range 30 {
			x.short(1)
			for range ownSent(t, &x) {
				at = append(at, time.Now())
			}
			tick(20 * time.Second)
		}
		onLoop(x.h, func(l *loop) {
			if got := l.st.typed[:]; len(at) != 60 || !slices.EqualFunc(got, at[len(at)-8:], time.Time.Equal) {
				t.Errorf("%d updates, kept %v", len(at), got)
			}
		})
	})
}
