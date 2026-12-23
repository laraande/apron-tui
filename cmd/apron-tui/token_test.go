package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const tokenTailServer = `{"apron":11,"auth":["token","guest"],"capabilities":["rooms"],"title":"Fake Chat"}`

// storeAccount stores a for addr under a new state dir and returns the
// dir and the account file's path.
func storeAccount(t *testing.T, addr string, a auth.Account) (string, string) {
	t.Helper()
	sd := filepath.Join(t.TempDir(), "state")
	h, err := auth.NewStore(sd).Lock(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
	return sd, filepath.Join(persist.ServerDir(sd, addr), auth.AccountFile)
}

// signInToken plays a token sign-in: it checks the token, replies with
// you and the rotated token (if any), and lists no rooms.
func signInToken(t *testing.T, c *fakeserver.Conn, want, you, rotated string) {
	t.Helper()
	c.SendServer(tokenTailServer)
	a := c.Expect("auth")
	var p struct {
		Scheme string `json:"scheme"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(a.Params, &p); err != nil {
		t.Fatal(err)
	}
	if p.Scheme != "token" || p.Token != want {
		t.Errorf("auth %s; want token %q", a.Params, want)
	}
	res := `{"you":{"user_id":"` + you + `","name":"` + you + `"}`
	if rotated != "" {
		res += `,"token":"` + rotated + `"`
	}
	c.Reply(a.ID, res+"}")
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[]}`)
}

// S-M5, decision 5: tail --token X and APRON_TOKEN=X tail leave the stored
// account byte-identical, also when the server rotates the token.
func TestTailEphemeralTokenLeavesStore(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts func(*tailOpts)
		args []string
	}{
		{"--token", func(*tailOpts) {}, []string{"--token", "X"}},
		{"APRON_TOKEN", func(o *tailOpts) { o.env = map[string]string{"APRON_TOKEN": "X"} }, nil},
		{"--token-stdin", func(o *tailOpts) { o.stdin = "X\r\nignored\n" }, []string{"--token-stdin"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "stored", UserID: "bob"})
			before, _ := os.ReadFile(path)
			o := tailOpts{stateDir: sd}
			tt.opts(&o)
			cfg := filepath.Join(t.TempDir(), "cfg")
			o.cfgDir = cfg
			r := startTailWith(t, o, append(tt.args, srv.URL)...)
			signInToken(t, srv.Accept(), "X", "ada", "X2")
			waitFor(t, r.stderr, "tail: live")
			r.cancel()
			r.wait(t)
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Errorf("the stored account changed:\n%s", after)
			}
			if _, err := os.Stat(filepath.Join(cfg, config.ServersFile)); err == nil {
				t.Error("servers.toml was written")
			}
		})
	}
}

// --save stores the account (the result's own token replaces the given
// one, B.3) and adds the server to servers.toml; the next run signs in
// with the stored account.
func TestTailSaveThenStored(t *testing.T) {
	srv := fakeserver.Start(t)
	cfg := filepath.Join(t.TempDir(), "cfg")
	sd := filepath.Join(t.TempDir(), "state")
	r := startTailWith(t, tailOpts{cfgDir: cfg, stateDir: sd, stdin: "invite\n"}, "--token-stdin", "--save", srv.URL)
	signInToken(t, srv.Accept(), "invite", "ada", "own")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: stored the account for "+srv.URL) {
		t.Errorf("stderr: %s", r.stderr.String())
	}
	a, ok, err := auth.NewStore(sd).Load(srv.URL)
	if !ok || err != nil || a.Token != "own" || a.UserID != "ada" {
		t.Errorf("stored %+v %v %v", a, ok, err)
	}
	c, err := config.Load(cfg)
	if err != nil || len(c.Servers) != 1 || c.Servers[0].Address != srv.URL {
		t.Errorf("servers.toml: %+v %v", c, err)
	}

	// The next run: no flags, no address (the one in servers.toml).
	r = startTailWith(t, tailOpts{cfgDir: cfg, stateDir: sd})
	signInToken(t, srv.Accept(), "own", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	if code := r.wait(t); code != 0 {
		t.Errorf("exit %d", code)
	}
	// A second --save does not list the server twice.
	r = startTailWith(t, tailOpts{cfgDir: cfg, stateDir: sd}, "--token", "own", "--save")
	signInToken(t, srv.Accept(), "own", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if c, _ := config.Load(cfg); len(c.Servers) != 1 {
		t.Errorf("servers.toml: %+v", c)
	}
}

// docs/DESIGN.md §7.6: --save over another user's account warns and keeps
// it; --replace replaces it.
func TestTailSaveOtherUser(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
	before, _ := os.ReadFile(path)
	cfg := filepath.Join(t.TempDir(), "cfg")
	r := startTailWith(t, tailOpts{cfgDir: cfg, stateDir: sd}, "--token", "adas", "--save", srv.URL)
	signInToken(t, srv.Accept(), "adas", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: warning: not saved: the stored account of this server is bob's; the new token is kept for this run only\ntail: --save --replace replaces the stored account of bob") {
		t.Errorf("stderr: %s", r.stderr.String())
	}
	if strings.Contains(r.stderr.String(), "stored the account") {
		t.Errorf("claims it stored: %s", r.stderr.String())
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("bob's account changed")
	}

	r = startTailWith(t, tailOpts{cfgDir: cfg, stateDir: sd}, "--token", "adas", "--save", "--replace", srv.URL)
	signInToken(t, srv.Accept(), "adas", "ada", "")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if a, _, _ := auth.NewStore(sd).Load(srv.URL); a.UserID != "ada" {
		t.Errorf("with --replace: %+v", a)
	}
}

// A stored token that the server denies ends with how to sign in again.
func TestTailStoredDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "old"})
	r := startTailWith(t, tailOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["webauthn","token","guest"],"capabilities":["rooms"],"title":"Fake Chat"}`)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "Token expired")
	if code := r.wait(t); code != 1 {
		t.Errorf("exit %d", code)
	}
	for _, sub := range []string{"tail: signed out at 09:00:00: Token expired", "tail: to sign in again: apron-tui login " + srv.URL} {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("stderr lacks %q:\n%s", sub, r.stderr.String())
		}
	}
}

// On a server without a passkey or sign-in page, login cannot help: the
// hint says how to store a token.
func TestTailStoredDeniedTokenOnly(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "old"})
	r := startTailWith(t, tailOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["token"]}`)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "Token expired")
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: to store a new token: apron-tui tail --token-stdin --save "+srv.URL) || strings.Contains(r.stderr.String(), "apron-tui login") {
		t.Errorf("stderr:\n%s", r.stderr.String())
	}
}

