// Package client runs a connection to one Apron server: dial, server frame,
// sign-in, room listing, ping, and the live records (docs/DESIGN.md §3, §5).
// One session loop goroutine owns all state; the UI and the CLI commands
// read Events.
//
// A session reconnects with backoff after a connection ends
// (docs/DESIGN.md §5.5) and keeps its store across connections. Per-room
// recovery (M2.1b) and the outbox (M2.3) build on it.
package client

import (
	"context"
	"crypto/x509"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/telemetry"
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
	// Credentials is where the account comes from and where each
	// sign-in's result goes (docs/DESIGN.md §7.6). nil: a guest without a
	// token, for this run only.
	Credentials *auth.Credentials
	// Name is the display name to ask for (§3.2), with any scheme; "" for
	// none.
	Name string
	// Agent is sent in auth, such as "apron-tui/1.0".
	Agent string
	// Log receives diagnostics; nil discards them.
	Log *slog.Logger
	// ReadLog, when set, receives the read-state log's lines
	// (internal/debuglog's reads.log, always on in the UI): why each
	// room's read cursor R is set, moved, or forgotten, and each ring,
	// with ids and reasons only (readlog.go).
	ReadLog *slog.Logger
	// Frames, when set, receives every frame in both directions (--debug).
	// It must redact (internal/debuglog).
	Frames func(dir string, frame []byte)
	// DialContext replaces the network dialer (tests).
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	// RootCAs replaces the system roots (tests). nil: the system's.
	RootCAs *x509.CertPool
	// Start is where a room's first recovery starts when the room has no
	// tip; Rebuild, where it starts again after the room was cleared
	// (docs/DESIGN.md §6.4 step 4, §6.8). The UI: StartNewest for both.
	// tail: StartAtHead, then StartFromFloor (N63, N20).
	Start, Rebuild StartMode
	// OpenThreads treats every joined thread as opened: it is tracked and
	// recovers like a top-level room (docs/DESIGN.md §6.3). tail sets it,
	// since it prints every joined room; the UI opens each thread it
	// watches (openWatched).
	OpenThreads bool
	// Positions holds the saved checkpoint C0 of each room, by user_id
	// then room_id: where tail --resume starts (docs/DESIGN.md §6.2). At
	// the first sign-in of a user, each of that user's rooms takes C0 as
	// an empty tip [C0+1, C0] and waits for its recovery, which pages
	// forward from C0+1 without a cap (G7). Read only; nil for none.
	Positions map[string]map[string]proto.LogID
	// SavedReads gives the read cursor the last run saved for each of the
	// user's rooms (message_ids, by room_id), or nil: the UI's saved state
	// (docs/DESIGN.md §4.5; N96, changed 2026-12-12). A tracked room's R
	// starts there, not at its newest message, when the cursor is lower,
	// so what came while apron-tui was closed counts as unread; it rings
	// nothing. Called from the session's goroutine, at each first
	// recovery's settle, with the current user_id; it must be safe to call
	// then and read only. nil for none (tail and the other commands).
	SavedReads func(userID string) map[string]store.LogID
	// Checkpoints: emit CheckpointMoved when a tracked room's C moves, so
	// the caller can save it (docs/DESIGN.md §6.2).
	Checkpoints bool
	// PageCap is the most forward pages one recovery of the room loads
	// before it loads the newest page instead, leaving a gap between
	// (docs/DESIGN.md §6.4 step 3, I2c, decision 3). nil or 0: no cap.
	// The UI: 20 for the room in view, 5 for others. tail: nil, since it
	// prints every change. C then reaches H (step 5), past the gap, so a
	// caller that resumes from saved checkpoints (Positions) sets no cap.
	PageCap func(roomID string) int
	// Limits bound the store's memory (docs/DESIGN.md §4.6); zero fields
	// take the defaults. Tests set them.
	Limits store.Limits
}

// EndError is why a connection ended, and why Run returned when the
// context did not end it.
type EndError struct {
	State  State // SignedOut or Closed
	Reason string
	// Brief is the short form of Reason (StateChanged.Brief); "" when
	// Reason is its own.
	Brief      string
	RetryAfter time.Duration
	// Err is the local error behind it, such as auth.ErrNewerFile.
	Err error
	// Permanent: a retry cannot help (DialError.Permanent, or an address
	// that is not an Apron server). It ends the session before the first
	// sign-in (docs/DESIGN.md §5.5).
	Permanent bool
}

func (e *EndError) Error() string { return e.State.String() + ": " + e.Reason }

// brief is the short form of the reason (StateChanged.Brief).
func (e *EndError) brief() string {
	if e.Brief != "" {
		return e.Brief
	}
	return e.Reason
}

// Session is the client of one server.
type Session struct {
	cfg    Config
	log    *slog.Logger
	events chan Event
	ran    atomic.Bool
	ended  atomic.Bool // Run returned, or emitted its last StateChanged (Adopt)
	// adopted is the identity of the session Adopt took the outbox of:
	// the first sign-in compares with it, as a reconnect would.
	adopted string
	now     chan struct{} // ReconnectNow
	// cmds runs a function on the session loop (Retry); with nil between
	// connections.
	cmds chan func(*loop)
	// runCtx is Run's context, for the events of a command run between
	// connections (SetMute).
	runCtx context.Context
	// rand returns a number in [0, 1) for the jitter; tests replace it.
	rand func() float64
	// st is the state kept across connections, for tests: read it only
	// after Run returned.
	st *sessionState
	// The watched room (view.go): its id and where its pane is scrolled,
	// whether it changed since the loop last took it (a new watch sends
	// the view at once), and a poke when either changes.
	watchMu   sync.Mutex
	watchID   string
	watchKeep store.LogID
	watchHi   store.LogID // the last message_id two pane heights below the view
	watchUp   bool        // scrolled up: not at the bottom
	watchNew  bool
	watchPoke chan struct{}
	// The rooms read since the loop last took them (Read, unread.go);
	// watchPoke pokes for them too.
	readMu  sync.Mutex
	readReq map[string]store.LogID
	editReq map[string][]store.LogID // ReadEdited
	markReq []MarkAsk                // MarkRead
	// ob is the outbox (outbox.go), and obPoke pokes the loop when the UI
	// changed it.
	ob     outbox
	obPoke chan struct{}
}

