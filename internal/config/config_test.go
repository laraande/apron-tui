package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, s string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // past the umask
		t.Fatal(err)
	}
}

func cfgDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLoadServers(t *testing.T) {
	d := cfgDir(t)
	write(t, filepath.Join(d, ServersFile), `
[[server]]
address = "wss://chat.example/ws"

[[server]]
address = "ws://localhost:8080/"
`, 0o644)
	c, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	want := []Server{{"wss://chat.example/ws"}, {"ws://localhost:8080/"}}
	if !reflect.DeepEqual(c.Servers, want) {
		t.Errorf("servers %v", c.Servers)
	}
}

func TestLoadMissing(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none"))
	if err != nil || len(c.Servers) != 0 {
		t.Errorf("missing dir: %v, %v", c, err)
	}
	c, err = Load(cfgDir(t))
	if err != nil || len(c.Servers) != 0 {
		t.Errorf("empty dir: %v, %v", c, err)
	}
}

// V-S-7: group-writable files and directories are refused with their path.
func TestLoadRefusesWritableByOthers(t *testing.T) {
	for _, f := range []string{ConfigFile, ServersFile} {
		d := cfgDir(t)
		p := filepath.Join(d, f)
		write(t, p, "", 0o664)
		_, err := Load(d)
		if !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s 0664: %v; want ErrUnsafe", f, err)
		} else if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not name %s", err, p)
		}
	}
	d := cfgDir(t)
	if err := os.Chmod(d, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(d); !errors.Is(err, ErrUnsafe) {
		t.Errorf("dir 0777: %v; want ErrUnsafe", err)
	}
}

// V-S-7: a symlink to a file of the user's own is accepted; the rule applies
// to the target.
func TestLoadFollowsSymlink(t *testing.T) {
	d := cfgDir(t)
	target := filepath.Join(t.TempDir(), "dotfiles-config.toml")
	write(t, target, "theme = \"dark\"\n", 0o644)
	if err := os.Symlink(target, filepath.Join(d, ConfigFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(d); err != nil {
		t.Errorf("symlink to own file: %v", err)
	}
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(d); !errors.Is(err, ErrUnsafe) {
		t.Errorf("symlink to 0666 file: %v; want ErrUnsafe", err)
	}
}

// Ownership by another user needs root to set up: on CI and laptops the
// test checks the rule through a file owned by root instead, which is
// allowed. A root-owned, group-writable file is still refused.
func TestLoadRootOwnedAllowed(t *testing.T) {
	d := cfgDir(t)
	if err := os.Symlink("/etc/hosts", filepath.Join(d, ConfigFile)); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat("/etc/hosts")
	if err != nil || fi.Mode().Perm()&0o022 != 0 {
		t.Skip("no root-owned, non-writable /etc/hosts")
	}
	// /etc/hosts is not TOML; any error but ErrUnsafe shows the owner
	// check passed.
	if _, err := Load(d); errors.Is(err, ErrUnsafe) {
		t.Errorf("root-owned file refused: %v", err)
	}
}

func TestLoadBadTOML(t *testing.T) {
	d := cfgDir(t)
	write(t, filepath.Join(d, ServersFile), "[[server]\n", 0o600)
	if _, err := Load(d); err == nil || !strings.Contains(err.Error(), ServersFile) {
		t.Errorf("bad TOML: %v", err)
	}
}

// config.toml's ascii setting (docs/DESIGN.md §8.1); keys this build does
// not know are ignored; a wrong type is an error that names the file.
func TestLoadASCII(t *testing.T) {
	for _, tc := range []struct {
		body string
		want string // "unset", "true", or "false"
		err  bool
	}{
		{"", "unset", false},
		{"ascii = true\n", "true", false},
		{"ascii = false\nlater_setting = 3\n", "false", false},
		{"ascii = \"yes\"\n", "", true},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.err {
			if err == nil || !strings.Contains(err.Error(), ConfigFile) {
				t.Errorf("%q: err %v, want one naming %s", tc.body, err, ConfigFile)
			}
			continue
		}
		got := "unset"
		if c.ASCII != nil {
			got = fmt.Sprint(*c.ASCII)
		}
		if err != nil || got != tc.want {
			t.Errorf("%q: ASCII %s, err %v; want %s", tc.body, got, err, tc.want)
		}
	}
}

// config.toml's away_after and idle_after (docs/DESIGN.md §4.5, §8.1; the
// M2.2f mockup's decision 3): times such as "10s"; unset is 0, the UI's
// default; not a string, not a time, 0 or less, or over a day is an error
// that names the file and the key.
func TestLoadAttendTimes(t *testing.T) {
	for _, tc := range []struct {
		body       string
		away, idle time.Duration
		err        string
	}{
		{"", 0, 0, ""},
		{"away_after = \"30s\"\nidle_after = \"10m\"\n", 30 * time.Second, 10 * time.Minute, ""},
		{"idle_after = \"24h\"\n", 0, 24 * time.Hour, ""},
		{"away_after = 10\n", 0, 0, "away_after"},
		{"away_after = \"soon\"\n", 0, 0, "away_after"},
		{"idle_after = \"0s\"\n", 0, 0, "idle_after"},
		{"idle_after = \"-5m\"\n", 0, 0, "idle_after"},
		{"idle_after = \"25h\"\n", 0, 0, "idle_after"},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), ConfigFile) || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: err %v, want one naming %s and %s", tc.body, err, ConfigFile, tc.err)
			}
			continue
		}
		if err != nil || c.AwayAfter != tc.away || c.IdleAfter != tc.idle {
			t.Errorf("%q: %v, %v, err %v", tc.body, c.AwayAfter, c.IdleAfter, err)
		}
	}
}

