package signin

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
)

// docs/DESIGN.md §7.1: once a sign-in run from the UI ends, its reader is
// stopped and gone, and the next key is the UI's.
func TestKeyReaderStopLeavesLaterInput(t *testing.T) {
	term, w := pipeTerm(t)
	k, err := StartKeys(term)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, w, "a")
	select {
	case b := <-k.Keys:
		if string(b) != "a" {
			t.Fatalf("got %q", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no key")
	}
	k.Stop() // the reader is waiting in a read
	k.Stop() // a second stop does nothing
	if _, ok := <-k.Keys; ok {
		t.Fatal("keys not closed after stop")
	}
	mustWrite(t, w, "b")
	if got := readNext(t, term.F); got != "b" {
		t.Errorf("the next reader got %q, want b", got)
	}
}

// A stop while nobody takes the keys does not wait for ever: what was read
// is dropped.
func TestKeyReaderStopWithKeysNotTaken(t *testing.T) {
	term, w := pipeTerm(t)
	k, err := StartKeys(term)
	if err != nil {
		t.Fatal(err)
	}
	for range 40 {
		mustWrite(t, w, "x")
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() { k.Stop(); close(done) }()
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
	s := &pageSignIn{env: Env{Term: term}, o: out.New(&bytes.Buffer{}), e: out.New(&bytes.Buffer{})}
	stop, err := s.start()
	if err != nil {
		t.Fatal(err)
	}
	stop()
	mustWrite(t, w, "next")
	if got := readNext(t, term.F); got != "next" {
		t.Errorf("the next reader got %q", got)
	}
}

// TestKeyReaderFileAndDevNull: stdin redirected from a file or /dev/null
// (login --token-stdin < file, cron, ssh -n) is read to its end, and the
// end closes Keys. epoll refuses such files (Linux), and kqueue never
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
		k, err := StartKeys(StdTerminal{f})
		if err != nil {
			t.Fatalf("%s: StartKeys: %v", name, err)
		}
		var got []byte
		timeout := time.After(2 * time.Second)
	read:
		for {
			select {
			case b, ok := <-k.Keys:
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
		k.Stop()
		f.Close()
	}
}

// N61: the sign-in page shows a server's wait in whole seconds, as tail does.
func TestN61_SignInDialRetryAfterWholeSeconds(t *testing.T) {
	env := Env{DialBare: func(context.Context, client.Config) (*client.Bare, error) {
		return nil, &client.DialError{Reason: "server full", RetryAfter: 29*time.Second + 869871234*time.Nanosecond}
	}}
	s := &pageSignIn{env: env, addr: "wss://chat.example/"}
	_, err := s.dial(context.Background())
	if err == nil || !strings.HasSuffix(err.Error(), "server full (the server asks to wait 30s)") {
		t.Errorf("err = %v, want the wait as 30s", err)
	}
}
