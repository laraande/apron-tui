package main

import (
	"context"
	"io"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/ui"
)

// uiAccounts signs in and connects servers for the UI while it runs
// (docs/DESIGN.md §7.1; slice M2.3d2): the sign-in is login's, run on the
// plain terminal through tea.Exec, and a server that signed in, or that
// the user said yes to (N79), gets its session as at the start.
type uiAccounts struct {
	ctx   context.Context
	env   uiEnv
	ascii bool // the header's separator
	// login is login's environment on the terminal w.
	login func(w io.Writer) loginEnv
	// term is the terminal login reads; nil: the UI's stdin. Tests set
	// it to answer login's questions.
	term terminal
	// states are the servers' saved states opened in this run, by
	// address: one each, closed when the UI ends (uiWith).
	states map[string]*uiState
	order  []*uiState
	// reads are the servers' read-state logs opened in this run, by
	// address, closed when the UI ends; nil for one that did not open.
	reads map[string]*debuglog.Log
}

// readLog is addr's read-state log (reads.log, README "Files"), opened
// once in a run. It is always on; when it cannot be opened the UI runs
// without it, as it does without a debug log.
func (a *uiAccounts) readLog(sd, addr string) *debuglog.Log {
	if l, ok := a.reads[addr]; ok {
		return l
	}
	if a.reads == nil {
		a.reads = map[string]*debuglog.Log{}
	}
	l, err := debuglog.OpenServerFile(sd, addr, debuglog.ReadsFileName, debuglog.ReadsMaxSize)
	if err != nil {
		l = nil
	} else {
		l.Note("start", "version", version)
	}
	a.reads[addr] = l
	return l
}

func (a *uiAccounts) accounts() *ui.Accounts {
	return &ui.Accounts{
		SignIn:  a.signIn,
		Connect: a.connect,
	}
}

// open is addr's saved state, opened once in a run; a note says why
// nothing is saved.
func (a *uiAccounts) open(sd, addr string) (ui.State, string) {
	if st := a.states[addr]; st != nil {
		return st, ""
	}
	st, note := openState(sd, addr)
	if st == nil {
		return nil, note
	}
	a.states[addr] = st
	a.order = append(a.order, st)
	return st, note
}

// connect is the server addr from its stored account (ui.Accounts.Connect):
// its session, not yet run, with its saved state, or why it cannot connect.
// insecure: the user said yes to it (N79).
func (a *uiAccounts) connect(addr string, insecure bool) ui.Server {
	sd, err := a.env.stateDir()
	if err != nil {
		return ui.Server{Address: addr, Problem: err.Error()}
	}
	srv := uiServer(a.env, auth.NewStore(sd), addr, insecure, a.readLog(sd, addr))
	if srv.Session != nil {
		// docs/DESIGN.md §6.2 (slice M2.2f3): the last run's room and
		// read cursors.
		srv.State, srv.Note = a.open(sd, addr)
	}
	return srv
}

// signIn is a sign-in to addr from the UI (ui.Accounts.SignIn). A SIGINT
// cancels it from now on: tea.Exec releases the terminal, which a Ctrl+C
// then turns into a SIGINT, before it calls Run (found by the M2.3d2 code
// review). Outcome ends that, also for a sign-in that never ran.
func (a *uiAccounts) signIn(addr string, insecure bool) ui.SignIn {
	ctx, cancel := context.WithCancel(a.ctx)
	return &uiSignIn{a: a, addr: addr, insecure: insecure, ctx: ctx, cancel: cancel, undo: interrupts.divert(cancel)}
}

// uiSignIn is one sign-in from the UI, run by tea.Exec once the UI has
// released the terminal.
type uiSignIn struct {
	a        *uiAccounts
	addr     string
	insecure bool // the user said yes to the N79 question
	w        io.Writer
	out      signInOutcome
	// ctx is the sign-in's; a SIGINT cancels it, until Outcome calls
	// undo.
	ctx    context.Context
	cancel context.CancelFunc
	undo   func()
}

// SetStdin is the terminal's input, which login reads itself from the
// UI's stdin: a file it can stop a read on (M2.3d1), not tea's reader.
func (c *uiSignIn) SetStdin(io.Reader) {}

// SetStdout is the terminal, where the UI draws; login writes there too,
// also its errors, so that none goes to a stderr that is redirected.
func (c *uiSignIn) SetStdout(w io.Writer) { c.w = w }

func (c *uiSignIn) SetStderr(io.Writer) {}

// Run runs login's sign-in to the address under a one-line header. A
// SIGINT meanwhile, or since the sign-in was made, cancels the sign-in
// only (signals.go), and does nothing from its end until the UI takes the
// outcome: tea.Exec gives
// the terminal back to the UI in between, and a Ctrl+C typed then must
// not quit the UI (V-UX-1). That holds because the router is the only
// SIGINT handler: ui.RunShell turns Bubble Tea's off, which would
// otherwise quit on a SIGINT once tea.Exec's RestoreTerminal stops
// ignoring signals (TestRunShellLeavesSignalsToCaller).
func (c *uiSignIn) Run() error {
	ctx := c.ctx
	w := c.w
	if w == nil {
		w = io.Discard // tea.Exec always sets it
	}
	p := out.New(w)
	sep := " · "
	if c.a.ascii {
		sep = " - "
	}
	p.Printf("Signing in to %s%sCtrl+C cancels", sanitize.Line(c.addr), sanitize.Line(sep))
	env := c.a.login(w)
	env.term = c.a.term
	env.sessionGuest = true // B12, N118
	if env.term == nil {
		env.term = stdTerminal{c.a.env.stdin}
	}
	getenv := env.getenv
	env.getenv = func(k string) string {
		if k == "APRON_TOKEN" {
			// The welcome screen says a sign-in shows a link: a token
			// in the environment is not used behind the user's back.
			return ""
		}
		return getenv(k)
	}
	args := []string{c.addr}
	if c.insecure {
		// The yes the UI got (N79).
		args = []string{"--insecure", c.addr}
	}
	c.out = loginOutcome(ctx, env, args, p, p)
	return nil
}

// Outcome is how the sign-in ended, for the UI, which calls it once it
// has the terminal back (tea.Exec's callback). It ends Run's SIGINT
// diversion.
func (c *uiSignIn) Outcome() ui.SignInOutcome {
	if c.undo != nil {
		c.undo()
		c.undo = nil
		c.cancel()
	}
	o := ui.SignInOutcome{Cancelled: c.out.cancelled, Reason: c.out.reason.String()}
	// B12: a guest the session makes has no user_id yet.
	if c.out.code == 0 && (c.out.user.UserID != "" || c.out.guest) {
		u := c.out.user
		o.User, o.Guest = &u, c.out.guest
	}
	// No reason of its own: the UI shows tea.Exec's error, or says the
	// sign-in failed.
	for _, n := range c.out.notes {
		o.Notes = append(o.Notes, n.String())
	}
	return o
}
