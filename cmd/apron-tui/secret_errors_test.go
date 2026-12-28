package main

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
)

// These tests are of BACKLOG "Commands print an address with its query in
// some errors" (docs/briefs/fix-address-query-errors.md): an error never
// shows the query, the user name or password, or what follows the # of an
// address or a link that the user typed or listed. Each secret holds SECRET.

// brokenLists are servers.toml files whose parser error quotes them, and
// what the error says instead, after the file's path.
var brokenLists = []struct{ name, toml, want string }{
	{"address as a key", `"wss://h.example/?key=QUERYSECRET" = 1` + "\n",
		" is not a valid server list: it holds an unknown key; each server is a [[server]] table with an address"},
	{"address twice as a key", `"?key=QUERYSECRET" = 1` + "\n" + `"?key=QUERYSECRET" = 2` + "\n",
		" is not a valid server list (line 2)"},
}

// Every command that reads servers.toml says what is wrong with it without
// quoting it.
func TestBrokenServerListNotQuoted(t *testing.T) {
	for _, tc := range brokenLists {
		for _, args := range [][]string{
			{"login", "--guest", "wss://chat.example/ws"},
			{"logout", "wss://chat.example/ws"},
			{"tail", "--guest", "wss://chat.example/ws"},
			{"check"},
		} {
			t.Run(tc.name+"/"+args[0], func(t *testing.T) {
				cfg, _ := serversHome(t, tc.toml)
				var o, e bytes.Buffer
				code := run(t.Context(), args, &o, &e)
				want := args[0] + ": " + filepath.Join(cfg, config.ServersFile) + tc.want + "\n"
				if code != 1 || o.String() != "" || e.String() != want {
					t.Errorf("code %d, stdout %q, stderr %q; want 1, none, %q", code, o.String(), e.String(), want)
				}
			})
		}
		t.Run(tc.name+"/ui", func(t *testing.T) {
			var r uiRun
			env := uiTestEnv(t, tc.toml, "", "", nil, &r, nil)
			dir, err := env.configDir()
			if err != nil {
				t.Fatal(err)
			}
			code, stderr := uiTest(t, env)
			want := "apron-tui: " + filepath.Join(dir, config.ServersFile) + tc.want + "\n"
			if code != 1 || r.called || stderr != want {
				t.Errorf("code %d, UI run %v, stderr %q; want 1, not run, %q", code, r.called, stderr, want)
			}
		})
	}
}

// The Preferences' notice that a restart would fail does not quote
// servers.toml either: the file broke while the UI ran.
func TestPrefsRecheckDoesNotQuoteServerList(t *testing.T) {
	for _, tc := range brokenLists {
		t.Run(tc.name, func(t *testing.T) {
			var r uiRun
			env := uiTestEnv(t, "", "", "", nil, &r, nil)
			if code, stderr := uiTest(t, env); code != 0 || r.opts.Prefs == nil {
				t.Fatalf("code %d, stderr %q, prefs %v", code, stderr, r.opts.Prefs)
			}
			dir, err := env.configDir()
			if err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(dir, config.ServersFile), []byte(tc.toml), 0o600)
			ch := r.opts.Prefs.Recheck()
			if !strings.HasSuffix(ch.Err, config.ServersFile+tc.want) || strings.Contains(ch.Err, "SECRET") {
				t.Errorf("notice %q, want the path, then %q", ch.Err, tc.want)
			}
		})
	}
}

// secretArgs are arguments that hold a secret, and how an error names them.
var secretArgs = []struct{ name, arg, want string }{
	{"query", "wss://h.example/?key=QUERYSECRET", "wss://h.example/"},
	{"refused, with a query", "https://chat.example/ws?key=QUERYSECRET", "https://chat.example/ws"},
	{"user name and password", "wss://bobSECRET:PASSSECRET@h.example/ws", "wss://…@h.example/ws"},
	{"sign-in link", "https://chat.example/login#token=SECRET", "https://chat.example/login"},
	{"invite link, no scheme", "link.apron.chat/#server=wss://chat.example/ws&token=SECRET", "link.apron.chat/"},
	{"password with a ? and a /", "https://annSECRET:12?PASS/SECRET@h.example", "(address hidden)"},
	{"password with a #, a ? and a /", "https://annSECRET:12#PASS?x/SECRET@h.example", "(address hidden)"},
}

