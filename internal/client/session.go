// Package client runs a connection to one Apron server: dial, server frame,
// sign-in, room listing, ping, and the live records (docs/DESIGN.md §3, §5).
// One session loop goroutine owns all state; the UI and the CLI commands
// read Events.
//
// M1.1 runs one connection and signs in as a guest. Token sign-in (M1.2),
// reconnect with backoff and recovery (M2.1), and the outbox (M2.3) build on
// it.
package client

import (
	"context"
	"crypto/x509"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Timeouts of docs/DESIGN.md §5.2 and §5.3.
const (
	ServerTimeout = 10 * time.Second // for the first server frame
	ReadTimeout   = 30 * time.Second // for the reply to a read, and to auth
	// WSPingInterval is the WebSocket-level ping when the server
	// advertises no ping (docs/DESIGN.md §5.2 step 3).
	WSPingInterval = 30 * time.Second
)

// Clamps of docs/DESIGN.md §9.8.
const (
	MinPing       = 5 * time.Second
	MaxPing       = 10 * time.Minute
	MinRetryAfter = time.Second
	MaxRetryAfter = time.Hour
)

// Config configures a Session.
type Config struct {
	// Address is the normalized server address (auth.Normalize).
	Address string
	// Insecure allows ws:// to a host that is not loopback. It never turns
	// off certificate checks (docs/DESIGN.md §5.2).
	Insecure bool
	// Name is the display name a guest asks for (§3.2); "" for none.
	Name string
	// Agent is sent in auth, such as "apron-tui/1.0".
	Agent string
	// Log receives diagnostics; nil discards them.
	Log *slog.Logger
	// Frames, when set, receives every frame in both directions (--debug).
	// It must redact (internal/debuglog).
	Frames func(dir string, frame []byte)
	// DialContext replaces the network dialer (tests).
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	// RootCAs replaces the system roots (tests). nil: the system's.
	RootCAs *x509.CertPool
}

// EndError is why Run returned when the context did not end it.
type EndError struct {
	State      State // SignedOut or Closed
	Reason     string
	RetryAfter time.Duration
}

func (e *EndError) Error() string { return e.State.String() + ": " + e.Reason }

// Session is the client of one server.
type Session struct {
	cfg    Config
	log    *slog.Logger
	events chan Event
	ran    atomic.Bool
}

// New checks cfg and returns a Session. The address must be normalized.
func New(cfg Config) (*Session, error) {
	if _, err := checkAddress(cfg.Address, cfg.Insecure); err != nil {
		return nil, err
	}
	l := cfg.Log
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	return &Session{cfg: cfg, log: l, events: make(chan Event, 64)}, nil
}

// Events delivers the session's events. It is closed when Run returns.
func (s *Session) Events() <-chan Event { return s.events }

// Messages into the session loop. The Conn's handler and the timers post
// them; the loop applies them in arrival order (§1).
type (
	frameMsg   struct{ f proto.Frame }
	replyMsg   struct{ call *proto.Call }
	connErrMsg struct{ e *proto.Error }
	lostMsg    struct{ err error }
	timeoutMsg struct{ id string }
)

// handler is the Conn's Handler and ReplyHandler: it forwards to the loop.
type handler struct {
	ch   chan<- any
	done <-chan struct{}
}

func (h handler) post(m any) {
	select {
	case h.ch <- m:
	case <-h.done:
	}
}
func (h handler) Notification(f proto.Frame) { h.post(frameMsg{f}) }
func (h handler) ConnError(e *proto.Error)   { h.post(connErrMsg{e}) }
func (h handler) Reply(c *proto.Call)        { h.post(replyMsg{c}) }

// loop is the state of one connection.
type loop struct {
	s     *Session
	ctx   context.Context
	conn  *proto.Conn
	ws    *websocket.Conn
	msgs  chan any
	alive chan struct{} // a frame or pong arrived

	state   State
	server  *proto.Server
	store   *store.Store
	authID  string
	listID  string
	listed  bool
	timers  []*time.Timer
	ping    *time.Ticker
	pingDur time.Duration
	dead    *time.Timer
	retry   time.Duration // latest retry_after of an id-less error
	// stopWSPing ends the WebSocket pinger; nil when none runs.
	stopWSPing context.CancelFunc
}

// errPingTimeout ends a connection whose WebSocket ping got no pong.
// Run connects, signs in, and delivers events until ctx ends or the
// connection ends. It returns ctx.Err() or an *EndError. Events is closed on
// return.
func (s *Session) Run(ctx context.Context) error {
	if !s.ran.CompareAndSwap(false, true) {
		return errors.New("client: Run called twice on one Session")
	}
	defer close(s.events)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l := &loop{s: s, ctx: ctx, msgs: make(chan any, 256), alive: make(chan struct{}, 1)}
	defer l.stopTimers()
	return l.run()
}

func (l *loop) emit(e Event) {
	select {
	case l.s.events <- e:
	case <-l.ctx.Done():
	}
}

func (l *loop) setState(st State, reason string) {
	l.state = st
	l.emit(StateChanged{State: st, Reason: reason})
}

func (l *loop) end(st State, reason string, retry time.Duration) error {
	l.state = st
	l.emit(StateChanged{State: st, Reason: reason, RetryAfter: retry})
	return &EndError{State: st, Reason: reason, RetryAfter: retry}
}

func (l *loop) markAlive() {
	select {
	case l.alive <- struct{}{}:
	default:
	}
}

func (l *loop) run() error {
	l.setState(Connecting, "")
	ws, err := dial(l.ctx, &l.s.cfg, l.markAlive)
	if err != nil {
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		var de *DialError
		if errors.As(err, &de) {
			l.s.log.Debug("dial failed", "reason", de.Reason)
			return l.end(Closed, de.Reason, 0)
		}
		return l.end(Closed, "connection failed", 0)
	}
	l.ws = ws
	tr := &wsTransport{c: ws, frames: l.s.cfg.Frames, onRead: l.markAlive}
	l.conn = proto.NewConn(tr, handler{ch: l.msgs, done: l.ctx.Done()}, l.s.log)
	defer l.conn.Close()
	go func() {
		err := l.conn.Run(l.ctx)
		handler{ch: l.msgs, done: l.ctx.Done()}.post(lostMsg{err})
	}()

	l.setState(AwaitServer, "")
	serverWait := time.NewTimer(ServerTimeout)
	defer serverWait.Stop()
	var deadC, pingC <-chan time.Time
	for {
		deadC, pingC = nil, nil
		if l.dead != nil {
			deadC = l.dead.C
		}
		if l.ping != nil {
			pingC = l.ping.C
		}
		select {
		case <-l.ctx.Done():
			return l.ctx.Err()
		case <-serverWait.C:
			if l.server == nil {
				return l.end(Closed, fmt.Sprintf("no Apron server answered within %d s", int(ServerTimeout/time.Second)), 0)
			}
		case <-l.alive:
			if l.dead != nil {
				l.dead.Reset(l.deadAfter())
			}
		case <-deadC:
			// A frame may have arrived while the loop was busy (a slow
			// consumer of Events): select picks at random among ready
			// cases, so look at alive before calling the connection dead.
			select {
			case <-l.alive:
				l.dead.Reset(l.deadAfter())
				continue
			default:
			}
			return l.end(Closed, "the server stopped answering", l.retry)
		case <-pingC:
			// §1: exactly {"method":"ping"}. A failed write shows up as a
			// lost connection.
			wctx, cancel := l.writeCtx()
			err := l.conn.Notify(wctx, proto.MethodPing, nil)
			cancel()
			if err != nil {
				l.s.log.Debug("ping write failed", "err", err.Error())
			}
		case m := <-l.msgs:
			if err := l.handle(m); err != nil {
				return err
			}
		}
	}
}

// handle applies one message; a non-nil error ends the connection.
func (l *loop) handle(m any) error {
	switch m := m.(type) {
	case lostMsg:
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		// §1.1: an id-less retry_after followed by a close ("Server at
		// capacity") tells the caller how long to wait.
		return l.end(Closed, lostReason(m.err), l.retry)
	case timeoutMsg:
		return l.timeout(m.id)
	case connErrMsg:
		return l.connError(m.e)
	case replyMsg:
		if l.server == nil {
			return l.end(Closed, "this is not an Apron server (unexpected first frame)", 0)
		}
		return l.reply(m.call)
	case frameMsg:
		if l.server == nil && m.f.Method != proto.MethodServer {
			return l.end(Closed, "this is not an Apron server (unexpected first frame)", 0)
		}
		return l.notification(m.f)
	}
	return nil
}

func lostReason(err error) string {
	switch {
	case errors.Is(err, websocket.ErrMessageTooBig), websocket.CloseStatus(err) == websocket.StatusMessageTooBig:
		return "a frame from the server was too large"
	case websocket.CloseStatus(err) != -1:
		return "the server closed the connection"
	}
	return "connection lost"
}

func (l *loop) notification(f proto.Frame) error {
	switch f.Method {
	case proto.MethodServer:
		srv, err := proto.DecodeParams[proto.Server](f)
		if err != nil {
			if l.server == nil {
				return l.end(Closed, "this is not an Apron server (invalid server frame)", 0)
			}
			l.s.log.Debug("dropped invalid server frame", "reason", err.Error())
			return nil
		}
		return l.applyServer(srv)
	case proto.MethodMessage:
		l.applyMessage(f.Params)
	case proto.MethodRoomUpdate:
		if l.store == nil {
			return nil
		}
		if u, err := proto.DecodeParams[proto.RoomUpdate](f); err == nil {
			l.store.ApplyRoomUpdate(u)
		}
	}
	return nil
}

// applyServer stores a server frame. Each one fully replaces the previous
// one (§3.1); the ping timer restarts (docs/DESIGN.md §5.6).
func (l *loop) applyServer(srv proto.Server) error {
	first := l.server == nil
	prev := l.server
	l.server = &srv
	l.emit(ServerChanged{Server: srv, OtherVersion: srv.Apron != 10 && srv.Apron != 11})
	l.startPing(srv.Ping)
	if first {
		// History is fixed at the first frame for now; M2.1's "history
		// appears/goes" rows (docs/DESIGN.md §5.6) need a store setter.
		l.store = store.New(store.Config{History: srv.HasCapability("history"), Logger: l.s.log})
		return l.signIn()
	}
	// N19: a later frame may add rooms; list once signed in. The rest of
	// docs/DESIGN.md §5.6 (history appearing or going) arrives with
	// recovery in M2.1.
	if l.state == Live && !l.listed && l.listID == "" && srv.HasCapability("rooms") && !prev.HasCapability("rooms") {
		return l.list()
	}
	return nil
}

// startPing (re)starts the liveness check of docs/DESIGN.md §5.2 step 3.
func (l *loop) startPing(sec float64) {
	if l.ping != nil {
		l.ping.Stop()
		l.ping = nil
	}
	if l.dead != nil {
		l.dead.Stop()
		l.dead = nil
	}
	if l.stopWSPing != nil {
		l.stopWSPing()
		l.stopWSPing = nil
	}
	// N41: ping 0 (or less) reads as no ping; the WebSocket-level check
	// below takes over.
	if sec > 0 && !math.IsNaN(sec) {
		l.pingDur = clampPing(sec)
		l.ping = time.NewTicker(l.pingDur)
		l.dead = time.NewTimer(l.deadAfter())
		return
	}
	// docs/DESIGN.md §5.2 step 3, "the same check": the WebSocket pings
	// only provoke traffic; any frame or pong keeps the connection alive,
	// and silence for 2 × 30 s + 10 s ends it.
	l.pingDur = WSPingInterval
	l.dead = time.NewTimer(l.deadAfter())
	ctx, cancel := context.WithCancel(l.ctx)
	l.stopWSPing = cancel
	go wsPing(ctx, l.ws)
}

// writeCtx bounds one write, so a server that stops reading cannot block
// the loop (and with it the dead timer) forever.
func (l *loop) writeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(l.ctx, ReadTimeout)
}

