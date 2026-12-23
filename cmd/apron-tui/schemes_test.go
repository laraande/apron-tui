package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const guestServer = `{"apron":10,"auth":["webauthn","guest"]}`

// checkServerAdded: login added the server to servers.toml (UX-1).
func checkServerAdded(t *testing.T, r *loginRun, addr string) {
	t.Helper()
	cfg, err := config.Load(r.cfgDir)
	if err != nil || len(cfg.Servers) != 1 || cfg.Servers[0].Address != addr {
		t.Errorf("servers.toml: %+v, %v", cfg.Servers, err)
	}
}

func checkOut(t *testing.T, r *loginRun, want ...string) {
	t.Helper()
	for _, sub := range want {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("output lacks %q:\n%s", sub, r.stderr.String())
		}
	}
}

// P-M5, D1: login --guest stores the scheme, and says that a guest has no
// way back.
func TestLoginGuest(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--guest", "--name", "Ada", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "guest" || p.Name != "Ada" || p.Token != "" || p.Step != "" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"g1","name":"Ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	a, ok := storedAccount(t, r.stateDir, srv.URL)
	if !ok || a.Scheme != "guest" || a.Token != "" || a.UserID != "g1" {
		t.Errorf("stored %+v, %v", a, ok)
	}
	checkServerAdded(t, r, srv.URL)
	checkOut(t, r, "Signed in as Ada (@g1).", "Stored as a guest", "each later run signs in as a new guest")
	if strings.Contains(r.stderr.String(), "only way back") {
		t.Error("a guest without a token has no token to name")
	}
}

// §3.2.1 SHOULD: a guest whose result has a token, on a server that
// offers passkeys, is told that the token is the only way back.
func TestLoginGuestWithTokenOnlyWayBack(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g2"},"token":"st_G2"}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	a, _ := storedAccount(t, r.stateDir, srv.URL)
	if a.Scheme != "token" || a.Token != "st_G2" || a.UserID != "g2" {
		t.Errorf("stored %+v", a)
	}
	checkOut(t, r, "This token is the only way back into this account. Add a passkey with: apron-tui login --register "+srv.URL)
}

// N47: a guest's token from a server without token sign-in is not kept:
// the guest scheme is.
func TestN47_GuestTokenNotOfferedKeepsGuest(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g3"},"token":"st_G3"}`)
	r.wait(t)
	if a, _ := storedAccount(t, r.stateDir, srv.URL); a.Scheme != "guest" || a.Token != "" {
		t.Errorf("stored %+v", a)
	}
}

// docs/DESIGN.md §7.2 row 1: --token signs in with the token; nothing is
// begun. The token itself is never printed.
func TestLoginToken(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token", "st_DEVICE", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "token" || p.Token != "st_DEVICE" || p.Step != "" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	a, _ := storedAccount(t, r.stateDir, srv.URL)
	if a.Scheme != "token" || a.Token != "st_DEVICE" || a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
	checkServerAdded(t, r, srv.URL)
	if strings.Contains(r.stderr.String(), "st_DEVICE") || strings.Contains(r.stderr.String(), "only way back") {
		t.Errorf("output:\n%s", r.stderr.String())
	}
}

// B.3: an invite token's result carries the account's own token, which is
// stored instead of the invite; it is the only way back.
func TestLoginTokenInvite(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{noTTY: true}, "--token-stdin", srv.URL)
	r.term.typeKeys(t, "inv_ONCE\n")
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Token != "inv_ONCE" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"bea"},"token":"st_BEA"}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, r.stateDir, srv.URL); a.Token != "st_BEA" || a.UserID != "bea" {
		t.Errorf("stored %+v", a)
	}
	// N55: a token result may be a rotation; the hint is conditional.
	checkOut(t, r, "If this token is the only way back into this account, add a passkey with: apron-tui login --register "+srv.URL)
}

// docs/DESIGN.md §7.2 row 7: on a terminal, --token-stdin asks for the
// token, and the typed token is not echoed. A wrapped paste is one token.
func TestLoginTokenPrompt(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token-stdin", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	waitFor(t, r.stderr, "Token (not shown) > ")
	r.term.typeKeys(t, "\x1b[200~st_SEC\r\nRET\x1b[201~")
	f, p := expectAuth(t, c)
	if p.Scheme != "token" || p.Token != "st_SECRET" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if strings.Contains(r.stderr.String(), "st_SEC") || strings.Contains(r.stderr.String(), "RET") {
		t.Errorf("the token was echoed:\n%s", r.stderr.String())
	}
	if r.term.raw.Load() {
		t.Error("the terminal was left in raw mode")
	}
}

// The token prompt cancels like every prompt (V-UX-1), and Enter alone asks
// again.
func TestLoginTokenPromptCancel(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token-stdin", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	waitFor(t, r.stderr, "Token (not shown) > ")
	r.term.typeKeys(t, "\r")
	r.term.typeKeys(t, "abc\x03")
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed()
	if _, ok := storedAccount(t, r.stateDir, srv.URL); ok {
		t.Error("an account was stored")
	}
}

