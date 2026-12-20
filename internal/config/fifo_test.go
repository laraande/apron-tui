package config

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// mkfifo makes a named pipe at path. Cleanup opens it once for writing,
// without blocking, which lets go a reader still waiting in open (a
// build that hangs), so that no goroutine is left behind.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { release(path) })
}

// release opens path for writing without blocking and closes it: a
// reader blocked opening the FIFO returns. With no reader the open fails
// (ENXIO), which is fine.
func release(path string) {
	if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		f.Close()
	}
}

// within runs fn and fails the test if it has not returned in a short
// while: a FIFO opened to read blocks until a writer comes.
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
		// Each open the code makes waits again: let go each in turn, for
		// at most 2 more seconds (fn may wait on something else).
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

func wantNotRegular(t *testing.T, err error, path string) {
	t.Helper()
	if !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), path+" is not a regular file") {
		t.Errorf("err %v, want %q", err, path+" is not a regular file")
	}
}

// Load and LoadSettings refuse a named pipe as config.toml or
// servers.toml (or a symlink to one) as not a regular file, at once,
// where opening it to read waited for a writer.
func TestLoadRefusesNamedPipe(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		link       bool
		settings   bool
	}{
		{"config.toml", ConfigFile, false, true},
		{"servers.toml", ServersFile, false, false},
		{"servers.toml symlink", ServersFile, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cfgDir(t)
			path := filepath.Join(d, tc.file)
			fifo := path
			if tc.link {
				fifo = filepath.Join(d, "pipe")
				if err := os.Symlink(fifo, path); err != nil {
					t.Fatal(err)
				}
			}
			mkfifo(t, fifo)
			var err error
			within(t, fifo, func() { _, err = Load(d) })
			wantNotRegular(t, err, path)
			if tc.settings {
				within(t, fifo, func() { _, err = LoadSettings(d) })
				wantNotRegular(t, err, path)
			}
		})
	}
}

// Recheck (the Preferences overlay's notice) returns at once for a
// config.toml made a named pipe after Load: a change, with Load's
// refusal as the reason, config.toml's own.
func TestRecheckNamedPipe(t *testing.T) {
	d := cfgDir(t)
	was, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, ConfigFile)
	mkfifo(t, path)
	var ch Change
	within(t, path, func() { ch = Recheck(d, was) })
	if !ch.Changed || !ch.Settings {
		t.Errorf("change %+v, want Changed and Settings", ch)
	}
	wantNotRegular(t, ch.Err, path)
}

// WriteServers refuses a servers.toml that is a named pipe, at once,
// and leaves it in place: it read the old file with no check to find
// its version.
func TestWriteServersNamedPipe(t *testing.T) {
	d := cfgDir(t)
	path := filepath.Join(d, ServersFile)
	mkfifo(t, path)
	var err error
	within(t, path, func() { err = WriteServers(d, []Server{{"wss://a.example/ws"}}) })
	wantNotRegular(t, err, path)
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("servers.toml after the refusal: %v, %v; want the pipe left", fi, err)
	}
}

// WriteServers refuses to replace a servers.toml that grew past the
// limit after Load (a hand edit or a writer that skips the lock), as
// Load refuses it, and leaves it as it was: it read the whole file
// into memory, then replaced it.
func TestWriteServersPastLimit(t *testing.T) {
	d := cfgDir(t)
	path := filepath.Join(d, ServersFile)
	body := pad(t, "[[server]]\naddress = \"wss://a.example/ws\"\n", maxFile, "#\n")
	write(t, path, body, 0o600)
	err := WriteServers(d, []Server{{"wss://b.example/ws"}})
	if err == nil || !strings.Contains(err.Error(), path+" is larger than 1 MiB") {
		t.Errorf("err %v, want %q", err, path+" is larger than 1 MiB")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != body {
		t.Errorf("servers.toml changed (%d bytes, %v), want it as it was", len(b), err)
	}
}

// shortDir is a config directory with a path short enough for a Unix
// socket in it (macOS allows 104 bytes; t.TempDir is longer there).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "cfg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// listenUnix makes a Unix socket at path, open until the test ends.
func listenUnix(t *testing.T, path string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
}

// Load refuses a servers.toml that is a Unix socket as not a regular
// file. The open of a socket fails on its own, with another error: the
// refusal shows the path is checked before it is opened.
func TestLoadRefusesSocket(t *testing.T) {
	d := shortDir(t)
	path := filepath.Join(d, ServersFile)
	listenUnix(t, path)
	_, err := Load(d)
	wantNotRegular(t, err, path)
}

// WriteServers refuses a servers.toml that is a Unix socket and leaves
// it in place, where the failed open let it replace the socket.
func TestWriteServersSocket(t *testing.T) {
	d := shortDir(t)
	path := filepath.Join(d, ServersFile)
	listenUnix(t, path)
	err := WriteServers(d, []Server{{"wss://a.example/ws"}})
	wantNotRegular(t, err, path)
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSocket == 0 {
		t.Errorf("servers.toml after the refusal: %v, %v; want the socket left", fi, err)
	}
}

// Load refuses a config.toml or servers.toml that is a symlink to a
// device as not a regular file, unopened: opening a device can have
// side effects (/dev/null has none, so the test can open it).
func TestLoadRefusesDevice(t *testing.T) {
	for _, file := range []string{ConfigFile, ServersFile} {
		t.Run(file, func(t *testing.T) {
			d := cfgDir(t)
			path := filepath.Join(d, file)
			if err := os.Symlink(os.DevNull, path); err != nil {
				t.Fatal(err)
			}
			_, err := Load(d)
			wantNotRegular(t, err, path)
		})
	}
}

// WriteServers still writes servers.toml where there is none, and
// replaces a regular file whose version it cannot read (garbage): both
// reach the capped read of the old file and get past it.
func TestWriteServersMissingOrGarbage(t *testing.T) {
	for _, tc := range []struct {
		name string
		old  *string
	}{
		{"missing", nil},
		{"garbage", ptr("\x00\xff not = [toml\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cfgDir(t)
			path := filepath.Join(d, ServersFile)
			if tc.old != nil {
				write(t, path, *tc.old, 0o600)
			}
			list := []Server{{"wss://b.example/ws"}}
			if err := WriteServers(d, list); err != nil {
				t.Fatal(err)
			}
			c, err := Load(d)
			if err != nil || len(c.Servers) != 1 || c.Servers[0] != list[0] {
				t.Errorf("Load after WriteServers = %+v, %v; want %v", c.Servers, err, list)
			}
		})
	}
}

func ptr(s string) *string { return &s }
