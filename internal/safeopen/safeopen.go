// Package safeopen opens and reads the files the commands read (config and
// state files) without waiting on a named pipe and without reading more
// than a limit (docs/DESIGN.md §9.6). internal/sendfile opens the file that
// /upload sends with Open too (§8.7). A leaf: it imports nothing of this
// module. internal/ui reads the draft's file back from the user's editor with
// Open (§8.3). The callers keep their own rules for owner and mode, and wrap
// its errors with their own prefix.
package safeopen

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// ErrSymlink: Open, not following, met a symlink.
var ErrSymlink = errors.New("is a symlink")

// ErrTooLarge: a file holds more than the limit given to ReadCapped.
var ErrTooLarge = errors.New("file is too large")

// NotRegularError is the refusal of a file that is not a regular file.
type NotRegularError struct {
	Path string
	Mode fs.FileMode
}

// Kind says what the file is: "a named pipe", "a device", "a socket", "a
// directory", or "" for anything else.
func (e *NotRegularError) Kind() string {
	m := e.Mode
	switch {
	case m&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case m&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "a device"
	case m&fs.ModeSocket != 0:
		return "a socket"
	case m.IsDir():
		return "a directory"
	}
	return ""
}

func (e *NotRegularError) Error() string {
	if k := e.Kind(); k != "" {
		return fmt.Sprintf("%s is not a regular file (%s)", e.Path, k)
	}
	return e.Path + " is not a regular file"
}

// TooLargeError is the refusal of a file over its limit; it matches
// ErrTooLarge.
type TooLargeError struct {
	Path  string
	Limit int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("%s is larger than %s", e.Path, size(e.Limit))
}

func (e *TooLargeError) Is(target error) bool { return target == ErrTooLarge }

// size is n in MiB or KiB when it is a whole number of them, else bytes.
func size(n int64) string {
	switch {
	case n > 0 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n > 0 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// check refuses what is not regular.
func check(path string, fi fs.FileInfo) error {
	if !fi.Mode().IsRegular() {
		return &NotRegularError{path, fi.Mode()}
	}
	return nil
}

// readFlags are how Open opens: without waiting, and without taking a
// terminal as the controlling one.
const readFlags = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOCTTY

// Open opens path for reading and returns its descriptor and info. With
// follow it follows a symlink (a Stat first); without, it refuses one
// (an Lstat first, and O_NOFOLLOW) with ErrSymlink. A file that is not
// regular is refused unopened: opening a device can have side effects,
// and opening a named pipe waits for a writer. One swapped in after the
// Stat is opened with O_NONBLOCK, which keeps a named pipe's open from
// waiting, and refused by the check on the descriptor before anything is
// read. For a regular file the flag is cleared before it is read. A
// terminal never becomes the controlling one (O_NOCTTY). A
// missing file is an error that matches fs.ErrNotExist.
func Open(path string, follow bool) (*os.File, fs.FileInfo, error) {
	var fi fs.FileInfo
	var err error
	flags := readFlags
	if follow {
		fi, err = os.Stat(path)
	} else {
		fi, err = os.Lstat(path)
		flags |= syscall.O_NOFOLLOW
	}
	if err != nil {
		return nil, nil, err
	}
	if !follow && fi.Mode()&fs.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("%s %w", path, ErrSymlink)
	}
	if err := check(path, fi); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, nil, symlinkErr(path, err)
	}
	return finish(f, path)
}

// OpenAppend opens path for appending, creating it with mode perm, without
// following a symlink (ErrSymlink). As Open it refuses a file that is not
// regular without waiting on it, and checks the descriptor.
func OpenAppend(path string, perm fs.FileMode) (*os.File, fs.FileInfo, error) {
	fi, err := os.Lstat(path)
	switch {
	case err == nil:
		if fi.Mode()&fs.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("%s %w", path, ErrSymlink)
		}
		if err := check(path, fi); err != nil {
			return nil, nil, err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, perm)
	if err != nil {
		return nil, nil, symlinkErr(path, err)
	}
	return finish(f, path)
}

func symlinkErr(path string, err error) error {
	if errors.Is(err, syscall.ELOOP) {
		return fmt.Errorf("%s %w", path, ErrSymlink)
	}
	return err
}

// finish checks the descriptor and clears O_NONBLOCK.
func finish(f *os.File, path string) (*os.File, fs.FileInfo, error) {
	fi, err := f.Stat()
	if err == nil {
		err = check(path, fi)
	}
	if err == nil {
		err = clearNonblock(f)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// clearNonblock puts f's descriptor back in blocking mode: O_NONBLOCK
// from the open may stay set on it.
func clearNonblock(f *os.File) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var serr error
	if err := rc.Control(func(fd uintptr) { serr = syscall.SetNonblock(int(fd), false) }); err != nil {
		return err
	}
	return serr
}

// ReadCapped reads r whole, or fails with a *TooLargeError for path when
// it holds more than limit bytes: a cut file would parse short.
func ReadCapped(r io.Reader, path string, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, &TooLargeError{path, limit}
	}
	return b, nil
}
