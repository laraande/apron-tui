package signin

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// ErrCancelled: Ctrl+C, Ctrl+D, or Esc at a prompt, or stdin ended
// (docs/DESIGN.md §7.1, V-UX-1). The caller decides what that means: the
// stand-alone command exits 1, the UI goes on.
var ErrCancelled = errors.New("sign-in cancelled")

// pageSignIn is one sign-in through a page (docs/DESIGN.md §7.3): begin on
// a bare connection, the link, the wait for the redirect, the finish.
type pageSignIn struct {
	env   Env
	o, e  *out.Printer
	addr  string
	cfg   client.Config
	flags Flags
	// The welcome's glyphs and color, as the UI's (Options).
	ascii, noColor bool

	keys     <-chan []byte // the terminal's input, read by one goroutine
	raw      bool          // the terminal is in raw mode
	in       *input        // who takes the keys, and the step (input.go)
	kept     string        // the user whose stored account was kept
	keptFile bool          // the account file that does not read was kept
	server   proto.Server
	// saveFailed: a save that a press or the end did not cancel failed
	// (N59): its error is shown, also when the context has ended.
	saveFailed bool
	// tokenLost: the stored sign-in's reply held a new token that could not
	// be saved (noteLost). It ends the run.
	tokenLost bool

	store       *auth.Store
	stored      auth.Account // the stored account, if any
	given       string       // a token from --token, --token-stdin, or $APRON_TOKEN
	promptToken bool         // --token-stdin on a terminal: the token prompt
	adding      string       // the user a passkey is added to (--register)
	only        *page        // the page the scheme question picked, if not the first

	addServer func(addr string) error          // Options.AddServer
	hold      func() (release func())          // Options.Hold
	divert    func(press func()) (undo func()) // Options.Divert

	// stopKeys stops the terminal's reader (start); it may be called more
	// than once.
	stopKeys func()
	notes    []sanitize.Safe // Outcome.Notes, so far
}

type signInResult struct {
	you    proto.User
	token  string
	server proto.Server
	m      method
	pg     page   // the page sign-in that signed in (methodPage)
	given  string // the token signed in with (methodToken)
	added  bool   // a passkey was added to the stored account
	// current: the store holds this sign-in's account and token already
	// (directAuth), so nothing is saved.
	current bool
	// later: a guest the session makes (B12, N118); nobody signed in.
	later bool
}

// page is the scheme and action of a sign-in through a page.
type page struct {
	scheme string // webauthn or external
	action string // webauthn: login or register
}

func (p page) begin(name string) proto.Auth {
	if p.scheme == "external" {
		return proto.Auth{Scheme: "external"} // §4.12.1: neither code nor token
	}
	a := proto.Auth{Scheme: "webauthn", Action: p.action, Step: "begin"}
	if p.action == "register" {
		a.Name = name // §4.10: for user.displayName
	}
	return a
}

func (p page) finish(code string, a *auth.Attempt, name string) proto.Auth {
	// N48: the name goes on the finish too: an account can be made when
	// the code is redeemed (§4.10.1, §4.12.4).
	req := proto.Auth{Scheme: p.scheme, Code: code, CodeVerifier: a.Verifier(), RedirectURI: a.RedirectURI(), ClientID: auth.ClientID, Name: name}
	if p.scheme == "webauthn" {
		// §4.10.1: the finish has the action of the begin.
		req.Action, req.Step = p.action, "finish"
	}
	return req
}

// pages lists the page sign-ins that the server offers, in the order of
// docs/DESIGN.md §7.2 rows 3–5.
func pages(srv proto.Server) []page {
	var ps []page
	switch {
	case slices.Contains(srv.Auth, "webauthn"):
		ps = append(ps, page{"webauthn", "login"})
	case slices.Contains(srv.SignupSchemes(), "webauthn"):
		ps = append(ps, page{"webauthn", "register"}) // P-m6
	}
	if offers(srv, "external") {
		ps = append(ps, page{scheme: "external"})
	}
	return ps
}

// start puts the terminal in raw mode, with bracketed paste on, and starts
// reading it. stop undoes it, and ends the reader and waits for it, so the
// UI gets the keys typed after a sign-in run from it (docs/DESIGN.md
// §7.1); stop may be called more than once.
func (s *pageSignIn) start() (stop func(), err error) {
	t := s.env.Term
	restoreMode := func() {}
	if t.IsTerminal() {
		restore, err := t.MakeRaw()
		if err != nil {
			return nil, err
		}
		s.raw = true
		s.o.SetRaw(true)
		s.e.SetRaw(true)
		s.e.BracketedPaste(true)
		restoreMode = func() {
			s.e.BracketedPaste(false)
			restore()
			s.raw = false
			s.o.SetRaw(false)
			s.e.SetRaw(false)
		}
	}
	k, err := StartKeys(t)
	if err != nil {
		restoreMode()
		return nil, err
	}
	s.keys = k.Keys
	var once sync.Once
	return func() {
		once.Do(func() {
			k.Stop()
			restoreMode()
		})
	}, nil
}

