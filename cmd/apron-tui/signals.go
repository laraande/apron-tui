package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// interruptRouter decides what SIGINT does. Normally it ends the program,
// as SIGTERM does; while a sign-in runs from inside the UI, it cancels
// that sign-in only (docs/DESIGN.md §7.1, V-UX-1: cancelling never quits
// the app). The sign-in reads Ctrl+C as a byte in raw mode; the signal
// comes from a Ctrl+C typed while the terminal is in its usual mode, just
// before or after, or from kill -INT. The router is the UI's only
// handler: ui.RunShell runs Bubble Tea without its own
// (tea.WithoutSignalHandler), which would quit the UI on a SIGINT in the
// moment tea.Exec gives the terminal back (TestRunShellLeavesSignalsToCaller).
type interruptRouter struct {
	mu sync.Mutex
	to func() // the sign-in's cancel; nil: none runs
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

// route reads sigs until done is closed: a SIGINT while one is diverted
// goes there; any other signal calls end and returns.
func (r *interruptRouter) route(sigs <-chan os.Signal, done <-chan struct{}, end func()) {
	for {
		select {
		case <-done:
			return
		case s := <-sigs:
			if s == os.Interrupt {
				r.mu.Lock()
				to := r.to
				r.mu.Unlock()
				if to != nil {
					to()
					continue
				}
			}
			end()
			return
		}
	}
}

// notifyContext is signal.NotifyContext for SIGINT and SIGTERM, with
// SIGINT routed by r. After the signal that ends ctx, the signals are
// no longer caught: a second one kills the process as usual, in case
// shutdown stalls. stop ends ctx and the routing.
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
	go r.route(sigs, done, stop)
	context.AfterFunc(ctx, stop)
	return ctx, stop
}
