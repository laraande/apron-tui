package sendfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// dir is a temporary directory by its real path: on a Mac /var is a symlink.
func dir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// noOwn are directories of apron-tui's own that hold nothing.
func noOwn(t *testing.T) []string {
	t.Helper()
	return []string{t.TempDir(), t.TempDir()}
}

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func link(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// opened opens typed and gives what it read; the file is closed.
func opened(t *testing.T, typed string, env Env) (File, string, error) {
	t.Helper()
	f, err := Open(typed, env)
	if err != nil {
		return File{}, "", err
	}
	defer f.File.Close()
	b, err := io.ReadAll(f.File)
	if err != nil {
		t.Fatal(err)
	}
	return *f, string(b), nil
}

// B1.
func TestOpenPaths(t *testing.T) {
	d := dir(t)
	env := Env{Start: d + "/start", Home: d + "/home", Own: noOwn(t)}
	write(t, d+"/start/a.txt", "relative")
	write(t, d+"/start/~name/x", "under it")
	write(t, d+"/home/b.txt", "home")
	write(t, d+"/c.txt", "absolute")
	for typed, want := range map[string]string{
		"a.txt": "relative", "./a.txt": "relative", "~/b.txt": "home", d + "/c.txt": "absolute",
		"~name/x": "under it", "../c.txt": "absolute",
	} {
		f, got, err := opened(t, typed, env)
		if err != nil || got != want || f.Name != filepath.Base(typed) || f.RealPath != "" {
			t.Errorf("%q: %q, %+v, %v", typed, got, f, err)
		}
	}
	// "~" alone is the home directory, which is no file.
	_, _, err := opened(t, "~", env)
	if err == nil || err.Error() != "~ is not a regular file (a directory)" {
		t.Error(err)
	}
}

// B1, B6: without a start directory a relative path is refused, not taken
// from the root directory.
func TestOpenWithoutStart(t *testing.T) {
	d := dir(t)
	env := Env{Home: d, Own: noOwn(t)}
	write(t, d+"/a", "x")
	for _, typed := range []string{"a", strings.TrimPrefix(d, "/") + "/a", "./a", "../a", "~name/a"} {
		_, _, err := opened(t, typed, env)
		want := "can't open " + typed + ": the directory apron-tui started in is not known"
		if !errors.Is(err, ErrNoStart) || err.Error() != want {
			t.Errorf("%v, want %q", err, want)
		}
	}
	for _, typed := range []string{d + "/a", "~/a"} {
		if _, got, err := opened(t, typed, env); err != nil || got != "x" {
			t.Errorf("%q: %q, %v", typed, got, err)
		}
	}
	if _, _, err := opened(t, "", env); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing typed: %v", err)
	}
}

// B2, B6: a file with bytes, though the system gives its size as 0. The look
// at it leaves the file's offset where it is.
func TestOpenSizeNotGiven(t *testing.T) {
	d := dir(t)
	env := Env{Start: d, Own: noOwn(t)}
	write(t, d+"/empty", "")
	write(t, d+"/full", "content")
	peeked := 0
	peek := func(n int, err error) hooks {
		return hooks{fdPath: fdPath, peek: func(*os.File) (int, error) { peeked++; return n, err }}
	}
	check := func(typed string, h hooks, is error, want string) {
		t.Helper()
		f, err := open(typed, env, h)
		if err == nil {
			f.File.Close()
		}
		if !errors.Is(err, is) || err.Error() != want {
			t.Errorf("%s: %v, want %q", typed, err, want)
		}
	}
	check("empty", peek(1, nil), ErrNoSize, "can't open empty: the system doesn't give its size")
	check("empty", peek(0, &fs.PathError{Op: "read", Path: "/secret", Err: syscall.EIO}), syscall.EIO,
		"can't open empty: "+syscall.EIO.Error())
	if peeked != 2 {
		t.Errorf("looked %d times", peeked)
	}
	// A file with a size is not looked at.
	f, err := open("full", env, peek(1, nil))
	if err != nil || peeked != 2 {
		t.Fatalf("%v, looked %d times", err, peeked)
	}
	defer f.File.Close()
	if n, err := peekByte(f.File); n != 1 || err != nil {
		t.Errorf("%d, %v", n, err)
	}
	if at, err := f.File.Seek(0, io.SeekCurrent); at != 0 || err != nil {
		t.Errorf("the offset is %d, %v", at, err)
	}
	if runtime.GOOS == "linux" {
		check("/proc/version", hooks{fdPath: fdPath, peek: peekByte}, ErrNoSize,
			"can't open /proc/version: the system doesn't give its size")
	}
}

