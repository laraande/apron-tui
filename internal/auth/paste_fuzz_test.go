package auth

import (
	"bytes"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// FuzzPasteReader: whatever arrives, the text and the echo are printable
// ASCII (except the backspace sequence), and the text is never longer than
// MaxPaste plus its overflow mark.
func FuzzPasteReader(f *testing.F) {
	f.Add([]byte(full + "\r"))
	f.Add([]byte("\x1b[200~http://127.0.0.1:41234/call\r\nback?code=a&state=b\x1b[201~"))
	f.Add([]byte("abc\x1b[A\x1bOP\x1b]0;x\x07\x7f\x03"))
	f.Add([]byte("\x1b\x1b[200~\x1b"))
	f.Add([]byte("\u00a0\u202e\r\n\r"))
	f.Fuzz(func(t *testing.T, in []byte) {
		var p PasteReader
		echo, _ := p.Feed(in)
		p.Timeout()
		text := p.Text()
		if len(text) > MaxPaste+1 {
			t.Fatalf("text of %d bytes", len(text))
		}
		for _, c := range []byte(text) {
			if c < 0x21 || c > 0x7e {
				t.Fatalf("text holds %q", c)
			}
		}
		e := bytes.ReplaceAll(echo, []byte("\b \b"), nil)
		for _, c := range e {
			if c < 0x21 || c > 0x7e {
				t.Fatalf("echo holds %q", c)
			}
		}
		// ParseRedirect takes anything without panicking.
		_, _ = ParseRedirect(text, testRedirect)
	})
}

// FuzzParseRedirect: no panic; anything accepted has a state, matches each
// part of redirect_uri it holds, and is not the sign-in link; a valid
// redirect survives any whitespace that is inserted into it.
func FuzzParseRedirect(f *testing.F) {
	f.Add("http://127.0.0.1:41234/callback?code=Hk41x9&state=q8Rz", 3)
	f.Add("code=a&state=b", 0)
	f.Add("?state=", 1)
	f.Add("https://[::1]:1/x?state=s#f", 5)
	f.Add("127.0.0.1", 2)
	f.Add("code=a&state=b&iss=https://chat.example", 4)
	f.Add("http://127.0.0.1:41234/callback?code_challenge=x&state=s", 9)
	f.Fuzz(func(t *testing.T, in string, cut int) {
		q, err := ParseRedirect(in, testRedirect)
		if err == nil {
			if !q.Has("state") || q.Has("code_challenge") || q.Has("response_type") {
				t.Fatalf("accepted %q: %v", in, q)
			}
			if strings.Contains(in, "://") {
				u, perr := url.Parse(in)
				if perr == nil && u.Host != "" && u.Hostname() != "127.0.0.1" {
					t.Fatalf("accepted another host: %q", in)
				}
				if perr == nil && u.Port() != "" && u.Port() != "41234" {
					t.Fatalf("accepted another port: %q", in)
				}
			}
		}
		var wp *WrongPartError
		if errors.As(err, &wp) && strings.ContainsAny(wp.Expected, "?&=") {
			t.Fatalf("an error holds pasted text: %v", err)
		}
		// Feed the valid redirect, with a line break inserted at cut, through
		// a reader: the text that comes out is the redirect.
		const good = "http://127.0.0.1:41234/callback?code=Hk41x9&state=q8Rz"
		if cut < 0 {
			cut = -cut
		}
		cut %= len(good) + 1
		var p PasteReader
		p.Feed([]byte(good[:cut] + "\r\n" + good[cut:]))
		p.Timeout()
		if p.Text() != good {
			t.Fatalf("wrapped at %d: %q", cut, p.Text())
		}
	})
}
