package main

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
)

// pipeTerm is a terminal over the read end of a pipe: a file, so its reads
// can be stopped, as on stdin.
func pipeTerm(t *testing.T) (signin.StdTerminal, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return signin.StdTerminal{F: r}, w
}

// readNext reads what is in r now, with a time limit.
func readNext(t *testing.T, r *os.File) string {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.SetReadDeadline(time.Time{}) }() // reset; the pipe may be closed by now
	buf := make([]byte, 64)
	n, err := r.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// A question cancelled while it waits takes no later answer: its read is
// stopped.
func TestAskYesCancelledLeavesLaterInput(t *testing.T) {
	term, w := pipeTerm(t)
	ctx, cancel := context.WithCancel(t.Context())
	got := make(chan error, 1)
	go func() {
		_, err := askYes(ctx, term, out.New(&bytes.Buffer{}), sanitize.Line("ok? "))
		got <- err
	}()
	time.Sleep(20 * time.Millisecond) // let it wait in the read
	cancel()
	if err := <-got; err == nil {
		t.Fatal("no error after cancel")
	}
	mustWrite(t, w, "y\n")
	if s := readNext(t, term.F); s != "y\n" {
		t.Errorf("the next reader got %q", s)
	}
}
