package main

import (
	"errors"
	"flag"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/sanitize"
)

const configUsage = `usage: apron-tui config init

init creates config.toml in the config directory ($XDG_CONFIG_HOME/apron-tui,
or ~/.config/apron-tui) with every setting commented out, each with its
default and what it does, so that it sets nothing until you change it. A
config.toml that is there is never changed. In the UI, F2 shows each setting
in effect, and e there creates the same file when there is none.
`

// configEnv is what runConfig needs from outside, so tests can replace it.
type configEnv struct {
	configDir func() (string, error)
	home      func() (string, error)
}

var defaultConfigEnv = configEnv{configDir: config.Dir, home: os.UserHomeDir}

func runConfig(args []string, o, e *out.Printer) int {
	return configWith(defaultConfigEnv, args, o, e)
}

// configWith implements apron-tui config (slice M2.2h6): init writes the
// starter config.toml, and refuses one that is there (the M2.2h6
// mockup's decision 5A), with status 1.
func configWith(env configEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	fs.Usage = func() { _, _ = io.WriteString(fs.Output(), configUsage) } // usage text: nothing to do if it fails
	// Flags may follow the subcommand: config init --help (the code
	// review).
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	switch {
	case len(pos) == 0:
		fs.Usage()
		return 2
	case pos[0] != "init":
		e.Printf("config: unknown subcommand %s", sanitize.Line(argShown(pos[0])))
		fs.Usage()
		return 2
	case len(pos) > 1:
		e.Printf("config init: unexpected argument %s", sanitize.Line(argShown(pos[1])))
		return 2
	}
	dir, err := env.configDir()
	if err != nil {
		e.Printf("config init: %s", sanitize.Line(err.Error()))
		return 1
	}
	shown := tilde(env.home, dir)
	path := filepath.Join(shown, config.ConfigFile)
	if err := config.Create(dir, version); err != nil {
		if errors.Is(err, iofs.ErrExist) {
			if target, ok := danglingLink(filepath.Join(dir, config.ConfigFile)); ok {
				// A dotfiles checkout without the file (the code review).
				e.Printf("config init: %s is a link to %s, which is missing; nothing written. Create the file there, or remove the link.",
					sanitize.Line(path), sanitize.Line(tilde(env.home, target)))
				return 1
			}
			e.Printf("config init: %s is already there; nothing written.", sanitize.Line(path))
			e.Printf("F2 in apron-tui shows each setting, its default and the value in effect.")
			return 1
		}
		e.Printf("config init: %s", sanitize.Line(strings.ReplaceAll(err.Error(), dir, shown)))
		return 1
	}
	o.Printf("Created %s, every setting commented out.", sanitize.Line(path))
	o.Printf(`Remove the "# " before a setting to change it. F2 in apron-tui shows what is in effect.`)
	return 0
}

// danglingLink reports a path that is a symlink whose target is missing,
// and the target as the link names it.
func danglingLink(path string) (string, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	if _, err := os.Stat(path); !errors.Is(err, iofs.ErrNotExist) {
		return "", false
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(target) {
		// As the link resolves it, not from the working directory (the
		// re-check).
		target = filepath.Join(filepath.Dir(path), target)
	}
	return target, true
}