// A passkey that only makes new accounts (webauthn only in signup) does not
// sign the stored user back in: the hint says how to store a token.
func TestTailStoredDeniedSignupOnlyPasskey(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "old"})
	r := startTailWith(t, tailOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["token"],"signup":["webauthn"]}`)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "Token expired")
	r.wait(t)
	if !strings.Contains(r.stderr.String(), "tail: to store a new token: apron-tui tail --token-stdin --save "+srv.URL) || strings.Contains(r.stderr.String(), "apron-tui login") {
		t.Errorf("stderr:\n%s", r.stderr.String())
	}
}

// A server that does not offer token sign-in: login could store nothing
// (N53), so the hint does not name it.
func TestTailStoredDeniedNoTokenScheme(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "old"})
	r := startTailWith(t, tailOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r.wait(t)
	if strings.Contains(r.stderr.String(), "apron-tui login") {
		t.Errorf("stderr:\n%s", r.stderr.String())
	}
}

func TestTailTokenFlagErrors(t *testing.T) {
	for _, tt := range []struct {
		opts tailOpts
		args []string
		want string
	}{
		{tailOpts{}, []string{"--guest", "--token", "x"}, "only one of"},
		{tailOpts{stdin: "x"}, []string{"--token", "x", "--token-stdin"}, "only one of"},
		{tailOpts{}, []string{"--save"}, "--save needs"},
		{tailOpts{}, []string{"--guest", "--replace"}, "--replace needs --save"},
		{tailOpts{}, []string{"--token-stdin"}, "stdin is empty"},
		{tailOpts{stdin: "\n"}, []string{"--token-stdin"}, "stdin is empty"},
		{tailOpts{stdin: strings.Repeat("x", maxToken+1)}, []string{"--token-stdin"}, "too long"},
		{tailOpts{}, []string{"--token", "a\x1bb"}, "control characters"},
		{tailOpts{}, []string{"--token", "  "}, "control characters"},
		{tailOpts{env: map[string]string{"APRON_TOKEN": "a\x00"}}, nil, "control characters"},
		{tailOpts{env: map[string]string{"APRON_TOKEN": "a\xffb"}}, nil, "invalid UTF-8"},
		{tailOpts{}, []string{"--token", "a\u0085b"}, "control characters"},
		{tailOpts{env: map[string]string{"APRON_TOKEN": "X"}}, []string{"--token", ""}, "--token is empty"},
	} {
		r := startTailWith(t, tt.opts, append(tt.args, "wss://chat.example/")...)
		if code := r.wait(t); code != 2 || !strings.Contains(r.stderr.String(), tt.want) {
			t.Errorf("%v: exit %d: %s", tt.args, code, r.stderr.String())
		}
	}
}

// --guest wins over $APRON_TOKEN; the token is not sent.
func TestTailGuestOverEnvToken(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{env: map[string]string{"APRON_TOKEN": "X"}}, "--guest", srv.URL)
	c := srv.Accept()
	c.SendServer(tokenTailServer)
	a := c.Expect("auth")
	if bytes.Contains(a.Params, []byte(`"token"`)) || !bytes.Contains(a.Params, []byte(`"guest"`)) {
		t.Errorf("auth %s", a.Params)
	}
	r.cancel()
	r.wait(t)
}

// docs/DESIGN.md §9.6: a token given on the command line is not in the
// debug log.
func TestTailDebugLogNoGivenToken(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{stdin: "SECRET-GIVEN\n"}, "--token-stdin", "--debug", srv.URL)
	signInToken(t, srv.Accept(), "SECRET-GIVEN", "ada", "SECRET-ROTATED")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	b, err := os.ReadFile(debugLogPath(t, r.stateDir, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("SECRET")) {
		t.Errorf("debug.log holds a token:\n%s", b)
	}
	if strings.Contains(r.stderr.String(), "SECRET") || strings.Contains(r.stdout.String(), "SECRET") {
		t.Error("a token was printed")
	}
}

// An unsafe account file is refused before connecting, by path (S-L5).
func TestTailUnsafeAccountFile(t *testing.T) {
	sd, path := storeAccount(t, "wss://chat.example/", auth.Account{Scheme: "token", Token: "t"})
	mustChmod(t, path, 0o644)
	r := startTailWith(t, tailOpts{stateDir: sd}, "wss://chat.example/")
	if code := r.wait(t); code != 1 || !strings.Contains(r.stderr.String(), path) {
		t.Errorf("exit %d: %s", code, r.stderr.String())
	}
}

// docs/DESIGN.md §7.7: an account file of a newer apron-tui stops tail with
// "update", not the logout hint, and tail --save does not overwrite it.
func TestTailNewerAccountFile(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "t"})
	newer := []byte(`{"version":2,"address":"` + srv.URL + `","scheme":"later"}`)
	if err := persist.WritePrivate(path, newer); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{srv.URL}, {"--token", "invite", "--save", srv.URL}, {"--token", "invite", "--save", "--replace", srv.URL}} {
		r := startTailWith(t, tailOpts{stateDir: sd}, args...)
		code := r.wait(t)
		if e := r.stderr.String(); code == 0 || !strings.Contains(e, "newer apron-tui (version 2); update apron-tui") || strings.Contains(e, "logout") {
			t.Errorf("%v: exit %d: %s", args, code, e)
		}
		if b, _ := os.ReadFile(path); !bytes.Equal(b, newer) {
			t.Fatalf("%v: the newer file was changed: %s", args, b)
		}
	}
}

// docs/DESIGN.md §7.7: a newer account file written after tail started
// ends it with "update", without the hint to sign in again.
func TestTailNewerAccountFileMidway(t *testing.T) {
	srv := fakeserver.Start(t)
	sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "t"})
	r := startTailWith(t, tailOpts{stateDir: sd}, srv.URL)
	c := srv.Accept()
	if err := persist.WritePrivate(path, []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	c.SendServer(tokenTailServer)
	code := r.wait(t)
	if e := r.stderr.String(); code == 0 || !strings.Contains(e, "update apron-tui") || strings.Contains(e, "to sign in again") || strings.Contains(e, "--save") {
		t.Errorf("exit %d: %s", code, e)
	}
}

// readerTerm is a terminal whose input is a fixed string.
type readerTerm struct {
	io.Reader
	tty bool
}

func (r readerTerm) IsTerminal() bool         { return r.tty }
func (r readerTerm) MakeRaw() (func(), error) { return func() {}, nil }

// logoutRun runs logout with the given environment.
func logoutRun(t *testing.T, cfg, sd string, interactive bool, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	env := logoutEnv{
		configDir: func() (string, error) { return cfg, nil },
		stateDir:  func() (string, error) { return sd, nil },
		term:      readerTerm{strings.NewReader(stdin), interactive},
		errTTY:    interactive,
	}
	code := logoutWith(t.Context(), env, args, out.New(&o), out.New(&e))
	return code, o.String(), e.String()
}

// N10, decision 10, UX-1: logout removes the account, the state, and the
// servers.toml entry, and says that the server was not told.
func TestN10_LogoutIsLocalOnly(t *testing.T) {
	const addr = "wss://chat.example/ws"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t", UserID: "ada"})
	if err := persist.WritePrivate(filepath.Join(filepath.Dir(path), "state.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "cfg")
	if err := config.WriteServers(cfg, []config.Server{{Address: "wss://Chat.Example:443/ws"}, {Address: "other.example"}}); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", "chat.example/ws")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(filepath.Dir(path)); err == nil {
		t.Error("the server's state directory is still there")
	}
	c, err := config.Load(cfg)
	if err != nil || len(c.Servers) != 1 || c.Servers[0].Address != "other.example" {
		t.Errorf("servers.toml: %+v %v", c, err)
	}
	// Again: nothing is stored any more.
	if code, _, stderr := logoutRun(t, cfg, sd, false, "", "chat.example/ws"); code != 1 || !strings.Contains(stderr, "nothing is stored") {
		t.Errorf("second logout: exit %d: %s", code, stderr)
	}
}

// N68: tail --token-stdin --resume stores state but no account; logout
// then removes the state and says no token was stored.
func TestLogoutStateWithoutAccount(t *testing.T) {
	const addr = "wss://chat.example/ws"
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(sd, addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := persist.WritePrivate(filepath.Join(dir, "tail.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "cfg")
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Removed the local state for wss://chat.example/ws; no account or token was stored for it.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(dir); err == nil {
		t.Error("the server's state directory is still there")
	}
}

// An account file that does not parse, or is not one this build reads,
// still counts as a stored token: the two lines about the token stay.
func TestLogoutUnreadableAccount(t *testing.T) {
	const addr = "wss://chat.example/ws"
	for _, tc := range []struct {
		name string
		file string
	}{
		{"garbage", "\x00garbage"},
		{"newer version", `{"version":2,"address":"wss://chat.example/ws","scheme":"token","token":"t"}`},
		{"another address", `{"version":1,"address":"wss://other.example/ws","scheme":"token","token":"t"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
			if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(t.TempDir(), "cfg")
			code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			want := "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
			if stdout != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
			}
			if _, err := os.Lstat(filepath.Dir(path)); err == nil {
				t.Error("the server's state directory is still there")
			}
		})
	}
}

