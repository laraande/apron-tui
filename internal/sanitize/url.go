package sanitize

import (
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

// Link is a URL as the client shows it (design §9.3, decision 7). What is
// drawn is exactly what is opened or copied: Text is the only form of the URL
// that the API exposes (S-M4). One exception: in the `o` view, an address
// that is no web address may be percent-encoded further (internal/ui,
// addressOf).
type Link struct {
	text       Safe
	host       Safe
	openable   bool
	suspicious bool
}

// Text is what is drawn, listed by `o`, opened, and copied; in the `o` view,
// an address that is no web address may be percent-encoded further
// (internal/ui, addressOf).
func (l Link) Text() Safe { return l.text }

// Host is the ASCII host (punycode for a non-ASCII one), with its port, for
// the emphasized line of the `o` view. It is empty when the URL did not parse
// as an http or https URL.
func (l Link) Host() Safe { return l.host }

// CanOpen reports whether the URL may be opened: an http or https URL with a
// host and without userinfo.
func (l Link) CanOpen() bool { return l.openable }

// Suspicious reports a URL with userinfo
// (https://chat.example@evil.example/): it is shown as text, marked
// "[suspicious link]", and cannot be opened.
func (l Link) Suspicious() bool { return l.suspicious }

// URL makes a URL safe to show, open, and copy (design §9.3):
//
//  1. It is parsed with net/url. Only http and https URLs with a host can be
//     opened; anything else is shown as text (sanitized as by Line, but not
//     cut) and cannot be opened.
//  2. A URL with userinfo is Suspicious and cannot be opened.
//  3. The host is converted with hostProfile.ToASCII, so a non-ASCII host
//     shows as punycode (xn--…). If that fails, the URL is shown as text.
//  4. The URL is re-serialized, and every byte that is not printable ASCII is
//     percent-encoded (net/url leaves the query as it came), so Text is
//     printable ASCII.
func URL(raw string) Link {
	asText := Link{text: Safe{clean(raw, modeLine, 0)}}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Host == "" {
		return asText
	}
	host, ok := asciiHost(u.Hostname())
	if !ok {
		return asText
	}
	if p := u.Port(); p != "" { // an empty port is dropped, as a browser would
		host += ":" + p
	}
	v := *u
	v.Host = host
	text := Safe{printableASCII(v.String())}
	l := Link{text: text, host: Safe{host}}
	if u.User != nil {
		l.suspicious = true
		return l
	}
	l.openable = true
	return l
}

// hostProfile is idna.Lookup without the STD3 rules, which browsers do not
// apply either: a host such as dev_box.internal stays openable.
var hostProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.StrictDomainName(false))

// asciiHost is the host in ASCII form: an IP literal as netip prints it
// (bracketed for IPv6, no zone), a name as hostProfile.ToASCII gives it.
func asciiHost(h string) (string, bool) {
	if h == "" {
		return "", false
	}
	if strings.Contains(h, ":") {
		a, err := netip.ParseAddr(h)
		if err != nil || a.Zone() != "" || !a.Is6() {
			return "", false
		}
		return "[" + a.String() + "]", true
	}
	a, err := hostProfile.ToASCII(h)
	if err != nil || a == "" {
		return "", false
	}
	return a, true
}

// printableASCII percent-encodes every byte outside U+0021–U+007E.
func printableASCII(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c > 0x20 && c < 0x7f {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0xf])
	}
	return b.String()
}
