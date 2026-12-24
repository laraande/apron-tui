package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/addr"
)

// ReadLimit is the largest frame the client reads: §1 asks for at least
// 256 KiB; the library default is 32 KiB (docs/DESIGN.md §5.2, §9.8). N13:
// a history page is one frame, and 200 records of a bot's long messages
// pass 1 MiB, so the limit is one a real page fits.
const ReadLimit = 16 << 20

// DialTimeout bounds the TCP, TLS, and WebSocket handshake.
const DialTimeout = 10 * time.Second

var errRedirect = errors.New("redirect refused")

// checkAddress applies docs/DESIGN.md §9.5 to a normalized address: wss://,
// or ws:// to a loopback host or with insecure.
func checkAddress(address string, insecure bool) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "wss":
	case "ws":
		if !insecure && !addr.IsLoopback(u.Hostname()) {
			return nil, errors.New("ws:// is allowed only for a local server; use wss://, or --insecure to send everything in clear text")
		}
	default:
		return nil, addr.ErrScheme
	}
	return u, nil
}

// dial opens the WebSocket (docs/DESIGN.md §5.2 step 1): no Origin header
// (§4.12.4; N45: also for a token sign-in), no redirects (§3.2.1, S-M6),
// the ReadLimit read limit, TLS verified always. localhost names are dialed as 127.0.0.1 without a resolver (§9.5).
// onPong is called for every WebSocket pong.
func dial(ctx context.Context, cfg *Config, onPong func()) (*websocket.Conn, error) {
	d := &net.Dialer{Timeout: DialTimeout}
	dialFn := d.DialContext
	if cfg.DialContext != nil {
		dialFn = cfg.DialContext
	}
	tr := &http.Transport{
		// localhost names go to 127.0.0.1, then ::1, without a resolver
		// (docs/DESIGN.md §9.5); other hosts are dialed as given.
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var firstErr error
			for _, a := range addr.LoopbackDialAddrs(address) {
				c, err := dialFn(ctx, network, a)
				if err == nil {
					return c, nil
				}
				if firstErr == nil {
					firstErr = err
				}
				if ctx.Err() != nil {
					break
				}
			}
			return nil, firstErr
		},
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: cfg.RootCAs},
		TLSHandshakeTimeout: DialTimeout,
		// No proxy: the environment's proxy settings could route the
		// token through a host the user did not name.
		Proxy:             nil,
		DisableKeepAlives: true,
	}
	hc := &http.Client{
		Transport: tr,
		// The library follows redirects by default; a token must reach
		// only the address it came from (§3.2.1, S-M6).
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
	}
	ctx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, cfg.Address, &websocket.DialOptions{
		HTTPClient:     hc,
		OnPongReceived: func(context.Context, []byte) { onPong() },
	})
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return nil, &DialError{Reason: dialReason(err, resp), Err: err, Permanent: dialPermanent(err, resp)}
	}
	c.SetReadLimit(ReadLimit)
	return c, nil
}

// DialError is a failed dial. Reason is for people; it holds no part of the
// server's answer.
type DialError struct {
	Reason string
	Err    error
	// RetryAfter is the server's retry_after (§1.1), clamped, when it sent
	// one before the connection ended (N43); 0 otherwise.
	RetryAfter time.Duration
	// Permanent: trying again cannot help, such as a certificate that is
	// not valid or an address that is not an Apron server. Before the first
	// sign-in, a permanent failure ends a session instead of a retry
	// (docs/DESIGN.md §5.5).
	Permanent bool
}

func (e *DialError) Error() string { return e.Reason }
func (e *DialError) Unwrap() error { return e.Err }

// dialPermanent reports a dial failure that a retry cannot fix: a refused
// redirect, a certificate or TLS mismatch, an HTTP 4xx answer to the
// upgrade (other than 408 and 429). A refused connection, a missing host,
// a timeout, and a 5xx answer (a proxy whose server is down) are not.
func dialPermanent(err error, resp *http.Response) bool {
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var recErr tls.RecordHeaderError
	switch {
	case errors.Is(err, errRedirect),
		errors.As(err, &certErr), errors.As(err, &unknownAuth), errors.As(err, &hostErr),
		errors.As(err, &recErr), strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return true
	case resp != nil:
		c := resp.StatusCode
		return c >= 400 && c < 500 && c != http.StatusRequestTimeout && c != http.StatusTooManyRequests
	}
	return false
}

func dialReason(err error, resp *http.Response) string {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var recErr tls.RecordHeaderError
	switch {
	case errors.Is(err, errRedirect):
		return "the server redirected the connection; redirects are refused"
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("no Apron server answered within %d s", int(DialTimeout/time.Second))
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &dnsErr):
		return "host not found"
	case errors.As(err, &certErr), errors.As(err, &unknownAuth), errors.As(err, &hostErr):
		return "the server's TLS certificate is not valid"
	case errors.As(err, &recErr),
		// net/http reports a plain HTTP answer to a TLS handshake as this
		// text only; it exports no error value to match.
		strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		// A bare address means wss:// (docs/DESIGN.md §9.5); a local
		// server without TLS needs ws:// spelled out.
		return "the server answered without TLS; if it is a local server without TLS, write the address with ws://"
	case resp != nil && resp.StatusCode != http.StatusSwitchingProtocols:
		return fmt.Sprintf("this is not an Apron server (HTTP %d instead of a WebSocket)", resp.StatusCode)
	}
	return "connection failed"
}

// wsTransport is proto.Transport over a WebSocket. A frame is one text
// message (§1).
type wsTransport struct {
	c      *websocket.Conn
	frames func(dir string, frame []byte) // --debug; nil when off
	onRead func()
}

func (t *wsTransport) ReadFrame(ctx context.Context) ([]byte, error) {
	for {
		typ, b, err := t.c.Read(ctx)
		if err != nil {
			return nil, err
		}
		t.onRead()
		if typ != websocket.MessageText {
			continue // not a frame (§1)
		}
		if t.frames != nil {
			t.frames("recv", b)
		}
		return b, nil
	}
}

func (t *wsTransport) WriteFrame(ctx context.Context, frame []byte) error {
	if t.frames != nil {
		t.frames("send", frame)
	}
	return t.c.Write(ctx, websocket.MessageText, frame)
}

// Close sends a close frame and waits briefly for the server's.
func (t *wsTransport) Close() error {
	done := make(chan error, 1)
	go func() { done <- t.c.Close(websocket.StatusNormalClosure, "") }()
	select {
	case err := <-done:
		return err
	case <-time.After(time.Second):
		return t.c.CloseNow()
	}
}
