package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/out"
)

func keysTest(t *testing.T, env keysEnv, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var o, e bytes.Buffer
	code = keysWith(t.Context(), env, args, out.New(&o), out.New(&e), &o)
	return code, o.String(), e.String()
}

func fakeKeysRun(summary []string, err error, called *bool) func(context.Context, *os.File, io.Writer) ([]string, error) {
	return func(context.Context, *os.File, io.Writer) ([]string, error) {
		*called = true
		return summary, err
	}
}

func TestKeysNotATerminal(t *testing.T) {
	var called bool
	env := keysEnv{terminal: func(io.Writer) bool { return false }, run: fakeKeysRun(nil, nil, &called)}
	code, _, stderr := keysTest(t, env)
	if code != 1 || called {
		t.Errorf("code %d, ran %v; want 1 without running", code, called)
	}
	if !strings.Contains(stderr, "needs a terminal") {
		t.Errorf("stderr %q", stderr)
	}
}

// The default check fails on a buffer: it has no file descriptor.
func TestKeysBufferIsNotATerminal(t *testing.T) {
	if bothTerminals(&bytes.Buffer{}) {
		t.Error("a bytes.Buffer counts as a terminal")
	}
}

func TestKeysPrintsSummary(t *testing.T) {
	var called bool
	env := keysEnv{
		terminal: func(io.Writer) bool { return true },
		run:      fakeKeysRun([]string{"Return: CR ×1", "evil \x1b]0;x\x07\u202e"}, nil, &called),
	}
	code, stdout, stderr := keysTest(t, env)
	if code != 0 || !called {
		t.Fatalf("code %d, ran %v, stderr %q", code, called, stderr)
	}
	want := "apron-tui keys: summary\n  Return: CR ×1\n  evil \n"
	if stdout != want {
		t.Errorf("stdout %q, want %q", stdout, want)
	}
}

func TestKeysRunError(t *testing.T) {
	var called bool
	env := keysEnv{
		terminal: func(io.Writer) bool { return true },
		run:      fakeKeysRun([]string{"Return: not pressed yet"}, errors.New("boom"), &called),
	}
	code, stdout, stderr := keysTest(t, env)
	if code != 1 || !strings.Contains(stderr, "keys: boom") || !strings.Contains(stdout, "summary") {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestKeysArgs(t *testing.T) {
	var called bool
	env := keysEnv{terminal: func(io.Writer) bool { return true }, run: fakeKeysRun(nil, nil, &called)}
	if code, _, _ := keysTest(t, env, "extra"); code != 2 {
		t.Errorf("extra argument: code %d, want 2", code)
	}
	if code, _, _ := keysTest(t, env, "--nope"); code != 2 {
		t.Errorf("unknown flag: code %d, want 2", code)
	}
	if code, _, stderr := keysTest(t, env, "--help"); code != 0 || !strings.Contains(stderr, "usage: apron-tui keys") {
		t.Errorf("--help: code %d, stderr %q", code, stderr)
	}
	if called {
		t.Error("ran the diagnostic on a usage error or --help")
	}
}

func TestRunKeysListed(t *testing.T) {
	var o, e bytes.Buffer
	run(t.Context(), nil, &o, &e)
	if !strings.Contains(e.String(), "keys    show what this terminal sends") {
		t.Errorf("usage does not list keys: %q", e.String())
	}
	// Through run, on a buffer: not a terminal.
	if code := run(t.Context(), []string{"keys"}, &o, &e); code != 1 {
		t.Errorf("keys on a buffer: code %d, want 1", code)
	}
}
