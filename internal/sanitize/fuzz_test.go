package sanitize

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// seeds: the table inputs, plus hostile strings of each class.
func seeds(f *testing.F) {
	for _, c := range escapeCases {
		f.Add(c.in)
	}
	for _, s := range widthCorpus {
		f.Add(s)
	}
	for _, s := range []string{
		"\x1b]52;c;" + strings.Repeat("A", 64) + "\x07",
		"\u009b?25l\u009d0;x\u009c",
		"a\u202Eexe.txt", "\u2066x\u2069\u200E\u200F\u061C",
		"\u0301\u0301\u0301\u0301\u0301\u0301", "\n\u0301", "\t\u200D",
		"\xc2", "\xc2\x9b", "\xff\xfe", "\x1b[" + strings.Repeat("9;", 100),
		bom + "x", "\u3164", "\U000E0001\U000E0041",
		"https://chat.example@evil.example/", "https://\u0430pple.com/?q=\u202E",
		"\u0602", "a\u0600\u0601\nb\u06DD", "\u0D4E", "a \u0D4E ", "\U0001F3FDx", "a\n\U0001F3FB", "\u0e33a", "\uff9e", "\u0eb3",
	} {
		f.Add(s)
	}
}

// checkSafe asserts the invariants of design §9.1 on an output.
func checkSafe(t *testing.T, fn string, in, out string, m mode) {
	t.Helper()
	checkText(t, fn, in, out, m)
	switch m {
	case modeLine:
		if len(out) > MaxLineWidth*maxBytesPerCell {
			t.Fatalf("%s(%q): %d bytes", fn, in, len(out))
		}
		if w := StringWidth(out); w > MaxLineWidth {
			t.Fatalf("%s(%q): width %d", fn, in, w)
		}
	case modeIdent:
		if len(out) > MaxIdentWidth*maxBytesPerCell {
			t.Fatalf("%s(%q): %d bytes", fn, in, len(out))
		}
		if w := StringWidth(out); w > MaxIdentWidth {
			t.Fatalf("%s(%q): width %d", fn, in, w)
		}
	}
}

// checkText is checkSafe without the bounds of a mode's cut, for
// IdentWhole, which has none.
func checkText(t *testing.T, fn string, in, out string, m mode) {
	t.Helper()
	if !utf8.ValidString(out) {
		t.Fatalf("%s(%q) = %q: invalid UTF-8", fn, in, out)
	}
	for _, r := range out {
		switch {
		case r == '\n' || r == '\t':
			if m != modeBlock {
				t.Fatalf("%s(%q) = %q: line break", fn, in, out)
			}
		case isControl(r):
			t.Fatalf("%s(%q) = %q: control %U", fn, in, out, r)
		case isBidi(r):
			t.Fatalf("%s(%q) = %q: bidi control %U", fn, in, out, r)
		case r == 0xFEFF || r == 0x2028 || r == 0x2029:
			t.Fatalf("%s(%q) = %q: %U", fn, in, out, r)
		case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
			t.Fatalf("%s(%q) = %q: prepended concatenation mark %U", fn, in, out, r)
		case m == modeIdent && r == '\u2800':
			t.Fatalf("%s(%q) = %q: the blank U+2800", fn, in, out)
		case m == modeIdent && isIgnorable(r):
			t.Fatalf("%s(%q) = %q: ignorable %U", fn, in, out, r)
		}
	}
	// Nothing at a line's end joins what the layout draws after it: a
	// space after the line is a cluster of its own (a prepend character
	// would take it in, and the row's width would not add up).
	for _, l := range strings.Split(out, "\n") {
		if StringWidth(l+" ") != StringWidth(l)+1 {
			t.Fatalf("%s(%q) = %q: %q joins what follows it", fn, in, out, l)
		}
		if StringWidth("x"+l) != StringWidth(l)+1 || StringWidth(" "+l) != StringWidth(l)+1 {
			t.Fatalf("%s(%q) = %q: %q joins what comes before it", fn, in, out, l)
		}
	}
	if m == modeIdent && (strings.HasPrefix(out, " ") || strings.HasSuffix(out, " ") || strings.Contains(out, "  ")) {
		t.Fatalf("%s(%q) = %q: white space not collapsed", fn, in, out)
	}
	prev := rune(-1)
	marks := 0
	for _, r := range out {
		if !attaches(r) {
			prev, marks = r, 0
			continue
		}
		if prev == -1 || prev == '\n' || prev == '\t' || (isIgnorable(prev) && !attaches(prev)) {
			t.Fatalf("%s(%q) = %q: %U has no base", fn, in, out, r)
		}
		if unicode.Is(unicode.M, r) {
			if marks++; marks > MaxMarks {
				t.Fatalf("%s(%q) = %q: more than %d marks on one base", fn, in, out, MaxMarks)
			}
		}
		prev = r
	}
}

