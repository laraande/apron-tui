package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/ui"
)

// uiRun records what the UI was started with.
type uiRun struct {
	called  bool
	servers []ui.Server
	opts    ui.Options
	cfgs    []client.Config
}

func uiTestEnv(t *testing.T, servers, settings string, stateDir string, env map[string]string, r *uiRun, runErr error) uiEnv {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if servers != "" {
		if err := os.WriteFile(filepath.Join(dir, config.ServersFile), []byte(servers), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if settings != "" {
		if err := os.WriteFile(filepath.Join(dir, config.ConfigFile), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if stateDir == "" {
		stateDir = filepath.Join(t.TempDir(), "state")
	}
	return uiEnv{
		terminal:  func(io.Writer) bool { return true },
		configDir: func() (string, error) { return dir, nil },
		stateDir:  func() (string, error) { return stateDir, nil },
		getenv:    func(k string) string { return env[k] },
		newSession: func(c client.Config) (*client.Session, error) {
			r.cfgs = append(r.cfgs, c)
			return client.New(c)
		},
		run: func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, o ui.Options) error {
			r.called, r.servers, r.opts = true, s, o
			return runErr
		},
	}
}

func uiTest(t *testing.T, env uiEnv) (int, string) {
	t.Helper()
	var o, e bytes.Buffer
	code := uiWith(t.Context(), env, out.New(&o), out.New(&e), &o)
	return code, e.String()
}

func TestUINeedsTerminal(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "", "", nil, &r, nil)
	env.terminal = func(io.Writer) bool { return false }
	code, stderr := uiTest(t, env)
	if code != 1 || r.called || !strings.Contains(stderr, "needs a terminal") {
		t.Errorf("code %d, ran %v, stderr %q", code, r.called, stderr)
	}
}

// No servers: the UI opens on the welcome screen; the state directory is
// not needed.
func TestUINoServers(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.stateDir = func() (string, error) { return "", errors.New("no state dir") }
	if code, stderr := uiTest(t, env); code != 0 || !r.called || len(r.servers) != 0 {
		t.Errorf("code %d, ran %v, servers %v, stderr %q", code, r.called, r.servers, stderr)
	}
	if r.opts.Prefs == nil || r.opts.Prefs.Found {
		t.Errorf("prefs %+v, want no file", r.opts.Prefs)
	}
	if r.opts.Accounts == nil || r.opts.Accounts.SignIn == nil || r.opts.Accounts.Connect == nil {
		t.Errorf("no sign-in from the UI: %+v", r.opts.Accounts)
	}
	if r.opts.Restored == nil {
		t.Error("no Restored callback")
	}
	if r.opts.Files == nil || r.opts.Files.Open == nil {
		t.Error("nothing opens a file for /upload")
	}
	if r.opts.Prefs, r.opts.Accounts, r.opts.Restored, r.opts.Files = nil, nil, nil, nil; r.opts != (ui.Options{Status: true, Version: versionText()}) {
		t.Errorf("opts %+v", r.opts)
	}
}

// A server with a stored account gets a session that starts at the newest
// page; one without shows as signed out (no session).
func TestUIServers(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n[[server]]\naddress = \"wss://B.example:443/\"\n", "", sd,
		map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	if len(r.servers) != 2 || r.servers[0].Address != "wss://a.example/" || r.servers[0].Session == nil ||
		r.servers[1].Address != "wss://b.example/" || r.servers[1].Session != nil {
		t.Fatalf("servers %+v", r.servers)
	}
	c := r.cfgs[0]
	if len(r.cfgs) != 1 || c.Start != client.StartNewest || c.Rebuild != client.StartNewest || c.PageCap == nil || c.PageCap("r") != 5 ||
		c.OpenThreads || c.Credentials == nil || c.Credentials.Address() != "wss://a.example/" {
		t.Errorf("config %+v", c)
	}
	// B5 (decision 3): 20 pages for the room in view, 5 for any other.
	r.servers[0].Session.Watch("r")
	if c.PageCap("r") != 20 || c.PageCap("o") != 5 {
		t.Errorf("caps: in view %d, other %d", c.PageCap("r"), c.PageCap("o"))
	}
}

// C8, B5 (slice M2.4e3): each server's state directory, with ~ for the
// home directory, goes to the server panel, with an account stored or
// not; as for one the UI's sign-in connects (uiAccounts.connect).
func TestUIServerFiles(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n[[server]]\naddress = \"b.example\"\n", "", sd, nil, &r, nil)
	env.home = func() (string, error) { return filepath.Dir(sd), nil }
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	base := filepath.Join("~", filepath.Base(sd), persist.ServersDir)
	for i, addr := range []string{"wss://a.example/", "wss://b.example/"} {
		if want := filepath.Join(base, persist.ServerKey(addr)); len(r.servers) != 2 || r.servers[i].Files != want {
			t.Errorf("%s: files %q, want %q", addr, r.servers[i].Files, want)
		}
	}
	a, _, sd2 := uiSignInAccounts(t, false)
	if got, want := a.connect("wss://c.example/", false).Files, persist.ServerDir(sd2, "wss://c.example/"); got != want {
		t.Errorf("connect: files %q, want %q", got, want)
	}
}

// N79: one server that cannot connect does not stop the UI. A ws://
// address of another machine (saved by login --insecure) waits for the
// UI's question (slice M2.3d2), a newer account file is refused
// (docs/DESIGN.md §7.7) and listed with why; the other servers open as
// usual. A second entry for the same address is dropped.
func TestN79_OneServerDoesNotStopTheUI(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	storeAccount2(t, sd, "ws://192.0.2.5/", auth.Account{Scheme: "token", Token: "L", UserID: "ada"})
	p := filepath.Join(persist.ServerDir(sd, "wss://c.example/"), auth.AccountFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := persist.WritePrivate(p, []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"ws://192.0.2.5/\"\n[[server]]\naddress = \"a.example\"\n"+
		"[[server]]\naddress = \"c.example\"\n[[server]]\naddress = \"wss://a.example:443\"\n", "", sd,
		map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	if len(r.servers) != 3 {
		t.Fatalf("servers %+v, want 3 (the duplicate dropped)", r.servers)
	}
	lan, a, c := r.servers[0], r.servers[1], r.servers[2]
	if lan.Session != nil || lan.Problem != "" || !lan.Ask {
		t.Errorf("ws:// server: %+v", lan)
	}
	if a.Session == nil || a.Problem != "" {
		t.Errorf("a.example: %+v", a)
	}
	if c.Session != nil || !strings.Contains(c.Problem, "newer") {
		t.Errorf("newer account file: %+v", c)
	}
	if len(r.cfgs) != 1 || r.cfgs[0].Insecure {
		t.Errorf("sessions %+v: want one, never insecure", r.cfgs)
	}
}

// N79: an entry of servers.toml that is not a valid address does not stop
// the UI either: it is listed, in file order, as written but for its query
// and its user name and password, not connected, with its problem, as
// check says it; an entry with no address as "(no address)". Entries shown
// alike are listed once. The others open as usual, and nothing is printed
// (docs/briefs/fix-invalid-server-entry.md, decided 2026-12-15).
//
// The second x entry and the second and third entries with no address
// check the dedupe; z's password holds a space, so the entry does not
// parse as a URL and its parts are cut without url.Parse.
func TestN79_InvalidEntryListed(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	entry := func(a string) string { return "[[server]]\naddress = \"" + a + "\"\n" }
	env := uiTestEnv(t, entry("https://x.example/ws?key=SECRET")+entry("a.example")+
		entry("https://x.example/ws?key=OTHER")+entry("wss://ann:PASSWORD@y.example")+
		entry("")+"[[server]]\n"+entry("  ")+entry("wss://ann:PASS WORD@z.example/ws?key=SECRET")+
		entry("apron:?server=wss://w.example/ws&token=SECRET"),
		"", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	code, stderr := uiTest(t, env)
	if code != 0 || stderr != "" || !r.called {
		t.Fatalf("code %d, stderr %q, UI run %v: want 0, nothing, the UI open", code, stderr, r.called)
	}
	want := []struct{ addr, problem string }{
		{"https://x.example/ws", "servers.toml: https://x.example/ws: " + addr.ErrScheme.Error()},
		{"wss://a.example/", ""},
		{"wss://…@y.example", "servers.toml: wss://…@y.example: " + addr.ErrUserinfo.Error()},
		{"(no address)", "servers.toml: an entry has no address"},
		{"wss://…@z.example/ws", "servers.toml: wss://…@z.example/ws: " + addr.ErrInvalid.Error()},
		// An Apron link (A.4): no server, and its token isn't shown.
		{"wss://apron:", "servers.toml: wss://apron:: " + addr.ErrScheme.Error()},
	}
	if len(r.servers) != len(want) {
		t.Fatalf("servers %+v, want %d", r.servers, len(want))
	}
	for i, w := range want {
		s := r.servers[i]
		if s.Address != w.addr || s.Problem != w.problem {
			t.Errorf("server %d: address %q, problem %q; want %q, %q", i, s.Address, s.Problem, w.addr, w.problem)
		}
		for _, secret := range []string{"SECRET", "OTHER", "PASS", "ann"} {
			if strings.Contains(s.Address+s.Problem, secret) {
				t.Errorf("server %d shows %q: %+v", i, secret, s)
			}
		}
		if w.problem == "" {
			continue
		}
		if s.Session != nil || s.Ask || s.State != nil || s.ReadLog != nil || s.Files != "" {
			t.Errorf("%q: %+v: want no session, question, state, read log or files", w.addr, s)
		}
	}
	if r.servers[1].Session == nil {
		t.Errorf("a.example: no session")
	}
	if len(r.cfgs) != 1 || r.cfgs[0].Address != "wss://a.example/" {
		t.Errorf("sessions %+v: want a.example's alone", r.cfgs)
	}
	ents, err := os.ReadDir(filepath.Join(sd, persist.ServersDir))
	if err != nil || len(ents) != 1 {
		t.Errorf("state directories %v (%v): want a.example's alone", ents, err)
	}
}

// N79: a bad entry never takes a valid server's row: the valid entry
// opens, in either order, and the bad one is listed beside it, shown
// with …@ for its user name (found by the reviews of the N79 fix).
func TestN79_BadEntryDoesNotHideAServer(t *testing.T) {
	entry := func(a string) string { return "[[server]]\naddress = \"" + a + "\"\n" }
	for _, servers := range []string{
		entry("wss://ann:pw@a.example/") + entry("a.example"),
		entry("a.example") + entry("wss://ann:pw@a.example/"),
		entry("wss://ann@a.example/") + entry("wss://a.example/") + entry("https://x.example/"),
	} {
		sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
		var r uiRun
		code, stderr := uiTest(t, uiTestEnv(t, servers, "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil))
		if code != 0 || stderr != "" || !r.called {
			t.Fatalf("%q: code %d, stderr %q, UI run %v", servers, code, stderr, r.called)
		}
		// Both are rows: the bad one shown with …@ never equals the
		// valid address, so it neither hides nor takes its row.
		var valid, bad int
		for _, s := range r.servers {
			switch {
			case s.Address == "wss://a.example/" && s.Problem == "" && s.Session != nil:
				valid++
			case s.Address == "wss://…@a.example/" && s.Problem != "" && s.Session == nil:
				bad++
			}
		}
		if valid != 1 || bad != 1 {
			t.Errorf("%q: rows %+v: want a.example connected once, and the bad row beside it", servers, r.servers)
		}
		if len(r.cfgs) != 1 || r.cfgs[0].Address != "wss://a.example/" {
			t.Errorf("%q: sessions %+v: want a.example's", servers, r.cfgs)
		}
	}
}

// N79: an entry refused for its query alone is hidden, not shown as the
// address it would be without the query, so a valid entry of the same
// server is its own row.
func TestN79_QueryOnlyFaultIsHidden(t *testing.T) {
	entry := func(a string) string { return "[[server]]\naddress = \"" + a + "\"\n" }
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	servers := entry("wss://a.example/?key=SE\\tCRET") + entry("a.example")
	code, stderr := uiTest(t, uiTestEnv(t, servers, "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil))
	if code != 0 || stderr != "" || !r.called {
		t.Fatalf("code %d, stderr %q, UI run %v", code, stderr, r.called)
	}
	if len(r.servers) != 2 || r.servers[0].Address == r.servers[1].Address {
		t.Fatalf("servers %+v: want two rows with different addresses", r.servers)
	}
	var valid, bad int
	for _, s := range r.servers {
		switch {
		case s.Address == "wss://a.example/" && s.Problem == "" && s.Session != nil:
			valid++
		case s.Address == "(address hidden)" && s.Problem != "" && s.Session == nil:
			bad++
		}
		if strings.Contains(s.Problem, "SE") || strings.Contains(s.Address, "CRET") {
			t.Errorf("row %+v shows the secret", s)
		}
	}
	if valid != 1 || bad != 1 {
		t.Errorf("rows %+v: want a.example connected, and the bad row hidden", r.servers)
	}
}

// N79: with only bad entries the UI still opens, with their rows (F1:
// the file lists servers, so no welcome screen), and makes no state
// directory. Two entries both shown as "(address hidden)" are one row
// (F5), as two shown alike are.
func TestN79_OnlyBadEntriesOpenTheUI(t *testing.T) {
	entry := func(a string) string { return "[[server]]\naddress = \"" + a + "\"\n" }
	sd := filepath.Join(t.TempDir(), "state")
	var r uiRun
	env := uiTestEnv(t, entry("https://x.example/ws?key=SECRET")+entry("wss://ann:12#SECRET/x@y.example")+
		entry("")+entry("https://ann:123/SECRET@h.example/ws"), "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	code, stderr := uiTest(t, env)
	if code != 0 || stderr != "" || !r.called {
		t.Fatalf("code %d, stderr %q, UI run %v: want 0, nothing, the UI open", code, stderr, r.called)
	}
	want := []string{"https://x.example/ws", "(address hidden)", "(no address)"}
	if len(r.servers) != len(want) {
		t.Fatalf("servers %+v, want %q", r.servers, want)
	}
	for i, w := range want {
		s := r.servers[i]
		if s.Address != w || s.Problem == "" || strings.Contains(s.Problem, "SECRET") {
			t.Errorf("server %d: %+v, want %q with its problem and no secret", i, s, w)
		}
		if s.Session != nil || s.Ask || s.State != nil || s.ReadLog != nil || s.Files != "" {
			t.Errorf("%q: %+v: want no session, question, state, read log or files", w, s)
		}
	}
	if len(r.cfgs) != 0 {
		t.Errorf("sessions %+v, want none", r.cfgs)
	}
	if _, err := os.Stat(sd); !os.IsNotExist(err) {
		t.Errorf("state directory %s: %v, want none", sd, err)
	}
}

func TestUIOptions(t *testing.T) {
	for _, tc := range []struct {
		settings string
		env      map[string]string
		want     ui.Options
	}{
		{"", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Status: true}},
		{"ascii = true\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{ASCII: true, Status: true}},
		{"", map[string]string{"LANG": "C"}, ui.Options{ASCII: true, Status: true}},
		{"", nil, ui.Options{ASCII: true, Status: true}}, // no locale is C
		// The setting, when there, overrides the locale.
		{"ascii = false\n", nil, ui.Options{Status: true}},
		{"ascii = true\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{ASCII: true, Status: true}},
		{"", map[string]string{"LANG": "en_US.UTF-8", "NO_COLOR": "1"}, ui.Options{NoColor: true, Status: true}},
		// The attended times (docs/DESIGN.md §4.5).
		{"away_after = \"3s\"\nidle_after = \"2m\"\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{AwayAfter: 3 * time.Second, IdleAfter: 2 * time.Minute, Status: true}},
		// docs/DESIGN.md §8.11: the record by default (M2.2f4), the bell
		// when named; notify = [] turns both off. The banner (M4.5a):
		// "desktop" takes the terminal's sequence, "osc777" and "osc9"
		// force one, and neither says anything at the start (B18).
		{"notify = [\"status\", \"bell\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Status: true, Bell: true}},
		{"notify = [\"bell\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Bell: true}},
		{"notify = []\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{}},
		{"notify = [\"osc9\", \"osc777\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Banner: ui.BannerOptions{Forced: notify.OSC777}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "rex"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777}}},
		{"notify = [\"desktop\", \"osc9\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "Apple_Terminal"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Forced: notify.OSC9, NoAsk: true}}},
		// M4.5b, C12: $TMUX set wraps the banners; empty, as unset, not.
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "tmux", "TERM": "tmux-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Tmux: true}}},
		{"notify = [\"osc777\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM": "screen", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Forced: notify.OSC777, Tmux: true}}},
		// B9: a terminal known by TERM_PROGRAM that was started from tmux only
		// inherited $TMUX, unless TERM is tmux's or screen's.
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "rex", "TERM": "xterm-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "ghostty", "TERM": "xterm-ghostty", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "WezTerm", "TERM": "xterm-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC9}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "rex", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "rex", "TERM": "tmux-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777, Tmux: true}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "rex", "TERM": "screen-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777, Tmux: true}}},
		// Kitty and foot set no TERM_PROGRAM; Apple's is not one known by it.
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM": "xterm-kitty", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC99, Tmux: true}}},
		{"notify = [\"desktop\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM": "foot", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Desktop: true, Env: notify.OSC777, Tmux: true}}},
		{"notify = [\"osc9\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color", "TMUX": "/tmp/tmux-1000/default,1,0"}, ui.Options{Banner: ui.BannerOptions{Forced: notify.OSC9, NoAsk: true, Tmux: true}}},
		{"notify = [\"osc9\"]\n", map[string]string{"LANG": "en_US.UTF-8", "TMUX": ""}, ui.Options{Banner: ui.BannerOptions{Forced: notify.OSC9}}},
		// notify_about (as the web client's "Notify me about").
		{"notify_about = [\"joined\", \"mentions\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Status: true, NotifyAbout: client.WhyJoined | client.WhyMention}},
		{"notify = [\"bell\", \"osc9\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Bell: true, Banner: ui.BannerOptions{Forced: notify.OSC9}}},
	} {
		var r uiRun
		env := uiTestEnv(t, "", tc.settings, "", tc.env, &r, nil)
		code, stderr := uiTest(t, env)
		if r.opts.Prefs == nil {
			t.Errorf("%q: no Prefs", tc.settings)
		}
		r.opts.Prefs, r.opts.Accounts, r.opts.Restored, r.opts.Files = nil, nil, nil, nil // TestUIPrefs, TestUINoServers, TestUIReleasesHoldWhenTerminalRestored
		tc.want.Version = versionText()                                                   // TestVersionTextUses
		if code != 0 || r.opts != tc.want {
			t.Errorf("%q %v: code %d, opts %+v, want %+v, stderr %q", tc.settings, tc.env, code, r.opts, tc.want, stderr)
		}
	}
}

func TestUIErrors(t *testing.T) {
	for _, tc := range []struct {
		name, servers, settings, want string
		runErr                        error
	}{
		{"bad setting", "", "ascii = 3\n", "ascii must be true or false", nil},
		{"run fails", "", "", "boom \x1b[2J", errors.New("boom \x1b[2J")},
	} {
		var r uiRun
		env := uiTestEnv(t, tc.servers, tc.settings, "", nil, &r, tc.runErr)
		code, stderr := uiTest(t, env)
		want := strings.ReplaceAll(tc.want, "\x1b[2J", "")
		if code != 1 || !strings.Contains(stderr, want) || strings.Contains(stderr, "\x1b") {
			t.Errorf("%s: code %d, stderr %q", tc.name, code, stderr)
		}
	}
}

// Without a command, run opens the UI; through run on a buffer, that is
// not a terminal.
func TestRunNoCommandOpensUI(t *testing.T) {
	var o, e bytes.Buffer
	if code := run(t.Context(), nil, &o, &e); code != 1 || !strings.Contains(e.String(), "needs a terminal") {
		t.Errorf("code %d, stderr %q", code, e.String())
	}
}

// The Preferences overlay's view of config.toml (slice M2.2h1): the
// settings as the file sets them, the path with ~, and a recheck that
// reports a change and why a restart would fail, with the paths as shown.
func TestUIPrefs(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "idle_after = \"15m\"\nnotify_about = [\"mentions\"]\n", "", map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	dir, _ := env.configDir()
	env.home = func() (string, error) { return filepath.Dir(dir), nil }
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d: %s", code, stderr)
	}
	p := r.opts.Prefs
	if p == nil {
		t.Fatal("no Prefs")
	}
	if want := filepath.Join("~", "apron-tui", "config.toml"); p.Path != want || !p.Found || p.IdleAfter != 15*time.Minute ||
		p.AwayAfter != 0 || p.Notify != nil || p.ASCII != nil || len(p.NotifyAbout) != 1 || p.ReadAt.IsZero() {
		t.Errorf("prefs %+v, want path %s", *p, want)
	}
	if ch := p.Recheck(); ch != (ui.PrefsChange{}) {
		t.Errorf("unchanged: %+v", ch)
	}
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFile), []byte("idle_after = \"forever\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ch := p.Recheck()
	if !ch.Changed || ch.At.IsZero() || !strings.HasPrefix(ch.Err, "idle_after must be") || strings.Contains(ch.Err, dir) {
		t.Errorf("broken: %+v", ch)
	}
	// A home that is not above the directory: the path as it is.
	if err := os.Remove(filepath.Join(dir, config.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	env.home = func() (string, error) { return "/elsewhere", nil }
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d: %s", code, stderr)
	}
	if want := filepath.Join(dir, "config.toml"); r.opts.Prefs.Path != want {
		t.Errorf("path %q, want %q", r.opts.Prefs.Path, want)
	}
}

// A final state write that fails on exit is reported on stderr, once the
// UI has given the terminal back: the latest room and read positions are
// lost, and the user is told so (found by the #153 code review).
func TestUIReportsLostStateOnExit(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only directory")
	}
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	dir := persist.ServerDir(sd, "wss://a.example/")
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		if len(s) != 1 || s[0].State == nil {
			t.Fatalf("servers %+v", s)
		}
		restoreMode(t, dir, 0o700)
		mustChmod(t, dir, 0o500)                 // state.json cannot be written from now on
		r.cfgs[0].Saved.SetRead("ada", "g", 120) // as the session saves
		return nil
	}
	code, stderr := uiTest(t, env)
	if code != 0 || !strings.Contains(stderr, "the latest room and read positions were not saved") || !strings.Contains(stderr, "a.example") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("code %d, stderr %q: want one line that the state was not saved", code, stderr)
	}
}

// The address and the error in that line are sanitized: control bytes of
// an error do not reach stderr (security rules).
func TestUILostStateLineIsSanitized(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		st := s[0].State.(*uiState)
		st.write = func(string, []byte) error { return errors.New("disk \x1b[31mred\x07 \u202eflip") }
		st.SetRead("ada", "g", 120)
		return nil
	}
	code, stderr := uiTest(t, env)
	if code != 0 || !strings.Contains(stderr, "the latest room and read positions were not saved") || strings.Count(stderr, "\n") != 1 {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	for _, r := range stderr {
		if r == '\x1b' || r == '\x07' || r == '\u202e' {
			t.Errorf("raw control %q in %q", r, stderr)
		}
	}
}

// Each server with an account gets its read-state log, always on:
// reads.log in its log directory, mode 0600, starting with the server and
// the version, and the UI's Server and the session's Config share it
// (docs/CONFIGURATION.md, "Files").
func TestUIOpensReadLog(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		if len(s) != 1 || s[0].ReadLog == nil {
			t.Fatalf("servers %+v: want a read log", s)
		}
		s[0].ReadLog.Info("divider", "room", "g", "div", 7)
		return nil
	}
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d: %s", code, stderr)
	}
	p := filepath.Join(persist.LogDir(sd, "wss://a.example/"), debuglog.ReadsFileName)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"server":"wss://a.example/"`) || !strings.Contains(s, `"msg":"start"`) ||
		!strings.Contains(s, `"version":`) || !strings.Contains(s, `"msg":"divider"`) {
		t.Errorf("reads.log:\n%s", s)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(persist.LogDir(sd, "wss://a.example/"), debuglog.FileName)); err == nil {
		t.Error("debug.log written without --debug")
	}
}

// N96 (F6, D-M1): the UI's session saves and reads the read cursors,
// by user_id, in the server's saved state, the same one the shell keeps
// its room in.
func TestN96_UISessionGetsSavedReads(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		if len(s) != 1 || s[0].State == nil || len(r.cfgs) != 1 || r.cfgs[0].Saved == nil {
			t.Fatalf("servers %+v, configs %d", s, len(r.cfgs))
		}
		r.cfgs[0].Saved.SetRead("ada", "g", 120)
		if s[0].State.(*uiState).Reads("ada")["g"] != 120 {
			t.Error("the shell's state is not the session's")
		}
		if got := r.cfgs[0].Saved.Reads("ada"); got["g"] != 120 || len(got) != 1 {
			t.Errorf("ada's cursors %v, want g at 120", got)
		}
		if got := r.cfgs[0].Saved.Reads("eve"); len(got) != 0 {
			t.Errorf("eve's cursors %v, want none", got)
		}
		return nil
	}
	if code, stderr := uiTest(t, env); code != 0 {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}

// N79: how a refused entry shows (F2-F4), for each kind of refusal.
func TestN79_BadEntryShown(t *testing.T) {
	for _, tc := range []struct{ raw, shown string }{
		{"https://x.example/ws?key=S", "https://x.example/ws"},
		{"ann:pw@y.example/ws?k=S", "wss://…@y.example/ws"},
		{"wss://ann:pw@y.example/ws?k=S", "wss://…@y.example/ws"},
		{"wss://x.example/ws#frag", "wss://x.example/ws#…"},
		{"wss://x.example:99999/ws?k=S", "wss://x.example:99999/ws"},
		{"wss://a:b c@z.example/ws?k=S", "wss://…@z.example/ws"},
		{"  wss://x.example/%zz?k=S  ", "wss://x.example/%zz"},
		// No scheme, and :// later in the entry: wss:// is added as
		// addr.Normalize adds it, so the user name and password show as …@.
		{"ann:pw@x.example/ws?r=https://b", "wss://…@x.example/ws"},
		{"ann@x.example/ws#a://b", "wss://…@x.example/ws#…"},
		// An @ after the host in a query: only the query goes.
		{"https://x.example/ws?user=ann@mail.example&token=SECRET", "https://x.example/ws"},
		{"wss://x.example:99999/ws?k=pa@SECRET", "wss://x.example:99999/ws"},
		{"wss://x.example/ws#f?k=a@SECRET", "wss://x.example/ws#…"},
		// An @ left outside the query: it may end a user name or
		// password that a / or # cut short, so none is shown, whether
		// the part before it looks like a numeric port or not.
		{"wss://x.example/a@b/ws#f", "(address hidden)"},
		{"wss://ann:12#SE/CRET@y.example", "(address hidden)"},
		{"https://ann:123/SECRET@h.example/ws", "(address hidden)"},
		{"wss://ann#SECRET/x@y.example", "(address hidden)"},
		{"wss://ann:12/SECRET#x@y.example", "(address hidden)"},
		// A ? # or / in a password, or an @ in a query with no path:
		// which part is the host is not known, so none is shown.
		{"wss://ann:pa?SECRET@z.example/ws", "(address hidden)"},
		{"wss://ann:12#SECRET@y.example", "(address hidden)"},
		{"https://ann:p/SECRET@h.example/ws", "(address hidden)"},
		{"https://x.example?k=pa@SECRET", "(address hidden)"},
		{"https://x.example#f?k=a@SECRET", "(address hidden)"},
		// The same with a / after the ?: up to the first / there is no @.
		{"https://ann:12?SECRET/x@h.example", "(address hidden)"},
		{"https://ann?SECRET/x@h.example", "(address hidden)"},
		{"https://ann:12?x#/SECRET@h.example", "(address hidden)"},
		{"https://ann:pw@h.example?SECRET/x@y.example", "(address hidden)"},
		{"?k=SECRET/x@y.example", "(address hidden)"},
		// A # ends the authority, and the @ is in a query after it.
		{"https://ann:12#SECRET?x/y@h.example", "(address hidden)"},
		{"https://ann#SECRET?x/y@h.example", "(address hidden)"},
		{"ann:12#SECRET?x/y@h.example", "(address hidden)"},
		// With no @ after it, only the query goes.
		{"https://x.example?k=SECRET/x", "https://x.example"},
		// What follows a # may be a link's token: it shows as …, and an
		// empty one as the # alone.
		{"wss://x.example/ws#f?key=SECRET", "wss://x.example/ws#…"},
		{"https://chat.example/login#token=SECRET&state=q8", "https://chat.example/login#…"},
		{"https://chat.example/login?x=1#token=SECRET", "https://chat.example/login#…"},
		{"https://link.apron.chat/#server=wss://chat.example/ws&token=SECRET", "https://link.apron.chat/#…"},
		{"wss://x.example/#?k=SECRET", "wss://x.example/#…"},
		{"wss://#token=SECRET", "wss://#…"},
		{"wss://x.example/ws#a#SECRET", "wss://x.example/ws#…"},
		{"wss://a.example/#", "wss://a.example/#"},
		{"ann@a.example/ws#", "wss://…@a.example/ws#"},
		{"wss://x.example/ws#token=a@SECRET", "(address hidden)"},
		// Nothing but a query: no address.
		{"?k=S", "(no address)"},
	} {
		_, err := addr.Normalize(tc.raw)
		if err == nil {
			t.Errorf("%q: Normalize accepts it", tc.raw)
			continue
		}
		shown, problem := badEntry(tc.raw, err)
		if strings.Contains(problem, "SECRET") {
			t.Errorf("%q: the problem shows a secret: %q", tc.raw, problem)
		}
		if shown != tc.shown || problem != "servers.toml: "+tc.shown+": "+err.Error() {
			t.Errorf("%q: shown %q, problem %q; want %q", tc.raw, shown, problem, tc.shown)
		}
	}
	for _, raw := range []string{"", "   "} {
		if shown, problem := badEntry(raw, nil); shown != "(no address)" || problem != "servers.toml: an entry has no address" {
			t.Errorf("%q: %q, %q", raw, shown, problem)
		}
	}
}

// N79: a shown bad entry never equals what addr.Normalize returns for
// the valid spelling of the same server, so a valid entry is its own row
// and /add-server never matches a bad one.
func TestN79_BadEntryNeverEqualsNormalized(t *testing.T) {
	for _, tc := range []struct{ bad, valid string }{
		{"wss://ann:pw@a.example/", "wss://a.example/"},
		{"wss://ann@a.example/ws?k=S", "a.example/ws"},
		{"ann:pw@a.example", "wss://a.example"},
		{"wss://a:b c@a.example/", "a.example"},
		{"ws://ann@localhost:8080/ws", "ws://localhost:8080/ws"},
		// Refused for its query alone: the cut leaves a valid address.
		{"wss://a.example/?k=\x01SECRET", "wss://a.example/"},
		{"a.example/?k=\x7f", "a.example"},
		{"wss://[::1]:8080/?\x01", "wss://[::1]:8080/"},
		{"ws://localhost:8080/ws?t=\x01", "ws://localhost:8080/ws"},
		// With a fragment.
		{"wss://a.example/#token=SECRET", "wss://a.example/"},
		{"a.example/ws?k=\x01#SECRET", "a.example/ws"},
		{"wss://a.example/#", "wss://a.example/"},
		{"wss://ann@a.example/ws#SECRET", "a.example/ws"},
	} {
		want, err := addr.Normalize(tc.valid)
		if err != nil {
			t.Fatalf("%q: %v", tc.valid, err)
		}
		_, nerr := addr.Normalize(tc.bad)
		if nerr == nil {
			t.Fatalf("%q: Normalize accepts it", tc.bad)
		}
		if shown, _ := badEntry(tc.bad, nerr); shown == want {
			t.Errorf("%q: shown %q equals Normalize(%q)", tc.bad, shown, tc.valid)
		}
	}
}

// C15 (slice M3.10a2, B11; docs/DESIGN.md §9.3): the UI gets the browser's
// start where a browser is on this machine, and none otherwise.
func TestUIBrowser(t *testing.T) {
	for _, tc := range []struct {
		name, goos string
		env        map[string]string
		want       bool
	}{
		{"macOS", "darwin", nil, true},
		{"macOS over SSH", "darwin", map[string]string{"SSH_CONNECTION": "a b c d"}, false},
		{"X", "linux", map[string]string{"DISPLAY": ":0"}, true},
		{"Wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true},
		{"headless", "linux", nil, false},
		{"headless over SSH", "linux", map[string]string{"SSH_CONNECTION": "a b c d"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r uiRun
			var got []string
			env := uiTestEnv(t, "", "", "", tc.env, &r, nil)
			env.goos = tc.goos
			env.openBrowser = func(u string) error { got = append(got, u); return nil }
			if code, stderr := uiTest(t, env); code != 0 {
				t.Fatalf("code %d: %s", code, stderr)
			}
			if have := r.opts.Browser != nil; have != tc.want {
				t.Fatalf("browser %v, want %v", have, tc.want)
			}
			if tc.want {
				if err := (*r.opts.Browser)("https://a.example/"); err != nil || len(got) != 1 {
					t.Errorf("started %q, %v", got, err)
				}
			}
		})
	}
	if defaultUIEnv.openBrowser == nil || defaultUIEnv.goos == "" {
		t.Error("apron-tui has no browser's start")
	}
}

// /upload's opener is told the real config and state directories, so that
// apron-tui's own files are never sent (slice M4.2a4, B7).
func TestUIFilesRefusesOwnFiles(t *testing.T) {
	config, state := t.TempDir(), t.TempDir()
	account, plain := filepath.Join(state, "account.json"), filepath.Join(t.TempDir(), "a.txt")
	for _, p := range []string{account, filepath.Join(config, "config.toml"), plain} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.stateDir = func() (string, error) { return state, nil }
	files := uiFiles(env, config)
	for _, p := range []string{account, filepath.Join(config, "config.toml")} {
		if f, err := files.Open(p); !errors.Is(err, sendfile.ErrOwn) {
			t.Errorf("%s: %v %v", p, f, err)
		}
	}
	f, err := files.Open(plain)
	if err != nil {
		t.Fatal(err)
	}
	f.File.Close()
}
