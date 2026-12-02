package main

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// errCancelled: Ctrl+C, Ctrl+D, or Esc at a prompt, or stdin ended
// (docs/DESIGN.md §7.1, V-UX-1). The caller decides what that means: the
// stand-alone command exits 1, the UI goes on.
var errCancelled = errors.New("sign-in cancelled")

// pageSignIn is one sign-in through a page (docs/DESIGN.md §7.3): begin on
// a bare connection, the link, the wait for the redirect, the finish.
type pageSignIn struct {
	env   loginEnv
	o, e  *out.Printer
	addr  string
	cfg   client.Config
	flags loginFlags

	keys      <-chan []byte // the terminal's input, read by one goroutine
	raw       bool          // the terminal is in raw mode
	kept      string        // the user whose stored account was kept
	server    proto.Server
	keyCancel atomic.Bool // a cancel key was pressed outside a prompt
}

type signInResult struct {
	you    proto.User
	token  string
	server proto.Server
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
// reading it. stop undoes it; it may be called more than once.
func (s *pageSignIn) start() (stop func(), err error) {
	t := s.env.term
	stop = func() {}
	if t.IsTerminal() {
		restore, err := t.MakeRaw()
		if err != nil {
			return nil, err
		}
		s.raw = true
		s.o.SetRaw(true)
		s.e.SetRaw(true)
		s.e.BracketedPaste(true)
		done := false
		stop = func() {
			if done {
				return
			}
			done = true
			s.e.BracketedPaste(false)
			restore()
			s.raw = false
			s.o.SetRaw(false)
			s.e.SetRaw(false)
		}
	}
	keys := make(chan []byte, 16)
	s.keys = keys
	go readKeys(t, keys)
	return stop, nil
}

// run signs in. Call start first.
func (s *pageSignIn) run(ctx context.Context) (res signInResult, err error) {
	defer func() {
		if err != nil && s.keyCancel.Load() {
			err = errCancelled
		}
	}()
	gctx, end := s.guard(ctx)
	b, ext, pg, err := s.begin(gctx)
	end()
	if err != nil {
		return signInResult{}, err
	}
	defer func() { b.Close() }()

	l, err := s.env.listen(s.flags.callbackPort)
	if err != nil {
		return signInResult{}, err
	}
	defer l.Close()

	a, code, err := s.wait(ctx, ext, l)
	l.Close()
	if err != nil {
		return signInResult{}, err
	}

	s.e.Printf("Signing in...")
	gctx, end = s.guard(ctx)
	defer end()
	req := pg.finish(code, a, s.flags.name)
	if b.Silent() {
		// docs/DESIGN.md §7.3 step 9: the connection may have died
		// without being closed while the user was in the browser; a code
		// finishes on any connection, so it is sent once, on a new one.
		b.Close()
		if b, err = s.dial(gctx); err != nil {
			return signInResult{}, err
		}
	}
	srv := b.Server() // N47: the frame that holds when the finish is sent
	ar, err := b.Auth(gctx, req)
	if errors.Is(err, client.ErrLost) {
		// The same, for a connection that was closed. Again a bare one
		// (S-L3).
		b.Close()
		nb, derr := s.dial(gctx)
		if derr != nil {
			return signInResult{}, derr
		}
		b = nb
		srv = b.Server()
		ar, err = b.Auth(gctx, req)
	}
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) {
			return signInResult{}, errors.New("the server refused the sign-in: " + pe.Message)
		}
		return signInResult{}, err
	}
	if ar.You == nil || ar.You.UserID == "" {
		return signInResult{}, errors.New("the server's sign-in result has no identity")
	}
	return signInResult{you: *ar.You, token: ar.Token, server: srv}, nil
}

