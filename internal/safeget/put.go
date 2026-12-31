package safeget

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// This file is the one PUT of a file to a server's write_url (§4.8.3;
// docs/DESIGN.md §9.5, §9.7; docs/briefs/M4.2a1.md). N23: the server's own
// origin only. The URL is a credential: no error holds its path or query.
//
// It is one round trip of http.Transport over a connection of our own, which
// does three things the transport does not: it reads nothing from the server
// before the request's headers are written (else the transport takes it for
// the answer, or prints it), it sees when the answer's headers have arrived,
// and it holds a failed write while that answer may be on its way, so the
// transport does not close the connection under it.

// The failures of a write that the GET has no words for.
var (
	ErrNoWriteURL  = errors.New("the server gave no address to write to")
	ErrFileChanged = errors.New("the file changed while it was sent")
	ErrFileRead    = errors.New("the file could not be read")
)

// OtherOriginError is the refusal of a write_url on an origin that is not
// the server's own. Origin is the offered scheme, host and port, without
// path or query.
type OtherOriginError struct{ Origin string }

func (e *OtherOriginError) Error() string { return "the server wants the file at " + e.Origin }

// RefusedError is an answer that is no 2xx and no redirect.
type RefusedError struct {
	Code int
	// Reason is the server's own text and is NOT SAFE TO DRAW: the caller
	// sanitizes it. "" when the server gave none that is kept (B16, B17).
	// Error does not hold it.
	Reason string
}

func (e *RefusedError) Error() string { return "the server says " + strconv.Itoa(e.Code) }

// File is what a write reads: what an *os.File has.
type File interface {
	io.ReaderAt
	Stat() (fs.FileInfo, error)
}

// Progress is what the caller can read of a write at any time. The zero
// value is ready, and serves one write.
type Progress struct {
	sent  atomic.Int64
	began atomic.Bool
}

// Sent is how many bytes of the file the connection has taken. It only grows.
func (p *Progress) Sent() int64 { return p.sent.Load() }

// Began reports whether the request's headers were written.
func (p *Progress) Began() bool { return p.began.Load() }

// PutOptions are the file's type, the limits of a write, and what a test
// sets. A limit that is 0 is its default.
type PutOptions struct {
	ContentType string // "": no Content-Type header
	RootCAs     *x509.CertPool
	// DialContext replaces the dialer in tests.
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)

	ConnectTimeout time.Duration // connecting, TLS included
	IdleTimeout    time.Duration // with no byte taken and no answer
	ReasonTimeout  time.Duration // reading the reason of a refusal, in all
	AnswerWait     time.Duration // for an answer, once a write failed
}

const (
	connectTimeout = 30 * time.Second
	idleTimeout    = 2 * time.Minute
	reasonTimeout  = 10 * time.Second
	answerWait     = 5 * time.Second

	maxReason   = 4 << 10
	maxWriteURL = 8 << 10 // a longer one is refused: reason searches for each of its parts
	// sendBuffer is the most the system may hold of the write that the other
	// side has not got (B15). idleTimeout counts from the last byte the
	// system took, so without a bound a slow line would still be sending
	// what it holds, up to megabytes, when the time ends. Linux counts its
	// own bookkeeping in it, and may allow less (net.core.wmem_max) or, for
	// that bookkeeping, up to twice as much. So the time is enough for a
	// line above about 5 KiB/s, or 10 KiB/s with twice as much held; a
	// slower one may still be sending the last of it when the time ends.
	sendBuffer = 512 << 10
	// hungRead is how long a return waits for a read of the file that is
	// running: one longer than that hangs, and does not hold it.
	hungRead = 100 * time.Millisecond
	// closedGrace is how long the round trip has to end by itself once its
	// connection is closed: a read of the file that hangs would hold it.
	closedGrace = 100 * time.Millisecond
)

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// writeTarget is the URL to write to for rawURL, named by the server at the
// normalized address server: its own origin only (N23), by the GET's rule.
// The origins of ext:media never count. One over maxWriteURL is no address.
func writeTarget(server, rawURL string) (*url.URL, error) {
	if len(rawURL) > maxWriteURL {
		return nil, ErrNoWriteURL
	}
	u, _, err := target(server, rawURL, Origins{})
	switch {
	case err == nil:
		return u, nil
	case errors.Is(err, ErrNotSecure):
		return nil, ErrNotSecure
	}
	if o, ok := otherOrigin(server, rawURL); ok {
		return nil, &OtherOriginError{o}
	}
	return nil, ErrNoWriteURL
}