// State only and listed in servers.toml: one line, the entry gone.
func TestLogoutStateWithoutAccountListed(t *testing.T) {
	const addr = "wss://chat.example/ws"
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(sd, addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "cfg")
	if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Removed the local state for wss://chat.example/ws; no account or token was stored for it.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(dir); err == nil {
		t.Error("the server's state directory is still there")
	}
	if c, err := config.Load(cfg); err != nil || len(c.Servers) != 0 {
		t.Errorf("servers.toml: %+v %v", c, err)
	}
}

// N10: a guest the server gave no token (decision D1) is stored as an
// account without one: logout says so, and nothing about a token that
// stays valid on the server.
func TestN10_LogoutGuestWithoutToken(t *testing.T) {
	const addr = "wss://chat.example/ws"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "guest", UserID: "guest-1"})
	cfg := filepath.Join(t.TempDir(), "cfg")
	if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Removed the local guest account and state for wss://chat.example/ws; no token was stored for it.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(filepath.Dir(path)); err == nil {
		t.Error("the server's state directory is still there")
	}
	if c, err := config.Load(cfg); err != nil || len(c.Servers) != 0 {
		t.Errorf("servers.toml: %+v %v", c, err)
	}
}

// N10: what logout says of a guest account, by the account file, the lock
// and how far the removal gets (docs/DESIGN.md §7.5).
func TestN10_LogoutGuestCases(t *testing.T) {
	const addr = "wss://chat.example/ws"
	const tokenLines = "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	const guestLine = "Removed the local guest account and state for wss://chat.example/ws; no token was stored for it.\n"
	guest := auth.Account{Scheme: "guest", UserID: "guest-1"}
	for _, tc := range []struct {
		name   string
		acct   auth.Account
		file   string      // written over account.json; "": as saved
		mode   os.FileMode // of account.json; 0: as saved
		yes    bool        // --yes with the lock free
		forced bool        // --yes past a held lock
		stuck  bool        // the directory can't be removed whole
		fixed  bool        // the account file can't be removed
		cfgRO  bool        // servers.toml can't be changed
		code   int
		stdout string
		stderr string // a part of it; "": empty
	}{
		{name: "guest with a token", acct: auth.Account{Scheme: "guest", Token: "t"}, stdout: tokenLines},
		{name: "garbage", acct: guest, file: "\x00garbage", stdout: tokenLines},
		{name: "newer version", acct: guest, file: `{"version":2,"address":"wss://chat.example/ws","scheme":"guest"}`, stdout: tokenLines},
		{name: "another address", acct: guest, file: `{"version":1,"address":"wss://other.example/ws","scheme":"guest"}`, stdout: tokenLines},
		{name: "unreadable", acct: guest, mode: 0o644, stdout: tokenLines},
		{name: "--yes with the lock free", acct: guest, yes: true, stdout: guestLine},
		{name: "forced", acct: guest, forced: true, stdout: tokenLines},
		{name: "stuck", acct: guest, stuck: true, code: 1, stderr: "logout: "},
		{name: "stuck with a token", acct: auth.Account{Scheme: "guest", Token: "t"}, stuck: true, code: 1, stdout: tokenLines, stderr: "logout: "},
		{name: "forced and stuck", acct: guest, forced: true, stuck: true, code: 1, stdout: tokenLines, stderr: "logout: "},
		{name: "account file stays", acct: guest, fixed: true, code: 1, stderr: "directory not empty"},
		{name: "forced, account file stays", acct: guest, forced: true, fixed: true, code: 1, stderr: "directory not empty"},
		{name: "servers.toml stays", acct: guest, cfgRO: true, code: 1, stdout: guestLine, stderr: "logout: could not remove the server from servers.toml: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if os.Geteuid() == 0 && (tc.stuck || tc.cfgRO) {
				t.Skip("root writes a read-only directory")
			}
			sd, path := storeAccount(t, addr, tc.acct)
			dir := filepath.Dir(path)
			cfg := filepath.Join(t.TempDir(), "cfg")
			if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
				t.Fatal(err)
			}
			if tc.file != "" {
				mustWriteFile(t, path, []byte(tc.file), 0o600)
			}
			if tc.mode != 0 {
				mustChmod(t, path, tc.mode)
			}
			args := []string{addr}
			if tc.yes {
				args = []string{"--yes", addr}
			}
			if tc.forced {
				l, ok, err := persist.TryLock(filepath.Join(dir, auth.LockFile))
				if !ok || err != nil {
					t.Fatal(ok, err)
				}
				defer l.Unlock()
				args = []string{"--yes", addr}
			}
			if tc.stuck {
				sub := filepath.Join(dir, "stuck")
				mustMkdir(t, sub, 0o700)
				mustWriteFile(t, filepath.Join(sub, "x"), nil, 0o600)
				mustChmod(t, sub, 0o500)
				restoreMode(t, sub, 0o700)
			}
			if tc.fixed {
				// A directory with a file in it, in the account file's place:
				// it does not read, and its removal fails. (A read-only
				// server directory is refused before Remove.)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				mustMkdir(t, path, 0o700)
				mustWriteFile(t, filepath.Join(path, "x"), nil, 0o600)
			}
			if tc.cfgRO {
				mustChmod(t, cfg, 0o500)
				restoreMode(t, cfg, 0o700)
			}
			code, stdout, stderr := logoutRun(t, cfg, sd, false, "", args...)
			if code != tc.code || !strings.Contains(stderr, tc.stderr) || tc.stderr == "" && stderr != "" {
				t.Errorf("exit %d: %s", code, stderr)
			}
			if stdout != tc.stdout {
				t.Errorf("stdout:\n%s\nwant:\n%s", stdout, tc.stdout)
			}
			_, err := os.Lstat(path)
			if tc.fixed != (err == nil) {
				t.Errorf("account file: %v", err)
			}
		})
	}
}