// config.toml's notify (docs/DESIGN.md §8.11; M2.2f2, M2.2f4): unset is
// nil, the record in the terminal; [] is none; a value other than status,
// bell, desktop, osc9, and osc777, or not a list, is an error that names
// the file and the key.
func TestLoadNotify(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
		err  bool
	}{
		{"", nil, false},
		{"notify = []\n", []string{}, false},
		{"notify = [\"bell\"]\n", []string{"bell"}, false},
		{"notify = [\"status\", \"bell\"]\n", []string{"status", "bell"}, false},
		{"notify = [\"bell\", \"osc9\", \"bell\", \"osc777\"]\n", []string{"bell", "osc9", "osc777"}, false},
		{"notify = [\"status\", \"desktop\"]\n", []string{"status", "desktop"}, false}, // M4.5a, B1
		{"notify = \"bell\"\n", nil, true},
		{"notify = [\"beep\"]\n", nil, true},
		{"notify = [1]\n", nil, true},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.body == "notify = [\"beep\"]\n" && (err == nil ||
			!strings.Contains(err.Error(), `notify holds "status", "bell", "desktop", "osc777", or "osc9"`)) {
			t.Errorf("%q: the error does not name the five words: %v", tc.body, err)
		}
		if tc.err {
			if err == nil || !strings.Contains(err.Error(), ConfigFile) || !strings.Contains(err.Error(), "notify") {
				t.Errorf("%q: err %v, want one naming %s and notify", tc.body, err, ConfigFile)
			}
			continue
		}
		if err != nil || !slices.Equal(c.Notify, tc.want) || (c.Notify == nil) != (tc.want == nil) {
			t.Errorf("%q: %#v, err %v", tc.body, c.Notify, err)
		}
	}
}

// config.toml's notify_about (the user's decision for M2.2f2, as the web
// client's "Notify me about"): unset is nil, the default; at least one of
// mentions, replies, private, and joined; anything else is an error.
func TestLoadNotifyAbout(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
		err  bool
	}{
		{"", nil, false},
		{"notify_about = [\"joined\", \"mentions\", \"joined\"]\n", []string{"joined", "mentions"}, false},
		{"notify_about = [\"mentions\", \"replies\", \"private\", \"joined\"]\n", []string{"mentions", "replies", "private", "joined"}, false},
		{"notify_about = []\n", nil, true},
		{"notify_about = [\"everything\"]\n", nil, true},
		{"notify_about = \"mentions\"\n", nil, true},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.err {
			if err == nil || !strings.Contains(err.Error(), "notify_about") || !strings.Contains(err.Error(), "notify = []") {
				t.Errorf("%q: err %v", tc.body, err)
			}
			continue
		}
		if err != nil || !slices.Equal(c.NotifyAbout, tc.want) {
			t.Errorf("%q: %#v, err %v", tc.body, c.NotifyAbout, err)
		}
	}
}

