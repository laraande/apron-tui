package main

import (
	"bytes"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
)

// serversHome is an empty home directory with servers.toml holding toml
// ("" for no file); it returns the config and the state directory in it.
func serversHome(t *testing.T, toml string) (cfgDir, stateDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	cfgDir = filepath.Join(home, ".config", "apron-tui")
	stateDir = filepath.Join(home, ".local", "state", "apron-tui")
	for _, d := range []string{cfgDir, stateDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if toml != "" {
		mustWriteFile(t, filepath.Join(cfgDir, "servers.toml"), []byte(toml), 0o600)
	}
	return cfgDir, stateDir
}

// saveAccount stores a as login does.
func saveAccount(t *testing.T, stateDir string, a auth.Account) {
	t.Helper()
	h, err := auth.NewStore(stateDir).Lock(t.Context(), a.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
}

func runServersCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(t.Context(), append([]string{"servers"}, args...), &o, &e)
	// No run prints a token, whatever the case.
	if strings.Contains(o.String()+e.String(), "TOKENSECRET") {
		t.Errorf("a token was printed: stdout %q, stderr %q", o.String(), e.String())
	}
	return code, o.String(), e.String()
}

func filesRow(addr string) string {
	return "  files    ~/.local/state/apron-tui/servers/" + persist.ServerKey(addr) + "\n"
}

func logsRow(addr string) string {
	return "  logs     ~/.local/state/apron-tui/logs/" + persist.ServerKey(addr) + "\n"
}

// Each server once, in file order: the account without its token, the
// address without its query, and the folders that exist.
func TestServersPrintsList(t *testing.T) {
	const (
		tokenAddr = "wss://chat.example/ws?key=QUERYSECRET"
		noneAddr  = "wss://none.example/"
		guestAddr = "wss://guest.example/ws"
	)
	_, sd := serversHome(t, `
[[server]]
address = "wss://chat.example/ws?key=QUERYSECRET"
[[server]]
address = "none.example"
[[server]]
address = "wss://NONE.example/"
[[server]]
address = "wss://guest.example/ws"
`)
	saveAccount(t, sd, auth.Account{Address: tokenAddr, Scheme: "token", Token: "TOKENSECRET", UserID: "alice", Passkey: true})
	saveAccount(t, sd, auth.Account{Address: guestAddr, Scheme: "guest", UserID: "guest_1"})
	if _, err := persist.EnsureLogDir(sd, tokenAddr); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runServersCmd(t)
	want := "wss://chat.example/ws\n" +
		"  account  token, @alice\n" + filesRow(tokenAddr) + logsRow(tokenAddr) +
		"\n" + noneAddr + "\n" +
		"  account  none stored\n" +
		"\n" + guestAddr + "\n" +
		"  account  guest, new each connection, last @guest_1\n" + filesRow(guestAddr)
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("code %d, stderr %q, stdout:\n%s\nwant code 0, no stderr, stdout:\n%s", code, stderr, stdout, want)
	}
	if strings.Contains(stdout+stderr, "SECRET") {
		t.Error("a token or query was printed")
	}
}

// One server prints one block, with no blank line around it.
func TestServersPrintsOne(t *testing.T) {
	serversHome(t, "[[server]]\naddress = \"wss://chat.example/ws\"\n")
	code, stdout, stderr := runServersCmd(t)
	if want := "wss://chat.example/ws\n  account  none stored\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q; want 0, %q, none", code, stdout, stderr, want)
	}
}

// No servers is no failure: stdout stays empty for a script.
func TestServersNone(t *testing.T) {
	serversHome(t, "")
	code, stdout, stderr := runServersCmd(t)
	if want := "no servers yet: apron-tui login <address> adds one\n"; code != 0 || stdout != "" || stderr != want {
		t.Errorf("code %d, stdout %q, stderr %q; want 0, none, %q", code, stdout, stderr, want)
	}
}

