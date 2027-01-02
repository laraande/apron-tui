// Package notify writes what the client itself sends to the terminal out of
// band (docs/DESIGN.md §2): for now the OSC 52 copy, of the sign-in link
// (docs/DESIGN.md §7.3 step 6), of what `y` copies in the UI (§8.6, slice
// M3.10a1), of an address in the `o` view (slice M3.10a2) and of a link that
// `c` or the message menu copies (slices M3.10b, M4.1e3), and the bell
// (bell.go, §8.11), and the banner (banner.go), whose sequences are wrapped
// for tmux (TmuxPassthrough); copying is not wrapped.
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

// Sequence is the OSC 52 sequence that puts text on the clipboard of the
// terminal, if the terminal (and any multiplexer between) passes it, for a
// caller that writes it itself (the UI, with tea.Raw). The payload is
// base64, so no byte of text can end the sequence. It is written only on a
// user's action (docs/DESIGN.md §8.6): a sign-in, `y`, `c`, a row of the
// message menu or of a person's menu, or Enter or `y` in the `o` view.
func Sequence(text string) (string, error) {
	if len(text) > MaxCopy {
		return "", ErrTooLarge
	}
	return "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07", nil
}

// Copy writes Sequence(text) to w.
func Copy(w io.Writer, text string) error {
	s, err := Sequence(text)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, s)
	return err
}