// deadAfter is how long the connection may stay silent: 2 × interval + 10 s.
func (l *loop) deadAfter() time.Duration { return 2*l.pingDur + 10*time.Second }

// wsPing sends WebSocket pings while the server advertises no ping. The
// pong is seen by the read loop (OnPongReceived); a ping that gets none is
// left to the dead timer.
func wsPing(ctx context.Context, ws *websocket.Conn) {
	t := time.NewTicker(WSPingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		pctx, cancel := context.WithTimeout(ctx, WSPingInterval)
		ws.Ping(pctx)
		cancel()
	}
}

func clampPing(sec float64) time.Duration {
	if sec >= MaxPing.Seconds() {
		return MaxPing
	}
	return max(time.Duration(sec*float64(time.Second)), MinPing)
}

// ClampRetryAfter clamps a server's retry_after (§1.1) to 1 s – 1 h
// (docs/DESIGN.md §9.8, S-L6).
func ClampRetryAfter(d time.Duration) time.Duration {
	return min(max(d, MinRetryAfter), MaxRetryAfter)
}

// signIn sends auth (docs/DESIGN.md §5.2 step 4). M1.1 signs in as a
// guest without a token; the identity is new on every connection.
func (l *loop) signIn() error {
	l.setState(SigningIn, "")
	if !offers(l.server, "guest") {
		// V-P-9: no auth is sent.
		return l.end(SignedOut, "this server does not offer guest sign-in", 0)
	}
	wctx, cancel := l.writeCtx()
	defer cancel()
	call, err := l.conn.Start(wctx, "", proto.MethodAuth, proto.Auth{Scheme: "guest", Name: l.s.cfg.Name, Agent: l.s.cfg.Agent})
	if err != nil {
		return l.end(Closed, "connection lost", 0)
	}
	l.authID = call.ID
	l.after(ReadTimeout, call.ID)
	return nil
}