// An account that can't be read and an entry that is no address are said in
// their places; the other servers still print, and the status is 1.
func TestServersProblemsGoOn(t *testing.T) {
	const badAddr, goodAddr = "wss://broken.example/ws", "wss://good.example/ws"
	_, sd := serversHome(t, `
[[server]]
address = "wss://broken.example/ws"
[[server]]
address = "wss://bob:PASSSECRET@bad.example/ws?key=QUERYSECRET"
[[server]]
address = ""
[[server]]
address = "wss://good.example/ws"
`)
	saveAccount(t, sd, auth.Account{Address: badAddr, Scheme: "token", Token: "TOKENSECRET", UserID: "bob"})
	path := filepath.Join(persist.ServerDir(sd, badAddr), auth.AccountFile)
	mustWriteFile(t, path, []byte(`{"version":1,"token":"TOKENSECRET"`), 0o600)
	saveAccount(t, sd, auth.Account{Address: goodAddr, Scheme: "token", Token: "TOKENSECRET", UserID: "alice"})
	code, stdout, stderr := runServersCmd(t)
	want := badAddr + "\n" +
		"  account  can't be read: " + path + " is not a valid account file; apron-tui logout removes it\n" + filesRow(badAddr) +
		"\nservers.toml: wss://…@bad.example/ws: the address holds a user name or password\n" +
		"\nservers.toml: an entry has no address\n" +
		"\n" + goodAddr + "\n" +
		"  account  token, @alice\n" + filesRow(goodAddr)
	if code != 1 || stdout != want || stderr != "" {
		t.Errorf("code %d, stderr %q, stdout:\n%s\nwant code 1, no stderr, stdout:\n%s", code, stderr, stdout, want)
	}
	if strings.Contains(stdout+stderr, "SECRET") {
		t.Error("a secret was printed")
	}
}

// A config.toml that stops the UI does not stop the list.
func TestServersIgnoresBrokenSettings(t *testing.T) {
	cfg, _ := serversHome(t, "[[server]]\naddress = \"wss://chat.example/ws\"\n")
	mustWriteFile(t, filepath.Join(cfg, "config.toml"), []byte("mouse = \n"), 0o600)
	if _, err := config.Load(cfg); err == nil {
		t.Fatal("config.Load takes this config.toml; the test needs one it refuses")
	}
	code, stdout, stderr := runServersCmd(t)
	if want := "wss://chat.example/ws\n  account  none stored\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("code %d, stdout %q, stderr %q; want 0, %q, none", code, stdout, stderr, want)
	}
}

// A servers.toml that can't be read is one error line and no list.
func TestServersUnreadableList(t *testing.T) {
	cfg, _ := serversHome(t, "[[server]\n")
	code, stdout, stderr := runServersCmd(t)
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "servers: ") ||
		!strings.Contains(stderr, filepath.Join(cfg, "servers.toml")) || strings.Count(stderr, "\n") != 1 {
		t.Errorf("code %d, stdout %q, stderr %q; want 1, none, one servers: line with the path", code, stdout, stderr)
	}
}