// B2, B6.
func TestOpenKinds(t *testing.T) {
	d := dir(t)
	env := Env{Start: d, Own: noOwn(t)}
	if err := os.Mkdir(d+"/sub", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(d+"/fifo", 0o600); err != nil {
		t.Fatal(err)
	}
	link(t, d+"/fifo", d+"/tofifo")
	write(t, d+"/empty", "")
	write(t, d+"/real", "content")
	link(t, d+"/real", d+"/sym")
	for typed, want := range map[string]string{
		"sub":       "sub is not a regular file (a directory)",
		"fifo":      "fifo is not a regular file (a named pipe)",
		"tofifo":    "tofifo is not a regular file (a named pipe)",
		"/dev/zero": "/dev/zero is not a regular file (a device)",
	} {
		done := make(chan error, 1)
		go func() {
			_, err := Open(typed, env)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil || err.Error() != want {
				t.Errorf("%q: %v, want %q", typed, err, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q: the open waits", typed)
		}
	}
	if f, got, err := opened(t, "empty", env); err != nil || got != "" || f.Size != 0 {
		t.Errorf("empty: %+v, %v", f, err)
	}
	if f, got, err := opened(t, "sym", env); err != nil || got != "content" {
		t.Errorf("symlink: %+v, %v", f, err)
	}
}

// B3.
func TestOwnFilesRefused(t *testing.T) {
	d := dir(t)
	state, config, elsewhere := d+"/x/state", d+"/config", d+"/elsewhere"
	account := write(t, state+"/servers/k/account.json", "token")
	real := write(t, elsewhere+"/dotfiles/config.toml", "cfg")
	link(t, elsewhere+"/dotfiles", config) // the config directory is a symlink
	outside := write(t, elsewhere+"/outside", "pointed to")
	link(t, outside, state+"/pointer")
	under := write(t, elsewhere+"/tree/deep/file", "under a linked directory")
	link(t, elsewhere+"/tree", state+"/tree")
	link(t, account, d+"/tosecret")
	link(t, d+"/x", d+"/y") // a symlinked parent of the state directory
	if err := os.Link(account, d+"/hard"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d+"/start", 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, d+"/fine", "fine")
	for name, env := range map[string]Env{
		"as given":               {Start: d + "/start", Own: []string{config, state}},
		"through the link above": {Start: d + "/start", Own: []string{config, d + "/y/state"}},
	} {
		for _, typed := range []string{
			account, d + "/tosecret", "../x/state/servers/k/account.json", d + "/y/state/servers/k/account.json",
			d + "/hard", config + "/config.toml", real, outside, under, state + "/pointer", state + "/tree/deep/file",
		} {
			f, err := Open(typed, env)
			if err == nil {
				f.File.Close()
			}
			if !errors.Is(err, ErrOwn) || err.Error() != typed+" is one of apron-tui's own files" {
				t.Errorf("%s: %s: %v", name, typed, err)
			}
		}
		if _, got, err := opened(t, d+"/fine", env); err != nil || got != "fine" {
			t.Errorf("%s: another file: %v", name, err)
		}
	}
}

// B4.
func TestOpenOwnFilesCannotBeTold(t *testing.T) {
	d := dir(t)
	file := write(t, d+"/file", "x")
	open := func(own ...string) error {
		f, err := Open(file, Env{Own: own})
		if err == nil {
			f.File.Close()
		}
		return err
	}
	refused := func(name string, err error, want string) {
		t.Helper()
		if !errors.Is(err, ErrCantTell) || err.Error() != want {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	// With no directory named there is no folder to name.
	cantTell := func(name string, err error) {
		t.Helper()
		refused(name, err, "can't tell if "+file+" is one of apron-tui's own files")
	}
	cantRead := func(name string, err error, folder string) {
		t.Helper()
		refused(name, err, "can't send any file: can't read "+folder+": permission denied")
	}
	tooMany := func(name string, err error, folder string) {
		t.Helper()
		refused(name, err, "can't send any file: too many files in "+folder+" (limit 10,000)")
	}
	t.Run("unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads all")
		}
		if err := os.MkdirAll(d+"/closed/inner", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d+"/closed/inner", 0); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(d+"/closed/inner", 0o700) }()
		cantRead("a directory", open(d+"/closed"), d+"/closed/inner")
		// Readable, but what is in it can't be looked at.
		write(t, d+"/listed/f", "x")
		if err := os.Chmod(d+"/listed", 0o400); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(d+"/listed", 0o700) }()
		cantRead("an entry", open(d+"/listed"), d+"/listed")
	})
	t.Run("not named", func(t *testing.T) {
		write(t, d+"/named/f", "")
		cantTell("no directory", open())
		cantTell("an empty one", open(""))
		cantTell("an empty one after another", open(d+"/named", ""))
		cantTell("an empty one before another", open("", d+"/named"))
	})
	t.Run("many", func(t *testing.T) {
		many := d + "/many"
		for i := range maxEntries {
			write(t, fmt.Sprintf("%s/%d", many, i), "")
		}
		if err := open(many); err != nil {
			t.Errorf("%d entries: %v", maxEntries, err)
		}
		// Counted over all the directories: only the sum is past the limit.
		write(t, d+"/one/f", "")
		tooMany("too many in two", open(many, d+"/one"), many)
		write(t, many+"/more", "")
		tooMany("too many", open(many), many)
		// The listing stops at the first entry past the limit, however many
		// come after it.
		for i := range 300 {
			write(t, fmt.Sprintf("%s/more%d", many, i), "")
		}
		fi, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		w := walk{file: fi, seen: map[[2]uint64]bool{}}
		if err := w.root(many); !errors.Is(err, ErrCantTell) || w.entries != maxEntries+1 {
			t.Errorf("%v after %d entries, want %d", err, w.entries, maxEntries+1)
		}
	})
	t.Run("passed over", func(t *testing.T) {
		own := d + "/own"
		write(t, own+"/f", "")
		link(t, d+"/nothing", own+"/dangling")
		link(t, own+"/loop2", own+"/loop1")
		link(t, own+"/loop1", own+"/loop2")
		link(t, own, own+"/self")
		link(t, d+"/file/below", own+"/through-a-file")
		if err := open(own, d+"/missing", own+"/loop1"); err != nil {
			t.Error(err)
		}
	})
}