// offers reports whether scheme is in server.auth or server.signup (§3.2).
func offers(srv *proto.Server, scheme string) bool {
	return slices.Contains(srv.Auth, scheme) || slices.Contains(srv.SignupSchemes(), scheme)
}

// after posts a timeout for request id.
func (l *loop) after(d time.Duration, id string) {
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.timers = append(l.timers, time.AfterFunc(d, func() { h.post(timeoutMsg{id}) }))
}

func (l *loop) stopTimers() {
	for _, t := range l.timers {
		t.Stop()
	}
	if l.ping != nil {
		l.ping.Stop()
	}
	if l.dead != nil {
		l.dead.Stop()
	}
	if l.stopWSPing != nil {
		l.stopWSPing()
	}
}

func (l *loop) timeout(id string) error {
	switch id {
	case l.authID:
		l.conn.Forget(id)
		return l.end(Closed, "no reply to sign-in from the server", 0)
	case l.listID:
		// docs/DESIGN.md §5.3: nothing can proceed without the listing.
		// M2.1 adds the backoff that follows (V-P-9).
		l.conn.Forget(id)
		return l.end(Closed, "no room list from the server", 0)
	}
	return nil
}

func (l *loop) reply(call *proto.Call) error {
	res, err := call.Result()
	switch call.ID {
	case l.authID:
		l.authID = ""
		return l.authResult(res, err)
	case l.listID:
		l.listID = ""
		if err != nil {
			var pe *proto.Error
			if errors.As(err, &pe) {
				var retry time.Duration
				if pe.Code == proto.CodeRetryAfter {
					d, _ := pe.RetryAfter()
					retry = ClampRetryAfter(d) // §1.1, docs/DESIGN.md §5.5
				}
				return l.end(Closed, "the server refused the room list: "+pe.Message, retry)
			}
			return l.end(Closed, "no room list from the server", 0)
		}
		return l.applyList(res)
	}
	return nil
}