// run signs in. Call start first.
func (s *pageSignIn) run(ctx context.Context) (res signInResult, err error) {
	b, err := s.connect()
	if err != nil {
		return signInResult{}, err
	}
	defer func() { b.Close() }()
	s.server = b.Server()
	s.header(s.server)

	m, err := s.choose(s.server)
	if err != nil {
		return signInResult{}, err
	}
	token := s.given
	if m == methodToken && token == "" {
		if token, err = s.readToken(); err != nil {
			return signInResult{}, err
		}
	}
	if s.dead(b) {
		// The question or the prompt may have taken long: a connection
		// that died meanwhile is replaced before anything is sent.
		b.Close()
		b, err = s.connect()
		if err != nil {
			return signInResult{}, err
		}
		// The new server frame holds now: the choice must still be
		// offered.
		s.server = b.Server()
		if m != methodPage && !offers(s.server, string(m)) {
			return signInResult{}, errors.New("this server does not offer " + string(m) + " sign-in any more (it offers " + strings.Join(offered(s.server), ", ") + ")")
		}
	}
	if m == methodGuest && s.guestUnstorable() {
		// Without a terminal and --replace, a guest could not replace
		// the stored account: refuse before one is made.
		return signInResult{}, errors.New("the stored account of this server is @" + sanitize.Ident(s.stored.UserID).String() + "'s. Without a terminal a new guest cannot replace it; --replace replaces it.")
	}
	if m == methodGuest && s.env.SessionGuest && !offers(s.server, "token") {
		// B12, N118: a server that offers no token sign-in cannot give
		// a guest a way back (N47), so a guest made here would be left
		// unused when the UI's session signs in as another. The guest
		// scheme is stored instead, and the session's guest is the
		// account.
		return signInResult{server: s.server, m: methodGuest, later: true}, nil
	}
	if m != methodPage {
		return s.direct(b, m, token)
	}

	if !s.addsPasskey() {
		ar, srv, pg, _, err := s.round(ctx, &b, nil)
		if err != nil {
			return signInResult{}, err
		}
		return signInResult{you: *ar.You, token: ar.Token, server: srv, m: methodPage, pg: pg}, nil
	}
	return s.add(ctx, &b)
}

// connect dials at step 1 (input.go).
func (s *pageSignIn) connect() (*client.Bare, error) {
	ctx, err := s.in.enter(stepConnect)
	if err != nil {
		return nil, err
	}
	b, err := s.dial(ctx)
	if lerr := s.in.leave(false, false); lerr != nil {
		if err == nil {
			b.Close()
		}
		return nil, lerr
	}
	return b, err
}

