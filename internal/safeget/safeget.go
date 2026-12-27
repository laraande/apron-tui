// Package safeget is the one HTTPS GET of a media URL that a server names
// (docs/DESIGN.md §9.5): the server's own origin only, no credentials, no
// redirect, no proxy, nothing retried or unpacked, within a size and a time.
// No error of it holds a URL (§9.6, S-M7); a failure's text is fixed words
// that hold nothing from the server but the status number. It imports only
// internal/addr.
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
}

// Check says whether rawURL, named by the server at the normalized address
// server, may be fetched. It makes no request. nil: it may; ErrNoPreview: it
// is not fetched and there is nothing to report; ErrNotSecure: the server is
// reached by ws:// from another machine, so nothing is fetched from it.
func Check(server, rawURL string) error {
	_, err := target(server, rawURL)
	return err
}

// target is the URL to request for rawURL: its host and port are the
// server's own, as normalized, so what is dialed is what was checked.
// N201: the origin of og media is that of the server's WebSocket address, and
// a relative URL is not resolved (§4.8.1, §5.5).
func target(server, rawURL string) (*url.URL, error) {
	s, err := url.Parse(server)
	if err != nil {
		return nil, ErrNoPreview
	}
	u, err := url.Parse(rawURL)
	bad := err != nil || rawURL == ""
	var scheme string
	switch s.Scheme {
	case "wss":
		scheme = "https"
	case "ws":
		// http only from a loopback server (docs/DESIGN.md §9.5).
		if !addr.IsLoopback(s.Hostname()) {
			if bad {
				return nil, ErrNoPreview
			}
			return nil, ErrNotSecure
		}
		scheme = "http"
	default:
		return nil, ErrNoPreview
	}
	if bad || u.Scheme != scheme || u.Opaque != "" || u.User != nil {
		return nil, ErrNoPreview
	}
	host, err := addr.Host(u.Hostname())
	if err != nil {
		return nil, ErrNoPreview
	}
	want, err := addr.Host(s.Hostname())
	if err != nil || host != want || port(u, scheme) == 0 || port(u, scheme) != port(s, scheme) {
		return nil, ErrNoPreview
	}
	u.Host, u.Fragment, u.RawFragment = s.Host, "", ""
	// url.Parse leaves a space in the query, which breaks the request line.
	u.RawQuery = strings.ReplaceAll(u.RawQuery, " ", "%20")
	return u, nil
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

// Get fetches rawURL, named by the server at server, once. It returns the
// body of a 200 whole, or nothing: one of the errors of Check, a
// *StatusError, ErrRedirect, ErrTooLarge, ErrCertificate, ErrNoAnswer, or
// ctx's own error when ctx ends.
func Get(ctx context.Context, server, rawURL string, o Options) (body []byte, err error) {
	defer func() { err = Redact(err) }()
	u, err := target(server, rawURL)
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
	// One round trip on a transport of its own: no cookie jar, no Referer,
	// no redirect followed, no retry on a reused connection.
	tr := transport(o)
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
	body, err = readBody(resp.Body, resp.ContentLength, o.MaxBytes)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return nil, failure(ctx, err)
	}
	return body, err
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
