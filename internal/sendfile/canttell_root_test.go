package sendfile

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The config or state directory itself can't be looked at: it is named, as a
// symlink to it is (docs/briefs/fix-upload-large-state-folder.md, F2).
func TestOpenOwnRootCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads all")
	}
	d := dir(t)
	file := write(t, d+"/file", "x")
	write(t, d+"/shut/state/f", "")
	link(t, d+"/shut/state", d+"/pointer")
	if err := os.Chmod(d+"/shut", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(d+"/shut", 0o700) })
	for _, own := range []string{d + "/shut/state", d + "/pointer"} {
		f, err := Open(file, Env{Home: d, Own: []string{own}})
		if err == nil {
			f.File.Close()
		}
		want := "can't send any file: can't read ~" + own[len(d):] + ": permission denied"
		if !errors.Is(err, ErrCantTell) || err.Error() != want {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

// F3: whole path parts only; an unknown home and "/" shorten nothing.
func TestTilde(t *testing.T) {
	for _, tc := range []struct{ home, path, want string }{
		{"/home/a", "/home/a/.config/apron-tui", "~/.config/apron-tui"},
		{"/home/a/", "/home/a/x", "~/x"},
		{"/home/a", "/home/ab/x", "/home/ab/x"},
		{"/home/a", "/home/a", "/home/a"},
		{"/", "/home/a", "/home/a"},
		{"//", "/home/a", "/home/a"},
		{"", "/home/a", "/home/a"},
	} {
		if got := Tilde(tc.home, tc.path); got != tc.want {
			t.Errorf("Tilde(%q, %q) = %q, want %q", tc.home, tc.path, got, tc.want)
		}
	}
}

// An entry that can't be looked at for a reason of its own, as a dead mount,
// is named itself: the folder around it reads fine (F2). Here its path is
// longer than the system takes, though its folder's is not.
func TestOpenEntryCannotBeRead(t *testing.T) {
	d := dir(t)
	file := write(t, d+"/file", "x")
	name := strings.Repeat("n", 200)
	write(t, d+"/state/"+name, "")
	own := d + "/state"
	for {
		if _, err := os.Stat(own + "/."); err != nil {
			break
		}
		own += "/."
	}
	f, err := Open(file, Env{Own: []string{own}})
	if err == nil {
		f.File.Close()
	}
	want := "can't send any file: can't read " + own + "/" + name + ": file name too long"
	if !errors.Is(err, ErrCantTell) || err.Error() != want {
		t.Errorf("%v\nwant %s", err, want)
	}
}

// The limit in the words is the one the listing stops at.
func TestTooManyWordsGiveTheLimit(t *testing.T) {
	got := strings.ReplaceAll((&OwnFolderError{Folder: "f"}).Error(), ",", "")
	if want := "(limit " + strconv.Itoa(maxEntries) + ")"; !strings.Contains(got, want) {
		t.Errorf("%q, want %q in it", got, want)
	}
}