// A typo in servers.toml is an error, not an empty server list.
func TestLoadUnknownServersKey(t *testing.T) {
	for _, body := range []string{"[[servers]]\naddress = \"x\"\n", "[[server]]\nadress = \"x\"\n"} { //nolint:misspell // a typo on purpose: the test's input
		d := cfgDir(t)
		write(t, filepath.Join(d, ServersFile), body, 0o600)
		if _, err := Load(d); err == nil || !strings.Contains(err.Error(), "unknown key") {
			t.Errorf("%q: %v", body, err)
		}
	}
}

// docs/DESIGN.md §7.7: servers.toml of version 1 may say so or not; a newer
// version is refused with "update" before its keys are looked at, and no
// change to the list overwrites it.
func TestServersVersion(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
	}{
		{"none", "[[server]]\naddress = \"wss://a.example/\"\n", ""},
		{"1", "version = 1\n[[server]]\naddress = \"wss://a.example/\"\n", ""},
		{"1 with a typo", "version = 1\n[[server]]\nadress = \"x\"\n", "unknown key"}, //nolint:misspell // a typo on purpose: the test's input
		{"0", "version = 0\n", "unknown version 0"},
		{"-1", "version = -1\n", "unknown version -1"},
		{"text", "version = \"2\"\n", ServersFile},
		// A newer version may add keys, and change the old ones.
		{"2", "version = 2\nlater = true\n[server]\naddress = 7\n", "newer apron-tui (version 2); update apron-tui"},
		// Or use TOML syntax this build cannot parse.
		{"2 new syntax", "# servers\nversion = 2 # new\nlater = @future\n", "newer apron-tui (version 2); update apron-tui"},
		{"1 bad syntax", "version = 1\nlater = @future\n", ServersFile + " is not a valid server list (line 2)"},
		{"no version bad syntax", "[[server]\n", ServersFile + " is not a valid server list (line 2)"},
	} {
		d := cfgDir(t)
		p := filepath.Join(d, ServersFile)
		write(t, p, tt.body, 0o600)
		c, err := Load(d)
		if tt.want == "" {
			if err != nil || len(c.Servers) != 1 {
				t.Errorf("%s: %+v, %v", tt.name, c, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v; want %q", tt.name, err, tt.want)
		}
		if !strings.HasPrefix(tt.name, "2") {
			continue
		}
		if !errors.Is(err, ErrNewerFile) {
			t.Errorf("%s: %v; want ErrNewerFile", tt.name, err)
		}
		err = UpdateServers(d, func(l []Server) ([]Server, bool) { return append(l, Server{"wss://b.example/"}), true })
		if !errors.Is(err, ErrNewerFile) {
			t.Errorf("UpdateServers: %v; want ErrNewerFile", err)
		}
		if err := WriteServers(d, nil); !errors.Is(err, ErrNewerFile) {
			t.Errorf("WriteServers: %v; want ErrNewerFile", err)
		}
		if b, _ := os.ReadFile(p); string(b) != tt.body {
			t.Errorf("the newer file was changed: %s", b)
		}
	}
}

// While ServersVersion is 1, WriteServers writes no version key, so the
// builds before versioning still read the file.
func TestWriteServersNoVersion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := WriteServers(dir, []Server{{Address: "wss://a.example/"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ServersFile))
	if strings.Contains(string(b), "version") {
		t.Errorf("wrote a version:\n%s", b)
	}
}

func TestDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	t.Setenv("XDG_STATE_HOME", "relative") // ignored: XDG paths must be absolute
	t.Setenv("HOME", "/home/u")
	if d, _ := Dir(); d != "/x/cfg/apron-tui" {
		t.Errorf("Dir = %s", d)
	}
	if d, _ := StateDir(); d != "/home/u/.local/state/apron-tui" {
		t.Errorf("StateDir = %s", d)
	}
}