// add adds a passkey to the stored account on *b (docs/DESIGN.md §7.2):
// it signs in with the stored token, then registers. N59: a server may
// want a recent passkey sign-in on the connection first. For an account
// known to have a passkey, that sign-in comes first; otherwise a refusal
// with data.reauthenticate brings it, and the registration once more.
func (s *pageSignIn) add(ctx context.Context, b **client.Bare) (signInResult, error) {
	gctx, err := s.in.enter(stepAddStored)
	if err != nil {
		return signInResult{}, err
	}
	err = s.signInStored(gctx, *b)
	if lerr := s.in.leave(err == nil, false); lerr != nil {
		err = lerr
	}
	if err != nil {
		return signInResult{}, err
	}
	s.e.Printf("Adding a passkey to @%s (the stored account).", sanitize.Ident(s.adding))
	// signIn runs the passkey sign-in on the connection. Its token is
	// stored at once, with the note that the account has a passkey
	// (§3.2.1: the latest token replaces any earlier one; S-M5), so a
	// redial or another process presents it, whatever happens next.
	signIn := func(why string) error {
		s.e.Printf("%s", sanitize.Line(why))
		ar, srv, _, _, err := s.round(ctx, b, &page{"webauthn", "login"})
		if err != nil {
			return err
		}
		if ar.You.UserID != s.adding {
			return errors.New("the passkey signed in @" + sanitize.Ident(ar.You.UserID).String() + ", not @" + sanitize.Ident(s.adding).String() + "; nothing was added, and the stored account was not changed")
		}
		// N59: the server returned a new token, and apron-go stops
		// accepting the stored one, so a press or the end during the
		// lock's wait still saves it (N55): step 9b says so, and the
		// sign-in is cancelled once it is stored, before the new
		// passkey's link. With no token to keep, they cancel the wait
		// (9a).
		keep := ar.Token != "" && offers(srv, "token")
		st := stepAddLock
		if keep {
			st = stepAddLockNew
		}
		s.in.newSave("The new token is being saved: it is the only way back into this account. Wait...")
		sctx, err := s.in.enter(st)
		if err != nil {
			return err
		}
		err = notePasskeyWith(sctx, s.lockSave(s.store), ar.You.UserID, ar.Token, offers(srv, "token"))
		lerr := s.in.leave(false, false)
		if err != nil {
			if errors.Is(err, ErrCancelled) {
				return ErrCancelled
			}
			s.saveFailed = true
			return errors.New("the stored account could not be updated: " + err.Error())
		}
		if lerr != nil {
			return lerr
		}
		s.e.Printf("Now the new passkey: a second link follows. Finish it within a few minutes; the server may not count the sign-in for longer.")
		return nil
	}
	signedIn := false
	if s.stored.Passkey {
		err := signIn("This account has a passkey: sign in with it first, then add the new one (some servers ask for that).")
		var bf *beginFailed
		switch {
		case errors.As(err, &bf):
			// N59 (owner's decision): a sign-in that cannot start costs
			// nothing yet; the registration may still be accepted.
			s.e.Printf("The passkey sign-in could not start (%s); going on to the new passkey.", sanitize.Line(bf.err.Error()))
		case err != nil:
			return signInResult{}, err
		default:
			signedIn = true
		}
	}
	// A refusal brings the passkey sign-in at most once per connection,
	// and at most maxSignIns times in all.
	const maxSignIns = 3
	signIns := 0
	if signedIn {
		signIns = 1
	}
	for {
		ar, srv, pg, fin, err := s.round(ctx, b, nil)
		var pe *proto.Error
		if !errors.As(err, &pe) || !reauthenticate(pe) {
			if err != nil {
				return signInResult{}, err
			}
			return signInResult{you: *ar.You, token: ar.Token, server: srv, m: methodPage, pg: pg, added: true}, nil
		}
		// N59: a refusal right after a passkey sign-in on this very
		// connection is final; one after none, or after a redial (a new
		// connection holds no sign-in but the token's), brings the
		// passkey sign-in on the connection it went out on.
		if signedIn && !fin.redialed || signIns >= maxSignIns {
			return signInResult{}, finishErrorFor(err, fin.retried, "see whether the server lists the new passkey before you run apron-tui login --register again")
		}
		s.e.Printf("The server did not add the passkey: it wants a sign-in with one of the account's passkeys on this connection first. Your browser or password manager may now keep an unused passkey from this attempt; you can delete it there.")
		if err := signIn("Sign in with one of the account's passkeys, then add the new one again."); err != nil {
			return signInResult{}, err
		}
		signedIn = true
		signIns++
	}
}

// beginFailed is a page sign-in that ended at its begin (refused, or no
// usable page): no browser step ran.
type beginFailed struct{ err error }

func (e *beginFailed) Error() string { return e.err.Error() }

func (e *beginFailed) Unwrap() error { return e.err }

// reauthenticate reports a refusal that asks for a recent sign-in with a
// passkey on the connection: data.reauthenticate (N59; apron-go, not in
// the spec).
func reauthenticate(pe *proto.Error) bool {
	var d struct {
		Reauthenticate bool `json:"reauthenticate"`
	}
	return pe.Code == proto.CodeDenied && pe.DataInto(&d) && d.Reauthenticate
}

// finishInfo says how a round's finish went out: on a new connection
// (redialed), and sent a second time after a lost reply (retried, N54).
type finishInfo struct{ redialed, retried bool }

