package sendfile

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// shortDir is a temporary directory whose path is short enough for a
// socket in it.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path string) {
	t.Helper()
	must(t, os.WriteFile(path, []byte("x"), 0o600))
}

func names(l Listing) []string {
	var out []string
	for _, e := range l.Entries {
		if e.Dir {
			out = append(out, e.Name+"/")
		} else {
			out = append(out, e.Name)
		}
	}
	return out
}

// C9 (B7): files and folders and symlinks to them, by name ignoring case,
// equal ones by their bytes; a pipe, a socket and a symlink to nothing or
// to a pipe are left out.
func TestListKinds(t *testing.T) {
	dir := shortDir(t)
	put(t, filepath.Join(dir, "b.txt"))
	put(t, filepath.Join(dir, "A.txt"))
	put(t, filepath.Join(dir, ".hidden"))
	must(t, os.Mkdir(filepath.Join(dir, "Bdir"), 0o700))
	must(t, os.Symlink("b.txt", filepath.Join(dir, "c-file")))
	must(t, os.Symlink("Bdir", filepath.Join(dir, "d-dir")))
	must(t, os.Symlink("gone", filepath.Join(dir, "e-gone")))
	must(t, os.Symlink("e-loop", filepath.Join(dir, "e-loop")))
	must(t, syscall.Mkfifo(filepath.Join(dir, "f-pipe"), 0o600))
	must(t, os.Symlink("f-pipe", filepath.Join(dir, "g-topipe")))
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	must(t, err)
	defer l.Close()
	got, err := List("", Env{Start: dir})
	must(t, err)
	want := []string{".hidden", "A.txt", "b.txt", "Bdir/", "c-file", "d-dir/"}
	if !slices.Equal(names(got), want) || got.More {
		t.Errorf("%q more %v, want %q", names(got), got.More, want)
	}
}

func TestListSortsCaseTwins(t *testing.T) {
	e := []Entry{{Name: "b"}, {Name: "a.png"}, {Name: "A.png"}, {Name: "_x"}}
	sortEntries(e)
	if got := names(Listing{Entries: e}); !slices.Equal(got, []string{"_x", "A.png", "a.png", "b"}) {
		t.Errorf("%q", got)
	}
}

// The folder typed is taken as Open takes a path.
func TestListPaths(t *testing.T) {
	dir := shortDir(t)
	must(t, os.MkdirAll(filepath.Join(dir, "home", "p"), 0o700))
	put(t, filepath.Join(dir, "home", "p", "in"))
	env := Env{Start: filepath.Join(dir, "home"), Home: filepath.Join(dir, "home")}
	for _, folder := range []string{"p/", "~/p/", filepath.Join(dir, "home", "p") + "/", "p/../p/"} {
		l, err := List(folder, env)
		if err != nil || !slices.Equal(names(l), []string{"in"}) {
			t.Errorf("%q: %q %v", folder, names(l), err)
		}
	}
	for folder, want := range map[string]string{"": "~", "p/": "p", "~/p/": "~/p", "/": "/", "//": "/"} {
		if got := FolderName(folder, env); got != want {
			t.Errorf("FolderName(%q) = %q, want %q", folder, got, want)
		}
	}
	env.Start = filepath.Join(dir, "home", "p")
	if got := FolderName("", env); got != "~/p" {
		t.Errorf("%q", got)
	}
	if got := FolderName("", Env{Start: "/srv", Home: "/home/a"}); got != "/srv" {
		t.Errorf("%q", got)
	}
}

// C11, C17 (B12): a pipe, a device and a file given as the folder are
// refused without blocking, each failure with its words.
func TestListRefuses(t *testing.T) {
	dir := shortDir(t)
	put(t, filepath.Join(dir, "a.png"))
	must(t, syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600))
	must(t, os.Mkdir(filepath.Join(dir, "shut"), 0o700))
	must(t, os.Chmod(filepath.Join(dir, "shut"), 0))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "shut"), 0o700) })
	env := Env{Start: dir}
	type want struct {
		words string
		is    error
	}
	cases := map[string]want{
		"pipe/":      {"pipe is not a folder", ErrNotFolder},
		"/dev/null/": {"/dev/null is not a folder", ErrNotFolder},
		"a.png/":     {"a.png is not a folder", ErrNotFolder},
		"nope/":      {"no such folder: nope", ErrNoFolder},
		"shut/":      {"can't read shut: permission denied", syscall.EACCES},
	}
	if os.Getuid() == 0 {
		delete(cases, "shut/")
	}
	for folder, w := range cases {
		done := make(chan error, 1)
		go func() {
			_, err := List(folder, env)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil || err.Error() != w.words || !errors.Is(err, w.is) {
				t.Errorf("%q: %v, want %q", folder, err, w.words)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q: blocked", folder)
		}
	}
	_, err := List("Pictures/", Env{})
	var fe *FolderError
	if !errors.As(err, &fe) || !errors.Is(err, ErrNoStart) ||
		fe.Words("…es") != "can't read …es: the directory apron-tui started in is not known" || fe.Folder != "Pictures" {
		t.Errorf("%v", err)
	}
}

// C10 (B7): a symlink that is never told is listed as a file, the others
// as what they are, and the listing ends. In the first part the time is
// synctest's: the wait ends only once every other look has ended, however
// slow the machine is.
func TestListSymlinkNeverTold(t *testing.T) {
	dir := shortDir(t)
	must(t, os.Mkdir(filepath.Join(dir, "d"), 0o700))
	for i := range 20 {
		must(t, os.Symlink("d", filepath.Join(dir, "ok"+strconv.Itoa(i+10))))
	}
	must(t, os.Symlink("d", filepath.Join(dir, "stuck")))
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		h := listHooks{wait: linkWait, slots: make(chan struct{}, linkSlots), stat: func(p string) (fs.FileInfo, error) {
			if filepath.Base(p) == "stuck" {
				<-release
			}
			return os.Stat(p)
		}}
		l, err := list("", Env{Start: dir}, h)
		must(t, err)
		if len(l.Entries) != 22 {
			t.Fatalf("%d entries", len(l.Entries))
		}
		for _, e := range l.Entries {
			if e.Dir == (e.Name == "stuck") {
				t.Errorf("%+v", e)
			}
		}
	})
	// With no slot left, every symlink is a file, with no wait: the hour is
	// real.
	h := listHooks{wait: time.Hour, slots: make(chan struct{}), stat: os.Stat}
	l, err := list("", Env{Start: dir}, h)
	must(t, err)
	if len(l.Entries) != 22 || !slices.ContainsFunc(l.Entries, func(e Entry) bool { return e.Name == "ok10" && !e.Dir }) {
		t.Errorf("%q", names(l))
	}
}

// C18 (B13): 20,001 names stop the read at 20,000, with More.
func TestListBound(t *testing.T) {
	dir := shortDir(t)
	for i := range MaxNames {
		f, err := os.Create(filepath.Join(dir, strconv.Itoa(i)))
		must(t, err)
		must(t, f.Close())
	}
	l, err := List("", Env{Start: dir})
	must(t, err)
	if len(l.Entries) != MaxNames || l.More {
		t.Fatalf("%d, more %v", len(l.Entries), l.More)
	}
	put(t, filepath.Join(dir, "one-more"))
	l, err = List("", Env{Start: dir})
	must(t, err)
	if len(l.Entries) != MaxNames || !l.More {
		t.Fatalf("%d, more %v", len(l.Entries), l.More)
	}
}
