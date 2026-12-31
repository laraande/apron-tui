// Package safeget holds the HTTPS requests to a URL that a server names
// (docs/DESIGN.md §9.5): the one GET of a media URL, and the one PUT of a
// file to a write_url (put.go).
//
// The GET: the server's own origin and those it lists for its media
// (ext:media) only, no credentials, no redirect, no proxy, nothing retried or
// unpacked, within a size and a time; where nobody asked for it, a listed
// origin on your own network is not contacted (network.go). No error of it holds a URL (§9.6,
// S-M7); a failure's text is fixed words that hold nothing from the server
// but the status number. The PUT goes to the server's own origin only, its
// errors hold no path or query of the URL, and the server's reason for a
// refusal is kept apart from the error's text. It imports only internal/addr
// and, to tell how that reason will read, internal/sanitize.
package safeget

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
)

// The answers that say nothing was fetched, and the failures of a fetch.
var (
	// ErrNoPreview: the URL may not be fetched: there is nothing to show
	// for it, and no failure to report.
	ErrNoPreview   = errors.New("no preview")
	ErrNotSecure   = errors.New("the connection is not secure")
	ErrRedirect    = errors.New("the server sent another address")
	ErrTooLarge    = errors.New("too large")
	ErrCertificate = errors.New("the server's certificate is not valid")
	ErrNoAnswer    = errors.New("no answer")
	// ErrOwnNetwork: nothing was contacted, since the address is on your
	// own network and Options.OwnNetwork holds it off.
	ErrOwnNetwork = errors.New("your network")
)

// StatusError is an answer with a status that is no 200 and no redirect.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return "the server says " + strconv.Itoa(e.Code) }

// maxHeaderBytes is the most an answer's headers may take: a map of many short
// ones takes more than ten times that.
const maxHeaderBytes = 64 << 10

// Options are the limits of one GET, and what a test sets.
type Options struct {
	MaxBytes int64         // the largest body taken
	Timeout  time.Duration // the whole GET, to the body's last byte
	RootCAs  *x509.CertPool
	// DialContext replaces the dialer in tests.
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
	// OwnNetwork holds off, with ErrOwnNetwork and no connection, any
	// address on your own network but the server's own: for a GET that
	// nobody asked for. The name is then looked up once, and only the
	// addresses judged are dialed.
	OwnNetwork bool
	// Resolve and Interfaces replace, in tests, the lookup and the list of
	// this computer's interfaces that OwnNetwork judges by.
	Resolve    func(ctx context.Context, host string) ([]netip.Addr, error)
	Interfaces func() ([]net.Addr, error)
	// Received, when set, gets the bytes of the body that came, also with
	// an error or a cancel.
	Received *int64
}

// Origins are the addresses that a server lists for its media (ext:media),
// checked and normalized once: asking takes the same work however many there
// are. The zero value lists none. It is not changed once made.
type Origins struct{ set map[origin]bool }

// origin is a scheme, a normalized host and a port.
type origin struct {
	scheme, host string
	port         int
}

// NewOrigins takes those entries of list that are https or http, a host and
// at most a port, and nothing more, the host no other address of this
// machine (localAlias). The others are ignored.
func NewOrigins(list []string) Origins {
	var o Origins
	for _, entry := range list {
		k, ok := parseOrigin(entry)
		if !ok {
			continue
		}
		if o.set == nil {
			o.set = map[origin]bool{}
		}
		o.set[k] = true
	}
	return o
}

func parseOrigin(s string) (origin, bool) {
	// No path, not even "/", no query, fragment, user name or wildcard, and
	// no empty port: url.Parse drops some of these without a word.
	_, rest, found := strings.Cut(s, "://")
	if !found || strings.ContainsAny(rest, "/?#@*") || strings.HasSuffix(rest, ":") {
		return origin{}, false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return origin{}, false
	}
	host, err := addr.Host(u.Hostname())
	p := port(u, u.Scheme)
	if err != nil || p == 0 || localAlias(host) {
		return origin{}, false
	}
	return origin{u.Scheme, host, p}, true
}

// localAlias reports an IP address that reaches this machine but is not
// loopback by docs/DESIGN.md §9.5's definition: 0.0.0.0 and ::, which a dial
// takes for it, and the IPv4-mapped forms of those and of 127.0.0.0/8.
// N201: as a listed address it never counts.
func localAlias(host string) bool {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	v4 := ip.Unmap()
	return v4.IsUnspecified() || ip.Is4In6() && v4.IsLoopback()
}

// counts says whether k is listed and may be fetched from: one on a loopback
// host only where the server is loopback too (local), and http for no other
// host.
func (o Origins) counts(k origin, local bool) bool {
	switch {
	case !o.set[k]:
		return false
	case addr.IsLoopback(k.host):
		return local
	}
	return k.scheme == "https"
}

// hostPort is k's host and port as a URL writes them, a default port left out.
func (k origin) hostPort() string {
	h := k.host
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if k.scheme == "https" && k.port == 443 || k.scheme == "http" && k.port == 80 {
		return h
	}
	return h + ":" + strconv.Itoa(k.port)
}

// Check says whether rawURL, named by the server at the normalized address
// server, which lists list, may be fetched. It makes no request. nil: it may;
// ErrNoPreview: it is not fetched and there is nothing to report;
// ErrNotSecure: the server is reached by ws:// from another machine, so
// nothing is fetched from it.
func Check(server, rawURL string, list Origins) error {
	_, _, err := target(server, rawURL, list)
	return err
}

