package sanitize

import (
	"regexp"
	"strings"
	"testing"
)

// shownText is BlockShown's text with each placeholder in [ ], so a table
// can tell a placeholder from the same characters typed.
func shownText(ps []Piece) string {
	var b strings.Builder
	for _, p := range ps {
		if p.Hole {
			b.WriteString("[" + p.Text.String() + "]")
			continue
		}
		b.WriteString(p.Text.String())
	}
	return b.String()
}

// blockOf is the text Block gives back from BlockShown's pieces: the kept
// pieces (not the Base ◌ it adds), with ␛ where an escape sequence starts (C4).
func blockOf(ps []Piece) string { return keptOf(ps, modeBlock) }

// keptOf is the text of BlockShown's (modeBlock) or LineShown's (modeLine)
// kept pieces, with Block's ␛ where an escape sequence starts.
func keptOf(ps []Piece, m mode) string {
	var b strings.Builder
	for _, p := range ps {
		switch {
		case p.Esc:
			if m == modeBlock {
				b.WriteString(escMark)
			}
		case !p.Removed && !p.Base:
			b.WriteString(p.Text.String())
		}
	}
	return b.String()
}

// TestBlockShownEscapes: an escape sequence shows as ⟨ESC⟩ and the rest
// of it as text, an 8-bit one as its introducer's code point (C1, B3).
func TestBlockShownEscapes(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"CSI", "a\x1b[31mred", "a[⟨ESC⟩][31mred"},
		{"lone ESC", "a\x1b", "a[⟨ESC⟩]"},
		{"two-byte", "\x1bcx", "[⟨ESC⟩]cx"},
		{"OSC with BEL", "\x1b]0;title\x07x", "[⟨ESC⟩]]0;title[⟨U+0007⟩]x"},
		{"OSC with ST", "\x1b]52;c;QQ\x1b\\x", "[⟨ESC⟩]]52;c;QQ[⟨ESC⟩]\\x"},
		{"C0 inside CSI", "\x1b[3\x081mx", "[⟨ESC⟩][3[⟨U+0008⟩]1mx"},
		{"8-bit CSI", "\u009b31mX", "[⟨U+009B⟩]31mX"},
		{"8-bit OSC and ST", "\u009d0;t\u009cX", "[⟨U+009D⟩]0;t[⟨U+009C⟩]X"},
		{"non-ASCII in a control string", "\x1b]0;\u00E9\u202E\x07", "[⟨ESC⟩]]0;[⟨U+00E9⟩][⟨U+202E⟩][⟨U+0007⟩]"},
		{"unterminated OSC stops at a line", "hi\x1b]0;t\nnext", "hi[⟨ESC⟩]]0;t\nnext"},
		{"mark after a sequence keeps its base", "\x1b\u0301", "[⟨ESC⟩]◌\u0301"},
	} {
		if got := shownText(BlockShown(c.in, false)); got != c.want {
			t.Errorf("%s: BlockShown(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestBlockShownRemoved: every other character Block removes shows as
// ⟨U+XXXX⟩; \r\n is a line end; a lone \r is ⟨U+000D⟩; U+FFFD and U+25CC
// stay as drawn (C2, B3).
func TestBlockShownRemoved(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"C0", "a\x00b\x07c", "a[⟨U+0000⟩]b[⟨U+0007⟩]c"},
		{"DEL", "a\x7fb", "a[⟨U+007F⟩]b"},
		{"C1", "a\u0085b", "a[⟨U+0085⟩]b"},
		{"bidi", "x\u202Ey\u2066z\u200F", "x[⟨U+202E⟩]y[⟨U+2066⟩]z[⟨U+200F⟩]"},
		{"BOM", "a\uFEFFb", "a[⟨U+FEFF⟩]b"},
		{"prepended mark", "a\u0600b", "a[⟨U+0600⟩]b"},
		{"fifth mark", "e\u0301\u0302\u0303\u0304\u0305z", "e\u0301\u0302\u0303\u0304[⟨U+0305⟩]z"},
		{"line-end joiner", "a\u0D4E\nb\u0D4E", "a[⟨U+0D4E⟩]\nb[⟨U+0D4E⟩]"},
		{"joiner before a removed control", "a\u0D4E\x07\nb", "a[⟨U+0D4E⟩][⟨U+0007⟩]\nb"},
		{"CRLF", "a\r\nb", "a\nb"},
		{"lone CR", "before\rafter", "before[⟨U+000D⟩]after"},
		{"CR at the end", "a\r", "a[⟨U+000D⟩]"},
		{"invalid UTF-8", "a\xffb", "a\uFFFDb"},
		{"mark with no base", "\u0301x", "◌\u0301x"},
		{"five digits", "a\U000110BDb", "a[⟨U+110BD⟩]b"},
		{"tab and line separator kept", "a\tb\u2028c", "a\tb\nc"},
	} {
		if got := shownText(BlockShown(c.in, false)); got != c.want {
			t.Errorf("%s: BlockShown(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestBlockShownASCII: in ASCII mode the placeholders read <U+202E> and
// <ESC> (B4).
func TestBlockShownASCII(t *testing.T) {
	if got, want := shownText(BlockShown("a\u202Eb\x1b[1mc", true)), "a[<U+202E>]b[<ESC>][1mc"; got != want {
		t.Errorf("BlockShown ascii = %q, want %q", got, want)
	}
}

var placeholder = regexp.MustCompile(`^(⟨(ESC|U\+[0-9A-F]{4,6})⟩|<(ESC|U\+[0-9A-F]{4,6})>)$`)

// FuzzBlockShown: taking the placeholders out of BlockShown's text gives
// Block's, with ␛ where an escape sequence was (C4), and out of
// LineShown's, Line's uncut; every placeholder has its form; the rest of
// an escape sequence is printable ASCII; and the whole text is as safe as
// Block's or Line's.
func FuzzBlockShown(f *testing.F) {
	seeds(f)
	for _, s := range []string{"before\rafter", "a\r\nb\r", "\x1b]0;\u0301\x07\u0301", "a\u0D4E\x07\n", "x\u200D", "a\u200C\x1b[1m"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, c := range []struct {
			fn    string
			m     mode
			shown func(string, bool) []Piece
		}{{"BlockShown", modeBlock, BlockShown}, {"LineShown", modeLine, LineShown}} {
			for _, ascii := range []bool{false, true} {
				fuzzShown(t, s, ascii, c.fn, c.m, c.shown(s, ascii))
			}
		}
	})
}

// fuzzShown checks the pieces ps of fn (BlockShown or LineShown, mode m)
// for s.
func fuzzShown(t *testing.T, s string, ascii bool, fn string, m mode, ps []Piece) {
	t.Helper()
	if got, want := keptOf(ps, m), clean(s, m, 0); got != want {
		t.Fatalf("%s(%q) without placeholders = %q, want %q", fn, s, got, want)
	}
	var all strings.Builder
	for _, p := range ps {
		txt := p.Text.String()
		all.WriteString(txt)
		switch {
		case p.Hole && !placeholder.MatchString(txt):
			t.Fatalf("%s(%q): placeholder %q", fn, s, txt)
		case p.Hole && ascii != strings.HasPrefix(txt, "<"):
			t.Fatalf("%s(%q, %v): placeholder %q", fn, s, ascii, txt)
		case p.Removed && !p.Hole && strings.IndexFunc(txt, func(r rune) bool { return r < 0x20 || r >= 0x7f }) >= 0:
			t.Fatalf("%s(%q): escape text %q", fn, s, txt)
		case p.Esc && !p.Hole, p.Hole && !p.Removed, p.Base && (p.Removed || p.Text.String() != dottedBase):
			t.Fatalf("%s(%q): piece %+v", fn, s, p)
		}
	}
	// As safe as Block's text; LineShown's on one line too, but uncut.
	checkSafe(t, fn, s, all.String(), modeBlock)
	if m == modeLine && strings.ContainsAny(all.String(), "\n\t") {
		t.Fatalf("%s(%q) = %q: line break", fn, s, all.String())
	}
}

// TestBlockShownMarkAfterHole: a mark that follows a removed character or
// an escape sequence's text gets a ◌ of its own, not part of Block's
// text, so it does not draw on the placeholder.
func TestBlockShownMarkAfterHole(t *testing.T) {
	for in, want := range map[string]string{
		"e\u202E\u0301x": "e[⟨U+202E⟩]◌\u0301x",
		"\x1b[1m\u200Dx": "[⟨ESC⟩][1m◌\u200Dx",
		"e\u0301\u202Ex": "e\u0301[⟨U+202E⟩]x",
	} {
		ps := BlockShown(in, false)
		if got := shownText(ps); got != want {
			t.Errorf("BlockShown(%q) = %q, want %q", in, got, want)
		}
		if got, want := blockOf(ps), Block(in).String(); got != want {
			t.Errorf("BlockShown(%q) without placeholders = %q, Block = %q", in, got, want)
		}
	}
}

// TestLineShown: LineShown shows what Line removes, uncut: an escape
// sequence as ⟨ESC⟩ and its rest with no ␛ kept, line breaks and tabs as
// one space, and a ZWJ or ZWNJ that Line drops at the end (step 7) as a
// placeholder, which BlockShown keeps (B3).
func TestLineShown(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"line-end ZWJ", "go\u200D", "go[⟨U+200D⟩]"},
		{"line-end ZWNJ after a removed control", "go\u200C\x07", "go[⟨U+200C⟩][⟨U+0007⟩]"},
		{"inner ZWJ kept", "a\u200Db", "a\u200Db"},
		{"escape", "a\x1b[1mb", "a[⟨ESC⟩][1mb"},
		{"breaks", "a\nb\tc\u2028d", "a b c d"},
		{"bidi", "a\u202Eb", "a[⟨U+202E⟩]b"},
	} {
		ps := LineShown(c.in, false)
		if got := shownText(ps); got != c.want {
			t.Errorf("%s: LineShown(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if got, want := keptOf(ps, modeLine), clean(c.in, modeLine, 0); got != want {
			t.Errorf("%s: LineShown(%q) without placeholders = %q, Line = %q", c.name, c.in, got, want)
		}
	}
	if got, want := shownText(BlockShown("go\u200D", false)), "go\u200D"; got != want {
		t.Errorf("BlockShown = %q, want %q", got, want)
	}
}

// TestShownAs: the caller's bytes are shown for a sequence by the rules of
// its own (printable ASCII as text, the rest as placeholders), and the kept
// text around it stays Block's and Line's.
func TestShownAs(t *testing.T) {
	as := func(seq string) string {
		if seq == "\x1b]x\x07" {
			return "\u009dt\u202Eé"
		}
		return seq
	}
	const in = "é\x1b]x\x07é\x1b[1mb"
	want := "é[⟨U+009D⟩]t[⟨U+202E⟩][⟨U+00E9⟩]é[⟨ESC⟩][1mb"
	if got := shownText(BlockShownAs(in, false, as)); got != want {
		t.Errorf("BlockShownAs = %q, want %q", got, want)
	}
	if got := shownText(LineShownAs(in, false, as)); got != want {
		t.Errorf("LineShownAs = %q, want %q", got, want)
	}
	if got, want := keptOf(BlockShownAs(in, false, as), modeBlock), Block(in).String(); got != want {
		t.Errorf("BlockShownAs without placeholders = %q, Block = %q", got, want)
	}
}
