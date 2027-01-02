package sanitize

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Display width limits of Line and Ident, in cells (design §9.1 step 8). The
// layout cuts further with Fit; these bound what any one string can take.
const (
	MaxLineWidth  = 512
	MaxIdentWidth = 64
)

// MaxMarks is the most combining marks kept in one grapheme cluster (§9.1
// step 6, S-L8).
const MaxMarks = 4

const (
	blankRune   = '\u2800' // BRAILLE PATTERN BLANK: white space to Ident, as it draws nothing
	escMarkRune = '\u241B'
	escMark     = "\u241B" // ␛: where Block removed an escape sequence (S-M3)
	dottedBase  = "\u25CC" // ◌: base for a string that starts with a mark
	ellipsis    = "\u2026" // …: where Line or Ident cut the text
)

type mode int

const (
	modeLine mode = iota
	modeIdent
	modeBlock
	modeLoad // Block's removals only, for text that goes back into the input (Load)
)

// Line makes single-line server text safe: error messages, status values,
// file titles, labels, notification text. Line breaks and tabs become one
// space; escape sequences are removed without a trace; the result is at most
// MaxLineWidth cells wide.
func Line(s string) Safe { return Safe{clean(s, modeLine, MaxLineWidth)} }

// LineCells is Line cut to cells cells (above 0) in place of MaxLineWidth,
// of s without what draws nothing (words): for prose drawn on one line that
// a view shows more of (a shared file's description, docs/DESIGN.md §8.10).
func LineCells(s string, cells int) Safe {
	out := clean(words(Load(s)), modeLine, max(cells, 1))
	for strings.HasSuffix(out, " ") { // clean dropped a last word that joins what follows it (trimEnd)
		out = trimEnd(strings.TrimRight(out, " "), modeLine)
	}
	return Safe{out}
}

// maxInvisible is the most default-ignorable characters in a row that words
// keeps. An emoji flag's tags, the longest such run in real text, are 6.
const maxInvisible = 8

