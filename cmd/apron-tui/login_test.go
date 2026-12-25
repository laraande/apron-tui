package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// fakeTerm is a terminal whose keys the test types.
type fakeTerm struct {
	r     *io.PipeReader
	w     *io.PipeWriter
	tty   bool
	raw   atomic.Bool
	reraw atomic.Int32 // MakeRaw calls
}

func newFakeTerm(tty bool) *fakeTerm {
	r, w := io.Pipe()
	return &fakeTerm{r: r, w: w, tty: tty}
}

func (f *fakeTerm) Read(p []byte) (int, error) { return f.r.Read(p) }
func (f *fakeTerm) IsTerminal() bool           { return f.tty }
func (f *fakeTerm) MakeRaw() (func(), error) {
	f.raw.Store(true)
	f.reraw.Add(1)
	return func() { f.raw.Store(false) }, nil
}

// typeKeys writes one read's worth of keys.
func (f *fakeTerm) typeKeys(t *testing.T, s string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		if _, err := f.w.Write([]byte(s)); err != nil {
			t.Error(err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("nobody reads the terminal")
	}
}

type loginRun struct {
	stdout, stderr, tty *syncBuf
	term                *fakeTerm
	code                chan int
	outcome             signInOutcome // set before code is sent
	cancel              context.CancelFunc
	cfgDir, stateDir    string
	browser             *syncBuf // URLs passed to openBrowser
	// read has a token for each key a guard or a lock wait's reader read
	// (loginEnv.keyRead).
	read chan struct{}
}

// awaitKey waits until a guard or a lock wait's reader has read a key.
func (r *loginRun) awaitKey(t *testing.T) {
	t.Helper()
	select {
	case <-r.read:
	case <-time.After(10 * time.Second):
		t.Fatal("no reader read the key")
	}
}

type loginOpts struct {
	env      map[string]string
	noTTY    bool          // stdin is not a terminal
	wait     time.Duration // 0: loginWait
	stateDir string
	cfgDir   string
	goos     string
	silent   bool // every connection counts as silent
	width    int  // the terminal's width in columns; 0: unknown
	// ctx is the run's parent context; nil: the test's.
	ctx context.Context
	// dialBare replaces client.DialBare; nil: it.
	dialBare func(context.Context, client.Config) (*client.Bare, error)
	// afterFinish, afterLock and lockWaiting are loginEnv's hooks.
	afterFinish, afterLock, lockWaiting func()
	afterLockWait                       func(keys <-chan []byte)
	afterStoredSave                     func() // loginEnv's hook
}

func startLogin(t *testing.T, opts loginOpts, args ...string) *loginRun {
	t.Helper()
	r := &loginRun{stdout: &syncBuf{}, stderr: &syncBuf{}, tty: &syncBuf{}, browser: &syncBuf{},
		read: make(chan struct{}, 16), code: make(chan int, 1), term: newFakeTerm(!opts.noTTY), stateDir: opts.stateDir, cfgDir: opts.cfgDir}
	if r.stateDir == "" {
		r.stateDir = filepath.Join(t.TempDir(), "state")
	}
	if r.cfgDir == "" {
		r.cfgDir = filepath.Join(t.TempDir(), "config")
	}
	wait := opts.wait
	if wait == 0 {
		wait = loginWait
	}
	env := loginEnv{
		signInEnv: signInEnv{
			getenv:   func(k string) string { return opts.env[k] },
			term:     r.term,
			tty:      r.tty,
			dialBare: client.DialBare,
			listen:   auth.Listen,
			openBrowser: func(u string) error {
				if _, err := r.browser.Write([]byte(u + "\n")); err != nil {
					return err
				}
				return nil
			},
			goos: opts.goos,
			wait: wait,
		},
		configDir: func() (string, error) { return r.cfgDir, nil },
		stateDir:  func() (string, error) { return r.stateDir, nil },
	}
	if opts.dialBare != nil {
		env.dialBare = opts.dialBare
	}
	env.keyRead = func() {
		select {
		case r.read <- struct{}{}:
		default:
		}
	}
	env.afterFinish, env.afterLock, env.lockWaiting = opts.afterFinish, opts.afterLock, opts.lockWaiting
	env.afterLockWait = opts.afterLockWait
	env.afterStoredSave = opts.afterStoredSave
	if opts.noTTY {
		env.tty = nil
	}
	if opts.width > 0 {
		env.width = func() (int, error) { return opts.width, nil }
	}
	if opts.silent {
		env.silent = func(*client.Bare) bool { return true }
	}
	parent := opts.ctx
	if parent == nil {
		parent = t.Context()
	}
	ctx, cancel := context.WithCancel(parent)
	r.cancel = cancel
	go func() {
		r.outcome = loginOutcome(ctx, env, args, out.New(r.stdout), out.New(r.stderr))
		r.code <- r.outcome.code
	}()
	t.Cleanup(func() {
		cancel()
		r.term.w.Close()
	})
	return r
}

// offersScheme reports whether scheme is in server.auth or server.signup.
func offersScheme(srv proto.Server, scheme string) bool {
	return slices.Contains(srv.Auth, scheme) || slices.Contains(srv.SignupSchemes(), scheme)
}

// pickPage answers the scheme question (V-UX-11) with Enter, which takes
// the page, when login asks it: a terminal, and more than one usable scheme.
func (r *loginRun) pickPage(t *testing.T, server string) {
	t.Helper()
	if !r.term.tty {
		return
	}
	var srv proto.Server
	if err := json.Unmarshal([]byte(server), &srv); err != nil {
		t.Fatal(err)
	}
	n := 0
	page := offersScheme(srv, "webauthn") || offersScheme(srv, "external")
	if page {
		n++
	}
	if offersScheme(srv, "guest") {
		n++
	}
	if offersScheme(srv, "token") {
		n++
	}
	if n < 2 || !page {
		return
	}
	waitFor(t, r.stderr, "Enter = ")
	r.term.typeKeys(t, "\r") // the first row, falling through rows 3–5
}

func (r *loginRun) wait(t *testing.T) int {
	t.Helper()
	select {
	case c := <-r.code:
		return c
	case <-time.After(15 * time.Second):
		t.Fatalf("login did not exit:\n%s", r.stderr.String())
		return -1
	}
}

const passkeyServer = `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat"}`

// pageURL is the page of the fake server: http on 127.0.0.1, so its host is
// the server's.
func pageURL(srvURL string) string {
	u, _ := url.Parse(srvURL)
	return "http://" + u.Host + "/passkey?action=login"
}

var linkRe = regexp.MustCompile(`(?m)^(https?://\S+/passkey\?\S+)\r?$`)

// link waits for the printed link of attempt n (from 1) and returns its
// query.
func (r *loginRun) link(t *testing.T, n int) url.Values {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		m := linkRe.FindAllStringSubmatch(r.stderr.String(), -1)
		if len(m) >= n {
			u, err := url.Parse(m[n-1][1])
			if err != nil {
				t.Fatal(err)
			}
			return u.Query()
		}
		if time.Now().After(deadline) {
			t.Fatalf("no link %d:\n%s", n, r.stderr.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type authParams struct {
	Scheme       string `json:"scheme"`
	Action       string `json:"action"`
	Step         string `json:"step"`
	Name         string `json:"name"`
	Token        string `json:"token"`
	Code         string `json:"code"`
	CodeVerifier string `json:"code_verifier"`
	RedirectURI  string `json:"redirect_uri"`
	ClientID     string `json:"client_id"`
	Agent        string `json:"agent"`
}

func expectAuth(t *testing.T, c *fakeserver.Conn) (fakeserver.Frame, authParams) {
	t.Helper()
	f := c.Expect("auth")
	var p authParams
	if err := json.Unmarshal(f.Params, &p); err != nil {
		t.Fatal(err)
	}
	return f, p
}

// begin plays the server up to the begin result.
func begin(t *testing.T, r *loginRun, srv *fakeserver.Server, server string) *fakeserver.Conn {
	t.Helper()
	c := srv.Accept()
	c.SendServer(server)
	r.pickPage(t, server)
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" || p.Action != "login" || p.Step != "begin" || p.Token != "" || p.Code != "" {
		t.Errorf("begin %s", f.Params)
	}
	c.Reply(f.ID, `{"challenge_id":"ch_1","public_key":{"rpId":"127.0.0.1"},"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	return c
}

// finish checks the finish against the page URL's query and replies.
func finish(t *testing.T, c *fakeserver.Conn, q url.Values, code, result string) {
	t.Helper()
	f, p := expectAuth(t, c)
	want := authParams{Scheme: "webauthn", Action: "login", Step: "finish", Code: code,
		CodeVerifier: p.CodeVerifier, RedirectURI: q.Get("redirect_uri"), ClientID: "io.github.laraande.apron-tui", Agent: p.Agent}
	if p != want {
		t.Errorf("finish %s", f.Params)
	}
	if auth.Challenge(p.CodeVerifier) != q.Get("code_challenge") {
		t.Error("the verifier does not match the challenge of the page URL")
	}
	c.Reply(f.ID, result)
}

const adaResult = `{"you":{"user_id":"ada","name":"Ada"},"token":"st_ADA_TOKEN"}`

func storedAccount(t *testing.T, stateDir, addr string) (auth.Account, bool) {
	t.Helper()
	a, ok, err := auth.NewStore(stateDir).Load(addr)
	if err != nil {
		t.Fatal(err)
	}
	return a, ok
}

// The normal path (docs/DESIGN.md §7.3): the pasted redirect address, with
// the line breaks that a multiplexer put in.
func TestLoginPastedRedirect(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	ru := q.Get("redirect_uri")
	r.term.typeKeys(t, "\x1b[200~"+ru[:20]+"\r\n"+ru[20:]+"?code=C1&sta\nte="+q.Get("state")+"\x1b[201~")
	finish(t, c, q, "C1", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	// The outcome the UI shows (slice M2.3d): who signed in.
	if o := r.outcome; o.user.UserID != "ada" || o.cancelled || o.reason.String() != "" {
		t.Errorf("outcome %+v", o)
	}
	a, ok := storedAccount(t, r.stateDir, srv.URL)
	if !ok || a.Scheme != "token" || a.Token != "st_ADA_TOKEN" || a.UserID != "ada" {
		t.Errorf("stored %+v, %v", a, ok)
	}
	// UX-1: login adds the server to servers.toml.
	cfg, err := config.Load(r.cfgDir)
	if err != nil || len(cfg.Servers) != 1 || cfg.Servers[0].Address != srv.URL {
		t.Errorf("servers.toml: %+v, %v", cfg.Servers, err)
	}
	for _, sub := range []string{"Signed in as Ada (@ada).", "Stored the account for " + srv.URL, "Next: apron-tui tail " + srv.URL} {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("output lacks %q:\n%s", sub, r.stderr.String())
		}
	}
	if r.term.raw.Load() {
		t.Error("the terminal was left in raw mode")
	}
	if !strings.Contains(r.stderr.String(), "\x1b[?2004h") || !strings.HasSuffix(strings.TrimRight(r.stderr.String(), "\r\n"), "") {
		t.Error("bracketed paste was not turned on")
	}
	if strings.Count(r.stderr.String(), "\x1b[?2004l") != 1 {
		t.Error("bracketed paste was not turned off once")
	}
}

// The loopback redirect, as when the browser is on this machine or behind
// an SSH port forward.
func TestLoginLoopbackRedirect(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	u, _ := url.Parse(pageURL(srv.URL))
	resp, err := http.Get(q.Get("redirect_uri") + "?code=C2&state=" + q.Get("state") + "&iss=" + url.QueryEscape("http://"+u.Host))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	finish(t, c, q, "C2", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if !strings.Contains(r.stderr.String(), "The browser came back to this machine.") {
		t.Errorf("output:\n%s", r.stderr.String())
	}
	// The listener is closed once the wait ends.
	if _, err := http.Get(q.Get("redirect_uri")); err == nil {
		t.Error("the listener still answers")
	}
}

// S-L3 and N45: the finish goes on a bare connection: no auth before it
// other than the begin, never a token sign-in, and no Origin header.
func TestN45_PasskeyFinishSendsNoOrigin(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "STORED", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	if c.Header.Get("Origin") != "" {
		t.Errorf("Origin %q", c.Header.Get("Origin"))
	}
	c.SendServer(passkeyServer)
	r.pickPage(t, passkeyServer)
	f, p := expectAuth(t, c)
	if p.Step != "begin" || p.Token != "" {
		t.Fatalf("first auth %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, q.Get("redirect_uri")+"?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.3 step 9: a connection that dropped while the user was
// in the browser is dialed again, bare, for the finish.
func TestLoginReconnectsForFinish(t *testing.T) {
	srv := fakeserver.Start(t)
	// S-L3: with another user's account stored, the redial too sends no
	// token: the finish is the first auth on the new connection.
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--replace", srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	c.Close()
	time.Sleep(50 * time.Millisecond)
	r.term.typeKeys(t, q.Get("redirect_uri")+"?code=C3&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	finish(t, c2, q, "C3", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// V-UX-1: Ctrl+C, Ctrl+D, and Esc at the waiting prompt cancel the sign-in.
// The function returns (the UI goes on; the stand-alone command exits 1),
// and the listener and the connection are closed.
func TestLoginCancelKeys(t *testing.T) {
	for name, key := range map[string]string{"Ctrl+C": "\x03", "Ctrl+D": "\x04", "Esc": "\x1b"} {
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			waitFor(t, r.stderr, "Ctrl+C cancels > ")
			r.term.typeKeys(t, "http://127"+key)
			if code := r.wait(t); code != 1 {
				t.Errorf("exit %d", code)
			}
			if !strings.Contains(r.stderr.String(), "sign-in cancelled") {
				t.Errorf("output:\n%s", r.stderr.String())
			}
			if !r.outcome.cancelled || r.outcome.user.UserID != "" {
				t.Errorf("outcome %+v", r.outcome)
			}
			c.ExpectClosed()
			if _, err := http.Get(q.Get("redirect_uri")); err == nil {
				t.Error("the listener still answers")
			}
			if r.term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
			if _, ok := storedAccount(t, r.stateDir, srv.URL); ok {
				t.Error("an account was stored")
			}
		})
	}
}

// An interrupt (SIGINT outside raw mode) cancels too.
func TestLoginInterrupted(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	begin(t, r, srv, passkeyServer)
	r.link(t, 1)
	r.cancel()
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// V-UX-1, UX-2: a paste from an older attempt says so; Enter then starts a
// new attempt with a new state, and that one signs in. N52: the new attempt
// reuses the page URL of the begin.
func TestN52_NewAttemptReusesPageURL(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q1 := r.link(t, 1)
	r.term.typeKeys(t, q1.Get("redirect_uri")+"?code=OLD&state=from-another-attempt\r")
	waitFor(t, r.stderr, "this address is from an older sign-in attempt · Enter starts a new one")
	waitFor(t, r.stderr, "Enter: new attempt · Ctrl+C cancels > ")
	r.term.typeKeys(t, "\r")
	q2 := r.link(t, 2)
	if q2.Get("state") == q1.Get("state") || q2.Get("code_challenge") == q1.Get("code_challenge") {
		t.Error("the new attempt has the old state or challenge")
	}
	// The first attempt's redirect is refused from now on.
	if resp, err := http.Get(q1.Get("redirect_uri") + "?code=X&state=" + q1.Get("state")); err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("old state: %d", resp.StatusCode)
		}
	}
	r.term.typeKeys(t, q2.Get("redirect_uri")+"?code=C4&state="+q2.Get("state")+"\r")
	finish(t, c, q2, "C4", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A paste with a fault names it, and the prompt stays open.
func TestLoginPasteFaults(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	ru, _ := url.Parse(q.Get("redirect_uri"))
	r.term.typeKeys(t, "http://127.0.0.1:1/callback?code=C&state="+q.Get("state")+"\r")
	waitFor(t, r.stderr, "wrong port (expected "+ru.Port()+")")
	r.term.typeKeys(t, "127.0.0.1")
	r.term.typeKeys(t, "\r")
	waitFor(t, r.stderr, "no state in this address")
	r.term.typeKeys(t, pageURL(srv.URL)+"&response_type=code&state=x&code_challenge=y\r")
	waitFor(t, r.stderr, "this is the sign-in link, not the address the browser ended on")
	// Enter alone, before the time is up, does nothing.
	r.term.typeKeys(t, "\r")
	r.term.typeKeys(t, "?code=C5&state="+q.Get("state")+"\r")
	finish(t, c, q, "C5", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if strings.Count(r.stderr.String(), "The page is on:") != 1 {
		t.Error("a new attempt was started")
	}
}

// When the time is up, Enter starts a new attempt.
func TestLoginTimeUp(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{wait: 300 * time.Millisecond}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	r.link(t, 1)
	waitFor(t, r.stderr, "The time is up · Enter starts a new attempt")
	r.term.typeKeys(t, "\r")
	q := r.link(t, 2)
	r.term.typeKeys(t, "?code=C6&state="+q.Get("state")+"\r")
	finish(t, c, q, "C6", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A decline, another error, and a foreign iss end the sign-in, and nothing
// is redeemed (S-L2).
func TestLoginRedirectRefusals(t *testing.T) {
	for _, tt := range []struct{ name, query, msg string }{
		{"declined", "error=access_denied", "the sign-in was declined"},
		{"failed", "error=server_error", "the sign-in failed: server_error"},
		{"foreign iss", "code=C&iss=https%3A%2F%2Fevil.example", "nothing was redeemed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?"+tt.query+"&state="+q.Get("state")+"\r")
			if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), tt.msg) {
				t.Errorf("exit %d:\n%s", code, r.stderr.String())
			}
			c.ExpectClosed() // no finish
		})
	}
}

// The golden text of docs/DESIGN.md §7.3, with the parts that change from
// run to run replaced.
func TestLoginTextGolden(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat","welcome":"Welcome to Example Chat."}`)
	r.link(t, 1)
	waitFor(t, r.stderr, "Ctrl+C cancels > ")
	got := r.stderr.String()
	got = got[:strings.Index(got, "Ctrl+C cancels > ")+len("Ctrl+C cancels > ")]
	u, _ := url.Parse(srv.URL)
	q := r.link(t, 1)
	ru, _ := url.Parse(q.Get("redirect_uri"))
	for _, rep := range [][2]string{
		{"\r\n", "\n"},
		{"\x1b[?2004h", ""},
		{"\x1b[K", ""},
		{q.Get("state"), "STATE"},
		{q.Get("code_challenge"), "CHALLENGE"},
		{u.Port(), "SRVPORT"},
		{ru.Port(), "CBPORT"},
	} {
		got = strings.ReplaceAll(got, rep[0], rep[1])
	}
	got = regexp.MustCompile(`\(\d+:\d\d left\)`).ReplaceAllString(got, "(M:SS left)")
	golden := filepath.Join("testdata", "login_text.golden")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		mustWriteFile(t, golden, []byte(got), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("text differs from %s:\n%s", golden, got)
	}
	// The link was copied through OSC 52, as printed.
	if !strings.HasPrefix(r.tty.String(), "\x1b]52;c;") {
		t.Errorf("no OSC 52 copy: %q", r.tty.String())
	}
}

// docs/DESIGN.md §7.2: the welcome is CommonMark (§3.2), rendered by
// internal/render under the header: styled (render's own SGR) when stderr
// is a terminal, its plain text when not; at most 80 columns wide; ASCII
// and NO_COLOR as in the UI (config.toml's ascii, else the locale).
func TestLoginWelcomeMarkdown(t *testing.T) {
	const welcome = "**R\u00e6dar is invite-only.** Ask a member.\n\n- **Passkey** on any device\n- a [guest](https://example.org/g) name\n\n" +
		"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen"
	utf8 := map[string]string{"LANG": "en_US.UTF-8"}
	for _, tt := range []struct {
		name   string
		opts   loginOpts
		config string // config.toml, if any
		want   []string
		not    []string
	}{
		{name: "styled", opts: loginOpts{env: utf8},
			want: []string{"\x1b[1mR\u00e6dar is invite-only.\x1b[m Ask a member.\n", "\x1b[2m\u2022 \x1b[m\x1b[1mPasskey\x1b[m on any device\n", "\x1b[34mhttps://example.org/g\x1b[m"},
			not:  []string{"**"}},
		{name: "no color", opts: loginOpts{env: map[string]string{"LANG": "en_US.UTF-8", "NO_COLOR": "1"}},
			want: []string{"\x1b[1mR\u00e6dar is invite-only.\x1b[m", "\x1b[4mhttps://example.org/g\x1b[m"},
			not:  []string{"**", "\x1b[34m"}},
		{name: "ascii locale", opts: loginOpts{env: map[string]string{"LANG": "C"}},
			want: []string{"\x1b[2m* \x1b[m\x1b[1mPasskey\x1b[m"},
			not:  []string{"\u2022", "**"}},
		{name: "config overrides locale", opts: loginOpts{env: map[string]string{"LANG": "C"}}, config: "ascii = false\n",
			want: []string{"\x1b[2m\u2022 \x1b[m\x1b[1mPasskey\x1b[m"}},
		{name: "not a terminal", opts: loginOpts{env: utf8, noTTY: true},
			want: []string{"\nR\u00e6dar is invite-only. Ask a member.\n", "\n\u2022 Passkey on any device\n", "\n\u2022 a guest <https://example.org/g> name\n"},
			not:  []string{"**", "\x1b[1m", "\x1b[34m"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.cfgDir = filepath.Join(t.TempDir(), "config")
			if tt.config != "" {
				if err := os.MkdirAll(tt.opts.cfgDir, 0o700); err != nil {
					t.Fatal(err)
				}
				mustWriteFile(t, filepath.Join(tt.opts.cfgDir, "config.toml"), []byte(tt.config), 0o600)
			}
			srv := fakeserver.Start(t)
			r := startLogin(t, tt.opts, srv.URL)
			begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat","welcome":"`+strings.ReplaceAll(welcome, "\n", `\n`)+`"}`)
			r.link(t, 1)
			got := strings.ReplaceAll(r.stderr.String(), "\r\n", "\n")
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("lacks %q:\n%q", w, got)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(got, n) {
					t.Errorf("has %q:\n%q", n, got)
				}
			}
			// The long paragraph wraps at 80 columns (stderr is no
			// terminal with a size here): two lines, neither wider.
			last := "seventeen"
			i := strings.Index(got, last)
			if i < 0 {
				t.Fatalf("no paragraph:\n%q", got)
			}
			para := got[strings.LastIndex(got[:i], "\n\n")+2 : i+len(last)]
			lines := strings.Split(ansi.Strip(para), "\n")
			if len(lines) != 2 {
				t.Errorf("paragraph in %d lines, want 2: %q", len(lines), lines)
			}
			for _, l := range lines {
				if sanitize.StringWidth(l) > 80 {
					t.Errorf("line wider than 80: %q", l)
				}
			}
		})
	}
}

// F3: the welcome is as wide as the terminal when that is under 80
// columns, and 80 when it is wider.
func TestLoginWelcomeWidth(t *testing.T) {
	const para = "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen"
	for _, tt := range []struct{ width, max int }{{40, 40}, {120, 80}} {
		t.Run(strconv.Itoa(tt.width), func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{width: tt.width}, srv.URL)
			begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat","welcome":"`+para+`"}`)
			r.link(t, 1)
			got := strings.ReplaceAll(r.stderr.String(), "\r\n", "\n")
			i := strings.Index(got, "one two")
			if i < 0 {
				t.Fatalf("no welcome:\n%q", got)
			}
			j := strings.Index(got, "seventeen")
			lines := strings.Split(ansi.Strip(got[i:j+len("seventeen")]), "\n")
			widest := 0
			for _, l := range lines {
				widest = max(widest, sanitize.StringWidth(l))
			}
			if widest > tt.max || widest < tt.max-15 {
				t.Errorf("widest line %d, want near %d: %q", widest, tt.max, lines)
			}
			if tt.width == 40 && len(lines) < 3 {
				t.Errorf("paragraph in %d lines at 40 columns: %q", len(lines), lines)
			}
		})
	}
}