func TestWriteServers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	list := []Server{{Address: "wss://a.example/"}, {Address: `wss://b.example/"q"`}}
	if err := WriteServers(dir, list); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("dir: %v %v", fi.Mode(), err)
	}
	fi, err = os.Stat(filepath.Join(dir, ServersFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", fi.Mode(), err)
	}
	c, err := Load(dir)
	if err != nil || len(c.Servers) != 2 || c.Servers[1] != list[1] {
		t.Errorf("Load = %+v, %v", c, err)
	}
	if err := WriteServers(dir, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(dir); err != nil || len(c.Servers) != 0 {
		t.Errorf("empty: %+v, %v", c, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("temp files left: %v", entries)
	}
}

// A symlinked servers.toml (a dotfiles checkout) is written through, and
// stays a symlink.
func TestWriteServersThroughSymlink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "servers.toml")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ServersFile)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteServers(dir, []Server{{Address: "wss://a.example/"}}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi.Mode(), err)
	}
	if c, _ := Load(dir); len(c.Servers) != 1 {
		t.Errorf("Load = %+v", c)
	}
	// A target that others may write is refused (V-S-7).
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := WriteServers(dir, nil); !errors.Is(err, ErrUnsafe) {
		t.Errorf("writable target: %v", err)
	}
}

func TestWriteServersUnsafeDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := WriteServers(dir, nil); !errors.Is(err, ErrUnsafe) {
		t.Errorf("WriteServers = %v", err)
	}
}

// A symlink that does not resolve is an error, and stays a symlink.
func TestWriteServersDanglingSymlink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ServersFile)
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing", "servers.toml"), link); err != nil {
		t.Fatal(err)
	}
	if err := WriteServers(dir, nil); err == nil {
		t.Error("wrote through a dangling symlink")
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v", err)
	}
}

// The directory of a symlink's target must pass the rule too.
func TestWriteServersTargetDirChecked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tdir := filepath.Join(t.TempDir(), "dots")
	if err := os.Mkdir(tdir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(tdir, "servers.toml")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, ServersFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tdir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := WriteServers(dir, nil); !errors.Is(err, ErrUnsafe) {
		t.Errorf("WriteServers = %v", err)
	}
}

func TestUpdateServersNoChangeNoDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	err := UpdateServers(dir, func(l []Server) ([]Server, bool) { return l, false })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("created the directory for nothing")
	}
}

// A writer waits for another, and gives up after lockWait.
func TestUpdateServersLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	unlock, err := lock(filepath.Join(dir, lockFile))
	if err != nil {
		t.Fatal(err)
	}
	old := lockWait
	lockWait = 200 * time.Millisecond
	defer func() { lockWait = old }()
	add := func(l []Server) ([]Server, bool) { return append(l, Server{Address: "wss://a/"}), true }
	if err := UpdateServers(dir, add); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("UpdateServers while locked = %v", err)
	}
	unlock()
	if err := UpdateServers(dir, add); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(dir); len(c.Servers) != 1 {
		t.Errorf("Load = %+v", c)
	}
	// A symlinked lock file is refused.
	os.Remove(filepath.Join(dir, lockFile))
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), filepath.Join(dir, lockFile)); err != nil {
		t.Fatal(err)
	}
	if err := UpdateServers(dir, add); err == nil {
		t.Error("locked through a symlink")
	}
}