// words is s with each run of white space, the blank U+2800 included, one
// space, none at its ends, and each word starting with something visible.
// The default-ignorable characters inside a word stay, since they join
// emoji and letters, up to maxInvisible in a row: so no padding fills the
// cut of LineCells. It is "" where s shows nothing.
func words(s string) string {
	var b strings.Builder
	start, run := true, 0 // no character of the word yet; ignorables in a row
	for _, r := range s {
		switch {
		case unicode.Is(unicode.White_Space, r) || r == blankRune:
			start = true
			continue
		case isIgnorable(r):
			if run++; start || run > maxInvisible {
				continue
			}
		case start:
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			start, run = false, 0
		case !attaches(r): // a mark between them starts no new run
			run = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Ident makes an identity field safe: a name, a title, a user_id, a room_id.
// It does what Line does, and also removes every default-ignorable code point
// and format character (zero-width characters, Hangul fillers, tag
// characters, variation selectors, U+FFF9–U+FFFB), and collapses each run of
// white space, the blank U+2800 included, to one space, without leading or
// trailing space: so no padding fills the cut. The result is
// at most MaxIdentWidth cells wide.
func Ident(s string) Safe { return Safe{clean(s, modeIdent, MaxIdentWidth)} }

// IdentCells is Ident cut to cells cells (above 0) in place of MaxIdentWidth,
// and to as many bytes per cell: for a name with something of ours after it
// (docs/DESIGN.md §4.3).
func IdentCells(s string, cells int) Safe { return Safe{clean(s, modeIdent, max(cells, 1))} }

// IdentWhole is Ident with no cut at MaxIdentWidth, for a caller that cuts
// the text its own way (a thread's title, prefilled from a message). The
// caller bounds s.
func IdentWhole(s string) Safe { return Safe{clean(s, modeIdent, 0)} }

// BannerReserved are the characters that the desktop's banner leaves out of
// every text (docs/DESIGN.md §8.11): they separate the parts of its
// sequences, or are markup to a desktop.
const BannerReserved = ";<&"

// IdentBanner is Ident for a banner: without BannerReserved, which go before
// the cut, so that no run of them pushes out the rest of the name. The
// caller bounds s, as for IdentWhole.
func IdentBanner(s string) Safe {
	if !strings.ContainsAny(s, BannerReserved) {
		return Ident(s)
	}
	return Ident(strings.Map(func(r rune) rune {
		if strings.ContainsRune(BannerReserved, r) {
			return -1
		}
		return r
	}, IdentWhole(s).s))
}

// Block makes multi-line server text safe: message text, descriptions,
// welcome, code. It keeps \n and \t, turns U+2028 and U+2029 into \n, and
// leaves one ␛ where it removed an escape sequence, so that a reader can tell
// that another client may show something different (S-M3). It does not cut.
func Block(s string) Safe { return Safe{clean(s, modeBlock, 0)} }

// Load is message text as the EDIT mode puts it into the input: Block's
// removals and nothing added (no escape mark where a sequence was, no
// dotted circle before a mark with no base), except that a lone \r
// becomes \n. The removals are every escape
// sequence, the controls other than \n and \t, the bidi controls, U+FEFF,
// the prepended concatenation marks (U+0600 and its kind), marks past
// MaxMarks, and a character that would join a cluster after it at a line's
// end (trimEnd). \r\n, \r, U+2028 and U+2029 are each one \n; a tab stays.
// Load of Load's result is itself.
func Load(s string) string { return clean(s, modeLoad, 0) }

// Name is how an author is shown: Ident(name), or Ident(userID) when the name
// has nothing visible after sanitizing (design §4.3), or "?" when neither has.
func Name(name, userID string) Safe {
	if n := Ident(name); visible(n.s) {
		return n
	}
	if id := Ident(userID); visible(id.s) {
		return id
	}
	return Safe{"?"} // an invisible user_id breaks spec 2.4, but the server is untrusted
}

// NameKey is the collision key of the name an author is shown by:
// Key(Name(name, userID)). Two user_ids with the same key are told apart
// on screen (design §4.3, N86).
func NameKey(name, userID string) string { return Key(Name(name, userID).String()) }

// IdentUnchanged reports whether Ident leaves s as it is. A user_id or
// room_id for which it is false holds invisible or removed characters (the
// width cut does not count: IDs have no length limit): it is
// marked as a look-alike and never inserted by completion (design §4.3, §8.8;
// V-S-3).
func IdentUnchanged(s string) bool { return clean(s, modeIdent, 0) == s }

// IdentCut reports whether Ident cuts s: what it draws is wider than
// MaxIdentWidth cells or longer than its byte bound (cut). A lookup by
// name uses it so that a long argument does not match the cut names of
// others (slice M3.2a5, B1).
func IdentCut(s string) bool {
	full := clean(s, modeIdent, 0)
	return cut(full, MaxIdentWidth) != full
}

// Outgoing cleans text that the user sends: it removes the bidirectional
// controls (N1) and nothing else.
func Outgoing(s string) string {
	if strings.IndexFunc(s, isBidi) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isBidi(r) {
			return -1
		}
		return r
	}, s)
}

// clean runs the pipeline of design §9.1. maxWidth 0 means no cut.
func clean(s string, m mode, maxWidth int) string { return cleanTrace(s, m, maxWidth, nil) }

// cleanTrace is clean that, with t, also records in t where it removed
// what (BlockShown, shown.go): every step that removes a character tells t,
// so the removal rules stay here, in one place. A nil t records nothing.
func cleanTrace(s string, m mode, maxWidth int, t *trace) string {
	// Step 1: invalid UTF-8 becomes U+FFFD.
	s = strings.ToValidUTF8(s, "\uFFFD")

	var b strings.Builder
	b.Grow(len(s))
	space := false // Ident: a space is pending
	for i := 0; i < len(s); {
		// Step 2: escape sequences.
		if n := escapeLen(s, i); n > 0 {
			t.escape(b.Len(), s[i:i+n]) // Line's without a trace in its text (LineShown)
			if m == modeBlock {
				b.WriteString(escMark)
			}
			i += n
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == '\r' && m == modeLoad:
			if strings.HasPrefix(s[i:], "\n") {
				continue // \r\n is one line end
			}
			r = '\n'
		case r == '\n' || r == '\t' || r == '\u2028' || r == '\u2029':
			if m != modeBlock && m != modeLoad {
				r = ' '
			} else if r != '\t' {
				r = '\n'
			}
		case isControl(r): // step 3
			if r != '\r' || !strings.HasPrefix(s[i:], "\n") { // \r\n is a line end (BlockShown)
				t.removed(b.Len(), r)
			}
			continue
		case isBidi(r): // step 4 (N1)
			t.removed(b.Len(), r)
			continue
		case r == '\uFEFF': // step 5, Line and Block
			t.removed(b.Len(), r)
			continue
		case unicode.Is(unicode.Prepended_Concatenation_Mark, r): // step 5, all modes
			// U+0600 and its kind join the cluster after them, which the
			// width table then counts 0 cells: the letter would draw
			// without being counted. Ident drops them as ignorable too.
			t.removed(b.Len(), r)
			continue
		case m == modeIdent && isIgnorable(r): // step 5, Ident
			continue
		}
		if m == modeIdent {
			if unicode.Is(unicode.White_Space, r) || r == blankRune {
				space = b.Len() > 0
				continue
			}
			if space {
				b.WriteByte(' ')
				space = false
			}
		}
		b.WriteRune(r)
	}
	out := trimLines(b.String(), m, t.step())
	out = limitMarks(out, m != modeLoad, t.step())
	t.step()
	if maxWidth > 0 {
		out = cut(out, maxWidth)
	}
	return out
}

// LineRune is what Line draws for the rune r, whatever is around it: a space
// for a tab or a line break, and nothing (false) for a control, a bidi
// control, U+FEFF or a prepended concatenation mark (steps 3 to 5). For a
// layout that measures text Line will draw (TestLineRuneAsLine). It does not
// know escape sequences: the caller's text holds none.
func LineRune(r rune) (rune, bool) {
	switch {
	case r == '\n' || r == '\t' || r == '\u2028' || r == '\u2029':
		return ' ', true
	case isControl(r), isBidi(r), r == '\uFEFF', unicode.Is(unicode.Prepended_Concatenation_Mark, r):
		return 0, false
	}
	return r, true
}

// LineTrim is s without what Line drops from its end (step 7): for the same
// layout, after LineRune.
func LineTrim(s string) string { return trimEnd(s, modeLine) }

// trimLines applies trimEnd to each line of s: each line of Block's text,
// the whole of Line's and Ident's. With t it tells t each character it
// drops.
func trimLines(s string, m mode, t *trace) string {
	if t == nil {
		if (m != modeBlock && m != modeLoad) || !strings.Contains(s, "\n") {
			return trimEnd(s, m)
		}
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			lines[i] = trimEnd(l, m)
		}
		return strings.Join(lines, "\n")
	}
	var b strings.Builder
	b.Grow(len(s))
	for p := 0; ; {
		end := len(s)
		if m == modeBlock || m == modeLoad {
			if e := strings.IndexByte(s[p:], '\n'); e >= 0 {
				end = p + e
			}
		}
		k := p + len(trimEnd(s[p:end], m))
		t.copy(&b, s, p, k)
		for j := k; j < end; {
			r, n := utf8.DecodeRuneInString(s[j:])
			t.move(j, b.Len())
			t.removed(b.Len(), r)
			j += n
		}
		if end == len(s) {
			break
		}
		t.copy(&b, s, end, end+1)
		p = end + 1
	}
	t.move(len(s), b.Len())
	return b.String()
}

