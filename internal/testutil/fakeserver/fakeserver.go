// Package fakeserver is a scripted Apron server for tests
// (docs/DESIGN.md §11). A test accepts connections and drives each one step
// by step: send a frame, expect a request, reply, disconnect. It speaks a
// real WebSocket, over TCP on 127.0.0.1 (Start) or over in-memory pipes
// (StartMem), which run inside a testing/synctest bubble so that timeouts
// and ping intervals use the fake clock.
package fakeserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Wait bounds every step that waits for the client. Under synctest it is
// fake time, so keep it longer than the longest client timer a test needs.
var Wait = time.Hour

// Server accepts WebSocket connections and hands them to the test.
type Server struct {
	t     testing.TB
	URL   string // ws:// address to dial
	conns chan *Conn

	mu       sync.Mutex
	redirect string // non-empty: answer every request with 302 to it
	hits     int    // HTTP requests seen
	put      http.HandlerFunc
	open     []*Conn

	mem *memListener
}

// Start runs a server on 127.0.0.1 with httptest.
func Start(t testing.TB) *Server {
	s := &Server{t: t, conns: make(chan *Conn, 16)}
	hs := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(hs.Close)
	s.URL = "ws://" + hs.Listener.Addr().String() + "/"
	return s
}

// StartListener runs a server on l, such as a listener on [::1]. URL is
// ws://localhost:<port>/.
func StartListener(t testing.TB, l net.Listener) *Server {
	s := &Server{t: t, conns: make(chan *Conn, 16)}
	hs := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(s.serve)}}
	hs.Start()
	t.Cleanup(hs.Close)
	_, port, _ := net.SplitHostPort(l.Addr().String())
	s.URL = "ws://localhost:" + port + "/"
	return s
}

// StartMem runs a server on in-memory pipes. Pass Dial to the client; the
// address is ws://localhost/, which the client may dial without --insecure.
// Call it inside the synctest bubble that runs the client.
func StartMem(t testing.TB) *Server {
	s := &Server{t: t, conns: make(chan *Conn, 16), URL: "ws://localhost/"}
	s.mem = &memListener{conns: make(chan net.Conn), done: make(chan struct{})}
	hs := &http.Server{Handler: http.HandlerFunc(s.serve)}
	go func() { _ = hs.Serve(s.mem) }() // ends with ErrServerClosed at cleanup
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hs.Shutdown(ctx)
		s.mem.Close()
	})
	return s
}

// Dial connects to a StartMem server, whatever the address.
func (s *Server) Dial(ctx context.Context, _, _ string) (net.Conn, error) {
	if s.mem == nil {
		return nil, errors.New("fakeserver: Dial needs StartMem")
	}
	c, srv := net.Pipe()
	select {
	case s.mem.conns <- srv:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.mem.done:
		return nil, net.ErrClosed
	}
}

// Redirect makes the server answer every later request with a 302 to to.
func (s *Server) Redirect(to string) {
	s.mu.Lock()
	s.redirect = to
	s.mu.Unlock()
}

// HandlePut makes the server answer every later PUT with h: the write of a
// file (§4.8.3), at the server's own address.
func (s *Server) HandlePut(h http.HandlerFunc) {
	s.mu.Lock()
	s.put = h
	s.mu.Unlock()
}

// Hits is the number of HTTP requests the server has seen.
func (s *Server) Hits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.hits++
	redirect := s.redirect
	put := s.put
	s.mu.Unlock()
	if r.Method == http.MethodPut && put != nil {
		put(w, r)
		return
	}
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	c := &Conn{t: s.t, Header: r.Header.Clone(), in: make(chan []byte, 256)}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OnPingReceived: func(context.Context, []byte) bool { return !c.noPong.Load() },
	})
	if err != nil {
		return
	}
	ws.SetReadLimit(4 << 20)
	c.ws = ws
	c.ctx, c.cancel = context.WithCancel(context.Background())
	go c.read()
	s.mu.Lock()
	s.open = append(s.open, c)
	s.mu.Unlock()
	s.conns <- c
	<-c.ctx.Done()
	s.mu.Lock()
	s.open = slices.DeleteFunc(s.open, func(o *Conn) bool { return o == c })
	s.mu.Unlock()
}

// openConns returns the connections that are open now, accepted or not.
func (s *Server) openConns() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.open)
}

// ConnsDrop drops every open connection without a close frame (a lost
// network, as the client sees it).
func (s *Server) ConnsDrop() {
	for _, c := range s.openConns() {
		c.Close()
	}
}

