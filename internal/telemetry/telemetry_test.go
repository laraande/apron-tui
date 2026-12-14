package telemetry

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/getsentry/sentry-go"
)

// testDSN is a well-formed DSN for a host nothing listens on; the mock
// transport never dials it.
const testDSN = "https://public@sentry.invalid/1"

// start turns reporting on with a mock transport and returns it; reporting
// and the sent kinds are reset when the test ends.
func start(t *testing.T, version string) *sentry.MockTransport {
	t.Helper()
	tr := &sentry.MockTransport{}
	stop, err := Start(Options{DSN: testDSN, Version: version, Transport: tr})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop()
		sent = sync.Map{}
	})
	return tr
}

// panicIn runs f under Recover(kind) and returns what reached the
// caller's own recover.
func panicIn(kind string, f func()) (got any) {
	defer func() { got = recover() }()
	func() {
		defer Recover(kind)
		f()
	}()
	return nil
}

func TestRecoverOffSendsNothing(t *testing.T) {
	if hub.Load() != nil {
		t.Fatal("reporting is on before Start")
	}
	want := errors.New("boom")
	if got, _ := panicIn("test.off", func() { panic(want) }).(error); !errors.Is(got, want) {
		t.Fatalf("recovered %v, want the same value panicked again", got)
	}
	if _, was := sent.Load("test.off"); was {
		t.Error("a kind counted as sent while reporting is off")
	}
}

func TestRecoverNoPanic(t *testing.T) {
	tr := start(t, "1.2.3")
	if got := panicIn("test.none", func() {}); got != nil {
		t.Fatalf("recovered %v from a function that returned", got)
	}
	if n := len(tr.Events()); n != 0 {
		t.Errorf("%d events without a panic", n)
	}
}

func TestRecoverReportsAndPanicsAgain(t *testing.T) {
	tr := start(t, "1.2.3")
	// An error's text can hold a server's address; it never leaves.
	secret := errors.New("dial wss://chat.example.invalid/ws: refused for alice")
	if got, _ := panicIn("test.panic", func() { panic(secret) }).(error); !errors.Is(got, secret) {
		t.Fatalf("recovered %v, want the same value panicked again", got)
	}
	ev := tr.Events()
	if len(ev) != 1 {
		t.Fatalf("%d events, want 1", len(ev))
	}
	e := ev[0]
	if e.Release != "apron-tui@1.2.3" || e.Environment != "production" || e.ServerName != "apron-tui" {
		t.Errorf("release %q environment %q server %q", e.Release, e.Environment, e.ServerName)
	}
	if e.Tags["kind"] != "test.panic" {
		t.Errorf("tags %v lack kind test.panic", e.Tags)
	}
	if len(e.Exception) != 1 {
		t.Fatalf("%d exceptions, want 1", len(e.Exception))
	}
	x := e.Exception[0]
	if x.Type != "*errors.errorString" || x.Value != "panic of type *errors.errorString" {
		t.Errorf("exception %q: %q", x.Type, x.Value)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"example.invalid", "alice", "refused", "abs_path", "context_line", "/Users/", "/home/"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the event holds %q: %s", leak, b)
		}
	}
	if x.Stacktrace == nil || len(x.Stacktrace.Frames) == 0 {
		t.Fatal("no stack trace")
	}
	var here bool
	for _, f := range x.Stacktrace.Frames {
		if f.Module == pkgPath && (f.Function == "Recover" || f.Function == "report") {
			t.Errorf("frame %s.%s is the reporter's own", f.Module, f.Function)
		}
		if strings.Contains(f.Filename, "/") {
			t.Errorf("frame file %q is a path", f.Filename)
		}
		if f.Filename == "telemetry_test.go" {
			here = true
		}
	}
	if !here {
		t.Errorf("no frame of the panicking test file: %+v", x.Stacktrace.Frames)
	}
}

func TestRecoverOncePerKind(t *testing.T) {
	tr := start(t, "dev")
	for range 3 {
		panicIn("test.loop", func() { panic("again") })
	}
	panicIn("test.other", func() { panic("other") })
	ev := tr.Events()
	if len(ev) != 2 {
		t.Fatalf("%d events, want one per kind (2)", len(ev))
	}
	if ev[0].Environment != "development" {
		t.Errorf("environment %q for a dev build", ev[0].Environment)
	}
}

func TestRecoverRuntimeErrorKeepsMessage(t *testing.T) {
	tr := start(t, "1.0.0")
	var s []int
	panicIn("test.index", func() { _ = s[3] })
	ev := tr.Events()
	if len(ev) != 1 {
		t.Fatalf("%d events, want 1", len(ev))
	}
	if v := ev[0].Exception[0].Value; v != "runtime error: index out of range [3] with length 0" {
		t.Errorf("value %q", v)
	}
}

func TestStopTurnsReportingOff(t *testing.T) {
	tr := &sentry.MockTransport{}
	stop, err := Start(Options{DSN: testDSN, Version: "1", Transport: tr})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	stop() // a second stop does nothing
	t.Cleanup(func() { sent = sync.Map{} })
	panicIn("test.stopped", func() { panic("late") })
	if n := len(tr.Events()); n != 0 {
		t.Errorf("%d events after stop", n)
	}
}

func TestStartBadDSN(t *testing.T) {
	if _, err := Start(Options{DSN: "not a dsn"}); err == nil {
		t.Fatal("Start took a bad DSN")
	}
	if hub.Load() != nil {
		t.Error("reporting is on after a failed Start")
	}
}

// TestCleanAllowList checks that clean drops every field it does not
// allow, whatever put it there.
func TestCleanAllowList(t *testing.T) {
	in := &sentry.Event{
		EventID:     "0123456789abcdef0123456789abcdef",
		Level:       sentry.LevelFatal,
		Platform:    "go",
		Release:     "apron-tui@1",
		Environment: "production",
		ServerName:  "build-box",
		Message:     "message text",
		Transaction: "room",
		Logger:      "l",
		Breadcrumbs: []*sentry.Breadcrumb{{Message: "crumb"}},
		Contexts:    map[string]sentry.Context{"device": {"name": "build-box"}},
		User:        sentry.User{ID: "alice", IPAddress: "{{auto}}"},
		Modules:     map[string]string{"m": "v"},
		Request:     &sentry.Request{URL: "https://chat.example.invalid"},
		Fingerprint: []string{"f"},
		Tags:        map[string]string{"kind": "k", "os": "linux", "server": "chat.example.invalid"},
		Exception: []sentry.Exception{{
			Type:      "T",
			Value:     "V",
			Module:    "mod",
			Mechanism: &sentry.Mechanism{Type: "panic", Description: "chat.example.invalid", Data: map[string]any{"x": "build-box"}},
			Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{{
				Function: "F", Module: "example.com/m", AbsPath: "/Users/someone/m/f.go", Lineno: 7,
				ContextLine: "secret()", PreContext: []string{"a"}, Vars: map[string]any{"v": 1},
			}}},
		}},
	}
	b, err := json.Marshal(clean(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"build-box", "message text", "crumb", "example.invalid", "alice", "auto", `"m":"v"`, "someone", "secret", `"room"`, `"mod"`, "fingerprint"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("clean kept %q: %s", leak, b)
		}
	}
	for _, keep := range []string{`"kind":"k"`, `"os":"linux"`, `"filename":"f.go"`, `"lineno":7`, `"function":"F"`, `"server_name":"apron-tui"`, `"release":"apron-tui@1"`} {
		if !strings.Contains(string(b), keep) {
			t.Errorf("clean dropped %s: %s", keep, b)
		}
	}
}