// F1: a welcome that renders to nothing prints neither lines nor the empty
// line before them.
func TestLoginWelcomeNothing(t *testing.T) {
	for _, w := range []string{"   ", "***", ""} {
		t.Run(w, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{}, srv.URL)
			begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"title":"Example Chat","welcome":"`+w+`"}`)
			r.link(t, 1)
			got := strings.ReplaceAll(r.stderr.String(), "\r\n", "\n")
			if !strings.Contains(got, "Sign in to Example Chat (") {
				t.Fatalf("no header:\n%q", got)
			}
			// The scheme question follows after its one empty line.
			if !regexp.MustCompile(`\(ws://[^)]*\)\n\nSign in with:`).MatchString(got) {
				t.Errorf("lines or an extra empty line between the header and the question:\n%q", got)
			}
			if strings.Contains(got, "*") {
				t.Errorf("the thematic break was written:\n%q", got)
			}
		})
	}
}

// With $SSH_CONNECTION the text gives the port forward.
func TestLoginTextSSH(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{env: map[string]string{"SSH_CONNECTION": "10.0.0.2 5555 10.0.0.1 22"}}, "--callback-port", strconv.Itoa(freePort(t)), srv.URL)
	begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	ru, _ := url.Parse(q.Get("redirect_uri"))
	p := ru.Port()
	waitFor(t, r.stderr, "ssh -L "+p+":127.0.0.1:"+p+" <this host>")
	waitFor(t, r.stderr, "apron-tui login --callback-port "+p)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// S-L1: a taken --callback-port aborts before a link is shown.
func TestLoginTakenCallbackPort(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--callback-port", port, srv.URL)
	begin(t, r, srv, passkeyServer)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "cannot listen on 127.0.0.1:"+port) {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	if strings.Contains(r.stderr.String(), "The page is on") {
		t.Error("a link was shown")
	}
}