// ConnsCloseWith closes every open connection with a close frame: code
// and reason, as a server that restarts.
func (s *Server) ConnsCloseWith(code websocket.StatusCode, reason string) {
	for _, c := range s.openConns() {
		c.CloseWith(code, reason)
	}
}

// Pending is the number of connections not taken by Accept yet.
func (s *Server) Pending() int { return len(s.conns) }

// Accept returns the next connection.
func (s *Server) Accept() *Conn {
	s.t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(Wait):
		s.t.Fatal("fakeserver: no connection")
		return nil
	}
}

// Conn is one client connection.
type Conn struct {
	t      testing.TB
	ws     *websocket.Conn
	Header http.Header // of the handshake request
	ctx    context.Context
	cancel context.CancelFunc
	in     chan []byte
	noPong atomic.Bool
	// queued holds requests that Take passed over, oldest first.
	queued []Frame
	closed bool // in is closed and drained
}

// StopPongs makes the connection ignore WebSocket pings from now on.
func (c *Conn) StopPongs() { c.noPong.Store(true) }

// StartPongs makes the connection answer WebSocket pings again.
func (c *Conn) StartPongs() { c.noPong.Store(false) }

// Ping sends a WebSocket ping and waits for the client's pong, at most
// Wait: the client answers only while it reads.
func (c *Conn) Ping() error {
	ctx, cancel := context.WithTimeout(c.ctx, Wait)
	defer cancel()
	return c.ws.Ping(ctx)
}

func (c *Conn) read() {
	defer c.cancel() // the handler returns once the client is gone
	defer close(c.in)
	for {
		_, b, err := c.ws.Read(c.ctx)
		if err != nil {
			return
		}
		c.in <- b
	}
}

// Frame is a frame from the client.
type Frame struct {
	Raw    []byte
	Method string          `json:"method"`
	ID     string          `json:"id"`
	Params jsontext.Value  `json:"params"`
	Keys   map[string]bool `json:"-"` // top-level members present
}

// Next returns the next frame from the client, pings included. ok is false
// when the client closed the connection.
func (c *Conn) Next() (f Frame, ok bool) {
	c.t.Helper()
	select {
	case b, ok := <-c.in:
		if !ok {
			return Frame{}, false
		}
		return c.decode(b), true
	case <-time.After(Wait):
		c.t.Fatal("fakeserver: no frame from the client")
		return Frame{}, false
	}
}

func (c *Conn) decode(b []byte) (f Frame) {
	c.t.Helper()
	f.Raw = b
	if err := json.Unmarshal(b, &f); err != nil {
		c.t.Fatalf("fakeserver: client sent invalid JSON %q: %v", b, err)
	}
	var top map[string]jsontext.Value
	_ = json.Unmarshal(b, &top) // b parsed as a frame just above
	f.Keys = map[string]bool{}
	for k := range top {
		f.Keys[k] = true
	}
	return f
}

// Expect returns the next frame that is not a ping and fails the test
// unless its method is method.
func (c *Conn) Expect(method string) Frame {
	c.t.Helper()
	for {
		f, ok := c.Next()
		if !ok {
			c.t.Fatalf("fakeserver: connection closed while expecting %s", method)
		}
		if f.Method == "ping" && !f.Keys["id"] {
			continue
		}
		if f.Method != method {
			c.t.Fatalf("fakeserver: got %s, want %s", f.Raw, method)
		}
		return f
	}
}

// Take returns the oldest request from the client whose method is method
// and whose params contain params, a JSON object matched as a recursive
// subset: objects by the keys listed, arrays and scalars exactly (wire
// README, "Request matching"). Requests passed over stay queued for a
// later Take; pings are skipped. It fails the test when none comes.
func (c *Conn) Take(method, params string) Frame {
	c.t.Helper()
	if f, ok := c.take(method, params, true); ok {
		return f
	}
	c.t.Fatalf("fakeserver: no %s request matching %s; queued: %s", method, params, c.queuedRaw())
	return Frame{}
}

// TryTake is Take without waiting: ok is false when no request that the
// client has sent so far matches. Under synctest, call synctest.Wait first.
func (c *Conn) TryTake(method, params string) (Frame, bool) {
	c.t.Helper()
	return c.take(method, params, false)
}

