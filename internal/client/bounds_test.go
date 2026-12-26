package client

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Brief fix-client-status-timers-growth: a server's status notifications
// and frames must not grow the session's state without bound.

// mutedRooms returns the rooms the session keeps a mute of.
func mutedRooms(h *harness) map[string]time.Time {
	synctest.Wait()
	out := map[string]time.Time{}
	onLoop(h, func(*loop) {
		for r, t := range h.s.st.mutes.rooms {
			out[r] = t
		}
	})
	return out
}

// F1: a mute whose room_id is not a valid room id (§2.4) is not kept; a
// valid one beside it is.
func TestStatusMuteInvalidRoomIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100On(t, statusServer, nil)
		c.Notify("status", `{"room_id":"a b","mute":true}`)
		c.Notify("status", `{"room_id":"x\u0007","mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		got := mutedRooms(h)
		if _, ok := got["a"]; !ok || len(got) != 1 {
			t.Errorf("muted rooms %q, want only a", keysOf(got))
		}
	})
}

// F2, F4: past the room limit, a new room's mute is not kept and the
// limit is logged once; a change to a muted room and an unmute still
// apply, and an unmute makes room for another.
func TestStatusMutedRoomsCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logger, log := syncLog()
		_, h, c := liveAt100On(t, statusServer, func(cfg *Config) {
			cfg.Limits = store.Limits{Rooms: 3}
			cfg.Log = logger
		})
		for _, r := range []string{"r1", "r2", "r3", "r4", "r5"} {
			c.Notify("status", `{"room_id":"`+r+`","mute":true}`)
		}
		got := mutedRooms(h)
		if len(got) != 3 {
			t.Fatalf("muted rooms %q, want r1 r2 r3", keysOf(got))
		}
		for _, r := range []string{"r1", "r2", "r3"} {
			if _, ok := got[r]; !ok {
				t.Errorf("%s not muted: %q", r, keysOf(got))
			}
		}
		const line = `"msg":"muted rooms reached the limit; later rooms' mutes are not kept","limit":3`
		if n := strings.Count(log.String(), line); n != 1 {
			t.Errorf("%d limit lines, want 1; log:\n%s", n, log.String())
		}
		// A change to a room already muted applies at the limit.
		c.Notify("status", `{"room_id":"r1","mute":60}`)
		if got := mutedRooms(h); got["r1"].IsZero() {
			t.Errorf("r1's timed mute not applied: %v", got["r1"])
		}
		// An unmute applies, and makes room for r4.
		c.Notify("status", `{"room_id":"r2","mute":false}`)
		c.Notify("status", `{"room_id":"r4","mute":true}`)
		got = mutedRooms(h)
		if _, ok := got["r2"]; ok {
			t.Errorf("r2 still muted: %q", keysOf(got))
		}
		if _, ok := got["r4"]; !ok {
			t.Errorf("r4 not muted after r2's unmute: %q", keysOf(got))
		}
		c.Notify("status", `{"room_id":"r5","mute":true}`)
		synctest.Wait()
		if n := strings.Count(log.String(), line); n != 1 {
			t.Errorf("%d limit lines after a second refusal, want 1", n)
		}
	})
}

// F3: the muted rooms' ids together stay within 1 MiB: a long id that
// would pass it is not kept, a short one that fits still is.
func TestStatusMutedRoomIDBytesCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100On(t, statusServer, nil)
		long1 := "L" + strings.Repeat("a", 600<<10)
		long2 := "M" + strings.Repeat("b", 600<<10)
		c.Notify("status", `{"room_id":"`+long1+`","mute":true}`)
		c.Notify("status", `{"room_id":"`+long2+`","mute":true}`)
		c.Notify("status", `{"room_id":"short","mute":true}`)
		got := mutedRooms(h)
		if _, ok := got[long1]; !ok {
			t.Errorf("the first long room not muted")
		}
		if _, ok := got[long2]; ok {
			t.Errorf("the second long room muted: over 1 MiB of room ids kept")
		}
		if _, ok := got["short"]; !ok {
			t.Errorf("short not muted though it fits")
		}
	})
}

// liveTimers is how many request timeouts the session keeps.
func liveTimers(h *harness) int {
	synctest.Wait()
	n := 0
	onLoop(h, func(l *loop) {
		if l != nil {
			n = len(l.timers)
		}
	})
	return n
}

// F5: a server frame that toggles rooms sends room_list each time; the
// timeouts of the listings forgotten (N73) and answered are not kept.
func TestRoomsToggleKeepsNoTimers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(`{"room_id":"a","log_id":"1"}`))
		for range 20 {
			c.SendServer(bareServer)
			c.SendServer(roomsServer)
			rl = c.Take("room_list", "")
		}
		c.Reply(rl.ID, listing(`{"room_id":"a","log_id":"1"}`))
		if n := liveTimers(h); n != 0 {
			t.Errorf("%d request timeouts kept with nothing in flight, want 0", n)
		}
	})
}

// F5: a request that timed out keeps no timer: the probe (N6), whose late
// reply is still awaited (N13).
func TestTimedOutRequestKeepsNoTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Take("history", "")
		time.Sleep(ReadTimeout + time.Second)
		if n := liveTimers(h); n != 0 {
			t.Errorf("%d request timeouts kept after the probe's timed out, want 0", n)
		}
	})
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if len(k) > 20 {
			k = k[:20] + "…"
		}
		out = append(out, k)
	}
	return out
}

// statusIn runs a status notification on the loop, as a frame would.
func statusIn(h *harness, params ...string) {
	synctest.Wait()
	onLoop(h, func(l *loop) {
		for _, p := range params {
			l.statusNotice(jsontext.Value(p))
		}
	})
}

// C2: with zero Limits the cap is the store's default, 5 000 rooms.
func TestStatusMutedRoomsCapDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logger, log := syncLog()
		_, h, _ := liveAt100On(t, statusServer, func(cfg *Config) { cfg.Log = logger })
		for i := range 5001 {
			statusIn(h, fmt.Sprintf(`{"room_id":"r%05d","mute":true}`, i))
		}
		if n := len(mutedRooms(h)); n != 5000 {
			t.Errorf("%d rooms muted, want 5000", n)
		}
		if !strings.Contains(log.String(), `"limit":5000`) {
			t.Errorf("no limit line:\n%s", log.String())
		}
	})
}

// C3: an invalid room id in an unmute or a timed mute is ignored, and
// changes nothing the turn would send. An empty room_id is invalid too
// (F1), not a mute of everything (found by the code review).
func TestStatusInvalidRoomIgnoredEverywhere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100On(t, statusServer, nil)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			l.st.mutesChanged = false
			for _, p := range []string{
				`{"room_id":"a b","mute":false}`,
				`{"room_id":"a b","mute":60}`,
				`{"room_id":"a\u0007","mute":true}`,
				`{"room_id":"","mute":true}`, // not absent: not everything
				`{"room_id":"","mute":false}`,
				`{"room_id":null,"mute":true}`, // present: not everything (N160)
				`{"room_id":null,"mute":false}`,
				`{"room_id":7,"mute":true}`,
			} {
				l.statusNotice(jsontext.Value(p))
				if l.st.mutesChanged || len(l.st.mutes.rooms) != 0 || l.st.mutes.everything != nil {
					t.Errorf("%s changed the mutes", p)
				}
			}
		})
	})
}

// C4: an unmute frees the bytes of its room.
func TestStatusMuteBytesFollowUnmute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100On(t, statusServer, nil)
		long1 := "L" + strings.Repeat("a", 600<<10)
		long2 := "M" + strings.Repeat("b", 600<<10)
		statusIn(h, `{"room_id":"`+long1+`","mute":true}`, `{"room_id":"`+long2+`","mute":true}`)
		if _, ok := mutedRooms(h)[long2]; ok {
			t.Fatalf("the second long room fits")
		}
		statusIn(h, `{"room_id":"`+long1+`","mute":false}`, `{"room_id":"`+long2+`","mute":true}`)
		got := mutedRooms(h)
		if _, ok := got[long2]; !ok || len(got) != 1 {
			t.Errorf("muted rooms %q, want the second long one only", keysOf(got))
		}
	})
}

// C5, C7: after the mutes are dropped the limit line is logged again; a
// timed mute that ended still counts until it is unmuted or dropped.
func TestStatusMuteLimitLineAfterDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logger, log := syncLog()
		_, h, c := liveAt100On(t, statusServer, func(cfg *Config) {
			cfg.Limits = store.Limits{Rooms: 1}
			cfg.Log = logger
		})
		const line = `"msg":"muted rooms reached the limit; later rooms' mutes are not kept"`
		statusIn(h, `{"room_id":"r1","mute":1}`)
		time.Sleep(2 * time.Second) // r1's mute ended by the clock
		statusIn(h, `{"room_id":"r2","mute":true}`)
		got := mutedRooms(h)
		if _, ok := got["r1"]; !ok || len(got) != 1 {
			t.Errorf("muted rooms %q: an ended mute still counts", keysOf(got))
		}
		if n := strings.Count(log.String(), line); n != 1 {
			t.Fatalf("%d limit lines, want 1", n)
		}
		// A frame without status drops the mutes (N159).
		c.SendServer(bareServer)
		synctest.Wait()
		if n := len(mutedRooms(h)); n != 0 {
			t.Fatalf("%d mutes after the drop", n)
		}
		c.SendServer(statusServer) // listed again: mutes apply
		synctest.Wait()
		statusIn(h, `{"room_id":"r1","mute":true}`, `{"room_id":"r2","mute":true}`)
		if n := strings.Count(log.String(), line); n != 2 {
			t.Errorf("%d limit lines after the drop, want 2", n)
		}
	})
}

// C6: mutes the server sends after the sign-in, before Live, obey the
// same bound, and the one within it is kept once Live. That nothing is
// sent before Live (N102's hold) is TestN102_MutesKeptOverSignIn's.
func TestStatusMuteLimitAtSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100On(t, statusServer, func(cfg *Config) { cfg.Limits = store.Limits{Rooms: 1} })
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, statusServer, listing(roomRec("a", "100", "1")), func() {
			c.Notify("status", `{"room_id":"a","mute":true}`)
			c.Notify("status", `{"room_id":"b","mute":true}`)
		})
		got := mutedRooms(h)
		if _, ok := got["a"]; !ok || len(got) != 1 {
			t.Errorf("muted rooms %q, want a only", keysOf(got))
		}
	})
}

// C8: a late reply to a timed-out probe is taken as its late reply once
// (N13: it clears probeLateID and nothing else), and a timeout of a
// forgotten request does nothing.
func TestTimedOutRequestLateReplyAndForgottenTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		p := c.Take("history", "")
		time.Sleep(ReadTimeout + time.Second)
		c.Reply(p.ID, `{"messages":[]}`)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			if l.probeLateID != "" || l.probeID != "" {
				t.Errorf("probe %q, late %q: the late reply not taken", l.probeID, l.probeLateID)
			}
			_ = l.timeout("nothing")   // no such request
			l.forgetRequest("nothing") // idempotent
			l.after(time.Hour, "x")    // a request forgotten before it fires
			l.forgetRequest("x")
			if err := l.timeout("x"); err != nil { // its timeout, had it fired
				t.Errorf("timeout of a forgotten request: %v", err)
			}
		})
		if n := liveTimers(h); n != 0 {
			t.Errorf("%d timers kept", n)
		}
	})
}

// C9: a listing in flight keeps its timer and still times out.
func TestListingKeepsItsTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Take("room_list", "")
		if n := liveTimers(h); n != 1 {
			t.Errorf("%d timers with the listing in flight, want 1", n)
		}
		if bo := h.nextBackoff(); bo.Reason != "no room list from the server" {
			t.Errorf("backoff %+v, want the listing's timeout", bo)
		}
	})
}

// C10: hostile volume: 10 000 distinct mutes keep at most the limit, and
// 1 000 rooms toggles keep at most one timer.
func TestStatusAndRoomsToggleVolume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100On(t, statusServer, func(cfg *Config) { cfg.Limits = store.Limits{Rooms: 100} })
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := range 10000 {
				l.statusNotice(jsontext.Value(fmt.Sprintf(`{"room_id":"r%d","mute":true}`, i)))
			}
		})
		if n := len(mutedRooms(h)); n != 100 {
			t.Errorf("%d muted rooms, want 100", n)
		}

		srv := fakeserver.StartMem(t)
		h2 := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Take("room_list", "")
		for range 1000 {
			c.SendServer(bareServer)
			c.SendServer(roomsServer)
			c.Take("room_list", "")
		}
		if n := liveTimers(h2); n > 1 {
			t.Errorf("%d timers after 1000 toggles, want at most 1", n)
		}
	})
}

// F2 with the user's own mute: an echo refused at the limit is no echo,
// so the result takes N110's "nothing changed" path and never reports
// the room unmuted as if the request had done it (found by the code
// review).
func TestStatusOwnMuteAtLimitNotEchoed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		synctest.Wait()
		onLoop(h, func(l *loop) { l.s.cfg.Limits = store.Limits{Rooms: 1} })
		c.Notify("status", `{"room_id":"b","mute":true}`)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		f := c.Take("status", `{"room_id":"a","mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Reply(f.ID, `{}`)
		res, scopes, _ := muteEvents(h)
		if len(res) != 1 || res[0].Echoed || res[0].Err != nil {
			t.Errorf("results %+v, want one without the echo", res)
		}
		if scopes["a"].Muted {
			t.Errorf("scope %+v: a muted past the limit", scopes["a"])
		}
		if _, ok := mutedRooms(h)["a"]; ok {
			t.Errorf("a kept past the limit")
		}
	})
}

