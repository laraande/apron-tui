package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// pipeTerm is a terminal over the read end of a pipe: a file, so its reads
// can be stopped, as on stdin.
func pipeTerm(t *testing.T) (stdTerminal, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return stdTerminal{r}, w
}

// readNext reads what is in r now, with a time limit.
func readNext(t *testing.T, r *os.File) string {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.SetReadDeadline(time.Time{}) }() // reset; the pipe may be closed by now
	buf := make([]byte, 64)
	n, err := r.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// docs/DESIGN.md §7.1: once a sign-in run from the UI ends, its reader is
// stopped and gone, and the next key is the UI's.
func TestKeyReaderStopLeavesLaterInput(t *testing.T) {
	term, w := pipeTerm(t)
	k, err := startKeys(term)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, w, "a")
	select {
	case b := <-k.keys:
		if string(b) != "a" {
			t.Fatalf("got %q", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no key")
	}
	k.stop() // the reader is waiting in a read
	k.stop() // a second stop does nothing
	if _, ok := <-k.keys; ok {
		t.Fatal("keys not closed after stop")
	}
	mustWrite(t, w, "b")
	if got := readNext(t, term.f); got != "b" {
		t.Errorf("the next reader got %q, want b", got)
	}
}

// A stop while nobody takes the keys does not wait for ever: what was read
// is dropped.
func TestKeyReaderStopWithKeysNotTaken(t *testing.T) {
	term, w := pipeTerm(t)
	k, err := startKeys(term)
	if err != nil {
		t.Fatal(err)
	}
	for range 40 {
		mustWrite(t, w, "x")
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() { k.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not return")
	}
}

// stop of a sign-in's start ends its reader and leaves the input for the
// next reader.
func TestSignInStopEndsReader(t *testing.T) {
	term, w := pipeTerm(t)
	s := &pageSignIn{env: signInEnv{term: term}, o: out.New(&bytes.Buffer{}), e: out.New(&bytes.Buffer{})}
	stop, err := s.start()
	if err != nil {
		t.Fatal(err)
	}
	stop()
	mustWrite(t, w, "next")
	if got := readNext(t, term.f); got != "next" {
		t.Errorf("the next reader got %q", got)
	}
}

// A question cancelled while it waits takes no later answer: its read is
// stopped.
func TestAskYesCancelledLeavesLaterInput(t *testing.T) {
	term, w := pipeTerm(t)
	ctx, cancel := context.WithCancel(t.Context())
	got := make(chan error, 1)
	go func() {
		_, err := askYes(ctx, term, out.New(&bytes.Buffer{}), sanitize.Line("ok? "))
		got <- err
	}()
	time.Sleep(20 * time.Millisecond) // let it wait in the read
	cancel()
	if err := <-got; err == nil {
		t.Fatal("no error after cancel")
	}
	mustWrite(t, w, "y\n")
	if s := readNext(t, term.f); s != "y\n" {
		t.Errorf("the next reader got %q", s)
	}
}

// TestKeyReaderFileAndDevNull: stdin redirected from a file or /dev/null
// (login --token-stdin < file, cron, ssh -n) is read to its end, and the
// end closes keys. epoll refuses such files (Linux), and kqueue never
// reports a file's end (macOS), so they are read without a stoppable read.
func TestKeyReaderFileAndDevNull(t *testing.T) {
	file := t.TempDir() + "/stdin"
	if err := os.WriteFile(file, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{file: "abc\n", os.DevNull: ""} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		k, err := startKeys(stdTerminal{f})
		if err != nil {
			t.Fatalf("%s: startKeys: %v", name, err)
		}
		var got []byte
		timeout := time.After(2 * time.Second)
	read:
		for {
			select {
			case b, ok := <-k.keys:
				if !ok {
					break read
				}
				got = append(got, b...)
			case <-timeout:
				t.Fatalf("%s: keys not closed at the end of the file (got %q)", name, got)
			}
		}
		if string(got) != want {
			t.Errorf("%s: read %q, want %q", name, got, want)
		}
		k.stop()
		f.Close()
	}
}

// N61: the sign-in page shows a server's wait in whole seconds, as tail does.
func TestN61_SignInDialRetryAfterWholeSeconds(t *testing.T) {
	env := signInEnv{dialBare: func(context.Context, client.Config) (*client.Bare, error) {
		return nil, &client.DialError{Reason: "server full", RetryAfter: 29*time.Second + 869871234*time.Nanosecond}
	}}
	s := &pageSignIn{env: env, addr: "wss://chat.example/"}
	_, err := s.dial(context.Background())
	if err == nil || !strings.HasSuffix(err.Error(), "server full (the server asks to wait 30s)") {
		t.Errorf("err = %v, want the wait as 30s", err)
	}
}
