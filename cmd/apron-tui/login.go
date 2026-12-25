package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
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

// loginWait is how long login waits for the redirect: codes expire within
// minutes (§4.12.3; docs/DESIGN.md §7.3 step 7).
const loginWait = 10 * time.Minute

// terminal is the input side of the terminal that login reads the paste
// from: stdin, or a fake in tests.
type terminal interface {
	io.Reader
	// IsTerminal reports whether this is a terminal; MakeRaw is not called
	// otherwise.
	IsTerminal() bool
	// MakeRaw puts the terminal in raw mode and returns how to restore it.
	MakeRaw() (restore func(), err error)
}

// stdTerminal is stdin.
type stdTerminal struct{ f *os.File }

func (t stdTerminal) Read(p []byte) (int, error) { return t.f.Read(p) }
func (t stdTerminal) IsTerminal() bool           { return term.IsTerminal(int(t.f.Fd())) }
func (t stdTerminal) MakeRaw() (func(), error) {
	st, err := term.MakeRaw(int(t.f.Fd()))
	if err != nil {
		return nil, err
	}
	return func() { _ = term.Restore(int(t.f.Fd()), st) }, nil // restoring on exit: nothing to do if it fails
}

// loginEnv is what login needs from outside, so tests can replace it: the
// sign-in's, and what login itself does before it.
type loginEnv struct {
	signInEnv
	configDir func() (string, error)
	stateDir  func() (string, error)
	// insecureYes: the UI asked about a ws:// address in its status bar and
	// got a yes (N79); it is no flag, so the sign-in names none.
	insecureYes bool
}

// signInEnv is what a sign-in needs from outside, so tests can replace it.
type signInEnv struct {
	getenv   func(string) string
	term     terminal
	tty      io.Writer // the terminal, for the OSC 52 copy; nil: not a terminal
	dialBare func(context.Context, client.Config) (*client.Bare, error)
	listen   func(port int) (*auth.Listener, error)
	// openBrowser starts a browser on url; nil: never.
	openBrowser func(url string) error
	goos        string
	wait        time.Duration // for the redirect
	// silent reports a connection that heard nothing for too long
	// (docs/DESIGN.md §7.3 step 9); nil: (*client.Bare).Silent.
	silent func(*client.Bare) bool
	// afterFinish is a test hook: called when a page sign-in's finish has
	// been answered, while its guard still reads the keys; nil: none.
	afterFinish func()
	// afterStoredSave is a test hook: called when signInStored has tried
	// to save the stored sign-in's result and noted a lost token; nil:
	// none.
	afterStoredSave func()
	// afterLock is a test hook: called when the token lock has been taken
	// while the reader of its wait still runs; nil: none.
	afterLock func()
	// afterLockWait is a test hook: called when a lock wait's reader has
	// ended, with the keys it left; nil: none.
	afterLockWait func(keys <-chan []byte)
	// keyRead is a test hook: called when a guard or a lock wait's reader
	// has read a key, before it acts on it; nil: none.
	keyRead func()
	// lockWaiting is a test hook: called once the reader of a lock wait
	// runs, before the lock is awaited; nil: none.
	lockWaiting func()
	// sessionGuest: the sign-in runs from inside the UI, whose session
	// signs in after it. A guest that cannot get a token is then left
	// to the session to make (B12, N118).
	sessionGuest bool
	// width is the width in columns of the terminal login writes to
	// (stderr; the UI's terminal when the UI runs it); nil, or an error:
	// unknown (the welcome is then 80 columns).
	width func() (int, error)
}

func defaultLoginEnv(stderr io.Writer) loginEnv {
	env := loginEnv{
		signInEnv: signInEnv{
			getenv:      os.Getenv,
			term:        stdTerminal{os.Stdin},
			dialBare:    client.DialBare,
			listen:      auth.Listen,
			openBrowser: startBrowser,
			goos:        runtime.GOOS,
			wait:        loginWait,
		},
		configDir: config.Dir,
		stateDir:  config.StateDir,
	}
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		env.tty = f
		env.width = func() (int, error) { w, _, err := term.GetSize(int(f.Fd())); return w, err }
	}
	return env
}

func runLogin(ctx context.Context, args []string, o, e *out.Printer, stderr io.Writer) int {
	return loginWith(ctx, defaultLoginEnv(stderr), args, o, e)
}