// docs/DESIGN.md §7.2: $APRON_TOKEN is used and named; a flag beats it.
func TestLoginAPRONToken(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{env: map[string]string{"APRON_TOKEN": "st_ENV"}}, srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "token" || p.Token != "st_ENV" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "login: signing in with $APRON_TOKEN")

	srv2 := fakeserver.Start(t)
	r2 := startLogin(t, loginOpts{env: map[string]string{"APRON_TOKEN": "st_ENV"}}, "--guest", srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(guestServer)
	f, p = expectAuth(t, c2)
	if p.Scheme != "guest" || p.Token != "" {
		t.Errorf("auth %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"g"}}`)
	r2.wait(t)
}

func TestLoginSchemeFlagErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--guest", "--token", "x"},
		{"--guest", "--token-stdin"},
		{"--register", "--guest"},
		{"--register", "--token", "x"},
		{"--token", "a\x01b"},
	} {
		r := startLogin(t, loginOpts{noTTY: true}, append(args, "chat.example")...)
		if code := r.wait(t); code != 2 {
			t.Errorf("%q: exit %d:\n%s", args, code, r.stderr.String())
		}
	}
	// On a terminal, --token-stdin is the prompt: --guest still conflicts.
	r := startLogin(t, loginOpts{}, "--guest", "--token-stdin", "chat.example")
	if code := r.wait(t); code != 2 {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A scheme the server does not offer is named, with what it offers.
func TestLoginSchemeNotOffered(t *testing.T) {
	for _, tt := range []struct {
		args   []string
		server string
		want   string
	}{
		{[]string{"--guest"}, passkeyServer, "does not offer guest sign-in (it offers webauthn, token)"},
		{[]string{"--token", "x"}, guestServer, "does not offer token sign-in (it offers webauthn, guest)"},
		{[]string{"--register"}, `{"apron":10,"auth":["token","guest"]}`, "offers no passkeys (it offers token, guest)"},
	} {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, append(tt.args, srv.URL)...)
		c := srv.Accept()
		c.SendServer(tt.server)
		if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), tt.want) {
			t.Errorf("%q: exit %d:\n%s", tt.args, code, r.stderr.String())
		}
		c.ExpectClosed() // no auth was sent
	}
}

// V-UX-11: with a passkey and guest both offered and no flag, an
// interactive login asks which; Enter takes the passkey.
func TestLoginAsksScheme(t *testing.T) {
	t.Run("g", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		waitFor(t, r.stderr, "Sign in with: [p] passkey  [g] guest\r\n")
		waitFor(t, r.stderr, "Enter = passkey > ")
		r.term.typeKeys(t, "x") // not an answer: asked again
		r.term.typeKeys(t, "G")
		f, p := expectAuth(t, c)
		if p.Scheme != "guest" {
			t.Errorf("auth %s", f.Params)
		}
		c.Reply(f.ID, `{"you":{"user_id":"g"}}`)
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d:\n%s", code, r.stderr.String())
		}
	})
	t.Run("Enter", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		waitFor(t, r.stderr, "Enter = passkey > ")
		r.term.typeKeys(t, "\r")
		f, p := expectAuth(t, c)
		if p.Scheme != "webauthn" || p.Step != "begin" {
			t.Errorf("auth %s", f.Params)
		}
		r.term.typeKeys(t, "\x03")
		r.wait(t)
	})
	t.Run("t", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"],"labels":{"token":"Device token"}}`)
		waitFor(t, r.stderr, "Sign in with: [p] passkey  [g] guest  [t] token (Device token)")
		r.term.typeKeys(t, "t")
		waitFor(t, r.stderr, "Token (not shown) > ")
		r.term.typeKeys(t, "st_T\r")
		f, p := expectAuth(t, c)
		if p.Scheme != "token" || p.Token != "st_T" {
			t.Errorf("auth %s", f.Params)
		}
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d:\n%s", code, r.stderr.String())
		}
	})
	t.Run("Ctrl+C", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		waitFor(t, r.stderr, "Enter = passkey > ")
		r.term.typeKeys(t, "\x03")
		if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
		c.ExpectClosed()
	})
}

// V-UX-11: without a terminal, the table decides alone: the passkey.
func TestLoginNoTerminalTakesPasskey(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{noTTY: true}, srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" || p.Action != "login" {
		t.Errorf("auth %s", f.Params)
	}
	if strings.Contains(r.stderr.String(), "Enter = ") {
		t.Error("asked without a terminal")
	}
	r.term.w.Close()
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	r.cancel()
	r.wait(t)
}

