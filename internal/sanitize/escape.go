package sanitize

import (
	"strings"
	"unicode/utf8"
)

const (
	esc = 0x1b
	bel = 0x07
	can = 0x18
	sub = 0x1a

	c1DCS = '\u0090'
	c1SOS = '\u0098'
	c1CSI = '\u009b'
	c1ST  = '\u009c'
	c1OSC = '\u009d'
	c1PM  = '\u009e'
	c1APC = '\u009f'
)

// escapeLen reports the length in bytes of the escape sequence that starts at
// s[i], or 0 when none starts there (design §9.1 step 2). s is valid UTF-8.
//
// It follows a VT parser: CSI, the control strings (OSC, DCS, SOS, PM, APC),
// and two-byte ESC sequences, each in its 7-bit (ESC x) and 8-bit (C1 code
// point) form. CAN and SUB abort a sequence and are consumed with it; an ESC
// inside one ends it and starts the next. A CSI cut off by the end of the
// string is removed to the end, as a terminal would wait for more; a control
// string without a terminator ends before the next \n instead, because the
// text is complete, so a stray OSC does not hide the rest of a message. An ESC
// that starts no sequence is a sequence of its own, one byte long.
func escapeLen(s string, i int) int {
	if k := StringIntro(s, i); k > 0 {
		return k + StringLen(s[i+k:])
	}
	if s[i] == esc {
		if i+1 >= len(s) {
			return 1
		}
		switch c := s[i+1]; {
		case c == '[':
			return 2 + csiLen(s[i+2:])
		case c >= 0x20 && c <= 0x2f:
			// ESC, intermediates, final (nF sequences such as ESC ( B).
			j := i + 1
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j < len(s) && s[j] >= 0x30 && s[j] <= 0x7e {
				j++
			}
			return j - i
		case c >= 0x30 && c <= 0x7e:
			return 2
		default:
			return 1
		}
	}
	if s[i] != 0xc2 {
		return 0
	}
	r, n := utf8.DecodeRuneInString(s[i:])
	if r == c1CSI {
		return n + csiLen(s[i+n:])
	}
	return 0
}

// EscapeLen is the length in bytes of the escape sequence that starts at
// s[i], or 0 when none starts there: a scan that has found the start of one
// on its own reads where it ends as EscapeRanges does. i is below len(s)
// (it panics otherwise). Invalid UTF-8 is read as EscapeRanges reads it: a
// byte that starts no valid introducer starts no sequence, and inside one
// each byte counts as itself.
func EscapeLen(s string, i int) int { return escapeLen(s, i) }

// StringIntro is the length in bytes of the introducer of the control
// string (OSC, DCS, SOS, PM or APC, as ESC x or a C1 code point) that
// starts at s[i], or 0 when none starts there. i is below len(s). Such a
// sequence is StringIntro(s, i) + StringLen(s[i+StringIntro(s, i):])
// bytes long, as EscapeLen reads it.
func StringIntro(s string, i int) int {
	if s[i] == esc {
		if i+1 < len(s) && strings.IndexByte("]PX^_", s[i+1]) >= 0 {
			return 2
		}
		return 0
	}
	if s[i] != 0xc2 {
		return 0
	}
	switch r, n := utf8.DecodeRuneInString(s[i:]); r {
	case c1OSC, c1DCS, c1SOS, c1PM, c1APC:
		return n
	}
	return 0
}

// StringLen is the length in bytes of a control string's body at the start
// of s, up to and including its terminator (BEL, ST, CAN or SUB), or up to
// an ESC that ends it unconsumed; with none, up to the first \n, or all of
// s.
func StringLen(s string) int { return stringLen(s) }

// EscapeRanges are the escape sequences of s, as clean removes them (step
// 2), as [from, to) byte offsets in order: what a scan of raw text must
// not read as text, since Block draws each as one ␛. nil when s holds
// none. Invalid UTF-8 is read as clean reads it.
func EscapeRanges(s string) [][2]int {
	if !strings.ContainsAny(s, "\x1b\u0090\u0098\u009b\u009d\u009e\u009f") {
		return nil
	}
	var out [][2]int
	for i := 0; i < len(s); {
		if n := escapeLen(s, i); n > 0 {
			out = append(out, [2]int{i, i + n})
			i += n
			continue
		}
		i++
	}
	return out
}

// csiLen is the length of a CSI body: parameter and intermediate bytes, then
// one final byte. C0 controls inside are consumed, as a terminal executes them
// without ending the sequence; ESC and anything else end it unconsumed.
func csiLen(s string) int {
	for j := 0; j < len(s); j++ {
		c := s[j]
		switch {
		case c >= 0x20 && c <= 0x3f:
		case c >= 0x40 && c <= 0x7e:
			return j + 1
		case c == can || c == sub:
			return j + 1
		case c == esc:
			return j
		case c < 0x20 || c == 0x7f: // executed or ignored by a terminal
		default:
			return j
		}
	}
	return len(s)
}

// TermLen is the length in bytes of the control string terminator that
// starts at s[i]: BEL, ST (ESC \ or U+009C), CAN or SUB; 0 for an ESC that
// is not ST, which ends the string unconsumed; -1 when none starts there.
// StringLen ends a body at the first byte where it is not -1. i is below
// len(s).
func TermLen(s string, i int) int {
	switch c := s[i]; {
	case c == bel || c == can || c == sub:
		return 1
	case c == esc:
		if i+1 < len(s) && s[i+1] == '\\' {
			return 2
		}
		return 0
	case c == 0xc2 && i+1 < len(s) && s[i+1] == 0x9c: // U+009C ST
		return 2
	}
	return -1
}

// stringLen is the length of a control string body up to and including its
// terminator: BEL, ST (ESC \ or U+009C), or CAN/SUB. An ESC that is not ST
// ends the string unconsumed.
func stringLen(s string) int {
	for j := 0; j < len(s); j++ {
		if n := TermLen(s, j); n >= 0 {
			return j + n
		}
	}
	if k := strings.IndexByte(s, '\n'); k >= 0 {
		return k
	}
	return len(s)
}
