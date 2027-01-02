// Package config reads the user's configuration: config.toml (settings,
// which the program may create but never rewrites) and servers.toml (the server list,
// docs/DESIGN.md §7.1), and knows where the config and state directories
// are.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/laraande/apron-tui/internal/safeopen"
)

// File names in the config directory.
const (
	ConfigFile  = "config.toml"
	ServersFile = "servers.toml"
)

// ServersVersion is the version of servers.toml this build reads and
// writes. A file without a version is version 1. A build writes a version
// only when it adds a key that an older build would refuse
// (docs/DESIGN.md §7.7).
const ServersVersion = 1

// ErrNewerFile wraps a refusal of a servers.toml written by a newer
// apron-tui. Such a file is neither read nor written (docs/DESIGN.md §7.7).
var ErrNewerFile = errors.New("written by a newer apron-tui")

// ErrUnsafe wraps a refusal of a config file or directory that another user
// could change (V-S-7). The error names the path.
var ErrUnsafe = errors.New("unsafe config")

// Dir is the config directory: $XDG_CONFIG_HOME/apron-tui, or
// ~/.config/apron-tui. The same on macOS: the program runs on servers and
// over SSH, where XDG paths are what people expect.
func Dir() (string, error) {
	return xdg("XDG_CONFIG_HOME", ".config")
}

// StateDir is the state directory (tokens, checkpoints, logs):
// $XDG_STATE_HOME/apron-tui, or ~/.local/state/apron-tui.
func StateDir() (string, error) {
	return xdg("XDG_STATE_HOME", filepath.Join(".local", "state"))
}

