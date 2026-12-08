package client

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// statusServer is a server frame with the status capability (§4.5).
const statusServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","status"],"status":["dnd"]}`

// liveWithStatus is a session live on a server with status, in room a
// (and its thread t when threads), caught up at 100.
func liveWithStatus(t *testing.T, server string, threads bool) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	return liveAs(t, server, threads, `{"user_id":"ada"}`)
}

// liveAs is liveWithStatus signed in as you, the auth result's user
// object.
func liveAs(t *testing.T, server string, threads bool, you string) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(server)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":`+you+`}`)
	rl := c.Take("room_list", "")
	rooms := []string{roomRec("a", "100", "1")}
	if threads {
		rooms = append(rooms, `{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}`)
	}
	c.Reply(rl.ID, listing(rooms...))
	hr := c.Take("history", `{"room_id":"a","before":"100"}`)
	c.Reply(hr.ID, page("", "", false, "100", "1"))
	if tip := tipOf(t, h, "a"); tip.Hi != 100 {
		t.Fatalf("tip %+v", tip)
	}
	applied(h)
	return srv, h, c
}

// muteEvents collects the events so far: the MuteResults in order, the
// latest RoomScope per room, and the Quiet events.
func muteEvents(h *harness) ([]MuteResult, map[string]RoomScope, []Quiet) {
	var res []MuteResult
	scopes := map[string]RoomScope{}
	var quiet []Quiet
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				switch e := e.(type) {
				case MuteResult:
					res = append(res, e)
				case RoomScope:
					scopes[e.RoomID] = e
				case Quiet:
					quiet = append(quiet, e)
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return res, scopes, quiet
		}
	}
}

func TestMuteValue(t *testing.T) {
	for _, tc := range []struct {
		m    Mute
		want any
	}{
		{Mute{}, false},
		{Mute{On: true}, true},
		{Mute{On: true, For: time.Hour}, int64(3600)},
		{Mute{On: true, For: 1500 * time.Millisecond}, int64(2)}, // rounded up
		{Mute{On: false, For: time.Hour}, false},
	} {
		if got := tc.m.value(); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.m, got, tc.want)
		}
	}
}

// §4.5.3: a room mute is sent as status {room_id, mute}; the screen
// changes with the status that comes back (RoomScope), and the result
// says it came (slice M2.2h3).
func TestSetMuteRoomRoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		if !h.s.SetMute("a", Mute{On: true, For: time.Hour}) {
			t.Fatal("not queued")
		}
		f := c.Take("status", `{"room_id":"a","mute":3600}`)
		if res, scopes, _ := muteEvents(h); len(res) != 0 || len(scopes) != 0 {
			t.Fatalf("before the answer: %+v %+v", res, scopes)
		}
		c.Notify("status", `{"room_id":"a","mute":3600}`)
		c.Reply(f.ID, `{}`)
		res, scopes, _ := muteEvents(h)
		want := MuteResult{RoomID: "a", Mute: Mute{On: true, For: time.Hour}, Echoed: true}
		if len(res) != 1 || res[0] != want {
			t.Fatalf("results %+v, want %+v", res, want)
		}
		end := time.Now().Add(time.Hour)
		if sc := scopes["a"]; !sc.Muted || !sc.Own || !sc.OwnUntil.Equal(end) || !sc.MutedUntil.Equal(end) {
			t.Errorf("scope %+v, want own mute until %v", sc, end)
		}
		h.s.SetMute("a", Mute{})
		f = c.Take("status", `{"room_id":"a","mute":false}`)
		c.Notify("status", `{"room_id":"a","mute":false}`)
		c.Reply(f.ID, `{}`)
		res, scopes, _ = muteEvents(h)
		if len(res) != 1 || !res[0].Echoed || res[0].Mute.On {
			t.Errorf("unmute result %+v", res)
		}
		if sc := scopes["a"]; sc.Muted || sc.Own {
			t.Errorf("unmuted scope %+v", sc)
		}
	})
}

// A pause is status {mute} without room_id (§4.5.3): Quiet follows the
// echo.
func TestSetMutePauseRoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("", Mute{On: true})
		f := c.Take("status", `{"mute":true}`)
		if raw := string(f.Raw); strings.Contains(raw, "room_id") {
			t.Errorf("a pause names no room: %s", raw)
		}
		c.Notify("status", `{"mute":true}`)
		c.Reply(f.ID, `{}`)
		res, _, q := muteEvents(h)
		if len(res) != 1 || !res[0].Echoed || res[0].RoomID != "" {
			t.Errorf("results %+v", res)
		}
		if len(q) != 1 || !q[0].Paused || !q[0].Until.IsZero() {
			t.Errorf("quiet %+v, want paused until resumed", q)
		}
	})
}

