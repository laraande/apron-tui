package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sanitize"
	apronstore "github.com/laraande/apron-tui/internal/store"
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

// uiLoginEnv is login's environment for a sign-in from inside the UI:
// the UI's directories and variables, so that login stores the account
// where the UI then reads it (found by the code review).
func uiLoginEnv(env uiEnv) func(io.Writer) loginEnv {
	return func(w io.Writer) loginEnv {
		l := defaultLoginEnv(w)
		l.getenv, l.configDir, l.stateDir = env.getenv, env.configDir, env.stateDir
		return l
	}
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
	opts := uiOptions(env, dir, cfg)
	acc := &uiAccounts{ctx: ctx, env: env, ascii: opts.ASCII, login: uiLoginEnv(env), states: map[string]*uiState{}}
	defer func() {
		for _, l := range acc.reads {
			if l != nil {
				l.Close()
			}
		}
		for _, st := range acc.order {
			// docs/DESIGN.md §6.2: saved on exit; a failure is a warning
			// on stderr, the exit code stays.
			if err := st.Close(); err != nil {
				e.Printf("apron-tui: %s: the latest room and read positions were not saved: %s",
					sanitize.Line(st.addr), sanitize.Line(err.Error()))
			}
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
			srv := uiServer(env, sd, store, addr, false, acc.readLog(sd, addr),
				func() (ui.State, string) { return acc.open(sd, addr) })
			servers = append(servers, srv)
		}
	}
	opts.Accounts = acc.accounts()
	// A signal after the one that ends the UI is dropped until the UI has
	// restored the terminal, as Bubble Tea's own handler did (it is off:
	// signals.go; found by the M2.3d2 code review). Then, while the
	// sessions stop, the next one kills a stalled shutdown again.
	release := interrupts.hold()
	opts.Restored = &release
	err = env.run(ctx, env.stdin, stdout, servers, opts)
	release()
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	return 0
}

// uiServer is the UI's entry for one server. A server that cannot connect
// is listed with why, and the UI opens for the others (N79). insecure: the
// user said yes to a ws:// address of another machine.
//
// rl is the server's read-state log (reads.log), nil for none. sd is the
// state directory: the server panel shows the server's directory in it,
// with ~ for the home directory, in every case (slice M2.4e3, B5).
//
// open gives its saved state (docs/DESIGN.md §6.2, slice M2.2f3: the last
// run's room and read cursors), once its session is made; the session
// takes the cursors from it at each first recovery (Config.SavedReads,
// N96).
func uiServer(env uiEnv, sd string, store *auth.Store, addr string, insecure bool, rl *debuglog.Log, open func() (ui.State, string)) ui.Server {
	srv := ui.Server{Address: addr, Files: tilde(env.home, persist.ServerDir(sd, addr))}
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
	// (§5.2 step 1): the UI asks first, in its status bar, on every run,
	// and connects it with Accounts.Connect on a yes.
	if auth.IsInsecure(addr) && !insecure {
		srv.Ask = true
		return srv
	}
	// Rooms and their recovery are shown from M2.2c on; the session
	// recovers them already, newest page first.
	var sess atomic.Pointer[client.Session]
	var state atomic.Pointer[ui.State]
	srv.ReadLog = rl.Logger()
	srv.Session, err = env.newSession(client.Config{Address: addr, Credentials: auth.Stored(store, addr), Insecure: insecure,
		Agent: "apron-tui/" + version, Start: client.StartNewest, Rebuild: client.StartNewest, ReadLog: srv.ReadLog,
		PageCap: func(room string) int { return pageCap(sess.Load(), room) },
		SavedReads: func(user string) map[string]apronstore.LogID {
			if st := state.Load(); st != nil {
				return (*st).Reads(user)
			}
			return nil
		}})
	sess.Store(srv.Session)
	if err != nil {
		srv.Problem = err.Error()
	}
	if srv.Session != nil {
		srv.State, srv.Note = open()
		if st := srv.State; st != nil {
			state.Store(&st)
		}
	}
	return srv
}

// pageCap is the cap of a recovery of room that starts now (docs/DESIGN.md
// §6.4, decision 3; B5 of slice M2.4a1): 20 pages for the room in view,
// 5 for any other. Step 7's pages count against it too.
func pageCap(s *client.Session, room string) int {
	if s != nil && room != "" && s.Watched() == room {
		return 20
	}
	return 5
}

// displayFlags are the glyphs and color the UI draws with, and the sign-in
// screen's welcome too (docs/DESIGN.md §7.2): config.toml's ascii, when
// set, overrides the locale (§8.1); NO_COLOR, set and not empty, drops the
// color.
func displayFlags(getenv func(string) string, cfg config.Config) (ascii, noColor bool) {
	ascii = ui.ASCIILocale(getenv)
	if cfg.ASCII != nil {
		ascii = *cfg.ASCII
	}
	return ascii, getenv("NO_COLOR") != ""
}