// An unsafe directory or file is refused before anything is written.
func TestUpdateServersRefusesUnsafe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	edit := func(l []Server) ([]Server, bool) { return l, true }
	if err := UpdateServers(dir, edit); !errors.Is(err, ErrUnsafe) {
		t.Errorf("open dir: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, ServersFile)
	if err := os.WriteFile(p, []byte("[[server]]\naddress = \"wss://a/\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := UpdateServers(dir, edit); !errors.Is(err, ErrUnsafe) {
		t.Errorf("open file: %v", err)
	}
}

// Recheck compares config.toml with what Load read (the Preferences
// overlay's notice, slice M2.2h1): a change, when it was made, and the
// error a restart would meet.
func TestRecheck(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	load := func() Config {
		t.Helper()
		c, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// No file, then still none.
	was := load()
	if was.Found {
		t.Error("Found without a file")
	}
	if ch := Recheck(dir, was); ch != (Change{}) {
		t.Errorf("no file, unchanged: %+v", ch)
	}
	// Created since.
	write(t, path, "idle_after = \"15m\"\n", 0o600)
	if ch := Recheck(dir, was); !ch.Changed || ch.At.IsZero() || ch.Err != nil {
		t.Errorf("created: %+v", ch)
	}
	// Read, then unchanged: the same bytes, even with a newer time.
	was = load()
	if !was.Found {
		t.Error("not Found")
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if ch := Recheck(dir, was); ch != (Change{}) {
		t.Errorf("touched only: %+v", ch)
	}
	// Changed, and loads.
	write(t, path, "idle_after = \"20m\"\n", 0o600)
	if ch := Recheck(dir, was); !ch.Changed || ch.Err != nil {
		t.Errorf("changed: %+v", ch)
	}
	// Changed, and a restart would fail.
	write(t, path, "idle_after = \"forever\"\n", 0o600)
	if ch := Recheck(dir, was); !ch.Changed || ch.Err == nil || !strings.Contains(ch.Err.Error(), "idle_after") || !ch.Settings {
		t.Errorf("broken: %+v", ch)
	}
	// As read, but a restart would fail all the same: the file became
	// writable by others (V-S-7; the code review).
	write(t, path, "idle_after = \"20m\"\n", 0o600)
	was = load()
	if err := os.Chmod(path, 0o620); err != nil {
		t.Fatal(err)
	}
	if ch := Recheck(dir, was); ch.Changed || !errors.Is(ch.Err, ErrUnsafe) {
		t.Errorf("unsafe, unchanged: %+v", ch)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	// Removed.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if ch := Recheck(dir, was); !ch.Changed || !ch.At.IsZero() || ch.Err != nil {
		t.Errorf("removed: %+v", ch)
	}
}

// Recheck tells config.toml's own error from servers.toml's: a reload
// applies config.toml alone (slice M2.2h2).
func TestRecheckSettingsErr(t *testing.T) {
	dir := cfgDir(t)
	write(t, filepath.Join(dir, ConfigFile), "idle_after = \"15m\"\n", 0o600)
	was, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ServersFile), "[[servers]]\naddress = \"wss://a/\"\n", 0o600)
	if ch := Recheck(dir, was); ch.Changed || ch.Err == nil || ch.Settings {
		t.Errorf("servers.toml broken: %+v", ch)
	}
}

// LoadSettings reads config.toml alone: a servers.toml that does not load
// does not stop a reload of the settings (slice M2.2h2), and the
// directory is checked as Load checks it.
func TestLoadSettings(t *testing.T) {
	dir := cfgDir(t)
	write(t, filepath.Join(dir, ConfigFile), "idle_after = \"15m\"\n", 0o600)
	write(t, filepath.Join(dir, ServersFile), "not toml", 0o600)
	if _, err := Load(dir); err == nil {
		t.Fatal("Load read a broken servers.toml")
	}
	c, err := LoadSettings(dir)
	if err != nil || c.IdleAfter != 15*time.Minute || c.Servers != nil {
		t.Errorf("LoadSettings = %+v, %v", c, err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(dir); !errors.Is(err, ErrUnsafe) {
		t.Errorf("a directory others may write: %v", err)
	}
}

// Keys this build does not know are listed, sorted, and ignored: the file
// still loads (docs/DESIGN.md §7.7), and the Preferences overlay names
// them (slice M2.2h2).
func TestLoadUnknownKeys(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"", nil},
		{"notify = []\nascii = true\naway_after = \"1m\"\nidle_after = \"2m\"\nnotify_about = [\"mentions\"]\n", nil},
		{"notfy = []\n", []string{"notfy"}},
		{"zeta = 1\nascii = false\nalpha = \"x\"\n[theme]\ncolour = \"red\"\n", []string{"alpha", "theme", "zeta"}},
	} {
		write(t, path, tc.file, 0o600)
		c, err := Load(dir)
		if err != nil {
			t.Fatalf("%q: %v", tc.file, err)
		}
		if !slices.Equal(c.Unknown, tc.want) {
			t.Errorf("%q: Unknown = %q, want %q", tc.file, c.Unknown, tc.want)
		}
	}
}

// Same compares what two loads read: the bytes, and whether there was a
// file at all.
func TestSame(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	load := func() Config {
		t.Helper()
		c, err := LoadSettings(dir)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	none := load()
	write(t, path, "", 0o600)
	empty := load()
	if none.Same(empty) {
		t.Error("no file is the same as an empty one")
	}
	write(t, path, "# a comment\n", 0o600)
	comment := load()
	if comment.Same(empty) || !comment.Same(load()) {
		t.Error("Same does not follow the bytes")
	}
}

// MakeDir creates the directory with mode 0700 and no file in it.
func TestMakeDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "apron-tui")
	if err := MakeDir(dir); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("files made: %v", es)
	}
	if err := MakeDir(dir); err != nil {
		t.Errorf("again: %v", err)
	}
}

