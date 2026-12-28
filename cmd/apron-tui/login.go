package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/signin"
)

const loginUsage = `usage: apron-tui login [flags] [<address>]

Sign in to a server with a passkey (or the server's own sign-in page), as a
guest, or with a token; store the account; and add the server to
servers.toml. When the server offers more than one of these and no flag
picks one, login asks.

For a passkey, login prints a link. Open it in a browser on any device and sign in there.
The browser then goes to an address on 127.0.0.1, which fails to load when
the browser is on another machine: that is expected. Copy that address from
the browser's address bar and paste it into login.

--register makes a new account with a passkey, or, with an account stored,
adds a passkey to that account.

<address> is a server address such as wss://chat.example/ws, or a host name
(wss://host/). Without it, the one server in servers.toml is used.

flags:
`

// loginEnv is what login needs from outside, so tests can replace it: the
// sign-in's, and what login itself does before it.
type loginEnv struct {
	signin.Env
	configDir func() (string, error)
	stateDir  func() (string, error)
	// insecureYes: the UI asked about a ws:// address in its status bar and
	// got a yes (N79); it is no flag, so the sign-in names none.
	insecureYes bool
}

func defaultLoginEnv(stderr io.Writer) loginEnv {
	env := loginEnv{
		Env: signin.Env{
			Getenv:      os.Getenv,
			Term:        signin.StdTerminal{F: os.Stdin},
			DialBare:    client.DialBare,
			Listen:      auth.Listen,
			OpenBrowser: startBrowser,
			GOOS:        runtime.GOOS,
			Wait:        signin.Wait,
		},
		configDir: config.Dir,
		stateDir:  config.StateDir,
	}
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		env.TTY = f
		env.Width = func() (int, error) { w, _, err := term.GetSize(int(f.Fd())); return w, err }
	}
	return env
}

func runLogin(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	return loginWith(ctx, defaultLoginEnv(stderr), args, o, e)
}

// loginFlags are the flags of login.
type loginFlags struct {
	signin.Flags
	insecure bool
	debug    bool
}

func loginWith(ctx context.Context, env loginEnv, args []string, o, e *out.Printer) int {
	return loginOutcome(ctx, env, args, o, e).Code
}