// trimEnd (step 7) drops from the end of a line what would join with what the
// layout draws after it: a ZWJ or ZWNJ (Line), and a character that forms
// one cluster with the space after it, such as a prepended concatenation
// mark (U+0600; grapheme rule GB9b), which would also make the row's width
// differ from the sum of its parts. Ident's trailing space, which dropping
// one can leave, goes too.
func trimEnd(s string, m mode) string {
	for s != "" {
		r, n := utf8.DecodeLastRuneInString(s)
		if !(m == modeLine && (r == '\u200C' || r == '\u200D')) && !joinsForward(r) &&
			!(m == modeIdent && r == ' ') {
			return s
		}
		s = s[:len(s)-n]
	}
	return s
}

// joinsForward reports whether r forms one grapheme cluster with a space
// after it, by the client's width table.
func joinsForward(r rune) bool {
	if r < 0x600 {
		return false
	}
	n := 0
	Clusters(string(r)+" ", func(string, int) bool { n++; return true })
	return n == 1
}

// limitMarks keeps at most MaxMarks combining marks on one base, and, with
// base, puts U+25CC before an attaching code point (a mark, ZWJ, ZWNJ, a
// variation selector, a tag character) that has no base of its own: at the
// start of the string, after \n or \t, after the ␛ that Block leaves (so
// that marks cannot disguise it, S-M3), or after a zero-width format
// character (NeedsBase). So it cannot attach to whatever the layout draws
// before it (step 6, S-L8). Load passes no base: its text goes back into
// the input, which draws it through Line, and Line puts the U+25CC in then.
//
// It works on runs of attaching code points rather than on grapheme clusters
// from the width table, because a terminal with newer Unicode tables than
// the width table's attaches marks that it puts in clusters of their own.
// With t it tells t each mark it drops.
func limitMarks(s string, base bool, t *trace) string {
	if t == nil && !hasAttaching(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + len(dottedBase))
	var run MarkRun
	for i, r := range s {
		t.move(i, b.Len())
		dot, keep := run.Next(r)
		if dot && base {
			b.WriteString(dottedBase)
		}
		if !keep {
			t.removed(b.Len(), r)
			continue
		}
		b.WriteRune(r)
	}
	t.move(len(s), b.Len())
	return b.String()
}

// MarkRun is step 6 (limitMarks) rune by rune, from a string's start: for a
// layout that measures, piece by piece, text Line will draw.
type MarkRun struct {
	prev  rune // the last rune kept, once begun
	begun bool
	marks int // on the current base
}

