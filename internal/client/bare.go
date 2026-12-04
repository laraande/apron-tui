package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
)

// ErrLost is returned by Bare.Auth when the connection ended before the
// reply.
var ErrLost = errors.New("connection lost")

// Bare is a connection for a sign-in through a page (docs/DESIGN.md §7.3):
// the dial, the server frame, and pings, and the auth requests that the
// caller sends, nothing else. It is not a Session: it never signs in by
// itself, so a finish is never sent on a connection that is signed in to an
// account, which would add the identity to that account (§4.12.4; S-L3).
type Bare struct {
	conn   *proto.Conn
	ctx    context.Context // the connection's life: writes are bounded by it
	cancel context.CancelFunc
	done   chan struct{} // closed when the connection is lost or closed
	runErr error         // why it was lost; read after done is closed
	agent  string
	closed sync.Once

	last   atomic.Int64 // when a frame or pong last arrived, Unix ns
	silent atomic.Int64 // the silence that counts as dead, ns
	pings  chan float64 // the ping of a later server frame (§3.1)

	mu     sync.Mutex
	server proto.Server
	notice *proto.Error // the latest id-less error (N43)
}

// bareHandler hands the server frames of a Bare to it.
type bareHandler struct {
	first chan<- proto.Frame // the first frame, whatever it is
	once  *sync.Once
	b     *Bare
}

func (h bareHandler) Notification(f proto.Frame) {
	// Every server frame is kept here, the first one too, in the order
	// they arrive: a later one fully replaces the earlier one (§3.1).
	ok := false
	var srv proto.Server
	if f.Method == proto.MethodServer {
		var err error
		srv, err = proto.DecodeParams[proto.Server](f)
		if ok = err == nil; ok {
			h.b.mu.Lock()
			h.b.server = srv
			h.b.mu.Unlock()
		}
	}
	first := false
	h.once.Do(func() { h.first <- f; first = true })
	if ok && !first {
		// The ping goroutine takes the latest interval; an older one
		// still queued is replaced.
		select {
		case <-h.b.pings:
		default:
		}
		h.b.pings <- srv.Ping
	}
}

// ConnError keeps an id-less error (§1.1). N43: also before the server
// frame it is not "not an Apron server": the wait goes on, and a
// connection that then ends reports it.
func (h bareHandler) ConnError(e *proto.Error) {
	h.b.mu.Lock()
	h.b.notice = e
	h.b.mu.Unlock()
}

// Notice is the latest id-less error of the server (§1.1), or nil.
func (b *Bare) Notice() *proto.Error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.notice
}

// ended is the error of a connection that ended: the server's notice, if
// it sent one (N43).
func (b *Bare) ended(reason string) *DialError {
	de := &DialError{Reason: reason}
	if n := b.Notice(); n != nil {
		de.Reason = n.Message
		if n.Code == proto.CodeRetryAfter {
			d, _ := n.RetryAfter()
			de.RetryAfter = ClampRetryAfter(d)
		}
	}
	return de
}

