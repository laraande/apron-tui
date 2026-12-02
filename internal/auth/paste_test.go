package auth

import (
	"errors"
	"strings"
	"testing"
)

const testRedirect = "http://127.0.0.1:41234/callback"

// feedAll feeds the reads in order, with no quiet time between them, then
// waits: Timeout runs if something is held. It returns the text, the
// status, and all echoed bytes.
func feedAll(p *PasteReader, reads ...string) (string, PasteStatus, string) {
	var echo strings.Builder
	st := Reading
	for _, r := range reads {
		var e []byte
		e, st = p.Feed([]byte(r))
		echo.Write(e)
	}
	if p.Pending() {
		st = p.Timeout()
	}
	return p.Text(), st, echo.String()
}

// feedBytes feeds s one byte per read, then waits as feedAll does.
func feedBytes(p *PasteReader, s string) (string, PasteStatus) {
	reads := make([]string, len(s))
	for i := range len(s) {
		reads[i] = s[i : i+1]
	}
	text, st, _ := feedAll(p, reads...)
	return text, st
}

const full = "http://127.0.0.1:41234/callback?code=Hk41x9&state=q8Rz&iss=https%3A%2F%2Fchat.example"

func TestPasteReader(t *testing.T) {
	tests := []struct {
		name  string
		reads []string
		text  string
		st    PasteStatus
	}{
		{"one read with \\r", []string{full + "\r"}, full, Complete},
		{"one read with \\n", []string{full + "\n"}, full, Complete},
		{"one read with \\r\\n", []string{full + "\r\n"}, full, Complete},
		{"Return pressed after", []string{full, "\r"}, full, Complete},
		// UX-2: line breaks and spaces that a multiplexer or a phone put in.
		{"wrapped by a multiplexer", []string{"http://127.0.0.1:41234/call\r\nback?code=Hk4\n1x9&sta\rte=q8Rz&iss=https%3A%2F%2Fchat.example\r"}, full, Complete},
		{"wrapped inside state", []string{"http://127.0.0.1:41234/callback?code=Hk41x9&state=q8\r\nRz&iss=https%3A%2F%2Fchat.example\n"}, full, Complete},
		{"spaces and tabs", []string{" http://127.0.0.1:41234/callback?code=Hk41x9 &state=q8Rz\t&iss=https%3A%2F%2Fchat.example \r"}, full, Complete},
		{"no-break space and zero-width space", []string{"http://127.0.0.1:41234/callback?code=Hk41x9\u00a0&state=q8Rz\u200b&iss=https%3A%2F%2Fchat.example\r"}, full, Complete},
		// Bracketed paste: the end marker completes, line breaks inside are
		// whitespace.
		{"bracketed", []string{"\x1b[200~" + full + "\x1b[201~"}, full, Complete},
		{"bracketed with breaks", []string{"\x1b[200~http://127.0.0.1:41234/callback?code=Hk41x9&state=q8\rRz\n&iss=https%3A%2F%2Fchat.example\r\n\x1b[201~"}, full, Complete},
		{"bracketed, end marker split", []string{"\x1b[200~" + full + "\x1b", "[20", "1~"}, full, Complete},
		// Ctrl+C cancels inside a paste too: one whose end marker was lost
		// must not trap the user.
		{"bracketed, ^C inside", []string{"\x1b[200~" + full + "\x03\x1b[201~"}, full, Cancelled},
		{"bracketed, end marker lost, ^C", []string{"\x1b[200~http://x", "\x03"}, "http://x", Cancelled},
		{"bracketed, end marker lost, ^D", []string{"\x1b[200~http://x", "\x04"}, "http://x", Cancelled},
		{"bracketed, then Return", []string{"\x1b[200~" + full + "\x1b[201~", "\r"}, full, Complete},
		// A line break that ends a read, with quiet after it, is Enter: a
		// paste without state, or an empty line, completes too.
		{"Enter alone", []string{"\r"}, "", Complete},
		{"iPhone host only", []string{"127.0.0.1", "\r"}, "127.0.0.1", Complete},
		{"iPhone host and Enter in one read", []string{"127.0.0.1\r\n"}, "127.0.0.1", Complete},
		// A line break inside a read, or one that more bytes follow, wraps.
		{"break inside a read", []string{"127.0.0.1\r\nmore"}, "127.0.0.1more", Reading},
		// A key that is not text does not undo an Enter.
		{"Enter, then an arrow key", []string{"abc\r", "\x1b[A"}, "abc", Complete},
		{"Enter, then a focus event", []string{"abc\r", "\x1b[O"}, "abc", Complete},
		// A sequence that stalls after ESC [ is dropped; the next key is text.
		{"stalled CSI", []string{"ab\x1b["}, "ab", Reading},
		{"break at the end of a read, then more", []string{"http://127.0.0.1:41234/call\r", "\n", "back?code=Hk41x9&state=q8Rz&iss=https%3A%2F%2Fchat.example\r"}, full, Complete},
		{"break inside state at the end of a read", []string{"http://127.0.0.1:41234/callback?code=Hk41x9&state=q8\n", "Rz&iss=https%3A%2F%2Fchat.example\n"}, full, Complete},
		// V-UX-1: cancel keys.
		{"Ctrl+C", []string{"http://12\x03"}, "http://12", Cancelled},
		{"Ctrl+D", []string{"\x04"}, "", Cancelled},
		{"Esc then key", []string{"abc\x1bx"}, "abc", Reading},
		{"Esc Esc", []string{"\x1b\x1b"}, "", Cancelled},
		{"Esc then Ctrl", []string{"\x1b\x01"}, "", Cancelled},
		// Other keys are ignored.
		{"arrow keys", []string{"ab\x1b[A\x1b[1;5C\x1bOPcd"}, "abcd", Reading},
		{"focus events", []string{"\x1b[I\x1b[O"}, "", Reading},
		{"backspace", []string{"abx\x7fc\x08d"}, "abd", Reading},
		{"backspace on empty", []string{"\x7f\x7fa"}, "a", Reading},
	}
	for _, tt := range tests {
		var p PasteReader
		text, st, _ := feedAll(&p, tt.reads...)
		if text != tt.text || st != tt.st {
			t.Errorf("%s: %q, %v; want %q, %v", tt.name, text, st, tt.text, tt.st)
		}
	}
}

