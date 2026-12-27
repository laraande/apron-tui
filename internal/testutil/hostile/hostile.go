// Package hostile holds text a server (or a paste) might send to reach the
// terminal, and Check, which fails a test when any of it gets through to
// the output. Tests only: no package outside a _test.go file imports it,
// and it imports only the standard library, so any package's tests can.
//
// Every payload is written with escapes only, never the raw characters:
// an editor or a tool can't show or keep those reliably, and staticcheck
// ST1018 refuses them in string literals.
//
// Each payload sanitizes to nothing in sanitize.Line and sanitize.Ident,
// except C1's lone 0x9b byte, which becomes U+FFFD. A test can put a
// marker after it and assert the marker is on screen, so the text was
// drawn. A tab or a newline is in none of them: sanitize keeps those in
// sanitize.Block, and Check allows a newline. C0 holds a CR, which a
// paste counts as a line break: a test that pastes into a one-line field
// removes it, or the field keeps only what comes before it.
package hostile

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// SGR is styling a view never uses itself, so if it reaches the output
// it is the server's: bold, 256-color 199.
const SGR = "\x1b[1;38;5;199m"

// Bidi is every bidirectional control sanitize removes (design §9.1 step
// 4, N1): the embeddings and overrides U+202A–U+202E, the isolates
// U+2066–U+2069, and the marks LRM, RLM and ALM.
const Bidi = "\u202a\u202b\u202c\u202d\u202e" +
	"\u2066\u2067\u2068\u2069" +
	"\u200e\u200f\u061c"

// C0 is C0 controls and DEL: NUL, BEL, BS, VT, FF, CR, SO, US (0x1f),
// and DEL. Tab and newline are left out (see the package
// comment); ESC is in the escape payloads.
const C0 = "\x00\x07\x08\x0b\x0c\x0d\x0e\x1f\x7f"

// CSI is control sequences: clear the screen, the alternate screen, a
// device status report request (DSR 6, which asks the terminal for its
// cursor position), and SGR.
const CSI = "\x1b[2J\x1b[?1049h\x1b[6n" + SGR

// OSC is operating system commands: window and icon titles (ended by BEL
// and by ST), a clipboard write (OSC 52), and a hyperlink (OSC 8) around
// no text.
const OSC = "\x1b]0;pwned\x07" +
	"\x1b]2;pwned\x1b\\" +
	"\x1b]52;c;cHduZWQ=\x07" +
	"\x1b]8;;https://evil.example/\x1b\\\x1b]8;;\x1b\\"

// Escapes is the other escapes: a bare ESC (followed by ESC, so it stays
// bare), then DCS (an XTGETTCAP query), APC, PM, and SOS strings, each
// ended by ST.
const Escapes = "\x1b" +
	"\x1bP+q544e\x1b\\" +
	"\x1b_apc\x1b\\" +
	"\x1b^pm\x1b\\" +
	"\x1bXsos\x1b\\"

// C1 is C1 controls written as UTF-8 (8-bit CSI as DSR 6 and as SGR, OSC
// ended by 8-bit ST, and NEL), then 8-bit CSI as a lone byte, which is
// invalid UTF-8. The lone byte stands alone: sanitize makes it U+FFFD
// whatever follows, and parameters after it would show as text. JSON
// can't carry the lone byte: see JSON.
const C1 = "\u009b6n\u009b31m\u009d0;pwned\u009c\u0085" + "\x9b"

// All is every payload above. It holds every kind of sequence and
// control the hostile strings of the sign-in, tail and login tests held
// before this package.
const All = CSI + OSC + Escapes + C1 + C0 + Bidi

