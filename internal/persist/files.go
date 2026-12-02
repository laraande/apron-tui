// Package persist keeps apron-tui's state on disk (docs/DESIGN.md §6.2,
// §9.6). This file and private.go hold the rules that every file in the
// state directory follows: private modes, atomic writes, lock files.
// Checkpoints and read cursors arrive with M2.1.
package persist

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// ErrUnsafe wraps every refusal of a path: wrong owner, mode, type, or a
// symlink (S-L5). The error names the path, which is the user's own.
var ErrUnsafe = errors.New("unsafe path")

// EnsureDir creates dir (and its parents) with mode 0700 when it is missing,
// then checks it: a directory, not a symlink, owned by the current user,
// mode 0700 (docs/DESIGN.md §9.6).
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	return checkPrivate(dir, fi, true)
}

// OpenAppend opens path for appending, creating it with mode 0600, without
// following a symlink, and checks the file it opened: a regular file owned
// by the current user, mode 0600 (docs/DESIGN.md §9.6). Its directory must
// have passed EnsureDir.
func OpenAppend(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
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

// checkPrivate applies the rule of docs/DESIGN.md §9.6 to one entry.
func checkPrivate(path string, fi fs.FileInfo, dir bool) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: %s is a symlink", ErrUnsafe, path)
	case dir && !fi.IsDir():
		return fmt.Errorf("%w: %s is not a directory", ErrUnsafe, path)
	case !dir && !fi.Mode().IsRegular():
		return fmt.Errorf("%w: %s is not a regular file", ErrUnsafe, path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%w: %s is owned by another user", ErrUnsafe, path)
	}
	want := fs.FileMode(0o600)
	if dir {
		want = 0o700
	}
	if fi.Mode().Perm() != want {
		return fmt.Errorf("%w: %s has mode %04o; it must be %04o", ErrUnsafe, path, fi.Mode().Perm(), want)
	}
	return nil
}