// ReconnectNow ends a Backoff wait at once (docs/DESIGN.md §5.5,
// Ctrl+T). It does nothing at other times.
func (s *Session) ReconnectNow() {
	select {
	case s.now <- struct{}{}:
	default:
	}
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
	if cfg.Credentials == nil {
		cfg.Credentials = auth.Ephemeral(cfg.Address, auth.Account{Scheme: "guest"})
	}
	if cfg.Credentials.Address() != cfg.Address {
		// §3.2.1: a token goes only to the address it came from;
		// docs/DESIGN.md §7.4: ws:// and wss:// are different addresses.
		return nil, errors.New("client: the credentials belong to another server address")
	}
	return &Session{cfg: cfg, log: l, events: make(chan Event, 64), now: make(chan struct{}, 1), cmds: make(chan func(*loop), 16), watchPoke: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), rand: rand.Float64}, nil
}

// Events delivers the session's events. It is closed when Run returns.
func (s *Session) Events() <-chan Event { return s.events }

// Messages into the session loop. The Conn's handler and the timers post
// them; the loop applies them in arrival order (§1).
type (
	frameMsg   struct{ f proto.Frame }
	replyMsg   struct{ call *proto.Call }
	connErrMsg struct{ e *proto.Error }
	lostMsg    struct {
		err error
		at  time.Time // when the read failed, before the message waited in the queue
	}
	timeoutMsg struct{ id string }
	// grantMsg carries the account of a sign-in, taken under the token
	// lock off the loop, so that pings go on while it waits.
	grantMsg struct {
		g   *auth.Grant
		err error
	}
)

// handler is the Conn's Handler and ReplyHandler: it forwards to the loop.
type handler struct {
	ch   chan<- any
	done <-chan struct{}
}

func (h handler) post(m any) bool {
	select {
	case h.ch <- m:
		return true
	case <-h.done:
		return false
	}
}
func (h handler) Notification(f proto.Frame) { h.post(frameMsg{f}) }
func (h handler) ConnError(e *proto.Error)   { h.post(connErrMsg{e}) }
func (h handler) Reply(c *proto.Call)        { h.post(replyMsg{c}) }

// sessionState is what a session keeps across connections
// (docs/DESIGN.md §5.5 "keep the store").
type sessionState struct {
	store *store.Store
	// rlog is the read-state log (Config.ReadLog); nil discards.
	rlog *slog.Logger
	// over: the last Evict left the store past its budget (N38).
	over bool
	// userID is the identity of the latest sign-in; before the first, the
	// identity of the session Adopt took the outbox of, else "".
	userID string
	// signedIn: a connection signed in once. After it, every end but
	// SignedOut reconnects (docs/DESIGN.md §5.5).
	signedIn bool
	// wasLive: a connection reached Live once; the next one is a
	// reconnect.
	wasLive bool
	// tracks holds the tracked rooms (docs/DESIGN.md §6.3); a room without
	// one is direct.
	tracks map[string]*track
	// loadLimits holds each room's page-load limit, halved by a close on
	// an oversized frame while one of its loads was pending (B7, N13). It
	// stays until the process ends: across reconnects, a reset of the
	// room, leaving it and another account.
	loadLimits map[string]int
	// known is the latest position of each room, by user_id: the saved
	// C0 of Config.Positions, then each C reported in this process. A
	// sign-in seeds the user's untracked rooms from it (G7), so an
	// identity that comes back resumes where it was in this process.
	known map[string]map[string]proto.LogID
	// view is what was last sent of the watched room (view.go).
	view viewSent
	// unlisted: the identity changed to another account, and the rooms
	// were not listed for it yet. The watched room shows no rows until
	// then: they may be the previous identity's (§3.3.3, N84).
	unlisted bool
	// users are the kept user objects of every user (users.go, slice
	// M2.4f1 B1): the rooms named after their people (N85) and the room
	// view take names from them.
	users keptUsers
	// opened are the rooms the UI watched, until the room is left or
	// reset, or the account changes: a joined thread among them is
	// tracked and recovers like a top-level room (docs/DESIGN.md §6.3;
	// §4.3.5 "a thread loads when the user opens it"; N91).
	opened map[string]bool
	// reads are the rooms' read cursors (unread.go), and readsYou the
	// user_id their counts were made for.
	reads    map[string]*readState
	readsYou string
	// readsListed: the account's first listing was applied. listedRooms
	// are the rooms it and later listings or joins named, until left: a
	// room not among them in a later listing, or in a room_update's
	// joined, was joined while running. joined holds those, until their R
	// starts at 0: all they hold counts as unread (N96).
	readsListed bool
	listedRooms map[string]bool
	// marks are the rooms' watermarks (markRoom, N96): where a direct
	// room's R starts.
	marks map[string]store.LogID
	// provisional are the marks taken while the store held no record of
	// the room (N127): the record, when it comes, takes them again.
	provisional map[string]bool
	// noRooms: the server lacks the rooms capability (§3.4: core only,
	// no record names a room), so a room has no mark (N127).
	noRooms bool
	joined  map[string]bool
	// savedReads is Config.SavedReads; restarted holds the rooms whose log
	// started over in this process, which never take a saved cursor again
	// (N96, N3).
	savedReads func(userID string) map[string]store.LogID
	restarted  map[string]bool
	// dnd is your chosen status dnd, and mutes your mutes, as the server
	// sent them (§4.5): both silence the bell (bell.go). status is your
	// chosen status whole, statusKnown whether the server sent one
	// (status.go).
	dnd         bool
	status      string
	statusKnown bool
	// quiet is the Quiet last sent (bell.go). holdScope: signed in and not
	// Live yet, so the mutes the server sends after sign-in may still be
	// coming (§4.5.4): Quiet and RoomScope keep their last values (N102).
	quiet     Quiet
	holdScope bool
	// bare are the scopes of listed rooms without a read state (a thread
	// not opened, a room of a server without history) that a mute
	// reached: their RoomScope is sent too (§4.5.3; found by the M2.2h3
	// reviews). mutesChanged: a status came since they were last
	// looked for.
	bare         map[string]*scopeState
	mutesChanged bool
	// recordWork is how many room records were decoded, for tests that
	// bound the work (the Pi budget).
	recordWork int
	mutes      mutes
}