// --help is status 0 and says what the command can't tell.
func TestServersHelp(t *testing.T) {
	serversHome(t, "")
	code, stdout, stderr := runServersCmd(t, "--help")
	if code != 0 || stdout != "" || !strings.HasPrefix(stderr, "usage: apron-tui servers\n") {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// An argument is wrong usage, even beside a good list.
func TestServersArgument(t *testing.T) {
	serversHome(t, "[[server]]\naddress = \"wss://chat.example/ws\"\n")
	code, stdout, stderr := runServersCmd(t, "extra")
	if want := "servers: unexpected argument extra\n"; code != 2 || stdout != "" || stderr != want {
		t.Errorf("code %d, stdout %q, stderr %q; want 2, none, %q", code, stdout, stderr, want)
	}
}

// An argument that is an address or a link loses its query, its user name
// and password, and all after a # (a link's token); a word stays as typed.
func TestServersArgumentHidesSecrets(t *testing.T) {
	for _, tc := range []struct{ name, arg, want string }{
		{"query", "wss://h.example/?key=QUERYSECRET", "wss://h.example/"},
		{"query, a path", "wss://h.example/ws?key=QUERYSECRET", "wss://h.example/ws"},
		{"query, no scheme", "h.example/ws?key=QUERYSECRET", "h.example/ws"},
		{"query, no path or scheme", "h.example?key=QUERYSECRET", "h.example/"},
		{"query alone", "?key=QUERYSECRET", "(address hidden)"},
		{"query, not valid", "https://h.example/?key=QUERYSECRET", "https://h.example/"},
		{"user name and password", "wss://bobSECRET:PASSSECRET@h.example/ws", "wss://…@h.example/ws"},
		{"user name and password, no scheme", "bobSECRET:PASSSECRET@h.example/ws", "…@h.example/ws"},
		{"both", "wss://bob:PASSSECRET@h.example/ws?key=QUERYSECRET", "wss://…@h.example/ws"},
		{"both, no scheme", "bob:PASSSECRET@h.example/ws?key=QUERYSECRET", "…@h.example/ws"},
		{"password with a slash", "wss://bob:12/PASSSECRET@h.example/?key=QUERYSECRET", "(address hidden)"},
		{"password with a slash and a ?", "wss://bob:12/PASSSECRET?x@h.example/", "(address hidden)"},
		{"password with a ? and a slash", "https://bob:12?PASS/SECRET@h.example", "(address hidden)"},
		{"password with a ? and a slash, no scheme", "bob:12?PASS/SECRET@h.example", "(address hidden)"},
		{"password with a #, a ? and a slash", "https://bob:12#PASS?x/SECRET@h.example", "(address hidden)"},
		{"password with a #, a ? and a slash, no scheme", "bob:12#PASS?x/SECRET@h.example", "(address hidden)"},
		{"invite link", "https://link.apron.chat/#server=wss://chat.example/ws&token=inv_SECRET", "https://link.apron.chat/"},
		{"invite link, no scheme", "link.apron.chat/#server=wss://chat.example/ws&token=inv_SECRET", "link.apron.chat/"},
		{"sign-in link", "https://chat.example/login#token=SECRET&state=q8", "https://chat.example/login"},
		{"link with a query", "https://chat.example/login?x=1#state=q8&token=SECRET", "https://chat.example/login"},
		{"link with a ? after the #", "https://chat.example/login#token=SECRET?x", "https://chat.example/login"},
		{"link with an @ after the #", "https://chat.example/login#token=SECRET@x", "(address hidden)"},
		{"link with a user name and password", "https://bob:PASSSECRET@chat.example/login#token=SECRET", "https://…@chat.example/login"},
		{"# after a port", "wss://bob:123#SECRET?x", "wss://bob:123"},
		{"password with a #", "wss://bob:12#3@h/", "(address hidden)"},
		{"password with a #, a query", "wss://bob:12#3@h/?key=QUERYSECRET", "(address hidden)"},
		{"fragment alone", "#x", "(address hidden)"},
		{"fragment alone after a scheme", "https://#token=SECRET", "(address hidden)"},
		{"query and fragment alone", "?x=1#token=SECRET", "(address hidden)"},
		{"word", "extra", "extra"},
		{"address with no secret", "h.example", "h.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serversHome(t, "")
			code, stdout, stderr := runServersCmd(t, tc.arg)
			if want := "servers: unexpected argument " + tc.want + "\n"; code != 2 || stdout != "" || stderr != want {
				t.Errorf("code %d, stdout %q, stderr %q; want 2, none, %q", code, stdout, stderr, want)
			}
		})
	}
}

// writeAccount writes b as the account file of address, however bad.
func writeAccount(t *testing.T, stateDir, address, b string, mode os.FileMode) string {
	t.Helper()
	dir, err := persist.EnsureServerDir(stateDir, address)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, auth.AccountFile)
	mustWriteFile(t, path, []byte(b), mode)
	if err := os.Chmod(path, mode); err != nil { // past the umask
		t.Fatal(err)
	}
	return path
}

