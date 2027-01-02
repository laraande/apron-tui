package sanitize

import (
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

const bom = "\xef\xbb\xbf" // U+FEFF, spelled in bytes

// Escape sequences of every kind (design §9.1 step 2), with what Line and
// Block make of them.
var escapeCases = []struct {
	name, in, line, block string
}{
	{"SGR", "a\x1b[31mred\x1b[0mb", "aredb", "a␛red␛b"},
	{"CSI private", "\x1b[?1049hx", "x", "␛x"},
	{"OSC title BEL", "x\x1b]0;evil\x07y", "xy", "x␛y"},
	{"OSC 52 ST", "x\x1b]52;c;ZXZpbA==\x1b\\y", "xy", "x␛y"},
	{"OSC 8 link", "\x1b]8;;http://evil/\x1b\\click\x1b]8;;\x1b\\", "click", "␛click␛"},
	{"DCS sixel", "\x1bPq#0;2;0;0;0\x1b\\x", "x", "␛x"},
	{"APC kitty", "\x1b_Gf=100;AAAA\x1b\\x", "x", "␛x"},
	{"PM", "\x1b^secret\x1b\\x", "x", "␛x"},
	{"SOS", "\x1bXsecret\x1b\\x", "x", "␛x"},
	{"8-bit CSI", "\u009b31mX", "X", "␛X"},
	{"8-bit OSC ST", "\u009d0;t\u009cX", "X", "␛X"},
	{"8-bit DCS", "\u0090q\u009cX", "X", "␛X"},
	{"8-bit APC", "\u009fG\u009cX", "X", "␛X"},
	{"charset", "a\x1b(Bb", "ab", "a␛b"},
	{"DECALN", "a\x1b#8b", "ab", "a␛b"},
	{"DECSC RIS", "a\x1b7\x1bcb", "ab", "a␛␛b"},
	{"CAN aborts CSI", "\x1b[31\x18m", "m", "␛m"},
	{"SUB aborts OSC", "\x1b]0;t\x1ax", "x", "␛x"},
	{"ESC ends OSC", "\x1b]0;t\x1b[31mX", "X", "␛␛X"},
	{"C0 inside CSI", "\x1b[3\n1mX", "X", "␛X"},
	{"unterminated OSC", "a\x1b]0;rest of text", "a", "a␛"},
	{"unterminated CSI", "a\x1b[31", "a", "a␛"},
	{"lone ESC end", "a\x1b", "a", "a␛"},
	{"ESC non-ASCII", "\x1bé", "é", "␛é"},
	{"ESC ESC", "\x1b\x1b[1mx", "x", "␛␛x"},
	{"ESC DEL", "\x1b\x7fx", "x", "␛x"},
	{"CSI ends at non-ASCII", "\x1b[3éx", "éx", "␛éx"},
}

func TestEscapeSequences(t *testing.T) {
	// Review fixes: DEL inside CSI, an unterminated control string stops at
	// the next line break, trailing joiners in Line.
	more := []struct{ in, line, block string }{
		{"\x1b[31\x7fmX", "X", "\u241BX"},
		{"hi\x1b]0;title\nline2\nline3", "hi line2 line3", "hi\u241B\nline2\nline3"},
		{"bob\u200D", "bob", "bob\u200D"},
	}
	for _, c := range more {
		if got := Line(c.in).String(); got != c.line {
			t.Errorf("Line(%q) = %q, want %q", c.in, got, c.line)
		}
		if got := Block(c.in).String(); got != c.block {
			t.Errorf("Block(%q) = %q, want %q", c.in, got, c.block)
		}
	}
	for _, c := range escapeCases {
		if got := Line(c.in).String(); got != c.line {
			t.Errorf("%s: Line(%q) = %q, want %q", c.name, c.in, got, c.line)
		}
		if got := Ident(c.in).String(); got != c.line {
			t.Errorf("%s: Ident(%q) = %q, want %q", c.name, c.in, got, c.line)
		}
		if got := IdentWhole(c.in).String(); got != c.line {
			t.Errorf("%s: IdentWhole(%q) = %q, want %q", c.name, c.in, got, c.line)
		}
		if got := Block(c.in).String(); got != c.block {
			t.Errorf("%s: Block(%q) = %q, want %q", c.name, c.in, got, c.block)
		}
	}
}

func TestControls(t *testing.T) {
	cases := []struct {
		name, in, line, ident, block string
	}{
		{"C0", "a\x00b\x07c\x08d\x0ce", "abcde", "abcde", "abcde"},
		{"DEL and C1", "a\x7fb\u0085c\u0084d", "abcd", "abcd", "abcd"},
		{"invalid UTF-8", "a\xffb", "a�b", "a�b", "a�b"},
		{"raw 8-bit CSI byte", "\x9b31m", "�31m", "�31m", "�31m"},
		{"CRLF", "a\r\nb", "a b", "a b", "a\nb"},
		{"tab", "a\tb", "a b", "a b", "a\tb"},
		{"line separators", "a\u2028b\u2029c", "a b c", "a b c", "a\nb\nc"},
		{"BOM", "a" + bom + "b", "ab", "ab", "ab"},
		{"zero width space", "a\u200Bb", "a\u200Bb", "ab", "a\u200Bb"},
		{"ZWJ emoji", "👩\u200D💻", "👩\u200D💻", "👩💻", "👩\u200D💻"},
		{"Hangul filler", "a\u3164b", "a\u3164b", "ab", "a\u3164b"},
		{"tag character", "a\U000E0041b", "a\U000E0041b", "ab", "a\U000E0041b"},
		{"variation selector", "a\uFE0Fb", "a\uFE0Fb", "ab", "a\uFE0Fb"},
		{"interlinear annotation", "a\uFFF9b\uFFFBc", "a\uFFF9b\uFFFBc", "abc", "a\uFFF9b\uFFFBc"},
		{"white space", "  Ada \u00A0 Lovelace\u3000\t", "  Ada \u00A0 Lovelace\u3000 ", "Ada Lovelace", "  Ada \u00A0 Lovelace\u3000\t"},
	}
	for _, c := range cases {
		if got := Line(c.in).String(); got != c.line {
			t.Errorf("%s: Line(%q) = %q, want %q", c.name, c.in, got, c.line)
		}
		if got := Ident(c.in).String(); got != c.ident {
			t.Errorf("%s: Ident(%q) = %q, want %q", c.name, c.in, got, c.ident)
		}
		if got := IdentWhole(c.in).String(); got != c.ident {
			t.Errorf("%s: IdentWhole(%q) = %q, want %q", c.name, c.in, got, c.ident)
		}
		if got := Block(c.in).String(); got != c.block {
			t.Errorf("%s: Block(%q) = %q, want %q", c.name, c.in, got, c.block)
		}
	}
}

// N1: a terminal cannot isolate text direction, so every bidirectional
// control is removed from every server string and from what the user sends.
func TestN1_AllBidiControlsRemoved(t *testing.T) {
	bidi := []rune{0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0x200e, 0x200f, 0x061c}
	for _, r := range bidi {
		in := "file" + string(r) + "gpj.exe"
		for name, got := range map[string]string{
			"Line":       Line(in).String(),
			"Ident":      Ident(in).String(),
			"IdentWhole": IdentWhole(in).String(),
			"Block":      Block(in).String(),
			"Outgoing":   Outgoing(in),
		} {
			if got != "filegpj.exe" {
				t.Errorf("%s(%U) = %q", name, r, got)
			}
		}
	}
	if got := Outgoing("keep\x1b[31m\u200B\n"); got != "keep\x1b[31m\u200B\n" {
		t.Errorf("Outgoing removed more than bidi controls: %q", got)
	}
}

// A banner's name loses its reserved characters before the cut, so that no
// run of them hides the rest, and is as Ident has it otherwise.
func TestIdentBanner(t *testing.T) {
	for in, want := range map[string]string{
		"R&D":                                    "RD",
		"Q & A":                                  "Q A",
		"Ada":                                    "Ada",
		";<&":                                    "",
		strings.Repeat(";", 70) + "Ada":          "Ada",
		strings.Repeat("a", MaxIdentWidth) + "&": strings.Repeat("a", MaxIdentWidth),
		"\u202e;\x1b[31mA\u200b;da":              "Ada",
	} {
		if got := IdentBanner(in).String(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	long := ";" + strings.Repeat("a", 100)
	if got, want := IdentBanner(long), Ident(long[1:]); got != want {
		t.Errorf("cut: %q, want %q", got, want)
	}
}

func TestMarks(t *testing.T) {
	five := "\u0301\u0302\u0303\u0304\u0305"
	cases := []struct {
		name, in, line, block string
	}{
		{"capped", "e" + five + "\u0306x", "e\u0301\u0302\u0303\u0304x", "e\u0301\u0302\u0303\u0304x"},
		{"four kept", "e\u0301\u0302\u0303\u0304", "e\u0301\u0302\u0303\u0304", "e\u0301\u0302\u0303\u0304"},
		{"leading mark", "\u0301abc", "◌\u0301abc", "◌\u0301abc"},
		{"leading ZWJ", "\u200D\u0301x", "◌\u200D\u0301x", "◌\u200D\u0301x"},
		{"leading VS", "\uFE0Fx", "◌\uFE0Fx", "◌\uFE0Fx"},
		{"after newline", "a\n\u0301b", "a \u0301b", "a\n◌\u0301b"},
		{"after tab", "a\t\u0301b", "a \u0301b", "a\t◌\u0301b"},
		{"after removed control", "\x00\u0301", "◌\u0301", "◌\u0301"},
		{"after removed escape", "\x1b[1m\u0301", "◌\u0301", "␛◌\u0301"},
		{"after zero width space", "\u200b\u0301x", "\u200b◌\u0301x", "\u200b◌\u0301x"},
		// U+1AE5 is a mark in Go's tables but not in the width table's: capped all the same.
		{"newer marks capped", "e" + strings.Repeat("\u1AE5", 6), "e" + strings.Repeat("\u1AE5", 4), "e" + strings.Repeat("\u1AE5", 4)},
		{"leading spacing mark", "\u093F\u0915", "◌\u093F\u0915", "◌\u093F\u0915"},
	}
	for _, c := range cases {
		if got := Line(c.in).String(); got != c.line {
			t.Errorf("%s: Line(%q) = %q, want %q", c.name, c.in, got, c.line)
		}
		if got := Block(c.in).String(); got != c.block {
			t.Errorf("%s: Block(%q) = %q, want %q", c.name, c.in, got, c.block)
		}
	}
	// Ident removes the ZWJ and the variation selector before step 6.
	if got := Ident("\u200D\u0301x").String(); got != "◌\u0301x" {
		t.Errorf("Ident = %q", got)
	}
	if got := Ident("  \u0301x").String(); got != "◌\u0301x" {
		t.Errorf("Ident after trimmed space = %q", got)
	}
}

func TestWidthLimit(t *testing.T) {
	long := strings.Repeat("a", 600)
	got := Line(long)
	if got.Width() != MaxLineWidth || !strings.HasSuffix(got.String(), "…") {
		t.Errorf("Line width %d, suffix %q", got.Width(), got.String()[len(got.String())-3:])
	}
	if s := Line(strings.Repeat("a", MaxLineWidth)).String(); strings.HasSuffix(s, "…") {
		t.Error("Line cut text that fit")
	}
	wide := Ident(strings.Repeat("字", 100))
	if w := wide.Width(); w > MaxIdentWidth || w < MaxIdentWidth-1 {
		t.Errorf("Ident width %d", w)
	}
	if !strings.HasSuffix(wide.String(), "字…") {
		t.Errorf("Ident cut %q", wide.String())
	}
	// Zero-width clusters cannot make a narrow string long.
	zw := Line(strings.Repeat("\u200B", 100000))
	if n := len(zw.String()); n > MaxLineWidth*maxBytesPerCell {
		t.Errorf("Line of zero-width spaces is %d bytes", n)
	}
	if n := len(Fit(zw, 10).String()); n > 10*maxBytesPerCell+10 {
		t.Errorf("Fit of zero-width spaces is %d bytes", n)
	}
	if b := Block(long + "\n" + long).String(); b != long+"\n"+long {
		t.Error("Block cut")
	}
}

func TestName(t *testing.T) {
	cases := []struct{ name, id, want string }{
		{"Ada", "ada", "Ada"},
		{"\u3164", "alice", "alice"},
		{"  \u200B ", "bob", "bob"},
		{"\u2800", "carol", "carol"},
		{"\x1b]0;x\x07", "dave", "dave"},
		{"", "eve", "eve"},
		{"\u202E", "\u202Emallory", "mallory"},
		{"\u3164", "\u200B", "?"},
	}
	for _, c := range cases {
		if got := Name(c.name, c.id).String(); got != c.want {
			t.Errorf("Name(%q, %q) = %q, want %q", c.name, c.id, got, c.want)
		}
	}
}

// U+2800, a blank that is no white space to Unicode, is white space to Ident
// before its cut, so padding with it cannot fill the cut; Line, Block and
// Load keep it.
func TestIdentBlank(t *testing.T) {
	for _, n := range []int{1, 58, 60, 200} {
		pad := strings.Repeat("\u2800", n)
		for in, want := range map[string]string{
			"alice" + pad: "alice", pad + "alice": "alice", "al" + pad + "ice": "al ice",
			"al " + pad + " ice": "al ice", pad: "", " " + pad + " ": "",
		} {
			if got := Ident(in).String(); got != want {
				t.Errorf("%d blanks: Ident(%q) = %q, want %q", n, in, got, want)
			}
		}
		in := "a" + pad + "b"
		if l, b, o := Line(in).String(), Block(in).String(), Load(in); l != in || b != in || o != in {
			t.Errorf("%d blanks: Line %q, Block %q, Load %q", n, l, b, o)
		}
	}
}

// LineCells leaves no white space at the ends, also where the last word is a
// character that joins what follows it, which clean drops.
func TestLineCellsEnds(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{" a  b ", "a b"},
		{"a \u0d4e ", "a"},
		{"a \U000111c2 ", "a"},
		{"a \u0d4e \u0d4e ", "a"},
		{"a \u0d4e\u200d ", "a"},
		{"\u0d4e ", ""},
		{"a \u0d4eb ", "a \u0d4eb"},
	} {
		got := LineCells(c.in, 16).String()
		if got != c.want {
			t.Errorf("LineCells(%+q) = %+q, want %+q", c.in, got, c.want)
		}
		if again := LineCells(got, 16).String(); again != got {
			t.Errorf("LineCells(%+q) = %+q: not idempotent", got, again)
		}
	}
}

// V-S-3: an ID with a removed character is not equal to its Ident form.
func TestIdentUnchanged(t *testing.T) {
	for _, s := range []string{"alice", "guest_1234", "Ada Lovelace", strings.Repeat("a", 100), "\u0430lice", "字"} {
		if !IdentUnchanged(s) {
			t.Errorf("IdentUnchanged(%q) = false", s)
		}
	}
	for _, s := range []string{"al\u200Bice", "alice\u3164", "a  b", " a", "a\u202E", "a\x1b[1m", "a\uFE0F", "\u0301a", "a" + bom, "a\u2800", "a\u2800b"} {
		if IdentUnchanged(s) {
			t.Errorf("IdentUnchanged(%q) = true", s)
		}
	}
}

// S-M2 and V-S-3: look-alike names and IDs share a collision key.
func TestKey(t *testing.T) {
	same := [][]string{
		{"Alice", "\u0410lice", "Alice\u3164", "Al\u200Bice", "alice", "ALICE", "AIice", "A1ice", "Ａlice", "\U0001D400lice", " Alice ", "Ali\u0441e", "Al\u202Eice", "Alice\u2800", "Alice" + strings.Repeat("\u2800", 60), strings.Repeat("\u2800", 200) + "Alice"},
		{"bob", "Bob", "\u0412ob", "b\u043Eb", "b0b", "ｂｏｂ"},
		{"mallory", "rnallory", "\u043Callory"},
		{"dave", "clave"},
		{"Hank", "\u041Dank", "\u0397ank"},
		{"Ada Lovelace", "Ada  Lovelace", "Ada\u00A0Lovelace", "Ada\tLovelace", "Ada" + strings.Repeat("\u2800", 60) + "Lovelace"},
		{"zoë", "zoe\u0308", "zo\u0435\u0308"},
	}
	for _, group := range same {
		k := Key(group[0])
		for _, s := range group[1:] {
			if got := Key(s); got != k {
				t.Errorf("Key(%q) = %q, Key(%q) = %q; want equal", s, got, group[0], k)
			}
		}
	}
	differ := [][2]string{{"alice", "bob"}, {"alice", "alicia"}, {"Ada Lovelace", "AdaLovelace"}, {"zoe", "zoë"}}
	for _, p := range differ {
		if Key(p[0]) == Key(p[1]) {
			t.Errorf("Key(%q) == Key(%q)", p[0], p[1])
		}
	}
	// The §12 M0 cases by name.
	for _, s := range []string{"\u0410lice", "Alice\u3164", "Al\u200Bice"} {
		if Key(s) != Key("Alice") {
			t.Errorf("Key(%q) != Key(Alice)", s)
		}
	}
	if Key("\u0430lice") != Key("alice") {
		t.Error("Cyrillic \u0430lice and alice differ")
	}
}

// Letters and symbols drawn like a # or like end punctuation have that mark's
// key (M3.10g, B2; C31).
func TestKeyMarks(t *testing.T) {
	for mark, alike := range map[string]string{
		"#": "\u266F",
		".": "\uA4F8\uA4FA\uA4FB",
		"!": "\u01C3\u2D51",
		",": "\uA4F9",
		":": "\uA4FD\u02D0\u02F8\u2236\uA789",
		"?": "\u0294\u097D\u0241\u0242",
	} {
		for _, r := range alike {
			for _, form := range []string{"%s", "General %s", "General %sOps"} {
				in, want := fmt.Sprintf(form, string(r)), fmt.Sprintf(form, mark)
				if got := Key(in); got != Key(want) || Key(got) != got {
					t.Errorf("%U: Key(%q) = %q, want %q", r, in, got, Key(want))
				}
			}
		}
	}
	// A combining dot needs no entry: the stand-in form drops it.
	if got := Key("General\U0001D16D"); got != Key("General") {
		t.Errorf("a combining dot: %q", got)
	}
	// Not the Arabic zeros: 10 without its zero would be 1.
	for _, zero := range []string{"\u0660", "\u06F0"} {
		if got := Key(zero); got != zero {
			t.Errorf("Key(%q) = %q", zero, got)
		}
	}
}

func TestURL(t *testing.T) {
	cases := []struct {
		in, text, host   string
		open, suspicious bool
	}{
		{"https://example.com/path?q=1#f", "https://example.com/path?q=1#f", "example.com", true, false},
		{"http://example.com", "http://example.com", "example.com", true, false},
		{"https://EXAMPLE.com/A", "https://example.com/A", "example.com", true, false},
		{"https://chat.example@evil.example/", "https://chat.example@evil.example/", "evil.example", false, true},
		{"https://u:p@evil.example/", "https://u:p@evil.example/", "evil.example", false, true},
		{"https://\u0430pple.com/", "https://xn--pple-43d.com/", "xn--pple-43d.com", true, false},
		{"https://bücher.de/", "https://xn--bcher-kva.de/", "xn--bcher-kva.de", true, false},
		{"http://[::1]:8080/x", "http://[::1]:8080/x", "[::1]:8080", true, false},
		{"https://127.0.0.1:443/", "https://127.0.0.1:443/", "127.0.0.1:443", true, false},
		{"https://example.com:/", "https://example.com/", "example.com", true, false},
		{"https://example.com/?q=\u202E", "https://example.com/?q=%E2%80%AE", "example.com", true, false},
		{"https://example.com/?q=a b", "https://example.com/?q=a%20b", "example.com", true, false},
		{"https://example.com/a b/é", "https://example.com/a%20b/%C3%A9", "example.com", true, false},
		{"https://example.com/#\u202E", "https://example.com/#%E2%80%AE", "example.com", true, false},
		{"https://dev_box.internal/", "https://dev_box.internal/", "dev_box.internal", true, false},
		{"javascript:alert(1)", "javascript:alert(1)", "", false, false},
		{"file:///etc/passwd", "file:///etc/passwd", "", false, false},
		{"apron:?room=x", "apron:?room=x", "", false, false},
		{"https:opaque", "https:opaque", "", false, false},
		{"https://", "https://", "", false, false},
		{"/relative", "/relative", "", false, false},
		{"https://exa\u202Emple.com/", "https://example.com/", "", false, false},
		{"https://example.com/\x1b[31m", "https://example.com/", "", false, false},
		{"https://a b.com", "https://a b.com", "", false, false},
		{"https://[fe80::1%25eth0]/", "https://[fe80::1%25eth0]/", "", false, false},
	}
	for _, c := range cases {
		l := URL(c.in)
		if l.Text().String() != c.text || l.Host().String() != c.host || l.CanOpen() != c.open || l.Suspicious() != c.suspicious {
			t.Errorf("URL(%q) = {%q %q open=%v suspicious=%v}, want {%q %q %v %v}",
				c.in, l.Text(), l.Host(), l.CanOpen(), l.Suspicious(), c.text, c.host, c.open, c.suspicious)
		}
	}
}

// A hostile-width corpus: Fit gives exactly the asked number of cells by the
// client's own table, whatever the clusters.
var widthCorpus = []string{
	"", "abc", "字字字", "👩\u200D👩\u200D👧\u200D👦", "🇺🇸🇺", "e\u0301",
	"a\u0301\u0302\u0303\u0304\u0305\u0306", "\u1100\u1161\u11A8", "☺\uFE0F", "☺\uFE0E",
	"Ａ", "\u0B95\u0BCD\u0BB7", "x\u200By", "\u0301", "👍🏽", "#\uFE0F\u20E3",
	"\U000E0067", "\uFDFA", "\u2E3B", "a\tb\nc", "\u3164\u3164", "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F",
}

func TestFit(t *testing.T) {
	for _, s := range widthCorpus {
		for _, safe := range []Safe{Line(s), Ident(s)} {
			for n := 0; n <= 12; n++ {
				f := Fit(safe, n)
				if f.Width() != n {
					t.Errorf("Fit(%q, %d) = %q, width %d", safe, n, f, f.Width())
				}
			}
		}
	}
	if got := Fit(Line("abcdef"), 4).String(); got != "abc…" {
		t.Errorf("Fit cut = %q", got)
	}
	if got := Fit(Line("字字"), 2).String(); got != "… " {
		t.Errorf("Fit wide = %q", got)
	}
	if got := Fit(Line("ab"), 4).String(); got != "ab  " {
		t.Errorf("Fit pad = %q", got)
	}
}

func TestIdempotent(t *testing.T) {
	var corpus []string
	for _, c := range escapeCases {
		corpus = append(corpus, c.in)
	}
	corpus = append(corpus, widthCorpus...)
	corpus = append(corpus, strings.Repeat("字", 400), strings.Repeat("a\u0301", 600))
	for _, s := range corpus {
		for name, f := range map[string]func(string) Safe{"Line": Line, "Ident": Ident, "Block": Block} {
			once := f(s).String()
			if twice := f(once).String(); twice != once {
				t.Errorf("%s not idempotent on %q: %q then %q", name, s, once, twice)
			}
		}
		if Key(Ident(s).String()) != Key(s) {
			t.Errorf("Key(Ident(%q)) != Key(%q)", s, s)
		}
	}
}

func TestZeroSafe(t *testing.T) {
	var s Safe
	if s.String() != "" || s.Width() != 0 {
		t.Error("zero Safe is not empty")
	}
}

// N30: "the same name" (spec 3.3.1, 5.3) is equality as drawn. Two strings
// that Ident draws the same share a collision key.
func TestN30_SameDisplayedNameSharesKey(t *testing.T) {
	groups := [][]string{
		{"Alice", "Alice\x1b[0m", "\u009b31mAlice", "\x1b]0;x\x07Alice"},
		{"e\u0301\u0302\u0303\u0304", "e\u0301\u0302\u0303\u0304\u0305"},
		{strings.Repeat("a", 70), strings.Repeat("a", 80)},
	}
	for _, g := range groups {
		for _, s := range g[1:] {
			if Ident(s) != Ident(g[0]) {
				t.Fatalf("test data: Ident(%q) != Ident(%q)", s, g[0])
			}
			if Key(s) != Key(g[0]) {
				t.Errorf("Key(%q) = %q, Key(%q) = %q", s, Key(s), g[0], Key(g[0]))
			}
		}
	}
}

// N30: without Unicode mode 2027 the view draws stand-ins (design §9.1),
// so strings that draw the same there share a key too: flags fold to their
// letters, a cluster of several code points to its first (spec review).
func TestN30_StandInFormSharesKey(t *testing.T) {
	for _, pair := range [][2]string{
		{"🇦🇩🇲🇮🇳", "ADMIN"},
		{"bob🇺🇸", "bobUS"},
		{"👍🏽", "👍"},
		{"क्ष", "क"},
		{"❤️ x", "❤ x"},
	} {
		if Key(pair[0]) != Key(pair[1]) {
			t.Errorf("Key(%q) = %q, Key(%q) = %q", pair[0], Key(pair[0]), pair[1], Key(pair[1]))
		}
	}
}

// S-M4: a Link exposes the URL only through Text (and Host, a part of it):
// no exported field, no other method returning a string form.
func TestLinkExposesOnlyText(t *testing.T) {
	typ := reflect.TypeFor[Link]()
	for i := range typ.NumField() {
		if typ.Field(i).IsExported() {
			t.Errorf("Link has exported field %s", typ.Field(i).Name)
		}
	}
	var methods []string
	for i := range typ.NumMethod() {
		methods = append(methods, typ.Method(i).Name)
	}
	if got := strings.Join(methods, ","); got != "CanOpen,Host,Suspicious,Text" {
		t.Errorf("Link methods = %s", got)
	}
	st := reflect.TypeFor[Safe]()
	if st.NumField() != 1 || st.Field(0).IsExported() {
		t.Error("Safe has an exported field")
	}
	l := URL("https://h.example/p")
	if !strings.Contains(l.Text().String(), l.Host().String()) {
		t.Error("Host is not part of Text")
	}
}

// Tail keeps the end of the text that fits, cut by grapheme cluster, with
// no width cap of its own: the input line shows where the cursor is.
func TestTail(t *testing.T) {
	long := strings.Repeat("a", 600) + "xyz"
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467" // one cluster, 2 cells
	for _, tc := range []struct {
		in    string
		cells int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello", 3, "llo"},
		{"hello", 0, ""},
		{long, 5, "aaxyz"},
		{"a\x1b[2Jb\u202ec", 2, "bc"},
		{"x" + family + "y", 3, family + "y"},
		{"x" + family + "y", 2, "y"}, // never half a cluster
		{"中文", 3, "文"},
	} {
		got := Tail(tc.in, tc.cells)
		if got.String() != tc.want {
			t.Errorf("Tail(%q, %d) = %q, want %q", tc.in, tc.cells, got, tc.want)
		}
		if got.Width() > max(tc.cells, 0) {
			t.Errorf("Tail(%q, %d) is %d cells", tc.in, tc.cells, got.Width())
		}
	}
}

// IdentTail is Tail for identifiers: cleaned as Ident is, without Ident's
// 64-cell cap, so a long host keeps its end (N78).
func TestIdentTail(t *testing.T) {
	long := "chat.example.com-" + strings.Repeat("a", 60) + ".attacker.net"
	for _, tc := range []struct {
		in    string
		cells int
		want  string
	}{
		{long, 12, "attacker.net"},
		{long, 1000, long},
		{"a\u200bb\u202ec", 10, "abc"}, // default-ignorable and bidi go, as in Ident
	} {
		if got := IdentTail(tc.in, tc.cells).String(); got != tc.want {
			t.Errorf("IdentTail(%q, %d) = %q, want %q", tc.in, tc.cells, got, tc.want)
		}
	}
}

// A prepended concatenation mark (U+0600) before a letter made one cluster
// that the width table counts 0 cells, though the terminal draws the
// letter: Line and Block now drop the marks, as Ident does (code review).
func TestPrependMarkDoesNotHideWidth(t *testing.T) {
	in := strings.Repeat("\u0600x", 30)
	for _, got := range []Safe{Line(in), Block(in), Fit(Line(in), 20)} {
		if strings.ContainsRune(got.String(), '\u0600') {
			t.Errorf("%q keeps U+0600", got)
		}
		if n := strings.Count(got.String(), "x"); got.Width() < n {
			t.Errorf("%q: %d cells for %d letters", got, got.Width(), n)
		}
	}
}

// Every code point that joins a space before it into one cluster, by the
// width table, attaches: it gets a U+25CC base at a line's start, so it
// cannot join what the layout draws before it (spec review: U+0E33 Thai
// sara am, U+0EB3, U+FF9E, U+FF9F were missed). And none outside
// attaches joins the space after it but the ones trimEnd drops.
func TestAttachesCoversTheTable(t *testing.T) {
	for r := rune(0x20); r <= 0x10ffff; r++ {
		if (r >= 0xd800 && r <= 0xdfff) || isControl(r) {
			continue
		}
		n := 0
		Clusters(" "+string(r), func(string, int) bool { n++; return true })
		if n == 1 && !attaches(r) {
			t.Errorf("%U joins the space before it but does not attach", r)
		}
	}
	for _, in := range []string{"ำa", "ﾞ", "ຳ"} {
		l := Line(in).String()
		if StringWidth(" "+l) != StringWidth(l)+1 {
			t.Errorf("Line(%q) = %q joins what comes before it", in, l)
		}
	}
}

// With RUNEWIDTH_EASTASIAN set, … is 2 cells: a cut must leave room for
// it, or Fit panicked and Line and Ident broke their caps (re-check of the
// review fixes). The variable is read at start-up, so this runs in a child.
func TestCutsWithEastAsianWidth(t *testing.T) {
	if os.Getenv("APRON_TEST_EASTASIAN_CHILD") == "1" {
		long := strings.Repeat("a", 1000)
		for cells := 0; cells <= 6; cells++ {
			if got := Fit(Line(long), cells); got.Width() != cells {
				t.Errorf("Fit(%d) = %q, %d cells", cells, got, got.Width())
			}
			if got := Tail(long, cells); got.Width() > cells {
				t.Errorf("Tail(%d) = %q, %d cells", cells, got, got.Width())
			}
		}
		if w := Line(long).Width(); w > MaxLineWidth {
			t.Errorf("Line: %d cells", w)
		}
		if w := Ident(long).Width(); w > MaxIdentWidth {
			t.Errorf("Ident: %d cells", w)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCutsWithEastAsianWidth$", "-test.v")
	cmd.Env = append(os.Environ(), "APRON_TEST_EASTASIAN_CHILD=1", "RUNEWIDTH_EASTASIAN=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("with RUNEWIDTH_EASTASIAN=1: %v\n%s", err, out)
	}
}

func TestHasControl(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"Ada Lovelace", false},
		{"a\x00b", true},
		{"tab\t", true},
		{"new\nline", true},
		{"esc\x1b[31m", true},
		{"del\x7f", true},
		{"c1\u0085", true},
		{"c1 end\u009f", true},
		{"no-break\u00a0space", false},
		{"bidi\u202e", false}, // a bidi control is removed on send, not refused
		{"line\u2028sep", false},
		{"bad\xffutf8", false}, // invalid UTF-8 decodes to U+FFFD
	}
	for _, c := range cases {
		if got := HasControl(c.in); got != c.want {
			t.Errorf("HasControl(%q) = %v, want %v", c.in, got, c.want)
		}
	}
	// Every code point: the same test the commands wrote inline before.
	for r := rune(0); r <= 0x10ffff; r++ {
		want := r < 0x20 || (r >= 0x7f && r <= 0x9f)
		if got := HasControl("a" + string(r) + "b"); got != want {
			t.Fatalf("HasControl(%U) = %v, want %v", r, got, want)
		}
	}
}
