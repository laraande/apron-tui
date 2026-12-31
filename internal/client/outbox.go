package client

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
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
	// a retry and discard, and holds its room's queue (docs/DESIGN.md §5.3).
	StalledAfter = 30 * time.Second
	// ResendWindow: a post written and not answered before the connection
	// dropped is sent again only when the next sign-in, as the same user,
	// is this soon after the write (N4).
	ResendWindow = 60 * time.Second
	// MaxRetryAfters: the retry_after replies in a row that fail a post
	// (N113).
	MaxRetryAfters = 3
	// RowAfter: a reaction, an edit or a deletion that joins its room first
	// waits this long from the join's answer for the room's row (rowBy;
	// N156; slice M3.10k1, B5; M3.10k2, B7).
	RowAfter = 30 * time.Second
)

// Post is a message to post (§3.5.1: a message request without
// message_id).
type Post struct {
	// RoomID is where it goes; "" for none: the server's default room
	// (§3.5.1), in a queue of its own.
	RoomID string
	// Text holds \n line endings only. It may be empty with a File
	// (§3.5.1).
	Text string
	// Format is "plain" or "markdown"; "" is "plain".
	Format string
	// ReplyTo is the message_id it replies to; "" for none.
	ReplyTo string
	// Mentions are the user_ids of the members the text names (M3.3a1).
	Mentions []string
	// Join: the room is not joined; join it before posting (slice
	// M3.10k1).
	Join bool
	// Files are the files it carries, MaxFiles at most; nil for none (slice
	// M4.2a2; several: M4.2b2, B1). A file's index in it is its place.
	Files []PostFile
}

// MaxFiles is the most files one post carries (M4.2b2, B1).
const MaxFiles = 10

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
	// Queued: waiting to be written: the connection is down, the room (or
	// the room a save's message is in now) is still recovering or, for a
	// write that sets state (but a join, leave or room write, N143), failed
	// to, a post ahead of it has no result yet, or a retry_after wait runs
	// (RetryAt).
	Queued EntryState = iota
	// Sending: written on this connection; no result yet.
	Sending
	// Unconfirmed: written; the connection dropped before the result.
	Unconfirmed
	// Failed: waits for the user (a retry, d, e). Failure says why.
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
	// is per user_id). A retry sends it as a new post, with a new id.
	OtherUser
	// InvalidReply: the server's answer fits no shape of §1.1, so whether
	// it was posted is unknown. A retry sends it again with the same id.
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
	// SetCut: a reaction whose set on the message the session holds cut:
	// at store.Limits.ReactionEmojis, or counted and not kept past
	// store.Limits.ReactionSets. Built from it, the reaction would drop
	// emojis it cannot see, so it is not sent (slice M3.6a1, B4; N37).
	SetCut
	// NoReactions: a reaction whose connection's server frame lacks the
	// reactions capability (B8, as N146's): never written there. It may
	// have been applied when written on an earlier connection
	// (MayBePosted).
	NoReactions
	// SetBehind: a reaction whose set on the message may be behind: a
	// newer record of it may lie in history that is not loaded, and built
	// from the set held it would undo that change (N179). It may have been
	// applied when written before (MayBePosted).
	SetBehind
	// JoinRefused: a post, an edit or a deletion that joins first, whose
	// room_join was refused (Err), or not answered for StalledAfter (Err
	// nil). It was not sent; a retry joins again.
	JoinRefused
	// NoUploads: a post with a file whose connection's server frame lacks
	// the embed:upload capability (slice M4.2a2, B5, as N146's): not
	// written this time. An earlier write of it, also on this connection
	// before a new server frame, may have posted it when it got no answer
	// (MayBePosted).
	NoUploads
	// FileRefused: a post with a file that the server's limits, looked at
	// before a write, do not take (N106; B6): Failure.Limit says why.
	// Not sent this time; an earlier write of it, under an id a retry
	// replaced, may have posted it when it got no answer (MayBePosted).
	FileRefused
)

func (c FailCause) String() string {
	return [...]string{"", "rejected", "too large", "rate limited", "expired", "other user", "invalid reply", "changed meanwhile", "no commands", "no rooms", "unavailable", "no edit", "set cut", "no reactions", "set behind", "join refused", "no uploads", "file refused"}[c]
}

