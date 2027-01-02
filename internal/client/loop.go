package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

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
	// queued counts the bytes of the server's messages; nil for the
	// session's own, which post only.
	queued *queueBytes
}

func (h handler) post(m any) bool {
	select {
	case h.ch <- m:
		return true
	case <-h.done:
		return false
	}
}

// postFrame is post for a message of the server's, on the reader's
// goroutine: it waits for the frame's bytes first, then for a place, so the
// connection is not read meanwhile. Both waits end with the connection.
func (h handler) postFrame(m any) {
	if h.queued != nil && !h.queued.take(frameSize(m), h.done) {
		return
	}
	h.post(m)
}

func (h handler) Notification(f proto.Frame) { h.postFrame(frameMsg{f}) }
func (h handler) ConnError(e *proto.Error)   { h.postFrame(connErrMsg{e}) }
func (h handler) Reply(c *proto.Call)        { h.postFrame(replyMsg{c}) }

// sessionState is what a session keeps across connections
// (docs/DESIGN.md §5.5 "keep the store").
type sessionState struct {
	store *store.Store
	// rlog is the read-state log (Config.ReadLog); nil discards.
	rlog *slog.Logger
	// over: the last Evict left the store past its budget (N38).
	over bool
	// typed are the times of your last typing updates (typingsend.go).
	typed typedTimes
	// userID is the identity of the latest sign-in; before the first, the
	// identity of the session Adopt took the outbox of, else "".
	userID string
	// reactSent is, by message, the list of the sets my reactions wrote
	// and got their result for that no record of my set has shown yet,
	// until the connection ends (reaction.go, B7; N178).
	reactSent map[proto.LogID]*mine
	// signedIn: a connection signed in once. After it, every end but
	// SignedOut reconnects (docs/DESIGN.md §5.5).
	signedIn bool
	// wasLive: a connection reached Live once; the next one is a
	// reconnect.
	wasLive bool
	// liveEra marks in the store the snapshots that come live (M4.2a8, B8).
	// It grows with each connection, from 1, and each time a room stops
	// being tracked (untrack): an older mark says nothing any more of what
	// may have come after its snapshot.
	liveEra uint64
	// tracks holds the tracked rooms (docs/DESIGN.md §6.3); a room without
	// one is direct.
	tracks map[string]*track
	// buffered is the raw size of what all recovery buffers hold
	// (BufferBytesMax). bufferWalk counts the rooms visited to find the
	// largest, for tests that bound the work.
	buffered, bufferWalk int
	// reading is the room open to read, "" for none; peeks are the rooms
	// read, and readAt the position of each at its join, where its R
	// starts (readroom.go).
	reading string
	peeks   map[string]*peek
	readAt  map[string]store.LogID
	// limits holds each room's history limit, for its recoveries and its
	// page loads, halved by a close on an oversized frame while one of the
	// room's requests was pending (N13, B7). It stays until the process
	// ends: across reconnects, a completed recovery, a reset of the room,
	// leaving it and another account.
	limits map[string]int
	// probeLimit is the limit of the next probe (0: PageLimit), halved by
	// a close on an oversized frame while the probe was pending; probeGaveUp
	// is set by such a close at MinPageLimit: no probe is sent again. Both
	// stay until the process ends (N6, N13).
	probeLimit  int
	probeGaveUp bool
	// askTooLarge counts the connections that a frame over the read limit,
	// maybe an ask's answer, ended since an ask was last answered: at
	// askTooLargeMax this session asks about no more rooms (askrooms.go).
	askTooLarge int
	// known is the latest position of each room, by user_id: the saved
	// C0 of Config.Positions, then each C reported in this process. A
	// sign-in seeds the user's untracked rooms from it (G7), so an
	// identity that comes back resumes where it was in this process. Kept
	// only with Config.Positions (D-m3).
	known map[string]map[string]proto.LogID
	// view is what was last sent of the watched room (view.go).
	view viewSent
	// quotes is what was last told of the named messages and authors
	// (quotes.go).
	quotes quotesSent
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
	// joinAnsweredRooms are the rooms whose room_join this connection was
	// answered, and when, with no list or left since that says they are not
	// joined (slice M3.10k1, B3, B5).
	joinAnsweredRooms map[string]time.Time
	// noRooms: the server lacks the rooms capability (§3.4: core only,
	// no record names a room), so a room has no mark (N127).
	noRooms bool
	// noList: the server refused the room list (N62), until a list comes:
	// the rooms are as without rooms (onlyRead).
	noList bool
	joined map[string]bool
	// The saved positions (saved.go).
	savedState
	// cursors are the read cursors the server sent, by room (cursor.go).
	cursors map[string]*serverCursor
	// send is what is kept of the cursors the session sends
	// (cursorsend.go).
	send cursorSends
	// threadNewest is the newest position known of each joined thread
	// that the session may mark "changed" (threadpos.go, M3.1a B3);
	// threadSent the threads marked, as RoomList and RoomMarks send them
	// (Changed).
	// noHistory: the server lacks the history capability, so no thread
	// is marked (B6).
	threadNewest map[string]store.LogID
	threadSent   map[string]bool
	noHistory    bool
	// dnd is your chosen status dnd, and mutes your mutes, as the server
	// sent them (§4.5): both silence the bell (bell.go). status is your
	// chosen status whole, statusKnown whether the server sent one and its
	// frame lists status (status.go, heedsStatus).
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
	// side is the joined rooms the sidebar draws, sent as RoomList
	// and RoomMarks (roomlist.go).
	side sidebar
	// people is what rebuilds the people index (people.go).
	people peopleState
	// members is the member list shown (members.go), and statusOn whether
	// the latest server frame of a connection that signed in lists status:
	// one that did not changes no list (M4.4a4 B8).
	members  memberState
	statusOn bool
	// typing are the others who type, of this connection (typing.go).
	typing typingState
}

