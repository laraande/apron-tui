package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// conf is the project file, handcheck.conf beside the scenarios: how to
// build and run this project's client and server. Each line is a key and
// its words, as in a scenario. Words may hold placeholders that the run
// fills in: {bin}, {config}, {state}, {address}, {listen}, {name}.
type conf struct {
	path string
	root string // relative paths in it start here: its folder, or the checkout's for a pull request's copy
	vals map[string][]string
}

// confKeys are the keys a project file must set, with what each is.
var confKeys = map[string]string{
	"client-build":  "the client's main package, relative to the client checkout",
	"client-env":    "NAME=VALUE words for the client's environment; each value must use {config} or {state}",
	"client-run":    "the command that starts the client in a pane",
	"login-token":   "the command that stores the client's account from a token on stdin",
	"login-guest":   "the command that stores a new guest account named {name}",
	"quit-keys":     "the keys that quit the client",
	"server-repo":   "the server's git repository, relative to the project file",
	"server-commit": "the server commit to build",
	"server-build":  "the server's main package, relative to its repository",
	"server-args":   "the server's arguments; {listen} is its host:port, {state} the run's own state folder, for files it keeps",
	"server-path":   "the WebSocket path the server serves, such as /ws",
	"code-match":    "two words: text on the log line that carries an email sign-in code, and the field naming its code (to= names its address)",
	"servers-file":  "the client's server list, under {config}, which `servers-entry` appends to",
}

func readConf(path string) (*conf, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &conf{path: path, root: filepath.Dir(path), vals: map[string][]string{}}
	for i, line := range strings.Split(string(data), "\n") {
		w, err := tokenize(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		if len(w) == 0 {
			continue
		}
		if _, ok := confKeys[w[0]]; !ok {
			return nil, fmt.Errorf("%s:%d: unknown key %q", path, i+1, w[0])
		}
		c.vals[w[0]] = w[1:]
	}
	for k, what := range confKeys {
		if len(c.vals[k]) == 0 {
			return nil, fmt.Errorf("%s: %s is missing (%s)", path, k, what)
		}
	}
	if m := c.vals["code-match"]; len(m) != 2 {
		return nil, fmt.Errorf("%s: code-match takes two words", path)
	}
	if f := c.vals["servers-file"]; len(f) != 1 || !strings.HasPrefix(f[0], "{config}/") {
		return nil, fmt.Errorf("%s: servers-file %q takes one path, starting {config}/, so a scenario never writes your own", path, strings.Join(f, " "))
	}
	cfg, st := false, false
	for _, kv := range c.vals["client-env"] {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" || !(strings.Contains(v, "{config}") || strings.Contains(v, "{state}")) {
			return nil, fmt.Errorf("%s: client-env %q: each must be NAME=VALUE with {config} or {state} in it, so the client never reads your own files", path, kv)
		}
		cfg = cfg || strings.Contains(v, "{config}")
		st = st || strings.Contains(v, "{state}")
	}
	if !cfg || !st {
		return nil, fmt.Errorf("%s: client-env must place both the client's config ({config}) and its state ({state}); a missing one would be the user's own", path)
	}
	return c, nil
}

// findConf looks for handcheck.conf in the scenario's directory and the
// ones above it.
func findConf(script string) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(script))
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, "handcheck.conf")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", fmt.Errorf("no handcheck.conf beside %s or above it", script)
		}
		dir = up
	}
}

// expand fills placeholders in each word.
func expand(words []string, ph map[string]string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		for k, v := range ph {
			w = strings.ReplaceAll(w, "{"+k+"}", v)
		}
		out[i] = w
	}
	return out
}
