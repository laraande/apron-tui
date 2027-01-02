package ui

import (
	"context"
	"image"
	"image/color"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The UI shell (docs/DESIGN.md §8.1, §8.2): its servers, options and fields,
// the modes and their stack, and Update. doc.go says where the rest is.

// Server is one server of servers.toml, in file order.
type Server struct {
	// Address is the normalized address (addr.Normalize); for an entry of
	// servers.toml that is not a valid address (N79), the entry as shown:
	// without its query and with "…@" in place of a user name or
	// password (so never an address addr.Normalize returns), or
	// "(no address)" or "(address hidden)" when none of it is shown.
	Address string
	// Session is the server's client; nil when no account is stored, which
	// shows the server as signed out (docs/DESIGN.md §7.1).
	Session *client.Session
	// Problem, when not empty, is why the server is not connected though it
	// may have an account (N79): the shell shows it as "not connected" with
	// the reason. Session is nil then.
	Problem string
	// State is the server's saved state (state.json); nil saves nothing.
	State State
	// ReadLog is the server's read-state log (reads.log): where the
	// divider goes, and what is saved, with ids only (state.go); nil for
	// none.
	ReadLog *slog.Logger
	// Note, when not empty, is said once in a notice: as why nothing is
	// saved.
	Note string
	// Ask: the address is a ws:// address of another machine with an
	// account: the shell asks before it connects (N79), and connects it
	// with Accounts.Connect on a yes. Session and Problem are empty.
	Ask bool
	// Files is the server's state directory as the server panel shows it,
	// with ~ for the home directory (slice M2.4e3, B5); "" when the state
	// directory is not known, which leaves the panel's Files row out.
	Files string
}

// State is the part of a server's saved state (state.json,
// docs/DESIGN.md §6.2) that the shell owns, by user_id: the room current
// in the last run (§8.4). The session owns the rest (client.Saved), and
// sends each room's saved read cursor in its Unread events. The shell
// calls it from its own goroutine; it saves on its own schedule.
type State interface {
	ActiveRoom(user string) string
	SetActiveRoom(user, room string)
}

// Options are the settings the shell draws with.
type Options struct {
	// ASCII replaces the shell's glyphs with ASCII (`ascii = true`, or a
	// locale that is not UTF-8; docs/DESIGN.md §8.1).
	ASCII bool
	// NoColor draws with attributes but no color (NO_COLOR): the mode
	// badge is reverse video.
	NoColor bool
	// MouseOff starts the UI with mouse capture off (`mouse = false`;
	// mouse.go, slice M2.4g): the zero value is capture on, the default.
	MouseOff bool
	// AwayAfter is how long focus must be out before the status bar says
	// "away"; IdleAfter how long without input the terminal stays
	// attended (config.toml's away_after and idle_after; unread.go).
	// 0: the defaults, 10 s and 5 minutes.
	AwayAfter, IdleAfter time.Duration
	// Bell rings the terminal's bell for what is for you
	// (docs/DESIGN.md §8.11): "bell" in config.toml's notify (bell.go).
	Bell bool
	// Status keeps a record of what is unread in a terminal that answers
	// the Program Status Protocol's query (docs/DESIGN.md §8.11):
	// "status" in config.toml's notify, the default (record.go).
	Status bool
	// NotifyAbout is the triggers that ring (config.toml's notify_about);
	// 0: DefaultNotifyAbout.
	NotifyAbout client.NotifyWhy
	// TitleUnread is config.toml's title_unread (slice M3.11a): the window
	// title counts what the record counts (record.go).
	TitleUnread bool
	// Banner is the banner of the desktop (docs/DESIGN.md §8.11;
	// banner.go, slice M4.5a). (Its fields keep Options comparable.)
	Banner BannerOptions
	// Version is this build's version, which the help shows; "": left out
	// (help.go).
	Version string
	// Prefs is what the Preferences overlay shows of config.toml
	// (prefs.go); nil: no file. (A pointer keeps Options comparable.)
	Prefs *Prefs
	// ReturnLF is config.toml's return_key = "lf" (docs/DESIGN.md §8.3):
	// without keyboard enhancements, a \n from the keyboard sends, as
	// Return does (input.go).
	ReturnLF bool
	// UpEditsLast is config.toml's up_edits_last (docs/DESIGN.md §8.14,
	// slice M3.5a3, B9): Up in an empty input edits your newest message.
	UpEditsLast bool
	// AutoDownload is config.toml's auto_pictures = "download" or "show"
	// (slice M4.3a): the pictures in view are fetched with no key.
	AutoDownload bool
	// AutoShow is auto_pictures = "show" (slice M4.3b), set with
	// AutoDownload: they are drawn in the room with no key too.
	AutoShow bool
	// LinksOff is config.toml's terminal_links = false: no address is
	// written as a terminal link (termlinks.go, slice M3.10l, B9).
	LinksOff bool
	// Files opens the file /upload sends (upload.go, slice M4.2a4); nil:
	// no file can be sent. A reload of the settings keeps it. (A pointer
	// keeps Options comparable.)
	Files *Files
	// Accounts signs in from inside the UI and connects the servers it
	// asked about (signin.go, slice M2.3d2); nil: neither.
	Accounts *Accounts
	// InputHistory is the input history's limit in bytes, across all
	// rooms (config.toml's input_history_mib; history.go, slice M2.3e):
	// 0 the default, 5 MiB; below 0 the history is off.
	InputHistory int
	// Restored, when not nil, is called once the program has given the
	// terminal back, before RunShell waits for the sessions to stop: the
	// caller then lets a further signal kill a stalled shutdown (cmd/apron-tui
	// signals.go; found by the d2 fix PR's code review). A pointer keeps
	// Options comparable.
	Restored *func()
	// Browser starts a browser on an address, for Enter in the links view
	// (links.go); nil where none is on this machine (docs/DESIGN.md §9.3).
	// A pointer keeps Options comparable.
	Browser *func(url string) error
	// EnvBrowser is $BROWSER, when it is set: Enter runs it in place of
	// Browser, wherever the browser is (docs/DESIGN.md §9.3; browser.go).
	// A pointer keeps Options comparable.
	EnvBrowser *EnvBrowser
}

// mode is one entry of the mode stack (docs/DESIGN.md §8.2, UX-4).
type mode uint8

const (
	modeInput     mode = iota // WRITE: the default, always at the bottom
	modeSelection             // MESSAGES
	modeHelp                  // HELP: the help overlay (help.go)
	modeSwitch                // SWITCH: the room switcher (switcher.go)
	modeRooms                 // ROOMS: the sidebar cursor, over selection mode (cursor.go)
	modePrefs                 // PREFS: the Preferences overlay (prefs.go)
	modeConfirm               // a question, y/N, over the mode below it (paste.go)
	modeHistory               // HISTORY: the input history's popup (history_popup.go)
	modeServer                // SERVER: the server panel (serverpanel.go, slice M2.4e1)
	modeView                  // VIEW: the view overlay (viewoverlay.go, slice M2.4f2)
	modeReact                 // REACT: the reaction picker, over selection mode (react.go, slice M3.6a2)
	modeMembers               // MEMBERS: the people of the room in view (members.go, slice M4.4a3)
)

func (m mode) badge() string {
	// Confirm shows the badge of the mode below it (docs/DESIGN.md §8.2;
	// statusbar.go).
	return [...]string{"WRITE", "MESSAGES", "HELP", "SWITCH", "ROOMS", "PREFS", "", "HISTORY", "SERVER", "VIEW", "REACT", "MEMBERS"}[m]
}

// serverMsg is an event of server i's session.
type serverMsg struct {
	i  int
	ev client.Event
}

// server is what the shell knows of one server. Its strings are drawn
// through sanitize.
type server struct {
	addr    string
	session *client.Session
	title   string // server.title, raw; "" until the server frame
	// titles are the sidebar's rooms and threads for `#room_id` in text,
	// by ID: the title drawn in place of the ID, the zero Safe for none (M3.10g;
	// roomtitles.go). titleSrc are the cleaned titles they were worked
	// out from, titleGen counts the times they changed, for bodyKey.
	titles   map[string]sanitize.Safe
	titleSrc map[string]roomTitle
	titleGen int
	// learned are the rooms not joined that lists (M3.10d) and answers to asks
	// (M3.10e) named.
	learned learnedRooms
	// askSent are the IDs last handed to the session to ask about
	// (M3.10e).
	askSent []string
	// quoteNamed are the linked messages last named to the session, and
	// quoted those it told it holds (M3.10m; linkquote.go).
	quoteNamed []client.QuoteRef
	// authorsNamed are the user_ids of its quoted authors last named to
	// the session (nameAuthors).
	authorsNamed []string
	quoted       map[client.QuoteRef]*quoted
	// askWaitTo is when a retry_after's wait for Enter's ask about a room
	// ends (apronask.go; M3.10j2, B10).
	askWaitTo time.Time
	state     client.State
	// listsMedia: the last server frame had ext:media (mediaFrame).
	listsMedia  bool
	signedOut   bool   // no stored account, or the session ended signed out
	problem     string // why it is not connected (Server.Problem), raw
	noted       string // the last Server.Note shown, so it is shown once
	askInsecure bool   // waits for the N79 question (Server.Ask; signin.go)
	insecureYes bool   // N79: said yes to this run; not asked again
	// guest: the account is a guest without a token, new on every
	// connection (decision D1); warnedVersion: the Apron version a notice
	// was shown for (states.go).
	guest         bool
	warnedVersion int
	// lastErr is the latest server error without a request (N93),
	// sanitized and prefixed: the server's reason until the next
	// connection starts (slice M2.4e2, B5).
	lastErr string
	// conns counts the server's connections in this run (a Connecting
	// each): its welcome goes to the status bar on the first only
	// (notices.go, slice M2.4e2 B3).
	conns int
	// answered is the first of those connections the server answered on
	// (its server frame or a welcome), 0 before one: that one is the
	// first connection of B3 (N134).
	answered int
	// latest is its latest notice without a room, for the status bar's
	// minute (notices.go, slice M2.4e2 B6); nil once its panel opened.
	latest *barNote
	// conn is what the status bar says of the connection (connstate.go).
	conn connWords
	// log is the server's log (serverlog.go, slice M2.4e1), kept across
	// its sessions; liveAt is when it last went live in this run, zero
	// before, and liveEnd when that live connection ended, zero while it
	// lasts or before; apron and agent are the latest server frame's (the panel's
	// top, serverpanel.go), agent raw.
	log     serverLog
	liveAt  time.Time
	liveEnd time.Time
	apron   int
	agent   string
	// The rest of the panel's top (slice M2.4e3): desc and caps are the
	// latest server frame's description and capabilities, raw, and
	// descR the description as last drawn; acct is the latest sign-in
	// of this run; files is Server.Files.
	desc  string
	caps  []string
	descR descCache
	acct  account
	files string
	// capsLogged is the capability set the log last compared (serverlog.go,
	// slice M2.4e3, B6), raw, sorted and once each; capsLoggedSeen once the
	// run compared one on this server.
	capsLogged     []string
	capsLoggedSeen bool

	// watching is the room its session watches (pane.go); "" for none.
	// keep, hi and up are where its pane was last said to be scrolled
	// (select.go, client.Session.Scrolled); each watch starts at the
	// bottom.
	watching string
	keep, hi store.LogID
	up       bool

	// typing is who types in the watched room, as its session last sent
	// it (typing.go, slice M3.9b1).
	typing     client.Typing
	typingKept typingKept

	// takesFiles: the latest server frame has embed:upload, and limits
	// its limits on uploads; uploads are the writes that run or wait, as
	// the last OutboxChanged said (upload.go, slice M4.2a4).
	takesFiles bool
	limits     proto.UploadLimits
	uploads    []upWrite

	// idle is what its session was last handed of the terminal
	// (unread.go, slice M3.9a); nil before.
	idle *idleHanded

	// membersNamed is the room whose people its session was last handed
	// (members.go).
	membersNamed string

	// The joined rooms (rooms.go).
	rooms    map[string]*room
	listed   bool // a full listing came on this connection
	hasRooms bool // the latest server frame lists rooms
	// nj is the last snapshot of the rooms not joined, and joins the
	// /join lines that wait for a listing (join.go, slice M3.1d3).
	nj    client.NotJoined
	joins []joinWait
	// unlisted are the rooms a join was confirmed for that have no row
	// yet (slice M3.10i, B20).
	unlisted map[string]bool
	// joinNames are the names of the rooms a write joins first, as they
	// were when it was made (M3.10k1).
	joinNames map[string]sanitize.Safe
	// agreed are the writes you agreed to join with, or retried, that
	// the outbox's last event does not show so yet: the key, and its room
	// (M3.10k3, B3).
	agreed map[uint64]string
	// njHad: an answer came on this session, so a new ask's wait shows
	// the last one (slice M3.1d5, B5).
	njHad bool
	// threads is the last snapshot of the threads not joined of the room
	// this server was last asked about (slice M3.7a3, B8).
	threads client.RoomThreads
	// hasCommand: the latest server frame has the command capability;
	// hasCommandKnown: this run had a server frame (slice M3.1b2, B7, B8).
	hasCommand, hasCommandKnown bool
	// hasCmdList: the latest server frame lists both ext:command_list and
	// command; cl is the server's command list for the `/` popup
	// (completion_server.go, slice M3.1c4).
	hasCmdList bool
	cl         cmdList
	// cmds are the commands in the outbox, by key, for their echoes
	// (outbox.go).
	cmds map[uint64]cmdNote
	// saidDropped: the rowless entries said and dropped, failed or at
	// their stall, that an event still lists (a session event in
	// flight); they are said once.
	saidDropped map[uint64]bool
	// roomlessHeld: a roomless command was dropped with a write open
	// (OpenWrite): its late answer may still come, so no roomless notice is
	// linked to a command until the server answers a later one or the
	// connection ends (N145; holdLink).
	roomlessHeld bool
	// roomHeld: the same for the commands of a room, by room: the Key of
	// the newest one that d or e ended so.
	roomHeld map[string]uint64
	live     bool // the connection is live
	// youID and youName are yours, from the latest sign-in: a room's
	// people are told apart from you (N86).
	youID, youName string

	// saved is the server's saved state, nil for none, and noSave says
	// the identity is a guest that is new on each connection, whose state
	// could never be used (state.go).
	saved       State
	rlog        *slog.Logger // Server.ReadLog
	noSave      bool
	restoreRead bool // the last run's room was read (state.go)

	// scopes are the rooms' RoomScope, and quiet the latest Quiet: what
	// the record in the terminal counts (record.go).
	scopes map[string]client.RoomScope
	quiet  client.Quiet
	// scopesKnown: scopes and quiet are the server's since the latest
	// sign-in; the session sends them once Live (N102), so not between
	// a sign-in and Live, nor for a new session before that (connect;
	// the Preferences, prefs.go).
	scopesKnown bool
	// hasStatus: the latest server frame lists status, so its mutes can
	// be set from here (mute.go, slice M2.2h3); hasStatusKnown: a server
	// frame came. askingFor are the rooms ("" for the pause) whose
	// request waits for its result, or for the session to end for good
	// (endAsking).
	hasStatus, hasStatusKnown bool
	askingFor                 map[string]bool

	// Your chosen status (yourstatus.go, slice M2.2h5): as the session
	// holds it, from the you that came back; statusKnown: the server sent
	// one. statusList is the latest server frame's status, the optional
	// values it takes; askingStatus: a request waits for its result, or
	// for the session to end for good (endAsking).
	status       string
	statusKnown  bool
	statusList   []string
	askingStatus bool

	// due are the deletions the session last offered (uploadclean.go).
	due []client.Due
	// outbox is its outbox as the session last sent it (outbox.go, slice
	// M2.3b2): the posts that wait, in the order sent.
	outbox []client.OutboxEntry
	// saveBases are the bases of the edits, deletes and moves saved in this run, by outbox
	// key (edit.go, M3.5a2 B11): `e edit again` on a failed one keeps it,
	// so a change made meanwhile is still told. Kept while the key is in
	// the outbox.
	saveBases map[uint64]store.Message
	// saveBodies are the deletes' and moves' bases decoded, by outbox key (delete.go,
	// M3.5a3 B7): decoded once for the bottom row. Kept while the base is.
	saveBodies map[uint64]*proto.Message
	// saveMoves are the destinations of the moves saved in this run, by
	// outbox key (move.go, M3.5a4 B6): as the picker named them, kept
	// while the key is in the outbox.
	saveMoves map[uint64]string
	// discarded are the keys the shell took out of the outbox itself
	// (dropOut), kept until an event lacks them: an event the session
	// sent before the discard can bring the entry back, and the next
	// one's lack of it is no move that is done (movesDone, found in the
	// second code review).
	discarded map[uint64]bool
	// homes are the rooms the messages with a save or a reaction of yours
	// went to since you made it, by message_id (outMessage, outbox.go).
	// Kept while aboutMine names the message; one kept longer goes at the
	// message's next event.
	homes map[store.LogID]string
}

// maxAddress is the most runes the welcome screen's address field holds;
// an address is far shorter, and a paste may be a whole clipboard.
const maxAddress = 1024

// Shell is the Bubble Tea model of the UI.
type Shell struct {
	opts Options
	// refusals are the writes refused and not acknowledged (refusal.go).
	refusals refusalBox
	servers  []server
	width    int
	height   int
	stack    []mode // the top receives the keys; never empty

	// The input (input.go, slice M2.3a): the current room's draft and
	// the cursor in it, as runes after it (draft.go); the other rooms'
	// drafts, and the room the draft is of; the input's first row in view.
	draftText
	// reply is the current draft's reply (reply.go, M3.4a1 B1); replyCopies
	// are the targets' copies of the replies in the outbox (B5, B9).
	reply *replyDraft
	// edit is the current draft's edit, nil for none (edit.go, M3.5a2 B5);
	// editSave stands in for the session's EditMessage in tests.
	edit *editDraft
	// slash is the command line open over the draft, nil for none, and
	// ranAt when a command ran or the line ended other than by your Esc,
	// Backspace, Ctrl+U or Ctrl+K, or the member list closed by itself
	// (listGone): Enter waits settleTime after it (commandline.go, M4.1a2
	// B8; M4.4a2, B11).
	slash    *slashLine
	ranAt    time.Time
	editSave func(i int, base store.Message, text string, mentions *[]string) (uint64, error)
	// deleteSave stands in for the session's DeleteMessage in tests
	// (delete.go, M3.5a3).
	deleteSave func(i int, base store.Message) (uint64, error)
	// deleteEmptied stands in for the session's DeleteEmptied in tests
	// (uploadclean.go, M4.2a8).
	deleteEmptied func(i int, key uint64) (client.OutboxEntry, bool)
	// look is the /upload under way, nil for none, lookSeq counts them,
	// uploadNotes are the messages with a file in an outbox or being
	// written, unsaid the writes that failed and are not said yet (upload.go,
	// slice M4.2a4), and failed the red rows of failed writes, on all
	// servers (uploadfail.go, slice M4.2a7).
	look    *uploadLook
	lookSeq uint64
	// attach is the paste being looked at, queued those that wait behind it,
	// attachSeq counts the looks, and attached are the files of the rooms'
	// drafts (attach.go, M4.2b1, M4.2b5). attachSaid is the last refusal or
	// warning of a look, which the next one's words leave standing.
	// attachGone: when its question closed by itself; attachTaken: the
	// names of the files that another account's sign-in took off; backAt and
	// backBefore: the last Backspace or Ctrl+H and the one before it
	// (B13). statFile stands in for the open file's Stat in tests.
	attach      *attachLook
	attachSeq   uint64
	attached    map[roomRef][]*attachment
	queued      []*attachLook
	attachSaid  *barNotice
	attachGone  time.Time
	attachTaken []sanitize.Safe
	backAt      time.Time
	backBefore  time.Time
	statFile    func(*os.File) (os.FileInfo, error)
	uploadNotes map[replyCopyKey]*uploadNote
	unsaid      []uploadFailure
	failed      []*failedUpload
	// move is the move whose picker is open, moveSave stands in for the
	// session's MoveMessage in tests, and movedWait are the moves that
	// are done and whose message the view still holds (move.go, M3.5a4).
	move      *moveState
	moveSave  func(i int, base store.Message, room string) (uint64, error)
	movedWait []movedNote
	// react is the reaction picker's message while it is open, reactRecent the
	// emojis of the picker's `1`–`5` (nil: the first five), and reactSend
	// stands in for the session's React in tests (react.go, M3.6a2).
	react       *reactState
	reactRecent []string
	reactSend   func(i int, msg store.LogID, room string, adds, removes []string) (uint64, error)
	// reactJoin and retryJoin are their forms for a room that is not
	// joined (M3.10k1).
	reactJoin func(i int, msg store.LogID, room string, adds, removes []string) (uint64, error)
	retryJoin func(i int, key uint64, as client.RetryFor) bool
	// editJoin, deleteJoin and createJoin are the forms of editSave,
	// deleteSave and createRoom that join first (M3.10k2).
	editJoin   func(i int, base store.Message, text string, mentions *[]string) (uint64, error)
	deleteJoin func(i int, base store.Message) (uint64, error)
	createJoin func(i int, n client.NewRoom) (uint64, error)
	// links is the links view while `o` opened VIEW, else nil or stale
	// (links.go). linkSearches, linkLayouts and linkDrawn count the texts
	// searched, the layouts and the rows converted (tests bound the work).
	links                                *linksState
	linkSearches, linkLayouts, linkDrawn int
	// termLinks is the ids of the terminal links drawn (termlinks.go).
	termLinks termLinks
	// messageBuilds counts renderMessage's runs, each of which cleans the
	// message's cards whole (tests bound the work).
	messageBuilds int
	// rowBuilds counts the items whose rows were made (itemRows).
	rowBuilds int
	// filesWalked counts the files with a preview looked at past a
	// message's first ten (tests bound the work).
	filesWalked int
	// browserRuns numbers the runs of $BROWSER, and browserWait is how long
	// each is watched (browser.go).
	browserRuns int
	browserWait time.Duration
	// reactSearches counts the times the picker's rows were worked out: at
	// a change of the query, never in a draw; reactSteps, the reactions,
	// names and own keys those visited (tests bound the work).
	reactSearches, reactSteps int
	// unfolded are the messages unfolded in this run, by room and key
	// (fold.go, M3.4a2 B5); foldBack the view before the last unfold.
	unfolded    map[foldKey]bool
	foldBack    foldBack
	replyCopies map[replyCopyKey]*replyCopy
	drafts      map[roomRef]draftState
	draftAt     roomRef
	inTop       int
	inputs      uint64 // the user's keys, pastes, presses and wheel events
	aim         rowAim // the column of Up and Down (M4.1c, B6)
	inCache     inputCache
	// mentions are the mention spans of the draft as last scanned (B8).
	mentions mentionCache
	// persons are the `@` popup's rows as last worked out (M3.3a2, B7).
	persons personCache
	// draftWent: the last room-less draft that went with the view
	// (swapDraft), from its room-less ref to the room; an /add-server
	// line in it whose sign-in ends later leaves that room's input
	// (addDone).
	draftWent struct{ from, to roomRef }
	// enhanced: the terminal granted keyboard enhancements, so Return
	// and Ctrl+J are told apart; else Return is \r and Ctrl+J \n. sawCR:
	// a \r came in this run; lfHint: a lone \n made a line break before
	// any did (the status bar's hint); lastEnter: when the last \r came,
	// for \r\n. returnSet: what /set return chose.
	enhanced, sawCR, lfHint bool
	lastEnter               time.Time
	// justCR: the last key was a \r; afterCR: the one before this key.
	// crFrame: the frame after that \r is not drawn yet (View).
	justCR, afterCR, crFrame bool
	returnSet                returnSetting
	// history is what Enter accepted in this run, per room (history.go,
	// slice M2.3e).
	history inputHistory
	// histCache is the popup's list for its room, query and history;
	// histComputes counts how often it was worked out (history_popup.go).
	histCache    histCache
	histComputes int
	// The input history's popup (history_popup.go): its query and the
	// row with the ▶.
	histQuery []rune
	histSel   int
	// comp is the completion popup's state over WRITE (completion.go,
	// slice M3.1c1).
	comp completion
	// pathc is the list of a /upload path, nil while it is closed, and
	// pathReads the folders whose read has not ended (M4.2a5,
	// completion_path.go).
	pathc     *pathList
	pathReads map[string]bool
	// confirm is the question of confirm mode, while it is open (paste.go).
	confirm *confirmState
	// send, discard and retrySend stand in for the sessions in tests.
	send     func(i int, p client.Post) (uint64, error)
	sendCmd  func(i int, c client.Command) (uint64, error)
	sendName func(i int, name string) (uint64, error)
	// leaveRoom stands in for the session's LeaveRoom (slice M3.1d2).
	leaveRoom func(i int, room string) (uint64, error)
	// joinRoom and askNotJoined stand in for the session's JoinRoom and
	// AskNotJoined (slice M3.1d3).
	joinRoom func(i int, room string) (uint64, error)
	// createRoom stands in for the session's CreateRoom (slice M3.2a2).
	createRoom func(i int, n client.NewRoom) (uint64, error)
	// updateRoom stands in for the session's UpdateRoom (slice M3.2a3).
	updateRoom func(i int, room string, f client.RoomFields) (uint64, error)
	// writeMember stands in for the session's AddMember and RemoveMember
	// (slice M3.2a4).
	writeMember func(i int, room, user string, add bool) (uint64, error)
	// people stands in for the session's People, the index /invite and
	// /remove look a person up in (slice M3.2a5).
	people func(i int) *client.PeopleIndex
	// createChecks are the /create-private rooms, and the /thread ones
	// asked for as private, that wait for their row to be checked for
	// private: true (create.go, B6).
	createChecks []pubCheck
	// createdSay is the `created #x` of a create's follow that ended after
	// its result (endFollow), said at the end of the same update (B5).
	createdSay   string
	askNotJoined func(i int) bool
	// askRooms stands in for the session's AskRooms (slice M3.10e).
	askRooms func(i int, ids []string)
	// nameQuotes stands in for the session's NameQuotes (slice M3.10m).
	nameQuotes func(i int, refs []client.QuoteRef)
	// nameQuoteAuthors stands in for the session's NameQuoteAuthors.
	nameQuoteAuthors func(i int, ids []string)
	// quoteRefs are the linked messages laid out, as last named.
	quoteRefs []quoteRef
	// quotesFrom is the layout whose linked messages were last named;
	// quoteReads, quoteRenders and quoteHeads count the quoted messages
	// read, their text rendered and their first rows worked out, for the
	// work bounds.
	quotesFrom                           *paneLayout
	quoteReads, quoteRenders, quoteHeads int
	// asked is what of the screen the IDs to ask about were last taken
	// from (askrooms.go).
	asked askedFrom
	// askScans counts the looks for unknown IDs, for the work-bound test.
	askScans int
	// askThreads stands in for the session's AskThreads (slice M3.7a3).
	askThreads func(i int, parent string) bool
	discard    func(i int, key uint64) (client.OutboxEntry, bool)
	retrySend  func(i int, key uint64, as client.RetryFor) bool
	// uploadSent stands in for the sessions' UploadSent in tests
	// (uploadrow.go).
	uploadSent func(i int, key uint64, place int) (int64, bool)
	// uploadCancel stands in for the sessions' CancelUpload in tests.
	uploadCancel func(i int, key uint64, place int) bool
	// outTicking: an outTickMsg is on its way (outbox.go).
	outTicking bool
	// loadPage asks for a page in place of the sessions, in tests;
	// loadTicking: a loadTickMsg is on its way (paging.go).
	loadPage    func(i int, a loadAsk)
	loadTicking bool
	// connDue: when the connTickMsg on its way is due, zero for none
	// (connstate.go); reconnect stands in for the sessions'
	// ReconnectNow in tests.
	connDue   time.Time
	reconnect func(i int)

	// grapheme: the terminal reported Unicode mode 2027, so Bubble Tea's
	// renderer turned it on and measures by grapheme cluster, as the
	// layout does. Until then the view draws stand-ins for the clusters
	// the two measures disagree on (line.go, design §9.1).
	grapheme bool

	// The rooms (rooms.go): every server's rooms in sidebar order, the
	// current room, and the rooms visited before it, most recent first.
	order  []sideRow
	cur    roomRef
	recent []roomRef
	moved  bool // the user chose a room; until then the first row is current
	// restore is the last run's room (state.json's active_room), current
	// until the user moves once it is listed; active is the room last
	// saved as current (state.go).
	restore, active roomRef

	// The sidebar cursor (cursor.go): its room, while in ROOMS, and the
	// sidebar's first row, which moves only as far as the cursor or the
	// current room needs; sideBuf is sideShape's buffer.
	cursor  roomRef
	sideTop int
	// cursorHead: the cursor is on the heading of server cursor.srv, a
	// stop of its own (slice M2.2h5, decision 2A); cursor.id is then "".
	cursorHead bool
	sideBuf    []bool

	// The switcher (switcher.go): its query and the row with the ▶.
	query []rune
	// switchAt is the room the ▶ is on, by server and room ID, when
	// switchKeyed (else the first); switchMatched counts the rooms not
	// joined matched by the last switchList, for the test of the work
	// bound (slice M3.1d5, B1, B6, B8). switchDrawn is the room the last
	// frame drew the ▶ on (switchDrawnAny: one was), when switchSeen: a
	// frame since the user's last key; Enter goes there (B8, B11).
	switchAt switchKey
	// switchThreads is the room whose threads the open switcher lists, by
	// server and room ID, fixed when it opened ("" for none; slice M3.7a3,
	// B7), and threadsUnsent that its ask found the session's queue full
	// (B6).
	switchThreads  roomRef
	threadsUnsent  bool
	switchKeyed    bool
	switchMatched  int
	switchDrawn    switchKey
	switchDrawnAny bool
	switchSeen     bool

	// The help (help.go): its filter, typed or in use, and its scroll.
	filter     []rune
	filtering  bool
	helpScroll int

	// The Preferences (prefs.go): their scroll, how often they were
	// opened, and what the recheck of config.toml found; what the last
	// reload or edit said, the settings the last apply changed, while their
	// marks show, and when it applied them (reload.go).
	prefsScroll  int
	prefsOpen    int
	prefsChange  PrefsChange
	prefsNotices []prefsNotice
	prefsApplied []string
	prefsAt      time.Time // of prefsApplied; unread when that is empty
	prefsReloads int       // counts the reloads asked for (reload.go)
	// The server panel (serverpanel.go, slice M2.4e1): the server it
	// shows, and where it is scrolled.
	panelSrv int
	panelPos panelPos
	// viewer is the view overlay (viewoverlay.go, slice M2.4f2) while
	// it is open, and its last copy of the message.
	viewer viewState
	// prefsCreated: e made the starter config.toml for the editor that
	// runs now, for the notice on its return; prefsMade: one was made
	// since the last reload, so e edits it (slice M2.2h6).
	prefsCreated, prefsMade bool
	// exec gives the terminal to a command (tea.ExecProcess when nil; the
	// tests run it on their own).
	exec func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	// prefsUndo undoes the SIGINT ignore of each editor so far (Prefs.
	// IgnoreInterrupt); one already undone, by its exec's callback or an
	// earlier call, is not undone again. RunShell calls it
	// when the program ends: Bubble Tea may end before it takes the
	// exec, and then the exec's callback, which undoes it otherwise,
	// never runs (found by the code review).
	prefsUndo func()
	// The input's text in your editor (drafteditor.go, slice M4.1d2):
	// editorWait is when Ctrl+X was pressed, while the next key may be
	// Ctrl+E; draftJob the editor asked for whose return was not taken;
	// draftFiles the folders that stay until the end; editorSay the words of
	// a return not said yet (sayEditor), and failSaid the notice of an upload
	// that failed or was cancelled, which they wait for; stopping says that the program is
	// being ended from outside (RunShell), quitting that the user ended it;
	// editorEnd is when the last editor ended, and strayAt when a Return
	// meant for it came (strayReturn).
	editorWait time.Time
	draftJob   *draftJob
	draftFiles []*draftJob
	editorSay  *editorWords
	failSaid   *barNotice
	stopping   func() bool
	quitting   bool
	editorEnd  time.Time
	strayAt    time.Time
	// term is the terminal RunShell was given (nil without it). The editor
	// of e (editPrefs) is handed this *os.File as Stdin: os/exec passes
	// only an *os.File straight through, and for any other reader, such as
	// the pasteTap that wraps it, it makes a pipe and a copying goroutine
	// that holds the terminal after the command has exited. The sign-in's
	// tea.Exec runs in the process and reads through pasteTap on purpose.
	term *os.File

	// The message pane (pane.go, select.go): each room's data, the
	// current room's layout, where it is scrolled and what is selected,
	// and the notices' arrival count.
	panes map[roomRef]*paneData
	// preAuth: the server's connection has not signed in yet; a notice
	// without a room then is its welcome (notices.go, slice M2.4e2 B3).
	preAuth map[int]bool
	lay     *paneLayout
	pv      paneView
	seq     int
	// pending are the notices about servers that wait for a room
	// (states.go).
	pending []pendNote
	// bg is the terminal's background, once it said: the selection's tint.
	bg color.Color
	// now and loc are the clock and time zone of the times shown; nil for
	// the system's (tests set them).
	now func() time.Time
	loc *time.Location

	// Attention (unread.go): focus out since when, the last input, and
	// whether the current room was chosen by input (decision 4B);
	// wasInView and viewRef: the room that was in view after the last
	// update; tickAt: when the attended timer fires.
	focusOut bool
	// droppedAt: when a paste question closed because its room went
	// (dropPaste); an answer key right after is swallowed.
	droppedAt time.Time
	// closedAt: when a question closed, a command ran, or the reaction picker
	// or a message's menu (checkMsgMenu) closed by itself: an n (settleTime)
	// or a d (discardWait) just after was meant for it (M4.1a1, B22).
	closedAt time.Time
	// cameSel is the row the selection came to by itself, the one it was on
	// or its room gone, or that one pushed out of view (keepBottomRow), and
	// cameAt when, or when a d last did nothing on it (deleteKey): d leaves it
	// alone for discardWait. A key or a tap that moves it ends that, but not
	// closedAt's wait (M4.1a1, B20).
	cameSel itemKey
	cameAt  time.Time
	// focusBackAt is when focus last came back: a FocusIn, an input while it
	// was out, or the return of an editor or a sign-in (M4.5b, B6).
	focusBackAt time.Time
	// test is /notify test's countdown or result (notifytest.go); resultSeen
	// that the bar showed the result when the key now handled came.
	test       notifyTest
	resultSeen bool
	// handovers: how many editors and sign-ins were started whose return
	// was not handled yet (a fast double e queues two editors, which run
	// one after the other); above 0, nothing is handed to the sessions'
	// idle reports (unread.go). setIdle takes what would be, in tests.
	handovers int
	setIdle   func(i int, lastInput time.Time, idle, focusOut bool)
	// wrote: the update wrote into the draft; typing is what of the
	// message draft was last handed to the sessions, and setTyping takes
	// that, in tests (typingsend.go, slice M3.9b2).
	wrote bool
	// yank is what Ctrl+Y puts back, one for every text, in memory only;
	// yankLeft and yankAt are the text and cursor the deletion left, and
	// killedAt when Ctrl+K last deleted (undo.go; slice M4.1d1, B9, B11).
	yank       []rune
	yankPicks  []string // those picked into the text it is from, in yankRef
	yankRef    roomRef
	yankLeft   []rune
	yankAt     int
	killedAt   time.Time
	typing     typingDraft
	setTyping  func(i int, room string)
	focusOutAt time.Time
	lastInput  time.Time
	chosen     bool
	wasInView  bool
	viewRef    roomRef
	tickAt     time.Time
	ticking    bool // Init ran: the shell runs, and ticks
	// peek is the room open to read, not joined; nil for none
	// (openread.go). askRead stands in for a session's ReadRoom in tests.
	peek    *openRead
	askRead func(i int, room string) bool

	noteDue time.Time // when the noteTickMsg on its way is due (notices.go)

	// The bell (bell.go): the rate rule, a ring this update owes, and how
	// many rang (for tests).
	bells notify.Limiter
	ring  bool
	rang  int

	// The banner (banner.go).
	banners bannerState

	// The record in the terminal (record.go).
	record statusState
	// The window title's count (record.go, slice M3.11a).
	winTitle titleState

	// Pausing and muting (mute.go, slice M2.2h3): the open menu, the
	// status bar's notice, when the next timed mute ends (its tick), and
	// in tests, what sends a request in place of the sessions.
	menu    *muteMenu
	notice  *barNotice
	muteAt  time.Time
	setMute func(i int, room string, mu client.Mute) bool
	// The message menu (msgmenu.go, slice M4.1e2): the open one; when it
	// closed by itself, until a key not meant for it (B4); and the Enter that
	// chose a row, until another key, a paste, a click or the wheel (B10).
	msgMenu   *msgMenu
	menuGone  time.Time
	menuEnter time.Time
	// memberGone is when a person's menu closed by itself: the keys meant
	// for it and the taps then do nothing for settleTime (M4.4a2, B10).
	memberGone time.Time
	// askGone: when `Try again`'s question closed by itself (M4.2a9, B10).
	askGone time.Time
	// tried are the names of the files tried again, by the failed write and
	// its file's place, for the words that the first one came (B12); empty
	// for a file whose name shows nothing.
	tried map[triedFile]sanitize.Safe
	// The row Enter or a tap last tried again at once, and when (M4.1e4,
	// B5): the next tap on it waits.
	triedKey itemKey
	triedAt  time.Time
	// queueScans counts the looks at a queue for another user's failed
	// entry, for the work bound (M4.1e4, C21).
	queueScans int
	// Marking read on purpose (markread.go, slice M2.4b): the asks made,
	// the one the status bar waits on, and in tests the MarkRead in place
	// of the sessions.
	markSeq  uint64
	marking  markAsk
	markHook func(i int, a client.MarkAsk) bool
	// readHook takes the Reads in place of the sessions, in tests
	// (unread.go).
	readHook func(i int, room string, id store.LogID, epoch uint64)
	// setStatus sends a status request in place of the sessions, in
	// tests (yourstatus.go, slice M2.2h5).
	setStatus func(i int, v string) bool
	// askCmds asks for the server's command list in place of the sessions,
	// in tests (completion_server.go, slice M3.1c4).
	askCmds func(i int) (uint64, bool)

	// mouseOff: mouse capture is off for the session, by config.toml's
	// mouse or /mouse; pressed: the left button's press a tap
	// may end (mouse.go, slice M2.4g).
	mouseOff bool
	pressed  *mousePress

	// The Apron links of the links view (apronlink.go, slice M3.10a3):
	// the wait for a link's message; the Enter that followed a link (B12) or
	// came to MESSAGES (M4.1e2, B10), until another input; and for the tests,
	// the addresses read as links and the lookups of where one leads.
	msgWait *msgWait
	goEnter time.Time
	// roomAsk is the ask about a room not known, nil for none, askN the number of
	// the latest one, and askRoom a test's AskRoom in place of the
	// sessions' (apronask.go, slice M3.10j2).
	roomAsk      *roomAsk
	askN         uint64
	askRoom      func(i int, room string, n uint64) bool
	apronReads   int
	apronLookups int
	// labels are what the short labels of Apron links are made from
	// (apronlabel.go).
	labels labelState
	// The image previews (previews.go, slice M3.12c2): those open, each
	// server's one ask, the pictures kept, and the keys in view as last
	// handed to them.
	previews       map[previewKey]*openPreview
	previewGen     int // changes when a preview opens or closes
	previewAsks    map[int]*previewAsk
	askCount       uint64
	pictures       *client.Pictures[previewKey]
	previewsInView []previewKey
	// What is known of the pictures that are not open, and the bytes that
	// loaded by themselves (autopictures.go, slice M4.3a). autoStale: a
	// view, a list or an account changed, and all of them are looked at
	// after this update; autoLooked counts those looked at, for the work
	// test; autoSaid: the total's words were shown.
	auto                map[previewKey]*autoPic
	autoBytes           int64
	autoStale, autoSaid bool
	autoLooked          int
	// The marks of the pictures you closed, oldest first in closedOrder (autoshow.go, M4.3b, B14); keptFree: rows were kept for
	// one, so the terminal is asked how it draws them (B9).
	closedPics  map[closedPic]bool
	closedOrder []closedPic
	keptFree    bool
	// cell is a cell's size in pixels, zero until the terminal said how it
	// draws images, which it is asked at the first p that opens (B18), or
	// when the first picture loads by itself (M4.3a, B19);
	// noColors: the terminal has no colors (B4).
	cell              image.Point
	imageSupportAsked bool
	noColors          bool
	// halfBlocks: the terminal draws images with half-blocks (M3.12e1, B5).
	halfBlocks bool
	// imagesOver: it draws them over the text, with sixel or iTerm2, so an
	// enlarged picture is one cut-out (M3.12e2, B13).
	imagesOver bool
	// wheelHeld: the room drops wheel events, the last one at wheelAt, after
	// an enlarged picture (M3.12e2, B15) or the member list (M4.4a6, B16)
	// closed.
	wheelHeld bool
	wheelAt   time.Time
	// hasPreview and fetchPreview stand in for the sessions in tests.
	hasPreview   func(i int, url string) bool
	fetchPreview func(i int, ctx context.Context, url string) func() (client.Preview, error)
	// fetchAuto is as fetchPreview, for a picture loading by itself.
	fetchAuto func(i int, ctx context.Context, url string) func() (client.Preview, int64, error)
	// fetchPicture is as fetchPreview, for the view's picture.
	fetchPicture func(i int, ctx context.Context, url string) func() (client.Preview, error)
	// titleCleans counts the room titles cleaned for `#room_id` (M3.10d,
	// B7), titleSteps the collision keys noted and looked up for them
	// (M3.10g, B3).
	titleCleans, titleSteps int

	// The welcome screen, shown when servers.toml lists no server.
	welcome bool
	addr    []rune // the address typed on the welcome screen
	// welcomeSays is what shows under the field after a sign-in from it
	// that did not sign in: the reason or `sign-in cancelled`, then its
	// notes (signin.go); raw, drawn through sanitize.
	welcomeSays []string

	// The sign-in from inside the UI (signin.go, slice M2.3d2): one runs;
	// the servers that wait for the N79 question, in order; start runs a
	// session added while the UI runs (RunShell); execSignIn gives the
	// terminal to a sign-in (tea.Exec when nil; tests run it on their own).
	signing    bool
	signingFor *addLine // the /add-server line that sign-in runs for; nil for none
	asks       []int
	start      func(i int, s *client.Session)
	execSignIn func(tea.ExecCommand, tea.ExecCallback) tea.Cmd
	// following: the view moves to the first room of server follow,
	// added by /add-server, when its first room list comes, unless the
	// user moves first (slice M2.3f, B8, B11; signin.go). followDue: that
	// list came with a room, and the move waits for the input or
	// selection mode to be on top.
	follow    int
	following bool
	followDue bool
	// jf: the follow of the newest /join (joinfollow.go, slice M3.1d4);
	// openedNow: the update opened its room, a choice of the user's.
	jf        *joinFollow
	openedNow bool
	// insecureYes: the new addresses /add-server had a yes to the N79
	// question for, this run, by normalized address (B4; signin.go).
	insecureYes map[string]bool
	// members is the member list while modeMembers is on the stack, and
	// showMembers stands in for the session's ShowMembers in tests
	// (members.go, slice M4.4a3).
	members     membersView
	showMembers func(i int, room string)
}

// NewShell returns the shell for servers; with none, it opens on the
// welcome screen (docs/DESIGN.md §7.1, UX-1).
func NewShell(servers []Server, o Options) *Shell {
	m := &Shell{opts: o, stack: []mode{modeInput}, welcome: len(servers) == 0, mouseOff: o.MouseOff, browserWait: browserWatch,
		previews: map[previewKey]*openPreview{}, previewAsks: map[int]*previewAsk{}, pictures: client.NewPictures[previewKey](),
		auto: map[previewKey]*autoPic{}}
	for _, s := range servers {
		m.addServer(s)
	}
	m.notConnected()
	return m
}

// Init asks for the terminal's background, for the selection's tint
// (docs/DESIGN.md §8.6), and whether it keeps records (record.go), and
// starts the attended timer (unread.go).
func (m *Shell) Init() tea.Cmd {
	m.ticking = true
	m.nextAsk() // N79: the first listed server to ask about
	m.attend(nil)
	m.reportIdle()
	return tea.Batch(tea.RequestBackgroundColor, m.statusQuery(), m.bannerQuery(), m.attendTimer())
}

func (m *Shell) top() mode { return m.stack[len(m.stack)-1] }

func (m *Shell) push(md mode) { m.stack = append(m.stack, md) }

func (m *Shell) pop() {
	if len(m.stack) > 1 {
		m.stack = m.stack[:len(m.stack)-1]
	}
}

func (m *Shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	prev, sel := m.cur, m.pv.sel
	m.openedNow = false
	input := m.attend(msg)
	var cmd tea.Cmd
	if !m.statusAnswerMsg(msg) && !m.statusTickMsg(msg) && !m.bannerMsg(msg) {
		was, jf := m.draft, m.jf
		cmd = m.update(msg)
		if input && m.pv.sel != sel {
			m.cameAt = time.Time{} // the user moved it (M4.1a1, B20)
		}
		m.editEndsFollow(msg, was)
		m.editEndsJoinFollow(msg, was, jf)
		m.editChoosesRoom(msg, was)
	}
	m.followAdded()
	m.joinSettle()
	if n := m.createdSay; n != "" {
		// Before the check: its warning, in the same update, comes last.
		m.createdSay = ""
		cmd = tea.Batch(cmd, m.say("created "+n, stFaint))
	}
	cmd = tea.Batch(cmd, m.checkCreated()) // before the open: a public room is not opened
	m.followJoined()
	cmd = tea.Batch(cmd, m.settleAsk()) // M3.10j2: an asked room that is known opens
	m.syncPeek()                        // before the sidebar's cursor and window settle
	m.settleRooms()
	m.settleMembers()                          // M4.4a3, B11
	cmd = tea.Batch(cmd, m.settleSlash(input)) // M4.1a2: before the drafts swap
	cmd = tea.Batch(cmd, m.dropPaste())
	cmd = tea.Batch(cmd, m.moveFile()) // M4.2b1, B11: before the drafts swap
	if swapped, c := m.swapDraft(); swapped {
		// The sidebar's window follows the new room's input height.
		m.settleRooms()
		if input || prev.id != "" {
			// Another room's draft is not typed (completion.go), whoever
			// made the switch. A room that comes back after its rooms
			// went, with no key, keeps the popup following the rooms
			// (c2, B9).
			m.compUntyped()
		}
		cmd = tea.Batch(cmd, c)
	}
	if m.cur != prev && !input && !m.openedNow {
		// Made current on its own: not read until input (decision 4B).
		m.chosen = false
	}
	m.watchCurrent()
	cmd = tea.Batch(cmd, m.askPeek())
	m.placePending()
	m.askEmptied()        // M4.2a8, B9: after the drafts, which may hold an edit
	m.closeGonePreviews() // M3.12c2, B10: before the pane settles
	m.sweepAuto(prev)     // M4.3a, B23
	m.readUploads()       // M4.2a6, B11: the rows' numbers, before the pane settles
	m.settle()
	if !input && m.selecting() && (m.cur != prev || m.pv.sel != sel) {
		// No key or tap chose this row: the room in view went, and the
		// first room's newest row is selected (M4.1a1, B20).
		m.cameSel, m.cameAt = m.pv.sel, m.clock()
	}
	m.checkMsgMenu()                         // M4.1e2, B4: not in settle, which an empty pane leaves early
	m.checkMemberMenu()                      // M4.4a2, B10
	cmd = tea.Batch(cmd, m.lookForMessage()) // the message an Apron link names
	m.ahead()                                // the load ahead, where the pane settled (M2.4a3)
	m.scrolled()
	m.checkViewPicture()                   // M3.12e1, B15, B16
	cmd = tea.Batch(cmd, m.syncPreviews()) // M3.12c2, B6: what is in view
	if m.keptFree {
		cmd = tea.Batch(cmd, m.askImageSupport()) // M4.3b, B9: once a run
	}
	m.readCurrent()
	m.saveActive()
	m.settleInput()
	m.compSync()
	cmd = tea.Batch(cmd, m.settlePath())   // M4.2a5: after the popup names the folder
	cmd = tea.Batch(cmd, m.settleUpload()) // M4.2a4: after the popup, which holds it
	m.handRooms()                          // the unknown `#room_id`s now on screen (M3.10e)
	m.handQuotes()                         // the linked messages of what is laid out (M3.10m)
	m.placeMembers()                       // M4.4a6, B7
	m.handMembers()                        // M4.4a3, B16
	m.reportIdle()
	m.reportTyping()
	cmd = tea.Batch(cmd, m.sayEditor()) // M4.1d2: after settleUpload, whose words it waits for
	m.keepConverting()                  // M4.2b4, B10: where no other words stand
	if t := m.attendTimer(); t != nil {
		cmd = tea.Batch(cmd, t)
	}
	if b := m.bell(); b != nil {
		cmd = tea.Batch(cmd, b)
	}
	if b := m.banner(); b != nil {
		cmd = tea.Batch(cmd, b)
	}
	if t := m.outTick(); t != nil {
		// A wait counts down in the room in view, also one switched to.
		cmd = tea.Batch(cmd, t)
	}
	if t := m.loadTick(); t != nil {
		// A server's wait counts down on a gap or older row in view.
		cmd = tea.Batch(cmd, t)
	}
	if t := m.connTick(); t != nil {
		// The current server's wait counts down in the status bar.
		cmd = tea.Batch(cmd, t)
	}
	if t := m.membersTick(); t != nil {
		// A retry_after's wait counts down in the member list.
		cmd = tea.Batch(cmd, t)
	}
	if t := m.syncStatus(); t != nil {
		cmd = tea.Batch(cmd, t)
	}
	if t := m.muteTimer(); t != nil {
		cmd = tea.Batch(cmd, t)
	}
	if t := m.noteTick(); t != nil {
		// The status bar's notice goes at its minute's end.
		cmd = tea.Batch(cmd, t)
	}
	m.syncBox() // last: whether a refusal has its keys now
	return m, cmd
}

func (m *Shell) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width != m.width {
			m.aim = rowAim{} // M4.1c, B6
		}
		m.width = msg.Width
		// M4.3b, B13: under 8 rows the rows kept for pictures go.
		crossed := (msg.Height < fullHeight) != m.compact()
		m.holdRows(crossed && m.showSet(), func() {
			m.height = msg.Height
			if crossed && m.showSet() {
				m.lay, m.quotesFrom = nil, nil
			}
		})
	case tea.BackgroundColorMsg:
		m.bg = msg.Color
	case tea.KeyboardEnhancementsMsg:
		// Return and Ctrl+J are then different keys (docs/DESIGN.md §8.3).
		m.enhanced = msg.SupportsKeyDisambiguation()
	case attendTick:
		if msg.at.Equal(m.tickAt) {
			m.tickAt = time.Time{}
		}
	case tea.KeyPressMsg:
		m.wheelHeld = false // M3.12e2, B15
		m.inputs++
		away := !m.inMessages()
		// M4.5b, B6: before the key ends a notice over the result.
		m.resultSeen = m.resultShown()
		cmd := m.key(msg)
		m.resultSeen = false
		if away && m.inMessages() && m.isReturn(msg.String()) {
			// M4.1e2, B10: held down, it opens no menu there.
			m.goEnter = m.clock()
		}
		return cmd
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg:
		switch msg.(type) {
		case tea.MouseClickMsg, tea.MouseWheelMsg:
			m.inputs++ // M4.1c, B6
			if mo := msg.(tea.MouseMsg).Mouse(); mo.Button != tea.MouseLeft || m.tapTarget(mo.X, mo.Y).region != "refusal" {
				// But for a press on a refusal's box, as its keys.
				// M4.5b, B6: not as it brings focus back, nor just after.
				if m.resultShown() && !m.within(m.focusBackAt, time.Second) {
					m.endTest()
				}
				m.inputAfterLink("") // M3.10a3, B11
			}
			m.goEnter = time.Time{}      // M3.10a3, B12
			m.members.held = time.Time{} // M4.4a2, B3
			m.menuEnter = time.Time{}    // M4.1e2, B10: as another key
			m.killedAt = time.Time{}     // M4.1d1, B9
			m.editorWait = time.Time{}   // M4.1d2, B2
		}
		return m.mouse(msg.(tea.MouseMsg)) // mouse.go, slice M2.4g
	case signInDone:
		return m.signedIn(msg)
	case browserEnded:
		return m.browserFailed(msg)
	case tea.PasteMsg:
		if m.resultShown() {
			m.endTest() // M4.5b, B6: as a key
		}
		m.inputs++                 // M4.1c, B6
		m.inputAfterLink("")       // M3.10a3, B11
		m.menuEnter = time.Time{}  // M4.1e2, B10: as another key
		m.killedAt = time.Time{}   // M4.1d1, B9
		m.editorWait = time.Time{} // M4.1d2, B2
		if m.welcome && m.top() != modeConfirm {
			// The first line only: an address has none after it. While the
			// N79 question is open the paste is left out (below), as typed
			// keys are (welcomeKey): the address on screen stays the one a
			// yes signs in to.
			line, _, _ := strings.Cut(strings.ReplaceAll(msg.Content, "\r", "\n"), "\n")
			m.addr = append(m.addr, []rune(strings.TrimSpace(line))...)
			m.addr = m.addr[:min(len(m.addr), maxAddress)]
			m.welcomeSays = nil
		}
		if m.top() == modeHelp && m.filtering {
			m.addFilter(msg.Content)
		}
		if m.top() == modeSwitch {
			m.addQuery(msg.Content)
		}
		if m.top() == modeHistory {
			m.addHistQuery(msg.Content)
		}
		if m.top() == modeReact {
			return m.reactPaste(msg.Content) // M3.6a3, B7
		}
		if !m.welcome && m.top() == modeInput && m.menu == nil {
			// A paste never opens the completion popup, and closes an
			// open one (slice M3.1c1, B1), also on a word it starts
			// (slice M3.1c2, B1).
			m.compPasted()
			// A paste, bracketed or found by the burst rule (pasteTap),
			// inserts or attaches its file (attach.go, M4.2b1), and more
			// than 20 lines ask (paste.go; UX-9).
			return m.pasteInput(msg.Content)
		}
		if !m.welcome && !m.menuOpen() && (m.top() == modeSelection || m.top() == modeRooms) {
			return m.sayAway(msg.Content) // M4.2b1, B21
		}
		if m.top() == modeConfirm {
			// The question is open: this paste is left out, and the
			// status bar says so (the M2.3c mockup's smaller choices).
			return m.sayErr("a paste while asking was left out")
		}
	case tea.ModeReportMsg:
		// The values on which Bubble Tea switches its renderer to grapheme
		// widths (and turns the mode on).
		if msg.Mode == ansi.ModeUnicodeCore && (msg.Value == ansi.ModeSet ||
			msg.Value == ansi.ModeReset || msg.Value == ansi.ModePermanentlySet) {
			m.grapheme = true
		}
	case serverMsg:
		return m.event(msg)
	case pathReadMsg:
		return m.pathRead(msg)
	case uploadLookedMsg:
		return m.uploadLooked(msg)
	case attachLookedMsg:
		m.attachLooked(msg)
	case outTickMsg:
		m.outTicking = false // Update asks for the next
	case loadTickMsg:
		m.loadTicking = false // Update asks for the next
	case memberTickMsg:
		if msg.at.Equal(m.members.due) {
			m.members.due = time.Time{} // Update asks for the next
		}
	case connTickMsg:
		if msg.at.Equal(m.connDue) {
			m.connDue = time.Time{} // Update asks for the next
		}
	case movedTick:
		return m.movedSettle(msg.at)
	case noticeTick:
		if m.notice != nil && m.notice.at.Equal(msg.at) {
			m.notice = nil
		}
	case noteTickMsg:
		if msg.at.Equal(m.noteDue) {
			m.noteDue = time.Time{} // Update asks for the next
		}
	case notifyTickMsg:
		return m.notifyTicked(msg.n)
	case muteTick:
		if msg.at.Equal(m.muteAt) {
			m.muteAt = time.Time{}
		}
	case previewMsg:
		m.previewDone(msg)
	case pictureMsg:
		m.pictureDone(msg)
	case tea.ImageSupportMsg:
		m.imageSupport(msg)
	case tea.ColorProfileMsg:
		// 2 is colorprofile.ASCII, the last without colors: compared so
		// that the indirect module stays indirect (M3.12c2, B4).
		if none := msg.Profile <= 2; none != m.noColors {
			m.noColors, m.lay = none, nil // the cards' hints
		}
	case prefsCheckMsg:
		m.prefsCheck(msg)
	case prefsReloadMsg:
		return m.prefsReloaded(msg)
	case prefsEditedMsg:
		return m.prefsEdited(msg)
	case editorReturnMsg:
		m.editorReturned(msg)
	}
	return nil
}

