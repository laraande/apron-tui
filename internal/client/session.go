package client

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/preview"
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

// Config configures a Session.
type Config struct {
	// Address is the normalized server address (addr.Normalize).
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
	// NoView: no pane takes the watched room's RoomView and Typing, so the
	// session builds and sends neither; Watch still adopts, tracks and opens the room, and the
	// store still keeps it in view (docs/DESIGN.md §3, §4.6). tail sets it
	// for the room it watches past the room limit (§4.6).
	NoView bool
	// Positions holds the saved checkpoint C0 of each room, by user_id
	// then room_id: where tail --resume starts (docs/DESIGN.md §6.2). At
	// the first sign-in of a user, each of that user's rooms takes C0 as
	// an empty tip [C0+1, C0] and waits for its recovery, which pages
	// forward from C0+1 without a cap (G7). Read only; nil for none.
	Positions map[string]map[string]proto.LogID
	// Saved is the server's saved positions, which the session owns
	// (docs/DESIGN.md §6.2; saved.go): the UI's state.json. The session
	// reads each room's saved read cursor where the room's R starts (a
	// tracked room's R starts there, not at its newest message, when the
	// cursor is lower, so what came while apron-tui was closed counts as
	// unread and rings nothing; N96, changed 2026-12-12), saves R as it
	// moves by a Read or a mark, and the read cursor the server sends, also
	// one below R (§4.5), and copies the entry for the same account under a
	// new user_id (§5.7 step 1). nil saves nothing (tail and the other
	// commands).
	Saved Saved
	// Checkpoints: emit CheckpointMoved when a tracked room's C moves, so
	// the caller can save it (docs/DESIGN.md §6.2): tail's file. It only
	// reports; the positions known in the process seed a room only with
	// Positions (D-m3). The UI sets it not: its session saves C itself
	// (Saved, M3.1a).
	Checkpoints bool
	// PageCap is the most forward pages one recovery of the room loads
	// before it loads the newest page instead, leaving a gap between
	// (docs/DESIGN.md §6.4 step 3, I2c, decision 3). nil or 0: no cap.
	// The UI: 20 for the room in view, 5 for others. tail: nil, since it
	// prints every change. C then reaches H (step 5), past the gap, so a
	// caller that resumes from saved checkpoints (Positions) sets no cap:
	// New refuses both (D-m3).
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
	// seed is the rooms the sidebar shows when Run starts (SeedRooms);
	// nil for none.
	seed *RoomList
	now  chan struct{} // ReconnectNow
	// cmds runs a function on the session loop (Retry); with nil between
	// connections.
	cmds chan func(*loop)
	// cmdSeq numbers the AskCommands requests (commandlist.go).
	cmdSeq atomic.Uint64
	// previews are the asks for image previews (previews.go).
	previews previewQueue
	// uploadCtx is the context of the writes of files (upload.go), ended by
	// uploadStop and with Run's; uploadDone is poked when one ends.
	uploadCtx  context.Context
	uploadStop context.CancelFunc
	uploadDone chan struct{}
	// uploadWait is uploadStartAllAfter; a test sets another.
	uploadWait time.Duration
	// people is the people index as last built (people.go).
	people atomic.Pointer[PeopleIndex]
	// members is the room whose people the screen wants, and a poke when it
	// says one (members.go).
	members     memberCalls
	membersPoke chan struct{}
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
	readReq map[readKey]readAsk
	editReq map[string][]readAsk // ReadEdited
	markReq []MarkAsk            // MarkRead
	// ob is the outbox (outbox.go), and obPoke pokes the loop when the UI
	// changed it.
	ob     outbox
	obPoke chan struct{}
	// What the UI last said of the terminal (SetIdle, idle.go), and a
	// poke when it says it.
	idleMu   sync.Mutex
	idleIn   idleInput
	idlePoke chan struct{}
	// What the UI last said of the message draft (SetTyping,
	// typingsend.go), a poke when it says it, and how often a connection
	// went live.
	typingMu   sync.Mutex
	typingIn   typingDraft
	typingPoke chan struct{}
	liveGen    atomic.Uint64
	// The IDs the UI last asked about (AskRooms, askrooms.go), and a poke
	// when they change.
	askMu   sync.Mutex
	askIDs  []string
	askPoke chan struct{}
	// The messages the UI last named (NameQuotes, quotes.go) and the
	// authors (NameQuoteAuthors), how often each changed, and a poke when
	// either does.
	quoteMu        sync.Mutex
	quoteWants     []quoteWant
	quoteGen       uint64
	quoteAuthors   []string
	quoteAuthorGen uint64
	quotePoke      chan struct{}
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
	if cfg.Positions != nil && cfg.PageCap != nil {
		// D-m3: C reaches H past the gap a cap leaves (§6.4 step 5), so a
		// resume from saved positions takes no cap.
		return nil, errors.New("client: Positions and PageCap cannot be used together")
	}
	if cfg.Credentials == nil {
		cfg.Credentials = auth.Ephemeral(cfg.Address, auth.Account{Scheme: "guest"})
	}
	if cfg.Credentials.Address() != cfg.Address {
		// §3.2.1: a token goes only to the address it came from;
		// docs/DESIGN.md §7.4: ws:// and wss:// are different addresses.
		return nil, errors.New("client: the credentials belong to another server address")
	}
	s := &Session{cfg: cfg, log: l, events: make(chan Event), now: make(chan struct{}, 1), cmds: make(chan func(*loop), 16), watchPoke: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), idlePoke: make(chan struct{}, 1), typingPoke: make(chan struct{}, 1), askPoke: make(chan struct{}, 1), quotePoke: make(chan struct{}, 1), membersPoke: make(chan struct{}, 1), uploadDone: make(chan struct{}, 1), uploadWait: uploadStartAllAfter, rand: rand.Float64}
	fetcher := &preview.Fetcher{RootCAs: cfg.RootCAs, DialContext: cfg.DialContext}
	s.previews.fetch, s.previews.byItself = fetcher.Fetch, fetcher.FetchByItself
	// A side of the most pixels holds every picture a fetch takes, so none
	// is made small.
	s.previews.whole = (&preview.Fetcher{RootCAs: cfg.RootCAs, DialContext: cfg.DialContext,
		MaxWidth: preview.MaxPixels, MaxHeight: preview.MaxPixels}).Fetch
	s.previews.read = preview.NewOrigins
	return s, nil
}

