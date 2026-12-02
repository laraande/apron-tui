// Command apron-tui is a terminal client for the Apron chat protocol.
//
// Subcommands arrive with the milestones of docs/DESIGN.md §12. Every byte
// this command writes goes through internal/out (docs/DESIGN.md §2, V-S-5).
package main

import (
	"errors"
	"flag"
	"io"
	"os"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	harden()
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	o, e := out.New(stdout), out.New(stderr)
	fs := flag.NewFlagSet("apron-tui", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		o.Printf("apron-tui %s", sanitize.Line(version))
		return 0
	}
	e.Printf("apron-tui: not implemented yet; try --version")
	return 1
}