// loginFlags are the flags of login.
type loginFlags struct {
	signInFlags
	insecure bool
	debug    bool
}

// signInFlags are the flags of login that the sign-in itself reads.
type signInFlags struct {
	callbackPort int
	noBrowser    bool
	replace      bool
	name         string
	guest        bool
	register     bool
}

// signInOptions is one sign-in: the server, what is stored for it, and
// what the command line and the config say.
type signInOptions struct {
	o, e        *out.Printer
	addr        string
	cfg         client.Config
	flags       signInFlags
	store       *auth.Store
	stored      auth.Account // the stored account, if any
	given       string       // a token from --token, --token-stdin, or $APRON_TOKEN
	promptToken bool         // --token-stdin on a terminal: the token prompt
	// The welcome's glyphs and color, as the UI's (displayFlags).
	ascii, noColor bool
	// addServer adds the server to servers.toml unless it is listed.
	addServer func(addr string) error
	// hold keeps a signal after the first from killing the process until
	// release is called (interruptRouter.hold): a token that is the only
	// way back is stored whole.
	hold func() (release func())
}

func loginWith(ctx context.Context, env loginEnv, args []string, o, e *out.Printer) int {
	return loginOutcome(ctx, env, args, o, e).code
}

// loginOutcome is login: how it ended, and its exit status.
func loginOutcome(ctx context.Context, env loginEnv, args []string, o, e *out.Printer) signInOutcome {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	var f loginFlags
	fs.IntVar(&f.callbackPort, "callback-port", 0, "listen for the browser's redirect on this port of 127.0.0.1, such as for an SSH port forward (default: any free port)")
	fs.BoolVar(&f.noBrowser, "no-browser", false, "do not start a browser, even when one is on this machine")
	fs.BoolVar(&f.replace, "replace", false, "replace a stored account of another user without asking")
	fs.BoolVar(&f.insecure, "insecure", false, "for development: connect ws:// to another machine (no encryption) without asking; certificates are still checked")
	fs.BoolVar(&f.debug, "debug", false, "log every frame (redacted) to the server's debug.log under logs/ in the state directory; prints the path")
	fs.StringVar(&f.name, "name", "", "the display name to ask for when a new account is made")
	fs.BoolVar(&f.guest, "guest", false, "sign in as a new guest")
	tokenFlag := fs.String("token", "", "sign in with this token (visible to other processes; prefer --token-stdin)")
	tokenStdin := fs.Bool("token-stdin", false, "read the token to sign in with from stdin; on a terminal, it is asked for and not shown")
	fs.BoolVar(&f.register, "register", false, "make a new account with a passkey, or add a passkey to the stored account")
	fs.Usage = func() {
		_, _ = io.WriteString(fs.Output(), loginUsage) // usage text: nothing to do if it fails
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return signInOutcome{}
		}
		return signInOutcome{code: 2}
	}
	if len(pos) > 1 {
		e.Printf("login: unexpected argument %s", sanitize.Line(pos[1]))
		return signInOutcome{code: 2}
	}
	if f.callbackPort < 0 || f.callbackPort > 65535 {
		e.Printf("login: --callback-port must be a port number, 1 to 65535")
		return signInOutcome{code: 2}
	}
	var code int
	if f.name, code = checkName("login", f.name, e); code != 0 {
		return signInOutcome{code: code}
	}
	// An empty --token, such as --token "$T" with T unset, is a mistake;
	// read as "no token", it would sign in as someone else (as in tail).
	tokenSet := false
	fs.Visit(func(fl *flag.Flag) { tokenSet = tokenSet || fl.Name == "token" })
	if tokenSet && *tokenFlag == "" {
		e.Printf("login: --token is empty")
		return signInOutcome{code: 2}
	}
	if f.register && (f.guest || tokenSet || *tokenStdin) {
		e.Printf("login: --register signs in with a passkey: not with --guest, --token, or --token-stdin")
		return signInOutcome{code: 2}
	}
	// docs/DESIGN.md §7.2: on a terminal, --token-stdin is the token
	// prompt, in raw mode without echo; otherwise stdin holds the token.
	promptToken := *tokenStdin && env.term.IsTerminal()
	fromStdin := *tokenStdin && !promptToken
	var getenv func(string) string
	if !f.register && !promptToken {
		getenv = env.getenv // a flag beats $APRON_TOKEN
	}
	given, code := givenAccount(ctx, "login", getenv, env.term, nil, f.guest, *tokenFlag, fromStdin, e)
	if code != 0 {
		return signInOutcome{code: code}
	}
	if promptToken && (f.guest || *tokenFlag != "") {
		e.Printf("login: use only one of --guest, --token, and --token-stdin")
		return signInOutcome{code: 2}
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
		case f.register:
			o := failed(e, 1, fileErr)
			e.Printf("login: apron-tui logout %s removes it.", cmdAddr(addr))
			noteQuery(e, addr)
			return o
		case !f.replace && !env.term.IsTerminal():
			o := failed(e, 1, fileErr)
			e.Printf("login: --replace writes over it, or apron-tui logout %s removes it.", cmdAddr(addr))
			noteQuery(e, addr)
			return o
		}
	}

	insecure, code := confirmInsecureYes(ctx, "login", addr, f.insecure, env.insecureYes, env.term, env.tty != nil, e)
	if code != 0 {
		return signInOutcome{code: code}
	}
	ccfg := client.Config{Address: addr, Insecure: insecure, Agent: "apron-tui/" + version}
	if f.debug {
		l, err := openDebug(sd, addr, "login", "every frame (redacted)", &ccfg, e)
		if err != nil {
			return failed(e, 1, err)
		}
		defer l.Close()
	}

	opts := signInOptions{o: o, e: e, addr: addr, cfg: ccfg, flags: f.signInFlags,
		store: store, stored: stored, promptToken: promptToken,
		addServer: func(addr string) error { return addServer(dir, addr) }, hold: interrupts.hold}
	opts.ascii, opts.noColor = displayFlags(env.getenv, cfg)
	if given != nil && given.Scheme == "token" {
		opts.given = given.Token
	}
	return runSignIn(ctx, env.signInEnv, opts)
}

