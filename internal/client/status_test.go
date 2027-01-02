package client

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// bothServer takes dnd and invisible (§4.5.1).
const bothServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","status"],"status":["dnd","invisible"]}`

// statusEvents collects the events so far: the StatusResults in order,
// the YourStatus events, and the Quiet events.
func statusEvents(h *harness) ([]StatusResult, []YourStatus, []Quiet) {
	var res []StatusResult
	var yours []YourStatus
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
				case StatusResult:
					res = append(res, e)
				case YourStatus:
					yours = append(yours, e)
				case Quiet:
					quiet = append(quiet, e)
				}
			default:
				break pass
			}
		}
		if read == 0 {
			return res, yours, quiet
		}
	}
}

// §4.5.1: online and "" always; an optional value only when server.status
// lists it.
func TestTakes(t *testing.T) {
	both := &proto.Server{Status: []string{"dnd", "invisible"}}
	none := &proto.Server{}
	for _, tc := range []struct {
		srv  *proto.Server
		v    string
		want bool
	}{
		{none, StatusOnline, true},
		{none, StatusNone, true},
		{none, StatusDND, false},
		{none, StatusInvisible, false},
		{both, StatusDND, true},
		{both, StatusInvisible, true},
		{nil, StatusOnline, true},
		{nil, StatusDND, false},
	} {
		if got := Takes(tc.srv, tc.v); got != tc.want {
			t.Errorf("Takes(%v, %q) = %v", tc.srv, tc.v, got)
		}
	}
}

// N111: a value of server.status other than dnd and invisible is not
// offered, nor sent.
func TestN111_OnlyKnownOptionalValuesOffered(t *testing.T) {
	away := &proto.Server{Status: []string{"online", "away", "dnd"}}
	if Takes(away, "away") {
		t.Error("away is taken")
	}
	if !Takes(away, StatusDND) {
		t.Error("dnd is not taken")
	}
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","status"],"status":["away"]}`, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus("away")
		if res, _, _ := statusEvents(h); len(res) != 1 || res[0].NotSent != NotTaken {
			t.Errorf("results %+v, want NotTaken", res)
		}
		noRequest(t, c, "me")
	})
}

// §4.5.1, §4.5.2: the status is sent with me; only the you that comes
// back changes it (slice M2.2h5), and dnd silences the bell.
func TestSetStatusRoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		if !h.s.SetStatus(StatusDND) {
			t.Fatal("not queued")
		}
		f := c.Take("me", `{"status":"dnd"}`)
		if res, yours, _ := statusEvents(h); len(res) != 0 || len(yours) != 0 {
			t.Fatalf("before the answer: %+v %+v", res, yours)
		}
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada","status":"dnd"}}`)
		res, yours, q := statusEvents(h)
		want := StatusResult{Asked: "dnd", Got: "dnd", Echoed: true}
		if len(res) != 1 || res[0] != want {
			t.Fatalf("results %+v, want %+v", res, want)
		}
		if len(yours) != 1 || yours[0] != (YourStatus{Value: "dnd", Known: true}) {
			t.Errorf("your status %+v", yours)
		}
		if len(q) != 1 || !q[0].DND || !q[0].On {
			t.Errorf("quiet %+v, want dnd", q)
		}
		// None: sent as "", and dnd no longer silences.
		h.s.SetStatus(StatusNone)
		f = c.Take("me", `{"status":""}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":""}}`)
		res, yours, q = statusEvents(h)
		if len(res) != 1 || res[0].Got != "" || !res[0].Echoed {
			t.Errorf("none: %+v", res)
		}
		if len(yours) != 1 || yours[0] != (YourStatus{Value: "", Known: true}) {
			t.Errorf("your status %+v, want None", yours)
		}
		if len(q) != 1 || q[0].On {
			t.Errorf("quiet %+v, want off", q)
		}
	})
}

// §4.5.1 "Servers set it when they do not accept a value": the status the
// result's you carries is shown, not the one asked for.
func TestSetStatusOtherValueStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusInvisible)
		f := c.Take("me", `{"status":"invisible"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":""}}`)
		res, yours, _ := statusEvents(h)
		if len(res) != 1 || res[0].Asked != "invisible" || res[0].Got != "" || !res[0].Echoed {
			t.Errorf("results %+v", res)
		}
		if len(yours) != 1 || yours[0] != (YourStatus{Known: true}) {
			t.Errorf("your status %+v, want None", yours)
		}
	})
}

