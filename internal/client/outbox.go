package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The outbox of docs/DESIGN.md §5.4 (decision 4, P-M2, UX-5): every
// message post waits here until its result comes, so that a post is never
// lost, never posted twice by a blind retry, and never posted out of order.
// M2.3b1 takes message posts only; the other writes join it with the
// slices that add them. status and me {status} never go through it.
//
// The entries live on the Session behind a lock, so that Send never drops
// a post (s.cmds may be full) and returns its key at once. The session
// loop does every write, and never holds the lock while it writes.

// Times and counts of docs/DESIGN.md §5.4.
const (
	// NoReplyAfter: a post that waits this long for its result shows
	// `no reply` in the status bar (V-UX-12).
	NoReplyAfter = 6 * time.Second
	// StalledAfter: a post that waits this long shows `no reply yet` with
	// R and x, and holds its room's queue (docs/DESIGN.md §5.3).
	StalledAfter = 30 * time.Second
	// ResendWindow: a post written and not answered before the connection
	// dropped is sent again only when the next sign-in, as the same user,
	// is this soon after the write (N4).
	ResendWindow = 60 * time.Second
	// MaxRetryAfters: the retry_after replies in a row that fail a post
	// (N113).
	MaxRetryAfters = 3
)

// Post is a message to post (§3.5.1: a message request without
// message_id).
type Post struct {
	// RoomID is where it goes; "" for none: the server's default room
	// (§3.5.1), in a queue of its own.
	RoomID string
	// Text holds \n line endings only.
	Text string
	// Format is "plain" or "markdown"; "" is "plain".
	Format string
	// ReplyTo is the message_id it replies to; "" for none.
	ReplyTo string
	// Mentions are user_ids; none until M3.
	Mentions []string
}

// EntryState is where an outbox entry is (docs/DESIGN.md §5.4).
type EntryState uint8

const (
	// Queued: waiting to be written: the connection is down, the room is
	// still recovering, a post ahead of it has no result yet, or a
	// retry_after wait runs (RetryAt).
	Queued EntryState = iota
	// Sending: written on this connection; no result yet.
	Sending
	// Unconfirmed: written; the connection dropped before the result.
	Unconfirmed
	// Failed: waits for the user (R, x, e). Failure says why.
	Failed
)

func (s EntryState) String() string {
	return [...]string{"queued", "sending", "unconfirmed", "failed"}[s]
}

// FailCause is why an entry failed.
type FailCause uint8

const (
	// Rejected: the server answered with an error (Err), including codes
	// it does not know.
	Rejected FailCause = iota + 1
	// TooLarge: the server answered too_large (Err; P-m8).
	TooLarge
	// RateLimited: the third retry_after in a row (Err; N113).
	RateLimited
	// Expired: written, unanswered, and the next sign-in came more than
	// ResendWindow after the write (N4).
	Expired
	// OtherUser: made as MadeAs, and you are now Now (§1.2: deduplication
	// is per user_id). R sends it as a new post, with a new id.
	OtherUser
	// InvalidReply: the server's answer fits no shape of §1.1, so whether
	// it was posted is unknown. R sends it again with the same id.
	InvalidReply
)

func (c FailCause) String() string {
	return [...]string{"", "rejected", "too large", "rate limited", "expired", "other user", "invalid reply"}[c]
}

// Failure is why an entry failed.
type Failure struct {
	Cause FailCause
	// Err is the server's error (Rejected, TooLarge, RateLimited). Its
	// message is server text: sanitize it before display.
	Err *proto.Error
	// MadeAs and Now are user_ids (OtherUser).
	MadeAs, Now string
	// SameAccount: OtherUser after the account's user_id changed (§3.3.3
	// old; N114), not a sign-in as someone else.
	SameAccount bool
}

