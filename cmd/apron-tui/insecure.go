package main

import (
	"context"
	"io"
	"strings"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
)

// confirmInsecure decides whether cmd may connect addr, before anything is
// sent. N79: a ws:// address of another machine is asked about every time,
// defaulting to no, and the answer is never saved; --insecure (flag) is for
// development and answers yes ahead of time (the UI's own yes goes through
// confirmInsecureYes). The question needs a terminal
// to read the answer from (t) and to show it on (shown: stderr is one);
// without both, the answer is no. It returns the Insecure value for
// client.Config and, when cmd must stop, its exit code (2: nobody can be
// asked, 1: the user said no or the run was cancelled).
func confirmInsecure(ctx context.Context, cmd, addr string, flag bool, t signin.Terminal, shown bool, e *out.Printer) (insecure bool, code int) {
	return confirmInsecureYes(ctx, cmd, addr, flag, false, t, shown, e)
}

// confirmInsecureYes is confirmInsecure for a caller that may already have
// the user's yes (asked: the UI asked in its status bar): that yes connects
// with a plain risk line, which names no flag the user never typed. With
// both asked and flag, the flag's "(--insecure)" line is printed. Neither
// does anything for an address that needs no yes (addr.IsInsecure false:
// wss://, loopback ws://): no line, not insecure.
func confirmInsecureYes(ctx context.Context, cmd, address string, flag, asked bool, t signin.Terminal, shown bool, e *out.Printer) (insecure bool, code int) {
	if !addr.IsInsecure(address) {
		return false, 0
	}
	c, a := sanitize.Line(cmd), addrLabel(address)
	if asked && !flag {
		e.Printf("%s: insecure connection to %s: %s", c, a, sanitize.Line(insecureRisk(cmd, false)))
		return true, 0
	}
	if flag {
		e.Printf("%s: insecure connection to %s (--insecure): %s", c, a, sanitize.Line(insecureRisk(cmd, false)))
		return true, 0
	}
	if t == nil || !t.IsTerminal() || !shown {
		e.Printf("%s: insecure connection to %s: ws:// to another machine is not encrypted. Use wss://; --insecure connects anyway, for development.", c, a)
		return false, 2
	}
	e.Printf("ws:// to another machine is not encrypted: %s", sanitize.Line(insecureRisk(cmd, true)))
	yes, err := askYes(ctx, t, e, sanitize.Line("Insecure connection to "+addr.Label(address)+". Do you wish to continue? [y/N] "))
	switch {
	case err != nil:
		e.Printf("")
		e.Printf("%s: cancelled", c)
		return false, 1
	case !yes:
		e.Printf("%s: not connected", c)
		return false, 1
	}
	return true, 0
}

// insecureRisk says what crosses the network unencrypted for cmd: check
// sends no token and no message, but what it is told could be read or
// changed on the way. long is the sentence before the question.
func insecureRisk(cmd string, long bool) string {
	switch {
	case cmd == "check" && long:
		return "what the server says could be read or changed on the way."
	case cmd == "check":
		return "what the server says could be read or changed on the way"
	case long:
		return "your token and every message cross the network in clear text."
	}
	return "the token and every message cross the network unencrypted"
}

// inputFlusher is a terminal that can drop input typed before a question.
type inputFlusher interface{ FlushInput() error }

// maxAnswer bounds the answer line that is kept; a longer one is a no.
const maxAnswer = 64

// askYes shows prompt and reads one line from the terminal, which stays in
// its usual (cooked) mode: the user sees what they type and ends it with
// Enter, so no key of the answer is left for a later question. y or yes,
// in any case, is yes; anything else, Enter alone included, is no, and so
// is input that ends without Enter. Input typed before the prompt is
// dropped first: it is not the answer. err is ctx's when it ends first.
func askYes(ctx context.Context, t signin.Terminal, e *out.Printer, prompt sanitize.Safe) (bool, error) {
	if f, ok := t.(inputFlusher); ok {
		_ = f.FlushInput() // best effort: without it a typed-ahead line answers
	}
	cr, err := signin.Stoppable(t)
	if err != nil {
		return false, err
	}
	e.Prompt(prompt)
	got := make(chan bool, 1)
	go func() { got <- readYes(cr) }()
	select {
	case yes := <-got:
		cr.Close()
		return yes, nil
	case <-ctx.Done():
		// The read is stopped and waited for, so it takes no later key
		// (docs/DESIGN.md §7.1); one that cannot be stopped (see
		// signin.Stoppable: a fake in tests, a file) ends at its next read.
		if cr.Cancel() {
			<-got
			cr.Close()
		}
		return false, ctx.Err()
	}
}

// readYes reads up to the first line end and reports whether that line
// says yes.
func readYes(r io.Reader) bool {
	var line []byte
	buf := make([]byte, 256)
	for {
		n, err := r.Read(buf)
		for _, b := range buf[:n] {
			if b == '\n' || b == '\r' {
				w := strings.ToLower(strings.TrimSpace(string(line)))
				return len(line) <= maxAnswer && (w == "y" || w == "yes")
			}
			if len(line) <= maxAnswer {
				line = append(line, b)
			}
		}
		if err != nil {
			return false
		}
	}
}