// logout --help says what is printed for a guest without a token.
func TestLogoutHelpGuest(t *testing.T) {
	code, _, stderr := logoutRun(t, t.TempDir(), t.TempDir(), false, "", "--help")
	want := "For a guest account stored without a token, it says that no token\nwas stored."
	if code != 0 || !strings.Contains(stderr, want) {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

// docs/DESIGN.md §7.5: when another process holds the token lock, logout
// asks; without a terminal it refuses unless --yes.
func TestLogoutAsksWhenBusy(t *testing.T) {
	const addr = "wss://chat.example/"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	cfg := filepath.Join(t.TempDir(), "cfg")
	l, ok, err := persist.TryLock(filepath.Join(filepath.Dir(path), auth.LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	if code, _, stderr := logoutRun(t, cfg, sd, false, "", addr); code != 1 || !strings.Contains(stderr, "--yes") {
		t.Errorf("non-interactive: exit %d: %s", code, stderr)
	}
	if code, _, stderr := logoutRun(t, cfg, sd, true, "n\n", addr); code != 1 || !strings.Contains(stderr, "Log out anyway? [y/N]") || !strings.Contains(stderr, "nothing removed") {
		t.Errorf("answered no: exit %d: %s", code, stderr)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("removed after no")
	}
	// Forced past the lock, the account file was removed: N10's lines.
	want := "Removed the local token and state for wss://chat.example/.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	if code, stdout, stderr := logoutRun(t, cfg, sd, true, "y\n", addr); code != 0 || stdout != want {
		t.Errorf("answered yes: exit %d: %s%s", code, stdout, stderr)
	}
	sd, path = storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	l2, ok, err := persist.TryLock(filepath.Join(filepath.Dir(path), auth.LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l2.Unlock()
	if code, stdout, stderr := logoutRun(t, cfg, sd, false, "", "--yes", addr); code != 0 || stdout != want {
		t.Errorf("--yes: exit %d: %s%s", code, stdout, stderr)
	}
}

// N10: forced past a running sign-in, logout can't tell that no token was
// saved before the directory went, so it says the token stays valid.
func TestLogoutForcedPastSignInStateOnly(t *testing.T) {
	const addr = "wss://chat.example/ws"
	sd := filepath.Join(t.TempDir(), "state")
	dir, err := persist.EnsureServerDir(sd, addr)
	if err != nil {
		t.Fatal(err)
	}
	l, ok, err := persist.TryLock(filepath.Join(dir, auth.LockFile))
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer l.Unlock()
	code, stdout, stderr := logoutRun(t, filepath.Join(t.TempDir(), "cfg"), sd, false, "", "--yes", addr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
}

// State only, and servers.toml can't be changed: the state line, then the
// servers.toml error, exit 1.
func TestLogoutStateWithoutAccountListUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory")
	}
	const addr = "wss://chat.example/ws"
	sd := filepath.Join(t.TempDir(), "state")
	if _, err := persist.EnsureServerDir(sd, addr); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "cfg")
	if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
		t.Fatal(err)
	}
	mustChmod(t, cfg, 0o500)
	restoreMode(t, cfg, 0o700)
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 1 || !strings.Contains(stderr, "logout: could not remove the server from servers.toml") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	want := "Removed the local state for wss://chat.example/ws; no account or token was stored for it.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
}

// docs/DESIGN.md §7.5: a sign-in that takes the token lock after logout
// found it free is told of by store.Remove, and nothing is removed.
func TestLogoutLockRace(t *testing.T) {
	const addr = "wss://chat.example/"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	account, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(filepath.Dir(path), auth.LockFile)
	cfg := filepath.Join(t.TempDir(), "cfg")

	// With one processor the sign-in rarely runs between logout's check and
	// its removal, and can miss for the whole run.
	procs := runtime.GOMAXPROCS(0)
	runtime.GOMAXPROCS(max(procs, 2))
	defer runtime.GOMAXPROCS(procs)

	// The sign-in: it takes and releases the token lock. It opens only a
	// lock file that is there, as one it created while logout removes the
	// directory would make that removal fail.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(stop)
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			f, err := os.OpenFile(lock, os.O_RDWR, 0)
			if err == nil {
				if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
					time.Sleep(20 * time.Microsecond)
				}
				_ = f.Close() // releases the lock
			}
			time.Sleep(20 * time.Microsecond)
		}
	})

	const (
		race = "logout: another apron-tui process is signing in to wss://chat.example/; run again, or with --yes\n"
		busy = "logout: another apron-tui process is signing in to wss://chat.example/; run again with --yes to log out anyway\n"
		done = "Removed the local token and state for wss://chat.example/.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	)
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		// Put back what a logout that worked removed.
		if _, err := os.Lstat(path); err != nil {
			if _, err := persist.EnsureServerDir(sd, addr); err != nil {
				t.Fatal(err)
			}
			for p, b := range map[string][]byte{path: account, lock: nil} {
				if err := persist.WritePrivate(p, b); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
		switch {
		case code == 0 && stdout == done && stderr == "":
		case code == 1 && stdout == "" && stderr == busy:
		case code == 1 && stdout == "" && stderr == race:
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, account) {
				t.Errorf("the account file changed: %q %v", got, err)
			}
			if c, err := config.Load(cfg); err != nil || len(c.Servers) != 1 {
				t.Errorf("servers.toml: %+v %v", c, err)
			}
			return
		default:
			t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
		}
	}
	t.Fatal("no sign-in took the lock between logout's check and its removal")
}

