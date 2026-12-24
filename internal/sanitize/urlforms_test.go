package sanitize

import "testing"

// TestURLOddForms: each place where a URL shown only as text can name a host
// shows a look-alike one (a Cyrillic а, U+0430) in ASCII, not only the first
// "://" (fix-unopenable-url-host, F1, F6).
func TestURLOddForms(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	for _, c := range []struct{ name, in, want string }{
		{"three slashes", "https:///" + evil + "/", "https:///" + safe + "/"},
		{"one slash", "https:/" + evil + "/", "https:/" + safe + "/"},
		{"no slash", "https:" + evil + "/", "https:" + safe + "/"},
		{"backslashes", `https:\\` + evil + "/", `https:\\` + safe + "/"},
		{"no scheme", "//" + evil + "/", "//" + safe + "/"},
		{"no scheme, backslashes", `\\` + evil + "/", `\\` + safe + "/"},
		{"www.", "www." + evil, "www." + safe},
		{"www. in capitals", "WWW." + evil + "/\u00e9", "WWW." + safe + "/\u00e9"},
		{"invisible before the slashes", "https:\u200b//" + evil + "/", "https:\u200b//" + safe + "/"},
		{"invisible between the slashes", "https:/\u200b/" + evil + "/", "https:/\u200b/" + safe + "/"},
		{"a space after the slashes", "https:// " + evil + "/", "https:// " + safe + "/"},
		{"a later address", "ftp://a.example/,https://" + evil + "/", "ftp://a.example/,https://" + safe + "/"},
		{"two look-alikes", "ftp://" + evil + "/,https://" + evil + "/", "ftp://" + safe + "/,https://" + safe + "/"},
		{"after a ?", "?https://" + evil + "/", "?https://" + safe + "/"},
		{"after a #", "x:#https://" + evil + "/", "x:#https://" + safe + "/"},
		{"in a query", "ftp://a.example/?u=https://" + evil + "/", "ftp://a.example/?u=https://" + safe + "/"},
		{"userinfo", "ftp://" + evil + "@evil.example/", "ftp://" + safe + "@evil.example/"},
		{"userinfo with a password", "https://" + evil + ":x@evil.example/", "https://" + safe + ":x@evil.example/"},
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

// TestURLMappedHostSplits: an http or https URL whose host IDNA maps to one
// that holds a character no browser takes in a host is text only, its host as
// punycode (fix-unopenable-url-host, F7).
func TestURLMappedHostSplits(t *testing.T) {
	for _, c := range []struct{ name, host, want string }{
		{"a space", "a\u02dcb.example", "xn--ab-2qb.example"},
		{"an ideographic space", "a\u3000b.example", ""},
		{"a slash", "a\uff0fb.example", ""},
		{"a slash among letters", "a\u2100b.example", ""},
		{"question marks", "a\u2047b.example", ""},
		{"a number sign", "a\uff03b.example", ""},
		{"an at", "a\uff20b.example", ""},
		{"a backslash", "a\uff3cb.example", ""},
		{"a colon", "a\uff1ab.example", ""},
		{"a bracket", "a\uff3bb.example", ""},
		{"a percent sign", "a\uff05b.example", ""},
		{"a less-than sign", "a\uff1cb.example", ""},
	} {
		in := "https://" + c.host + "/p"
		l := URL(in)
		if l.CanOpen() || l.Suspicious() || l.Host().String() != "" {
			t.Errorf("%s: URL(%q) = %q: open %v, host %q, want text only", c.name, in, l.Text(), l.CanOpen(), l.Host())
		}
		if got := l.Text().String(); c.want != "" && got != "https://"+c.want+"/p" {
			t.Errorf("%s: URL(%q) = %q, want the host %q", c.name, in, got, c.want)
		}
	}
}
