package sanitize

import (
	"runtime"
	"strings"
	"testing"
)

// TestURLTextHost: a URL that cannot be opened is shown as text, with the
// host that text names in ASCII, so that a look-alike host (here a Cyrillic
// а, U+0430) never shows as written (fix-unopenable-url-host, F1, F2).
func TestURLTextHost(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"escape first", "\x1b[31mhttps://ex\u0430mple.com/", "https://xn--exmple-4nf.com/"},
		{"BEL in the path", "https://ex\u0430mple.com/\x07y", "https://xn--exmple-4nf.com/y"},
		{"escape at the end", "https://ex\u0430mple.com/\x1b[m", "https://xn--exmple-4nf.com/"},
		{"ftp", "ftp://ex\u0430mple.com/a/\u00e9", "ftp://xn--exmple-4nf.com/a/\u00e9"},
		{"a scheme in capitals", "HTTPS://ex\u0430mple.com/\x07", "HTTPS://xn--exmple-4nf.com/"},
		{"userinfo and a port", "ftp://chat.example@ex\u0430mple.com:21/", "ftp://chat.example@xn--exmple-4nf.com:21/"},
		{"a backslash ends the host", "https://ex\u0430mple.com\\\u00e9", "https://xn--exmple-4nf.com\\\u00e9"},
		{"a bidi override in the host", "ftp://ex\u202E\u0430mple.com/", "ftp://xn--exmple-4nf.com/"},
		{"text before the scheme", "x https://ex\u0430mple.com/", "x https://xn--exmple-4nf.com/"},
		// IDNA refuses a label that ends in a hyphen; it still shows as
		// punycode, by its letters alone (F2).
		{"a host IDNA refuses", "https://ex\u0430mple-.com/", "https://xn--exmple--3fg.com/"},
	} {
		l := URL(c.in)
		if got := l.Text().String(); got != c.want {
			t.Errorf("%s: URL(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if l.CanOpen() || l.Suspicious() || l.Host().String() != "" {
			t.Errorf("%s: URL(%q): open %v, suspicious %v, host %q, want text only", c.name, c.in, l.CanOpen(), l.Suspicious(), l.Host())
		}
	}
}

