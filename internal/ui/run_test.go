package ui

import (
	"context"
	"io"
	"os"
	"slices"
	"strconv"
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