// OutboxEntry is one post in the outbox, as the UI sees it. It is a copy.
type OutboxEntry struct {
	// Key names the entry for RetrySend and DiscardSend. It stays the same
	// when the request id changes (R after OtherUser).
	Key   uint64
	Post  Post
	State EntryState
	// Written is when it was last written; zero when never.
	Written time.Time
	// NoReply: Sending for NoReplyAfter. Stalled: Sending for
	// StalledAfter; R writes it again with the same id.
	NoReply, Stalled bool
	// RetryAt is when a retry_after wait ends; zero when none runs, or once
	// the loop saw it end. R does nothing meanwhile: sending sooner goes
	// against the server's delay. A post failed by its third retry_after
	// keeps that answer's delay, and R makes it wait until then. Between connections nothing clears it:
	// a RetryAt in the past is a wait that is over.
	RetryAt time.Time
	// Held: it waits behind a post that is failed, stalled, or waiting
	// out a retry_after (`waiting for the message above`), as of the event.
	Held    bool
	Failure *Failure
	// MayBePosted: it failed after a write with no usable answer (N4:
	// Expired, InvalidReply, OtherUser once written), so the server may
	// have posted it; R, which sends it again with its id where it can,
	// keeps the mark. Its text sent as a new post (e) may post it twice.
	MayBePosted bool
}

// OutboxChanged is the whole outbox, in the order the posts were sent,
// after each change: a new post, a write, a result, a state change, the
// NoReplyAfter and StalledAfter marks, and the end of a retry_after wait.
// An entry whose post got its result is not in it any more.
type OutboxChanged struct {
	Entries []OutboxEntry
	// Confirmed are the posts whose result came since the last event. Its
	// broadcast may not have come, and may never (N115): after a resend
	// that the server deduplicated, or in a room without history. The UI
	// tells when the store lacks the message.
	Confirmed []Confirmed
}

// Confirmed is a post that got its result: it was posted.
type Confirmed struct {
	Key  uint64
	Post Post
	// MessageID is the result's message_id (§3.5.1: "It is the
	// confirmation"); "" when the result had none.
	MessageID string
	// Resent: it was written more than once, so the result may be a
	// deduplicated one with no broadcast of its own (§1.2, N115).
	Resent bool
	// User is the user_id it was posted as.
	User string
	// Held: the store held the message when the result came, from its
	// broadcast or a recovery. The UI shows a post that is not held as
	// sent until its message arrives (N115; slice M2.3b2), without waiting
	// for the next RoomView to tell.
	Held bool
}

func (OutboxChanged) event() {}

// postParams are the params of a message post (§3.5.1; reply_to bare,
// §3.5.4; mentions, §3.5.5).
type postParams struct {
	RoomID  string   `json:"room_id,omitzero"`
	Body    postBody `json:"body"`
	ReplyTo *msgRef  `json:"reply_to,omitzero"`
}

type postBody struct {
	Text     string   `json:"text"`
	Format   string   `json:"format"`
	Mentions []string `json:"mentions,omitzero"`
}

type msgRef struct {
	MessageID string `json:"message_id"`
}

func paramsOf(p Post) postParams {
	pp := postParams{RoomID: p.RoomID, Body: postBody{Text: p.Text, Format: p.Format}}
	if len(p.Mentions) > 0 {
		pp.Body.Mentions = slices.Clone(p.Mentions)
	}
	if p.ReplyTo != "" {
		pp.ReplyTo = &msgRef{p.ReplyTo}
	}
	return pp
}

type entry struct {
	key    uint64
	post   Post
	params postParams
	reqID  string
	// prevIDs are the ids it was written with before R gave it a new one
	// (OtherUser): a late result to one of them still means it was posted.
	prevIDs []string
	// user is the user_id it was made as; "" before the first sign-in of
	// the process: it takes that sign-in's identity (agreed for M2.3b1).
	user    string
	state   EntryState
	written time.Time
	// writtenWall is written on the wall clock: the 60 s rule reads both,
	// since the monotonic clock stops while the machine sleeps.
	writtenWall time.Time
	noReply     bool
	stalled     bool
	retryAt     time.Time
	// retries counts the retry_after replies in a row (N113).
	retries int
	// writes counts the writes that may have reached the server.
	writes int
	// maybe: it failed with no usable answer after a write (Expired,
	// InvalidReply, OtherUser once written), so it may have been posted;
	// R keeps it.
	maybe bool
	fail  *Failure
	// rewrite: R on a stalled post: write it again with the same id.
	rewrite bool
	// sameAccount: in flight when the account's user_id changed (N114);
	// its failure says so when its answer comes.
	sameAccount bool
}

