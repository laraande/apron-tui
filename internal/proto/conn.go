package proto

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
)

// Transport carries whole frames (§1). The WebSocket implementation lives in
// internal/client; tests use an in-memory one.
type Transport interface {
	// ReadFrame returns the next frame. It returns an error when the
	// connection is lost or ctx ends.
	ReadFrame(ctx context.Context) ([]byte, error)
	// WriteFrame writes one frame. Conn never calls it concurrently.
	WriteFrame(ctx context.Context, frame []byte) error
	Close() error
}

// Handler receives the frames that are not replies. Conn calls it from the
// goroutine that runs Run, in arrival order (§1: clients apply frames in the
// order they arrive). A handler must not wait for a reply on the same Conn
// (Call, or Call.Wait): no reply is read while it runs. Hand the frame to
// another goroutine, such as the session loop, or use Start without Wait.
type Handler interface {
	// Notification receives every frame with a method, known or not.
	// Unknown methods are the handler's to ignore (§1); Mux does that.
	Notification(f Frame)
	// ConnError receives an error without an id (§1.1).
	ConnError(e *Error)
}

// ReplyHandler is an optional interface of a Handler. When the Handler has
// it, Conn also passes each resolved call to Reply, on the Run goroutine, in
// arrival order with the notifications. A client that applies state from
// results needs this order: a result includes the effect of every
// notification before it (§1), and a sign-in's notifications come after
// its auth result (§3.2.2). Waiters of the call are woken too, but in no
// particular order relative to later frames.
type ReplyHandler interface {
	Reply(call *Call)
}

var (
	// ErrClosed fails calls when the connection ends before their reply.
	ErrClosed = errors.New("proto: connection closed")
	// ErrIDInUse is returned when a pending request id is used again for
	// a different frame. A new operation needs a new id (§1.2).
	ErrIDInUse = errors.New("proto: request id in use by another operation")
	// ErrForgotten fails a call that Forget removed; a late reply to it
	// is dropped.
	ErrForgotten = errors.New("proto: call forgotten")
	// ErrInvalidReply fails a call whose reply fits no shape of §1.1.
	ErrInvalidReply = errors.New("proto: invalid reply")
)

// Conn matches replies to requests by id (§1.1) and passes every other frame
// to a Handler. It is safe for concurrent use.
type Conn struct {
	t   Transport
	h   Handler
	log *slog.Logger

	wmu sync.Mutex // serializes writes

	mu      sync.Mutex
	pending map[string]*Call
	closed  error // non-nil once the connection ended
}

// NewConn returns a Conn over t. log may be nil. Call Run to read frames.
func NewConn(t Transport, h Handler, log *slog.Logger) *Conn {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Conn{t: t, h: h, log: log, pending: make(map[string]*Call)}
}

// Call is one request waiting for its reply.
type Call struct {
	ID     string
	Method string

	frame  []byte
	writes int // times written, each owed a reply; guarded by Conn.mu
	done   chan struct{}
	result jsontext.Value
	err    error
}

// Done is closed when the call has its reply or has failed.
func (c *Call) Done() <-chan struct{} { return c.done }

// Result returns the reply once Done is closed. An error reply is returned
// as a *Error; use errors.As.
func (c *Call) Result() (jsontext.Value, error) {
	select {
	case <-c.done:
		return c.result, c.err
	default:
		return nil, errors.New("proto: call not done")
	}
}

// Wait waits for the reply or for ctx to end. When ctx ends the call stays
// pending; Conn.Call forgets it, a caller of Start decides.
func (c *Call) Wait(ctx context.Context) (jsontext.Value, error) {
	select {
	case <-c.done:
		return c.result, c.err
	case <-ctx.Done():
		select {
		case <-c.done: // the reply won the race
			return c.result, c.err
		default:
			return nil, ctx.Err()
		}
	}
}

// Start writes a request and returns its Call. With an empty id it makes a
// new random one. A retry passes the id of the earlier attempt with the same
// method and params (§1.2); while that attempt is pending, the same Call is
// returned and the frame is written again. The first reply resolves it; after
// an error reply a new call of the id waits for the other one (N198, resolve).
// The same id with a different frame is ErrIDInUse.
func (c *Conn) Start(ctx context.Context, id, method string, params any) (*Call, error) {
	if id == "" {
		id = NewRequestID()
	}
	frame, err := EncodeRequest(id, method, params)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	call, existing := c.pending[id]
	// §1.2: a retry keeps id, method, and params; encoding is
	// deterministic, so equal params give equal bytes.
	if existing && !bytes.Equal(call.frame, frame) {
		c.mu.Unlock()
		return nil, ErrIDInUse
	}
	if !existing {
		call = &Call{ID: id, Method: method, frame: frame, done: make(chan struct{})}
		// Registered before the write, so a reply that races it is matched.
		c.pending[id] = call
	}
	call.writes++
	c.mu.Unlock()

	if err := c.write(ctx, frame); err != nil {
		if !existing {
			c.mu.Lock()
			if c.pending[id] == call {
				delete(c.pending, id)
			}
			c.mu.Unlock()
		}
		return nil, err
	}
	return call, nil
}