func xdg(env, fallback string) (string, error) {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return filepath.Join(d, "apron-tui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, fallback, "apron-tui"), nil
}

// Server is one entry of servers.toml.
type Server struct {
	Address string `toml:"address"`
}

// Config is what the config directory holds.
type Config struct {
	// Servers is the server list, in file order (docs/DESIGN.md §7.1).
	Servers []Server
	// ASCII is config.toml's `ascii`: true draws ASCII glyphs in the UI,
	// false the line glyphs, whatever the locale (docs/DESIGN.md §8.1);
	// nil when the file does not set it, and the locale decides.
	ASCII *bool
	// Mouse is config.toml's `mouse` (docs/DESIGN.md §8.1, slice M2.4g):
	// false starts the UI with mouse capture off; nil when the file does
	// not set it, which is on.
	Mouse *bool
	// UpEditsLast is config.toml's `up_edits_last` (docs/DESIGN.md §8.14,
	// slice M3.5a3): true makes Up in an empty input edit your newest
	// loaded message; nil when the file does not set it, which is false.
	UpEditsLast *bool
	// TerminalLinks is config.toml's `terminal_links` (docs/DESIGN.md §9.3,
	// slice M3.10l): false writes no address as a terminal link; nil when
	// the file does not set it, which is on.
	TerminalLinks *bool
	// AwayAfter and IdleAfter are config.toml's `away_after` and
	// `idle_after` (docs/DESIGN.md §4.5, §8.1): how long focus is out
	// before the status bar says "away", and how long without input the
	// terminal stays attended. 0 when the file does not set them: the
	// defaults (10 s and 5 minutes) are the UI's.
	AwayAfter, IdleAfter time.Duration
	// ReturnKey is config.toml's `return_key` (docs/DESIGN.md §8.3): "cr"
	// (the default) or "lf", what a \n from the keyboard does in a
	// terminal without keyboard enhancements; "" when the file does not
	// set it.
	ReturnKey string
	// AutoPictures is config.toml's `auto_pictures` (docs/DESIGN.md §8.10;
	// slice M4.3a, B1): "off", "download" or "show" (slice M4.3b), "" when
	// not set, which is off.
	AutoPictures string
	// InputHistoryMiB is config.toml's `input_history_mib` (docs/DESIGN.md
	// §8.3, slice M2.3e): the input history's limit in MiB across all
	// rooms, 0 to MaxInputHistoryMiB, 0 turning it off; nil when the file
	// does not set it, which is DefaultInputHistoryMiB.
	InputHistoryMiB *int
	// Notify is config.toml's `notify` (docs/DESIGN.md §8.11): the
	// outputs of what is for you, of "status", "bell", "desktop", "osc9",
	// and "osc777"; nil when the file does not set it, which is ["status"].
	// `notify = []` turns them off.
	Notify []string
	// NotifyAbout is config.toml's `notify_about`: what rings, of
	// "mentions", "replies", "private", and "joined" (the web client's
	// "Notify me about", the triggers of §4.9.2); nil when the file does
	// not set it, which is mentions, replies, and private.
	NotifyAbout []string
	// TitleUnread is config.toml's `title_unread` (docs/DESIGN.md §8.1,
	// slice M3.11a): true makes the window title count what is unread for
	// you; nil when the file does not set it, which is false.
	TitleUnread *bool
	// Unknown is the keys of config.toml this build does not know, sorted:
	// a typo, or a newer build's setting. They are ignored, and the
	// Preferences overlay names them (slice M2.2h2): the file has no
	// version, so an older build must keep working with a newer file
	// (docs/DESIGN.md §7.7).
	Unknown []string
	// Found reports whether config.toml was there; raw is what it held,
	// for Recheck and Same (the Preferences overlay, slices M2.2h1–h2).
	Found bool
	raw   []byte
}

// Same reports whether c and d were read from the same config.toml: both
// without one, or with the same bytes.
func (c Config) Same(d Config) bool {
	return c.Found == d.Found && bytes.Equal(c.raw, d.raw)
}

// NotifyScopes are the values of `notify_about`.
var NotifyScopes = []string{"mentions", "replies", "private", "joined"}

// NotifyOutputs are the values of `notify`: the record in the terminal
// (OSC 7501), the bell, the desktop's banner in the sequence that the
// terminal takes, and the banner as OSC 9 or 777 whatever the terminal.
var NotifyOutputs = []string{"status", "bell", "desktop", "osc9", "osc777"}

// MaxAttendTime bounds away_after and idle_after: a day. A longer time
// would mark rooms read for a terminal nobody has looked at in days.
const MaxAttendTime = 24 * time.Hour

// DefaultInputHistoryMiB and MaxInputHistoryMiB are input_history_mib's
// default and its most (slice M2.3e).
const (
	DefaultInputHistoryMiB = 5
	MaxInputHistoryMiB     = 64
)

type serversFile struct {
	Version int      `toml:"version,omitzero"` // 0: none, which is version 1
	Server  []Server `toml:"server"`
}

// Load reads dir. Missing files and a missing directory are an empty
// configuration. A file or directory that another user owns (other than
// root), or that group or others may write, is refused with its path, so
// that nobody else can choose the servers this program dials (V-S-7). A
// symlink is followed, and the rule applies to its target.
//
// config.toml is checked and parsed; its settings arrive with the code that
// uses them. Keys this build does not know are ignored, so a newer file
// still works; Unknown lists them.
func Load(dir string) (Config, error) {
	c, err := LoadSettings(dir)
	if err != nil {
		return c, err
	}
	c.Servers, err = readServers(dir)
	return c, err
}

// LoadServers reads servers.toml in dir, as Load does, without
// config.toml: what `apron-tui servers` lists, also when the settings do
// not load. The directory is checked as Load checks it.
func LoadServers(dir string) ([]Server, error) {
	if err := checkOwned(dir, true); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return readServers(dir)
}

// readServers reads servers.toml in dir, which the caller has checked.
func readServers(dir string) ([]Server, error) {
	var sf serversFile
	if _, _, err := decode(filepath.Join(dir, ServersFile), &sf, true); err != nil {
		return nil, err
	}
	return sf.Server, nil
}

// ContentError is a file that was read and does not parse, or holds a value
// of the wrong type or a key this build does not know. Err's text may quote
// the file (a key, a word). Error() is safe to show for servers.toml, whose
// addresses may hold a secret: it says what is wrong without Err. For
// config.toml it holds Err. Every other field is safe to show.
type ContentError struct {
	Path string
	Line int // 0 when not known
	// UnknownKey is set when the file parses but holds a key this build
	// does not know, such as [[servers]] for [[server]].
	UnknownKey bool
	// WrongType is set when the file parses but a value is not of the type
	// its key takes, such as [server] for [[server]].
	WrongType bool
	Err       error
	// serverList: the file is servers.toml, so Error leaves Err out.
	serverList bool
}

// Error is what is wrong with the file. For servers.toml it gives the path
// and what else is known without quoting the file: the line number of a
// syntax mistake, or that a key is unknown or a value has the wrong type
// (those two have no line number).
func (e *ContentError) Error() string {
	if !e.serverList {
		return e.Path + ": " + e.Err.Error()
	}
	msg := e.Path + " is not a valid server list"
	const want = "; each server is a [[server]] table with an address"
	switch {
	case e.UnknownKey:
		msg += ": it holds an unknown key" + want
	case e.WrongType:
		msg += ": it holds a value of the wrong type" + want
	}
	if e.Line > 0 {
		msg += " (line " + strconv.Itoa(e.Line) + ")"
	}
	return msg
}

// Unwrap returns the parser's error.
func (e *ContentError) Unwrap() error { return e.Err }

// LoadSettings reads config.toml in dir, as Load does, without
// servers.toml: what a reload applies (slice M2.2h2). The directory is
// checked as Load checks it.
func LoadSettings(dir string) (Config, error) {
	var c Config
	if err := checkOwned(dir, true); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return c, nil
		}
		return c, err
	}
	var settings map[string]any
	raw, found, err := decode(filepath.Join(dir, ConfigFile), &settings, false)
	if err != nil {
		return c, err
	}
	c.Found, c.raw = found, raw
	for _, d := range []struct {
		key string
		to  **bool
	}{{"ascii", &c.ASCII}, {"mouse", &c.Mouse}, {"terminal_links", &c.TerminalLinks}, {"up_edits_last", &c.UpEditsLast}, {"title_unread", &c.TitleUnread}} {
		if v, ok := settings[d.key]; ok {
			b, isBool := v.(bool)
			if !isBool {
				return c, fmt.Errorf("%s: %s must be true or false", filepath.Join(dir, ConfigFile), d.key)
			}
			*d.to = &b
		}
	}
	for _, d := range []struct {
		key string
		to  *time.Duration
	}{{"away_after", &c.AwayAfter}, {"idle_after", &c.IdleAfter}} {
		v, ok := settings[d.key]
		if !ok {
			continue
		}
		t, isString := v.(string)
		n, err := time.ParseDuration(t)
		if !isString || err != nil || n <= 0 || n > MaxAttendTime {
			return c, fmt.Errorf("%s: %s must be a time such as \"10s\" or \"5m\", above 0 and at most 24h", filepath.Join(dir, ConfigFile), d.key)
		}
		*d.to = n
	}
	if v, ok := settings["auto_pictures"]; ok {
		k, isText := v.(string)
		if !isText || k != "off" && k != "download" && k != "show" {
			return c, fmt.Errorf(`%s: auto_pictures must be "off", "download" or "show"`, filepath.Join(dir, ConfigFile))
		}
		c.AutoPictures = k
	}
	if v, ok := settings["return_key"]; ok {
		k, isString := v.(string)
		if !isString || (k != "cr" && k != "lf") {
			return c, fmt.Errorf(`%s: return_key must be "cr" or "lf"`, filepath.Join(dir, ConfigFile))
		}
		c.ReturnKey = k
	}
	if v, ok := settings["input_history_mib"]; ok {
		// A whole number: TOML's integers decode as int64, so 5.0 and "5"
		// are bad values, as a bad away_after is.
		n, isInt := v.(int64)
		if !isInt || n < 0 || n > MaxInputHistoryMiB {
			return c, fmt.Errorf("%s: input_history_mib must be a whole number of MiB from 0 to %d; 0 turns the input history off", filepath.Join(dir, ConfigFile), MaxInputHistoryMiB)
		}
		mib := int(n)
		c.InputHistoryMiB = &mib
	}
	if v, ok := settings["notify"]; ok {
		n, err := outputs(v)
		if err != nil {
			return c, fmt.Errorf("%s: %w", filepath.Join(dir, ConfigFile), err)
		}
		c.Notify = n
	}
	if v, ok := settings["notify_about"]; ok {
		n, err := oneOf(v, NotifyScopes, "notify_about")
		if err != nil || len(n) == 0 {
			// As in the web client, at least one stays on; notify = []
			// turns the bell off.
			return c, fmt.Errorf(`%s: notify_about holds one or more of "mentions", "replies", "private", and "joined"; notify = [] turns notifications off`, filepath.Join(dir, ConfigFile))
		}
		c.NotifyAbout = n
	}
	for k := range settings {
		if !slices.ContainsFunc(Settings, func(s Setting) bool { return s.Key == k }) {
			c.Unknown = append(c.Unknown, k)
		}
	}
	slices.Sort(c.Unknown)
	return c, nil
}