// uiOptions are the UI's Options from config.toml's settings in cfg and
// the environment. A reload of config.toml (the Preferences' r and e,
// slice M2.2h2) makes them again from the file as read then.
func uiOptions(env uiEnv, dir string, cfg config.Config) ui.Options {
	ascii, noColor := displayFlags(env.getenv, cfg)
	opts := ui.Options{ASCII: ascii, NoColor: noColor,
		AwayAfter: cfg.AwayAfter, IdleAfter: cfg.IdleAfter, ReturnLF: cfg.ReturnKey == "lf",
		MouseOff: cfg.Mouse != nil && !*cfg.Mouse}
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
	// input_history_mib (slice M2.3e): unset is the UI's default, 0 off.
	if n := cfg.InputHistoryMiB; n != nil {
		opts.InputHistory = *n << 20
		if *n == 0 {
			opts.InputHistory = -1
		}
	}
	opts.Prefs = uiPrefs(env, dir, cfg)
	return opts
}

// uiPrefs is what the Preferences overlay shows of config.toml (slice
// M2.2h1): the file as read now, with the home directory as ~, and a
// recheck that reads it again when the overlay opens (the M2.2h1
// mockup's decision 5A); the reload of r and the editor of e (slice
// M2.2h2).
func uiPrefs(env uiEnv, dir string, cfg config.Config) *ui.Prefs {
	shown := tilde(env.home, dir)
	path := filepath.Join(shown, config.ConfigFile)
	// errText is err with the paths as shown; the file's own path once,
	// before it, goes.
	errText := func(err error) string {
		msg := strings.ReplaceAll(err.Error(), dir, shown)
		return strings.TrimPrefix(msg, path+": ")
	}
	editor, name := editorOf(env.getenv)
	link := ""
	if !cfg.Found {
		if t, ok := danglingLink(filepath.Join(dir, config.ConfigFile)); ok {
			// A local name, but drawn: through sanitize all the same.
			link = sanitize.Line(tilde(env.home, t)).String()
		}
	}
	return &ui.Prefs{Path: path, Found: cfg.Found, ReadAt: time.Now(), Link: link,
		Notify: cfg.Notify, NotifyAbout: cfg.NotifyAbout, ASCII: cfg.ASCII, Mouse: cfg.Mouse,
		AwayAfter: cfg.AwayAfter, IdleAfter: cfg.IdleAfter, ReturnKey: cfg.ReturnKey, Unknown: cfg.Unknown,
		InputHistoryMiB: cfg.InputHistoryMiB,
		Recheck: func() ui.PrefsChange {
			ch := config.Recheck(dir, cfg)
			pc := ui.PrefsChange{Changed: ch.Changed, At: ch.At, Settings: ch.Settings}
			if ch.Err != nil {
				pc.Err = errText(ch.Err)
			}
			return pc
		},
		// config.toml alone: servers.toml is read at the start only.
		Reload: func() ui.PrefsReload {
			n, err := config.LoadSettings(dir)
			if err != nil {
				return ui.PrefsReload{Err: errText(err)}
			}
			return ui.PrefsReload{Opts: uiOptions(env, dir, n), Same: n.Same(cfg)}
		},
		Edit: func() (*exec.Cmd, bool, error) {
			// Without a config.toml, the starter file first, every
			// setting commented out (slice M2.2h6); one that is there,
			// or a symlink to a missing one, is the editor's to open
			// as it is. The program never rewrites it (docs/DESIGN.md
			// §7.1).
			err := config.Create(dir, version)
			if err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, false, errors.New(errText(err))
			}
			return editorCmd(editor, filepath.Join(dir, config.ConfigFile)), err == nil, nil
		},
		Editor: name}
}

// editorOf is the editor to run, as git chooses it: $VISUAL, else $EDITOR,
// else vi; and its name, for the Preferences' footer.
func editorOf(getenv func(string) string) (cmd, name string) {
	cmd = "vi"
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if e := strings.TrimSpace(getenv(v)); e != "" {
			cmd = e
			break
		}
	}
	// The command's name, past a wrapper such as "env LANG=C nvim" (the
	// code review).
	// env's options are skipped too, and the argument of -u, -C and -S.
	words := strings.Fields(cmd)
	name = words[len(words)-1]
	inEnv := false
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case filepath.Base(w) == "env" && i < len(words)-1:
			inEnv = true
		case strings.Contains(w, "=") && !strings.HasPrefix(w, "-"):
		case inEnv && (w == "-u" || w == "-C" || w == "-S"):
			i++
		case inEnv && strings.HasPrefix(w, "-"):
		default:
			return cmd, filepath.Base(w) // the UI draws it through sanitize
		}
	}
	return cmd, filepath.Base(name)
}

// editorCmd runs editor on path through the shell, as git does, so that
// EDITOR="code -w" works; the path is the shell's $1, never part of its
// text.
func editorCmd(editor, path string) *exec.Cmd {
	return exec.Command("/bin/sh", "-c", editor+` "$1"`, "sh", path)
}

// tilde is dir with the home directory as ~, as the Preferences and
// config init show it.
func tilde(home func() (string, error), dir string) string {
	if home != nil {
		if h, err := home(); err == nil && filepath.Clean(h) != "/" && h != "" {
			h = filepath.Clean(h) // $HOME may end in a slash (the code review)
			if rest, ok := strings.CutPrefix(dir, h+string(filepath.Separator)); ok {
				return filepath.Join("~", rest)
			}
		}
	}
	return dir
}
