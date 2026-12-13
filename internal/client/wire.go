package client

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/proto"
)

// wire is the connection under a Session and a Bare: the writes, the pings,
// the silence check, and how a failure is named. Each type keeps its own
// reaction: a Session ends a silent connection, a Bare reports Silent and
// login decides (docs/DESIGN.md §7.3 step 9).
//
// It holds no credentials and never sends auth: the only frames it writes
// by itself are pings. Sign-in stays with each type, so a Bare never signs
// in by itself (S-L3); keep it that way.
//
// Embedded in a loop or a Bare. heard runs on the read goroutine and
// silent and lastPingErr from any goroutine; the ping methods belong to
// one goroutine at a time (the Session's loop, or a Bare's pingLoop).
type wire struct {
	conn *proto.Conn
	ws   *websocket.Conn
	// life is the connection's life: every write is bounded by it and by
	// ReadTimeout, never by a request's context.
	life context.Context

	// base is when open ran: last counts from it on the monotonic clock,
	// so a step of the wall clock (NTP on a Pi soon after boot) neither
	// ends a healthy connection nor hides a dead one (found by the code
	// review). Set before the read goroutine starts.
	base time.Time
	// last is when a frame or pong last arrived, as time since base
	// (never 0); 0: none.
	last  atomic.Int64
	limit atomic.Int64 // the silence that counts as dead, ns; 0 before setPing

	// failedPing is a ping write that failed since the last good one; nil
	// when none.
	failedPing atomic.Pointer[pingFailure]

	tick   *time.Ticker  // the server's ping; nil when none runs
	stopWS chan struct{} // closed to stop the WebSocket pinger; nil when none runs
	// wsEvery is the WebSocket ping interval; 0 means WSPingInterval
	// (tests shorten it).
	wsEvery time.Duration
}

type pingFailure struct{ err error }

// open starts the wire on a dialed WebSocket. heard must already be the
// dial's pong callback. life bounds every write.
func (w *wire) open(life context.Context, ws *websocket.Conn, frames func(dir string, frame []byte), h proto.Handler, log *slog.Logger) {
	w.life, w.ws, w.base = life, ws, time.Now()
	w.heard() // the silence check starts at the open, never from "never heard"
	tr := &wsTransport{c: ws, frames: frames, onRead: w.heard}
	w.conn = proto.NewConn(tr, h, log)
}

// writeCtx bounds one write by the connection and ReadTimeout, so a server
// that stops reading cannot block the writer forever. It is never a
// request's context: the websocket library closes the connection when the
// context of a write ends before the write returns, also after the frame
// was sent (#53).
func (w *wire) writeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(w.life, ReadTimeout)
}

// errWrite is a write that failed. Its text is the library's; timedOut
// says the write ran into writeCtx's deadline, so the server may still be
// reading. Any failed write closes the connection (the websocket library
// does), so either way the connection is going.
type errWrite struct {
	err      error
	timedOut bool
}

func (e *errWrite) Error() string { return e.err.Error() }
func (e *errWrite) Unwrap() error { return e.err }

// writeTimedOut reports a request or notification whose write ran into
// writeCtx's deadline.
func writeTimedOut(err error) bool {
	var we *errWrite
	return errors.As(err, &we) && we.timedOut
}

// request writes a request (proto.Conn.Start) bounded by writeCtx. A
// failed write is an *errWrite.
func (w *wire) request(id, method string, params any) (*proto.Call, error) {
	wctx, cancel := w.writeCtx()
	defer cancel()
	call, err := w.conn.Start(wctx, id, method, params)
	return call, w.writeErr(wctx, err)
}

// notify writes a notification (proto.Conn.Notify) bounded by writeCtx. A
// failed write is an *errWrite.
func (w *wire) notify(method string, params any) error {
	wctx, cancel := w.writeCtx()
	defer cancel()
	return w.writeErr(wctx, w.conn.Notify(wctx, method, params))
}

