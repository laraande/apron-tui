package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// The binding table of docs/DESIGN.md §8.3 (decision 9, UX-3): every action
// has at least one binding that every terminal delivers ("always"), from
// the legacy-safe set: Ctrl+letter, Enter, Tab, Esc, the arrow keys, plain
// keys in selection mode, and slash commands. Bindings that need Alt,
// Shift+Enter, function keys, Home, End, PgUp/PgDn, Ctrl+/ or Ctrl with an
// arrow are extras; four actions of M4.1b have only those (extrasOnly).
// A retry and a move have no binding of their own (M4.1e3, B8): Enter and the
// message menu run them (keyless in the test).
// TestBindingTable walks it; the shell looks keys up in it.

// action is something a key or a command does.
type action uint8

const (
	actSend action = iota + 1
	actNewline
	actSwitcher
	actNextRoom
	actPrevRoom
	actRoomByNumber
	actMembers
	actSelect // enter selection mode
	actBack   // leave selection mode for the input (docs/DESIGN.md §8.2)
	actScrollUp
	actScrollDown
	actTop
	actBottom
	actPageDown
	actPageUp
	actHelp
	actReconnect
	actMouse
	actMarkRead
	actHistory
	actComplete
	actDeleteBack
	actRedraw
	actQuit
	// The sidebar cursor (slice M2.2d4); after actQuit, so the earlier
	// actions keep their values.
	actRooms       // from selection mode into the sidebar
	actCursorUp    // the cursor up a row
	actCursorDown  // the cursor down a row
	actCursorFirst // the cursor to the first row
	actCursorLast  // the cursor to the last row
	actCursorGo    // switch to the cursor's room, in selection mode (M2.4h B1)
	actCursorBack  // back to the messages without switching
	// The pane's state rows (slice M2.2e).
	actRetry // Enter or the menu on a failed row or notice
	// The Preferences overlay (slice M2.2h1).
	actPrefs
	// In the Preferences (slice M2.2h2).
	actPrefsEdit   // edit config.toml in the editor, then apply it
	actPrefsReload // read config.toml again, and apply it
	// Pausing and muting (slice M2.2h3).
	actPause // pause notifications on every server, in the Preferences
	actMute  // mute or unmute the sidebar cursor's room
	// Your status (slice M2.2h5).
	actStatus // choose your status on the sidebar cursor's server heading
	// The input's editing keys (slice M2.3a).
	actLeft          // the cursor back one character
	actRight         // the cursor on one character
	actLineUp        // the cursor to the row above, in a draft
	actLineDown      // the cursor to the row below
	actDeleteToStart // Ctrl+U: delete to the start of the line
	// /set return cr|lf (slice M2.3a): the one command before M3's.
	actSetReturn
	// The outbox's rows (slice M2.3b2).
	actEditPost // e on one: its text back into the input
	// /add-server <address> (slice M2.3f): sign in to a server while the
	// UI runs.
	actAddServer
	// Enter on a selected gap or older row (slice M2.4a2).
	actLoad
	// The server panel (slice M2.4e1).
	actServerPanel // open it
	actServerStep  // Tab and Shift+Tab in it: the next or previous server
	// The view overlay (slice M2.4f2).
	actView // v on a selected message: open it
	// /nick <name> (slice M3.1b3).
	actNick
	// /join (slice M3.1d3).
	actJoin
	// /create and /create-private (slice M3.2a2).
	actCreate
	actCreatePrivate
	// /leave (slice M3.1d2).
	actLeave
	// /rename and /topic (slice M3.2a3).
	actRename
	actTopic
	// /invite and /remove (slice M3.2a4).
	actInvite
	actRemove
	// The completion popup's keys (slice M3.1c1): move in it, choose, close.
	actCompleteMove
	actCompleteChoose
	actCompleteClose
	// Replies (slice M3.4a1): r on a selected message; Esc in the input
	// with a reply drops it (escape; the row is the help's).
	actReply
	actCancelReply
	// Delete your message (slice M3.5a3): d on a selected message.
	actDelete
	// Move a message (slice M3.5a4): the message menu's row.
	actMove
	// A thread from a message (slice M3.7a2): t on a selected message.
	actThreadFrom
	// React to a message (slice M3.6a2): + on a selected message.
	actReact
	// /thread (slice M3.7a1).
	actThread
	// Copy the selected row's text (slice M3.10a1): y.
	actCopy
	// The links view (slice M3.10a2): o.
	actLinks
	// Copy a link (slice M3.10b): c in the sidebar, the menu's row.
	actCopyLink
	// Image previews (slice M3.12c2): p.
	actPreview
	// The next unread room (slice M4.1a1): n, and Alt+A anywhere.
	actNextUnread
	// The command line over the draft (slice M4.1a2): `/`.
	actCommandLine
	// /refresh (slice M4.1e1): read a room open to read again.
	actRefresh
	// The input's keys that move and delete further (slice M4.1b), the
	// moves first (movesDraft, editsDraft).
	actLineStart // to the start of the line typed
	actLineEnd
	actRowStart // to the start of the row on screen
	actRowEnd
	actWordLeft
	actWordRight
	actDeleteWord  // the word before the cursor
	actDeleteAfter // the character after it
	// The keys of slice M4.1d1, after those of M4.1b (editsDraft).
	actDeleteToEnd // to the end of the line, or else the switcher
	actPutBack     // what was deleted
	actUndo        // the last step
	// /upload <path> [caption] (slice M4.2a4).
	actUpload
	// The input's text in your editor (slice M4.1d2).
	actDraftEditor
	// /notify test (slice M4.5b).
	actNotifyTest
)

