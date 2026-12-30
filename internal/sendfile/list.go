package sendfile

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// What Tab lists in the path of /upload (docs/DESIGN.md §8.8; slice
// M4.2a5, docs/briefs/M4.2a5.md): the files and folders of one folder,
// and symlinks to them. Listing can block, on a dead mount for one, so
// the caller runs it apart from the screen.

const (
	// MaxNames is the most names of a folder that are read, in the
	// system's order (B13).
	MaxNames = 20000
	// linkWait is what all symlinks of one folder get together (B7).
	linkWait = time.Second
	// linkWorkers is the most symlinks of one folder looked at at once.
	linkWorkers = 8
	// linkSlots is the most looks at symlinks that run at once over all
	// listings: a look that never ends holds its thread for good.
	linkSlots = 64
)

var statSlots = make(chan struct{}, linkSlots)

// The failures of a listing, matched with errors.Is; ErrNoStart is one
// too.
var (
	// ErrNoFolder: nothing is at the folder's path.
	ErrNoFolder = errors.New("no such folder")
	// ErrNotFolder: what is there, or on the way there, is no folder.
	ErrNotFolder = errors.New("is not a folder")
)

// Entry is a name in a folder: a folder's, or a symlink to one, has Dir.
type Entry struct {
	Name string
	Dir  bool
}

// Listing is what a folder holds, sorted by name ignoring case, equal ones
// by their bytes. More: the folder has more names than were read.
type Listing struct {
	Entries []Entry
	More    bool
}

// FolderError is a listing that failed. Its words name the folder as
// FolderName does.
type FolderError struct {
	Folder string
	words  func(folder string) string
	is     error
}

func (e *FolderError) Error() string { return e.words(e.Folder) }
func (e *FolderError) Unwrap() error { return e.is }

// Words is the failure's words with the folder named folder, for a caller
// that has to cut it.
func (e *FolderError) Words(folder string) string { return e.words(folder) }

// FolderName names folder, the part of a path up to its last "/", as the
// user is told of it (B8): as typed without the last "/", "/" for the
// root, and for an empty one the start directory, with ~ for the home
// directory; "." where that is not known.
func FolderName(folder string, env Env) string {
	if folder != "" {
		if t := strings.TrimRight(folder, "/"); t != "" {
			return t
		}
		return "/"
	}
	home := strings.TrimRight(env.Home, "/")
	switch {
	case env.Start == "":
		return "."
	case env.Home != "" && env.Start == env.Home:
		return "~"
	case home != "" && strings.HasPrefix(env.Start, home+"/"):
		return "~" + env.Start[len(home):]
	}
	return env.Start
}

// listHooks are what a test changes of a listing.
type listHooks struct {
	stat  func(string) (fs.FileInfo, error)
	wait  time.Duration
	slots chan struct{}
}

// List reads the folder typed, the part of a path up to its last "/", ""
// for the start directory.
func List(folder string, env Env) (Listing, error) {
	return list(folder, env, listHooks{stat: os.Stat, wait: linkWait, slots: statSlots})
}

func list(folder string, env Env, h listHooks) (Listing, error) {
	name := FolderName(folder, env)
	abs := env.Start
	if folder != "" {
		abs = absolute(folder, env)
	}
	if !filepath.IsAbs(abs) {
		return Listing{}, &FolderError{name, func(n string) string {
			return "can't read " + n + ": " + ErrNoStart.Error()
		}, ErrNoStart}
	}
	// O_DIRECTORY refuses a FIFO or a device without opening it, and
	// O_NONBLOCK keeps the open from blocking on one.
	d, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return Listing{}, folderFailure(name, err)
	}
	defer d.Close()
	var out Listing
	var links []string
	read := 0
	for read < MaxNames {
		entries, err := d.ReadDir(min(256, MaxNames-read))
		read += len(entries)
		for _, e := range entries {
			switch t := e.Type(); {
			case t&fs.ModeSymlink != 0:
				links = append(links, e.Name())
			case t.IsDir():
				out.Entries = append(out.Entries, Entry{e.Name(), true})
			case t.IsRegular():
				out.Entries = append(out.Entries, Entry{e.Name(), false})
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Listing{}, folderFailure(name, err)
		}
	}
	if read >= MaxNames {
		more, _ := d.ReadDir(1)
		out.More = len(more) > 0
	}
	out.Entries = append(out.Entries, followLinks(strings.TrimSuffix(abs, "/")+"/", links, h)...)
	sortEntries(out.Entries)
	return out, nil
}

func sortEntries(entries []Entry) {
	type keyed struct {
		key string
		e   Entry
	}
	ks := make([]keyed, len(entries))
	for i, e := range entries {
		ks[i] = keyed{strings.ToLower(e.Name), e}
	}
	slices.SortFunc(ks, func(a, b keyed) int {
		return cmp.Or(strings.Compare(a.key, b.key), strings.Compare(a.e.Name, b.e.Name))
	})
	for i, k := range ks {
		entries[i] = k.e
	}
}

// followLinks is what the symlinks names in dir lead to (B7): a file or a
// folder; one that leads to neither, or nowhere, is left out. All of them
// get h.wait together: one not told by then is listed as a file, so that a
// dead mount behind one does not hold up the folder.
func followLinks(dir string, names []string, h listHooks) []Entry {
	if len(names) == 0 {
		return nil
	}
	type told struct {
		i    int
		info fs.FileInfo
		err  error
	}
	jobs := make(chan int, len(names))
	for i := range names {
		jobs <- i
	}
	close(jobs)
	results := make(chan told, len(names))
	done := make(chan struct{})
	defer close(done)
	workers := 0
start:
	for range min(len(names), linkWorkers) {
		select {
		case h.slots <- struct{}{}:
		default:
			break start
		}
		workers++
		go func() {
			defer func() { <-h.slots }()
			for i := range jobs {
				select {
				case <-done:
					return
				default:
				}
				fi, err := h.stat(dir + names[i])
				results <- told{i, fi, err}
			}
		}()
	}
	answers := make([]*told, len(names))
	if workers > 0 {
		late := time.NewTimer(h.wait)
		defer late.Stop()
	wait:
		for range names {
			select {
			case r := <-results:
				answers[r.i] = &r
			case <-late.C:
				break wait
			}
		}
	}
	var out []Entry
	for i, a := range answers {
		switch {
		case a == nil:
			out = append(out, Entry{names[i], false})
		case a.err != nil:
		case a.info.IsDir():
			out = append(out, Entry{names[i], true})
		case a.info.Mode().IsRegular():
			out = append(out, Entry{names[i], false})
		}
	}
	return out
}

func folderFailure(name string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &FolderError{name, func(n string) string { return "no such folder: " + n }, ErrNoFolder}
	case errors.Is(err, syscall.ENOTDIR):
		return &FolderError{name, func(n string) string { return n + " is not a folder" }, ErrNotFolder}
	}
	why := err.Error()
	var errno syscall.Errno
	if errors.As(err, &errno) {
		why, err = errno.Error(), errno
	}
	return &FolderError{name, func(n string) string { return "can't read " + n + ": " + why }, err}
}