// N10: when the account file went but servers.toml can't be changed,
// logout says both that the token is gone and the error.
func TestLogoutAccountListUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory")
	}
	const addr = "wss://chat.example/ws"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	cfg := filepath.Join(t.TempDir(), "cfg")
	if err := config.WriteServers(cfg, []config.Server{{Address: addr}}); err != nil {
		t.Fatal(err)
	}
	mustChmod(t, cfg, 0o500)
	restoreMode(t, cfg, 0o700)
	code, stdout, stderr := logoutRun(t, cfg, sd, false, "", addr)
	if code != 1 || !strings.Contains(stderr, "logout: could not remove the server from servers.toml: ") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	want := "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(path); err == nil {
		t.Error("the account file is still there")
	}
	if c, err := config.Load(cfg); err != nil || len(c.Servers) != 1 {
		t.Errorf("servers.toml: %+v %v", c, err)
	}
}

// N10: when the account file went but the rest of the state could not,
// logout still says the token stays valid on the server, then the error.
func TestLogoutAccountGoneStateStays(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes from a read-only directory")
	}
	const addr = "wss://chat.example/ws"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	sub := filepath.Join(filepath.Dir(path), "stuck")
	mustMkdir(t, sub, 0o700)
	mustWriteFile(t, filepath.Join(sub, "x"), nil, 0o600)
	mustChmod(t, sub, 0o500)
	restoreMode(t, sub, 0o700)
	code, stdout, stderr := logoutRun(t, filepath.Join(t.TempDir(), "cfg"), sd, false, "", addr)
	if code != 1 || !strings.Contains(stderr, "logout: ") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	want := "Removed the local token and state for wss://chat.example/ws.\nThe server was not told: the token stays valid there. To end it, use what the server offers.\n"
	if stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if _, err := os.Lstat(path); err == nil {
		t.Error("the account file is still there")
	}
}

