package client

import (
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
