package client

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// dialBareAsync dials in a goroutine, so the test can play the server.
func dialBareAsync(t *testing.T, cfg Config) <-chan struct {
	b   *Bare
	err error
} {
	ch := make(chan struct {
		b   *Bare
		err error
	}, 1)
	go func() {
		b, err := DialBare(t.Context(), cfg)
		ch <- struct {
			b   *Bare
			err error
		}{b, err}
	}()
	return ch
}

func TestBareBeginFinish(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL, Agent: "apron-tui/test"})
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn","token"],"title":"T"}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	b := r.b
	defer b.Close()
	if b.Server().Title != "T" {
		t.Errorf("server %+v", b.Server())
	}
	done := make(chan proto.AuthResult, 1)
	go func() {
		ar, err := b.Auth(t.Context(), proto.Auth{Scheme: "webauthn", Action: "login", Step: "begin"})
		if err != nil {
			t.Error(err)
		}
		done <- ar
	}()
	f := c.Expect("auth")
	if !strings.Contains(string(f.Params), `"agent":"apron-tui/test"`) || !strings.Contains(string(f.Params), `"step":"begin"`) {
		t.Errorf("begin %s", f.Params)
	}
	// A later server frame replaces the earlier one (§3.1).
	c.SendServer(`{"apron":10,"auth":["webauthn","token"],"title":"T2"}`)
	c.Reply(f.ID, `{"challenge_id":"x","external":{"url":"https://chat.example/passkey","issuer":"https://chat.example"}}`)
	ar := <-done
	ext, ok := External(ar)
	if !ok || ext.URL != "https://chat.example/passkey" || ext.Issuer != "https://chat.example" {
		t.Errorf("External = %+v, %v", ext, ok)
	}
	if b.Server().Title != "T2" {
		t.Errorf("later server frame not kept: %+v", b.Server())
	}

	go func() {
		_, err := b.Auth(t.Context(), proto.Auth{Scheme: "webauthn", Step: "finish", Code: "C"})
		var pe *proto.Error
		if !errors.As(err, &pe) || pe.Code != proto.CodeDenied {
			t.Errorf("denied: %v", err)
		}
		close(done)
	}()
	f = c.Expect("auth")
	c.ReplyError(f.ID, -32001, "expired code")
	<-done
}

func TestExternal(t *testing.T) {
	for raw, ok := range map[string]bool{
		``:                                 false,
		`null`:                             false,
		`"https://x"`:                      false,
		`{}`:                               false,
		`{"url":""}`:                       false,
		`{"url":"https://x/p"}`:            true,
		`{"url":"https://x/p","issuer":1}`: false,
	} {
		_, got := External(proto.AuthResult{External: []byte(raw)})
		if got != ok {
			t.Errorf("External(%s) = %v, want %v", raw, got, ok)
		}
	}
}

// S-L3: a bare connection holds no account.
func TestBareRefusesCredentials(t *testing.T) {
	creds := auth.Ephemeral("ws://127.0.0.1:1/", auth.Account{Scheme: "token", Token: "x"})
	if _, err := DialBare(t.Context(), Config{Address: "ws://127.0.0.1:1/", Credentials: creds}); err == nil {
		t.Fatal("a bare connection took credentials")
	}
	if _, err := DialBare(t.Context(), Config{Address: "ws://chat.example/"}); err == nil {
		t.Fatal("ws:// to another host without --insecure")
	}
}

func TestBareNotAServer(t *testing.T) {
	for name, first := range map[string]string{
		"message first": `{"method":"message","params":{}}`,
		"bad server":    `{"method":"server","params":{"apron":"x"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			ch := dialBareAsync(t, Config{Address: srv.URL})
			c := srv.Accept()
			c.Send(first)
			r := <-ch
			var de *DialError
			if !errors.As(r.err, &de) || !strings.Contains(de.Reason, "not an Apron server") {
				t.Errorf("err %v", r.err)
			}
		})
	}
}

// N43: an id-less error before the server frame is not "not an Apron
// server": the dial waits on, and when the connection ends, the error says
// the server's notice and its retry_after, clamped.
func TestN43_BareCapacityErrorThenClose(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	c := srv.Accept()
	c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`)
	c.Close()
	r := <-ch
	var de *DialError
	if !errors.As(r.err, &de) || de.Reason != "Server at capacity" || de.RetryAfter != 30*time.Second {
		t.Errorf("err %#v", r.err)
	}
}

