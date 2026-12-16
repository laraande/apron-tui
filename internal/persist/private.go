package persist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ServersDir is the directory under the state directory that holds one
// directory per server (docs/DESIGN.md §6.2).
const ServersDir = "servers"

// ServerKey is the name of a server's directory: the first 16 hex digits of
// SHA-256 of its normalized address (docs/DESIGN.md §6.2). The address
// itself never becomes a path.
func ServerKey(addr string) string {
	sum := sha256.Sum256([]byte(addr))
	return hex.EncodeToString(sum[:8])
}

// ServerDir is the directory of the server at the normalized address addr.
func ServerDir(stateDir, addr string) string {
	return filepath.Join(stateDir, ServersDir, ServerKey(addr))
}

// LogsDir is the directory under the state directory that holds one
// directory of debug logs per server (docs/DESIGN.md §6.2, §9.6). It is
// apart from ServersDir, so logout, which removes a server's directory,
// leaves the logs alone.
const LogsDir = "logs"

// LogDir is the debug log directory of the server at the normalized
// address addr: the same key as ServerDir.
func LogDir(stateDir, addr string) string {
	return filepath.Join(stateDir, LogsDir, ServerKey(addr))
}

// EnsureLogDir creates and checks the state directory, its logs
// directory, and the log directory of addr, each with mode 0700
// (docs/DESIGN.md §9.6), and returns the last.
func EnsureLogDir(stateDir, addr string) (string, error) {
	dir := LogDir(stateDir, addr)
	for _, d := range []string{stateDir, filepath.Dir(dir), dir} {
		if err := EnsureDir(d); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// EnsureServerDir creates and checks the state directory, its servers
// directory, and the directory of addr, each with mode 0700
// (docs/DESIGN.md §9.6), and returns the last.
func EnsureServerDir(stateDir, addr string) (string, error) {
	dir := ServerDir(stateDir, addr)
	for _, d := range []string{stateDir, filepath.Dir(dir), dir} {
		if err := EnsureDir(d); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// CheckServerDir checks, without creating anything, the state directory,
// its servers directory, and the directory of addr, as EnsureServerDir does,
// and returns the last. A missing level is an error that matches
// fs.ErrNotExist.
func CheckServerDir(stateDir, addr string) (string, error) {
	dir := ServerDir(stateDir, addr)
	for _, d := range []string{stateDir, filepath.Dir(dir), dir} {
		fi, err := os.Lstat(d)
		if err != nil {
			return "", err
		}
		if err := checkPrivate(d, fi, true); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// ErrTooLarge: a file is larger than the limit given to ReadPrivate.
var ErrTooLarge = errors.New("file is too large")

// tooLargeError is the error of ReadPrivate for a file over its limit; it
// matches ErrTooLarge and keeps its own text.
type tooLargeError struct {
	path  string
	limit int64
}

func (e *tooLargeError) Error() string {
	return fmt.Sprintf("%s is larger than %d bytes", e.path, e.limit)
}

func (e *tooLargeError) Is(target error) bool { return target == ErrTooLarge }

// OpenPrivate opens a file without following a symlink, after checking
// the file it opened: a regular file owned by the current user, mode 0600
// (docs/DESIGN.md §9.6). A missing file is an error that matches
// fs.ErrNotExist. The caller closes it.
func OpenPrivate(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("%w: %s is a symlink", ErrUnsafe, path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		err = checkPrivate(path, fi, false)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// ReadPrivate reads a file of at most limit bytes (OpenPrivate). A larger
// file is an error that matches ErrTooLarge.
func ReadPrivate(path string, limit int64) ([]byte, error) {
	f, err := OpenPrivate(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, &tooLargeError{path, limit}
	}
	return b, nil
}

// WritePrivate replaces path with data: a temp file from os.CreateTemp in
// the same directory, mode 0600, synced, then renamed over path
// (docs/DESIGN.md §6.2, §9.6). A reader sees the old file or the new one,
// never a part. The directory must have passed EnsureDir.
func WritePrivate(path string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	// CreateTemp makes the file 0600 already; say so in case that changes.
	if err = f.Chmod(0o600); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	// The rename survives a crash only once the directory is synced: a
	// rotated token that comes back after a power cut may be taken for a
	// stolen one (§5.2).
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ErrLockTimeout is returned by Lock when the lock stayed taken.
var ErrLockTimeout = errors.New("the lock is held by another process")

// FileLock is an exclusive advisory lock on a lock file (flock(2)). The
// lock file is separate from the file it guards, because a lock on a file
// that is replaced by rename is lost with the old inode (docs/DESIGN.md
// §7.6).
type FileLock struct{ f *os.File }

// lockPoll is how often Lock tries again.
const lockPoll = 50 * time.Millisecond

// Lock takes the lock on path, creating the file with mode 0600, and waits
// at most wait for it (docs/DESIGN.md §7.6). It returns ErrLockTimeout when
// the wait ran out, and ctx.Err() when ctx ended first.
func Lock(ctx context.Context, path string, wait time.Duration) (*FileLock, error) {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(lockPoll)
	defer tick.Stop()
	for {
		l, ok, err := TryLock(path)
		if err != nil {
			return nil, err
		}
		if ok {
			return l, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, ErrLockTimeout
		case <-tick.C:
		}
	}
}

// TryLock takes the lock on path if it is free; ok is false when another
// process holds it. A lock file that was removed or replaced while it was
// being locked (a logout) is not a lock on path: TryLock opens path again.
func TryLock(path string) (l *FileLock, ok bool, err error) {
	for {
		f, err := openLockFile(path)
		if err != nil {
			return nil, false, err
		}
		got, err := tryFlock(f)
		if err != nil || !got {
			f.Close()
			return nil, false, err
		}
		if same, err := isPath(f, path); err != nil || !same {
			f.Close()
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, false, err
			}
			continue
		}
		return &FileLock{f: f}, true, nil
	}
}

// isPath reports whether f is still the file at path.
func isPath(f *os.File, path string) (bool, error) {
	a, err := f.Stat()
	if err != nil {
		return false, err
	}
	b, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return os.SameFile(a, b), nil
}

// Holds reports whether the lock is still a lock on path: false once the
// lock file was removed or replaced, as by a logout, after which another
// process may take a lock on the new file.
func (l *FileLock) Holds(path string) bool {
	if l == nil || l.f == nil {
		return false
	}
	same, err := isPath(l.f, path)
	return err == nil && same
}

// Unlock releases the lock. It may be called more than once.
func (l *FileLock) Unlock() {
	if l == nil || l.f == nil {
		return
	}
	// Closing the descriptor releases the flock.
	l.f.Close()
	l.f = nil
}

func openLockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("%w: %s is a symlink", ErrUnsafe, path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		err = checkPrivate(path, fi, false)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func tryFlock(f *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		}
		return false, err
	}
}
