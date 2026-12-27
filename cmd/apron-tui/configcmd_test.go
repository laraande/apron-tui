package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/out"
)

// configRun runs apron-tui config with args, its config directory under
// home, and returns the status, stdout and stderr.
func configRun(t *testing.T, home string, args ...string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	env := configEnv{
		configDir: func() (string, error) { return filepath.Join(home, ".config", "apron-tui"), nil },
		home:      func() (string, error) { return home, nil },
	}
	code := configWith(env, args, out.New(&o), out.New(&e))
	return code, o.String(), e.String()
}

// config init (slice M2.2h6) writes the starter file, 0600, in a directory
// it makes 0700, and says where, with ~; a second run refuses with status
// 1 and leaves the file as it is (the M2.2h6 mockup's decision 5A).
func TestConfigInit(t *testing.T) {
	home := t.TempDir()
	code, stdout, stderr := configRun(t, home, "init")
	if code != 0 || stderr != "" {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
	want := "Created ~/.config/apron-tui/config.toml, every setting commented out.\n" +
		"Remove the \"# \" before a setting to change it. F2 in apron-tui shows what is in effect.\n"
	if stdout != want {
		t.Errorf("stdout %q, want %q", stdout, want)
	}
	dir := filepath.Join(home, ".config", "apron-tui")
	path := filepath.Join(dir, config.ConfigFile)
	b, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(b, config.Template(version)) {
		t.Errorf("the file: %v\n%s", err, b)
	}
	for p, mode := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", p, fi, err)
		}
	}

	if err := os.WriteFile(path, []byte("ascii = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = configRun(t, home, "init")
	if code != 1 || stdout != "" || stderr != "config init: ~/.config/apron-tui/config.toml is already there; nothing written.\n"+
		"F2 in apron-tui shows each setting, its default and the value in effect.\n" {
		t.Errorf("again: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if b, _ := os.ReadFile(path); string(b) != "ascii = true\n" {
		t.Errorf("the file was changed: %q", b)
	}
}

// The command line: config alone prints the usage (status 2), --help
// too (status 0); an unknown subcommand or an extra argument is status 2;
// a directory that cannot be written is status 1, with why.
func TestConfigArgs(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage: apron-tui config init"},
		{[]string{"--help"}, 0, "usage: apron-tui config init"},
		{[]string{"init", "--help"}, 0, "usage: apron-tui config init"},
		{[]string{"init", "-h"}, 0, "usage: apron-tui config init"},
		{[]string{"show"}, 2, "config: unknown subcommand show"},
		{[]string{"init", "x"}, 2, "config init: unexpected argument x"},
		{[]string{"--force", "init"}, 2, "flag provided but not defined: -force"},
	} {
		code, stdout, stderr := configRun(t, home, tc.args...)
		if code != tc.code || stdout != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("%q: code %d, stdout %q, stderr %q", tc.args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); err == nil {
		t.Error("a failed command made the directory")
	}
	if os.Geteuid() == 0 {
		return
	}
	if err := os.Mkdir(filepath.Join(home, ".config"), 0o500); err != nil {
		t.Fatal(err)
	}
	restoreMode(t, filepath.Join(home, ".config"), 0o700)
	code, _, stderr := configRun(t, home, "init")
	if code != 1 || !strings.Contains(stderr, "~/.config/apron-tui") || !strings.Contains(stderr, "permission denied") {
		t.Errorf("unwritable: code %d, stderr %q", code, stderr)
	}
}

// The command is reached from main, and listed in its usage.
func TestConfigInMain(t *testing.T) {
	var o, e bytes.Buffer
	if code := run(t.Context(), []string{"--help"}, &o, &e); code != 0 || !strings.Contains(e.String(), "config  create a config.toml") {
		t.Errorf("usage: %d %q", code, e.String())
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	o.Reset()
	e.Reset()
	if code := run(t.Context(), []string{"config", "init"}, &o, &e); code != 0 || !strings.Contains(o.String(), "Created ") {
		t.Errorf("config init from main: %d %q %q", code, o.String(), e.String())
	}
}

// A config.toml that is a symlink to a missing file is named as such, with
// its target, and nothing is written behind it (the code review).
func TestConfigInitDanglingLink(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "apron-tui")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "dotfiles", "apron.toml")
	if err := os.Symlink(target, filepath.Join(dir, config.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := configRun(t, home, "init")
	want := "config init: ~/.config/apron-tui/config.toml is a link to ~/dotfiles/apron.toml, which is missing; nothing written."
	if code != 1 || stdout != "" || !strings.Contains(stderr, want) {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("the target was written")
	}
	// The UI's Preferences name it too.
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"EDITOR": "true"}, &r, nil)
	env.configDir = func() (string, error) { return dir, nil }
	env.home = func() (string, error) { return home, nil }
	if p := prefsOf(t, env, &r); p.Link != "~/dotfiles/apron.toml" {
		t.Errorf("Link %q", p.Link)
	}
}

// A relative link is named as it resolves, from the config directory
// (the re-check); a directory other users may write is refused, with how
// to fix it, and nothing is written (V-S-7).
func TestConfigInitRelativeLinkAndUnsafe(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "apron-tui")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../dotfiles/apron.toml", filepath.Join(dir, config.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, stderr := configRun(t, home, "init"); !strings.Contains(stderr, "is a link to ~/dotfiles/apron.toml, which is missing") {
		t.Errorf("relative link: %q", stderr)
	}
	if err := os.Remove(filepath.Join(dir, config.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := configRun(t, home, "init")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "~/.config/apron-tui can be written by other users") {
		t.Errorf("unsafe: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, err := os.Lstat(filepath.Join(dir, config.ConfigFile)); err == nil {
		t.Error("written in an unsafe directory")
	}
}

// The starter file's notify line is the default in effect: uncommented, it
// gives the Options of no notify at all (the re-check).
func TestSettingsNotifyDefault(t *testing.T) {
	var value string
	for _, s := range config.Settings {
		if s.Key == "notify" {
			value = s.Value
		}
	}
	dir := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFile), []byte("notify = "+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := config.LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := uiEnv{getenv: func(string) string { return "" }}
	a, b := uiOptions(env, dir, config.Config{}), uiOptions(env, dir, set)
	if a.Status != b.Status || a.Bell != b.Bell || a.Note != b.Note {
		t.Errorf("unset: %+v\nnotify = %s: %+v", a, value, b)
	}
}

// input_history_mib (slice M2.3e) as the UI's Options: unset is the
// UI's default (0), 0 turns the history off (below 0), n is n MiB; the
// Preferences get the value as the file set it.
func TestUIOptionsInputHistory(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	dir := t.TempDir()
	if o := uiOptions(env, dir, config.Config{}); o.InputHistory != 0 || o.Prefs.InputHistoryMiB != nil {
		t.Errorf("unset: %d", o.InputHistory)
	}
	for _, tc := range []struct{ mib, want int }{{0, -1}, {1, 1 << 20}, {64, 64 << 20}} {
		n := tc.mib
		o := uiOptions(env, dir, config.Config{InputHistoryMiB: &n})
		if o.InputHistory != tc.want || o.Prefs.InputHistoryMiB == nil || *o.Prefs.InputHistoryMiB != n {
			t.Errorf("%d MiB: %d, want %d", n, o.InputHistory, tc.want)
		}
	}
}

// mouse (slice M2.4g, B9) as the UI's Options: unset and true are capture
// on, false starts it off; the Preferences get the value as the file set
// it.
func TestUIOptionsMouse(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	dir := t.TempDir()
	if o := uiOptions(env, dir, config.Config{}); o.MouseOff || o.Prefs.Mouse != nil {
		t.Errorf("unset: off %v", o.MouseOff)
	}
	for _, v := range []bool{true, false} {
		o := uiOptions(env, dir, config.Config{Mouse: &v})
		if o.MouseOff != !v || o.Prefs.Mouse == nil || *o.Prefs.Mouse != v {
			t.Errorf("mouse = %v: off %v", v, o.MouseOff)
		}
	}
}

// up_edits_last (slice M3.5a3, B9) as the UI's Options: unset and false
// are off, true is on; the Preferences get the value as the file set it.
func TestUIOptionsUpEditsLast(t *testing.T) {
	env := uiEnv{getenv: func(string) string { return "" }}
	dir := t.TempDir()
	if o := uiOptions(env, dir, config.Config{}); o.UpEditsLast || o.Prefs.UpEditsLast != nil {
		t.Errorf("unset: on %v", o.UpEditsLast)
	}
	for _, v := range []bool{true, false} {
		o := uiOptions(env, dir, config.Config{UpEditsLast: &v})
		if o.UpEditsLast != v || o.Prefs.UpEditsLast == nil || *o.Prefs.UpEditsLast != v {
			t.Errorf("up_edits_last = %v: on %v", v, o.UpEditsLast)
		}
	}
}

// M3.12c2 C21 (B18): kitty graphics are chosen for rex, with no tmux or
// screen between; any other terminal keeps Bubble Tea's own pick.
func TestUIOptionsKitty(t *testing.T) {
	for _, tc := range []struct {
		term, tmux, sty string
		want            bool
	}{
		{term: "rex", want: true},
		{term: "REX", want: true},
		{term: "rex", tmux: "/tmp/tmux-1/default,1,0"},
		{term: "rex", sty: "1.pts-0.host"},
		{term: ""},
		{term: "Apple_Terminal"},
		{term: "rexx"},
	} {
		vars := map[string]string{"TERM_PROGRAM": tc.term, "TMUX": tc.tmux, "STY": tc.sty}
		env := uiEnv{getenv: func(k string) string { return vars[k] }}
		if got := uiOptions(env, t.TempDir(), config.Config{}).Kitty; got != tc.want {
			t.Errorf("%+v: kitty %v", tc, got)
		}
	}
}
