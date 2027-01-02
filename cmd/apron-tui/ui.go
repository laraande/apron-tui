package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/signin"
	"github.com/laraande/apron-tui/internal/ui"
)

// uiEnv is what runUI needs from outside, so tests can replace it.
type uiEnv struct {
	stdin     *os.File
	terminal  func(stdout io.Writer) bool // stdin and stdout are terminals
	configDir func() (string, error)
	stateDir  func() (string, error)
	getenv    func(string) string
	home      func() (string, error) // the home directory, shown as ~
	// cwd and hostname are what /upload's opener is told (uiFiles).
	cwd        func() (string, error)
	hostname   func() (string, error)
	newSession func(client.Config) (*client.Session, error)
	run        func(ctx context.Context, in *os.File, out io.Writer, servers []ui.Server, o ui.Options) error
	// goos and openBrowser are for Enter in the links view (signin.BrowserLocal,
	// startBrowser).
	goos        string
	openBrowser func(url string) error
}

// uiLoginEnv is login's environment for a sign-in from inside the UI:
// the UI's directories and variables, so that login stores the account
// where the UI then reads it (found by the code review).
func uiLoginEnv(env uiEnv) func(io.Writer) loginEnv {
	return func(w io.Writer) loginEnv {
		l := defaultLoginEnv(w)
		l.Getenv, l.configDir, l.stateDir = env.getenv, env.configDir, env.stateDir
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
	cwd:        os.Getwd,
	hostname:   os.Hostname,
	newSession: client.New,
	run:        ui.RunShell,

	goos:        runtime.GOOS,
	openBrowser: startBrowser,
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
	dir, cfg, err := loadConfig(env.configDir)
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	var servers []ui.Server
	opts := uiOptions(env, dir, cfg)
	opts.Files = uiFiles(env, dir)
	// Slice M4.2b4: a HEIC photo goes as a JPEG. The conversions end with
	// the program, and it waits for their folders, 1 s at most (B16).
	photos := sendfile.NewConverter(sendfile.ConvertEnv{GOOS: env.goos, Getenv: env.getenv})
	defer photos.Close()
	opts.Files.Convert = photos.Convert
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
					addrLabel(st.addr), sanitize.Line(err.Error()))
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
		seen, bad := map[string]bool{}, map[string]bool{}
		for _, s := range cfg.Servers {
			addr, err := addr.Normalize(s.Address)
			if err != nil || strings.TrimSpace(s.Address) == "" {
				// N79: an entry that is not a valid address is listed,
				// not connected, with why; the others open. It makes no
				// session, state, read log or file.
				shown, problem := badEntry(s.Address, err)
				if bad[shown] {
					continue
				}
				bad[shown] = true
				servers = append(servers, ui.Server{Address: shown, Problem: problem})
				continue
			}
			if seen[addr] {
				// Two spellings of one address: one session per account.
				continue
			}
			seen[addr] = true
			srv := uiServer(env, sd, store, addr, false, acc.readLog(sd, addr),
				func() (*uiState, string) { return acc.open(sd, addr) })
			servers = append(servers, srv)
		}
	}
	opts.Accounts = acc.accounts()
	// docs/DESIGN.md §9.3: $BROWSER in place of the local browser.
	opts.EnvBrowser = envBrowser(env.getenv("BROWSER"))
	if opts.EnvBrowser == nil && env.openBrowser != nil && signin.BrowserLocal(env.getenv, env.goos) {
		// Only where a browser is on this machine.
		opts.Browser = &env.openBrowser
	}
	// A signal after the one that ends the UI is dropped until the UI has
	// restored the terminal, as Bubble Tea's own handler did (it is off:
	// signals.go; found by the M2.3d2 code review). Then, while the
	// sessions stop, the next one kills a stalled shutdown again.
	release := interrupts.hold()
	opts.Restored = &release
	err = env.run(ctx, env.stdin, stdout, servers, opts)
	release()
	photos.Close() // the screen is restored
	if err != nil {
		e.Printf("apron-tui: %s", sanitize.Line(err.Error()))
		return 1
	}
	return 0
}

