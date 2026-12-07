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
	fs.Usage = func() { io.WriteString(fs.Output(), configUsage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	pos := fs.Args()
	switch {
	case len(pos) == 0:
		fs.Usage()
		return 2
	case pos[0] != "init":
		e.Printf("config: unknown subcommand %s", sanitize.Line(pos[0]))
		fs.Usage()
		return 2
	case len(pos) > 1:
		e.Printf("config init: unexpected argument %s", sanitize.Line(pos[1]))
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