// scope is where a key has its binding.
type scope uint8

const (
	anywhere    scope = iota
	inInput           // the input has the keys
	emptyInput        // the input has the keys and holds no text
	inSelection       // selection mode
	inRooms           // the sidebar cursor (ROOMS, slice M2.2d4)
	inPrefs           // the Preferences overlay (PREFS, slice M2.2h2)
	inServer          // the server panel (SERVER, slice M2.4e1)
	inComplete        // the completion popup over the input (slice M3.1c1): compKey has these keys
	inReply           // the input while the draft holds a reply (slice M3.4a1): escape has this key
)

// binding is one key of an action.
type binding struct {
	key   string // as tea.Key.String() names it: "ctrl+k", "esc", "j", "G"
	scope scope
	extra bool // only where the terminal reports it (§8.3, right column)
}

// helpText is the row's text in the help and the command list (or
// commandText, for a command with its own): its help's name for it, or
// else its name.
func (r row) helpText() string {
	if r.help != "" {
		return r.help
	}
	return r.name
}

// commandText is the help's text for one command of the row.
func (r row) commandText(c string) string {
	if t, ok := r.commandHelp[c]; ok {
		return t
	}
	return r.helpText()
}

// row is one action of the table.
type row struct {
	act      action
	name     string // the design table's row; the help shows it
	keys     []binding
	commands []string // slash commands; each always arrives
	wheel    bool     // the mouse wheel does it too (optional, D2)
	// atOnce are the commands that Enter on their row in the `/` popup runs
	// at once (slice M4.1a2, B6): those that never take words, but not
	// /leave, which leaves a public room without a question, nor /quit,
	// which would lose the draft without one.
	atOnce []string
	// works marks an action the shell handles now. Only such an action's
	// keys do anything, and only such an action is listed in the help
	// (CLAUDE.md; TestHelpListsWorkingBindings): the slice that wires an
	// action up sets it.
	works bool
	help  string // the help's name for it, when not name
	// find is one more word the help's filter finds the row by.
	find string
	// wrap: the help wraps the row's name where it does not fit, so that it
	// is whole on a phone (M4.1d1, B20).
	wrap bool
	// capHelp is a second help entry for the row's selection-mode keys,
	// listed only while the focused room's server frame lists cap (slice
	// M3.5a2, B14); the first is always listed.
	cap, capHelp string
	// capOnly: the row has no help entry of its own, only capHelp's
	// (slice M3.5a3, B8).
	capOnly bool
	// commandHelp is the text of a command that has its own, where the
	// row's is wrong for it: /help may be answered by the server.
	commandHelp map[string]string
	// run is the step of a row whose commands the client runs itself
	// (N116): /set return, slice M2.3a; /add-server, slice M2.3f; /read
	// and /read all, slice M2.4b; /reconnect, slice M2.4d; /mouse, slice
	// M2.4g; /keys, /help and /quit, slice M3.1b2; /prefs, slice M4.1a1; /nick, /status, /mute
	// and /unmute, slice M3.1b3; /leave, slice M3.1d2. It takes the line as
	// typed, less the spaces and line breaks at its end, and its words.
	// A row with a run is found by the first word of its commands
	// (commandRow), and its commands are listed in the help: what runs
	// locally (slice M3.1b2, B15), /help too, though a server with
	// commands gets it (localRow). It is set in init, since the
	// steps read the table.
	run func(m *Shell, text string, f []string) tea.Cmd
	// fallback says, for each command of a row with a run, by its first
	// word, what it falls back on where the server lacks what it needs
	// (N116; localRow). A command with no entry fails the walk test
	// (TestCommandFallbackWalk).
	fallback map[string]fallback
}

