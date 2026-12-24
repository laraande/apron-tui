package main

import (
	"errors"
	"fmt"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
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

// loadConfig finds the config directory and reads config.toml and
// servers.toml in it. V-S-7: the directory is checked before it is read,
// on every run of the commands that call it (check calls it only without
// an address). An error is exit status 1.
func loadConfig(configDir func() (string, error)) (string, config.Config, error) {
	dir, err := configDir()
	if err != nil {
		return "", config.Config{}, err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return "", config.Config{}, err
	}
	return dir, cfg, nil
}

// server is the server a command runs for, as resolveServer finds it.
type server struct {
	configDir string
	cfg       config.Config
	addr      string      // normalized
	stateDir  string      // "" unless asked for
	store     *auth.Store // nil unless the state directory was asked for
}

// resolveServer is the set-up of a command for one server: the config
// (loadConfig), the address from arg or servers.toml (pickAddress), and,
// with withState, the state directory and its token store. An error is
// the line to print after the command's name, with its exit status: 2 for
// the address, else 1.
func resolveServer(configDir, stateDir func() (string, error), arg string, withState bool) (server, int, error) {
	dir, cfg, err := loadConfig(configDir)
	if err != nil {
		return server{}, 1, err
	}
	addr, err := pickAddress(arg, cfg)
	if err != nil {
		return server{}, 2, err
	}
	s := server{configDir: dir, cfg: cfg, addr: addr}
	if withState {
		if s.stateDir, err = stateDir(); err != nil {
			return server{}, 1, err
		}
		s.store = auth.NewStore(s.stateDir)
	}
	return s, 0, nil
}

// pickAddress returns the normalized address from the argument, or the one
// server of servers.toml.
func pickAddress(arg string, cfg config.Config) (string, error) {
	if arg == "" {
		switch len(cfg.Servers) {
		case 0:
			return "", errors.New("no server address given, and servers.toml lists none")
		case 1:
			arg = cfg.Servers[0].Address
		default:
			return "", errors.New("servers.toml lists several servers; name one")
		}
	}
	a, err := addr.Normalize(arg)
	if err != nil {
		return "", err
	}
	return a, nil
}