// DialBare connects and waits for the server frame (docs/DESIGN.md §5.2
// steps 1–3). cfg.Credentials must be nil: a bare connection holds no
// account (S-L3). cfg.Name is not used. Close it when done.
func DialBare(ctx context.Context, cfg Config) (*Bare, error) {
	if cfg.Credentials != nil {
		return nil, errors.New("client: a bare connection takes no credentials")
	}
	if _, err := checkAddress(cfg.Address, cfg.Insecure); err != nil {
		return nil, err
	}
	b := &Bare{done: make(chan struct{}), agent: cfg.Agent, pings: make(chan float64, 1)}
	b.alive()
	ws, err := dial(ctx, &cfg, b.alive)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithCancel(context.Background())
	b.ctx, b.cancel = rctx, cancel
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	first := make(chan proto.Frame, 1)
	tr := &wsTransport{c: ws, frames: cfg.Frames, onRead: b.alive}
	b.conn = proto.NewConn(tr, bareHandler{first: first, once: &sync.Once{}, b: b}, cfg.Log)
	go func() {
		b.runErr = b.conn.Run(rctx)
		if rctx.Err() == nil {
			// docs/DESIGN.md §9.6: how the connection ended, for --debug.
			attrs := []any{"conn_state", "disconnected", "reason", lostReason(b.runErr, nil), "err", fmt.Sprint(b.runErr)}
			var ce websocket.CloseError
			if errors.As(b.runErr, &ce) {
				attrs = append(attrs, "close_code", int(ce.Code), "close_reason", ce.Reason)
			}
			if n := b.last.Load(); n != 0 {
				attrs = append(attrs, "since_last_frame", time.Since(time.Unix(0, n)).Round(time.Millisecond).String())
			}
			log.Info("connection ended", attrs...)
		}
		close(b.done)
	}()

	wait := time.NewTimer(ServerTimeout)
	defer wait.Stop()
	var f proto.Frame
	select {
	case f = <-first:
	case <-b.done:
		b.Close()
		return nil, b.ended(lostReason(b.runErr, nil))
	case <-wait.C:
		b.Close()
		return nil, &DialError{Reason: fmt.Sprintf("no Apron server answered within %d s", int(ServerTimeout/time.Second))}
	case <-ctx.Done():
		b.Close()
		return nil, ctx.Err()
	}
	srv, err := proto.DecodeParams[proto.Server](f)
	if f.Method != proto.MethodServer || err != nil {
		b.Close()
		return nil, &DialError{Reason: "this is not an Apron server (unexpected first frame)"}
	}
	b.setSilent(srv.Ping)
	go b.pingLoop(rctx, ws, srv.Ping)
	return b, nil
}

// setSilent sets the silence check of a Session (docs/DESIGN.md §5.2 step
// 3): 2 × the ping interval + 10 s.
func (b *Bare) setSilent(sec float64) {
	interval := WSPingInterval
	if sec > 0 && !math.IsNaN(sec) {
		interval = clampPing(sec)
	}
	b.silent.Store(int64(2*interval + 10*time.Second))
}

// pingLoop pings with the interval of the latest server frame: a later
// frame restarts the pings, as a Session's applyServer does.
func (b *Bare) pingLoop(ctx context.Context, ws *websocket.Conn, sec float64) {
	for {
		pctx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func(sec float64) {
			defer close(done)
			b.ping(pctx, ws, sec)
		}(sec)
		select {
		case <-ctx.Done():
			stop()
			<-done
			return
		case next := <-b.pings:
			stop()
			<-done
			sec = next
			b.setSilent(sec)
		}
	}
}

func (b *Bare) alive() { b.last.Store(time.Now().UnixNano()) }

// Silent reports a connection that has not heard from the server for
// longer than a Session allows: it may be dead without having been closed
// (a NAT or Wi-Fi drop while the user was in the browser), so a finish is
// better sent on a new connection (docs/DESIGN.md §7.3 step 9).
func (b *Bare) Silent() bool {
	return time.Since(time.Unix(0, b.last.Load())) > time.Duration(b.silent.Load())
}

// ping keeps the connection alive while the user is in the browser
// (docs/DESIGN.md §7.3 step 7): the server's ping (§1), or WebSocket pings
// when it advertises none (N41).
func (b *Bare) ping(ctx context.Context, ws *websocket.Conn, sec float64) {
	if sec <= 0 || math.IsNaN(sec) {
		wsPing(ctx, ws)
		return
	}
	t := time.NewTicker(clampPing(sec))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			wctx, cancel := context.WithTimeout(ctx, ReadTimeout)
			b.conn.Notify(wctx, proto.MethodPing, nil)
			cancel()
		}
	}
}

// Server is the latest server frame.
func (b *Bare) Server() proto.Server {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.server
}

// Done is closed when the connection is lost or closed.
func (b *Bare) Done() <-chan struct{} { return b.done }

// ErrNoReply: an auth request got no reply within ReadTimeout. Whether
// the server acted on it is unknown.
var ErrNoReply = errors.New("no reply to sign-in from the server")