// signInOutcome is how a sign-in ended. login prints it as it goes and
// exits with code; the UI (slice M2.3d2) shows it when it resumes. Usage,
// --help and the insecure question set code alone; login's files set code
// and reason; signIn sets them all.
type signInOutcome struct {
	code      int           // login's exit status
	cancelled bool          // Ctrl+C, Ctrl+D, or Esc (docs/DESIGN.md §7.1)
	user      proto.User    // who signed in, when signIn's code is 0; server text
	reason    sanitize.Safe // why not, when code is not 0 and not cancelled
	// notes are what login printed beside the outcome that the user must
	// not miss, in order: a guest's lack of a way back, the token that is
	// the only way back (§3.2.1, N55), a token not stored, a servers.toml
	// not updated. The UI shows them when it resumes (M2.3d2).
	notes []sanitize.Safe
	// guest: user is a guest without a token, stored as such (N118).
	guest bool
}

// failed prints err after "login: " and returns it as the outcome's
// reason, with code.
func failed(e *out.Printer, code int, err error) signInOutcome {
	r := sanitize.Line(err.Error())
	e.Printf("login: %s", r)
	return signInOutcome{code: code, reason: r}
}

// runSignIn signs in and stores the account (docs/DESIGN.md §7.3, §7.6):
// login's work once its flags are read and the insecure question is
// answered, and the sign-in the UI runs. The terminal's reader ends before
// it returns.
func runSignIn(ctx context.Context, env signInEnv, opts signInOptions) signInOutcome {
	s := &pageSignIn{env: env, o: opts.o, e: opts.e, addr: opts.addr, cfg: opts.cfg, flags: opts.flags,
		ascii: opts.ascii, noColor: opts.noColor, store: opts.store, stored: opts.stored,
		given: opts.given, promptToken: opts.promptToken, addServer: opts.addServer, hold: opts.hold}
	return s.signIn(ctx)
}

