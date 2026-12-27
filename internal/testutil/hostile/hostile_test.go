package hostile_test

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// rec is a testing.TB that records Check's failures instead of failing.
type rec struct {
	testing.TB
	errs []string
}

func (r *rec) Helper() {}

func (r *rec) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func check(out string, allowed map[string]bool) []string {
	r := &rec{}
	hostile.Check(r, "case", out, allowed)
	return r.errs
}

var payloads = map[string]string{
	"Bidi": hostile.Bidi, "C0": hostile.C0, "CSI": hostile.CSI, "OSC": hostile.OSC,
	"Escapes": hostile.Escapes, "C1": hostile.C1, "All": hostile.All,
}

// All holds every piece of the hostile string the sign-in tests used
// before this package (#137).
func TestAllCoversSignInHostile(t *testing.T) {
	if utf8.ValidString(hostile.All) {
		t.Error("All lacks the lone 0x9b byte")
	}
	for _, piece := range []string{
		"\x1b[2J", "\x1b]0;pwned\x07", "\x1bP+q", "\x1b\\", hostile.SGR,
		"\u009b6n", "\u009b31m", "\x08", "\x7f", "\u0085", "\u202e", "\u2066",
	} {
		if !strings.Contains(hostile.All, piece) {
			t.Errorf("All lacks %q", piece)
		}
	}
	for name, p := range payloads {
		if name != "All" && !strings.Contains(hostile.All, p) {
			t.Errorf("All lacks %s", name)
		}
	}
}

// Bidi is exactly the runes sanitize strips as bidi controls.
func TestBidiIsSanitizeSet(t *testing.T) {
	want := []rune{0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0x200e, 0x200f, 0x061c}
	if got := []rune(hostile.Bidi); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Bidi = %U, want %U", got, want)
	}
	for _, r := range want {
		if got := sanitize.Line("a" + string(r) + "b").String(); got != "ab" {
			t.Errorf("Line kept %U: %q", r, got)
		}
	}
}

// Each payload sanitizes to nothing in a line and an ident, but C1's lone
// byte, which becomes U+FFFD; a block's output passes Check.
func TestPayloadsSanitizeToNothing(t *testing.T) {
	for name, p := range payloads {
		want := ""
		if !utf8.ValidString(p) {
			want = "�"
		}
		if got := sanitize.Line("<" + p + ">").String(); got != "<"+want+">" {
			t.Errorf("%s: Line = %q", name, got)
		}
		if got := sanitize.Ident("<" + p + ">").String(); got != "<"+want+">" {
			t.Errorf("%s: Ident = %q", name, got)
		}
		if errs := check(sanitize.Block(p).String(), nil); len(errs) > 0 {
			t.Errorf("%s: Block: %v", name, errs)
		}
	}
}

// Check fails on each payload as it is, and on each of its runes or
// sequences alone.
func TestCheckFailsOnPayloads(t *testing.T) {
	for name, p := range payloads {
		if len(check("ok "+p+" ok", nil)) == 0 {
			t.Errorf("%s passed", name)
		}
	}
	singles := []string{hostile.SGR, "\x1b", "\x9b", "\t", "\r"}
	for _, p := range []string{hostile.Bidi, hostile.C0} {
		for _, r := range p {
			singles = append(singles, string(r))
		}
	}
	for _, r := range "\u0080\u0085\u009b\u009f" {
		singles = append(singles, string(r))
	}
	for _, s := range singles {
		if len(check("ok"+s+"ok", nil)) == 0 {
			t.Errorf("%q passed", s)
		}
	}
}

func TestCheckSGR(t *testing.T) {
	own := hostile.Styles("\x1b[1mtitle\x1b[m\n\x1b[38;5;8mdim\x1b[m")
	for _, tc := range []struct {
		out  string
		fail bool
	}{
		{"\x1b[1mtitle\x1b[m\nplain\n\x1b[38;5;8mdim\x1b[m", false},
		{"\x1b[1mtitle\x1b[m \x1b[31mred\x1b[m", true}, // not drawn by the view
		{"\x1b[8mconcealed", true},
		{hostile.SGR + "x", true},
		{"no styles at all\n", false},
	} {
		if errs := check(tc.out, own); (len(errs) > 0) != tc.fail {
			t.Errorf("%q: errors %v, want fail %v", tc.out, errs, tc.fail)
		}
	}
	// SGR is the server's even when the output draws it too.
	if len(check(hostile.SGR, hostile.Styles(hostile.SGR))) == 0 {
		t.Error("SGR passed when allowed")
	}
}