func listOf(addresses ...string) string {
	var b strings.Builder
	for _, a := range addresses {
		fmt.Fprintf(&b, "[[server]]\naddress = %q\n", a)
	}
	return b.String()
}

// Each account the store can hold, as the account row says it.
func TestServersAccountTexts(t *testing.T) {
	const address = "wss://chat.example/ws"
	stored := func(members string) string {
		return `{"version":1,"address":"` + address + `",` + members + `}`
	}
	for _, tc := range []struct{ name, file, want string }{
		{"token", stored(`"scheme":"token","token":"TOKENSECRET","user_id":"alice"`), "token, @alice"},
		{"passkey", stored(`"scheme":"token","token":"TOKENSECRET","user_id":"alice","passkey":true`), "token, @alice"},
		{"token, no user_id", stored(`"scheme":"token","token":"TOKENSECRET"`), "token"},
		{"guest", stored(`"scheme":"guest","user_id":"guest_1"`), "guest, new each connection, last @guest_1"},
		{"guest, no user_id", stored(`"scheme":"guest"`), "guest, new each connection"},
		{"guest with a token", stored(`"scheme":"guest","token":"TOKENSECRET","user_id":"guest_1"`), "guest, @guest_1"},
		{"invisible user_id", stored(`"scheme":"token","token":"TOKENSECRET","user_id":"\u200b\u2060"`), "token, @?"},
		{"another address", `{"version":1,"address":"wss://other.example/","scheme":"token","token":"TOKENSECRET","user_id":"eve"}`, "none stored"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sd := serversHome(t, listOf(address))
			writeAccount(t, sd, address, tc.file, 0o600)
			code, stdout, stderr := runServersCmd(t)
			want := address + "\n  account  " + tc.want + "\n" + filesRow(address)
			if code != 0 || stdout != want || stderr != "" {
				t.Errorf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", code, stderr, stdout, want)
			}
		})
	}
}

// A folder's row is left out only when the folder is not there; a path
// outside the home directory shows whole.
func TestServersFolders(t *testing.T) {
	const address = "wss://chat.example/ws"
	head := address + "\n  account  none stored\n"
	t.Run("logs only", func(t *testing.T) {
		_, sd := serversHome(t, listOf(address))
		if _, err := persist.EnsureLogDir(sd, address); err != nil {
			t.Fatal(err)
		}
		if _, stdout, _ := runServersCmd(t); stdout != head+logsRow(address) {
			t.Errorf("stdout:\n%s", stdout)
		}
	})
	t.Run("unsafe mode", func(t *testing.T) {
		_, sd := serversHome(t, listOf(address))
		for _, ensure := range []func(string, string) (string, error){persist.EnsureServerDir, persist.EnsureLogDir} {
			dir, err := ensure(sd, address)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0o777); err != nil {
				t.Fatal(err)
			}
		}
		// The account row says why it can't be read
		// (TestServersAccountUnreadable); both folders still show.
		if _, stdout, _ := runServersCmd(t); !strings.HasSuffix(stdout, "\n"+filesRow(address)+logsRow(address)) {
			t.Errorf("stdout:\n%s", stdout)
		}
	})
	// Nothing can be under a file, so no folder is there.
	t.Run("a file in place of logs", func(t *testing.T) {
		_, sd := serversHome(t, listOf(address))
		mustWriteFile(t, filepath.Join(sd, "logs"), nil, 0o600)
		if _, stdout, _ := runServersCmd(t); stdout != head {
			t.Errorf("stdout:\n%s", stdout)
		}
	})
	t.Run("a file in place of servers", func(t *testing.T) {
		_, sd := serversHome(t, listOf(address))
		mustWriteFile(t, filepath.Join(sd, "servers"), nil, 0o600)
		code, stdout, _ := runServersCmd(t)
		row, ok := strings.CutPrefix(stdout, address+"\n  account  can't be read: ")
		if code != 1 || !ok || strings.Count(row, "\n") != 1 || !strings.Contains(row, "not a directory") {
			t.Errorf("code %d, stdout:\n%s\nwant 1 and an account row alone, with why", code, stdout)
		}
	})
	t.Run("outside home", func(t *testing.T) {
		serversHome(t, listOf(address))
		state := t.TempDir()
		t.Setenv("XDG_STATE_HOME", state)
		sd := filepath.Join(state, "apron-tui")
		for _, ensure := range []func(string, string) (string, error){persist.EnsureServerDir, persist.EnsureLogDir} {
			if _, err := ensure(sd, address); err != nil {
				t.Fatal(err)
			}
		}
		want := head + "  files    " + persist.ServerDir(sd, address) + "\n  logs     " + persist.LogDir(sd, address) + "\n"
		if _, stdout, _ := runServersCmd(t); stdout != want {
			t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
		}
	})
}