// Next takes the string's next rune: dot, U+25CC goes before it (NeedsBase);
// keep, it is not past MaxMarks.
func (m *MarkRun) Next(r rune) (dot, keep bool) {
	prev := rune(-1)
	if m.begun {
		prev = m.prev
	}
	dot = NeedsBase(prev, r)
	if dot || !attaches(r) {
		m.marks = 0
	}
	if unicode.Is(unicode.M, r) {
		if m.marks++; m.marks > MaxMarks {
			return dot, false
		}
	}
	m.prev, m.begun = r, true
	return dot, true
}

// NeedsBase reports whether Line puts U+25CC before r when prev is the rune
// before it in the same string (-1 at its start): r attaches and has no base
// of its own (MarkRun).
func NeedsBase(prev, r rune) bool {
	return attaches(r) && (prev == -1 || prev == '\n' || prev == '\t' || prev == escMarkRune ||
		(isIgnorable(prev) && !attaches(prev)))
}

func hasAttaching(s string) bool {
	for _, r := range s {
		if attaches(r) {
			return true
		}
	}
	return false
}

// attaches: a code point that joins what comes before it rather than
// standing alone: a combining mark (by Go's Unicode tables), ZWJ, ZWNJ, a
// variation selector, a tag character, an emoji skin-tone modifier, or
// one of four letters that extend the cluster before them (Thai and Lao
// AM, the halfwidth kana voicing marks): after a space, each is part of
// the space's cluster in the width table (TestAttachesCoversTheTable).
func attaches(r rune) bool {
	if r < 0x300 {
		return false
	}
	return unicode.Is(unicode.M, r) || r == 0x200c || r == 0x200d ||
		unicode.Is(unicode.Variation_Selector, r) || (r >= 0xe0020 && r <= 0xe007f) ||
		(r >= 0x1f3fb && r <= 0x1f3ff) ||
		r == 0x0e33 || r == 0x0eb3 || r == 0xff9e || r == 0xff9f
}

// maxBytesPerCell bounds the bytes of a cut string, so that zero-width
// clusters cannot make a narrow string arbitrarily long. An emoji flag tag
// sequence, the longest common cluster, is 28 bytes in 2 cells.
const maxBytesPerCell = 32

// cut shortens s by whole grapheme clusters to at most max cells and
// max*maxBytesPerCell bytes, ending it with … when it cut (step 8).
func cut(s string, max int) string {
	if len(s) <= max*maxBytesPerCell && StringWidth(s) <= max {
		return s
	}
	// Room for the ellipsis: 1 cell, or 2 with RUNEWIDTH_EASTASIAN.
	budget := max - StringWidth(ellipsis)
	if budget < 0 {
		return ""
	}
	var b strings.Builder
	w := 0
	Clusters(s, func(c string, cw int) bool {
		if w+cw > budget || b.Len()+len(c)+len(ellipsis) > max*maxBytesPerCell {
			return false
		}
		w += cw
		b.WriteString(c)
		return true
	})
	b.WriteString(ellipsis)
	return b.String()
}

// HasControl reports whether s holds a C0 control, DEL, or a C1 control:
// in text the user gives (a --name, a token), a mistake to refuse rather
// than something to strip and send.
func HasControl(s string) bool { return strings.ContainsFunc(s, isControl) }

// isControl: C0 controls, DEL, and C1 controls (step 3).
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

// isBidi: every bidirectional control (step 4, N1): the embeddings and
// overrides U+202A–U+202E (§3.5.2), the isolates U+2066–U+2069, and the marks
// U+200E, U+200F, U+061C.
func isBidi(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
		r == 0x200e || r == 0x200f || r == 0x061c
}

// isIgnorable: Default_Ignorable_Code_Point and every other format character
// (Cf), plus the interlinear annotation characters U+FFF9–U+FFFB, but never
// white space (step 5). Default_Ignorable_Code_Point is derived from
// Other_Default_Ignorable_Code_Point, Cf, and Variation_Selector (UAX #44);
// the derivation's exceptions are all Cf, which Ident removes anyway.
func isIgnorable(r rune) bool {
	if r < 0xad {
		return false
	}
	if unicode.Is(unicode.White_Space, r) {
		return false
	}
	return unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Cf, unicode.Variation_Selector) ||
		(r >= 0xfff9 && r <= 0xfffb)
}

// Visible reports whether an Ident result shows anything: a rune other
// than white space (as Name decides).
func Visible(s string) bool { return visible(s) }

// visible reports whether an Ident result shows anything: a rune other than
// a space, which Ident also makes of the blank U+2800.
func visible(s string) bool { return strings.Trim(s, " ") != "" }
