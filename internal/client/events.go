package client

import (
	"encoding/json/jsontext"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// State is a connection state (docs/DESIGN.md §5.1).
type State int

const (
	Idle State = iota
	Connecting
	AwaitServer
	SigningIn
	Listing
	Live
	// SignedOut: auth denied, an id-less denied, or no usable scheme. No
	// automatic retry (§1.1).
	SignedOut
	// Closed: the session ended for good: a permanent failure before the
	// first sign-in (docs/DESIGN.md §5.5).
	Closed
	// Backoff: the connection ended; the session waits Delay, then
	// connects again (docs/DESIGN.md §5.5).
	Backoff
)

func (s State) String() string {
	return [...]string{"idle", "connecting", "connecting", "signing in", "syncing", "live", "signed out", "disconnected", "reconnecting"}[s]
}

// Event is what the session tells its user (docs/DESIGN.md §3). Strings in
// events are raw server data: sanitize them before display.
type Event interface{ event() }

// StateChanged reports a new state and, when there is one, the reason.
type StateChanged struct {
	State  State
	Reason string // ours, or a server error message (sanitize it)
	// Brief is the short reason of a Backoff, SignedOut or Closed, for the
	// status bar (slice M2.4d): for a lost connection what Reason holds in
	// its parentheses (`1012 service restart`, `reset`, `timed out`), or,
	// when it ends within the wait of an id-less retry_after, that
	// error's message (`Server at capacity`, §1.1); for every other end
	// Reason itself. It may hold server text, a close reason or a
	// message (sanitize it).
	Brief string
	// RetryAfter is the server's requested delay, clamped (§1.1,
	// docs/DESIGN.md §9.8); 0 when none.
	RetryAfter time.Duration
	// Err is the local error behind the state, when there is one, such as
	// auth.ErrNewerFile.
	Err error
	// Delay is how long Backoff waits before the next connection.
	Delay time.Duration
}

// ServerChanged carries each server frame (§3.1).
type ServerChanged struct {
	Server proto.Server
	// OtherVersion is true when apron is neither 10 nor 11: warn the user
	// that some features may not work (§3.1, docs/DESIGN.md §1).
	OtherVersion bool
}

// SignedIn reports the auth result's identity.
type SignedIn struct {
	You proto.User
	// NewIdentity is true for a guest without a token: every connection
	// gets a new identity (decision D1, docs/DESIGN.md §5.7).
	NewIdentity bool
	// TokenIssued: the result carried a token, so later connections can
	// sign in as the same identity (§3.2.1). A guest without one is new on
	// every connection (decision D1).
	TokenIssued bool
	// Previous is the user_id of the previous connection's sign-in; "" on
	// the first. A different one is an identity change (docs/DESIGN.md
	// §5.7).
	Previous string
	// Scheme is the stored account's scheme this sign-in used
	// (auth.Account.Scheme): "token", or "guest" (the server panel's
	// Account row, slice M2.4e3).
	Scheme string
}

// AnotherAccount reports whether the sign-in is as another account than
// the previous connection's (docs/DESIGN.md §5.7): what the session and
// the UI keep for the previous one goes.
func (e SignedIn) AnotherAccount() bool { return anotherAccount(e.Previous, e.You.UserID) }

// anotherAccount reports whether user_id now differs from prev, the
// previous connection's; a first sign-in (prev "") is no other account.
func anotherAccount(prev, now string) bool { return prev != "" && prev != now }

// YouUpdated reports a change to your own user object with the same
// user_id (§3.3.3), such as your name: the UI tells it apart from the
// people a room is named after (N86).
type YouUpdated struct{ You proto.User }

// IdentityChanged reports a user notification that changed the
// connection's identity (§3.3.3, docs/DESIGN.md §5.7): the connection acts
// as You from now on.
type IdentityChanged struct {
	You      proto.User
	Previous string // the user_id before
	// SameAccount: old named Previous, so it is the same account under a
	// new user_id; its positions were copied to You (N70).
	SameAccount bool
}

// UserRemoved reports that the server removed another account and its
// records (§3.3.3, N74): its messages left the store, and the views of
// Rooms show a row in their place. UserID is raw server data.
type UserRemoved struct {
	UserID string
	Rooms  []string // the rooms whose messages or members changed
}

// Warning is a problem of this client that the user should know about,
// such as a token that could not be saved (docs/DESIGN.md §7.6). The
// session goes on. Text may hold server data, such as a user_id.
type Warning struct {
	Text string
	// OtherUser is set when --save would have replaced the stored account
	// of this user_id (docs/DESIGN.md §7.6); the caller may say how to
	// replace it.
	OtherUser string
	// Unsaved is set when an ephemeral session got a new token (N49); the
	// caller may say how to store it.
	Unsaved bool
}

// Room is a joined room as listed. Its strings are raw server data.
type Room struct {
	ID    string
	Title string // "" when the record has none (§3.4: show the room_id)
	// Description is the record's description, raw ("" for none; slice
	// M3.2a3): the UI holds it for /topic's check and its `(was: …)`.
	Description string
	// Parent is parent_room_id: the room is a thread of that room (§4.2).
	// "" for a room, and for an id that is not valid.
	Parent  string
	Private bool // private: true (§4.2.4)
	// Tracked: the session recovers the room (docs/DESIGN.md §6.3): until
	// its row is Ready (RoomList, RoomMarks), what it shows is not caught
	// up. A thread
	// that was not opened, and every room on a server without history,
	// is not tracked (direct).
	Tracked bool
	// People are the members of a top-level private room, which the UI
	// names after them when its title shows nothing, as the web client
	// does (N85); nil for every other room. Never modified once sent, so
	// Room stays comparable.
	People *People
}

// People are the members other than you of a room named after them (N85).
type People struct {
	// Known: a complete member list was given (§4.2.2); until then the
	// room is "Private room".
	Known  bool
	Others []Person // sorted by user_id
	// More is how many the room has in all (N35) less the members held, you
	// among them: those that a truncated list left out (§4.2.1), moved by
	// later joins and leaves.
	More int
}

// Person is a member of a room that is named after its people (N85).
type Person struct {
	UserID string
	Name   string // the user object's name; "" when none gave one
}

// RoomsListed reports the joined rooms after a room_list (§4.2.1). On a
// server without rooms, it reports the rooms that a history request
// without room_id found (N6), with Partial set.
type RoomsListed struct {
	// Joined names every joined room of the listing, once each, with or
	// without a row; NoRow names those that got none (past the room limit,
	// docs/DESIGN.md §4.6), which are not tracked. A probe's partial
	// listing names only the rooms the sidebar holds.
	Joined []Room
	NoRow  []string
	// Waiting names those of NoRow that have a saved position
	// (Config.Positions, tail --resume): they print nothing until they
	// get a row (docs/DESIGN.md §6.4 "A joined room with no row").
	Waiting []string
	// Partial: the rooms of a history page without room_id (N6), not a
	// full listing: a room missing from it may still be joined.
	Partial bool
}

// RoomRecovered reports that a tracked room's recovery completed: what it
// shows is caught up (docs/DESIGN.md §6.4). It comes after each recovery,
// also after a reconnect.
type RoomRecovered struct{ RoomID string }

// Change is what a message event means for a reader (docs/DESIGN.md §8.12).
type Change int

const (
	ChangeNew Change = iota
	ChangeEdited
	ChangeMoved
	ChangeDeleted
	// ChangeUpdated is a later snapshot that is not shown as an edit, such
	// as a live embed that grew (N7).
	ChangeUpdated
	ChangeNotice // a transient notice (§3.5.3)
)

func (c Change) String() string {
	return [...]string{"new", "edited", "moved", "deleted", "updated", "notice"}[c]
}

// MessageApplied is a message snapshot that changed what is shown, or a
// transient notice.
type MessageApplied struct {
	Change    Change
	Message   proto.Message
	Raw       jsontext.Value // the record as received
	RoomTitle string         // from the room's record; "" when unknown
}

// RoomRecovery reports a room's recovery that failed, and the next one
// that completes after a failure (docs/DESIGN.md §6.5).
type RoomRecovery struct {
	RoomID string
	Phase  Phase  // PhaseFailed or PhaseLive
	Reason string // why it failed; may hold server text (sanitize it)
	// RetryIn: the server asked to wait (retry_after, N65); the room shows
	// live records meanwhile and recovers by itself after RetryIn.
	RetryIn time.Duration
	// NoRetry: the room is not recovered on its own, not even after a
	// reconnect; only Session.Retry runs it again (N13, P-m8).
	NoRetry bool
}

// RoomRestarted reports a room whose log started over (N3): its messages
// were cleared, and it recovers as a new room (Config.Start).
type RoomRestarted struct{ RoomID string }

// CheckpointMoved reports a tracked room's new checkpoint C, for the
// caller to save (Config.Checkpoints, docs/DESIGN.md §6.2). C moves under
// I2 only, so a saved value never runs ahead of what was applied (I3). C
// is 0 when the room's position is forgotten: the user left it, or it is
// not among the user's joined rooms now. A position that was cleared
// meanwhile (history discarded, N3) is not reported until the room has a
// new one: a saved value that lags is always safe.
type CheckpointMoved struct {
	UserID string
	RoomID string
	C      proto.LogID
}

// Notice is a connection-level error that did not end the session (§1.1).
type Notice struct{ Text string }

func (StateChanged) event()    {}
func (ServerChanged) event()   {}
func (SignedIn) event()        {}
func (RoomsListed) event()     {}
func (RoomRecovered) event()   {}
func (MessageApplied) event()  {}
func (Notice) event()          {}
func (RoomRecovery) event()    {}
func (RoomRestarted) event()   {}
func (CheckpointMoved) event() {}
func (Warning) event()         {}
func (UserRemoved) event()     {}
func (IdentityChanged) event() {}
func (YouUpdated) event()      {}