func TestLogoutArgs(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "cfg")
	sd := filepath.Join(t.TempDir(), "state")
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "servers.toml lists none"},
		{[]string{"a", "b"}, 2, "unexpected argument b"},
		{[]string{"https://x/"}, 2, "wss://"},
		{[]string{"--nope"}, 2, ""},
		{[]string{"--help"}, 0, "local only"},
	} {
		if code, _, stderr := logoutRun(t, cfg, sd, false, "", tt.args...); code != tt.code || !strings.Contains(stderr, tt.want) {
			t.Errorf("%v: exit %d: %s", tt.args, code, stderr)
		}
	}
	// The one server of servers.toml is the default.
	// With no account stored, the entry alone goes.
	if err := config.WriteServers(cfg, []config.Server{{Address: "chat.example"}}); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := logoutRun(t, cfg, sd, false, ""); code != 0 || !strings.Contains(stdout, "Removed wss://chat.example/ from the server list; no token or state was stored") {
		t.Errorf("default address: exit %d: %s%s", code, stdout, stderr)
	}
	if c, _ := config.Load(cfg); len(c.Servers) != 0 {
		t.Errorf("servers.toml: %+v", c)
	}
}

// V-S-7: logout refuses a config directory that others can write.
func TestLogoutUnsafeConfig(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "cfg")
	mustMkdir(t, cfg, 0o700)
	mustChmod(t, cfg, 0o777)
	if code, _, stderr := logoutRun(t, cfg, t.TempDir(), false, "", "chat.example"); code != 1 || !strings.Contains(stderr, cfg) {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestRunDispatchesLogout(t *testing.T) {
	var o, e bytes.Buffer
	if code := run(t.Context(), []string{"logout", "--help"}, &o, &e); code != 0 || !strings.Contains(e.String(), "usage: apron-tui logout") {
		t.Errorf("exit %d: %s", code, e.String())
	}
}

// logout refuses, by path, a lock file it cannot check, rather than going
// on as if no sign-in were running.
func TestLogoutUnsafeLockFile(t *testing.T) {
	const addr = "wss://chat.example/"
	sd, path := storeAccount(t, addr, auth.Account{Scheme: "token", Token: "t"})
	lock := filepath.Join(filepath.Dir(path), auth.LockFile)
	mustChmod(t, lock, 0o644)
	code, _, stderr := logoutRun(t, filepath.Join(t.TempDir(), "cfg"), sd, false, "", "--yes", addr)
	if code != 1 || !strings.Contains(stderr, lock) {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("the account was removed")
	}
}

// N48: --name goes with a token too, as with an invite (§3.2, B.3).
func TestN48_TokenSignInSendsName(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{stdin: "invite\n"}, "--token-stdin", "--name", "Ada", srv.URL)
	c := srv.Accept()
	c.SendServer(tokenTailServer)
	a := c.Expect("auth")
	if !bytes.Contains(a.Params, []byte(`"name":"Ada"`)) || !bytes.Contains(a.Params, []byte(`"token":"invite"`)) {
		t.Errorf("auth %s", a.Params)
	}
	r.cancel()
	r.wait(t)
}

// A token of exactly the limit, with a CRLF, is read whole.
func TestReadTokenAtLimit(t *testing.T) {
	tok := strings.Repeat("x", maxToken)
	for _, end := range []string{"", "\n", "\r\n"} {
		got, err := readToken(strings.NewReader(tok + end))
		if err != nil || got != tok {
			t.Errorf("end %q: %d bytes, %v", end, len(got), err)
		}
	}
	if _, err := readToken(strings.NewReader(tok + "y\n")); err == nil {
		t.Error("a token over the limit was read")
	}
}

// N49: a session for one run that gets a new token says it is not stored,
// and $APRON_TOKEN says that it is used.
func TestN49_EphemeralNewTokenWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{env: map[string]string{"APRON_TOKEN": "X"}}, srv.URL)
	signInToken(t, srv.Accept(), "X", "ada", "X2")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	for _, sub := range []string{
		"tail: signing in with $APRON_TOKEN for this run; a stored account is not used",
		"tail: warning: the server issued a new token; it is kept for this run only\ntail: --save stores it for later runs",
	} {
		if !strings.Contains(r.stderr.String(), sub) {
			t.Errorf("stderr lacks %q:\n%s", sub, r.stderr.String())
		}
	}
	if strings.Contains(r.stderr.String(), "X2") {
		t.Error("the token was printed")
	}
}

// The sign-in-again hint is only for a stored token account; a --save run
// that is denied gets none, and a run with a token needs no state dir.
func TestTailHintOnlyForStoredToken(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{}, "--token", "bad", "--save", srv.URL)
	c := srv.Accept()
	c.SendServer(tokenTailServer)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "no")
	r.wait(t)
	if strings.Contains(r.stderr.String(), "to sign in again") {
		t.Errorf("hint after --save: %s", r.stderr.String())
	}
}

func TestTailTokenNeedsNoStateDir(t *testing.T) {
	srv := fakeserver.Start(t)
	var o, e syncBuf
	env := tailEnv{
		configDir:  func() (string, error) { return filepath.Join(t.TempDir(), "cfg"), nil },
		stateDir:   func() (string, error) { return "", errors.New("no home") },
		newSession: client.New,
		now:        time.Now,
		loc:        time.UTC,
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() { done <- tailWith(ctx, env, []string{"--guest", srv.URL}, out.New(&o), out.New(&e)) }()
	c := srv.Accept()
	c.SendServer(tokenTailServer)
	c.Expect("auth")
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d: %s", code, e.String())
	}
}

