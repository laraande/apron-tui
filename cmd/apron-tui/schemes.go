package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// method is how login signs in (docs/DESIGN.md §7.2).
type method string

const (
	methodPage  method = "page" // a passkey or external page (rows 3–5)
	methodGuest method = "guest"
	methodToken method = "token"
)

// option is one answer of the scheme question (V-UX-11).
type option struct {
	key   byte
	name  string
	m     method
	label string // the server's label, if any (§3.2)
}

// options lists the methods that this client can use on srv, in the order
// of docs/DESIGN.md §7.2: the first is what Enter takes, and what a run
// without a terminal takes.
func (s *pageSignIn) options(srv proto.Server) []option {
	var opts []option
	if ps := s.pagesFor(srv); len(ps) > 0 {
		o := option{key: 'p', name: "passkey", m: methodPage}
		if ps[0].scheme == "external" {
			o.name = "sign-in page"
		}
		o.label, _ = srv.Label(ps[0].scheme)
		opts = append(opts, o)
	}
	if offers(srv, "guest") {
		l, _ := srv.Label("guest")
		opts = append(opts, option{key: 'g', name: "guest", m: methodGuest, label: l})
	}
	if offers(srv, "token") {
		l, _ := srv.Label("token")
		opts = append(opts, option{key: 't', name: "token", m: methodToken, label: l})
	}
	return opts
}

// pagesFor is pages, or with --register the passkey register page alone
// (docs/DESIGN.md §7.2 row 4; P-m6).
func (s *pageSignIn) pagesFor(srv proto.Server) []page {
	if s.flags.register {
		if offers(srv, "webauthn") {
			return []page{{"webauthn", "register"}}
		}
		return nil
	}
	return pages(srv)
}