// fallback is when a local command's line goes to the server instead.
type fallback uint8

const (
	fallNone   fallback = iota + 1 // never: it always runs here
	fallRooms                      // the server is known to lack rooms (leaveToServer)
	fallStatus                     // the server is known to lack status (statusToServer)
	fallHelp                       // /help's rule: the server has commands
	fallSet                        // /set's rule: all but /set return
)

// falls is the fallback f of each of the commands words.
func falls(f fallback, words ...string) map[string]fallback {
	m := make(map[string]fallback, len(words))
	for _, w := range words {
		m[w] = f
	}
	return m
}

// fallbackOf is what the local command word falls back on; 0 for a word
// with no local row.
func fallbackOf(word string) fallback {
	if r := commandRow(word); r != nil {
		return r.fallback[word]
	}
	return 0
}

// maySend reports a local command whose line localRow may send to the
// server. The `/` popup lists a server's command of such a first word
// (slice M3.1c4, B1).
func maySend(word string) bool {
	f := fallbackOf(word)
	return f != 0 && f != fallNone
}

// commandRow is the row whose run takes a line that starts with word;
// nil for none.
func commandRow(word string) *row {
	for i := range bindings {
		r := &bindings[i]
		if r.run == nil {
			continue
		}
		for _, c := range r.commands {
			if first, _, _ := strings.Cut(c, " "); first == word {
				return r
			}
		}
	}
	return nil
}

func init() {
	for act, run := range map[action]func(*Shell, string, []string) tea.Cmd{
		actSetReturn:     (*Shell).setReturnLine,
		actAddServer:     (*Shell).addServerLine,
		actMarkRead:      (*Shell).markLine,
		actReconnect:     (*Shell).reconnectLine,
		actRefresh:       (*Shell).refreshLine,
		actMouse:         (*Shell).mouseLine,
		actServerPanel:   (*Shell).logCommandLine,
		actHelp:          (*Shell).helpLine,
		actPrefs:         (*Shell).prefsLine,
		actQuit:          (*Shell).quitLine,
		actUpload:        (*Shell).uploadLine,
		actMembers:       (*Shell).membersLine,
		actNick:          (*Shell).nickLine,
		actJoin:          (*Shell).joinLine,
		actCreate:        (*Shell).createLine,
		actCreatePrivate: (*Shell).createPrivateLine,
		actThread:        (*Shell).threadLine,
		actLeave:         (*Shell).leaveLine,
		actRename:        (*Shell).renameLine,
		actTopic:         (*Shell).topicLine,
		actInvite:        (*Shell).inviteLine,
		actRemove:        (*Shell).removeLine,
		actMute:          (*Shell).muteLine,
		actStatus:        (*Shell).statusLine,
		actNotifyTest:    (*Shell).notifyLine,
	} {
		rowOf(act).run = run
	}
}

// rowOf is the table's row of a; nil for none.
func rowOf(a action) *row {
	for i := range bindings {
		if bindings[i].act == a {
			return &bindings[i]
		}
	}
	return nil
}

func always(key string, s scope) binding { return binding{key: key, scope: s} }
func extra(key string, s scope) binding  { return binding{key: key, scope: s, extra: true} }

// digits are the room numbers: 1–9 in selection mode and in the sidebar,
// Alt+1–Alt+9 extra.
func digits() []binding {
	var b []binding
	for d := '1'; d <= '9'; d++ {
		b = append(b, always(string(d), inSelection))
	}
	for d := '1'; d <= '9'; d++ {
		b = append(b, always(string(d), inRooms))
	}
	for d := '1'; d <= '9'; d++ {
		b = append(b, extra("alt+"+string(d), anywhere))
	}
	return b
}

