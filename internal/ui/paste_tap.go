package ui

import (
	"bytes"
	"io"
	"os"
	"time"
)

// pasteTap is the UI's terminal input. It finds a paste in a terminal
// without bracketed paste and hands it on as one (docs/DESIGN.md §8.3
// "Paste", UX-9; agreed on the M2.3c mockup).
//
// A paste written by such a terminal arrives as ordinary input, and each
// line break in it would be Return. So each read is looked at before
// Bubble Tea decodes it: a read of text holding a line break with more
// text after it is a paste, and goes on between the bracketed-paste
// markers, so that the shell gets one tea.PasteMsg, which only inserts.
// Input that comes within pasteGap of it belongs to the same paste (a
// long paste arrives in several reads); the end marker goes on once the
// input pauses, and one line break at the paste's end is dropped. Every
// other read goes on unchanged: typing, and a phone keyboard's word with
// its Return in one write (V-UX-3), so Return is never delayed.
//
// Only text in ground state is taken for a paste: a read with an escape
// in it is keys (an arrow, a terminal's reply), and so is a read that
// follows an unfinished escape sequence or comes inside a real bracketed
// paste (the lineBreaks scanner keeps that state across reads). A read
// that ends at its first line break starts a paste only when more input
// is already waiting (pasteBegins).
//
// It embeds the *os.File, so Bubble Tea still sees a terminal; Bubble Tea
// v2.2.0 reads through uv.NewCancelReader, which calls Read (as tapFile
// in keys_tap.go). The poll inside Read waits only while a paste is open.
type pasteTap struct {
	*os.File
	src   io.Reader                // File when nil (tests: scripted reads)
	ready func(time.Duration) bool // input arrives within d; fdReady when nil
	now   func() time.Time         // time.Now when nil
	scan  lineBreaks               // escape and real-paste state, across reads
	open  bool                     // a found paste whose end marker is not written yet
	held  []byte                   // a line break held back from an open paste's end
	buf   []byte                   // scratch for reads
	last  time.Time                // when the last read arrived
}

const (
	pasteStartSeq = "\x1b[200~"
	// pasteGap: input this soon after a found paste is more of it. A
	// terminal writes a paste at once; the reads of it come microseconds
	// apart, and no one types this fast.
	pasteGap = 10 * time.Millisecond
	// escIdle: after a pause this long an unfinished escape sequence was
	// a key of its own (Esc), as for Bubble Tea's decoder
	// (uv.DefaultEscTimeout).
	escIdle = 50 * time.Millisecond
	// pasteMarks is the room a read keeps for the markers and a held
	// line break.
	pasteMarks = len(pasteStartSeq) + len(pasteEndSeq) + 2
)

func (t *pasteTap) Read(p []byte) (int, error) {
	room := len(p) - pasteMarks
	if room < 1 {
		// Bubble Tea reads 4096 bytes at a time; a smaller reader gets the
		// input unchanged.
		return t.source().Read(p)
	}
	if cap(t.buf) < room {
		t.buf = make([]byte, room)
	}
	n, err := t.source().Read(t.buf[:room])
	in := t.buf[:n]
	at := t.clock()
	if !t.last.IsZero() && at.Sub(t.last) >= escIdle {
		t.scan.idle()
	}
	t.last = at
	if !t.open {
		if n == 0 || t.scan.state != scanGround {
			t.scan.feed(in)
			return copy(p, in), err
		}
		if !burstPaste(in) {
			if !t.pasteBegins(in) {
				t.scan.feed(in)
				return copy(p, in), err
			}
			// More input waits behind a line and its Return: a paste only
			// if that input is text too. A key's escape sequence (a wheel
			// event) or another Return goes on as keys, after the Return
			// (found in the re-check of the M2.3c code review's fixes).
			out := append(p[:0], in...)
			m, rerr := t.source().Read(p[len(out) : len(p)-pasteMarks])
			next := p[len(out) : len(out)+m]
			t.last = t.clock()
			if !pasteText(next) {
				t.scan.feed(out[:len(out)+m])
				return len(out) + m, rerr
			}
			in = append(append([]byte(nil), in...), next...)
			err = rerr
		}
		t.open = true
		out := append(p[:0], pasteStartSeq...)
		return t.fill(p, out, in, err)
	}
	out := append(p[:0], t.held...)
	t.held = t.held[:0]
	return t.fill(p, out, in, err)
}