// MakeDir creates the config directory, as login does (mode 0700), for an
// editor to create config.toml in (slice M2.2h2), or Create (h6). It
// never creates a file.
func MakeDir(dir string) error {
	return os.MkdirAll(dir, 0o700)
}

// fileVersion is the version key alone, read before the rest of the file:
// a newer version may change any other key (docs/DESIGN.md §7.7).
type fileVersion struct {
	Version *int `toml:"version"`
}

// versionLine is a top-level "version = N" line, for a file that this
// build cannot parse: a newer version may use newer TOML syntax.
var versionLine = regexp.MustCompile(`^version[ \t]*=[ \t]*([0-9]{1,9})[ \t]*(#.*)?$`)

// checkVersion refuses a servers.toml of a version this build does not
// know. The version is read alone, before the rest (docs/DESIGN.md §7.7).
func checkVersion(path string, b []byte) error {
	var n int
	var fv fileVersion
	if _, err := toml.Decode(string(b), &fv); err == nil {
		if fv.Version == nil {
			return nil
		}
		n = *fv.Version
	} else {
		// Syntax this build does not know: a version line before the first
		// table still says that a newer build wrote the file. Without one,
		// the full decode reports the syntax error.
		found := false
		for line := range strings.Lines(string(b)) {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") {
				break
			}
			if m := versionLine.FindStringSubmatch(line); m != nil {
				n, _ = strconv.Atoi(m[1])
				found = true
				break
			}
		}
		if !found || n <= ServersVersion {
			return nil
		}
	}
	switch {
	case n > ServersVersion:
		return fmt.Errorf("%s was %w (version %d); update apron-tui to use it", path, ErrNewerFile, n)
	case n < 1:
		return fmt.Errorf("%s: unknown version %d", path, n)
	}
	return nil
}

