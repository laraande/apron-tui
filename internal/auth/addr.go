// Package auth holds what sign-in needs: server address normalization and the
// loopback test (docs/DESIGN.md §7.6, §9.5). The token store and the OAuth
// sign-in flow arrive with M1.2 and M1.3.
package auth

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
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
)

// Normalize returns the normalized form of a server address (§1): RFC 3986
// §6.2.2 (lower-case scheme and host, normalized percent-encoding, dot
// segments removed) and §6.2.3 (default port removed, empty path becomes
// "/"). It is the key of a server everywhere: the server list, the account
// store, the state directory. Never the title (§1, §5.3).
//
// A bare host name, such as "chat.example", becomes "wss://chat.example/"
// (docs/DESIGN.md §7.1). Only ws and wss are accepted.
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "wss://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrHost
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
	host, err := normalHost(u.Hostname())
	if err != nil {
		return "", err
	}
	port := u.Port()
	if port != "" && !validPort(port) {
		return "", ErrHost
	}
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
		out += "?" + normalEscapes(u.RawQuery)
	}
	return out, nil
}

func validPort(p string) bool {
	if len(p) > 5 {
		return false
	}
	n := 0
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n > 0 && n <= 65535
}

// hostProfile is idna.Lookup with the DNS length limits checked, so a
// label that is too long fails at once and a key normalizes to itself.
var hostProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.Transitional(false), idna.VerifyDNSLength(true))

// normalHost lower-cases a host name and converts an international one to
// its ASCII (punycode) form, so that one server has one key. IP literals
// keep their canonical text.
func normalHost(h string) (string, error) {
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
	if err != nil || a == "" {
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

// IsLoopback reports whether host (without port) is loopback as
// docs/DESIGN.md §9.5 defines it: an IP literal in 127.0.0.0/8 or ::1, or
// the names localhost and *.localhost. Nothing is resolved, so
// 127.0.0.1.nip.io and localhost.evil are not loopback (S-L12).
func IsLoopback(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Unmap().IsLoopback()
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost")
}

// LoopbackDialAddr returns the address to dial for a loopback name: the
// client dials localhost and *.localhost as 127.0.0.1 itself, without asking
// a resolver (docs/DESIGN.md §9.5). Other hosts are returned unchanged.
func LoopbackDialAddr(hostport string) string {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	if _, err := netip.ParseAddr(host); err != nil && IsLoopback(host) {
		return net.JoinHostPort("127.0.0.1", port)
	}
	return hostport
}