// docs/DESIGN.md §7.2 rows 2 and 7: the one usable scheme is taken without
// a question: guest, or the token prompt. Without a terminal, a token-only
// server needs --token-stdin.
func TestLoginOneScheme(t *testing.T) {
	t.Run("guest", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["guest"]}`)
		f, p := expectAuth(t, c)
		if p.Scheme != "guest" {
			t.Errorf("auth %s", f.Params)
		}
		c.Reply(f.ID, `{"you":{"user_id":"g"}}`)
		if code := r.wait(t); code != 0 || strings.Contains(r.stderr.String(), "Enter = ") {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
	})
	t.Run("token", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["token"]}`)
		waitFor(t, r.stderr, "Token (not shown) > ")
		r.term.typeKeys(t, "st_ONLY\r")
		f, p := expectAuth(t, c)
		if p.Token != "st_ONLY" {
			t.Errorf("auth %s", f.Params)
		}
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d:\n%s", code, r.stderr.String())
		}
	})
	t.Run("token without a terminal", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{noTTY: true}, srv.URL)
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["token"]}`)
		if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "give the token with --token-stdin") {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
	})
}

// P-m6, N56: --register makes a new account with a passkey when none is
// stored: the register page on a bare connection, also when webauthn is
// only in server.auth.
func TestN56_RegisterWithWebauthnInAuth(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" || p.Action != "register" || p.Step != "begin" || p.Token != "" {
		t.Fatalf("first auth %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	f, p = expectAuth(t, c)
	if p.Action != "register" || p.Step != "finish" || p.Code != "C" {
		t.Errorf("finish %s", f.Params)
	}
	c.Reply(f.ID, adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, r.stateDir, srv.URL); a.Token != "st_ADA_TOKEN" {
		t.Errorf("stored %+v", a)
	}
}

// docs/DESIGN.md §7.2 "Adding a passkey to an account" (§4.10.1): with a
// token account stored, --register signs in with it first, then registers
// on that connection. A token the server rotates is stored (S-M5).
func TestN48_AddPasskeySendsNoName(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_OLD", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", "--name", "Other", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "token" || p.Token != "st_OLD" || p.Name != "" {
		t.Fatalf("first auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_NEW"}`)
	f, p = expectAuth(t, c)
	// N48: no name on an addition, which could rename the account.
	if p.Scheme != "webauthn" || p.Action != "register" || p.Step != "begin" || p.Name != "" {
		t.Fatalf("second auth %s", f.Params)
	}
	waitFor(t, r.stderr, "Adding a passkey to @ada (the stored account).")
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	f, p = expectAuth(t, c)
	if p.Action != "register" || p.Step != "finish" || p.Name != "" {
		t.Errorf("finish %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "Added a passkey to @ada.")
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_NEW" || a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
}

// The addition's finish after a lost connection: the new connection signs
// in with the stored token first, then finishes (§4.10.1).
func TestN57_AddRedialSignsInFirst(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	c.Close()
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	f, p := expectAuth(t, c2)
	if p.Scheme != "token" || p.Token != "st_ADA" {
		t.Fatalf("first auth on the new connection %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, p = expectAuth(t, c2)
	if p.Action != "register" || p.Step != "finish" {
		t.Fatalf("finish %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	// A token the finish returned replaces the stored one.
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA2" || a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
}

// A stored token that the server denies cannot have a passkey added: login
// says how to make a new account instead.
func TestLoginRegisterStoredDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_OLD", UserID: "ada"})
	before, _ := os.ReadFile(path)
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.ReplyError(f.ID, -32001, "Token revoked")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkOut(t, r, "the stored account could not sign in: Token revoked", "apron-tui logout")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account changed")
	}
}

// The finish of an addition that signs in someone else changes nothing.
func TestN57_AddFinishOtherUserChangesNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	before, _ := os.ReadFile(path)
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"mallory"},"token":"st_M"}`)
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkOut(t, r, "the server signed in @mallory, not @ada", "a passkey may have been made for @mallory")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account changed")
	}
}

// A token or guest sign-in that the server refuses stores nothing; N42: a
// result without an identity authenticated nothing.
func TestN42_LoginDirectRefused(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token", "st_BAD", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.ReplyError(f.ID, -32001, "Unknown token")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkOut(t, r, "the server refused the sign-in: Unknown token")
	checkNothingStored(t, r, srv.URL)

	// N42: a result without an identity.
	srv2 := fakeserver.Start(t)
	r2 := startLogin(t, loginOpts{}, "--guest", srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(guestServer)
	f, _ = expectAuth(t, c2)
	c2.Reply(f.ID, `{}`)
	if code := r2.wait(t); code != 1 || !strings.Contains(r2.stderr.String(), "has no identity") {
		t.Errorf("exit %d:\n%s", code, r2.stderr.String())
	}
}

// docs/DESIGN.md §7.2: an empty --token is an error; read as no token, it
// would sign in with $APRON_TOKEN as someone else.
func TestLoginEmptyTokenFlag(t *testing.T) {
	r := startLogin(t, loginOpts{noTTY: true, env: map[string]string{"APRON_TOKEN": "st_OTHER"}}, "--token", "", "chat.example")
	if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), "login: --token is empty") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A stored guest without a token has nothing to lose: a new guest
// replaces it without a question, also without a terminal.
func TestLoginGuestReplacesGuest(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "guest", UserID: "g1"})
	r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g2"}}`)
	if code := r.wait(t); code != 0 || strings.Contains(r.stderr.String(), "--replace") {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.UserID != "g2" || a.Scheme != "guest" {
		t.Errorf("stored %+v", a)
	}
}

// Without a terminal and --replace, a guest could not replace a stored
// account: login refuses before it makes one.
func TestLoginGuestNoTerminalStoredRefused(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, "--guest", srv.URL)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "--replace") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	if n := srv.Hits(); n != 0 {
		t.Errorf("%d connections: a guest may have been made", n)
	}
}