// watchCurrent has each server's session watch the current room when it
// is on that server, and none otherwise (client.Session.Watch). It must
// stay the UI's only caller of Watch, keyed on m.cur alone: watching loads
// a room, opens a joined thread (N91), and leads to marking it read, so
// the sidebar cursor passing a room must not reach it
// (TestN91_CursorPassingThreadDoesNotOpenIt, TestWatchHasOneCaller).
func (m *Shell) watchCurrent() {
	for i := range m.servers {
		s := &m.servers[i]
		want := ""
		switch {
		case m.cur.srv == i && m.viewRoom(m.cur) != nil:
			want = m.cur.id
		case !m.moved && m.restore.srv == i && m.restore.id != "" && !s.listed:
			// The last run's room, named before the listing so that it
			// recovers first (docs/DESIGN.md §8.4; slice M2.2f3).
			want = m.restore.id
		}
		if s.watching != want {
			s.watching, s.keep, s.hi, s.up = want, 0, 0, false
			// M3.9b1 B8: the last watch's typists go; the session sends
			// this one's at once.
			s.setTyping(client.Typing{})
			if s.session != nil {
				s.session.Watch(want)
			}
		}
	}
}

// scrolled tells the current room's session where its pane is scrolled,
// when that changed, so that eviction keeps what is read (store.SetView).
func (m *Shell) scrolled() {
	if m.cur.srv < 0 || m.cur.srv >= len(m.servers) {
		return
	}
	s := &m.servers[m.cur.srv]
	if s.session == nil || s.watching == "" {
		return
	}
	if w, n := m.paneSize(); w <= 0 || n <= 0 {
		// No pane: the last position holds. "At the bottom" would let
		// eviction drop what is being read (found by the spec review).
		return
	}
	keep, hi, bottom := m.storeView()
	if keep != s.keep || hi != s.hi || bottom == s.up {
		s.keep, s.hi, s.up = keep, hi, !bottom
		s.session.Scrolled(keep, hi, bottom)
	}
}
