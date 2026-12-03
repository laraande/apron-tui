package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/ui"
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
	run(t.Context(), []string{"--help"}, &o, &e)
	if !strings.Contains(e.String(), "keys    show what this terminal sends") {
		t.Errorf("usage does not list keys: %q", e.String())
	}
	// Through run, on a buffer: not a terminal.
	if code := run(t.Context(), []string{"keys"}, &o, &e); code != 1 {
		t.Errorf("keys on a buffer: code %d, want 1", code)
	}
}

// fakeFile is a recording file in memory.
type fakeFile struct {
	bytes.Buffer
	closed bool
}

func (f *fakeFile) Close() error { f.closed = true; return nil }

type recordFake struct {
	env              keysEnv
	file             *fakeFile
	created, removed string
	gotName, gotTerm string
	gotSkip          []string
}

func newRecordFake(recErr error) *recordFake {
	f := &recordFake{file: &fakeFile{}}
	env := map[string]string{"TERM": "xterm-ghostty", "TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.2.3"}
	f.env = keysEnv{
		terminal: func(io.Writer) bool { return true },
		getenv:   func(k string) string { return env[k] },
		now:      func() time.Time { return time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC) },
		create: func(path string) (io.WriteCloser, error) {
			f.created = path
			return f.file, nil
		},
		remove: func(path string) error { f.removed = path; return nil },
		record: func(_ context.Context, _ *os.File, _ io.Writer, name, term string, skip []string) (*ui.Recording, error) {
			f.gotName, f.gotTerm, f.gotSkip = name, term, skip
			if recErr != nil {
				return nil, recErr
			}
			return &ui.Recording{Terminal: name, Term: term}, nil
		},
	}
	return f
}

func TestKeysRecordSaves(t *testing.T) {
	f := newRecordFake(nil)
	code, stdout, stderr := keysTest(t, f.env, "--record", "ghostty.txt", "--skip", "wheel,click")
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	if f.created != "ghostty.txt" || !f.file.closed || f.removed != "" {
		t.Errorf("created %q, closed %v, removed %q", f.created, f.file.closed, f.removed)
	}
	if f.gotName != "ghostty 1.2.3" || f.gotTerm != "xterm-ghostty" || strings.Join(f.gotSkip, ",") != "wheel,click" {
		t.Errorf("record got name %q, term %q, skip %v", f.gotName, f.gotTerm, f.gotSkip)
	}
	rec, err := ui.ParseRecording(f.file.Bytes())
	if err != nil {
		t.Fatalf("saved file does not parse: %v\n%s", err, f.file.Bytes())
	}
	if rec.Recorded != "2026-12-02" || rec.Version != "dev" {
		t.Errorf("recorded %q, version %q", rec.Recorded, rec.Version)
	}
	if !strings.Contains(stdout, "saved the recording of ghostty 1.2.3 to ghostty.txt") {
		t.Errorf("stdout %q", stdout)
	}
}

func TestKeysRecordName(t *testing.T) {
	f := newRecordFake(nil)
	if code, _, _ := keysTest(t, f.env, "--record", "x.txt", "--name", "LXTerminal 0.4.0"); code != 0 || f.gotName != "LXTerminal 0.4.0" {
		t.Errorf("--name: code %d, name %q", code, f.gotName)
	}
	f = newRecordFake(nil)
	f.env.getenv = func(string) string { return "" }
	code, _, stderr := keysTest(t, f.env, "--record", "x.txt")
	if code != 2 || f.created != "" || !strings.Contains(stderr, "--name") {
		t.Errorf("no name: code %d, created %q, stderr %q", code, f.created, stderr)
	}
}

// A failed or stopped recording leaves no file behind.
func TestKeysRecordFails(t *testing.T) {
	f := newRecordFake(ui.ErrRecordAborted)
	code, _, stderr := keysTest(t, f.env, "--record", "x.txt")
	if code != 1 || f.removed != "x.txt" || !strings.Contains(stderr, "nothing saved") {
		t.Errorf("code %d, removed %q, stderr %q", code, f.removed, stderr)
	}

	f = newRecordFake(nil)
	f.env.create = func(string) (io.WriteCloser, error) { return nil, os.ErrExist }
	var ran bool
	f.env.record = func(context.Context, *os.File, io.Writer, string, string, []string) (*ui.Recording, error) {
		ran = true
		return nil, nil
	}
	if code, _, stderr := keysTest(t, f.env, "--record", "x.txt"); code != 1 || ran || !strings.Contains(stderr, "exist") {
		t.Errorf("existing file: code %d, ran %v, stderr %q", code, ran, stderr)
	}
}

func TestKeysRecordFlagsNeedRecord(t *testing.T) {
	f := newRecordFake(nil)
	for _, args := range [][]string{{"--name", "x"}, {"--skip", "paste"}} {
		if code, _, _ := keysTest(t, f.env, args...); code != 2 {
			t.Errorf("%v without --record: code %d, want 2", args, code)
		}
	}
}

// TestKeysRecordRealFile: the default create refuses an existing file.
func TestKeysRecordRealFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.txt")
	w, err := defaultKeysEnv.create(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	if _, err := defaultKeysEnv.create(path); !errors.Is(err, os.ErrExist) {
		t.Errorf("second create: %v, want ErrExist", err)
	}
}

// --skip is checked before the file is created: spaces and empty items are
// fine, an unknown id is a usage error that lists the ids.
func TestKeysRecordSkipChecked(t *testing.T) {
	f := newRecordFake(nil)
	if code, _, _ := keysTest(t, f.env, "--record", "x.txt", "--skip", " paste, wheel,,"); code != 0 || strings.Join(f.gotSkip, ",") != "paste,wheel" {
		t.Errorf("code %d, skip %q", code, f.gotSkip)
	}
	f = newRecordFake(nil)
	code, _, stderr := keysTest(t, f.env, "--record", "x.txt", "--skip", "paste,nope")
	if code != 2 || f.created != "" || !strings.Contains(stderr, "unknown step nope") || !strings.Contains(stderr, "ctrl+k") {
		t.Errorf("code %d, created %q, stderr %q", code, f.created, stderr)
	}
}