// The same pastes, one byte per read, as a slow link delivers them: a line
// break that more bytes follow wraps.
func TestPasteReaderByteAtATime(t *testing.T) {
	for _, in := range []string{
		full + "\r",
		full + "\n",
		"\x1b[200~http://127.0.0.1:41234/call\r\nback?code=Hk41x9&state=q8Rz&iss=https%3A%2F%2Fchat.example\r\n\x1b[201~",
		"http://127.0.0.1:41234/call\r\nback?code=Hk41x9 &state=q8Rz&iss=https%3A%2F%2Fchat.example\r",
		"http://127.0.0.1:41234/callback?code=Hk41x9&state=q8\nRz&iss=https%3A%2F%2Fchat.example\n",
	} {
		var p PasteReader
		text, st := feedBytes(&p, in)
		if text != full || st != Complete {
			t.Errorf("%q: %q, %v", in, text, st)
		}
	}
}

func TestPasteReaderEcho(t *testing.T) {
	var p PasteReader
	_, _, echo := feedAll(&p, "\x1b[200~ab\x1b]0;title\x07\r\nc\x1b[201~")
	// The OSC is not a CSI: its bytes after "ESC ]" are text, and only
	// printable ASCII of it is kept and echoed.
	for _, c := range []byte(echo) {
		if c < 0x21 || c > 0x7e {
			t.Fatalf("echo holds %q", echo)
		}
	}
	var q PasteReader
	_, _, echo = feedAll(&q, "ab\x7f")
	if echo != "ab\b \b" {
		t.Errorf("backspace echo %q", echo)
	}
}

func TestPasteReaderEsc(t *testing.T) {
	var p PasteReader
	if _, st := p.Feed([]byte("abc\x1b")); st != Reading || !p.Pending() {
		t.Fatalf("ESC at the end of a read: %v, pending %v", st, p.Pending())
	}
	if st := p.Timeout(); st != Cancelled {
		t.Errorf("Timeout: %v", st)
	}
	if _, st := p.Feed([]byte("x")); st != Cancelled {
		t.Errorf("after cancel, Feed: %v", st)
	}

	// The ESC began a paste marker that the next read completes.
	var q PasteReader
	q.Feed([]byte("\x1b"))
	if _, st := q.Feed([]byte("[200~" + full + "\x1b[201~")); st != Complete || q.Text() != full {
		t.Errorf("split start marker: %q, %v", q.Text(), st)
	}
	// Inside a paste, a held ESC is not the Esc key.
	var r PasteReader
	r.Feed([]byte("\x1b[200~abc\x1b"))
	if st := r.Timeout(); st != Reading || r.Pending() {
		t.Errorf("Timeout in a paste: %v", st)
	}
	// Nothing held: nothing happens.
	var s PasteReader
	s.Feed([]byte("abc"))
	if st := s.Timeout(); st != Reading || s.Pending() {
		t.Errorf("Timeout with nothing held: %v", st)
	}
}

