package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/config"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/ui"
)

// prefsOf runs the UI with env and returns the Preferences it was given.
func prefsOf(t *testing.T, env uiEnv, r *uiRun) *ui.Prefs {
	t.Helper()
	if code, stderr := uiTest(t, env); code != 0 {
		t.Fatalf("code %d: %s", code, stderr)
	}
	if r.opts.Prefs == nil {
		t.Fatal("no Prefs")
	}
	return r.opts.Prefs
}

// editorScript writes a shell script that does body to its file ($1),
// and returns its path.
func editorScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// r in the Preferences (slice M2.2h2): a reload reads config.toml alone
// and makes the Options from it; unchanged is Same; a file that does not
// load, or that others may write (V-S-7), is refused with why, the paths
// as shown; a servers.toml that does not load does not stop it.
func TestUIPrefsReload(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "idle_after = \"15m\"\n", "", map[string]string{"LANG": "en_US.UTF-8"}, &r, nil)
	dir, _ := env.configDir()
	env.home = func() (string, error) { return filepath.Dir(dir), nil }
	p := prefsOf(t, env, &r)
	path := filepath.Join(dir, config.ConfigFile)
	write := func(s string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}

	if got := p.Reload(); got.Err != "" || !got.Same || got.Opts.IdleAfter != 15*time.Minute || got.Opts.Prefs == nil {
		t.Errorf("unchanged: %+v", got)
	}
	write("idle_after = \"15m\"\nnotify = [\"status\", \"bell\", \"osc9\"]\nascii = true\nnotfy = []\n", 0o600)
	got := p.Reload()
	o := got.Opts
	if got.Err != "" || got.Same || !o.Bell || !o.Status || !o.ASCII || o.Banner.Forced != notify.OSC9 || o.Prefs == nil ||
		!slices.Equal(o.Prefs.Unknown, []string{"notfy"}) || o.Prefs.Reload == nil || o.Prefs.Edit == nil || o.Prefs.IgnoreInterrupt == nil {
		t.Errorf("changed: %+v", got)
	}
	// The new Preferences compare with the file as now read.
	if again := o.Prefs.Reload(); !again.Same {
		t.Errorf("read again: %+v", again)
	}
	if ch := o.Prefs.Recheck(); ch != (ui.PrefsChange{}) {
		t.Errorf("recheck after the reload: %+v", ch)
	}

	// A servers.toml that does not load: the settings reload all the same.
	if err := os.WriteFile(filepath.Join(dir, config.ServersFile), []byte("[[servers]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.Reload(); got.Err != "" {
		t.Errorf("servers.toml stopped the reload: %s", got.Err)
	}
	if err := os.Remove(filepath.Join(dir, config.ServersFile)); err != nil {
		t.Fatal(err)
	}

	write("idle_after = \"forever\"\n", 0o600)
	if got := p.Reload(); !strings.HasPrefix(got.Err, "idle_after must be") || strings.Contains(got.Err, dir) {
		t.Errorf("broken: %+v", got)
	}
	write("idle_after = \"15m\"\n", 0o666)
	if got := p.Reload(); !strings.Contains(got.Err, "can be written by other users") || strings.Contains(got.Err, dir) {
		t.Errorf("writable by others: %+v", got)
	}
}

// e in the Preferences (slice M2.2h2), with a script as the editor: it
// runs on config.toml itself and the reload applies what it wrote; a path
// is the shell's $1, never its text; the directory is made (0700) when it
// is missing, and the starter file (0600) when config.toml is (slice
// M2.2h6), but only then; and an editor's status other than 0 comes back
// as an exit error.
func TestUIPrefsEdit(t *testing.T) {
	var r uiRun
	ed := editorScript(t, `printf 'notify = ["bell"]\n' >> "$1"`)
	env := uiTestEnv(t, "", "", "", map[string]string{"VISUAL": ed, "EDITOR": "nano"}, &r, nil)
	// A directory whose name the shell would run, were it in its text.
	base := t.TempDir()
	dir := filepath.Join(base, `a b'$(touch pwned)"`, "apron-tui")
	env.configDir = func() (string, error) { return dir, nil }
	p := prefsOf(t, env, &r)
	if p.Editor != "editor" {
		t.Errorf("Editor %q", p.Editor)
	}
	c, created, err := p.Edit()
	if err != nil || !created {
		t.Fatalf("created %v, err %v", created, err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("directory: %v, %v", fi, err)
	}
	path := filepath.Join(dir, config.ConfigFile)
	if b, err := os.ReadFile(path); err != nil || string(b) != string(config.Template(version)) {
		t.Errorf("config.toml before the editor: %v\n%s", err, b)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("config.toml: %v, %v", fi, err)
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "pwned")); err == nil {
		t.Error("the path ran in the shell")
	}
	got := p.Reload()
	if got.Err != "" || got.Same || !got.Opts.Bell || got.Opts.Status {
		t.Errorf("after the editor: %+v", got)
	}
	// Now that it is there, e opens it as it is.
	before, _ := os.ReadFile(path)
	if _, created, err := p.Edit(); err != nil || created {
		t.Errorf("e again: created %v, err %v", created, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("e again changed the file")
	}

	// An editor that exits with an error.
	r = uiRun{}
	env.getenv = func(k string) string { return map[string]string{"EDITOR": editorScript(t, "exit 3")}[k] }
	c, _, err = prefsOf(t, env, &r).Edit()
	if err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := c.Run(); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("exit status: %v", err)
	}
}