// otherOrigin is rawURL's origin when it is a whole http or https address on
// another origin than the server's.
func otherOrigin(server, rawURL string) (string, bool) {
	s, serr := url.Parse(server)
	u, err := url.Parse(rawURL)
	if serr != nil || err != nil || u.Opaque != "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	scheme := map[string]string{"ws": "http", "wss": "https"}[s.Scheme]
	host, herr := addr.Host(u.Hostname())
	want, werr := addr.Host(s.Hostname())
	k := origin{u.Scheme, host, port(u, u.Scheme)}
	if scheme == "" || herr != nil || werr != nil || k.port == 0 || k == (origin{scheme, want, port(s, scheme)}) {
		return "", false
	}
	return k.scheme + "://" + k.hostPort(), true
}

// Put sends the size bytes of f to rawURL, named by the server at server, in
// one request: no cookie, no credentials, no proxy, no redirect followed,
// nothing sent twice. size is that of the file when it was opened; a file
// whose size is another fails the write. It returns nil for a 2xx, else one
// of: ErrNoWriteURL, *OtherOriginError, ErrNotSecure, ErrFileChanged,
// ErrFileRead, *RefusedError, ErrRedirect, ErrCertificate, ErrNoAnswer, or
// ctx's error. A server may give its 2xx before it has taken the whole file:
// p.Sent then stays under size (N206). It can also be under size for a moment
// after a 2xx that came for the whole file, until the last write is counted.
// p may be nil. f is not closed; it is read no more once Put has returned, but
// for a read, or a look at its size, that hangs.
func Put(ctx context.Context, server, rawURL string, f File, size int64, o PutOptions, p *Progress) error {
	u, err := writeTarget(server, rawURL)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := firstLook(ctx, f, size, or(o.IdleTimeout, idleTimeout)); err != nil {
		return err
	}
	if p == nil {
		p = &Progress{}
	}
	w := newWrite(ctx, f, size, p, o)
	tr := w.transport(u, o)
	defer func() {
		w.abort()
		w.stop()
		tr.CloseIdleConnections()
	}()
	req, err := http.NewRequestWithContext(w.ctx, http.MethodPut, u.String(), nil)
	if err != nil {
		return ErrNoWriteURL // the error holds the URL
	}
	if size > 0 {
		req.Body, req.ContentLength = &body{w: w}, size
	}
	if o.ContentType != "" {
		req.Header.Set("Content-Type", o.ContentType)
	}
	done := make(chan roundTrip, 1)
	go func() {
		resp, err := tr.RoundTrip(req)
		done <- roundTrip{resp, err}
	}()
	res, cause := w.wait(ctx, done, or(o.IdleTimeout, idleTimeout))
	if res.resp == nil {
		// B22: the first of the file's failure, a time limit, the cancel.
		switch {
		case cause != nil:
			return cause
		case isClosed(w.failed):
			return w.fileErr
		}
		return failure(ctx, res.err)
	}
	// B22: an answer whose headers were read comes first.
	defer res.resp.Body.Close()
	return w.answer(ctx, res.resp, rawURL, u, or(o.ReasonTimeout, reasonTimeout))
}

// unchanged says whether f still has the size it was opened with.
func unchanged(f File, size int64) error {
	fi, err := f.Stat()
	switch {
	case err != nil:
		return ErrFileRead
	case fi.Size() != size:
		return ErrFileChanged
	}
	return nil
}