// §4.5.2: a result without you.status changes nothing; a user
// notification's you does, and another object about you does not.
func TestSetStatusOnlyFromYou(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada"}}`)
		res, yours, _ := statusEvents(h)
		if len(res) != 1 || res[0].Echoed || res[0].Err != nil || res[0].NotSent != Sent {
			t.Errorf("results %+v, want one without the echo", res)
		}
		if len(yours) != 0 {
			t.Errorf("your status changed without you.status: %+v", yours)
		}
		c.Notify("user", `{"new":{"user_id":"ada","status":"offline"}}`)
		if _, yours, _ := statusEvents(h); len(yours) != 0 {
			t.Errorf("a shown status replaced the chosen one: %+v", yours)
		}
		// Another client sets Invisible.
		c.Notify("user", `{"you":{"user_id":"ada","status":"invisible"}}`)
		if _, yours, _ := statusEvents(h); len(yours) != 1 || yours[0].Value != "invisible" {
			t.Errorf("your status %+v, want invisible", yours)
		}
		// An unknown value is kept as it is (§4.5.2).
		c.Notify("user", `{"you":{"user_id":"ada","status":"away"}}`)
		if _, yours, _ := statusEvents(h); len(yours) != 1 || yours[0] != (YourStatus{Value: "away", Known: true}) {
			t.Errorf("your status %+v, want away", yours)
		}
	})
}

// youUpdates drains the events so far and returns the YouUpdated ones.
func youUpdates(h *harness) []YouUpdated {
	var out []YouUpdated
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			if y, ok := e.(YouUpdated); ok {
				out = append(out, y)
			}
		default:
			return out
		}
	}
}

// §3.3.1: a me result's you is complete; when it changes the name kept for
// you (another device's, with no user notification, §3.3.3 MAY), the UI
// is told, so that it shows the name the client holds (found by the spec
// review of slice M3.1b3). The same name says nothing.
func TestSetStatusResultUpdatesYourName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada","status":"online"}`)
		youUpdates(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada","status":"dnd"}}`)
		if y := youUpdates(h); len(y) != 0 {
			t.Fatalf("same name: %+v", y)
		}
		h.s.SetStatus(StatusNone)
		f = c.Take("me", `{"status":""}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Bea","status":""}}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.Name.V != "Bea" {
			t.Fatalf("renamed: %+v", y)
		}
		// No name: cleared, shown as the user_id.
		h.s.SetStatus(StatusDND)
		f = c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		if y := youUpdates(h); len(y) != 1 || y[0].You.Name.Set {
			t.Fatalf("cleared: %+v", y)
		}
	})
}

// Errors change nothing; a retry_after says its wait; nothing is retried.
func TestSetStatusErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Too Many Requests","data":{"retry_after":5}}}`)
		res, yours, _ := statusEvents(h)
		if len(res) != 1 || res[0].Err == nil || res[0].Err.Code != proto.CodeRetryAfter || res[0].RetryAfter != 5*time.Second {
			t.Fatalf("results %+v", res)
		}
		if len(yours) != 0 {
			t.Errorf("your status changed: %+v", yours)
		}
		noRequest(t, c, "me")
	})
}

// A server without status, or one not live, is sent nothing (§4).
func TestSetStatusNotSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil) // histServer: no status
		h.s.SetStatus(StatusOnline)
		if res, _, _ := statusEvents(h); len(res) != 1 || res[0].NotSent != NoMutes {
			t.Errorf("results %+v, want NoMutes", res)
		}
		noRequest(t, c, "me")
		c.Close()
		h.nextBackoff()
		h.s.SetStatus(StatusOnline)
		if res, _, _ := statusEvents(h); len(res) != 1 || res[0].NotSent != NotLive {
			t.Errorf("between connections: %+v, want NotLive", res)
		}
	})
}