// S-M4: a page on another host than the server's is shown with a warning;
// a page URL with userinfo is refused.
func TestLoginPageHost(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	r.pickPage(t, passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"https://evil.example/passkey"}}`)
	waitFor(t, r.stderr, "The page is on: evil.example")
	waitFor(t, r.stderr, "WARNING: that is not the server's host (127.0.0.1)")
	r.term.typeKeys(t, "\x03")
	r.wait(t)

	srv2 := fakeserver.Start(t)
	r2 := startLogin(t, loginOpts{}, srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(passkeyServer)
	r2.pickPage(t, passkeyServer)
	f2, _ := expectAuth(t, c2)
	c2.Reply(f2.ID, `{"external":{"url":"https://127.0.0.1@evil.example/passkey"}}`)
	if code := r2.wait(t); code != 1 || !strings.Contains(r2.stderr.String(), "user name or password") {
		t.Errorf("exit %d:\n%s", code, r2.stderr.String())
	}
}

// S-M5: login over the stored account of another user asks; no keeps it,
// yes replaces it. Without a terminal it refuses unless --replace.
func TestLoginOtherUserAsks(t *testing.T) {
	for _, tt := range []struct {
		name    string
		answer  string
		noTTY   bool
		args    []string
		replace bool
	}{
		{"no", "n", false, nil, false},
		{"Enter", "\r", false, nil, false},
		{"a paste that starts with y", "yes please", false, nil, false},
		{"yes", "y", false, nil, true},
		{"yes with Enter in the same read", "y\r", false, nil, true},
		{"Yes with CRLF", "Y\r\n", false, nil, true},
		{"no terminal", "", true, nil, false},
		{"--replace", "", true, []string{"--replace"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: tt.noTTY}, append(tt.args, srv.URL)...)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			if !tt.noTTY {
				waitFor(t, r.stderr, "The stored account of this server is @bob's.")
				waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
				r.term.typeKeys(t, tt.answer)
			}
			code := r.wait(t)
			after, _ := os.ReadFile(path)
			if tt.replace {
				a, _ := storedAccount(t, sd, srv.URL)
				if code != 0 || a.UserID != "ada" {
					t.Errorf("exit %d, stored %s:\n%s", code, a.UserID, r.stderr.String())
				}
				return
			}
			if code != 1 || string(after) != string(before) {
				t.Errorf("exit %d; the account changed:\n%s", code, r.stderr.String())
			}
			if tt.noTTY && !strings.Contains(r.stderr.String(), "--replace replaces it") {
				t.Errorf("no --replace hint:\n%s", r.stderr.String())
			}
		})
	}
}

// The same user signing in again replaces the token without asking.
func TestLoginSameUserNoQuestion(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "OLD", UserID: "ada"})
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA_TOKEN" {
		t.Errorf("token %q", a.Token)
	}
}

// docs/DESIGN.md §7.3 step 10: a result without a token stores nothing.
func TestN53_NoTokenStoresNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", `{"you":{"user_id":"ada"}}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "the server gave no token to sign back in with") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	// The UI shows the same reason, without "login: " (slice M2.3d).
	if o := r.outcome; o.cancelled || !strings.Contains(o.reason.String(), "the server gave no token to sign back in with") || strings.HasPrefix(o.reason.String(), "login:") {
		t.Errorf("outcome %+v", o)
	}
	checkNothingStored(t, r, srv.URL)
}

// checkNothingStored: no account file, and the server is not added to
// servers.toml.
func checkNothingStored(t *testing.T, r *loginRun, addr string) {
	t.Helper()
	if _, ok := storedAccount(t, r.stateDir, addr); ok {
		t.Error("an account was stored")
	}
	if cfg, err := config.Load(r.cfgDir); err != nil || len(cfg.Servers) != 0 {
		t.Errorf("servers.toml: %+v, %v", cfg.Servers, err)
	}
}

// N53, N47: a token from a server that does not offer the token scheme
// cannot sign back in: nothing is stored, the server is not added.
func TestN53_TokenNotOfferedStoresNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, `{"apron":10,"auth":["webauthn"]}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	// The cause is named: the token is there, the scheme is not.
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "the server does not offer token sign-in") || strings.Contains(r.stderr.String(), "gave no token") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	checkNothingStored(t, r, srv.URL)
}

// N42: a result without an identity authenticated nothing (§3.2).
func TestN42_LoginResultWithoutIdentity(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", `{"token":"st_X"}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "the server's sign-in result has no identity") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	checkNothingStored(t, r, srv.URL)
}

func TestLoginFinishDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	f, _ := expectAuth(t, c)
	c.ReplyError(f.ID, -32001, "Invalid or expired code")
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "the server refused the sign-in: Invalid or expired code") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// P-m6: webauthn only in signup registers. N48: the name goes on the
// register begin and on the finish.
func TestN48_PageFinishSendsName(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--name", "Ada\u202e", srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["token"],"signup":["webauthn"]}`)
	r.pickPage(t, `{"apron":10,"auth":["token"],"signup":["webauthn"]}`)
	f, p := expectAuth(t, c)
	if p.Scheme != "webauthn" || p.Action != "register" || p.Step != "begin" || p.Name != "Ada" {
		t.Errorf("begin %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	f, p = expectAuth(t, c)
	if p.Action != "register" || p.Step != "finish" || p.Name != "Ada" {
		t.Errorf("finish %s", f.Params)
	}
	c.Reply(f.ID, adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.2: a webauthn begin without external falls through to
// external.
func TestLoginFallsThroughToExternal(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","external","token"]}`)
	r.pickPage(t, `{"apron":10,"auth":["webauthn","external","token"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"challenge_id":"ch","public_key":{"rpId":"127.0.0.1"}}`)
	f, p := expectAuth(t, c)
	if p.Scheme != "external" || p.Step != "" || p.Action != "" || p.Code != "" {
		t.Errorf("external begin %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=CX&state="+q.Get("state")+"\r")
	f, p = expectAuth(t, c)
	if p.Scheme != "external" || p.Code != "CX" || p.Step != "" || p.Action != "" || p.ClientID != auth.ClientID {
		t.Errorf("external finish %s", f.Params)
	}
	c.Reply(f.ID, adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

func TestLoginNoPageScheme(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["oidc"],"signup":["sms"]}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "offers no sign-in that apron-tui supports (it offers oidc, sms)") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed()
}

// N43: a server at capacity sends an id-less error and closes; login
// shows its message and how long it asks to wait, not "not an Apron
// server".
func TestN43_LoginServerAtCapacity(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`)
	c.Close()
	want := "login: " + srv.URL + ": Server at capacity (the server asks to wait 30s)"
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), want) {
		t.Errorf("exit %d, want %q:\n%s", code, want, r.stderr.String())
	}
}

// Without a terminal, the redirect is read from stdin as a line.
func TestLoginNotATerminal(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{noTTY: true}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, q.Get("redirect_uri")+"?code=C&state="+q.Get("state")+"\n")
	finish(t, c, q, "C", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	if r.term.reraw.Load() != 0 || strings.Contains(r.stderr.String(), "\x1b") || r.tty.String() != "" {
		t.Errorf("terminal handling without a terminal:\n%q", r.stderr.String())
	}
}

// docs/DESIGN.md §7.3 step 6: a browser is started only when one is
// plausibly local, and never with --no-browser.
func TestLoginStartsBrowser(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  map[string]string
		goos string
		args []string
		want bool
	}{
		{"display", map[string]string{"DISPLAY": ":0"}, "linux", nil, true},
		{"wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, "linux", nil, true},
		{"headless", nil, "linux", nil, false},
		{"mac", nil, "darwin", nil, true},
		{"mac over ssh", map[string]string{"SSH_CONNECTION": "a b c d"}, "darwin", nil, false},
		{"--no-browser", map[string]string{"DISPLAY": ":0"}, "linux", []string{"--no-browser"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{env: tt.env, goos: tt.goos}, append(tt.args, srv.URL)...)
			begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			waitFor(t, r.stderr, "Ctrl+C cancels > ")
			got := r.browser.String()
			if tt.want != (got != "") {
				t.Errorf("browser %q", got)
			}
			if tt.want {
				u, _ := url.Parse(strings.TrimSpace(got))
				if u.Query().Get("state") != q.Get("state") || !strings.Contains(r.stderr.String(), "A browser was started on this machine.") {
					t.Errorf("browser got %q", got)
				}
			}
		})
	}
}

// ownPrompt matches a prompt as out.Prompt writes it.
var ownPrompt = regexp.MustCompile(`\r([^\r\n\x1b]*)\x1b\[K`)

// V-S-5: a hostile server's title, welcome, error messages, and identity
// reach the output only sanitized; the only escape sequences are our own.
func TestLoginHostileServerPrintsNoEscapes(t *testing.T) {
	// Each payload ends in a marker, so no hostile byte stands just before
	// a line end or a prompt's erase, which the check below rewrites.
	evil := hostile.JSON(hostile.All) + "~"
	// The welcome is markdown with the payload in bold, a list and a link
	// text; render's own SGR is the only one allowed in the output.
	md := "**W" + evil + "**\\n\\n- item " + evil + "\\n- [link " + evil + "](https://example.org/x)"
	// The full payload holds a ] and line breaks, which end a link's text
	// before it forms; this one has neither, so a real link is drawn with
	// hostile text in it (the security review).
	linkEvil := hostile.JSON(strings.Map(func(r rune) rune {
		if r == '[' || r == ']' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, hostile.All)) + "~"
	md += "\\n- [L" + linkEvil + "](https://example.org/y)"
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token"],"title":"T` + evil + `","welcome":"` + md + `","labels":{"webauthn":"L` + evil + `"}}`)
	r.pickPage(t, `{"apron":10,"auth":["webauthn","token"],"title":"T`+evil+`","welcome":"`+md+`","labels":{"webauthn":"L`+evil+`"}}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`&x=%24(id)%60id%60"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&error=E"+url.QueryEscape(hostile.All+"~")+"&state="+q.Get("state")+"\r")
	r.wait(t)

	srv2 := fakeserver.Start(t)
	r2 := startLogin(t, loginOpts{}, srv2.URL)
	c2 := begin(t, r2, srv2, passkeyServer)
	q2 := r2.link(t, 1)
	r2.term.typeKeys(t, "?code=C&state="+q2.Get("state")+"\r")
	f2, _ := expectAuth(t, c2)
	c2.Send(`{"id":"` + f2.ID + `","error":{"code":-32001,"message":"D` + evil + `"}}`)
	r2.wait(t)

	srv3 := fakeserver.Start(t)
	r3 := startLogin(t, loginOpts{}, srv3.URL)
	c3 := begin(t, r3, srv3, passkeyServer)
	q3 := r3.link(t, 1)
	r3.term.typeKeys(t, "?code=C&state="+q3.Get("state")+"\r")
	f3, _ := expectAuth(t, c3)
	c3.Reply(f3.ID, `{"you":{"user_id":"u`+evil+`","name":"N`+evil+`"},"token":"t"}`)
	r3.wait(t)

	for i, run := range []*loginRun{r, r2, r3} {
		all := run.stdout.String() + run.stderr.String()
		// Ours: a prompt (out.Prompt: CR, the line, erase to its end),
		// bracketed paste on and off, and CR LF ending a line on the raw
		// terminal.
		all = ownPrompt.ReplaceAllString(all, "$1")
		for _, ours := range []string{"\x1b[?2004h", "\x1b[?2004l"} {
			all = strings.ReplaceAll(all, ours, "")
		}
		all = strings.ReplaceAll(all, "\r\n", "\n")
		// render's own SGR: bold, faint, underline, blue, and the reset.
		hostile.Check(t, fmt.Sprintf("run %d", i+1), all, map[string]bool{"\x1b[1m": true, "\x1b[2m": true, "\x1b[4m": true, "\x1b[34m": true, "\x1b[m": true})
	}
	for _, sub := range []string{"Sign in to T~ (", "the sign-in failed: E\uFFFD~", "\x1b[1mW", "item ", "\x1b[4mL", "\x1b[34mhttps://example.org/y\x1b[m"} {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("output lacks %q:\n%s", sub, r.stderr.String())
		}
	}
	if !strings.Contains(r2.stderr.String(), "the server refused the sign-in: D~") {
		t.Errorf("output:\n%s", r2.stderr.String())
	}
	if !strings.Contains(r3.stderr.String(), "Signed in as N~ (@u~") {
		t.Errorf("output:\n%s", r3.stderr.String())
	}
}

// S-M7: the debug log of a login holds no code, verifier, state, token, or
// full page URL.
func TestLoginDebugLog(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, "--debug", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	r.pickPage(t, passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`&secret_path_PAGE=1"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=SECRET_CODE&state="+q.Get("state")+"\r")
	f, p := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"SECRET_TOKEN"}`)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	b, err := os.ReadFile(debugLogPath(t, r.stateDir, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"SECRET", "secret_path_PAGE", q.Get("state"), p.CodeVerifier} {
		if strings.Contains(string(b), secret) {
			t.Errorf("debug.log holds %q:\n%s", secret, b)
		}
	}
	if !strings.Contains(string(b), `"code_verifier":"[redacted]"`) {
		t.Errorf("debug.log lacks the finish:\n%s", b)
	}
}

func TestLoginArgs(t *testing.T) {
	for _, tt := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"a", "b"}, 2, "unexpected argument b"},
		{[]string{"--callback-port", "70000", "a"}, 2, "--callback-port must be a port number"},
		{[]string{"--name", "x\x1b", "a"}, 2, "control characters"},
		{nil, 2, "no server address given"},
		{[]string{"--help"}, 0, "usage: apron-tui login"},
	} {
		r := startLogin(t, loginOpts{}, tt.args...)
		if code := r.wait(t); code != tt.code || !strings.Contains(r.stderr.String(), tt.msg) {
			t.Errorf("%q: exit %d:\n%s", tt.args, code, r.stderr.String())
		}
	}
}

// saveAccount asks again when the stored account changes to yet another
// user while the question is open.
func TestSaveAccountAsksAgain(t *testing.T) {
	addr := "wss://chat.example/"
	sd, _ := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
	store := auth.NewStore(sd)
	var asked []string
	var mu sync.Mutex
	err := saveAccount(t.Context(), store, addr, auth.Account{Scheme: "token", Token: "A", UserID: "ada"}, func(stored string, _ error, _ string) bool {
		mu.Lock()
		asked = append(asked, stored)
		mu.Unlock()
		if stored == "bob" {
			// Another process stores carol meanwhile.
			h, _ := store.Lock(t.Context(), addr)
			if err := h.Save(auth.Account{Scheme: "token", Token: "C", UserID: "carol"}); err != nil {
				t.Error(err)
			}
			h.Unlock()
		}
		return true
	})
	if err != nil || strings.Join(asked, ",") != "bob,carol" {
		t.Errorf("err %v, asked %v", err, asked)
	}
	if a, _, _ := store.Load(addr); a.UserID != "ada" {
		t.Errorf("stored %q", a.UserID)
	}
}

func TestCountdown(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Minute:               "10:00",
		9*time.Minute + 58*time.Second: "9:58",
		5 * time.Second:                "0:05",
		-time.Second:                   "0:00",
	} {
		if got := countdown(d); got != want {
			t.Errorf("countdown(%v) = %q, want %q", d, got, want)
		}
	}
}

// Without a terminal, a redirect piped in is taken when stdin ends, also
// without a line break, and not read as a cancel.
func TestLoginPipedStdinEOF(t *testing.T) {
	for name, end := range map[string]string{"line": "\n", "no line break": ""} {
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			r := startLogin(t, loginOpts{noTTY: true}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, q.Get("redirect_uri")+"?code=C&state="+q.Get("state")+end)
			r.term.w.Close()
			finish(t, c, q, "C", adaResult)
			if code := r.wait(t); code != 0 {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
		})
	}
}