// An entry removed between its listing and its look is passed over.
func TestEntryGone(t *testing.T) {
	d := dir(t)
	w := walk{seen: map[[2]uint64]bool{}}
	if err := w.entry(d + "/gone"); err != nil {
		t.Error(err)
	}
	if err := w.list(d + "/gone"); err != nil {
		t.Error(err)
	}
}

// B5.
func TestOpenResult(t *testing.T) {
	d := dir(t)
	env := Env{Start: d, Own: noOwn(t)}
	write(t, d+"/pics/a.png", "picture")
	link(t, d+"/pics/a.png", d+"/shot.png")
	f, got, err := opened(t, "shot.png", env)
	if err != nil || f.Size != 7 || f.Name != "shot.png" || f.RealPath != d+"/pics/a.png" || got != "picture" {
		t.Errorf("%+v, %q, %v", f, got, err)
	}

	// Another file at the same path after the open is not what is read.
	write(t, d+"/swap", "the first")
	write(t, d+"/other", "the second")
	sent, err := Open("swap", env)
	if err != nil {
		t.Fatal(err)
	}
	defer sent.File.Close()
	if err := os.Rename(d+"/other", d+"/swap"); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(sent.File); err != nil || string(b) != "the first" {
		t.Errorf("%q, %v", b, err)
	}
}

// B5, B6.
func TestOpenRefusals(t *testing.T) {
	d := dir(t)
	env := Env{Start: d, Host: "pi5", Own: noOwn(t)}
	link(t, d+"/nothing", d+"/dangling")
	for _, typed := range []string{"nothing", "dangling"} {
		_, err := Open(typed, env)
		want := "not found on pi5: " + d + "/" + typed + " (the file must be on this machine)"
		if !errors.Is(err, ErrNotFound) || err.Error() != want {
			t.Errorf("%v, want %q", err, want)
		}
	}
	_, err := Open("nothing", Env{Start: d, Own: noOwn(t)})
	if want := "not found: " + d + "/nothing (the file must be on this machine)"; err == nil || err.Error() != want {
		t.Errorf("%v, want %q", err, want)
	}

	write(t, d+"/secret", "x")
	if err := os.Chmod(d+"/secret", 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		_, err = Open("secret", env)
		if err == nil || err.Error() != "can't open secret: permission denied" || !errors.Is(err, fs.ErrPermission) {
			t.Error(err)
		}
	}

	write(t, d+"/moved", "x")
	for name, h := range map[string]hooks{
		"removed": {fdPath: fdPath, afterOpen: func() { _ = os.Remove(d + "/moved") }},
		"replaced": {fdPath: func(*os.File) (string, error) {
			return write(t, d+"/another", "y"), nil
		}},
		"no path": {fdPath: func(*os.File) (string, error) { return "", errors.New("no /proc") }},
	} {
		write(t, d+"/moved", "x")
		f, err := open("moved", env, h)
		if err == nil {
			f.File.Close()
		}
		// Linux says " (deleted)" of a removed file, macOS keeps the path.
		if !errors.Is(err, ErrChanged) || err.Error() != "moved changed while it was opened" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Open("", env); err == nil || !strings.HasPrefix(err.Error(), "not found") {
		t.Error(err)
	}
}