// F4 with the user's own requests at the limit: the echo of an unmute,
// and of a timed re-mute of a room already muted, still applies and is
// still an echo, though each now passes the bound check first (found by
// the re-check).
func TestStatusOwnChangeAtLimitEchoed(t *testing.T) {
	for _, tc := range []struct {
		name, frame string
		mute        Mute
		muted       bool
	}{
		{"unmute", `{"room_id":"b","mute":false}`, Mute{}, false},
		{"timed re-mute", `{"room_id":"b","mute":3600}`, Mute{On: true, For: time.Hour}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveWithStatus(t, statusServer, false)
				synctest.Wait()
				onLoop(h, func(l *loop) { l.s.cfg.Limits = store.Limits{Rooms: 1} })
				c.Notify("status", `{"room_id":"b","mute":true}`)
				muteEvents(h)
				h.s.SetMute("b", tc.mute)
				f := c.Take("status", tc.frame)
				c.Notify("status", tc.frame)
				c.Reply(f.ID, `{}`)
				res, _, _ := muteEvents(h)
				if len(res) != 1 || !res[0].Echoed || res[0].Err != nil {
					t.Errorf("results %+v, want one echoed", res)
				}
				until, ok := mutedRooms(h)["b"]
				if ok != tc.muted || ok && until.IsZero() {
					t.Errorf("b kept %v until %v, want kept %v with an end", ok, until, tc.muted)
				}
			})
		})
	}
}

// F5: the requests dropProbe and noMutes forget keep no timer: a probe
// in flight when history goes (§4.4), and a mute and a me request with
// status in flight when a frame drops status (N159) (found by the second
// code review).
func TestForgottenRequestsKeepNoTimers(t *testing.T) {
	t.Run("probe", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			c.SendServer(histOnly)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			c.Take("history", "")
			if n := liveTimers(h); n != 1 {
				t.Fatalf("%d timers with the probe in flight, want 1", n)
			}
			c.SendServer(bareServer)
			if n := liveTimers(h); n != 0 {
				t.Errorf("%d timers after the probe was dropped, want 0", n)
			}
		})
	})
	t.Run("mute and status", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
			muteEvents(h)
			h.s.SetMute("a", Mute{On: true})
			c.Take("status", `{"room_id":"a","mute":true}`)
			h.s.SetStatus(StatusDND)
			c.Take("me", `{"status":"dnd"}`)
			if n := liveTimers(h); n != 2 {
				t.Fatalf("%d timers with a mute and a status in flight, want 2", n)
			}
			c.SendServer(histServer)
			if n := liveTimers(h); n != 0 {
				t.Errorf("%d timers after the frame without status, want 0", n)
			}
		})
	})
}