// Failure is why an entry failed.
type Failure struct {
	Cause FailCause
	// Err is the server's error (Rejected, TooLarge, RateLimited). Its
	// message is server text: sanitize it before display.
	Err *proto.Error
	// Limit is the limits' error (FileRefused): proto.ErrUploadType, or a
	// *proto.UploadTooLargeError.
	Limit error
	// Place is the place of the first file of the post that does not fit them
	// (FileRefused; M4.2b2, B3).
	Place int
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
	// when the request id changes (a retry after OtherUser).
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
	// Joins: it joins its room first when the room is not joined. Joining:
	// its room_join is out now, and the room not joined another way since.
	Joins, Joining bool
	// Written is when it was last written; zero when never.
	Written time.Time
	// NoReply: Sending for NoReplyAfter. Stalled: Sending for
	// StalledAfter; a retry writes it again with the same id.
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
	// the loop saw it end. A retry does nothing meanwhile: sending sooner
	// goes against the server's delay. A post failed by its third
	// retry_after keeps that answer's delay, and a retry makes it wait until
	// then. Between connections nothing clears it: a RetryAt in the past is
	// a wait that is over.
	RetryAt time.Time
	// Held: it waits behind a write that is failed, stalled, or waiting
	// out a retry_after (its row says `waiting for …`), as of the event.
	// Never behind a /join, which has no row: RetryAt is then its wait.
	Held    bool
	Failure *Failure
	// Save is a save's (Method proto.MethodMessage, Post zero); nil for any
	// other entry (slice M3.5a1).
	Save *SaveInfo
	// React is a reaction's (Method proto.MethodReactions); nil for any
	// other entry (slice M3.6a1).
	React *ReactInfo
	// MayBePosted: it failed after a write with no usable answer (N4:
	// Expired, InvalidReply, OtherUser with a write not answered
	// retry_after, N113, or NoUploads or FileRefused with an earlier write
	// not answered), so the server may have posted it; a retry, which
	// sends it again with its id where it can, keeps the mark. Set also, in
	// any state, once a write of it was answered retry_after while an
	// earlier one had no answer (a retry of a stalled one, N113). The one
	// exception: a retry of an entry failed as OtherUser over a failure of
	// its own takes that failure's mark, so a post the
	// server refused loses the mark another user's sign-in gave it. Its text
	// sent as a new post (e) may post it twice.
	MayBePosted bool
	// HoldsNothing: a failed edit that holds nothing behind it, and that a
	// retry sends alone (fix-refused-actions-end, F3, F4).
	HoldsNothing bool
	// OpenWrite: a write of it on the current connection, or one being
	// written, got no answer, so one may still come, whatever State is: a
	// retry_after answers one of two writes. A reply of no known shape is
	// no answer. False once the connection ended (N145).
	OpenWrite bool
}

