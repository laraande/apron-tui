package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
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
			return loginEnv{getenv: env.getenv, configDir: env.configDir, stateDir: env.stateDir,
				dialBare: client.DialBare, listen: auth.Listen, wait: loginWait}
		}}
	t.Cleanup(func() {
		for _, st := range a.order {
			st.Close()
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
	conn.SendServer(guestServer)
	waitFor(t, &term, "Sign in with: [p] passkey  [g] guest\r\n")
	waitFor(t, &term, "Enter = passkey > ")
	if !strings.HasPrefix(term.String(), "Signing in to "+srv.URL+" · Ctrl+C cancels\n") {
		t.Errorf("terminal:\n%s", term.String())
	}
	ft.typeKeys(t, "g")
	f, p := expectAuth(t, conn)
	if p.Scheme != "guest" {
		t.Errorf("auth %s", f.Params)
	}
	conn.Reply(f.ID, `{"you":{"user_id":"g1","name":"Guest"}}`)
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
	if cd != "/ui/config" || sd != "/ui/state" || l.getenv("X") != "ui" {
		t.Errorf("config %q, state %q, getenv %q", cd, sd, l.getenv("X"))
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
	c.Run()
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
	c := &uiSignIn{a: a, addr: lan, insecure: true}
	c.SetStdout(io.Discard)
	a.ctx, c.a.ctx = cancelledCtx(), cancelledCtx()
	c.Run()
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
	if s := a.connect(srv.URL, false); s.Session == nil || len(r.cfgs) != 1 || r.cfgs[0].Credentials == nil {
		t.Errorf("connect: %+v, configs %+v", s, r.cfgs)
	}
}