// A request still waiting when the connection ends is lost (§4.5.4: the
// status comes with the next sign-in); one with no reply ends after
// MuteTimeout, and a late reply still changes the status.
func TestSetStatusLostAndNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		time.Sleep(MuteTimeout)
		res, _, _ := statusEvents(h)
		if len(res) != 1 || !res[0].NoAnswer {
			t.Fatalf("results %+v, want no answer", res)
		}
		c.Notify("user", `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		res, yours, _ := statusEvents(h)
		if len(res) != 0 || len(yours) != 1 || yours[0].Value != "dnd" {
			t.Errorf("late: results %+v, status %+v", res, yours)
		}
		h.s.SetStatus(StatusOnline)
		c.Take("me", `{"status":"online"}`)
		c.Close()
		var lost []StatusResult
		for {
			e := h.next()
			if r, ok := e.(StatusResult); ok {
				lost = append(lost, r)
			}
			if sc, ok := e.(StateChanged); ok && sc.State == Backoff {
				break
			}
		}
		if len(lost) != 1 || !lost[0].Lost || lost[0].Asked != "online" {
			t.Errorf("results %+v, want lost", lost)
		}
	})
}

// §4.5.4: each sign-in brings the status; one without it has none known.
func TestYourStatusAtSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAs(t, bothServer, false, `{"user_id":"ada","status":"invisible"}`)
		_ = h
		// liveAs drained the events; the session holds it.
		if st := h.s.st; st.status != "invisible" || !st.statusKnown || st.dnd {
			t.Errorf("held %q %v dnd %v", st.status, st.statusKnown, st.dnd)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAs(t, bothServer, false, `{"user_id":"ada"}`)
		if st := h.s.st; st.statusKnown {
			t.Errorf("known without a status: %q", st.status)
		}
	})
}

// A result that comes after MuteTimeout still changes your status, with
// no second result, also when no user notification comes with it (found
// by the code review: the reply was forgotten and dropped).
func TestSetStatusLateResultApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		time.Sleep(MuteTimeout)
		if res, _, _ := statusEvents(h); len(res) != 1 || !res[0].NoAnswer {
			t.Fatalf("results %+v, want no answer", res)
		}
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		res, yours, q := statusEvents(h)
		if len(res) != 0 {
			t.Errorf("a second result: %+v", res)
		}
		if len(yours) != 1 || yours[0].Value != "dnd" {
			t.Errorf("your status %+v, want dnd", yours)
		}
		if len(q) != 1 || !q[0].DND {
			t.Errorf("quiet %+v, want dnd", q)
		}
		// A request that timed out and then lost its connection says
		// nothing more.
		h.s.SetStatus(StatusOnline)
		c.Take("me", `{"status":"online"}`)
		time.Sleep(MuteTimeout)
		statusEvents(h)
		c.Close()
		for {
			e := h.next()
			if r, ok := e.(StatusResult); ok {
				t.Errorf("after the timeout: %+v", r)
			}
			if sc, ok := e.(StateChanged); ok && sc.State == Backoff {
				break
			}
		}
	})
}

// A late result of a request that a newer one followed changes nothing:
// the newer one's answer stands (found by the re-check of the review
// fixes).
func TestSetStatusLateResultAfterNewerRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		old := c.Take("me", `{"status":"dnd"}`)
		time.Sleep(MuteTimeout)
		statusEvents(h)
		h.s.SetStatus(StatusInvisible)
		f := c.Take("me", `{"status":"invisible"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":"invisible"}}`)
		statusEvents(h)
		c.Reply(old.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		if res, yours, _ := statusEvents(h); len(res) != 0 || len(yours) != 0 {
			t.Errorf("the late result changed something: %+v %+v", res, yours)
		}
	})
}

// §3.3.3: a user notification that moves the connection to another
// account drops the previous account's status, also when the new you
// carries none; the same account under a new user_id (N70) keeps it
// (found by the spec review).
func TestStatusDroppedForAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		statusEvents(h)
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		if _, yours, _ := statusEvents(h); len(yours) != 0 {
			t.Errorf("the same account: %+v, want the status kept", yours)
		}
		c.Notify("user", `{"you":{"user_id":"bea"}}`)
		_, yours, q := statusEvents(h)
		if len(yours) != 1 || yours[0].Known {
			t.Errorf("another account: %+v, want not known", yours)
		}
		if len(q) != 1 || q[0].DND {
			t.Errorf("quiet %+v, want dnd off", q)
		}
	})
}