func (w *wire) writeErr(wctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	return &errWrite{err: err, timedOut: errors.Is(wctx.Err(), context.DeadlineExceeded)}
}

// heard notes a frame or pong from the server.
func (w *wire) heard() {
	if !w.base.IsZero() { // a pong can come only after open
		w.last.Store(max(int64(time.Since(w.base)), 1))
	}
}

// lastHeard is when the server was last heard; zero when never.
func (w *wire) lastHeard() time.Time {
	if n := w.last.Load(); n != 0 {
		return w.base.Add(time.Duration(n))
	}
	return time.Time{}
}

// deadIn is how long the connection may still stay silent before it counts
// as dead (docs/DESIGN.md §5.2 step 3); 0 or less: it is dead.
func (w *wire) deadIn() time.Duration {
	return time.Duration(w.limit.Load()) - time.Since(w.lastHeard())
}

// deadCheck is the check when a dead timer fires at now, armed at armed.
// It waits on (wait > 0) while the connection may still be alive: for the
// rest of the limit after the last frame or pong; or, when one came after
// the timer was armed but the limit has passed all the same (the loop was
// busy, as with a slow consumer of Events, and sent no pings meanwhile),
// for a whole limit from now. Otherwise the connection is dead.
func (w *wire) deadCheck(armed, now time.Time) (wait time.Duration, dead bool) {
	limit := time.Duration(w.limit.Load())
	last := w.lastHeard()
	if left := limit - now.Sub(last); left > 0 {
		return left, false
	}
	if last.After(armed) {
		return limit, false
	}
	return 0, true
}

// silent reports a connection that has not heard from the server for as
// long as the check of docs/DESIGN.md §5.2 step 3 allows.
func (w *wire) silent() bool { return w.deadIn() <= 0 }

// setPing (re)starts the pings and the silence check for the ping of a
// server frame, in seconds (docs/DESIGN.md §5.2 step 3, §5.6): every
// interval, and dead after 2 × the interval + 10 s of silence. N41: ping 0
// (or less) reads as no ping; WebSocket pings every WSPingInterval then
// only provoke traffic, and any frame or pong keeps the connection alive.
func (w *wire) setPing(sec float64) {
	w.stopPing()
	interval := WSPingInterval
	if sec > 0 && !math.IsNaN(sec) {
		interval = clampPing(sec)
		w.tick = time.NewTicker(interval)
	} else {
		w.stopWS = make(chan struct{})
		every := w.wsEvery
		if every <= 0 {
			every = WSPingInterval
		}
		go wsPing(w.life, w.stopWS, w.ws.Ping, every)
	}
	w.limit.Store(int64(2*interval + 10*time.Second))
}

// pingTick fires when a ping is due; nil (never) while the WebSocket pinger
// runs or before setPing.
func (w *wire) pingTick() <-chan time.Time {
	if w.tick == nil {
		return nil
	}
	return w.tick.C
}

// sendPing writes the server's ping, exactly {"method":"ping"} (§1). A
// failed write shows up as a lost connection; it is kept for lostReason.
func (w *wire) sendPing() error {
	err := w.notify(proto.MethodPing, nil)
	if err != nil {
		w.failedPing.Store(&pingFailure{err})
	} else {
		w.failedPing.Store(nil)
	}
	return err
}

// stopPing stops the pings that setPing started.
func (w *wire) stopPing() {
	if w.tick != nil {
		w.tick.Stop()
		w.tick = nil
	}
	if w.stopWS != nil {
		close(w.stopWS)
		w.stopWS = nil
	}
}

// lastPingErr is a ping write that failed since the last good one, or nil.
func (w *wire) lastPingErr() error {
	if p := w.failedPing.Load(); p != nil {
		return p.err
	}
	return nil
}

// lostReason says why the connection ended, and its short form, for an
// error of its read (lostReason, with the last failed ping).
func (w *wire) lostReason(err error) (reason, brief string) {
	return lostReason(err, w.lastPingErr())
}