// An argument too many, or one that is no command, is named without its
// secrets by every command (servers: TestServersArgumentHidesSecrets).
func TestArgumentErrorsHideSecrets(t *testing.T) {
	const addr = "wss://chat.example/ws"
	for _, tc := range secretArgs {
		for _, c := range []struct {
			args   []string
			prefix string
		}{
			{[]string{"login", addr, tc.arg}, "login: unexpected argument "},
			{[]string{"logout", addr, tc.arg}, "logout: unexpected argument "},
			{[]string{"tail", "--guest", addr, tc.arg}, "tail: unexpected argument "},
			{[]string{"keys", tc.arg}, "keys: unexpected argument "},
			{[]string{"config", "init", tc.arg}, "config init: unexpected argument "},
			{[]string{"config", tc.arg}, "config: unknown subcommand "},
			{[]string{tc.arg}, "apron-tui: unknown command "},
		} {
			t.Run(tc.name+"/"+strings.TrimSpace(c.prefix), func(t *testing.T) {
				serversHome(t, "")
				var o, e bytes.Buffer
				code := run(t.Context(), c.args, &o, &e)
				first, _, _ := strings.Cut(e.String(), "\n")
				if want := c.prefix + tc.want; code != 2 || first != want {
					t.Errorf("code %d, first line %q; want 2, %q", code, first, want)
				}
				if strings.Contains(o.String()+e.String(), "SECRET") {
					t.Errorf("a secret was printed: stdout %q, stderr %q", o.String(), e.String())
				}
			})
		}
	}
}

// check names an address it refuses without its secrets, as F5 of the brief
// says. The first of secretArgs is a valid address, which check takes.
func TestCheckRefusedArgumentHidesSecrets(t *testing.T) {
	for _, tc := range secretArgs[1:] {
		t.Run(tc.name, func(t *testing.T) {
			serversHome(t, "")
			var o, e bytes.Buffer
			code := run(t.Context(), []string{"check", tc.arg}, &o, &e)
			if want := "check: " + tc.want + ": "; code != 2 || !strings.HasPrefix(e.String(), want) || strings.Contains(e.String(), "SECRET") {
				t.Errorf("code %d, stderr %q; want 2, %q and why", code, e.String(), want)
			}
		})
	}
}

// A link listed by mistake shows with … for what follows its #, in check,
// servers and the UI.
func TestListedLinkHidesToken(t *testing.T) {
	list := listOf("https://chat.example/login#token=SECRET")
	const want = "servers.toml: https://chat.example/login#…: an address starts with wss:// (or ws:// for a local server)"
	for _, cmd := range []string{"check", "servers"} {
		t.Run(cmd, func(t *testing.T) {
			serversHome(t, list)
			var o, e bytes.Buffer
			code := run(t.Context(), []string{cmd}, &o, &e)
			if got := o.String() + e.String(); code != 1 || !strings.Contains(got, want+"\n") || strings.Contains(got, "SECRET") {
				t.Errorf("code %d, output %q; want 1 and %q", code, got, want)
			}
		})
	}
	t.Run("ui", func(t *testing.T) {
		var r uiRun
		code, stderr := uiTest(t, uiTestEnv(t, list, "", "", nil, &r, nil))
		if code != 0 || stderr != "" || len(r.servers) != 1 {
			t.Fatalf("code %d, stderr %q, servers %+v", code, stderr, r.servers)
		}
		if s := r.servers[0]; s.Address != "https://chat.example/login#…" || s.Problem != want {
			t.Errorf("address %q, problem %q; want %q", s.Address, s.Problem, want)
		}
	})
}