// outbox is the Session's outbox. mu guards everything in it.
type outbox struct {
	mu      sync.Mutex
	seq     uint64
	entries []*entry // in the order sent
	// user is the user_id of the latest sign-in; "" before the first.
	user  string
	dirty bool // changed since the last OutboxChanged
	// forget are the ids of posts discarded while sending: the loop drops
	// their calls.
	forget []string
	// confirmed are the results since the last OutboxChanged.
	confirmed []Confirmed
}

// ErrEmptyPost: a post without text is invalid_params (§3.5.1).
var ErrEmptyPost = errors.New("client: a post needs text")

// Send adds a post to the outbox and returns its key at once; the session
// loop writes it when it can (docs/DESIGN.md §5.4). A post whose frame
// would exceed proto.MaxFrameSize encoded is not queued: the error is a
// *proto.TooLargeError with its size, and the text stays with the caller
// (P-m8).
func (s *Session) Send(p Post) (uint64, error) {
	if p.Text == "" {
		return 0, ErrEmptyPost
	}
	if p.Format == "" {
		p.Format = "plain"
	}
	p.Mentions = slices.Clone(p.Mentions)
	e := &entry{post: p, params: paramsOf(p), reqID: proto.NewRequestID()}
	if _, err := proto.EncodeRequest(e.reqID, proto.MethodMessage, e.params); err != nil {
		return 0, err
	}
	ob := &s.ob
	ob.mu.Lock()
	ob.seq++
	e.key, e.user = ob.seq, ob.user
	ob.entries = append(ob.entries, e)
	ob.dirty = true
	ob.mu.Unlock()
	s.pokeOutbox()
	return e.key, nil
}

// Adopt takes over old's outbox, before Run: s is the session started for
// the same server after old ended, as after a sign-in from inside the UI
// to a server that was signed out (docs/DESIGN.md §7.1; slice M2.3d2).
// Every post keeps its key and request id, as §1.2 asks of a retry also
// across reconnects (the server deduplicates by user_id and id), and s
// treats them as a reconnect would (docs/DESIGN.md §5.4, §5.5): at its
// sign-in, SignedIn.Previous is old's identity, those of another user
// fail (docs/DESIGN.md §5.7), the unconfirmed obey the 60 s rule (N4)
// from the time written, and the queued go once their rooms are ready. A
// failed post stays failed until RetrySend. old must have ended: returned
// from Run, or emitted its last StateChanged (SignedOut, or a failure
// that ends it); s must not have started.
func (s *Session) Adopt(old *Session) error {
	switch {
	case s.ran.Load():
		return errors.New("client: Adopt after Run")
	case old == s || !old.ended.Load():
		return errors.New("client: Adopt of a session that has not ended")
	}
	// Both at once: a Send or R on old meanwhile is neither lost nor
	// kept twice. s has not run, so nothing else holds its lock.
	old.ob.mu.Lock()
	defer old.ob.mu.Unlock()
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	if len(ob.entries) > 0 || ob.seq > 0 {
		// Its keys would collide with old's.
		return errors.New("client: Adopt after Send")
	}
	ob.entries, ob.seq, ob.user = old.ob.entries, old.ob.seq, old.ob.user
	ob.dirty = len(ob.entries) > 0
	old.ob.entries = nil
	// The identity old signed in as, so that s's first sign-in reports
	// it as Previous (docs/DESIGN.md §5.7, N84). old.st is set by Run,
	// which has returned (ended).
	if old.st != nil {
		s.adopted = old.st.userID
	}
	return nil
}

