package auth

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/persist"
)

// release opens path both ways without blocking and closes it, so that
// an open blocked on the named pipe returns.
func release(path string) {
	for _, flag := range []int{os.O_WRONLY, os.O_RDONLY} {
		if f, err := os.OpenFile(path, flag|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	}
}

// returnsAtOnce runs fn and fails the test if it has not returned in 2
// seconds, then lets the pipe go until it does.
func returnsAtOnce(t *testing.T, fifo string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		return
	case <-time.After(2 * time.Second):
	}
	limit := time.After(2 * time.Second)
	for {
		release(fifo)
		select {
		case <-done:
			t.Fatalf("hung on the named pipe %s: want a refusal at once", fifo)
		case <-limit:
			t.Fatalf("hung on the named pipe %s, and still waits after it was let go", fifo)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// An account.json made a named pipe is refused at once by Load (every
// command's look before it dials), naming it, where the read waited for a
// writer; Save, which reads the old file for its unknown members, returns
// at once too, and writes a regular file over the pipe.
func TestAccountFileNamedPipe(t *testing.T) {
	s, sd := newStore(t)
	if _, err := persist.EnsureServerDir(sd, testAddr); err != nil {
		t.Fatal(err)
	}
	path := accountPath(sd)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { release(path) })

	var err error
	returnsAtOnce(t, path, func() { _, _, err = s.Load(testAddr) })
	want := path + " is not a regular file (a named pipe)"
	if !errors.Is(err, persist.ErrUnsafe) || !strings.Contains(err.Error(), want) {
		t.Errorf("Load: err %v, want ErrUnsafe with %q", err, want)
	}

	returnsAtOnce(t, path, func() {
		h, err := s.Lock(t.Context(), testAddr)
		if err != nil {
			t.Error(err)
			return
		}
		defer h.Unlock()
		if err := h.Save(Account{Scheme: "token", Token: "t1"}); err != nil {
			t.Errorf("Save over the named pipe: %v, want it written over", err)
		}
	})

	// The save writes a regular 0600 file in the pipe's place (docs/COMMANDS.md:
	// --replace writes over a named pipe), and it loads.
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
		t.Errorf("after Save: mode %v, want a regular 0600 file", fi.Mode())
	}
	a, ok, err := s.Load(testAddr)
	if err != nil || !ok || a.Token != "t1" {
		t.Errorf("Load after Save: %+v, %v, %v; want token t1", a, ok, err)
	}
}
