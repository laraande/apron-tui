package main

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// SIGINT cancels a diverted sign-in only, and ends the program otherwise;
// SIGTERM always ends it (docs/DESIGN.md §7.1, V-UX-1).
func TestInterruptRouter(t *testing.T) {
	r := &interruptRouter{}
	sigs := make(chan os.Signal)
	done := make(chan struct{})
	ended := make(chan struct{})
	go r.route(sigs, done, func() { close(ended) })

	cancelled := make(chan struct{}, 2)
	undo := r.divert(func() { cancelled <- struct{}{} })
	sigs <- os.Interrupt
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the sign-in was not cancelled")
	}
	select {
	case <-ended:
		t.Fatal("SIGINT during a sign-in ended the program")
	default:
	}
	undo()
	sigs <- os.Interrupt
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT after the sign-in did not end the program")
	}
	if len(cancelled) != 0 {
		t.Error("an undone divert was called")
	}

	r2 := &interruptRouter{}
	ended2 := make(chan struct{})
	go r2.route(sigs, done, func() { close(ended2) })
	defer r2.divert(func() { t.Error("SIGTERM went to the sign-in") })()
	sigs <- syscall.SIGTERM
	select {
	case <-ended2:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM during a sign-in did not end the program")
	}
}