// RetrySend is R (docs/DESIGN.md §5.4). On a failed entry it sends the
// failed entries of its queue again, from the head, oldest first: with
// the same id, or as a new post with a new id when it was made as another
// user than the current one. On a stalled entry it writes the same frame
// again, with the same id. On an entry held behind its queue's head, it
// acts on that head (V-UX-7: R on either). Otherwise it does nothing; in
// particular during a retry_after wait.
func (s *Session) RetrySend(key uint64) {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	e := ob.find(key)
	if e == nil {
		return
	}
	if h := ob.head(e.post.RoomID); e.state == Queued && h != e {
		e = h
	}
	switch {
	case e.state == Failed:
		for _, q := range ob.entries {
			if q.post.RoomID != e.post.RoomID || q.state != Failed {
				continue
			}
			// A RateLimited entry keeps the delay of its last answer: R
			// waits it out.
			q.state, q.fail, q.retries = Queued, nil, 0
			if q.user != ob.user && ob.user != "" {
				// §1.2: deduplication is per user_id; a new operation.
				q.prevIDs = append(q.prevIDs, q.reqID)
				q.user, q.reqID = ob.user, proto.NewRequestID()
				q.retryAt = time.Time{} // the previous user's wait
			}
			// Answered or given up: the 60 s rule runs again from its next
			// write.
			q.written, q.writtenWall = time.Time{}, time.Time{}
		}
	case e.state == Sending && e.stalled && e.user != ob.user:
		// In flight across an identity change: written again it would be
		// a new operation (§1.2). It fails, and R then sends it as one.
		ob.otherUser(e, e.sameAccount)
	case e.state == Sending && e.stalled:
		e.rewrite = true
	default:
		return
	}
	ob.dirty = true
	s.pokeOutbox()
}

// head is the first entry of a room's queue; nil when it has none.
func (ob *outbox) head(room string) *entry {
	for _, e := range ob.entries {
		if e.post.RoomID == room {
			return e
		}
	}
	return nil
}

// DiscardSend is x: it removes one entry, and its queue moves on. It
// returns the entry, so that e (edit and resend) can take its text. A
// post being written as it is discarded may still be posted; its result
// is then ignored.
func (s *Session) DiscardSend(key uint64) (OutboxEntry, bool) {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	i := slices.IndexFunc(ob.entries, func(e *entry) bool { return e.key == key })
	if i < 0 {
		return OutboxEntry{}, false
	}
	out := ob.entries[i].view(false)
	if e := ob.entries[i]; e.state == Sending {
		// No reply yet: it may still be posted, also after the post
		// behind it (docs/DESIGN.md §5.4); its call goes.
		ob.forget = append(ob.forget, e.reqID)
	}
	ob.entries = slices.Delete(ob.entries, i, i+1)
	ob.dirty = true
	s.pokeOutbox()
	return out, true
}

func (s *Session) pokeOutbox() {
	select {
	case s.obPoke <- struct{}{}:
	default:
	}
}

func (ob *outbox) find(key uint64) *entry {
	for _, e := range ob.entries {
		if e.key == key {
			return e
		}
	}
	return nil
}

func (e *entry) view(held bool) OutboxEntry {
	v := OutboxEntry{Key: e.key, Post: e.post, State: e.state, Written: e.written, NoReply: e.noReply, Stalled: e.stalled, RetryAt: e.retryAt, Held: held, MayBePosted: e.maybe}
	v.Post.Mentions = slices.Clone(e.post.Mentions)
	if e.fail != nil {
		f := *e.fail
		v.Failure = &f
	}
	return v
}

// holds reports a head that keeps the posts behind it waiting for the
// user or for time (docs/DESIGN.md §5.4 "Order").
func (e *entry) holds(now time.Time) bool {
	return e.state == Failed || e.stalled || e.retryAt.After(now)
}

// snapshot returns the outbox as an event, when it changed. ob.mu held.
func (ob *outbox) snapshot(now time.Time) (OutboxChanged, bool) {
	if !ob.dirty {
		return OutboxChanged{}, false
	}
	ob.dirty = false
	ev := OutboxChanged{Entries: make([]OutboxEntry, 0, len(ob.entries)), Confirmed: ob.confirmed}
	ob.confirmed = nil
	held := map[string]bool{}
	seen := map[string]bool{}
	for _, e := range ob.entries {
		q := e.post.RoomID
		ev.Entries = append(ev.Entries, e.view(seen[q] && held[q]))
		if !seen[q] {
			seen[q], held[q] = true, e.holds(now)
		}
	}
	return ev, true
}

// emitOutbox sends OutboxChanged when the outbox changed.
func (s *Session) emitOutbox(emit func(Event)) {
	s.ob.mu.Lock()
	ev, ok := s.ob.snapshot(time.Now())
	s.ob.mu.Unlock()
	if ok {
		emit(ev)
	}
}