// Two processes that add servers at once both get their entry in.
func TestConcurrentAddServer(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "cfg")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := addServer(cfg, fmt.Sprintf("wss://s%d.example/", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if c, _ := config.Load(cfg); len(c.Servers) != 8 {
		t.Errorf("servers.toml has %d entries, want 8", len(c.Servers))
	}
}

// logout without a config directory does not create one.
func TestLogoutCreatesNoConfigDir(t *testing.T) {
	const addr = "wss://chat.example/"
	sd, _ := storeAccount(t, addr, auth.Account{Scheme: "guest"})
	cfg := filepath.Join(t.TempDir(), "cfg")
	if code, _, stderr := logoutRun(t, cfg, sd, false, "", addr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(cfg); err == nil {
		t.Error("the config directory was created")
	}
}

// N49, docs/DESIGN.md §7.6, §7.7: after a refused save (a newer account
// file, another user's account, a lock lost to a logout) the credentials
// are kept for this run only. The next rotation warns again, without the
// --save hint. Found by the code review of
// fix/stored-signin-newer-account.
func TestN49_RefusedSaveNoSaveHint(t *testing.T) {
	const unsaved = "tail: warning: the new token could not be saved"
	// newer: a newer build writes the file while the sign-in is in flight.
	newer := func(path string) error { return persist.WritePrivate(path, []byte(`{"version":2}`)) }
	// loggedOut: a logout removes the directory, and its lock, meanwhile.
	loggedOut := func(path string) error { return os.RemoveAll(filepath.Dir(path)) }
	ada := auth.Account{Scheme: "token", Token: "t1", UserID: "ada"}
	for _, tc := range []struct {
		name     string
		stored   auth.Account
		given    bool                    // --token-stdin --save; else the stored account
		inFlight func(path string) error // run before the auth reply; may be nil
		warning  string                  // of the refused save
	}{
		{"stored token", ada, false, newer, unsaved},
		{"stored guest", auth.Account{Scheme: "guest", UserID: "ada"}, false, newer, unsaved},
		{"--save", ada, true, newer, unsaved},
		{"stored token, lock lost", ada, false, loggedOut, unsaved},
		{"--save, lock lost", ada, true, loggedOut, unsaved},
		{"--save over another user's account", auth.Account{Scheme: "token", Token: "b1", UserID: "bob"}, true, nil,
			"tail: warning: not saved: the stored account of this server is bob's"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, tc.stored)
			opts, args := tailOpts{stateDir: sd}, []string{srv.URL}
			if tc.given {
				opts.stdin, args = "t1\n", []string{"--token-stdin", "--save", srv.URL}
			}
			r := startTailWith(t, opts, args...)
			c := srv.Accept()
			c.SendServer(`{"apron":11,"auth":["token"],"signup":["guest"],"capabilities":["rooms"],"title":"Fake Chat"}`)
			a := c.Expect("auth")
			if tc.inFlight != nil {
				if err := tc.inFlight(path); err != nil {
					t.Fatal(err)
				}
			}
			c.Reply(a.ID, `{"you":{"user_id":"ada","name":"ada"},"token":"t2"}`)
			c.Reply(c.Expect("room_list").ID, `{"joined":[]}`)
			waitFor(t, r.stderr, tc.warning)
			waitFor(t, r.stderr, "tail: live")
			c.Close()
			signInToken(t, srv.Accept(), "t2", "ada", "t3")
			waitFor(t, r.stderr, "tail: warning: the server issued a new token; it is kept for this run only\n")
			r.cancel()
			r.wait(t)
			if got := r.stderr.String(); strings.Contains(got, "--save stores it") {
				t.Errorf("the --save hint after a refused save:\n%s", got)
			}
		})
	}
}

// N11, N49: apron-go/10 sends the token it was given back in every result
// (observed 2026-12-02). That is not a new token: no warning.
func TestN49_EphemeralSameTokenNoWarning(t *testing.T) {
	srv := fakeserver.Start(t)
	r := startTailWith(t, tailOpts{env: map[string]string{"APRON_TOKEN": "X"}}, srv.URL)
	signInToken(t, srv.Accept(), "X", "ada", "X")
	waitFor(t, r.stderr, "tail: live")
	r.cancel()
	r.wait(t)
	if strings.Contains(r.stderr.String(), "new token") {
		t.Errorf("a warning for the same token:\n%s", r.stderr.String())
	}
}

// unreadableAccount breaks the account file at path in the way named:
// "invalid" (not an account file), "mode" (0644), "large" (over the
// size limit), or "symlink" (a link to a
// good file elsewhere, which it returns). The file was a good one of bob's.
func unreadableAccount(t *testing.T, path, how string) (target string) {
	t.Helper()
	switch how {
	case "invalid":
		if err := persist.WritePrivate(path, []byte(`{"version":1,"scheme":"tok`)); err != nil {
			t.Fatal(err)
		}
	case "mode":
		mustChmod(t, path, 0o644)
	case "large":
		if err := persist.WritePrivate(path, bytes.Repeat([]byte(" "), 65<<10)); err != nil {
			t.Fatal(err)
		}
	case "symlink":
		target = filepath.Join(t.TempDir(), "elsewhere.json")
		if err := os.Rename(path, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown case %q", how)
	}
	return target
}

// waitRefused waits for tail to exit and fails the test if it reached the
// server first.
func waitRefused(t *testing.T, srv *fakeserver.Server, r *tailRun) int {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case c := <-r.code:
			if srv.Hits() != 0 {
				t.Errorf("tail connected before it refused")
			}
			return c
		case <-deadline:
			t.Fatal("tail did not exit")
		case <-time.After(10 * time.Millisecond):
			if srv.Hits() != 0 {
				r.cancel()
				t.Fatalf("tail connected before it refused; stderr: %s", r.stderr.String())
			}
		}
	}
}