// choose picks the method (docs/DESIGN.md §7.2): a flag, else the one
// usable method, else the user's answer when there is a terminal, else
// the first row that applies.
func (s *pageSignIn) choose(ctx context.Context, srv proto.Server) (method, error) {
	switch {
	case s.given != "":
		if !offers(srv, "token") {
			return "", errors.New("this server does not offer token sign-in (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodToken, nil
	case s.flags.guest:
		if !offers(srv, "guest") {
			return "", errors.New("this server does not offer guest sign-in (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodGuest, nil
	case s.flags.register:
		if !offers(srv, "webauthn") {
			return "", errors.New("this server offers no passkeys (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodPage, nil
	case s.promptToken:
		if !offers(srv, "token") {
			return "", errors.New("this server does not offer token sign-in (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodToken, nil
	}
	opts := s.options(srv)
	switch {
	case len(opts) == 0:
		return "", errors.New("this server offers no sign-in that apron-tui supports (it offers " + strings.Join(offered(srv), ", ") + ")")
	case len(opts) == 1 || !s.raw:
		if opts[0].m == methodToken && !s.raw {
			return "", errors.New("this server offers only token sign-in: give the token with --token-stdin")
		}
		return opts[0].m, nil
	}
	return s.ask(ctx, opts)
}

// ask is the scheme question (V-UX-11). The choices go on a line of their
// own, which may wrap; the prompt that is redrawn stays short.
func (s *pageSignIn) ask(ctx context.Context, opts []option) (method, error) {
	var b strings.Builder
	b.WriteString("Sign in with:")
	for i, o := range opts {
		if i > 0 {
			b.WriteString(" ")
		}
		b.WriteString(" [" + string(o.key) + "] " + o.name)
		if l := strings.TrimSpace(o.label); l != "" && l != o.name {
			b.WriteString(" (" + l + ")")
		}
	}
	s.e.Printf("")
	s.e.Printf("%s", sanitize.Line(b.String()))
	prompt := sanitize.Line("Enter = " + opts[0].name + " > ")
	s.e.Prompt(prompt)
	for {
		var k []byte
		var ok bool
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case k, ok = <-s.keys:
		}
		if !ok {
			return "", errCancelled
		}
		key := strings.ToLower(strings.TrimRight(string(k), "\r\n"))
		switch {
		case len(k) > 0 && (k[0] == 0x03 || k[0] == 0x04 || string(k) == "\x1b"):
			s.newline()
			return "", errCancelled
		case key == "" && len(k) > 0:
			s.newline()
			return opts[0].m, nil
		case len(key) == 1:
			for _, o := range opts {
				if key[0] == o.key {
					s.newline()
					return o.m, nil
				}
			}
		}
		// Another key or a paste is not an answer: ask again.
		s.e.Prompt(prompt)
	}
}

// direct signs in with a token or as a guest (docs/DESIGN.md §7.2 rows 1,
// 2, 6, 7). Nothing is redeemed, so nothing is sent again on another
// connection.
func (s *pageSignIn) direct(ctx context.Context, b *client.Bare, m method) (signInResult, error) {
	req := proto.Auth{Scheme: string(m), Name: s.flags.name}
	token := s.given
	if m == methodToken {
		if token == "" {
			var err error
			if token, err = s.readToken(ctx); err != nil {
				return signInResult{}, err
			}
		}
		req.Token = token
	}
	s.e.Printf("Signing in...")
	gctx, end := s.guard(ctx)
	srv := b.Server()
	ar, err := b.Auth(gctx, req)
	end()
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) {
			return signInResult{}, errors.New("the server refused the sign-in: " + pe.Message)
		}
		return signInResult{}, err
	}
	if ar.You == nil || ar.You.UserID == "" {
		return signInResult{}, errors.New("the server's sign-in result has no identity") // N42
	}
	return signInResult{you: *ar.You, token: ar.Token, server: srv, m: m, given: token}, nil
}

// readToken is the token prompt (docs/DESIGN.md §7.2 row 7): raw mode, no
// echo, so the token stays out of the pane's scrollback. A paste may wrap;
// the paste reader drops the line breaks of the wrap.
func (s *pageSignIn) readToken(ctx context.Context) (string, error) {
	prompt := sanitize.Line("Token (not shown) > ")
	s.e.Prompt(prompt)
	var pr auth.PasteReader
	quiet := time.NewTimer(time.Hour)
	quiet.Stop()
	defer quiet.Stop()
	for {
		var quietC <-chan time.Time
		if pr.Pending() {
			quietC = quiet.C
		}
		var st auth.PasteStatus
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-quietC:
			st = pr.Timeout()
		case b, ok := <-s.keys:
			if !ok {
				st = pr.End()
				if pr.Text() == "" {
					s.newline()
					return "", errCancelled
				}
				break
			}
			_, st = pr.Feed(b) // never echoed
			if pr.Pending() {
				quiet.Reset(auth.QuietTime)
			}
		}
		switch st {
		case auth.Cancelled:
			s.newline()
			return "", errCancelled
		case auth.Reading:
			continue
		}
		t := pr.Text()
		pr.Reset()
		s.newline()
		if t == "" {
			s.e.Prompt(prompt)
			continue
		}
		if len(t) > maxToken {
			return "", errors.New("the token is too long")
		}
		return t, nil
	}
}

// signInStored signs b in with the stored account, for adding a passkey to
// it (docs/DESIGN.md §7.2 "Adding a passkey to an account"; §4.10.1: the
// code of an addition works only on a connection signed in to that
// account). The token lock is held while the token is used, and a token
// the server rotates is stored (S-M5).
func (s *pageSignIn) signInStored(ctx context.Context, b *client.Bare) error {
	g, err := auth.Stored(s.store, s.addr).Acquire(ctx)
	if err != nil {
		return err
	}
	defer g.Release()
	a := g.Account()
	ar, err := b.Auth(ctx, proto.Auth{Scheme: "token", Token: a.Token})
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) {
			return errors.New("the stored account could not sign in: " + pe.Message + "; to make a new account with a passkey, log out first (apron-tui logout)")
		}
		return err
	}
	if ar.You == nil || ar.You.UserID == "" {
		return errors.New("the stored account could not sign in: the server's result has no identity") // N42
	}
	s.adding = ar.You.UserID
	return g.Signed(ar.You.UserID, ar.Token, offers(b.Server(), "token"))
}

// addsPasskey reports whether this run adds a passkey to the stored
// account: --register with a stored token account.
func (s *pageSignIn) addsPasskey() bool {
	return s.flags.register && s.stored.Scheme == "token" && s.stored.Token != ""
}

// accountFor is the account to store for a sign-in, and whether there is
// one (docs/DESIGN.md §7.2, §7.3 step 10, §7.6). why says why not.
func accountFor(res signInResult) (a auth.Account, why string) {
	tokenOK := offers(res.server, "token")
	switch res.m {
	case methodToken:
		t := res.token // B.3: the result's own token replaces an invite
		if t == "" {
			t = res.given
		}
		return auth.Account{Scheme: "token", Token: t, UserID: res.you.UserID}, ""
	case methodGuest:
		if res.token != "" && tokenOK { // N47
			return auth.Account{Scheme: "token", Token: res.token, UserID: res.you.UserID}, ""
		}
		// P-M5, D1: the scheme is stored; later runs sign in as a new
		// guest.
		return auth.Account{Scheme: "guest", UserID: res.you.UserID}, ""
	}
	// N53: a page sign-in stores a token, or nothing.
	switch {
	case res.token == "":
		return auth.Account{}, "the server gave no token to sign back in with, so nothing was stored"
	case !tokenOK:
		return auth.Account{}, "the server does not offer token sign-in, so its token cannot sign back in, and nothing was stored"
	}
	return auth.Account{Scheme: "token", Token: res.token, UserID: res.you.UserID}, ""
}

// onlyWayBack reports whether the stored token is the only way back into
// the account (§3.2.1 SHOULD; docs/DESIGN.md §7.2): a guest or token
// sign-in returned it, and the server offers passkeys to add.
func onlyWayBack(res signInResult) bool {
	return (res.m == methodGuest || res.m == methodToken) && res.token != "" &&
		offers(res.server, "token") && slices.Contains(offered(res.server), "webauthn")
}