// bindings is the table. The order is the design's.
var bindings = []row{
	// Return and Ctrl+J (slice M2.3a): in a terminal without keyboard
	// enhancements Return arrives as \r ("enter") and Ctrl+J as \n
	// ("ctrl+j"); return_key decides what \n does (input.go).
	{act: actSend, name: "Send", keys: []binding{always("enter", inInput)}, works: true},
	{act: actNewline, name: "Newline", keys: []binding{always("ctrl+j", inInput), extra("alt+enter", inInput), extra("shift+enter", inInput)}, works: true, help: "New line"},
	{act: actSwitcher, name: "Room switcher", keys: []binding{always("ctrl+o", anywhere), always("ctrl+k", anywhere)}, works: true, help: "Go to a room, or read it"},
	// Alt+Down and Alt+Up are the same two (slice M4.1a1, B8).
	{act: actNextRoom, name: "Next room", keys: []binding{always("ctrl+n", anywhere), extra("alt+down", anywhere)}, works: true},
	{act: actPrevRoom, name: "Previous room", keys: []binding{always("ctrl+p", anywhere), extra("alt+up", anywhere)}, works: true},
	// n where a letter is no text, Alt+A anywhere (slice M4.1a1, B4).
	{act: actNextUnread, name: "Next unread room", keys: []binding{always("n", inSelection), always("n", inRooms), extra("alt+a", anywhere)}, works: true},
	{act: actRoomByNumber, name: "Room by number", keys: digits(), works: true},
	// Ctrl+U was its key; it deletes to the start of the line (M4.1d1, B20).
	{act: actSelect, name: "Selection mode", keys: []binding{always("esc", inInput), always("up", emptyInput)}, works: true, help: "To the messages"},
	{act: actBack, name: "Back to the input", keys: []binding{always("esc", inSelection), always("i", inSelection), always("esc", inRooms), always("i", inRooms)}, works: true},
	// The command line, the draft set aside (slice M4.1a2, B1).
	{act: actCommandLine, name: "Commands, keeping your draft", keys: []binding{always("/", inSelection), always("/", inRooms)}, works: true},
	// The pane's keys (slice M2.2d); the wheel comes with the mouse (M2.4).
	{act: actScrollUp, name: "Scroll the pane", keys: []binding{always("k", inSelection), always("up", inSelection), extra("shift+up", anywhere)}, wheel: true, works: true, help: "Older message"},
	{act: actScrollDown, name: "Scroll the pane", keys: []binding{always("j", inSelection), always("down", inSelection), extra("shift+down", anywhere)}, wheel: true, works: true, help: "Newer, then write (↓)"},
	{act: actTop, name: "Scroll the pane", keys: []binding{always("g", inSelection)}, works: true, help: "Oldest message, or load"},
	{act: actBottom, name: "Scroll the pane", keys: []binding{always("G", inSelection)}, works: true, help: "Newest message"},
	{act: actPageDown, name: "Scroll the pane", keys: []binding{always("space", inSelection), extra("pgdown", anywhere)}, works: true, help: "Page down"},
	{act: actPageUp, name: "Scroll the pane", keys: []binding{always("b", inSelection), extra("pgup", anywhere)}, works: true, help: "Page up"},
	// The sidebar cursor (slice M2.2d4, the mockup's agreed options).
	{act: actRooms, name: "Sidebar cursor", keys: []binding{always("left", inSelection), always("h", inSelection)}, works: true, help: "Rooms in the sidebar"},
	{act: actCursorUp, name: "Sidebar cursor", keys: []binding{always("k", inRooms), always("up", inRooms)}, works: true, help: "Row above"},
	{act: actCursorDown, name: "Sidebar cursor", keys: []binding{always("j", inRooms), always("down", inRooms)}, works: true, help: "Row below"},
	{act: actCursorFirst, name: "Sidebar cursor", keys: []binding{always("g", inRooms)}, works: true, help: "First server's heading"},
	{act: actCursorLast, name: "Sidebar cursor", keys: []binding{always("G", inRooms)}, works: true, help: "Last room"},
	{act: actCursorGo, name: "Sidebar cursor", keys: []binding{always("enter", inRooms)}, works: true, help: "Go there, or sign in to it"},
	{act: actCursorBack, name: "Sidebar cursor", keys: []binding{always("right", inRooms), always("l", inRooms)}, works: true, help: "Back to the messages"},
	// Retry has no key (M4.1e3, B8): Enter and the message menu run it, on
	// a row that offers it; in a room open to read it reads the room again
	// (slice M3.10i).
	{act: actRetry, name: "Retry", works: true},
	// d on an unsent message drops it (slice M4.1a1, B11); on your own it
	// asks first, then deletes it (slice M3.5a3, B8), which the help lists
	// only for a server that lists edit.
	{act: actDelete, name: "Delete", keys: []binding{always("d", inSelection)}, works: true, help: "Discard unsent or cancel upload", cap: "edit", capHelp: "Delete your message"},
	// e on an unsent message (slice M2.3b2): elsewhere it does nothing but
	// on your own message, which it edits (slice M3.5a2).
	{act: actEditPost, name: "Edit and resend", keys: []binding{always("e", inSelection)}, works: true, help: "Edit unsent message", cap: "edit", capHelp: "Edit your message"},
	// The menu's `Move to another room` opens the room switcher as a picker
	// for the message's move (slice M3.5a4, B11); no key (M4.1e3, B8).
	{act: actMove, name: "Move", works: true},
	// t starts a thread from the message (slice M3.7a2, B16): listed in the
	// help only for a server that lists rooms.
	{act: actThreadFrom, name: "Thread from a message", keys: []binding{always("t", inSelection)}, works: true, cap: "rooms", capHelp: "Start a thread from the message", capOnly: true},
	// + opens the reaction picker (slice M3.6a2, B2): listed in the help only
	// for a server that lists reactions.
	{act: actReact, name: "React", keys: []binding{always("+", inSelection)}, works: true, cap: "reactions", capHelp: "React to the message", capOnly: true},
	{act: actHelp, name: "Help", keys: []binding{always("?", inSelection), always("?", inRooms), extra("f1", anywhere), extra("ctrl+/", anywhere), extra("ctrl+_", anywhere)}, commands: []string{"/keys", "/help"}, atOnce: []string{"/keys", "/help"}, works: true, help: "This help", commandHelp: map[string]string{"/help": "This help, or server's"}, fallback: map[string]fallback{"/keys": fallNone, "/help": fallHelp}},
	// F2, as htop's setup next to F1's help; , where a comma is not
	// typed, for the phone (the M2.2h1 mockup's decision 1A).
	// /prefs opens them too, never sent (slice M4.1a1, B14).
	{act: actPrefs, name: "Preferences", keys: []binding{always(",", inSelection), always(",", inRooms), extra("f2", anywhere)}, commands: []string{"/prefs"}, atOnce: []string{"/prefs"}, works: true, fallback: falls(fallNone, "/prefs")},
	{act: actPrefsEdit, name: "Edit config.toml", keys: []binding{always("e", inPrefs)}, works: true, help: "Edit config.toml, then apply it"},
	{act: actPrefsReload, name: "Reload config.toml", keys: []binding{always("r", inPrefs)}, works: true, help: "Read config.toml again, apply it"},
	// The server's mutes (§4.5.3; slice M2.2h3, the mockup's decisions 1A
	// and 6A). /mute and /unmute run the same request (slice M3.1b3).
	{act: actPause, name: "Pause notifications", keys: []binding{always("p", inPrefs)}, works: true, help: "Pause notifications, or resume"},
	{act: actMute, name: "Mute a room", keys: []binding{always("m", inRooms)}, commands: []string{"/mute", "/unmute"}, atOnce: []string{"/unmute"}, works: true, help: "Mute or unmute this room", fallback: falls(fallStatus, "/mute", "/unmute")},
	// Your status, on the server's heading (§4.5.1; slice M2.2h5, the
	// mockup's decision 2A). /status runs the same request (slice M3.1b3).
	{act: actStatus, name: "Your status", keys: []binding{always("s", inRooms)}, commands: []string{"/status"}, works: true, help: "Your status, on a server's heading", fallback: falls(fallStatus, "/status")},
	// The test of what notify has turned on (slice M4.5b, B3; DESIGN §8.11);
	// a server's own /notify is not listed or sent (N116).
	{act: actNotifyTest, name: "Test a notification", commands: []string{"/notify test"}, atOnce: []string{"/notify test"}, works: true, help: "Send a test notification after 5 s", fallback: falls(fallNone, "/notify")},
	// The server panel (slice M2.4e1, B1, B2; M4.1e3, B10): F3 anywhere as
	// F2 opens the Preferences; Tab and Shift+Tab in it. /log opens it too,
	// never sent (slice M3.10b, B8, B10); there is no local /server (DESIGN
	// §8.15).
	{act: actServerPanel, name: "Server panel", keys: []binding{extra("f3", anywhere)}, commands: []string{"/log"}, atOnce: []string{"/log"}, works: true, help: "Server panel", fallback: falls(fallNone, "/log")},
	{act: actServerStep, name: "Server panel", keys: []binding{always("tab", inServer), extra("shift+tab", inServer)}, works: true, help: "Next or previous server"},
	// Reply to a message (slice M3.4a1, B2, B15): r on a selected message
	// of the room; Esc in the input drops the reply and keeps the text.
	{act: actReply, name: "Reply", keys: []binding{always("r", inSelection)}, works: true, help: "Reply to the message"},
	{act: actCancelReply, name: "Cancel the reply", keys: []binding{always("esc", inReply)}, works: true, help: "The text stays"},
	// Copy the text of the selected row (slice M3.10a1, B11): y, and c
	// (slice M4.1a1, B10), for every server.
	{act: actCopy, name: "Copy", keys: []binding{always("y", inSelection), always("c", inSelection)}, works: true, help: "Copy the text"},
	// Copy an Apron link (A.4; slice M3.10b, B1, B3): c, to the room or
	// server under the sidebar cursor (slice M4.1e1, B5); a message's is the
	// message menu's row (M4.1e3, B8).
	{act: actCopyLink, name: "Copy a link", keys: []binding{always("c", inRooms)}, works: true},
	// The view overlay (slice M2.4f2, B6, B8): v on a selected message,
	// notice or tombstone; its keys are its own (viewKey).
	{act: actView, name: "View", keys: []binding{always("v", inSelection)}, works: true, help: "View the picture, or the text"},
	// The links view (slice M3.10a2, B15): o on a selected message or
	// notice; its keys are its own (linksKey).
	{act: actLinks, name: "Links", keys: []binding{always("o", inSelection)}, works: true, help: "List the links"},
	// The image previews of the selected message's files (slice M3.12c2,
	// B1).
	{act: actPreview, name: "Image previews", keys: []binding{always("p", inSelection)}, works: true, help: "Show or close image previews"},
	// Your name (slice M3.1b3, B1): the outbox's first write that sets
	// state.
	{act: actNick, name: "Your name", commands: []string{"/nick"}, works: true, help: "Set your name: /nick <name>", fallback: falls(fallNone, "/nick")},
	// Join a room by its name or ID (slice M3.1d3, B1).
	{act: actJoin, name: "Join a room", commands: []string{"/join"}, works: true, help: "Join a room by its name: /join <name>", fallback: falls(fallRooms, "/join")},
	// Make a room (slice M3.2a2, B11): local with rooms, N116.
	{act: actCreate, name: "Make a room", commands: []string{"/create"}, works: true, help: "Make a room: /create <title>", fallback: falls(fallRooms, "/create")},
	{act: actCreatePrivate, name: "Make a private room", commands: []string{"/create-private"}, works: true, help: "Make a private room: /create-private <title>", fallback: falls(fallRooms, "/create-private")},
	// Start a thread of the room in view (slice M3.7a1, B11).
	{act: actThread, name: "Start a thread", commands: []string{"/thread"}, works: true, help: "Start a thread in this room: /thread <title>", fallback: falls(fallRooms, "/thread")},
	// Leave the room in view (slice M3.1d2, B1): a private room asks first.
	{act: actLeave, name: "Leave the room", commands: []string{"/leave"}, works: true, help: "Leave this room or thread: /leave", fallback: falls(fallRooms, "/leave")},
	// Rename the room, set its topic (slice M3.2a3, B14): local with
	// rooms, N116.
	{act: actRename, name: "Rename the room", commands: []string{"/rename"}, works: true, help: "Rename this room or thread: /rename <title>", fallback: falls(fallRooms, "/rename")},
	{act: actTopic, name: "Set the topic", commands: []string{"/topic"}, works: true, help: "Set or clear this room's topic: /topic [text]", fallback: falls(fallRooms, "/topic")},
	// Add or remove someone by user_id (slice M3.2a4, B11): local with
	// rooms, N116.
	{act: actInvite, name: "Add someone", commands: []string{"/invite"}, works: true, help: "Add someone to this room: /invite @user", fallback: falls(fallRooms, "/invite")},
	{act: actRemove, name: "Remove someone", commands: []string{"/remove"}, works: true, help: "Remove someone from this room: /remove @user (a server's own /kick may do the same)", fallback: falls(fallRooms, "/remove")},
	// The people of the room in view (slice M4.4a3, B1): local on every
	// server (N116).
	{act: actMembers, name: "Member list", commands: []string{"/members"}, atOnce: []string{"/members"}, works: true, help: "Who is in this room", fallback: falls(fallNone, "/members")},
	// Send a file (slice M4.2a4, B1): always here, never sent as a command
	// (N116).
	{act: actUpload, name: "Send a file", commands: []string{"/upload"}, works: true, help: "Send a file: /upload <path> [caption]", fallback: falls(fallNone, "/upload")},
	{act: actReconnect, name: "Reconnect now", keys: []binding{always("ctrl+t", anywhere)}, commands: []string{"/reconnect"}, atOnce: []string{"/reconnect"}, works: true, fallback: falls(fallNone, "/reconnect")},
	// Read a room open to read again (slice M4.1e1, B6,
	// B10, B11): local in every room, N116.
	{act: actRefresh, name: "Read again", commands: []string{"/refresh"}, atOnce: []string{"/refresh"}, works: true, help: "Read a room you have not joined again", fallback: falls(fallNone, "/refresh")},
	// Mouse capture (slice M2.4g, B4): /mouse, for the session; Ctrl+Y was
	// its key (M4.1d1, B17).
	{act: actMouse, name: "Mouse capture on/off", commands: []string{"/mouse"}, atOnce: []string{"/mouse"}, works: true, fallback: falls(fallNone, "/mouse")},
	// Enter opens the menu of the selected row (slices M4.1e2 and M4.1e4),
	// whose first row folds or unfolds a message over 30 drawn lines, or
	// loads a gap or older row; on a failed row, or a failure's row or
	// notice, it tries again at once where it can (enterRow).
	{act: actLoad, name: "Load the gap or earlier messages; fold or unfold a long message", keys: []binding{always("enter", inSelection)}, works: true, help: "All you can do with it; retry a failed one", find: "unfold load a gap"},
	// Mark read on a selected gap, older or failure row is the menu's row
	// (M4.1e3, B8), and /read and /read all run locally (slice M2.4b, B4,
	// B7); m in the sidebar cursor mutes.
	{act: actMarkRead, name: "Mark read past unloaded messages", commands: []string{"/read", "/read all"}, atOnce: []string{"/read", "/read all"}, works: true, fallback: falls(fallNone, "/read")},
	// The input history (slice M2.3e): Ctrl+R its popup.
	{act: actHistory, name: "Input history", keys: []binding{always("ctrl+r", inInput)}, works: true},
	// The completion popup (slice M3.1c1, B14): Tab opens it on a word it
	// completes; its own keys are compKey's, before the table.
	{act: actComplete, name: "Complete", keys: []binding{always("tab", inInput)}, works: true, help: "Open the list, on a /, #, @ or : word or a path"},
	{act: actCompleteMove, name: "Complete", keys: []binding{always("up", inComplete), always("down", inComplete), always("ctrl+p", inComplete), always("ctrl+n", inComplete), always("tab", inComplete), extra("shift+tab", inComplete)}, works: true, help: "Move in the list"},
	{act: actCompleteChoose, name: "Complete", keys: []binding{always("enter", inComplete)}, works: true, help: "Choose; most commands without words run"},
	{act: actCompleteClose, name: "Complete", keys: []binding{always("esc", inComplete)}, works: true, help: "Close the list, the text stays"},
	// At the start of the text they take the attached file off (M4.2b1,
	// B13).
	{act: actDeleteBack, name: "Delete backward", wrap: true, keys: []binding{always("backspace", inInput), always("ctrl+h", inInput)}, works: true, help: "Delete, or take file off"},
	// The input's editing keys (slice M2.3a, the mockup's smaller
	// choices). Up in an empty input is selection mode (actSelect, the
	// row before).
	{act: actLeft, name: "Edit the input", keys: []binding{always("left", inInput)}, works: true, help: "Cursor left"},
	{act: actRight, name: "Edit the input", keys: []binding{always("right", inInput)}, works: true, help: "Cursor right"},
	// Further moves and deletions (slice M4.1b, B1–B6, B11). Words and the
	// row on screen have only keys that not every terminal sends (B12).
	{act: actLineStart, name: "Edit the input", keys: []binding{always("ctrl+a", inInput)}, works: true, help: "Start of the line"},
	{act: actLineEnd, name: "Edit the input", keys: []binding{always("ctrl+e", inInput)}, works: true, help: "End of the line"},
	{act: actRowStart, name: "Edit the input", keys: []binding{extra("home", inInput)}, works: true, help: "Start of the row on screen"},
	{act: actRowEnd, name: "Edit the input", keys: []binding{extra("end", inInput)}, works: true, help: "End of the row on screen"},
	{act: actWordLeft, name: "Edit the input", keys: []binding{extra("alt+left", inInput), extra("ctrl+left", inInput), extra("alt+b", inInput)}, works: true, help: "A word left"},
	{act: actWordRight, name: "Edit the input", keys: []binding{extra("alt+right", inInput), extra("ctrl+right", inInput), extra("alt+f", inInput)}, works: true, help: "A word right"},
	// Ctrl+Alt+H is Alt+Backspace where Backspace sends ^H; the help does
	// not name it (shownKeys).
	{act: actDeleteWord, name: "Edit the input", keys: []binding{always("ctrl+w", inInput), extra("alt+backspace", inInput), extra("ctrl+alt+h", inInput)}, works: true, help: "Delete the word before"},
	{act: actDeleteAfter, name: "Edit the input", keys: []binding{always("delete", inInput)}, works: true, help: "Delete the character after"},
	{act: actLineUp, name: "Edit the input", keys: []binding{always("up", inInput)}, works: true, help: "Row above, in a draft"},
	{act: actLineDown, name: "Edit the input", keys: []binding{always("down", inInput)}, works: true, help: "Row below, in a draft"},
	// Slice M4.1d1, B7, B10, B11, B1, B20. Ctrl+K is the switcher's too:
	// in the input this row wins, and opens it where it deletes nothing.
	{act: actDeleteToEnd, name: "Edit the input", wrap: true, keys: []binding{always("ctrl+k", inInput)}, works: true, help: "Delete to the end of the line, if text follows"},
	{act: actDeleteToStart, name: "Edit the input", wrap: true, keys: []binding{always("ctrl+u", inInput)}, works: true, help: "Delete to the start of the line"},
	{act: actPutBack, name: "Edit the input", wrap: true, keys: []binding{always("ctrl+y", inInput)}, works: true, help: "Put back what was deleted"},
	{act: actUndo, name: "Edit the input", wrap: true, keys: []binding{always("ctrl+z", inInput)}, works: true, help: "Undo"},
	// Slice M4.1d2, B1, B15. Ctrl+X is the first of two keys, Ctrl+E the
	// second (editorKey; helpKeyName draws both): the table has no form for
	// that.
	{act: actDraftEditor, name: "Edit the input", wrap: true, keys: []binding{always("ctrl+x", inInput), always("ctrl+g", inInput)}, works: true, help: "Write in your editor"},
	{act: actSetReturn, name: "Return key", commands: []string{"/set return"}, works: true, help: "What Return does: cr, or lf where it sends \\n", fallback: falls(fallSet, "/set")},
	{act: actAddServer, name: "Add a server", commands: []string{"/add-server"}, works: true, help: "Sign in to the server at <address>", fallback: falls(fallNone, "/add-server")},
	{act: actRedraw, name: "Redraw", keys: []binding{always("ctrl+l", anywhere)}, works: true, help: "Redraw the screen"},
	{act: actQuit, name: "Quit", keys: []binding{always("ctrl+c", anywhere)}, commands: []string{"/quit"}, works: true, fallback: falls(fallNone, "/quit")},
}

