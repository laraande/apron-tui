package sanitize

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// HostPart is a part of a text that names a host, or is the userinfo before
// one, and is not ASCII: ASCII is what to draw in place of text[From:To].
type HostPart struct {
	From, To int
	ASCII    Safe
}

// HostsIn is the kind of text Hosts reads: which places in it name a host.
type HostsIn uint8

const (
	// URLAlone is a URL that is only shown, on its own: a link's
	// destination.
	URLAlone HostsIn = iota
	// URLInRun is URLAlone for a URL found in running text, also one that
	// runs into an escape sequence.
	URLInRun
	// Run is running text outside its URLs.
	Run
	// WWWInRun is Run that starts with a `www.` that names a host.
	WWWInRun
)

// Hosts finds each host that text names, with its userinfo, and gives those
// that are not ASCII in ASCII, so that a look-alike host does not show as
// written (design §9.3). text is sanitized, or raw without escape sequences:
// a character that sanitizing removes counts as not there. A host is named
//
//  1. right after a "://", whatever stands before it;
//  2. after "http:", "https:", "ws:", "wss:" or "ftp:", in any case, not
//     right after an ASCII letter, a digit or _ ("news:"), and any run of /
//     and \, which a browser reads as "://"; with none at the text's start
//     only;
//  3. at the text's start, after two or more / and \, and from a "www." in
//     any case.
//
// White space and characters that draw nothing between these and the host
// are passed over. In Run only 1 counts, and white space is not passed over
// (`// x` and `a: // x` are ordinary text); in WWWInRun the "www." too. In a
// URLAlone, the characters that draw nothing after a "//" are a host
// themselves when only a / or \, or the end, follows them, as for a browser.
//
// A host ends at a /, ?, #, \, white space or the end, in Run and WWWInRun at
// one of <>"'` too, as a URL there does; its userinfo ends at the last @, and
// a last : and digits are its port. In running text (all but URLAlone), what
// follows its last letter or digit, with the marks on that, is not part of it:
// a closing ”, a …, an emoji (trim).
// An Apron link (CutApron) names none: its server is an address to join.
//
// The parts are in order and apart, and the work is linear in text.
func Hosts(text string, in HostsIn) []HostPart {
	if isASCII(text) {
		return nil
	}
	if _, apron := CutApron(text); apron && in <= URLInRun {
		return nil
	}
	f := hostFinder{text: text, in: in}
	i, start := 0, 0
	if in != Run {
		start = f.skip(0)
		if to, slashes := f.slashes(start); slashes >= 2 && in != WWWInRun {
			i = to
			f.host(to)
		} else if len(text) >= start+4 && strings.EqualFold(text[start:start+4], "www.") {
			f.host(start + 4) // the "www." stays as written
		}
	}
	for i < len(text) {
		c := strings.IndexByte(text[i:], ':')
		if c < 0 {
			break
		}
		c += i
		i = c + 1
		if h, ok := f.after(c, start); ok {
			f.host(h)
			i = h
		}
	}
	return f.parts
}

type hostFinder struct {
	text  string
	in    HostsIn
	parts []HostPart
}

// after is where the host named by the : at c starts, if it names one. start
// is where the text starts, what draws nothing left out.
func (f *hostFinder) after(c, start int) (int, bool) {
	if f.in <= URLInRun {
		if scheme := f.schemeAt(c); scheme != "" {
			to, slashes := f.slashes(c + 1)
			if slashes >= 2 && f.in == URLAlone {
				f.blankHost(c + 1)
			}
			return to, slashes > 0 || len(f.parts) == 0 && c-len(scheme) == start
		}
	}
	i := c + 1
	for range 2 {
		if i = f.skip(i); i == len(f.text) || f.text[i] != '/' {
			return 0, false
		}
		i++
	}
	return f.skip(i), true
}

// schemeAt is the scheme of rule 2 that ends before the : at c, as it is
// drawn: a host before it may have become one ("ｈttp").
func (f *hostFinder) schemeAt(c int) string {
	const longest = len("https") + 1 // and the character before it
	before := strings.TrimRightFunc(f.text[:c], removed)
	if n := len(f.parts); n > 0 && f.parts[n-1].To >= len(before) && f.parts[n-1].To <= c {
		before = f.parts[n-1].ASCII.String()
	}
	word := make([]byte, 0, longest)
	for len(word) < longest && before != "" {
		r, n := utf8.DecodeLastRuneInString(before)
		before = before[:len(before)-n]
		if removed(r) {
			continue
		}
		if r >= utf8.RuneSelf || !isWordByte(byte(r)) {
			break
		}
		word = append(word, byte(r)|0x20)
	}
	for i, j := 0, len(word)-1; i < j; i, j = i+1, j-1 {
		word[i], word[j] = word[j], word[i]
	}
	switch s := string(word); s {
	case "http", "https", "ws", "wss", "ftp":
		return s
	}
	return ""
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b|0x20 && b|0x20 <= 'z'
}

// skip is the end of the characters from i that are passed over before a
// host. What sanitizing removes at the end of them belongs to the host, and
// is not passed.
func (f *hostFinder) skip(i int) int {
	to := i
	for i < len(f.text) {
		r, n := utf8.DecodeRuneInString(f.text[i:])
		i += n
		switch {
		case removed(r):
			continue
		case isIgnorable(r), unicode.IsSpace(r) && f.in <= URLInRun:
			to = i
		case r == '/' || r == '\\':
			return i - n // no host starts here
		default:
			return to
		}
	}
	return to
}