// authResult handles the reply to auth (docs/DESIGN.md §5.2 step 4).
func (l *loop) authResult(res jsontext.Value, err error) error {
	if err != nil {
		var pe *proto.Error
		if !errors.As(err, &pe) {
			return l.end(Closed, "invalid reply to sign-in", 0)
		}
		switch pe.Code {
		case proto.CodeDenied:
			return l.end(SignedOut, pe.Message, 0)
		case proto.CodeUnsupported:
			return l.end(SignedOut, "the server no longer offers guest sign-in", 0)
		case proto.CodeRetryAfter:
			d, _ := pe.RetryAfter()
			return l.end(Closed, pe.Message, ClampRetryAfter(d))
		case proto.CodeInvalidParams, proto.CodeTooLarge:
			// §1.1: the server rejected a value we sent, such as the guest
			// name. Sending it again would fail again: stop until the user
			// acts (docs/DESIGN.md §5.2 step 4).
			return l.end(SignedOut, pe.Message, 0)
		}
		return l.end(Closed, pe.Message, 0)
	}
	ar, derr := proto.DecodeResult[proto.AuthResult](res)
	if derr != nil || ar.You == nil || ar.You.UserID == "" {
		// N42: "nothing was authenticated" (§3.2.2) with no error to act
		// on: signed out, no automatic retry.
		return l.end(SignedOut, "the server's sign-in result has no identity", 0)
	}
	// A guest result may carry a token (§3.2.1). M1.1 keeps nothing:
	// saving it arrives with the account store in M1.2.
	l.emit(SignedIn{You: *ar.You, NewIdentity: true})
	if l.server.HasCapability("rooms") {
		return l.list()
	}
	l.setState(Live, "")
	return nil
}

// list sends room_list after sign-in (docs/DESIGN.md §5.2 step 6).
func (l *loop) list() error {
	l.setState(Listing, "")
	wctx, cancel := l.writeCtx()
	defer cancel()
	call, err := l.conn.Start(wctx, "", proto.MethodRoomList, map[string]any{"filter": "joined", "members": true})
	if err != nil {
		return l.end(Closed, "connection lost", 0)
	}
	l.listID = call.ID
	l.after(ReadTimeout, call.ID)
	return nil
}