// A kept stored account loses a new account's token: login says so.
func TestLoginKeptLosesToken(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"g5"},"token":"st_G5"}`)
	waitFor(t, r.stderr, "Replace it with @g5? [y/N] ")
	r.term.typeKeys(t, "n")
	r.wait(t)
	checkOut(t, r, "the token of @g5 was not stored")
}

// The connection that waited through the question is replaced when it
// died meanwhile.
func TestLoginRedialsAfterQuestion(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	waitFor(t, r.stderr, "Enter = passkey > ")
	c.Close()
	time.Sleep(100 * time.Millisecond)
	r.term.typeKeys(t, "g")
	c2 := srv.Accept()
	c2.SendServer(guestServer)
	f, p := expectAuth(t, c2)
	if p.Scheme != "guest" {
		t.Errorf("auth %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"g"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// The token prompt refuses what it would change: a token longer than the
// paste limit, or one with bytes other than printable ASCII. It asks again.
func TestLoginTokenPromptRefuses(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token-stdin", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	waitFor(t, r.stderr, "Token (not shown) > ")
	r.term.typeKeys(t, "\x1b[200~"+strings.Repeat("a", auth.MaxPaste+10)+"\x1b[201~")
	waitFor(t, r.stderr, "the token is too long for this prompt")
	r.term.typeKeys(t, "t\u00f6k\r")
	waitFor(t, r.stderr, "only printable ASCII")
	r.term.typeKeys(t, "st_OK\r")
	f, p := expectAuth(t, c)
	if p.Token != "st_OK" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// N55: a token sign-in of the stored user whose result rotates the token
// is not told that the token is the only way back.
func TestN55_RotationNoHint(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_A", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--token", "st_A", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	// S-M5: the stored token is used under the token lock.
	if busy, err := auth.NewStore(sd).Busy(srv.URL); err != nil || !busy {
		t.Errorf("the token lock is not held during the auth: %v, %v", busy, err)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_A2"}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if strings.Contains(r.stderr.String(), "only way back") {
		t.Errorf("output:\n%s", r.stderr.String())
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_A2" {
		t.Errorf("stored %+v", a)
	}
}

// --register adds to the stored account: without a terminal there is no
// replace warning, since nothing is replaced.
func TestLoginRegisterNoTerminalNoWarning(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	r.link(t, 1)
	r.cancel()
	r.wait(t)
	if strings.Contains(r.stderr.String(), "--replace") {
		t.Errorf("output:\n%s", r.stderr.String())
	}
}

// Only denied gets the advice to log out; other errors are shown as they
// are. A stored token on a server without token sign-in is not sent.
func TestLoginRegisterStoredErrors(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.ReplyError(f.ID, -32603, "database down")
	r.wait(t)
	if out := r.stderr.String(); !strings.Contains(out, "database down") || strings.Contains(out, "logout") {
		t.Errorf("output:\n%s", out)
	}

	srv2 := fakeserver.Start(t)
	sd2, _ := storeAccount(t, srv2.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r2 := startLogin(t, loginOpts{stateDir: sd2}, "--register", srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	if code := r2.wait(t); code != 1 || !strings.Contains(r2.stderr.String(), "does not offer token sign-in") {
		t.Errorf("exit %d:\n%s", code, r2.stderr.String())
	}
	c2.ExpectClosed() // the token was not sent
}

// docs/DESIGN.md §7.7: a file of a newer apron-tui written while login
// --register's stored sign-in waits for its reply is not written over;
// login stops with the newer-file error, and the file keeps its bytes.
func TestLoginRegisterStoredNewerFileMeanwhile(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c) // sent after Acquire
	const newer = `{"version": 2, "scheme": "token", "token": "st_ADA", "user_id": "ada"}`
	if err := persist.WritePrivate(path, []byte(newer)); err != nil {
		t.Fatal(err)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "newer apron-tui (version 2); update apron-tui") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	if b, _ := os.ReadFile(path); string(b) != newer {
		t.Errorf("the newer file was changed: %s", b)
	}
}

// docs/briefs/fix-register-unsaved-token.md: a token the server rotated in
// the stored sign-in's reply, which could not be saved, is lost at exit
// (§3.2.1: the server may reject the one it replaced), so login says so
// after its error: at the first sign-in, and at the one a redial makes.
func TestLoginRegisterSaysRotatedTokenLost(t *testing.T) {
	const newer = `{"version": 2, "scheme": "token", "token": "st_ADA", "user_id": "ada"}`
	for _, redial := range []bool{false, true} {
		name := "first sign-in"
		if redial {
			name = "redial"
		}
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			lost := "The server issued a new token, which could not be saved; the stored one may no longer work. If it is refused, sign in again with apron-tui login " + srv.URL + "; if the token was the only way back into the account, the account cannot be signed in to again.\n"
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
			r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			if redial {
				c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
				f, _ = expectAuth(t, c)
				c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
				q := r.link(t, 1)
				c.Close()
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				c = srv.Accept()
				c.SendServer(passkeyServer)
				f, _ = expectAuth(t, c)
			}
			// The auth was sent under the token lock, after the store was
			// read: only the save meets this file.
			if err := persist.WritePrivate(path, []byte(newer)); err != nil {
				t.Fatal(err)
			}
			c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
			code := r.wait(t)
			got := r.stderr.String()
			_, after, ok := strings.Cut(got, "newer apron-tui (version 2); update apron-tui")
			if code != 1 || !ok {
				t.Fatalf("exit %d, want 1 and the newer-file error:\n%s", code, got)
			}
			if !strings.Contains(after, "\n"+lost) {
				t.Errorf("no line after the error that the new token was lost:\n%s", got)
			}
			if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
				t.Errorf("a token was printed:\n%s", all)
			}
		})
	}
}

// lostTokenLine is what login says after the line that ends a run which
// lost a new token (docs/briefs/fix-register-unsaved-token.md, F1), with
// addr as a command to copy shows it.
func lostTokenLine(addr string) string {
	return "The server issued a new token, which could not be saved; the stored one may no longer work. If it is refused, sign in again with apron-tui login " + addr + "; if the token was the only way back into the account, the account cannot be signed in to again.\n"
}

// printedLines is what r wrote to stderr, with raw mode's line ends and the
// bracketed paste's end taken out.
func printedLines(r *loginRun) string {
	return strings.ReplaceAll(strings.ReplaceAll(r.stderr.String(), "\x1b[?2004l", ""), "\r\n", "\n")
}

// registerStored starts login --register on ada's stored token account and
// returns at the stored sign-in's auth: the first one's, or with redial the
// one on the new connection for the finish. The auth was sent under the
// token lock, after the store was read, so what the caller changes now is
// met by the save. The address is the server's url with query, "" for none.
func registerStored(t *testing.T, opts loginOpts, query string, redial bool) (r *loginRun, c *fakeserver.Conn, f fakeserver.Frame, path, url string) {
	t.Helper()
	srv := fakeserver.Start(t)
	opts.stateDir, path = storeAccount(t, srv.URL+query, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r = startLogin(t, opts, "--register", srv.URL+query)
	c = srv.Accept()
	c.SendServer(passkeyServer)
	f, _ = expectAuth(t, c)
	if redial {
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		f, _ = expectAuth(t, c)
		c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
		q := r.link(t, 1)
		c.Close()
		r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
		c = srv.Accept()
		c.SendServer(passkeyServer)
		f, _ = expectAuth(t, c)
	}
	return r, c, f, path, srv.URL
}

// writeNewer puts an account file of a newer apron-tui at path, which a
// save does not write over (docs/DESIGN.md §7.7).
func writeNewer(t *testing.T, path string) {
	t.Helper()
	const newer = `{"version": 2, "scheme": "token", "token": "st_ADA", "user_id": "ada"}`
	if err := persist.WritePrivate(path, []byte(newer)); err != nil {
		t.Fatal(err)
	}
}

// docs/briefs/fix-register-unsaved-token.md, F1: a write that fails for
// another reason than a newer file loses the new token too.
func TestLoginRegisterSaysRotatedTokenLostOnWriteError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory")
	}
	r, c, f, path, url := registerStored(t, loginOpts{}, "", false)
	dir := filepath.Dir(path)
	restoreMode(t, dir, 0o700)
	mustChmod(t, dir, 0o500)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	code := r.wait(t)
	got := printedLines(r)
	_, after, ok := strings.Cut(got, "login: ")
	if code != 1 || !ok || !strings.Contains(after, "permission denied") || !strings.HasSuffix(after, "\n"+lostTokenLine(url)) {
		t.Errorf("exit %d, want the write's error, then the line:\n%s", code, got)
	}
	if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
		t.Errorf("a token was printed:\n%s", all)
	}
}

// docs/briefs/fix-register-unsaved-token.md, F2: with no new token a failed
// save prints its error alone: the reply holds none, or repeats the one sent
// (N49), or the server offered token no more when the reply was read (N47).
// Each reply names another user than the stored one, so that the save gets
// as far as the newer file.
func TestLoginRegisterNoNewTokenNoLostLine(t *testing.T) {
	for _, tt := range []struct {
		name, server, reply string
	}{
		{"no token", "", `{"you":{"user_id":"bob"}}`},
		{"the token sent", "", `{"you":{"user_id":"bob"},"token":"st_ADA"}`},
		{"token not offered", `{"apron":10,"auth":["webauthn"]}`, `{"you":{"user_id":"bob"},"token":"st_ADA2"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, c, f, path, _ := registerStored(t, loginOpts{}, "", false)
			writeNewer(t, path)
			if tt.server != "" {
				c.SendServer(tt.server)
			}
			c.Reply(f.ID, tt.reply)
			code := r.wait(t)
			got := printedLines(r)
			if code != 1 || !strings.HasSuffix(got, "newer apron-tui (version 2); update apron-tui to use it\n") {
				t.Errorf("exit %d, want the newer-file error last:\n%s", code, got)
			}
			if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
				t.Errorf("a token was printed:\n%s", all)
			}
		})
	}
}

