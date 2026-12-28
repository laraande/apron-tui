package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/ui"
)

const keysUsage = `usage: apron-tui keys [--record <file> [--name <terminal>] [--skip <ids>]]

Show what this terminal sends: each key, paste, mouse, and focus event as it
arrives, the keyboard enhancements it grants, and which bytes Return sends.
Ctrl+C ends it and prints a summary. Use it to check a terminal, rex on the
phone, or a multiplexer, before relying on a key binding.

With --record, it asks for a fixed list of keys, one at a time, and saves
the bytes of each to <file> (which must not exist yet) for the terminal
tests of docs/TERMINALS.md. A paste is saved as x's, never its text.
--skip leaves out steps that cannot be done here (comma-separated ids, such
as paste,wheel,click); they show as not recorded.

flags:
`

// keysEnv is what runKeys needs from outside, so tests can replace it.
type keysEnv struct {
	stdin    *os.File
	terminal func(stdout io.Writer) bool // stdin and stdout are terminals
	run      func(ctx context.Context, in *os.File, out io.Writer) ([]string, error)
	record   func(ctx context.Context, in *os.File, out io.Writer, terminal, term string, skip []string) (*ui.Recording, error)
	getenv   func(string) string
	now      func() time.Time
	create   func(path string) (io.WriteCloser, error) // fails if path exists
	remove   func(path string) error
}

var defaultKeysEnv = keysEnv{
	stdin:    os.Stdin,
	terminal: bothTerminals,
	run:      ui.RunKeys,
	record:   ui.RunKeysRecord,
	getenv:   os.Getenv,
	now:      time.Now,
	create: func(path string) (io.WriteCloser, error) {
		return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	},
	remove: os.Remove,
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
	record := fs.String("record", "", "walk through the key list and save the recording to `file`")
	name := fs.String("name", "", "the terminal's name and version for --record (default: from $TERM_PROGRAM)")
	skip := fs.String("skip", "", "with --record, leave out these steps (comma-separated `ids`)")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), keysUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		e.Printf("keys: unexpected argument %s", sanitize.Line(argShown(fs.Arg(0))))
		return 2
	}
	if (*name != "" || *skip != "") && *record == "" {
		e.Printf("keys: --name and --skip need --record")
		return 2
	}
	var skipIDs []string
	for _, id := range strings.Split(*skip, ",") {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		if !slices.Contains(ui.StepIDs(), id) {
			e.Printf("keys: --skip: unknown step %s; the steps are: %s", sanitize.Line(id), sanitize.Line(strings.Join(ui.StepIDs(), ",")))
			return 2
		}
		skipIDs = append(skipIDs, id)
	}
	if !env.terminal(stdout) {
		e.Printf("keys: %s; run it in the terminal to check", sanitize.Line(ui.ErrNotTerminal.Error()))
		return 1
	}
	if *record != "" {
		return keysRecord(ctx, env, *record, *name, skipIDs, o, e, stdout)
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

// keysRecord runs `keys --record` (docs/TERMINALS.md). The file is created
// before the script starts, so a bad path fails at once and an existing
// recording is never overwritten.
func keysRecord(ctx context.Context, env keysEnv, path, name string, skip []string, o, e *out.Printer, stdout io.Writer) int {
	if name == "" {
		name = strings.TrimSpace(env.getenv("TERM_PROGRAM") + " " + env.getenv("TERM_PROGRAM_VERSION"))
	}
	if name == "" {
		e.Printf("keys: name the terminal with --name, such as --name \"Ghostty 1.2.3\"")
		return 2
	}
	f, err := env.create(path)
	if err != nil {
		e.Printf("keys: %s", sanitize.Line(err.Error()))
		return 1
	}
	rec, err := env.record(ctx, env.stdin, stdout, name, env.getenv("TERM"), skip)
	if err == nil {
		rec.Recorded = env.now().Format(time.DateOnly)
		rec.Version = version
		_, err = f.Write(rec.Marshal())
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = env.remove(path) // the file is ours: created above, empty or partial; already failing, nothing more to do
		e.Printf("keys: %s; nothing saved", sanitize.Line(err.Error()))
		return 1
	}
	o.Printf("keys: saved the recording of %s to %s", sanitize.Line(name), sanitize.Line(path))
	return 0
}
