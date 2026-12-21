package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The outbox of docs/DESIGN.md §5.4 (decision 4, P-M2, UX-5): every
// write waits here until its result comes, so that it is never lost, never
// sent twice by a blind retry, and never sent out of order. A post is an
// entry's default form (Send); any other write is a write (enqueue): a
// method, a builder of its params from the current state, and, for a write
// that sets state, the "already holds" and "changed meanwhile" tests of
// §5.4 (V-P-6). The M3 slices add the writes. status and me {status} never
// go through it: they stay one-shot requests.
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
	// Mentions are the user_ids of the members the text names (M3.3a1).
	Mentions []string
}

// Command is a command line to run on the server (§4.1: a message's params,
// with the line as typed in body.text; docs/DESIGN.md §5.4, slice M3.1b2).
type Command struct {
	// RoomID is the room or thread it is for; "" for none (left out).
	RoomID string
	// Text is the line as typed, slash included; line breaks are kept
	// (N144).
	Text string
	// Mentions are the user_ids of every @ token of the line, members or not
	// (M3.3a1, N167).
	Mentions []string
	// ReplyTo is the message_id the line replies to; "" for none (§3.5.4,
	// §4.1; M3.4a1, B11).
	ReplyTo string
}

// ErrNoCommands is the message of the error a command ends with when the
// connection it would be written to lacks the command capability (§4: a
// capability's request is never sent without it; B8 of slice M3.1b2).
const ErrNoCommands = "this server has no commands"

// ErrNoRooms is the message of the error a join, leave, room_set, add or
// remove ends with when the connection it would be written to lacks the
// rooms capability (§4, as ErrNoCommands; N146). Its words name a join or
// leave alone; a2 to a4 word it for their writes (M3.2a1, B5).
const ErrNoRooms = "this server has no rooms to join or leave"

// ErrOldServer is the message of the error a room change, add or remove
// ends with when the connection it would be written to is a server whose
// frame says an apron below the version that defines it (10 for a
// room_set with room_id, 7 for a room_join or room_leave with user_id): an
// older server would misread it (N158; M3.2a1, B9). Its words are a2 to
// a4's to word, as ErrNoRooms's.
const ErrOldServer = "this server is too old for that"

// CommandDone is a command that ended: its result came (Err nil), or it
// ended with an error, which is no failed entry (docs/DESIGN.md §5.4).
type CommandDone struct {
	Key     uint64
	Command Command
	// Err is the server's error, or the client's own for a connection
	// without commands (ErrNoCommands as its message). Its message is
	// server text: sanitize it before display.
	Err *proto.Error
	// OtherUser: it was written as another user than the one signed in
	// now, and refused after the connection changed user (§3.3.3): the UI
	// does not put its line back into this user's input (found by the
	// re-check of fix/failed-post-resent).
	OtherUser bool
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
	// Changed: a write that sets state found its record changed since the
	// snapshot it was based on, to something other than it sets
	// (docs/DESIGN.md §5.4 "changed meanwhile"). It was not sent (again):
	// one written before may have been applied before the change
	// (MayBePosted).
	Changed
	// NoCommands: a command written on an earlier connection, with no
	// answer, and the connection it would be written to again lacks the
	// command capability (slice M3.1b2, B8). It may have run (MayBePosted).
	NoCommands
	// NoRoomsCapability: a join or leave written on an earlier connection,
	// with no answer, and the connection it would be written to again
	// lacks the rooms capability (N146, as NoCommands), or a room change,
	// add or remove written on an earlier connection, or stalled on this
	// one, whose server frame now says an apron too old for it (N158: no
	// new cause, since lacks covers both). It may have run (MayBePosted).
	NoRoomsCapability
	// Unavailable: a save whose message the session no longer holds when it
	// is checked (evicted, never loaded, or forgotten), or, for an edit or
	// a move, whose latest snapshot's body does not decode whole (its body
	// would be sent cut down) or does not encode again (readSnap): not
	// sent, never built from its base (slice M3.5a1, B5).
	Unavailable
	// NoEdit: a save whose connection's server frame lacks the edit
	// capability (B6, as N146's): never written there. It may have been
	// applied when written on an earlier connection (MayBePosted).
	NoEdit
)