func (s *pageSignIn) signIn(ctx context.Context) signInOutcome {
	stop, err := s.start()
	if err != nil {
		return s.fail("%s", sanitize.Line(err.Error()))
	}
	s.stopKeys = stop
	defer stop()
	if s.guestUnstorable() && !s.addsPasskey() {
		if s.flags.guest {
			// A guest is always another user, and nothing could store
			// it: refuse before one is made.
			return s.fail("the stored account of this server is @%s's. Without a terminal a new guest cannot replace it; --replace replaces it.", sanitize.Ident(s.stored.UserID))
		}
		// S-M5: nobody can be asked later, so say it before the code is
		// used, not after.
		s.e.Printf("login: the stored account of this server is @%s's. Without a terminal, a sign-in as another user is stored only with --replace.", sanitize.Ident(s.stored.UserID))
	}
	res, err := s.run(ctx)
	if err != nil {
		if s.tokenLost {
			// The terminal is given back first: the run's last lines end
			// as any other output's do.
			stop()
		}
		var o signInOutcome
		if errors.Is(err, errCancelled) || ctx.Err() != nil {
			o = s.cancelled()
		} else {
			o = s.fail("%s", sanitize.Line(err.Error()))
		}
		if s.tokenLost {
			// docs/briefs/fix-register-unsaved-token.md, F1 and F4.
			s.e.Printf("The server issued a new token, which could not be saved; the stored one may no longer work. If it is refused, sign in again with apron-tui login %s; if the token was the only way back into the account, the account cannot be signed in to again.", cmdAddr(s.addr))
			noteQuery(s.e, s.addr) // the command is not in the outcome
		}
		return o
	}
	o := finishLogin(ctx, s, res)
	o.notes = s.notes
	return o
}

// fail prints why the sign-in failed, after "login: ", and returns it.
func (s *pageSignIn) fail(format string, args ...sanitize.Safe) signInOutcome {
	s.e.Printf("login: "+format, args...)
	a := make([]any, len(args))
	for i, x := range args {
		a[i] = x.String()
	}
	return signInOutcome{code: 1, reason: sanitize.Line(fmt.Sprintf(format, a...))}
}

// noteQuery says after a command to copy that its address lost its query
// (noteQuery's once rule). The command must be in the outcome (a note or
// the reason): the UI's sign-in then carries the note with it. After a
// line printed in the pane alone, call noteQuery(s.e, s.addr) instead,
// or the UI would show the note without its command.
func (s *pageSignIn) noteQuery() {
	if noteQuery(s.e, s.addr) {
		s.notes = append(s.notes, sanitize.Line(hiddenQueryNote))
	}
}

// note prints one of the notices the outcome carries (signInOutcome.notes).
func (s *pageSignIn) note(format string, args ...sanitize.Safe) {
	s.e.Printf(format, args...)
	a := make([]any, len(args))
	for i, x := range args {
		a[i] = x.String()
	}
	s.notes = append(s.notes, sanitize.Line(fmt.Sprintf(format, a...)))
}

// cancelled prints that the sign-in was cancelled, and returns it.
func (s *pageSignIn) cancelled() signInOutcome {
	s.e.Printf("sign-in cancelled")
	return signInOutcome{code: 1, cancelled: true}
}

