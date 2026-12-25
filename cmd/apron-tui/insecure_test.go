package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/signin"
)

// answerTerm is a terminal that gives answer to the first read, then ends.
// The question never puts it in raw mode, and FlushInput must come before
// the read.
type answerTerm struct {
	answer  string
	tty     bool
	reads   atomic.Int32
	made    atomic.Int32 // MakeRaw calls
	flushed atomic.Bool
	early   atomic.Bool // read before FlushInput
	block   chan struct{}
}

func (a *answerTerm) Read(p []byte) (int, error) {
	if !a.flushed.Load() {
		a.early.Store(true)
	}
	if a.block != nil {
		<-a.block
	}
	if a.reads.Add(1) > 1 || a.answer == "" {
		return 0, io.EOF
	}
	return copy(p, a.answer), nil
}
func (a *answerTerm) IsTerminal() bool  { return a.tty }
func (a *answerTerm) FlushInput() error { a.flushed.Store(true); return nil }
func (a *answerTerm) MakeRaw() (func(), error) {
	a.made.Add(1)
	return func() {}, nil
}

var errStopHere = errors.New("stop here")

// tailInsecure runs tail with term and returns its exit code, its stderr,
// and the configs it started sessions with (none: it did not connect).
func tailInsecure(t *testing.T, term signin.Terminal, args ...string) (int, string, []client.Config) {
	t.Helper()
	return tailInsecureErr(t, term, true, args...)
}

// tailInsecureErr is tailInsecure with errTTY: whether stderr is a terminal.
func tailInsecureErr(t *testing.T, term signin.Terminal, errTTY bool, args ...string) (int, string, []client.Config) {
	t.Helper()
	var cfgs []client.Config
	stderr := &syncBuf{}
	env := tailEnv{
		getenv:    func(string) string { return "" },
		stdin:     strings.NewReader(""),
		term:      term,
		errTTY:    errTTY,
		configDir: func() (string, error) { return filepath.Join(t.TempDir(), "none"), nil },
		stateDir:  func() (string, error) { return filepath.Join(t.TempDir(), "state"), nil },
		newSession: func(c client.Config) (*client.Session, error) {
			cfgs = append(cfgs, c)
			return nil, errStopHere
		},
		now: time.Now,
		loc: time.UTC,
	}
	code := tailWith(t.Context(), env, args, out.New(&syncBuf{}), out.New(stderr))
	return code, stderr.String(), cfgs
}

const askLine = "Insecure connection to ws://chat.example/. Do you wish to continue? [y/N] "

// N79: tail asks before a ws:// connection to another machine; only a y is
// yes, and nothing is sent before the answer.
func TestN79_TailAsksBeforeInsecure(t *testing.T) {
	for _, tt := range []struct {
		answer string
		yes    bool
	}{
		{"y\n", true},
		{"Y\r", true},
		{"yes\n", true},
		{"YES\r\n", true},
		{" y \n", true},
		{"y", false},      // no Enter: the input ended
		{"n\n", false},    // no
		{"\r", false},     // Enter: the default, no
		{"\x03", false},   // Ctrl+C, as a byte
		{"yy\n", false},   // not yes
		{"y es\n", false}, // not yes
		{"", false},       // the terminal ended
		{"\x1b[A\n", false},
		{"y" + strings.Repeat(" ", maxAnswer) + "\n", false}, // too long
	} {
		term := &answerTerm{answer: tt.answer, tty: true}
		code, stderr, cfgs := tailInsecure(t, term, "--guest", "ws://chat.example/")
		if !strings.Contains(stderr, askLine) || !strings.Contains(stderr, "clear text") {
			t.Errorf("%q: not asked: %s", tt.answer, stderr)
		}
		if term.made.Load() != 0 || term.early.Load() {
			t.Errorf("%q: made raw %d times; read before the flush: %v", tt.answer, term.made.Load(), term.early.Load())
		}
		if tt.yes {
			if code != 2 || len(cfgs) != 1 || !cfgs[0].Insecure {
				t.Errorf("%q: exit %d, sessions %+v: %s", tt.answer, code, cfgs, stderr)
			}
			continue
		}
		if code != 1 || len(cfgs) != 0 || !strings.Contains(stderr, "tail: not connected") {
			t.Errorf("%q: exit %d, sessions %+v: %s", tt.answer, code, cfgs, stderr)
		}
	}
}

