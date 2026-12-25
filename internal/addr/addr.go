// Package addr holds the server address helpers: normalization (the key of
// a server), the loopback and ws:// tests, the loopback dial addresses, and
// an address as a label without its query (docs/DESIGN.md §7.1, §7.6, §8.13,
// §9.5). It is a leaf: it imports nothing of this module.
package addr

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// Address errors. Their text holds no part of the address: it may be
// shown next to it.
var (
	ErrScheme   = errors.New("an address starts with wss:// (or ws:// for a local server)")
	ErrHost     = errors.New("the address has no valid host name")
	ErrUserinfo = errors.New("the address holds a user name or password")
	ErrFragment = errors.New("the address holds a #fragment")
	ErrInvalid  = errors.New("the address is not a valid URL")
)

// schemePrefix matches an explicit scheme (RFC 3986 §3.1).
var schemePrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

// apronLink starts an Apron link in its short form (A.4).
const apronLink = "apron:?"

// HasScheme reports whether raw (trimmed) starts with a scheme and ://,
// as Normalize decides it: without one, Normalize adds wss://.
func HasScheme(raw string) bool {
	return schemePrefix.MatchString(strings.TrimSpace(raw))
}

// Normalize returns the normalized form of a server address (§1): RFC 3986
// §6.2.2 (lower-case scheme and host, normalized percent-encoding, dot
// segments removed) and §6.2.3 (default port removed, empty path becomes
// "/"). It is the key of a server everywhere: the server list, the account
// store, the state directory. Never the title (§1, §5.3).
//
// A bare host name, such as "chat.example", becomes "wss://chat.example/"
// (docs/DESIGN.md §7.1). Only ws and wss are accepted. An Apron link in its
// apron:? form (A.4) is refused as its https form is, not read as a host
// named apron with no port; apron:8080 is that host.
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= len(apronLink) && strings.EqualFold(raw[:len(apronLink)], apronLink) {
		return "", ErrScheme
	}
	if !HasScheme(raw) {
		raw = "wss://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrInvalid
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return "", ErrScheme
	}
	if u.User != nil {
		return "", ErrUserinfo
	}
	if u.Fragment != "" || strings.HasSuffix(raw, "#") {
		return "", ErrFragment
	}
	host, err := Host(u.Hostname())
	if err != nil {
		return "", err
	}
	port := ""
	if p := u.Port(); p != "" {
		n, ok := parsePort(p)
		if !ok {
			return "", ErrHost
		}
		port = strconv.Itoa(n) // leading zeros folded: :0443 is :443
	}
	// N8: the default port goes here, so the origin derived from the key
	// has none either.
	if (u.Scheme == "ws" && port == "80") || (u.Scheme == "wss" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	p := removeDotSegments(normalEscapes(u.EscapedPath()))
	if p == "" {
		p = "/"
	}
	out := u.Scheme + "://" + host + p
	if u.ForceQuery || u.RawQuery != "" {
		out += "?" + escapeQuery(normalEscapes(u.RawQuery))
	}
	return out, nil
}

func parsePort(p string) (int, bool) {
	p = strings.TrimLeft(p, "0")
	if p == "" || len(p) > 5 {
		return 0, false
	}
	n := 0
	for _, c := range p {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, n <= 65535
}

// escapeQuery percent-encodes what url.Parse leaves raw in a query: bytes
// of 0x80 and up, space, controls, and DEL. So ?é=1 and ?%C3%A9=1 are one
// key, and a key holds no bidi or C1 control (N40).
func escapeQuery(q string) string {
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		if c <= 0x20 || c >= 0x7f {
			b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)>>4, 16)) + strings.ToUpper(strconv.FormatUint(uint64(c)&15, 16)))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// hostProfile is idna.Lookup with the DNS length limits checked, so a
// label that is too long fails at once and a key normalizes to itself.
var hostProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.Transitional(false), idna.VerifyDNSLength(true))

// Host returns the normalized form of a host name: lower-case, and an
// international one in its ASCII (punycode) form, so that one server has one
// key. IP literals keep their canonical text. An invalid name is ErrHost.
func Host(h string) (string, error) {
	if h == "" {
		return "", ErrHost
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		if ip.Zone() != "" {
			return "", ErrHost
		}
		return ip.String(), nil
	}
	a, err := hostProfile.ToASCII(h)
	if err != nil || a == "" || numericHost(a) {
		return "", ErrHost
	}
	a = strings.ToLower(a)
	// A host whose ASCII form does not map to itself (IDNA mapping is not
	// idempotent for some code points) would have two keys: refuse it.
	if b, err := hostProfile.ToASCII(a); err != nil || strings.ToLower(b) != a {
		return "", ErrHost
	}
	return a, nil
}