// N110: a {} without the status changes nothing on screen: the result
// says the echo did not come, and no scope changes.
func TestN110_ResultWithoutStatusChangesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		f := c.Take("status", `{"room_id":"a","mute":true}`)
		c.Reply(f.ID, `{}`)
		c.Notify("message", from("110", "a", "bob")) // a turn that would send a scope
		res, scopes, _ := muteEvents(h)
		if len(res) != 1 || res[0].Echoed || res[0].Err != nil || res[0].Lost || res[0].NotSent != Sent {
			t.Errorf("results %+v, want one without the echo", res)
		}
		if scopes["a"].Muted {
			t.Errorf("scope %+v: muted without the status", scopes["a"])
		}
		// A status for another room is not this request's echo.
		h.s.SetMute("a", Mute{On: true})
		f = c.Take("status", `{"room_id":"a","mute":true}`)
		c.Notify("status", `{"mute":true}`)
		c.Reply(f.ID, `{}`)
		if res, _, _ := muteEvents(h); len(res) != 1 || res[0].Echoed {
			t.Errorf("results %+v, want no echo", res)
		}
	})
}

// §4.5.3: after an error nothing changes; a retry_after says how long to
// wait, clamped, and nothing is retried on its own.
func TestSetMuteErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("", Mute{})
		f := c.Take("status", `{"mute":false}`)
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Too Many Requests","data":{"retry_after":5}}}`)
		res, _, q := muteEvents(h)
		if len(res) != 1 || res[0].Err == nil || res[0].Err.Code != proto.CodeRetryAfter ||
			res[0].Err.Message != "Too Many Requests" || res[0].RetryAfter != 5*time.Second {
			t.Fatalf("results %+v", res)
		}
		if len(q) != 0 {
			t.Errorf("quiet changed: %+v", q)
		}
		noRequest(t, c, "status")
		h.s.SetMute("a", Mute{On: true})
		f = c.Take("status", `{"room_id":"a","mute":true}`)
		c.ReplyError(f.ID, proto.CodeDenied, "At most 2 rooms can be muted")
		if res, _, _ := muteEvents(h); len(res) != 1 || res[0].Err == nil || res[0].Err.Code != proto.CodeDenied || res[0].RetryAfter != 0 {
			t.Errorf("denied: %+v", res)
		}
	})
}

// §4: a server without status is sent nothing; nor is one that is not
// live.
func TestSetMuteNotSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil) // histServer: no status
		h.s.SetMute("a", Mute{On: true})
		res, _, _ := muteEvents(h)
		if len(res) != 1 || res[0].NotSent != NoMutes {
			t.Errorf("results %+v, want NoMutes", res)
		}
		noRequest(t, c, "status")
		c.Close()
		h.nextBackoff()
		h.s.SetMute("a", Mute{On: true})
		if res, _, _ := muteEvents(h); len(res) != 1 || res[0].NotSent != NotLive {
			t.Errorf("between connections: %+v, want NotLive", res)
		}
		_ = srv
	})
}

// A request still waiting when the connection ends is lost: the mutes
// come with the next sign-in (§4.5.4).
func TestSetMuteLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		c.Take("status", `{"room_id":"a","mute":true}`)
		c.Close()
		// Said before the backoff.
		var res []MuteResult
		for {
			e := h.next()
			if r, ok := e.(MuteResult); ok {
				res = append(res, r)
			}
			if sc, ok := e.(StateChanged); ok && sc.State == Backoff {
				break
			}
		}
		if len(res) != 1 || !res[0].Lost || res[0].RoomID != "a" {
			t.Errorf("results %+v, want lost", res)
		}
	})
}

// N104: a thread's own mute is told apart from its room's (Own), for
// what m unmutes.
func TestN104_ThreadOwnMuteApartFromRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, true)
		h.s.Watch("t") // opened: its scope is sent
		hr := c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		muteEvents(h)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Notify("message", from("110", "a", "bob"))
		_, scopes, _ := muteEvents(h)
		if sc := scopes["t"]; !sc.Muted || sc.Own {
			t.Errorf("thread of a muted room: %+v, want muted, not its own", sc)
		}
		if sc := scopes["a"]; !sc.Muted || !sc.Own {
			t.Errorf("room: %+v", sc)
		}
		c.Notify("status", `{"room_id":"t","mute":60}`)
		c.Notify("message", from("120", "a", "bob"))
		_, scopes, _ = muteEvents(h)
		if sc := scopes["t"]; !sc.Own || !sc.OwnUntil.Equal(time.Now().Add(time.Minute)) || !sc.MutedUntil.IsZero() {
			t.Errorf("thread muted too: %+v, want its own end, muted until the room's (none)", sc)
		}
	})
}