// round is one page sign-in on *b: the begin (only, if given, else the
// first page the server gives), the link, the wait for the redirect, and
// the finish. A connection that died meanwhile is replaced in *b.
//
// A finish refused with data.reauthenticate during an addition's
// registration comes back unwrapped for add; redialed says whether the
// finish went out on a new connection.
func (s *pageSignIn) round(ctx context.Context, b **client.Bare, only *page) (ar proto.AuthResult, srv proto.Server, pg page, fin finishInfo, err error) {
	gctx, err := s.in.enter(stepBegin)
	if err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	ext, pg, err := s.begin(gctx, *b, only)
	if lerr := s.in.leave(false, false); lerr != nil {
		err = lerr // whatever the begin returned: a cancel quits
	}
	if err != nil {
		if !errors.Is(err, ErrCancelled) && ctx.Err() == nil {
			err = &beginFailed{err}
		}
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}

	l, err := s.env.Listen(s.flags.CallbackPort)
	if err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	defer l.Close()

	wctx, err := s.in.enter(stepRedirect)
	if err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	a, code, err := s.wait(wctx, ext, l)
	err = s.in.leavePrompt(err)
	l.Close()
	if err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}

	gctx, err = s.in.enter(stepFinish)
	if err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	s.e.Printf("Signing in...")
	// failed ends the step: a press or the end that cancels is said instead
	// of what failed.
	failed := func(err error) (proto.AuthResult, proto.Server, page, finishInfo, error) {
		if lerr := s.in.leave(false, false); lerr != nil {
			err = lerr
		}
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	req := pg.finish(code, a, s.name())
	again := "run apron-tui login again"
	if s.adding != "" {
		again = "see whether the server lists the new passkey before you run apron-tui login --register again"
	}
	if s.silent(*b) {
		// docs/DESIGN.md §7.3 step 9: the connection may have died
		// without being closed while the user was in the browser; a code
		// finishes on any connection, so it is sent once, on a new one.
		(*b).Close()
		nb, nctx, err := s.redial(gctx)
		if err != nil {
			return failed(err)
		}
		*b, gctx, fin.redialed = nb, nctx, true
	}
	srv = (*b).Server() // N47: the frame that holds when the finish is sent
	ar, err = (*b).Auth(gctx, req)
	if errors.Is(err, client.ErrLost) && !fin.redialed {
		// N54: the connection ended with the finish unanswered. The code
		// is sent once more, on a new bare connection (S-L3); the server
		// may have used it already, and then refuses it. A code that
		// already went out on a new connection is not sent again.
		fin.retried, fin.redialed = true, true
		(*b).Close()
		nb, nctx, derr := s.redial(gctx)
		if derr != nil {
			if errors.Is(derr, ErrCancelled) {
				return failed(derr)
			}
			return failed(errors.New(derr.Error() + " (the connection was lost after the code was sent; " + again + ")"))
		}
		*b, gctx = nb, nctx
		srv = (*b).Server()
		ar, err = (*b).Auth(gctx, req)
	}
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) && reauthenticate(pe) && s.adding != "" && pg.action == "register" {
			if s.env.AfterRefusal != nil {
				s.env.AfterRefusal()
			}
			return failed(err) // add decides (N59)
		}
		return failed(finishErrorFor(err, fin.retried, again))
	}
	if ar.You == nil || ar.You.UserID == "" {
		return failed(errors.New("the server's sign-in result has no identity"))
	}
	if s.env.AfterFinish != nil {
		s.env.AfterFinish()
	}
	if err := s.in.leave(true, false); err != nil {
		return proto.AuthResult{}, proto.Server{}, page{}, fin, err
	}
	return ar, srv, pg, fin, nil
}

// name is --name, except on an addition, where it could rename the
// account (N48).
func (s *pageSignIn) name() string {
	if s.adding != "" {
		return ""
	}
	return s.flags.Name
}

// silent reports a connection that heard nothing for too long
// (docs/DESIGN.md §7.3 step 9).
func (s *pageSignIn) silent(b *client.Bare) bool {
	if s.env.Silent != nil {
		return s.env.Silent(b)
	}
	return b.Silent()
}

// guestUnstorable reports that a new guest could not be stored: no
// terminal to ask, no --replace, and another account stored that is not a
// replaceable guest (auth.Replaceable).
func (s *pageSignIn) guestUnstorable() bool {
	return !s.raw && !s.flags.Replace && s.stored.UserID != "" && !auth.Replaceable(s.stored)
}

// dead reports a connection that ended or went silent, before anything
// is sent on it. It reads the connection's own silence check: the
// test hook Env.Silent stands for a connection that went silent while
// the user was in the browser, at the finish.
func (s *pageSignIn) dead(b *client.Bare) bool {
	select {
	case <-b.Done():
		return true
	default:
		return b.Silent()
	}
}

