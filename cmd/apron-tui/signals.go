package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// interruptRouter decides what SIGINT does. Normally it ends the program,
// as SIGTERM does; while the Preferences' editor runs it does nothing
// (ignore); while a sign-in runs from inside the UI, it cancels
// that sign-in only (docs/DESIGN.md §7.1, V-UX-1: cancelling never quits
// the app). The sign-in reads Ctrl+C as a byte in raw mode; the signal
// comes from a Ctrl+C typed while the terminal is in its usual mode, just
// before or after, or from kill -INT. The router is the UI's only
// handler: ui.RunShell runs Bubble Tea without its own
// (tea.WithoutSignalHandler), which would quit the UI on a SIGINT in the
// moment tea.Exec gives the terminal back (TestRunShellLeavesSignalsToCaller).
//
// A signal after the one that ended the program kills the process, in
// case shutdown stalls, except while something holds the router: then it
// is dropped (hold). A SIGINT while the editor runs is dropped also after
// the end: the editor still has the terminal, and the Ctrl+C is its own.
// The UI undoes the ignore when it ends (ui.RunShell).
type interruptRouter struct {
	mu    sync.Mutex
	to    func() // the sign-in's cancel; nil: none runs
	holds int    // holds not released
	quiet int    // ignores not undone
}

// interrupts is the process's router (main).
var interrupts = &interruptRouter{}

// divert sends SIGINT to cancel until undo is called.
func (r *interruptRouter) divert(cancel func()) (undo func()) {
	r.mu.Lock()
	r.to = cancel
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.to = nil
		r.mu.Unlock()
	}
}

// ignore makes SIGINT do nothing until undo is called: the editor of the
// Preferences has the terminal, and a Ctrl+C there is its own (the
// terminal sends it to the editor too). SIGTERM still ends the program.
// A divert set meanwhile still gets its SIGINT, and undo touches only
// what ignore set. undo may be called more than once.
func (r *interruptRouter) ignore() (undo func()) {
	r.mu.Lock()
	r.quiet++
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			r.quiet--
			r.mu.Unlock()
		})
	}
}

// hold drops the signals that come after the one that ended the program,
// until release is called, instead of letting them kill the process: the
// UI restores the terminal before it exits (Bubble Tea's own handler did
// the same), and a guest's token is stored whole (B7, N55; both found by
// the M2.3d2 code review).
func (r *interruptRouter) hold() (release func()) {
	r.mu.Lock()
	r.holds++
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			r.holds--
			r.mu.Unlock()
		})
	}
}

// route reads sigs until done is closed: a SIGINT while one is diverted
// goes there; a SIGINT while ignored is dropped, before or after the end;
// the first other signal calls end; a signal after that is dropped while
// the router is held, and otherwise goes to kill, which returns it its
// usual action.
func (r *interruptRouter) route(sigs <-chan os.Signal, done <-chan struct{}, end func(), kill func(os.Signal)) {
	ended := false
	for {
		select {
		case <-done:
			return
		case s := <-sigs:
			r.mu.Lock()
			to, held, quiet := r.to, r.holds > 0, r.quiet > 0
			r.mu.Unlock()
			switch {
			case s == os.Interrupt && to != nil:
				to()
			case s == os.Interrupt && quiet:
				// The editor's.
			case !ended:
				ended = true
				end()
			case held:
				// The terminal or a token is not safe yet.
			default:
				kill(s)
				return
			}
		}
	}
}

// notifyContext is signal.NotifyContext for SIGINT and SIGTERM, with
// SIGINT routed by r. After the signal that ends ctx, the next one kills
// the process as usual, in case shutdown stalls, unless r is held (or,
// for a SIGINT, ignored: the editor's). stop ends ctx and the routing.
func notifyContext(parent context.Context, r *interruptRouter) (ctx context.Context, stop func()) {
	ctx, cancel := context.WithCancel(parent)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	var once sync.Once
	stop = func() {
		once.Do(func() {
			signal.Stop(sigs)
			close(done)
			cancel()
		})
	}
	kill := func(s os.Signal) {
		// Not caught any more: sent again, it takes its usual action.
		signal.Stop(sigs)
		if p, err := os.FindProcess(os.Getpid()); err == nil {
			_ = p.Signal(s)
		}
	}
	go r.route(sigs, done, cancel, kill)
	context.AfterFunc(parent, stop)
	return ctx, stop
}