// config.toml's return_key (docs/DESIGN.md §8.3; slice M2.3a): "cr" or
// "lf"; unset is ""; anything else is an error that names the file and
// the key.
func TestLoadReturnKey(t *testing.T) {
	for _, tc := range []struct {
		body, want string
		err        bool
	}{
		{"", "", false},
		{"return_key = \"cr\"\n", "cr", false},
		{"return_key = \"lf\"\n", "lf", false},
		{"return_key = \"LF\"\n", "", true},
		{"return_key = \"crlf\"\n", "", true},
		{"return_key = true\n", "", true},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.err {
			if err == nil || !strings.Contains(err.Error(), ConfigFile) || !strings.Contains(err.Error(), "return_key") {
				t.Errorf("%q: err %v, want one naming %s and return_key", tc.body, err, ConfigFile)
			}
			continue
		}
		if err != nil || c.ReturnKey != tc.want || slices.Contains(c.Unknown, "return_key") {
			t.Errorf("%q: ReturnKey %q, unknown %v, err %v; want %q", tc.body, c.ReturnKey, c.Unknown, err, tc.want)
		}
	}
}

// config.toml's input_history_mib (docs/DESIGN.md §8.3; slice M2.3e,
// B4 and B5): a whole number from 0 to 64, 0 turning the history off;
// unset is nil, the default 5; anything else keeps the file from
// loading, with an error that names the file and the key.
func TestLoadInputHistoryMiB(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int // -1: unset
		err  bool
	}{
		{"", -1, false},
		{"input_history_mib = 5\n", 5, false},
		{"input_history_mib = 0\n", 0, false},
		{"input_history_mib = 64\n", 64, false},
		{"input_history_mib = 65\n", 0, true},
		{"input_history_mib = -1\n", 0, true},
		{"input_history_mib = 2.5\n", 0, true},
		{"input_history_mib = 5.0\n", 0, true},
		{"input_history_mib = \"5\"\n", 0, true},
		{"input_history_mib = true\n", 0, true},
		{"input_history_mib = 99999999999999\n", 0, true},
	} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ConfigFile), tc.body, 0o600)
		c, err := Load(d)
		if tc.err {
			if err == nil || !strings.Contains(err.Error(), ConfigFile) || !strings.Contains(err.Error(), "input_history_mib must be a whole number of MiB from 0 to 64") {
				t.Errorf("%q: err %v, want one naming %s and input_history_mib", tc.body, err, ConfigFile)
			}
			continue
		}
		got := -1
		if c.InputHistoryMiB != nil {
			got = *c.InputHistoryMiB
		}
		if err != nil || got != tc.want || slices.Contains(c.Unknown, "input_history_mib") {
			t.Errorf("%q: InputHistoryMiB %d, unknown %v, err %v; want %d", tc.body, got, c.Unknown, err, tc.want)
		}
	}
	if DefaultInputHistoryMiB != 5 || MaxInputHistoryMiB != 64 {
		t.Errorf("default %d, max %d", DefaultInputHistoryMiB, MaxInputHistoryMiB)
	}
}

