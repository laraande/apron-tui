package main

import (
	"fmt"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The set-up the commands share once their flags are read.

// checkName checks the --name of prog and returns it as it is sent. N1:
// what the user sends loses bidi controls; a control character in a name is
// a mistake, not something to send (exit status 2).
func checkName(prog, name string, e *out.Printer) (string, int) {
	if sanitize.HasControl(name) {
		e.Printf("%s: --name must not contain control characters", sanitize.Line(prog))
		return "", 2
	}
	return sanitize.Outgoing(name), 0
}

// openDebug opens the --debug log of the server addr in the state
// directory sd for prog, sends ccfg's frames and log lines to it, and says
// where it is: "<prog>: --debug writes <what> to <path>". The caller
// closes it; an error is the line to print after "<prog>: " (exit
// status 1).
func openDebug(sd, addr, prog, what string, ccfg *client.Config, e *out.Printer) (*debuglog.Log, error) {
	l, err := debuglog.OpenServer(sd, addr)
	if err != nil {
		return nil, fmt.Errorf("cannot open the debug log: %w", err)
	}
	ccfg.Frames = l.Frame
	ccfg.Log = l.Logger()
	l.Note(prog + " started")
	e.Printf("%s: --debug writes %s to %s", sanitize.Line(prog), sanitize.Line(what), sanitize.Line(l.Path()))
	return l, nil
}