// SeedRooms gives the session the rooms the sidebar shows, as the RoomList
// last drawn (Listed included): the session goes on from them as one
// session does across a reconnect, and its first RoomList or RoomMarks says
// what changed of them, such as an empty list at a sign-out before the
// first listing (docs/DESIGN.md §3). Call it before Run, from the goroutine
// that starts Run: it is not safe while Run starts. Once Run has started
// it does nothing.
func (s *Session) SeedRooms(rl RoomList) {
	if s.ran.Load() {
		return
	}
	s.seed = &rl
}

// endsSignedOut reports whether the end ee stops the session for good: a
// sign-out, or a permanent failure before the first sign-in.
func endsSignedOut(ee *EndError, st *sessionState) bool {
	return ee.State == SignedOut || (ee.Permanent && !st.signedIn)
}

// retries reports whether Run connects again after a connection that
// ended with err: neither the program stopped nor the session ended for
// good.
func retries(ctx context.Context, err error, st *sessionState) bool {
	var ee *EndError
	return ctx.Err() == nil && errors.As(err, &ee) && !endsSignedOut(ee, st)
}

// Events delivers the session's events. It is closed when Run returns.
// The channel has no places: the session waits with one event until it is
// taken, so its user reads it through Relay, which holds what waits under
// a count and a byte bound.
func (s *Session) Events() <-chan Event { return s.events }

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
	// A fetch of a preview ends with the session: at a sign-out below,
	// when ctx ends, else when Run returns.
	s.previews.running(ctx)
	defer s.previews.stop()
	// A write of a file ends with the program too, and nothing waits for it.
	s.uploadCtx, s.uploadStop = context.WithCancel(ctx)
	defer s.uploadStop()
	// The files that still wait are closed, and none starts (M4.2b2, B9).
	defer func() {
		s.ob.mu.Lock()
		defer s.ob.mu.Unlock()
		s.ob.endAllWaiting()
	}()
	st := &sessionState{tracks: map[string]*track{}, userID: s.adopted, rlog: s.cfg.ReadLog, savedState: savedState{saved: s.cfg.Saved, ctx: ctx}}
	st.side.max, st.side.log = s.cfg.Limits.Rooms, s.log
	st.side.held = func(room string) bool { t := st.tracks[room]; return t != nil && t.tooLarge }
	// M3.8a2 B12: what is unsent when the session ends, after saveTaken.
	defer func() {
		if ctx.Err() != nil {
			st.cursorQuit("quit")
		}
	}()
	defer s.saveTaken(st) // before the events close
	if s.seed != nil {
		st.side.seed(*s.seed)
	}
	s.st = st
	s.runCtx = ctx
	var bo backoff
	for {
		cctx, cancel := context.WithCancel(ctx)
		st.liveEra++
		l := &loop{s: s, st: st, ctx: cctx, store: st.store, msgs: make(chan any, 256), queued: newQueueBytes(), byReq: map[string]*recovery{}, heads: map[string]store.LogID{}}
		err := l.run()
		l.stopTimers()
		again := retries(ctx, err, st)
		if again {
			l.flushPeople() // a rebuild that waited (people.go)
		}
		l.endConnection()
		st.cursorConnEnded()
		l.releaseAll(cancel)
		// Posts written and not answered are unconfirmed (docs/DESIGN.md
		// §5.5).
		s.outboxLost()
		s.emitOutbox(nil, func(e Event) { s.emit(ctx, e) })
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
		// Nobody types to a connection that ended (M3.9b1 B6).
		st.typing.drop()
		s.sendTyping(st, func(e Event) { s.emit(ctx, e) }, false)
		// M4.4a4 B6: not at a sign-out or the session's end.
		if again {
			s.connMembers(st, func(e Event) { s.emit(ctx, e) })
		}
		if ctx.Err() == nil {
			s.sendCursors(st, nil) // logs what waits
		}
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
		if endsSignedOut(ee, st) {
			// The writes of files stop, and how they ended is told, while
			// the session still counts as running (slice M4.2a2, B10), and
			// before the rooms go: the wait shows no half signed-out screen.
			s.stopUploads(ctx)
			s.emitOutbox(nil, func(e Event) { s.emit(ctx, e) })
			// The rooms go with a sign-out, before the event says so.
			s.clearPeople(st)
			st.side.state(ee.State)
			st.side.send(func(e Event) { s.emit(ctx, e) })
			// Ended before it says so: the UI may Adopt this session as
			// soon as it has the event (found by the M2.3d2 code
			// review). Nothing below touches the outbox or st but Run's
			// deferred calls: saveTaken saves the last Reads, cursorQuit logs
			// what is unsent when the program has ended by then, and
			// endAllWaiting takes the outbox's lock and finds no waiting
			// file.
			s.previews.stop()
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
		st.side.state(Backoff)
		st.side.send(func(e Event) { s.emit(ctx, e) })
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
	// M3.10m: what is held of the named messages, and the newest IDs of
	// the named authors, are told between connections too, at most every
	// ViewEvery, as in the loop (quotesChanged). A look still waited for at
	// the end is not handed to the loop: it comes after the next
	// connection's first message, or at the start of the next wait.
	var quoteDue <-chan time.Time
	tell := func() { s.sendQuotes(s.st, func(e Event) { s.emit(ctx, e) }) }
	quotes := func() {
		if d, look := s.quotesWait(s.st); !look || quoteDue != nil {
			return
		} else if d > 0 {
			quoteDue = time.After(d)
			return
		}
		tell()
	}
	quotes() // a change that waited when the connection ended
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
			quotes()
		case <-s.membersPoke:
			s.membersTurn(s.st, nil, func(e Event) { s.emit(ctx, e) })
		case <-s.quotePoke:
			quotes()
		case <-quoteDue:
			quoteDue = nil
			tell()
		case <-s.typingPoke:
			s.takeDraft(false) // M3.9b2 B6: never kept for the next connection
		case <-s.obPoke:
			// Between connections a post only waits (docs/DESIGN.md §5.4).
			s.emitOutbox(nil, func(e Event) { s.emit(ctx, e) })
		case <-s.watchPoke:
			// Between connections: the next listing tracks it.
			s.dropStaleRead(nil)
			s.st.open(s.watched())
			if s.takeNew() {
				s.sendView(s.st, func(e Event) { s.emit(ctx, e) }, true)
				s.sendTyping(s.st, func(e Event) { s.emit(ctx, e) }, true)
			} else {
				syncStoreView(s.st, s.watchPos()) // a scroll: nothing to send
			}
			quotes()
			s.syncUnread(s.st, func(e Event) { s.emit(ctx, e) })
			s.sendCursors(s.st, nil)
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