// docs/briefs/fix-register-unsaved-token.md, F3: after a lost lock the
// stored account was removed or replaced, so nothing is said of it.
func TestLoginRegisterLostLockNoLostLine(t *testing.T) {
	r, c, f, path, _ := registerStored(t, loginOpts{}, "", false)
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	code := r.wait(t)
	got := printedLines(r)
	if code != 1 || !strings.HasSuffix(got, "login: "+auth.ErrLockLost.Error()+"\n") {
		t.Errorf("exit %d, want the lost lock's error last:\n%s", code, got)
	}
	if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
		t.Errorf("a token was printed:\n%s", all)
	}
}

// docs/briefs/fix-register-unsaved-token.md, F4: a run cancelled as the save
// failed says that the new token was lost after "sign-in cancelled"; with no
// new token it says nothing more. The cancel, a signal or a cancel key,
// comes once the save was tried.
func TestLoginRegisterCancelledSaysRotatedTokenLost(t *testing.T) {
	for _, tt := range []struct {
		name   string
		key    bool // a cancel key, not a signal
		redial bool
		reply  string
		lost   bool
	}{
		{"first sign-in", false, false, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`, true},
		{"redial", false, true, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`, true},
		{"no new token", false, false, `{"you":{"user_id":"bob"}}`, false},
		{"first sign-in, key", true, false, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`, true},
		{"redial, key", true, true, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`, true},
		{"no new token, key", true, false, `{"you":{"user_id":"bob"}}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var r *loginRun
			var armed atomic.Bool
			opts := loginOpts{afterStoredSave: func() {
				switch {
				case !armed.Load():
				case !tt.key:
					r.cancel() // SIGINT
				default:
					// The guard still reads the keys: it takes this one
					// before the save's error is returned.
					if _, err := r.term.w.Write([]byte("\x03")); err != nil {
						t.Error(err)
						return
					}
					select {
					case <-r.read:
					case <-time.After(10 * time.Second):
						t.Error("no guard read the key")
					}
				}
			}}
			r, c, f, path, url := registerStored(t, opts, "", tt.redial)
			writeNewer(t, path)
			armed.Store(true) // the save that fails, not one before it
			c.Reply(f.ID, tt.reply)
			code := r.wait(t)
			got := printedLines(r)
			want := "sign-in cancelled\n"
			if tt.lost {
				want += lostTokenLine(url)
			}
			if code != 1 || !r.outcome.cancelled || !strings.HasSuffix(got, want) {
				t.Errorf("exit %d, outcome %+v, want %q last:\n%s", code, r.outcome, want, got)
			}
			if all := r.stdout.String() + got; strings.Contains(all, "st_ADA") {
				t.Errorf("a token was printed:\n%s", all)
			}
		})
	}
}

// docs/briefs/fix-register-unsaved-token.md, F1: an address with a query
// shows ?… in its place, and the hidden-query note, once, is the run's last
// line.
func TestLoginRegisterLostTokenHidesAddressQuery(t *testing.T) {
	for _, redial := range []bool{false, true} {
		name := "first sign-in"
		if redial {
			name = "redial"
		}
		t.Run(name, func(t *testing.T) {
			r, c, f, path, url := registerStored(t, loginOpts{}, "?key="+addrSecret, redial)
			writeNewer(t, path)
			c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
			code := r.wait(t)
			got := printedLines(r)
			if code != 1 || !strings.HasSuffix(got, "\n"+lostTokenLine(url+"?…")+queryNote+"\n") {
				t.Errorf("exit %d, want the line, then the note last:\n%s", code, got)
			}
			if n := strings.Count(got, queryNote); n != 1 {
				t.Errorf("the note shows %d times, want once:\n%s", n, got)
			}
			all := r.stdout.String() + r.stderr.String()
			noSecret(t, "login --register", all)
			if strings.Contains(all, "st_ADA") {
				t.Errorf("a token was printed:\n%s", all)
			}
		})
	}
}

// A key and Ctrl+C in one read cancel the question.
func TestLoginAskCancelInRead(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	waitFor(t, r.stderr, "Enter = passkey > ")
	r.term.typeKeys(t, "x\x03")
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed()
}

// N48: login --token --name sends the name (an invite may take it, B.3).
func TestN48_LoginTokenSendsName(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token", "inv_X", "--name", "Bea", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Token != "inv_X" || p.Name != "Bea" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"bea"},"token":"st_B"}`)
	r.wait(t)
}

// N46: token only in server.signup is offered, so --token signs in.
func TestN46_LoginTokenInSignupOnly(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--token", "st_X", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"],"signup":["token"]}`)
	f, p := expectAuth(t, c)
	if p.Scheme != "token" {
		t.Errorf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.2: with a passkey and an external page both offered,
// each is a choice of its own; [e] begins the external page directly.
func TestLoginAsksExternal(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","external","token"],"labels":{"external":"Acme SSO"}}`)
	waitFor(t, r.stderr, "Sign in with: [p] passkey  [e] sign-in page (Acme SSO)  [t] token")
	r.term.typeKeys(t, "e")
	f, p := expectAuth(t, c)
	if p.Scheme != "external" {
		t.Errorf("auth %s", f.Params)
	}
	r.term.typeKeys(t, "\x03")
	r.wait(t)
}