// redial is a new connection for the finish, at step 8 (ctx is its
// context): a bare one (S-L3), or, when a passkey is added to the stored
// account, one signed in to it first (docs/DESIGN.md §7.2, the one
// exception), which is step 8b. It returns the context step 8 goes on
// under.
func (s *pageSignIn) redial(ctx context.Context) (*client.Bare, context.Context, error) {
	if s.adding == "" {
		b, err := s.dial(ctx)
		return b, ctx, err
	}
	// Nothing was sent on this connection yet: a press or the end so far
	// cancels.
	if err := s.in.leave(false, false); err != nil {
		return nil, ctx, err
	}
	rctx, err := s.in.enter(stepRedialStored)
	if err != nil {
		return nil, ctx, err
	}
	b, err := s.dial(rctx)
	if err == nil {
		if err = s.signInStored(rctx, b); err != nil {
			b.Close()
		}
	}
	if lerr := s.in.leave(err == nil, false); lerr != nil {
		if err == nil {
			b.Close()
		}
		return nil, ctx, lerr
	}
	if err != nil {
		return nil, ctx, err
	}
	fctx, err := s.in.enter(stepFinish)
	if err != nil {
		b.Close()
		return nil, ctx, err
	}
	return b, fctx, nil
}

// begin begins the first page sign-in on b that gives a page.
func (s *pageSignIn) begin(ctx context.Context, b *client.Bare, only *page) (auth.External, page, error) {
	srv := b.Server()
	ps := s.pagesFor(srv)
	switch {
	case only != nil:
		ps = []page{*only}
	case s.only != nil:
		ps = []page{*s.only}
	}
	if len(ps) == 0 {
		return auth.External{}, page{}, errors.New("this server offers no passkey or sign-in page (it offers " + strings.Join(offered(srv), ", ") + ")")
	}
	var first error
	for _, p := range ps {
		ar, err := b.Auth(ctx, p.begin(s.name()))
		if err != nil {
			var pe *proto.Error
			if !errors.As(err, &pe) {
				return auth.External{}, page{}, err
			}
			// docs/DESIGN.md §7.2 row 3: a refused begin falls through
			// to the next page sign-in, as one without external does.
			if first == nil {
				first = beginError(err)
			}
			continue
		}
		if x, ok := client.External(ar); ok {
			if _, err := auth.CheckPageURL(x.URL); err != nil {
				// docs/DESIGN.md §7.2 row 3: a page that cannot be
				// used falls through, as a missing one does.
				if first == nil {
					first = errors.New("the server's sign-in page cannot be used: " + err.Error())
				}
				continue
			}
			if l, ok := srv.Label(p.scheme); ok && strings.TrimSpace(l) != "" {
				s.e.Printf("")
				s.e.Printf("Sign in with: %s", sanitize.Line(l))
			}
			return x, p, nil
		}
		// A begin without external falls through too: a terminal cannot
		// run the ceremony itself.
	}
	if first != nil {
		return auth.External{}, page{}, first
	}
	return auth.External{}, page{}, errors.New("the server's passkey sign-in has no page for terminal clients")
}