// loop is the state of one connection.
type loop struct {
	s    *Session
	st   *sessionState
	ctx  context.Context
	wire // the connection: writes, pings, silence (wire.go)
	msgs chan any

	state   State
	server  *proto.Server
	store   *store.Store // st.store, once the first server frame came
	authID  string
	grant   *auth.Grant // held from the lock to the auth result
	acquire sync.WaitGroup
	listID  string
	listed  bool
	// probeID is the history request without room_id that finds the
	// rooms of a server without rooms (N6); "" when none is in flight.
	probeID string
	// newIdentity: this connection signed in as another user than the
	// last one (a guest, D1).
	newIdentity bool
	timers      []*time.Timer
	dead        *time.Timer   // fires when the connection may be dead (wire.deadCheck)
	deadArmed   time.Time     // when dead was last set
	retry       time.Duration // latest retry_after of an id-less error
	retryAt     time.Time     // when it came
	retryWhy    string        // its message, raw server text
	// retryNow: an id-less error asked to retry at once (retry_after 0,
	// §1.1), as before a planned restart (N60).
	retryNow bool
	liveAt   time.Time // when the connection reached Live; zero before
	// viewDue is the coalescing wait before the next RoomView; nil when
	// none runs (view.go).
	viewDue *time.Timer
	// obDue fires at the next outbox mark, obAt (outbox.go); nil when
	// none. obGen counts the armings, so that a stale due message is told
	// apart.
	obDue *time.Timer
	obAt  time.Time
	obGen uint64

	// muteReqs are the status requests with mute that wait for their
	// reply, by id (mute.go).
	muteReqs map[string]*muteReq
	// statusReqs are the me requests with status that wait for their
	// reply, by id (status.go).
	statusReqs map[string]*statusReq
	// statusSent counts the me requests with status sent, and
	// statusApplied is the number of the latest whose result set your
	// status (status.go).
	statusSent, statusApplied int

	// Recoveries on this connection (recover.go).
	byReq   map[string]*recovery // history request id -> its recovery
	pageReq map[string]*pageLoad // history request id -> its page load (paging.go)
	queue   []string             // rooms waiting for a slot, in order
	running int                  // slots in use
	// alone: the recovery at MinPageLimit that runs by itself (N13).
	alone *recovery
	// aloneLoad: the page load at MinPageLimit that runs by itself (N13,
	// B7), in flight or in a short retry_after wait.
	aloneLoad *pageLoad
	pumping   bool // pump runs
	// heads is the latest_log_id of each room in this connection's room
	// record frames: the H of its recoveries.
	heads map[string]store.LogID

	// For the log of how a connection ended (--debug).
	connAt time.Time // when the WebSocket opened; zero before
	cause  error     // the error that ended the connection, if any
	endAt  time.Time // when the read failed; zero: when logEnd runs
	logged bool      // logEnd ran
}

// Run connects, signs in, and delivers events until ctx ends or the
// session ends for good: signed out, or a permanent failure before the
// first sign-in. After any other end it waits with backoff and connects
// again (docs/DESIGN.md §5.5). It returns ctx.Err() or an *EndError.
// Events is closed on return.
func (s *Session) Run(ctx context.Context) error {
	if !s.ran.CompareAndSwap(false, true) {
		return errors.New("client: Run called twice on one Session")
	}
	defer s.ended.Store(true)
	defer close(s.events)
	st := &sessionState{tracks: map[string]*track{}, userID: s.adopted, rlog: s.cfg.ReadLog, savedReads: s.cfg.SavedReads}
	s.st = st
	s.runCtx = ctx
	var bo backoff
	for {
		cctx, cancel := context.WithCancel(ctx)
		l := &loop{s: s, st: st, ctx: cctx, store: st.store, msgs: make(chan any, 256), byReq: map[string]*recovery{}, heads: map[string]store.LogID{}}
		err := l.run()
		l.stopTimers()
		l.endConnection()
		l.releaseAll(cancel)
		// Posts written and not answered are unconfirmed (docs/DESIGN.md
		// §5.5).
		s.outboxLost()
		s.emitOutbox(func(e Event) { s.emit(ctx, e) })
		// The mutes asked for and not answered (slice M2.2h3).
		for _, r := range l.lostMutes() {
			s.emit(ctx, r)
		}
		// Your status asked for and not answered (slice M2.2h5).
		for _, r := range l.lostStatus() {
			s.emit(ctx, r)
		}
		// A change that waited for its RoomView is sent now, and the
		// counts the last turn changed.
		s.sendView(st, func(e Event) { s.emit(ctx, e) }, false)
		s.syncUnread(st, func(e Event) { s.emit(ctx, e) })
		if ctx.Err() != nil {
			if !l.connAt.IsZero() {
				// Ended by the program (Ctrl-C, or the caller stopped it).
				l.logEnd("stopped", "stopped by the program")
			}
			return ctx.Err()
		}
		var ee *EndError
		if !errors.As(err, &ee) {
			return err
		}
		if ee.State == SignedOut || (ee.Permanent && !st.signedIn) {
			// Ended before it says so: the UI may Adopt this session as
			// soon as it has the event (found by the M2.3d2 code
			// review). Nothing below touches the outbox or st.
			s.ended.Store(true)
			s.emit(ctx, StateChanged{State: ee.State, Reason: ee.Reason, Brief: ee.brief(), RetryAfter: ee.RetryAfter, Err: ee.Err})
			return ee
		}
		var live time.Duration
		if !l.liveAt.IsZero() {
			live = time.Since(l.liveAt)
		}
		d := bo.next(s.rand, live, ee.RetryAfter, l.planned())
		s.log.Info("reconnecting", "delay", d.String(), "attempt", bo.n, "reason", ee.Reason)
		// A request from before this wait is stale. Drained before the
		// event goes out: a request made in answer to it counts.
		select {
		case <-s.now:
		default:
		}
		s.emit(ctx, StateChanged{State: Backoff, Reason: ee.Reason, Brief: ee.brief(), RetryAfter: ee.RetryAfter, Err: ee.Err, Delay: d})
		if !s.wait(ctx, d) {
			return ctx.Err()
		}
	}
}

// wait sleeps d, or until ReconnectNow; false when ctx ended. Commands
// run meanwhile, without a connection.
func (s *Session) wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			return true
		case <-s.now:
			return true
		case f := <-s.cmds:
			f(nil)
			// A page load held meanwhile shows (B3).
			s.sendView(s.st, func(e Event) { s.emit(ctx, e) }, false)
		case <-s.obPoke:
			// Between connections a post only waits (docs/DESIGN.md §5.4).
			s.emitOutbox(func(e Event) { s.emit(ctx, e) })
		case <-s.watchPoke:
			// Between connections: the next listing tracks it.
			s.st.open(s.watched())
			if s.takeNew() {
				s.sendView(s.st, func(e Event) { s.emit(ctx, e) }, true)
			} else {
				syncStoreView(s.st, s.watchPos()) // a scroll: nothing to send
			}
			s.syncUnread(s.st, func(e Event) { s.emit(ctx, e) })
		case <-ctx.Done():
			return false
		}
	}
}

func (s *Session) emit(ctx context.Context, e Event) {
	select {
	case s.events <- e:
	case <-ctx.Done():
	}
}