// The stored account changed after login started (another process): a
// rotation of the same user's token is followed, another user's or a
// removed account is not, and the token stored is the one sent.
func TestLoginStoredTokenChangedMeanwhile(t *testing.T) {
	for _, tt := range []struct {
		name     string
		now      *auth.Account // nil: removed
		sent     string
		reply    string
		stored   string
		storedID string
	}{
		{"rotated", &auth.Account{Scheme: "token", Token: "st_A2", UserID: "ada"}, "st_A2", `{"you":{"user_id":"ada"}}`, "st_A2", "ada"},
		{"another user", &auth.Account{Scheme: "token", Token: "st_B", UserID: "bob"}, "st_A", `{"you":{"user_id":"ada"}}`, "", ""},
		{"removed", nil, "st_A", `{"you":{"user_id":"ada"}}`, "st_A", "ada"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_A", UserID: "ada"})
			r := startLogin(t, loginOpts{stateDir: sd}, "--token", "st_A", "--replace", srv.URL)
			c := srv.Accept()
			store := auth.NewStore(sd)
			if tt.now == nil {
				if _, err := store.Remove(srv.URL, true); err != nil {
					t.Fatal(err)
				}
			} else {
				h, err := store.Lock(t.Context(), srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.Save(*tt.now); err != nil {
					t.Error(err) // not Fatal: the lock is still held
				}
				h.Unlock()
			}
			c.SendServer(passkeyServer)
			f, p := expectAuth(t, c)
			if p.Token != tt.sent {
				t.Errorf("sent %q, want %q", p.Token, tt.sent)
			}
			c.Reply(f.ID, tt.reply)
			if code := r.wait(t); code != 0 {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
			if tt.stored != "" {
				if a, _ := storedAccount(t, sd, srv.URL); a.Token != tt.stored || a.UserID != tt.storedID {
					t.Errorf("stored %+v", a)
				}
			}
		})
	}
}

// Without a terminal, a guest that the table picks on its own over another
// stored account is refused before it is made, as with --guest.
func TestLoginChosenGuestNoTerminalRefused(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["guest","token"]}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "--replace") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed() // no guest was made
}