// An argument with no ?, @ or # is named as typed, by every command.
func TestArgumentErrorsNamePlainWords(t *testing.T) {
	const addr = "wss://chat.example/ws"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"login", addr, "extra"}, "login: unexpected argument extra"},
		{[]string{"logout", addr, "extra"}, "logout: unexpected argument extra"},
		{[]string{"tail", "--guest", addr, "extra"}, "tail: unexpected argument extra"},
		{[]string{"keys", "extra"}, "keys: unexpected argument extra"},
		{[]string{"config", "init", "extra"}, "config init: unexpected argument extra"},
		{[]string{"config", "extra"}, "config: unknown subcommand extra"},
		{[]string{"extra"}, "apron-tui: unknown command extra"},
	} {
		t.Run(c.want, func(t *testing.T) {
			serversHome(t, "")
			var o, e bytes.Buffer
			code := run(t.Context(), c.args, &o, &e)
			if first, _, _ := strings.Cut(e.String(), "\n"); code != 2 || first != c.want {
				t.Errorf("code %d, first line %q; want 2, %q", code, first, c.want)
			}
		})
	}
}

// An empty argument, as from "$HOST" with HOST unset, or one of only blanks
// is named "", by every command.
func TestArgumentErrorsNameEmptyArgument(t *testing.T) {
	const addr = "wss://chat.example/ws"
	for _, arg := range []string{"", " \t "} {
		for _, c := range []struct {
			args []string
			want string
		}{
			{[]string{"login", addr, arg}, `login: unexpected argument ""`},
			{[]string{"logout", addr, arg}, `logout: unexpected argument ""`},
			{[]string{"tail", "--guest", addr, arg}, `tail: unexpected argument ""`},
			{[]string{"servers", arg}, `servers: unexpected argument ""`},
			{[]string{"keys", arg}, `keys: unexpected argument ""`},
			{[]string{"config", "init", arg}, `config init: unexpected argument ""`},
			{[]string{"config", arg}, `config: unknown subcommand ""`},
			{[]string{"check", arg}, `check: "": the address has no valid host name`},
			{[]string{arg}, `apron-tui: unknown command ""`},
		} {
			t.Run(strconv.Quote(arg)+"/"+c.want, func(t *testing.T) {
				serversHome(t, "")
				var o, e bytes.Buffer
				code := run(t.Context(), c.args, &o, &e)
				if first, _, _ := strings.Cut(e.String(), "\n"); code != 2 || first != c.want {
					t.Errorf("code %d, first line %q; want 2, %q", code, first, c.want)
				}
			})
		}
	}
}

// check names a refused address that holds no ?, @ or # as typed, then why.
func TestCheckRefusedArgumentAsTyped(t *testing.T) {
	serversHome(t, "")
	var o, e bytes.Buffer
	code := run(t.Context(), []string{"check", "https://chat.example/ws"}, &o, &e)
	want := "check: https://chat.example/ws: an address starts with wss:// (or ws:// for a local server)\n"
	if code != 2 || e.String() != want {
		t.Errorf("code %d, stderr %q; want 2, %q", code, e.String(), want)
	}
}

// Two links that differ only after the # show alike: one row in the UI, a
// line each in servers and check.
func TestN79_ListedLinksDifferingAfterHash(t *testing.T) {
	list := listOf("https://chat.example/login#token=SECRET1", "https://chat.example/login#token=SECRET2")
	const want = "servers.toml: https://chat.example/login#…: an address starts with wss:// (or ws:// for a local server)\n"
	for _, cmd := range []string{"servers", "check"} {
		t.Run(cmd, func(t *testing.T) {
			serversHome(t, list)
			var o, e bytes.Buffer
			run(t.Context(), []string{cmd}, &o, &e)
			if got := o.String() + e.String(); strings.Count(got, want) != 2 || strings.Contains(got, "SECRET") {
				t.Errorf("output %q; want %q twice", got, want)
			}
		})
	}
	t.Run("ui", func(t *testing.T) {
		var r uiRun
		code, stderr := uiTest(t, uiTestEnv(t, list, "", "", nil, &r, nil))
		if code != 0 || len(r.servers) != 1 {
			t.Errorf("code %d, stderr %q, servers %+v; want one row", code, stderr, r.servers)
		}
	})
}