// Each way an account can't be read says why in its row; the server after
// it prints and the status is 1.
func TestServersAccountUnreadable(t *testing.T) {
	const address, next = "wss://chat.example/ws", "wss://next.example/"
	good := `{"version":1,"address":"` + address + `","scheme":"token","token":"TOKENSECRET"}`
	for _, tc := range []struct {
		name, file string
		mode       os.FileMode
		dirMode    os.FileMode
		reason     string
	}{
		{"invalid", `{"version":1,"token":"TOKENSECRET"`, 0o600, 0o700, "is not a valid account file"},
		{"newer", `{"version":2,"token":"TOKENSECRET"}`, 0o600, 0o700, "was written by a newer apron-tui (version 2)"},
		{"unsafe file", good, 0o644, 0o700, "0644"},
		{"too large", good + strings.Repeat(" ", 1<<17), 0o600, 0o700, "account.json"},
		{"unsafe directory", good, 0o600, 0o755, "0755"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sd := serversHome(t, listOf(address, next))
			path := writeAccount(t, sd, address, tc.file, tc.mode)
			if err := os.Chmod(filepath.Dir(path), tc.dirMode); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := runServersCmd(t)
			first, rest, _ := strings.Cut(stdout, "\n\n")
			if code != 1 || stderr != "" || rest != next+"\n  account  none stored\n" {
				t.Errorf("code %d, stderr %q, stdout:\n%s", code, stderr, stdout)
			}
			row, _, _ := strings.Cut(strings.TrimPrefix(first, address+"\n"), "\n")
			if !strings.HasPrefix(row, "  account  can't be read: ") || !strings.Contains(row, tc.reason) {
				t.Errorf("account row %q, want the reason %q", row, tc.reason)
			}
		})
	}
}

// Every bad entry has its line, in its place, two alike too.
func TestServersBadEntries(t *testing.T) {
	const bad = "wss://bob:PASSSECRET@bad.example/?key=QUERYSECRET"
	serversHome(t, listOf(bad, "wss://good.example/", bad, "https://web.example/?key=QUERYSECRET", "  "))
	code, stdout, stderr := runServersCmd(t)
	line := "servers.toml: wss://…@bad.example/: the address holds a user name or password\n"
	want := line +
		"\nwss://good.example/\n  account  none stored\n" +
		"\n" + line +
		"\nservers.toml: https://web.example/: an address starts with wss:// (or ws:// for a local server)\n" +
		"\nservers.toml: an entry has no address\n"
	if code != 1 || stdout != want || stderr != "" {
		t.Errorf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", code, stderr, stdout, want)
	}
}

