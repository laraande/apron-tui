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

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/persist"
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
	if r.opts.Prefs, r.opts.Accounts, r.opts.Restored = nil, nil, nil; r.opts != (ui.Options{Status: true}) {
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
		// when named; notify = [] turns both off; OSC 9 and 777 come with
		// M4, and a note says so.
		{"notify = [\"status\", \"bell\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Status: true, Bell: true}},
		{"notify = [\"bell\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Bell: true}},
		{"notify = []\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{}},
		{"notify = [\"osc9\", \"osc777\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Note: "notify in config.toml: osc9 and osc777 not supported yet, coming in a later version; only status and bell work now"}},
		// notify_about (as the web client's "Notify me about").
		{"notify_about = [\"joined\", \"mentions\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Status: true, NotifyAbout: client.WhyJoined | client.WhyMention}},
		{"notify = [\"bell\", \"osc9\"]\n", map[string]string{"LANG": "en_US.UTF-8"}, ui.Options{Bell: true, Note: "notify in config.toml: osc9 not supported yet, coming in a later version; only status and bell work now"}},
	} {
		var r uiRun
		env := uiTestEnv(t, "", tc.settings, "", tc.env, &r, nil)
		code, stderr := uiTest(t, env)
		if r.opts.Prefs == nil {
			t.Errorf("%q: no Prefs", tc.settings)
		}
		r.opts.Prefs, r.opts.Accounts, r.opts.Restored = nil, nil, nil // TestUIPrefs, TestUINoServers, TestUIReleasesHoldWhenTerminalRestored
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
		{"bad address", "[[server]]\naddress = \"https://x.example\"\n", "", "https://x.example in servers.toml", nil},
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
		mustChmod(t, dir, 0o500) // state.json cannot be written from now on
		s[0].State.SetRead("ada", "g", 120)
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
// (README, "Files").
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

// N96 (F6): the UI's session takes the read cursors the last run saved,
// of the user it signs in as, from the server's saved state; a server
// without a state gives none.
func TestN96_UISessionGetsSavedReads(t *testing.T) {
	sd, _ := storeAccount(t, "wss://a.example/", auth.Account{Scheme: "token", Token: "T", UserID: "ada"})
	var r uiRun
	env := uiTestEnv(t, "[[server]]\naddress = \"a.example\"\n", "", sd, map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	env.run = func(_ context.Context, _ *os.File, _ io.Writer, s []ui.Server, _ ui.Options) error {
		if len(s) != 1 || s[0].State == nil || len(r.cfgs) != 1 || r.cfgs[0].SavedReads == nil {
			t.Fatalf("servers %+v, configs %d", s, len(r.cfgs))
		}
		s[0].State.SetRead("ada", "g", 120)
		if got := r.cfgs[0].SavedReads("ada"); got["g"] != 120 || len(got) != 1 {
			t.Errorf("ada's cursors %v, want g at 120", got)
		}
		if got := r.cfgs[0].SavedReads("eve"); len(got) != 0 {
			t.Errorf("eve's cursors %v, want none", got)
		}
		return nil
	}
	if code, stderr := uiTest(t, env); code != 0 {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}
