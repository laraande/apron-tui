package sanitize

import (
	"net/netip"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// Link is a URL as the client shows it (design §9.3, decision 7). What is
// drawn is exactly what is opened or copied: Text is the only form of the URL
// that the API exposes (S-M4). Two exceptions: in the `o` view, an address
// that is no web address may be percent-encoded further (internal/ui,
// addressOf); and where a message draws an Apron link that the client follows
// itself, a short label takes the place of Text (docs/DESIGN.md §9.3, "Short
// labels").
type Link struct {
	text        Safe
	host        Safe
	openable    bool
	suspicious  bool
	hostChanged bool
	in          HostsIn // how the hosts of a URL shown as text were read
}

// Text is what is drawn, listed by `o`, opened, and copied, with two
// exceptions: in the `o` view, an address that is no web address may be
// percent-encoded further (internal/ui, addressOf), and a message draws an
// Apron link's short label in its place (docs/DESIGN.md §9.3, "Short labels").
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

// HostChanged reports that l is a URL shown as text of which Hosts changed a
// host: Text is not the address as it was written, so no address is to be
// read from it (an Apron link's).
func HostChanged(l Link) bool { return l.hostChanged }

// Supersedes reports whether l takes the place of old, a link with the same
// Text, where links are listed once (design §9.3): the one that opens is
// kept, else the one written as that text (HostChanged).
func Supersedes(l, old Link) bool {
	if l.openable != old.openable {
		return l.openable
	}
	return old.hostChanged && !l.hostChanged
}

// LinkHosts is the parts of text that Text shows in ASCII, for l, a URL shown
// as text, and text, it as Line makes it safe, uncut.
func LinkHosts(l Link, text string) []HostPart { return Hosts(text, l.in) }

// URL makes a URL safe to show, open, and copy (design §9.3):
//
//  1. It is parsed with net/url. Only http and https URLs with a host can be
//     opened; anything else is shown as text (sanitized as by Line, but not
//     cut, each host it names in ASCII as Hosts gives it) and cannot be
//     opened.
//  2. A URL with userinfo is Suspicious and cannot be opened.
//  3. The host is converted with hostProfile.ToASCII, so a non-ASCII host
//     shows as punycode (xn--…). If that fails, or gives a host that holds a
//     character no browser takes in one (splitsHost), the URL is shown as
//     text, its host in ASCII all the same (step 1).
//  4. The URL is re-serialized, and every byte that is not printable ASCII is
//     percent-encoded (net/url leaves the query as it came), so Text is
//     printable ASCII.
func URL(raw string) Link { return makeLink(raw, URLAlone) }

// RunURL is URL for a URL found in running text: when it is shown as text,
// a closing ” or … after its host stays as written (Hosts).
func RunURL(raw string) Link { return makeLink(raw, URLInRun) }

func makeLink(raw string, in HostsIn) Link {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Host == "" {
		return textLink(raw, in)
	}
	host, ok := asciiHost(u.Hostname())
	if !ok {
		return textLink(raw, in)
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

// textLink is raw shown as text: it cannot be opened.
func textLink(raw string, in HostsIn) Link {
	t := clean(raw, modeLine, 0)
	parts := Hosts(t, in)
	if len(parts) == 0 {
		return Link{text: Safe{t}, in: in}
	}
	var b strings.Builder
	last := 0
	for _, p := range parts {
		b.WriteString(t[last:p.From])
		b.WriteString(p.ASCII.String())
		last = p.To
	}
	b.WriteString(t[last:])
	return Link{text: Safe{b.String()}, hostChanged: true, in: in}
}

// endsHost reports a character that ends the host of a URL shown as text.
func endsHost(r rune) bool {
	return r == '/' || r == '?' || r == '#' || r == '\\' || unicode.IsSpace(r)
}

// splitsHost reports a character that no browser takes in a host, most of
// which end or split it (WHATWG URL, forbidden domain code points), or one of
// {}`, with which net/url takes no host either, so that Text would show it
// percent-encoded and not open when read again.
func splitsHost(r rune) bool {
	return endsHost(r) || isControl(r) || strings.ContainsRune("%:<>@[]^|{}`", r)
}

// shownHost is h, a host that is not ASCII, in ASCII: as asciiHost gives it,
// else as punycode without IDNA's checks, else percent-encoded. Punycode is
// by the parts that : separates, so that an ASCII part stays as written. The
// encoder stops at a fixed label length, so the work is linear.
func shownHost(h string) string {
	if a, ok := asciiHost(h); ok {
		return a
	}
	parts := strings.Split(h, ":")
	for i, p := range parts {
		if isASCII(p) {
			continue
		}
		a, err := idna.Punycode.ToASCII(p)
		if err != nil || !isASCII(a) {
			a = printableASCII(p)
		}
		parts[i] = a
	}
	return strings.Join(parts, ":")
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// hostProfile is idna.Lookup without the STD3 rules, which browsers do not
// apply either: a host such as dev_box.internal stays openable.
var hostProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.StrictDomainName(false))

// asciiHost is the host in ASCII form: an IP literal as netip prints it
// (bracketed for IPv6, no zone), a name as hostProfile.ToASCII gives it. A
// name outside ASCII that is mapped to one with a character that splits a host
// (⁇ to ??, ＠ to @, U+02DC to a space) has none: it would show as one host
// and open as another. So has one whose ASCII form IDNA refuses in its turn:
// it checks some rules before it maps (0ℵ, whose ℵ becomes a Hebrew letter).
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
	if !isASCII(h) {
		if again, err := hostProfile.ToASCII(a); err != nil || again != a || strings.ContainsFunc(a, splitsHost) {
			return "", false
		}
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