// Without a terminal, stdin that ended leaves the loopback redirect.
func TestLoginStdinEndedLoopback(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{noTTY: true}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.w.Close()
	time.Sleep(200 * time.Millisecond)
	resp, err := http.Get(q.Get("redirect_uri") + "?code=C&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	finish(t, c, q, "C", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// V-UX-1: the cancel keys work while the begin and the finish wait for the
// server, not only at the prompt.
func TestLoginCancelWhileWaitingForServer(t *testing.T) {
	t.Run("begin", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		r.pickPage(t, passkeyServer)
		c.Expect("auth") // no reply
		r.term.typeKeys(t, "\x03")
		if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
		if r.term.raw.Load() {
			t.Error("the terminal was left in raw mode")
		}
	})
	t.Run("finish", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := begin(t, r, srv, passkeyServer)
		q := r.link(t, 1)
		r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
		c.Expect("auth") // no reply
		r.term.typeKeys(t, "\x1b")
		if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
	})
}

// docs/DESIGN.md §7.2 row 3: a refused webauthn begin falls through to
// external.
func TestLoginBeginErrorFallsThrough(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","external","token"]}`)
	r.pickPage(t, `{"apron":10,"auth":["webauthn","external","token"]}`)
	f, _ := expectAuth(t, c)
	c.ReplyError(f.ID, -32001, "This connection sends no Origin")
	f, p := expectAuth(t, c)
	if p.Scheme != "external" {
		t.Fatalf("second begin %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=CX&state="+q.Get("state")+"\r")
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}

	// With no page left, the first refusal is reported.
	srv2 := fakeserver.Start(t)
	r2 := startLogin(t, loginOpts{}, srv2.URL)
	c2 := srv2.Accept()
	c2.SendServer(passkeyServer)
	r2.pickPage(t, passkeyServer)
	f, _ = expectAuth(t, c2)
	c2.ReplyError(f.ID, -32001, "no passkeys here")
	if code := r2.wait(t); code != 1 || !strings.Contains(r2.stderr.String(), "the server refused to start the sign-in: no passkeys here") {
		t.Errorf("exit %d:\n%s", code, r2.stderr.String())
	}
}

// A loopback redirect without a code says so and keeps the prompt open;
// the address can still be pasted.
func TestLoginLoopbackWithoutCode(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	resp, err := http.Get(q.Get("redirect_uri") + "?state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitFor(t, r.stderr, "no code")
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.3 step 9: a connection that heard nothing for too long
// is replaced before the finish. The code goes once, on a new bare
// connection that sends no Origin and no token first (S-L3, N45).
func TestLoginSilentConnectionRedials(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	r := startLogin(t, loginOpts{stateDir: sd, silent: true}, "--replace", srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	if o := c2.Header.Get("Origin"); o != "" {
		t.Errorf("Origin %q on the new connection", o)
	}
	c2.SendServer(passkeyServer)
	finish(t, c2, q, "C", adaResult)
	c.ExpectClosed() // the old connection got no finish
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// The code is sent at most once on a redialed connection: when the
// connection of a silent redial is lost too, login stops instead of
// sending the code a third time.
func TestLoginSilentRedialSendsOnce(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{silent: true}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	c2 := srv.Accept()
	c2.SendServer(passkeyServer)
	expectAuth(t, c2)
	c2.Close()
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed()
	if n := srv.Hits(); n != 2 {
		t.Errorf("%d connections, want 2", n)
	}
	checkNothingStored(t, r, srv.URL)
}

// N54: a finish whose reply was lost is sent once more, on a new bare
// connection. When the server then refuses it (the code may have been used
// by the first), the message says what happened.
func TestN54_FinishRetriedAfterLostReply(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	expectAuth(t, c)
	c.Close()
	c2 := srv.Accept()
	if o := c2.Header.Get("Origin"); o != "" {
		t.Errorf("Origin %q on the new connection", o)
	}
	c2.SendServer(passkeyServer)
	f, p := expectAuth(t, c2)
	if p.Code != "C" || p.Step != "finish" || p.Token != "" {
		t.Errorf("retried finish %s", f.Params)
	}
	c2.ReplyError(f.ID, -32001, "Invalid or expired code")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	for _, sub := range []string{"the server refused the sign-in: Invalid or expired code", "the connection was lost after the code was sent", "apron-tui login"} {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("output lacks %q:\n%s", sub, r.stderr.String())
		}
	}
}

// A signal while the replace question waits ends login, with the terminal
// restored and the stored account kept.
func TestLoginReplaceQuestionInterrupted(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	before, _ := os.ReadFile(path)
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
	r.cancel()
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account changed")
	}
	if r.term.raw.Load() {
		t.Error("the terminal was left in raw mode")
	}
}

// The replace prompt is redrawn on one row: a long user id is shortened in
// it (docs/DESIGN.md §7.1); the line above names it whole.
func TestLoginReplacePromptShort(t *testing.T) {
	srv := fakeserver.Start(t)
	long := strings.Repeat("b", 60)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: long})
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", `{"you":{"user_id":"`+strings.Repeat("a", 60)+`"},"token":"st_A"}`)
	waitFor(t, r.stderr, "The stored account of this server is @"+long+"'s.")
	waitFor(t, r.stderr, "? [y/N] ")
	out := r.stderr.String()
	prompt := out[strings.LastIndex(out, "\r")+1:]
	if n := len([]rune(strings.TrimSuffix(prompt, "\x1b[K"))); n > 40 || !strings.Contains(prompt, "…") {
		t.Errorf("prompt %q, %d columns", prompt, n)
	}
	r.term.typeKeys(t, "n")
	r.wait(t)
}

// docs/DESIGN.md §7.2 row 3: a begin whose page address is not usable
// falls through to the next page sign-in, as one without external does.
func TestLoginInvalidPageFallsThrough(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","external","token"]}`)
	r.pickPage(t, `{"apron":10,"auth":["webauthn","external","token"]}`)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"external":{"url":"https://127.0.0.1@evil.example/passkey"}}`)
	f, p := expectAuth(t, c)
	if p.Scheme != "external" {
		t.Fatalf("second begin %s", f.Params)
	}
	c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=CX&state="+q.Get("state")+"\r")
	f, _ = expectAuth(t, c)
	c.Reply(f.ID, adaResult)
	if code := r.wait(t); code != 0 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A passkey begin without a page, and no other page sign-in.
func TestLoginNoPageForTerminal(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	r.pickPage(t, passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"challenge_id":"ch","public_key":{"rpId":"127.0.0.1"}}`)
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "has no page for terminal clients") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.3 step 8: a declined sign-in that comes back through
// the listener ends the sign-in, as a pasted one does.
func TestLoginLoopbackDeclined(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	resp, err := http.Get(q.Get("redirect_uri") + "?error=access_denied&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "declined") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
	c.ExpectClosed()
	checkNothingStored(t, r, srv.URL)
}

// With stdin ended, a paste from an older attempt cannot be followed by
// Enter: the message does not offer it.
func TestLoginStalePasteAtEOF(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{noTTY: true, wait: 300 * time.Millisecond}, srv.URL)
	begin(t, r, srv, passkeyServer)
	q1 := r.link(t, 1)
	waitFor(t, r.stderr, "The time is up")
	r.term.typeKeys(t, "\n")
	r.link(t, 2)
	r.term.typeKeys(t, "?code=C&state="+q1.Get("state")+"\n")
	r.term.w.Close()
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	tail := r.stderr.String()[strings.LastIndex(r.stderr.String(), "login: "):]
	if !strings.Contains(tail, "older sign-in attempt, and stdin has ended") || strings.Contains(tail, "Enter") {
		t.Errorf("output:\n%s", r.stderr.String())
	}
}

// Without a terminal nobody can be asked before another user's account is
// replaced: login says so before the link, not after the code is used.
func TestLoginNoTerminalStoredOtherWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, srv.URL)
	begin(t, r, srv, passkeyServer)
	r.link(t, 1)
	out := r.stderr.String()
	note := strings.Index(out, "the stored account of this server is @bob's")
	if note < 0 || note > strings.Index(out, "1. Open this link") || !strings.Contains(out, "--replace") {
		t.Errorf("output:\n%s", out)
	}
}

// docs/DESIGN.md §7.2: the label of the scheme in use is shown.
func TestLoginShowsLabel(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	begin(t, r, srv, `{"apron":10,"auth":["webauthn","token"],"labels":{"webauthn":"Passkey of Example"}}`)
	r.link(t, 1)
	waitFor(t, r.stderr, "Sign in with: Passkey of Example")
	r.term.typeKeys(t, "\x03")
	r.wait(t)
}

// After the code was sent, an error that leaves its fate unknown says to
// run login again (N54).
func TestFinishError(t *testing.T) {
	for _, tt := range []struct {
		err     error
		retried bool
		want    string
	}{
		{&proto.Error{Code: -32001, Message: "bad code"}, false, "the server refused the sign-in: bad code"},
		{&proto.Error{Code: -32001, Message: "bad code"}, true, "the server refused the sign-in: bad code (the connection was lost after the code was sent, and the server may have used the code then; run apron-tui login again)"},
		{client.ErrLost, true, "the connection was lost after the code was sent; run apron-tui login again"},
		{client.ErrNoReply, false, "no reply to sign-in from the server, and the server may have used the code; run apron-tui login again"},
		{client.ErrLost, false, "the connection was lost after the code was sent; run apron-tui login again"},
		{context.Canceled, false, "context canceled"},
	} {
		if got := finishError(tt.err, tt.retried).Error(); got != tt.want {
			t.Errorf("%v, %v: %q", tt.err, tt.retried, got)
		}
	}
	// N57: an addition names what to check before trying again.
	if got := finishErrorFor(client.ErrLost, true, "check X").Error(); got != "the connection was lost after the code was sent; check X" {
		t.Errorf("addition: %q", got)
	}
}