// finishLogin stores the account (docs/DESIGN.md §7.3 step 10, §7.6) and
// adds the server to servers.toml (§7.1).
func finishLogin(ctx context.Context, s *pageSignIn, res signInResult) signInOutcome {
	store, e := s.store, s.e
	you := res.you
	if res.later {
		e.Printf("The guest is made when apron-tui connects.")
	} else {
		e.Printf("Signed in as %s (@%s).", sanitize.Name(nameOf(you), you.UserID), sanitize.Ident(you.UserID))
	}
	if res.added {
		return finishAdd(ctx, s, res)
	}
	acct, why := accountFor(res)
	lost := acct.Token != "" && (res.m == methodGuest || (res.m == methodToken && res.token != ""))
	if why != "" {
		// N53: nothing can sign back in: nothing is stored and the server
		// is not added.
		return s.fail("%s", sanitize.Line(why))
	}
	// S-M5: another user's account is replaced when the user says so, or
	// with --replace; without a terminal nobody is asked.
	var ask func(string, error, string) bool
	var asking atomic.Bool // the replace question is open
	// F5: the key reader stops after the first question (B6), so a second
	// one, after another login run changed the account again, could not be
	// answered: it is not asked, and the save ends as when nobody can be
	// asked (below).
	var answered bool
	var unasked *skippedQuestion
	keysRead := s.raw // the key reader still runs (a question may follow)
	switch {
	case s.flags.replace:
		ask = func(string, error, string) bool { return true }
	case s.raw:
		ask = func(stored string, readErr error, newUser string) bool {
			if answered || !keysRead {
				// The reader has stopped (a question was answered, or none
				// was expected): nobody could answer this one.
				unasked = &skippedQuestion{stored, readErr}
				return false
			}
			answered = true
			asking.Store(true)
			yes := s.askReplace(ctx, stored, readErr, newUser)
			if ctx.Err() == nil {
				// A Ctrl+C that ended the question leaves asking set, so
				// the saving line, which may run after this, stays quiet
				// (found by the d2 fix PR's re-check).
				asking.Store(false)
			}
			// B6: the last question has ended (found by the M2.3d2
			// code review).
			keysRead = false
			s.stopKeys()
			return yes
		}
	}
	if s.flags.replace || ask == nil || !s.mayAskReplace(acct.UserID) {
		// No question is left: the reader stops now, so a key typed while
		// the account is stored is left for the UI (M2.3d1's review). An
		// account that turns into another user's meanwhile (a login run
		// at the same time) is not asked about with no keys to read: it
		// ends with the no-terminal lines (F5).
		keysRead = false
		s.stopKeys()
	}
	// B7 (slice M2.3d2): a guest's token, or a new one a token sign-in's
	// result carries (an invite redeemed; S2, decided 2026-12-09), may be
	// the only way back into the account (N55), so a Ctrl+C or SIGINT
	// while it is stored does not drop it: a line says so, the store
	// finishes (the lock's wait is at most auth.LockWait), and the account
	// is kept. The question before replacing another user's account still
	// reads ctx. Other sign-ins cancel as before: nothing is lost. A
	// stored token the server rotates is saved under the lock of the auth
	// itself (directAuth), so it never waits here.
	saveCtx, stopSaying, release := ctx, func() bool { return true }, func() {}
	said := make(chan struct{}) // closed when the saving line is done
	keep := lost
	s.keepToken = keep
	var sayOnce sync.Once
	saving := func() {
		sayOnce.Do(func() {
			if res.m == methodGuest {
				e.Printf("The guest's token is being saved: it is the only way back into this account. Wait...")
				return
			}
			e.Printf("The new token is being saved: it is the only way back into this account. Wait...")
		})
	}
	if keep {
		// A second Ctrl+C, a SIGINT once the reader has stopped, must
		// not kill the process before the store ends either (found by
		// the M2.3d2 code review). In the UI's sign-in it cancels
		// again, as it is diverted.
		release = s.hold()
		saveCtx = context.WithoutCancel(ctx)
		stopSaying = context.AfterFunc(ctx, func() {
			defer close(said)
			if asking.Load() {
				// The question ends as a no: nothing is stored, and the
				// sign-in is cancelled (below).
				return
			}
			saving()
		})
	}
	// F6: see lockWithKeys.
	var lockKey atomic.Bool // a cancel key ended the wait
	lock := s.lockWithKeys(store, func() bool { return keysRead }, s.cancelsBeforeQuestion, keep, saving, &lockKey)
	err := saveAccountWith(saveCtx, lock, acct, ask)
	if !stopSaying() {
		// The line has started: it ends before anything after it is
		// written, and before the UI has the terminal back (found by the
		// d2 fix PR's code review).
		<-said
	}
	release()
	s.stopKeys()
	var oe *auth.OtherUserError
	var ue *unreadableError
	if unasked != nil && errors.Is(err, errNotReplaced) && ctx.Err() == nil {
		// F5: the question that was not asked ends as when nobody can be
		// asked.
		if unasked.readErr != nil {
			err = &unreadableError{unasked.readErr}
		} else {
			err = &auth.OtherUserError{Stored: unasked.stored}
		}
	}
	switch {
	case err != nil && ctx.Err() != nil && !keep:
		// A signal during the question or the wait for the lock.
		return s.cancelled()
	case err != nil && lockKey.Load() && !keep:
		// F6: a cancel key during the wait for the lock.
		return s.cancelled()
	case errors.As(err, &oe):
		o := s.fail("not stored: the stored account of this server is @%s's. --replace replaces it.", sanitize.Ident(oe.Stored))
		s.warnLost(lost, you.UserID)
		return o
	case errors.As(err, &ue):
		// The file broke after the check before connecting (the rule of
		// the older F6 of the unreadable-file brief), and nobody could be
		// asked.
		o := s.fail("not stored: %s", sanitize.Line(ue.err.Error()))
		e.Printf("login: --replace writes over it, or apron-tui logout %s removes it.", cmdAddr(s.addr))
		noteQuery(e, s.addr) // the command is not in the outcome
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && ctx.Err() != nil:
		// A signal during the question: cancelled, with nothing stored
		// (found by the d2 fix PR's code review).
		o := s.cancelled()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && s.replaceCancel:
		// Ctrl+C, Ctrl+D or Esc at the question: cancelled, as after a
		// signal there.
		o := s.cancelled()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced) && s.keptFile:
		o := s.fail("not stored: the account file was kept. apron-tui logout %s removes it.", cmdAddr(s.addr))
		s.noteQuery()
		s.warnLost(lost, you.UserID)
		return o
	case errors.Is(err, errNotReplaced):
		o := s.fail("not stored: the stored account of @%s was kept", sanitize.Ident(s.kept))
		s.warnLost(lost, you.UserID)
		return o
	case err != nil:
		o := s.fail("the account could not be stored: %s", sanitize.Line(err.Error()))
		// N55: the line before may have said it was being saved (found
		// by the d2 fix PR's spec review).
		s.warnLost(lost, you.UserID)
		return o
	}
	if acct.Scheme == "guest" {
		// P-M5, D1: a guest without a token has no way back.
		s.note("Stored as a guest for %s. A guest has no way back into this account: each later run signs in as a new guest.", addrLabel(s.addr))
	} else {
		e.Printf("Stored the account for %s.", addrLabel(s.addr))
	}
	switch onlyWayBack(res, s.stored) {
	case wayBackSure:
		// §3.2.1 SHOULD: the token is the only credential of the account.
		s.note("This token is the only way back into this account. Add a passkey with: apron-tui login --register %s", cmdAddr(s.addr))
		s.noteQuery()
	case wayBackMaybe:
		// N55: a token result may be a rotation of a device token.
		s.note("If this token is the only way back into this account, add a passkey with: apron-tui login --register %s", cmdAddr(s.addr))
		s.noteQuery()
	}
	if err := s.addServer(s.addr); err != nil {
		s.note("login: warning: could not add the server to servers.toml: %s", sanitize.Line(err.Error()))
	}
	e.Printf("Next: apron-tui tail %s", cmdAddr(s.addr))
	noteQuery(e, s.addr) // the command is not in the outcome
	return signInOutcome{user: you, guest: acct.Scheme == "guest"}
}