// noAddress is the row of an entry with no address (N79).
const noAddress = "(no address)"

// hiddenAddress is the row of an entry in which any part may be a user
// name, password or query: which part is its host is not known, or an @ is
// left outside its query (N79).
const hiddenAddress = "(address hidden)"

// badEntry is how an entry of servers.toml that addr.Normalize refused
// (err) shows in the UI: the entry without its query, any user name or
// password (shown as "…@") and what follows a # ("#…"), and its problem in
// check's words (check shows the entry the same way). An entry with no
// address shows as "(no address)", one in which any part may be a secret as
// "(address hidden)".
func badEntry(raw string, err error) (shown, problem string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return noAddress, "servers.toml: an entry has no address"
	}
	shown = entryShown(raw)
	if shown == "" {
		shown = noAddress
	}
	return shown, "servers.toml: " + shown + ": " + err.Error()
}

// entryShown is raw (trimmed) without its query, with "…@" in place of a
// user name or password and with "…" in place of what follows a # (a pasted
// sign-in or invite link has its token there), which may be secrets
// (docs/DESIGN.md §8.13), so that it never equals an address addr.Normalize
// returns (a valid entry of the same server is its own row, and /add-server
// never matches a bad one). "" when no host is left and hiddenAddress when
// the host is not known, or when the cut entry is itself an address
// addr.Normalize returns (the entry was refused for its query alone). An
// address without a scheme shows with the wss:// that addr.Normalize would
// add. It is cut without a URL parser, since the entry may not parse. It
// does not use addr.Label for the query: the entry may not parse, and a
// query before a fragment is cut while the # stays, which Label's rules
// (everything from the first ? of an address that does not parse) do not
// give.
//
// The user name and password end at the last @ of the authority. RFC 3986
// §3.2 ends the authority at the first / ? or #, but a password typed with a
// ? or # in it would then show, and an @ in a query with no path would end
// it at the query. So the authority is read both ways (up to the first / ?
// or #, and up to the first /), and the entry is shown only when both give
// the same host and that host is a host with at most a numeric port:
// otherwise any part of it may be a secret. A ? or # that ends the authority
// with an @ anywhere after it hides the entry too: it may be part of a
// password that also holds a /. After a path the @ is taken as the query's,
// so a user name or password with a / and then a ? in it, where what comes
// before the / reads as a host (https://ann:12/SE?CRET@h.example), shows up
// to the ? or #: it can't be told from an address with a path and a query.
//
// Then each ? goes, up to the next # or the end. An @ left after that, in
// the path or fragment, may end a user name or password that a / or # cut
// short, so the entry is hidden then too. Only then is the fragment cut: the
// # stays, it is the problem, with "…" for whatever follows the first one
// (N79).
func entryShown(raw string) string {
	raw = strings.TrimSpace(raw)
	if !addr.HasScheme(raw) {
		raw = "wss://" + raw
	}
	scheme, rest, _ := strings.Cut(raw, "://")
	bare := withoutUserinfo(rest, "/?#")
	cut := bare != rest
	rest = bare
	if rest != withoutUserinfo(rest, "/") || !plainHost(rest) {
		return hiddenAddress
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 && rest[i] != '/' && strings.Contains(rest[i:], "@") {
		return hiddenAddress
	}
	_, fragment, _ := strings.Cut(rest, "#") // as typed, its query too
	var b strings.Builder
	for {
		before, after, ok := strings.Cut(rest, "?")
		b.WriteString(before)
		if !ok {
			break
		}
		i := strings.Index(after, "#")
		if i < 0 {
			break
		}
		rest = after[i:]
	}
	if b.Len() == 0 {
		return ""
	}
	if strings.Contains(b.String(), "@") {
		return hiddenAddress
	}
	kept := b.String()
	if before, _, ok := strings.Cut(kept, "#"); ok && fragment != "" {
		kept = before + "#…"
	}
	if cut {
		return scheme + "://…@" + kept
	}
	shown := scheme + "://" + kept
	// An entry refused for its query alone (a control character in it)
	// is a valid address once the query is cut. Normalize is idempotent,
	// so its outputs are its fixed points: a shown form it returns
	// unchanged would be a valid entry's row.
	if n, err := addr.Normalize(shown); err == nil && n == shown {
		return hiddenAddress
	}
	return shown
}

// withoutUserinfo is rest (an address after its ://) without the part
// up to the last @ of its authority, which ends at the first of ends.
func withoutUserinfo(rest, ends string) string {
	authority := rest
	if i := strings.IndexAny(rest, ends); i >= 0 {
		authority = rest[:i]
	}
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		return rest[i+1:]
	}
	return rest
}