// N79: without a terminal to ask on, the answer is no; --insecure answers
// yes without asking, with a warning; a local ws:// or a wss:// address is
// not asked about.
func TestN79_TailInsecureWithoutAsking(t *testing.T) {
	for _, tt := range []struct {
		name     string
		term     signin.Terminal
		args     []string
		code     int
		insecure bool   // a session started, with Insecure
		want     string // in stderr
	}{
		{"no terminal", &answerTerm{answer: "y\n"}, []string{"--guest", "ws://chat.example/"}, 2, false, "--insecure connects anyway"},
		{"no term at all", nil, []string{"--guest", "ws://chat.example/"}, 2, false, "not encrypted"},
		{"--insecure", &answerTerm{tty: true}, []string{"--guest", "--insecure", "ws://chat.example/"}, 2, true, "cross the network unencrypted"},
		{"local", &answerTerm{tty: true}, []string{"--guest", "ws://localhost:8080/"}, 2, false, "stop here"},
		{"wss", &answerTerm{tty: true}, []string{"--guest", "wss://chat.example/"}, 2, false, "stop here"},
		{"wss with --insecure", &answerTerm{tty: true}, []string{"--guest", "--insecure", "wss://chat.example/"}, 2, false, "stop here"},
	} {
		code, stderr, cfgs := tailInsecure(t, tt.term, tt.args...)
		if strings.Contains(stderr, "Do you wish to continue") {
			t.Errorf("%s: asked: %s", tt.name, stderr)
		}
		if a, ok := tt.term.(*answerTerm); ok && a.reads.Load() != 0 {
			t.Errorf("%s: the terminal was read", tt.name)
		}
		if code != tt.code || !strings.Contains(stderr, tt.want) {
			t.Errorf("%s: exit %d: %s", tt.name, code, stderr)
		}
		connected := strings.Contains(stderr, "stop here")
		if connected && (len(cfgs) != 1 || cfgs[0].Insecure != tt.insecure) || !connected && len(cfgs) != 0 {
			t.Errorf("%s: sessions %+v", tt.name, cfgs)
		}
	}
}

// N79: a yes is never saved: every run asks again.
func TestN79_AskedEveryRun(t *testing.T) {
	for i := range 2 {
		term := &answerTerm{answer: "y\n", tty: true}
		_, stderr, cfgs := tailInsecure(t, term, "--guest", "ws://chat.example/")
		if !strings.Contains(stderr, askLine) || len(cfgs) != 1 {
			t.Errorf("run %d: %s", i, stderr)
		}
	}
}