func (s *pageSignIn) dial(ctx context.Context) (*client.Bare, error) {
	b, err := s.env.DialBare(ctx, s.cfg)
	if err != nil {
		var de *client.DialError
		if errors.As(err, &de) {
			msg := addr.Label(s.addr) + ": " + de.Reason
			if de.RetryAfter > 0 {
				// N43: a server at capacity says when to try again.
				msg += " (the server asks to wait " + roundDelay(de.RetryAfter) + ")"
			}
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return b, nil
}

// finishError says what a failed finish means. Once the code was sent,
// an error that leaves its fate unknown says to run login again: the code
// is single use (§4.12.3; N54).
func finishError(err error, retried bool) error {
	return finishErrorFor(err, retried, "run apron-tui login again")
}

// finishErrorFor is finishError with what to do next.
func finishErrorFor(err error, retried bool, again string) error {
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		msg := "the server refused the sign-in: " + pe.Message
		if retried {
			msg += " (the connection was lost after the code was sent, and the server may have used the code then; " + again + ")"
		}
		return errors.New(msg)
	case errors.Is(err, client.ErrLost):
		return errors.New("the connection was lost after the code was sent; " + again)
	case errors.Is(err, client.ErrNoReply):
		return errors.New(err.Error() + ", and the server may have used the code; " + again)
	}
	return err
}

// offered lists the schemes of server.auth and then server.signup, each
// once (§3.2).
func offered(srv proto.Server) []string {
	var all []string
	for _, sc := range append(slices.Clone(srv.Auth), srv.SignupSchemes()...) {
		if !slices.Contains(all, sc) {
			all = append(all, sc)
		}
	}
	return all
}

// SignsBackIn reports whether login can sign a stored user back in on
// srv: a passkey login or an external page, and token sign-in to store
// (N53). A passkey only in server.signup makes a new account instead
// (P-m6).
func SignsBackIn(srv proto.Server) bool {
	return (slices.Contains(srv.Auth, "webauthn") || offers(srv, "external")) && offers(srv, "token") // N53
}

func beginError(err error) error {
	var pe *proto.Error
	if errors.As(err, &pe) {
		return errors.New("the server refused to start the sign-in: " + pe.Message)
	}
	return err
}

// header names the server: its title with the address (§3.1), and its
// welcome text.
func (s *pageSignIn) header(srv proto.Server) {
	title := sanitize.Ident(srv.Title)
	if strings.TrimSpace(title.String()) == "" {
		s.e.Printf("Sign in to %s", addrLabel(s.addr))
	} else {
		s.e.Printf("Sign in to %s (%s)", title, addrLabel(s.addr))
	}
	// The welcome is CommonMark (§3.2): rendered, at most 80 columns, with
	// render's own SGR on a terminal (docs/DESIGN.md §7.2).
	width := 80
	if s.env.Width != nil {
		if w, err := s.env.Width(); err == nil && w > 0 && w < width {
			width = w
		}
	}
	o := render.Options{Width: width, ASCII: s.ascii, NoColor: s.noColor}
	if lines := render.Markdown(srv.Welcome, o); len(lines) > 0 {
		s.e.Printf("")
		s.e.Lines(lines, o, s.env.TTY != nil)
	}
}

// wait shows the link of a new attempt and waits for its redirect, from
// the listener or pasted (docs/DESIGN.md §7.3 steps 3–8). After a time-out
// or a stale paste, Enter starts a new attempt.
func (s *pageSignIn) wait(ctx context.Context, ext auth.External, l *auth.Listener) (*auth.Attempt, string, error) {
	in := newPasteInput(s.keys)
	defer in.stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		a, code, again, err := s.attempt(ctx, ext, l, in, tick.C)
		if !again {
			return a, code, err
		}
	}
}

// attempt is one attempt at the redirect: the text, and the prompt until a
// redirect, pasted or from the browser, ends the wait. again reports that
// Enter asked for a new attempt; in keeps what it holds for that one.
func (s *pageSignIn) attempt(ctx context.Context, ext auth.External, l *auth.Listener, in *pasteInput, tick <-chan time.Time) (a *auth.Attempt, code string, again bool, err error) {
	// N52: a new attempt reuses the begin's url with a new state and
	// verifier; the begin is not sent again.
	a, err = auth.NewAttempt(ext, s.addr, l.RedirectURI())
	if err != nil {
		return nil, "", false, err
	}
	l.Expect(a)
	s.text(a, l.Port())
	deadline := time.Now().Add(s.env.Wait)
	expired := time.NewTimer(s.env.Wait)
	defer expired.Stop()
	renew := false    // Enter starts a new attempt
	timedOut := false // the time is up; renew is also set with time left
	s.prompt(deadline, false)

	for {
		var (
			text string
			ev   pasteEvent
		)
		select {
		case <-ctx.Done():
			s.newline() // the prompt's line
			return nil, "", false, ctx.Err()
		case q := <-l.Redirects():
			code, done, err := s.fromBrowser(a, q)
			if done {
				if err != nil {
					return nil, "", false, err
				}
				return a, code, false, nil
			}
			s.prompt(deadline, renew)
			continue
		case <-expired.C:
			if in.ended {
				return s.lastRedirect(l, a)
			}
			renew, timedOut = true, true
			s.newline()
			s.e.Printf("The time is up · Enter starts a new attempt")
			s.prompt(deadline, renew)
			continue
		case <-tick:
			if !in.typing() {
				s.prompt(deadline, renew)
			}
			continue
		case <-in.quietC():
			text, ev = in.quietDone()
		case b, ok := <-in.input():
			var echo []byte
			echo, text, ev = in.read(b, ok)
			if s.raw {
				s.e.Echo(echo)
			}
			if !ok {
				in.leave() // ended: not read again
			}
		}
		switch ev {
		case pasteReading:
			continue
		case pasteCancelled:
			s.newline()
			return nil, "", false, ErrCancelled
		case pasteEnded:
			// Without a terminal the redirect may still come to the
			// listener; a terminal that ended cancels.
			if s.raw {
				s.newline()
				return nil, "", false, ErrCancelled
			}
			if !timedOut {
				continue
			}
			return s.lastRedirect(l, a)
		}
		s.newline()
		if text == "" {
			if renew {
				return nil, "", true, nil
			}
			s.prompt(deadline, renew)
			continue
		}
		q, err := auth.ParseRedirect(text, a.RedirectURI())
		code := ""
		if err == nil {
			code, err = a.Check(q)
		}
		switch {
		case err == nil:
			return a, code, false, nil
		case ends(err):
			return nil, "", false, err
		case errors.Is(err, auth.ErrStaleState):
			renew = true
		}
		if in.ended {
			if errors.Is(err, auth.ErrStaleState) {
				// Enter cannot follow: stdin has ended.
				err = errors.New("this address is from an older sign-in attempt, and stdin has ended")
			}
			return nil, "", false, err
		}
		s.e.Printf("%s", sanitize.Line(err.Error()))
		s.prompt(deadline, renew)
	}
}

