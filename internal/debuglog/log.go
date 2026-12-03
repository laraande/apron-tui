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

	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// MaxSize is the size at which the log is rotated; one old file is kept
// (docs/DESIGN.md §9.6).
const MaxSize = 10 << 20

// FileName is the log's name in a server's state directory.
const FileName = "debug.log"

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
	// writes counts lines since the path was last checked (follow).
	writes int
}

// checkEvery is how many lines go by between two checks of the path for a
// rotation or removal by another process; also checked before a rotation.
const checkEvery = 64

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
	dir, err := persist.EnsureLogDir(stateDir, addr)
	if err != nil {
		return nil, err
	}
	l, err := Open(dir)
	if err != nil {
		return nil, err
	}
	l.ensure = func() error { _, err := persist.EnsureLogDir(stateDir, addr); return err }
	l.Note("opened", "server", addr)
	return l, nil
}

// Open opens (or creates) FileName in dir, which is created with mode 0700
// when it is missing. Both are checked as docs/DESIGN.md §9.6 says.
func Open(dir string) (*Log, error) {
	if err := persist.EnsureDir(dir); err != nil {
		return nil, err
	}
	l := &Log{path: filepath.Join(dir, FileName), max: MaxSize, now: time.Now, run: runID()}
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
// debug level. Every line passes through Redact and is ASCII-escaped, as a
// frame is, so a diagnostic that quotes a server value cannot leak a secret
// or inject a control character.
func (l *Log) Handler() slog.Handler {
	h := slog.NewJSONHandler(lineWriter{l}, &slog.HandlerOptions{Level: slog.LevelDebug})
	return h.WithAttrs([]slog.Attr{slog.String("run", l.run)})
}

// Logger returns a logger over Handler. Commands use it rather than import
// log/slog, which the cmd output check bans (its default logger writes to
// stderr).
func (l *Log) Logger() *slog.Logger { return slog.New(l.Handler()) }

type lineWriter struct{ l *Log }

func (w lineWriter) Write(p []byte) (int, error) {
	red, err := Redact(p)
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
	over := l.size > 0 && l.size+int64(len(b)) > l.max
	if over || l.writes >= checkEvery {
		l.writes = 0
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
func (l *Log) reopen() {
	old := l.f
	if err := l.open(); err != nil {
		l.f = old
		return
	}
	old.Close()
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
		l.size = 0 // try again after another max bytes
		return
	}
	old := l.f
	if err := l.open(); err != nil {
		l.f = old // keep writing to the renamed file
		return
	}
	old.Close()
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
