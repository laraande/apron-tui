package main

import (
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// sendHandled sends s to the route that reads sigs, and returns once the
// route has handled it: a send alone returns when the route has received
// s, before it reads what the router is set to. Only for a synctest
// bubble that holds the route, and a handler that does not block: Wait
// also returns while the route is stuck in one.
func sendHandled(sigs chan<- os.Signal, s os.Signal) {
	sigs <- s
	synctest.Wait()
}

// TestSendHandledWaitsForTheRoute: sendHandled returns only once the route
// has handled the signal, not when it has only received it. Else a test
// that undoes an ignore after it can race the route's read of the ignore.
func TestSendHandledWaitsForTheRoute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &interruptRouter{}
		sigs := make(chan os.Signal)
		done := make(chan struct{})
		defer close(done)
		var handled atomic.Int32
		// A slow handler that never blocks: the route is running until
		// the count goes up.
		defer r.divert(func() {
			for range 1000 {
				runtime.Gosched()
			}
			handled.Add(1)
		})()
		go r.route(sigs, done, func() { t.Error("ended") },
			func(s os.Signal) { t.Errorf("killed by %v", s) })
		for i := range int32(100) {
			sendHandled(sigs, os.Interrupt)
			if n := handled.Load(); n != i+1 {
				t.Fatalf("signal %d: sendHandled returned with %d handled", i+1, n)
			}
		}
	})
}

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
	synctest.Test(t, func(t *testing.T) {
		r := &interruptRouter{}
		sigs := make(chan os.Signal)
		ended := make(chan struct{})
		killed := make(chan os.Signal, 1)
		done := make(chan struct{})
		defer close(done)
		go r.route(sigs, done, func() { close(ended) },
			func(s os.Signal) { killed <- s })

		undo := r.ignore()
		sendHandled(sigs, os.Interrupt)
		cancelled := make(chan struct{}, 1)
		undoDivert := r.divert(func() { cancelled <- struct{}{} })
		sendHandled(sigs, os.Interrupt)
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			t.Fatal("a divert set during the editor got no SIGINT")
		}
		undo()
		undo() // once only
		sendHandled(sigs, os.Interrupt)
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			t.Fatal("the editor's undo cleared the sign-in's divert")
		}
		undoDivert()
		// A divert set after the editor's undo still gets its SIGINT (F4).
		undoDivert = r.divert(func() { cancelled <- struct{}{} })
		sendHandled(sigs, os.Interrupt)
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
		sendHandled(sigs, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("SIGTERM did not end the program while the editor runs")
		}
		// After the end, a SIGINT while the editor runs is still its own:
		// dropped, not a kill, each time. A kill ends the route, so it is
		// looked for before the next send, which would block.
		for range 2 {
			sendHandled(sigs, os.Interrupt)
			select {
			case s := <-killed:
				t.Fatalf("%v killed the process while the editor runs", s)
			default:
			}
		}
		undo()
		r.mu.Lock()
		quiet := r.quiet
		r.mu.Unlock()
		if quiet != 0 {
			t.Errorf("quiet %d", quiet)
		}
		// Undone: the next SIGINT kills a stalled shutdown again.
		sendHandled(sigs, os.Interrupt)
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
		go r2.route(sigs2, done, func() { close(ended2) }, func(os.Signal) {})
		r2.ignore()()
		sendHandled(sigs2, os.Interrupt)
		select {
		case <-ended2:
		case <-time.After(5 * time.Second):
			t.Fatal("SIGINT after the editor did not end the program")
		}
	})
}
