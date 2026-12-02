package ui

import (
	"os"
	"sync"
	"time"
)

// lineBreaks counts the Return bytes that the terminal sends: a lone CR, a
// lone LF, and CR LF (docs/DESIGN.md §8.3 "Line endings", V-UX-3). Bubble
// Tea decodes CR as enter and LF as ctrl+j, but enter also arrives as an
// escape sequence under keyboard enhancements, so the bytes themselves are
// counted here.
//
// Bytes inside escape sequences (Alt+Enter is ESC CR) and inside a bracketed
// paste do not count. The scanner keeps its state between calls, so input
// split at any byte gives the same counts as the whole (FuzzLineBreaks).
type lineBreaks struct {
	state     scanState
	csi       []byte // parameters of the current CSI, up to csiMax bytes
	pasteEnd  int    // bytes of pasteEndSeq matched so far
	pendingCR bool   // a CR whose next byte has not arrived yet
	text      bool   // printable bytes since the read began or the last Return
	cr, lf    int
	crlf      int
	textRet   int // Returns that followed text in the same read
}

type scanState uint8

const (
	scanGround    scanState = iota
	scanEsc                 // after ESC
	scanCSI                 // after ESC [
	scanSS3                 // after ESC O: one more byte
	scanString              // OSC, DCS, APC, PM, SOS: until BEL or ESC \
	scanStringEsc           // ESC inside a string
	scanPaste               // inside a bracketed paste
)

const (
	csiMax      = 16
	pasteEndSeq = "\x1b[201~"
)

// lineBreakCounts is a snapshot of the counts. A CR still waiting for its
// next byte counts as a lone CR.
type lineBreakCounts struct{ CR, LF, CRLF, TextReturn int }

func (l *lineBreaks) counts() lineBreakCounts {
	c := lineBreakCounts{CR: l.cr, LF: l.lf, CRLF: l.crlf, TextReturn: l.textRet}
	if l.pendingCR {
		c.CR++
	}
	return c
}

// idle is called when the input paused for burstGap or longer: a pending
// CR is a lone CR, and an unfinished escape sequence was a key of its own
// (Esc, or Alt+[ Alt+] Alt+O ...), so what comes next starts afresh. A
// terminal writes a whole sequence at once (Alt+Enter is ESC CR in one
// write). A bracketed paste is not ended by a pause: a long paste can
// arrive in several reads.
func (l *lineBreaks) idle() {
	l.flushCR()
	if l.state != scanPaste {
		l.state = scanGround
	}
}

// newRead marks a read boundary: text in an earlier read does not make a
// Return "text with its Return".
func (l *lineBreaks) newRead() { l.text = false }

// sawReturn counts a Return in ground state.
func (l *lineBreaks) sawReturn() {
	if l.text {
		l.textRet++
		l.text = false
	}
}

// flushCR settles a pending CR as a lone CR.
func (l *lineBreaks) flushCR() {
	if l.pendingCR {
		l.cr++
		l.pendingCR = false
	}
}

func (l *lineBreaks) feed(b []byte) {
	for _, c := range b {
		l.step(c)
	}
}

func (l *lineBreaks) step(c byte) {
	switch l.state {
	case scanGround:
		switch c {
		case '\r':
			l.flushCR()
			l.pendingCR = true
			l.sawReturn()
		case '\n':
			// A \n that directly follows a \r is the same key press (§8.3).
			if l.pendingCR {
				l.crlf++
				l.pendingCR = false
			} else {
				l.lf++
				l.sawReturn()
			}
		case 0x1b:
			l.flushCR()
			l.state = scanEsc
		default:
			l.flushCR()
			if c >= 0x20 && c != 0x7f {
				l.text = true
			}
		}
	case scanEsc:
		switch c {
		case '[':
			l.state = scanCSI
			l.csi = l.csi[:0]
		case 'O':
			l.state = scanSS3
		case ']', 'P', '_', '^', 'X':
			l.state = scanString
		case 0x1b:
			// ESC ESC: the second one starts a new sequence.
		default:
			// Alt+key, Alt+Enter (ESC CR): not a Return of its own.
			l.state = scanGround
		}
	case scanCSI:
		switch {
		case c == 0x1b:
			l.state = scanEsc
		case c >= 0x40 && c <= 0x7e:
			if c == '~' && string(l.csi) == "200" {
				l.state = scanPaste
				l.pasteEnd = 0
			} else {
				l.state = scanGround
			}
		case len(l.csi) < csiMax:
			l.csi = append(l.csi, c)
		}
	case scanSS3:
		l.state = scanGround
	case scanString:
		switch c {
		case 0x07:
			l.state = scanGround
		case 0x1b:
			l.state = scanStringEsc
		}
	case scanStringEsc:
		switch c {
		case '\\':
			l.state = scanGround
		case 0x1b:
		default:
			l.state = scanString
		}
	case scanPaste:
		// A paste whose end marker never arrives keeps the scanner here, and
		// no further Return is counted: only a broken terminal does that.
		switch {
		case c == pasteEndSeq[l.pasteEnd]:
			l.pasteEnd++
			if l.pasteEnd == len(pasteEndSeq) {
				l.state = scanGround
			}
		case c == pasteEndSeq[0]:
			l.pasteEnd = 1
		default:
			l.pasteEnd = 0
		}
	}
}

// lineBreaksMsg carries new counts from the input tap to the model.
type lineBreaksMsg lineBreakCounts

// tapFile is the terminal input with every read also fed to a lineBreaks.
// It embeds the *os.File, so Bubble Tea still sees a terminal (Fd, raw mode,
// cancelable reads) and reads through this Read.
//
// A CR that ends a read and an LF that starts a read more than burstGap
// later are two key presses, not one CR LF: the terminal wrote them apart.
// So are a lone Esc and a later Return.
//
// Bubble Tea v2.2.0 reads through uv.NewCancelReader, which calls Read; the
// *os.File's own WriteTo would bypass the tap, so a Bubble Tea upgrade that
// copies from the input instead would stop the counts:
// check the Return line in rex after an upgrade.
type tapFile struct {
	*os.File
	mu       sync.Mutex
	lb       lineBreaks
	last     lineBreakCounts
	lastRead time.Time
	now      func() time.Time // time.Now when nil
	send     func(any)        // set before the program runs
	raw      func([]byte)     // keys --record: a copy of every read
}

func (t *tapFile) Read(p []byte) (int, error) {
	n, err := t.File.Read(p)
	if n > 0 && t.raw != nil {
		t.raw(append([]byte(nil), p[:n]...))
	}
	if n > 0 {
		if c, changed := t.observe(p[:n]); changed && t.send != nil {
			t.send(lineBreaksMsg(c))
		}
	}
	return n, err
}

func (t *tapFile) observe(b []byte) (lineBreakCounts, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now
	if t.now != nil {
		now = t.now
	}
	at := now()
	if !t.lastRead.IsZero() && at.Sub(t.lastRead) >= burstGap {
		t.lb.idle()
	}
	t.lastRead = at
	t.lb.newRead()
	t.lb.feed(b)
	c := t.lb.counts()
	changed := c != t.last
	t.last = c
	return c, changed
}
