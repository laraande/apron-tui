package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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

// A typo in servers.toml is an error, not an empty server list.
func TestLoadUnknownServersKey(t *testing.T) {
	for _, body := range []string{"[[servers]]\naddress = \"x\"\n", "[[server]]\nadress = \"x\"\n"} {
		d := cfgDir(t)
		write(t, filepath.Join(d, ServersFile), body, 0o600)
		if _, err := Load(d); err == nil || !strings.Contains(err.Error(), "unknown key") {
			t.Errorf("%q: %v", body, err)
		}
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
	os.Mkdir(dir, 0o700)
	target := filepath.Join(t.TempDir(), "servers.toml")
	os.WriteFile(target, nil, 0o600)
	link := filepath.Join(dir, ServersFile)
	os.Symlink(target, link)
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
	os.Chmod(target, 0o666)
	if err := WriteServers(dir, nil); !errors.Is(err, ErrUnsafe) {
		t.Errorf("writable target: %v", err)
	}
}

func TestWriteServersUnsafeDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	os.Mkdir(dir, 0o700)
	os.Chmod(dir, 0o777)
	if err := WriteServers(dir, nil); !errors.Is(err, ErrUnsafe) {
		t.Errorf("WriteServers = %v", err)
	}
}
