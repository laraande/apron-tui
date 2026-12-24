package debuglog

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// MaxSize is the size at which the log is rotated; one old file is kept
// (docs/DESIGN.md §9.6).
const MaxSize = 10 << 20

// FileName is the log's name in a server's state directory.
const FileName = "debug.log"

// ReadsFileName is the read-state log's name, next to the debug log, and
// ReadsMaxSize its rotation size: always on, it records why each room's
// read cursor and "new messages" divider are where they are, with ids and
// reasons only (docs/CONFIGURATION.md, "Files"; docs/DESIGN.md §9.6).
const (
	ReadsFileName = "reads.log"
	ReadsMaxSize  = 1 << 20
)

// Log is an open debug log. It is safe for concurrent use.
type Log struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
	max  int64
	now  func() time.Time
	// run tells apart the runs that share the log of one server, on every
	// line: the process id and a random suffix, since a pid repeats across
	// runs and PID namespaces.
	run string
	// ensure re-creates the log's directory when it went away (removed by
	// hand while the command runs); nil for Open.
	ensure func() error
	// writes and written count the lines and bytes since the path was last
	// checked (follow).
	writes  int
	written int64
	// server is the address the first line of each file names; "" for Open.
	server string
}

// The path is checked for a rotation or removal by another process every
// checkEvery lines or checkBytes bytes, whichever comes first, and before a
// rotation.
const (
	checkEvery = 64
	checkBytes = 64 << 10
)

func runID() string {
	var b [3]byte
	rand.Read(b[:])
	return strconv.Itoa(os.Getpid()) + "-" + hex.EncodeToString(b[:])
}

// OpenServer opens the debug log of the server at the normalized address
// addr: FileName in its directory under stateDir (logs/<key>/, created
// with mode 0700 when missing, docs/DESIGN.md §6.2, §9.6). Each server has
// its own log, so two commands on two servers never mix their frames, and
// each rotates on its own. The first line names the server. A running
// command re-creates a log that was removed.
func OpenServer(stateDir, addr string) (*Log, error) {
	return OpenServerFile(stateDir, addr, FileName, MaxSize)
}

// OpenServerFile is OpenServer for another log of the server's: name in
// the same directory, rotated at max (ReadsFileName, ReadsMaxSize).
func OpenServerFile(stateDir, address, name string, max int64) (*Log, error) {
	dir, err := persist.EnsureLogDir(stateDir, address)
	if err != nil {
		return nil, err
	}
	l, err := openIn(dir, name, max)
	if err != nil {
		return nil, err
	}
	l.ensure = func() error { _, err := persist.EnsureLogDir(stateDir, address); return err }
	// Without the query: it may carry a secret, and no redaction rule
	// covers an address.
	l.server = addr.Label(address)
	l.mu.Lock()
	l.header()
	l.mu.Unlock()
	return l, nil
}

// Open opens (or creates) FileName in dir, which is created with mode 0700
// when it is missing. Both are checked as docs/DESIGN.md §9.6 says.
func Open(dir string) (*Log, error) { return openIn(dir, FileName, MaxSize) }