// loginOutcome is login: how it ended, and its exit status.
func loginOutcome(ctx context.Context, env loginEnv, args []string, o, e *out.Printer) signin.Outcome {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	var f loginFlags
	fs.IntVar(&f.CallbackPort, "callback-port", 0, "listen for the browser's redirect on this port of 127.0.0.1, such as for an SSH port forward (default: any free port)")
	fs.BoolVar(&f.NoBrowser, "no-browser", false, "do not start a browser, even when one is on this machine")
	fs.BoolVar(&f.Replace, "replace", false, "replace a stored account of another user without asking")
	fs.BoolVar(&f.insecure, "insecure", false, "for development: connect ws:// to another machine (no encryption) without asking; certificates are still checked")
	fs.BoolVar(&f.debug, "debug", false, "log every frame (redacted) to the server's debug.log under logs/ in the state directory; prints the path")
	fs.StringVar(&f.Name, "name", "", "the display name to ask for when a new account is made")
	fs.BoolVar(&f.Guest, "guest", false, "sign in as a new guest")
	tokenFlag := fs.String("token", "", "sign in with this token (visible to other processes; prefer --token-stdin)")
	tokenStdin := fs.Bool("token-stdin", false, "read the token to sign in with from stdin; on a terminal, it is asked for and not shown")
	fs.BoolVar(&f.Register, "register", false, "make a new account with a passkey, or add a passkey to the stored account")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), loginUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return signin.Outcome{}
		}
		return signin.Outcome{Code: 2}
	}
	if len(pos) > 1 {
		e.Printf("login: unexpected argument %s", sanitize.Line(argShown(pos[1])))
		return signin.Outcome{Code: 2}
	}
	if f.CallbackPort < 0 || f.CallbackPort > 65535 {
		e.Printf("login: --callback-port must be a port number, 1 to 65535")
		return signin.Outcome{Code: 2}
	}
	var code int
	if f.Name, code = checkName("login", f.Name, e); code != 0 {
		return signin.Outcome{Code: code}
	}
	// An empty --token, such as --token "$T" with T unset, is a mistake;
	// read as "no token", it would sign in as someone else (as in tail).
	tokenSet := false
	fs.Visit(func(fl *flag.Flag) { tokenSet = tokenSet || fl.Name == "token" })
	if tokenSet && *tokenFlag == "" {
		e.Printf("login: --token is empty")
		return signin.Outcome{Code: 2}
	}
	if f.Register && (f.Guest || tokenSet || *tokenStdin) {
		e.Printf("login: --register signs in with a passkey: not with --guest, --token, or --token-stdin")
		return signin.Outcome{Code: 2}
	}
	// docs/DESIGN.md §7.2: on a terminal, --token-stdin is the token
	// prompt, in raw mode without echo; otherwise stdin holds the token.
	promptToken := *tokenStdin && env.Term.IsTerminal()
	fromStdin := *tokenStdin && !promptToken
	var getenv func(string) string
	if !f.Register && !promptToken {
		getenv = env.Getenv // a flag beats $APRON_TOKEN
	}
	given, code := givenAccount(ctx, "login", getenv, env.Term, nil, f.Guest, *tokenFlag, fromStdin, e)
	if code != 0 {
		return signin.Outcome{Code: code}
	}
	if promptToken && (f.Guest || *tokenFlag != "") {
		e.Printf("login: use only one of --guest, --token, and --token-stdin")
		return signin.Outcome{Code: 2}
	}

	addrArg := ""
	if len(pos) == 1 {
		addrArg = pos[0]
	}
	srv, code, err := resolveServer(env.configDir, env.stateDir, addrArg, true)
	if err != nil {
		return failed(e, code, err)
	}
	dir, cfg, addr, sd, store := srv.configDir, srv.cfg, srv.addr, srv.stateDir, srv.store
	// An unsafe directory, a directory in the file's place, or a newer
	// file is refused before anything is sent. A file that does not read
	// otherwise is written over with --replace or a yes (docs/DESIGN.md
	// §7.6): refused here only where nobody could say so.
	stored, _, fileErr, dirErr := loadAccount(store, sd, addr)
	if dirErr != nil {
		return failed(e, 1, dirErr)
	}
	if fileErr != nil {
		stored = auth.Account{}
		switch {
		case errors.Is(fileErr, auth.ErrNewerFile):
			return failed(e, 1, fileErr)
		case f.Register:
			o := failed(e, 1, fileErr)
			e.Printf("login: apron-tui logout %s removes it.", cmdAddr(addr))
			noteQuery(e, addr)
			return o
		case !f.Replace && !env.Term.IsTerminal():
			o := failed(e, 1, fileErr)
			e.Printf("login: --replace writes over it, or apron-tui logout %s removes it.", cmdAddr(addr))
			noteQuery(e, addr)
			return o
		}
	}

	insecure, code := confirmInsecureYes(ctx, "login", addr, f.insecure, env.insecureYes, env.Term, env.TTY != nil, e)
	if code != 0 {
		return signin.Outcome{Code: code}
	}
	ccfg := client.Config{Address: addr, Insecure: insecure, Agent: "apron-tui/" + version}
	if f.debug {
		l, err := openDebug(sd, addr, "login", "every frame (redacted)", &ccfg, e)
		if err != nil {
			return failed(e, 1, err)
		}
		defer l.Close()
	}

	opts := signin.Options{Out: o, Err: e, Addr: addr, Config: ccfg, Flags: f.Flags,
		Store: store, Stored: stored, PromptToken: promptToken,
		AddServer: func(addr string) error { return addServer(dir, addr) }, Hold: interrupts.hold, Divert: interrupts.divert}
	opts.ASCII, opts.NoColor = displayFlags(env.Getenv, cfg)
	if given != nil && given.Scheme == "token" {
		opts.Given = given.Token
	}
	return signin.Run(ctx, env.Env, opts)
}

// failed prints err after "login: " and returns it as the outcome's
// reason, with code.
func failed(e *out.Printer, code int, err error) signin.Outcome {
	r := sanitize.Line(err.Error())
	e.Printf("login: %s", r)
	return signin.Outcome{Code: code, Reason: r}
}

// startBrowser opens url with the system's opener: no shell, the URL as one
// argument (docs/DESIGN.md §9.3, S-L4). Its output is discarded. It runs in
// a session of its own: xdg-open may run the browser itself, which would
// otherwise get the hangup when our terminal closes.
func startBrowser(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd, err := startDetached(name, url)
	if err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap the browser opener; its exit status is not needed
	return nil
}

// startDetached starts name with args: no shell, its input and output
// /dev/null, in a session of its own. The caller waits for it.
func startDetached(name string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}