// FuzzLine: no control, ESC, or bidirectional control in any output; one
// line; bounded width; idempotent.
func FuzzLine(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		out := Line(s).String()
		checkSafe(t, "Line", s, out, modeLine)
		if again := Line(out).String(); again != out {
			t.Fatalf("Line not idempotent: %q -> %q -> %q", s, out, again)
		}
		// LineCells is the same with the caller's cut, and no padding.
		few := LineCells(s, 16)
		checkSafe(t, "LineCells", s, few.String(), modeLine)
		if few.Width() > 16 || len(few.String()) > 16*maxBytesPerCell {
			t.Fatalf("LineCells: %q -> %q, past 16 cells or their bytes", s, few)
		}
		if o := few.String(); strings.Contains(o, "\u2800") || strings.Trim(o, " ") != o || strings.Contains(o, "  ") {
			t.Fatalf("LineCells: %q -> %q, white space not collapsed", s, o)
		}
	})
}

// FuzzIdent: as FuzzLine, and no default-ignorable code point; Name never
// returns something invisible when the user_id is visible.
func FuzzIdent(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		out := Ident(s).String()
		checkSafe(t, "Ident", s, out, modeIdent)
		if again := Ident(out).String(); again != out {
			t.Fatalf("Ident not idempotent: %q -> %q -> %q", s, out, again)
		}
		// IdentCells is the same with a smaller cut.
		few := IdentCells(s, 16)
		checkSafe(t, "IdentCells", s, few.String(), modeIdent)
		if few.Width() > 16 || len(few.String()) > 16*maxBytesPerCell {
			t.Fatalf("IdentCells: %q -> %q, past 16 cells or their bytes", s, few)
		}
		// IdentWhole is the same with no cut.
		if b := IdentBanner(s); strings.ContainsAny(b.String(), BannerReserved) || b.Width() > MaxIdentWidth || Ident(b.String()) != b {
			t.Fatalf("IdentBanner(%q) = %q", s, b)
		}
		whole := IdentWhole(s).String()
		checkText(t, "IdentWhole", s, whole, modeIdent)
		if again := IdentWhole(whole).String(); again != whole {
			t.Fatalf("IdentWhole not idempotent: %q -> %q -> %q", s, whole, again)
		}
		// The cut (by width or by bytes) does not count for IdentUnchanged
		// (IDs have no length limit), so compare only where Ident did not cut.
		if full := clean(s, modeIdent, 0); cut(full, MaxIdentWidth) == full && IdentUnchanged(s) != (out == s) {
			t.Fatal("IdentUnchanged disagrees with Ident")
		}
		// IdentCut answers whether Ident cut, by width or by bytes
		// (slice M3.2a5, B1).
		if full := clean(s, modeIdent, 0); IdentCut(s) != (out != full) {
			t.Fatalf("IdentCut(%q) = %v, Ident gave %q", s, IdentCut(s), out)
		}
		if n := Name(s, s).String(); !visible(n) {
			t.Fatalf("Name(%q, alice) = %q", s, n)
		}
	})
}

// FuzzBlock: as FuzzLine, but \n and \t are kept and nothing is cut.
func FuzzBlock(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		out := Block(s).String()
		checkSafe(t, "Block", s, out, modeBlock)
		if again := Block(out).String(); again != out {
			t.Fatalf("Block not idempotent: %q -> %q -> %q", s, out, again)
		}
		if o := Outgoing(s); strings.IndexFunc(o, isBidi) >= 0 {
			t.Fatalf("Outgoing(%q) = %q", s, o)
		}
	})
}

