package ui

import (
	"context"
	"io"
	"os"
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