// N79: login asks too, before it dials; a no dials nothing.
func TestN79_LoginAsksBeforeInsecure(t *testing.T) {
	for _, tt := range []struct {
		name     string
		term     *answerTerm
		args     []string
		code     int
		dialed   bool
		insecure bool
		want     string
	}{
		{"yes", &answerTerm{answer: "y\n", tty: true}, []string{"--guest", "ws://chat.example/"}, 1, true, true, askLine},
		{"no", &answerTerm{answer: "n\n", tty: true}, []string{"--guest", "ws://chat.example/"}, 1, false, false, "login: not connected"},
		{"no terminal", &answerTerm{answer: "y\n"}, []string{"--guest", "ws://chat.example/"}, 2, false, false, "--insecure connects anyway"},
		{"--insecure", &answerTerm{tty: true}, []string{"--guest", "--insecure", "ws://chat.example/"}, 1, true, true, "(--insecure)"},
		{"local", &answerTerm{tty: true}, []string{"--guest", "ws://127.0.0.1:8080/"}, 1, true, false, "stop here"},
	} {
		var dialed []client.Config
		stderr := &syncBuf{}
		env := loginEnv{
			Env: signin.Env{
				Getenv: func(string) string { return "" },
				Term:   tt.term,
				TTY:    &syncBuf{},
				DialBare: func(_ context.Context, c client.Config) (*client.Bare, error) {
					dialed = append(dialed, c)
					return nil, errStopHere
				},
				Listen: auth.Listen,
				GOOS:   "linux",
				Wait:   time.Second,
			},
			configDir: func() (string, error) { return filepath.Join(t.TempDir(), "config"), nil },
			stateDir:  func() (string, error) { return filepath.Join(t.TempDir(), "state"), nil },
		}
		code := loginWith(t.Context(), env, tt.args, out.New(&syncBuf{}), out.New(stderr))
		s := stderr.String()
		if code != tt.code || !strings.Contains(s, tt.want) {
			t.Errorf("%s: exit %d: %s", tt.name, code, s)
		}
		if tt.dialed != (len(dialed) == 1) || tt.dialed && dialed[0].Insecure != tt.insecure {
			t.Errorf("%s: dialed %+v", tt.name, dialed)
		}
	}
}

// N79: the question shows on stderr: when stderr is not a terminal, nobody
// sees it, and the answer is no without reading the terminal.
func TestN79_NotAskedUnseen(t *testing.T) {
	term := &answerTerm{answer: "y\n", tty: true}
	e := out.New(&syncBuf{})
	ok, code := confirmInsecure(t.Context(), "tail", "ws://chat.example/", false, term, false, e)
	if ok || code != 2 || term.reads.Load() != 0 {
		t.Errorf("ok %v, exit %d, reads %d", ok, code, term.reads.Load())
	}
}

// N79: through the commands, a terminal stdin with a stderr that is not
// one is not asked: exit 2, the terminal not read, nothing dialed.
func TestN79_CommandsNotAskedUnseen(t *testing.T) {
	term := &answerTerm{answer: "y\n", tty: true}
	code, stderr, cfgs := tailInsecureErr(t, term, false, "--guest", "ws://chat.example/")
	if code != 2 || len(cfgs) != 0 || term.reads.Load() != 0 || strings.Contains(stderr, "[y/N]") {
		t.Errorf("tail: exit %d, sessions %+v, reads %d: %s", code, cfgs, term.reads.Load(), stderr)
	}
	term = &answerTerm{answer: "y\n", tty: true}
	dialed := 0
	stderrBuf := &syncBuf{}
	env := loginEnv{
		Env: signin.Env{
			Getenv: func(string) string { return "" },
			Term:   term, // tty nil: stderr is not a terminal
			DialBare: func(context.Context, client.Config) (*client.Bare, error) {
				dialed++
				return nil, errStopHere
			},
			Listen: auth.Listen,
			GOOS:   "linux",
			Wait:   time.Second,
		},
		configDir: func() (string, error) { return filepath.Join(t.TempDir(), "config"), nil },
		stateDir:  func() (string, error) { return filepath.Join(t.TempDir(), "state"), nil },
	}
	code = loginWith(t.Context(), env, []string{"--guest", "ws://chat.example/"}, out.New(&syncBuf{}), out.New(stderrBuf))
	if code != 2 || dialed != 0 || term.reads.Load() != 0 {
		t.Errorf("login: exit %d, dialed %d, reads %d: %s", code, dialed, term.reads.Load(), stderrBuf.String())
	}
}