func openIn(dir, name string, max int64) (*Log, error) {
	if err := persist.EnsureDir(dir); err != nil {
		return nil, err
	}
	l := &Log{path: filepath.Join(dir, name), max: max, now: time.Now, run: runID()}
	l.ensure = func() error { return persist.EnsureDir(dir) }
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

// Path is the file the log writes to.
func (l *Log) Path() string { return l.path }

func (l *Log) open() error {
	f, err := persist.OpenAppend(l.path)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, fi.Size()
	return nil
}

// header writes the line that names the server into the open file: when
// the log is opened, and when a rotation or a removal starts a new file, so
// that every file says whose it is. l.mu is held.
func (l *Log) header() {
	if l.server == "" || l.f == nil {
		return
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("opened", "run", l.run, "server", l.server)
	red, err := Redact(buf.Bytes())
	var safe sanitize.Safe
	if err == nil {
		safe, err = sanitize.JSON(red)
	}
	if err != nil {
		return
	}
	n, _ := l.f.Write([]byte(safe.String() + "\n"))
	l.size += int64(n)
}

// Frame logs one frame. dir is "send" or "recv". The frame is redacted and
// ASCII-escaped; one that does not parse is logged as its length only.
func (l *Log) Frame(dir string, frame []byte) {
	var line bytes.Buffer
	line.WriteString(`{"time":"`)
	// Local time with its offset, as slog writes the other lines, so that
	// frames and notes read in one zone.
	line.WriteString(l.now().Format(time.RFC3339Nano))
	line.WriteString(`","run":`)
	line.WriteString(strconv.Quote(l.run))
	line.WriteString(`,"dir":`)
	line.WriteString(strconv.Quote(dir))
	red, err := Redact(frame)
	var safe sanitize.Safe
	if err == nil {
		safe, err = sanitize.JSON(red)
	}
	if err != nil {
		line.WriteString(`,"invalid_frame_bytes":`)
		line.WriteString(strconv.Itoa(len(frame)))
	} else {
		line.WriteString(`,"frame":`)
		line.WriteString(safe.String())
	}
	line.WriteString("}\n")
	l.write(line.Bytes())
}

// Note logs a line of the program's own, such as the start of a run, with
// slog's key and value pairs.
func (l *Log) Note(msg string, args ...any) {
	l.Logger().Info(msg, args...)
}

// Handler returns a slog handler that writes JSON lines into the log, at
// debug level. Every line is redacted and ASCII-escaped, as a frame is, so a
// diagnostic that quotes a server value cannot inject a control character.
// The rules are Redact's, by member name and by name inside a string, except
// that the line's own conn_state and close_code, at its top level, keep
// their values. A secret quoted in a string is redacted in the forms Redact
// names (name=value, a percent-encoded =, quoted JSON), not in any other.
func (l *Log) Handler() slog.Handler {
	h := slog.NewJSONHandler(lineWriter{l}, &slog.HandlerOptions{Level: slog.LevelDebug})
	return h.WithAttrs([]slog.Attr{slog.String("run", l.run)})
}

// Logger returns a logger over Handler. Commands use it rather than import
// log/slog, which the cmd output check bans (its default logger writes to
// stderr).
// A nil Log gives a nil logger, which callers take as none.
func (l *Log) Logger() *slog.Logger {
	if l == nil {
		return nil
	}
	return slog.New(l.Handler())
}

type lineWriter struct{ l *Log }

func (w lineWriter) Write(p []byte) (int, error) {
	red, err := redact(p, true)
	var safe sanitize.Safe
	if err == nil {
		safe, err = sanitize.JSON(red)
	}
	if err != nil {
		w.l.write([]byte(`{"invalid_log_line_bytes":` + strconv.Itoa(len(p)) + "}\n"))
		return len(p), nil
	}
	w.l.write([]byte(safe.String() + "\n"))
	return len(p), nil
}

// write appends one line, rotating first when the line would take the file
// past max. Errors are dropped: the debug log must not stop the client.
func (l *Log) write(b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	l.writes++
	l.written += int64(len(b))
	over := l.size > 0 && l.size+int64(len(b)) > l.max
	if over || l.writes >= checkEvery || l.written >= checkBytes {
		l.writes, l.written = 0, 0
		l.follow()
		over = l.size > 0 && l.size+int64(len(b)) > l.max
	}
	if over {
		l.rotate()
		if l.f == nil {
			return
		}
	}
	n, _ := l.f.Write(b)
	l.size += int64(n)
}

// follow reopens the log when another process rotated or removed it: two
// commands on one server share the file, and the one that did not rotate
// would go on writing into the old one; after a removal, into a deleted
// one.
// It also takes the file's size, which counts the other writers' lines.
func (l *Log) follow() {
	mine, err := l.f.Stat()
	if err != nil {
		return
	}
	cur, err := os.Stat(l.path)
	if errors.Is(err, fs.ErrNotExist) && l.ensure != nil {
		if l.ensure() != nil {
			return // keep the open file
		}
	} else if err != nil || os.SameFile(cur, mine) {
		l.size = mine.Size()
		return
	}
	l.reopen()
}

// reopen opens the file at the path again; on failure the open file stays.
// A new, empty file gets the header.
func (l *Log) reopen() {
	old := l.f
	if err := l.open(); err != nil {
		l.f = old
		return
	}
	old.Close()
	if l.size == 0 {
		l.header()
	}
}

// rotate keeps one old file. When the rename fails, the log goes on in the
// current file, past max, rather than stop recording.
func (l *Log) rotate() {
	// Another process may have rotated it since follow: rename only our
	// own file, or the old one would be replaced by an almost empty one.
	if cur, err := os.Stat(l.path); err == nil {
		if mine, err := l.f.Stat(); err == nil && !os.SameFile(cur, mine) {
			l.reopen()
			return
		}
	}
	if err := os.Rename(l.path, l.path+".1"); err != nil {
		// Tried again at the next check of the path (follow restores the
		// size), so at most every checkEvery lines.
		l.size = 0
		return
	}
	old := l.f
	if err := l.open(); err != nil {
		l.f = old // keep writing to the renamed file
		return
	}
	old.Close()
	l.header()
}

// Close closes the file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