// planned reports an end that announced a restart: a close with 1001
// (going away) or 1012 (service restart), or an id-less retry_after of 0
// (§1.1). N60: the client connects again at once, but only after a
// connection that reached Live (and backoff.next allows it once per 30 s
// in Live), so that a server that closes every connection is not dialed
// in a loop.
func (l *loop) planned() bool {
	if l.liveAt.IsZero() {
		return false
	}
	// N61: a retry_after 0 announces the close that follows it, not a
	// drop long after.
	if l.retryNow && time.Since(l.retryAt) < BackoffReset {
		return true
	}
	var ce websocket.CloseError
	return errors.As(l.cause, &ce) && (ce.Code == websocket.StatusGoingAway || ce.Code == websocket.StatusServiceRestart)
}

// Backoff of docs/DESIGN.md §5.5: full jitter, base 1 s, factor 2, cap
// 60 s, reset after 30 s in Live.
const (
	BackoffBase  = time.Second
	BackoffCap   = 60 * time.Second
	BackoffReset = 30 * time.Second
	// PlannedJitter spreads the reconnects after a planned restart (N60).
	PlannedJitter = 2 * time.Second
)

// backoff counts failed connections in a row.
type backoff struct {
	n int
	// planned: the shortcut of a planned restart was taken, and no
	// connection has stayed Live for BackoffReset since (N60).
	planned bool
}

// next returns the wait before the next connection. live is how long the
// ended connection was Live; least is the server's retry_after, already
// clamped (0 when none). A planned restart (N60) waits only the jitter,
// and does not count as a failure; but only once until a connection stays
// Live for BackoffReset, so that a server that restarts every few seconds
// is not dialed in a loop.
func (b *backoff) next(rnd func() float64, live, least time.Duration, planned bool) time.Duration {
	if live >= BackoffReset {
		b.n, b.planned = 0, false
	}
	if planned && least == 0 && !b.planned {
		b.planned = true
		return time.Duration(rnd() * float64(PlannedJitter))
	}
	ceil := BackoffCap
	if b.n < 6 { // 2^6 s is past the cap
		ceil = min(BackoffBase<<b.n, BackoffCap)
	}
	b.n++
	return max(time.Duration(rnd()*float64(ceil)), least)
}

// releaseAll releases the token lock on the way out, also one that the
// acquiring goroutine took after the loop stopped reading.
func (l *loop) releaseAll(cancel context.CancelFunc) {
	cancel()
	l.acquire.Wait()
	l.releaseGrant()
	for {
		select {
		case m := <-l.msgs:
			if g, ok := m.(grantMsg); ok {
				g.g.Release()
			}
		default:
			return
		}
	}
}