// Each servers.toml or config directory that is refused is one line on
// stderr and no list. What the file holds is never in it.
func TestServersListRefused(t *testing.T) {
	list := listOf("wss://chat.example/ws")
	const wrongType = "is not a valid server list: it holds a value of the wrong type; each server is a [[server]] table with an address\n"
	for _, tc := range []struct {
		name, toml, want string
		fileMode         os.FileMode
		dirMode          os.FileMode
	}{
		{"syntax", list + "address = QUERYSECRET\n", "is not a valid server list (line 3)", 0o600, 0o700},
		{"address as a key", list + `"wss://h.example/?key=QUERYSECRET" = 1` + "\n", "is not a valid server list", 0o600, 0o700},
		{"address twice as a key", `"?key=QUERYSECRET" = 1` + "\n" + `"?key=QUERYSECRET" = 2` + "\n", "is not a valid server list (line 2)", 0o600, 0o700},
		{"unknown key", "[[servers]]\naddress = \"wss://h.example/?key=QUERYSECRET\"\n", "it holds an unknown key; each server is a [[server]] table with an address", 0o600, 0o700},
		{"wrong type", `server = "?key=QUERYSECRET"` + "\n", wrongType, 0o600, 0o700},
		{"one table", "[server]\naddress = \"wss://h.example/?key=QUERYSECRET\"\n", wrongType, 0o600, 0o700},
		{"address of the wrong type", "[[server]]\naddress = [\"wss://h.example/?key=QUERYSECRET\"]\n", wrongType, 0o600, 0o700},
		{"version of the wrong type", "version = \"QUERYSECRET\"\n" + list, wrongType, 0o600, 0o700},
		{"unsafe file", list, "can be written by other users", 0o620, 0o700},
		{"newer", "version = 2\n" + list, "written by a newer apron-tui (version 2)", 0o600, 0o700},
		{"unsafe directory", list, "can be written by other users", 0o600, 0o777},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := serversHome(t, tc.toml)
			if err := os.Chmod(filepath.Join(cfg, "servers.toml"), tc.fileMode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(cfg, tc.dirMode); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := runServersCmd(t)
			if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "servers: ") ||
				!strings.Contains(stderr, tc.want) || strings.Count(stderr, "\n") != 1 {
				t.Errorf("code %d, stdout %q, stderr %q; want 1, none, one servers: line with %q", code, stdout, stderr, tc.want)
			}
			if strings.Contains(stderr, "SECRET") {
				t.Errorf("the file's content was printed: %q", stderr)
			}
		})
	}
	t.Run("no home directory", func(t *testing.T) {
		serversHome(t, list)
		t.Setenv("HOME", "")
		code, stdout, stderr := runServersCmd(t)
		if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "servers: ") || strings.Count(stderr, "\n") != 1 {
			t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	})
	t.Run("no state directory", func(t *testing.T) {
		cfg, _ := serversHome(t, list)
		env := defaultServersEnv
		env.configDir = func() (string, error) { return cfg, nil }
		env.stateDir = func() (string, error) { return "", errors.New("no state directory") }
		var o, e bytes.Buffer
		code := serversWith(env, nil, out.New(&o), out.New(&e))
		if code != 1 || o.String() != "" || e.String() != "servers: no state directory\n" {
			t.Errorf("code %d, stdout %q, stderr %q", code, o.String(), e.String())
		}
	})
}