// N79: a signal while the question waits is a cancel, not the user's no.
func TestN79_CancelledWhileAsking(t *testing.T) {
	term := &answerTerm{answer: "y\n", tty: true, block: make(chan struct{})}
	defer close(term.block)
	stderr := &syncBuf{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() {
		_, code := confirmInsecure(ctx, "login", "ws://chat.example/", false, term, true, out.New(stderr))
		done <- code
	}()
	waitFor(t, stderr, "[y/N]")
	cancel()
	if code := <-done; code != 1 || !strings.Contains(stderr.String(), "login: cancelled") || strings.Contains(stderr.String(), "not connected") {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// N79: the UI's yes connects with the plain line, asks nothing, and does
// nothing for an address that needs no yes.
func TestN79_UIYesLine(t *testing.T) {
	for _, tt := range []struct {
		addr string
		want bool
		line string
	}{
		{"ws://192.0.2.5/", true, "login: insecure connection to ws://192.0.2.5/: the token and every message cross the network unencrypted\n"},
		{"wss://chat.example/", false, ""},
		{"ws://localhost/", false, ""},
	} {
		var b strings.Builder
		ok, code := confirmInsecureYes(t.Context(), "login", tt.addr, false, true, nil, false, out.New(&b))
		if ok != tt.want || code != 0 || b.String() != tt.line {
			t.Errorf("%s: insecure %v code %d, output %q", tt.addr, ok, code, b.String())
		}
	}
}

// N79: the UI's yes, as loginEnv.insecureYes, reaches login's dial: a ws://
// address of another machine dials with Insecure set, after the plain line,
// with the terminal not read; wss:// and loopback ws:// dial as before, with
// no line.
func TestN79_UIYesDials(t *testing.T) {
	for _, tt := range []struct {
		addr     string
		insecure bool
		line     bool
	}{
		{"ws://192.0.2.5/", true, true},
		{"wss://chat.example/", false, false},
		{"ws://localhost/", false, false},
	} {
		var dialed []client.Config
		term := &answerTerm{answer: "n\n", tty: true}
		stderr := &syncBuf{}
		env := loginEnv{
			Env: signin.Env{
				Getenv: func(string) string { return "" },
				Term:   term,
				TTY:    &syncBuf{},
				DialBare: func(_ context.Context, c client.Config) (*client.Bare, error) {
					dialed = append(dialed, c)
					return nil, errStopHere
				},
				Listen: auth.Listen,
				GOOS:   "linux",
				Wait:   time.Second,
			},
			configDir:   func() (string, error) { return filepath.Join(t.TempDir(), "config"), nil },
			stateDir:    func() (string, error) { return filepath.Join(t.TempDir(), "state"), nil },
			insecureYes: true,
		}
		loginWith(t.Context(), env, []string{"--guest", tt.addr}, out.New(&syncBuf{}), out.New(stderr))
		s := stderr.String()
		if len(dialed) != 1 || dialed[0].Insecure != tt.insecure {
			t.Errorf("%s: dialed %+v", tt.addr, dialed)
		}
		// Not asked: no question on stderr (its "n" would also have
		// stopped the dial). The terminal's reads are no sign: the
		// sign-in's key reader may read it before the dial fails.
		if strings.Contains(s, "[y/N]") || strings.Contains(s, "--insecure") {
			t.Errorf("%s: asked or named the flag: %s", tt.addr, s)
		}
		want := "login: insecure connection to " + tt.addr + ": the token and every message cross the network unencrypted"
		if strings.Contains(s, want) != tt.line || !tt.line && strings.Contains(s, "insecure connection") {
			t.Errorf("%s: line %v, want %v: %s", tt.addr, strings.Contains(s, want), tt.line, s)
		}
	}
}

// N79: --insecure's line wins over the UI's yes when a caller has both.
func TestN79_FlagLineWinsOverUIYes(t *testing.T) {
	var b strings.Builder
	ok, code := confirmInsecureYes(t.Context(), "login", "ws://192.0.2.5/", true, true, nil, false, out.New(&b))
	if !ok || code != 0 || !strings.Contains(b.String(), "(--insecure)") {
		t.Errorf("insecure %v code %d, output %q", ok, code, b.String())
	}
}