// N43: an id-less error, then the server frame: the dial goes on, and the
// notice is kept; a connection that then ends says it.
func TestN43_BareNoticeThenServer(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	c := srv.Accept()
	c.Send(`{"error":{"code":-32001,"message":"slow down"}}`)
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.b.Close()
	if n := r.b.Notice(); n == nil || n.Message != "slow down" {
		t.Errorf("notice %v", n)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := r.b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	c.Expect("auth")
	c.Close()
	if err := <-errc; !errors.Is(err, ErrLost) || !strings.Contains(err.Error(), "slow down") {
		t.Errorf("Auth: %v", err)
	}
}

// Only a connection that ended is ErrLost, so only then is a request sent
// again: an invalid reply is not, nor is the caller's ctx ending. A Close
// from another goroutine is ErrLost, not a cancel.
func TestBareAuthErrors(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.b.Close()

	errc := make(chan error, 1)
	go func() {
		_, err := r.b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	f := c.Expect("auth")
	c.Send(`{"id":"` + f.ID + `"}`)
	if err := <-errc; err == nil || errors.Is(err, ErrLost) || !strings.Contains(err.Error(), "invalid reply") {
		t.Errorf("invalid reply: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		_, err := r.b.Auth(ctx, proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	c.Expect("auth")
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) || errors.Is(err, ErrLost) {
		t.Errorf("cancelled: %v", err)
	}

	go func() {
		_, err := r.b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	c.Expect("auth")
	r.b.Close()
	if err := <-errc; !errors.Is(err, ErrLost) {
		t.Errorf("closed: %v", err)
	}
}

// §3.1: a later server frame with another ping restarts the pings with its
// interval, and the silence check follows it.
func TestBareLaterServerFrameChangesPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		ch := dialBareAsync(t, Config{Address: srv.URL, DialContext: srv.Dial})
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["webauthn"]}`) // no ping: WebSocket pings
		r := <-ch
		if r.err != nil {
			t.Fatal(r.err)
		}
		defer r.b.Close()
		c.SendServer(`{"apron":10,"auth":["webauthn"],"ping":10}`)
		if f, ok := c.Next(); !ok || f.Method != "ping" {
			t.Fatalf("got %s", f.Raw)
		}
		start := time.Now()
		if f, ok := c.Next(); !ok || f.Method != "ping" || time.Since(start) != 10*time.Second {
			t.Errorf("second ping %s after %v", f.Raw, time.Since(start))
		}
		time.Sleep(31 * time.Second) // 2 × 10 s + 10 s
		if !r.b.Silent() {
			t.Error("the silence check kept the 30 s interval")
		}
	})
}

func TestBareServerCloses(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	srv.Accept().Close()
	if r := <-ch; r.err == nil {
		t.Fatal("no error")
	}
}

func TestBareLost(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.b.Close()
	c.Close()
	select {
	case <-r.b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	if _, err := r.b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"}); !errors.Is(err, ErrLost) {
		t.Errorf("Auth after loss: %v", err)
	}
	r.b.Close() // twice is fine
	var nilBare *Bare
	nilBare.Close()
}

// Pings go on while the user is in the browser (docs/DESIGN.md §7.3 step 7),
// and an auth without a reply times out.
func TestBarePingsAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		ch := dialBareAsync(t, Config{Address: srv.URL, DialContext: srv.Dial})
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["webauthn"],"ping":20}`)
		r := <-ch
		if r.err != nil {
			t.Fatal(r.err)
		}
		defer r.b.Close()
		for range 3 {
			if f, ok := c.Next(); !ok || f.Method != "ping" {
				t.Fatalf("got %s", f.Raw)
			}
		}
		errc := make(chan error, 1)
		go func() {
			_, err := r.b.Auth(context.Background(), proto.Auth{Scheme: "webauthn"})
			errc <- err
		}()
		c.Expect("auth")
		if err := <-errc; err == nil || !strings.Contains(err.Error(), "no reply") {
			t.Errorf("Auth: %v", err)
		}
	})
}

func TestBareServerTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		ch := dialBareAsync(t, Config{Address: srv.URL, DialContext: srv.Dial})
		srv.Accept()
		r := <-ch
		var de *DialError
		if !errors.As(r.err, &de) || !strings.Contains(de.Reason, "no Apron server answered") {
			t.Errorf("err %v", r.err)
		}
	})
}

