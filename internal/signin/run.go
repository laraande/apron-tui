package signin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Wait is how long login waits for the redirect: codes expire within
// minutes (§4.12.3; docs/DESIGN.md §7.3 step 7).
const Wait = 10 * time.Minute

// Env is what a sign-in needs from outside, so tests can replace it.
type Env struct {
	Getenv   func(string) string
	Term     Terminal
	TTY      io.Writer // the terminal, for the OSC 52 copy; nil: not a terminal
	DialBare func(context.Context, client.Config) (*client.Bare, error)
	Listen   func(port int) (*auth.Listener, error)
	// OpenBrowser starts a browser on url; nil: never.
	OpenBrowser func(url string) error
	GOOS        string
	Wait        time.Duration // for the redirect
	// Silent reports a connection that heard nothing for too long
	// (docs/DESIGN.md §7.3 step 9); nil: (*client.Bare).Silent.
	Silent func(*client.Bare) bool
	// AfterFinish is a test hook: called when a page sign-in's finish has
	// signed in, while the keys are still read at its step; nil: none.
	AfterFinish func()
	// AfterRefusal is a test hook: called when an addition's finish was
	// refused for want of a passkey sign-in, before the refusal is handled;
	// nil: none.
	AfterRefusal func()
	// BeforeLock and LockTaken are test hooks: called before the token lock
	// of a save is awaited, and once it is taken and a press no longer
	// cancels it; nil: none.
	BeforeLock, LockTaken func()
	// AfterStoredSave is a test hook: called when a sign-in with the stored
	// token has tried to save its result and noted a lost token; nil: none.
	AfterStoredSave func()
	// AfterLock is a test hook: called when the token lock has been taken
	// while the keys of its wait are still read; nil: none.
	AfterLock func()
	// AfterLockWait is a test hook: called when a lock wait whose keys were
	// read has ended, with the keys that wait to be read; nil: none.
	AfterLockWait func(keys <-chan []byte)
	// KeyRead is a test hook: called when a key has been read outside a
	// prompt, before it is acted on; nil: none.
	KeyRead func()
	// LockWaiting is a test hook: called once the keys of a lock wait are
	// read, before the lock is awaited; nil: none.
	LockWaiting func()
	// SessionGuest: the sign-in runs from inside the UI, whose session
	// signs in after it. A guest that cannot get a token is then left
	// to the session to make (B12, N118).
	SessionGuest bool
	// Width is the width in columns of the terminal login writes to
	// (stderr; the UI's terminal when the UI runs it); nil, or an error:
	// unknown (the welcome is then 80 columns).
	Width func() (int, error)
}

// Flags are the flags of login that the sign-in itself reads.
type Flags struct {
	CallbackPort int
	NoBrowser    bool
	Replace      bool
	Name         string
	Guest        bool
	Register     bool
}

// Options is one sign-in: the server, what is stored for it, and
// what the command line and the config say.
type Options struct {
	Out, Err    *out.Printer
	Addr        string
	Config      client.Config
	Flags       Flags
	Store       *auth.Store
	Stored      auth.Account // the stored account, if any
	Given       string       // a token from --token, --token-stdin, or $APRON_TOKEN
	PromptToken bool         // --token-stdin on a terminal: the token prompt
	// The welcome's glyphs and color, as the UI's (cmd's displayFlags).
	ASCII, NoColor bool
	// AddServer adds the server to servers.toml unless it is listed.
	AddServer func(addr string) error
	// Hold keeps a signal after the first from killing the process until
	// release is called (cmd's interruptRouter.hold): a token that is the only
	// way back is stored whole.
	Hold func() (release func())
	// Divert sends a SIGINT to press until undo is called (cmd's
	// interruptRouter.divert): a press of a cancel key, for the sign-in to
	// handle. nil: none comes.
	Divert func(press func()) (undo func())
}