func (l *loop) releaseGrant() {
	l.grant.Release()
	l.grant = nil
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

// end ends the connection. Run decides what follows: a reconnect, or the
// end of the session.
func (l *loop) end(st State, reason string, retry time.Duration) error {
	return l.endWith(&EndError{State: st, Reason: reason, RetryAfter: retry})
}

// endPermanent ends the connection with a failure that a retry cannot fix.
func (l *loop) endPermanent(reason string) error {
	return l.endWith(&EndError{State: Closed, Reason: reason, Permanent: true})
}

func (l *loop) endWith(e *EndError) error {
	l.logEnd(e.State.String(), e.Reason)
	l.state = e.State
	return e
}

// logEnd writes to the debug log how and when the connection ended: the
// close code and reason or the error, and how long it had been silent. A
// close reason is server text: the debug log escapes it.
func (l *loop) logEnd(st, reason string) {
	if l.logged {
		return
	}
	l.logged = true
	at := l.endAt
	if at.IsZero() {
		at = time.Now()
	}
	// conn_state, not state: the debug log redacts every key named state
	// (an OAuth state, docs/DESIGN.md §9.6).
	attrs := []any{"conn_state", st, "reason", reason}
	if !l.endAt.IsZero() {
		attrs = append(attrs, "ended_at", at.Format(time.RFC3339Nano))
	}
	if !l.connAt.IsZero() {
		attrs = append(attrs, "connected_for", at.Sub(l.connAt).Round(time.Second).String())
	}
	if t := l.lastHeard(); !t.IsZero() {
		attrs = append(attrs, "since_last_frame", at.Sub(t).Round(time.Millisecond).String())
	}
	if l.cause != nil {
		attrs = append(attrs, "err", l.cause.Error())
		var ce websocket.CloseError
		if errors.As(l.cause, &ce) {
			attrs = append(attrs, "close_code", int(ce.Code), "close_reason", ce.Reason)
		}
	}
	if err := l.lastPingErr(); err != nil {
		attrs = append(attrs, "ping_err", err.Error())
	}
	l.s.log.Info("connection ended", attrs...)
}

func (l *loop) run() error {
	l.setState(Connecting, "")
	ws, err := dial(l.ctx, &l.s.cfg, l.heard)
	if err != nil {
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		var de *DialError
		if errors.As(err, &de) {
			l.s.log.Debug("dial failed", "reason", de.Reason)
			return l.endWith(&EndError{State: Closed, Reason: de.Reason, RetryAfter: de.RetryAfter, Permanent: de.Permanent})
		}
		return l.end(Closed, "connection failed", 0)
	}
	l.connAt = time.Now()
	l.open(l.ctx, ws, l.s.cfg.Frames, handler{ch: l.msgs, done: l.ctx.Done()}, l.s.log)
	defer l.conn.Close()
	go func() {
		defer telemetry.Recover("client.conn")
		err := l.conn.Run(l.ctx)
		handler{ch: l.msgs, done: l.ctx.Done()}.post(lostMsg{err, time.Now()})
	}()

	l.setState(AwaitServer, "")
	serverWait := time.NewTimer(ServerTimeout)
	defer serverWait.Stop()
	var deadC <-chan time.Time
	for {
		deadC = nil
		if l.dead != nil {
			deadC = l.dead.C
		}
		select {
		case <-l.ctx.Done():
			return l.ctx.Err()
		case <-serverWait.C:
			if l.server == nil {
				return l.end(Closed, fmt.Sprintf("no Apron server answered within %d s", int(ServerTimeout/time.Second)), 0)
			}
		case <-deadC:
			wait, dead := l.deadCheck(l.deadArmed, time.Now())
			if !dead {
				l.dead.Reset(wait)
				l.deadArmed = time.Now()
				break
			}
			const why = "the server stopped answering"
			left := l.retryLeft()
			return l.endWith(&EndError{State: Closed, Reason: why, Brief: l.retryBrief(left, why), RetryAfter: left})
		case <-l.pingTick():
			// §1: exactly {"method":"ping"}. A failed write shows up as a
			// lost connection.
			if err := l.sendPing(); err != nil {
				l.s.log.Debug("ping write failed", "err", err.Error())
			}
		case m := <-l.msgs:
			err := l.handle(m)
			if err != nil {
				return err
			}
			// docs/DESIGN.md §4.6: after each frame, and after timers and
			// commands, which can apply a whole buffer. viewDueMsg built
			// the view already; arming again would build it once more.
			l.evict()
			if _, due := m.(viewDueMsg); !due {
				l.viewChanged()
			}
			l.s.syncUnread(l.st, l.emit)
			l.outboxStep()
		case f := <-l.s.cmds:
			f(l)
			l.evict()
			l.viewChanged()
			l.s.syncUnread(l.st, l.emit)
			l.outboxStep()
		case <-l.s.obPoke:
			l.outboxStep()
		case <-l.s.watchPoke:
			l.openWatched()
			if l.s.takeNew() {
				l.s.sendView(l.st, l.emit, true)
				// A Read made with the Watch comes with the same poke
				// (found by the code review: it waited for a frame).
				l.s.syncUnread(l.st, l.emit)
				break
			}
			// Only the scroll position changed: the store learns it, and
			// a page it no longer needs may go (M2.2d3).
			// The view is built again only when eviction took something
			// (found by the spec review: each scroll key built it).
			syncStoreView(l.st, l.s.watchPos())
			if l.evict() {
				l.viewChanged()
			}
			l.s.syncUnread(l.st, l.emit)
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
		l.cause, l.endAt = m.err, m.at
		reason, brief := l.lostReason(m.err)
		left := l.retryLeft()
		return l.endWith(&EndError{State: Closed, Reason: reason, Brief: l.retryBrief(left, brief), RetryAfter: left})
	case timeoutMsg:
		return l.timeout(m.id)
	case historyTimeoutMsg:
		l.historyTimeout(m)
	case retryWaitMsg:
		l.retryWait(m)
	case delayOverMsg:
		l.delayOver(m)
	case pageTimeoutMsg:
		l.loadTimeout(m)
	case pageWaitMsg:
		l.loadWait(m)
	case pageUntilMsg:
		l.loadUntilOver(m)
	case outboxDueMsg:
		l.outboxDue(m) // outboxStep follows
	case viewDueMsg:
		l.viewDue = nil
		l.s.sendView(l.st, l.emit, false)
	case grantMsg:
		return l.granted(m.g, m.err)
	case connErrMsg:
		return l.connError(m.e)
	case replyMsg:
		if l.server == nil {
			return l.endPermanent("this is not an Apron server (unexpected first frame)")
		}
		return l.reply(m.call)
	case frameMsg:
		if l.server == nil && m.f.Method != proto.MethodServer {
			return l.endPermanent("this is not an Apron server (unexpected first frame)")
		}
		return l.notification(m.f)
	}
	return nil
}

func (l *loop) notification(f proto.Frame) error {
	switch f.Method {
	case proto.MethodServer:
		srv, err := proto.DecodeParams[proto.Server](f)
		if err != nil {
			if l.server == nil {
				return l.endPermanent("this is not an Apron server (invalid server frame)")
			}
			l.s.log.Debug("dropped invalid server frame", "reason", err.Error())
			return nil
		}
		return l.applyServer(srv)
	case proto.MethodUser:
		u, err := proto.DecodeParams[proto.UserNotice](f)
		if err != nil {
			l.s.log.Debug("dropped invalid user notification", "reason", err.Error())
			return nil
		}
		var raw struct {
			New jsontext.Value `json:"new"`
		}
		_ = proto.Unmarshal(f.Params, &raw) // best effort: wrong-shaped params leave new empty
		var fields map[string]jsontext.Value
		removed := raw.New.Kind() == '{' && proto.Unmarshal(raw.New, &fields) == nil && len(fields) == 0
		return l.userNotice(u, removed)
	case proto.MethodMessage:
		l.messageFrame(f.Params)
	case proto.MethodReactions:
		if l.store != nil {
			l.liveReactions(f.Params)
		}
	case proto.MethodStatus:
		l.statusNotice(f.Params)
	case proto.MethodRoomUpdate:
		if l.store == nil {
			return nil
		}
		if u, err := proto.DecodeParams[proto.RoomUpdate](f); err == nil {
			l.liveRoomUpdate(u)
		}
	}
	return nil
}

// messageFrame handles a message notification: a transient notice is
// shown at once and never buffered (docs/DESIGN.md §6.3); a record goes
// by its room's phase.
func (l *loop) messageFrame(raw jsontext.Value) {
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
	l.liveMessage(&m, raw)
}

// applyServer stores a server frame. Each one fully replaces the previous
// one (§3.1); the ping timer restarts (docs/DESIGN.md §5.6).
func (l *loop) applyServer(srv proto.Server) error {
	first := l.server == nil
	prev := l.server
	l.server = &srv
	l.emit(ServerChanged{Server: srv, OtherVersion: srv.Apron != 10 && srv.Apron != 11})
	if !srv.HasCapability("status") && l.st.statusKnown {
		// §3.1: the frame fully replaces the last; without status there
		// is no chosen status, and dnd silences nothing (found by the
		// M2.2h5 spec review).
		l.st.setStatus("", false, l.emit)
	}
	l.startPing(srv.Ping)
	if l.st.store == nil {
		// docs/DESIGN.md §5.5: the store lives across connections.
		l.st.store = store.New(store.Config{Logger: l.s.log, Limits: l.s.cfg.Limits})
	}
	l.st.store.SetHistory(srv.HasCapability("history"))
	if first {
		l.st.store.NewConnection() // N94
		l.store = l.st.store
		return l.signIn()
	}
	return l.serverChanged(prev, &srv)
}

// startPing (re)starts the pings and the liveness check of docs/DESIGN.md
// §5.2 step 3 (wire.setPing).
func (l *loop) startPing(sec float64) {
	l.setPing(sec)
	if l.dead != nil {
		l.dead.Stop()
	}
	l.dead = time.NewTimer(max(l.deadIn(), 0))
	l.deadArmed = time.Now()
}

// ClampRetryAfter clamps a server's retry_after (§1.1) to 1 s – 1 h
// (docs/DESIGN.md §9.8, S-L6).
func ClampRetryAfter(d time.Duration) time.Duration {
	return min(max(d, MinRetryAfter), MaxRetryAfter)
}

// signIn starts docs/DESIGN.md §5.2 step 4: take the token lock and read
// the account (§7.6). The loop goes on (pings, notifications) while the
// lock is awaited; granted continues.
func (l *loop) signIn() error {
	l.setState(SigningIn, "")
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.acquire.Add(1)
	go func() {
		defer l.acquire.Done()
		defer telemetry.Recover("client.signin")
		g, err := l.s.cfg.Credentials.Acquire(l.ctx)
		if !h.post(grantMsg{g, err}) && g != nil {
			g.Release()
		}
	}()
	return nil
}

// granted sends auth with the account read under the lock.
func (l *loop) granted(g *auth.Grant, err error) error {
	if err != nil {
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		switch {
		case errors.Is(err, auth.ErrNoAccount):
			return l.end(SignedOut, err.Error(), 0)
		case errors.Is(err, auth.ErrLockBusy):
			return l.end(Closed, err.Error(), 0)
		case errors.Is(err, auth.ErrNewerFile):
			// docs/DESIGN.md §7.7: only an update helps; no retry.
			return l.endWith(&EndError{State: SignedOut, Reason: err.Error(), Err: err})
		}
		// A file that cannot be read (mode, owner) needs the user.
		return l.endWith(&EndError{State: SignedOut, Reason: "cannot read the stored account: " + err.Error(), Err: err})
	}
	l.grant = g
	a := g.Account()
	// N46: a scheme counts when it is in server.auth or server.signup.
	if !offers(l.server, a.Scheme) {
		// V-P-9: no auth is sent; §3.2: another scheme is unsupported.
		l.releaseGrant()
		return l.end(SignedOut, "this server does not offer "+a.Scheme+" sign-in", 0)
	}
	// N48: §3.2: name is an optional request with any scheme, such as with an
	// invite (B.3).
	req := proto.Auth{Scheme: a.Scheme, Name: l.s.cfg.Name, Agent: l.s.cfg.Agent}
	if a.Scheme == "token" {
		req.Token = a.Token
	}
	call, err := l.request("", proto.MethodAuth, req)
	if err != nil {
		l.releaseGrant()
		return l.end(Closed, "connection lost", 0)
	}
	l.authID = call.ID
	l.after(ReadTimeout, call.ID)
	// §4.3.5 step 1: buffering starts when auth is written.
	l.beginBuffering()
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
	l.stopPing()
	if l.dead != nil {
		l.dead.Stop()
	}
	if l.viewDue != nil {
		l.viewDue.Stop()
	}
	if l.obDue != nil {
		l.obDue.Stop()
	}
}

func (l *loop) timeout(id string) error {
	if l.muteTimeout(id) || l.statusTimeout(id) {
		return nil
	}
	switch id {
	case l.probeID:
		// N6: as unsupported: the rooms come with their messages.
		l.conn.Forget(id)
		l.probeID = ""
		l.s.log.Debug("no reply to the history request without room_id")
		return nil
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
	if l.muteReply(call.ID, err) || l.statusReply(call.ID, res, err) || l.outboxReply(call.ID, res, err) {
		return nil
	}
	if r, ok := l.byReq[call.ID]; ok {
		l.historyReply(r, res, err)
		return nil
	}
	if p, ok := l.pageReq[call.ID]; ok {
		l.loadReply(p, res, err)
		return nil
	}
	switch call.ID {
	case l.probeID:
		l.probeID = ""
		l.probeResult(res, err)
		return nil
	case l.authID:
		l.authID = ""
		return l.authResult(res, err)
	case l.listID:
		l.listID = ""
		if err != nil {
			var pe *proto.Error
			if errors.As(err, &pe) {
				var retry time.Duration
				switch pe.Code {
				case proto.CodeRetryAfter:
					d, _ := pe.RetryAfter()
					retry = ClampRetryAfter(d) // §1.1, docs/DESIGN.md §5.5
				case proto.CodeDenied:
					// N62: §1.1 "after denied, clients do not reconnect
					// automatically"; a reconnect would get it again.
					return l.end(SignedOut, "the server refused the room list: "+pe.Message, 0)
				case proto.CodeUnsupported:
					// N62: as a server without rooms (docs/DESIGN.md
					// §6.7): live, without a listing. A listing again on a
					// live connection (docs/DESIGN.md §5.6, §5.7) left its
					// rooms pending: nothing recovers them now.
					l.untrackAll()
					l.dropUnlisted()
					l.goLive()
					return nil
				}
				return l.end(Closed, "the server refused the room list: "+pe.Message, retry)
			}
			return l.end(Closed, "no room list from the server", 0)
		}
		return l.applyList(res)
	}
	return nil
}

// authResult handles the reply to auth (docs/DESIGN.md §5.2 step 4). The
// token lock is released once the result is saved, or on an error.
func (l *loop) authResult(res jsontext.Value, err error) error {
	g := l.grant
	defer l.releaseGrant() // a safety net: every path below releases first
	scheme := g.Account().Scheme
	if err != nil {
		// Nothing to save: release before anything that may block (emit).
		l.releaseGrant()
		var pe *proto.Error
		if !errors.As(err, &pe) {
			return l.end(Closed, "invalid reply to sign-in", 0)
		}
		switch pe.Code {
		case proto.CodeDenied:
			return l.end(SignedOut, pe.Message, 0)
		case proto.CodeUnsupported:
			return l.end(SignedOut, "the server no longer offers "+scheme+" sign-in", 0)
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
		l.releaseGrant()
		// N42: "nothing was authenticated" (§3.2.2) with no error to act
		// on: signed out, no automatic retry.
		return l.end(SignedOut, "the server's sign-in result has no identity", 0)
	}
	// docs/DESIGN.md §7.6 "newest wins": the result's token is saved
	// before anything else is done with the result (§3.2.1).
	given := g.Account().Token // N11: a server may send the same token back
	serr := g.Signed(ar.You.UserID, ar.Token, offers(l.server, "token"))
	// docs/DESIGN.md §7.6: the lock ends with the save, before the result
	// is reported or the listing is sent, which may block.
	l.releaseGrant()
	if serr == nil && ar.Token != "" && ar.Token != given && g.Ephemeral() && offers(l.server, "token") {
		// N49: §3.2.1 "clients save the latest token"; a session for one
		// run keeps it in memory only, and says so: the token it was given
		// may now be replaced, and an invite's new identity is lost at exit.
		l.emit(Warning{Text: "the server issued a new token; it is kept for this run only", Unsaved: true})
	}
	if serr != nil {
		var oe *auth.OtherUserError
		if errors.As(serr, &oe) {
			l.emit(Warning{Text: "not saved: the stored account of this server is " + oe.Stored + "'s; the new token is kept for this run only", OtherUser: oe.Stored})
		} else {
			l.emit(Warning{Text: "the new token could not be saved (" + serr.Error() + "); it is kept for this run only"})
		}
	}
	prev := l.st.userID
	l.newIdentity = prev != "" && prev != ar.You.UserID
	if l.newIdentity {
		// Another account: the read cursors were the previous one's
		// (found by the code review: only changeIdentity forgot them).
		l.st.resetReads()
		// B3: so were the page loads asked.
		for _, t := range l.st.tracks {
			l.st.dropLoad(l, t)
		}
	}
	l.st.userID, l.st.signedIn = ar.You.UserID, true
	l.st.users.replace(*ar.You) // §3.3.1: complete (slice M2.4f1 B2)
	l.capUsers()
	l.outboxSignedIn(ar.You.UserID)
	// §4.5.4: at each sign-in, the mutes kept go; the server sends those in
	// effect. The chosen status comes only from you (§4.5.2).
	l.st.mutes = mutes{}
	l.st.holdScope = true // N102
	st, ok := ar.You.Status.Get()
	l.st.setStatus(st, ok || ar.You.Status.Null, l.emit)
	// N84: another account; its rows come with its listing.
	l.st.unlisted = l.st.unlisted || l.newIdentity && l.server.HasCapability("rooms")
	l.st.noRooms = !l.server.HasCapability("rooms")
	l.emit(SignedIn{You: *ar.You, NewIdentity: scheme == "guest", TokenIssued: ar.Token != "" && offers(l.server, "token"), Previous: prev, Scheme: scheme})
	l.seed()
	if l.server.HasCapability("rooms") {
		return l.list()
	}
	l.dropUnlisted()
	l.goLive()
	return l.probe()
}

// dropUnlisted: N84, the identity changed to another account and no
// listing will come for it (room_list unsupported, or rooms gone). The
// rooms held are the previous identity's, so they go, as a listing would
// drop them (docs/DESIGN.md §5.7 step 4), and the pane shows rows again
// (found by the re-check of the review fixes).
func (l *loop) dropUnlisted() {
	if !l.st.unlisted {
		return
	}
	l.st.unlisted = false
	for _, id := range l.store.RoomIDs(false) {
		l.store.SetJoined(id, false)
		l.store.ResetRoom(id)
	}
}

// goLive enters Live. After a reconnect to a server without history, or
// without rooms, each room gets the "no history" row (docs/DESIGN.md
// §6.7): no room recovers, so what was sent meanwhile is not shown.
//
// A connection can enter Live twice: a later server frame that adds rooms
// lists them (N19). Only the first time is a reconnect.
func (l *loop) goLive() {
	if l.liveAt.IsZero() {
		if l.st.wasLive && (!l.server.HasCapability("history") || !l.server.HasCapability("rooms")) {
			for _, id := range l.store.RoomIDs(l.server.HasCapability("rooms")) {
				l.store.MarkNoHistory(id)
			}
		}
		l.st.note("live", "reconnect", l.st.wasLive)
		l.st.wasLive = true
		l.st.holdScope = false // N102: the mutes of the sign-in are in
		l.liveAt = time.Now()
		if !l.listed {
			// No listing on this connection (no rooms, or N62): nothing
			// will recover the rooms tracked before, so they stop buffering.
			l.untrackAll()
		}
	}
	l.setState(Live, "")
}

// list sends room_list after sign-in (docs/DESIGN.md §5.2 step 6).
func (l *loop) list() error {
	l.setState(Listing, "")
	call, err := l.request("", proto.MethodRoomList, map[string]any{"filter": "joined", "members": true})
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
	// After a change of identity, every room the new one has not joined
	// goes, joined or not (docs/DESIGN.md §5.7 step 4).
	before := l.store.RoomIDs(!l.newIdentity)
	l.store.ApplyRoomList(rl)
	l.noteMembers(rl.Joined, rl.NotJoined)
	l.noteNames(rl.Users)
	l.capUsers()
	l.noteHeads(rl.Joined)
	// docs/DESIGN.md §5.2 step 6: the listing is full. A room kept from an
	// earlier connection that is not in joined goes, with its messages: a
	// new identity (a guest, D1) may not see it (§5.7 step 4, N39).
	inJoined := map[string]bool{}
	for _, raw := range rl.Joined {
		var r struct {
			RoomID string `json:"room_id"`
		}
		if proto.Unmarshal(raw, &r) == nil {
			inJoined[r.RoomID] = true
		}
	}
	for _, id := range before {
		if !inJoined[id] {
			l.store.SetJoined(id, false)
			l.store.ResetRoom(id)
		}
	}
	l.listed = true
	l.st.unlisted = false
	// RoomsListed comes before Live, with each room's Tracked as
	// trackListed is about to set it.
	joined := l.roomsOf(rl.Joined)
	for i := range joined {
		joined[i].Tracked = l.trackable(joined[i].ID)
	}
	l.emit(RoomsListed{Joined: joined})
	l.goLive()
	l.trackListed(inJoined)
	return nil
}

// retryBrief is the short reason of an end that leaves left of an
// id-less retry_after's wait: B4 of slice M2.4d, within that wait its
// message (§1.1: words for people), else brief. Reason keeps the end's
// own words. N61: the status bar shows it beside `Ctrl+T now`.
func (l *loop) retryBrief(left time.Duration, brief string) string {
	if left > 0 && l.retryWhy != "" {
		return l.retryWhy
	}
	return brief
}

// retryLeft is what is left of the latest id-less retry_after. N61: it
// counts from when the error came, so an unrelated drop hours later does
// not wait for it.
func (l *loop) retryLeft() time.Duration {
	if l.retry == 0 {
		return 0
	}
	return max(l.retry-time.Since(l.retryAt), 0)
}

// connError handles an error without an id (§1.1). N43: one that arrives
// before the server frame is handled the same way, not as a wrong first
// frame.
func (l *loop) connError(e *proto.Error) error {
	switch e.Code {
	case proto.CodeDenied:
		return l.end(SignedOut, e.Message, 0)
	case proto.CodeRetryAfter:
		d, ok := e.RetryAfter()
		// N60: retry_after 0 asks for a reconnect at once (a planned
		// restart); it is not clamped up to 1 s.
		// N61: the latest one wins.
		l.retryNow = ok && d == 0
		l.retry, l.retryAt, l.retryWhy = 0, time.Now(), e.Message
		if !l.retryNow {
			l.retry = ClampRetryAfter(d)
		}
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

// roomOf is room id as the store holds it: its title, parent, and private
// flag from the room's record, or from raw (the frame's object) when the
// store refused the record; and whether the session tracks it.
func (l *loop) roomOf(id string, raw jsontext.Value) Room {
	r := Room{ID: id, Tracked: l.tracked(id) != nil}
	if ri, ok := l.store.Room(id); ok && ri.Record != nil {
		raw = ri.Record
	}
	if raw == nil {
		return r
	}
	var rec struct {
		Title   string `json:"title"`
		Parent  string `json:"parent_room_id"`
		Private bool   `json:"private"`
	}
	_ = proto.Unmarshal(raw, &rec) // best effort: from a member of the wrong type on, the fields stay empty
	r.Title, r.Private = rec.Title, rec.Private
	// N80: a parent that is not a valid id, or the room itself, is none.
	if proto.ValidOpaqueID(rec.Parent) && rec.Parent != id {
		r.Parent = rec.Parent
	}
	if namedByPeople(r) {
		ms, _ := l.store.Members(id)
		p := &People{Known: l.store.MembersListed(id)}
		for _, m := range ms {
			if m.UserID != l.st.userID {
				p.Others = append(p.Others, Person{UserID: m.UserID, Name: l.nameOf(m)})
			}
		}
		if ri, ok := l.store.Room(id); ok && ri.MemberCount > len(ms) {
			p.More = ri.MemberCount - len(ms)
		}
		r.People = p
	}
	return r
}

// namedByPeople reports a room that may be named after its members:
// private and not a thread. The UI names it so when its title shows
// nothing, as the web client does (N85; the spec says to show the room_id,
// §4.2); the session cannot tell, as only sanitize can.
func namedByPeople(r Room) bool { return r.Private && r.Parent == "" }

// nameOf is a member's name: the kept current one (users.go), else the
// member's recorded object (§3.3.1); "" when neither has one.
func (l *loop) nameOf(m store.Member) string {
	if n, ok := l.st.users.name(m.UserID); ok {
		return n
	}
	var u struct {
		Name *string `json:"name"`
	}
	if proto.Unmarshal(m.User, &u) == nil && u.Name != nil {
		return *u.Name
	}
	return ""
}

// peopleRooms is the rooms named after their people (N85) that have one of
// uids as a member: those to send again when their names changed.
func (l *loop) peopleRooms(uids []string) []string {
	if len(uids) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, uid := range uids {
		want[uid] = true
	}
	var out []string
	for _, id := range l.store.RoomIDs(true) {
		if namedByPeople(l.roomOf(id, nil)) {
			ms, _ := l.store.Members(id)
			if slices.ContainsFunc(ms, func(m store.Member) bool { return want[m.UserID] }) {
				out = append(out, id)
			}
		}
	}
	return out
}

// noteNames applies the complete objects of a listing's or a room_update's
// users to the kept users (slice M2.4f1 B2): one without name clears it
// (N85: room_update's users are taken as complete as the listing's). It
// returns the rooms named after their people whose names changed, for a
// room_update to send again. A frame without users costs nothing.
func (l *loop) noteNames(users []jsontext.Value) (changed []string) {
	var uids []string
	for _, u := range decodeUsers(users) {
		if l.st.users.replace(u) {
			uids = append(uids, l.st.users.withOlds(u.UserID)...)
		}
	}
	return l.peopleRooms(uids)
}

// noteMembers merges the current objects of the members[] of rooms (a
// listing's rooms, or a room_update's joined ones, "as in room_list",
// §4.2.1, §4.2.3) into the kept users (slice M2.4f1 B2), before the
// frame's users replace them (N136: answered, merged). It returns the
// rooms named after their people whose names changed, for a room_update
// to send again.
func (l *loop) noteMembers(rooms ...[]jsontext.Value) (changed []string) {
	var uids []string
	for _, raw := range slices.Concat(rooms...) {
		var r struct {
			Members []jsontext.Value `json:"members"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &r) == nil {
			for _, u := range decodeUsers(r.Members) {
				if l.st.users.merge(u) {
					uids = append(uids, l.st.users.withOlds(u.UserID)...)
				}
			}
		}
	}
	return l.peopleRooms(uids)
}

// noteJoiners takes the names that live memberships give for joining
// members, of every user (N85, slice M2.4f1 B4): a member who left,
// renamed while you shared no room (§3.3.3 sent you nothing), and joined
// again shows the new name (found by the re-check of the review fixes).
// It returns the rooms named after their people whose names changed.
func (l *loop) noteJoiners(memberships []jsontext.Value) (changed []string) {
	if len(memberships) == 0 {
		return nil
	}
	var uids []string
	for _, raw := range memberships {
		var ms struct {
			Members []struct {
				User   proto.User `json:"user"`
				Joined bool       `json:"joined"`
			} `json:"members"`
		}
		if proto.Unmarshal(raw, &ms) != nil {
			continue
		}
		for _, m := range ms.Members {
			if m.Joined && l.st.users.merge(m.User) {
				uids = append(uids, l.st.users.withOlds(m.User.UserID)...)
			}
		}
	}
	return l.peopleRooms(uids)
}

// otherUser takes a user notification about someone else (§3.3.3), whose
// new the caller merged (changed: its name changed): a new user_id with
// old makes old stand for it, so old keeps its name now and after each
// later rename (N87, slice M2.4f1 B8), as logged records keep the old
// user_id, and a member listed under it takes the new name too. The rooms
// named after them are sent again (N85; found by the code review).
func (l *loop) otherUser(nu, old *proto.User, changed bool) {
	var uids []string
	if changed {
		uids = l.st.users.withOlds(nu.UserID)
	}
	uids = append(uids, l.st.users.renamed(oldID(old), nu.UserID)...)
	l.resendPeople(l.peopleRooms(uids))
}

func oldID(u *proto.User) string {
	if u == nil {
		return ""
	}
	return u.UserID
}

// resendPeople sends again the rooms among ids that are named after their
// people, whose members or names changed (N85).
func (l *loop) resendPeople(ids []string) {
	var ev RoomsUpdated
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if r := l.roomOf(id, nil); namedByPeople(r) {
			ev.Updated = append(ev.Updated, r)
		}
	}
	if len(ev.Updated) > 0 {
		l.emit(ev)
	}
}

// roomsOf is the rooms of records list, as stored: one per valid room_id,
// except those in skip.
func (l *loop) roomsOf(list []jsontext.Value, skip ...string) []Room {
	var out []Room
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) && !slices.Contains(skip, h.RoomID) {
			out = append(out, l.roomOf(h.RoomID, raw))
		}
	}
	return out
}

func (l *loop) roomTitle(id string) string {
	ri, ok := l.store.Room(id)
	if !ok || ri.Record == nil {
		return ""
	}
	var r struct {
		Title string `json:"title"`
	}
	_ = proto.Unmarshal(ri.Record, &r) // best effort: a record of the wrong shape leaves the field empty
	return r.Title
}