// plainHost reports whether the authority of rest (an address after its
// :// and user name and password) holds no : but that of a numeric port,
// as a host does (an IPv6 host in brackets may hold more).
func plainHost(rest string) bool {
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if strings.HasPrefix(host, "[") {
		_, host, _ = strings.Cut(host, "]")
	}
	_, port, ok := strings.Cut(host, ":")
	return !ok || strings.Trim(port, "0123456789") == ""
}

// uiServer is the UI's entry for one server. A server that cannot connect
// is listed with why, and the UI opens for the others (N79). insecure: the
// user said yes to a ws:// address of another machine.
//
// rl is the server's read-state log (reads.log), nil for none. sd is the
// state directory: the server panel shows the server's directory in it,
// with ~ for the home directory, in every case (slice M2.4e3, B5).
//
// open gives its saved state (docs/DESIGN.md §6.2: the last run's room,
// and the read cursors and checkpoints), once its session is made; the
// shell saves the room in it (ui.State) and the session the rest
// (Config.Saved, D-M1).
func uiServer(env uiEnv, sd string, store *auth.Store, address string, insecure bool, rl *debuglog.Log, open func() (*uiState, string)) ui.Server {
	srv := ui.Server{Address: address, Files: tilde(env.home, persist.ServerDir(sd, address))}
	// docs/DESIGN.md §7.7: a newer account file is refused before
	// connecting; for that server only.
	_, ok, err := store.Load(address)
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
	if addr.IsInsecure(address) && !insecure {
		srv.Ask = true
		return srv
	}
	// Rooms and their recovery are shown from M2.2c on; the session
	// recovers them already, newest page first.
	var sess atomic.Pointer[client.Session]
	saved := &laterSaved{}
	srv.ReadLog = rl.Logger()
	srv.Session, err = env.newSession(client.Config{Address: address, Credentials: auth.Stored(store, address), Insecure: insecure,
		Agent: "apron-tui/" + version, Start: client.StartNewest, Rebuild: client.StartNewest, ReadLog: srv.ReadLog,
		PageCap: func(room string) int { return pageCap(sess.Load(), room) }, Saved: saved})
	sess.Store(srv.Session)
	if err != nil {
		srv.Problem = err.Error()
	}
	if srv.Session != nil {
		var st *uiState
		st, srv.Note = open()
		if st != nil {
			srv.State = st
			saved.st.Store(st)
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

// uiFiles is what /upload opens a file with (docs/DESIGN.md §8.7; slice
// M4.2a4): the start and home directories, the host's name, and apron-tui's
// config directory dir and state directory, whose files are never sent. A
// directory not known leaves "", which refuses what depends on it.
func uiFiles(env uiEnv, dir string) *ui.Files {
	known := func(f func() (string, error)) string {
		if f == nil {
			return ""
		}
		s, err := f()
		if err != nil {
			return ""
		}
		return s
	}
	e := sendfile.Env{Start: known(env.cwd), Home: known(env.home), Host: known(env.hostname),
		Own: []string{dir, known(env.stateDir)}}
	return &ui.Files{
		Open:   func(path string) (*sendfile.File, error) { return sendfile.Open(path, e) },
		List:   func(folder string) (sendfile.Listing, error) { return sendfile.List(folder, e) },
		Folder: func(folder string) string { return sendfile.FolderName(folder, e) },
		Home:   e.Home != "",
	}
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
	opts := ui.Options{ASCII: ascii, NoColor: noColor, Version: versionText(),
		AwayAfter: cfg.AwayAfter, IdleAfter: cfg.IdleAfter, ReturnLF: cfg.ReturnKey == "lf",
		MouseOff: cfg.Mouse != nil && !*cfg.Mouse,
		LinksOff: cfg.TerminalLinks != nil && !*cfg.TerminalLinks, UpEditsLast: cfg.UpEditsLast != nil && *cfg.UpEditsLast,
		AutoDownload: cfg.AutoPictures == "download" || cfg.AutoPictures == "show", // slice M4.3a
		AutoShow:     cfg.AutoPictures == "show"}                                   // slice M4.3b
	// docs/DESIGN.md §8.11: the record in the terminal unless notify
	// leaves it out, the bell and the banner when notify names them.
	opts.Banner = bannerOptions(env.getenv, cfg.Notify)
	opts.Status = cfg.Notify == nil || slices.Contains(cfg.Notify, "status")
	opts.Bell = slices.Contains(cfg.Notify, "bell")
	for _, s := range cfg.NotifyAbout {
		opts.NotifyAbout |= map[string]client.NotifyWhy{"mentions": client.WhyMention,
			"replies": client.WhyReply, "private": client.WhyPrivate, "joined": client.WhyJoined}[s]
	}
	opts.TitleUnread = cfg.TitleUnread != nil && *cfg.TitleUnread // slice M3.11a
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

// bannerOptions is what notify's words and the environment say of the
// banner (slice M4.5a): "desktop" takes the terminal's sequence, "osc777"
// and "osc9" force one, the first of them before the other.
func bannerOptions(getenv func(string) string, outputs []string) ui.BannerOptions {
	b := ui.BannerOptions{Desktop: slices.Contains(outputs, "desktop"),
		Env: notify.EnvProtocol(getenv), NoAsk: !notify.MayAsk(getenv),
		Tmux: notify.InTmux(getenv)}
	switch {
	case slices.Contains(outputs, "osc777"):
		b.Forced = notify.OSC777
	case slices.Contains(outputs, "osc9"):
		b.Forced = notify.OSC9
	}
	return b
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
		Notify: cfg.Notify, NotifyAbout: cfg.NotifyAbout, ASCII: cfg.ASCII, Mouse: cfg.Mouse, UpEditsLast: cfg.UpEditsLast,
		TerminalLinks: cfg.TerminalLinks, AutoPictures: cfg.AutoPictures,
		TitleUnread: cfg.TitleUnread,
		AwayAfter:   cfg.AwayAfter, IdleAfter: cfg.IdleAfter, ReturnKey: cfg.ReturnKey, Unknown: cfg.Unknown,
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
		IgnoreInterrupt: interrupts.ignore,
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
			// One that is there must be a file an editor can open: a
			// named pipe would block it, with the UI suspended.
			if err != nil {
				if cerr := config.CheckRegular(filepath.Join(dir, config.ConfigFile)); cerr != nil {
					return nil, false, errors.New(errText(cerr))
				}
			}
			return editorCmd(editor, filepath.Join(dir, config.ConfigFile)), err == nil, nil
		},
		Draft:  func(path string) *exec.Cmd { return editorCmd(editor, path) },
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
		if h, err := home(); err == nil {
			return sendfile.Tilde(h, dir)
		}
	}
	return dir
}
