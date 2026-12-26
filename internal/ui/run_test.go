package ui

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// runShell runs RunShell on a pipe and returns its result, failing the test
// if it does not return in time.
func runShell(t *testing.T, ctx context.Context, in *os.File) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- RunShell(ctx, in, io.Discard, nil, Options{}) }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("RunShell did not return")
		return nil
	}
}

// The caller ending the context (main's signal context) is a normal end.
func TestRunShellContextEnds(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := runShell(t, ctx, r); err != nil {
		t.Errorf("RunShell after the context ended = %v, want nil", err)
	}
}

// SIGINT and SIGTERM are the caller's (main's router, which sends a SIGINT
// during a sign-in to the sign-in's cancel): Bubble Tea's own handler is
// off, so no signal quits the UI behind the router's back, also not in the
// moment tea.Exec hands the terminal back after a sign-in, when Bubble
// Tea no longer ignores signals but the terminal is not yet raw
// (docs/DESIGN.md §7.1, V-UX-1; found by the M2.3d2 code and spec
// reviews).
func TestRunShellLeavesSignalsToCaller(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	// The caller's handler: without one, the signal ends the test binary.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- RunShell(ctx, r, io.Discard, nil, Options{}) }()
	time.Sleep(200 * time.Millisecond) // Bubble Tea's handlers are set up
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sigs:
	case <-time.After(5 * time.Second):
		t.Fatal("the caller never got the SIGINT")
	}
	select {
	case err := <-done:
		t.Fatalf("a SIGINT ended the UI (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunShell = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunShell did not return")
	}
}

// An error of the UI itself is returned, so apron-tui exits 1 and says why.
func TestRunShellReturnsErrors(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	r.Close() // reading the input fails
	if err := runShell(t, t.Context(), r); err == nil {
		t.Error("RunShell with input that cannot be read = nil, want the error")
	}
}

// The editor from the Preferences (e) gets the terminal itself, the
// *os.File RunShell was given, not the program's input wrapper (pasteTap):
// os/exec passes only an *os.File straight through, and a pipe leaves
// the editor without a terminal (vim: "Input is not from a terminal").
// Runs the real tea.ExecProcess: F2 and e arrive on the input, and the
// editor (touch) leaves a file when it ran; the UI then takes the
// terminal back with no more input. The command is read only once
// RunShell has returned.
func TestEditorGetsTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ran := filepath.Join(t.TempDir(), "ran")
	var cmd *exec.Cmd
	p, o := samplePrefs()
	p.Edit = func() (*exec.Cmd, bool, error) {
		cmd = exec.Command("touch", ran)
		return cmd, false, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	// A server with no session: the shell past the welcome screen, with
	// nothing running.
	servers := []Server{{Address: "wss://home.example:8443/ws"}}
	go func() { done <- RunShell(ctx, r, io.Discard, servers, o) }()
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
		if time.Now().After(deadline) {
			t.Fatal("the editor never ran")
		}
	}
	// With a pipe in between, os/exec's copy goroutine holds Run until
	// one more read returns: the editor has exited, and the UI waits for a
	// key. With the terminal itself there is no copy.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunShell: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("after the editor exited, the UI waited for more input")
		w.Close() // ends the copy
		select {
		case err := <-done:
			t.Logf("RunShell after the copy ended: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("RunShell did not return")
		}
	}
	if f, ok := cmd.Stdin.(*os.File); !ok || f != r {
		t.Errorf("the editor's Stdin = %T, want the terminal's *os.File (%v)", cmd.Stdin, r.Name())
	}
}

// The SIGINT ignore that e sets (fix-editor-ctrl-c-quits, F1, F2) is
// lifted when the UI ends before the editor runs: e and a quit in the
// same read, or the context ending, can end Bubble Tea before it takes
// the exec, and then the exec's callback never runs. Without the lift,
// every later SIGINT is dropped and none kills a stalled shutdown (found
// by the code review). Here the hook ends the context, so the program
// ends before it gets to the exec.
func TestRunShellLiftsEditorIgnore(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ran := filepath.Join(t.TempDir(), "ran")
	var set, undone atomic.Int32
	p, o := samplePrefs()
	p.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("touch", ran), false, nil }
	p.IgnoreInterrupt = func() func() {
		set.Add(1)
		cancel()
		return func() { undone.Add(1) }
	}
	done := make(chan error, 1)
	go func() {
		done <- RunShell(ctx, r, io.Discard, []Server{{Address: "wss://home.example:8443/ws"}}, o)
	}()
	time.Sleep(200 * time.Millisecond)                     // the program reads its input
	if _, err := io.WriteString(w, "\x1bOQ"); err != nil { // F2
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := io.WriteString(w, "e"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunShell = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunShell did not return")
	}
	if _, err := os.Stat(ran); err == nil {
		t.Log("the editor ran before the program ended: the callback lifted the ignore")
	}
	if set.Load() != 1 || undone.Load() != 1 {
		t.Errorf("ignore set %d, undone %d, want 1 and 1", set.Load(), undone.Load())
	}
}