// Call sends a request with a new id and waits for its result. When ctx
// ends first, the call is forgotten and a late reply is dropped.
func (c *Conn) Call(ctx context.Context, method string, params any) (jsontext.Value, error) {
	call, err := c.Start(ctx, "", method, params)
	if err != nil {
		return nil, err
	}
	res, err := call.Wait(ctx)
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		c.Forget(call.ID)
	}
	return res, err
}

// Forget fails a pending call with ErrForgotten. A later reply to its id is
// logged and dropped (docs/DESIGN.md §5.3).
func (c *Conn) Forget(id string) {
	c.mu.Lock()
	call := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if call != nil {
		call.finish(nil, ErrForgotten)
	}
}

// Notify writes a notification, such as ping (§1).
func (c *Conn) Notify(ctx context.Context, method string, params any) error {
	frame, err := EncodeNotification(method, params)
	if err != nil {
		return err
	}
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed != nil {
		return ErrClosed
	}
	return c.write(ctx, frame)
}

func (c *Conn) write(ctx context.Context, frame []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.t.WriteFrame(ctx, frame)
}

// Run reads frames until the transport fails or ctx ends, and returns that
// error. Pending calls then fail with ErrClosed.
func (c *Conn) Run(ctx context.Context) error {
	for {
		b, err := c.t.ReadFrame(ctx)
		if err != nil {
			c.shutdown(err)
			return err
		}
		c.dispatch(b)
	}
}

func (c *Conn) dispatch(b []byte) {
	f, err := DecodeFrame(b)
	if err != nil {
		var inv *InvalidFrameError
		errors.As(err, &inv)
		// A frame that names a pending request fails it, so the caller
		// does not wait for a reply that will not come.
		if inv != nil && inv.HasID && c.resolve(inv.ID, nil, fmt.Errorf("%w: %s", ErrInvalidReply, inv.Reason)) {
			c.log.Debug("invalid reply", "id", inv.ID, "reason", inv.Reason) // our own id
			return
		}
		c.log.Debug("dropped invalid frame", "size", len(b), "reason", err.Error())
		return
	}
	switch f.Kind {
	case KindNotification:
		c.h.Notification(f)
	case KindResponse:
		var err error
		if f.Error != nil {
			err = f.Error
		}
		if !c.resolve(f.ID, f.Result, err) {
			// Late (forgotten) or unknown. Never log the result: an auth
			// result carries a token.
			c.log.Debug("dropped reply to unknown id", "id", logID(f.ID), "id_len", len(f.ID))
		}
	case KindConnError:
		c.h.ConnError(f.Error)
	}
}

// logID shortens an id that the server may have chosen: it is not one of
// ours, so its length is not bounded.
func logID(id string) string {
	const max = 40
	if len(id) <= max {
		return id
	}
	return strings.ToValidUTF8(id[:max], "") + "…"
}

// resolve ends the pending call id with its reply. After a result nothing
// more is expected; an error answers one write only, so while the request
// was written more often a new call waits for the next reply (§1.1, §1.2;
// N198).
func (c *Conn) resolve(id string, result jsontext.Value, err error) bool {
	c.mu.Lock()
	call := c.pending[id]
	delete(c.pending, id)
	if call != nil && err != nil && call.writes > 1 {
		c.pending[id] = &Call{ID: id, Method: call.Method, frame: call.frame, writes: call.writes - 1, done: make(chan struct{})}
	}
	c.mu.Unlock()
	if call == nil {
		return false
	}
	call.finish(result, err)
	if rh, ok := c.h.(ReplyHandler); ok {
		rh.Reply(call)
	}
	return true
}

func (c *Call) finish(result jsontext.Value, err error) {
	c.result, c.err = result, err
	close(c.done)
}

func (c *Conn) shutdown(cause error) {
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return
	}
	c.closed = cause
	calls := c.pending
	c.pending = make(map[string]*Call)
	c.mu.Unlock()
	err := ErrClosed
	if !errors.Is(cause, ErrClosed) {
		err = fmt.Errorf("%w: %w", ErrClosed, cause)
	}
	for _, call := range calls {
		call.finish(nil, err)
	}
}

// Close closes the transport and fails pending calls with ErrClosed.
func (c *Conn) Close() error {
	c.shutdown(ErrClosed)
	return c.t.Close()
}