// numericHost reports a name whose last label is a number (127.1, 2130706433,
// 0x7f.0.0.1): a resolver may read it as an IP address, which would give
// one server a second key (N40). It is not a valid IP literal either.
func numericHost(h string) bool {
	last := h[strings.LastIndex(h, ".")+1:]
	if strings.HasPrefix(last, "0x") {
		return true
	}
	_, err := strconv.ParseUint(last, 10, 64)
	return err == nil || last == ""
}

// normalEscapes upper-cases the hex digits of percent-escapes and decodes
// the escapes of unreserved characters (RFC 3986 §6.2.2.1, §6.2.2.2).
func normalEscapes(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			c := unhex(s[i+1])<<4 | unhex(s[i+2])
			if isUnreserved(c) {
				b.WriteByte(c)
			} else {
				b.WriteByte('%')
				b.WriteString(strings.ToUpper(s[i+1 : i+3]))
			}
			i += 2
			continue
		}
		if s[i] == '%' {
			// A stray % (possible only in the query, which url.Parse
			// does not check) is escaped, so a second pass changes nothing.
			b.WriteString("%25")
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	default:
		return c - 'a' + 10
	}
}

func isUnreserved(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

// removeDotSegments is RFC 3986 §5.2.4.
func removeDotSegments(in string) string {
	var out []string
	segs := strings.Split(in, "/")
	for i, s := range segs {
		last := i == len(segs)-1
		switch s {
		case ".":
			if last {
				out = append(out, "")
			}
		case "..":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, s)
		}
	}
	p := strings.Join(out, "/")
	if strings.HasPrefix(in, "/") && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// IsInsecure reports a ws:// address of another machine: nothing on that
// connection is encrypted (docs/DESIGN.md §5.2 step 1, §9.5).
func IsInsecure(addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && u.Scheme == "ws" && !IsLoopback(u.Hostname())
}

// IsLoopback reports whether host (without port) is loopback as
// docs/DESIGN.md §9.5 defines it: an IP literal in 127.0.0.0/8 or ::1, or
// the names localhost and *.localhost. Nothing is resolved, so
// 127.0.0.1.nip.io and localhost.evil are not loopback (S-L12).
func IsLoopback(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if ip, err := netip.ParseAddr(host); err == nil {
		// Exactly 127.0.0.0/8 and ::1 (docs/DESIGN.md §9.5): an
		// IPv4-mapped address is not unmapped.
		return ip.Zone() == "" && !ip.Is4In6() && ip.IsLoopback()
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" {
		return true
	}
	label, ok := strings.CutSuffix(h, ".localhost")
	return ok && label != "" && !strings.HasSuffix(label, ".") && !strings.HasPrefix(label, ".")
}

// LoopbackDialAddrs returns the addresses to dial, in order, for a host or
// host:port: the client dials localhost and *.localhost as 127.0.0.1, then
// ::1, itself, without asking a resolver (docs/DESIGN.md §9.5). Any other
// host is returned alone and unchanged.
func LoopbackDialAddrs(hostport string) []string {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, ""
	}
	if _, err := netip.ParseAddr(host); err == nil || !IsLoopback(host) {
		return []string{hostport}
	}
	if port == "" {
		return []string{"127.0.0.1", "::1"}
	}
	return []string{net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port)}
}

// Label is addr as a label: without its query, which may carry a secret
// (docs/DESIGN.md §8.13). An empty "?" goes too; an address that does not
// parse loses everything from its first "?". It is for what is shown;
// the key of a server and the dial keep the whole address.
func Label(addr string) string {
	if !strings.Contains(addr, "?") {
		return addr
	}
	u, err := url.Parse(addr)
	if err != nil {
		before, _, _ := strings.Cut(addr, "?")
		return before
	}
	u.RawQuery, u.ForceQuery = "", false
	return u.String()
}

// HiddenQueryNote is said once after a command whose address
// CommandLabel gave with "?…".
const HiddenQueryNote = "(the address's query is hidden: type it in place of ?…)"

// CommandLabel is addr as part of a command printed to be copied: its
// Label and "?…" in the query's place, and true, when addr has a "?";
// else addr whole and false. On true the caller says HiddenQueryNote.
func CommandLabel(addr string) (string, bool) {
	if !strings.Contains(addr, "?") {
		return addr, false
	}
	return Label(addr) + "?…", true
}