// TestURLTextHostKept: what a URL shown as text keeps as written: an ASCII
// host, its capitals too, an Apron link's server address, a text that names
// no host (fix-unopenable-url-host, F1, F6).
func TestURLTextHostKept(t *testing.T) {
	for in, want := range map[string]string{
		"ftp://Example.COM:21/\u00e9":                                     "ftp://Example.COM:21/\u00e9",
		"\x1b[31mHTTPS://Ex.Example/\u00e9":                               "HTTPS://Ex.Example/\u00e9",
		"ftp://\u00e9@Example.COM/":                                       "ftp://xn--9ca@Example.COM/",
		"apron:?server=wss://ex\u0430mple.com/ws":                         "apron:?server=wss://ex\u0430mple.com/ws",
		"x:#server=wss://ex\u0430mple.com/":                               "x:#server=wss://xn--exmple-4nf.com/",
		"APRON:?server=wss://ex\u0430mple.com/ws":                         "APRON:?server=wss://ex\u0430mple.com/ws",
		"\x1b[31mHTTPS://Link.apron.chat/#server=wss://ex\u0430mple.com/": "HTTPS://Link.apron.chat/#server=wss://ex\u0430mple.com/",
		"\x1b[31mhttps://link.apron.chat#server=wss://ex\u0430mple.com/":  "https://link.apron.chat#server=wss://ex\u0430mple.com/",
		// The name starts the text; nothing else tells it from other words.
		"ex\u0430mple.com/":                          "ex\u0430mple.com/",
		"/\u00e9":                                    "/\u00e9",
		"a//\u00e9":                                  "a//\u00e9",
		"ftp://a.example/x//\u00e9":                  "ftp://a.example/x//\u00e9",
		"file:///\u00e9/x":                           "file:///\u00e9/x",
		"news:/\u00e9":                               "news:/\u00e9",
		"x https:\u00e9":                             "x https:\u00e9",
		"ftp://a.example/www.\u00e9":                 "ftp://a.example/www.\u00e9",
		"mailto:a@ex\u0430mple.com":                  "mailto:a@ex\u0430mple.com",
		"ftp://example.com:\u00e9/":                  "ftp://example.com:xn--9ca/",
		"ftp://:ex\u0430mple.com/":                   "ftp://:xn--exmple-4nf.com/",
		"ftp://ex\u0430mple.com:\uff18\uff10/":       "ftp://xn--exmple-4nf.com:xn--7g7cpa/",
		"https://[::\u00e9]/\x07":                    "https://[::xn--]-9fa/",
		"ftp://\uff25\uff58.\uff23\uff2f\uff2d/path": "ftp://ex.com/path",
	} {
		if got := URL(in).Text().String(); got != want {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestURLTextHostSplits: a host that IDNA maps to one holding a character
// that ends or splits a host, and one it refuses, show as punycode, or
// percent-encoded when that fails too (fix-unopenable-url-host, F2).
func TestURLTextHostSplits(t *testing.T) {
	long := strings.Repeat("\u00e9", 300)
	for name, host := range map[string]string{
		"two question marks": "a\u2047b.example",
		"a slash":            "a\uff0fb.example",
		"a number sign":      "a\uff03b.example",
		"an at":              "a\uff20b.example",
		"right to left":      "\u05d0a.example",
		"too long a label":   long + ".example",
		"a bad xn-- label":   "xn--\u00e9.example",
		"mapped to nothing":  "\u00ad",
	} {
		got, ok := strings.CutPrefix(URL("ftp://"+host+"/p").Text().String(), "ftp://")
		h, path, _ := strings.Cut(got, "/")
		if !ok || path != "p" || h == "" || !isASCII(h) || strings.ContainsAny(h, "?#@\\ ") {
			t.Errorf("%s: %q", name, got)
		}
		if name != "too long a label" && name != "a bad xn-- label" && !strings.HasPrefix(h, "xn--") {
			t.Errorf("%s: %q, want punycode", name, h)
		}
		if (name == "too long a label" || name == "a bad xn-- label") && !strings.Contains(h, "%C3%A9") {
			t.Errorf("%s: %q, want percent-encoded", name, h)
		}
	}
}

// TestURLTextHostWork: a host of 256 KiB, in one label or many, takes memory
// in proportion to its length: four times the host takes about four times the
// memory. It does not bound the time (fix-unopenable-url-host, C10).
func TestURLTextHostWork(t *testing.T) {
	for name, label := range map[string]string{"one label": "\u00e9\u4e00", "many labels": "\u00e9."} {
		bytes := func(n int) uint64 {
			s := "ftp://" + strings.Repeat(label, n/len(label)) + "/"
			least := ^uint64(0)
			for range 3 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				URL(s)
				runtime.ReadMemStats(&after)
				least = min(least, after.TotalAlloc-before.TotalAlloc)
			}
			return least
		}
		if small, big := bytes(64<<10), bytes(256<<10); big > 6*small {
			t.Errorf("%s: %d bytes for 64 KiB, %d for 256 KiB", name, small, big)
		}
	}
}

// TestURLTextHostLongLabel: one label of many distinct characters, the shape
// that would cost the punycode encoder the most, is past the length it
// encodes, so it shows percent-encoded (fix-unopenable-url-host, C10).
func TestURLTextHostLongLabel(t *testing.T) {
	var b strings.Builder
	for r := rune(0x4E00); r < 0x4E00+20000; r++ {
		b.WriteRune(r)
	}
	got := URL("ftp://" + b.String() + "/p").Text().String()
	if want := "ftp://" + printableASCII(b.String()) + "/p"; got != want {
		t.Errorf("%d bytes, starting %q, want each byte percent-encoded", len(got), got[:40])
	}
}