func (l *loop) applyList(res jsontext.Value) error {
	rl, err := proto.DecodeResult[proto.RoomListResult](res)
	if err != nil {
		return l.end(Closed, "the server's room list is invalid", 0)
	}
	l.store.ApplyRoomList(rl)
	var joined []Room
	for _, raw := range rl.Joined {
		var r struct {
			RoomID string `json:"room_id"`
			Title  string `json:"title"`
		}
		if proto.Unmarshal(raw, &r) == nil && proto.ValidOpaqueID(r.RoomID) {
			joined = append(joined, Room{ID: r.RoomID, Title: r.Title})
		}
	}
	l.listed = true
	l.emit(RoomsListed{Joined: joined})
	l.setState(Live, "")
	return nil
}

// connError handles an error without an id (§1.1). N43: one that arrives
// before the server frame is handled the same way, not as a wrong first
// frame.
func (l *loop) connError(e *proto.Error) error {
	switch e.Code {
	case proto.CodeDenied:
		return l.end(SignedOut, e.Message, 0)
	case proto.CodeRetryAfter:
		d, _ := e.RetryAfter()
		l.retry = ClampRetryAfter(d)
	}
	l.emit(Notice{Text: e.Message})
	return nil
}

// applyMessage applies a message notification (§3.5.3) and reports it when
// it changed what is shown, or when it is a transient notice.
func (l *loop) applyMessage(raw jsontext.Value) {
	if l.store == nil || raw.Kind() != '{' {
		return
	}
	var m proto.Message
	if err := proto.Unmarshal(raw, &m); err != nil {
		l.s.log.Debug("dropped invalid message", "reason", err.Error())
		return
	}
	if m.Transient() {
		l.emit(MessageApplied{Change: ChangeNotice, Message: m, Raw: raw, RoomTitle: l.roomTitle(m.RoomID)})
		return
	}
	// §2.3, §3.5.4: the store installs only the snapshots that win, and an
	// embedded reply_to snapshot installs like any other. Report the outer
	// message only when its own snapshot won, and the reply target when its
	// embedded snapshot changed a row that is shown.
	outer := l.before(m, raw)
	var inner *candidate
	var rt struct {
		ReplyTo jsontext.Value `json:"reply_to"`
	}
	if m.ReplyTo != nil && m.ReplyTo.LogID != "" && proto.Unmarshal(raw, &rt) == nil {
		inner = l.before(*m.ReplyTo, rt.ReplyTo)
	}
	if !l.store.ApplyMessage(raw) {
		return
	}
	if inner != nil {
		if ch, ok := inner.after(l, false); ok {
			l.emit(MessageApplied{Change: ch, Message: inner.m, Raw: inner.raw, RoomTitle: l.roomTitle(inner.m.RoomID)})
		}
	}
	if outer != nil {
		if ch, ok := outer.after(l, true); ok {
			l.emit(MessageApplied{Change: ch, Message: m, Raw: raw, RoomTitle: l.roomTitle(m.RoomID)})
		}
	}
}

// candidate is a snapshot in a message notification, with what the store
// held for its message before it was applied.
type candidate struct {
	m    proto.Message
	raw  jsontext.Value
	id   store.LogID
	log  store.LogID
	prev store.Message
	had  bool // prev is set and was a delivered row
}

func (l *loop) before(m proto.Message, raw jsontext.Value) *candidate {
	id, err1 := proto.ParseLogID(m.MessageID)
	lg, err2 := proto.ParseLogID(m.LogID)
	if err1 != nil || err2 != nil {
		return nil
	}
	c := &candidate{m: m, raw: raw, id: id, log: lg}
	if pm, ok := l.store.Message(id); ok && pm.Delivered {
		c.prev, c.had = pm, true
	}
	return c
}

// after reports whether the candidate's snapshot is now the shown row and
// differs from before, and how. A reply target (delivered false) is
// reported only when it was already a row: an embedded snapshot alone is
// not one (N25).
func (c *candidate) after(l *loop, delivered bool) (Change, bool) {
	cur, ok := l.store.Message(c.id)
	if !ok || !cur.Delivered || cur.Log != c.log {
		return 0, false
	}
	if c.had && c.prev.Log == cur.Log {
		return 0, false // the same snapshot again
	}
	if !delivered && !c.had {
		return 0, false
	}
	var prev jsontext.Value
	if c.had {
		prev = c.prev.Raw
	}
	return classify(&c.m, prev), true
}

func (l *loop) roomTitle(id string) string {
	ri, ok := l.store.Room(id)
	if !ok || ri.Record == nil {
		return ""
	}
	var r struct {
		Title string `json:"title"`
	}
	proto.Unmarshal(ri.Record, &r)
	return r.Title
}