// begin dials and begins the first page sign-in that gives a page. On
// error the connection is closed.
func (s *pageSignIn) begin(ctx context.Context) (*client.Bare, auth.External, page, error) {
	b, err := s.dial(ctx)
	if err != nil {
		return nil, auth.External{}, page{}, err
	}
	srv := b.Server()
	s.server = srv
	s.header(srv)

	ps := pages(srv)
	if len(ps) == 0 {
		b.Close()
		return nil, auth.External{}, page{}, errors.New("this server offers no passkey or sign-in page (it offers " + strings.Join(srv.Auth, ", ") + "); with a token, use apron-tui tail --token-stdin --save")
	}
	var first error
	for _, p := range ps {
		ar, err := b.Auth(ctx, p.begin(s.flags.name))
		if err != nil {
			var pe *proto.Error
			if !errors.As(err, &pe) {
				b.Close()
				return nil, auth.External{}, page{}, err
			}
			// docs/DESIGN.md §7.2 row 3: a refused begin falls through
			// to the next page sign-in, as one without external does.
			if first == nil {
				first = beginError(err)
			}
			continue
		}
		if x, ok := client.External(ar); ok {
			return b, x, p, nil
		}
		// A begin without external falls through too: a terminal cannot
		// run the ceremony itself.
	}
	b.Close()
	if first != nil {
		return nil, auth.External{}, page{}, first
	}
	return nil, auth.External{}, page{}, errors.New("the server's passkey sign-in has no page for terminal clients")
}