// outboxDueMsg: an outbox mark or a retry_after wait is due. gen is the
// arming it belongs to (loop.obGen).
type outboxDueMsg struct{ gen uint64 }

// outboxStep runs after each step of the loop: it notes the marks that
// passed, writes the heads that can go, arms the timer for the next mark,
// and reports a change.
func (l *loop) outboxStep() {
	ob := &l.s.ob
	now := time.Now()
	ob.mu.Lock()
	for _, e := range ob.entries {
		if e.state != Sending {
			continue
		}
		if !e.noReply && now.Sub(e.written) >= NoReplyAfter {
			e.noReply, ob.dirty = true, true
		}
		if !e.stalled && now.Sub(e.written) >= StalledAfter {
			e.stalled, ob.dirty = true, true
		}
	}
	for _, e := range ob.entries {
		if !e.retryAt.IsZero() && !e.retryAt.After(now) {
			e.retryAt, ob.dirty = time.Time{}, true // the wait is over
		}
	}
	todo := l.writable(now)
	forget := ob.forget
	ob.forget = nil
	ob.mu.Unlock()
	for _, id := range forget {
		l.conn.Forget(id)
	}
	for _, e := range todo {
		l.write(e)
	}
	l.armOutbox()
	l.s.emitOutbox(l.emit)
}

// writable returns the entries to write now: each queue's head, when the
// connection is live and the room is ready, and a stalled head that R
// asked to write again. They are marked Sending. ob.mu held.
func (l *loop) writable(now time.Time) []*entry {
	if l.state != Live {
		return nil
	}
	ob := &l.s.ob
	var todo []*entry
	seen := map[string]bool{}
	for _, e := range ob.entries {
		q := e.post.RoomID
		if seen[q] {
			continue
		}
		seen[q] = true
		switch e.state {
		case Queued, Unconfirmed:
			if e.retryAt.After(now) || !l.ready(q) || e.user != ob.user {
				continue
			}
		case Sending:
			// Never as another user than it was made as (§1.2): R that came
			// just before an identity change does not count.
			if !e.rewrite || e.user != ob.user {
				continue
			}
		default:
			continue
		}
		todo = append(todo, e)
	}
	return todo
}

// ready reports a room whose posts may be written: one that is not
// tracked, or whose recovery completed or failed. A queued post waits for
// the recovery so that it follows what the room missed; an unconfirmed
// one, so that the recovered room may show whether it went through
// (docs/DESIGN.md §5.4). A failed recovery does not hold posts: the 60 s
// rule already bounds a resend (agreed for M2.3b1). A post without
// room_id needs only a live connection.
func (l *loop) ready(room string) bool {
	switch l.phase(room) {
	case PhaseDirect, PhaseLive, PhaseFailed:
		return true
	}
	return false
}

// write writes one entry. The lock is not held during the write.
func (l *loop) write(e *entry) {
	ob := &l.s.ob
	ob.mu.Lock()
	if ob.find(e.key) != e {
		// Discarded after it was picked, while another post was being
		// written (found by the re-check of the review fixes).
		ob.mu.Unlock()
		return
	}
	prev, id, params := e.state, e.reqID, e.params
	e.state, e.rewrite = Sending, false
	ob.mu.Unlock()

	_, err := l.request(id, proto.MethodMessage, params)

	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.dirty = true
	switch {
	case err == nil:
		now := time.Now()
		e.written, e.writtenWall = now, now.Round(0)
		e.writes++
		e.noReply, e.stalled, e.retryAt, e.rewrite = false, false, time.Time{}, false
	case errors.Is(err, proto.ErrClosed):
		// Never written: it is as it was, and goes on the next connection.
		e.state = prev
		if prev == Sending {
			e.state = Unconfirmed // a rewrite of a post written before
		}
	default:
		// The write failed part way, or timed out: the server may have
		// read it. The connection is going (wire.errWrite).
		l.s.log.Debug("post write failed", "err", err.Error())
		now := time.Now()
		e.state, e.written, e.writtenWall = Unconfirmed, now, now.Round(0)
		e.writes++
	}
}