// lockWithKeys returns the way the token lock of s.addr is taken while the
// reader of s.keys still runs (readKeys; a replace question may follow, or
// none does and a cancel key still must act): raw mode has turned off the
// terminal's own Ctrl+C, so a reader of the keys runs for the wait only,
// never while a question reads them. A key for which cancels says yes
// (a replace sign-in drops a repeat key after a kept sign-in:
// cancelsBeforeQuestion; --register's waits, which no question follows,
// read every cancel key: isCancelKey) sets *pressed and either ends the
// wait at once by cancelling the wait's own context, never the sign-in's,
// or, with keep (the new token is already out there and must be saved:
// N55, N59), calls saying, and the wait goes on; a question that follows
// is still asked.
func (s *pageSignIn) lockWithKeys(store *auth.Store, readKeys func() bool, cancels func([]byte) bool, keep bool, saying func(), pressed *atomic.Bool) func(context.Context) (*auth.Held, error) {
	return func(ctx context.Context) (*auth.Held, error) {
		if !readKeys() {
			return store.Lock(ctx, s.addr)
		}
		lctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				case b, ok := <-s.keys:
					if !ok {
						return
					}
					if s.env.keyRead != nil {
						s.env.keyRead()
					}
					if !cancels(b) {
						continue // typed ahead of any question: dropped
					}
					pressed.Store(true)
					if keep {
						saying()
						continue
					}
					cancel()
					return
				}
			}
		}()
		if s.env.lockWaiting != nil {
			s.env.lockWaiting()
		}
		h, err := store.Lock(lctx, s.addr)
		if err == nil && s.env.afterLock != nil {
			s.env.afterLock()
		}
		close(stop)
		<-done
		if s.env.afterLockWait != nil {
			s.env.afterLockWait(s.keys)
		}
		if err == nil && !keep && pressed.Load() {
			// The key came as the lock was taken: it still cancels.
			h.Unlock()
			return nil, context.Canceled
		}
		return h, err
	}
}

