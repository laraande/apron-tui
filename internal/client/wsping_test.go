package client

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// stallConn is a client connection whose writes can be held, as when the
// kernel's send buffer is full. Close ends a held write.
type stallConn struct {
	net.Conn
	mu      sync.Mutex
	hold    chan struct{} // non-nil: writes wait for it to close
	held    chan struct{} // gets a value when a write starts waiting
	closed  chan struct{}
	onClose sync.Once
}

func (c *stallConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	hold := c.hold
	c.mu.Unlock()
	if hold != nil {
		select {
		case c.held <- struct{}{}:
		default:
		}
		select {
		case <-hold:
		case <-c.closed:
			return 0, net.ErrClosed
		}
	}
	return c.Conn.Write(p)
}

func (c *stallConn) Close() error {
	c.onClose.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func (c *stallConn) stall() {
	c.mu.Lock()
	c.hold = make(chan struct{})
	c.mu.Unlock()
}

func (c *stallConn) release() {
	c.mu.Lock()
	if c.hold != nil {
		close(c.hold)
		c.hold = nil
	}
	c.mu.Unlock()
}

// TestN41_StoppedPingerKeepsWriteInProgress: with ping 0 the wire sends
// WebSocket pings (N41). A later server frame restarts the pings
// (setPing); stopping the WebSocket pinger must not end a ping write in
// progress, because the websocket library closes the connection when a
// write's context ends mid-write (as in #53). Found in the review of #109.
func TestN41_StoppedPingerKeepsWriteInProgress(t *testing.T) {
	got := make(chan string, 1)
	hs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(rw, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		for {
			_, b, err := c.Read(r.Context()) // answers pings while it reads
			if err != nil {
				return
			}
			got <- string(b)
		}
	}))
	defer hs.Close()

	conn := &stallConn{held: make(chan struct{}, 1), closed: make(chan struct{})}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		nc, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		conn.Conn = nc
		return conn, err
	}
	life, end := context.WithCancel(context.Background())
	defer end()
	ws, _, err := websocket.Dial(life, "ws"+strings.TrimPrefix(hs.URL, "http"), &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: dial}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ws.CloseRead(life) // reads pongs

	w := &wire{life: life, ws: ws, wsEvery: 10 * time.Millisecond}
	conn.stall()
	w.setPing(0) // N41: no server ping, so WebSocket pings
	select {
	case <-conn.held:
	case <-time.After(5 * time.Second):
		t.Fatal("no WebSocket ping was written")
	}

	w.setPing(5) // a later frame advertises a ping: the pinger stops mid-write
	defer w.stopPing()
	select {
	case <-conn.closed:
		t.Fatal("stopping the WebSocket pinger closed the connection")
	case <-time.After(200 * time.Millisecond):
	}
	conn.release()

	wctx, cancel := context.WithTimeout(life, 5*time.Second)
	defer cancel()
	if err := ws.Write(wctx, websocket.MessageText, []byte("still here")); err != nil {
		t.Fatalf("write after the pinger stopped: %v", err)
	}
	select {
	case s := <-got:
		if s != "still here" {
			t.Fatalf("server got %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server got nothing")
	}
}

// TestN41_StoppedPingerSendsNoMore: a stop while a ping is in progress
// ends the pinger when that ping returns, even if a tick came meanwhile
// (found by the code review).
func TestN41_StoppedPingerSendsNoMore(t *testing.T) {
	for range 50 {
		stop := make(chan struct{})
		release := make(chan struct{})
		calls := make(chan struct{}, 10)
		ping := func(context.Context) error {
			calls <- struct{}{}
			<-release
			return nil
		}
		done := make(chan struct{})
		go func() {
			wsPing(context.Background(), stop, ping, time.Millisecond)
			close(done)
		}()
		<-calls
		time.Sleep(5 * time.Millisecond) // a tick comes while the ping runs
		close(stop)
		close(release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the pinger did not stop")
		}
		if n := len(calls); n != 0 {
			t.Fatalf("a stopped pinger sent %d more pings", n)
		}
	}
}
