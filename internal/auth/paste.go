package auth

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// QuietTime is how long the caller waits, while Pending, before it calls
// Timeout: a line break or an ESC that nothing follows for this long was a
// key press, not part of a paste or a sequence.
const QuietTime = 100 * time.Millisecond

// MaxPaste is the longest redirect address that is read. A real one is a
// few hundred bytes.
const MaxPaste = 8192

// PasteStatus is what a PasteReader has after a Feed.
type PasteStatus int

const (
	// Reading: no complete paste yet.
	Reading PasteStatus = iota
	// Complete: Text holds the paste. Empty when the user pressed Enter
	// alone.
	Complete
	// Cancelled: Ctrl+C, Ctrl+D, or Esc (docs/DESIGN.md §7.1, V-UX-1).
	Cancelled
)

// PasteReader reads a pasted redirect address from a terminal in raw mode
// (docs/DESIGN.md §7.3 "The paste", UX-2, V-UX-2). Raw mode, because the
// 1024-byte line limit of canonical input would cut the address.
//
//   - It keeps only printable ASCII, so the spaces and line breaks that a
//     multiplexer or a phone inserted go, and so does anything else that a
//     terminal could act on. Only what it keeps is echoed.
//   - Bracketed-paste markers are removed. The end of a bracketed paste
//     completes the paste.
//   - Outside a bracketed paste, a line break that ends a read is held.
//     If more text follows, it was a line break that a multiplexer or a
//     phone inserted to wrap the address, and it is dropped; other keys
//     (arrows, focus events) leave it held. If no text follows for a short
//     time, Timeout completes the paste: the user pressed Enter. A line
//     break with text after it in the same read is dropped. `\r`, `\n`,
//     and `\r\n` are each one line break.
//   - Ctrl+C and Ctrl+D cancel, also inside a bracketed paste: a redirect
//     never holds them, and a paste whose end marker was lost must not trap
//     the user. Esc cancels outside a bracketed paste. An ESC at the end of
//     a read may begin a sequence that the next read completes: it is held
//     too, and Timeout turns it into the Esc key.
//   - Backspace (DEL or BS) removes the last byte, for typing by hand.
type PasteReader struct {
	buf     []byte
	over    bool
	inPaste bool
	lastCR  bool
	seq     []byte // an escape sequence in progress, from its ESC
	held    bool   // a line break ended a read, and no text came after it
	done    PasteStatus
}

// Feed reads the next bytes from the terminal. It returns the bytes to
// echo and the status. After Complete or Cancelled, Feed reads nothing
// more until Reset.
func (p *PasteReader) Feed(b []byte) (echo []byte, st PasteStatus) {
	if p.done != Reading {
		return nil, p.done
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		cr := p.lastCR
		p.lastCR = c == '\r'
		if p.seq != nil {
			p.seq = append(p.seq, c)
			switch p.sequence() {
			case seqMore:
				continue
			case seqLoneEsc:
				// The ESC was a key: the byte after it starts something
				// else, and is read again.
				p.seq = nil
				if !p.inPaste {
					return echo, p.finish(Cancelled)
				}
				i--
				continue
			case seqPasteEnd:
				p.seq = nil
				if p.inPaste {
					p.inPaste = false
					return echo, p.finish(Complete)
				}
				continue
			case seqPasteStart:
				p.inPaste = true
			}
			p.seq = nil
			continue
		}
		switch {
		case c == 0x1b:
			p.seq = []byte{c}
		case c == 0x03 || c == 0x04:
			return echo, p.finish(Cancelled)
		case c == '\n' && cr:
			// The \n of a \r\n: not a second line break.
		case c == '\r' || c == '\n':
			if !p.inPaste && onlyLineBreaks(b[i+1:]) {
				p.held = true
			}
		case (c == 0x7f || c == 0x08) && !p.inPaste:
			if len(p.buf) > 0 && !p.over {
				p.buf = p.buf[:len(p.buf)-1]
				echo = append(echo, '\b', ' ', '\b')
			}
		case c > 0x20 && c < 0x7f:
			if len(p.buf) >= MaxPaste {
				p.over = true
				continue
			}
			p.buf = append(p.buf, c)
			echo = append(echo, c)
			p.held = false
		}
	}
	return echo, Reading
}

// Timeout is called when nothing has been read for QuietTime while
// Pending: a held line break was Enter, and completes the paste; a held ESC
// was the Esc key, and cancels; a sequence that stalled after "ESC [" is
// dropped. Inside a bracketed paste nothing is held.
func (p *PasteReader) Timeout() PasteStatus {
	if p.done != Reading || p.inPaste {
		return p.done
	}
	if len(p.seq) == 1 {
		p.seq = nil
		return p.finish(Cancelled)
	}
	p.seq = nil
	if p.held {
		p.held = false
		return p.finish(Complete)
	}
	return p.done
}

// End is called when the input ended (stdin closed): what was read is the
// paste, even without a line break. A held lone ESC was the Esc key, and
// cancels, as in Timeout. Text may be empty: the caller tells an input
// that ended with nothing read from Enter alone by having called End.
func (p *PasteReader) End() PasteStatus {
	if p.done != Reading {
		return p.done
	}
	if len(p.seq) == 1 && !p.inPaste {
		p.seq = nil
		return p.finish(Cancelled)
	}
	p.seq, p.held, p.inPaste = nil, false, false
	return p.finish(Complete)
}

// Pending reports a line break or an ESC that waits for Timeout.
func (p *PasteReader) Pending() bool {
	return p.done == Reading && !p.inPaste && (p.held || p.seq != nil)
}

// Text is what was read: printable ASCII only. It is longer than MaxPaste
// when more was pasted than is kept, so ParseRedirect refuses it.
func (p *PasteReader) Text() string {
	if p.over {
		return string(p.buf) + "~"
	}
	return string(p.buf)
}