// OutboxChanged is the whole outbox, in the order the entries were made (but
// for an edit queued again, which goes to the end; F4),
// after each change: a new entry, a write, a result, a state change, the
// NoReplyAfter and StalledAfter marks, and the end of a retry_after wait;
// and after the end of a file's write, which changes no entry and may come
// between connections. An entry that got its result is not in it any more.
type OutboxChanged struct {
	Entries []OutboxEntry
	// Last is the key of the newest entry made by then, 0 for none: an entry
	// up to it that Entries lacks has ended, also one no event ever held.
	Last uint64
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
	// JoinsFailed are the joins for a write that failed since the last
	// event (slice M3.10k1).
	JoinsFailed []JoinFailed
	// Uploads are the writes of files that run or wait (Upload.Waiting), in
	// the order of their messages' results and then by place, and Uploaded
	// those that ended since the last event, each once, in the order they
	// ended (slice M4.2a2; M4.2b2, B6). The write of each of a post's files
	// is in one of them from the event that confirms the post. A
	// RefusedError's Reason in Uploaded is server text and NOT SAFE TO DRAW
	// (UploadEnd.Err).
	Uploads  []Upload
	Uploaded []UploadEnd
	// Came are the writes that had ended badly, or were cancelled, and whose
	// file the message now shows, since the last event, each once (slice
	// M4.2a8, B2). A write that ended with its file there already says so in
	// Uploaded (UploadEnd.Came).
	Came []UploadRef
	// Ended are the moves, deletions and reactions that failed and left the
	// outbox since the last event, as they were, each with its Failure and
	// once (fix-refused-actions-end, F1).
	Ended []OutboxEntry
	// Due are the messages whose deletion is due as of this event, each
	// left empty by a write (B6): DeleteEmptied asks for one.
	Due []Due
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

type uploadEmbed struct {
	Kind  string `json:"kind"`
	Title string `json:"title,omitzero"`
}

type postBody struct {
	Text     string   `json:"text"`
	Format   string   `json:"format"`
	Mentions []string `json:"mentions,omitzero"`
	// Embeds are the uploads of a post with files, one for each, in their
	// order (§4.8.3).
	Embeds []uploadEmbed `json:"embeds,omitzero"`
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
	for _, f := range p.Files {
		pp.Body.Embeds = append(pp.Body.Embeds, uploadEmbed{Kind: "upload", Title: title(f.Name)})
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
	// head waits for its room to be ready, as a post does (a movingWrite's
	// for a second room too).
	queue() string
	// creates: a creating write (§5.4 "A retry of a failed entry"): built
	// once, never checked, and a retry sends it again with the same id (a
	// new one when made as another user, as for a post). Otherwise it sets
	// state: it is an intent, checked before each write but a retry's
	// rewrite of a stalled one, and built again, under a new id, by a retry
	// of a failed one.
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
// id a retry replaced: the retry gives it a new id (§5.4), and the pending
// call is the only one this connection can answer. A write without it only
// under its current id.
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

// movingWrite is a write about a message that may be in another room by now
// than its queue's (a save's): stateRoom is the room of the snapshot held,
// "" when none is or nothing is left to write. Only that room's recovery
// brings what came after the move (§4.3.1), so the write waits for it too.
type movingWrite interface {
	stateRoom(st *sessionState) string
}

// resendingWrite is a write that a retry sends again with a say in the
// others of its queue: resent tells the writes behind e, the entry made from
// it, what the retry's send changed for them (a save's ownTexts). ob.mu held.
type resendingWrite interface{ resent(ob *outbox, e *entry) }

// failingWrite is a write that words its own failure for the UI: failView
// may change f, the failure of the entry as the UI sees it (a copy). A
// reaction's checks fail with the causes the steps know, and say theirs
// here (SetCut, NoReactions).
type failingWrite interface{ failView(f *Failure) }

// repliedWrite is a write that reads its result before the entry ends: the
// loop calls replied for an entry whose current id the reply answers with
// a result, ahead of the outbox's own take of it (a reaction keeps the set
// it sent, B7). It changes nothing of the entry.
type repliedWrite interface {
	replied(l *loop, e *entry, res jsontext.Value)
}

// viewingWrite is a write that adds to an OutboxEntry what the UI reads of
// it (entry.view).
type viewingWrite interface{ view(v *OutboxEntry) }

// peekReply gives a write that wants it (repliedWrite) the result res to
// the request id, and leaves the reply to the outbox's own take of it.
func (l *loop) peekReply(id string, res jsontext.Value, err error) bool {
	if err != nil {
		return false
	}
	ob := &l.s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	for _, e := range ob.entries {
		if e.reqID == id {
			if w, ok := opt[repliedWrite](e.w); ok {
				w.replied(l, e, res)
			}
			break
		}
	}
	return false
}

// opt is w's implementation of I, if it has one.
func opt[I any](w write) (I, bool) {
	i, ok := w.(I)
	return i, ok
}

// resent tells the writes behind e what a retry of e changes for them.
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

// stateRoomOf is the room whose log the state e's write reads is in: its
// queue's, but for a write whose message moved on and that has something
// left to write. moving reports a movingWrite.
func stateRoomOf(e *entry, st *sessionState) (room string, moving bool) {
	w, moving := opt[movingWrite](e.w)
	if moving {
		if r := w.stateRoom(st); r != "" {
			return r, true
		}
	}
	return e.queue(), moving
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
	// behind: a reaction whose set may be behind (N179); the entry fails
	// with SetBehind.
	behind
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
	// files are the open files of a post that carries some, by place, owned by
	// the outbox until the writes take them; post.Files holds the rest about
	// them.
	files []File
	// noAnswer are the ids of its writes that got no answer and may have
	// run, one for each write; unlike unanswered it outlives a retry and the
	// connection (slice M4.2a2, B5 and B6).
	noAnswer []string
	// prevIDs are the ids it was written with before a retry gave it a new
	// one (OtherUser, or any write that sets state): a late result to one of
	// them still means it was posted.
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
	// unanswered are its writes with no answer, oldest first: what
	// OpenWrite and N113's mark read (outboxunanswered.go).
	unanswered []sentWrite
	// maybe: it failed with no usable answer after a write (Expired,
	// InvalidReply, Changed once written, or OtherUser once written with a
	// write that may have run: ran, N113), or one of its writes was
	// answered retry_after while an earlier one had no answer
	// (retryAfter), so it may have been posted or applied; a retry keeps
	// it, except that a retry of an OtherUser failure that kept a failure of
	// its own (own) takes ownMaybe.
	maybe bool
	fail  *Failure
	// own is the failure it had for its own user when another user's
	// sign-in failed it as OtherUser, and ownMaybe the maybe it had; back
	// restores them, so a failed post stays failed when its user returns.
	// back and a retry clear them (a retry keeps ownMaybe as maybe).
	own      *Failure
	ownMaybe bool
	// rewrite: a retry of a stalled post: write it again with the same id.
	rewrite bool
	// sameAccount: in flight when the account's user_id changed (N114);
	// its failure says so when its answer comes.
	sameAccount bool
	// joining: it says it joins (Post.Join, RetryJoining and the other
	// Session methods named Joining: joinwrite.go);
	// joinDue: not written since, so it joins at its turn.
	joining, joinDue bool
	// late: a write that sets state, unconfirmed, whose sign-in came past
	// ResendWindow (N4): it expires unless its check finds it done or
	// changed (docs/DESIGN.md §5.4: the 60 s rule is step 3's).
	late bool
	// outdated: a retry found the message with a newer snapshot than
	// builtFrom's and had to wait: it does not write built again, also when
	// the message is not held by then.
	outdated bool
	// held: unconfirmed, or stalled with a retry waiting, it waited on the failed
	// recovery of its queue's room or, a save, of the room its message is
	// in now (N143);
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
	// under an id a retry replaced: the loop drops their calls.
	forget []string
	// joins are the joins the writes wait for, by room; lateJoins the
	// room_joins that timed out, by id, whose answers may still come.
	joins       map[string]*roomJoin
	lateJoins   map[string]string
	joinsFailed []JoinFailed
	// gone: a new session adopted the entries, or they were dropped
	// (DropOutbox), so no post with a file is taken any more, until this
	// session adopts an outbox itself.
	gone bool
	// uploads are the writes of files that run or wait, in the order of their
	// messages' results and then by place, and uploaded those that ended
	// since the last OutboxChanged (upload.go). stopping: the session ends,
	// so none starts any more (M4.2b2, B9).
	uploads  []*upload
	uploaded []UploadEnd
	stopping bool
	// followed are the messages with a write that ended badly and that are
	// still looked at, kept the messages the user saved an edit of or asked to
	// delete in this run, due what the last look found to delete, came the
	// files that came since the last event, and reads the snapshots read for
	// them, for a test (followed.go).
	followed []*followed
	kept     map[proto.LogID]bool
	due      []Due
	came     []UploadRef
	reads    int
	// refused are the actions that ended since the last OutboxChanged
	// (end).
	refused []OutboxEntry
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

// ErrEmptyPost: a post without text or embeds is invalid_params (§3.5.1).
var ErrEmptyPost = errors.New("client: a post needs text")

// ErrTooManyFiles: a post with more than MaxFiles files (M4.2b2, B1).
var ErrTooManyFiles = fmt.Errorf("client: a post takes at most %d files", MaxFiles)

// Send adds a post to the outbox and returns its key at once; the session
// loop writes it when it can (docs/DESIGN.md §5.4). A post whose frame
// would exceed proto.MaxFrameSize encoded is not queued: the error is a
// *proto.TooLargeError with its size, and the text stays with the caller
// (P-m8). The files of a post that is queued are the session's from then on,
// which closes each once; a post that is not queued leaves all open. More
// than MaxFiles are refused (ErrTooManyFiles), and a list with a file that is
// not open (ErrNoFile). One with a file is refused with safeget.ErrNotSecure when the server is reached by ws://
// from another machine: as the write is built now it could not go
// (docs/DESIGN.md §9.5), so nothing is posted for it. Such a server takes no
// file, also with an https origin listed in write_origins (§9.7, M5's; the
// user, 2026-12-30). One with a file is also refused, with ErrOutboxGone, once
// the outbox was adopted or dropped. A post without a file is not refused
// then: it gets a key, and on a
// session that has ended it stays in an outbox that nothing sends, unless a
// later Adopt of that session takes it over.
func (s *Session) Send(p Post) (uint64, error) {
	var files []File
	switch {
	case len(p.Files) > MaxFiles:
		return 0, ErrTooManyFiles
	case len(p.Files) > 0:
		if slices.ContainsFunc(p.Files, func(f PostFile) bool { return f.File == nil }) {
			return 0, ErrNoFile
		}
		if addr.IsInsecure(s.cfg.Address) {
			return 0, safeget.ErrNotSecure
		}
		p.Files = slices.Clone(p.Files)
		for i := range p.Files {
			files = append(files, p.Files[i].File)
			p.Files[i].File = nil
		}
	case p.Text == "":
		return 0, ErrEmptyPost
	default:
		p.Files = nil
	}
	if p.Format == "" {
		p.Format = "plain"
	}
	p.Mentions = slices.Clone(p.Mentions)
	e := &entry{post: p, files: files, params: paramsOf(p), reqID: proto.NewRequestID(), joining: p.Join, joinDue: p.Join}
	if _, err := proto.EncodeRequest(e.reqID, proto.MethodMessage, e.params); err != nil {
		return 0, err
	}
	key := s.add(e)
	if key == 0 {
		return 0, ErrOutboxGone
	}
	return key, nil
}

// SendCommand adds a command to the outbox and returns its key at once:
// it waits in its room's queue with the posts (docs/DESIGN.md §5.4,
// "Order"), and is written when it is its queue's head. A frame over
// proto.MaxFrameSize is not queued (*proto.TooLargeError; P-m8). Once the
// outbox was adopted or dropped it still gets a key, and stays there as a
// post without a file does (Send).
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
// state then (docs/DESIGN.md §5.4). None is refused because the outbox is
// gone (Send).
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

// add puts e at the end of the outbox, a /join ahead of its room's unsent
// writes that join first (place), and returns its key.
func (s *Session) add(e *entry) uint64 { return s.addWith(e, nil) }

// addWith is add, which runs prep (when not nil) on e first, with ob.mu
// held. It returns 0, no key, for a post with files once the outbox is gone.
func (s *Session) addWith(e *entry, prep func(*outbox, *entry)) uint64 {
	ob := &s.ob
	ob.mu.Lock()
	if ob.gone && len(e.files) > 0 {
		ob.mu.Unlock()
		return 0
	}
	if prep != nil {
		prep(ob, e)
	}
	ob.seq++
	e.key, e.user = ob.seq, ob.user
	ob.entries = slices.Insert(ob.entries, ob.place(e), e)
	ob.dirty = true
	ob.mu.Unlock()
	s.pokeOutbox()
	return e.key
}

// place is where e goes in the entries: at the end, but a join of yours
// goes ahead of the writes of its room that join first (joinsFirst) and are
// not sent (slice M3.10k1, B10). ob.mu held.
func (ob *outbox) place(e *entry) int {
	end := len(ob.entries)
	if !e.ownJoin() {
		return end
	}
	first := end
	for i, o := range ob.entries {
		if o.queue() != e.queue() {
			continue
		}
		if !o.joinsFirst() || o.state != Queued && o.state != Failed {
			first = end // one that keeps its place
			continue
		}
		first = min(first, i)
	}
	return first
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
	// Both at once: a Send or a retry on old meanwhile is neither lost nor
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
	ob.dirty, ob.gone = len(ob.entries) > 0, false // it may have been dropped before
	old.ob.entries, old.ob.gone = nil, true
	ob.adoptFollowed(&old.ob)
	// The identity old signed in as, so that s's first sign-in reports
	// it as Previous (docs/DESIGN.md §5.7, N84). old.st is set by Run,
	// which has returned (ended).
	if old.st != nil {
		s.adopted = old.st.userID
	}
	return nil
}

// RetrySend is a retry (docs/DESIGN.md §5.4). On a failed entry it sends the
// failed entries of its queue again, from the head, oldest first: with
// the same id, or as a new operation with a new id when it was made as
// another user than the current one, or is a write that sets state (built
// again from the current state, after its check). On a stalled entry it
// writes the same frame again, with the same id, unchecked (the §5.4
// table's sending row). On an entry held behind its queue's head, it
// acts on that head (V-UX-7: a retry of either). Otherwise it does nothing; in
// particular during a retry_after wait.
//
// pressedFor, when given, is what the retry was pressed on. Where that is
// no longer so, and the retry would send an entry made as someone else, or
// shown as made so, it sends and queues nothing and reports false.
func (s *Session) RetrySend(key uint64, pressedFor ...RetryFor) bool {
	return s.retry(key, false, pressedFor)
}

// queueAgain queues the failed entry q again, for a retry; join: it joins
// its room first if it can. ob.mu held.
func (ob *outbox) queueAgain(q *entry, join bool) {
	// A RateLimited entry keeps the delay of its last answer: a
	// retry waits it out.
	q.state, q.fail, q.retries = Queued, nil, 0
	if join && q.joinsFirst() {
		q.joining = true
	}
	q.joinDue = q.joining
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
	q.sentAgain()
}

// RetryFor is what the screen showed when a retry was pressed.
type RetryFor struct {
	// User is the user it showed as signed in.
	User string
	// Others are the keys of the queue's failed entries that it showed as
	// made as another user, which the retry sends as User. SignedIn and
	// IdentityChanged come before the OutboxChanged that marks the entries,
	// so User alone does not say it.
	Others []uint64
}

// retry is RetrySend; join is RetryJoining.
func (s *Session) retry(key uint64, join bool, pressedFor []RetryFor) bool {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	e := ob.find(key)
	if e == nil {
		return true
	}
	if h := ob.head(e.queue()); e.state == Queued && h != e {
		e = h
	}
	// M3.10k1, B15: what does not join first, or is no join, is not sent
	// in a room that is not joined.
	stays := func(e *entry) bool { return join && !e.joinsFirst() && !e.ownJoin() }
	// N114: a retry as another user is a new operation (§1.2), so one
	// pressed for the user before, or on a queue with a failure not yet
	// shown as another user's, is refused whole, under the lock that ob.user
	// is read under.
	if len(pressedFor) > 0 && ob.notShown(e, pressedFor[0], stays) {
		return false
	}
	switch {
	case stays(e):
		return true
	case e.free():
		// F4: it goes alone, behind what its queue holds.
		ob.queueAgain(e, join)
		ob.toEnd([]*entry{e})
	case e.state == Failed:
		for _, q := range ob.entries {
			if q.queue() != e.queue() || q.state != Failed || stays(q) || q.free() {
				continue
			}
			ob.queueAgain(q, join)
		}
	case e.state == Sending && e.stalled && e.user != ob.user:
		// In flight across an identity change: written again it would be
		// a new operation (§1.2). It fails, and a retry then sends it as one.
		if e.cleanup() {
			ob.forget = append(ob.forget, e.reqID) // it goes, its call too
		}
		ob.otherUser(e, e.sameAccount)
		ob.dropFailed()
	case e.state == Sending && e.stalled:
		e.rewrite = true
	default:
		return true
	}
	ob.dirty = true
	s.pokeOutbox()
	return true
}

// notShown reports whether a retry of e, the head, would send an entry, but
// for those stays leaves, as another user than by says. One made as another
// user than ob.user must be in by's Others, and by's User be ob.user. One of
// ob.user's own is refused only where by offered to send it as someone else:
// it is in Others, and User is another, as when its user signed in again
// meanwhile. A stalled e is not sent but failed as another user's, so only
// the User counts. ob.mu held.
func (ob *outbox) notShown(e *entry, by RetryFor, stays func(*entry) bool) bool {
	switch {
	case ob.user == "" || stays(e):
		return false
	case e.state == Failed:
		return slices.ContainsFunc(ob.entries, func(q *entry) bool {
			// An edit that holds nothing is retried alone (F4).
			if q.queue() != e.queue() || q.state != Failed || stays(q) || q != e && (q.free() || e.free()) {
				return false
			}
			shown := slices.Contains(by.Others, q.key)
			if q.user == ob.user {
				return shown && by.User != ob.user
			}
			return !shown || by.User != ob.user
		})
	}
	return e.state == Sending && e.stalled && e.user != ob.user && by.User != ob.user
}

// head is the first entry of a room's queue that is not an edit that holds
// nothing (F4); nil when it has none.
func (ob *outbox) head(room string) *entry {
	for _, e := range ob.entries {
		if e.queue() == room && !e.free() {
			return e
		}
	}
	return nil
}

// DiscardSend is d: it removes one entry, and its queue moves on. It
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
	closeApart(ob.entries[i].files...)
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
	v := OutboxEntry{Key: e.key, Joins: e.joining, Method: e.method(), Post: e.post, State: e.state, Written: e.written, NoReply: e.noReply, Stalled: e.stalled, HeardSince: e.heard, RetryAt: e.retryAt, Held: held, MayBePosted: e.maybe, HoldsNothing: e.free(), OpenWrite: e.openWrite()}
	if w, ok := opt[viewingWrite](e.w); ok {
		w.view(&v)
	}
	v.Post.Mentions = slices.Clone(e.post.Mentions)
	v.Post.Files = slices.Clone(e.post.Files)
	if e.fail != nil {
		f := *e.fail
		if w, ok := opt[failingWrite](e.w); ok {
			w.failView(&f)
		}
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
	ev := OutboxChanged{Entries: make([]OutboxEntry, 0, len(ob.entries)), Last: ob.seq, Ended: ob.refused, Confirmed: ob.confirmed, Commands: ob.commands, Names: ob.names, Memberships: ob.memberships, RoomSets: ob.roomSets, Members: ob.members, JoinsFailed: ob.joinsFailed, Uploaded: ob.uploaded, Came: ob.came, Due: slices.Clone(ob.due)}
	for _, u := range ob.uploads {
		ev.Uploads = append(ev.Uploads, u.Upload)
	}
	ob.uploaded, ob.came, ob.refused = nil, nil, nil
	ob.confirmed, ob.commands, ob.names, ob.memberships, ob.roomSets, ob.members, ob.joinsFailed = nil, nil, nil, nil, nil, nil, nil
	heads := map[string]*entry{}
	for _, e := range ob.entries {
		q := e.queue()
		h := heads[q]
		ownJoin := h != nil && h.ownJoin()
		free := e.free()
		v := e.view(h != nil && !ownJoin && !free && h.holds(now))
		if ownJoin && h.retryAt.After(v.RetryAt) {
			v.RetryAt = h.retryAt // B13
		}
		if j := ob.joins[q]; j != nil && j.reqID != "" && !j.joined && e.waitsToJoin() {
			v.Joining = true
		}
		ev.Entries = append(ev.Entries, v)
		if h == nil && !free {
			heads[q] = e // one that holds nothing is no queue's head (F4)
		}
	}
	return ev, true
}

// emitOutbox sends OutboxChanged when the outbox changed. It first looks at
// the messages of the writes that ended badly (M4.2a8), under the same
// lock, so that no end is told before its message was looked at. l is the
// loop of the connection, nil between connections. It runs on Run's
// goroutine, which owns the store.
func (s *Session) emitOutbox(l *loop, emit func(Event)) {
	s.ob.mu.Lock()
	s.ob.look(s.st, l)
	ev, ok := s.ob.snapshot(time.Now())
	s.ob.mu.Unlock()
	if ok {
		emit(ev)
	}
}