// N54: when the redial after a lost finish fails, the message still says
// the code went out.
func TestN54_RedialFailsAfterLostReply(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startLogin(t, loginOpts{}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	expectAuth(t, c)
	c.Close()
	c2 := srv.Accept()
	c2.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`)
	c2.Close()
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "Server at capacity") || !strings.Contains(r.stderr.String(), "run apron-tui login again") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// A signal while the account is saved (here: the token lock is held by
// another process) is a cancel, not a storage error.
func TestLoginCancelledWhileSaving(t *testing.T) {
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	r.cancel()
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "sign-in cancelled") || strings.Contains(r.stderr.String(), "could not be stored") {
		t.Errorf("exit %d:\n%s", code, r.stderr.String())
	}
}

// The replace prompt is cut by terminal columns: wide characters count
// two.
func TestShortIdentWidth(t *testing.T) {
	for _, tt := range []struct {
		id   string
		want string
	}{
		{"ada", "ada"},
		{"abcdefghijklmn", "abcdefghijklmn"},
		{"abcdefghijklmno", "abcdefghijklm…"},
		{"漢字漢字漢字漢字漢字", "漢字漢字漢字…"},
	} {
		got := shortIdent(tt.id, 14)
		if got != tt.want || sanitize.StringWidth(got) > 14 {
			t.Errorf("%q: %q (%d columns)", tt.id, got, sanitize.StringWidth(got))
		}
	}
}

// mustConnect fails the test at once when login exits before it reaches
// the server.
func (r *loginRun) mustConnect(t *testing.T, srv *fakeserver.Server) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for srv.Hits() == 0 {
		select {
		case c := <-r.code:
			t.Fatalf("login exited %d before connecting:\n%s", c, r.stderr.String())
		case <-deadline:
			t.Fatal("login did not connect")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// waitLoginRefused waits for login to exit and fails the test if it
// reached the server first.
func waitLoginRefused(t *testing.T, srv *fakeserver.Server, r *loginRun) int {
	t.Helper()
	code := r.wait(t)
	if srv.Hits() != 0 {
		t.Errorf("login connected before it refused:\n%s", r.stderr.String())
	}
	return code
}

// unreadableCases are the ways an account file does not read that
// --replace, or a yes, writes over (unreadableAccount in token_test.go).
var unreadableCases = []string{"invalid", "mode", "large", "symlink"}

// BACKLOG "login cannot get past an unreadable account file, even with
// --replace": login --replace writes over an account file that does not
// read, as tail --save --replace does (a link is replaced, its target
// never written). A newer file is still refused before connecting, with
// and without --replace, and its message names neither --replace nor
// logout (docs/DESIGN.md §7.7).
func TestLoginReplaceWritesOverUnreadable(t *testing.T) {
	for _, how := range unreadableCases {
		t.Run(how, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			target := unreadableAccount(t, path, how)
			var targetBefore []byte
			if target != "" {
				targetBefore, _ = os.ReadFile(target)
			}
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, "--replace", srv.URL)
			r.mustConnect(t, srv)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			if code := r.wait(t); code != 0 {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
			if a, _ := storedAccount(t, sd, srv.URL); a.UserID != "ada" || a.Token != "st_ADA_TOKEN" {
				t.Errorf("stored %+v", a)
			}
			if target != "" {
				if b, _ := os.ReadFile(target); string(b) != string(targetBefore) {
					t.Errorf("the link's target changed: %s", b)
				}
			}
		})
	}
	for _, args := range [][]string{nil, {"--replace"}} {
		t.Run("newer"+strings.ReplaceAll(strings.Join(args, ""), "-", " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			if err := persist.WritePrivate(path, []byte(`{"version":2}`)); err != nil {
				t.Fatal(err)
			}
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, append(args, srv.URL)...)
			code := waitLoginRefused(t, srv, r)
			e := r.stderr.String()
			if code != 1 || !strings.Contains(e, "newer apron-tui") || strings.Contains(e, "--replace") || strings.Contains(e, "logout") {
				t.Errorf("exit %d:\n%s", code, e)
			}
			if b, _ := os.ReadFile(path); string(b) != `{"version":2}` {
				t.Errorf("the newer file changed: %s", b)
			}
		})
	}
}

// On a terminal, login over an account file that does not read signs in,
// then asks, as for another user's account (S-M5): yes writes over it; no
// keeps it and says how to remove it.
func TestLoginAsksOverUnreadable(t *testing.T) {
	type tc struct {
		how, answer string
		replace     bool
	}
	var cases []tc
	for _, how := range unreadableCases {
		cases = append(cases, tc{how, "y", true})
	}
	cases = append(cases, tc{"invalid", "n", false}, tc{"mode", "\r", false})
	for _, tt := range cases {
		t.Run(tt.how+" "+strings.TrimSpace(tt.answer), func(t *testing.T) {
			srv := fakeserver.Start(t)
			addr, err := addr.Normalize(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			target := unreadableAccount(t, path, tt.how)
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
			r.mustConnect(t, srv)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			waitFor(t, r.stderr, "The stored account file of this server cannot be read: ")
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			r.term.typeKeys(t, tt.answer)
			code := r.wait(t)
			e := r.stderr.String()
			if !strings.Contains(e, path) {
				t.Errorf("the question does not name the file:\n%s", e)
			}
			if tt.replace {
				if a, _ := storedAccount(t, sd, srv.URL); code != 0 || a.UserID != "ada" {
					t.Errorf("exit %d, stored %+v:\n%s", code, a, e)
				}
				if target != "" {
					if b, _ := os.ReadFile(target); string(b) != string(before) {
						t.Errorf("the link's target changed: %s", b)
					}
				}
				return
			}
			after, _ := os.ReadFile(path)
			want := "login: not stored: the account file was kept. apron-tui logout " + addr + " removes it.\n"
			if code != 1 || string(after) != string(before) || !strings.Contains(e, want) {
				t.Errorf("exit %d, want %q:\n%s", code, want, e)
			}
			if target != "" {
				if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
					t.Errorf("the link was replaced: %v", err)
				}
			}
		})
	}
}

// Without a terminal and --replace, nobody can say yes: login refuses an
// account file that does not read before connecting, as today, and says
// both ways past it. --register adds a passkey to the stored account, so
// it refuses one, even with --replace, and names logout only.
func TestLoginRefusesUnreadableWithoutTerminal(t *testing.T) {
	type tc struct {
		how  string
		args []string
		hint string
	}
	var cases []tc
	for _, how := range unreadableCases {
		cases = append(cases, tc{how, nil, "login: --replace writes over it, or apron-tui logout %s removes it.\n"})
	}
	cases = append(cases,
		tc{"mode", []string{"--register"}, "login: apron-tui logout %s removes it.\n"},
		tc{"invalid", []string{"--register", "--replace"}, "login: apron-tui logout %s removes it.\n"})
	for _, tt := range cases {
		t.Run(tt.how+strings.ReplaceAll(strings.Join(tt.args, ""), "-", " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			addr, err := addr.Normalize(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			unreadableAccount(t, path, tt.how)
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, append(tt.args, srv.URL)...)
			code := waitLoginRefused(t, srv, r)
			e := r.stderr.String()
			want := fmt.Sprintf(tt.hint, addr)
			if code != 1 || !strings.Contains(e, path) || !strings.Contains(e, "\n"+want) && !strings.HasPrefix(e, want) {
				t.Errorf("exit %d, want %q:\n%s", code, want, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Errorf("the account file changed")
			}
		})
	}
}

// Under the token lock, saveAccount treats an account file that does not
// read as it treats another user's account: kept without a yes (an error,
// the file unchanged), written over with one; a newer file never. The
// file is broken after the check before connecting, so saveAccount is
// the code that meets it. The builder may change the ask callback's
// signature (the question names the read error), keeping these cases.
func TestSaveAccountUnreadableUnderLock(t *testing.T) {
	addr := "wss://chat.example/"
	ada := auth.Account{Scheme: "token", Token: "A", UserID: "ada"}
	for _, how := range unreadableCases {
		for _, answer := range []string{"none", "no", "yes"} {
			t.Run(how+" "+answer, func(t *testing.T) {
				sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
				store := auth.NewStore(sd)
				unreadableAccount(t, path, how)
				before, _ := os.ReadFile(path)
				asked := 0
				var ask func(string, error, string) bool
				if answer != "none" {
					ask = func(string, error, string) bool { asked++; return answer == "yes" }
				}
				err := saveAccount(t.Context(), store, addr, ada, ask)
				if answer == "yes" {
					if a, _, lerr := store.Load(addr); err != nil || asked != 1 || lerr != nil || a.UserID != "ada" {
						t.Errorf("err %v, asked %d, stored %+v %v", err, asked, a, lerr)
					}
					return
				}
				if err == nil {
					t.Error("saved without a yes")
				}
				if answer == "no" && asked != 1 {
					t.Errorf("asked %d times", asked)
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the account file changed")
				}
			})
		}
	}
	t.Run("newer", func(t *testing.T) {
		sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "B", UserID: "bob"})
		if err := persist.WritePrivate(path, []byte(`{"version":2}`)); err != nil {
			t.Fatal(err)
		}
		asked := 0
		err := saveAccount(t.Context(), auth.NewStore(sd), addr, ada, func(string, error, string) bool { asked++; return true })
		if !errors.Is(err, auth.ErrNewerFile) || asked != 0 {
			t.Errorf("err %v, asked %d", err, asked)
		}
		if b, _ := os.ReadFile(path); string(b) != `{"version":2}` {
			t.Errorf("the newer file changed: %s", b)
		}
	})
}

// An unsafe server directory is refused before connecting, with or
// without --replace and on a terminal or not, with today's words: neither
// --replace nor logout helps (F1, loadAccount's dirErr).
func TestLoginRefusesUnsafeServerDir(t *testing.T) {
	for _, tt := range []struct {
		name  string
		args  []string
		noTTY bool
	}{
		{"no terminal", nil, true},
		{"no terminal --replace", []string{"--replace"}, true},
		{"terminal", nil, false},
		{"terminal --replace", []string{"--replace"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			dir := filepath.Dir(path)
			mustChmod(t, dir, 0o755)
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: tt.noTTY}, append(tt.args, srv.URL)...)
			code := waitLoginRefused(t, srv, r)
			e := r.stderr.String()
			if code != 1 || !strings.Contains(e, dir) || strings.Contains(e, "writes over it") || strings.Contains(e, "logout") {
				t.Errorf("exit %d:\n%s", code, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
		})
	}
}

// F3: a signal at the question over a file that does not read cancels the
// sign-in, as at the question over another user's account
// (TestLoginReplaceQuestionInterrupted): "sign-in cancelled", not F3's
// line, the file kept and the terminal restored. With a new token (B7:
// kept through a signal while it is stored) the question still cancels,
// and warnLost's note follows.
func TestLoginUnreadableQuestionInterrupted(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		lost bool
	}{
		{"passkey", nil, false},
		{"new token", []string{"--token", "inv_X"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			unreadableAccount(t, path, "mode")
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd}, append(tt.args, srv.URL)...)
			if tt.lost {
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, adaResult)
			} else {
				c := begin(t, r, srv, passkeyServer)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				finish(t, c, q, "C", adaResult)
			}
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			r.cancel()
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "the account file was kept") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if lost := strings.Contains(e, "login: the token of @ada was not stored"); lost != tt.lost {
				t.Errorf("lost note %v:\n%s", lost, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
			if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o644 {
				t.Errorf("the file's mode changed: %v", err)
			}
			if r.term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// F5 on a terminal: --register refuses a file that does not read before
// connecting, with and without --replace, as without a terminal
// (TestLoginRefusesUnreadableWithoutTerminal), and names logout only.
func TestLoginRegisterRefusesUnreadableOnTerminal(t *testing.T) {
	for _, args := range [][]string{{"--register"}, {"--register", "--replace"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			addr, err := addr.Normalize(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			unreadableAccount(t, path, "mode")
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd}, append(args, srv.URL)...)
			code := waitLoginRefused(t, srv, r)
			e := r.stderr.String()
			want := "\nlogin: apron-tui logout " + addr + " removes it.\n"
			if code != 1 || !strings.Contains(e, path) || !strings.Contains(e, want) || strings.Contains(e, "writes over it") {
				t.Errorf("exit %d, want %q:\n%s", code, want, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
		})
	}
}

// F6 in a login run: the file breaks after the check before connecting,
// and nobody can be asked (no terminal, no --replace). login ends with
// exit 1, "login: not stored: <error>", then F4's line, then warnLost's
// note when the token was this run's only copy; the file is kept.
func TestLoginUnreadableUnderLockWithoutTerminal(t *testing.T) {
	for _, tt := range []struct {
		name   string
		args   []string
		lost   bool
		signIn func(t *testing.T, r *loginRun, srv *fakeserver.Server)
	}{
		{"passkey", nil, false, func(t *testing.T, r *loginRun, srv *fakeserver.Server) {
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
		}},
		{"new token", []string{"--token", "inv_X"}, true, func(t *testing.T, r *loginRun, srv *fakeserver.Server) {
			c := srv.Accept()
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, adaResult)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			addr, err := addr.Normalize(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			// Ada's own account: the check before connecting reads it,
			// and no question would be asked.
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "OLD", UserID: "ada"})
			r := startLogin(t, loginOpts{stateDir: sd, noTTY: true}, append(tt.args, srv.URL)...)
			r.mustConnect(t, srv)
			unreadableAccount(t, path, "mode")
			before, _ := os.ReadFile(path)
			tt.signIn(t, r, srv)
			code := r.wait(t)
			e := r.stderr.String()
			notStored := "login: not stored: "
			hint := "\nlogin: --replace writes over it, or apron-tui logout " + addr + " removes it.\n"
			i, j := strings.Index(e, notStored), strings.Index(e, hint)
			if code != 1 || i < 0 || j < i || !strings.Contains(e[i:j], path) {
				t.Errorf("exit %d:\n%s", code, e)
			}
			lostNote := "login: the token of @ada was not stored"
			if k := strings.Index(e, lostNote); tt.lost != (k > j) || !tt.lost && k >= 0 {
				t.Errorf("lost note at %d, want it after the hint: %v:\n%s", k, tt.lost, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
			if strings.Contains(e, "Stored the account") {
				t.Errorf("says stored:\n%s", e)
			}
		})
	}
}

// C8: after a yes over a file that does not read, the notes are those of
// a sign-in with nothing stored: the guest note (D1), the "only way back"
// note (N55), and no passkey note carried from the file (N59: the file's
// passkey: true for the same user is not kept). A result with no token
// that could sign back in (N53) stores nothing, asks nothing, and leaves
// the file.
func TestLoginUnreadableNotesAsNothingStored(t *testing.T) {
	for _, tt := range []struct {
		name   string
		args   []string
		server string
		result string
		user   string // asked about; "": no question (N53)
		note   string // "": no note; %s: the address
		want   auth.Account
	}{
		{"guest", []string{"--guest"}, guestServer, `{"you":{"user_id":"g1"}}`, "g1",
			"Stored as a guest for %s. A guest has no way back into this account: each later run signs in as a new guest.",
			auth.Account{Scheme: "guest", UserID: "g1"}},
		{"guest token", []string{"--guest"}, `{"apron":10,"auth":["webauthn","token","guest"]}`, `{"you":{"user_id":"g2"},"token":"st_G2"}`, "g2",
			"This token is the only way back into this account. Add a passkey with: apron-tui login --register %s",
			auth.Account{Scheme: "token", Token: "st_G2", UserID: "g2"}},
		{"new token", []string{"--token", "inv_X"}, passkeyServer, `{"you":{"user_id":"ada"},"token":"st_ADA"}`, "ada",
			"If this token is the only way back into this account, add a passkey with: apron-tui login --register %s",
			auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"}},
		{"no token", nil, passkeyServer, `{"you":{"user_id":"ada"}}`, "", "", auth.Account{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			// Ada's account with a passkey, unsafe by mode: its passkey
			// note must not reach the account written over it (N59).
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "OLD", UserID: "ada", Passkey: true})
			unreadableAccount(t, path, "mode")
			before, _ := os.ReadFile(path)
			r := startLogin(t, loginOpts{stateDir: sd}, append(tt.args, srv.URL)...)
			r.mustConnect(t, srv)
			if tt.args == nil {
				c := begin(t, r, srv, tt.server)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				finish(t, c, q, "C", tt.result)
			} else {
				c := srv.Accept()
				c.SendServer(tt.server)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, tt.result)
			}
			if tt.user == "" {
				code := r.wait(t)
				e := r.stderr.String()
				if code != 1 || !strings.Contains(e, "the server gave no token to sign back in with") || strings.Contains(e, "Replace it") {
					t.Errorf("exit %d:\n%s", code, e)
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the account file changed")
				}
				return
			}
			waitFor(t, r.stderr, "The stored account file of this server cannot be read: ")
			waitFor(t, r.stderr, "Replace it with @"+tt.user+"? [y/N] ")
			r.term.typeKeys(t, "y")
			if code := r.wait(t); code != 0 {
				t.Fatalf("exit %d:\n%s", code, r.stderr.String())
			}
			want := []string{strings.ReplaceAll(tt.note, "%s", srv.URL)}
			if got := noteTexts(r.outcome); !slices.Equal(got, want) {
				t.Errorf("notes %q, want %q", got, want)
			}
			if a, ok := storedAccount(t, sd, srv.URL); !ok || a.Scheme != tt.want.Scheme || a.Token != tt.want.Token || a.UserID != tt.want.UserID || a.Passkey {
				t.Errorf("stored %+v %v", a, ok)
			}
		})
	}
}

// Server text on the new path is printed through sanitize (C10): a
// hostile user id and name at the question over a file that does not
// read, and in F3's line after a no, reach the terminal without a
// control byte.
func TestLoginUnreadableHostileServerPrintsNoEscapes(t *testing.T) {
	evil := hostile.JSON(hostile.All) + "~"
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	unreadableAccount(t, path, "invalid")
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", `{"you":{"user_id":"u`+evil+`","name":"N`+evil+`"},"token":"t"}`)
	waitFor(t, r.stderr, "The stored account file of this server cannot be read: ")
	waitFor(t, r.stderr, "? [y/N] ")
	r.term.typeKeys(t, "n")
	if code := r.wait(t); code != 1 {
		t.Fatalf("exit %d:\n%s", code, r.stderr.String())
	}
	all := ownPrompt.ReplaceAllString(r.stdout.String()+r.stderr.String(), "$1")
	for _, ours := range []string{"\x1b[?2004h", "\x1b[?2004l"} {
		all = strings.ReplaceAll(all, ours, "")
	}
	all = strings.ReplaceAll(all, "\r\n", "\n")
	hostile.Check(t, "unreadable", all, nil)
	if !strings.Contains(all, "Replace it with @u") || !strings.Contains(all, "login: not stored: the account file was kept.") {
		t.Errorf("output:\n%s", all)
	}
}

// BACKLOG "Ctrl+C at login's replace question is a no, not a cancel":
// Ctrl+C, Ctrl+D or a lone Esc typed at either replace question (over
// another user's account, over an account file that does not read)
// cancels the sign-in, as the raw-mode prompts do (docs/DESIGN.md §7.1)
// and as a signal at the question does (TestLoginReplaceQuestionInterrupted,
// TestLoginUnreadableQuestionInterrupted): exit 1, "sign-in cancelled",
// the outcome cancelled, no "was kept" line, the file unchanged and the
// terminal restored. With a new token (B7) the question still cancels,
// and warnLost's note follows.
func TestLoginReplaceQuestionCancelKeys(t *testing.T) {
	type tc struct {
		question, key string
		lost          bool
	}
	var cases []tc
	for _, q := range []string{"other", "unreadable"} {
		for _, k := range []string{"\x03", "\x04", "\x1b"} {
			cases = append(cases, tc{q, k, false})
		}
		cases = append(cases, tc{q, "\x03", true})
	}
	for _, tt := range cases {
		name := fmt.Sprintf("%s %q lost=%v", tt.question, tt.key, tt.lost)
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			if tt.question == "unreadable" {
				unreadableAccount(t, path, "mode")
			}
			before, _ := os.ReadFile(path)
			var args []string
			if tt.lost {
				args = []string{"--token", "inv_X"}
			}
			r := startLogin(t, loginOpts{stateDir: sd}, append(args, srv.URL)...)
			if tt.lost {
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, adaResult)
			} else {
				c := begin(t, r, srv, passkeyServer)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				finish(t, c, q, "C", adaResult)
			}
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			r.term.typeKeys(t, tt.key)
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "was kept") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if lost := strings.Contains(e, "login: the token of @ada was not stored"); lost != tt.lost {
				t.Errorf("lost note %v:\n%s", lost, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
			if r.term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// Keys that end (stdin closed) at the replace question stay a no, not a
// cancel: the "was kept" line, exit 1, outcome not cancelled.
func TestLoginReplaceQuestionKeysEndIsNo(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	before, _ := os.ReadFile(path)
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
	r.term.w.Close()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.cancelled || !strings.Contains(e, "was kept") || strings.Contains(e, "sign-in cancelled") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account changed")
	}
}

// A cancel key typed while login waits for the token lock, before the
// replace question shows, is not dropped with the keys typed ahead of
// it: once the lock is free, the sign-in is cancelled without the
// question (raw mode turns off the terminal's own Ctrl+C, docs/DESIGN.md
// §7.1). Each key, at either question, with a plain key read on its own
// first. With a new token (B7, N55) the question is still asked after the
// key, and a cancel key at it cancels, with warnLost's note. This test frees
// the lock before it looks for the exit; that the wait ends before the
// lock is free (no new token) is TestLoginCancelKeyEndsLockWait's.
func TestLoginReplaceCancelKeyDuringLockWait(t *testing.T) {
	type tc struct {
		question, key string
		lost          bool
	}
	var cases []tc
	for _, q := range []string{"other", "unreadable"} {
		for _, k := range []string{"\x03", "\x04", "\x1b"} {
			cases = append(cases, tc{q, k, false})
		}
		cases = append(cases, tc{q, "\x03", true})
	}
	for _, tt := range cases {
		t.Run(fmt.Sprintf("%s %q lost=%v", tt.question, tt.key, tt.lost), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			if tt.question == "unreadable" {
				unreadableAccount(t, path, "mode")
			}
			before, _ := os.ReadFile(path)
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			var args []string
			if tt.lost {
				args = []string{"--token", "inv_X"}
			}
			r := startLogin(t, loginOpts{stateDir: sd}, append(args, srv.URL)...)
			if tt.lost {
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, adaResult)
			} else {
				c := begin(t, r, srv, passkeyServer)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				finish(t, c, q, "C", adaResult)
			}
			waitFor(t, r.stderr, "Signed in as")
			time.Sleep(100 * time.Millisecond)
			r.term.typeKeys(t, "x")
			time.Sleep(50 * time.Millisecond)
			r.term.typeKeys(t, tt.key)
			time.Sleep(100 * time.Millisecond)
			h.Unlock()
			var code int
			deadline := time.After(15 * time.Second)
			for done := false; !done; {
				select {
				case code = <-r.code:
					done = true
				case <-deadline:
					t.Fatalf("login did not exit:\n%s", r.stderr.String())
				case <-time.After(10 * time.Millisecond):
					if strings.Contains(r.stderr.String(), "Replace it with") {
						// With a new token (N55) the question is still
						// asked after the key; a cancel key answers it.
						r.term.typeKeys(t, tt.key)
						code = r.wait(t)
						done = true
					}
				}
			}
			e := r.stderr.String()
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "Replace it with") != tt.lost || strings.Contains(e, "was kept") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if lost := strings.Contains(e, "login: the token of @ada was not stored"); lost != tt.lost {
				t.Errorf("lost note %v:\n%s", lost, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
			if r.term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// A plain key typed while login waits for the token lock is still not
// the replace question's answer: a y typed ahead is dropped, the question
// is asked, and n at it keeps the stored account (F4).
func TestLoginReplaceTypedAheadYesIsDropped(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	before, _ := os.ReadFile(path)
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	r.term.typeKeys(t, "y")
	time.Sleep(100 * time.Millisecond)
	h.Unlock()
	waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
	r.term.typeKeys(t, "n")
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.cancelled || !strings.Contains(e, "the stored account of @bob was kept") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account file changed")
	}
}

// A unit test of guard and askReplace for the case direct keeps a
// sign-in after a cancel key (the server signed in before the guard read
// it, so the sign-in is kept and keyCancel reset): the user presses the
// key again, as nothing seemed to happen, after the guard has ended. The
// replace question's drain does not read that key as a cancel, and the
// question is asked (found by the fix's re-check and second review).
func TestLoginGuardLeftoverCancelKeyIsNotReplaceCancel(t *testing.T) {
	for _, k := range []string{"\x03", "\x04", "\x1b"} {
		t.Run(fmt.Sprintf("%q", k), func(t *testing.T) {
			keys := make(chan []byte, 16)
			e := &syncBuf{}
			s := &pageSignIn{raw: true, keys: keys, e: out.New(e)}
			gctx, end := s.guard(t.Context())
			keys <- []byte("\x03")
			<-gctx.Done()
			end()
			if !s.keyCancel.Load() {
				t.Fatal("the guard did not take the cancel key")
			}
			s.keyCancel.Store(false) // direct: the sign-in is kept
			keys <- []byte(k)        // pressed again, after the guard ended
			got := make(chan bool, 1)
			go func() { got <- s.askReplace(t.Context(), "bob", nil, "ada") }()
			waitFor(t, e, "Replace it with @ada? [y/N] ")
			keys <- []byte("n")
			if yes := <-got; yes || s.replaceCancel {
				t.Errorf("yes %v, cancelled %v, want a plain no:\n%s", yes, s.replaceCancel, e.String())
			}
		})
	}
}

// BACKLOG "login asks the replace question a second time with no keys":
// after a yes, another login run changes the stored account again (to
// yet another user's, or to a file that does not read) before this run
// stores. The reader has stopped by then (B6), so nobody could answer a
// second question: it is not printed, and the sign-in ends as when
// nobody can be asked (exit 1, not cancelled, nothing stored), with
// warnLost's note only when the new token was the only copy.
func TestLoginReplaceNoSecondQuestion(t *testing.T) {
	for _, tt := range []struct {
		name  string
		then  string // what the other run leaves: "carol" or "unreadable"
		lost  bool
		wants []string
	}{
		{"carol", "carol", false, []string{"login: not stored: the stored account of this server is @carol's. --replace replaces it."}},
		{"carol lost", "carol", true, []string{"login: not stored: the stored account of this server is @carol's. --replace replaces it.", "login: the token of @ada was not stored"}},
		{"unreadable", "unreadable", false, []string{"login: not stored: ", "login: --replace writes over it, or apron-tui logout "}},
		{"unreadable lost", "unreadable", true, []string{"login: not stored: ", "login: --replace writes over it, or apron-tui logout ", "login: the token of @ada was not stored"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			var args []string
			if tt.lost {
				args = []string{"--token", "inv_X"}
			}
			r := startLogin(t, loginOpts{stateDir: sd}, append(args, srv.URL)...)
			if tt.lost {
				c := srv.Accept()
				c.SendServer(passkeyServer)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, adaResult)
			} else {
				c := begin(t, r, srv, passkeyServer)
				q := r.link(t, 1)
				r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
				finish(t, c, q, "C", adaResult)
			}
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			r.term.typeKeys(t, "y")
			waitKeysStopped(t, r, h)
			// The other run's write, while this one waits for the lock.
			if tt.then == "carol" {
				if err := h.Save(auth.Account{Scheme: "token", Token: "CAROL", UserID: "carol"}); err != nil {
					h.Unlock()
					t.Fatal(err)
				}
			} else {
				unreadableAccount(t, path, "mode")
			}
			before, _ := os.ReadFile(path)
			h.Unlock()
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || r.outcome.cancelled {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if n := strings.Count(e, "Replace it with"); n != 1 {
				t.Errorf("the replace question was printed %d times:\n%s", n, e)
			}
			for _, w := range tt.wants {
				if !strings.Contains(e, w) {
					t.Errorf("missing %q:\n%s", w, e)
				}
			}
			if lost := strings.Contains(e, "login: the token of @ada was not stored"); lost != tt.lost {
				t.Errorf("lost note %v:\n%s", lost, e)
			}
			if strings.Contains(e, "was kept") {
				t.Errorf("a 'was kept' line:\n%s", e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
		})
	}
}

// BACKLOG "A cancel key during login's redial is not acted on": the
// connection died while the token prompt was open, so run dials again
// under a guard; a cancel key read during that redial cancels the
// sign-in as one during the first dial does, though the dial itself
// succeeds: the new connection is closed and nothing is sent on it.
func TestLoginCancelKeyDuringRedial(t *testing.T) {
	for _, key := range []string{"\x03", "\x04", "\x1b"} {
		t.Run(fmt.Sprintf("%q", key), func(t *testing.T) {
			srv := fakeserver.Start(t)
			var dials atomic.Int32
			redialing, release := make(chan struct{}), make(chan struct{})
			dial := func(ctx context.Context, cfg client.Config) (*client.Bare, error) {
				if dials.Add(1) == 2 {
					close(redialing)
					<-release
					// The dial succeeds although the key was read.
					ctx = context.WithoutCancel(ctx)
				}
				return client.DialBare(ctx, cfg)
			}
			r := startLogin(t, loginOpts{dialBare: dial}, "--token-stdin", srv.URL)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			waitFor(t, r.stderr, "Token (not shown) > ")
			c.Close()
			time.Sleep(100 * time.Millisecond)
			r.term.typeKeys(t, "st_X\r")
			select {
			case <-redialing:
			case <-time.After(10 * time.Second):
				t.Fatalf("no redial:\n%s", r.stderr.String())
			}
			r.term.typeKeys(t, key)
			time.Sleep(100 * time.Millisecond)
			close(release)
			c2 := srv.Accept()
			c2.SendServer(passkeyServer)
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if strings.Contains(e, "Signing in...") || strings.Contains(e, "already signed in") {
				t.Errorf("a sign-in was sent:\n%s", e)
			}
			c2.ExpectClosed()
			if _, ok := storedAccount(t, r.stateDir, srv.URL); ok {
				t.Error("an account was stored")
			}
		})
	}
}

// BACKLOG "A passkey sign-in kept after a cancel key says nothing": a
// cancel key that the guard around a page sign-in's finish reads after the
// server answered leaves the sign-in kept, with the line direct prints
// (the sign-in happened), and cancels nothing later. The hook types the
// key once the finish has been answered, while the guard still reads.
func TestN54_PageFinishKeptAfterCancelKey(t *testing.T) {
	const kept = "The server had already signed in when the key was pressed: the sign-in is kept."
	for _, key := range []string{"\x03", "\x04", "\x1b"} {
		t.Run("login "+fmt.Sprintf("%q", key), func(t *testing.T) {
			srv := fakeserver.Start(t)
			var r *loginRun
			var once sync.Once
			hook := func() {
				once.Do(func() {
					r.term.typeKeys(t, key)
					r.awaitKey(t) // the reader has the key
				})
			}
			r = startLogin(t, loginOpts{afterFinish: hook}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			code := r.wait(t)
			e := r.stderr.String()
			if code != 0 || r.outcome.cancelled || strings.Count(e, kept) != 1 {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if a, ok := storedAccount(t, r.stateDir, srv.URL); !ok || a.UserID != "ada" {
				t.Errorf("stored %+v %v", a, ok)
			}
		})
	}
	// With --register the run goes on to the new passkey's link (decided
	// 2026-12-20): the stale key cancels nothing there, and a cancel key
	// typed at its prompt still does.
	t.Run("register goes on", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
		var r *loginRun
		var once sync.Once
		hook := func() {
			once.Do(func() {
				r.term.typeKeys(t, "\x03")
				r.awaitKey(t) // the reader has the key
			})
		}
		r = startLogin(t, loginOpts{stateDir: sd, afterFinish: hook}, "--register", srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		f, _ := expectAuth(t, c)
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		f, _ = pageRound(t, r, c, srv.URL, "login", 1)
		c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
		waitFor(t, r.stderr, "Now the new passkey")
		f, p := expectAuth(t, c)
		if p.Action != "register" || p.Step != "begin" {
			t.Fatalf("after the kept sign-in: %s", f.Params)
		}
		c.Reply(f.ID, `{"external":{"url":"`+pageURL(srv.URL)+`"}}`)
		r.link(t, 2)
		waitFor(t, r.stderr, "Ctrl+C cancels > ")
		r.term.typeKeys(t, "http://127\x03")
		code := r.wait(t)
		e := r.stderr.String()
		if code != 1 || !r.outcome.cancelled || strings.Count(e, kept) != 1 {
			t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
		}
		if a, _ := storedAccount(t, sd, srv.URL); a.Token != "st_ADA2" {
			t.Errorf("stored %+v", a)
		}
	})
}

// exited reports whether r's login has ended, without waiting.
func (r *loginRun) exited() (code int, ok bool) {
	select {
	case code = <-r.code:
		return code, true
	default:
		return 0, false
	}
}

// BACKLOG "A cancel key during login's wait for the token lock waits for
// the lock": while the reader still runs (a replace question may follow),
// a cancel key typed during the wait is read at once. With no new token to
// keep it ends the wait: the sign-in is cancelled while the lock is still
// held elsewhere, nothing is stored, no question is shown (F6).
func TestLoginCancelKeyEndsLockWait(t *testing.T) {
	for _, tt := range []struct{ question, key string }{
		{"other", "\x03"}, {"other", "\x04"}, {"other", "\x1b"},
		{"unreadable", "\x03"},
	} {
		t.Run(fmt.Sprintf("%s %q", tt.question, tt.key), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			if tt.question == "unreadable" {
				unreadableAccount(t, path, "mode")
			}
			before, _ := os.ReadFile(path)
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Unlock() // the lock is never freed before the exit
			r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			waitFor(t, r.stderr, "Signed in as")
			time.Sleep(100 * time.Millisecond)
			r.term.typeKeys(t, "x")
			r.term.typeKeys(t, tt.key)
			code := r.wait(t) // the lock is still held
			e := r.stderr.String()
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "Replace it with") || strings.Contains(e, "was kept") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if strings.Contains(e, "was not stored") {
				t.Errorf("a lost-token note without a new token:\n%s", e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
			if r.term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// F6 when the new token is the only copy (B7: a guest's, or a token
// sign-in's new one) (N55): the cancel key prints the saving line and the
// wait goes on. A replace question that follows the wait is still asked
// (decided 2026-12-20): y stores the token over the other account; n or a
// cancel key drops it with warnLost's note. With none to ask, the store
// finishes. (The first version of this test expected the question to end as
// cancelled unasked; the brief changed.)
func TestN55_CancelKeyDuringLockWaitKeepsNewToken(t *testing.T) {
	for _, tt := range []struct {
		name, server, result, line string
		args                       []string
	}{
		{"new token", passkeyServer, adaResult, "The new token is being saved: it is the only way back into this account. Wait...", []string{"--token", "inv_X"}},
		{"guest", `{"apron":10,"auth":["webauthn","token","guest"]}`, adaResult, "The guest's token is being saved: it is the only way back into this account. Wait...", []string{"--guest"}},
	} {
		for _, then := range []string{"y", "n", "cancel key", "same user"} {
			t.Run(tt.name+" "+then, func(t *testing.T) {
				srv := fakeserver.Start(t)
				sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
				before, _ := os.ReadFile(path)
				h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer h.Unlock()
				r := startLogin(t, loginOpts{stateDir: sd}, append(tt.args, srv.URL)...)
				c := srv.Accept()
				c.SendServer(tt.server)
				f, _ := expectAuth(t, c)
				c.Reply(f.ID, tt.result)
				waitFor(t, r.stderr, "Signed in as")
				time.Sleep(100 * time.Millisecond)
				r.term.typeKeys(t, "\x03")
				waitFor(t, r.stderr, tt.line)
				time.Sleep(100 * time.Millisecond)
				if code, ok := r.exited(); ok {
					t.Fatalf("exit %d before the lock was free:\n%s", code, r.stderr.String())
				}
				if then == "same user" {
					// The other run stored this user's account meanwhile:
					// no question is left, and the store finishes.
					if err := h.Save(auth.Account{Scheme: "token", Token: "OLD", UserID: "ada"}); err != nil {
						t.Fatal(err)
					}
				}
				h.Unlock()
				if then != "same user" {
					waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
					r.term.typeKeys(t, map[string]string{"y": "y", "n": "n", "cancel key": "\x03"}[then])
				}
				code := r.wait(t)
				e := r.stderr.String()
				if strings.Count(e, tt.line) != 1 {
					t.Errorf("output:\n%s", e)
				}
				a, ok := storedAccount(t, sd, srv.URL)
				switch then {
				case "y", "same user":
					if code != 0 || r.outcome.cancelled || !ok || a.UserID != "ada" || a.Token != "st_ADA_TOKEN" {
						t.Errorf("exit %d, stored %+v %v:\n%s", code, a, ok, e)
					}
					return
				case "n":
					if code != 1 || r.outcome.cancelled || !strings.Contains(e, "was kept") {
						t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
					}
				default:
					if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") {
						t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
					}
				}
				if !strings.Contains(e, "login: the token of @ada was not stored") {
					t.Errorf("no lost note:\n%s", e)
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the account file changed")
				}
			})
		}
	}
}

// An Esc followed by a control byte in one read ("\x1b\r": a phone's Esc,
// then Enter) is a lone Esc, as auth.PasteReader.Feed reads it, so it
// cancels at the scheme question and at the replace question too.
func TestLoginEscThenEnterCancels(t *testing.T) {
	t.Run("scheme question", func(t *testing.T) {
		srv := fakeserver.Start(t)
		r := startLogin(t, loginOpts{}, srv.URL)
		c := srv.Accept()
		c.SendServer(guestServer)
		waitFor(t, r.stderr, "Enter = passkey > ")
		r.term.typeKeys(t, "\x1b\r")
		if code := r.wait(t); code != 1 || !r.outcome.cancelled {
			t.Errorf("exit %d:\n%s", code, r.stderr.String())
		}
		c.ExpectClosed()
	})
	t.Run("replace question", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
		before, _ := os.ReadFile(path)
		r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
		c := begin(t, r, srv, passkeyServer)
		q := r.link(t, 1)
		r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
		finish(t, c, q, "C", adaResult)
		waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
		r.term.typeKeys(t, "\x1b\r")
		code := r.wait(t)
		e := r.stderr.String()
		if code != 1 || !r.outcome.cancelled || strings.Contains(e, "was kept") {
			t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Error("the account file changed")
		}
	})
}

// A cancel key pressed again after a guard took one and the sign-in went on
// (the server had already signed in, F7) is dropped before the replace
// question, whether the lock is free or held: the question is asked, as
// askReplace's drain does, and the lock's reader follows the same rule.
func TestLoginRepeatCancelKeyAfterKeptSignInIsDropped(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("lock held %v", held), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			before, _ := os.ReadFile(path)
			var h *auth.Held
			if held {
				var err error
				if h, err = auth.NewStore(sd).Lock(t.Context(), srv.URL); err != nil {
					t.Fatal(err)
				}
				defer h.Unlock()
			}
			var r *loginRun
			var once sync.Once
			hook := func() {
				once.Do(func() {
					r.term.typeKeys(t, "\x03") // the late key: the sign-in is kept
					r.awaitKey(t)              // the reader has the key
					r.term.typeKeys(t, "\x03") // pressed again
					time.Sleep(100 * time.Millisecond)
				})
			}
			r = startLogin(t, loginOpts{stateDir: sd, afterFinish: hook}, srv.URL)
			c := begin(t, r, srv, passkeyServer)
			q := r.link(t, 1)
			r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
			finish(t, c, q, "C", adaResult)
			if held {
				time.Sleep(300 * time.Millisecond)
				if code, ok := r.exited(); ok {
					t.Fatalf("exit %d while the lock was held:\n%s", code, r.stderr.String())
				}
				h.Unlock()
			}
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			r.term.typeKeys(t, "n")
			code := r.wait(t)
			e := r.stderr.String()
			if code != 1 || r.outcome.cancelled || !strings.Contains(e, "the stored account of @bob was kept") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("the account file changed")
			}
		})
	}
}

// A signal during the store after a yes (raw mode is off then, so Ctrl+C is
// a SIGINT) cancels the sign-in with a token that is kept (B7) even when
// another run changed the account meanwhile and the second question is not
// asked (F5): "sign-in cancelled" and warnLost's note, not the
// no-terminal "not stored" line.
func TestLoginSignalAfterYesWithSecondQuestionCancels(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--token", "inv_X", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, adaResult)
	waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.term.typeKeys(t, "y")
	waitKeysStopped(t, r, h)
	r.cancel() // SIGINT
	waitFor(t, r.stderr, "The new token is being saved")
	if err := h.Save(auth.Account{Scheme: "token", Token: "CAROL", UserID: "carol"}); err != nil {
		t.Fatal(err)
	}
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "not stored: the stored") || !strings.Contains(e, "login: the token of @ada was not stored") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// When no question was expected, the reader stopped before the store; if
// another run then stores another user's account before the lock is taken,
// the question is not asked (nobody could answer it): the no-terminal
// lines, as for a second question (F5).
func TestLoginNoQuestionExpectedNotAskedLater(t *testing.T) {
	srv := fakeserver.Start(t)
	sd := filepath.Join(t.TempDir(), "state")
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitKeysStopped(t, r, h)
	if err := h.Save(auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"}); err != nil {
		t.Fatal(err)
	}
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.cancelled || strings.Contains(e, "Replace it with") || !strings.Contains(e, "login: not stored: the stored account of this server is @bob's. --replace replaces it.") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// A cancel key read as the lock is taken still cancels (F6): the lock is
// released, nothing is stored, and no question is shown.
func TestLoginCancelKeyAsLockIsTaken(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	before, _ := os.ReadFile(path)
	var r *loginRun
	hook := func() {
		r.term.typeKeys(t, "\x03")
		r.awaitKey(t) // the reader has the key
	}
	r = startLogin(t, loginOpts{stateDir: sd, afterLock: hook}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.cancelled || strings.Contains(e, "Replace it with") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account file changed")
	}
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
	h.Unlock()
}

// Keys that end (stdin closed) during the wait for the lock end the
// lock's reader only: the question follows and is a plain no, with the
// "was kept" line (F4).
func TestLoginKeysEndDuringLockWaitThenQuestionIsNo(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	before, _ := os.ReadFile(path)
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitFor(t, r.stderr, "Signed in as")
	time.Sleep(100 * time.Millisecond)
	r.term.w.Close()
	time.Sleep(100 * time.Millisecond)
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.cancelled || !strings.Contains(e, "the stored account of @bob was kept") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the account file changed")
	}
}

// F7 at the finish of an addition's registration round (add's loop): the
// kept line, the passkey is added, exit 0, and the account notes it.
func TestLoginRegisterFinishKeptAfterCancelKey(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
	var r *loginRun
	var once sync.Once
	hook := func() {
		once.Do(func() {
			r.term.typeKeys(t, "\x03")
			r.awaitKey(t) // the reader has the key
		})
	}
	r = startLogin(t, loginOpts{stateDir: sd, afterFinish: hook}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "register", 1)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	code := r.wait(t)
	e := r.stderr.String()
	if code != 0 || r.outcome.cancelled || strings.Count(e, "The server had already signed in when the key was pressed: the sign-in is kept.") != 1 || !strings.Contains(e, "Added a passkey to @ada.") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
	if a, _ := storedAccount(t, sd, srv.URL); !a.Passkey || a.Token != "st_ADA" {
		t.Errorf("stored %+v", a)
	}
}

// F9, with --register, a cancel key while the token lock is awaited and
// the key reader still runs is read at once, and every cancel key counts
// (no question follows these waits).
//   - Before the new passkey's link (the sign-in with the existing passkey,
//     notePasskey) its new token is kept (N55, N59): the saving line, the
//     wait goes on, the token is stored with the passkey note, then the
//     sign-in is cancelled with no second link. That holds for a key
//     pressed again after a kept sign-in too.
//   - After the server added the passkey (finishAdd) the line says the
//     token (or the account) is being saved, and the save finishes.
//
// Each test waits for the lock wait's reader (the lockWaiting hook), not
// for time.
func TestN59_RegisterCancelKeyDuringLockWait(t *testing.T) {
	const saving = "The new token is being saved: it is the only way back into this account. Wait..."
	// before runs --register over an account with a passkey up to the
	// passkey sign-in's finish; afterFinish, when not nil, runs at it.
	before := func(t *testing.T, afterFinish func(*loginRun)) (r *loginRun, sd, addr string, h *auth.Held, waiting chan struct{}) {
		srv := fakeserver.Start(t)
		addr = srv.URL
		sd, _ = storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
		waiting = make(chan struct{}, 4)
		opts := loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} }}
		if afterFinish != nil {
			var once sync.Once
			opts.afterFinish = func() { once.Do(func() { afterFinish(r) }) }
		}
		r = startLogin(t, opts, "--register", srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		f, _ := expectAuth(t, c)
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		f, _ = pageRound(t, r, c, srv.URL, "login", 1)
		var err error
		if h, err = auth.NewStore(sd).Lock(t.Context(), srv.URL); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Unlock)
		c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
		return r, sd, addr, h, waiting
	}
	await := func(t *testing.T, waiting chan struct{}) {
		t.Helper()
		select {
		case <-waiting:
		case <-time.After(10 * time.Second):
			t.Fatal("no wait for the lock")
		}
	}
	checkCancelled := func(t *testing.T, r *loginRun, sd, addr string, h *auth.Held) {
		t.Helper()
		waitFor(t, r.stderr, saving)
		time.Sleep(100 * time.Millisecond)
		if code, ok := r.exited(); ok {
			t.Fatalf("exit %d before the lock was free:\n%s", code, r.stderr.String())
		}
		h.Unlock()
		code := r.wait(t)
		e := r.stderr.String()
		if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Count(e, saving) != 1 || strings.Contains(e, "Now the new passkey") || strings.Contains(e, "could not be updated") {
			t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
		}
		if a, _ := storedAccount(t, sd, addr); a.Token != "st_ADA2" || !a.Passkey {
			t.Errorf("stored %+v", a)
		}
	}
	t.Run("before the new passkey's link", func(t *testing.T) {
		r, sd, addr, h, waiting := before(t, nil)
		await(t, waiting)
		r.term.typeKeys(t, "\x03")
		checkCancelled(t, r, sd, addr, h)
	})
	t.Run("a repeat key after a kept sign-in acts", func(t *testing.T) {
		r, sd, addr, h, waiting := before(t, func(r *loginRun) {
			r.term.typeKeys(t, "\x03") // the late key: the sign-in is kept
			r.awaitKey(t)              // the reader has the key
		})
		await(t, waiting)
		r.term.typeKeys(t, "\x03") // pressed again: not dropped here
		checkCancelled(t, r, sd, addr, h)
		if !strings.Contains(r.stderr.String(), "the sign-in is kept") {
			t.Errorf("no kept line:\n%s", r.stderr.String())
		}
	})
	t.Run("the key arrives as the lock is taken", func(t *testing.T) {
		// A token that is not the only copy: none is returned.
		srv := fakeserver.Start(t)
		sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
		before, _ := os.ReadFile(path)
		var r *loginRun
		r = startLogin(t, loginOpts{stateDir: sd, afterLock: func() {
			r.term.typeKeys(t, "\x03")
			r.awaitKey(t) // the reader has the key
		}}, "--register", srv.URL)
		c := srv.Accept()
		c.SendServer(passkeyServer)
		f, _ := expectAuth(t, c)
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		f, _ = pageRound(t, r, c, srv.URL, "login", 1)
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		code := r.wait(t)
		e := r.stderr.String()
		if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "could not be updated") || strings.Contains(e, "Now the new passkey") {
			t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Error("the account file changed")
		}
	})
	for _, tc := range []struct{ name, result, line, token string }{
		{"with a token", `{"you":{"user_id":"ada"},"token":"st_ADA2"}`, "The passkey was added; its token is being saved. Wait...", "st_ADA2"},
		{"without a token", `{"you":{"user_id":"ada"}}`, "The passkey was added; the stored account is being updated. Wait...", "st_ADA"},
	} {
		t.Run("after the passkey was added "+tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada"})
			waiting := make(chan struct{}, 4)
			r := startLogin(t, loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} }}, "--register", srv.URL)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
			f, _ = pageRound(t, r, c, srv.URL, "register", 1)
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Unlock()
			c.Reply(f.ID, tc.result)
			await(t, waiting)
			r.term.typeKeys(t, "\x03")
			waitFor(t, r.stderr, tc.line)
			time.Sleep(100 * time.Millisecond)
			if code, ok := r.exited(); ok {
				t.Fatalf("exit %d before the lock was free:\n%s", code, r.stderr.String())
			}
			h.Unlock()
			code := r.wait(t)
			e := r.stderr.String()
			if code != 0 || r.outcome.cancelled || strings.Count(e, tc.line) != 1 || !strings.Contains(e, "Added a passkey to @ada.") {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
			if a, _ := storedAccount(t, sd, srv.URL); !a.Passkey || a.Token != tc.token {
				t.Errorf("stored %+v", a)
			}
		})
	}
}

// isCancelKey is the one rule of every raw-mode prompt's cancel key, the
// pasted-redirect reader's among them (auth.EscEndsLone).
func TestIsCancelKey(t *testing.T) {
	for _, k := range []string{"\x03", "\x04", "\x1b", "\x1b\r", "\x1b\x1b", "\x1b\x7f", "y\x03"} {
		if !isCancelKey([]byte(k)) {
			t.Errorf("%q does not cancel", k)
		}
	}
	for _, k := range []string{"\x1b[A", "y\x1b[A", "\x1bOA", "\x1bb", "\x1b[200~abc\x1b[201~", "\x1b[200~a\x1b\rb\x1b[201~", "y", "\r"} {
		if isCancelKey([]byte(k)) {
			t.Errorf("%q cancels", k)
		}
	}
}

// The unreadable-file case of TestLoginNoQuestionExpectedNotAskedLater:
// another run leaves a file that does not read after the reader stopped.
func TestLoginNoQuestionExpectedUnreadableNotAskedLater(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	if err := os.Remove(path); err != nil { // nothing stored when login starts
		t.Fatal(err)
	}
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := startLogin(t, loginOpts{stateDir: sd}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	waitKeysStopped(t, r, h)
	if err := h.Save(auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"}); err != nil {
		t.Fatal(err)
	}
	unreadableAccount(t, path, "mode")
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || r.outcome.cancelled || strings.Contains(e, "Replace it with") || !strings.Contains(e, "login: not stored: ") || !strings.Contains(e, "login: --replace writes over it, or apron-tui logout ") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// The unreadable-file case of TestLoginSignalAfterYesWithSecondQuestionCancels:
// a signal still cancels when another run left a file that does not read.
func TestLoginSignalAfterYesWithUnreadableFileCancels(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	r := startLogin(t, loginOpts{stateDir: sd}, "--token", "inv_X", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, adaResult)
	waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.term.typeKeys(t, "y")
	waitKeysStopped(t, r, h)
	r.cancel() // SIGINT
	waitFor(t, r.stderr, "The new token is being saved")
	unreadableAccount(t, path, "mode")
	h.Unlock()
	code := r.wait(t)
	e := r.stderr.String()
	if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") || strings.Contains(e, "not stored: ") || !strings.Contains(e, "login: the token of @ada was not stored") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// With the only copy of the new token (N55), a cancel key typed before the
// replace question, with the lock free (here: after the lock wait's reader
// ended), does not end the sign-in unasked: it is dropped, the question is
// asked, and y stores the token. A cancel key at the question still
// cancels, with warnLost's note.
func TestN55_CancelKeyBeforeQuestionKeepsNewToken(t *testing.T) {
	for _, answer := range []string{"y", "\x03"} {
		t.Run(fmt.Sprintf("%q", answer), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
			var r *loginRun
			var once sync.Once
			hook := func(keys <-chan []byte) {
				once.Do(func() {
					r.term.typeKeys(t, "\x03")
					for i := 0; len(keys) == 0 && i < 400; i++ {
						time.Sleep(5 * time.Millisecond) // the key reaches the channel
					}
				})
			}
			r = startLogin(t, loginOpts{stateDir: sd, afterLockWait: hook}, "--guest", srv.URL)
			c := srv.Accept()
			c.SendServer(`{"apron":10,"auth":["webauthn","token","guest"]}`)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, adaResult)
			waitFor(t, r.stderr, "Replace it with @ada? [y/N] ")
			r.term.typeKeys(t, answer)
			code := r.wait(t)
			e := r.stderr.String()
			a, ok := storedAccount(t, sd, srv.URL)
			if answer == "y" {
				if code != 0 || !ok || a.UserID != "ada" {
					t.Errorf("exit %d, stored %+v %v:\n%s", code, a, ok, e)
				}
				return
			}
			if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "login: the token of @ada was not stored") || a.UserID != "bob" {
				t.Errorf("exit %d, outcome %+v, stored %+v:\n%s", code, r.outcome, a, e)
			}
		})
	}
}

// After a sign-in kept by a late cancel key, only the first cancel key
// pressed again is dropped (it is the same press, repeated); the next one
// cancels the lock wait at once (no new token to keep), not after the
// lock.
func TestLoginOnlyFirstRepeatCancelKeyIsDropped(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "BOB", UserID: "bob"})
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	var r *loginRun
	var once sync.Once
	waiting := make(chan struct{}, 4)
	r = startLogin(t, loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} },
		afterFinish: func() {
			once.Do(func() {
				r.term.typeKeys(t, "\x03") // the late key: the sign-in is kept
				r.awaitKey(t)              // the reader has the key
			})
		}}, srv.URL)
	c := begin(t, r, srv, passkeyServer)
	q := r.link(t, 1)
	r.term.typeKeys(t, "?code=C&state="+q.Get("state")+"\r")
	finish(t, c, q, "C", adaResult)
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("no wait for the lock")
	}
	r.term.typeKeys(t, "\x03") // pressed again: dropped
	time.Sleep(100 * time.Millisecond)
	if code, ok := r.exited(); ok {
		t.Fatalf("exit %d after the repeat key:\n%s", code, r.stderr.String())
	}
	r.term.typeKeys(t, "\x03") // a new press: cancels
	code := r.wait(t)          // the lock is still held
	e := r.stderr.String()
	if code != 1 || !r.outcome.cancelled || strings.Contains(e, "Replace it with") {
		t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
	}
}

// Two cancel keys during --register's lock wait before the new passkey's
// link say that the token is being saved once.
func TestN59_RegisterSavingLineOnce(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: true})
	waiting := make(chan struct{}, 4)
	r := startLogin(t, loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} }}, "--register", srv.URL)
	c := srv.Accept()
	c.SendServer(passkeyServer)
	f, _ := expectAuth(t, c)
	c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
	f, _ = pageRound(t, r, c, srv.URL, "login", 1)
	h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("no wait for the lock")
	}
	const line = "The new token is being saved: it is the only way back into this account. Wait..."
	r.term.typeKeys(t, "\x03")
	waitFor(t, r.stderr, line)
	r.term.typeKeys(t, "\x03")
	time.Sleep(100 * time.Millisecond)
	h.Unlock()
	r.wait(t)
	if n := strings.Count(r.stderr.String(), line); n != 1 {
		t.Errorf("the line was printed %d times:\n%s", n, r.stderr.String())
	}
}

// A signal (SIGINT) during --register's wait for the token lock keeps the
// new token as a cancel key does (N55, N59): the saving line, the wait
// goes on, the token is stored with the passkey note. Before the new
// passkey's link the sign-in is then cancelled; after the passkey was
// added it finishes.
func TestN59_RegisterSignalDuringLockWait(t *testing.T) {
	for _, point := range []string{"before the link", "after the passkey was added"} {
		t.Run(point, func(t *testing.T) {
			srv := fakeserver.Start(t)
			stored := auth.Account{Scheme: "token", Token: "st_ADA", UserID: "ada", Passkey: point == "before the link"}
			sd, _ := storeAccount(t, srv.URL, stored)
			waiting := make(chan struct{}, 4)
			r := startLogin(t, loginOpts{stateDir: sd, lockWaiting: func() { waiting <- struct{}{} }}, "--register", srv.URL)
			c := srv.Accept()
			c.SendServer(passkeyServer)
			f, _ := expectAuth(t, c)
			c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
			action, line := "register", "The passkey was added; its token is being saved. Wait..."
			if point == "before the link" {
				action, line = "login", "The new token is being saved: it is the only way back into this account. Wait..."
			}
			f, _ = pageRound(t, r, c, srv.URL, action, 1)
			h, err := auth.NewStore(sd).Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Unlock()
			c.Reply(f.ID, `{"you":{"user_id":"ada"},"token":"st_ADA2"}`)
			select {
			case <-waiting:
			case <-time.After(10 * time.Second):
				t.Fatal("no wait for the lock")
			}
			r.cancel() // SIGINT
			waitFor(t, r.stderr, line)
			time.Sleep(100 * time.Millisecond)
			if code, ok := r.exited(); ok {
				t.Fatalf("exit %d before the lock was free:\n%s", code, r.stderr.String())
			}
			h.Unlock()
			code := r.wait(t)
			e := r.stderr.String()
			if a, _ := storedAccount(t, sd, srv.URL); !a.Passkey || a.Token != "st_ADA2" {
				t.Errorf("stored %+v:\n%s", a, e)
			}
			if strings.Count(e, line) != 1 || strings.Contains(e, "Now the new passkey") {
				t.Errorf("output:\n%s", e)
			}
			if point == "before the link" {
				if code != 1 || !r.outcome.cancelled || !strings.Contains(e, "sign-in cancelled") {
					t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
				}
			} else if code != 0 || r.outcome.cancelled {
				t.Errorf("exit %d, outcome %+v:\n%s", code, r.outcome, e)
			}
		})
	}
}