// §3.3.3: a switch to another account drops the previous account's
// mutes too: the pause ends, and a room the previous account muted is
// not muted in the new account's listing (N84; dropMutes, found by the
// re-check of the fixes).
func TestMutesDroppedForAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada"}`)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		scopes, q, _ := scopeEvents(h)
		if len(q) == 0 || !q[len(q)-1].Paused || !scopes["a"].Muted {
			t.Fatalf("quiet %+v, a %+v: want paused and a muted", q, scopes["a"])
		}
		c.Notify("user", `{"you":{"user_id":"bea"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		scopes, q, _ = scopeEvents(h)
		if len(q) == 0 || q[len(q)-1].Paused {
			t.Errorf("quiet %+v, want not paused", q)
		}
		if a, ok := scopes["a"]; !ok || a.Muted {
			t.Errorf("a's scope %+v (sent %v), want sent, not muted", a, ok)
		}
	})
}

// §3.3.3, N110: a pause or a room mute still waiting for its reply
// when the connection switches to another account is not reported as
// done: its echo set the previous account's mute, which the switch
// dropped, so the reply is worded as one that changed nothing (found by
// the code review).
func TestN110_AnotherAccountReplyNotEchoed(t *testing.T) {
	for _, tc := range []struct{ room, frame string }{
		{"", `{"mute":true}`},
		{"a", `{"room_id":"a","mute":true}`},
	} {
		t.Run("room="+tc.room, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada"}`)
				muteEvents(h)
				h.s.SetMute(tc.room, Mute{On: true})
				f := c.Take("status", tc.frame)
				c.Notify("status", tc.frame)
				muteEvents(h)
				c.Notify("user", `{"you":{"user_id":"bea"}}`)
				muteEvents(h)
				c.Reply(f.ID, `{}`)
				res, _, _ := muteEvents(h)
				want := MuteResult{RoomID: tc.room, Mute: Mute{On: true}}
				if len(res) != 1 || res[0] != want {
					t.Errorf("after the switch: %+v, want %+v (not echoed)", res, want)
				}
			})
		})
	}
}

// A late result is applied when the newer request has not been answered
// yet; that request's error then changes nothing (§1.1; found by the spec
// review: the late result was dropped, and the error left the old status).
func TestSetStatusLateResultBeforeNewerAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		old := c.Take("me", `{"status":"dnd"}`)
		time.Sleep(MuteTimeout)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Reply(old.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.ReplyError(f.ID, proto.CodeRetryAfter, "Too Many Requests")
		_, yours, _ := statusEvents(h)
		if len(yours) != 1 || yours[0].Value != "dnd" {
			t.Errorf("your status %+v, want dnd from the late result", yours)
		}
	})
}

// N112: a me result whose you has no status keeps the status held; a
// status of null is held as None (known "").
func TestN112_MeResultWithoutStatusKeeps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		statusEvents(h)
		h.s.SetStatus(StatusOnline)
		f := c.Take("me", `{"status":"online"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada"}}`)
		if res, yours, _ := statusEvents(h); len(yours) != 0 || len(res) != 1 || res[0].Echoed {
			t.Errorf("without status: %+v %+v, want kept", res, yours)
		}
		h.s.SetStatus(StatusNone)
		f = c.Take("me", `{"status":""}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":null}}`)
		if _, yours, _ := statusEvents(h); len(yours) != 1 || yours[0] != (YourStatus{Known: true}) {
			t.Errorf("null: %+v, want None", yours)
		}
	})
}

// §3.1: a server frame without the status capability drops the status, so
// dnd no longer silences the bell (found by the spec review).
func TestStatusDroppedWithCapability(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		statusEvents(h)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
		_, yours, q := statusEvents(h)
		if len(yours) != 1 || yours[0].Known {
			t.Errorf("your status %+v, want not known", yours)
		}
		if len(q) != 1 || q[0].DND {
			t.Errorf("quiet %+v, want dnd off", q)
		}
	})
}