func TestPasteReaderHeldBreak(t *testing.T) {
	var p PasteReader
	p.Feed([]byte("abc\r"))
	if !p.Pending() {
		t.Fatal("a line break that ends a read is not held")
	}
	// The \n of the \r\n, in a read of its own, keeps it held.
	p.Feed([]byte("\n"))
	if !p.Pending() {
		t.Fatal("the \\n of a \\r\\n dropped the held line break")
	}
	p.Feed([]byte("def"))
	if p.Pending() || p.Text() != "abcdef" {
		t.Fatalf("more bytes: %q, pending %v", p.Text(), p.Pending())
	}
	p.Feed([]byte("\r\n\r\n"))
	if st := p.Timeout(); st != Complete || p.Text() != "abcdef" {
		t.Errorf("Timeout: %q, %v", p.Text(), st)
	}
	if st := p.Timeout(); st != Complete {
		t.Errorf("Timeout after Complete: %v", st)
	}
}

func TestPasteReaderReset(t *testing.T) {
	var p PasteReader
	if _, st, _ := feedAll(&p, full+"\r"); st != Complete {
		t.Fatal(st)
	}
	p.Reset()
	// The \n of the \r\n arrives in the next read: not an Enter.
	if p.Feed([]byte("\n")); p.Pending() {
		t.Error("the \\n of a \\r\\n is held as an Enter")
	}
	if text, st, _ := feedAll(&p, "\r"); st != Complete || text != "" {
		t.Errorf("Enter after Reset: %q, %v", text, st)
	}
}

func TestPasteReaderLimit(t *testing.T) {
	var p PasteReader
	long := strings.Repeat("a", MaxPaste+10)
	p.Feed([]byte(long))
	if _, err := ParseRedirect(p.Text(), testRedirect); !errors.Is(err, ErrTooLong) {
		t.Errorf("too long: %v", err)
	}
	// Backspace does not shorten a paste that overflowed.
	p.Feed([]byte("\x7f"))
	if len(p.Text()) <= MaxPaste {
		t.Error("overflow forgotten")
	}
	var q PasteReader
	q.Feed([]byte(strings.Repeat("a", MaxPaste)))
	if len(q.Text()) != MaxPaste {
		t.Errorf("exactly the limit: %d", len(q.Text()))
	}
}

func TestParseRedirect(t *testing.T) {
	const q = "code=Hk41x9&state=q8Rz&iss=https%3A%2F%2Fchat.example"
	accepted := []string{
		"http://127.0.0.1:41234/callback?" + q,
		"https://127.0.0.1:41234/callback?" + q, // V-UX-2: upgraded scheme
		"HTTP://127.0.0.1:41234/callback?" + q,
		"127.0.0.1:41234/callback?" + q, // no scheme
		"127.0.0.1/callback?" + q,       // no port
		"127.0.0.1:41234?" + q,          // no path
		"127.0.0.1?" + q,
		"/callback?" + q,
		"?" + q, // only the query
		q,
		"http://127.0.0.1:41234/callback?" + q + "#frag", // a fragment is ignored
		q + "#",

		// A parameter that url.ParseQuery refuses does not refuse the rest.
		"?code=Hk41x9&state=q8Rz&iss=https%3A%2F%2Fchat.example&error_description=a;b%zz",
	}
	for _, in := range accepted {
		v, err := ParseRedirect(in, testRedirect)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if v.Get("code") != "Hk41x9" || v.Get("state") != "q8Rz" || v.Get("iss") != "https://chat.example" {
			t.Errorf("%q: %v", in, v)
		}
	}
	refused := []struct {
		in  string
		err string
	}{
		{"http://127.0.0.1:41235/callback?" + q, "wrong port (expected 41234)"},
		{"127.0.0.1:1/callback?" + q, "wrong port (expected 41234)"},
		{"http://localhost:41234/callback?" + q, "wrong host (expected 127.0.0.1)"},
		{"http://127.0.0.1.nip.io:41234/callback?" + q, "wrong host (expected 127.0.0.1)"},
		{"http://127.0.0.1:41234/other?" + q, "wrong path (expected /callback)"},
		{"http://127.0.0.1:41234/?" + q, "wrong path (expected /callback)"},
		{"/callback/x?" + q, "wrong path (expected /callback)"},
		{"https://chat.example/passkey?action=login&response_type=code&client_id=x&state=q8Rz&code_challenge=abc", ErrSignInLink.Error()},
		{"chat.example/passkey?code_challenge=abc&state=q8Rz", ErrSignInLink.Error()},
		{"127.0.0.1", ErrNoState.Error()},
		{"http://127.0.0.1:41234/callback", ErrNoState.Error()},
		{"http://127.0.0.1:41234/callback?code=Hk41x9", ErrNoState.Error()},
		{"", ErrNoState.Error()},
		{"javascript:alert(1)//?" + q, "wrong host (expected 127.0.0.1)"},
		{"file://127.0.0.1/callback?" + q, ErrNotAddress.Error()},
		{"http://a@127.0.0.1:41234/callback?" + q, ErrNotAddress.Error()},
	}
	for _, tt := range refused {
		_, err := ParseRedirect(tt.in, testRedirect)
		if err == nil || err.Error() != tt.err {
			t.Errorf("%q: %v, want %q", tt.in, err, tt.err)
		}
	}
	var wp *WrongPartError
	if _, err := ParseRedirect("127.0.0.1:9/callback?"+q, testRedirect); !errors.As(err, &wp) || wp.Part != "port" {
		t.Errorf("WrongPartError: %v", err)
	}
	if _, err := ParseRedirect(q, "%"); err == nil {
		t.Error("a broken redirect_uri was taken")
	}
}

