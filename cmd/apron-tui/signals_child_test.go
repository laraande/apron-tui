package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// childEnv marks the test binary run by inChild.
const childEnv = "APRON_TUI_SIGNAL_CHILD"

// inChild reports whether this is the child process of test name: real
// signals go to the whole process, and a signal that is not caught
// kills it, so a test that sends them runs in a child of its own. In
// the parent, inChild runs that child and fails t if it did not pass
// (killed by a signal, say).
func inChild(t *testing.T, name string) bool {
	t.Helper()
	if os.Getenv(childEnv) == name {
		return true
	}
	// A child that hangs fails on its own timeout, named, not the
	// parent's (found by the d2 fix PR's code review).
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+name+"$", "-test.count=1", "-test.v", "-test.timeout=60s")
	cmd.Env = append(os.Environ(), childEnv+"="+name)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, b)
	}
	return false
}

// raise sends sig to this process.
func raise(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Fatal(err)
	}
}

// B7 in the stand-alone login: a second Ctrl+C (a SIGINT once the reader
// has stopped) while a guest's token is stored, made impatient by the
// "being saved" line, neither kills the process nor drops the token
// (found by the M2.3d2 code review).
func TestLoginSecondSIGINTKeepsGuestToken(t *testing.T) {
	if !inChild(t, "TestLoginSecondSIGINTKeepsGuestToken") {
		return
	}
	ctx, stop := notifyContext(context.Background(), interrupts)
	defer stop()
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{stateDir: sd, ctx: ctx}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g1"},"token":"st_G1"}`)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	raise(t, syscall.SIGINT)
	waitFor(t, r.stderr, "being saved")
	raise(t, syscall.SIGINT)
	raise(t, syscall.SIGTERM)
	time.Sleep(200 * time.Millisecond)
	h.Unlock()
	code := r.wait(t)
	a, ok := storedAccount(t, sd, srv.URL)
	if code != 0 || !ok || a.Token != "st_G1" {
		t.Errorf("exit %d, stored %+v %v:\n%s", code, a, ok, r.stderr.String())
	}
}