// lookupAnywhere is the action of key where it works anywhere; 0 for none.
func lookupAnywhere(key string) action {
	for _, r := range bindings {
		for _, b := range r.keys {
			if b.key == key && b.scope == anywhere {
				return r.act
			}
		}
	}
	return 0
}

// lookup returns the action of key in mode md (the input, selection mode,
// or the sidebar cursor), or 0; empty: the input holds no text. A binding
// of a narrower scope wins over one that holds anywhere.
func lookup(key string, md mode, empty bool) action {
	selecting := md == modeSelection
	var found action
	for _, r := range bindings {
		for _, b := range r.keys {
			if b.key != key {
				continue
			}
			switch b.scope {
			case inInput:
				if md != modeInput {
					continue
				}
			case emptyInput:
				if md != modeInput || !empty {
					continue
				}
			case inSelection:
				if !selecting {
					continue
				}
			case inRooms:
				if md != modeRooms {
					continue
				}
			case inPrefs:
				if md != modePrefs {
					continue
				}
			case inServer:
				if md != modeServer {
					continue
				}
			case inComplete, inReply:
				continue // compKey's, while the popup is shown; escape's, with a reply
			case anywhere:
				if found == 0 {
					found = r.act
				}
				continue
			}
			return r.act
		}
	}
	return found
}
