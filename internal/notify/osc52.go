// Package notify writes what the client itself sends to the terminal out of
// band (docs/DESIGN.md §2): for now the OSC 52 copy of the sign-in link
// (docs/DESIGN.md §7.3 step 6, §8.6). The bell, OSC 9 and 777, and
// passthrough wrapping arrive with M4.
package notify

import (
	"encoding/base64"
	"errors"
	"io"
)

// MaxCopy is the most text that Copy sends (docs/DESIGN.md §8.6).
const MaxCopy = 100 << 10

// ErrTooLarge is returned for more than MaxCopy bytes.
var ErrTooLarge = errors.New("too large to copy")

// Copy writes an OSC 52 sequence that puts text on the clipboard of the
// terminal, if the terminal (and any multiplexer between) passes it. The
// payload is base64, so no byte of text can end the sequence. It is written
// only on a user's action (docs/DESIGN.md §8.6): here, a sign-in.
func Copy(w io.Writer, text string) error {
	if len(text) > MaxCopy {
		return ErrTooLarge
	}
	_, err := io.WriteString(w, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(text))+"\x07")
	return err
}
