package ui

import (
	"image/color"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/store"
)

// The UI shell (docs/DESIGN.md §8.1, §8.2; slice M2.2b): the layouts by
// terminal size, the status bar, the stack of modes with its badge and the
// one rule for Esc, and the welcome screen of a first run. The rooms, the
// sidebar and the switcher are slice M2.2c (rooms.go, switcher.go).
// Messages (M2.2d), sending and sign-in (M2.3) come later; their keys are in
// the binding table already and do nothing yet. The help (slice M2.2g,
// help.go) lists the keys that work.

// Server is one server of servers.toml, in file order.
type Server struct {
	// Address is the normalized address (auth.Normalize).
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

// State is a server's saved state (state.json, docs/DESIGN.md §6.2), by
// user_id: the room current in the last run (§8.4), and each room's read
// cursor R, which places the "new messages" divider after a restart but
// counts nothing (§4.5; slice M2.2f3). The shell calls it from its own
// goroutine; it saves on its own schedule.
type State interface {
	ActiveRoom(user string) string
	Reads(user string) map[string]store.LogID
	SetActiveRoom(user, room string)
	SetRead(user, room string, r store.LogID) // r 0 forgets the room's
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
	// Note is a notice about the configuration, shown once in the first
	// room; "" for none. (A string keeps Options comparable: pane.go.)
	Note string
	// Prefs is what the Preferences overlay shows of config.toml
	// (prefs.go); nil: no file. (A pointer keeps Options comparable.)
	Prefs *Prefs
	// ReturnLF is config.toml's return_key = "lf" (docs/DESIGN.md §8.3):
	// without keyboard enhancements, a \n from the keyboard sends, as
	// Return does (input.go).
	ReturnLF bool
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
}

// mode is one entry of the mode stack (docs/DESIGN.md §8.2, UX-4).
type mode uint8

const (
	modeInput     mode = iota // INSERT: the default, always at the bottom
	modeSelection             // SELECT
	modeHelp                  // HELP: the help overlay (help.go)
	modeSwitch                // SWITCH: the room switcher (switcher.go)
	modeRooms                 // ROOMS: the sidebar cursor, over selection mode (cursor.go)
	modePrefs                 // PREFS: the Preferences overlay (prefs.go)
	modeConfirm               // a question, y/N, over the mode below it (paste.go)
	modeHistory               // HISTORY: the input history's popup (history_popup.go)
	modeServer                // SERVER: the server panel (serverpanel.go, slice M2.4e1)
	modeView                  // VIEW: the view overlay (viewoverlay.go, slice M2.4f2)
)

func (m mode) badge() string {
	// Confirm shows the badge of the mode below it (docs/DESIGN.md §8.2;
	// statusbar.go).
	return [...]string{"INSERT", "SELECT", "HELP", "SWITCH", "ROOMS", "PREFS", "", "HISTORY", "SERVER", "VIEW"}[m]
}

// serverMsg is an event of server i's session.
type serverMsg struct {
	i  int
	ev client.Event
}

// server is what the shell knows of one server. Its strings are drawn
// through sanitize.
type server struct {
	addr        string
	session     *client.Session
	title       string // server.title, raw; "" until the server frame
	state       client.State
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

	// The joined rooms (rooms.go).
	rooms    map[string]*room
	listed   bool // a full listing came on this connection
	hasRooms bool // the latest server frame lists rooms
	live     bool // the connection is live
	// youID and youName are yours, from the latest sign-in: a room's
	// people are told apart from you (N86).
	youID, youName string

	// saved is the server's saved state, nil for none; savedRead holds
	// youID's read cursors as saved, by the last run or this one, and
	// noSave says the identity is a guest that is new on each connection,
	// whose state could never be used (state.go).
	saved       State
	rlog        *slog.Logger // Server.ReadLog
	savedRead   map[string]store.LogID
	noSave      bool
	restoreRead bool // the last run's room was read (state.go)

	// scopes are the rooms' RoomScope, and quiet the latest Quiet: what
	// the record in the terminal counts (record.go).
	scopes map[string]client.RoomScope
	quiet  client.Quiet
	// scopesKnown: scopes and quiet are the server's since the latest
	// sign-in; the session sends them once Live (N102), so not between
	// a sign-in and Live (the Preferences, prefs.go).
	scopesKnown bool
	// hasStatus: the latest server frame lists status, so its mutes can
	// be set from here (mute.go, slice M2.2h3); hasStatusKnown: a server
	// frame came. askingFor are the rooms ("" for the pause) whose
	// request waits for its result.
	hasStatus, hasStatusKnown bool
	askingFor                 map[string]bool

	// Your chosen status (yourstatus.go, slice M2.2h5): as the session
	// holds it, from the you that came back; statusKnown: the server sent
	// one. statusList is the latest server frame's status, the optional
	// values it takes; askingStatus: a request waits for its result.
	status       string
	statusKnown  bool
	statusList   []string
	askingStatus bool

	// outbox is its outbox as the session last sent it (outbox.go, slice
	// M2.3b2): the posts that wait, in the order sent.
	outbox []client.OutboxEntry
}

// maxAddress is the most runes the welcome screen's address field holds;
// an address is far shorter, and a paste may be a whole clipboard.
const maxAddress = 1024

// Shell is the Bubble Tea model of the UI.
type Shell struct {
	opts    Options
	servers []server
	width   int
	height  int
	stack   []mode // the top receives the keys; never empty

	// The input (input.go, slice M2.3a): the current room's draft and
	// the cursor in it, as runes after it; the other rooms' drafts, and
	// the room the draft is of; the input's first row in view.
	draft   []rune
	back    int
	drafts  map[roomRef]draftState
	draftAt roomRef
	inTop   int
	inCache inputCache
	// enhanced: the terminal granted keyboard enhancements, so Return
	// and Ctrl+J are told apart; else Return is \r and Ctrl+J \n. sawCR:
	// a \r came in this run; lfHint: a lone \n made a line break before
	// any did (the status bar's hint); lastEnter: when the last \r came,
	// for \r\n. returnSet: what /set return chose.
	enhanced, sawCR, lfHint bool
	lastEnter               time.Time
	// justCR: the last key was a \r; afterCR: the one before this key.
	justCR, afterCR bool
	returnSet       returnSetting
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
	// walk is the Alt+Up and Alt+Down walk through it (history.go).
	walk histWalk
	// confirm is the question of confirm mode, while it is open (paste.go).
	confirm *confirmState
	// send, discard and retrySend stand in for the sessions in tests.
	send      func(i int, p client.Post) (uint64, error)
	discard   func(i int, key uint64) (client.OutboxEntry, bool)
	retrySend func(i int, key uint64)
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
	query     []rune
	switchSel int

	// The help (help.go): its filter, typed or in use, and its scroll.
	filter     []rune
	filtering  bool
	helpScroll int

	// The Preferences (prefs.go): their scroll, how often they were
	// opened, and what the recheck of config.toml found; what the last
	// reload or edit said, and the settings it changed (reload.go).
	prefsScroll  int
	prefsOpen    int
	prefsChange  PrefsChange
	prefsNotices []prefsNotice
	prefsApplied []string
	prefsReloads int // counts the reloads asked for (reload.go)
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
	focusOut   bool
	focusOutAt time.Time
	lastInput  time.Time
	chosen     bool
	wasInView  bool
	viewRef    roomRef
	tickAt     time.Time
	ticking    bool      // Init ran: the shell runs, and ticks
	noteDue    time.Time // when the noteTickMsg on its way is due (notices.go)

	// The bell (bell.go): the rate rule, a ring this update owes, and how
	// many rang (for tests).
	bells notify.Limiter
	ring  bool
	rang  int

	// The record in the terminal (record.go).
	record statusState

	// Pausing and muting (mute.go, slice M2.2h3): the open menu, the
	// status bar's notice, when the next timed mute ends (its tick), and
	// in tests, what sends a request in place of the sessions.
	menu    *muteMenu
	notice  *barNotice
	muteAt  time.Time
	setMute func(i int, room string, mu client.Mute) bool
	// Marking read on purpose (markread.go, slice M2.4b): the asks made,
	// the one the status bar waits on, and in tests the MarkRead in place
	// of the sessions.
	markSeq  uint64
	marking  markAsk
	markHook func(i int, a client.MarkAsk) bool
	// setStatus sends a status request in place of the sessions, in
	// tests (yourstatus.go, slice M2.2h5).
	setStatus func(i int, v string) bool

	// mouseOff: mouse capture is off for the session, by config.toml's
	// mouse or Ctrl+Y and /mouse; pressed: the left button's press a tap
	// may end (mouse.go, slice M2.4g).
	mouseOff bool
	pressed  *mousePress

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
	// insecureYes: the new addresses /add-server had a yes to the N79
	// question for, this run, by normalized address (B4; signin.go).
	insecureYes map[string]bool
}

// NewShell returns the shell for servers; with none, it opens on the
// welcome screen (docs/DESIGN.md §7.1, UX-1).
func NewShell(servers []Server, o Options) *Shell {
	m := &Shell{opts: o, stack: []mode{modeInput}, welcome: len(servers) == 0, mouseOff: o.MouseOff}
	for _, s := range servers {
		m.addServer(s)
	}
	m.notConnected()
	if o.Note != "" {
		m.pend(pendNote{anyRoom: true, text: o.Note})
	}
	return m
}

// Init asks for the terminal's background, for the selection's tint
// (docs/DESIGN.md §8.6), and whether it keeps records (record.go), and
// starts the attended timer (unread.go).
func (m *Shell) Init() tea.Cmd {
	m.ticking = true
	m.nextAsk() // N79: the first listed server to ask about
	m.attend(nil)
	return tea.Batch(tea.RequestBackgroundColor, m.statusQuery(), m.attendTimer())
}

func (m *Shell) top() mode { return m.stack[len(m.stack)-1] }

func (m *Shell) push(md mode) { m.stack = append(m.stack, md) }

func (m *Shell) pop() {
	if len(m.stack) > 1 {
		m.stack = m.stack[:len(m.stack)-1]
	}
}

func (m *Shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	prev := m.cur
	input := m.attend(msg)
	var cmd tea.Cmd
	if !m.statusAnswerMsg(msg) && !m.statusTickMsg(msg) {
		was := m.draft
		cmd = m.update(msg)
		m.editEndsFollow(msg, was)
	}
	m.followAdded()
	m.settleRooms()
	if m.swapDraft() {
		// The sidebar's window follows the new room's input height.
		m.settleRooms()
	}
	if m.cur != prev && !input {
		// Made current on its own: not read until input (decision 4B).
		m.chosen = false
	}
	m.watchCurrent()
	m.placePending()
	m.settle()
	m.ahead() // the load ahead, where the pane settled (M2.4a3)
	m.scrolled()
	m.readCurrent()
	m.saveActive()
	m.settleInput()
	if t := m.attendTimer(); t != nil {
		cmd = tea.Batch(cmd, t)
	}
	if b := m.bell(); b != nil {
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
	return m, cmd
}

func (m *Shell) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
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
		return m.key(msg)
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg:
		return m.mouse(msg.(tea.MouseMsg)) // mouse.go, slice M2.4g
	case signInDone:
		return m.signedIn(msg)
	case tea.PasteMsg:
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
		if !m.welcome && m.top() == modeInput && m.menu == nil {
			// A paste only inserts, bracketed or found by the burst rule
			// (pasteTap), and more than 20 lines ask (paste.go; UX-9).
			return m.paste(msg.Content)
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
	case outTickMsg:
		m.outTicking = false // Update asks for the next
	case loadTickMsg:
		m.loadTicking = false // Update asks for the next
	case connTickMsg:
		if msg.at.Equal(m.connDue) {
			m.connDue = time.Time{} // Update asks for the next
		}
	case noticeTick:
		if m.notice != nil && m.notice.at.Equal(msg.at) {
			m.notice = nil
		}
	case noteTickMsg:
		if msg.at.Equal(m.noteDue) {
			m.noteDue = time.Time{} // Update asks for the next
		}
	case muteTick:
		if msg.at.Equal(m.muteAt) {
			m.muteAt = time.Time{}
		}
	case prefsCheckMsg:
		m.prefsCheck(msg)
	case prefsReloadMsg:
		return m.prefsReloaded(msg)
	case prefsEditedMsg:
		return m.prefsEdited(msg)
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
		case m.cur.srv == i && m.roomOf(m.cur) != nil:
			want = m.cur.id
		case !m.moved && m.restore.srv == i && m.restore.id != "" && !s.listed:
			// The last run's room, named before the listing so that it
			// recovers first (docs/DESIGN.md §8.4; slice M2.2f3).
			want = m.restore.id
		}
		if s.watching != want {
			s.watching, s.keep, s.hi, s.up = want, 0, 0, false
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

// event applies what the shell shows of a session event.
func (m *Shell) event(msg serverMsg) tea.Cmd {
	if msg.i < 0 || msg.i >= len(m.servers) {
		return nil
	}
	m.logEvent(msg.i, msg.ev) // before the event changes what it reads
	roomless := !m.servers[msg.i].hasRooms && len(m.servers[msg.i].rooms) == 0
	changed := m.roomEvent(msg.i, msg.ev)
	switch msg.ev.(type) {
	case client.SignedIn, client.IdentityChanged:
		changed = true
	}
	if changed {
		m.servers[msg.i].namePeople()
		m.reorder()
	}
	if r, ok := m.firstRoom(msg.i); roomless && ok {
		// N6 (B16): the placeholder pane goes, and the view and the posts
		// sent without a room move to the first room in the sidebar,
		// however it was learned; the history's room-less entries too.
		m.history.moveRoomless(m.servers[msg.i].addr, r.id)
	}
	m.paneEvent(msg.i, msg.ev)
	m.noticeEvent(msg.i, msg.ev)
	m.stateEvent(msg.i, msg.ev)
	s := &m.servers[msg.i]
	switch ev := msg.ev.(type) {
	case client.SignedIn:
		s.scopesKnown = false
		s.acct = account{scheme: ev.Scheme, id: ev.You.UserID, tokenless: ev.NewIdentity && !ev.TokenIssued, known: true}
	case client.IdentityChanged:
		s.acct.id = ev.You.UserID // B4: the scheme stays
	case client.StateChanged:
		wasLive := s.conn.liveConn
		if ev.State == client.Live && !wasLive {
			s.liveAt, s.liveEnd = m.clock(), time.Time{}
		}
		s.connEvent(ev, m.clock())
		if wasLive && !s.conn.liveConn {
			s.liveEnd = m.clock()
		}
		s.state = ev.State
		s.signedOut = ev.State == client.SignedOut
		if s.signedOut {
			// B4 (the user, 2026-12-13, on the M2.4e3 code review): the
			// denied account is forgotten, so the next sign-in's
			// connection reads `not yet`.
			s.acct = account{}
		}
		if ev.State == client.Live {
			s.scopesKnown = true
		}
	case client.ServerChanged:
		s.title = ev.Server.Title
		s.apron, s.agent = ev.Server.Apron, ev.Server.Agent
		s.desc, s.caps = ev.Server.Description, slices.Clone(ev.Server.Capabilities)
		s.hasStatus, s.hasStatusKnown = ev.Server.HasCapability("status"), true
		s.statusList = slices.Clone(ev.Server.Status)
	case client.YourStatus:
		s.status, s.statusKnown = ev.Value, ev.Known
	case client.StatusResult:
		return m.statusResult(msg.i, ev)
	case client.Notify:
		m.bellEvent(msg.i, ev)
	case client.RoomScope, client.Quiet:
		m.statusEvent(msg.i, ev)
	case client.MuteResult:
		return m.muteResult(msg.i, ev)
	case client.Marked:
		return m.markedEvent(msg.i, ev)
	case client.OutboxChanged:
		return m.outboxEvent(msg.i, ev)
	}
	m.followEvent(msg.i, msg.ev)
	return nil
}

// key handles a key press through the binding table.
func (m *Shell) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.welcome && m.top() != modeConfirm {
		// No help here: the welcome screen's few keys are on it, but
		// for Ctrl+Y, whose notice says what it did (docs/DESIGN.md
		// §8.3). Its question (N79) has the keys first.
		// A notice (Ctrl+Y's) goes at the next key, as below.
		m.notice = nil
		return m.welcomeKey(msg, k)
	}
	m.afterCR, m.justCR = m.justCR, false
	// A notice goes at the next key (slice M2.2h3).
	m.notice = nil
	if m.top() == modeConfirm {
		// Over a menu too: Ctrl+C's question (slice M2.3b2).
		return m.confirmKey(msg, k)
	}
	if m.menu != nil {
		// The menu is the topmost popup: it has the keys, and Esc closes
		// it (docs/DESIGN.md §8.2).
		return m.menuKey(k)
	}
	switch m.top() {
	case modeHelp:
		return m.helpKey(msg, k)
	case modeSwitch:
		return m.switchKey(msg, k)
	case modeHistory:
		return m.historyKey(msg, k)
	case modePrefs:
		return m.prefsKey(msg, k)
	case modeServer:
		return m.serverKey(msg, k)
	case modeView:
		return m.viewKey(msg, k)
	}
	if m.top() == modeSelection {
		switch {
		case k == "enter":
			// A \n right after this \r is the same press (keyNewline).
			m.lastEnter, m.justCR = m.clock(), true
		case k == "ctrl+j" && m.afterCR && m.clock().Sub(m.lastEnter) < crlfWindow:
			return nil // the \n of a \r\n
		case k == "ctrl+j" && !m.enhanced && m.returnLF():
			// Return, where it sends \n: Enter on a gap or older row
			// (slice M2.4a2 B4; found by its code review).
			k = "enter"
		}
	}
	a := lookup(k, m.top(), len(m.draft) == 0)
	if a == 0 && m.top() == modeInput && msg.Mod&tea.ModAlt != 0 {
		// One without a binding (V-UX-8).
		return m.escThenKey(msg)
	}
	if a == 0 {
		// A key without a binding types its text in the input.
		if m.top() == modeInput && msg.Text != "" {
			return m.insert(msg.Text)
		}
		return nil
	}
	if !rowOf(a).works {
		// Its slice is not in yet (docs/PLAN.md); the help does not list it.
		return nil
	}
	cmd, _ := m.do(a, k, msg)
	return cmd
}

// escThenKey is Alt+key in the input as Esc, then the key: Esc then a
// key, typed quickly through a multiplexer, arrives as Alt+key
// (docs/DESIGN.md §8.2, V-UX-8).
func (m *Shell) escThenKey(msg tea.KeyPressMsg) tea.Cmd {
	m.escape()
	plain := msg
	plain.Mod &^= tea.ModAlt
	if plain.Text == "" && plain.Mod == 0 && unicode.IsPrint(plain.Code) {
		plain.Text = string(plain.Code)
	}
	return m.key(plain)
}

// do runs action a, pressed as key k, and reports whether the shell
// handles a: exactly the rows marked works (TestHelpListsWorkingBindings).
func (m *Shell) do(a action, k string, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch a {
	case actSwitcher, actNextRoom, actPrevRoom, actRoomByNumber, actRooms,
		actCursorUp, actCursorDown, actCursorFirst, actCursorLast, actCursorGo, actCursorBack:
		// The user moves, or goes to choose a room: a server /add-server
		// added no longer takes the view (B8). A key that moves nothing
		// (a number with no row, a heading, the room in view) does not.
		cur, cursor, head, top := m.cur, m.cursor, m.cursorHead, m.top()
		defer func() {
			moved := top == modeRooms && (m.cursor != cursor || m.cursorHead != head)
			if moved || m.cur != cur || m.top() != top {
				m.following = false
			}
		}()
	}
	switch a {
	case actQuit:
		// With posts in the outbox it asks first (outbox.go).
		return m.quit(), true
	case actSend:
		return m.keyEnter(), true
	case actNewline:
		return m.keyNewline(k), true
	case actLeft:
		m.left()
	case actRight:
		m.right()
	case actLineUp:
		m.lineUp()
	case actLineDown:
		m.lineDown()
	case actDeleteLine:
		m.deleteLine()
	case actSetReturn, actAddServer:
		// A command (/set return, /add-server), run from the input
		// (input.go).
	case actRedraw:
		return tea.ClearScreen, true
	case actHelp:
		m.openHelp()
	case actPrefs:
		return m.openPrefs(), true
	case actPrefsEdit:
		return m.editPrefs(), true
	case actPrefsReload:
		return m.reloadPrefs(false), true
	case actServerPanel:
		m.openServer()
	case actServerStep:
		// Tab and Shift+Tab in the panel (serverKey); nothing elsewhere.
	case actView:
		m.openView(false)
	case actPause:
		return m.openPause(), true
	case actMute:
		return m.openMute(), true
	case actStatus:
		return m.openStatus(), true
	case actSwitcher:
		m.openSwitcher()
	case actNextRoom:
		m.step(1)
		m.cursorFollows()
	case actPrevRoom:
		m.step(-1)
		m.cursorFollows()
	case actRoomByNumber:
		// 1–9 in selection mode and the sidebar, Alt+1–Alt+9: the first
		// nine rows.
		if k == "" {
			break
		}
		if m.top() == modeRooms && m.cursorHead {
			// A heading is not a room (the M2.2h5 mockup).
			return m.say("s sets your status here", stFaint), true
		}
		for i := range min(9, len(m.order)) {
			if n := int(k[len(k)-1]) - '0'; numberAt(i) == n {
				// The mode stays; from the cursor, selection mode, as its
				// Enter (M2.4h B1).
				m.cursorGo(m.order[i].ref)
			}
		}
	case actSelect:
		if k == "esc" {
			m.escape()
		} else {
			m.enterSelect() // Up in an empty input (decision 1)
		}
	case actScrollUp, actScrollDown, actPageUp, actPageDown, actTop, actBottom:
		if m.inRooms() || (m.top() == modeHelp && !m.selecting()) {
			// The extras that hold anywhere: the cursor has the keys, also
			// under the help opened from it, and the selection must stay
			// where it was (the code review). From the help over the
			// input they would push selection mode over the help.
			break
		}
		// Shift+Up/Down and PgUp/PgDn work in the input too: they enter
		// selection mode first.
		if !m.selecting() {
			m.enterSelect()
			if k == "shift+up" || k == "shift+down" {
				break // on the newest message, as Up (found by the code review)
			}
		}
		m.scroll(a)
	case actBack:
		if k == "esc" {
			m.escape()
		} else {
			m.toInput()
		}
	case actRooms, actCursorUp, actCursorDown, actCursorFirst, actCursorLast, actCursorGo, actCursorBack:
		return m.cursorKey(a), true
	case actLoad:
		m.loadSelected()
	case actMarkRead:
		// m on a gap, older or failure row (slice M2.4b, B4); on any
		// other row it does nothing.
		if m.selMarkable() {
			return m.markRead(false), true
		}
	case actRetry:
		if o := m.selOut(); o != nil {
			m.retryPost(o)
			break
		}
		m.retry()
	case actDiscard:
		if o := m.selOut(); o != nil {
			return m.discardRow(o), true
		}
	case actEditPost:
		if o := m.selOut(); o != nil {
			return m.editRow(o), true
		}
	case actReconnect:
		m.reconnectNow() // silent when no server waits (B10 of M2.4d)
	case actMouse:
		return m.toggleMouse(), true // mouse.go, slice M2.4g B4
	case actDeleteBack:
		m.deleteBack()
	case actHistory:
		switch k {
		case "ctrl+r":
			m.openHistory()
		case "alt+up", "alt+down":
			// With nothing to step to, Esc then the key (B13: the two
			// arrive alike through a multiplexer).
			if !m.walkHistory(map[string]int{"alt+up": 1, "alt+down": -1}[k]) {
				return m.escThenKey(msg), true
			}
		}
	default:
		// Every other action arrives with its slice (docs/PLAN.md).
		return nil, false
	}
	return nil, true
}

// escape is the one rule for Esc (docs/DESIGN.md §8.2), in order:
//  1. close the topmost overlay, popup, or confirm: the help, whose
//     filter is cleared first; the Preferences (M2.2h1); the switcher, at once, also with text typed
//     (agreed on the M2.2c mockup); the input history's popup, the draft
//     as it was (M2.3e); the server panel (M2.4e1); confirm, as its no
//     (slice M2.3c); the view overlay (M2.4f2);
//  2. otherwise cancel a reply or edit and restore the draft (M3);
//  3. otherwise, from the input, enter selection mode;
//  4. in selection mode, return to the input; in the sidebar cursor
//     too, without switching (agreed on the M2.2d4 mockup).
//
// Esc never discards typed text.
func (m *Shell) escape() {
	switch m.top() {
	case modeHelp:
		if m.filtering || len(m.filter) > 0 {
			m.filter, m.filtering, m.helpScroll = nil, false, 0
		} else {
			m.pop()
		}
	case modeSwitch, modePrefs, modeHistory, modeServer, modeView:
		m.pop()
	case modeConfirm:
		m.answer(false)
	case modeInput:
		m.enterSelect()
	case modeSelection, modeRooms:
		m.toInput()
	}
}

// toInput leaves selection mode, and the sidebar cursor over it, for the
// input.
func (m *Shell) toInput() {
	for m.top() == modeRooms || m.top() == modeSelection {
		m.pop()
	}
}

// welcomeKey handles the welcome screen's keys: the address field. Esc does
// nothing: there is nothing to select (agreed on the M2.2b mockup).
// Ctrl+Y turns mouse capture off and on, as anywhere but VIEW, SERVER and
// a question (B5 of M2.4g).
func (m *Shell) welcomeKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "ctrl+y":
		return m.toggleMouse()
	case "ctrl+l":
		return tea.ClearScreen
	case "enter":
		// The sign-in (signin.go), to an address that works; the line
		// under the field already says why one does not.
		if a, err := auth.Normalize(strings.TrimSpace(string(m.addr))); err == nil {
			return m.signIn(-1, a)
		}
	case "backspace", "ctrl+h":
		if n := len(m.addr); n > 0 {
			m.addr = m.addr[:n-1]
		}
		m.welcomeSays = nil
	default:
		if msg.Text != "" && k != "esc" {
			m.addr = append(m.addr, []rune(msg.Text)...)
			m.addr = m.addr[:min(len(m.addr), maxAddress)]
			m.welcomeSays = nil
		}
	}
	return nil
}
