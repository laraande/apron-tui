package main

import (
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
