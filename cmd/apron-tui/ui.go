package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/ui"
)

// uiEnv is what runUI needs from outside, so tests can replace it.
type uiEnv struct {
	stdin      *os.File
	terminal   func(stdout io.Writer) bool // stdin and stdout are terminals
	configDir  func() (string, error)
	stateDir   func() (string, error)
	getenv     func(string) string
	home       func() (string, error) // the home directory, shown as ~
	newSession func(client.Config) (*client.Session, error)
	run        func(ctx context.Context, in *os.File, out io.Writer, servers []ui.Server, o ui.Options) error
}

var defaultUIEnv = uiEnv{
	stdin:      os.Stdin,
	terminal:   bothTerminals,
	configDir:  config.Dir,
	stateDir:   config.StateDir,
	getenv:     os.Getenv,
	home:       os.UserHomeDir,
	newSession: client.New,
	run:        ui.RunShell,
}

func runUI(ctx context.Context, o, e *out.Printer, stdout io.Writer) int {
	return uiWith(ctx, defaultUIEnv, o, e, stdout)
}

// uiWith opens the UI (docs/DESIGN.md §7.1, §8): one session per server
// of servers.toml with a stored account; a server without one shows as
// signed out. With no server, the UI opens on the welcome screen.
func uiWith(ctx context.Context, env uiEnv, o, e *out.Printer, stdout io.Writer) int {
	if !env.terminal(stdout) {
		e.Printf("apron-tui: the UI needs a terminal for input and output; see apron-tui --help for the commands that do not")
		return 1
	}
	dir, err := env.configDir()
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	cfg, err := config.Load(dir)
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	var servers []ui.Server
	var states []*uiState
	defer func() {
		for _, st := range states {
			st.Close() // docs/DESIGN.md §6.2: saved on exit
		}
	}()
	if len(cfg.Servers) > 0 {
		sd, err := env.stateDir()
		if err != nil {
			e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
			return 1
		}
		store := auth.NewStore(sd)
		seen := map[string]bool{}
		for _, s := range cfg.Servers {
			addr, err := auth.Normalize(s.Address)
			if err != nil {
				e.Printf("apron-tui: %s in servers.toml: %s", sanitize.Line(s.Address), sanitize.Line(err.Error()))
				return 1
			}
			if seen[addr] {
				// Two spellings of one address: one session per account.
				continue
			}
			seen[addr] = true
			srv := uiServer(env, store, addr)
			if srv.Session != nil {
				// docs/DESIGN.md §6.2 (slice M2.2f3): the last run's room
				// and read cursors.
				st, note := openState(sd, addr)
				if st != nil {
					srv.State = st
					states = append(states, st)
				}
				srv.Note = note
			}
			servers = append(servers, srv)
		}
	}
	// config.toml's ascii, when set, overrides the locale (docs/DESIGN.md §8.1).
	ascii := ui.ASCIILocale(env.getenv)
	if cfg.ASCII != nil {
		ascii = *cfg.ASCII
	}
	opts := ui.Options{ASCII: ascii, NoColor: env.getenv("NO_COLOR") != "",
		AwayAfter: cfg.AwayAfter, IdleAfter: cfg.IdleAfter}
	// docs/DESIGN.md §8.11: the record in the terminal unless notify
	// leaves it out, the bell when notify names it; OSC 9 and 777 come
	// with M4, and say so once.
	opts.Status = cfg.Notify == nil || slices.Contains(cfg.Notify, "status")
	opts.Bell = slices.Contains(cfg.Notify, "bell")
	for _, s := range cfg.NotifyAbout {
		opts.NotifyAbout |= map[string]client.NotifyWhy{"mentions": client.WhyMention,
			"replies": client.WhyReply, "private": client.WhyPrivate, "joined": client.WhyJoined}[s]
	}
	var later []string
	for _, o := range cfg.Notify {
		if o != "bell" && o != "status" {
			later = append(later, o)
		}
	}
	if len(later) > 0 {
		opts.Note = "notify in config.toml: " + strings.Join(later, " and ") + " not supported yet, coming in a later version; only status and bell work now"
	}
	opts.Prefs = uiPrefs(env, dir, cfg)
	if err := env.run(ctx, env.stdin, stdout, servers, opts); err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	return 0
}

// uiServer is the UI's entry for one server. A server that cannot connect
// is listed with why, and the UI opens for the others (N79).
func uiServer(env uiEnv, store *auth.Store, addr string) ui.Server {
	srv := ui.Server{Address: addr}
	// docs/DESIGN.md §7.7: a newer account file is refused before
	// connecting; for that server only.
	_, ok, err := store.Load(addr)
	if err != nil {
		srv.Problem = err.Error()
		return srv
	}
	if !ok {
		return srv
	}
	// N79: a ws:// address of another machine is an insecure connection
	// (§5.2 step 1). The UI will ask first (its yes/no dialog comes in
	// M2.3); until then it does not connect it.
	if isInsecure(addr) {
		srv.Problem = "insecure connection (ws:// to another machine); use wss://"
		return srv
	}
	// Rooms and their recovery are shown from M2.2c on; the session
	// recovers them already, newest page first.
	srv.Session, err = env.newSession(client.Config{Address: addr, Credentials: auth.Stored(store, addr),
		Agent: "apron-tui/" + version, Start: client.StartNewest, Rebuild: client.StartNewest,
		// Five pages for a room not in view (docs/DESIGN.md §6.4); no
		// room is in view before M2.2c.
		PageCap: func(string) int { return 5 }})
	if err != nil {
		srv.Problem = err.Error()
	}
	return srv
}

// uiPrefs is what the Preferences overlay shows of config.toml (slice
// M2.2h1): the file as read now, with the home directory as ~, and a
// recheck that reads it again when the overlay opens (the M2.2h1
// mockup's decision 5A).
func uiPrefs(env uiEnv, dir string, cfg config.Config) *ui.Prefs {
	shown := dir
	if env.home != nil {
		if h, err := env.home(); err == nil && filepath.Clean(h) != "/" && h != "" {
			h = filepath.Clean(h) // $HOME may end in a slash (the code review)
			if rest, ok := strings.CutPrefix(dir, h+string(filepath.Separator)); ok {
				shown = filepath.Join("~", rest)
			}
		}
	}
	path := filepath.Join(shown, config.ConfigFile)
	return &ui.Prefs{Path: path, Found: cfg.Found, ReadAt: time.Now(),
		Notify: cfg.Notify, NotifyAbout: cfg.NotifyAbout, ASCII: cfg.ASCII,
		AwayAfter: cfg.AwayAfter, IdleAfter: cfg.IdleAfter,
		Recheck: func() ui.PrefsChange {
			ch := config.Recheck(dir, cfg)
			pc := ui.PrefsChange{Changed: ch.Changed, At: ch.At}
			if ch.Err != nil {
				// The paths as shown; the file's own path once, before.
				msg := strings.ReplaceAll(ch.Err.Error(), dir, shown)
				pc.Err = strings.TrimPrefix(msg, path+": ")
			}
			return pc
		}}
}