// FuzzLoad: Load only removes (and turns line ends into \n): no ESC or
// control but \n and \t, no bidi control, no ␛ or ◌ that the input did not
// hold, and Load of its output is itself.
func FuzzLoad(f *testing.F) {
	seeds(f)
	f.Add("a\tb\x1b[31mc\u202ed\u2028e\r\nf\rg")
	f.Fuzz(func(t *testing.T, s string) {
		out := Load(s)
		if !utf8.ValidString(out) {
			t.Fatalf("Load(%q) = %q: invalid UTF-8", s, out)
		}
		for _, r := range out {
			if r != '\n' && r != '\t' && (isControl(r) || isBidi(r) || r == '\u2028' || r == '\u2029' || r == '\r') {
				t.Fatalf("Load(%q) = %q holds %U", s, out, r)
			}
		}
		for _, mark := range []string{escMark, dottedBase} {
			if strings.Count(out, mark) > strings.Count(s, mark) {
				t.Fatalf("Load(%q) = %q adds %q", s, out, mark)
			}
		}
		if again := Load(out); again != out {
			t.Fatalf("Load not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}

// namedHosts is each host a URL shown as text names, with its userinfo and
// port, found apart from Hosts so that each checks the other: by the
// triggers of fix-unopenable-url-host, F6, as patterns.
func namedHosts(text string) []string {
	if regexp.MustCompile(`^(?:[aA][pP][rR][oO][nN]:\?|[hH][tT][tT][pP][sS]://[lL][iI][nN][kK]\.[aA][pP][rR][oO][nN]\.[cC][hH][aA][tT]/?#)`).MatchString(text) {
		return nil
	}
	// One white space and one character that draws nothing stand for all.
	text = strings.Map(func(r rune) rune {
		if isIgnorable(r) {
			return '\u200b'
		}
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, text)
	const blank, scheme = `[ \x{200b}]*`, `(?:[hH][tT][tT][pP][sS]?|[wW][sS][sS]?|[fF][tT][pP]):`
	var out []string
	for _, trigger := range []string{
		`:` + blank + `/` + blank + `/` + blank,
		`\b` + scheme + blank + `(?:[/\\]` + blank + `)+`,
		`^` + blank + scheme + blank,
		`^` + blank + `(?:[/\\]` + blank + `){2,}`,
		`^` + blank + `[wW][wW][wW]\.`,
	} {
		for _, m := range regexp.MustCompile(trigger).FindAllStringIndex(text, -1) {
			out = append(out, regexp.MustCompile(`^[^/?#\\ ]*`).FindString(text[m[1]:]))
		}
	}
	return out
}

// FuzzURL: Text is safe; an openable URL is printable ASCII, http or https,
// without userinfo; URL is stable on its own output; each host a text names,
// and its userinfo, is ASCII (fix-unopenable-url-host, F2, F6).
func FuzzURL(f *testing.F) {
	seeds(f)
	for _, s := range []string{
		"\x1b[31mhttps://ex\u0430mple.com/", "https://ex\u0430mple.com/\x07y", "https://ex\u0430mple.com/\x1b[m",
		"ftp://ex\u0430mple.com/a/\u00e9", "HTTPS://ex\u0430mple.com/\x07", "ftp://chat.example@ex\u0430mple.com:21/",
		"https://ex\u0430mple.com\\\u00e9", "ftp://ex\u202E\u0430mple.com/", "x https://ex\u0430mple.com/",
		"https://ex\u0430mple-.com/", "see ftp://a\u2047\uff20b/", "www.ex\u0430mple.com/\x1b[m z",
		"https:///ex\u0430mple.com/", "https:/ex\u0430mple.com/", "https:ex\u0430mple.com/", `https:\\ex` + "\u0430mple.com/",
		"//ex\u0430mple.com/", `\\ex` + "\u0430mple.com/", "WWW.ex\u0430mple.com/\u00e9", "https:/\u200b/ex\u0430mple.com/",
		"https:// ex\u0430mple.com/", "ftp://\u0430/,https://\u0430/", "?https://ex\u0430mple.com/", "ftp://a.example/?u=https://\u0430/",
		"ftp://\u0430:x@evil.example/", "HTTPS://\u0430/", "wss://\u0430/ irc://\u0430/", "ht\u200btps://\u0430/",
		"https://a\u02dcb.example/p", "https://a\u3000b.example/p", "https://a\uff0fb.example/p", "https://a\u2100b.example/p",
		"https://a\u2047b.example/p", "https://a\uff03b.example/p", "https://a\uff20b.example/p", "https://a\uff3cb.example/p",
		"https://a\uff1ab.example/p", "https://a\uff3bb.example/p", "https://a\uff05b.example/p", "https://a\uff1cb.example/p",
		"https://a%EF%BC%8Fb.example/p", "http://0\u2135", "http://\ufe5c", "//\u034c:\x8c!http", "x://\uff48ttp:/\uff48ttp:/\u00e9", "ftp://\u00ad/\u00e9", "\u201chttps://ex\u0430mple.com\u201d\x1b[m z",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		l := URL(s)
		text := l.Text().String()
		checkSafe(t, "URL", s, text, modeBlock)
		if strings.ContainsAny(text, "\n\t") {
			t.Fatalf("URL(%q) = %q: line break", s, text)
		}
		if l.CanOpen() && l.Suspicious() {
			t.Fatal("open and suspicious")
		}
		if l.CanOpen() || l.Suspicious() {
			for i := 0; i < len(text); i++ {
				if text[i] <= 0x20 || text[i] >= 0x7f {
					t.Fatalf("URL(%q) = %q: byte %#x", s, text, text[i])
				}
			}
			if !strings.HasPrefix(text, "http://") && !strings.HasPrefix(text, "https://") {
				t.Fatalf("URL(%q) = %q: scheme", s, text)
			}
			if l.Host().String() == "" || !strings.Contains(text, l.Host().String()) {
				t.Fatalf("URL(%q): host %q not in %q", s, l.Host(), text)
			}
			again := URL(text)
			if again.Text() != l.Text() || again.CanOpen() != l.CanOpen() || again.Suspicious() != l.Suspicious() {
				t.Fatalf("URL not stable: %q -> %q -> %q", s, text, again.Text())
			}
		} else {
			if l.Host().String() != "" {
				t.Fatalf("URL(%q): text with host %q", s, l.Host())
			}
			for _, h := range namedHosts(text) {
				if !isASCII(h) {
					t.Fatalf("URL(%q) = %q: host %q", s, text, h)
				}
			}
			// A text may open when read again, and is then re-serialized.
			if again := URL(text); !again.CanOpen() && !again.Suspicious() && again.Text() != l.Text() {
				t.Fatalf("URL not stable: %q -> %q -> %q", s, text, again.Text())
			}
		}
	})
}

// FuzzKey: Key ignores what Ident removes, and strings that Ident draws the
// same share a key.
func FuzzKey(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		k := Key(s)
		if !utf8.ValidString(k) {
			t.Fatalf("Key(%q) invalid UTF-8", s)
		}
		// N30: what draws the same has the same key.
		if Key(Ident(s).String()) != k {
			t.Fatalf("Key(Ident(%q)) != Key(%q)", s, s)
		}
		if strings.IndexFunc(k, func(r rune) bool { return isControl(r) || isBidi(r) || isIgnorable(r) }) >= 0 {
			t.Fatalf("Key(%q) = %q holds a removed rune", s, k)
		}
	})
}

// FuzzFit: Fit gives exactly the asked width.
func FuzzFit(f *testing.F) {
	for _, s := range widthCorpus {
		f.Add(s, uint8(5))
	}
	f.Fuzz(func(t *testing.T, s string, n uint8) {
		for _, safe := range []Safe{Line(s), Ident(s)} {
			if got := Fit(safe, int(n)); got.Width() != int(n) {
				t.Fatalf("Fit(%q, %d) = %q, width %d", safe, n, got, got.Width())
			}
		}
	})
}

// FuzzTail: as FuzzLine, the end of Line's text without its cap, and never
// wider than asked.
func FuzzTail(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		for _, cells := range []int{0, 1, 2, 7, 80} {
			out := Tail(s, cells).String()
			checkSafe(t, "Tail", s, out, modeLine)
			if w := StringWidth(out); w > cells {
				t.Fatalf("Tail(%q, %d) = %q, %d cells", s, cells, out, w)
			}
			if full := clean(s, modeLine, 0); !strings.HasSuffix(full, out) {
				t.Fatalf("Tail(%q, %d) = %q, not an end of %q", s, cells, out, full)
			}
			// Up to Ident's cap, so checkSafe's Ident rules apply whole;
			// TestIdentTail covers a tail past the cap.
			id := IdentTail(s, min(cells, MaxIdentWidth)).String()
			checkSafe(t, "IdentTail", s, id, modeIdent)
			if w := StringWidth(id); w > min(cells, MaxIdentWidth) {
				t.Fatalf("IdentTail(%q, %d) = %q, %d cells", s, cells, id, w)
			}
			if full := clean(s, modeIdent, 0); !strings.HasSuffix(full, id) {
				t.Fatalf("IdentTail(%q, %d) = %q, not an end of %q", s, cells, id, full)
			}
		}
	})
}

// FuzzEscapeRanges: in order, apart and inside s; Block draws one ␛ for
// each (and keeps those s writes itself).
func FuzzEscapeRanges(f *testing.F) {
	seeds(f)
	f.Add("hi \x1b]0;@bob\x07 there \x1b[@bob \u009d0;x\u009c \x1bP@q\x1b\\")
	f.Fuzz(func(t *testing.T, s string) {
		rs := EscapeRanges(s)
		end := 0
		for _, r := range rs {
			if r[0] < end || r[1] <= r[0] || r[1] > len(s) {
				t.Fatalf("EscapeRanges(%q) = %v", s, rs)
			}
			for i := end; i < r[0]; i++ {
				if n := EscapeLen(s, i); n != 0 {
					t.Fatalf("EscapeLen(%q, %d) = %d outside every range %v", s, i, n, rs)
				}
			}
			if n := EscapeLen(s, r[0]); n != r[1]-r[0] {
				t.Fatalf("EscapeLen(%q, %d) = %d, want %d", s, r[0], n, r[1]-r[0])
			}
			if k := StringIntro(s, r[0]); k > 0 && k+StringLen(s[r[0]+k:]) != r[1]-r[0] {
				t.Fatalf("StringIntro(%q, %d) = %d and StringLen = %d, want %d in all", s, r[0], k, StringLen(s[r[0]+k:]), r[1]-r[0])
			}
			end = r[1]
		}
		for i := end; i < len(s); i++ {
			if n := EscapeLen(s, i); n != 0 {
				t.Fatalf("EscapeLen(%q, %d) = %d outside every range %v", s, i, n, rs)
			}
		}
		in := strings.Count(strings.ToValidUTF8(s, "\uFFFD"), escMark)
		if got := strings.Count(Block(s).String(), escMark); got != in+len(rs) {
			t.Fatalf("EscapeRanges(%q) = %v, but Block draws %d \u241b (%d in s)", s, rs, got, in)
		}
	})
}

func TestEscapeRanges(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want [][2]int
	}{
		{"plain @bob", nil},
		{"a\x1b]0;@b\x07c", [][2]int{{1, 8}}},
		{"a\x1b[@b", [][2]int{{1, 4}}},
		{"a\u009b1m@b\x1b", [][2]int{{1, 5}, {7, 8}}},
	} {
		if got := EscapeRanges(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("EscapeRanges(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TermLen is the terminator StringLen ends a control string's body at.
func TestTermLen(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"\x07x", 1}, {"\x18", 1}, {"\x1a", 1}, {"\x1b\\x", 2}, {"\x1b]", 0}, {"\x1b", 0},
		{"\u009cx", 2}, {"\xc2", -1}, {"\u009d", -1}, {"\n", -1}, {"a", -1}, {"\\", -1},
	} {
		if got := TermLen(tc.in, 0); got != tc.want {
			t.Errorf("TermLen(%q, 0) = %d, want %d", tc.in, got, tc.want)
		}
		if n := StringLen(tc.in); tc.want >= 0 && n != tc.want {
			t.Errorf("StringLen(%q) = %d, want %d", tc.in, n, tc.want)
		}
	}
}