// armOutbox arms the timer for the next mark: NoReplyAfter, StalledAfter,
// or the end of a retry_after wait.
func (l *loop) armOutbox() {
	ob := &l.s.ob
	var next time.Time
	note := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	now := time.Now()
	ob.mu.Lock()
	for _, e := range ob.entries {
		switch {
		case e.state == Sending && !e.noReply:
			note(e.written.Add(NoReplyAfter))
		case e.state == Sending && !e.stalled:
			note(e.written.Add(StalledAfter))
		case e.state == Queued && e.retryAt.After(now):
			note(e.retryAt)
		}
	}
	ob.mu.Unlock()
	if l.obDue != nil && next.Equal(l.obAt) {
		return // armed for it already
	}
	if l.obDue != nil {
		l.obDue.Stop()
		l.obDue = nil
	}
	l.obGen++
	l.obAt = next
	if next.IsZero() {
		return
	}
	h, gen := handler{ch: l.msgs, done: l.ctx.Done()}, l.obGen
	l.obDue = time.AfterFunc(max(time.Until(next), 0), func() { h.post(outboxDueMsg{gen}) })
}

// outboxDue takes a due message: only the latest arming's ends the timer.
func (l *loop) outboxDue(m outboxDueMsg) {
	if m.gen == l.obGen {
		l.obDue, l.obAt = nil, time.Time{}
	}
}

// outboxReply takes the reply to a post; false when id is no post's.
func (l *loop) outboxReply(id string, res jsontext.Value, err error) bool {
	ob := &l.s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	i := slices.IndexFunc(ob.entries, func(e *entry) bool { return e.reqID == id })
	prev := i < 0
	if prev {
		i = slices.IndexFunc(ob.entries, func(e *entry) bool { return slices.Contains(e.prevIDs, id) })
	}
	if i < 0 {
		return false
	}
	e := ob.entries[i]
	var pe *proto.Error
	switch {
	case err == nil:
		// Posted, whatever state the entry was in meanwhile (failed by an
		// identity change, say), also under an id R replaced: its
		// broadcast is the message (§1), if it comes (N115).
		var r struct {
			MessageID string `json:"message_id"`
		}
		_ = proto.Unmarshal(res, &r) // best effort: a body of the wrong shape leaves the id empty
		msgID, perr := proto.ParseLogID(r.MessageID)
		if perr != nil {
			r.MessageID = "" // §2.1: a message_id is a log_id
		}
		if prev && e.state == Sending {
			ob.forget = append(ob.forget, e.reqID) // its answer no longer matters
		}
		done := Confirmed{Key: e.key, Post: e.view(false).Post, MessageID: r.MessageID, Resent: e.writes > 1, User: e.user}
		if perr == nil {
			// Delivered: a snapshot only embedded in a reply is no row of
			// the room (N25), so the post would show nowhere.
			m, ok := l.st.store.Message(msgID)
			done.Held = ok && m.Delivered
		}
		ob.confirmed = append(ob.confirmed, done)
		ob.entries = slices.Delete(ob.entries, i, i+1)
	case prev, e.state != Sending:
		// An error for an id R replaced, or for an entry the user or an
		// identity change already dealt with.
		return true
	case errors.Is(err, proto.ErrInvalidReply):
		// Found by the code review: no call is left to answer it.
		e.state, e.fail, e.maybe = Failed, &Failure{Cause: InvalidReply}, true
	case !errors.As(err, &pe):
		// Lost with the connection: the disconnect marks it.
		return true
	case e.user != ob.user:
		// Written before an identity change; it waited for its answer.
		ob.otherUser(e, e.sameAccount)
	case pe.Code == proto.CodeRetryAfter:
		// N113: taken as not executed; wait, then the same id and params.
		e.retries++
		d, _ := pe.RetryAfter() // absent or invalid: the least wait
		e.state, e.retryAt = Queued, time.Now().Add(ClampRetryAfter(d))
		if e.retries >= MaxRetryAfters {
			// The third fails it; its delay is kept, and R waits it out
			// (agreed for M2.3b1, after the spec review).
			e.state, e.fail = Failed, &Failure{Cause: RateLimited, Err: pe}
		}
	case pe.Code == proto.CodeTooLarge:
		e.state, e.fail = Failed, &Failure{Cause: TooLarge, Err: pe}
	default:
		e.state, e.fail = Failed, &Failure{Cause: Rejected, Err: pe}
	}
	e.noReply, e.stalled, e.rewrite = false, false, false
	ob.dirty = true
	return true
}

