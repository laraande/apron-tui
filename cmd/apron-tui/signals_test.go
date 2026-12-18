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
	noKill := func(s os.Signal) { t.Errorf("%v killed the process", s) }
	go r.route(sigs, done, func() { close(ended) }, noKill)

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

	close(done)
	sigs = make(chan os.Signal)
	r2 := &interruptRouter{}
	ended2 := make(chan struct{})
	go r2.route(sigs, make(chan struct{}), func() { close(ended2) }, noKill)
	defer r2.divert(func() { t.Error("SIGTERM went to the sign-in") })()
	sigs <- syscall.SIGTERM
	select {
	case <-ended2:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM during a sign-in did not end the program")
	}
}

// After the signal that ended the program, the next one kills the
// process, unless the router is held: then it is dropped until release
// (found by the M2.3d2 code review).
func TestInterruptRouterHold(t *testing.T) {
	r := &interruptRouter{}
	sigs := make(chan os.Signal)
	ended := make(chan struct{})
	killed := make(chan os.Signal, 4)
	go r.route(sigs, make(chan struct{}), func() { close(ended) }, func(s os.Signal) { killed <- s })
	release := r.hold()
	sigs <- syscall.SIGTERM
	<-ended
	sigs <- os.Interrupt
	sigs <- syscall.SIGTERM
	// The route handles one signal at a time: once a diverted one is
	// handled, so are those before it.
	barrier := make(chan struct{})
	undo := r.divert(func() { close(barrier) })
	sigs <- os.Interrupt
	<-barrier
	undo()
	release()
	release() // once only
	select {
	case s := <-killed:
		t.Fatalf("%v killed the process while held", s)
	default:
	}
	sigs <- os.Interrupt
	select {
	case s := <-killed:
		if s != os.Interrupt {
			t.Errorf("killed by %v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a signal after release did not kill")
	}
	if r.holds != 0 {
		t.Errorf("holds %d", r.holds)
	}
}

// TestInterruptRouterIgnore: while the editor runs (ignore), SIGINT does
// nothing and SIGTERM still ends the program (F3); the editor's undo does
// not clear a divert it did not set, and a divert set meanwhile or after
// the undo still gets its SIGINT (F4); after the end a SIGINT while ignored
// is dropped, not a kill, and kills again once undone; after the undo
// SIGINT ends the program (F2).
func TestInterruptRouterIgnore(t *testing.T) {
	r := &interruptRouter{}
	sigs := make(chan os.Signal)
	ended := make(chan struct{})
	killed := make(chan os.Signal, 1)
	go r.route(sigs, make(chan struct{}), func() { close(ended) },
		func(s os.Signal) { killed <- s })

	undo := r.ignore()
	sigs <- os.Interrupt
	cancelled := make(chan struct{}, 1)
	undoDivert := r.divert(func() { cancelled <- struct{}{} })
	sigs <- os.Interrupt
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("a divert set during the editor got no SIGINT")
	}
	undo()
	undo() // once only
	sigs <- os.Interrupt
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the editor's undo cleared the sign-in's divert")
	}
	undoDivert()
	// A divert set after the editor's undo still gets its SIGINT (F4).
	undoDivert = r.divert(func() { cancelled <- struct{}{} })
	sigs <- os.Interrupt
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("a divert set after the editor's undo got no SIGINT")
	}
	undoDivert()
	select {
	case <-ended:
		t.Fatal("SIGINT ended the program while ignored or diverted")
	case s := <-killed:
		t.Fatalf("%v killed the process", s)
	default:
	}
	undo = r.ignore()
	sigs <- syscall.SIGTERM
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM did not end the program while the editor runs")
	}
	// After the end, a SIGINT while the editor runs is still its own:
	// dropped, not a kill. The second send returns once the router has
	// taken the first.
	sigs <- os.Interrupt
	sigs <- os.Interrupt
	select {
	case s := <-killed:
		t.Fatalf("%v killed the process while the editor runs", s)
	default:
	}
	undo()
	r.mu.Lock()
	quiet := r.quiet
	r.mu.Unlock()
	if quiet != 0 {
		t.Errorf("quiet %d", quiet)
	}
	// Undone: the next SIGINT kills a stalled shutdown again.
	sigs <- os.Interrupt
	select {
	case s := <-killed:
		if s != os.Interrupt {
			t.Errorf("killed by %v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a SIGINT after the end and the undo did not kill")
	}

	r2 := &interruptRouter{}
	sigs2 := make(chan os.Signal)
	ended2 := make(chan struct{})
	go r2.route(sigs2, make(chan struct{}), func() { close(ended2) }, func(os.Signal) {})
	r2.ignore()()
	sigs2 <- os.Interrupt
	select {
	case <-ended2:
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT after the editor did not end the program")
	}
}
