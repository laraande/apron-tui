package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// runLabelRE is a window label that can name a run directory: one plain
// path element (-window takes any text).
var runLabelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// handcheckBase is the runner's directory in the user cache
// (~/Library/Caches/handcheck on macOS): run directories, build caches
// and reports. Tests replace it, so none touches the user's.
var handcheckBase = func() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "handcheck"), nil
}

// windowRunDir is the run directory of the window labeled window:
// runs/<label> under base. Each label has its own, so parallel sessions,
// each in its own window, never remove each other's client or state (hit
// on 2026-12-19: a run's client was gone before its first pane started).
// It is runs/, not run/: a runner from before this change empties all of
// run/ at its start, and must not reach these.
func windowRunDir(base, window string) (string, error) {
	if err := checkRunLabel(window); err != nil {
		return "", err
	}
	return filepath.Join(base, "runs", window), nil
}

// checkRunLabel refuses a window label that can't name a run directory.
// runCmd and closeCmd call it right after their flags, before anything
// runs or closes.
func checkRunLabel(window string) error {
	if !runLabelRE.MatchString(window) {
		return fmt.Errorf("window %q: not a label a run directory can take (letters, digits, '.', '_' and '-', not first)", window)
	}
	return nil
}

// freshRunDir empties the window's run directory, left by its last run,
// and makes its empty config and state folders; other windows' run
// directories are left alone. It returns the directory.
func freshRunDir(base, window string) (string, error) {
	dir, err := windowRunDir(base, window)
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	for _, d := range []string{"config", "state"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// removeRunDir removes the window's run directory, once its window is
// closed and nothing uses its files. A label no run directory can take
// has none: nothing to remove.
func removeRunDir(base, window string) error {
	dir, err := windowRunDir(base, window)
	if err != nil {
		return nil
	}
	return os.RemoveAll(dir)
}

// closeRun closes the window's blocks (closeWindow) and then removes its
// run directory. It returns how many blocks it closed.
func closeRun(d *rexDriver, self string) (int, error) {
	n, err := d.closeWindow(self)
	if err != nil {
		return n, err
	}
	base, err := handcheckBase()
	if err != nil {
		return n, err
	}
	return n, removeRunDir(base, d.window)
}