// loop is the state of one connection.
type loop struct {
	s    *Session
	st   *sessionState
	ctx  context.Context
	wire // the connection: writes, pings, silence (wire.go)
	msgs chan any
	// queued is the bytes of the server's messages in msgs (queue.go).
	queued *queueBytes

	state  State
	server *proto.Server
	// store is st.store: nil until the session's first server frame, set
	// from the start on the connections after it.
	store   *store.Store
	authID  string
	grant   *auth.Grant // held from the lock to the auth result
	acquire sync.WaitGroup
	listID  string
	listed  bool
	// idle is the connection's idle report (idle.go), idleDue the timer of
	// its wait, which ends at idleAt.
	idle    idleReport
	idleDue *time.Timer
	idleAt  time.Time
	// told is what the server was last told of your typing (typingsend.go).
	told typingTold
	// joinSends are the rooms whose room_join the step noted, sent once the
	// outbox's lock is released (joinwrite.go).
	joinSends []string
	// updateIgnored: a room_update was ignored on this connection (N161).
	updateIgnored bool
	// statusListed: a server frame of this connection listed status. held
	// is what the server sent of status since the auth result while none
	// had; nil before that result, and once one has (status.go, N159).
	statusListed bool
	held         *heldStatus
	// uploadLimits are the newest server frame's limits on uploads (N106),
	// read once for each frame.
	uploadLimits proto.UploadLimits
	// statusIgnored: something of status was ignored, or held, on this
	// connection (heedsStatus, N159).
	statusIgnored bool
	// rl is this connection's one-room relists (relist.go). relisted: the
	// rooms one was asked for since the last full listing, so a repeated
	// frame or join for one asks once. adopting: the rooms adopt is
	// walking, for a parent cycle.
	rl       relistState
	relisted map[string]bool
	adopting map[string]bool
	adoptCtx adoptCtx
	// waitTop is, of each waiting room (waiting), the greatest log_id it
	// dropped on this connection, live or in a buffer a listing cut: its
	// recovery's H is at least that, so C never passes a dropped record
	// (spec 4.3.5 steps 1 and 2, I3). Bounded by the saved positions.
	waitTop map[string]store.LogID
	// waitLo is the least log_id of those: a start that has no tip pages
	// forward from it (V-P-4).
	waitLo map[string]store.LogID
	// liveTop is, of each joined room and room only read, the greatest
	// log_id of a live record counted on this connection while no recovery
	// buffered it (untracked, direct or live), or that a recovery's buffer
	// counted: the floor on H of a later track (N91, N165). Not the store's
	// head, which may come from an earlier connection (spec 4.3.5 step 1).
	liveTop map[string]store.LogID
	// probeID is the history request without room_id that finds the
	// rooms of a server without rooms (N6); "" when none is in flight.
	probeID string
	// probeSent is the limit probeID was sent with.
	probeSent int
	// probeLateID is a probe that timed out on this connection and whose
	// reply has not come: it stays a suspect at a close on an oversized
	// frame (N13), as a slow link reaches the read limit after
	// ReadTimeout. Its reply, when it comes, clears it and is dropped;
	// dropProbe forgets it. "" when none.
	probeLateID string
	// newIdentity: this connection signed in as another user than the
	// last one (a guest, D1).
	newIdentity bool
	timers      map[string]*time.Timer // each waiting request's timeout, by id
	dead        *time.Timer            // fires when the connection may be dead (wire.deadCheck)
	deadArmed   time.Time              // when dead was last set
	retry       time.Duration          // latest retry_after of an id-less error
	retryAt     time.Time              // when it came
	retryWhy    string                 // its message, raw server text
	// retryNow: an id-less error asked to retry at once (retry_after 0,
	// §1.1), as before a planned restart (N60).
	retryNow bool
	liveAt   time.Time // when the connection reached Live; zero before
	// viewDue is the coalescing wait before the next RoomView; nil when
	// none runs (view.go).
	viewDue *time.Timer
	// quoteDue is the wait before the next look at the named messages and
	// authors (quotes.go); nil when none is armed.
	quoteDue *time.Timer
	// peopleTimer is the wait before the next rebuild of the people index;
	// nil when none runs (people.go).
	peopleTimer *time.Timer
	// membersTimer is the wait before the member list is built again;
	// nil when none runs (members.go). membersReq is the id of its ask on
	// its way, membersTried whether the ask's try counts this connection,
	// and membersUnwritten whether its write failed on it.
	membersTimer                   *time.Timer
	membersReq                     string
	membersTried, membersUnwritten bool
	// typingDue fires at typingAt, when the next typist's time is up; nil
	// when none waits (typing.go).
	typingDue *time.Timer
	typingAt  time.Time
	// obDue fires at the next outbox mark, obAt (outboxstep.go); nil when
	// none. obGen counts the armings, so that a stale due message is told
	// apart.
	obDue *time.Timer
	obAt  time.Time
	obGen uint64
	// cursorDue fires when a cursor that waits for a time may go, at
	// cursorAt; nil when none. cursorDead: a write of one failed on this
	// connection (cursorsend.go).
	cursorDue  *time.Timer
	cursorAt   time.Time
	cursorDead bool
	// readCursors is what the latest server frame says of them
	// (proto.Server.ReadCursors), read once per frame: server.ext may be
	// large (cursorBlock).
	readCursors bool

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
	// statusAnswered is the number of the latest answered (M3.8a2 B4).
	statusAnswered int
	// cmdListReqs are the ext:command_list requests that wait for their
	// reply, by id (commandlist.go).
	cmdListReqs map[string]*commandListReq
	// njReq is the id of the not_joined room_list request that waits for
	// its reply; "" when none (notjoined.go). threadsReq is that of a
	// room's threads.
	njReq      string
	threadsReq string
	// asks are the asks for rooms no list has named (askrooms.go).
	asks asks

	// Recoveries on this connection (recover.go).
	byReq   map[string]*recovery // history request id -> its recovery
	pageReq map[string]*pageLoad // history request id -> its page load (paging.go)
	late    map[string]lateReq   // timed-out room requests, by id (late.go)
	lateIDs []string             // their ids, oldest first
	queue   []string             // rooms waiting for a slot, in order
	running int                  // slots in use
	pumping bool                 // pump runs
	// heads is the latest_log_id of each room in this connection's room
	// record frames: the H of its recoveries.
	heads map[string]store.LogID

	// For the log of how a connection ended (--debug).
	connAt time.Time // when the WebSocket opened; zero before
	cause  error     // the error that ended the connection, if any
	endAt  time.Time // when the read failed; zero: when logEnd runs
	logged bool      // logEnd ran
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
	l.st.side.state(st)
	l.sendRooms()
	l.emit(StateChanged{State: st, Reason: reason})
}

