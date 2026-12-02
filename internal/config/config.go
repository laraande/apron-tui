// Package config reads the user's configuration: config.toml (settings,
// never written by the program) and servers.toml (the server list,
// docs/DESIGN.md §7.1), and knows where the config and state directories
// are.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/BurntSushi/toml"
)

// File names in the config directory.
const (
	ConfigFile  = "config.toml"
	ServersFile = "servers.toml"
)

// ErrUnsafe wraps a refusal of a config file or directory that another user
// could change (V-S-7). The error names the path.
var ErrUnsafe = errors.New("unsafe config")

// Dir is the config directory: $XDG_CONFIG_HOME/apron-tui, or
// ~/.config/apron-tui. The same on macOS: the program runs on servers and
// over SSH, where XDG paths are what people expect.
func Dir() (string, error) {
	return xdg("XDG_CONFIG_HOME", ".config")
}

// StateDir is the state directory (tokens, checkpoints, logs):
// $XDG_STATE_HOME/apron-tui, or ~/.local/state/apron-tui.
func StateDir() (string, error) {
	return xdg("XDG_STATE_HOME", filepath.Join(".local", "state"))
}

func xdg(env, fallback string) (string, error) {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return filepath.Join(d, "apron-tui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, fallback, "apron-tui"), nil
}

// Server is one entry of servers.toml.
type Server struct {
	Address string `toml:"address"`
}

// Config is what the config directory holds.
type Config struct {
	// Servers is the server list, in file order (docs/DESIGN.md §7.1).
	Servers []Server
}

type serversFile struct {
	Server []Server `toml:"server"`
}

// Load reads dir. Missing files and a missing directory are an empty
// configuration. A file or directory that another user owns (other than
// root), or that group or others may write, is refused with its path, so
// that nobody else can choose the servers this program dials (V-S-7). A
// symlink is followed, and the rule applies to its target.
//
// config.toml is checked and parsed; its settings arrive with the code that
// uses them.
func Load(dir string) (Config, error) {
	var c Config
	if err := checkOwned(dir, true); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return c, nil
		}
		return c, err
	}
	var settings map[string]any
	if err := decode(filepath.Join(dir, ConfigFile), &settings, false); err != nil {
		return c, err
	}
	var sf serversFile
	if err := decode(filepath.Join(dir, ServersFile), &sf, true); err != nil {
		return c, err
	}
	c.Servers = sf.Server
	return c, nil
}

// decode checks and parses one TOML file; a missing file leaves v as it is.
// The file is checked through the descriptor it is read from, so it cannot
// be swapped between the check and the read. With strict, a key that v
// does not know is an error, so a typo such as [[servers]] is not read as
// an empty list.
func decode(path string, v any, strict bool) error {
	f, err := os.Open(path) // follows a symlink: the rule is for the target
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if err := checkInfo(path, fi, false); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return err
	}
	md, err := toml.Decode(string(b), v)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if u := md.Undecoded(); strict && len(u) > 0 {
		return fmt.Errorf("%s: unknown key %s", path, u[0].String())
	}
	return nil
}

// checkOwned applies the rule of docs/DESIGN.md §9.6 "The config directory".
func checkOwned(path string, dir bool) error {
	fi, err := os.Stat(path) // follows a symlink: the rule is for the target
	if err != nil {
		return err
	}
	return checkInfo(path, fi, dir)
}

func checkInfo(path string, fi fs.FileInfo, dir bool) error {
	if dir != fi.IsDir() || (!dir && !fi.Mode().IsRegular()) {
		return fmt.Errorf("%w: %s is not a %s", ErrUnsafe, path, map[bool]string{true: "directory", false: "regular file"}[dir])
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() && st.Uid != 0 {
		return fmt.Errorf("%w: %s is owned by another user", ErrUnsafe, path)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: %s can be written by other users (mode %04o); run: chmod go-w %s", ErrUnsafe, path, fi.Mode().Perm(), path)
	}
	return nil
}
