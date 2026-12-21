package persist

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/safeopen"
)

// privateDir is a 0700 directory, short enough for a Unix socket's path.
func privateDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// mkfifo makes a named pipe (mode 0600) at path. Cleanup lets go any
// open still waiting on it, so that no goroutine is left behind.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { release(path) })
}

// release opens path both ways without blocking and closes it: an open
// blocked on the pipe for reading (waiting for a writer) or for writing
// (waiting for a reader) returns. An open that finds no peer fails,
// which is fine.
func release(path string) {
	if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		f.Close()
	}
	if f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
		f.Close()
	}
}

// within runs fn and fails the test if it has not returned in 2 seconds:
// opening a named pipe blocks until the other end is opened.
func within(t *testing.T, fifo string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		limit := time.After(2 * time.Second)
		for waiting := true; waiting; {
			release(fifo)
			select {
			case <-done:
				waiting = false
			case <-limit:
				t.Fatalf("hung on the named pipe %s, and still waits after it was let go", fifo)
			case <-time.After(10 * time.Millisecond):
			}
		}
		t.Fatalf("hung on the named pipe %s: want a refusal at once", fifo)
	}
}

// wantKind wants ErrUnsafe with "<path> is not a regular file (<kind>)".
func wantKind(t *testing.T, err error, path, kind string) {
	t.Helper()
	want := path + " is not a regular file (" + kind + ")"
	if !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), want) {
		t.Errorf("err %v, want ErrUnsafe with %q", err, want)
	}
}

// wantPipeLeft wants path still a named pipe after the refusal.
func wantPipeLeft(t *testing.T, path string) {
	t.Helper()
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("%s after the refusal: %v, %v; want the pipe left", path, fi, err)
	}
}

// OpenPrivate and ReadPrivate refuse a named pipe at once, naming it,
// where opening it to read waited for a writer: a pipe as account.json,
// state.json or a tail positions file hung every command that reads it.
func TestOpenPrivateRefusesNamedPipe(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(string) error
	}{
		{"OpenPrivate", func(p string) error {
			f, err := OpenPrivate(p)
			if f != nil {
				f.Close()
			}
			return err
		}},
		{"ReadPrivate", func(p string) error { _, err := ReadPrivate(p, 1<<10); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(privateDir(t), "state.json")
			mkfifo(t, path)
			var err error
			within(t, path, func() { err = tc.call(path) })
			wantKind(t, err, path, "a named pipe")
			wantPipeLeft(t, path)
		})
	}
}

// OpenAppend refuses a named pipe at once, where opening it to write
// waited for a reader: a pipe as the --debug log or reads.log hung the
// command.
func TestOpenAppendRefusesNamedPipe(t *testing.T) {
	path := filepath.Join(privateDir(t), "reads.log")
	mkfifo(t, path)
	var err error
	within(t, path, func() {
		var f *os.File
		f, err = OpenAppend(path)
		if f != nil {
			f.Close()
		}
	})
	wantKind(t, err, path, "a named pipe")
	wantPipeLeft(t, path)
}

// LoadPositions refuses a named pipe as the positions file at once, with
// the error (not as Missing or Discarded): it reads through ReadPrivate.
func TestLoadPositionsRefusesNamedPipe(t *testing.T) {
	path := StateFile(privateDir(t))
	mkfifo(t, path)
	var err error
	within(t, path, func() { _, _, err = LoadPositions(path, "wss://chat.example/") })
	wantKind(t, err, path, "a named pipe")
	wantPipeLeft(t, path)
}

// A file that is not regular is refused by what it is. A socket is
// refused before it is opened (opening one fails with an errno of its
// own); a directory opens, and is refused by the check on what opened.
func TestOpenPrivateNamesKind(t *testing.T) {
	d := privateDir(t)
	sock := filepath.Join(d, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	if err := os.Chmod(sock, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(d, "dir")
	if err := os.Mkdir(dir, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, kind string }{
		{sock, "a socket"},
		{dir, "a directory"},
	} {
		_, err := ReadPrivate(tc.path, 1<<10)
		wantKind(t, err, tc.path, tc.kind)
	}
}

// A file over ReadPrivate's limit is refused in readable units: KiB or
// MiB when the limit is a whole number of them, else bytes. The error
// still matches ErrTooLarge.
func TestReadPrivateTooLargeWords(t *testing.T) {
	for _, tc := range []struct {
		limit int64
		words string
	}{
		{64 << 10, "64 KiB"},
		{4 << 20, "4 MiB"},
		{1000, "1000 bytes"},
	} {
		path := filepath.Join(privateDir(t), "account.json")
		if err := WritePrivate(path, make([]byte, tc.limit+1)); err != nil {
			t.Fatal(err)
		}
		_, err := ReadPrivate(path, tc.limit)
		want := path + " is larger than " + tc.words
		if !errors.Is(err, ErrTooLarge) || err == nil || err.Error() != want {
			t.Errorf("limit %d: err %v, want %q", tc.limit, err, want)
		}
	}
}

// A device is refused unopened, by what it is (persist never follows a
// symlink, so the device itself is the path).
func TestReadPrivateRefusesDevice(t *testing.T) {
	_, err := ReadPrivate(os.DevNull, 1<<10)
	wantKind(t, err, os.DevNull, "a device")
}

// A named pipe at the lock file, opened read-write outside safeopen (the
// open does not wait on a pipe), is refused by what it is, by the same
// words.
func TestOpenLockFileNamesKind(t *testing.T) {
	path := filepath.Join(privateDir(t), "account.lock")
	mkfifo(t, path)
	var f *os.File
	var err error
	within(t, path, func() { f, err = openLockFile(path) })
	if f != nil {
		f.Close()
	}
	wantKind(t, err, path, "a named pipe")
	wantPipeLeft(t, path)
}

// Each refusal of a file that is not regular carries persist's prefix,
// with the kind's words, or the plain words for any other kind of file.
func TestNotRegularPrefix(t *testing.T) {
	for _, tc := range []struct {
		mode os.FileMode
		want string
	}{
		{os.ModeNamedPipe, "unsafe path: /s/f is not a regular file (a named pipe)"},
		{os.ModeDevice, "unsafe path: /s/f is not a regular file (a device)"},
		{os.ModeSocket, "unsafe path: /s/f is not a regular file (a socket)"},
		{os.ModeDir, "unsafe path: /s/f is not a regular file (a directory)"},
		{os.ModeIrregular, "unsafe path: /s/f is not a regular file"},
	} {
		err := unsafeOpen(&safeopen.NotRegularError{Path: "/s/f", Mode: tc.mode})
		if !errors.Is(err, ErrUnsafe) || err.Error() != tc.want {
			t.Errorf("mode %v: err %v, want %q", tc.mode, err, tc.want)
		}
	}
}
