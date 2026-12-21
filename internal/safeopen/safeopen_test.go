package safeopen

import (
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func tmp(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "so")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// within fails the test if fn has not returned in 2 seconds; it lets go
// of the pipe so no goroutine is left behind.
func within(t *testing.T, fifo string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
		return
	case <-time.After(2 * time.Second):
	}
	for i := 0; i < 100; i++ {
		for _, fl := range []int{os.O_WRONLY, os.O_RDONLY} {
			if f, err := os.OpenFile(fifo, fl|syscall.O_NONBLOCK, 0); err == nil {
				f.Close()
			}
		}
		select {
		case <-done:
			t.Fatalf("hung on %s", fifo)
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatalf("hung on %s and still waits", fifo)
}

func wantKind(t *testing.T, err error, path, kind string) {
	t.Helper()
	var nr *NotRegularError
	want := path + " is not a regular file"
	if kind != "" {
		want += " (" + kind + ")"
	}
	if !errors.As(err, &nr) || err.Error() != want {
		t.Errorf("err %v, want %q", err, want)
	}
}

func TestOpenKinds(t *testing.T) {
	d := tmp(t)
	pipe := filepath.Join(d, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(d, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dev := filepath.Join(d, "dev")
	if err := os.Symlink(os.DevNull, dev); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, kind string
		follow     bool
	}{
		{pipe, "a named pipe", true}, {pipe, "a named pipe", false},
		{sock, "a socket", true}, {d, "a directory", true},
		{os.DevNull, "a device", false}, {dev, "a device", true},
	} {
		var err error
		within(t, pipe, func() {
			var f *os.File
			f, _, err = Open(tc.path, tc.follow)
			if f != nil {
				f.Close()
			}
		})
		wantKind(t, err, tc.path, tc.kind)
	}
	// Anything else has no kind.
	e := &NotRegularError{Path: "p", Mode: fs.ModeIrregular}
	if e.Error() != "p is not a regular file" {
		t.Errorf("fallback: %q", e)
	}
}

func TestOpenSymlinkNotFollowed(t *testing.T) {
	d := tmp(t)
	link := filepath.Join(d, "l")
	if err := os.Symlink(filepath.Join(d, "missing"), link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(link, false); !errors.Is(err, ErrSymlink) || err.Error() != link+" is a symlink" {
		t.Errorf("not following: %v", err)
	}
	// Followed, a link to a missing file is a missing file.
	if _, _, err := Open(link, true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("following: %v", err)
	}
	if _, _, err := OpenAppend(link, 0o600); !errors.Is(err, ErrSymlink) {
		t.Errorf("append: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(d, "missing")); err == nil {
		t.Error("the link's target was created")
	}
}

// A file swapped in after the Stat is refused by the check on the
// descriptor, without waiting. finish is what Open runs on the opened file.
func TestFinishRefusesSwapped(t *testing.T) {
	d := tmp(t)
	pipe := filepath.Join(d, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	within(t, pipe, func() {
		f, e := os.OpenFile(pipe, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if e != nil {
			err = e
			return
		}
		_, _, err = finish(f, pipe)
	})
	wantKind(t, err, pipe, "a named pipe")
}

func TestOpenRegularReadsWhole(t *testing.T) {
	d := tmp(t)
	path := filepath.Join(d, "f")
	want := strings.Repeat("x", 300<<10)
	if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	f, fi, err := Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if !fi.Mode().IsRegular() {
		t.Error("not regular")
	}
	if fl, _, _ := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFL, 0); fl&syscall.O_NONBLOCK != 0 {
		t.Error("O_NONBLOCK still set")
	}
	b, err := io.ReadAll(f)
	if err != nil || string(b) != want {
		t.Errorf("read %d bytes, %v", len(b), err)
	}
	if _, _, err := Open(filepath.Join(d, "none"), true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestOpenAppend(t *testing.T) {
	d := tmp(t)
	path := filepath.Join(d, "log")
	for _, s := range []string{"a", "b"} {
		f, _, err := OpenAppend(path, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if b, _ := os.ReadFile(path); string(b) != "ab" {
		t.Errorf("file %q", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	pipe := filepath.Join(d, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	within(t, pipe, func() { _, _, err = OpenAppend(pipe, 0o600) })
	wantKind(t, err, pipe, "a named pipe")
	if fi, e := os.Lstat(pipe); e != nil || fi.Mode()&fs.ModeNamedPipe == 0 {
		t.Errorf("pipe not left: %v", e)
	}
}

func TestReadCappedWords(t *testing.T) {
	for _, tc := range []struct {
		limit int64
		words string
	}{{64 << 10, "64 KiB"}, {1 << 20, "1 MiB"}, {4 << 20, "4 MiB"}, {1000, "1000 bytes"}} {
		_, err := ReadCapped(strings.NewReader(strings.Repeat("x", int(tc.limit)+1)), "p", tc.limit)
		if !errors.Is(err, ErrTooLarge) || err.Error() != "p is larger than "+tc.words {
			t.Errorf("limit %d: %v", tc.limit, err)
		}
		b, err := ReadCapped(strings.NewReader(strings.Repeat("x", int(tc.limit))), "p", tc.limit)
		if err != nil || int64(len(b)) != tc.limit {
			t.Errorf("at the limit: %d, %v", len(b), err)
		}
	}
}