func (c *Conn) take(method, params string, wait bool) (Frame, bool) {
	var want any
	if params != "" {
		if err := json.Unmarshal([]byte(params), &want); err != nil {
			c.t.Fatalf("fakeserver: match params %q: %v", params, err)
		}
	}
	match := func(f Frame) bool {
		if f.Method != method || !f.Keys["id"] {
			return false
		}
		if want == nil {
			return true
		}
		var got any
		_ = json.Unmarshal(f.Params, &got) // invalid params leave got nil, which matches no want
		return Subset(want, got)
	}
	for i, f := range c.queued {
		if match(f) {
			c.queued = slices.Delete(c.queued, i, i+1)
			return f, true
		}
	}
	for {
		f, ok := c.read1(wait)
		if !ok {
			return Frame{}, false
		}
		if f.Method == "ping" && !f.Keys["id"] {
			continue
		}
		if match(f) {
			return f, true
		}
		c.queued = append(c.queued, f)
	}
}

// Notifications takes the notifications of method that the client has sent
// so far, oldest first, without waiting; other frames stay queued for a
// later Take, and pings are skipped. Under synctest, call synctest.Wait
// first.
func (c *Conn) Notifications(method string) []Frame {
	c.t.Helper()
	for {
		f, ok := c.read1(false)
		if !ok {
			break
		}
		if f.Method != "ping" {
			c.queued = append(c.queued, f)
		}
	}
	var out []Frame
	c.queued = slices.DeleteFunc(c.queued, func(f Frame) bool {
		if f.Method != method || f.Keys["id"] {
			return false
		}
		out = append(out, f)
		return true
	})
	return out
}

// read1 returns the next frame; without wait, only one already received.
func (c *Conn) read1(wait bool) (Frame, bool) {
	if c.closed {
		return Frame{}, false
	}
	if wait {
		f, ok := c.Next()
		c.closed = !ok
		return f, ok
	}
	select {
	case b, ok := <-c.in:
		if !ok {
			c.closed = true
			return Frame{}, false
		}
		return c.decode(b), true
	default:
		return Frame{}, false
	}
}

func (c *Conn) queuedRaw() string {
	var s []string
	for _, f := range c.queued {
		s = append(s, string(f.Raw))
	}
	return "[" + strings.Join(s, ", ") + "]"
}

// Subset reports whether want is a recursive subset of got: objects match
// by the keys of want, arrays and scalars exactly (wire README, "Request
// matching").
func Subset(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok || !Subset(wv, gv) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !equal(w[i], g[i]) {
				return false
			}
		}
		return true
	}
	return equal(want, got)
}

func equal(a, b any) bool {
	x, _ := json.Marshal(a, json.Deterministic(true))
	y, _ := json.Marshal(b, json.Deterministic(true))
	return string(x) == string(y)
}

// ExpectClosed waits until the client closes the connection, skipping
// pings, and fails on any other frame.
func (c *Conn) ExpectClosed() {
	c.t.Helper()
	for {
		f, ok := c.Next()
		if !ok {
			return
		}
		if f.Method != "ping" {
			c.t.Fatalf("fakeserver: got %s, want the connection closed", f.Raw)
		}
	}
}

// Send writes a raw frame.
func (c *Conn) Send(frame string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.ctx, Wait)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		c.t.Logf("fakeserver: send: %v", err)
	}
}

// SendServer sends a server frame with the given params object.
func (c *Conn) SendServer(params string) {
	c.Send(`{"method":"server","params":` + params + `}`)
}

// Notify sends a notification.
func (c *Conn) Notify(method, params string) {
	c.Send(`{"method":` + strconv.Quote(method) + `,"params":` + params + `}`)
}

// Reply sends a result for request id.
func (c *Conn) Reply(id, result string) {
	c.Send(`{"id":` + strconv.Quote(id) + `,"result":` + result + `}`)
}

// ReplyError sends an error reply for request id.
func (c *Conn) ReplyError(id string, code int, msg string) {
	c.Send(fmt.Sprintf(`{"id":%q,"error":{"code":%d,"message":%q}}`, id, code, msg))
}

// Close closes the connection without a close handshake (a dropped
// connection, as the client sees it).
func (c *Conn) Close() {
	_ = c.ws.CloseNow() // a dropped connection: nothing to do if it fails
	c.cancel()
}

// CloseWith closes the connection with a close frame: code and reason, as
// a server that restarts (1012) or goes away (1001).
func (c *Conn) CloseWith(code websocket.StatusCode, reason string) {
	c.ws.Close(code, reason)
	c.cancel()
}

// memListener is a net.Listener over net.Pipe.
type memListener struct {
	conns chan net.Conn
	once  sync.Once
	done  chan struct{}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *memListener) Addr() net.Addr { return memAddr{} }

type memAddr struct{}

func (memAddr) Network() string { return "mem" }
func (memAddr) String() string  { return "mem" }