// lastRedirect ends attempt's wait once the time is up and stdin has ended,
// in either order: no Enter can follow, so nothing but a redirect that is
// here already is left to take.
func (s *pageSignIn) lastRedirect(l *auth.Listener, a *auth.Attempt) (*auth.Attempt, string, bool, error) {
	select {
	case q := <-l.Redirects():
		if code, done, err := s.fromBrowser(a, q); done {
			if err != nil {
				return nil, "", false, err
			}
			return a, code, false, nil
		}
	default:
	}
	return nil, "", false, errEndedTimeUp
}

// ends reports a redirect that ends the sign-in: declined, failed, or
// from another issuer (docs/DESIGN.md §7.3 step 8). Nothing is redeemed.
func ends(err error) bool {
	var fe *auth.FailedError
	return errors.Is(err, auth.ErrDeclined) || errors.Is(err, auth.ErrIssuer) || errors.As(err, &fe)
}

// errEndedTimeUp: without a terminal, the time is up and stdin has ended,
// in either order: no new attempt can be started (docs/DESIGN.md §7.3).
var errEndedTimeUp = errors.New("the time is up, and stdin has ended")

// fromBrowser checks a redirect that the listener got for attempt a. done
// reports one that ends the wait: with code, or with the error that ends
// the sign-in. Any other fault is shown, and the address can still be
// pasted.
func (s *pageSignIn) fromBrowser(a *auth.Attempt, q url.Values) (code string, done bool, err error) {
	s.newline()
	s.e.Printf("The browser came back to this machine.")
	code, err = a.Check(q)
	switch {
	case err == nil:
		return code, true, nil
	case ends(err):
		return "", true, err
	}
	// No code, a doubled parameter.
	s.e.Printf("%s", sanitize.Line(err.Error()))
	return "", false, nil
}

func (s *pageSignIn) newline() {
	if s.raw {
		s.e.Printf("")
	}
}

// prompt redraws the waiting line (docs/DESIGN.md §7.1). It is redrawn on
// one row, so it stays under 40 columns: wider, a phone would wrap it and
// keep the old copies.
func (s *pageSignIn) prompt(deadline time.Time, renew bool) {
	if !s.raw {
		return
	}
	if renew {
		s.e.Prompt(sanitize.Line("Enter: new attempt · Ctrl+C cancels > "))
		return
	}
	s.e.Prompt(sanitize.Line("Waiting (" + countdown(time.Until(deadline)) + " left) · Ctrl+C cancels > "))
}

