package ui

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// textShell is a shell with the clock at paneNow in UTC, for the words of
// servertext.go.
func textShell(ascii bool) *Shell {
	servers, _ := twoServers()
	m := NewShell(servers, Options{ASCII: ascii})
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	return m
}

// TestServerText: a server's message is sanitized first, then cut at 200
// characters, the ellipsis among them (ASCII's three dots in ASCII),
// counted in characters, not bytes.
func TestServerText(t *testing.T) {
	a := strings.Repeat
	for _, tc := range []struct {
		name, in, want string
		ascii          bool
	}{
		{"empty", "", "", false},
		{"short", "db down", "db down", false},
		{"exactly 200", a("a", 200), a("a", 200), false},
		{"201 cut", a("a", 201), a("a", 199) + "…", false},
		{"runes not bytes", a("中", 200), a("中", 200), false},
		{"runes cut", a("中", 250), a("中", 199) + "…", false},
		{"sanitized before the cut", a("\x1b[31m", 100) + a("a", 200), a("a", 200), false},
		{"controls and bidi", "no\x1b]52;c;eA==\x07\u202e", "no", false},
		{"ascii ellipsis", a("a", 201), a("a", 197) + asciiShell.ell, true},
		{"ascii exactly 200", a("a", 200), a("a", 200), true},
	} {
		if got := textShell(tc.ascii).serverText(tc.in); got != tc.want {
			t.Errorf("%s: serverText = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestErrText: a status or mute error says a retry_after wait as the
// paging rows do (repo health review 2026-12-10, #6, agreed wording), and
// cuts the server's message as serverText does.
func TestErrText(t *testing.T) {
	retry := func(msg string) *proto.Error { return &proto.Error{Code: proto.CodeRetryAfter, Message: msg} }
	for _, tc := range []struct {
		name  string
		e     *proto.Error
		wait  time.Duration
		want  string
		ascii bool
	}{
		{"no wait", retry("Too Many Requests."), 0, "Too Many Requests", false},
		{"seconds", retry("Too Many Requests"), 5 * time.Second, "Too Many Requests; try again in 5s", false},
		{"part second", retry("slow down"), 300 * time.Millisecond, "slow down; try again in 1s", false},
		{"minutes", retry("Too Many Requests"), 2 * time.Minute, "Too Many Requests; try again in 2m 00s", false},
		{"clock", retry("Too Many Requests"), 15 * time.Minute, "Too Many Requests; try again at 10:05", false},
		{"name", &proto.Error{Code: proto.CodeInvalidParams}, 0, "invalid_params", false},
		{"code", &proto.Error{Code: -1}, 0, "error -1", false},
		{"cut", retry(strings.Repeat("x", 300)), 5 * time.Second, strings.Repeat("x", 199) + "…; try again in 5s", false},
		{"cut, ascii", retry(strings.Repeat("x", 300)), 5 * time.Second, strings.Repeat("x", 197) + "...; try again in 5s", true},
		{"dots before the cut", retry(strings.Repeat("x", 199) + "...."), 0, strings.Repeat("x", 199), false},
	} {
		if got := textShell(tc.ascii).errText(tc.e, tc.wait); got != tc.want {
			t.Errorf("%s: errText = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// FuzzServerText: whatever the server sends, serverText gives no control
// or bidi override, at most 200 characters, and sanitize.Line's text or
// its start and an ellipsis, with and without ASCII glyphs.
func FuzzServerText(f *testing.F) {
	for _, s := range []string{"", "db down", strings.Repeat("a", 201), strings.Repeat("中", 300),
		"Evil\x1b]0;pwned\x07\u202ereason\x1b[2J", "a\x1b[31mb\r\nsecond\x9b31m", "\xff\xfe\u200b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, ascii := range []bool{false, true} {
			fuzzServerText(t, textShell(ascii), s)
		}
	})
}

func fuzzServerText(t *testing.T, m *Shell, s string) {
	t.Helper()
	ell := m.glyphs().ell
	{
		got := m.serverText(s)
		if n := utf8.RuneCountInString(got); n > serverTextMax {
			t.Fatalf("serverText(%q) is %d characters", s, n)
		}
		for _, r := range got {
			if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
				t.Fatalf("serverText(%q) = %q holds %U", s, got, r)
			}
		}
		clean := sanitize.Line(s).String()
		if got != clean && !(strings.HasSuffix(got, ell) && strings.HasPrefix(clean, strings.TrimSuffix(got, ell))) {
			t.Fatalf("serverText(%q) = %q, not %q or its start", s, got, clean)
		}
	}
}
