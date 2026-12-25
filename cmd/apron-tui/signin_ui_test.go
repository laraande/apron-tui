package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/signin"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/ui"
)

// uiSignInAccounts is the UI's accounts over a fake server's state, with
// stdin a pipe (no terminal) and $APRON_TOKEN set.
func uiSignInAccounts(t *testing.T, ascii bool) (*uiAccounts, *uiRun, string) {
	t.Helper()
	var r uiRun
	sd := filepath.Join(t.TempDir(), "state")
	env := uiTestEnv(t, "", "", sd, map[string]string{"APRON_TOKEN": "st_ENV"}, &r, nil)
	in, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); w.Close() })
	env.stdin = in
	a := &uiAccounts{ctx: t.Context(), env: env, ascii: ascii, states: map[string]*uiState{},
		login: func(w io.Writer) loginEnv {
			return loginEnv{configDir: env.configDir, stateDir: env.stateDir,
				Env: signin.Env{Getenv: env.getenv, DialBare: client.DialBare, Listen: auth.Listen, Wait: signin.Wait}}
		}}
	t.Cleanup(func() {
		for _, st := range a.order {
			_ = st.Close()
		}
	})
	return a, &r, sd
}

// The UI's sign-in is login's, under a header, on the terminal it is
// given; $APRON_TOKEN is not used; the outcome comes back for the UI.
func TestUISignInRuns(t *testing.T) {
	srv := fakeserver.Start(t)
	a, _, sd := uiSignInAccounts(t, false)
	c := a.accounts().SignIn(srv.URL, false)
	var term bytes.Buffer
	c.SetStdout(&term)
	c.SetStderr(io.Discard)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	conn.SendServer(`{"apron":10,"auth":["guest","token"]}`)
	f, p := expectAuth(t, conn)
	if p.Scheme != "guest" || p.Token != "" {
		t.Errorf("auth %s: $APRON_TOKEN used", f.Params)
	}
	conn.Reply(f.ID, `{"you":{"user_id":"g1","name":"Guest"}}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(term.String(), "Signing in to "+srv.URL+" · Ctrl+C cancels\n") {
		t.Errorf("terminal:\n%s", term.String())
	}
	o := c.Outcome()
	if o.User == nil || o.User.UserID != "g1" || o.Cancelled || o.Reason != "" || len(o.Notes) != 1 {
		t.Errorf("outcome %+v", o)
	}
	if _, ok := storedAccount(t, sd, srv.URL); !ok {
		t.Error("nothing stored")
	}
}

// V-UX-11: started from the UI, login asks its scheme question on the
// plain terminal, under the header, and takes the answer typed there
// (found by the validator).
func TestUISignInAsksScheme(t *testing.T) {
	srv := fakeserver.Start(t)
	a, _, sd := uiSignInAccounts(t, false)
	ft := newFakeTerm(true)
	t.Cleanup(func() { ft.w.Close() })
	a.term = ft
	c := a.accounts().SignIn(srv.URL, false)
	var term syncBuf
	c.SetStdout(&term)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	// A server that offers token sign-in: a guest made by the sign-in
	// gets a token (N118, B12).
	conn.SendServer(`{"apron":10,"auth":["webauthn","guest","token"]}`)
	waitFor(t, &term, "Sign in with: [p] passkey  [g] guest  [t] token\r\n")
	waitFor(t, &term, "Enter = passkey > ")
	if !strings.HasPrefix(term.String(), "Signing in to "+srv.URL+" · Ctrl+C cancels\n") {
		t.Errorf("terminal:\n%s", term.String())
	}
	ft.typeKeys(t, "g")
	f, p := expectAuth(t, conn)
	if p.Scheme != "guest" {
		t.Errorf("auth %s", f.Params)
	}
	conn.Reply(f.ID, `{"you":{"user_id":"g1","name":"Guest"},"token":"st_G1"}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if o := c.Outcome(); o.User == nil || o.User.UserID != "g1" || o.Cancelled {
		t.Errorf("outcome %+v", o)
	}
	if _, ok := storedAccount(t, sd, srv.URL); !ok {
		t.Error("nothing stored")
	}
}

// The sign-in uses the UI's directories and variables, not the
// process's.
func TestUILoginEnvUsesUIEnv(t *testing.T) {
	env := uiEnv{
		configDir: func() (string, error) { return "/ui/config", nil },
		stateDir:  func() (string, error) { return "/ui/state", nil },
		getenv:    func(string) string { return "ui" },
	}
	l := uiLoginEnv(env)(io.Discard)
	cd, _ := l.configDir()
	sd, _ := l.stateDir()
	if cd != "/ui/config" || sd != "/ui/state" || l.Getenv("X") != "ui" {
		t.Errorf("config %q, state %q, getenv %q", cd, sd, l.Getenv("X"))
	}
}

// A SIGINT stays diverted after Run returns, until the UI takes the
// outcome: tea.Exec restores raw mode in between, and a Ctrl+C typed then
// must not quit the UI (found by the code review).
func TestUISignInDivertsUntilOutcome(t *testing.T) {
	a, _, _ := uiSignInAccounts(t, true)
	c := a.accounts().SignIn("wss://127.0.0.1:1/", false)
	c.SetStdout(io.Discard)
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	diverted := func() bool {
		interrupts.mu.Lock()
		defer interrupts.mu.Unlock()
		return interrupts.to != nil
	}
	if !diverted() {
		t.Error("not diverted after Run")
	}
	c.Outcome()
	if diverted() {
		t.Error("still diverted after Outcome")
	}
}

// A sign-in that never ran (tea.Exec could not give it the terminal)
// has no reason of its own, so the UI shows the terminal's error (found
// by the code review).
func TestUISignInNotRunNoReason(t *testing.T) {
	a, _, _ := uiSignInAccounts(t, true)
	c := a.accounts().SignIn("wss://127.0.0.1:1/", false)
	if o := c.Outcome(); o.User != nil || o.Cancelled || o.Reason != "" {
		t.Errorf("not run: %+v", o)
	}
}

// A failure and a cancel come back as such; the header is ASCII where the
// UI is.
func TestUISignInOutcomes(t *testing.T) {
	a, _, _ := uiSignInAccounts(t, true)
	c := a.accounts().SignIn("wss://127.0.0.1:1/", false)
	var term bytes.Buffer
	c.SetStdout(&term)
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if o := c.Outcome(); o.User != nil || o.Cancelled || o.Reason == "" {
		t.Errorf("refused: %+v", o)
	}
	if !strings.HasPrefix(term.String(), "Signing in to wss://127.0.0.1:1/ - Ctrl+C cancels") {
		t.Errorf("terminal:\n%s", term.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a.ctx = ctx
	c = a.accounts().SignIn("wss://127.0.0.1:1/", false)
	c.SetStdout(io.Discard)
	_ = c.Run() // the cancelled outcome is checked below
	if o := c.Outcome(); o.User != nil || !o.Cancelled {
		t.Errorf("cancelled: %+v", o)
	}
}

// S-M11: the address in the header is drawn through sanitize, and so is
// what login prints after it and the reason it gives the UI (found by the
// validator).
func TestUISignInSanitizesAddress(t *testing.T) {
	a, _, _ := uiSignInAccounts(t, false)
	c := a.accounts().SignIn("wss://127.0.0.1:1/\x1b[2J\x1b]0;pwned\x07\u202e\u009b", false)
	var term bytes.Buffer
	c.SetStdout(&term)
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(term.String(), "Signing in to wss://127.0.0.1:1/") {
		t.Errorf("terminal:\n%s", term.String())
	}
	o := c.Outcome()
	for what, s := range map[string]string{"terminal": term.String(), "reason": o.Reason, "notes": strings.Join(o.Notes, "\n")} {
		if strings.ContainsAny(s, "\x1b\x07\u202e\u009b") {
			t.Errorf("%s holds control characters: %q", what, s)
		}
	}
}

// N79: the yes the UI got is passed on: login does not ask again, and
// the session it connects is insecure; without it, the server waits for
// the question.
func TestN79_UIConnectAfterYes(t *testing.T) {
	a, r, sd := uiSignInAccounts(t, false)
	const lan = "ws://192.0.2.5/"
	storeAccount2(t, sd, lan, auth.Account{Scheme: "token", Token: "L", UserID: "ada"})
	if srv := a.connect(lan, false); !srv.Ask || srv.Session != nil {
		t.Errorf("without a yes: %+v", srv)
	}
	srv := a.connect(lan, true)
	if srv.Session == nil || srv.Problem != "" || srv.State == nil || len(r.cfgs) != 1 || !r.cfgs[0].Insecure {
		t.Fatalf("after a yes: %+v, configs %+v", srv, r.cfgs)
	}
	// One state per server in a run, also when it connects again.
	if again := a.connect(lan, true); again.State != srv.State {
		t.Error("a second state opened for the server")
	}
	a.ctx = cancelledCtx()
	c := a.signIn(lan, true)
	c.SetStdout(io.Discard)
	_ = c.Run() // the cancelled outcome is checked below
	if o := c.Outcome(); !o.Cancelled {
		t.Errorf("insecure sign-in: %+v (asked again?)", o)
	}
	var _ ui.SignIn = c
}

func cancelledCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// N53: the sign-in's Bare connection is never adopted (S-L3): it is
// closed when the sign-in ends, and the server connects through a new
// session.
func TestN53_UISignInNeverAdopts(t *testing.T) {
	srv := fakeserver.Start(t)
	a, r, _ := uiSignInAccounts(t, false)
	c := a.accounts().SignIn(srv.URL, false)
	c.SetStdout(io.Discard)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	conn.SendServer(`{"apron":10,"auth":["guest","token"]}`)
	f, _ := expectAuth(t, conn)
	conn.Reply(f.ID, `{"you":{"user_id":"g1"},"token":"st_G1"}`)
	if err := <-done; err != nil || c.Outcome().User == nil {
		t.Fatalf("sign-in: %v, %+v", err, c.Outcome())
	}
	conn.ExpectClosed()
	s := a.connect(srv.URL, false)
	if s.Session == nil || len(r.cfgs) != 1 || r.cfgs[0].Credentials == nil {
		t.Fatalf("connect: %+v, configs %+v", s, r.cfgs)
	}
	// N96 (F6): the session made here takes the read cursors of the state
	// it shares with the UI, as at start.
	if s.State == nil || r.cfgs[0].Saved == nil {
		t.Fatalf("connect: state %v, Saved set %v", s.State, r.cfgs[0].Saved != nil)
	}
	s.State.(*uiState).SetRead("g1", "g", 120)
	if got := r.cfgs[0].Saved.Reads("g1"); got["g"] != 120 || len(got) != 1 {
		t.Errorf("g1's cursors %v, want g at 120", got)
	}
}

// B12, N118 (slice M2.3d2): a guest sign-in from the UI to a server that
// cannot give a guest a token (it offers no token sign-in) makes no guest
// of its own: it sends no auth, and stores the guest scheme, so that the
// session's guest is the account and none is left unused. The UI says
// "signed in as a guest". With token sign-in offered, the sign-in makes
// the guest and stores its token, which the session then signs in with
// (TestN53_UISignInNeverAdopts).
func TestN118_UIGuestIsTheSessions(t *testing.T) {
	for _, how := range []string{"none stored", "another user stored", "unreadable"} {
		t.Run(how, func(t *testing.T) {
			testUIGuestIsTheSessions(t, how)
		})
	}
}

// testUIGuestIsTheSessions is TestN118_UIGuestIsTheSessions; how is
// what is stored: "none stored"; "another user stored", and the replace
// question names the guest to be made; or "unreadable", another user's
// account file that does not read (mode 0644), and the question names
// the file's read error first.
func testUIGuestIsTheSessions(t *testing.T, how string) {
	srv := fakeserver.Start(t)
	a, _, sd := uiSignInAccounts(t, false)
	other := how != "none stored"
	if other {
		storeAccount2(t, sd, srv.URL, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
	}
	if how == "unreadable" {
		// BACKLOG "login cannot get past an unreadable account file": the
		// sign-in goes past it and asks.
		unreadableAccount(t, filepath.Join(persist.ServerDir(sd, srv.URL), auth.AccountFile), "mode")
	}
	ft := newFakeTerm(true)
	t.Cleanup(func() { ft.w.Close() })
	a.term = ft
	c := a.accounts().SignIn(srv.URL, false)
	var term syncBuf
	c.SetStdout(&term)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	conn := srv.Accept()
	conn.SendServer(guestServer)
	waitFor(t, &term, "Enter = passkey > ")
	ft.typeKeys(t, "g")
	if other {
		if how == "unreadable" {
			waitFor(t, &term, "The stored account file of this server cannot be read: ")
		}
		waitFor(t, &term, "Replace it with a new guest? [y/N] ")
		ft.typeKeys(t, "y")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	conn.ExpectClosed()
	if f, ok := conn.TryTake("auth", ""); ok {
		t.Fatalf("the sign-in made a guest of its own: %s", f.Params)
	}
	o := c.Outcome()
	if o.User == nil || !o.Guest || o.Cancelled || o.Reason != "" {
		t.Fatalf("outcome %+v:\n%s", o, term.String())
	}
	if acct, ok := storedAccount(t, sd, srv.URL); !ok || acct.Scheme != "guest" || acct.Token != "" {
		t.Errorf("stored %+v %v", acct, ok)
	}
	if !strings.Contains(term.String(), "Stored as a guest for "+srv.URL) {
		t.Errorf("terminal:\n%s", term.String())
	}
	// The session signs in from the stored guest scheme.
	if s := a.connect(srv.URL, false); s.Session == nil || s.Problem != "" {
		t.Errorf("connect: %+v", s)
	}
}

// A SIGINT goes to the sign-in from the moment the UI makes it, before
// Run: tea.Exec has given the terminal back by then, and a Ctrl+C typed
// before Run starts must cancel the sign-in, not quit the UI (V-UX-1;
// found by the M2.3d2 code review). One that never runs still ends it at
// Outcome.
func TestUISignInDivertsFromItsStart(t *testing.T) {
	a, _, _ := uiSignInAccounts(t, true)
	diverted := func() bool {
		interrupts.mu.Lock()
		defer interrupts.mu.Unlock()
		return interrupts.to != nil
	}
	c := a.accounts().SignIn("wss://127.0.0.1:1/", false)
	if !diverted() {
		t.Error("not diverted before Run")
	}
	c.Outcome()
	if diverted() {
		t.Error("still diverted after Outcome")
	}
	// A SIGINT before Run cancels the sign-in Run then runs.
	c = a.accounts().SignIn("wss://127.0.0.1:1/", false)
	interrupts.mu.Lock()
	to := interrupts.to
	interrupts.mu.Unlock()
	if to == nil {
		t.Fatal("not diverted before Run")
	}
	to()
	c.SetStdout(io.Discard)
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if o := c.Outcome(); !o.Cancelled {
		t.Errorf("outcome %+v, want cancelled", o)
	}
}

// The UI's yes to the N79 question is not a flag: its sign-in names no
// --insecure, which the user never typed, and says the risk in a plain
// line. login's own --insecure keeps its line (TestN79_LoginAsksBeforeInsecure).
func TestN79_UISignInNamesNoFlag(t *testing.T) {
	a, _, sd := uiSignInAccounts(t, false)
	const lan = "ws://192.0.2.5/"
	storeAccount2(t, sd, lan, auth.Account{Scheme: "token", Token: "L", UserID: "ada"})
	a.ctx = cancelledCtx() // the line comes before anything is dialed
	c := a.signIn(lan, true)
	var term strings.Builder
	c.SetStdout(&term)
	_ = c.Run() // only the terminal's text is checked
	c.Outcome() // as the UI does: it ends the diversion of SIGINT
	got := term.String()
	if strings.Contains(got, "--insecure") {
		t.Errorf("names a flag the user never typed:\n%s", got)
	}
	const want = "login: insecure connection to ws://192.0.2.5/: the token and every message cross the network unencrypted\n"
	if !strings.Contains(got, want) {
		t.Errorf("terminal:\n%s\nwant the line %q", got, want)
	}
}

// BACKLOG "Ctrl+C at login's replace question is a no, not a cancel": in
// the UI's sign-in, a Ctrl+C, Ctrl+D or lone Esc typed at either replace
// question (over another user's account, over an account file that does
// not read) is a cancel, not a failure: the outcome is Cancelled with no
// Reason, and the stored account file is kept as it was.
func TestUISignInReplaceCtrlCCancels(t *testing.T) {
	for _, question := range []string{"other", "unreadable"} {
		for _, key := range []string{"\x03", "\x04", "\x1b"} {
			t.Run(fmt.Sprintf("%s %q", question, key), func(t *testing.T) {
				srv := fakeserver.Start(t)
				a, _, sd := uiSignInAccounts(t, false)
				storeAccount2(t, sd, srv.URL, auth.Account{Scheme: "token", Token: "st_BOB", UserID: "bob"})
				path := filepath.Join(persist.ServerDir(sd, srv.URL), auth.AccountFile)
				if question == "unreadable" {
					unreadableAccount(t, path, "mode")
				}
				before, _ := os.ReadFile(path)
				ft := newFakeTerm(true)
				t.Cleanup(func() { ft.w.Close() })
				a.term = ft
				c := a.accounts().SignIn(srv.URL, false)
				var term syncBuf
				c.SetStdout(&term)
				done := make(chan error, 1)
				go func() { done <- c.Run() }()
				conn := srv.Accept()
				conn.SendServer(guestServer)
				waitFor(t, &term, "Enter = passkey > ")
				ft.typeKeys(t, "g")
				waitFor(t, &term, "Replace it with a new guest? [y/N] ")
				ft.typeKeys(t, key)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if o := c.Outcome(); !o.Cancelled || o.Reason != "" || o.User != nil {
					t.Errorf("outcome %+v:\n%s", o, term.String())
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the account file changed")
				}
			})
		}
	}
}