// openFile opens path for reading and returns its descriptor and info.
// It follows a symlink: the rule is for the target. A file that is not
// regular is refused unopened, and one swapped in after the check is
// refused by the descriptor (safeopen.Open); only someone who can write
// the config directory, which checkOwned limits to the user, can swap it.
func openFile(path string) (*os.File, fs.FileInfo, error) {
	f, fi, err := safeopen.Open(path, true)
	return f, fi, wrapOpen(err)
}

// wrapOpen gives safeopen's refusal of a file that is not regular
// ErrUnsafe's prefix.
func wrapOpen(err error) error {
	var nr *safeopen.NotRegularError
	if errors.As(err, &nr) {
		return fmt.Errorf("%w: %w", ErrUnsafe, err)
	}
	return err
}

// CheckRegular checks, without reading it, that path is not a file that
// cannot be read as a config file: a named pipe, a device, a socket or a
// directory (or a symlink to one) is refused with ErrUnsafe. Any other
// open error, such as a missing file or one the user cannot read, is not
// its to refuse: the editor opens the path and shows it.
func CheckRegular(path string) error {
	f, _, err := openFile(path)
	if err != nil {
		var nr *safeopen.NotRegularError
		if errors.As(err, &nr) {
			return err
		}
		return nil
	}
	return f.Close()
}