// target is the URL to request for rawURL: its host and port are the
// server's own or a listed entry's, as normalized, so what is dialed is what
// was checked; own says that they, and the scheme, are the server's own,
// which no fetch holds off (M4.3a2, B4).
// N201: og media is loaded from the origin of the server's WebSocket address
// and from those of ext.media.origins (ext:media), and a relative URL is not
// resolved (§4.8.1, §5.5).
func target(server, rawURL string, list Origins) (u *url.URL, own bool, err error) {
	s, err := url.Parse(server)
	if err != nil {
		return nil, false, ErrNoPreview
	}
	u, err = url.Parse(rawURL)
	bad := err != nil || rawURL == ""
	var scheme string
	switch s.Scheme {
	case "wss":
		scheme = "https"
	case "ws":
		// http only from a loopback server (docs/DESIGN.md §9.5).
		if !addr.IsLoopback(s.Hostname()) {
			if bad {
				return nil, false, ErrNoPreview
			}
			return nil, false, ErrNotSecure
		}
		scheme = "http"
	default:
		return nil, false, ErrNoPreview
	}
	if bad || u.Opaque != "" || u.User != nil {
		return nil, false, ErrNoPreview
	}
	host, err := addr.Host(u.Hostname())
	if err != nil {
		return nil, false, ErrNoPreview
	}
	want, err := addr.Host(s.Hostname())
	if err != nil {
		return nil, false, ErrNoPreview
	}
	k := origin{u.Scheme, host, port(u, u.Scheme)}
	switch {
	case k.port == 0:
		return nil, false, ErrNoPreview
	case k.scheme == scheme && k.host == want && k.port == port(s, scheme):
		u.Host, own = s.Host, true
	case list.counts(k, addr.IsLoopback(s.Hostname())):
		u.Host = k.hostPort()
	default:
		return nil, false, ErrNoPreview
	}
	u.Fragment, u.RawFragment = "", ""
	// url.Parse leaves a space in the query, which breaks the request line.
	u.RawQuery = strings.ReplaceAll(u.RawQuery, " ", "%20")
	return u, own, nil
}

// port is u's port, or scheme's default; 0 for one that is no port.
func port(u *url.URL, scheme string) int {
	p := u.Port()
	if p == "" {
		if scheme == "https" {
			return 443
		}
		return 80
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
}

// Get fetches rawURL, named by the server at server, which lists list, once.
// It returns the body of a 200 whole, or nothing: one of the errors of Check,
// a *StatusError, ErrRedirect, ErrTooLarge, ErrCertificate, ErrNoAnswer,
// with Options.OwnNetwork ErrOwnNetwork, or
// ctx's own error when ctx ends.
func Get(ctx context.Context, server, rawURL string, list Origins, o Options) (body []byte, err error) {
	defer func() { err = Redact(err) }()
	u, own, err := target(server, rawURL, list)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	timed, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(timed, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	// The lookup is within the fetch's time (M4.3a2, B5).
	var judged []netip.Addr
	if o.OwnNetwork && !own {
		judged, err = judge(timed, u.Hostname(), o)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, err
		}
	}
	// One round trip on a transport of its own: no cookie jar, no Referer,
	// no redirect followed, no retry on a reused connection.
	tr := transport(o)
	if judged != nil {
		dial := o.DialContext
		if dial == nil {
			dial = (&net.Dialer{}).DialContext
		}
		tr.DialContext = dialJudged(timed, dial, judged)
	}
	// The transport dials apart from the request: this ends a dial that the
	// request has given up on.
	defer tr.CloseIdleConnections()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return nil, failure(ctx, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return nil, ErrRedirect
	default:
		return nil, &StatusError{Code: resp.StatusCode}
	}
	in := &counted{r: resp.Body}
	body, err = readBody(in, resp.ContentLength, o.MaxBytes)
	if o.Received != nil {
		*o.Received = in.n
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return nil, failure(ctx, err)
	}
	return body, err
}

// counted counts the bytes read through it.
type counted struct {
	r io.Reader
	n int64
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// readBody reads a body of the stated length (-1: none stated) of at most
// max bytes: a stated length over it is refused unread, and reading stops
// one byte past it.
func readBody(r io.Reader, stated, max int64) ([]byte, error) {
	if stated > max {
		return nil, ErrTooLarge
	}
	var b bytes.Buffer
	if _, err := b.ReadFrom(io.LimitReader(r, max+1)); err != nil {
		return nil, err
	}
	if int64(b.Len()) > max {
		return nil, ErrTooLarge
	}
	return b.Bytes(), nil
}

func transport(o Options) *http.Transport {
	dial := o.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	return &http.Transport{
		// localhost names go to 127.0.0.1, then ::1, without a resolver,
		// as the WebSocket's are (docs/DESIGN.md §9.5).
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var first error
			for _, a := range addr.LoopbackDialAddrs(address) {
				c, err := dial(ctx, network, a)
				if err == nil {
					return c, nil
				}
				if first == nil {
					first = err
				}
				if ctx.Err() != nil {
					break
				}
			}
			return nil, first
		},
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: o.RootCAs},
		Proxy:                  nil,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxHeaderBytes,
	}
}

// failure is the words for a connection's error. The error itself is
// dropped: it may hold the URL, or text the server sent.
func failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return ErrCertificate
	}
	return ErrNoAnswer
}

// Redact returns err without its URL: an error that holds a *url.Error
// becomes one that names the operation and the URL's origin at most, and
// keeps no cause, whose text may quote the URL (docs/DESIGN.md §9.6, S-M7).
// Any other error is returned as it is.
func Redact(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	origin := "a server"
	if u, perr := url.Parse(ue.URL); perr == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	for _, kind := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, kind) {
			return fmt.Errorf("%s %s: %w", ue.Op, origin, kind)
		}
	}
	return fmt.Errorf("%s %s: failed", ue.Op, origin)
}
