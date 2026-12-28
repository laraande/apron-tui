package main

import (
	"errors"
	"flag"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sanitize"
)

const serversUsage = `usage: apron-tui servers

Prints each server in servers.toml, in the order of the file: its address
(without its query), the account stored for it (the scheme and the user_id,
never the token), and the directories of its state ("files") and logs, when
they are there. It reads files only: it connects to nothing and changes
nothing. A stored token may no longer work, which only connecting tells.
`

// serversEnv is what runServers needs from outside, so tests can replace
// it.
type serversEnv struct {
	configDir func() (string, error)
	stateDir  func() (string, error)
	home      func() (string, error)
}

var defaultServersEnv = serversEnv{configDir: config.Dir, stateDir: config.StateDir, home: os.UserHomeDir}

func runServers(args []string, o, e *out.Printer) int {
	return serversWith(defaultServersEnv, args, o, e)
}

// serversWith implements apron-tui servers (docs/briefs/fix-servers-command.md):
// servers.toml and what is stored for each entry, from the files alone. It
// reads no config.toml, takes no lock and creates nothing.
func serversWith(env serversEnv, args []string, o, e *out.Printer) int {
	fs := flag.NewFlagSet("servers", flag.ContinueOnError)
	fs.SetOutput(e.Writer())
	fs.Usage = func() { _, _ = io.WriteString(fs.Output(), serversUsage) } // usage text: nothing to do if it fails
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) > 0 {
		e.Printf("servers: unexpected argument %s", sanitize.Line(argShown(pos[0])))
		return 2
	}
	cfgDir, err := env.configDir()
	if err != nil {
		e.Printf("servers: %s", sanitize.Line(err.Error()))
		return 1
	}
	stateDir, err := env.stateDir()
	if err != nil {
		e.Printf("servers: %s", sanitize.Line(err.Error()))
		return 1
	}
	list, err := config.LoadServers(cfgDir)
	if err != nil {
		e.Printf("servers: %s", sanitize.Line(listError(err)))
		return 1
	}
	if len(list) == 0 {
		// A link to a missing target reads as no file, but login could not
		// write through it (config.WriteServers, config.MakeDir).
		// So does one at any directory above.
		for path := filepath.Join(cfgDir, config.ServersFile); ; path = filepath.Dir(path) {
			if target, ok := danglingLink(path); ok {
				e.Printf("servers: %s is a link to %s, which is missing", sanitize.Line(path), sanitize.Line(target))
				return 1
			}
			if path == filepath.Dir(path) {
				break
			}
		}
		e.Printf("no servers yet: apron-tui login <address> adds one")
		return 0
	}
	store := auth.NewStore(stateDir)
	seen := map[string]bool{}
	code, blocks := 0, 0
	// apart puts a blank line between two blocks.
	apart := func() {
		if blocks > 0 {
			o.Printf("")
		}
		blocks++
	}
	for _, s := range list {
		address, err := addr.Normalize(s.Address)
		if err != nil {
			_, problem := badEntry(s.Address, err)
			apart()
			o.Printf("%s", sanitize.Line(problem))
			code = 1
			continue
		}
		if seen[address] {
			continue
		}
		seen[address] = true
		apart()
		o.Printf("%s", addrLabel(address))
		account, ok := accountRow(store, stateDir, address)
		if !ok {
			code = 1
		}
		o.Printf("  account  %s", sanitize.Line(account))
		if dir := persist.ServerDir(stateDir, address); there(dir) {
			o.Printf("  files    %s", sanitize.Line(tilde(env.home, dir)))
		}
		if dir := persist.LogDir(stateDir, address); there(dir) {
			o.Printf("  logs     %s", sanitize.Line(tilde(env.home, dir)))
		}
	}
	if err := o.Err(); err != nil {
		// A line was not written (a full disk): the list is cut short.
		e.Printf("servers: output failed: %s", sanitize.Line(err.Error()))
		return 1
	}
	return code
}

// argShown is an argument as an error may show it. One with a ?, an @ or a #
// may be an address with a query, a user name or a password, or a pasted
// sign-in or invite link, whose token follows the #. It shows without them:
// as an entry of servers.toml does (addrLabel, entryShown), but cut at the #,
// which entryShown keeps, and without the wss:// they add when it has no
// scheme. Any other is as typed.
func argShown(arg string) string {
	if !strings.ContainsAny(arg, "?@#") {
		return arg
	}
	shown := entryShown(arg)
	// entryShown hides an address refused for its query alone, as every
	// valid one here is. With no @ it holds no user name or password.
	if address, err := addr.Normalize(arg); err == nil && !strings.Contains(arg, "@") {
		shown = addr.Label(address)
	}
	// Cut only now: entryShown needs the whole argument to see that a # is
	// part of a password (wss://bob:12#3@h/), which it hides.
	shown, _, _ = strings.Cut(shown, "#")
	if shown == "" || strings.HasSuffix(shown, "://") { // nothing before the # or ?
		return hiddenAddress
	}
	if !addr.HasScheme(arg) {
		shown = strings.TrimPrefix(shown, "wss://")
	}
	return shown
}

// listError is why servers.toml does not load, as this command says it. A
// parser's words may quote the file, an address with its query among them,
// so they are left out. The line gives the path, and what else is known: the
// line number of a syntax mistake, or that a key is unknown or a value has
// the wrong type (config.ContentError has no line number for those two).
func listError(err error) string {
	var ce *config.ContentError
	if !errors.As(err, &ce) {
		return err.Error()
	}
	msg := ce.Path + " is not a valid server list"
	const want = "; each server is a [[server]] table with an address"
	switch {
	case ce.UnknownKey:
		msg += ": it holds an unknown key" + want
	case ce.WrongType:
		msg += ": it holds a value of the wrong type" + want
	}
	if ce.Line > 0 {
		msg += " (line " + strconv.Itoa(ce.Line) + ")"
	}
	return msg
}

// accountRow is the account row's value for the server at address: the
// stored scheme and user_id, never the token. ok is false when the account
// can't be read, and the value says why.
func accountRow(store *auth.Store, stateDir, address string) (value string, ok bool) {
	a, stored, err := readAccount(store, stateDir, address)
	switch {
	case err != nil:
		return "can't be read: " + err.Error(), false
	case !stored:
		return "none stored", true
	}
	value, before := a.Scheme, ", "
	if auth.Replaceable(a) { // a guest without a token
		value, before = "guest, new each connection", ", last "
	}
	if a.UserID != "" {
		// As the server panel shows it: "?" for one with nothing visible.
		value += before + "@" + sanitize.Name("", a.UserID).String()
	}
	return value, true
}

// there reports whether anything is at path: one that can't be looked at
// still counts. Nothing is under a parent that is a file (ENOTDIR).
func there(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, iofs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
}