// decode checks and parses one TOML file, and returns what it held and
// whether it was there; a missing file leaves v as it is. A file that is
// not regular (a named pipe, a device) is refused before it is opened.
// The file is checked through the descriptor it is read from, so it cannot
// be swapped between the check and the read. With strict, the file is
// versioned (ServersVersion) and a key that v does not know is an error,
// so a typo such as [[servers]] is not read as an empty list.
func decode(path string, v any, strict bool) ([]byte, bool, error) {
	f, fi, err := openFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer f.Close()
	if err := checkInfo(path, fi, false); err != nil {
		return nil, false, err
	}
	b, err := readCapped(path, f)
	if err != nil {
		return nil, false, err
	}
	if strict {
		if err := checkVersion(path, b); err != nil {
			return nil, false, err
		}
	}
	md, err := toml.Decode(string(b), v)
	if err != nil {
		ce := &ContentError{Path: path, Err: err, serverList: strict}
		var pe toml.ParseError
		if errors.As(err, &pe) {
			ce.Line = pe.Position.Line
		} else {
			// The parser took the file, so the decoder refused a value: for
			// the types decode is given, each such error is a value of the
			// wrong type. Its line is only in its text.
			ce.WrongType = true
		}
		return nil, false, ce
	}
	if u := md.Undecoded(); strict && len(u) > 0 {
		return nil, false, &ContentError{Path: path, UnknownKey: true, Err: fmt.Errorf("unknown key %s", u[0].String()), serverList: strict}
	}
	return b, true, nil
}

// maxFile is the largest config file accepted; a larger one is refused
// (errTooLarge), never read cut.
const maxFile = 1 << 20

// errTooLarge is readCapped's refusal of a file over maxFile.
var errTooLarge = safeopen.ErrTooLarge

// Change is what Recheck found of config.toml.
type Change struct {
	// Changed: the file is not what Load read, or it came or went.
	Changed bool
	// At is when it was last changed; zero when it is gone or unknown.
	At time.Time
	// Err is why a restart would fail now (Load's error), nil when it
	// would not; also when the file is as read (its mode, servers.toml).
	Err error
	// Settings reports that Err is config.toml's own (LoadSettings fails
	// too), so a reload would not apply it either; false when only
	// servers.toml would stop a restart.
	Settings bool
}

// Recheck reads config.toml in dir again and compares it with what Load
// read into was (the Preferences overlay's notice, slice M2.2h1, its
// mockup's decision 5A). It only reads: nothing watches the file.
func Recheck(dir string, was Config) Change {
	path := filepath.Join(dir, ConfigFile)
	var ch Change
	b, err := readLimited(path)
	// Only a missing file is missing: one refused for its size, or one
	// that cannot be read (a directory, no permission), is there, so a
	// new one is a change.
	found := err == nil || !errors.Is(err, fs.ErrNotExist)
	if found != was.Found || !bytes.Equal(b, was.raw) {
		ch.Changed = true
		if fi, err := os.Stat(path); err == nil {
			ch.At = fi.ModTime()
		}
	}
	if _, err := Load(dir); err != nil {
		ch.Err = err
		_, err := LoadSettings(dir)
		ch.Settings = err != nil
	}
	return ch
}

// readLimited reads path, refusing one over maxFile or not regular, as
// decode does.
func readLimited(path string) ([]byte, error) {
	f, _, err := openFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCapped(path, f)
}

// readCapped reads f whole, or fails when it holds more than maxFile
// bytes: a cut file would parse short and be written back short.
func readCapped(path string, f io.Reader) ([]byte, error) {
	return safeopen.ReadCapped(f, path, maxFile)
}

// checkOwned applies the rule of docs/DESIGN.md §9.6 "The config directory".
func checkOwned(path string, dir bool) error {
	fi, err := os.Stat(path) // follows a symlink: the rule is for the target
	if err != nil {
		return err
	}
	return checkInfo(path, fi, dir)
}

func checkInfo(path string, fi fs.FileInfo, dir bool) error {
	if !dir && !fi.Mode().IsRegular() {
		return wrapOpen(&safeopen.NotRegularError{Path: path, Mode: fi.Mode()})
	}
	if dir && !fi.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrUnsafe, path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() && st.Uid != 0 {
		return fmt.Errorf("%w: %s is owned by another user", ErrUnsafe, path)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: %s can be written by other users (mode %04o); run: chmod go-w %s", ErrUnsafe, path, fi.Mode().Perm(), path)
	}
	return nil
}

