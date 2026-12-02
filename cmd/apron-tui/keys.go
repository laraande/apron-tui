package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/ui"
)

const keysUsage = `usage: apron-tui keys

Show what this terminal sends: each key, paste, mouse, and focus event as it
arrives, the keyboard enhancements it grants, and which bytes Return sends.
Ctrl+C ends it and prints a summary. Use it to check a terminal, rex on the
phone, or a multiplexer, before relying on a key binding.
`

// keysEnv is what runKeys needs from outside, so tests can replace it.
type keysEnv struct {
	stdin    *os.File
	terminal func(stdout io.Writer) bool // stdin and stdout are terminals
	run      func(ctx context.Context, in *os.File, out io.Writer) ([]string, error)
}

var defaultKeysEnv = keysEnv{
	stdin:    os.Stdin,
	terminal: bothTerminals,
	run:      ui.RunKeys,
}

func bothTerminals(stdout io.Writer) bool {
	f, ok := stdout.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(int(f.Fd())) && stdinIsTerminal()
}

func runKeys(ctx context.Context, args []string, o, e *out.Printer, stdout io.Writer) int {
	return keysWith(ctx, defaultKeysEnv, args, o, e, stdout)
}

// keysWith implements docs/DESIGN.md §8.3 "apron-tui keys".
func keysWith(ctx context.Context, env keysEnv, args []string, o, e *out.Printer, stdout io.Writer) int {
	fs := flag.NewFlagSet("keys", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	fs.Usage = func() { io.WriteString(fs.Output(), keysUsage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		e.Printf("keys: unexpected argument %s", sanitize.Line(fs.Arg(0)))
		return 2
	}
	if !env.terminal(stdout) {
		e.Printf("keys: %s; run it in the terminal to check", sanitize.Line(ui.ErrNotTerminal.Error()))
		return 1
	}
	summary, err := env.run(ctx, env.stdin, stdout)
	if len(summary) > 0 {
		o.Printf("apron-tui keys: summary")
		for _, l := range summary {
			o.Printf("  %s", sanitize.Line(l))
		}
	}
	if err != nil {
		e.Printf("keys: %s", sanitize.Line(err.Error()))
		return 1
	}
	return 0
}