// text tells the user what to do (docs/DESIGN.md §7.3 "The text"; a golden
// test pins it). The link is the sanitize.URL form of the attempt's URL:
// what is printed is what is copied and opened.
func (s *pageSignIn) text(a *auth.Attempt, port int) {
	link := sanitize.URL(a.URL())
	copied := false
	if s.env.TTY != nil && link.CanOpen() {
		copied = notify.Copy(s.env.TTY, link.Text().String()) == nil
	}
	started := false
	if s.env.OpenBrowser != nil && !s.flags.NoBrowser && link.CanOpen() && BrowserLocal(s.env.Getenv, s.env.GOOS) {
		started = s.env.OpenBrowser(link.Text().String()) == nil
	}
	ru := sanitize.Line(a.RedirectURI())
	e := s.e
	e.Printf("")
	switch {
	case copied:
		e.Printf("1. Open this link in a browser on any device")
		e.Printf("   (it was copied to your clipboard if your terminal allows it):")
	default:
		e.Printf("1. Open this link in a browser on any device:")
	}
	e.Printf("")
	// On a line of its own, from column 0, never wrapped by us, so that a
	// terminal's link detection and a selection get exactly the URL.
	e.Printf("%s", link.Text())
	e.Printf("")
	e.Printf("   The page is on: %s", link.Host())
	if pageHost, srvHost := hostOf(link.Host().String()), hostOf(s.addr); pageHost != srvHost {
		// S-M4: the server sent a page on another host.
		e.Printf("   WARNING: that is not the server's host (%s). Sign in there only", sanitize.Line(srvHost))
		e.Printf("   if you trust it.")
	}
	if started {
		e.Printf("   A browser was started on this machine.")
	}
	e.Printf("")
	e.Printf("2. After you sign in, the browser goes to %s", ru)
	e.Printf("   and shows an error like \"This site can't be reached\".")
	e.Printf("   THAT IS EXPECTED: the browser is not on this machine.")
	e.Printf("")
	e.Printf("3. Copy the whole address from the browser's address bar and paste it here.")
	e.Printf("   On an iPhone the bar shows only \"127.0.0.1\": tap the bar once to see the")
	e.Printf("   whole address, then Select All and Copy (or use Share, then Copy).")
	if s.env.Getenv != nil && s.env.Getenv("SSH_CONNECTION") != "" {
		p := sanitize.Line(strconv.Itoa(port))
		e.Printf("")
		e.Printf("4. Or, with the browser on the machine you connect from, forward the port")
		e.Printf("   and the redirect arrives here by itself:")
		e.Printf("   ssh -L %s:127.0.0.1:%s <this host>", p, p)
		e.Printf("   together with apron-tui login --callback-port %s", p)
	}
	e.Printf("")
	if !s.raw {
		e.Printf("Paste the address and press Enter:")
	}
}

// hostOf is the lower-case host name of a host[:port] or a URL, without
// the port.
func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return strings.ToLower(u.Hostname())
	}
	if u, err := url.Parse("//" + s); err == nil {
		return strings.ToLower(u.Hostname())
	}
	return strings.ToLower(s)
}

// askReplace asks whether to replace the stored account of another user
// (S-M5): step 11, whose context ctx is. Call it only with the terminal in
// raw mode. A ctx that ends (a SIGINT, or the end) is a no. Ctrl+C, Ctrl+D
// or a lone Esc (isCancelKey) is a no too, and cancels the sign-in, as the
// other prompts read these keys (docs/DESIGN.md §7.1). Keys typed before
// the question are not its answer: entering the step handled them. A closed
// key channel is a plain no.
func (s *pageSignIn) askReplace(ctx context.Context, stored string, readErr error, newUser string) bool {
	s.kept, s.keptFile = stored, readErr != nil
	// The question is a plain line, which may wrap; the prompt that is
	// redrawn stays under 40 columns (docs/DESIGN.md §7.1).
	if readErr != nil {
		s.e.Printf("The stored account file of this server cannot be read: %s", sanitize.Line(readErr.Error()))
	} else {
		s.e.Printf("The stored account of this server is @%s's.", sanitize.Ident(stored))
	}
	with := "@" + shortIdent(newUser, 14)
	if newUser == "" {
		with = "a new guest" // B12: the session makes it
	}
	s.e.Prompt(sanitize.Line("Replace it with " + with + "? [y/N] "))
	var b []byte
	ok := false
	select {
	case b, ok = <-s.keys:
	case <-ctx.Done():
	}
	s.newline()
	if ok && isCancelKey(b) {
		s.in.cancelKey()
		return false
	}
	return ok && isYes(b)
}

// isCancelKey reports a key read that cancels a raw-mode prompt: one that
// holds Ctrl+C or Ctrl+D, or a lone Esc (docs/DESIGN.md §7.1). The scheme
// prompt (ask, schemes.go) and askReplace read it here, and input counts
// them (countPresses); the token and redirect prompts read theirs in
// auth.PasteReader.Feed.
func isCancelKey(b []byte) bool { return countPresses(b) > 0 }

// isYes reports a y or Y alone, or followed by Enter in the same read (a
// phone sends the line with Enter). A paste that starts with y is not.
func isYes(b []byte) bool {
	t := strings.TrimRight(string(b), "\r\n")
	return (t == "y" || t == "Y") && len(b)-len(t) <= 2
}

// shortIdent is the sanitized id, cut to at most max terminal columns
// with an ellipsis; a wide character counts two.
func shortIdent(id string, max int) string {
	t := sanitize.Ident(id).String()
	if sanitize.StringWidth(t) <= max {
		return t
	}
	var b strings.Builder
	w := 0
	sanitize.Clusters(t, func(c string, cw int) bool {
		if w+cw > max-1 {
			return false
		}
		w += cw
		b.WriteString(c)
		return true
	})
	return b.String() + "…"
}
