package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
)

func TestCheckName(t *testing.T) {
	cases := []struct {
		prog, in, want, stderr string
		code                   int
	}{
		{"tail", "Ada", "Ada", "", 0},
		{"login", "", "", "", 0},
		{"login", "A\u202eda", "Ada", "", 0}, // N1: bidi controls are not sent
		{"tail", "A\x1bda", "", "tail: --name must not contain control characters\n", 2},
		{"login", "A\u0085", "", "login: --name must not contain control characters\n", 2},
	}
	for _, c := range cases {
		var b bytes.Buffer
		got, code := checkName(c.prog, c.in, out.New(&b))
		if got != c.want || code != c.code || b.String() != c.stderr {
			t.Errorf("checkName(%q, %q) = %q, %d, stderr %q; want %q, %d, %q", c.prog, c.in, got, code, b.String(), c.want, c.code, c.stderr)
		}
	}
}

// openDebug says where the log is, in the words of the command, wires the
// frames and log lines into the session's config, and marks the start.
func TestOpenDebug(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	const url = "wss://chat.example/ws"
	var b bytes.Buffer
	var ccfg client.Config
	l, err := openDebug(sd, url, "tail", "every frame, message text included,", &ccfg, out.New(&b))
	if err != nil {
		t.Fatal(err)
	}
	path := debugLogPath(t, sd, url)
	if want := "tail: --debug writes every frame, message text included, to " + path + "\n"; b.String() != want {
		t.Errorf("stderr = %q, want %q", b.String(), want)
	}
	if ccfg.Frames == nil || ccfg.Log == nil {
		t.Error("the config's Frames and Log are not set")
	}
	l.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tail started") {
		t.Errorf("the log does not mark the start:\n%s", data)
	}
}

// A debug log that cannot open is an error to print after the command's
// name; nothing is printed and the config is left alone.
func TestOpenDebugFails(t *testing.T) {
	sd := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(sd, nil, 0o600); err != nil { // a file where the directory goes
		t.Fatal(err)
	}
	var b bytes.Buffer
	var ccfg client.Config
	l, err := openDebug(sd, "wss://chat.example/ws", "login", "every frame (redacted)", &ccfg, out.New(&b))
	if err == nil {
		l.Close()
		t.Fatal("no error")
	}
	if !strings.HasPrefix(err.Error(), "cannot open the debug log: ") {
		t.Errorf("err = %q", err)
	}
	if b.Len() != 0 || ccfg.Frames != nil || ccfg.Log != nil {
		t.Errorf("stderr %q, Frames set %v, Log set %v", b.String(), ccfg.Frames != nil, ccfg.Log != nil)
	}
}

// resolveServer: each step's error comes back with its exit status, and
// the state directory is looked up only when asked for.
func TestResolveServer(t *testing.T) {
	one := t.TempDir()
	if err := config.WriteServers(one, []config.Server{{Address: "chat.example"}}); err != nil {
		t.Fatal(err)
	}
	two := t.TempDir()
	if err := config.WriteServers(two, []config.Server{{Address: "a.example"}, {Address: "b.example"}}); err != nil {
		t.Fatal(err)
	}
	unsafe := filepath.Join(t.TempDir(), "cfg")
	mustMkdir(t, unsafe, 0o700)
	mustChmod(t, unsafe, 0o777)
	errDir := errors.New("no config directory")
	errState := errors.New("no state directory")
	sd := t.TempDir()
	dirOf := func(d string) func() (string, error) { return func() (string, error) { return d, nil } }
	cases := []struct {
		name               string
		configDir          func() (string, error)
		stateDir           func() (string, error)
		arg                string
		withState          bool
		code               int
		errIs              error  // the error, unchanged
		errHas             string // or a part of it
		addr, wantStateDir string
	}{
		{name: "no config directory", configDir: func() (string, error) { return "", errDir }, withState: true, code: 1, errIs: errDir},
		{name: "unsafe config directory", configDir: dirOf(unsafe), withState: true, code: 1, errHas: unsafe},
		{name: "no address", configDir: dirOf(t.TempDir()), withState: true, code: 2, errHas: "servers.toml lists none"},
		{name: "several servers", configDir: dirOf(two), withState: true, code: 2, errHas: "name one"},
		{name: "bad address", configDir: dirOf(one), arg: "http://x", withState: true, code: 2, errHas: "wss://"},
		{name: "no state directory", configDir: dirOf(one), stateDir: func() (string, error) { return "", errState }, withState: true, code: 1, errIs: errState},
		{name: "state not asked for", configDir: dirOf(one), stateDir: func() (string, error) { return "", errState }, addr: "wss://chat.example/"},
		{name: "the one server", configDir: dirOf(one), stateDir: dirOf(sd), withState: true, addr: "wss://chat.example/", wantStateDir: sd},
		{name: "the argument first", configDir: dirOf(two), stateDir: dirOf(sd), arg: "c.example", withState: true, addr: "wss://c.example/", wantStateDir: sd},
	}
	for _, c := range cases {
		if c.stateDir == nil {
			c.stateDir = func() (string, error) { t.Errorf("%s: the state directory was looked up", c.name); return "", errState }
		}
		s, code, err := resolveServer(c.configDir, c.stateDir, c.arg, c.withState)
		switch {
		case code != c.code:
			t.Errorf("%s: code %d, want %d (err %v)", c.name, code, c.code, err)
		case c.code == 0 && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.errIs != nil && !errors.Is(err, c.errIs), c.errHas != "" && (err == nil || !strings.Contains(err.Error(), c.errHas)):
			t.Errorf("%s: err %v", c.name, err)
		case c.code != 0:
		case s.addr != c.addr || s.stateDir != c.wantStateDir || (s.store != nil) != c.withState:
			t.Errorf("%s: addr %q, state directory %q, store %v", c.name, s.addr, s.stateDir, s.store != nil)
		}
	}
}