// guard makes the cancel keys work while no prompt reads the keys: the
// dial, the begin, and the finish (docs/DESIGN.md §7.1, V-UX-1; raw mode
// turns off the terminal's own Ctrl+C). Ctrl+C, Ctrl+D, or a lone Esc
// cancels the returned context; other keys are dropped, as typed ahead of
// any question. end stops it; it may be called more than once.
func (s *pageSignIn) guard(ctx context.Context) (context.Context, func()) {
	if !s.raw {
		// Ctrl+C is a signal, and stdin may hold the redirect: leave it.
		return ctx, func() {}
	}
	gctx, cancel := context.WithCancel(ctx)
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
				if bytes.ContainsAny(b, "\x03\x04") || string(b) == "\x1b" {
					s.keyCancel.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	ended := false
	return gctx, func() {
		if ended {
			return
		}
		ended = true
		close(stop)
		<-done
		cancel()
	}
}

func (s *pageSignIn) dial(ctx context.Context) (*client.Bare, error) {
	b, err := s.env.dialBare(ctx, s.cfg)
	if err != nil {
		var de *client.DialError
		if errors.As(err, &de) {
			msg := s.addr + ": " + de.Reason
			if de.RetryAfter > 0 {
				// N43: a server at capacity says when to try again.
				msg += " (the server asks to wait " + de.RetryAfter.String() + ")"
			}
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return b, nil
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
		s.e.Printf("Sign in to %s", sanitize.Line(s.addr))
	} else {
		s.e.Printf("Sign in to %s (%s)", title, sanitize.Line(s.addr))
	}
	if w := sanitize.Block(srv.Welcome); strings.TrimSpace(w.String()) != "" {
		s.e.Printf("")
		s.e.Printf("%s", w)
	}
}

// readKeys copies the terminal's input to keys until it ends. It is one
// goroutine for the whole run, so no byte is lost between prompts.
func readKeys(t terminal, keys chan<- []byte) {
	defer close(keys)
	buf := make([]byte, 4096)
	for {
		n, err := t.Read(buf)
		if n > 0 {
			keys <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			return
		}
	}
}

// wait shows the link of a new attempt and waits for its redirect, from
// the listener or pasted (docs/DESIGN.md §7.3 steps 3–8). After a time-out
// or a stale paste, Enter starts a new attempt.
func (s *pageSignIn) wait(ctx context.Context, ext auth.External, l *auth.Listener) (*auth.Attempt, string, error) {
	var pr auth.PasteReader
	quiet := time.NewTimer(time.Hour)
	quiet.Stop()
	defer quiet.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	keys, eof := s.keys, false

	for {
		a, err := auth.NewAttempt(ext, s.addr, l.RedirectURI())
		if err != nil {
			return nil, "", err
		}
		l.Expect(a)
		s.text(a, l.Port())
		deadline := time.Now().Add(s.env.wait)
		expired := time.NewTimer(s.env.wait)
		renew := false // Enter starts a new attempt
		s.prompt(deadline, false)

	attempt:
		for {
			var quietC <-chan time.Time
			if pr.Pending() {
				quietC = quiet.C
			}
			var st auth.PasteStatus
			select {
			case <-ctx.Done():
				expired.Stop()
				return nil, "", ctx.Err()
			case q := <-l.Redirects():
				s.newline()
				s.e.Printf("The browser came back to this machine.")
				code, err := a.Check(q)
				switch {
				case err == nil:
					expired.Stop()
					return a, code, nil
				case ends(err):
					expired.Stop()
					return nil, "", err
				}
				// No code, a doubled parameter: the address can still
				// be pasted.
				s.e.Printf("%s", sanitize.Line(err.Error()))
				s.prompt(deadline, renew)
				continue
			case <-expired.C:
				if eof {
					return nil, "", errors.New("the time is up, and stdin has ended")
				}
				renew = true
				s.newline()
				s.e.Printf("The time is up · Enter starts a new attempt")
				s.prompt(deadline, renew)
				continue
			case <-tick.C:
				if pr.Text() == "" {
					s.prompt(deadline, renew)
				}
				continue
			case <-quietC:
				st = pr.Timeout()
			case b, ok := <-keys:
				if !ok {
					// stdin ended. What was read is the paste. Without a
					// terminal the redirect may still come to the
					// listener; a terminal that ended cancels.
					keys, eof = nil, true
					st = pr.End()
					if pr.Text() == "" {
						if s.raw {
							expired.Stop()
							return nil, "", errCancelled
						}
						continue
					}
					break
				}
				var echo []byte
				echo, st = pr.Feed(b)
				if s.raw {
					s.e.Echo(echo)
				}
				if pr.Pending() {
					quiet.Reset(auth.QuietTime)
				}
			}
			switch st {
			case auth.Cancelled:
				s.newline()
				expired.Stop()
				return nil, "", errCancelled
			case auth.Reading:
				continue
			}
			text := pr.Text()
			pr.Reset()
			s.newline()
			if text == "" {
				if renew {
					expired.Stop()
					break attempt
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
				expired.Stop()
				return a, code, nil
			case ends(err):
				expired.Stop()
				return nil, "", err
			case errors.Is(err, auth.ErrStaleState):
				renew = true
			}
			if eof {
				expired.Stop()
				return nil, "", err
			}
			s.e.Printf("%s", sanitize.Line(err.Error()))
			s.prompt(deadline, renew)
		}
	}
}

// ends reports a redirect that ends the sign-in: declined, failed, or
// from another issuer (docs/DESIGN.md §7.3 step 8). Nothing is redeemed.
func ends(err error) bool {
	var fe *auth.FailedError
	return errors.Is(err, auth.ErrDeclined) || errors.Is(err, auth.ErrIssuer) || errors.As(err, &fe)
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
	if s.env.tty != nil && link.CanOpen() {
		copied = notify.Copy(s.env.tty, link.Text().String()) == nil
	}
	started := false
	if s.env.openBrowser != nil && !s.flags.noBrowser && link.CanOpen() && browserLocal(s.env.getenv, s.env.goos) {
		started = s.env.openBrowser(link.Text().String()) == nil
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
	if s.env.getenv != nil && s.env.getenv("SSH_CONNECTION") != "" {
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
// (S-M5). Call it only with the terminal in raw mode.
func (s *pageSignIn) askReplace(stored, newUser string) bool {
	s.kept = stored
	// Keys typed before the question (while "Signing in..." showed) are
	// not its answer.
	for drained := false; !drained; {
		select {
		case _, ok := <-s.keys:
			drained = !ok // stdin ended: nothing more will come
		default:
			drained = true
		}
	}
	// The question is a plain line, which may wrap; the prompt that is
	// redrawn stays short, so a narrow terminal (a phone) shows it on one
	// row.
	s.e.Printf("The stored account of this server is @%s's.", sanitize.Ident(stored))
	s.e.Prompt(sanitize.Line("Replace it with @" + sanitize.Ident(newUser).String() + "? [y/N] "))
	b, ok := <-s.keys
	s.newline()
	// Only a single y is a yes: a paste that starts with y is not.
	return ok && len(b) == 1 && (b[0] == 'y' || b[0] == 'Y')
}