// [p] picked by hand is the passkey alone: it does not fall through to the
// external page, which the user did not choose.
func TestLoginPickedPasskeyNoFallthrough(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","external","token"]}`)
	waitFor(t, r.stderr, "Enter = passkey > ")
	r.term.typeKeys(t, "p")
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" {
		t.Fatalf("auth %s", f.Params)
	}
	c.Reply(f.ID, `{"challenge_id":"ch","public_key":{"rpId":"127.0.0.1"}}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "no page for terminal clients") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// After a redial during the question, the choice is checked against the
// new server frame.
func TestLoginRedialSchemeGone(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(guestServer)
	waitFor(t, r.stderr, "Enter = passkey > ")
	c.Close()
	time.Sleep(100 * time.Millisecond)
	r.term.typeKeys(t, "g")
	c2 := srv.Accept()
	c2.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "does not offer guest sign-in") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c2.ExpectClosed()
}

// reauthError is apron-go's refusal of an addition that needs a recent
// passkey sign-in on the connection (N59).
func reauthError(c *fakeserver.Conn, id string) {
	c.Send(`{"id":"` + id + `","error":{"code":-32001,"message":"Sign in again with a passkey on this connection, then try again","data":{"reauthenticate":true}}}`)
}

// pageRound answers a webauthn begin with the page, and types the redirect
// of link n; it returns the finish's params.
func pageRound(t *testing.T, r *loginRun, c *fakeserver.Conn, srvURL, action string, n int) (fakeserver.Frame, authParams) {
	t.Helper()
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" || p.Action != action || p.Step != "begin" {
		t.Fatalf("begin %d: want webauthn %s, got %s", n, action, f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srvURL)+`"}}`)
	q := r.link(t, n)
	r.term.typeKeys(t, "?code=C"+strconv.Itoa(n)+"&state="+q.Get("state")+"\r")
	f, p = expectAuth(t, c)
	if p.Action != action || p.Step != "finish" {
		t.Fatalf("finish %d: want %s, got %s", n, action, f.Params)
	}
	return f, p
}

// N59: an account that this client signed in to with a passkey has one, so
// an addition starts with a passkey sign-in on the same connection, then
// registers: no passkey is made for an addition the server would refuse.
func TestN59_AddToPasskeyAccountSignsInFirst(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, p := expectAuth(t, c)
	if p.Scheme != "token" {
		t.Fatalf("first auth %s", f.Params)
	}
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "login", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	waitFor(t, r.stderr, "Now the new passkey")
	f, _ = pageRound(t, r, c, srv.URL, "register", 2)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "Added a passkey to @ada.")
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA2" || !a.Passkey {
		t.Errorf("stored %+v", a)
	}
}

// N59: an addition the server refuses with reauthenticate signs in with a
// passkey on the same connection and adds again, once; login warns that
// the browser may keep the first, unused passkey, and remembers that the
// account has a passkey.
func TestN59_AddReauthenticateSignsInAndAddsAgain(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 1)
	reauthError(c, f.ID)
	waitFor(t, r.stderr, "unused passkey")
	f, _ = pageRound(t, r, c, srv.URL, "login", 2)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 3)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "Added a passkey to @ada.")
	if a, _ := storedAccount(t, sd, srv.URL); !a.Passkey || a.Token != "st_ADA" {
		t.Errorf("stored %+v", a)
	}
}

// N59: a second reauthenticate refusal ends the sign-in; it does not loop.
// A passkey sign-in as someone else is refused before anything is added.
func TestN59_AddReauthenticateOnce(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	before, _ := os.ReadFile(path)
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "login", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 2)
	reauthError(c, f.ID)
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkOut(t, r, "the server refused the sign-in: Sign in again with a passkey")
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account changed")
	}

	srv2 := fakeserver.Start(t)
	sd2, path2 := storeAccount(t, srv2.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	before2, _ := os.ReadFile(path2)
	r2 := startLogin(t, loginOpts{stateDir: sd2}, "--register", srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(passkeyServer)
	f, _ = expectAuth(t, c2)
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r2, c2, srv2.URL, "login", 1)
	c2.Reply(f.ID, `{"you":{"user_id":"mallory"},"token":"st_M"}`)
	if code := r2.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkOut(t, r2, "the passkey signed in @mallory, not @ada")
	if after, _ := os.ReadFile(path2); string(after) != string(before2) {
		t.Error("the account changed")
	}
}

