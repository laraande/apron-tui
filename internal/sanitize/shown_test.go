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
func blockOf(ps []Piece) string {
	var b strings.Builder
	for _, p := range ps {
		switch {
		case p.Esc:
			b.WriteString(escMark)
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
// Block's, with ␛ where an escape sequence was (C4); every placeholder
// has its form; the rest of an escape sequence is printable ASCII; and the
// whole text is as safe as Block's.
func FuzzBlockShown(f *testing.F) {
	seeds(f)
	for _, s := range []string{"before\rafter", "a\r\nb\r", "\x1b]0;\u0301\x07\u0301", "a\u0D4E\x07\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, ascii := range []bool{false, true} {
			ps := BlockShown(s, ascii)
			if got, want := blockOf(ps), Block(s).String(); got != want {
				t.Fatalf("BlockShown(%q) without placeholders = %q, Block = %q", s, got, want)
			}
			var all strings.Builder
			for _, p := range ps {
				txt := p.Text.String()
				all.WriteString(txt)
				switch {
				case p.Hole && !placeholder.MatchString(txt):
					t.Fatalf("BlockShown(%q): placeholder %q", s, txt)
				case p.Hole && ascii != strings.HasPrefix(txt, "<"):
					t.Fatalf("BlockShown(%q, %v): placeholder %q", s, ascii, txt)
				case p.Removed && !p.Hole && strings.IndexFunc(txt, func(r rune) bool { return r < 0x20 || r >= 0x7f }) >= 0:
					t.Fatalf("BlockShown(%q): escape text %q", s, txt)
				case p.Esc && !p.Hole, p.Hole && !p.Removed, p.Base && (p.Removed || p.Text.String() != dottedBase):
					t.Fatalf("BlockShown(%q): piece %+v", s, p)
				}
			}
			checkSafe(t, "BlockShown", s, all.String(), modeBlock)
		}
	})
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
