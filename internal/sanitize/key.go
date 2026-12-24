package sanitize

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Key returns the collision key of a display name or an ID (design §4.3,
// §9.2; S-M2, V-S-3). Two names or IDs with the same key look alike, so the
// UI shows `Name (@user_id)` or marks a look-alike ID. Key is for comparison
// only: it is never drawn.
//
// The key starts from what Ident draws, in its stand-in form, so two
// strings that draw the same always share a key, with or without Unicode
// mode 2027 (N30). Then come compatibility decomposition (NFKD),
// removal of what Ident removes, white space (and the blank U+2800) trimmed
// and collapsed, and a confusable skeleton in the manner of
// UTS #39 (a small table below: Cyrillic, Greek, and Armenian letters that
// look like Latin ones, the Latin look-alikes i, I, l, 1, |, 0, rn, cl, and
// letters and symbols that look like # or . ! , : ?), case-folded. False positives cost only a longer label, so the table errs
// towards mapping.
func Key(s string) string {
	// N30: "the same name" is equality as drawn, so the key is computed from
	// the Ident output (escape sequences, mark cap, and width cut applied).
	s = Ident(s).s
	// Without Unicode mode 2027 the view draws stand-ins (design §9.1), so
	// the key starts from the coarsest of them: each cluster of several
	// code points as its stand-in for a terminal that measures each code
	// point alone, which is every stand-in the view can draw (flags as
	// letters, 👍🏽 as 👍).
	// Composed first (NFC), so a decomposed é is one code point as the
	// composed one is, and keeps its mark.
	s = StandIns(Safe{norm.NFC.String(s)}, singleCodePoint).s
	// Twice, because folding and decomposition can each make text that the
	// other or the table changes again; the second pass reaches a fixed point
	// for every input the fuzz test has found.
	for range 2 {
		s = norm.NFKD.String(s)
		s = strings.Map(skeletonUpper, s)
		s = folder.String(s)
		s = norm.NFKD.String(s)
		s = keyClean(s)
	}
	return s
}

var folder = cases.Fold()

// singleCodePoint accepts a cluster of one code point that is not a
// regional indicator: the clusters every terminal draws alike.
func singleCodePoint(c string) bool {
	n := 0
	for _, r := range c {
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			return false
		}
		n++
	}
	return n == 1
}

// keyClean removes what Ident removes, collapses white space, maps the
// lowercase confusables, and the multi-letter ones.
func keyClean(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		switch {
		case isControl(r) && !unicode.Is(unicode.White_Space, r):
			continue
		case isBidi(r) || isIgnorable(r) || r == '\uFEFF':
			continue
		case unicode.Is(unicode.White_Space, r) || r == '\u2800':
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		if m, ok := confusableLower[r]; ok {
			r = m
		}
		b.WriteRune(r)
	}
	return multi.Replace(b.String())
}

// multi maps a letter to the two letters it looks like (confusables.txt:
// m → rn, d → cl). The targets contain no source, so one pass is stable.
var multi = strings.NewReplacer("m", "rn", "d", "cl")

// skeletonUpper maps, before case folding, the capitals whose look-alike
// differs from that of their lowercase form.
func skeletonUpper(r rune) rune {
	if m, ok := confusableUpper[r]; ok {
		return m
	}
	return r
}

var confusableUpper = map[rune]rune{
	'\u0397': 'h', // Η GREEK CAPITAL ETA (its lowercase η looks like n)
	'\u039C': 'm', // Μ GREEK CAPITAL MU
	'\u039D': 'n', // Ν GREEK CAPITAL NU (its lowercase ν looks like v)
	'\u03A5': 'y', // Υ GREEK CAPITAL UPSILON
}

// confusableLower maps, after case folding, letters and symbols to the Latin
// letter, digit or mark they look like. The whole family of i, I, l, 1, and | maps to l: I
// looks like l, and folds to i.
var confusableLower = map[rune]rune{
	'i':      'l',
	'0':      'o',
	'1':      'l',
	'|':      'l',
	'\u0131': 'l', // ı dotless i
	'\u0251': 'a', // ɑ
	'\u0261': 'g', // ɡ
	'\u01C0': 'l', // ǀ
	// Cyrillic
	'\u0430': 'a', // а
	'\u0432': 'b', // в (capital В looks like B)
	'\u0433': 'r', // г
	'\u0435': 'e', // е
	'\u0437': '3', // з
	'\u043A': 'k', // к
	'\u043C': 'm', // м
	'\u043D': 'h', // н
	'\u043E': 'o', // о
	'\u043F': 'n', // п
	'\u0440': 'p', // р
	'\u0441': 'c', // с
	'\u0442': 't', // т
	'\u0443': 'y', // у
	'\u0445': 'x', // х
	'\u044C': 'b', // ь
	'\u0455': 's', // ѕ
	'\u0456': 'l', // і
	'\u0458': 'j', // ј
	'\u04BB': 'h', // һ
	'\u04AF': 'y', // ү
	'\u04CF': 'l', // ӏ
	'\u051B': 'q', // ԛ
	'\u051D': 'w', // ԝ
	// Greek
	'\u03B1': 'a', // α
	'\u03B2': 'b', // β
	'\u03B3': 'y', // γ
	'\u03B5': 'e', // ε
	'\u03B6': 'z', // ζ
	'\u03B7': 'n', // η
	'\u03B9': 'l', // ι
	'\u03BA': 'k', // κ
	'\u03BD': 'v', // ν
	'\u03BF': 'o', // ο
	'\u03C1': 'p', // ρ
	'\u03C4': 't', // τ
	'\u03C5': 'u', // υ
	'\u03C7': 'x', // χ
	// Armenian
	'\u0570': 'h', // հ
	'\u0578': 'n', // ո
	'\u057D': 'u', // ս
	'\u0585': 'o', // օ
	// Letters and symbols drawn like a # or like end punctuation (M3.10g,
	// B2). Not the Arabic zeros U+0660 and U+06F0, though they look like a
	// full stop: a room titled with the Arabic number 10 would lose its zero
	// as end punctuation and read as room 1.
	'\u266F': '#', // ♯ MUSIC SHARP SIGN
	'\uA4F8': '.', // ꓸ LISU LETTER TONE MYA TI
	// Drawn like two marks; one is enough for the rule on a title's end.
	'\uA4FA': '.', // ꓺ LISU LETTER TONE MYA CYA (like ..)
	'\uA4FB': '.', // ꓻ LISU LETTER TONE MYA BO (like .,)
	'\u01C3': '!', // ǃ LATIN LETTER RETROFLEX CLICK
	'\u2D51': '!', // ⵑ TIFINAGH LETTER TUAREG YANG
	'\uA4F9': ',', // ꓹ LISU LETTER TONE NA PO
	'\uA4FD': ':', // ꓽ LISU LETTER TONE MYA JEU
	'\u02D0': ':', // ː MODIFIER LETTER TRIANGULAR COLON
	'\u02F8': ':', // ˸ MODIFIER LETTER RAISED COLON
	'\u2236': ':', // ∶ RATIO
	'\uA789': ':', // ꞉ MODIFIER LETTER COLON
	'\u0294': '?', // ʔ LATIN LETTER GLOTTAL STOP
	'\u0242': '?', // ɂ LATIN SMALL LETTER GLOTTAL STOP (the capital Ɂ U+0241 folds to it)
	'\u097D': '?', // ॽ DEVANAGARI LETTER GLOTTAL STOP
}
