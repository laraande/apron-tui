// Package sendfile is what /upload does with a file before it is sent
// (docs/DESIGN.md §8.7, "Sending a file", step 1): the file is opened once
// and checked, and its media type is named. It refuses a file that is not
// regular, and one of apron-tui's own, which hold the account token. It also
// lists a folder for Tab in the path (List, §8.8). A HEIC photo it makes
// into a JPEG with a tool of the machine (Converter, "Attaching a file";
// slice M4.2b4, docs/briefs/M4.2b4.md): apron-tui holds no HEVC code. It
// imports only internal/safeopen and internal/preview/exif.
//
// The errors hold the path as it was typed: the caller sanitizes them, as
// any text, before they are drawn (docs/briefs/M4.2a1.md, B6). An
// OwnFolderError holds instead the path of a folder of apron-tui's own, or
// of something in it, whose names come from the disk: it is sanitized the
// same way.
package sendfile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/laraande/apron-tui/internal/safeopen"
)

// The refusals, matched with errors.Is. Their words are the error's own.
var (
	// ErrNotFound: nothing is at the path.
	ErrNotFound = errors.New("not found")
	// ErrOwn: the file is one of apron-tui's own.
	ErrOwn = errors.New("is one of apron-tui's own files")
	// ErrCantTell: whether it is one of apron-tui's own can't be told.
	ErrCantTell = errors.New("can't tell if it is one of apron-tui's own files")
	// ErrChanged: the path no longer leads to the file that was opened.
	ErrChanged = errors.New("changed while it was opened")
	// ErrNoStart: the path is relative, and Env has no start directory.
	ErrNoStart = errors.New("the directory apron-tui started in is not known")
	// ErrNoSize: the file has bytes, though the system gives its size as 0.
	ErrNoSize = errors.New("the system doesn't give its size")
)

// maxEntries is the most entries looked at under apron-tui's own
// directories: past it, whether a file is one of them is not told (B4).
const maxEntries = 10000

// errTooMany: the listing passed maxEntries.
var errTooMany = &refusal{"too many files", ErrCantTell}

// OwnFolderError is the refusal of a file, through no fault of its own, where
// a folder of apron-tui's own stops the check of every file (B4). It matches
// ErrCantTell.
type OwnFolderError struct {
	Folder string // as it is shown, not sanitized
	Err    error  // why it can't be read; nil: it holds too many files
}

func (e *OwnFolderError) Error() string {
	const none = "can't send any file: "
	if e.Err == nil {
		// The limit is maxEntries (TestTooManyWordsGiveTheLimit).
		return none + "too many files in " + e.Folder + " (limit 10,000)"
	}
	var errno syscall.Errno
	why := e.Err.Error()
	if errors.As(e.Err, &errno) {
		why = errno.Error()
	}
	return none + e.Short() + ": " + why
}

// Short is the words for where Error's don't fit whole.
func (e *OwnFolderError) Short() string {
	if e.Err == nil {
		return "too many in " + e.Folder
	}
	return "can't read " + e.Folder
}

// Unwrap makes e match ErrCantTell.
func (e *OwnFolderError) Unwrap() error { return ErrCantTell }

// Tilde is path with the home directory at its start as ~, by whole path
// parts; an unknown home ("") or "/" shortens nothing.
func Tilde(home, path string) string {
	if home == "" || filepath.Clean(home) == "/" {
		return path
	}
	// The home may end in a slash, as $HOME can.
	if rest, ok := strings.CutPrefix(path, filepath.Clean(home)+string(filepath.Separator)); ok {
		return filepath.Join("~", rest)
	}
	return path
}

// Env is what Open is told of the machine and of apron-tui.
type Env struct {
	Start string   // the directory apron-tui started in, "" when not known
	Home  string   // the home directory
	Host  string   // the host name, "" when not known
	Own   []string // the config and state directories: none, or an empty one, refuses every file (B4)
}

// File is an opened file that may be sent. The caller closes File.
type File struct {
	File *os.File
	Size int64
	// Name is the last part of the path typed, the name it is sent under.
	Name string
	// RealPath is where the opened file is, when that is not the typed path
	// made absolute; else "".
	RealPath string
	// Link: the file itself is a symlink; a symlinked folder on the way
	// does not count (docs/briefs/M4.2b1.md, B7, B8).
	Link bool
	// Picture: a PNG, JPEG, GIF or WebP by its name's ending and by its
	// first bytes, which may be another of the four (M4.2b1, B7).
	Picture bool
	// HEIC: a HEIC photo by its name's ending and by its first bytes, which
	// Converter.Convert makes a JPEG of (M4.2b4, B1).
	HEIC bool
	// FromHEIC: File is the JPEG made of one.
	FromHEIC bool
	// Why says why a HEIC could not be converted, "" where it was or nothing
	// tried (M4.2b4, B11).
	Why string
}