// Check passes a terminal link of apron-tui's whose pieces show its target,
// and fails one that shows other text, is left open, or is written another
// way (M3.10l).
func TestCheckTerminalLinks(t *testing.T) {
	link := func(id, url, text string) string {
		return "\x1b]8;id=" + id + ";" + url + "\x07" + text + "\x1b]8;;\x07"
	}
	const u = "https://a.example/x;y"
	own := hostile.Styles("\x1b[34m\x1b[m")
	for name, tc := range map[string]struct {
		out  string
		fail bool
	}{
		"whole":        {link("1", u, u), false},
		"styled":       {link("1", u, "\x1b[34m"+u+"\x1b[m"), false},
		"two pieces":   {link("1", u, u[:9]) + "\n| " + link("1", u, u[9:]), false},
		"other text":   {link("1", u, "https://b.example/"), true},
		"a part":       {link("1", u, u[:9]), true},
		"two ids":      {link("1", u, u[:9]) + link("2", u, u[9:]), true},
		"not closed":   {"\x1b]8;id=1;" + u + "\x07" + u, true},
		"no id":        {"\x1b]8;;" + u + "\x07" + u + "\x1b]8;;\x07", true},
		"other scheme": {link("1", "file:///etc", "file:///etc"), true},
		"a space":      {link("1", "https://a b", "https://a b"), true},
		"over a row":   {link("1", u, u[:9]+"\n"+u[9:]), true},
	} {
		if errs := check(tc.out, own); (len(errs) > 0) != tc.fail {
			t.Errorf("%s: errors %v, want fail %v", name, errs, tc.fail)
		}
	}
}

// Check passes what sanitize makes of any rune, and fails a raw control or
// bidi rune: its sets are sanitize's.
func TestCheckAgreesWithSanitize(t *testing.T) {
	for r := rune(0); r < 0x10000; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		s := "a" + string(r) + "b"
		if errs := check(sanitize.Line(s).String(), nil); len(errs) > 0 {
			t.Fatalf("Line(%U) failed Check: %v", r, errs)
		}
		raw := len(check(s, nil)) > 0
		kept := sanitize.Line(s).String() == s
		if raw && kept {
			t.Errorf("%U fails Check but Line keeps it", r)
		}
	}
}

func TestCheckInvalidUTF8(t *testing.T) {
	if len(check("a\xffb", nil)) == 0 {
		t.Error("invalid UTF-8 passed")
	}
}

func TestJSON(t *testing.T) {
	enc := hostile.JSON(hostile.All)
	for i := 0; i < len(enc); i++ {
		if c := enc[i]; c < 0x20 || c >= 0x7f {
			t.Fatalf("byte %#x at %d: not printable ASCII", c, i)
		}
	}
	var got string
	if err := json.Unmarshal([]byte(`"`+enc+`"`), &got); err != nil {
		t.Fatal(err)
	}
	if want := strings.ToValidUTF8(hostile.All, ""); got != want {
		t.Errorf("round trip:\n got %q\nwant %q", got, want)
	}
	if got := hostile.JSON(`a"b\c` + "\U0001F600"); got != `a\"b\\c`+"\U0001F600" {
		t.Errorf("JSON = %q", got)
	}
}

// FuzzJSON: JSON's output decodes back to its valid UTF-8 input.
func FuzzJSON(f *testing.F) {
	for _, p := range payloads {
		f.Add(p)
	}
	f.Add(`"\` + "\U0001F600é")
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			s = strings.ToValidUTF8(s, "")
		}
		var got string
		if err := json.Unmarshal([]byte(`"`+hostile.JSON(s)+`"`), &got); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if got != s {
			t.Errorf("got %q, want %q", got, s)
		}
	})
}