// Outcome is how a sign-in ended. login prints it as it goes and
// exits with Code; the UI (slice M2.3d2) shows it when it resumes. Before
// the sign-in, login's address, config and account-file errors set Code and
// Reason; its flags, --help, the given token and the insecure question set
// Code alone. Run sets them all.
type Outcome struct {
	Code      int           // login's exit status
	Cancelled bool          // Ctrl+C, Ctrl+D, or Esc (docs/DESIGN.md §7.1)
	User      proto.User    // who signed in, when Run's Code is 0; server text
	Reason    sanitize.Safe // why not, when Code is not 0 and not cancelled
	// Notes are what login printed beside the outcome that the user must
	// not miss, in order: a guest's lack of a way back, the token that is
	// the only way back (§3.2.1, N55), a token not stored, a servers.toml
	// not updated. The UI shows them when it resumes (M2.3d2).
	Notes []sanitize.Safe
	// Guest: User is a guest without a token, stored as such (N118).
	Guest bool
}

// Run signs in and stores the account (docs/DESIGN.md §7.3, §7.6):
// login's work once its flags are read and the insecure question is
// answered, and the sign-in the UI runs. The terminal's reader ends before
// it returns.
func Run(ctx context.Context, env Env, opts Options) Outcome {
	s := &pageSignIn{env: env, o: opts.Out, e: opts.Err, addr: opts.Addr, cfg: opts.Config, flags: opts.Flags,
		ascii: opts.ASCII, noColor: opts.NoColor, store: opts.Store, stored: opts.Stored,
		given: opts.Given, promptToken: opts.PromptToken, addServer: opts.AddServer, hold: opts.Hold, divert: opts.Divert}
	return s.signIn(ctx)
}

// signIn is Run.
func (s *pageSignIn) signIn(ctx context.Context) Outcome {
	stop, err := s.start()
	if err != nil {
		return s.fail("%s", sanitize.Line(err.Error()))
	}
	s.stopKeys = stop
	defer stop()
	cfg := inputConfig{e: s.e, keyRead: s.env.KeyRead, divert: s.divert, hold: s.hold, addition: s.addsPasskey()}
	if s.raw {
		cfg.keys = s.keys
	}
	s.in = startInput(ctx, cfg)
	defer s.in.stop() // before stop: input ends before the keys' reader
	if s.guestUnstorable() && !s.addsPasskey() {
		if s.flags.Guest {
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
			s.in.giveBack(stop)
		}
		var o Outcome
		if errors.Is(err, ErrCancelled) || ctx.Err() != nil && !s.saveFailed {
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
	o.Notes = s.notes
	return o
}

// fail prints why the sign-in failed, after "login: ", and returns it.
func (s *pageSignIn) fail(format string, args ...sanitize.Safe) Outcome {
	s.e.Printf("login: "+format, args...)
	a := make([]any, len(args))
	for i, x := range args {
		a[i] = x.String()
	}
	return Outcome{Code: 1, Reason: sanitize.Line(fmt.Sprintf(format, a...))}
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

// note prints one of the notices the outcome carries (Outcome.Notes).
func (s *pageSignIn) note(format string, args ...sanitize.Safe) {
	s.e.Printf(format, args...)
	a := make([]any, len(args))
	for i, x := range args {
		a[i] = x.String()
	}
	s.notes = append(s.notes, sanitize.Line(fmt.Sprintf(format, a...)))
}

// cancelled prints that the sign-in was cancelled, and returns it.
func (s *pageSignIn) cancelled() Outcome {
	s.e.Printf("sign-in cancelled")
	return Outcome{Code: 1, Cancelled: true}
}

// BrowserLocal reports whether a browser is plausibly on this machine
// (docs/DESIGN.md §7.3 step 6): a display, or macOS outside SSH.
func BrowserLocal(getenv func(string) string, goos string) bool {
	if getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != "" {
		return true
	}
	return goos == "darwin" && getenv("SSH_CONNECTION") == ""
}