// refusal is an error with its own words that matches a sentinel.
type refusal struct {
	words string
	is    error
}

func (r *refusal) Error() string { return r.words }
func (r *refusal) Unwrap() error { return r.is }

// hooks are what a test changes: the steps that depend on the machine.
type hooks struct {
	// afterOpen runs once the file is open, before it is looked at further.
	afterOpen func()
	// fdPath is where the open file is, as the system says it.
	fdPath func(*os.File) (string, error)
	// peek reads one byte of a file whose size is 0.
	peek func(*os.File) (int, error)
}

// Open opens the file typed, once, and checks what was opened.
func Open(typed string, env Env) (*File, error) {
	return open(typed, env, hooks{fdPath: fdPath, peek: peekByte})
}

func open(typed string, env Env, h hooks) (*File, error) {
	abs := absolute(typed, env)
	if abs != "" && !filepath.IsAbs(abs) {
		return nil, &refusal{"can't open " + typed + ": " + ErrNoStart.Error(), ErrNoStart}
	}
	f, fi, err := safeopen.Open(abs, true)
	if err != nil {
		return nil, openRefusal(typed, abs, env.Host, err)
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	if h.afterOpen != nil {
		h.afterOpen()
	}
	real, err := h.fdPath(f)
	if err == nil {
		var at fs.FileInfo
		if at, err = os.Stat(real); err == nil && !os.SameFile(at, fi) {
			err = ErrChanged
		}
	}
	if err != nil {
		return nil, &refusal{typed + " changed while it was opened", ErrChanged}
	}
	if err := ownFile(fi, abs, real, env.Own); err != nil {
		if errors.Is(err, ErrOwn) {
			return nil, &refusal{typed + " is one of apron-tui's own files", ErrOwn}
		}
		var folder *OwnFolderError
		if errors.As(err, &folder) {
			folder.Folder = Tilde(env.Home, folder.Folder)
			return nil, folder
		}
		return nil, &refusal{"can't tell if " + typed + " is one of apron-tui's own files", ErrCantTell}
	}
	if fi.Size() == 0 {
		// B2: as files in /proc are.
		n, err := h.peek(f)
		switch {
		case n > 0:
			return nil, &refusal{"can't open " + typed + ": " + ErrNoSize.Error(), ErrNoSize}
		case err != nil && !errors.Is(err, io.EOF):
			return nil, openRefusal(typed, abs, env.Host, err)
		}
	}
	res := &File{File: f, Size: fi.Size(), Name: filepath.Base(typed)}
	res.Picture = isPicture(f, res.Name)
	res.HEIC = isHEIC(f, res.Name)
	if li, err := os.Lstat(abs); err == nil && li.Mode()&fs.ModeSymlink != 0 {
		res.Link = true
	}
	// B5: compared byte by byte.
	if real != filepath.Clean(abs) {
		res.RealPath = real
	}
	ok = true
	return res, nil
}

// peekByte reads the first byte of f and leaves its offset where it is.
func peekByte(f *os.File) (int, error) { return f.ReadAt(make([]byte, 1), 0) }

// absolute is typed made absolute (B1): a leading "~/", or "~" alone, is the
// home directory, and a relative path is taken from the start directory; it
// stays relative when that is not known.
// It is not cleaned: a ".." after a symlink is the system's to resolve.
func absolute(typed string, env Env) string {
	switch {
	case env.Home != "" && typed == "~":
		return env.Home
	case env.Home != "" && strings.HasPrefix(typed, "~/"):
		return env.Home + "/" + typed[2:]
	case filepath.IsAbs(typed):
		return typed
	case typed == "" || env.Start == "":
		return typed
	}
	return strings.TrimSuffix(env.Start, "/") + "/" + typed
}

func openRefusal(typed, abs, host string, err error) error {
	var nr *safeopen.NotRegularError
	switch {
	case errors.As(err, &nr):
		return &safeopen.NotRegularError{Path: typed, Mode: nr.Mode}
	case errors.Is(err, fs.ErrNotExist):
		on := ""
		if host != "" {
			on = " on " + host
		}
		return &refusal{"not found" + on + ": " + abs + " (the file must be on this machine)", ErrNotFound}
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return &refusal{"can't open " + typed + ": " + errno.Error(), errno}
	}
	return &refusal{"can't open " + typed + ": " + err.Error(), err}
}

// ownFile says whether the opened file is one of apron-tui's own (B3): nil
// it is not, ErrOwn it is; that can't be told (B4): an *OwnFolderError, or
// ErrCantTell where there is no folder to name. abs is the typed path made
// absolute, real the descriptor's.
func ownFile(fi fs.FileInfo, abs, real string, own []string) error {
	if len(own) == 0 || slices.Contains(own, "") {
		return ErrCantTell // the caller doesn't know them
	}
	paths := []string{real}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		paths = append(paths, resolved)
	}
	for _, dir := range own {
		dirs := []string{filepath.Clean(dir)}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dirs = append(dirs, resolved)
		}
		for _, d := range dirs {
			for _, p := range paths {
				if p == d || strings.HasPrefix(p, strings.TrimSuffix(d, "/")+"/") {
					return ErrOwn
				}
			}
		}
	}
	w := walk{file: fi, seen: map[[2]uint64]bool{}}
	// The one with the most entries counted is named for too many.
	fullest, most := "", 0
	for _, dir := range own {
		before := w.entries
		err := w.root(dir)
		if n := w.entries - before; n > most {
			fullest, most = dir, n
		}
		if errors.Is(err, errTooMany) {
			return &OwnFolderError{Folder: fullest}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// walk lists what is under apron-tui's own directories, looking for one
// file by its device and inode.
type walk struct {
	file    fs.FileInfo
	seen    map[[2]uint64]bool // the directories looked at, each once
	dirs    []string           // those still to list
	entries int
}

func (w *walk) root(dir string) error {
	fi, err := os.Stat(dir)
	switch {
	case gone(err):
		return nil
	case err != nil:
		return &OwnFolderError{dir, err}
	}
	if err := w.look(dir, fi); err != nil {
		return err
	}
	for len(w.dirs) > 0 {
		d := w.dirs[len(w.dirs)-1]
		w.dirs = w.dirs[:len(w.dirs)-1]
		if err := w.list(d); err != nil {
			return err
		}
	}
	return nil
}

// look takes what a path leads to: the file, or a directory to list.
func (w *walk) look(path string, fi fs.FileInfo) error {
	if !fi.IsDir() {
		if os.SameFile(w.file, fi) {
			return ErrOwn
		}
		return nil
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ErrCantTell
	}
	key := [2]uint64{uint64(st.Dev), uint64(st.Ino)} //nolint:unconvert // the types differ between systems
	if !w.seen[key] {
		w.seen[key] = true
		w.dirs = append(w.dirs, path)
	}
	return nil
}

func (w *walk) list(dir string) error {
	d, err := os.Open(dir)
	switch {
	case gone(err):
		return nil
	case err != nil:
		return &OwnFolderError{dir, err}
	}
	defer d.Close()
	for {
		entries, err := d.ReadDir(256)
		for _, e := range entries {
			if w.entries++; w.entries > maxEntries {
				return errTooMany
			}
			if err := w.entry(dir + "/" + e.Name()); err != nil {
				return err
			}
		}
		switch {
		case errors.Is(err, io.EOF) || gone(err):
			return nil
		case err != nil:
			return &OwnFolderError{dir, err}
		}
	}
}

func (w *walk) entry(path string) error {
	at := path // what an error names
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrPermission):
		// The folder can't be looked into. Any other error is the entry's
		// own, as a dead mount's.
		at = path[:max(strings.LastIndexByte(path, '/'), 0)]
	case err == nil && fi.Mode()&fs.ModeSymlink != 0:
		// A symlink counts as what it points to; one that leads nowhere,
		// or around, is passed over. One whose target can't be looked at
		// is named itself.
		fi, err = os.Stat(path)
	}
	switch {
	case gone(err):
		return nil
	case err != nil:
		return &OwnFolderError{at, err}
	}
	return w.look(path, fi)
}

// gone reports that nothing is there to look at: an entry removed since it
// was listed, a symlink to nothing, or a loop of symlinks.
func gone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}