// Auth sends an auth request and waits for its result, at most ReadTimeout.
// The agent of the connection's config is added. An error reply is a
// *proto.Error; a connection that ended, also by Close or while the request
// was written, is ErrLost (with the server's notice, N43), and only then
// may the request be sent again on a new connection. ctx ending returns its
// error at once and leaves the connection open, but the server may have
// acted on the request: close the Bare, never send another auth on it
// (S-L3: it may now be signed in).
func (b *Bare) Auth(ctx context.Context, req proto.Auth) (proto.AuthResult, error) {
	if req.Agent == "" {
		req.Agent = b.agent
	}
	if err := ctx.Err(); err != nil {
		return proto.AuthResult{}, err // nothing is sent for a caller that left
	}
	// A request that cannot be encoded (such as a pasted code that is not
	// UTF-8) fails here as itself: past this point a failed Start is a lost
	// connection.
	if _, err := proto.EncodeRequest("0", proto.MethodAuth, req); err != nil {
		return proto.AuthResult{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	// The write is bounded by the connection, not by ctx, as in Session:
	// the websocket library closes the connection when the ctx of a write
	// ends before the write returns, also after the frame was sent. It
	// runs apart, so ctx still ends the wait at once, also for a write
	// that is stuck.
	type started struct {
		call     *proto.Call
		err      error
		timedOut bool
	}
	sc := make(chan started, 1)
	go func() {
		wctx, wcancel := context.WithTimeout(b.ctx, ReadTimeout)
		defer wcancel()
		call, err := b.conn.Start(wctx, "", proto.MethodAuth, req)
		sc <- started{call, err, err != nil && errors.Is(wctx.Err(), context.DeadlineExceeded)}
	}()
	var st started
	select {
	case st = <-sc:
	case <-ctx.Done():
		go func() {
			if st := <-sc; st.err == nil {
				b.conn.Forget(st.call.ID) // a late reply is dropped
			}
		}()
		return proto.AuthResult{}, ctx.Err()
	}
	switch {
	case st.timedOut:
		return proto.AuthResult{}, ErrNoReply
	case st.err != nil:
		// The write failed: the connection is gone (Close, a reset); the
		// websocket library closes it on any failed write.
		return proto.AuthResult{}, b.lost()
	}
	res, err := st.call.Wait(cctx)
	if cctx.Err() != nil && errors.Is(err, cctx.Err()) {
		b.conn.Forget(st.call.ID)
	}
	if err != nil {
		var pe *proto.Error
		switch {
		case errors.As(err, &pe):
			return proto.AuthResult{}, pe
		case ctx.Err() != nil:
			return proto.AuthResult{}, ctx.Err()
		case cctx.Err() != nil:
			return proto.AuthResult{}, ErrNoReply
		case errors.Is(err, proto.ErrClosed):
			return proto.AuthResult{}, b.lost()
		case errors.Is(err, proto.ErrInvalidReply):
			return proto.AuthResult{}, errors.New("invalid reply to sign-in")
		}
		return proto.AuthResult{}, err
	}
	ar, err := proto.DecodeResult[proto.AuthResult](res)
	if err != nil {
		return proto.AuthResult{}, errors.New("invalid reply to sign-in")
	}
	return ar, nil
}

// lost is ErrLost, with the server's notice when it sent one (N43).
func (b *Bare) lost() error {
	if n := b.Notice(); n != nil {
		return fmt.Errorf("%w: %s", ErrLost, n.Message)
	}
	return ErrLost
}

// External reads the external object of a begin result (§4.12.1). ok is
// false when it is absent or not an object with a url.
func External(ar proto.AuthResult) (ext auth.External, ok bool) {
	if ar.External.Kind() != '{' || proto.Unmarshal(ar.External, &ext) != nil || ext.URL == "" {
		return auth.External{}, false
	}
	return ext, true
}

// Close ends the connection. It may be called more than once, and on nil.
func (b *Bare) Close() {
	if b == nil {
		return
	}
	b.closed.Do(func() {
		b.cancel()
		b.conn.Close()
		<-b.done
	})
}
