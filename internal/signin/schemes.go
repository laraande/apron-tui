package signin

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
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
	pg    *page  // methodPage: the page sign-in this choice begins
}

// options lists the methods that this client can use on srv, in the order
// of docs/DESIGN.md §7.2: the first is what Enter takes, and what a run
// without a terminal takes.
func (s *pageSignIn) options(srv proto.Server) []option {
	var opts []option
	for _, p := range s.pagesFor(srv) {
		o := option{key: 'p', name: "passkey", m: methodPage, pg: &p}
		if p.scheme == "external" {
			o.key, o.name = 'e', "sign-in page"
		}
		o.label, _ = srv.Label(p.scheme)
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
	if s.flags.Register {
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
func (s *pageSignIn) choose(srv proto.Server) (method, error) {
	switch {
	case s.given != "":
		if !offers(srv, "token") {
			return "", errors.New("this server does not offer token sign-in (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodToken, nil
	case s.flags.Guest:
		if !offers(srv, "guest") {
			return "", errors.New("this server does not offer guest sign-in (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		return methodGuest, nil
	case s.flags.Register:
		if !offers(srv, "webauthn") {
			return "", errors.New("this server offers no passkeys (it offers " + strings.Join(offered(srv), ", ") + ")")
		}
		if s.addsPasskey() && !offers(srv, "token") {
			return "", errors.New("this server does not offer token sign-in, so the stored account cannot be signed in to, to add a passkey")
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
		// Without a question, a page sign-in falls through its rows
		// (docs/DESIGN.md §7.2 rows 3–5).
		return opts[0].m, nil
	}
	ctx, err := s.in.enter(stepChoose)
	if err != nil {
		return "", err
	}
	m, err := s.ask(ctx, opts)
	if err := s.in.leavePrompt(err); err != nil {
		return "", err
	}
	return m, nil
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
			s.newline() // the prompt's line
			return "", ctx.Err()
		case k, ok = <-s.keys:
		}
		if !ok {
			s.newline()
			return "", ErrCancelled
		}
		key := strings.ToLower(strings.TrimRight(string(k), "\r\n"))
		switch {
		case isCancelKey(k):
			s.newline()
			return "", ErrCancelled
		case key == "" && len(k) > 0:
			s.newline()
			return opts[0].m, nil
		case len(key) == 1:
			for _, o := range opts {
				if key[0] == o.key {
					s.newline()
					// A page picked by hand is begun alone: it does not
					// fall through to one the user did not choose. Enter
					// falls through, as the table does.
					s.only = o.pg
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
func (s *pageSignIn) direct(b *client.Bare, m method, token string) (signInResult, error) {
	req := proto.Auth{Scheme: string(m), Name: s.flags.Name}
	if m == methodToken {
		req.Token = token
	}
	st := stepDirect
	if s.sendsStored(req) {
		st = stepDirectStored
	}
	gctx, err := s.in.enter(st)
	if err != nil {
		return signInResult{}, err
	}
	s.e.Printf("Signing in...")
	srv := b.Server()
	ar, sent, current, err := s.directAuth(gctx, b, req)
	signedIn := err == nil && ar.You != nil && ar.You.UserID != ""
	res := signInResult{token: ar.Token, server: srv, m: m, given: sent, current: current}
	if signedIn {
		res.you = *ar.You
	}
	if lerr := s.in.leave(signedIn, signedIn && onlyCopy(res)); lerr != nil {
		return signInResult{}, lerr
	}
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) {
			return signInResult{}, errors.New("the server refused the sign-in: " + pe.Message)
		}
		return signInResult{}, err
	}
	if !signedIn {
		return signInResult{}, errors.New("the server's sign-in result has no identity") // N42
	}
	return res, nil
}

// sendsStored reports a sign-in with the stored token.
func (s *pageSignIn) sendsStored(req proto.Auth) bool {
	return req.Scheme == "token" && s.stored.Token != "" && req.Token == s.stored.Token
}

// directAuth sends req and returns the token it sent. A token that is the
// stored one is used under the token lock (docs/DESIGN.md §7.6; S-M5):
// when another process rotated the same user's token meanwhile, the
// current one is sent, and a token the server rotates is stored before the
// lock is released. Another user's account, or none, stored meanwhile is
// not used: the given token is sent as it is. A new token that cannot be
// saved is noted in s.tokenLost, for signIn to name, as signInStored's is.
//
// current: when the lock was released the store held this sign-in's account
// and token, so finishLogin saves nothing. A second save would write over a
// token that another process stored since, with one that the server may have
// replaced (§3.2.1). It is false for a new token that was not saved here (the
// server offers token sign-in no more).
func (s *pageSignIn) directAuth(ctx context.Context, b *client.Bare, req proto.Auth) (ar proto.AuthResult, sent string, current bool, err error) {
	if !s.sendsStored(req) {
		ar, err = b.Auth(ctx, req)
		return ar, req.Token, false, err
	}
	h, err := s.store.Lock(ctx, s.addr)
	if err != nil {
		return proto.AuthResult{}, "", false, err
	}
	defer h.Unlock()
	cur, ok, err := h.Load()
	if err != nil {
		return proto.AuthResult{}, "", false, err
	}
	same := ok && cur.Scheme == "token" && cur.Token != "" && cur.UserID == s.stored.UserID
	if same {
		req.Token = cur.Token
	}
	ar, err = b.Auth(ctx, req)
	if err != nil || !same || ar.You == nil || ar.You.UserID != cur.UserID {
		return ar, req.Token, false, err
	}
	switch {
	case ar.Token != "" && offers(b.Server(), "token"):
		cur.Token = ar.Token
		release := s.holdSave()
		defer release()
		err = h.SaveChecked(cur)
		s.noteLost(err, req.Token, ar.Token, true)
		current = err == nil
	case ar.Token == "" || ar.Token == req.Token:
		current = h.Stores(cur)
	}
	return ar, req.Token, current, err
}

// noteLost notes, after the save of the stored sign-in's result, a token
// that is lost with a failed save: one that is new (N49: apron-go repeats
// the one sent) and that would have been kept (N47, offered). The server
// may reject the one sent (§3.2.1;
// docs/briefs/fix-register-unsaved-token.md, F1 to F3). After a lost lock
// the stored account was removed or replaced, so nothing is said of it.
func (s *pageSignIn) noteLost(err error, sent, got string, offered bool) {
	s.tokenLost = err != nil && !errors.Is(err, auth.ErrLockLost) &&
		offered && got != "" && got != sent
	if s.env.AfterStoredSave != nil {
		s.env.AfterStoredSave()
	}
}

// readToken is the token prompt (docs/DESIGN.md §7.2 row 7): raw mode, no
// echo, so the token stays out of the pane's scrollback. A paste may wrap;
// the paste reader drops the line breaks of the wrap.
func (s *pageSignIn) readToken() (string, error) {
	ctx, err := s.in.enter(stepToken)
	if err != nil {
		return "", err
	}
	t, err := PromptToken(ctx, s.keys, s.e, s.newline)
	if errors.Is(err, context.Canceled) {
		s.newline() // PromptToken leaves the prompt's line at ctx's end alone
	}
	if err := s.in.leavePrompt(err); err != nil {
		return "", err
	}
	return t, nil
}

// PromptToken is the token prompt's loop, shared by login and tail: it
// reads keys (raw mode, bracketed paste) until a token is complete, asking
// again for one the prompt refuses. newline ends the prompt's line. Ctrl+C,
// Ctrl+D, Esc, or the end of keys with nothing typed returns ErrCancelled.
func PromptToken(ctx context.Context, keys <-chan []byte, e *out.Printer, newline func()) (string, error) {
	prompt := sanitize.Line("Token (not shown) > ")
	e.Prompt(prompt)
	in := newPasteInput(keys)
	defer in.stop()
	nonASCII := false // the paste reader drops such bytes: say so instead
	for {
		var (
			t  string
			ev pasteEvent
		)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-in.quietC():
			t, ev = in.quietDone()
		case b, ok := <-in.input():
			nonASCII = nonASCII || bytes.ContainsFunc(b, func(r rune) bool { return r >= 0x80 })
			_, t, ev = in.read(b, ok) // never echoed
		}
		switch ev {
		case pasteReading:
			continue
		case pasteCancelled, pasteEnded:
			newline()
			return "", ErrCancelled
		}
		newline()
		bad := nonASCII
		nonASCII = false
		switch {
		case t == "":
		case len(t) > auth.MaxPaste:
			e.Printf("the token is too long for this prompt; give it with --token-stdin < file")
		case bad:
			e.Printf("this prompt takes only printable ASCII; give the token with --token-stdin < file")
		case !ValidToken(t):
			e.Printf("the token holds control characters")
		default:
			return t, nil
		}
		e.Prompt(prompt)
	}
}

// signInStored signs b in with the stored account, for adding a passkey to
// it (docs/DESIGN.md §7.2 "Adding a passkey to an account"; §4.10.1: the
// code of an addition works only on a connection signed in to that
// account). The token lock is held while the token is used, and a token
// the server rotates is stored (S-M5). A new token that cannot be saved is
// noted in s.tokenLost, for signIn to name.
func (s *pageSignIn) signInStored(ctx context.Context, b *client.Bare) error {
	g, err := auth.Stored(s.store, s.addr).Acquire(ctx)
	if err != nil {
		return err
	}
	defer g.Release()
	a := g.Account()
	switch {
	case a.Scheme != "token" || a.Token == "":
		// Changed by another process since the start.
		return errors.New("the stored account has no token any more, so a passkey cannot be added to it")
	case !offers(b.Server(), "token"):
		return errors.New("this server does not offer token sign-in, so the stored account cannot be signed in to, to add a passkey")
	}
	ar, err := b.Auth(ctx, proto.Auth{Scheme: "token", Token: a.Token})
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) {
			msg := "the stored account could not sign in: " + pe.Message
			if pe.Code == proto.CodeDenied {
				msg += "; to make a new account with a passkey, log out first (apron-tui logout)"
			}
			return errors.New(msg)
		}
		return err
	}
	if ar.You == nil || ar.You.UserID == "" {
		return errors.New("the stored account could not sign in: the server's result has no identity") // N42
	}
	if s.adding != "" && ar.You.UserID != s.adding {
		// A redial: the stored account changed during the run.
		return errors.New("the stored account is now @" + sanitize.Ident(ar.You.UserID).String() + ", not @" + sanitize.Ident(s.adding).String() + "; nothing was added")
	}
	s.adding = ar.You.UserID
	offered := offers(b.Server(), "token")
	release := s.holdSave()
	defer release()
	err = g.Signed(ar.You.UserID, ar.Token, offered)
	s.noteLost(err, a.Token, ar.Token, offered)
	return err
}

// holdSave keeps signals after the first from killing the process while a
// token that the server may have rotated is saved (docs/DESIGN.md §7.1).
func (s *pageSignIn) holdSave() (release func()) {
	if s.hold == nil {
		return func() {}
	}
	return s.hold()
}

// addsPasskey reports whether this run adds a passkey to the stored
// account: --register with a stored token account.
func (s *pageSignIn) addsPasskey() bool {
	return s.flags.Register && s.stored.Scheme == "token" && s.stored.Token != ""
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
	// N59: a passkey sign-in or registration shows that the account has a
	// passkey.
	return auth.Account{Scheme: "token", Token: res.token, UserID: res.you.UserID, Passkey: res.pg.scheme == "webauthn"}, ""
}

// onlyCopy reports a sign-in whose result holds a token that may be the only
// way back into the account (N55): a guest's, or a new one of a token
// sign-in.
func onlyCopy(res signInResult) bool {
	a, _ := accountFor(res)
	return a.Token != "" && (res.m == methodGuest || res.m == methodToken && res.token != "")
}

// wayBack is what login can say about the token it stored (§3.2.1
// SHOULD; docs/DESIGN.md §7.2).
type wayBack int

const (
	wayBackNone  wayBack = iota
	wayBackSure          // a guest's token: nothing else signs back in
	wayBackMaybe         // N55: a token result may be a rotation
)

// onlyWayBack says whether the stored token may be the only way back into
// the account: a guest or token sign-in returned it, on a server that
// offers passkeys to add. A token sign-in of the stored user is a
// rotation (N55), and gets no hint.
func onlyWayBack(res signInResult, stored auth.Account) wayBack {
	if res.token == "" || !offers(res.server, "token") || !offers(res.server, "webauthn") {
		return wayBackNone
	}
	switch {
	case res.m == methodGuest:
		return wayBackSure
	case res.m == methodToken && stored.UserID != res.you.UserID:
		return wayBackMaybe
	}
	return wayBackNone
}
