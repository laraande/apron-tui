package config

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/safeopen"
)

// A config file that is not regular is refused by what it is, after the
// words "is not a regular file" (#513's tests match those alone): a named
// pipe, a symlink to a device and to a socket (followed: the rule is for
// the target), and a directory. Each with config's prefix.
func TestNotRegularNamesKind(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		make       func(t *testing.T, path string)
	}{
		{"pipe", "a named pipe", mkfifo},
		{"device", "a device", func(t *testing.T, path string) {
			if err := os.Symlink(os.DevNull, path); err != nil {
				t.Fatal(err)
			}
		}},
		{"socket", "a socket", func(t *testing.T, path string) {
			// A short directory: a socket's path has a small limit.
			d, err := os.MkdirTemp("", "c")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(d) })
			l, err := net.Listen("unix", filepath.Join(d, "s"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Close() })
			if err := os.Symlink(filepath.Join(d, "s"), path); err != nil {
				t.Fatal(err)
			}
		}},
		{"directory", "a directory", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := cfgDir(t)
			path := filepath.Join(d, ConfigFile)
			tc.make(t, path)
			var err error
			within(t, path, func() { _, err = Load(d) })
			want := "unsafe config: " + path + " is not a regular file (" + tc.kind + ")"
			if !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), want) {
				t.Errorf("err %v, want ErrUnsafe with %q", err, want)
			}
		})
	}
}

// Any other kind of file gets the plain words, with config's prefix.
func TestNotRegularPlainWords(t *testing.T) {
	err := wrapOpen(&safeopen.NotRegularError{Path: "/c/config.toml", Mode: os.ModeIrregular})
	want := "unsafe config: /c/config.toml is not a regular file"
	if !errors.Is(err, ErrUnsafe) || err.Error() != want {
		t.Errorf("err %v, want %q", err, want)
	}
}