// mouse (slice M2.4g, B9): true or false; unset is nil (capture on), and
// another value is refused with its key.
func TestLoadMouse(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	for _, tc := range []struct {
		file string
		want string // "nil", "true" or "false"
		bad  bool
	}{
		{"", "nil", false},
		{"mouse = true\n", "true", false},
		{"mouse = false\n", "false", false},
		{"mouse = \"off\"\n", "", true},
		{"mouse = 0\n", "", true},
	} {
		write(t, path, tc.file, 0o600)
		c, err := LoadSettings(dir)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), "mouse must be true or false") {
				t.Errorf("%q: %v", tc.file, err)
			}
			continue
		}
		got := "nil"
		if c.Mouse != nil {
			got = fmt.Sprint(*c.Mouse)
		}
		if err != nil || got != tc.want || len(c.Unknown) > 0 {
			t.Errorf("%q: Mouse %s, Unknown %q, %v", tc.file, got, c.Unknown, err)
		}
	}
}

// up_edits_last (slice M3.5a3, B9): true or false; unset is nil (false),
// and another value is refused with its key.
func TestLoadUpEditsLast(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	for _, tc := range []struct {
		file string
		want string // "nil", "true" or "false"
		bad  bool
	}{
		{"", "nil", false},
		{"up_edits_last = true\n", "true", false},
		{"up_edits_last = false\n", "false", false},
		{"up_edits_last = \"yes\"\n", "", true},
		{"up_edits_last = 1\n", "", true},
	} {
		write(t, path, tc.file, 0o600)
		c, err := LoadSettings(dir)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), "up_edits_last must be true or false") {
				t.Errorf("%q: %v", tc.file, err)
			}
			continue
		}
		got := "nil"
		if c.UpEditsLast != nil {
			got = fmt.Sprint(*c.UpEditsLast)
		}
		if err != nil || got != tc.want || len(c.Unknown) > 0 {
			t.Errorf("%q: UpEditsLast %s, Unknown %q, %v", tc.file, got, c.Unknown, err)
		}
	}
}

// pad returns head, then comment lines, then tail, with the comment
// lines making exactly size bytes before tail: a cut at size ends on a
// line break, so the part before it still parses.
func pad(t *testing.T, head string, size int, tail string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(head)
	for b.Len() < size {
		n := min(size-b.Len(), 80)
		if size-b.Len()-n == 1 {
			n-- // leave 2 for the last line, not 1
		}
		if n < 2 {
			t.Fatalf("pad: %d bytes left, too few for a comment line", n)
		}
		b.WriteString("#" + strings.Repeat("x", n-2) + "\n")
	}
	if b.Len() != size {
		t.Fatalf("pad: %d bytes, want %d", b.Len(), size)
	}
	return b.String() + tail
}

// A servers.toml past the limit is refused, not read cut: cut at a line
// break it parsed, and UpdateServers wrote the shorter list back, losing
// the servers past the limit (the BACKLOG bug).
func TestUpdateServersRefusesOversized(t *testing.T) {
	d := cfgDir(t)
	path := filepath.Join(d, ServersFile)
	body := pad(t, "[[server]]\naddress = \"wss://a.example/ws\"\n", maxFile,
		"[[server]]\naddress = \"wss://b.example/ws\"\n")
	write(t, path, body, 0o600)
	if _, err := Load(d); err == nil || !strings.Contains(err.Error(), path+" is larger than 1 MiB") {
		t.Errorf("Load: %v, want %q", err, path+" is larger than 1 MiB")
	}
	err := UpdateServers(d, func(s []Server) ([]Server, bool) {
		return append(s, Server{"wss://c.example/ws"}), true
	})
	if err == nil || !strings.Contains(err.Error(), path+" is larger than 1 MiB") {
		t.Errorf("UpdateServers: %v, want %q", err, path+" is larger than 1 MiB")
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Errorf("servers.toml rewritten: %d bytes, want the %d it had", len(got), len(body))
	}
}