// §3.1: a server frame replaces the last whole, so one that drops the
// status capability drops your mutes with your status: the pause ends
// and a muted room's message is no longer marked muted. Both with a
// status known and without one (the guard on statusKnown must not
// keep the mutes). The room's RoomScope is sent again, not muted.
func TestStatusDroppedClearsMutes(t *testing.T) {
	for _, you := range []string{
		`{"user_id":"ada","status":"dnd"}`,
		`{"user_id":"ada"}`,
	} {
		t.Run(you, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAs(t, bothServer, false, you)
				c.Notify("status", `{"mute":true}`)
				c.Notify("status", `{"room_id":"a","mute":true}`)
				scopes, q, _ := scopeEvents(h)
				if len(q) == 0 || !q[len(q)-1].Paused || !scopes["a"].Muted {
					t.Fatalf("quiet %+v, a %+v: want paused and a muted before the drop", q, scopes["a"])
				}
				c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
				scopes, q, _ = scopeEvents(h)
				if len(q) != 1 || q[0].On || q[0].Paused {
					t.Errorf("quiet %+v, want one Quiet with nothing on", q)
				}
				if a, ok := scopes["a"]; !ok || a.Muted {
					t.Errorf("a's scope %+v (sent %v), want sent again, not muted", a, ok)
				}
				c.Notify("message", from("110", "a", "bob", "ada"))
				want := []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, UserID: "bob"}}
				if got := bellEvents2(h); !slices.Equal(got, want) {
					t.Errorf("after the drop: %+v, want %+v", got, want)
				}
			})
		})
	}
}

// §3.1, F2: a later server frame that keeps status changes neither the
// mutes nor the status, and sends no Quiet or RoomScope.
func TestStatusKeptKeepsMutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		scopeEvents(h)
		statusEvents(h)
		c.SendServer(bothServer)
		scopes, q, _ := scopeEvents(h)
		_, yours, q2 := statusEvents(h)
		if len(q) != 0 || len(q2) != 0 || len(scopes) != 0 || len(yours) != 0 {
			t.Errorf("quiet %+v %+v, scopes %+v, your status %+v, want nothing sent", q, q2, scopes, yours)
		}
		c.Notify("message", from("110", "a", "bob", "ada"))
		if got, _ := bellEvents(h); len(got) != 0 {
			t.Errorf("after the frame: %+v, want the pause to silence the bell", got)
		}
	})
}

// N102, F3: a frame without status between the sign-in and Live clears
// the mutes the server just sent; nothing goes out before Live, then the
// cleared state does. The reconnect signs in on a server that lists
// status, with dnd, and drops it before the listing's reply.
func TestN102_StatusDroppedBeforeLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		scopeEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(bothServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		rl := c.Take("room_list", "")
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.SendServer(histServer)
		if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
			t.Errorf("before Live: quiet %+v, scopes %+v, want nothing", q, scopes)
		}
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		scopes, q, _ := scopeEvents(h)
		if len(q) != 1 || q[0].On || q[0].DND || q[0].Paused {
			t.Errorf("at Live: quiet %+v, want one Quiet with nothing on", q)
		}
		if a, ok := scopes["a"]; !ok || a.Muted {
			t.Errorf("at Live: a's scope %+v (sent %v), want sent, not muted", a, ok)
		}
	})
}

// N102, N159 (c): the last connection lists status and is muted; the new
// one lists none, so the mutes it sends all the same are ignored, and a
// second frame comes during the hold. Nothing goes out before Live, then
// the cleared state does.
func TestN102_StatusFrameAgainBeforeLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100On(t, statusServer, nil)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		scopeEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "110", "1")), func() {
			c.Notify("status", `{"mute":true}`)
			c.Notify("status", `{"room_id":"a","mute":true}`)
			c.SendServer(histServer)
			if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
				t.Errorf("before Live: quiet %+v, scopes %+v, want nothing", q, scopes)
			}
		})
		scopes, q, _ := scopeEvents(h)
		if len(q) != 1 || q[0].On || q[0].Paused {
			t.Errorf("at Live: quiet %+v, want one Quiet with nothing on", q)
		}
		if a, ok := scopes["a"]; !ok || a.Muted {
			t.Errorf("at Live: a's scope %+v (sent %v), want sent, not muted", a, ok)
		}
	})
}

// §3.1, §4: a pause still waiting for its reply when a frame drops status
// ends as "no mutes", not as a pause echoed: the frame cleared it, and the
// screen would word a success from the cleared state ("notifications
// resumed"). The reply that comes later is not reported again.
func TestN159_DropEndsWaitingMutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada"}`)
		muteEvents(h)
		h.s.SetMute("", Mute{On: true, For: time.Hour})
		f := c.Take("status", `{"mute":3600}`)
		c.Notify("status", `{"mute":3600}`)
		muteEvents(h)
		c.SendServer(histServer)
		res, _, q := muteEvents(h)
		want := MuteResult{Mute: Mute{On: true, For: time.Hour}, NotSent: NoMutes}
		if len(res) != 1 || res[0] != want {
			t.Errorf("at the drop: %+v, want %+v", res, want)
		}
		if len(q) != 1 || q[0].Paused {
			t.Errorf("quiet %+v, want one Quiet, not paused", q)
		}
		c.Reply(f.ID, `{}`)
		if res, _, _ := muteEvents(h); len(res) != 0 {
			t.Errorf("after the reply: %+v, want nothing more", res)
		}
	})
}