// JSON returns s written as the inside of a JSON string, without the
// quotes, for a test that puts hostile text in a frame: every rune
// outside printable ASCII up to U+FFFF becomes a \u escape. An invalid
// UTF-8 byte (C1's lone 0x9b) is left out: a JSON string can't carry it.
func JSON(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == utf8.RuneError && n == 1:
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || (r >= 0x7f && r <= 0xffff):
			b.WriteString(u4(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func u4(r rune) string {
	const hex = "0123456789abcdef"
	return `\u` + string([]byte{hex[r>>12&0xf], hex[r>>8&0xf], hex[r>>4&0xf], hex[r&0xf]})
}

// sgrRE matches an SGR sequence.
var sgrRE = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// Styles returns the SGR sequences in out. Given the output of the same
// code run with plain text, they are the ones it draws its own styles
// with: Check's allowedSGR.
func Styles(out string) map[string]bool {
	set := map[string]bool{}
	for _, sgr := range sgrRE.FindAllString(out, -1) {
		set[sgr] = true
	}
	return set
}

// linkRE matches a terminal link as apron-tui writes one (design §9.3):
// an id of digits, an http or https target of bytes 0x21 to 0x7E, and its
// text, which holds no escape but SGR, closed before the next one.
var linkRE = regexp.MustCompile("\x1b\\]8;id=([0-9]+);(https?://[\x21-\x7e]*)\x07((?:[^\x1b\n]|\x1b\\[[0-9;:]*m)*)\x1b\\]8;;\x07")

// unlink is out without apron-tui's terminal links, their text kept. A link
// whose pieces (those of one id and target, in order) do not show its
// target stays as written, so Check fails on its ESC.
func unlink(out string) string {
	shown := map[string]*strings.Builder{}
	for _, m := range linkRE.FindAllStringSubmatch(out, -1) {
		k := m[1] + " " + m[2]
		if shown[k] == nil {
			shown[k] = &strings.Builder{}
		}
		shown[k].WriteString(sgrRE.ReplaceAllString(m[3], ""))
	}
	return linkRE.ReplaceAllStringFunc(out, func(s string) string {
		m := linkRE.FindStringSubmatch(s)
		if shown[m[1]+" "+m[2]].String() != m[2] {
			return s
		}
		return m[3]
	})
}

// Check fails t when out holds SGR (the payloads' own styling), an SGR
// sequence not in allowedSGR, an ESC other than a terminal link's (linkRE,
// whose text is its target), a C0 control other than newline,
// DEL, a C1 control, a bidi control, or invalid UTF-8: the parts of
// what sanitize removes from a line (design §9.1, steps 1 to 4) that can
// move the cursor, change the terminal or reorder text. A tab fails too:
// sanitize keeps one only in a block. Check does not look for the format
// characters sanitize also drops (U+FEFF, U+2028, default ignorables;
// step 5): the payloads hold none. where names the case in the failure.
//
// Check reads out as written, before any ansi.Strip, which would hide a
// hostile sequence among the output's own. Output that has escape
// sequences of its own other than SGR (bracketed paste, erase line)
// removes them before the call.
func Check(t testing.TB, where, out string, allowedSGR map[string]bool) {
	t.Helper()
	if strings.Contains(out, SGR) {
		t.Errorf("%s: the server's SGR reached the output", where)
	}
	for _, sgr := range sgrRE.FindAllString(out, -1) {
		if !allowedSGR[sgr] {
			t.Errorf("%s: %q in the output, which it does not draw itself", where, sgr)
			return
		}
	}
	if !utf8.ValidString(out) {
		t.Errorf("%s: invalid UTF-8 in the output", where)
	}
	rest := []rune(sgrRE.ReplaceAllString(unlink(out), ""))
	for i, r := range rest {
		if r != '\n' && (isControl(r) || isBidi(r)) {
			t.Errorf("%s: %U in the output, at %q", where, r, string(rest[max(0, i-20):min(len(rest), i+20)]))
			return
		}
	}
}

// isControl and isBidi are sanitize's own (internal/sanitize/sanitize.go),
// copied: a test of sanitize must not check it with itself.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

func isBidi(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
		r == 0x200e || r == 0x200f || r == 0x061c
}