// The input's editor (slice M4.1d2, B11): its command gets the draft's file
// as a word of its own, so a path with a space, a quote or a command in it
// is opened, never run.
func TestUIPrefsDraftPath(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"VISUAL": editorScript(t, `printf more >> "$1"`)}, &r, nil)
	base := t.TempDir()
	path := filepath.Join(base, `a b'$(touch pwned)"`, "draft.md")
	if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("draft "), 0o600)); err != nil {
		t.Fatal(err)
	}
	c := prefsOf(t, env, &r).Draft(path)
	c.Dir = base
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "draft more" {
		t.Errorf("file %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(base, "pwned")); err == nil {
		t.Error("the path ran in the shell")
	}
}

// The editor, as git chooses it: $VISUAL, then $EDITOR, then vi; blank is
// unset; its name is its command's base name.
func TestEditorOf(t *testing.T) {
	for _, tc := range []struct {
		env       map[string]string
		cmd, name string
	}{
		{nil, "vi", "vi"},
		{map[string]string{"EDITOR": "nano"}, "nano", "nano"},
		{map[string]string{"VISUAL": "code -w", "EDITOR": "nano"}, "code -w", "code"},
		{map[string]string{"VISUAL": "  ", "EDITOR": "/usr/bin/vim -u NONE"}, "/usr/bin/vim -u NONE", "vim"},
		{map[string]string{"EDITOR": "env LANG=C /opt/bin/nvim -p"}, "env LANG=C /opt/bin/nvim -p", "nvim"},
		{map[string]string{"EDITOR": "/usr/bin/env"}, "/usr/bin/env", "env"},
		{map[string]string{"EDITOR": "/usr/bin/env -i vim"}, "/usr/bin/env -i vim", "vim"},
		{map[string]string{"EDITOR": "env -u FOO nvim"}, "env -u FOO nvim", "nvim"},
		{map[string]string{"EDITOR": "FOO=1 vim -p"}, "FOO=1 vim -p", "vim"},
	} {
		cmd, name := editorOf(func(k string) string { return tc.env[k] })
		if cmd != tc.cmd || name != tc.name {
			t.Errorf("%v: %q, %q; want %q, %q", tc.env, cmd, name, tc.cmd, tc.name)
		}
	}
}

// e with a config.toml that is a symlink to a missing file (a dotfiles
// checkout): nothing is created, and the editor opens the link (slice
// M2.2h6). With a directory that cannot be written, e says why and runs
// nothing.
func TestUIPrefsEditCreate(t *testing.T) {
	var r uiRun
	env := uiTestEnv(t, "", "", "", map[string]string{"EDITOR": "true"}, &r, nil)
	dir := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	env.configDir = func() (string, error) { return dir, nil }
	target := filepath.Join(t.TempDir(), "dotfiles", "config.toml")
	if err := os.Symlink(target, filepath.Join(dir, config.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	c, created, err := prefsOf(t, env, &r).Edit()
	if err != nil || created || c == nil {
		t.Fatalf("over a dangling link: %v, created %v, err %v", c, created, err)
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the link's target was made: %v", err)
	}

	if os.Geteuid() == 0 {
		return // root writes anywhere
	}
	r = uiRun{}
	ro := filepath.Join(t.TempDir(), "apron-tui")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	restoreMode(t, ro, 0o700)
	env.configDir = func() (string, error) { return ro, nil }
	c, created, err = prefsOf(t, env, &r).Edit()
	if err == nil || created || c != nil {
		t.Errorf("unwritable: %v, created %v, err %v", c, created, err)
	}
}
