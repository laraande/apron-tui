package ui

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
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

// relay holds a session's events while the shell does not take them (an
// editor has the terminal, slice M2.2h2), up to relayCap, and passes them
// on in order once it does; past relayCap the session waits.
func TestRelayHoldsEvents(t *testing.T) {
	defer func(n int) { relayCap = n }(relayCap)
	relayCap = 3
	in := make(chan client.Event)
	gate := make(chan struct{})
	var got []client.Event
	done := make(chan struct{})
	go func() {
		defer close(done)
		relay(t.Context(), in, func(ev client.Event) { <-gate; got = append(got, ev) })
	}()
	// One event waits in send, relayCap in the queue: all taken at once.
	for i := range relayCap + 1 {
		select {
		case in <- client.Unread{RoomID: strconv.Itoa(i)}:
		case <-time.After(5 * time.Second):
			t.Fatalf("event %d not taken while the shell is busy", i)
		}
	}
	select {
	case in <- client.Unread{RoomID: "over"}:
		t.Fatal("taken past relayCap")
	case <-time.After(50 * time.Millisecond):
	}
	close(gate) // the shell takes events again
	in <- client.Unread{RoomID: "over"}
	close(in)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not return after in closed")
	}
	var ids []string
	for _, ev := range got {
		ids = append(ids, ev.(client.Unread).RoomID)
	}
	if want := []string{"0", "1", "2", "3", "over"}; !slices.Equal(ids, want) {
		t.Errorf("sent %q, want %q", ids, want)
	}
}

// relay returns when its context ends, with events still held.
func TestRelayStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	in := make(chan client.Event, 1)
	in <- client.Unread{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		relay(ctx, in, func(client.Event) { <-ctx.Done() })
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not return")
	}
}

// While the shell does not take events, a room's views are coalesced: a
// RoomView is the whole room, so only the latest of each room is held,
// after the events that came before it (the spec review). Ten thousand
// views of a busy room, past relayCap, hold one and never fill the queue.
func TestRelayCoalescesViews(t *testing.T) {
	in := make(chan client.Event)
	gate := make(chan struct{})
	var got []client.Event
	done := make(chan struct{})
	go func() {
		defer close(done)
		relay(t.Context(), in, func(ev client.Event) { <-gate; got = append(got, ev) })
	}()
	in <- client.Unread{RoomID: "first"} // waits in send
	for i := range 10000 {
		in <- client.RoomView{RoomID: "a", You: strconv.Itoa(i)}
		if i%10 == 0 {
			in <- client.MessageApplied{}
		}
		if i == 5000 {
			in <- client.RoomView{RoomID: "b", You: "b"}
		}
	}
	close(gate)
	close(in)
	<-done
	var views []string
	applied := 0
	for _, ev := range got[1:] {
		switch ev := ev.(type) {
		case client.RoomView:
			views = append(views, ev.RoomID+ev.You)
		case client.MessageApplied:
			applied++
		}
	}
	if want := []string{"bb", "a9999"}; !slices.Equal(views, want) {
		t.Errorf("views %q, want %q", views, want)
	}
	if applied != 1000 {
		t.Errorf("%d other events, want 1000", applied)
	}
	if _, last := got[len(got)-2].(client.MessageApplied); !last {
		t.Error("the order changed: the last MessageApplied is not just before the last view")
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