// N51: the spec's own examples put iss in the redirect unescaped. A URL in
// the query is not the scheme of the paste.
func TestN51_UnescapedIssInPaste(t *testing.T) {
	for _, in := range []string{
		"code=Hk41x9&state=q8Rz&iss=https://chat.example",
		"?code=Hk41x9&state=q8Rz&iss=https://chat.example",
		"/callback?code=Hk41x9&state=q8Rz&iss=https://chat.example",
		"127.0.0.1:41234/callback?code=Hk41x9&state=q8Rz&iss=https://chat.example",
		"http://127.0.0.1:41234/callback?code=Hk41x9&state=q8Rz&iss=https://chat.example",
	} {
		q, err := ParseRedirect(in, testRedirect)
		if err != nil || q.Get("iss") != "https://chat.example" {
			t.Errorf("%q: %v, %v", in, q, err)
		}
	}
}

func TestPasteReaderStalledCSI(t *testing.T) {
	var p PasteReader
	p.Feed([]byte("ab\x1b["))
	if !p.Pending() {
		t.Fatal("a stalled sequence is not pending")
	}
	if st := p.Timeout(); st != Reading {
		t.Fatalf("Timeout: %v", st)
	}
	p.Feed([]byte("c"))
	if p.Text() != "abc" {
		t.Errorf("the key after a stalled sequence was swallowed: %q", p.Text())
	}
}

// IPv6 loopback redirect: the brackets are optional in what is compared.
func TestParseRedirectIPv6(t *testing.T) {
	const ru = "http://[::1]:41234/callback"
	for _, in := range []string{"http://[::1]:41234/callback?state=s", "[::1]:41234/callback?state=s", "[::1]?state=s"} {
		if _, err := ParseRedirect(in, ru); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	if _, err := ParseRedirect("[::2]:41234/callback?state=s", ru); err == nil {
		t.Error("another host was taken")
	}
}

// The whole path: what a paste reader reads is parsed and checked.
func TestPasteToCheck(t *testing.T) {
	a, err := NewAttempt(External{URL: "https://chat.example/passkey"}, "wss://chat.example/ws", testRedirect)
	if err != nil {
		t.Fatal(err)
	}
	pasted := "\x1b[200~http://127.0.0.1:41234/callb\r\nack?code=C1&state=" + a.state[:20] + "\n" + a.state[20:] + "&iss=https%3A%2F%2Fchat.example\x1b[201~"
	var p PasteReader
	if _, st, _ := feedAll(&p, pasted); st != Complete {
		t.Fatal(st)
	}
	q, err := ParseRedirect(p.Text(), a.RedirectURI())
	if err != nil {
		t.Fatal(err)
	}
	if code, err := a.Check(q); code != "C1" || err != nil {
		t.Errorf("Check = %q, %v", code, err)
	}
}

// End takes what was read as the paste when stdin ends: a held line break,
// text without one, an unfinished bracketed paste, or nothing.
func TestPasteReaderEnd(t *testing.T) {
	for in, want := range map[string]string{
		"?code=C&state=S\n":   "?code=C&state=S",
		"?code=C&state=S":     "?code=C&state=S",
		"\x1b[200~?code=C&st": "?code=C&st",
		"":                    "",
	} {
		var p PasteReader
		p.Feed([]byte(in))
		if st := p.End(); st != Complete || p.Text() != want {
			t.Errorf("End after %q: %v, %q", in, st, p.Text())
		}
	}
	for _, in := range []string{"abc\x03", "?code=C\x1b"} {
		var p PasteReader
		p.Feed([]byte(in))
		if st := p.End(); st != Cancelled {
			t.Errorf("End after %q: %v", in, st)
		}
	}
}
