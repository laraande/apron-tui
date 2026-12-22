package persist

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestServerKey(t *testing.T) {
	a, b := ServerKey("wss://chat.example/"), ServerKey("wss://chat.example/ws")
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(a) {
		t.Errorf("key %q is not 16 hex digits", a)
	}
	if a == b {
		t.Error("two addresses share a key")
	}
	if a != ServerKey("wss://chat.example/") {
		t.Error("the key is not stable")
	}
	// SHA-256("wss://chat.example/"), first 8 bytes.
	if a != "1975a1723577a698" {
		t.Errorf("key %q", a)
	}
}

func TestEnsureServerDir(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := EnsureServerDir(sd, "wss://chat.example/")
	if err != nil {
		t.Fatal(err)
	}
	if dir != ServerDir(sd, "wss://chat.example/") {
		t.Errorf("dir %s", dir)
	}
	for _, d := range []string{sd, filepath.Join(sd, ServersDir), dir} {
		fi, err := os.Lstat(d)
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v, %v", d, fi.Mode(), err)
		}
	}
	// A state directory that others can read is refused, by path (S-L5).
	if err := os.Chmod(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureServerDir(sd, "wss://chat.example/"); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0755 state dir: %v", err)
	}
}

// The log directory uses the server's key, in its own tree, with the same
// checks as the server directory.
func TestEnsureLogDir(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := EnsureLogDir(sd, "wss://chat.example/")
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(sd, LogsDir, ServerKey("wss://chat.example/")) || dir == ServerDir(sd, "wss://chat.example/") {
		t.Errorf("dir %s", dir)
	}
	for _, d := range []string{sd, filepath.Join(sd, LogsDir), dir} {
		fi, err := os.Lstat(d)
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v, %v", d, fi.Mode(), err)
		}
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureLogDir(sd, "wss://chat.example/"); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0755 log dir: %v", err)
	}
}

func TestWriteReadPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.json")
	if _, err := ReadPrivate(path, 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	for _, data := range []string{"one", "second"} {
		if err := WritePrivate(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		b, err := ReadPrivate(path, 10)
		if err != nil || string(b) != data {
			t.Errorf("read %q, %v; want %q", b, err, data)
		}
	}
	fi, _ := os.Lstat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("temp files left: %v", entries)
	}
	if _, err := ReadPrivate(path, 3); err == nil {
		t.Error("a file over the limit was read")
	}
}

// S-L5: a file with another mode, a symlink, or a directory is refused.
func TestReadPrivateRefuses(t *testing.T) {
	dir := t.TempDir()
	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivate(open, 10); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0644: %v", err)
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivate(link, 10); !errors.Is(err, ErrUnsafe) {
		t.Errorf("symlink: %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivate(sub, 10); err == nil {
		t.Error("a directory was read")
	}
}

func TestWritePrivateMissingDir(t *testing.T) {
	if err := WritePrivate(filepath.Join(t.TempDir(), "no", "f"), nil); err == nil {
		t.Error("wrote into a missing directory")
	}
}

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	l, err := Lock(t.Context(), path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := TryLock(path); ok || err != nil {
		t.Errorf("TryLock on a held lock: %v, %v", ok, err)
	}
	got := make(chan error, 1)
	go func() {
		l2, err := Lock(t.Context(), path, time.Minute)
		l2.Unlock()
		got <- err
	}()
	time.Sleep(3 * lockPoll)
	l.Unlock()
	l.Unlock() // twice is fine
	if err := <-got; err != nil {
		t.Errorf("Lock after Unlock: %v", err)
	}
	l3, ok, err := TryLock(path)
	if !ok || err != nil {
		t.Errorf("TryLock on a free lock: %v, %v", ok, err)
	}
	l3.Unlock()
	fi, _ := os.Lstat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("lock file mode %v", fi.Mode())
	}
	var nilLock *FileLock
	nilLock.Unlock()
}

func TestLockTimeoutAndCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	held, ok, err := TryLock(path)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer held.Unlock()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := Lock(t.Context(), path, 30*time.Second); !errors.Is(err, ErrLockTimeout) {
			t.Errorf("Lock = %v, want ErrLockTimeout", err)
		}
		if d := time.Since(start); d < 30*time.Second || d > 31*time.Second {
			t.Errorf("waited %v", d)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := Lock(ctx, path, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Lock = %v, want the context's error", err)
		}
	})
}

func TestLockRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "x.lock")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(t.Context(), link, time.Second); !errors.Is(err, ErrUnsafe) {
		t.Errorf("Lock: %v", err)
	}
	if _, _, err := TryLock(link); !errors.Is(err, ErrUnsafe) {
		t.Errorf("TryLock: %v", err)
	}
	open := filepath.Join(dir, "open.lock")
	if err := os.WriteFile(open, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := TryLock(open); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0644 lock file: %v", err)
	}
}

func TestCheckServerDir(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	if _, err := CheckServerDir(sd, "wss://a/"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := os.Lstat(sd); err == nil {
		t.Error("CheckServerDir created the state directory")
	}
	dir, _ := EnsureServerDir(sd, "wss://a/")
	if got, err := CheckServerDir(sd, "wss://a/"); err != nil || got != dir {
		t.Errorf("CheckServerDir = %s, %v", got, err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckServerDir(sd, "wss://a/"); !errors.Is(err, ErrUnsafe) {
		t.Errorf("0755: %v", err)
	}
}

// A lock on a file that was removed meanwhile is not a lock on the path:
// TryLock opens the path again.
func TestTryLockAfterRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	f, err := openLockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if same, err := isPath(f, path); !same || err != nil {
		t.Errorf("isPath = %v, %v", same, err)
	}
	os.Remove(path)
	if same, _ := isPath(f, path); same {
		t.Error("isPath on a removed file")
	}
	l, ok, err := TryLock(path)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if same, _ := isPath(l.f, path); !same {
		t.Error("TryLock holds a file that is not at the path")
	}
}

// A logout removes the lock file, or another takes its place, while
// TryLock is between opening and locking it: the lock TryLock returns is
// still a lock on the path. Only a holder of the lock changes the file, so
// one that does not hold means TryLock kept a lock on a file that is gone.
// Whether a change falls between an open and its lock is up to chance: the
// many calls make it likely, and nothing here can tell that it happened.
func TestTryLockRace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(path, spare string) error
	}{
		{"removed", func(path, _ string) error { return os.Remove(path) }},
		{"replaced", func(path, spare string) error {
			if err := os.WriteFile(spare, nil, 0o600); err != nil {
				return err
			}
			return os.Rename(spare, path)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "x.lock")
			var wg sync.WaitGroup
			var changes atomic.Int64
			for i := range 4 {
				spare := path + "." + strconv.Itoa(i)
				wg.Go(func() {
					for range 5000 {
						l, ok, err := TryLock(path)
						if err != nil {
							t.Error(err)
							return
						}
						if !ok {
							continue
						}
						holds := l.Holds(path)
						if holds {
							err = tc.change(path, spare)
						}
						l.Unlock()
						if !holds || err != nil {
							t.Errorf("Holds = %v, change: %v", holds, err)
							return
						}
						changes.Add(1)
					}
				})
			}
			wg.Wait()
			if changes.Load() == 0 {
				t.Error("no call took the lock, so the file never changed")
			}
		})
	}
}

// Holds is false once the lock file is removed or replaced (a logout).
func TestFileLockHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	l, ok, err := TryLock(path)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if !l.Holds(path) {
		t.Error("a fresh lock does not hold")
	}
	os.Remove(path)
	if l.Holds(path) {
		t.Error("holds after removal")
	}
	var nl *FileLock
	if nl.Holds(path) {
		t.Error("nil holds")
	}
}