// No config directory and an empty file list nothing, as no file does.
func TestServersNoneListed(t *testing.T) {
	want := "no servers yet: apron-tui login <address> adds one\n"
	for _, name := range []string{"no directory", "no directory above", "empty file"} {
		t.Run(name, func(t *testing.T) {
			cfg, _ := serversHome(t, "")
			var err error
			switch name {
			case "no directory":
				err = os.Remove(cfg)
			case "no directory above":
				err = os.RemoveAll(filepath.Dir(cfg))
			default:
				mustWriteFile(t, filepath.Join(cfg, "servers.toml"), nil, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if code, stdout, stderr := runServersCmd(t); code != 0 || stdout != "" || stderr != want {
				t.Errorf("code %d, stdout %q, stderr %q; want 0, none, %q", code, stdout, stderr, want)
			}
		})
	}
}

// Wrong usage is status 2; the help of the command and of apron-tui.
func TestServersUsage(t *testing.T) {
	serversHome(t, "")
	if code, stdout, stderr := runServersCmd(t, "--json"); code != 2 || stdout != "" || !strings.Contains(stderr, "-json") {
		t.Errorf("unknown flag: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, _, stderr := runServersCmd(t, "--help"); !strings.Contains(stderr, "stored token may no longer work") {
		t.Errorf("help: %q", stderr)
	}
	var o, e bytes.Buffer
	if code := run(t.Context(), []string{"--help"}, &o, &e); code != 0 || !strings.Contains(e.String(), "\n  servers list ") {
		t.Errorf("apron-tui --help: code %d, %q", code, e.String())
	}
}

// tree is every name, mode and content under root.
func tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d iofs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		var content []byte
		if fi.Mode().IsRegular() {
			if content, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		fmt.Fprintf(&b, "%s %v %q\n", path, fi.Mode(), content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A run creates and changes nothing, not even a missing directory.
func TestServersChangesNothing(t *testing.T) {
	const stored, none = "wss://chat.example/ws", "wss://none.example/"
	for _, name := range []string{"with an account", "without a state directory"} {
		t.Run(name, func(t *testing.T) {
			_, sd := serversHome(t, listOf(stored, none))
			if name == "with an account" {
				saveAccount(t, sd, auth.Account{Address: stored, Scheme: "token", Token: "TOKENSECRET", UserID: "alice"})
			} else if err := os.Remove(sd); err != nil {
				t.Fatal(err)
			}
			home := os.Getenv("HOME")
			before := tree(t, home)
			if code, _, stderr := runServersCmd(t); code != 0 {
				t.Fatalf("code %d, stderr %q", code, stderr)
			}
			if after := tree(t, home); after != before {
				t.Errorf("the run changed the home directory:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}

// Controls and bidi overrides in a file's strings are not printed.
func TestServersHostileStrings(t *testing.T) {
	const address = "wss://chat.example/ws"
	_, sd := serversHome(t, listOf(address)+
		`[[server]]`+"\n"+`address = "wss://bad.example/\u001b]0;x\u0007\u009b31m\u202e"`+"\n")
	writeAccount(t, sd, address,
		`{"version":1,"address":"`+address+`","scheme":"token","token":"TOKENSECRET","user_id":"a\u001b[31m\u009b2J\u202eb\nc"}`, 0o600)
	_, stdout, stderr := runServersCmd(t)
	if !strings.Contains(stdout, "token, @a") || !strings.Contains(stdout, "bad.example") {
		t.Fatalf("stdout %q", stdout)
	}
	for _, r := range stdout + stderr {
		if (r < 0x20 && r != '\n') || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) {
			t.Errorf("printed %U in %q", r, stdout+stderr)
		}
	}
}

// A link whose target is missing, for servers.toml or any directory above
// it, is a list that can't be read, not an empty one: login could not add
// to it.
func TestServersDanglingLink(t *testing.T) {
	for _, name := range []string{"file", "directory", "parent", "grandparent"} {
		t.Run(name, func(t *testing.T) {
			cfg, _ := serversHome(t, "")
			link := filepath.Join(cfg, "servers.toml")
			switch name {
			case "directory":
				link = cfg
			case "parent": // ~/.config
				link = filepath.Dir(cfg)
			case "grandparent": // the parent of $XDG_CONFIG_HOME
				link = filepath.Join(t.TempDir(), "xdg")
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(link, "config"))
			}
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "dotfiles")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := runServersCmd(t)
			if want := "servers: " + link + " is a link to " + target + ", which is missing\n"; code != 1 || stdout != "" || stderr != want {
				t.Errorf("code %d, stdout %q, stderr %q; want 1, none, %q", code, stdout, stderr, want)
			}
		})
	}
}

// A list that could not be written (a full disk) is no success.
func TestServersOutputFails(t *testing.T) {
	serversHome(t, listOf("wss://chat.example/ws"))
	var e bytes.Buffer
	code := runServers(nil, out.New(errWriter{}), out.New(&e))
	if want := "servers: output failed: file already closed\n"; code != 1 || e.String() != want {
		t.Errorf("code %d, stderr %q; want 1, %q", code, e.String(), want)
	}
}