// lockFile serializes the writers of servers.toml.
const lockFile = ".servers.lock"

// lockWait is how long UpdateServers waits for another writer.
var lockWait = 10 * time.Second

// UpdateServers changes the server list under a lock, so that two
// processes that change it at once (two tail --save, or one and a logout)
// do not lose each other's change: it loads the list, calls edit, and
// writes the result when edit reports a change.
func UpdateServers(dir string, edit func([]Server) ([]Server, bool)) error {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		// Nothing listed: create the directory only for a change.
		if _, changed := edit(nil); !changed {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkOwned(dir, true); err != nil {
		return err
	}
	unlock, err := lock(filepath.Join(dir, lockFile))
	if err != nil {
		return err
	}
	defer unlock()
	c, err := Load(dir)
	if err != nil {
		return err
	}
	next, changed := edit(c.Servers)
	if !changed {
		return nil
	}
	return WriteServers(dir, next)
}

// lock takes an exclusive flock on path, waiting at most lockWait.
func lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(lockWait); ; {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("%s: another apron-tui process keeps the server list locked", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// WriteServers replaces the server list in servers.toml with servers
// (docs/DESIGN.md §7.1: written by login, logout, and tail --save); use
// UpdateServers to change it. The directory is created with mode 0700 when
// it is missing, and must pass the rule of Load. A symlinked servers.toml
// is written through to its target, whose directory must pass the rule
// too; a symlink that does not resolve is an error, not replaced. The file
// is written whole: comments in it are not kept. A file of a newer version
// is refused (ErrNewerFile), not replaced. An existing servers.toml that is
// not a regular file or is over 1 MiB is refused before it is read.
func WriteServers(dir string, servers []Server) (err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkOwned(dir, true); err != nil {
		return err
	}
	path := filepath.Join(dir, ServersFile)
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return fmt.Errorf("%s is a symlink that does not resolve: %w", path, err)
		}
		if err := checkOwned(filepath.Dir(target), true); err != nil {
			return err
		}
		if err := checkOwned(target, false); err != nil {
			return err
		}
		path = target
	}
	// docs/DESIGN.md §7.7: a newer file is never overwritten. Only its
	// version is looked at: a file this build cannot read is replaced.
	// A file that is not regular, or over maxFile, is refused unread.
	if old, err := readLimited(path); err == nil {
		if err := checkVersion(path, old); errors.Is(err, ErrNewerFile) {
			return err
		}
	} else if errors.Is(err, ErrUnsafe) || errors.Is(err, errTooLarge) {
		return err
	}
	var b strings.Builder
	b.WriteString("# Servers apron-tui connects to. apron-tui login, logout, and\n# tail --save rewrite this file.\n")
	// No version key while ServersVersion is 1 (docs/DESIGN.md §7.7).
	if len(servers) > 0 {
		b.WriteString("\n")
		if err := toml.NewEncoder(&b).Encode(serversFile{Server: servers}); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+ServersFile+".tmp*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if err = f.Chmod(0o600); err != nil {
		return err
	}
	if _, err = io.WriteString(f, b.String()); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// outputs reads `notify`: a list of NotifyOutputs, each at most once.
func outputs(v any) ([]string, error) {
	if _, ok := v.([]any); !ok {
		return nil, errors.New(`notify must be a list such as ["status", "bell"], or [] for none`)
	}
	n, err := oneOf(v, NotifyOutputs, "notify")
	if err != nil {
		return nil, errors.New(`notify holds "status", "bell", "desktop", "osc777", or "osc9"`)
	}
	return n, nil
}

// oneOf reads a list of strings from values, each at most once.
func oneOf(v any, values []string, key string) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, errors.New(key + " must be a list")
	}
	out := []string{}
	for _, e := range list {
		s, isString := e.(string)
		if !isString || !slices.Contains(values, s) {
			return nil, errors.New(key + " holds an unknown value")
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}