// outboxLost runs when the connection ended: what was written and not
// answered becomes unconfirmed (docs/DESIGN.md §5.5).
func (s *Session) outboxLost() {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, e := range ob.entries {
		if e.state == Sending {
			e.state, e.noReply, e.stalled, e.rewrite = Unconfirmed, false, false, false
			ob.dirty = true
		}
	}
}

// outboxSignedIn runs at each sign-in as user (docs/DESIGN.md §5.4): an
// entry made before the first sign-in takes it; one made as another user
// fails, as does an unconfirmed one written more than ResendWindow ago
// (N4). The rest are written once their rooms are ready.
func (l *loop) outboxSignedIn(user string) {
	ob := &l.s.ob
	now := time.Now()
	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.user = user
	for _, e := range ob.entries {
		switch {
		case e.user == "":
			e.user = user // agreed for M2.3b1: it was never written
		case e.user != user:
			ob.otherUser(e, false)
		case ob.back(e) && e.state == Queued:
			// Back, never written: it goes once its room is ready. Back and
			// unconfirmed falls through to the 60 s rule below.
		case e.state == Unconfirmed && e.elapsed(now) > ResendWindow:
			// N4: the server may have forgotten the id by now.
			e.state, e.fail, e.maybe = Failed, &Failure{Cause: Expired}, true
			ob.dirty = true
		}
	}
}

// elapsed is the time since e was written, by the monotonic clock or the
// wall clock, whichever is longer: the monotonic one stops while the
// machine sleeps, and an hour asleep must not read as 5 s (N4; found by
// the spec review).
func (e *entry) elapsed(now time.Time) time.Duration {
	return max(now.Sub(e.written), now.Round(0).Sub(e.writtenWall))
}

// outboxIdentity is step 2 of docs/DESIGN.md §5.7: the connection acts as
// user from now on, and every entry of another identity fails. same: the
// same account under a new user_id (§3.3.3 old; N114). A post in flight
// waits for its answer (found by the code review): failed now, R could
// post it a second time as the new user.
func (l *loop) outboxIdentity(user string, same bool) {
	ob := &l.s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.user = user
	now := time.Now()
	for _, e := range ob.entries {
		switch {
		case e.user != user && e.state == Sending:
			// It waits for its answer (above); no rewrite as the new user.
			e.rewrite, e.sameAccount = false, same
		case e.user != user:
			ob.otherUser(e, same)
		case e.user == user && ob.back(e) && e.state == Unconfirmed && e.elapsed(now) > ResendWindow:
			e.state, e.fail, e.maybe = Failed, &Failure{Cause: Expired}, true // N4
		}
	}
}

// back returns an entry failed as another user's to where it was, now that
// its user is signed in again (agreed in the M2.3b1 spec review): queued
// when it was never written, else unconfirmed, for the 60 s rule to
// decide. It reports whether it did. ob.mu held.
func (ob *outbox) back(e *entry) bool {
	if e.state != Failed || e.fail == nil || e.fail.Cause != OtherUser {
		return false
	}
	e.state, e.fail, ob.dirty = Queued, nil, true
	if !e.written.IsZero() {
		e.state = Unconfirmed
	}
	return true
}

// otherUser fails e as made by another user than ob.user. ob.mu held.
func (ob *outbox) otherUser(e *entry, same bool) {
	if e.fail != nil && e.fail.Cause == OtherUser && e.fail.Now == ob.user {
		return
	}
	e.state, e.fail = Failed, &Failure{Cause: OtherUser, MadeAs: e.user, Now: ob.user, SameAccount: same}
	e.maybe = e.maybe || !e.written.IsZero()
	// A retry_after wait is kept: if its user comes back, it still holds
	// (found by the re-check of the review fixes).
	e.noReply, e.stalled, e.rewrite = false, false, false
	ob.dirty = true
}