// A room without a read state (a thread not opened) gets its RoomScope
// when a mute reaches it, its own or its room's, and when it ends
// (§4.5.3; found by the M2.2h3 reviews: the sidebar said nothing, and the
// notice "unmuted").
func TestMuteScopeOfRoomNotOpened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, true)
		muteEvents(h)
		h.s.SetMute("t", Mute{On: true})
		f := c.Take("status", `{"room_id":"t","mute":true}`)
		c.Notify("status", `{"room_id":"t","mute":true}`)
		c.Reply(f.ID, `{}`)
		res, scopes, _ := muteEvents(h)
		if len(res) != 1 || !res[0].Echoed {
			t.Fatalf("results %+v", res)
		}
		if sc, ok := scopes["t"]; !ok || !sc.Muted || !sc.Own {
			t.Errorf("thread's scope %+v (sent %v), want its own mute", sc, ok)
		}
		c.Notify("status", `{"room_id":"t","mute":false}`)
		if _, scopes, _ := muteEvents(h); scopes["t"].Muted {
			t.Errorf("unmuted: %+v", scopes["t"])
		}
		// Its room's mute reaches it too.
		c.Notify("status", `{"room_id":"a","mute":true}`)
		if _, scopes, _ := muteEvents(h); !scopes["t"].Muted || scopes["t"].Own {
			t.Errorf("with its room: %+v, want muted, not its own", scopes["t"])
		}
	})
}

// A retry_after without data says no wait (found by the spec review: not
// "1 s").
func TestSetMuteRetryAfterWithoutData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		f := c.Take("status", `{"room_id":"a","mute":true}`)
		c.ReplyError(f.ID, proto.CodeRetryAfter, "Too Many Requests")
		if res, _, _ := muteEvents(h); len(res) != 1 || res[0].Err == nil || res[0].RetryAfter != 0 {
			t.Errorf("retry_after without data: %+v, want no wait", res)
		}
	})
}

// A thread joined after its room was muted gets its scope; one left and
// joined again gets it again (found by the re-check of the M2.2h3 fixes).
func TestMuteScopeOfRoomJoinedLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, true)
		muteEvents(h)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		muteEvents(h)
		thread := `{"room_id":"t2","log_id":"1","title":"T2","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}`
		c.Notify("room_update", `{"joined":[`+thread+`]}`)
		if _, scopes, _ := muteEvents(h); !scopes["t2"].Muted {
			t.Errorf("thread joined later: %+v, want muted with its room", scopes["t2"])
		}
		c.Notify("status", `{"room_id":"t","mute":true}`)
		if _, scopes, _ := muteEvents(h); !scopes["t"].Own {
			t.Fatalf("thread's own mute: %+v", scopes["t"])
		}
		c.Notify("room_update", `{"left":[{"room_id":"t"}]}`)
		muteEvents(h)
		c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}]}`)
		if _, scopes, _ := muteEvents(h); !scopes["t"].Own {
			t.Errorf("joined again: %+v (sent %v), want its own mute again", scopes["t"], len(scopes) > 0)
		}
		// A room left: its thread's scope still follows its mute (found
		// by the second re-check).
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		muteEvents(h)
		c.Notify("status", `{"room_id":"a","mute":false}`)
		if _, scopes, _ := muteEvents(h); scopes["t2"].Muted {
			t.Errorf("room left and unmuted: thread %+v, want unmuted", scopes["t2"])
		}
	})
}

// A request without a reply ends after MuteTimeout with NoAnswer, so the
// UI can ask again (the user's choice on PR #96); a late reply is ignored.
func TestSetMuteNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		f := c.Take("status", `{"room_id":"a","mute":true}`)
		time.Sleep(MuteTimeout - time.Second)
		if res, _, _ := muteEvents(h); len(res) != 0 {
			t.Fatalf("before the timeout: %+v", res)
		}
		time.Sleep(time.Second)
		res, _, _ := muteEvents(h)
		if len(res) != 1 || !res[0].NoAnswer || res[0].Lost || res[0].Err != nil || res[0].RoomID != "a" {
			t.Fatalf("results %+v, want no answer", res)
		}
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Reply(f.ID, `{}`) // late: the status applies; no second result
		res, scopes, _ := muteEvents(h)
		if len(res) != 0 {
			t.Errorf("after a late reply: %+v", res)
		}
		if !scopes["a"].Muted {
			t.Errorf("a late status does not apply: %+v", scopes["a"])
		}
		// Answered in time: the timer does nothing later.
		h.s.SetMute("a", Mute{})
		f = c.Take("status", `{"room_id":"a","mute":false}`)
		c.Notify("status", `{"room_id":"a","mute":false}`)
		c.Reply(f.ID, `{}`)
		if res, _, _ := muteEvents(h); len(res) != 1 || !res[0].Echoed {
			t.Fatalf("results %+v", res)
		}
		time.Sleep(MuteTimeout)
		if res, _, _ := muteEvents(h); len(res) != 0 {
			t.Errorf("after the timeout of an answered request: %+v", res)
		}
	})
}
