package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/signin"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// docs/DESIGN.md §7.2: on a terminal, tail --token-stdin is login's token
// prompt: raw mode, no echo, and a paste that wraps is one token.
func TestTailTokenPromptJoinsWrappedPaste(t *testing.T) {
	srv := fakeserver.Start(t)
	term := newFakeTerm(true)
	r := startTailWith(t, tailOpts{term: term}, "--token-stdin", srv.URL)
	waitFor(t, r.stderr, "Token (not shown) > ")
	if !term.raw.Load() {
		t.Error("the prompt does not read in raw mode")
	}
	term.typeKeys(t, "\x1b[200~st_SEC\r\nRET\x1b[201~")
	signInToken(t, srv.Accept(), "st_SECRET", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if e := r.stderr.String(); strings.Contains(e, "st_SEC") || strings.Contains(e, "RET") {
		t.Errorf("the token was echoed:\n%s", e)
	}
	if term.raw.Load() {
		t.Error("the terminal was left in raw mode")
	}
}

// Enter alone, and a token the prompt refuses, ask again, as login's prompt
// does.
func TestTailTokenPromptAsksAgain(t *testing.T) {
	srv := fakeserver.Start(t)
	term := newFakeTerm(true)
	r := startTailWith(t, tailOpts{term: term}, "--token-stdin", srv.URL)
	waitFor(t, r.stderr, "Token (not shown) > ")
	term.typeKeys(t, "\r")
	// A lone Enter ends the token only after the paste reader's quiet
	// time, so a wrapped paste's line break stays joined: wait for the
	// second prompt before pasting.
	waitFor(t, r.stderr, "Token (not shown) > \x1b[K\r\n\rToken (not shown) > ")
	term.typeKeys(t, "\x1b[200~tok\u00e9n\x1b[201~")
	waitFor(t, r.stderr, "this prompt takes only printable ASCII")
	term.typeKeys(t, "X\r")
	signInToken(t, srv.Accept(), "X", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if n := strings.Count(r.stderr.String(), "Token (not shown) > "); n < 3 {
		t.Errorf("asked %d times, want 3:\n%s", n, r.stderr.String())
	}
}

// Ctrl+C, Ctrl+D, or Esc at tail's token prompt cancels the run (V-UX-1):
// tail: cancelled, exit 1, and the terminal restored.
func TestTailTokenPromptCancels(t *testing.T) {
	for name, key := range map[string]string{"Ctrl+C": "abc\x03", "Ctrl+D": "\x04", "Esc": "\x1b"} {
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			term := newFakeTerm(true)
			r := startTailWith(t, tailOpts{term: term}, "--token-stdin", srv.URL)
			waitFor(t, r.stderr, "Token (not shown) > ")
			term.typeKeys(t, key)
			if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "tail: cancelled") {
				t.Errorf("exit %d:\n%s", code, r.stderr.String())
			}
			if strings.Contains(r.stderr.String(), "--token-stdin:") {
				t.Errorf("the cancel is reported as an error:\n%s", r.stderr.String())
			}
			if term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// rawFails is a terminal that cannot be put in raw mode.
type rawFails struct{ *fakeTerm }

func (rawFails) MakeRaw() (func(), error) { return nil, errors.New("no raw mode") }

// When raw mode fails, the prompt returns the error before it writes
// anything: no prompt and no bracketed-paste switch, so nothing is left
// to undo.
func TestTailTokenPromptRawModeFails(t *testing.T) {
	var e syncBuf
	_, err := promptTerminalToken(t.Context(), rawFails{newFakeTerm(true)}, out.New(&e))
	if err == nil || err.Error() != "no raw mode" {
		t.Fatalf("err = %v, want the raw-mode error", err)
	}
	if e.String() != "" {
		t.Errorf("wrote %q before raw mode", e.String())
	}
}

// busyLogout stores an account for addr, holds its token lock as a running
// sign-in would, and returns logout's environment and the account file.
func busyLogout(t *testing.T, addr string, term signin.Terminal, errTTY bool) (logoutEnv, string) {
	t.Helper()
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(path), auth.LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	t.Cleanup(func() { l.Unlock() })
	cfg := filepath.Join(t.TempDir(), "cfg")
	return logoutEnv{
		configDir: func() (string, error) { return cfg, nil },
		stateDir:  func() (string, error) { return sd, nil },
		term:      term,
		errTTY:    errTTY,
	}, path
}

// ttyPipe is a pipe that counts as a terminal, for the check that logout
// asks only on one.
type ttyPipe struct{ signin.StdTerminal }

func (ttyPipe) IsTerminal() bool         { return true }
func (ttyPipe) MakeRaw() (func(), error) { return func() {}, nil }

// docs/DESIGN.md §7.5, V-UX-1: Ctrl+C (the signal, which ends ctx) at
// logout's question cancels it: nothing is removed, and the read is
// stopped, so it takes no later input.
func TestLogoutQuestionCancelled(t *testing.T) {
	const addr = "wss://chat.example/"
	term, w := pipeTerm(t)
	env, path := busyLogout(t, addr, ttyPipe{term}, true)
	ctx, cancel := context.WithCancel(t.Context())
	var o, e syncBuf
	code := make(chan int, 1)
	go func() { code <- logoutWith(ctx, env, []string{addr}, out.New(&o), out.New(&e)) }()
	waitFor(t, &e, "Log out anyway? [y/N] ")
	cancel()
	select {
	case c := <-code:
		if c != 1 || !strings.Contains(e.String(), "logout: cancelled; nothing removed") {
			t.Errorf("exit %d:\n%s", c, e.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("logout did not end after the cancel")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("the account was removed after a cancel")
	}
	mustWrite(t, w, "y\n")
	if s := readNext(t, term.F); s != "y\n" {
		t.Errorf("the next reader got %q", s)
	}
}

// The question shows on stderr: when stderr is no terminal, logout does
// not ask, and says to run it with --yes.
func TestLogoutAsksOnlyOnTerminalStderr(t *testing.T) {
	const addr = "wss://chat.example/"
	term := newFakeTerm(true)
	env, path := busyLogout(t, addr, term, false)
	var o, e bytes.Buffer
	if code := logoutWith(t.Context(), env, []string{addr}, out.New(&o), out.New(&e)); code != 1 || !strings.Contains(e.String(), "--yes") || strings.Contains(e.String(), "[y/N]") {
		t.Errorf("exit %d:\n%s", code, e.String())
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("the account was removed")
	}
}

// flushTerm is a terminal with input typed before the question, which
// FlushInput drops.
type flushTerm struct {
	*fakeTerm
	mu      sync.Mutex
	ahead   []byte
	flushed bool
}

func (f *flushTerm) Read(p []byte) (int, error) {
	f.mu.Lock()
	if len(f.ahead) > 0 {
		n := copy(p, f.ahead)
		f.ahead = f.ahead[n:]
		f.mu.Unlock()
		return n, nil
	}
	f.mu.Unlock()
	return f.fakeTerm.Read(p)
}

func (f *flushTerm) FlushInput() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ahead, f.flushed = nil, true
	return nil
}

// A y typed before logout's question is not its answer (as askYes).
func TestLogoutQuestionDropsTypedAhead(t *testing.T) {
	const addr = "wss://chat.example/"
	term := &flushTerm{fakeTerm: newFakeTerm(true), ahead: []byte("y\n")}
	env, path := busyLogout(t, addr, term, true)
	var o, e syncBuf
	code := make(chan int, 1)
	go func() { code <- logoutWith(t.Context(), env, []string{addr}, out.New(&o), out.New(&e)) }()
	waitFor(t, &e, "Log out anyway? [y/N] ")
	term.typeKeys(t, "\n")
	select {
	case c := <-code:
		if c != 1 || !strings.Contains(e.String(), "nothing removed") {
			t.Errorf("exit %d:\n%s", c, e.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("logout did not end")
	}
	if !term.flushed {
		t.Error("the typed-ahead input was not dropped")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("a typed-ahead y logged out")
	}
}

// The token prompt's reader and raw mode are gone before the ws:// question
// (N79), which then reads the same terminal: a y and Enter connect.
func TestTailTokenPromptThenInsecureQuestion(t *testing.T) {
	pt, w := pipeTerm(t) // a real pipe: the prompt's read can be stopped
	term := ttyPipe{pt}
	var cfgs []client.Config
	stderr := &syncBuf{}
	env := tailEnv{
		getenv: func(string) string { return "" }, stdin: term, term: term, errTTY: true,
		configDir: func() (string, error) { return filepath.Join(t.TempDir(), "none"), nil },
		stateDir:  func() (string, error) { return filepath.Join(t.TempDir(), "state"), nil },
		newSession: func(c client.Config) (*client.Session, error) {
			cfgs = append(cfgs, c)
			return nil, errStopHere
		},
		now: time.Now, loc: time.UTC,
	}
	code := make(chan int, 1)
	go func() {
		code <- tailWith(t.Context(), env, []string{"--token-stdin", "ws://chat.example/"}, out.New(&syncBuf{}), out.New(stderr))
	}()
	waitFor(t, stderr, "Token (not shown) > ")
	mustWrite(t, w, "TOK\r")
	waitFor(t, stderr, askLine)
	mustWrite(t, w, "y\r")
	select {
	case <-code:
	case <-time.After(10 * time.Second):
		t.Fatal("tail did not end")
	}
	if len(cfgs) != 1 || !cfgs[0].Insecure {
		t.Errorf("sessions %+v:\n%s", cfgs, stderr.String())
	}
}

// The end of stdin with nothing typed, and the context ending, cancel the
// prompt too.
func TestTailTokenPromptCancelsOnEndAndSignal(t *testing.T) {
	for _, name := range []string{"stdin ends", "context ends"} {
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			term := newFakeTerm(true)
			r := startTailWith(t, tailOpts{term: term}, "--token-stdin", srv.URL)
			waitFor(t, r.stderr, "Token (not shown) > ")
			if name == "stdin ends" {
				term.w.Close()
			} else {
				r.cancel()
			}
			if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), "tail: cancelled") {
				t.Errorf("exit %d:\n%s", code, r.stderr.String())
			}
			if term.raw.Load() {
				t.Error("the terminal was left in raw mode")
			}
		})
	}
}

// Logout asks only with stdin a terminal too: stderr a terminal alone is
// not enough.
func TestLogoutAsksOnlyOnTerminalStdin(t *testing.T) {
	const addr = "wss://chat.example/"
	env, path := busyLogout(t, addr, newFakeTerm(false), true)
	var o, e bytes.Buffer
	if code := logoutWith(t.Context(), env, []string{addr}, out.New(&o), out.New(&e)); code != 1 || !strings.Contains(e.String(), "--yes") || strings.Contains(e.String(), "[y/N]") {
		t.Errorf("exit %d:\n%s", code, e.String())
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("the account was removed")
	}
}