// holdSaving keeps a save that must finish (N55, N59: a token that is the
// only way back) through a signal, as finishLogin's B7 hold does: it
// returns the context to wait on, which a signal does not cancel, and done,
// which ends the hold. A signal says it with saying (the line ends before
// done returns), and a second one does not kill the process meanwhile.
func holdSaving(ctx context.Context, hold func() (release func()), saying func()) (saveCtx context.Context, done func()) {
	release := hold()
	said := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(said)
		saying()
	})
	return context.WithoutCancel(ctx), func() {
		if !stop() {
			<-said
		}
		release()
	}
}

// finishAdd ends a run that added a passkey to the stored account
// (docs/DESIGN.md §7.2). The account stays; a token the finish returned
// replaces the stored one.
func finishAdd(ctx context.Context, s *pageSignIn, res signInResult) signInOutcome {
	store, e := s.store, s.e
	if res.you.UserID != s.adding {
		// The finish signed in someone else: nothing is changed.
		// N57.
		return s.fail("the server signed in @%s, not @%s; the stored account was not changed, but a passkey may have been made for @%s", sanitize.Ident(res.you.UserID), sanitize.Ident(s.adding), sanitize.Ident(res.you.UserID))
	}
	// N59: the account has a passkey now; a token the finish (or the
	// passkey sign-in before it) returned replaces the stored one.
	// F9, N59: a cancel key while the lock is awaited cannot cancel: the
	// server added the passkey already (and a token it returned replaces
	// the stored one). It says so, and the save finishes.
	tokenSaved := res.token != "" && offers(res.server, "token")
	var sayOnce sync.Once
	saying := func() {
		sayOnce.Do(func() {
			if tokenSaved {
				e.Printf("The passkey was added; its token is being saved. Wait...")
				return
			}
			e.Printf("The passkey was added; the stored account is being updated. Wait...")
		})
	}
	lock := s.lockWithKeys(store, func() bool { return s.raw }, isCancelKey, true, saying, new(atomic.Bool))
	saveCtx, endHold := holdSaving(ctx, s.hold, saying)
	err := notePasskeyWith(saveCtx, lock, res.you.UserID, res.token, offers(res.server, "token"))
	endHold()
	if err != nil {
		return s.fail("the stored account could not be updated: %s", sanitize.Line(err.Error()))
	}
	e.Printf("Added a passkey to @%s.", sanitize.Ident(res.you.UserID))
	if err := s.addServer(s.addr); err != nil {
		s.note("login: warning: could not add the server to servers.toml: %s", sanitize.Line(err.Error()))
	}
	return signInOutcome{user: res.you}
}

// notePasskey notes in the stored account that user has a passkey, and
// stores token if there is one and the server offers token sign-in, under
// the token lock (N59). An account removed meanwhile is stored again with
// the token; one that belongs to another user now is left as it is, and
// a token for this user is then an *auth.OtherUserError, not dropped
// silently.
func notePasskey(ctx context.Context, store *auth.Store, addr, user, token string, tokens bool) error {
	return notePasskeyWith(ctx, func(ctx context.Context) (*auth.Held, error) { return store.Lock(ctx, addr) }, user, token, tokens)
}

// notePasskeyWith is notePasskey with the way the token lock is taken.
func notePasskeyWith(ctx context.Context, lock func(context.Context) (*auth.Held, error), user, token string, tokens bool) error {
	h, err := lock(ctx)
	if err != nil {
		return err
	}
	defer h.Unlock()
	a, ok, err := h.Load()
	switch {
	case err != nil:
		return err
	case !ok:
		if token == "" || !tokens {
			return nil
		}
		a = auth.Account{UserID: user}
	case a.UserID != user:
		if token == "" || !tokens {
			return nil
		}
		return &auth.OtherUserError{Stored: a.UserID}
	}
	a.Passkey = true
	if token != "" && tokens {
		a.Scheme, a.Token = "token", token
	}
	return h.Save(a)
}