// A config.toml past the limit is refused too; one of exactly the limit
// still loads.
func TestLoadSettingsSizeLimit(t *testing.T) {
	d := cfgDir(t)
	path := filepath.Join(d, ConfigFile)
	write(t, path, pad(t, "idle_after = \"15m\"\n", maxFile, ""), 0o600)
	if c, err := LoadSettings(d); err != nil || c.IdleAfter != 15*time.Minute {
		t.Fatalf("exactly the limit: idle_after %v, %v", c.IdleAfter, err)
	}
	write(t, path, pad(t, "idle_after = \"15m\"\n", maxFile, "#\n"), 0o600)
	if _, err := LoadSettings(d); err == nil || !strings.Contains(err.Error(), path+" is larger than 1 MiB") {
		t.Errorf("past the limit: %v", err)
	}
}

// Recheck sees a change past the limit: it read the same cut bytes and
// said unchanged.
func TestRecheckSeesChangePastLimit(t *testing.T) {
	d := cfgDir(t)
	path := filepath.Join(d, ConfigFile)
	head := pad(t, "idle_after = \"15m\"\n", maxFile, "")
	write(t, path, head, 0o600)
	was, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	if ch := Recheck(d, was); ch.Changed || ch.Err != nil {
		t.Errorf("unchanged at the limit: %+v", ch)
	}
	write(t, path, head+"idle_after = \"20m\"\n", 0o600)
	if ch := Recheck(d, was); !ch.Changed || ch.Err == nil || !ch.Settings ||
		!strings.Contains(ch.Err.Error(), path+" is larger than 1 MiB") {
		t.Errorf("changed past the limit: %+v", ch)
	}
}

// Recheck sees a config.toml made past the limit where Load found none:
// the size refusal is a file that is there, not one that is missing.
func TestRecheckSeesNewFilePastLimit(t *testing.T) {
	d := cfgDir(t)
	was, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(d, ConfigFile), pad(t, "idle_after = \"15m\"\n", maxFile, "#\n"), 0o600)
	if ch := Recheck(d, was); !ch.Changed || ch.Err == nil || !ch.Settings {
		t.Errorf("new file past the limit: %+v", ch)
	}
}

// A servers.toml of exactly the limit, its last server ending at it,
// loads with every server.
func TestLoadServersAtLimit(t *testing.T) {
	d := cfgDir(t)
	last := "[[server]]\naddress = \"wss://b.example/ws\"\n"
	body := pad(t, "[[server]]\naddress = \"wss://a.example/ws\"\n", maxFile-len(last), last)
	if len(body) != maxFile {
		t.Fatalf("body %d bytes, want %d", len(body), maxFile)
	}
	write(t, filepath.Join(d, ServersFile), body, 0o600)
	c, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	want := []Server{{"wss://a.example/ws"}, {"wss://b.example/ws"}}
	if !reflect.DeepEqual(c.Servers, want) {
		t.Errorf("servers %v, want %v", c.Servers, want)
	}
}

func TestPadLeavesNoOneByteLine(t *testing.T) {
	for _, head := range []string{"", "x\n", strings.Repeat("y", 54) + "\n"} {
		for _, size := range []int{len(head) + 81, len(head) + 161, maxFile} {
			if got := pad(t, head, size, ""); len(got) != size {
				t.Errorf("pad(%d, %d): %d bytes", len(head), size, len(got))
			}
		}
	}
}

// Recheck sees a config.toml made where Load found none even when it
// cannot be read (here a directory): only a missing file is missing.
func TestRecheckSeesNewUnreadableFile(t *testing.T) {
	d := cfgDir(t)
	was, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(d, ConfigFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if ch := Recheck(d, was); !ch.Changed || ch.Err == nil || !ch.Settings {
		t.Errorf("new unreadable config.toml: %+v", ch)
	}
}
