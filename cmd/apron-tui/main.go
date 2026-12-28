// Command apron-tui is a terminal client for the Apron chat protocol.
//
// Subcommands arrive with the milestones of docs/DESIGN.md §12. M1.1 adds
// tail; M1.2 adds logout; M1.3 adds login and keys; M2.2b opens the UI when
// there is no command. Every byte this command
// writes goes through internal/out, except the out-of-band sequences of
// internal/notify (the OSC 52 copy of the sign-in link, and in the UI of what
// `y`, `L` and the `o` view copy), which carry no text of the server's but
// base64, and the screen of keys, which internal/ui draws from sanitize.Safe
// (docs/DESIGN.md §2, V-S-5).
package main

import (
	"context"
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
	// SIGINT and SIGTERM end ctx, except a SIGINT during a sign-in from
	// inside the UI, which cancels the sign-in only (signals.go).
	ctx, stop := notifyContext(context.Background(), interrupts)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

const usage = `usage: apron-tui [--version] [<command> [args]]

Without a command, apron-tui opens the chat UI for the servers in
servers.toml, or a welcome screen when there are none.

commands:
  login   sign in to a server with a passkey and store the account (apron-tui login --help)
  tail    print live messages of a server (apron-tui tail --help)
  logout  remove the stored account and state of a server (apron-tui logout --help)
  check   show a server's protocol version and capabilities, without signing in (apron-tui check --help)
  servers list the servers set up here, with their accounts and folders (apron-tui servers --help)
  keys    show what this terminal sends for keys, pastes, mouse, and focus (apron-tui keys --help)
  config  create a config.toml with every setting commented out (apron-tui config --help)
`

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	o, e := out.New(stdout), out.New(stderr)
	fs := flag.NewFlagSet("apron-tui", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	fs.Usage = func() { _, _ = io.WriteString(e.Writer(), usage) } // usage text: nothing to do if it fails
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
	rest := fs.Args()
	if len(rest) == 0 {
		return runUI(ctx, o, e, stdout)
	}
	switch rest[0] {
	case "tail":
		return runTail(ctx, rest[1:], o, e, stderr)
	case "login":
		return runLogin(ctx, rest[1:], o, e, stderr)
	case "logout":
		return runLogout(ctx, rest[1:], o, e, stderr)
	case "check":
		return runCheck(ctx, rest[1:], o, e, stderr)
	case "servers":
		return runServers(rest[1:], o, e)
	case "keys":
		return runKeys(ctx, rest[1:], o, e, stdout)
	case "config":
		return runConfig(rest[1:], o, e)
	}
	e.Printf("apron-tui: unknown command %s", sanitize.Line(argShown(rest[0])))
	fs.Usage()
	return 2
}
