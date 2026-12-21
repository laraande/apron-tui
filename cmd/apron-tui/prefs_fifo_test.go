package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/ui"
)

// e with a config.toml made a named pipe after the UI is up: the editor is
// not started, and e says why, where it opened the pipe in the editor,
// which blocked to read it and left the suspended UI frozen. The error is
// the refusal the reads give, naming the pipe. The same for a symlink to a
// pipe or a device (followed: the rule is for the target) and for a
// directory, each left in place.
func TestUIPrefsEditNamedPipe(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		make       func(t *testing.T, path string)
	}{
		{"pipe", "a named pipe", func(t *testing.T, path string) { mkfifoLeft(t, path) }},
		{"link to a pipe", "a named pipe", func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "fifo")
			mkfifoLeft(t, target)
			symlink(t, target, path)
		}},
		{"link to a device", "a device", func(t *testing.T, path string) { symlink(t, os.DevNull, path) }},
		{"directory", "a directory", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, path := prefsNoConfig(t)
			tc.make(t, path)
			before, _ := os.Lstat(path)
			c, created, err := p.Edit()
			want := path + " is not a regular file (" + tc.kind + ")"
			if c != nil || created || err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Edit: cmd %v, created %v, err %v; want no command and %q", c, created, err, want)
			}
			if fi, err := os.Lstat(path); err != nil || fi.Mode() != before.Mode() {
				t.Errorf("config.toml after e: %v, %v; want it left as %v", fi, err, before.Mode())
			}
		})
	}
}

// e still opens a config.toml the check lets through: a symlink to a
// regular file, and a regular file the user cannot read, whose open error
// is the editor's to show (only a file that is not regular is refused).
func TestUIPrefsEditOpensWhatIsNotRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, path string)
	}{
		{"link to a file", func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(target, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			symlink(t, target, path)
		}},
		{"unreadable file", func(t *testing.T, path string) {
			if os.Getuid() == 0 {
				t.Skip("root reads a mode 0200 file")
			}
			if err := os.WriteFile(path, nil, 0o200); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, path := prefsNoConfig(t)
			tc.make(t, path)
			c, created, err := p.Edit()
			if c == nil || created || err != nil {
				t.Errorf("Edit: cmd %v, created %v, err %v; want the editor, not created", c, created, err)
			}
		})
	}
}

// prefsNoConfig runs the UI once with no config.toml, so it starts, and
// returns its Preferences and the config.toml path.
func prefsNoConfig(t *testing.T) (*ui.Prefs, string) {
	t.Helper()
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"EDITOR": "true"}, &r, nil)
	dir := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	env.configDir = func() (string, error) { return dir, nil }
	return prefsOf(t, env, &r), filepath.Join(dir, config.ConfigFile)
}

// mkfifoLeft makes a named pipe at path; cleanup lets go an open that
// still waits on it.
func mkfifoLeft(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