// wsPing sends WebSocket pings while the server advertises no ping. The
// pong is seen by the read loop (OnPongReceived); a ping that gets none is
// left to the dead timer.
//
// stop only ends the loop between pings. A ping's context is the
// connection's life with WSPingInterval, never stop: the websocket library
// closes the connection when the context of a write ends before the write
// returns (#53), so a stop that a later server frame sends (setPing) must
// not reach a ping write in progress. The ping as a whole (write and pong
// wait) is bounded by WSPingInterval; the library also caps the write at
// 5 s. So a stopped pinger may live up to WSPingInterval, finishing the
// ping it is in, and may overlap a pinger that a later setPing(0)
// starts; it sends no more pings.
func wsPing(life context.Context, stop <-chan struct{}, ping func(context.Context) error, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-life.Done():
			return
		case <-t.C:
		}
		select { // a tick that came during the last ping must not win over stop
		case <-stop:
			return
		default:
		}
		pctx, cancel := context.WithTimeout(life, WSPingInterval)
		_ = ping(pctx) // errors are left to the read loop and the dead timer
		cancel()
	}
}

func clampPing(sec float64) time.Duration {
	if sec >= MaxPing.Seconds() {
		return MaxPing
	}
	return max(time.Duration(sec*float64(time.Second)), MinPing)
}

// lostReason says why a connection ended: with the close code, so that a
// planned restart (1001, 1012) can be told from a drop, or with what
// happened to the socket. pingErr is a ping write that failed since the
// last good one: when a write times out, the WebSocket library closes the
// socket itself, and the read then fails with net.ErrClosed, which says
// nothing. A close reason is server text: sanitize it before display, as
// every Reason.
//
// brief is the short form the status bar shows (StateChanged.Brief, slice
// M2.4d): what reason holds in its parentheses, such as `1012 service
// restart: "deploy"` or `reset`; reason itself when it has none
// (`connection lost`).
func lostReason(err, pingErr error) (reason, brief string) {
	var ce websocket.CloseError
	switch {
	case errors.Is(err, websocket.ErrMessageTooBig):
		// Our read limit. A 1009 close from the server is about a frame of
		// ours, and is reported as a close below.
		return same("a frame from the server was too large")
	case errors.As(err, &ce):
		s := closeName(ce.Code)
		if ce.Reason != "" {
			s += ": " + strconv.Quote(ce.Reason)
		}
		return "the server closed the connection (" + s + ")", s
	}
	if s := socketReason(err); s != "" {
		return "connection lost (" + s + ")", s
	}
	if pingErr != nil {
		s := "a ping could not be sent"
		if r := socketReason(pingErr); r != "" {
			s += ": " + r
		}
		return "connection lost (" + s + ")", s
	}
	return same("connection lost")
}

// same is a reason that is its own short form.
func same(reason string) (string, string) { return reason, reason }

// socketReason names what happened to the socket, or "".
func socketReason(err error) string {
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "closed without a close frame"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, syscall.EPIPE):
		return "broken pipe"
	case errors.Is(err, syscall.ETIMEDOUT):
		return "timed out"
	case errors.Is(err, context.DeadlineExceeded):
		return "write timed out"
	}
	return ""
}

// closeNames are the WebSocket close codes with a name (RFC 6455 §7.4.1,
// and the IANA registry for 1012–1014).
var closeNames = map[websocket.StatusCode]string{
	1000: "normal closure", 1001: "going away", 1002: "protocol error",
	1003: "unsupported data", 1005: "no status", 1006: "abnormal closure",
	1007: "invalid data", 1008: "policy violation", 1009: "message too big",
	1010: "mandatory extension", 1011: "internal error", 1012: "service restart",
	1013: "try again later", 1014: "bad gateway", 1015: "TLS handshake",
}

// closeName is a close code with its name, when it has one.
func closeName(c websocket.StatusCode) string {
	if n, ok := closeNames[c]; ok {
		return strconv.Itoa(int(c)) + " " + n
	}
	return strconv.Itoa(int(c))
}
