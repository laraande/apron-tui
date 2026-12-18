package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/ui"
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

// A second SIGTERM or SIGINT while the UI shuts down after the first is
// dropped, as Bubble Tea's own handler did: it does not kill the process
// before the terminal is restored (found by the M2.3d2 code review).
func TestUISecondSignalWhileShuttingDown(t *testing.T) {
	if !inChild(t, "TestUISecondSignalWhileShuttingDown") {
		return
	}
	ctx, stop := notifyContext(context.Background(), interrupts)
	defer stop()
	var r uiRun
	env := uiTestEnv(t, "", "", "", nil, &r, nil)
	restored := false
	env.run = func(ctx context.Context, _ *os.File, _ io.Writer, _ []ui.Server, _ ui.Options) error {
		<-ctx.Done()
		// Shutting down: the terminal is not restored yet.
		raise(t, syscall.SIGTERM)
		raise(t, syscall.SIGINT)
		time.Sleep(200 * time.Millisecond)
		restored = true
		return nil
	}
	done := make(chan int, 1)
	go func() { done <- uiWith(ctx, env, out.New(io.Discard), out.New(io.Discard), io.Discard) }()
	time.Sleep(100 * time.Millisecond)
	raise(t, syscall.SIGTERM)
	select {
	case code := <-done:
		if code != 0 || !restored {
			t.Errorf("exit %d, restored %v", code, restored)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the UI did not end")
	}
}

// The hold on the router ends once the UI has restored the terminal, not
// when every session has stopped: a stalled shutdown can still be killed
// by the next signal (found by the d2 fix PR's code review).
func TestUIReleasesHoldWhenTerminalRestored(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "", "", nil, &r, nil)
	held := -1
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, _ []ui.Server, o ui.Options) error {
		if o.Restored == nil {
			t.Error("no Restored callback")
			return nil
		}
		(*o.Restored)()
		interrupts.mu.Lock()
		held = interrupts.holds
		interrupts.mu.Unlock()
		return nil
	}
	if code := uiWith(t.Context(), env, out.New(io.Discard), out.New(io.Discard), io.Discard); code != 0 || held != 0 {
		t.Errorf("exit %d, holds after the terminal is restored: %d", code, held)
	}
}

// A SIGINT while the Preferences' editor runs (e) does not end the UI:
// a Ctrl+C reaches apron-tui as a signal when the editor keeps ISIG on
// (code -w, emacsclient) or before it goes raw. The editor here sends
// SIGINT to apron-tui only (not to itself, as a Ctrl+C would: the
// editor's own exit statuses are TestPrefsEditorIgnoresInterrupt's),
// then finishes its edit and exits 0; the UI is still running after it,
// and a SIGINT once the editor has exited ends the UI as before. Runs
// the real ui.RunShell and tea.ExecProcess on a pipe, as
// TestEditorGetsTerminal.
func TestUIEditorSurvivesSIGINT(t *testing.T) {
	if !inChild(t, "TestUIEditorSurvivesSIGINT") {
		return
	}
	ctx, stop := notifyContext(context.Background(), interrupts)
	defer stop()
	ran := filepath.Join(t.TempDir(), "ran")
	ed := editorScript(t, fmt.Sprintf(`kill -INT %d
sleep 1
printf 'notify = ["bell"]\n' >> "$1"
touch %q`, os.Getpid(), ran))
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"VISUAL": ed, "LANG": "en_US.UTF-8"}, &r, nil)
	in, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	defer w.Close()
	env.run = func(ctx context.Context, _ *os.File, _ io.Writer, _ []ui.Server, o ui.Options) error {
		// A server with no session: the shell past the welcome screen.
		return ui.RunShell(ctx, in, io.Discard, []ui.Server{{Address: "wss://home.example:8443/ws"}}, o)
	}
	done := make(chan int, 1)
	go func() { done <- uiWith(ctx, env, out.New(io.Discard), out.New(io.Discard), io.Discard) }()
	time.Sleep(200 * time.Millisecond)                     // the program reads its input
	if _, err := io.WriteString(w, "\x1bOQ"); err != nil { // F2
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := io.WriteString(w, "e"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(ran); err == nil {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("the UI ended (exit %d) while the editor ran", code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the editor never finished")
		}
	}
	time.Sleep(300 * time.Millisecond) // the UI takes the terminal back
	select {
	case code := <-done:
		t.Fatalf("the UI ended (exit %d) after a SIGINT during the editor", code)
	default:
	}
	if ctx.Err() != nil {
		t.Fatal("a SIGINT during the editor ended the program's context")
	}
	// The editor has exited: SIGINT ends the program again.
	raise(t, syscall.SIGINT)
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a SIGINT after the editor did not end the UI")
	}
}