// BACKLOG "tail --save writes over an account file it cannot read":
// without --replace, tail --save refuses an account file that does not
// read before connecting, as login does, names it, says how to get past
// it, and leaves it as it is.
func TestTailSaveRefusesUnreadableAccount(t *testing.T) {
	for _, how := range []string{"invalid", "mode", "large", "symlink"} {
		t.Run(how, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
			target := unreadableAccount(t, path, how)
			before, _ := os.ReadFile(path)
			r := startTailWith(t, tailOpts{stateDir: sd}, "--token", "adas", "--save", srv.URL)
			code := waitRefused(t, srv, r)
			e := r.stderr.String()
			if code != 1 || !strings.Contains(e, path) || !strings.Contains(e, "\ntail: --save --replace writes over it\n") {
				t.Errorf("exit %d: %s", code, e)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Errorf("the account file changed: %s", after)
			}
			if target != "" {
				if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
					t.Errorf("the link was replaced: %v", err)
				}
			}
		})
	}
	// A server directory that is unsafe is refused before connecting, with
	// or without --replace, and without the hint: --replace cannot help.
	for _, args := range [][]string{{"--save"}, {"--save", "--replace"}} {
		t.Run("dir "+strings.Join(args, " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
			dir := filepath.Dir(path)
			mustChmod(t, dir, 0o755)
			r := startTailWith(t, tailOpts{stateDir: sd}, append([]string{"--token", "adas"}, append(args, srv.URL)...)...)
			code := waitRefused(t, srv, r)
			if e := r.stderr.String(); code != 1 || !strings.Contains(e, dir) || strings.Contains(e, "writes over it") {
				t.Errorf("exit %d: %s", code, e)
			}
		})
	}
}

// --replace writes over an account file that does not read (never a
// newer one: TestTailNewerAccountFile), and over a link, never the file
// it points to.
func TestTailSaveReplaceWritesOverUnreadable(t *testing.T) {
	for _, how := range []string{"invalid", "mode", "large", "symlink"} {
		t.Run(how, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
			target := unreadableAccount(t, path, how)
			var targetBefore []byte
			if target != "" {
				targetBefore, _ = os.ReadFile(target)
			}
			r := startTailWith(t, tailOpts{stateDir: sd}, "--token", "adas", "--save", "--replace", srv.URL)
			signInToken(t, srv.Accept(), "adas", "ada", "")
			waitFor(t, r.stderr, "tail: live")
			r.cancel()
			if code := r.wait(t); code != 0 {
				t.Errorf("exit %d: %s", code, r.stderr.String())
			}
			a, ok, err := auth.NewStore(sd).Load(srv.URL)
			if !ok || err != nil || a.UserID != "ada" || a.Token != "adas" {
				t.Errorf("stored %+v %v %v", a, ok, err)
			}
			if target != "" {
				if b, _ := os.ReadFile(target); !bytes.Equal(b, targetBefore) {
					t.Errorf("the link's target changed: %s", b)
				}
			}
		})
	}
}

// BACKLOG "tail --save refuses to replace a stored guest without a token":
// tail --save follows login (D1, replaceable): a stored guest without a
// token is replaced without --replace, and its passkey note goes with it
// (N59); a stored guest with a token is still kept.
func TestTailSaveReplacesTokenlessGuest(t *testing.T) {
	t.Run("tokenless", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "guest", UserID: "guest_1", Passkey: true})
		r := startTailWith(t, tailOpts{stateDir: sd}, "--token", "adas", "--save", srv.URL)
		signInToken(t, srv.Accept(), "adas", "ada", "")
		waitFor(t, r.stderr, "tail: live")
		r.cancel()
		r.wait(t)
		e := r.stderr.String()
		if strings.Contains(e, "not saved") || strings.Contains(e, "--replace") || !strings.Contains(e, "tail: stored the account for "+srv.URL) {
			t.Errorf("stderr: %s", e)
		}
		a, ok, err := auth.NewStore(sd).Load(srv.URL)
		if !ok || err != nil || a.UserID != "ada" || a.Scheme != "token" || a.Token != "adas" || a.Passkey {
			t.Errorf("stored %+v %v %v", a, ok, err)
		}
	})
	t.Run("tokenless with --replace", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, _ := storeAccount(t, srv.URL, auth.Account{Scheme: "guest", UserID: "guest_1"})
		r := startTailWith(t, tailOpts{stateDir: sd}, "--token", "adas", "--save", "--replace", srv.URL)
		signInToken(t, srv.Accept(), "adas", "ada", "")
		waitFor(t, r.stderr, "tail: live")
		r.cancel()
		r.wait(t)
		if a, ok, err := auth.NewStore(sd).Load(srv.URL); !ok || err != nil || a.UserID != "ada" || a.Token != "adas" {
			t.Errorf("stored %+v %v %v", a, ok, err)
		}
	})
	t.Run("with token", func(t *testing.T) {
		srv := fakeserver.Start(t)
		sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "g1", UserID: "guest_1"})
		before, _ := os.ReadFile(path)
		r := startTailWith(t, tailOpts{stateDir: sd}, "--token", "adas", "--save", srv.URL)
		signInToken(t, srv.Accept(), "adas", "ada", "")
		waitFor(t, r.stderr, "tail: live")
		r.cancel()
		r.wait(t)
		if !strings.Contains(r.stderr.String(), "not saved: the stored account of this server is guest_1's") {
			t.Errorf("stderr: %s", r.stderr.String())
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
			t.Error("the guest's account changed")
		}
	})
}

// An account.json that is a directory cannot be written over (the save
// renames a file onto it): tail --save refuses it before connecting, with
// or without --replace, and without the hint that --replace would help
// (found by the second code review of this fix).
func TestTailSaveRefusesAccountDirectory(t *testing.T) {
	for _, args := range [][]string{{"--save"}, {"--save", "--replace"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd, path := storeAccount(t, srv.URL, auth.Account{Scheme: "token", Token: "bobs", UserID: "bob"})
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			mustMkdir(t, path, 0o700)
			r := startTailWith(t, tailOpts{stateDir: sd}, append([]string{"--token", "adas"}, append(args, srv.URL)...)...)
			code := waitRefused(t, srv, r)
			if e := r.stderr.String(); code != 1 || !strings.Contains(e, path) || strings.Contains(e, "writes over it") {
				t.Errorf("exit %d: %s", code, e)
			}
		})
	}
}
