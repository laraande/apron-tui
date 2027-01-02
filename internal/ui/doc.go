// Package ui holds the Bubble Tea models (docs/DESIGN.md §2). Everything it
// draws is sanitize.Safe.
//
// The UI is one model, Shell (shell.go), with one server value for each
// server and a pane (paneData, pane.go) for each room that was in view or has
// something to show; paneOf makes it. RunShell (run.go) runs the shell, and
// each server's client.Session beside it. The shell's state changes in Update,
// on Bubble Tea's goroutine, but for the little that drawing changes ("A
// frame", below); what takes time (a picture, the editor, a reload) runs in a
// tea.Cmd and comes back as a message. The other models here are those of
// `apron-tui keys`, which share helpers such as wrap with the shell, but no
// state.
//
// # An update
//
// (*Shell).Update (shell.go) handles every message in two parts. First
// update, one switch on the message's type: a key goes to key, a tap or the
// wheel to mouse, a paste to paste or to the popup on top, a session's event
// to event, a timer to its own case. Only the messages of the terminal's
// program status (statusAnswerMsg, statusTickMsg, record.go) are taken before
// update. Then come the steps that follow every message, whatever it was: they
// open a room that was waited for, swap the draft when the room in view changed
// (swapDraft), have the session watch that room (watchCurrent), settle the
// pane's scroll and selection (settle), tell the session what is read
// (readCurrent), follow the completion popup's word (compSync), tell the
// session what is typed (reportTyping), and start the timers that are due.
// Their order matters; the comments there say why. A step that must see the
// outcome of any message belongs there, not in each case.
//
// # A key press
//
//  1. (*Shell).key (keymap.go) drops a \n that is the second half of a
//     Return and ends the status bar's notice.
//  2. Whatever is on top takes the key first: a question (confirmKey), the
//     welcome screen (welcomeKey), a menu (menuKey; a message's, msgMenuKey),
//     then the overlay of the mode on top (helpKey, switchKey, historyKey,
//     membersKey, which hands a person's menu its keys,
//     prefsKey, serverKey, viewKey, reactKey), and over the input the
//     completion popup (compKey), which may leave the key to the input.
//  3. Else lookup (bindings.go) finds the key's action in the binding table
//     for the mode on top: WRITE, MESSAGES or ROOMS. In WRITE a key with no
//     action types its text, and Alt with one is Esc and then the key
//     (escThenKey; Alt+D drops no unsent message); in MESSAGES and ROOMS it
//     does nothing. An overlay asks the table itself (lookup,
//     lookupAnywhere) for the keys it shares. Code that must know the
//     switcher's keys asks the table too.
//  4. do (keymap.go) runs the action: one switch, with a case for each row
//     of the table marked works. The help lists the same rows. In a room
//     open to read, peekKey (openread.go) comes first.
//
// Enter in the input goes on to keyEnter and sendDraft (input.go): an edit
// is saved (saveEdit), a thread's title creates it (createFromTitle), a line
// with one / is a command (command), but one that looks like a path stays
// (looksLikePath), and the rest is posted (postDraft). A
// blank draft is not posted; an empty one signs in where the pane says so
// (signInTarget). A command runs here when the table's row has a run and
// localRow does not leave it to the server; any other goes to the server
// (serverCommand). In a room open to
// read, peekCommand (openread.go) comes first: it refuses the commands that
// act on that room, and most that would go to the server.
//
// Before it writes, an action asks gate.go whether the session's state allows
// it. Most writes go into the session's outbox, and come back with the next
// OutboxChanged: posts, edits, deletes, moves, reactions and a room's
// commands as rows of its pane (postsAt, outbox.go), and a new thread once it
// has to wait (noteWaiting, waitrow.go). The others (a new name, a join, an
// invitation, a room's settings, a thread made at once) have no row: they end in a
// notice, or in the room opening. Your status, a mute and a read mark don't
// use the outbox: "Commands from the UI" in the package comment of
// internal/client says how they go.
//
// # An event
//
// RunShell passes a session's events to Bubble Tea, each as a serverMsg,
// through client.Relay, which drops a waiting RoomView or Quotes that a newer
// one replaces. update gives them to (*Shell).event (events.go): one switch
// on the event's type, whose cases run their steps in the fixed order that
// event's comment lists: the server log, the sidebar's rooms, the pane, the
// notices, the state rows, the shell's own fields, a sign-in's follow-up. A
// change of the session (a lost connection, another account) ends what it
// must of the nine waits that sessionwaits.go lists, in one place, endWaits;
// the read of a room open to read ends in openread.go (peekState,
// dropPeekOf). How an event gets this far is in the package comment of
// internal/client; what each one carries is at its type there.
//
// # A frame
//
// View (view.go) draws the state as Update left it. It changes what is kept for
// drawing, and a few things that a key reads: the time of the last Return
// (crlfWindow), the row the switcher drew its mark on, where Enter goes
// (switchDrawn), and a scroll or a selection past the end of its list, which it
// cuts. A row is a line of segs, each a sanitize.Safe text and a style
// (line.go).
//
//  1. lines picks the screen: too small, the welcome screen, or shellLines.
//  2. shellLines puts together the sidebar (sidebar.go) and the pane
//     (paneLines, select.go), or the pane under the room header where the
//     screen is too narrow for a sidebar; then the rule, the bar of a reply,
//     an edit, a title or a room open to read, the input (inputLines,
//     input.go) and the status bar (status, statusbar.go). A very low screen
//     (compact) has no header and no rule.
//  3. The pane's rows come from its layout, which is kept until something in
//     it changes. build (pane.go) makes the items from the RoomView, the
//     notices, the client's own notes, the ends of commands and the outbox
//     rows; itemRows is the one place that makes an item's rows, with
//     internal/render for a message's text, called for the items near the
//     view (layoutStart, layoutAround), and layoutItems puts them together;
//     paneWindow (select.go) says which rows are in view. A tap reads the
//     same window (mouse.go).
//  4. lines draws over that the overlay of the mode on top, or of the one
//     below a question (overlay…), then the completion popup, then a menu.
//  5. View makes the addresses terminal links (linkFrame), places the
//     pictures (images, pictureImages) and styles the lines into one string.
//
// # The stack of modes
//
// Shell.stack is the modes that are open (mode, shell.go), the top one with
// the keys and its badge in the status bar. WRITE is always at the bottom;
// MESSAGES goes over it; the sidebar cursor (ROOMS) and the reaction picker
// (REACT) go over MESSAGES. HELP, SWITCH, HISTORY, PREFS, SERVER, VIEW and
// MEMBERS are overlays over the mode they were opened from, and closing one
// returns to it. VIEW is shared: the links of a message, its text and who
// reacted, and its picture; SWITCH also picks the room a message moves to. A
// question (modeConfirm, opened with ask, paste.go) goes over any of them,
// and shows the badge of the mode below. push and pop change the stack, but
// closeReact (react.go), settleRooms (cursor.go) and closeMembers
// (members.go) take their mode out wherever it stands. escape (keymap.go)
// says what Esc does in WRITE, MESSAGES, ROOMS and HELP; the other modes and
// a menu take it in their own key function (switchKey, viewKey, reactKey,
// confirmKey, menuKey, msgMenuKey, ...), and the welcome screen has no Esc.
//
// A menu (Shell.menu, a message's, Shell.msgMenu, and a person's,
// membersView.menu), the completion popup
// (Shell.comp), an edit, a reply, a thread's title and the command line
// (Shell.slash) are not modes: they are fields of their own, which the steps
// above look at beside the stack.
//
// # Files
//
// The shell:
//
//   - doc.go: this overview.
//   - shell.go: Shell and its fields, the server value, Options, the modes
//     and their stack, Update and update.
//   - run.go: RunShell: the program, the sessions, and the end of both; and
//     whether the locale calls for ASCII glyphs (ASCIILocale).
//   - events.go: event, the switch on a session's events, and the steps
//     that are the shell's own.
//   - state.go: the last run's room, restored and saved; who you are in a
//     room; the read-state log.
//   - sessionwaits.go: the waits that a change of a session ends, as one
//     table.
//   - gate.go: what may start in each state of a session, as one table.
//
// Keys, mouse and the input:
//
//   - bindings.go: the binding table: actions, keys, slash commands, help
//     texts, and lookup.
//   - keymap.go: key, do, escape, and the welcome screen's keys.
//   - mouse.go: taps, the wheel, and mouse capture.
//   - commandline.go: the command line that `/` opens over the draft.
//   - draft.go: the draft's text and cursor as a type of its own, and the
//     edits to them.
//   - editkeys.go: the moves by a word, a line and a row on screen, and the
//     deletions of a word and of the character after the cursor.
//   - undo.go: the steps a text keeps and Ctrl+Z, the deletions to an end of
//     the line, and Ctrl+Y.
//   - drafteditor.go: Ctrl+X Ctrl+E and Ctrl+G: the input's text in the
//     editor, its file, and what comes back.
//   - input.go: Enter (sendDraft, postDraft), running or sending a command,
//     each room's own draft, and drawing the input.
//   - upload.go: /upload: the line, the look at the file, the question, the
//     message with it, and what is said of a write that failed.
//   - uploadrow.go: the row of a file while it is written: what it says,
//     where it stands, how the pane keeps its place as it comes and goes, and
//     cancelling the write from it.
//   - uploadfail.go: the row of an upload that failed: its words, where it is
//     kept, whether it is on screen, and discarding it.
//   - uploadtry.go: `Try again` of a failed upload: the menu row's words,
//     the refusals, the look and what ends it, and what follows the post.
//   - uploadclean.go: asking for the deletion of a message that a write
//     left empty, but for one being edited.
//   - paste.go: a paste into the input, and the questions (confirmState).
//   - heic.go: a HEIC photo's conversion as a stage of the look at it, and
//     what the bar says meanwhile.
//   - attach.go: files attached by dropping or pasting their paths: the
//     looks, their rows above the input, and sending them.
//   - attach_ask.go: the words of the questions about several files.
//   - paste_tap.go, paste_tap_unix.go: finding a paste in a terminal without
//     bracketed paste.
//   - history.go, history_popup.go: the input history, and its popup.
//   - completion.go: the completion popup: its state, keys and drawing, and
//     the `/` and `#` words.
//   - completion_people.go, completion_server.go: its `@` words, and the
//     server's own commands in it.
//   - emoji.go: its `:` words, and the emoji table.
//   - completion_path.go: the path of /upload, listed in it on Tab.
//
// Drawing and moving on the screen:
//
//   - view.go: View, the screen's parts and sizes, a server's name, and the
//     welcome screen.
//   - line.go: a row's segs, styles, and the glyphs with their ASCII forms.
//   - box.go: the frame of a popup or an overlay.
//   - refusal.go: the box of a refusal: its words, keys and drawing.
//   - sidebar.go: the sidebar's rows.
//   - cursor.go: the sidebar cursor (ROOMS).
//   - statusbar.go: the status bar and its key hints.
//   - connstate.go: what the status bar says of the connection.
//   - servertext.go: a server's message cut for one line, and how a wait or
//     a duration is written.
//   - help.go: the help overlay.
//   - switcher.go: the room switcher, with the rooms not joined.
//   - prefs.go, reload.go: the Preferences overlay; editing config.toml and
//     reading it again.
//   - serverpanel.go, serverlog.go: the server panel, and the log it shows.
//   - members.go: the member list that /members opens: its rows, cursor, keys,
//     taps and drawing, and the room named to the session.
//
// The message pane:
//
//   - pane.go: paneData, a room's items, their layout and their rows.
//   - select.go: the scroll, the selection (MESSAGES), and the rows in view.
//   - states.go: the pane's state rows, the client's own notices, and the retry.
//   - paging.go: loading older messages and gaps, asked for or ahead.
//   - fold.go: folding a long message.
//   - outbox.go: the rows of what you sent and is not in the room yet,
//     retry and discard, and the question at quit.
//   - command.go: a server command's end, shown in its room.
//   - viewoverlay.go: the view of one message, and who reacted (VIEW).
//   - embeds.go: a message's embeds as cards and labels.
//   - previews.go: the picture previews under file cards.
//   - autopictures.go: the pictures that download by themselves.
//   - autoshow.go: the ones that open by themselves, and those you closed.
//   - viewpicture.go, picturesize.go: a picture in the view, its sizes and
//     moving in it.
//   - mention.go: the `@` mentions of a text as it is sent.
//   - mentiontext.go: mentions as they are drawn.
//   - copy.go: copying a message, or a link to a room, a message or a
//     server.
//
// Links:
//
//   - links.go: the view of a message's links, and opening one.
//   - browser.go: running $BROWSER.
//   - termlinks.go: addresses on the screen as terminal links.
//   - apronlink.go: Apron links: reading, writing, and following one.
//   - apronlabel.go: the labels drawn in place of Apron links.
//   - apronask.go: Enter on a link to a room not known: asking the server.
//   - linkquote.go: the quote of a message that a message links to.
//
// Acting on a message:
//
//   - offers.go: what the selected row offers, one list for the keys, the
//     message menu and the status bar's selection hints.
//   - membermenu.go: the menu of a person in the member list, and what its
//     rows do.
//   - msgmenu.go: the message menu that Enter opens on a message or notice.
//   - menubox.go: the box of that menu and of a person's in the member list:
//     its place, drawing and cells.
//   - rowmenu.go: Enter on the rows that are no message: the retry it starts
//     and what their menu holds.
//   - waitrow.go: what waits behind another write: its holder, the words
//     that name it, and the row of a new thread that waits.
//   - reply.go: replies, the reply bar and the quote over a reply.
//   - edit.go: editing a message, and the bar of what set the draft aside.
//   - delete.go, move.go, react.go: deleting one, moving one to another
//     room, and reactions with their picker (REACT).
//
// Rooms and people:
//
//   - rooms.go: the sidebar's rooms: names, order, and going to one.
//   - roomtitles.go: room titles drawn in place of a `#room_id`, and the
//     titles learned of rooms not joined.
//   - askrooms.go: asking the session about the `#room_id`s on screen.
//   - openread.go: a room open to read without joining it, and the join
//     that a write there asks for.
//   - join.go, joinfollow.go: /join, and opening the room once it is there.
//   - create.go, thread.go: /create and /create-private; /thread and a new
//     thread's title.
//   - rename.go: /rename and /topic.
//   - invite.go: /invite and /remove.
//   - localcmd.go: /status, /mute, /unmute, /nick and /leave as typed lines.
//
// Reading, notices and your status:
//
//   - unread.go: whether you attend, what is read, the unread divider.
//   - markread.go: marking a room or a server read (the menu, /read).
//   - bell.go: when the bell rings.
//   - banner.go: when a banner of the desktop goes, what it says, and the
//     terminal's name for it.
//   - notifytest.go: /notify test, its countdown and its result.
//   - record.go: the count of what is unread, for the terminal's program
//     status and the window title.
//   - notices.go: the notices of no room, on the status bar.
//   - mute.go: the menus, muting and pausing, and the status bar's notice of
//     what a key did (say, sayErr).
//   - yourstatus.go: your chosen status and its menu.
//   - typing.go, typingsend.go: who types, and telling the server that you
//     do.
//   - signin.go: signing in from inside the UI, and /add-server.
//
// `apron-tui keys`, which tests a terminal's keys (not keymap.go):
//
//   - keys.go: the live view of what each key sends.
//   - keys_tap.go: the raw bytes of a Return, counted before Bubble Tea
//     decodes them.
//   - keys_record.go: the recording script.
//   - terminals.go: a recording: its steps, its file, and what the
//     terminal matrix says of it.
package ui
