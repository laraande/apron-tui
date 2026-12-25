package signin

import (
	"errors"
	"io"
	"os"
	"sync"

	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

// fileTerminal is a terminal over a file, which a read can be stopped on.
type fileTerminal interface{ File() *os.File }

func (t StdTerminal) File() *os.File { return t.F }

// Stoppable is a reader of t whose read in progress Cancel stops, when
// the read can wait: on a terminal, pipe or socket, the read waits for
// input or the cancel (select, kqueue, or epoll). Every other reader
// cannot be stopped in a read: Cancel returns false, and only the next
// read ends. That is no loss for a regular file or /dev/null, whose read
// never waits (epoll refuses them, and kqueue never reports a file's
// end), nor for a fake in tests. A terminal whose poller cannot be made
// (no file descriptors left) is read the same way: the sign-in still
// runs, and only a key typed after it may be lost.
func Stoppable(t io.Reader) (cancelreader.CancelReader, error) {
	ft, ok := t.(fileTerminal)
	if !ok {
		return cancelreader.NewReader(t)
	}
	f := ft.File()
	var cr cancelreader.CancelReader
	var err error
	switch {
	case term.IsTerminal(int(f.Fd())):
		cr, err = cancelreader.NewReader(ttyFile{f})
	case isPipeOrSocket(f):
		cr, err = cancelreader.NewReader(f)
	default:
		err = errNotPollable
	}
	if err != nil {
		return cancelreader.NewReader(plainReader{f})
	}
	return cr, nil
}

var errNotPollable = errors.New("not a terminal, pipe or socket")

// ttyFile is a terminal named /dev/tty: for that name cancelreader waits
// with select, which works on every terminal, where kqueue (macOS) does
// not wait on /dev/tty, the terminal stdin is when redirected from it.
// Elsewhere the name is not used.
type ttyFile struct{ *os.File }

func (ttyFile) Name() string { return "/dev/tty" }

// plainReader hides the file from cancelreader, which then reads it plainly.
type plainReader struct{ f *os.File }

func (r plainReader) Read(p []byte) (int, error) { return r.f.Read(p) }

func isPipeOrSocket(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0
}

// KeyReader copies a terminal's input to Keys in one goroutine, so no byte
// is lost between prompts. Stop ends it and waits until it has ended
// (docs/DESIGN.md §7.1): a sign-in run from the UI then leaves no reader
// behind to take the UI's keys.
type KeyReader struct {
	Keys <-chan []byte // closed when the reader ends
	cr   cancelreader.CancelReader
	quit chan struct{}
	done chan struct{}
	once sync.Once
}

// StartKeys starts reading t.
func StartKeys(t io.Reader) (*KeyReader, error) {
	cr, err := Stoppable(t)
	if err != nil {
		return nil, err
	}
	keys := make(chan []byte, 16)
	k := &KeyReader{Keys: keys, cr: cr, quit: make(chan struct{}), done: make(chan struct{})}
	go k.read(keys)
	return k, nil
}

func (k *KeyReader) read(keys chan<- []byte) {
	defer close(k.done)
	defer close(keys)
	buf := make([]byte, 4096)
	for {
		n, err := k.cr.Read(buf)
		if n > 0 {
			select {
			case keys <- append([]byte(nil), buf[:n]...):
			case <-k.quit:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// Stop ends the reader and, when its read could be stopped, waits for it:
// what is typed afterwards is left for the next reader. Input read but not
// taken from Keys is dropped. It may be called more than once.
func (k *KeyReader) Stop() {
	k.once.Do(func() {
		close(k.quit)
		if k.cr.Cancel() {
			<-k.done
			k.cr.Close()
		}
		// A reader that cannot be stopped (see Stoppable: a fake in
		// tests, a file, a terminal without a poller) ends at its next
		// read, which returns ErrCanceled: that read's input is lost.
	})
}
