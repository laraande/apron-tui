// Command apron-tui is a terminal client for the Apron chat protocol.
//
// This is a placeholder entry point; subcommands arrive with milestones M1+
// (see docs/DESIGN.md §12).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("apron-tui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "apron-tui %s\n", version)
		return 0
	}
	fmt.Fprintln(stderr, "apron-tui: not implemented yet; try --version")
	return 1
}