// slashes is the end of the run of / and \ from i, with what is passed over
// in and after it, and how many they are.
func (f *hostFinder) slashes(i int) (to, count int) {
	for {
		i = f.skip(i)
		if i == len(f.text) || f.text[i] != '/' && f.text[i] != '\\' {
			return i, count
		}
		i++
		count++
	}
}

// blankHost takes the characters that draw nothing between a "//" at i and a
// slash after it, or the end, as a host: a browser does.
func (f *hostFinder) blankHost(i int) {
	if !strings.HasPrefix(f.text[i:], "//") {
		return
	}
	i += 2
	to := i
	for to < len(f.text) {
		r, n := utf8.DecodeRuneInString(f.text[to:])
		if !isIgnorable(r) {
			break
		}
		to += n
	}
	if to > i && (to == len(f.text) || f.text[to] == '/' || f.text[to] == '\\') {
		f.add(i, to)
	}
}

// host adds the parts of the host that starts at from.
func (f *hostFinder) host(from int) {
	to := len(f.text)
	if e := strings.IndexFunc(f.text[from:], f.ends); e >= 0 {
		to = from + e
	}
	if at := strings.LastIndexByte(f.text[from:to], '@'); at >= 0 {
		at += from
		for from < at {
			e := at
			if c := strings.IndexByte(f.text[from:at], ':'); c >= 0 {
				e = from + c
			}
			f.add(from, e)
			from = e + 1
		}
		from = at + 1
	}
	to = f.trim(from, to)
	port := strings.TrimRightFunc(f.text[from:to], func(r rune) bool { return '0' <= r && r <= '9' || removed(r) })
	if strings.HasSuffix(port, ":") {
		to = f.trim(from, from+len(port)-1)
	}
	f.add(from, to)
}

func (f *hostFinder) ends(r rune) bool {
	return !removed(r) && (endsHost(r) || f.in >= Run && strings.ContainsRune("<>\"'`", r))
}

// trim is the end of the host text[from:to] in running text: after its last
// letter or digit and the marks on it. Marks, variation selectors among them,
// go with what they stand on: the U+FE0F of an emoji is no part of the host,
// nor is a keycap's digit.
func (f *hostFinder) trim(from, to int) int {
	if f.in == URLAlone {
		return to
	}
	const keycap, emoji = '\u20E3', '\uFE0F'
	marks, on := -1, rune(0) // the end of the marks passed, and the first of them
	for to > from {
		r, n := utf8.DecodeLastRuneInString(f.text[from:to])
		switch {
		case removed(r):
		case unicode.IsMark(r):
			if marks < 0 {
				marks = to
			}
			if on != keycap {
				on = r
			}
		case readsAsLetter(r) && !(on == keycap && r >= '0' && r <= '9') &&
			!(on == emoji && strings.ContainsRune("ℹⓂ🅰🅱🅾🅿", r)):
			return max(to, marks)
		default:
			marks, on = -1, 0
		}
		to -= n
	}
	return from
}

// readsAsLetter reports a letter or a digit, or a symbol that reads as one: a
// Roman numeral (ⅿ), a circled letter, a letterlike symbol (℮). A ™ or ℠ is a
// mark after a name.
func readsAsLetter(r rune) bool {
	if r == '™' || r == '℠' {
		return false
	}
	return unicode.In(r, unicode.L, unicode.Nd, unicode.Nl, unicode.Other_Alphabetic) || r >= 0x2100 && r <= 0x214F
}

// add adds text[from:to] in ASCII, unless it is that already.
func (f *hostFinder) add(from, to int) {
	if isASCII(f.text[from:to]) {
		return
	}
	h := strings.Map(func(r rune) rune {
		if removed(r) {
			return -1
		}
		return r
	}, f.text[from:to])
	if !isASCII(h) {
		f.parts = append(f.parts, HostPart{from, to, Safe{shownHost(h)}})
	}
}

// removed reports a character that Line and Block remove wherever it stands
// (clean, steps 3 to 5), but for a \r, which ends a host as white space does:
// the pane reads it as a line end (render's normalizeEOL).
func removed(r rune) bool {
	return r != '\n' && r != '\t' && r != '\r' && isControl(r) || isBidi(r) || r == '\uFEFF' ||
		unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

// CutApron is what follows the start of an Apron link in address, its keys
// (spec A.4), and whether address starts as one: `apron:?`, or
// `https://link.apron.chat`, then `/#` or `#`, capitals aside.
func CutApron(address string) (keys string, ok bool) {
	for _, form := range []string{"apron:?", "https://link.apron.chat/#", "https://link.apron.chat#"} {
		if len(address) >= len(form) && asciiFold(address[:len(form)], form) {
			return address[len(form):], true
		}
	}
	return "", false
}

// asciiFold reports whether s is want, ASCII capitals aside: want is
// lower-case, and no other letter folds into it.
func asciiFold(s, want string) bool {
	for i := range len(want) {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != want[i] {
			return false
		}
	}
	return true
}