func (c FailCause) String() string {
	return [...]string{"", "rejected", "too large", "rate limited", "expired", "other user", "invalid reply", "changed meanwhile", "no commands", "no rooms", "unavailable", "no edit"}[c]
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

// OutboxEntry is one entry in the outbox, a post or another write, as the
// UI sees it. It is a copy.
type OutboxEntry struct {
	// Key names the entry for RetrySend and DiscardSend. It stays the same
	// when the request id changes (R after OtherUser).
	Key uint64
	// Method is the write's method: proto.MethodMessage for a post, whose
	// Post this is, or for a save (Save not nil), whose Post is zero;
	// another for the other writes of M3, whose Post is zero.
	Method string
	Post   Post
	// Command is the line of a command (Method proto.MethodCommand), whose
	// Post is zero.
	Command Command
	// Name is the name a name write (Method proto.MethodMe) sets; its
	// Post and Command are zero.
	Name string
	// Room is the room of a join or leave (Method proto.MethodRoomJoin or
	// proto.MethodRoomLeave) or of an add or remove with a User, or of a
	// change of a room (Method proto.MethodRoomSet, Create false), or the
	// parent of a create of a thread (Create); its Post and Command are
	// zero.
	Room string
	// User is the user_id of an add or remove (Method proto.MethodRoomJoin
	// or proto.MethodRoomLeave); "" for a join or leave of yourself.
	User string
	// Create, Private and Fields are what a room_set entry sets (slice
	// M3.2a1): a create or a change, whether the room is made private, and
	// the fields given.
	Create, Private bool
	Fields          RoomFields
	State           EntryState
	// Written is when it was last written; zero when never.
	Written time.Time
	// NoReply: Sending for NoReplyAfter. Stalled: Sending for
	// StalledAfter; R writes it again with the same id.
	NoReply, Stalled bool
	// HeardSince: Stalled, and the server was heard (a frame or a pong)
	// since its write, with no answer to it (fix-stalled-command-no-row,
	// F8). It says no more than that: a link that dies silently after one
	// frame heard since the write still sets it. Set at the loop's step
	// after the frame or pong. With nothing heard it stays unset until the
	// dead-link check ends the connection (docs/DESIGN.md §5.2 step 3);
	// the entry is then sent again with its id if the next sign-in comes
	// within ResendWindow of the write, and fails otherwise (N4). The UI
	// drops an entry with no row on it, never on Stalled alone.
	HeardSince bool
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
	// Save is a save's (Method proto.MethodMessage, Post zero); nil for any
	// other entry (slice M3.5a1).
	Save *SaveInfo
	// MayBePosted: it failed after a write with no usable answer (N4:
	// Expired, InvalidReply, OtherUser once written), so the server may
	// have posted it; R, which sends it again with its id where it can,
	// keeps the mark. The one exception: R on an entry failed as OtherUser
	// over a failure of its own takes that failure's mark, so a post the
	// server refused loses the mark another user's sign-in gave it. Its text
	// sent as a new post (e) may post it twice.
	MayBePosted bool
}

// OutboxChanged is the whole outbox, in the order the entries were made,
// after each change: a new entry, a write, a result, a state change, the
// NoReplyAfter and StalledAfter marks, and the end of a retry_after wait.
// An entry that got its result is not in it any more.
type OutboxChanged struct {
	Entries []OutboxEntry
	// Confirmed are the posts whose result came since the last event. Its
	// broadcast may not have come, and may never (N115): after a resend
	// that the server deduplicated, or in a room without history. The UI
	// tells when the store lacks the message.
	Confirmed []Confirmed
	// Commands are the commands that ended since the last event.
	Commands []CommandDone
	// Names are the name writes that ended since the last event (slice
	// M3.1b3).
	Names []NameDone
	// Memberships are the joins and leaves that ended since the last
	// event (slice M3.1d1).
	Memberships []MembershipDone
	// RoomSets are the creates and changes of rooms, and Members the adds
	// and removes of someone, that ended since the last event (slice
	// M3.2a1).
	RoomSets []RoomSetDone
	Members  []MemberDone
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

// write is an outbox write other than a post (docs/DESIGN.md §5.4). check
// and build run on the session loop, except build of a creating write,
// which enqueue calls once with a nil state, and enqueueMeasured's one
// build with a nil state of a write that sets state, to measure its
// frame: a build must not read st when it is nil. method, queue and creates
// may run on any goroutine: they read only the write's own fields.
type write interface {
	// method is the request's method.
	method() string
	// queue names the queue it waits in: a room_id, "" for none. A queue's
	// head waits for its room to be ready, as a post does.
	queue() string
	// creates: a creating write (§5.4 "R on a failed entry"): built once,
	// never checked, and R sends it again with the same id (a new one when
	// made as another user, as for a post). Otherwise it sets state: it is
	// an intent, checked before each write but R's rewrite of a stalled
	// one, and built again, under a new id, by R on a failed one.
	creates() bool
	// check is steps 1 and 2 of §5.4 for a write that sets state, against
	// the current state after the room's recovery (N143: never a failed
	// one). N142: how it compares a value the server may normalize is the
	// write's.
	check(st *sessionState) verdict
	// build returns its params: for a write that sets state, from the
	// current state (step 3).
	build(st *sessionState) any
}

// A write says its own end and its particulars through the interfaces
// below, which the step and the replies reach by asserting them, never by
// the write's type (TestWriteEndsAreMethods). A write implements the ones
// that apply; a write with nothing particular for one gets its default from
// the helper that asserts it (opt), so the step has no branch for it. A
// new write is one type in one file.

// endingWrite is a write that its result and any error answer end, with no
// failed entry (a command, a name write, a join or leave, a room write): a
// retry_after answer apart (the third fails as RateLimited). It can still
// fail as an entry where no answer ends it: the failures step gives a
// write (too large, the 60 s rule, changed or unavailable at the check, a
// lost capability after a write that may have run), an invalid reply, and
// another user. A save is none: an error fails its entry, and it sets no
// pending call.
type endingWrite interface {
	// resultEnd reports that the result res ended e: the event it
	// reports, if any, on ob (l.s.ob). It returns what to run once the
	// lock is released (nil for none): the name's apply, ownRoom.
	resultEnd(l *loop, e *entry, res jsontext.Value) func()
	// errorEnd reports that err ended e: the server's error, or the
	// client's own for a connection without its capability (N146).
	errorEnd(ob *outbox, e *entry, err *proto.Error)
}

// holdingWrite is a write whose check can find it done (step 1 of §5.4),
// and which reports that: holdsEnd is the event it reports, if any. A write
// without it reports nothing.
type holdingWrite interface{ holdsEnd(ob *outbox, e *entry) }

// capableWrite is a write never written without a capability of the
// connection's server frame (§4; N146): command, rooms or edit. A write
// without it needs none.
type capableWrite interface{ capability() string }

// versionedWrite is a write whose capability's loss is also an apron
// version too old for it: minApron is the lowest, 0 for none (N158, B9).
type versionedWrite interface{ minApron() int }

// historyFreeWrite is a write whose check reads no history, so that a
// room's failed recovery does not hold it (N143).
type historyFreeWrite interface{ readsNoHistory() bool }

// replacedWrite is a write that a late N146 error reaches also under an
// id R replaced: R gives it a new id (§5.4), and the pending call is the
// only one this connection can answer. A write without it only under its
// current id.
type replacedWrite interface{ answersReplaced() bool }

// lossyWrite is a write that has its own end for a lost capability: a
// save's B6.
type lossyWrite interface {
	// lost is the outcome for e, which lacks its capability.
	lost(l *loop, e *entry) outcome
}

// runCountingWrite is a write whose maybe, on changed, follows the writes
// that ran (entry.ran), not whether it was written (a save's, retry_after
// answers did not run, N113).
type runCountingWrite interface{ byRuns() bool }

// snapshotWrite is a write built from a snapshot of the store (a save's):
// latest is the log_id of the one held, 0 for none. The step builds it
// again, under a new id, when a newer one came since it was built (§4.4).
type snapshotWrite interface {
	latest(st *sessionState) proto.LogID
}

// resendingWrite is a write that R sends again with a say in the others of
// its queue: resent tells the writes behind e, the entry made from it, what
// R's send changed for them (a save's ownTexts). ob.mu held.
type resendingWrite interface{ resent(ob *outbox, e *entry) }

// viewingWrite is a write that adds to an OutboxEntry what the UI reads of
// it (entry.view).
type viewingWrite interface{ view(v *OutboxEntry) }

// opt is w's implementation of I, if it has one.
func opt[I any](w write) (I, bool) {
	i, ok := w.(I)
	return i, ok
}

// resent tells the writes behind e what R's send of e changes for them.
// ob.mu held.
func (ob *outbox) resent(e *entry) {
	if w, ok := opt[resendingWrite](e.w); ok {
		w.resent(ob, e)
	}
}

func readsNoHistory(w write) bool {
	h, ok := opt[historyFreeWrite](w)
	return ok && h.readsNoHistory()
}

func answersReplaced(w write) bool {
	r, ok := opt[replacedWrite](w)
	return ok && r.answersReplaced()
}

func countsRuns(w write) bool {
	r, ok := opt[runCountingWrite](w)
	return ok && r.byRuns()
}

// latestOf is the log_id of the snapshot w is built from, 0 for a write
// that is built from none.
func latestOf(w write, st *sessionState) proto.LogID {
	if s, ok := opt[snapshotWrite](w); ok {
		return s.latest(st)
	}
	return 0
}

// verdict is what check found (docs/DESIGN.md §5.4).
type verdict uint8

const (
	// sendIt: step 3: a queued entry is built and sent, an unconfirmed one
	// sent again unchanged.
	sendIt verdict = iota
	// holds: step 1: the intended state already holds; the entry is done,
	// nothing sent and nothing reported (V-P-6).
	holds
	// changed: step 2: a newer snapshot than the base differs from the
	// intent; the entry fails with Changed.
	changed
	// unavailable: a save whose message the session does not hold, or an
	// edit or a move whose latest snapshot's body does not decode whole or
	// does not encode again;
	// the entry fails with Unavailable (slice M3.5a1, B5).
	unavailable
)

type entry struct {
	key uint64
	// post and params are a post's; w is nil then. Any other write is w,
	// and built holds its params, as built for its current request id.
	post   Post
	params postParams
	w      write
	built  any
	// builtFrom is the log_id of the snapshot a save's built was built
	// from (slice M3.5a1).
	builtFrom proto.LogID
	reqID     string
	// prevIDs are the ids it was written with before R gave it a new one
	// (OtherUser, or any write that sets state): a late result to one of them still means it was posted.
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
	// heard: stalled, and the server was heard since the write
	// (OutboxEntry.HeardSince): the wire's lastHeard moved past heardAt,
	// its value when the write ended. A mark, not a time compared with
	// written: a frame and the write may read the same clock.
	heard   bool
	heardAt time.Time
	// pending: a command, join, leave or room write that failed as
	// NoCommands or NoRoomsCapability, whose write may still be answered on this
	// connection (N146).
	pending bool
	retryAt time.Time
	// retries counts the retry_after replies in a row (N113).
	retries waitCount
	// writes counts the writes that may have reached the server.
	writes int
	// notRun counts the writes answered retry_after, which did not run
	// (N113); writes == notRun: none of its writes ran.
	notRun int
	// maybe: it failed with no usable answer after a write (Expired,
	// InvalidReply, OtherUser or Changed once written), so it may have
	// been posted or applied;
	// R keeps it, except that R on an OtherUser failure that kept a failure
	// of its own (own) takes ownMaybe.
	maybe bool
	fail  *Failure
	// own is the failure it had for its own user when another user's
	// sign-in failed it as OtherUser, and ownMaybe the maybe it had; back
	// restores them, so a failed post stays failed when its user returns.
	// back and R clear them (R keeps ownMaybe as maybe).
	own      *Failure
	ownMaybe bool
	// rewrite: R on a stalled post: write it again with the same id.
	rewrite bool
	// sameAccount: in flight when the account's user_id changed (N114);
	// its failure says so when its answer comes.
	sameAccount bool
	// late: a write that sets state, unconfirmed, whose sign-in came past
	// ResendWindow (N4): it expires unless its check finds it done or
	// changed (docs/DESIGN.md §5.4: the 60 s rule is step 3's).
	late bool
	// held: unconfirmed, it waited on its room's failed recovery (N143);
	// the 60 s rule runs again at its check, however long that took.
	held bool
}

// outbox is the Session's outbox. mu guards everything in it.
type outbox struct {
	mu      sync.Mutex
	seq     uint64
	entries []*entry // in the order sent
	// user is the user_id of the latest sign-in; "" before the first.
	user  string
	dirty bool // changed since the last OutboxChanged
	// waitHeard: an entry is stalled and not yet heard (F8), so a pong
	// pokes the loop (loop.pong): a pong posts nothing else to it. Set in
	// outboxStep before it reads lastHeard, and read by a pong after it
	// moved lastHeard, so one of the two sees the other.
	waitHeard atomic.Bool
	// forget are the ids of entries discarded while sending, or answered
	// under an id R replaced: the loop drops
	// their calls.
	forget []string
	// confirmed are the results since the last OutboxChanged.
	confirmed []Confirmed
	// commands are the commands that ended since then.
	commands []CommandDone
	// names are the name writes that ended since then.
	names []NameDone
	// memberships are the joins and leaves that ended since then.
	memberships []MembershipDone
	// roomSets and members are the room_set and add or remove writes that
	// ended since then.
	roomSets []RoomSetDone
	members  []MemberDone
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
	return s.add(e), nil
}

// SendCommand adds a command to the outbox and returns its key at once:
// it waits in its room's queue with the posts (docs/DESIGN.md §5.4,
// "Order"), and is written when it is its queue's head. A frame over
// proto.MaxFrameSize is not queued (*proto.TooLargeError; P-m8).
func (s *Session) SendCommand(c Command) (uint64, error) {
	if c.Text == "" {
		return 0, ErrEmptyPost
	}
	c.Mentions = slices.Clone(c.Mentions)
	return s.enqueue(commandWrite{c})
}

// enqueue adds a write other than a post to the outbox and returns its key
// at once, as Send does. A creating write is built here, once, and not
// queued when its frame would exceed proto.MaxFrameSize (P-m8); a write
// that sets state is built by the loop, when it can be written, from the
// state then (docs/DESIGN.md §5.4).
func (s *Session) enqueue(w write) (uint64, error) {
	e := &entry{w: w, reqID: proto.NewRequestID()}
	if w.creates() {
		e.built = w.build(nil)
		if _, err := proto.EncodeRequest(e.reqID, w.method(), e.built); err != nil {
			return 0, err
		}
	}
	return s.add(e), nil
}

// add puts e at the end of the outbox and returns its key.
func (s *Session) add(e *entry) uint64 { return s.addWith(e, nil) }

// addWith is add, which runs prep (when not nil) on e first, with ob.mu
// held.
func (s *Session) addWith(e *entry, prep func(*outbox, *entry)) uint64 {
	ob := &s.ob
	ob.mu.Lock()
	if prep != nil {
		prep(ob, e)
	}
	ob.seq++
	e.key, e.user = ob.seq, ob.user
	ob.entries = append(ob.entries, e)
	ob.dirty = true
	ob.mu.Unlock()
	s.pokeOutbox()
	return e.key
}

// queue is the queue e waits in: its room's.
func (e *entry) queue() string {
	if e.w != nil {
		return e.w.queue()
	}
	return e.post.RoomID
}

// method is e's request method.
func (e *entry) method() string {
	if e.w != nil {
		return e.w.method()
	}
	return proto.MethodMessage
}

// intent reports a write that sets state (docs/DESIGN.md §5.4).
func (e *entry) intent() bool {
	return e.w != nil && !e.w.creates()
}

// Adopt takes over old's outbox, before Run: s is the session started for
// the same server after old ended, as after a sign-in from inside the UI
// to a server that was signed out (docs/DESIGN.md §7.1; slice M2.3d2).
// Every entry keeps its key and request id, as §1.2 asks of a retry also
// across reconnects (the server deduplicates by user_id and id), and s
// treats them as a reconnect would (docs/DESIGN.md §5.4, §5.5): at its
// sign-in, SignedIn.Previous is old's identity, those of another user
// fail (docs/DESIGN.md §5.7), the unconfirmed obey the 60 s rule (N4)
// from the time written, and the queued go once their rooms are ready. A
// failed entry stays failed until RetrySend. old must have ended: returned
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
// the same id, or as a new operation with a new id when it was made as
// another user than the current one, or is a write that sets state (built
// again from the current state, after its check). On a stalled entry it
// writes the same frame again, with the same id, unchecked (the §5.4
// table's sending row). On an entry held behind its queue's head, it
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
	if h := ob.head(e.queue()); e.state == Queued && h != e {
		e = h
	}
	switch {
	case e.state == Failed:
		for _, q := range ob.entries {
			if q.queue() != e.queue() || q.state != Failed {
				continue
			}
			// A RateLimited entry keeps the delay of its last answer: R
			// waits it out.
			q.state, q.fail, q.retries = Queued, nil, 0
			if q.own != nil {
				// Its own failure said what its writes did; another user's
				// only says they may have posted (found by the code review
				// of fix/failed-post-resent).
				q.maybe = q.ownMaybe
			}
			q.own, q.ownMaybe = nil, false
			ob.resent(q)
			other := q.user != ob.user && ob.user != ""
			if other || q.intent() {
				// §1.2: deduplication is per user_id; a new operation. A
				// write that sets state is always one (§5.4): checked and
				// built again from the current state before it goes. A
				// creating write keeps its params, as a post does.
				q.prevIDs = append(q.prevIDs, q.reqID)
				q.reqID = proto.NewRequestID()
				if q.intent() {
					q.built = nil
				}
			}
			if other {
				q.user = ob.user
				q.retryAt = time.Time{} // the previous user's wait
				// The call pending under the replaced id was the previous
				// user's: its late answer is not this entry's (N146).
				q.pending = false
				if q.w != nil {
					// A new operation: the previous user's writes are not
					// its own, so it holds already when none of this
					// user's runs (RoomSetDone.Holds). A post keeps its
					// count, read only for Resent.
					q.writes, q.notRun = 0, 0
				}
			}
			// Answered or given up: the 60 s rule runs again from its next
			// write.
			q.written, q.writtenWall, q.late, q.held = time.Time{}, time.Time{}, false, false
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
		if e.queue() == room {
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

// pong takes a WebSocket pong, on the connection's reader: it moves
// lastHeard and, while an entry waits to be heard (F8), pokes the loop to
// run outboxStep. Nothing else runs a step for a pong, and on a server
// with no ping the next frame may be far off.
func (l *loop) pong() {
	l.heard()
	if l.s.ob.waitHeard.Load() {
		l.s.pokeOutbox()
	}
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
	v := OutboxEntry{Key: e.key, Method: e.method(), Post: e.post, State: e.state, Written: e.written, NoReply: e.noReply, Stalled: e.stalled, HeardSince: e.heard, RetryAt: e.retryAt, Held: held, MayBePosted: e.maybe}
	if w, ok := opt[viewingWrite](e.w); ok {
		w.view(&v)
	}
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
	ev := OutboxChanged{Entries: make([]OutboxEntry, 0, len(ob.entries)), Confirmed: ob.confirmed, Commands: ob.commands, Names: ob.names, Memberships: ob.memberships, RoomSets: ob.roomSets, Members: ob.members}
	ob.confirmed, ob.commands, ob.names, ob.memberships, ob.roomSets, ob.members = nil, nil, nil, nil, nil, nil
	held := map[string]bool{}
	seen := map[string]bool{}
	for _, e := range ob.entries {
		q := e.queue()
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
	waiting := false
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
		// F8 (fix-stalled-command-no-row): a frame or pong since the
		// write says the server was heard since then (docs/DESIGN.md
		// §5.2 step 3) and has not answered; with none, the link may
		// have died silently, and the entry waits for the dead-link
		// check, to be sent again with its id within ResendWindow of
		// the write (§1.2, N4).
		if e.stalled && !e.heard {
			ob.waitHeard.Store(true)
			if l.lastHeard().After(e.heardAt) {
				e.heard, ob.dirty = true, true
			} else {
				waiting = true
			}
		}
	}
	if !waiting {
		ob.waitHeard.Store(false)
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
		l.forgetRequest(id)
	}
	for _, e := range todo {
		l.write(e)
	}
	l.armOutbox()
	l.s.emitOutbox(l.emit)
}

// An outcome is what step found for a queue's head; writable applies it.
type outcomeKind uint8

const (
	// proceed: inside the step only: this step found nothing, the next one
	// looks at the entry.
	outProceed outcomeKind = iota
	// skip: the queue waits.
	outSkip
	// done: the entry is removed, after its holdsEnd (nothing sent,
	// nothing reported but what the write says); the next entry is its
	// queue's head.
	outDone
	// fail: the entry fails with cause, and with maybe set if maybe.
	outFail
	// endUnwritten: never written to a server without its capability: the
	// entry ends as an error result (endWithout; tooOld says which words).
	outEndUnwritten
	// again: the entry was made an unconfirmed one (a stalled save's
	// rewrite on a newer snapshot): the same queue is looked at again.
	outAgain
	// send: the entry is written now.
	outSend
)

type outcome struct {
	kind   outcomeKind
	cause  FailCause
	maybe  bool
	tooOld bool
}

func failure(cause FailCause, maybe bool) outcome {
	return outcome{kind: outFail, cause: cause, maybe: maybe}
}

// writable returns the entries to write now: each queue's head, when the
// connection is live and the room is ready, and a stalled head that R
// asked to write again. A write that sets state is checked first
// (docs/DESIGN.md §5.4): one that already holds is done, one changed
// meanwhile fails, and a queued one is built from the current state. It
// only applies what step finds for each head. ob.mu held.
func (l *loop) writable(now time.Time) []*entry {
	if l.state != Live {
		return nil
	}
	ob := &l.s.ob
	var todo []*entry
	seen := map[string]bool{}
	for i := 0; i < len(ob.entries); i++ {
		e := ob.entries[i]
		q := e.queue()
		if seen[q] {
			continue
		}
		seen[q] = true
		switch o := l.step(e, now); o.kind {
		case outSend:
			todo = append(todo, e)
		case outFail:
			e.state, e.fail = Failed, &Failure{Cause: o.cause}
			e.maybe = e.maybe || o.maybe
			ob.dirty = true
		case outDone, outEndUnwritten:
			if o.kind == outDone {
				ob.holdsEnd(e)
			} else {
				ob.endWithout(e, o.tooOld)
			}
			ob.entries = slices.Delete(ob.entries, i, i+1)
			ob.dirty = true
			i-- // the entry behind it is its queue's head now
			seen[q] = false
		case outAgain:
			i--
			seen[q] = false
		}
	}
	return todo
}

// step is docs/DESIGN.md §5.4 for the head e of its queue, in named steps.
// A step may change what only the step reads (held, late, built,
// builtFrom), and what writing e needs: stepRebuild's new id (reqID,
// prevIDs, §1.2), which the replies match on. The entry's failure and
// removal are writable's; its state too, but for stepRewrite, which makes a
// stalled save unconfirmed again (outAgain), and on the N146 failure sets
// pending and reports the stalled send's end.
func (l *loop) step(e *entry, now time.Time) outcome {
	switch e.state {
	case Queued, Unconfirmed:
		for _, s := range queuedSteps {
			if o := s(l, e, now); o.kind != outProceed {
				return o
			}
		}
	case Sending:
		return l.stepRewrite(e)
	}
	return outcome{kind: outSkip}
}

// queuedSteps are the steps of a queued or unconfirmed head, in §5.4's
// order.
var queuedSteps = [...]func(*loop, *entry, time.Time) outcome{
	(*loop).stepReady, (*loop).stepCapability, (*loop).stepSetsState, (*loop).stepHold,
	(*loop).stepCheck, (*loop).stepExpire, (*loop).stepRebuild, (*loop).stepBuild,
}

// stepReady: no retry_after wait runs, the room is ready, and it is made
// as the user signed in now.
func (l *loop) stepReady(e *entry, now time.Time) outcome {
	if e.retryAt.After(now) || !l.ready(e.queue()) || e.user != l.s.ob.user {
		return outcome{kind: outSkip}
	}
	return outcome{}
}

// stepCapability (N146): never written to a connection without the
// capability (§4 names only the fallback: no commands; one default room,
// which no join or leave names).
func (l *loop) stepCapability(e *entry, _ time.Time) outcome {
	if !l.lacks(e) {
		return outcome{}
	}
	if w, ok := opt[lossyWrite](e.w); ok {
		return w.lost(l, e)
	}
	if e.pending || !e.written.IsZero() {
		// Written on an earlier connection with no answer: it may have run,
		// so it fails as an entry that says so (N4), and the user decides.
		// Also one whose first write is still pending on this connection:
		// it may be answered, so it is not ended as never written.
		return failure(e.noCapability(), true)
	}
	// Never written: it ends as an error result (slice M3.1b2, B8;
	// M3.1d1); the entry behind it is the head now.
	return outcome{kind: outEndUnwritten, tooOld: l.tooOld(e) && l.server.HasCapability(e.capability())}
}

// stepSetsState: a post and a creating write are written as they are; only
// a write that sets state goes through the steps below.
func (l *loop) stepSetsState(e *entry, _ time.Time) outcome {
	if !e.intent() {
		return outcome{kind: outSend}
	}
	return outcome{}
}

// stepHold (N143): a join or leave is no exception to hold: its check
// reads only the sidebar rows, no history (M3.1d1, B1); nor are the room
// writes' (M3.2a1, B4): a change's reads the room's record, an add or
// remove's nothing. Another write's check would read the state from before
// the drop. It waits, and holds its queue, until a recovery completes. An
// unconfirmed one that waits past the 60 s expires then, unless its check
// finds it done or changed (N4; found by the re-check of the fixes).
func (l *loop) stepHold(e *entry, _ time.Time) outcome {
	if !readsNoHistory(e.w) && l.phase(e.queue()) == PhaseFailed {
		e.held = e.state == Unconfirmed
		return outcome{kind: outSkip}
	}
	return outcome{}
}

// stepCheck is steps 1 and 2 of §5.4. Step 1: done; nothing sent, nothing
// reported (V-P-6) but what the write says (holdsEnd). The entry behind it
// is its queue's head now.
func (l *loop) stepCheck(e *entry, now time.Time) outcome {
	if e.held && e.elapsed(now) > ResendWindow {
		e.late = true
	}
	switch e.w.check(l.st) {
	case holds:
		return outcome{kind: outDone}
	case unavailable:
		// B5: not sent, never built from the base.
		return failure(Unavailable, e.ran())
	case changed:
		// Step 2: not sent (again). Written before, it may have been
		// applied before the change.
		if countsRuns(e.w) {
			return failure(Changed, e.ran())
		}
		return failure(Changed, !e.written.IsZero())
	}
	return outcome{}
}

// stepExpire is step 3's 60 s rule (N4), which the sign-in left to the
// check: neither done nor changed, and too late to send again.
func (l *loop) stepExpire(e *entry, _ time.Time) outcome {
	if !e.late {
		return outcome{}
	}
	e.late = false
	return failure(Expired, true)
}

// stepRebuild: a save written and not confirmed, whose message has a newer
// snapshot than the one it was built from: its old params would undo that
// change (§4.4: a save replaces every client field), so N141's kept params
// do not hold for it. Built again, it is a new operation (§1.2): a new id.
// Applied before, its check above found it done (found by the code and spec
// reviews).
func (l *loop) stepRebuild(e *entry, _ time.Time) outcome {
	if e.built != nil && latestOf(e.w, l.st) > e.builtFrom {
		e.prevIDs = append(e.prevIDs, e.reqID)
		e.reqID = proto.NewRequestID()
		e.built = nil
	}
	return outcome{}
}

// stepBuild is step 3, once per id: N141: kept across a retry_after wait.
// Built from the current state under this id. Written again with the same
// id (unconfirmed, after a retry_after) it goes unchanged (§1.2); R gives
// it a new id and builds it again.
func (l *loop) stepBuild(e *entry, _ time.Time) outcome {
	if e.built == nil {
		e.built = e.w.build(l.st)
		e.builtFrom = latestOf(e.w, l.st)
		if _, err := proto.EncodeRequest(e.reqID, e.w.method(), e.built); err != nil {
			// P-m8: too large to write; the user decides. Its params go, so
			// that it is built and measured again before any write (found
			// by the second code review).
			e.built = nil
			return failure(TooLarge, false)
		}
	}
	return outcome{kind: outSend}
}

// stepRewrite is a stalled head R asked to write again (the §5.4 table's
// sending row), unchecked.
func (l *loop) stepRewrite(e *entry) outcome {
	// Never as another user than it was made as (§1.2): R that came just
	// before an identity change does not count.
	if !e.rewrite || e.user != l.s.ob.user {
		return outcome{kind: outSkip}
	}
	if l.lacks(e) {
		// N146: R on a stalled command, join, leave, room write or save
		// (B6), after a server frame dropped its capability (§3.1 replaces
		// the last): not written again. It was written, so it may have run
		// (N4). A save sets no pending call: its late answer ends it as any
		// other write's does.
		_, e.pending = e.w.(endingWrite)
		e.sendEnded()
		return failure(e.noCapability(), true)
	}
	if e.built != nil && latestOf(e.w, l.st) > e.builtFrom {
		// R on a stalled save whose message has a newer snapshot than the
		// one it was built from: its old params would undo that change
		// (§4.4), so it is no rewrite. Taken as an unconfirmed write, it is
		// checked, and built again under a new id, as one is above (found
		// by the second code review).
		e.state, e.rewrite, e.noReply, e.stalled, e.heard = Unconfirmed, false, false, false, false
		return outcome{kind: outAgain}
	}
	return outcome{kind: outSend}
}

// ran reports an entry with a write that may have run: one not answered
// retry_after, which did not run (N113).
func (e *entry) ran() bool { return e.writes > e.notRun }

// capability is the capability e's write is never written without (§4;
// N146): command for a command, rooms for a join, leave or room write,
// edit for a save (B6); "" for any other entry.
func (e *entry) capability() string {
	if w, ok := opt[capableWrite](e.w); ok {
		return w.capability()
	}
	return ""
}

// lacks reports an entry whose capability the connection's server frame
// lacks (N146).
func (l *loop) lacks(e *entry) bool {
	c := e.capability()
	return c != "" && (l.server == nil || !l.server.HasCapability(c)) || l.tooOld(e)
}

// tooOld reports a room change or an add or remove whose connection's
// server frame says an apron below its version (N158, B9; HISTORY.md: v10
// made room_set merge, v7 gave room_join and room_leave a user_id). A
// create is written whatever the version.
func (l *loop) tooOld(e *entry) bool {
	w, ok := opt[versionedWrite](e.w)
	if !ok {
		return false
	}
	min := w.minApron()
	return min > 0 && l.server != nil && l.server.Apron < min
}

// noCapability is the failure of an entry that lacks its capability after
// a write that may have run (N146): NoEdit for a save (B6),
// NoRoomsCapability for a join, leave or room write, NoCommands for a
// command.
func (e *entry) noCapability() FailCause {
	switch e.capability() {
	case "edit":
		return NoEdit
	case "rooms":
		return NoRoomsCapability
	}
	return NoCommands
}

// ended reports e's command, join, leave or room write as ended by err,
// the client's own error for a connection without its capability
// (endWithout): never nil, and never a result, which resultEnd reports.
// ob.mu held.
func (ob *outbox) ended(e *entry, err *proto.Error) {
	if w, ok := e.w.(endingWrite); ok {
		w.errorEnd(ob, e, err)
	}
}

// holdsEnd ends e, whose check found it done, as its write says. ob.mu
// held.
func (ob *outbox) holdsEnd(e *entry) {
	if w, ok := opt[holdingWrite](e.w); ok {
		w.holdsEnd(ob, e)
	}
}

// endWithout ends e, never written, with the client's own error for a
// server without its capability (N146).
func (ob *outbox) endWithout(e *entry, tooOld bool) {
	msg := ErrNoCommands
	switch {
	case tooOld:
		msg = ErrOldServer
	case e.capability() == "rooms":
		msg = ErrNoRooms
	}
	ob.ended(e, &proto.Error{Message: msg})
}

// ready reports a room whose posts may be written: one that is not
// tracked, or whose recovery completed or failed. A queued post waits for
// the recovery so that it follows what the room missed; an unconfirmed
// one, so that the recovered room may show whether it went through
// (docs/DESIGN.md §5.4). A failed recovery does not hold posts: the 60 s
// rule already bounds a resend (agreed for M2.3b1). A write that sets
// state waits there all the same, and the posts behind it (writable,
// N143). A post without room_id needs only a live connection.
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
	prev, id, method, params := e.state, e.reqID, e.method(), any(e.params)
	if e.w != nil {
		params = e.built
	}
	e.state, e.rewrite = Sending, false
	ob.mu.Unlock()

	_, err := l.request(id, method, params)

	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.dirty = true
	switch {
	case err == nil:
		now := time.Now()
		e.written, e.writtenWall, e.heardAt = now, now.Round(0), l.lastHeard()
		e.writes++
		e.noReply, e.stalled, e.heard, e.retryAt, e.rewrite, e.late, e.held, e.pending = false, false, false, time.Time{}, false, false, false, false
	case errors.Is(err, proto.ErrClosed):
		// Never written: it is as it was, and goes on the next connection.
		e.state = prev
		if e.intent() && e.written.IsZero() {
			// No server saw this id: built again from the state then
			// (§5.4 step 3).
			e.built = nil
		}
		if prev == Sending {
			e.state = Unconfirmed // a rewrite of a post written before
		}
	default:
		// The write failed part way, or timed out: the server may have
		// read it. The connection is going (wire.errWrite).
		l.s.log.Debug("outbox write failed", "method", method, "err", err.Error())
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

// outboxReply takes the reply to an outbox entry; false when id is no
// entry's.
func (l *loop) outboxReply(id string, res jsontext.Value, err error) bool {
	var after func()
	ok := l.outboxReplyLocked(id, res, err, &after)
	if after != nil {
		after() // the events of a result, never sent under the lock
	}
	return ok
}

// outboxReplyLocked is outboxReply under the outbox's lock; after is set
// to what to do once it is released.
func (l *loop) outboxReplyLocked(id string, res jsontext.Value, err error, after *func()) bool {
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
	if err == nil {
		if prev && e.state == Sending {
			ob.forget = append(ob.forget, e.reqID) // its answer no longer matters
		}
		if e.w != nil {
			*after = l.writeResult(e, res)
		} else {
			l.postResult(e, res)
		}
		ob.entries = slices.Delete(ob.entries, i, i+1)
	} else if !l.replyError(i, e, prev, err) {
		return true
	}
	e.sendEnded()
	ob.dirty = true
	return true
}

// writeResult ends write e with its result: done, as a post below. Its
// result is the write's (endingWrite); the slice that adds the write
// reports what it needs. It returns what to do once the lock is released.
// ob.mu held.
func (l *loop) writeResult(e *entry, res jsontext.Value) func() {
	if w, ok := e.w.(endingWrite); ok {
		return w.resultEnd(l, e, res)
	}
	return nil
}

// postResult ends post e with its result: posted, whatever state the entry
// was in meanwhile (failed by an identity change, say), also under an id R
// replaced: its broadcast is the message (§1), if it comes (N115). ob.mu
// held.
func (l *loop) postResult(e *entry, res jsontext.Value) {
	ob := &l.s.ob
	var r struct {
		MessageID string `json:"message_id"`
	}
	_ = proto.Unmarshal(res, &r) // best effort: a body of the wrong shape leaves the id empty
	msgID, perr := proto.ParseLogID(r.MessageID)
	if perr != nil {
		r.MessageID = "" // §2.1: a message_id is a log_id
	}
	done := Confirmed{Key: e.key, Post: e.view(false).Post, MessageID: r.MessageID, Resent: e.writes > 1, User: e.user}
	if perr == nil {
		// Delivered: a snapshot only embedded in a reply is no row of
		// the room (N25), so the post would show nowhere.
		m, ok := l.st.store.Message(msgID)
		done.Held = ok && m.Delivered
	}
	ob.confirmed = append(ob.confirmed, done)
}

// replyError takes the error err to entry i, e, under the id R replaced if
// prev. It reports false when the error changes nothing. ob.mu held.
func (l *loop) replyError(i int, e *entry, prev bool, err error) bool {
	ob := &l.s.ob
	var pe *proto.Error
	w, ending := e.w.(endingWrite)
	switch {
	case ending && (!prev || answersReplaced(e.w)) && e.pending && e.state != Sending && errors.As(err, &pe):
		// N146: the late error of a write that failed as NoCommands or
		// NoRoomsCapability on this connection, failed still or queued
		// again by an R the loop has not stepped yet: the command, join,
		// leave or room write is done, with its error (B6). A join, leave
		// or room write also under an id R replaced: R gives it a new id
		// (§5.4), and the pending call is the only one this connection can
		// answer. R as another user clears pending (the call was the old
		// user's), so that user's error does not end the new user's entry
		// (found by the second code review and its re-check). A command gets
		// a new id only for another user.
		w.errorEnd(ob, e, pe)
		ob.entries = slices.Delete(ob.entries, i, i+1)
	case prev, e.state != Sending:
		// An error for an id R replaced, or for an entry the user or an
		// identity change already dealt with.
		return false
	case errors.Is(err, proto.ErrInvalidReply):
		// Found by the code review: no call is left to answer it.
		e.state, e.fail, e.maybe = Failed, &Failure{Cause: InvalidReply}, true
	case !errors.As(err, &pe):
		// Lost with the connection: the disconnect marks it.
		return false
	case e.user != ob.user && (pe.Code == proto.CodeRetryAfter || !ending):
		l.refusedAfterIdentityChange(e, pe)
	case pe.Code == proto.CodeRetryAfter:
		retryAfter(e, pe)
	case ending:
		// Any other error ends a command, name write, join or leave, or
		// room write; no failed entry, the UI shows the error. `unsupported`
		// among them, and it is never sent again (N126).
		w.errorEnd(ob, e, pe)
		ob.entries = slices.Delete(ob.entries, i, i+1)
	default:
		e.state, e.fail = Failed, refused(pe)
	}
	return true
}

// refusedAfterIdentityChange: e was written before an identity change; it
// waited for its answer. A refusal is its own failure, kept for when its
// user is back, so the refused post is not written again with its id
// (found by the code review of fix/failed-post-resent). Which user the
// server ran it as is open (N114): taken as its own user's. A retry_after
// is none (N113). A refusal other than retry_after of a write that ends on
// an error is not this case: it ends as for its own user, so it is not
// written again when its user is back (found by the re-check of
// fix/failed-post-resent). ob.mu held.
func (l *loop) refusedAfterIdentityChange(e *entry, pe *proto.Error) {
	if pe.Code != proto.CodeRetryAfter {
		e.state, e.fail = Failed, refused(pe)
	}
	l.s.ob.otherUser(e, e.sameAccount)
}

// retryAfter takes a retry_after answer pe to e as not executed (N113):
// wait, then the same id and params.
func retryAfter(e *entry, pe *proto.Error) {
	over := e.retries.note(MaxRetryAfters)
	e.notRun++
	e.state, e.retryAt = Queued, time.Now().Add(clampedWait(pe))
	if over {
		// The third fails it; its delay is kept, and R waits it out
		// (agreed for M2.3b1, after the spec review).
		e.state, e.fail = Failed, &Failure{Cause: RateLimited, Err: pe}
	}
}

// refused is the failure of a post the server answered with pe: too large,
// or else rejected.
func refused(pe *proto.Error) *Failure {
	if pe.Code == proto.CodeTooLarge {
		return &Failure{Cause: TooLarge, Err: pe}
	}
	return &Failure{Cause: Rejected, Err: pe}
}

// endsOnError reports a write that any error answer ends, with no failed
// entry: a command, a name write, a join or leave, a room write (an
// endingWrite). Kept only for a test,
// TestN114_RefusedWriteInFlightEndsAcrossIdentityChange: no other code
// calls it, and the replies assert endingWrite.
func endsOnError(w write) bool {
	_, ok := w.(endingWrite)
	return ok
}

// outboxLost runs when the connection ended: what was written and not
// answered becomes unconfirmed (docs/DESIGN.md §5.5).
func (s *Session) outboxLost() {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, e := range ob.entries {
		e.pending = false // the call went with the connection
		if e.state == Sending {
			e.state = Unconfirmed
			e.sendEnded()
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
			ob.expire(e)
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
			ob.expire(e) // N4
		}
	}
}

// expire applies the 60 s rule (N4) to an unconfirmed entry written too
// long ago: it fails as Expired. A write that sets state is only marked:
// the rule is step 3 of docs/DESIGN.md §5.4, after the check, which runs
// once its room is ready (writable), so that one already done is not shown
// as failed. ob.mu held.
func (ob *outbox) expire(e *entry) {
	if e.intent() {
		e.late = true
		return
	}
	e.state, e.fail, e.maybe = Failed, &Failure{Cause: Expired}, true
	ob.dirty = true
}

// back returns an entry failed as another user's to where it was, now that
// its user is signed in again (agreed in the M2.3b1 spec review): queued
// when it was never written, else unconfirmed, for the 60 s rule to
// decide. An entry that had failed for its own user is failed again with
// that failure (and its maybe), and stays failed until R. It reports
// whether the entry is back in the queue (queued or unconfirmed), not
// whether it changed: a restored failure reports false. ob.mu held.
func (ob *outbox) back(e *entry) bool {
	if e.state != Failed || e.fail == nil || e.fail.Cause != OtherUser {
		return false
	}
	if e.own != nil {
		e.fail, e.maybe = e.own, e.ownMaybe
		e.own, e.ownMaybe, ob.dirty = nil, false, true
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
	if e.state == Failed && e.fail != nil && e.fail.Cause != OtherUser {
		e.own, e.ownMaybe = e.fail, e.maybe
	}
	e.state, e.fail = Failed, &Failure{Cause: OtherUser, MadeAs: e.user, Now: ob.user, SameAccount: same}
	e.maybe = e.maybe || !e.written.IsZero()
	// A retry_after wait is kept: if its user comes back, it still holds
	// (found by the re-check of the review fixes).
	e.sendEnded()
	ob.dirty = true
}

// sendEnded clears what describes a write in flight, when a Sending entry
// ends (answered, failed, lost, or another user's).
func (e *entry) sendEnded() {
	e.noReply, e.stalled, e.heard, e.rewrite = false, false, false, false
}