// Reset starts a new paste. A \r just read is remembered, so the \n of its
// \r\n, if it comes in the next read, is not a line break of its own.
func (p *PasteReader) Reset() {
	*p = PasteReader{lastCR: p.lastCR}
}

func (p *PasteReader) finish(st PasteStatus) PasteStatus {
	p.done = st
	return st
}

type seqResult int

const (
	seqMore seqResult = iota
	seqLoneEsc
	seqPasteStart
	seqPasteEnd
	seqOther
)

// maxSeq bounds an escape sequence: a longer one is dropped.
const maxSeq = 32

// sequence classifies p.seq, which starts with ESC: CSI (ESC [ … final
// byte), SS3 (ESC O x), or an Alt-modified key (ESC x).
func (p *PasteReader) sequence() seqResult {
	s := p.seq
	if len(s) < 2 {
		return seqMore
	}
	switch s[1] {
	case '[':
		if len(s) == 2 {
			return seqMore
		}
		last := s[len(s)-1]
		if last >= 0x40 && last <= 0x7e {
			switch string(s[2:]) {
			case "200~":
				return seqPasteStart
			case "201~":
				return seqPasteEnd
			}
			return seqOther
		}
		if last < 0x20 || last > 0x3f || len(s) >= maxSeq {
			return seqOther // not a CSI: dropped
		}
		return seqMore
	case 'O':
		if len(s) == 2 {
			return seqMore
		}
		return seqOther
	case 0x1b:
		return seqLoneEsc
	default:
		if p.inPaste {
			return seqOther
		}
		if EscEndsLone(s[1]) {
			return seqLoneEsc
		}
		return seqOther // Alt+key
	}
}

// EscEndsLone reports whether an Esc followed by next is a lone Esc (a
// cancel) and not the start of an escape sequence: next is a control
// byte, as the Enter that a phone sends after Esc. An Esc followed by
// Esc is one too, as the classifier reads it.
func EscEndsLone(next byte) bool {
	return next < 0x20 || next == 0x7f || next == 0x1b
}

// onlyLineBreaks reports a rest of a read that holds nothing but line
// breaks: the line break before it ends the read.
func onlyLineBreaks(b []byte) bool {
	for _, c := range b {
		if c != '\r' && c != '\n' {
			return false
		}
	}
	return true
}

// Paste errors (docs/DESIGN.md §7.3 "The paste"). Each says what was wrong,
// in words the user can act on; none holds pasted text.
var (
	ErrNoState    = errors.New("no state in this address — on an iPhone, tap the address bar first to see all of it")
	ErrSignInLink = errors.New("this is the sign-in link, not the address the browser ended on")
	ErrNotAddress = errors.New("this is not the address the browser ended on")
	ErrTooLong    = errors.New("this address is too long")
)

// schemePrefix matches an explicit scheme (RFC 3986 §3.1). Unlike
// addr.HasScheme it is matched against the text as it is, not trimmed.
var schemePrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

// WrongPartError is a host, port, or path that is present in the paste
// and differs from redirect_uri. Expected is ours, not pasted text.
type WrongPartError struct{ Part, Expected string }

func (e *WrongPartError) Error() string {
	return "wrong " + e.Part + " (expected " + e.Expected + ")"
}

// ParseRedirect reads a pasted redirect address (UX-2, V-UX-2). The
// redirect proves itself by its state, and nothing is fetched from the
// address, so any part of it that the browser let the user copy is taken,
// as long as the query can be read from it:
//
//   - the whole address, http://127.0.0.1:41234/callback?code=…&state=…;
//   - the same with https:// (a browser that upgrades the scheme), or
//     without a scheme;
//   - only the query, ?code=…&state=… or code=…&state=….
//
// Each part of redirectURI that is present (host, port, path) must match.
// A fragment is ignored. The caller checks the query with Attempt.Check.
func ParseRedirect(text, redirectURI string) (url.Values, error) {
	if len(text) > MaxPaste {
		return nil, ErrTooLong
	}
	want, err := url.Parse(redirectURI)
	if err != nil {
		return nil, err
	}
	text, _, _ = strings.Cut(text, "#")

	rest, hasScheme := text, false
	// A scheme only at the start: "://" in the query (an iss that is not
	// escaped) is not one.
	if schemePrefix.MatchString(text) {
		i := strings.Index(text, "://")
		switch strings.ToLower(text[:i]) {
		case "http", "https":
		default:
			return nil, ErrNotAddress
		}
		rest, hasScheme = text[i+3:], true
	}
	before, query, hasQuery := strings.Cut(rest, "?")
	if !hasQuery && !hasScheme && strings.Contains(before, "=") {
		before, query = "", rest // code=…&state=…
	}
	q := lenientQuery(query)
	if q.Has("code_challenge") || q.Has("response_type") {
		return nil, ErrSignInLink
	}

	authority, path := before, ""
	if i := strings.IndexByte(before, '/'); i >= 0 {
		authority, path = before[:i], before[i:]
	}
	if authority != "" {
		if strings.Contains(authority, "@") {
			return nil, ErrNotAddress
		}
		host, port := authority, ""
		if h, p, err := net.SplitHostPort(authority); err == nil {
			host, port = h, p
		}
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if !strings.EqualFold(host, want.Hostname()) {
			return nil, &WrongPartError{"host", want.Hostname()}
		}
		if port != "" && port != want.Port() {
			return nil, &WrongPartError{"port", want.Port()}
		}
	}
	if path != "" && path != want.Path {
		return nil, &WrongPartError{"path", want.Path}
	}
	if !q.Has("state") {
		return nil, ErrNoState
	}
	return q, nil
}