// firstLook is unchanged before anything is dialed, apart from the caller:
// on a network mount that is gone it can hang, and then holds up neither the
// cancel nor the time limit, that of a read that hangs.
func firstLook(ctx context.Context, f File, size int64, limit time.Duration) error {
	got := make(chan error, 1)
	go func() { got <- unchanged(f, size) }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case err := <-got:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrFileRead
	}
}

type roundTrip struct {
	resp *http.Response
	err  error
}

// write is one Put in flight.
type write struct {
	ctx        context.Context // of the round trip: ended by abort alone
	cancel     context.CancelFunc
	file       File
	size       int64
	p          *Progress
	answerWait time.Duration

	connected chan struct{} // a connection is made
	headers   chan struct{} // the request's headers are written
	answered  chan struct{} // the headers of a final answer have arrived
	failed    chan struct{} // the file failed, with fileErr
	closed    chan struct{} // the connection is closed
	fileErr   error
	start     time.Time    // what moved counts from: setting the clock changes neither
	moved     atomic.Int64 // when bytes were last taken, in nanoseconds since start

	mu      sync.Mutex
	conns   []*writeConn
	aborted bool
	stopped bool          // the file is read no more
	reading chan struct{} // closed when the read now running ends

	sentHead headScan // of the request, the writing goroutine's
	gotHead  headScan // of the answer, the reading goroutine's
}

func newWrite(ctx context.Context, f File, size int64, p *Progress, o PutOptions) *write {
	rt, cancel := context.WithCancel(context.WithoutCancel(ctx))
	return &write{
		ctx: rt, cancel: cancel, file: f, size: size, p: p, start: time.Now(),
		answerWait: or(o.AnswerWait, answerWait),
		connected:  make(chan struct{}), headers: make(chan struct{}),
		answered: make(chan struct{}), failed: make(chan struct{}),
		closed: make(chan struct{}),
	}
}

// movedAt is when bytes were last taken.
func (w *write) movedAt() time.Time { return w.start.Add(time.Duration(w.moved.Load())) }

func (w *write) movedNow() { w.moved.Store(int64(time.Since(w.start))) }

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// abort ends the round trip and closes its connection.
func (w *write) abort() {
	w.cancel()
	w.mu.Lock()
	w.aborted = true
	conns := w.conns
	w.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
}

// stop ends the reading of the file, waiting a short while for a read that
// is running (B19).
func (w *write) stop() {
	w.mu.Lock()
	w.stopped = true
	reading := w.reading
	w.mu.Unlock()
	if reading == nil {
		return
	}
	select {
	case <-reading:
	case <-time.After(hungRead):
	}
}

func (w *write) readingNow() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reading != nil && !isClosed(w.reading)
}

// wait waits for the round trip to end, and ends it when something else
// does: the file's failure, the time limit or the cancel, which it returns.
// One that has the answer's headers is left to end by itself.
func (w *write) wait(ctx context.Context, done <-chan roundTrip, idle time.Duration) (roundTrip, error) {
	connected, closed := w.connected, w.closed
	var timer *time.Timer
	var idled, grace <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	var cause error
	for cause == nil {
		select {
		case res := <-done:
			if res.resp == nil && ctx.Err() != nil && !isClosed(w.failed) {
				cause = ctx.Err()
			}
			return res, cause
		case <-ctx.Done():
			cause = ctx.Err()
		case <-w.failed:
			cause = w.fileErr
		case <-connected:
			connected = nil
			w.movedNow()
			timer = time.NewTimer(idle)
			idled = timer.C
		case <-idled:
			left := idle - time.Since(w.movedAt())
			switch {
			case left > 0:
				timer.Reset(left)
			case w.readingNow():
				cause = ErrFileRead
			default:
				cause = ErrNoAnswer
			}
		case <-closed:
			closed, grace = nil, time.After(closedGrace)
		case <-grace:
			// Also with an answer: one that the transport can't read closes
			// the connection, and the body still waits.
			grace = nil
			w.abort()
		}
	}
	if isClosed(w.answered) {
		select {
		case res := <-done:
			return res, cause
		case <-time.After(time.Second):
		}
	}
	w.abort()
	return <-done, cause
}

