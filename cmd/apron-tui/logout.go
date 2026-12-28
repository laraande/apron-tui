package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
)

const logoutUsage = `usage: apron-tui logout [--yes] [<address>]

Remove the stored account (with its token) and the local state of a server,
and remove the server from servers.toml. Without <address>, the one server in
servers.toml.

This is local only: the server is not told, and the token stays valid there.
To end it, use what the server offers (on apron-go, a device token does not
expire; sending /invite-device again with the same name replaces it). When
only local state was stored (as tail --token-stdin --resume leaves it), it
says that no account or token was stored; it says neither this nor the
following when it went past another process's sign-in, which may have saved
a token. For a guest account stored without a token, it says that no token
was stored.

flags:
`

// logoutEnv is what runLogout needs from outside, so tests can replace it.
type logoutEnv struct {
	configDir func() (string, error)
	stateDir  func() (string, error)
	term      signin.Terminal // asked on; nil: none
	errTTY    bool            // stderr is a terminal, where the question shows
}

var defaultLogoutEnv = logoutEnv{
	configDir: config.Dir,
	stateDir:  config.StateDir,
	term:      signin.StdTerminal{F: os.Stdin},
}

func stdinIsTerminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func runLogout(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	env := defaultLogoutEnv
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		env.errTTY = true
	}
	return logoutWith(ctx, env, args, o, e)
}

// logoutWith implements docs/DESIGN.md §7.5 (decision 10, N10).
func logoutWith(ctx context.Context, env logoutEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	yes := fs.Bool("yes", false, "go on without asking when another apron-tui process is signing in to the server")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), logoutUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) > 1 {
		e.Printf("logout: unexpected argument %s", sanitize.Line(argShown(pos[1])))
		return 2
	}
	var arg string
	if len(pos) == 1 {
		arg = pos[0]
	}
	srv, code, err := resolveServer(env.configDir, env.stateDir, arg, true)
	if err != nil {
		e.Printf("logout: %s", sanitize.Line(err.Error()))
		return code
	}
	dir, addr, store := srv.configDir, srv.addr, srv.store
	// docs/DESIGN.md §7.5: a process that holds the lock is asked about.
	busy, err := store.Busy(addr)
	if err != nil {
		e.Printf("logout: %s", sanitize.Line(err.Error()))
		return 1
	}
	force := *yes
	if busy && !force {
		if env.term == nil || !env.term.IsTerminal() || !env.errTTY {
			e.Printf("logout: another apron-tui process is signing in to %s; run again with --yes to log out anyway", addrLabel(addr))
			return 1
		}
		e.Printf("logout: another apron-tui process is signing in to %s.", addrLabel(addr))
		yes, err := askYes(ctx, env.term, e, sanitize.Line("Log out anyway? [y/N] "))
		switch {
		case err != nil:
			e.Printf("")
			e.Printf("logout: cancelled; nothing removed")
			return 1
		case !yes:
			e.Printf("logout: nothing removed")
			return 1
		}
		force = true
	}
	had, err := store.Has(addr)
	if err != nil {
		e.Printf("logout: %s", sanitize.Line(err.Error()))
		return 1
	}
	// What account was removed decides which words are true. Remove tells
	// it under the lock, so a sign-in saving meanwhile counts; forced past a
	// busy lock, a sign-in may still save after the account file's removal,
	// so Remove reports a token.
	removed := auth.RemovedNoAccount
	if had {
		if removed, err = store.Remove(addr, force); errors.Is(err, auth.ErrLockBusy) {
			// A sign-in started after the check above.
			e.Printf("logout: another apron-tui process is signing in to %s; run again, or with --yes", addrLabel(addr))
			return 1
		} else if err != nil {
			if removed == auth.RemovedToken {
				// N10: the token is gone though the rest of the state
				// stays; the line about the server must not be lost.
				printTokenRemoved(o, addr)
			}
			e.Printf("logout: %s", sanitize.Line(err.Error()))
			return 1
		}
	}
	listed, lerr := removeServer(dir, addr)
	if !had && !listed && lerr == nil {
		e.Printf("logout: nothing is stored for %s", addrLabel(addr))
		return 1
	}
	// Said also when servers.toml could not be changed: what was stored is gone.
	switch {
	case had && removed == auth.RemovedToken:
		printTokenRemoved(o, addr)
	case had && removed == auth.RemovedGuest:
		o.Printf("Removed the local guest account and state for %s; no token was stored for it.", addrLabel(addr))
	case had:
		o.Printf("Removed the local state for %s; no account or token was stored for it.", addrLabel(addr))
	case listed:
		o.Printf("Removed %s from the server list; no token or state was stored for it.", addrLabel(addr))
	}
	if lerr != nil {
		e.Printf("logout: could not remove the server from servers.toml: %s", sanitize.Line(lerr.Error()))
		return 1
	}
	return 0
}

// printTokenRemoved says an account that may have held a token was removed. N10: the spec has no
// sign-out; say what was not done.
func printTokenRemoved(o *out.Printer, addr string) {
	o.Printf("Removed the local token and state for %s.", addrLabel(addr))
	o.Printf("The server was not told: the token stays valid there. To end it, use what the server offers.")
}