// warnLost says that a token that only this run had was not stored.
func (s *pageSignIn) warnLost(lost bool, user string) {
	if lost {
		s.note("login: the token of @%s was not stored; if it was the only way back into that account, that account cannot be signed in to again", sanitize.Ident(user))
	}
}

// mayAskReplace reports whether storing user's account may ask the
// replace question: the stored account is another user's that has
// something to lose (saveAccount). When it cannot be read, it may.
func (s *pageSignIn) mayAskReplace(user string) bool {
	old, ok, err := s.store.Load(s.addr)
	return err != nil || ok && old.UserID != "" && old.UserID != user && !auth.Replaceable(old)
}

// skippedQuestion is a replace question that was not asked (F5).
type skippedQuestion struct {
	stored  string
	readErr error
}

// errNotReplaced: the user kept the stored account of another user.
var errNotReplaced = errors.New("the stored account was kept")

// unreadableError: the account file does not read, and nobody could say
// to write over it.
type unreadableError struct{ err error }

func (u *unreadableError) Error() string { return u.err.Error() }
func (u *unreadableError) Unwrap() error { return u.err }

// saveAccount stores a under the token lock. A stored account of another
// user, or a file that does not read (a newer one excepted, which is
// never written), is replaced only when ask says yes (S-M5, docs/DESIGN.md
// §7.6); ask gets the stored user, or "" and the read error. ask is nil
// when nobody can be asked, and the save then fails with
// *auth.OtherUserError or *unreadableError. The lock is not held while
// asking: the account is read again afterwards, and a change meanwhile to
// yet another user is asked about again.
func saveAccount(ctx context.Context, store *auth.Store, addr string, a auth.Account, ask func(stored string, readErr error, newUser string) bool) error {
	return saveAccountWith(ctx, func(ctx context.Context) (*auth.Held, error) { return store.Lock(ctx, addr) }, a, ask)
}

// saveAccountWith is saveAccount with the way the token lock is taken.
func saveAccountWith(ctx context.Context, lock func(context.Context) (*auth.Held, error), a auth.Account, ask func(stored string, readErr error, newUser string) bool) error {
	confirmed := ""
	confirmedFile := false
	for {
		h, err := lock(ctx)
		if err != nil {
			return err
		}
		old, ok, err := h.Load()
		if err != nil {
			if errors.Is(err, auth.ErrNewerFile) {
				h.Unlock()
				return err
			}
			if !confirmedFile {
				h.Unlock()
				if ask == nil {
					return &unreadableError{err}
				}
				if !ask("", err, a.UserID) {
					return errNotReplaced
				}
				confirmedFile = true
				continue
			}
			// A yes covers the file as it is now; nothing of it is kept.
			old, ok = auth.Account{}, false
		}
		if ok && old.UserID != "" && old.UserID != a.UserID && old.UserID != confirmed && !auth.Replaceable(old) {
			h.Unlock()
			if ask == nil {
				return &auth.OtherUserError{Stored: old.UserID}
			}
			if !ask(old.UserID, nil, a.UserID) {
				return errNotReplaced
			}
			confirmed = old.UserID
			continue
		}
		if ok && old.UserID == a.UserID && old.Passkey {
			a.Passkey = true // N59: still the same account, which has a passkey
		}
		err = h.Save(a)
		h.Unlock()
		return err
	}
}

// offers reports whether scheme is in server.auth or server.signup (§3.2;
// N46).
func offers(srv proto.Server, scheme string) bool {
	return slices.Contains(srv.Auth, scheme) || slices.Contains(srv.SignupSchemes(), scheme)
}

// browserLocal reports whether a browser is plausibly on this machine
// (docs/DESIGN.md §7.3 step 6): a display, or macOS outside SSH.
func browserLocal(getenv func(string) string, goos string) bool {
	if getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != "" {
		return true
	}
	return goos == "darwin" && getenv("SSH_CONNECTION") == ""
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

// countdown formats a remaining time as m:ss.
func countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second) / time.Second)
	return strconv.Itoa(s/60) + ":" + pad2(s%60)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