// answer is what a response says (B16). N206: any 2xx is a success, however
// much of the file was sent, and a reason counts only as text/plain.
func (w *write) answer(ctx context.Context, resp *http.Response, rawURL string, u *url.URL, limit time.Duration) error {
	switch code := resp.StatusCode; {
	case code >= 200 && code <= 299:
		return nil
	case code >= 300 && code <= 399:
		return ErrRedirect
	}
	e := &RefusedError{Code: resp.StatusCode}
	kind, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode == http.StatusSwitchingProtocols || err != nil || kind != "text/plain" || ctx.Err() != nil {
		return e
	}
	type read struct {
		b   []byte
		err error
	}
	got := make(chan read, 1)
	go func() {
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxReason+1))
		got <- read{b, err}
	}()
	select {
	case r := <-got:
		if r.err == nil && len(r.b) <= maxReason {
			e.Reason = reason(string(r.b), rawURL, u)
		}
		return e
	case <-ctx.Done():
	case <-time.After(limit):
	}
	w.abort()
	<-got
	return e
}

// reason is the server's reason, invalid UTF-8 replaced, or "" when it holds
// part of the write URL (B17), as sent or as any of the forms a caller draws
// reads: sanitizing removes escape sequences and controls without a trace, so
// it would join a secret that one splits.
func reason(text, rawURL string, u *url.URL) string {
	clean := strings.ToValidUTF8(text, "\uFFFD")
	forms := []string{
		text, clean,
		sanitize.Line(text).String(),
		sanitize.LineCells(text, 2*len(text)+1).String(), // not cut
		sanitize.IdentWhole(text).String(),
		// Block without its mark for a sequence, and Load, which adds no
		// dotted circle before a combining mark but breaks the line at a
		// lone CR, where Block joins the text.
		strings.ReplaceAll(sanitize.Block(text).String(), "\u241b", ""),
		sanitize.Load(text),
	}
	for _, secret := range secrets(rawURL, u) {
		for _, form := range forms {
			if strings.Contains(form, secret) {
				return ""
			}
		}
	}
	return clean
}

// longPart is the length from which a part of the path or a value of the
// query is a secret by itself.
const longPart = 8

// secrets are the strings of the write URL that a reason may not hold: its
// path (but "/"), its query, and each long part of the path or value of the
// query, as the URL writes it or unescaped. rawURL is as the server gave it,
// u as it is requested.
func secrets(rawURL string, u *url.URL) []string {
	_, written, _ := strings.Cut(rawURL, "://")
	written, _, _ = strings.Cut(written, "#")
	written, query, _ := strings.Cut(written, "?")
	path := ""
	if i := strings.IndexByte(written, '/'); i >= 0 {
		path = written[i:]
	}
	var out []string
	add := func(s string) {
		if s != "" && s != "/" {
			out = append(out, s)
		}
	}
	unescaped := func(s string) (forms []string) {
		if p, err := url.PathUnescape(s); err == nil {
			forms = append(forms, p)
		}
		if q, err := url.QueryUnescape(s); err == nil {
			forms = append(forms, q)
		}
		return forms
	}
	long := func(s string) {
		if utf8.RuneCountInString(s) < longPart {
			return
		}
		add(s)
		for _, f := range unescaped(s) {
			add(f)
		}
	}
	for _, p := range []string{path, u.EscapedPath(), u.Path} {
		if p == "/" {
			continue
		}
		add(p)
		for _, part := range strings.Split(p, "/") {
			long(part)
		}
	}
	for _, q := range []string{query, u.RawQuery} {
		add(q)
		for _, f := range unescaped(q) {
			add(f)
		}
		for _, pair := range strings.Split(q, "&") {
			name, value, ok := strings.Cut(pair, "=")
			if !ok {
				value = name
			}
			long(value)
		}
	}
	return out
}