// fill puts in into the open paste out, and more input while it comes
// within pasteGap and fits p; then it ends the paste, or, when p is full,
// leaves it open for the next Read (the input is waiting, so it comes).
func (t *pasteTap) fill(p, out, in []byte, err error) (int, error) {
	out = appendPasted(out, in)
	// space is what p still takes, with room kept for the end marker;
	// every read below is at most that, so the marker always fits.
	space := func() int { return len(p) - len(out) - len(pasteEndSeq) }
	for err == nil && space() > 0 && t.wait(pasteGap) {
		var n int
		n, err = t.source().Read(t.buf[:min(space(), len(t.buf))])
		t.last = t.clock()
		out = appendPasted(out, t.buf[:n])
	}
	if err == nil && space() < 1 && t.wait(pasteGap) {
		// Full, and more is coming: the paste stays open. A line break at
		// the end is held back, in case it is the paste's last.
		if b := trailingBreak(out); b > 0 {
			t.held = append(t.held, out[len(out)-b:]...)
			out = out[:len(out)-b]
		}
		return len(out), nil
	}
	// The paste ends here; one line break at its end is dropped, as the
	// burst rule has it.
	out = out[:len(out)-trailingBreak(out)]
	out = append(out, pasteEndSeq...)
	t.open = false
	return len(out), err
}

// pasteBegins reports whether a read of text that ends in its first line
// break starts a paste: more input is already waiting, so a terminal that
// writes a paste line by line, or a link that splits it, does not send its
// first line. A Return typed by hand has nothing waiting behind it, and
// is not held back (found by the M2.3c code review).
func (t *pasteTap) pasteBegins(b []byte) bool {
	brk := bytes.IndexAny(b, "\r\n")
	return brk > 0 && brk+trailingBreak(b) == len(b) && pasteText(b) && t.wait(0)
}

// appendPasted appends the bytes of a paste to out, without ESC: an end
// marker inside the text must not end the paste early, and the input drops
// control characters anyway (cleanTyped).
func appendPasted(out, b []byte) []byte {
	for _, c := range b {
		if c != 0x1b {
			out = append(out, c)
		}
	}
	return out
}

// trailingBreak is the length of the one line break that b ends with: 2
// for \r\n, 1 for \r or \n, 0 for none.
func trailingBreak(b []byte) int {
	switch n := len(b); {
	case n >= 2 && b[n-2] == '\r' && b[n-1] == '\n':
		return 2
	case n >= 1 && (b[n-1] == '\r' || b[n-1] == '\n'):
		return 1
	}
	return 0
}

// burstPaste reports whether one read is a paste by the burst rule
// (docs/DESIGN.md §8.3): text, with a line break that more input follows.
// A single line break at the very end is Return after typed text.
func burstPaste(b []byte) bool {
	brk := bytes.IndexAny(b, "\r\n")
	if brk < 0 || !pasteText(b) {
		return false
	}
	end := brk + 1
	if b[brk] == '\r' && end < len(b) && b[end] == '\n' {
		end++ // \r\n is one line break
	}
	return end < len(b)
}

// pasteText reports whether b can be the text of a paste: no ESC (an
// escape sequence is keys: an arrow, a terminal's reply), and something
// besides line breaks (Return pressed twice is not a paste). Other control
// bytes, a form feed in source code, go into the paste, and the input
// drops them (cleanTyped; found by the M2.3c code review).
func pasteText(b []byte) bool {
	return bytes.IndexByte(b, 0x1b) < 0 && len(bytes.Trim(b, "\r\n")) > 0
}

func (t *pasteTap) source() io.Reader {
	if t.src != nil {
		return t.src
	}
	return t.File
}

func (t *pasteTap) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

func (t *pasteTap) wait(d time.Duration) bool {
	if t.ready != nil {
		return t.ready(d)
	}
	if t.File == nil {
		return false
	}
	return fdReady(int(t.File.Fd()), d)
}