// end ends the connection. Run decides what follows: a reconnect, or the
// end of the session.
func (l *loop) end(st State, reason string, retry time.Duration) error {
	return l.endWith(&EndError{State: st, Reason: reason, RetryAfter: retry})
}

// endPermanent ends the connection with a failure that a retry cannot fix.
// Before the first sign-in the session ends, with no wait and its own
// words; after one it reconnects, and N61: within an id-less
// retry_after's wait it waits for what is left.
func (l *loop) endPermanent(reason string) error {
	var left time.Duration
	if l.st.signedIn {
		left = l.retryLeft()
	}
	return l.endWith(&EndError{State: Closed, Reason: reason, Brief: l.retryBrief(left, ""), RetryAfter: left, Permanent: true})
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
	ws, err := dial(l.ctx, &l.s.cfg, l.pong)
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
	l.open(l.ctx, ws, l.s.cfg.Frames, handler{ch: l.msgs, done: l.ctx.Done(), queued: l.queued}, l.s.log)
	defer l.conn.Close()
	go func() {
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
				return l.endRetry(fmt.Sprintf("no Apron server answered within %d s", int(ServerTimeout/time.Second)), "")
			}
		case <-deadC:
			wait, dead := l.deadCheck(l.deadArmed, time.Now())
			if !dead {
				l.dead.Reset(wait)
				l.deadArmed = time.Now()
				break
			}
			const why = "the server stopped answering"
			return l.endRetry(why, why)
		case <-l.pingTick():
			// §1: exactly {"method":"ping"}. A failed write shows up as a
			// lost connection.
			if err := l.sendPing(); err != nil {
				l.s.log.Debug("ping write failed", "err", err.Error())
			}
		case m := <-l.msgs:
			l.queued.give(frameSize(m))
			l.s.dropStaleRead(l)
			err := l.handle(m)
			if err != nil {
				return err
			}
			// docs/DESIGN.md §4.6: after each frame, and after timers and
			// commands, which can apply a whole buffer. viewDueMsg built
			// the view already, and quoteDueMsg looked at what is named:
			// arming again would do it once more. Neither changes what
			// the other shows, so after either neither wait is armed, or
			// the two would wake each other for as long as something is
			// named (found by the code review). When evict took
			// something, both are armed, whatever the message was: what
			// it built or told may show what went. The next turn takes
			// nothing, so this ends.
			took := l.evict()
			_, viewDue := m.(viewDueMsg)
			_, quoteDue := m.(quoteDueMsg)
			if took || !viewDue && !quoteDue {
				l.viewChanged()
				l.quotesChanged()
			}
			l.s.syncUnread(l.st, l.emit)
			l.typingStep()
			l.cursorStep()
			l.outboxStep()
			l.relistPump()
			l.askStep()
			l.peopleStep()
			l.memberStep()
			l.idleStep()
			l.typingSendStep()
		case f := <-l.s.cmds:
			l.s.dropStaleRead(l)
			f(l)
			l.evict()
			l.viewChanged()
			l.quotesChanged()
			l.s.syncUnread(l.st, l.emit)
			l.typingStep()
			l.cursorStep()
			l.outboxStep()
			l.relistPump()
			l.askStep()
			l.peopleStep()
			l.memberStep()
			l.idleStep()
			l.typingSendStep()
		case <-l.s.quotePoke:
			l.quotesChanged()
		case <-l.s.membersPoke:
			l.memberStep()
		case <-l.s.askPoke:
			l.outboxStep() // a post that is ready goes first (M3.10e B9)
			l.askStep()
		case <-l.s.typingPoke:
			l.typingSendStep()
		case <-l.s.obPoke:
			l.outboxStep()
		case <-l.s.idlePoke:
			l.idleStep()
		case <-l.s.watchPoke:
			l.s.dropStaleRead(l)
			l.openWatched()
			l.relistPump()
			if l.s.takeNew() {
				l.s.sendView(l.st, l.emit, true)
				l.s.sendTyping(l.st, l.emit, true) // M3.9b1 B8
				l.quotesChanged()
				// A Read made with the Watch comes with the same poke
				// (found by the code review: it waited for a frame).
				l.s.syncUnread(l.st, l.emit)
				l.cursorStep()
				l.memberStep()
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
			l.quotesChanged()
			l.s.syncUnread(l.st, l.emit)
			l.typingStep() // a dropped room takes its typists
			l.cursorStep()
			l.peopleStep() // a dropped room takes its members (B8)
			l.memberStep()
			l.typingSendStep()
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
		return l.endRetry(reason, brief)
	case timeoutMsg:
		return l.timeout(m.id)
	case historyTimeoutMsg:
		l.historyTimeout(m)
	case relistTimeoutMsg:
		l.relistTimeout(m)
	case relistWakeMsg:
		l.relistWake()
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
	case cursorDueMsg: // cursorStep follows
	case idleDueMsg: // idleStep follows
	case typingDueMsg: // typingStep follows
	case membersDueMsg:
		l.membersTimer = nil // memberStep follows
	case peopleDueMsg:
		l.peopleTimer = nil
	case viewDueMsg:
		l.viewDue = nil
		l.s.sendView(l.st, l.emit, false)
	case quoteDueMsg:
		l.quoteDue = nil
		l.s.sendQuotes(l.st, l.emit)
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
			// M4.4a1 B2: a field of a wrong type is as if left out, and
			// drops nothing else.
			u, err = proto.DecodeParams[proto.UserNotice](proto.Frame{Params: cleanNotice(f.Params)})
		}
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
	case proto.MethodActivity:
		l.activity(f) // §4.6
	case proto.MethodRoomUpdate:
		if l.store == nil {
			return nil
		}
		// N161: room_update belongs to the rooms capability (§1 "Unknown
		// names", §4, §4.2.3; §3.1: the latest server frame replaces the
		// last); a server that does not list it gets no room_update applied.
		if l.server == nil || !l.server.HasCapability("rooms") {
			if !l.updateIgnored {
				l.s.log.Debug("room_update ignored: the server does not list rooms")
			}
			l.updateIgnored = true
			return nil
		}
		if u, err := proto.DecodeParams[proto.RoomUpdate](f); err == nil {
			l.liveRoomUpdate(u)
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
	l.readCursors = srv.ReadCursors()
	l.uploadLimits = srv.UploadLimits()
	l.st.side.server(&srv)
	// ext:media: before ServerChanged, so the UI finds the new list.
	l.s.previews.list(srv.MediaOrigins())
	if !srv.HasCapability("rooms") {
		l.forgetRelists() // N161: no listing names a room now
		l.relisted = nil
		l.dropAsks() // M3.10e B8
	}
	l.sendRooms()
	l.emit(ServerChanged{Server: srv, OtherVersion: srv.Apron != 10 && srv.Apron != 11})
	if !srv.HasCapability("status") {
		// §3.1: the frame fully replaces the last; without status there
		// is no chosen status and no mutes, so nothing silences the bell
		// (found by the M2.2h5 spec review; the mutes by the M2 review).
		// N159: the first frame of a connection is followed by the
		// sign-in, which drops the mutes kept with the N102 hold
		// (signin.go). A request with mute, or a me request with
		// status, still waiting ends as NoMutes: its reply would be
		// worded from, or undo, the cleared state.
		if !first {
			l.st.dropMutes()
		}
		l.noMutes()
		l.idleNoStatus()
		if l.st.statusKnown {
			if !l.signedIn() {
				// M4.4a4 B8: the member list keeps yours as last known.
				l.st.members.yours = &YourStatus{Value: l.st.status, Known: true}
			}
			l.st.setStatus("", false, l.emit)
		}
	} else {
		l.statusListed = true
		l.applyHeld()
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

// Clamps of docs/DESIGN.md §9.8.
const (
	MinPing       = 5 * time.Second
	MaxPing       = 10 * time.Minute
	MinRetryAfter = time.Second
	MaxRetryAfter = time.Hour
)

// ClampRetryAfter clamps a server's retry_after (§1.1) to 1 s – 1 h
// (docs/DESIGN.md §9.8, S-L6).
func ClampRetryAfter(d time.Duration) time.Duration {
	return min(max(d, MinRetryAfter), MaxRetryAfter)
}

// after posts a timeout for request id.
func (l *loop) after(d time.Duration, id string) {
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.dropTimer(id)
	if l.timers == nil {
		l.timers = map[string]*time.Timer{}
	}
	l.timers[id] = time.AfterFunc(d, func() { h.post(timeoutMsg{id}) })
}

// dropTimer stops and forgets the timeout of request id: it was answered,
// timed out or forgotten, and a kept timer would only grow the map.
func (l *loop) dropTimer(id string) {
	if t, ok := l.timers[id]; ok {
		t.Stop()
		delete(l.timers, id)
	}
}

// forgetRequest forgets request id on the connection, and its timeout.
func (l *loop) forgetRequest(id string) {
	l.dropTimer(id)
	l.conn.Forget(id)
}

func (l *loop) stopTimers() {
	for _, t := range l.timers {
		t.Stop()
	}
	l.stopPing()
	if l.dead != nil {
		l.dead.Stop()
	}
	if l.quoteDue != nil {
		l.quoteDue.Stop()
	}
	if l.viewDue != nil {
		l.viewDue.Stop()
	}
	if l.obDue != nil {
		l.obDue.Stop()
	}
	if l.cursorDue != nil {
		l.cursorDue.Stop()
	}
	if l.idleDue != nil {
		l.idleDue.Stop()
	}
	l.stopRelists()
	if l.membersTimer != nil {
		l.membersTimer.Stop()
		l.membersTimer = nil
	}
	if l.peopleTimer != nil {
		l.peopleTimer.Stop()
	}
	if l.typingDue != nil {
		l.typingDue.Stop()
	}
}

func (l *loop) timeout(id string) error {
	l.dropTimer(id)
	if l.idleTimeout(id) || l.muteTimeout(id) || l.statusTimeout(id) || l.commandListTimeout(id) || l.notJoinedTimeout(id) || l.userAskTimeout(id) || l.askTimeout(id) || l.membersTimeout(id) {
		return nil
	}
	switch id {
	case l.probeID:
		// N6: as unsupported: the rooms come with their messages. Not
		// forgotten: its late reply clears probeLateID (N13).
		l.probeID, l.probeLateID = "", id
		l.s.log.Debug("no reply to the history request without room_id")
		return nil
	case l.authID:
		l.forgetRequest(id)
		return l.endRetry("no reply to sign-in from the server", "")
	case l.listID:
		// docs/DESIGN.md §5.3: nothing can proceed without the listing.
		// M2.1 adds the backoff that follows (V-P-9).
		l.forgetRequest(id)
		return l.endRetry("no room list from the server", "")
	}
	return nil
}

func (l *loop) reply(call *proto.Call) error {
	l.dropTimer(call.ID)
	res, err := call.Result()
	if l.idleReply(call.ID, err) || l.muteReply(call.ID, err) || l.statusReply(call.ID, res, err) || l.commandListReply(call.ID, res, err) || l.notJoinedReply(call.ID, res, err) || l.userAskReply(call.ID, res, err) || l.askReply(call.ID, res, err) || l.membersReply(call.ID, res, err) || l.relistReply(call.ID, res, err) || l.peekReply(call.ID, res, err) || l.joinReply(call.ID, err) || l.outboxReply(call.ID, res, err) {
		return nil
	}
	if l.lateReply(call.ID) {
		return nil // N13: the suspect's reply came within the read limit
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
	case l.probeLateID:
		// N6: timed out, so as unsupported; within the read limit (N13).
		l.probeLateID = ""
		l.s.log.Debug("late reply to the history request without room_id dropped")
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
					retry = clampedWait(pe) // §1.1, docs/DESIGN.md §5.5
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
					l.st.side.listingRefused()
					l.listed = false // as a first connection: nothing tracks
					l.st.noList = true
					l.goLive()
					return nil
				}
				return l.endReply("the server refused the room list: "+errMessage(pe), errMessage(pe), retry)
			}
			return l.endRetry("no room list from the server", "")
		}
		return l.applyList(res)
	}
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

// endRetry ends the connection Closed with reason. Within the wait of an
// id-less retry_after (N61) it waits for what is left and shows the
// server's message; otherwise no wait, and brief.
func (l *loop) endRetry(reason, brief string) error {
	return l.endWait(reason, brief, 0)
}

// endWait ends the connection Closed with reason, for an end that asks a
// wait of its own (an id'd retry_after reply). Within the wait of an
// id-less retry_after (N61) that is longer than own, it waits for what is
// left and shows the server's message; otherwise it waits own, with brief.
func (l *loop) endWait(reason, brief string, own time.Duration) error {
	return l.endWaitLeft(l.retryLeft(), reason, brief, own)
}

// N157: the longer of own and left wins, with its message. endWaitLeft is
// endWait with left, what is left of the id-less wait, read once by the
// caller.
func (l *loop) endWaitLeft(left time.Duration, reason, brief string, own time.Duration) error {
	if left > own {
		brief, own = l.retryBrief(left, brief), left
	}
	return l.endWith(&EndError{State: Closed, Reason: reason, Brief: brief, RetryAfter: own})
}

// endReply ends the connection Closed after an error reply whose message
// is msg, with own as the wait it asks (0 for none). N61: the message is
// the Brief only within an id-less retry_after's wait; else Reason is.
func (l *loop) endReply(reason, msg string, own time.Duration) error {
	left := l.retryLeft()
	brief := ""
	if left > 0 {
		brief = msg
	}
	return l.endWaitLeft(left, reason, brief, own)
}

// errMessage is the message of a server error reply as a reason says it:
// the message, else the error's name or code (as internal/ui's errText).
// A message with nothing visible in it (only spaces, controls or bidi
// marks, which sanitize drops on screen) counts as none.
func errMessage(pe *proto.Error) string {
	if strings.IndexFunc(pe.Message, visible) >= 0 {
		return pe.Message
	}
	if n := pe.Name(); n != "" {
		return n
	}
	return "error " + strconv.FormatInt(pe.Code, 10)
}

// visible reports a rune that shows on screen: a graphic rune but a space.
func visible(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }

// endLost ends the connection after a failed request write, the way the
// close path does (endRetry), with Reason and Brief "connection lost".
func (l *loop) endLost() error {
	const why = "connection lost"
	return l.endRetry(why, why)
}

// connError handles an error without an id (§1.1). N43: one that arrives
// before the server frame is handled the same way, not as a wrong first
// frame.
func (l *loop) connError(e *proto.Error) error {
	switch e.Code {
	case proto.CodeDenied:
		return l.end(SignedOut, e.Message, 0)
	case proto.CodeRetryAfter:
		l.asks.stopped = true // M3.10e B7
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