// transport is the GET's, dialing connections of the write's own.
func (w *write) transport(u *url.URL, o PutOptions) *http.Transport {
	tr := transport(Options{RootCAs: o.RootCAs, DialContext: o.DialContext})
	dial, config := tr.DialContext, tr.TLSClientConfig
	connect := or(o.ConnectTimeout, connectTimeout)
	conn := func(secure bool) func(context.Context, string, string) (net.Conn, error) {
		return func(_ context.Context, network, address string) (net.Conn, error) {
			// The write's context, not the transport's, which outlives a
			// canceled request.
			ctx, cancel := context.WithTimeout(w.ctx, connect)
			defer cancel()
			raw, err := dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			if b, ok := raw.(interface{ SetWriteBuffer(int) error }); ok {
				_ = b.SetWriteBuffer(sendBuffer) // without it, the write still works
			}
			c := &writeConn{Conn: raw, raw: raw, w: w}
			if secure {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					raw.Close()
					return nil, err
				}
				cfg := config.Clone()
				cfg.ServerName = host
				secured := tls.Client(raw, cfg)
				if err := secured.HandshakeContext(ctx); err != nil {
					raw.Close()
					return nil, err
				}
				c.Conn = secured
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.aborted || len(w.conns) > 0 {
				raw.Close()
				return nil, net.ErrClosed
			}
			w.conns = append(w.conns, c)
			close(w.connected)
			return c, nil
		}
	}
	if u.Scheme == "https" {
		tr.DialTLSContext = conn(true)
	} else {
		tr.DialContext = conn(false)
	}
	return tr
}

// writeConn is the connection of a write, over TLS or not.
type writeConn struct {
	net.Conn          // what carries the request
	raw      net.Conn // what Close closes, at once
	w        *write
	once     sync.Once
}

// Read reads nothing before the request's headers are written (B21).
func (c *writeConn) Read(p []byte) (int, error) {
	select {
	case <-c.w.headers:
	case <-c.w.closed:
		return 0, net.ErrClosed
	}
	n, err := c.Conn.Read(p)
	if c.w.gotHead.answer(p[:n]) {
		close(c.w.answered)
	}
	return n, err
}

// Write counts what the connection takes. A write that fails once the
// headers are out waits for an answer that may be on its way, and, once the
// answer is there, for the end of the write (B20).
func (c *writeConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.w.took(p[:n])
	if err != nil && isClosed(c.w.headers) {
		select {
		case <-c.w.answered:
			select {
			case <-c.w.closed:
			case <-c.w.ctx.Done():
			}
		case <-time.After(c.w.answerWait):
		case <-c.w.closed:
		case <-c.w.ctx.Done():
		}
	}
	return n, err
}

func (c *writeConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.raw.Close()
		close(c.w.closed)
	})
	return err
}

// took counts bytes the connection has taken: those after the headers are
// the file's.
func (w *write) took(p []byte) {
	if len(p) == 0 {
		return
	}
	w.movedNow()
	if !isClosed(w.headers) {
		n, ok := w.sentHead.request(p)
		if !ok {
			return
		}
		w.p.began.Store(true)
		close(w.headers)
		p = p[n:]
	}
	w.p.sent.Store(min(w.p.sent.Load()+int64(len(p)), w.size))
}

// headScan follows the head of a message, line by line, across reads or
// writes.
type headScan struct {
	line  []byte // the start of the line now read
	chars int    // its length, without a final CR
	cr    bool   // its last byte is a CR
	code  int    // the answer's status, 0 before its status line
	total int
	done  bool
}

// statusLine is as much of a status line as is kept.
const statusLine = 32