// N59: a passkey sign-in stores that the account has a passkey; a token or
// guest sign-in does not.
func TestN59_PasskeySignInRemembered(t *testing.T) {
	for _, c := range []struct {
		res  signInResult
		want bool
	}{
		{signInResult{m: methodPage, pg: page{"webauthn", "login"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, true},
		{signInResult{m: methodPage, pg: page{"webauthn", "register"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, true},
		{signInResult{m: methodPage, pg: page{scheme: "external"}, token: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, false},
		{signInResult{m: methodToken, given: "t", you: proto.User{UserID: "ada"}, server: passkeyServerFrame()}, false},
	} {
		if a, _ := accountFor(c.res); a.Passkey != c.want {
			t.Errorf("%+v: passkey %v, want %v", c.res.pg, a.Passkey, c.want)
		}
	}
}

func passkeyServerFrame() proto.Server {
	return proto.Server{Apron: 10, Auth: []string{"webauthn", "token"}}
}

// N59, §3.2.1 (S-M5): the passkey sign-in's token is stored at once, with
// the note, so a registration that then fails leaves the newest token.
func TestN59_SignInTokenStoredBeforeRegister(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 1)
	reauthError(c, f.ID)
	f, _ = pageRound(t, r, c, srv.URL, "login", 2)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 3)
	c.ReplyError(f.ID, -32001, "No")
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA2" || !a.Passkey || a.UserID != "ada" {
		t.Errorf("stored %+v", a)
	}
}

// N59 (owner's decision): a connection lost after the passkey sign-in
// takes it along; a refusal on the new one brings the passkey sign-in once
// more, there, and the registration again. The redial presents the token
// the passkey sign-in stored.
func TestN59_RedialAfterSignInSignsInAgain(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "login", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 2)
	c.Close()
	r.term.typeKeys(t, "?code=C2&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	f, p := expectAuth(t, c2)
	if p.Scheme != "token" || p.Token != "st_ADA2" {
		t.Fatalf("first auth on the new connection %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, p = expectAuth(t, c2)
	if p.Action != "register" || p.Step != "finish" {
		t.Fatalf("finish %s", f.Params)
	}
	reauthError(c2, f.ID)
	f, _ = pageRound(t, r, c2, srv.URL, "login", 3)
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c2, srv.URL, "register", 4)
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "unused passkey", "Added a passkey to @ada.")
}

// N59 (owner's decision): when the passkey sign-in cannot start, nothing
// is lost yet, so the addition goes on; a server without the rule adds.
func TestN59_SignInBeginRefusedGoesOn(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, p := expectAuth(t, c)
	if p.Action != "login" || p.Step != "begin" {
		t.Fatalf("auth %s", f.Params)
	}
	c.ReplyError(f.ID, -32001, "Not now")
	f, _ = pageRound(t, r, c, srv.URL, "register", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "could not start (the server refused to start the sign-in: Not now); going on to the new passkey.", "Added a passkey to @ada.")
}

// N59: outside an addition, a reauthenticate refusal is an ordinary
// refusal, with the server's message.
func TestN59_PlainSignInReauthenticateIsRefusal(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	r.pickPage(t, passkeyServer)
	f, _ := pageRound(t, r, c, srv.URL, "login", 1)
	reauthError(c, f.ID)
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "the server refused the sign-in: Sign in again with a passkey")
}

// N59: a token sign-in as the same user keeps the note; the account still
// has its passkey.
func TestN59_LoginTokenSameUserKeepsNote(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	r := startLogin(t, loginOpts{stateDir: sd}, "--token", "st_DEV", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_DEV" || !a.Passkey {
		t.Errorf("stored %+v", a)
	}
}

// N59: a token for the account is never dropped silently. An account
// removed meanwhile is stored again with it; one that belongs to another
// user now is an error, and is left as it is.
func TestN59_NotePasskeyAccountChanged(t *testing.T) {
	const addr = "wss://chat.example/"
	sd := filepath.Join(t.TempDir(), "state")
	store := auth.NewStore(sd)
	if err := notePasskey(t.Context(), store, addr, "ada", "st_NEW", true); err != nil {
		t.Fatal(err)
	}
	if a, _ := storedAccount(t, sd, addr); a.Token != "st_NEW" || a.UserID != "ada" || !a.Passkey {
		t.Errorf("removed: stored %+v", a)
	}
	sd, _ = storeAccount(t, addr, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
	store = auth.NewStore(sd)
	var oe *auth.OtherUserError
	if err := notePasskey(t.Context(), store, addr, "ada", "st_NEW", true); !errors.As(err, &oe) {
		t.Errorf("other user: %v", err)
	}
	if err := notePasskey(t.Context(), store, addr, "ada", "", true); err != nil {
		t.Errorf("other user, no token: %v", err)
	}
	if a, _ := storedAccount(t, sd, addr); a.Token != "st_BOB" || a.Passkey {
		t.Errorf("other user: stored %+v", a)
	}
}

// A redial during an addition signs in with the token stored then; when
// that is another user's now, nothing is added to that account.
func TestN59_RedialOtherUserAddsNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	storeAccount2(t, sd, srv.URL, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
	c.Close()
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	f, _ = expectAuth(t, c2)
	c2.Reply(f.ID, `{"you":{"user_id":"bob"}}`)
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "@bob, not @ada")
}

func storeAccount2(t *testing.T, sd, addr string, a auth.Account) {
	t.Helper()
	h, err := auth.NewStore(sd).Lock(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
}

// N59, V-UX-1: a cancel key while the passkey sign-in's begin is in flight
// quits; it is not a begin that could not start.
func TestN59_CancelDuringSignInBeginQuits(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	c.Expect("auth") // the login begin; no reply
	r.term.typeKeys(t, "\x1b")
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "sign-in cancelled")
	if strings.Contains(r.stderr.String(), "could not start") {
		t.Errorf("a cancel taken for a failed begin:\n%s", r.stderr.String())
	}
}

// N59: after the passkey sign-in that a refusal brought, a redial loses
// it again; the refusal on the new connection brings the passkey sign-in
// there, once.
func TestN59_RefusalAfterRedialAfterRefusal(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 1)
	reauthError(c, f.ID)
	f, _ = pageRound(t, r, c, srv.URL, "login", 2)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 3)
	c.Close()
	r.term.typeKeys(t, "?code=C3&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	f, p := expectAuth(t, c2)
	if p.Token != "st_ADA2" {
		t.Fatalf("redial auth %s", f.Params)
	}
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = expectAuth(t, c2)
	reauthError(c2, f.ID)
	f, _ = pageRound(t, r, c2, srv.URL, "login", 4)
	c2.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c2, srv.URL, "register", 5)
	reauthError(c2, f.ID) // right after a sign-in on this connection: final
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	checkOut(t, r, "the server refused the sign-in: Sign in again with a passkey")
}