// Two server frames back to back: the later one holds (§3.1), whatever the
// order in which the dial and the read loop run.
func TestBareServerFrameOrder(t *testing.T) {
	for range 50 {
		srv := fakeserver.Start(t)
		ch := dialBareAsync(t, Config{Address: srv.URL})
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["webauthn"],"title":"one"}`)
		c.SendServer(`{"apron":10,"auth":["webauthn"],"title":"two"}`)
		r := <-ch
		if r.err != nil {
			t.Fatal(r.err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for r.b.Server().Title != "two" && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := r.b.Server().Title; got != "two" {
			t.Fatalf("title %q", got)
		}
		r.b.Close()
	}
}

// docs/DESIGN.md §7.3 step 9: a connection that heard nothing for 2 × the
// ping interval + 10 s is silent; any frame makes it alive again.
func TestBareSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		ch := dialBareAsync(t, Config{Address: srv.URL, DialContext: srv.Dial})
		c := srv.Accept()
		c.SendServer(`{"apron":10,"auth":["webauthn"],"ping":5}`)
		r := <-ch
		if r.err != nil {
			t.Fatal(r.err)
		}
		defer r.b.Close()
		time.Sleep(19 * time.Second)
		if r.b.Silent() {
			t.Error("silent after 19 s")
		}
		c.SendServer(`{"apron":10,"auth":["webauthn"],"ping":5}`)
		synctest.Wait()
		time.Sleep(19 * time.Second)
		if r.b.Silent() {
			t.Error("a frame did not count")
		}
		time.Sleep(2 * time.Second)
		if !r.b.Silent() {
			t.Error("not silent after 21 s")
		}
	})
}

// gateConn passes writes through; once armed, the next write is sent and
// then held until release, as when a cancel comes after the frame left but
// before the write returned. closed is closed when the connection is.
type gateConn struct {
	net.Conn
	armed   atomic.Bool
	sent    chan struct{}
	release chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (g *gateConn) Write(p []byte) (int, error) {
	n, err := g.Conn.Write(p)
	if g.armed.CompareAndSwap(true, false) {
		close(g.sent)
		<-g.release
	}
	return n, err
}

func (g *gateConn) Close() error {
	g.once.Do(func() { close(g.closed) })
	return g.Conn.Close()
}

// gatedBare dials a Bare through a gateConn and plays the server frame.
func gatedBare(t *testing.T) (*Bare, *fakeserver.Conn, *gateConn) {
	t.Helper()
	srv := fakeserver.Start(t)
	g := &gateConn{sent: make(chan struct{}), release: make(chan struct{}), closed: make(chan struct{})}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, network, addr)
		g.Conn = c
		return g, err
	}
	ch := dialBareAsync(t, Config{Address: srv.URL, DialContext: dial})
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	t.Cleanup(r.b.Close)
	return r.b, c, g
}

// The caller's ctx ending while the auth frame is written returns at once,
// also when the write is stuck, and never closes the connection: the
// websocket library closes it when the ctx of a write ends before the
// write returns, also after the frame was sent.
func TestBareAuthCancelKeepsConnection(t *testing.T) {
	b, c, g := gatedBare(t)
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	g.armed.Store(true)
	go func() {
		_, err := b.Auth(ctx, proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	<-g.sent
	c.Expect("auth")
	cancel()
	// The write is still held: the cancel must not wait for it.
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Auth waited for the write after its ctx ended")
	}
	select {
	case <-g.closed:
		t.Error("a cancel after the frame was sent closed the connection")
	case <-time.After(time.Second):
	}
	close(g.release)
	select {
	case <-b.Done():
		t.Error("the connection ended after the write returned")
	case <-g.closed:
		t.Error("the connection was closed after the write returned")
	case <-time.After(200 * time.Millisecond):
	}
}

// A Close while the auth frame is written is ErrLost, as any lost
// connection: not the caller's cancel, and not a raw write error.
func TestBareAuthCloseWhileWriting(t *testing.T) {
	b, c, g := gatedBare(t)
	errc := make(chan error, 1)
	g.armed.Store(true)
	go func() {
		_, err := b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	<-g.sent
	c.Expect("auth")
	go b.Close()
	<-g.closed
	close(g.release)
	if err := <-errc; !errors.Is(err, ErrLost) {
		t.Errorf("closed while writing: %v", err)
	}
}

// A caller whose ctx already ended sends nothing, and the connection stays.
func TestBareAuthEndedCtxSendsNothing(t *testing.T) {
	srv := fakeserver.Start(t)
	ch := dialBareAsync(t, Config{Address: srv.URL})
	c := srv.Accept()
	c.SendServer(`{"apron":10,"auth":["webauthn"]}`)
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.b.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.b.Auth(ctx, proto.Auth{Scheme: "webauthn"}); !errors.Is(err, context.Canceled) {
		t.Errorf("ended ctx: %v", err)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := r.b.Auth(t.Context(), proto.Auth{Scheme: "webauthn", Agent: "second"})
		errc <- err
	}()
	f := c.Expect("auth")
	if !strings.Contains(string(f.Raw), "second") {
		t.Errorf("first frame after the ended ctx: %s", f.Raw)
	}
	c.Reply(f.ID, `{"you":{"user_id":"u1"}}`)
	if err := <-errc; err != nil {
		t.Errorf("the next auth: %v", err)
	}
}

// A request that cannot be encoded is its own error, not ErrLost: nothing
// was sent, and the connection stays.
func TestBareAuthUnencodable(t *testing.T) {
	b, c, _ := gatedBare(t)
	if _, err := b.Auth(t.Context(), proto.Auth{Scheme: "webauthn", Code: "\xff"}); err == nil || errors.Is(err, ErrLost) || errors.Is(err, ErrNoReply) {
		t.Errorf("unencodable: %v", err)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := b.Auth(t.Context(), proto.Auth{Scheme: "webauthn"})
		errc <- err
	}()
	f := c.Expect("auth")
	c.Reply(f.ID, `{"you":{"user_id":"u1"}}`)
	if err := <-errc; err != nil {
		t.Errorf("the next auth: %v", err)
	}
}