// feed takes one byte; end reports the empty line that ends a head.
func (h *headScan) feed(b byte) (line []byte, ended bool) {
	if b != '\n' {
		if len(h.line) < statusLine {
			h.line = append(h.line, b)
		}
		h.chars++
		h.cr = b == '\r'
		return nil, false
	}
	line, n := h.line, h.chars
	if h.cr {
		n--
		if len(line) > n {
			line = line[:n]
		}
	}
	h.line, h.chars, h.cr = h.line[:0], 0, false
	return line, n == 0
}

// request returns how many bytes of p belong to the request's headers, and
// whether they end in it.
func (h *headScan) request(p []byte) (int, bool) {
	for i, b := range p {
		if _, ended := h.feed(b); ended {
			return i + 1, true
		}
	}
	return len(p), false
}

// answer reports, once, that the headers of a final answer are all read: a
// 1xx other than 101 is passed over. One past the GET's limit, or with no
// status line, is no answer.
func (h *headScan) answer(p []byte) bool {
	for _, b := range p {
		if h.done {
			return false
		}
		if h.total++; h.total > maxHeaderBytes {
			h.done = true
			return false
		}
		if b != '\n' {
			h.feed(b)
			continue
		}
		line, ended := h.feed(b)
		switch {
		case h.code == 0:
			if h.code = status(string(line)); h.code == 0 {
				h.done = true
			}
		case !ended:
		case h.code < 200 && h.code != http.StatusSwitchingProtocols:
			h.code = 0
		default:
			h.done = true
			return true
		}
	}
	return false
}

// status is the code of an HTTP/1 status line, 0 for another line.
func status(line string) int {
	proto, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(strings.TrimLeft(rest, " "), " ")
	n, err := strconv.Atoi(code)
	if !strings.HasPrefix(proto, "HTTP/1.") || len(code) != 3 || err != nil || n < 100 {
		return 0
	}
	return n
}

// body is the file as the request's body. It gives at most size bytes, and
// the last of them only while the file still has that size (B14). Once the
// answer is there, or the write is over, it reads no more: it waits, as an
// error of it would make the transport close the connection.
type body struct {
	w   *write
	off int64
}

var errStopped = errors.New("the write is over")

func (b *body) Close() error { return nil }

func (b *body) Read(p []byte) (int, error) {
	w := b.w
	if b.off >= w.size {
		return 0, io.EOF
	}
	if isClosed(w.answered) {
		<-w.ctx.Done()
	}
	if w.ctx.Err() != nil {
		return 0, errStopped
	}
	data, err := w.read(b.off, int(min(int64(len(p)), w.size-b.off)))
	switch {
	case errors.Is(err, errStopped):
		return 0, err
	case err != nil:
		w.fileErr = err
		close(w.failed)
		<-w.ctx.Done()
		return 0, errStopped
	}
	n := copy(p, data)
	b.off += int64(n)
	return n, nil
}

// read reads n bytes of the file at off, apart from the caller, so that a
// read that hangs holds up nothing: what it still gives is dropped.
func (w *write) read(off int64, n int) ([]byte, error) {
	type result struct {
		b   []byte
		err error
	}
	got := make(chan result, 1)
	ended := make(chan struct{})
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return nil, errStopped
	}
	w.reading = ended
	w.mu.Unlock()
	go func() {
		defer close(ended)
		b := make([]byte, n)
		// ReadAt gives fewer than n bytes only with an error, which the
		// switch below tells apart by the file's size.
		m, _ := w.file.ReadAt(b, off)
		var err error
		w.mu.Lock()
		stopped := w.stopped
		w.mu.Unlock()
		switch {
		case stopped:
			err = errStopped
		case m < n:
			// A file cut short has another size; else the read failed.
			if err = unchanged(w.file, w.size); err == nil {
				err = ErrFileRead
			}
		case off+int64(n) == w.size:
			err = unchanged(w.file, w.size)
		}
		got <- result{b, err}
	}()
	select {
	case r := <-got:
		return r.b, r.err
	case <-w.ctx.Done():
		return nil, errStopped
	}
}