// §3.1, §4: a me request with status still waiting when a frame drops
// status ends as "no mutes", and its reply, or a late one's (after its
// NoAnswer), sets no status: the frame cleared it, and dnd would silence
// the bell with no way to undo it (found by the re-check of the fixes).
func TestN159_DropEndsWaitingStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		old := c.Take("me", `{"status":"dnd"}`)
		time.Sleep(MuteTimeout)
		statusEvents(h)
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.SendServer(histServer)
		res, _, _ := statusEvents(h)
		want := StatusResult{Asked: StatusDND, NotSent: NoMutes}
		if len(res) != 1 || res[0] != want {
			t.Errorf("at the drop: %+v, want %+v", res, want)
		}
		c.Reply(f.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		c.Reply(old.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
		if res, yours, q := statusEvents(h); len(res) != 0 || len(yours) != 0 || len(q) != 0 {
			t.Errorf("after the replies: %+v %+v %+v, want nothing", res, yours, q)
		}
	})
}

// §4.5.3: a thread of a muted room with no read state of its own (in
// st.bare) has its RoomScope sent again, not muted, when a frame drops
// status; and a timed pause ends with it.
func TestN159_DropClearsThreadAndTimedPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, true, `{"user_id":"ada"}`)
		c.Notify("status", `{"mute":3600}`)
		c.Notify("status", `{"room_id":"a","mute":3600}`)
		scopes, q, _ := scopeEvents(h)
		if len(q) == 0 || !q[len(q)-1].Paused || !scopes["t"].Muted {
			t.Fatalf("quiet %+v, t %+v: want paused and t muted before the drop", q, scopes["t"])
		}
		c.SendServer(histServer)
		scopes, q, _ = scopeEvents(h)
		if len(q) != 1 || q[0].On || q[0].Paused {
			t.Errorf("quiet %+v, want one Quiet with nothing on", q)
		}
		if tt, ok := scopes["t"]; !ok || tt.Muted {
			t.Errorf("t's scope %+v (sent %v), want sent again, not muted", tt, ok)
		}
	})
}

// N159: the first frame of a connection that lists no status leaves the
// mutes kept from the last connection to the sign-in (N102 hold): nothing
// goes out before Live, then the cleared state does.
func TestN159_FirstFrameLeavesMutesToSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAs(t, bothServer, false, `{"user_id":"ada"}`)
		c.Notify("status", `{"mute":true}`)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		scopes, q, _ := scopeEvents(h)
		if len(q) == 0 || !q[len(q)-1].Paused || !scopes["a"].Muted {
			t.Fatalf("quiet %+v, a %+v: want paused and a muted", q, scopes["a"])
		}
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), func() {
			if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
				t.Errorf("before Live: quiet %+v, scopes %+v, want nothing", q, scopes)
			}
		})
		scopes, q, _ = scopeEvents(h)
		if len(q) != 1 || q[0].On || q[0].Paused {
			t.Errorf("at Live: quiet %+v, want one Quiet with nothing on", q)
		}
		if a, ok := scopes["a"]; !ok || a.Muted {
			t.Errorf("at Live: a's scope %+v (sent %v), want sent, not muted", a, ok)
		}
	})
}

// N112, §4.5.4: a you without status in the auth result leaves your status
// not known: the last connection's goes, though the server lists status.
func TestN112_SignInWithoutStatusNotKnown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"dnd"}`)
		statusEvents(h)
		c.Close()
		h.nextBackoff()
		connectOn(t, srv.Accept(), bothServer, listing(roomRec("a", "100", "1")), nil)
		_, yours, q := statusEvents(h)
		if !slices.Equal(yours, []YourStatus{{}}) || !slices.Equal(q, []Quiet{{}}) {
			t.Errorf("your status %+v, quiet %+v, want not known, nothing on", yours, q)
		}
	})
}
