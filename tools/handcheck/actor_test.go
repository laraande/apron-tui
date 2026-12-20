package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// emailServer answers email sign-in, refusing the code request with
// refusals[i] on the i-th request while it has one (nil: accept).
func emailServer(t *testing.T, refusals ...*apronError) (addr string, codeRequests func() int) {
	var mu sync.Mutex
	n := 0
	addr = fakeServer(t, func(method string, p map[string]any) (any, *apronError) {
		if method != "auth" {
			return nil, &apronError{Code: -32601, Message: "unsupported"}
		}
		if p["email"] == nil {
			return map[string]any{"you": map[string]any{"user_id": "u7"}, "token": "tok"}, nil
		}
		mu.Lock()
		defer mu.Unlock()
		n++
		if n <= len(refusals) && refusals[n-1] != nil {
			return nil, refusals[n-1]
		}
		return map[string]any{}, nil
	})
	return addr, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func resendRefusal(data string) *apronError {
	e := &apronError{Code: -32002, Message: "An email was just sent to this address; try again shortly"}
	if data != "" {
		e.Data = json.RawMessage(data)
	}
	return e
}

func emailActor(t *testing.T, addr string) (*actor, *[]time.Duration) {
	t.Helper()
	a, err := connect("mine", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	var waits []time.Duration
	a.pause = func(d time.Duration, _ string) { waits = append(waits, d) }
	return a, &waits
}

func code(string) (string, error) { return "CODE", nil }

// aprond refuses a second email to one address within 30 s (-32002
// with data.retry_after); the sign-in waits that long and asks again.
func TestEmailWaitsOutTheResendLimit(t *testing.T) {
	addr, requests := emailServer(t, resendRefusal(`{"retry_after":7}`))
	a, waits := emailActor(t, addr)
	tok, err := a.email("me@hc.test", "", code)
	if err != nil || tok != "tok" {
		t.Fatalf("email: %q, %v", tok, err)
	}
	if fmt.Sprint(*waits) != "[7s]" || requests() != 2 {
		t.Errorf("waits %v, code requests %d; want [7s], 2", *waits, requests())
	}
}

// spec 1.1 gives retry_after in seconds, not only whole ones: a
// fraction is waited out, rounded up to the next second.
func TestEmailWaitsAFractionalRetryAfter(t *testing.T) {
	addr, _ := emailServer(t, resendRefusal(`{"retry_after":6.2}`))
	a, waits := emailActor(t, addr)
	if _, err := a.email("me@hc.test", "", code); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(*waits) != "[7s]" {
		t.Errorf("waits %v, want [7s]", *waits)
	}
}

func TestEmailWaitsThirtySecondsWithoutRetryAfter(t *testing.T) {
	for _, data := range []string{"", `{}`, `{"retry_after":"soon"}`, `{"retry_after":0}`, `{"retry_after":-2.5}`, `[1]`} {
		addr, _ := emailServer(t, resendRefusal(data))
		a, waits := emailActor(t, addr)
		if _, err := a.email("me@hc.test", "", code); err != nil {
			t.Fatalf("data %q: %v", data, err)
		}
		if fmt.Sprint(*waits) != "[30s]" {
			t.Errorf("data %q: waits %v, want [30s]", data, *waits)
		}
	}
}

func TestEmailGivesUpAfterThreeTries(t *testing.T) {
	r := resendRefusal(`{"retry_after":1}`)
	addr, requests := emailServer(t, r, r, r, r)
	a, waits := emailActor(t, addr)
	_, err := a.email("me@hc.test", "", code)
	if err == nil || !strings.Contains(err.Error(), "just sent") || !strings.Contains(err.Error(), "gave up after 3 tries") {
		t.Errorf("err = %v, want the server's refusal and that the runner gave up", err)
	}
	if len(*waits) != 2 || requests() != 3 {
		t.Errorf("waits %v, code requests %d; want 2 waits, 3 requests", *waits, requests())
	}
}

// aprond's hourly limit asks for a wait far longer than a scenario
// should sit through: fail at once and say why.
func TestEmailDoesNotWaitALongRetryAfter(t *testing.T) {
	for _, data := range []string{`{"retry_after":61}`, `{"retry_after":60.5}`, `{"retry_after":3000}`, `{"retry_after":3000.5}`, `{"retry_after":99999999999999}`, `{"retry_after":1e300}`, `{"retry_after":1e400}`} {
		addr, requests := emailServer(t, resendRefusal(data))
		a, waits := emailActor(t, addr)
		_, err := a.email("me@hc.test", "", code)
		if err == nil || !strings.Contains(err.Error(), "just sent") || !strings.Contains(err.Error(), "not waiting") {
			t.Errorf("data %s: err = %v, want the server's refusal and why the runner did not wait", data, err)
		}
		if len(*waits) != 0 || requests() != 1 {
			t.Errorf("data %s: waits %v, code requests %d; want none, 1", data, *waits, requests())
		}
	}
}

func TestEmailDoesNotRetryOtherErrors(t *testing.T) {
	addr, requests := emailServer(t, &apronError{Code: -32602, Message: "bad address"})
	a, waits := emailActor(t, addr)
	if _, err := a.email("me@hc.test", "", code); err == nil || !strings.Contains(err.Error(), "bad address") {
		t.Errorf("err = %v", err)
	}
	if len(*waits) != 0 || requests() != 1 {
		t.Errorf("waits %v, code requests %d; want none, 1", *waits, requests())
	}
}

// The scenario output says the run is waiting, and the code is read from
// the log after the wait.
func TestUserEmailSaysItIsWaiting(t *testing.T) {
	r := newTestRunner(t, &fakeRex{screens: []string{""}})
	r.c.vals["code-match"] = []string{"sign-in code", "code="}
	r.logPath = filepath.Join(r.dir, "server.log")
	mustWriteFile(t, r.logPath, nil, 0o600)
	var slept []time.Duration
	r.sleep = func(d time.Duration) {
		slept = append(slept, d)
		f, _ := os.OpenFile(r.logPath, os.O_APPEND|os.O_WRONLY, 0)
		fmt.Fprintln(f, `msg="sign-in code" to=me@hc.test code=C1`)
		f.Close()
	}
	r.address, _ = emailServer(t, resendRefusal(`{"retry_after":4}`))
	defer r.closeActors()
	if err := r.do(mustParse(t, "user mine email me@hc.test")[0]); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(slept) != "[4s]" {
		t.Errorf("slept %v, want [4s]", slept)
	}
	out := r.out.(*strings.Builder).String()
	if !strings.Contains(out, "mine: An email was just sent to this address; try again shortly; waiting 4s and asking again") {
		t.Errorf("output does not say it waits:\n%s", out)
	}
}
