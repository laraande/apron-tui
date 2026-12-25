package signin

import (
	"io"
	"os"

	"golang.org/x/term"
)

// Terminal is the input side of the terminal that login reads the paste
// from: stdin, or a fake in tests.
type Terminal interface {
	io.Reader
	// IsTerminal reports whether this is a terminal; MakeRaw is not called
	// otherwise.
	IsTerminal() bool
	// MakeRaw puts the terminal in raw mode and returns how to restore it.
	MakeRaw() (restore func(), err error)
}

// StdTerminal is a terminal over a file: stdin.
type StdTerminal struct{ F *os.File }

func (t StdTerminal) Read(p []byte) (int, error) { return t.F.Read(p) }
func (t StdTerminal) IsTerminal() bool           { return term.IsTerminal(int(t.F.Fd())) }
func (t StdTerminal) MakeRaw() (func(), error) {
	st, err := term.MakeRaw(int(t.F.Fd()))
	if err != nil {
		return nil, err
	}
	return func() { _ = term.Restore(int(t.F.Fd()), st) }, nil // restoring on exit: nothing to do if it fails
}

// FlushInput drops what was typed and not yet read.
func (t StdTerminal) FlushInput() error { return flushInput(int(t.F.Fd())) }
