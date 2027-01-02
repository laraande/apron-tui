# Using apron-tui

How the chat UI works, in detail. To try it first, start with the
[README](../README.md). In the app, `?` (or `F1`) lists the keys that work
now, and you can filter the list.

The keys on one page, with the reason for each, are in [KEYS.md](KEYS.md).

The other commands (`login`, `tail`, `check`, ...) are in
[COMMANDS.md](COMMANDS.md); `config.toml` and the files on disk are in
[CONFIGURATION.md](CONFIGURATION.md).

- [Connecting](#connecting)
  - [Opening apron-tui](#opening-apron-tui)
  - [Signing in](#signing-in)
  - [Adding a server](#adding-a-server)
  - [Insecure servers](#insecure-servers)
- [The screen](#the-screen)
  - [Layouts by width](#layouts-by-width)
  - [The status bar](#the-status-bar)
  - [Modes](#modes)
  - [Help](#help)
  - [Mouse](#mouse)
  - [Notices without a room](#notices-without-a-room)
  - [Other keys](#other-keys)
- [Rooms](#rooms)
  - [The room list](#the-room-list)
  - [Moving between rooms](#moving-between-rooms)
  - [The sidebar cursor](#the-sidebar-cursor)
  - [Where you were](#where-you-were)
  - [Joining a room: `/join`](#joining-a-room-join)
  - [Making a room: `/create`,
    `/create-private`](#making-a-room-create-create-private)
  - [Starting a thread: `/thread`](#starting-a-thread-thread)
  - [A thread from a message: `t`](#a-thread-from-a-message-t)
  - [Name and topic: `/rename`, `/topic`](#name-and-topic-rename-topic)
  - [People: `/invite`, `/remove`](#people-invite-remove)
  - [Who is in a room: `/members`](#who-is-in-a-room-members)
  - [Leaving a room: `/leave`](#leaving-a-room-leave)
- [Reading](#reading)
  - [Unread messages](#unread-messages)
  - [Away and idle](#away-and-idle)
  - [Earlier messages and gaps](#earlier-messages-and-gaps)
  - [Long messages](#long-messages)
  - [Shared files](#shared-files)
  - [Other cards](#other-cards)
  - [Image previews](#image-previews)
  - [The picture over the whole screen](#the-picture-over-the-whole-screen)
  - [Rooms named in text](#rooms-named-in-text)
  - [Viewing a message as text](#viewing-a-message-as-text)
  - [Copying a message: `y`](#copying-a-message-y)
  - [Terminal links](#terminal-links)
  - [Copying a link](#copying-a-link)
  - [The links of a message: `o`](#the-links-of-a-message-o)
  - [Apron links](#apron-links)
- [Writing](#writing)
  - [Typing and sending](#typing-and-sending)
  - [Deleting and undo](#deleting-and-undo)
  - [Writing in your editor](#writing-in-your-editor)
  - [Unsent messages](#unsent-messages)
  - [Pasting](#pasting)
  - [Replies](#replies)
  - [Editing](#editing)
  - [Deleting](#deleting)
  - [Moving a message](#moving-a-message)
  - [Reactions](#reactions)
- [Commands and completion](#commands-and-completion)
  - [Commands](#commands)
  - [Your name: `/nick`](#your-name-nick)
  - [Completing a command: `/`](#completing-a-command-)
  - [Completing a room: `#`](#completing-a-room-)
  - [Completing a person: `@`](#completing-a-person-)
  - [Completing an emoji: `:`](#completing-an-emoji-)
- [Notifications and status](#notifications-and-status)
  - [Unread in Rex's panels](#unread-in-rexs-panels)
  - [Unread in the window title](#unread-in-the-window-title)
  - [The bell](#the-bell)
  - [Banners](#banners)
  - [Trying it: `/notify test`](#trying-it-notify-test)
  - [Banners in tmux](#banners-in-tmux)
  - [On a phone](#on-a-phone)
  - [Pausing and muting](#pausing-and-muting)
  - [Your status: `/status`](#your-status-status)
- [Panels](#panels)
  - [Preferences: `F2`](#preferences-f2)
  - [Server panel: `F3`](#server-panel-f3)
- [Terminals and multiplexers](#terminals-and-multiplexers)
  - [Color and ASCII](#color-and-ascii)
  - [tmux](#tmux)
  - [zellij](#zellij)

## Connecting

### Opening apron-tui

With no command, apron-tui opens the full-screen UI. It connects to every
server in `servers.toml` that has a stored account (from `login` or `tail
--save`), and lists each server in the sidebar; a server without an account
shows `signed out`. A server it cannot connect shows `not connected`, with why
in the status bar, such as an account file from a newer apron-tui. With no
server at all, it opens a welcome screen that explains addresses.

### Signing in

Type an address on the welcome screen and press `Enter`, or press `Enter` on a
signed-out server: on its name in the sidebar (`←` from the messages, then
`↑`/`↓` to it), or in the empty input when there is no room yet. The UI steps
aside and the sign-in runs on the plain terminal, as [`apron-tui
login`](COMMANDS.md#apron-tui-login) does, under the line `Signing in to
<address> · Ctrl+C cancels`. When it ends, the UI comes back at once: the status
bar says who signed in, and the server connects; or it says why not (on the
welcome screen, under the address, which is kept for you to fix), or `sign-in
cancelled`. `Ctrl+C`, `Ctrl+D` or `Esc` cancel the sign-in only, never the UI.
When the server has just signed you in, such a key may come too late: a line
says that the sign-in is kept, or that a token that is the only way back into
the account is being saved, and the sign-in goes on. After that line, a key
still cancels at the question before replacing another user's account; while the
account waits to be stored, the first such key is dropped and the next one
cancels, unless the token is the only way back. Your drafts and unsent messages
stay as they were, and a failed message of that server stays failed until you
sign in and press `Enter` on it. A notice worth keeping, such as a token that is
the only way back into the account, is also left in the messages. The sign-in
does not use `$APRON_TOKEN`.

### Adding a server

Type `/add-server <address>` in the input and press `Enter`, such as
`/add-server chat.example` (a host name becomes `wss://chat.example/`, as on
the welcome screen). It runs the same sign-in; on success the server goes last
in the sidebar and connects, the view moves to its first room when its room
list arrives (unless you have moved first, typed or sent something in the room
you are in, or that list has no room; with help or another overlay open, once
you close it), and the line leaves the input. A failure, a cancel or a no says
why in the status bar, and the line stays in the input for you to fix. An
address already listed is that server's: a signed-out server, or one shown as
`not connected: <reason>` (such as an account file of a newer version), signs
in again; one you said no to as insecure is asked about again; and any other
says `<server> is already listed` and shows its first room, a titled server
named by its title and host (`Home Lab (home.example) is already listed`).
Where the notice does not fit the status bar, the title is cut to keep the
host, or left out, as is the path of a server without a title, so that the
notice shows the host alone (`home.example is already listed`); a host too
long by itself keeps its end (`…attacker.net is already listed`). On a very
narrow terminal the end of the words is cut too, and while a question is open
the notice shows only if it fits whole. The line is never sent to a server,
also once commands come.

### Insecure servers

Before it signs in to, or connects, a `ws://` address of another machine, the
UI asks in the status bar: `insecure connection to ws://192.168.1.10:8080/:
connect? y/N`. It asks about each such server at the start, one at a time,
every run; a no leaves the server `not connected` until the next run, or until
you ask again with `/add-server` and its address.

## The screen

### Layouts by width

From 90 columns a sidebar of 24 columns; from 60 a narrow one of 14; below 60
no sidebar and a one-line header instead; from 8 rows the room header and a
rule above the input; at 4 to 7 rows (a phone in landscape with the keyboard
up) a compact layout of the pane, a one-line input and the status bar, with
the count of a long draft's rows out of view (`↑ 2 more`) at the status bar's
right, where the key hint goes (a question, a notice, the away hint, a
warning, a menu, the completion list of `/`, `#`, `@` and `:` and of an
`/upload` path, and the overlays keep their own keys there). Where the count
and the server's name do not both fit, the count takes the name's place, never
the place of the reason or `Ctrl+T now` shown while the server is not
connected: the count shows beside those when it fits and gives way to them when
it does not.

In a short terminal the menus and the completion list are smaller. [A message's
menu](#the-message-menu) covers the header and the input where it needs their
rows; where the rows above the status bar can't hold it all, it shows as many of
its rows as fit, keeps the chosen one in view, and says which show in its top
border (`1–9 of 13`). Where the box of a mute, status or pause menu would cut
off a choice, the menu puts its title in the top border and lists the choices
under it, with no blank rows and no line of keys; the line under the title and
the bottom border stay where there are rows left. When not all choices fit (a
4-row screen shows two), the list follows the cursor and the top border says
which show (`1–2 of 4`). The box widens for a long title, which is cut only
where the menu can be no wider. `1`–`9`, `j`/`k`, `Enter` and `Esc` work as
ever, also for a choice out of view. At 4 rows (5 with the reply bar, another
bar in its place, or the row of [attached
files](#attaching-a-file-drop-or-paste); 6 with a bar and that row) the
completion list is its top border and one row, and the border says which row
and how to close it (`1 of 23 · Esc close`; where both do not fit, the position
alone; with one match, only `Esc close`, but `1 of 1+` too in a folder with
names left unread). One row shorter than that it does not open, and `Enter`
does what the bar or the file is for with the text as typed: it sends the reply
or the file (a `/` line still runs as a command), saves the edit or creates the
thread (for these two a `/` line is text), or in the [line for one
command](#a-command-with-a-draft-in-the-input) runs the command typed in full.

In that compact layout under 60 columns nothing names the room: the switcher
(`←`) does. Below 30 columns or 4 rows, only `apron-tui: terminal too small`.

### The status bar

The last row has the mode badge, the connection state of the server (`live`,
`reconnecting`, `signed out`, ...), its name, and a key hint. What does not
fit on a narrow screen is dropped from the right.

While the connection is down it says when the next try is and why,
`reconnecting in 12s · Example Chat · connection refused · Ctrl+T now`; once
the wait is over (at once for a planned restart) it reads `connecting` while
it tries again. A signed out or disconnected server says why too, except one
you have no account for yet. For a minute after a connection that was live
comes back, it says `reconnected 14:02 (1012 service restart)`, with why it
dropped. An error the server sends that answers nothing you asked is its
reason, `server error: <message>`, until the next connection starts.

Other words can take the place of the state and the name: what came of
something you did, for 10 seconds or until the next key, a question until you
answer it, `asking about #ops…` until that ask ends, and the countdown, then
the result, of [`/notify test`](#trying-it-notify-test). While the server is
live, so can the hint that unread messages above are not loaded, and
`converting IMG_1.HEIC…` for as long as a [HEIC photo](#heic-photos) is being
converted. If the connection is lost meanwhile, its state shows again, at most
10 seconds after the conversion began or you pressed `Enter`. The countdown
and the result of `/notify test` go before `asking about…`, the hint and the
state, and before `converting…` once its first words, which are a notice, are
gone.

While others type in the room or thread you have open, the last part of the
left side says who: `Ada is typing…`, `Ada and Bob are typing…`, or `4 people
are typing…`. A server whose server frame lists no `activity` shows none. It
goes when they stop, when their message arrives, when the time their client
gave runs out (at most 30 seconds), or when the connection drops; also when
their account is removed, when you leave the room or change account, or when
the server stops listing `activity`. It shows only the room or thread in view
(not the room's while you are in a thread, or a thread's while you are in the
room), and never your own, from any of your devices.

A name is cut short. The `@user_id` stands in for a name that shows nothing,
that starts with `~`, `@` or `#`, or that someone else has too: as the name or
the ID of another member, of another who is typing, of someone who wrote in
the room, or of someone who wrote in another room whose member list the server
did not send. If the server told apron-tui nothing else about the name of that
last one, the name in their newest message counts. Someone who changed their ID
(a guest who registered) counts as two people while apron-tui holds old
messages of theirs, in the room in view or in any room whose member list the
server did not send, unless it has seen the change since it was started. The ID
is marked `[≈]` (`[~=]` with `--ascii`) where it could pass for another one.

The line takes only the room the rest leaves, in shorter words where it must
(`Ada typing…`, `2 typing…`, `typing…`), then goes. On a narrow screen the key
hint may be gone already, or be in its short form, while it shows; it is not
shown where any other part had to be shortened, cut or dropped. It is hidden
under the help, the Preferences, the server panel, the member list, a message
shown as text, the room switcher, the move picker, the input history and a
question; menus, the completion list and the reaction picker keep it.

While you write a message or a reply, apron-tui tells the server, where it
takes this, so others in the room may see that you are typing. It stops when
you send, clear the draft or change rooms, and by itself within 15 seconds
after you pause. apron-tui sends a server at most 8 of these updates a
minute, so after several short messages in a row others may not see you
typing for a while. Commands, edits, thread titles and searches are not
reported, and nothing is while your status is invisible. There is no setting
to turn it off.

### Modes

`WRITE` (typing in the input), `MESSAGES` (selection mode, for moving through
messages once they are there), `MENU` ([a message's
menu](#the-message-menu), or [a person's](#a-persons-menu)),
`ROOMS` (the sidebar cursor), `COMMANDS` (the line for one command: see [A
command with a draft in the input](#a-command-with-a-draft-in-the-input)),
`SWITCH` (the room switcher), and the overlays `HELP`, `PREFS`, `SERVER` (the
server panel), `VIEW` (a message as text, or its links) and `MEMBERS` ([who
is in a room](#who-is-in-a-room-members)). `EDIT` (editing your
message: see [Editing](#editing)), `REACT` (the reaction picker: see
[Reactions](#reactions)) and `THREAD` (typing a new thread's title: see [A
thread from a message](#a-thread-from-a-message-t)). `Esc` switches between them
(while you reply, the first `Esc` cancels the reply: see [Replies](#replies);
while you edit, it cancels the edit: see [Editing](#editing); while you type a
thread's title, it cancels the title; in the line for one command, it ends the
line), and so does `Up` in an empty input (unless `up_edits_last` in
[Settings](CONFIGURATION.md#settings) makes it edit your newest message); `i`
returns to the input, and so does `Down` on the newest message, or in a room
with no messages (`j` stays there). `Esc` never deletes what you typed, except
the edit or the thread's title it cancels, or the line for one command it ends.

### Help

`?` in selection mode (or `Ctrl+/` or `F1` anywhere, where the terminal sends
them; macOS's Terminal.app sends only `F1`) lists the keys that work now,
grouped by where they work. `/` and a word filters the list; `Esc` clears the
filter, and `Esc`, `q`, `?` or `Ctrl+/` closes the help. While you type a
filter, `q` and `?` are typed into it, and `Ctrl+/` still closes the help. Keys
that some terminals do not send are dimmed. A note under "Anywhere" names keys
there that need `Esc` first when a menu, the switcher, the input history or
another overlay is open. The list grows as apron-tui does: a key shows in it
once it works. In selection mode the status bar says `? help`.

The list ends with the version you are running (`/` and `version` finds it), as
`apron-tui --version` prints it: the version the build was given (a release's
number), the one `go install` downloaded, or `dev` for any other build from
source. Built with `go build` in a git checkout, `dev` is followed by the commit
and its day, as in `dev (c77494fdc4be, 2026-12-28)`, and by `modified` when the
checkout had uncommitted changes or untracked files. The welcome screen has no
help: use `--version`.

### Mouse

The wheel, or a swipe on the phone, scrolls the messages: each step up or down
is `k` or `j` in selection mode, wherever the pointer is on the main screen
(with [a message's menu](#the-message-menu) open, it moves the choice there;
in [the member list](#who-is-in-a-room-members) it scrolls the list, or, with
[a person's menu](#a-persons-menu) open, moves the choice there); from the
input the first step selects the newest message, as `Shift+Up` does. Just
after the member list closes, or you close the view from a picture that moves,
the steps left of a swipe are dropped ([The picture over the whole
screen](#the-picture-over-the-whole-screen)).

A tap on a room in the sidebar switches to it; a tap on a server's name puts
the sidebar cursor there, and a second tap signs in to a signed-out server
(with no room listed on any server, a tap on its name does nothing: `Enter` in
the empty input signs in to the first signed-out server).

A tap on a message or an unsent message selects it, and a second tap acts as
`Enter`: it opens [the row's menu](#the-message-menu), or on a failed row
[tries again](#enter-on-a-failed-row). A tap on a gap row or the
earlier-messages row selects it and asks for its messages (not the
earlier-messages row at the memory limit, nor once a row says `not available`),
and a second tap opens its menu. A tap on a failure row (`history
unavailable`) selects it, and a second tap tries again, or opens its menu while
it is being tried again or once the server keeps no history. A tap on a
message's reactions shows who reacted (the `v` view), and a tap on `↓ N newer
messages` goes to the newest.

A tap on the input goes back to it, and a tap on the draft's text also puts the
cursor before the character you tapped (on either half of a wide one): one tap,
from the messages or the room list too. A tap on the prompt, or left of a row's
text, goes to the row's start, and one past the end of a row goes where `End`
would. If the draft, the room or the rows shown changed while your finger was
down, or a message's menu or the question of [`Try again`](#trying-again) had
just closed by itself, the tap only goes back to the input. If a list, a
question or an overlay was open when you pressed or when you let go, the tap
does nothing. There is no double tap or drag to select.

A tap on a file card's `p: preview`, `p: close` or `p: try again` does what
[`p`](#image-previews) does on that card's message, at the first tap, also
when the message was not selected, and a draft stays in the input. Only those
words count; a tap elsewhere on the card selects, and a second acts as
`Enter`.

A tap on a reply's `↪` quote goes to the quoted message. One in another room you
have joined is not opened: the bar says `quoted message is in <room>`. It says
`quoted message not loaded` for one not loaded, one deleted in another room, and
one in a room you have not joined. A tap on the quote of your own unsent message
is a tap on that message.

A click or a tap that reaches apron-tui never opens a link: on an address it
selects the message, like anywhere else in it. Most web addresses are also
[terminal links](#terminal-links), which your terminal opens itself; that
section says which are not. In rex on the Mac, a plain click on a terminal link
selects the message and a `⌘`-click opens the address. In rex on iOS, a tap on
one opens it and no longer selects the message; a tap beside it, or on an
address that is no terminal link, still does. While
[`terminal_links`](#terminal-links) is on, the help says so:
`Cmd-click or tap a web address to open it`.

apron-tui takes the mouse, so the terminal's own text selection does not work
while it does. `/mouse` gives the mouse back to the terminal, to select and
copy text, until you run it again or quit (to copy one message, `y` is usually
enough: see [Copying a message](#copying-a-message-y)); the status bar says
`mouse off · /mouse turns it back on`, then `mouse on`. Its hint ends with
`/mouse select text`, or `mouse off · /mouse` while it is off (where the bar
is wide enough). Where `/` opens no [command
line](#a-command-with-a-draft-in-the-input) (in `WRITE` with text in the
draft, and in `MESSAGES` or `ROOMS` while an edit, a title or the command
line is open) the hint says nothing about the mouse while it is on, and
`mouse off` while it is off. The welcome screen, which has no commands,
leaves the mouse to the terminal, whatever `mouse` says. The views (`v`, `o`)
and the server panel give the mouse to the terminal while they are open (but
while there is a [picture to move over](#the-picture-over-the-whole-screen)).
The [member list](#who-is-in-a-room-members) keeps it, and takes taps and the
wheel of its own.

With the mouse off, some terminals send the wheel as arrow keys. Those act as
`Up` and `Down`, so scrolling on past the newest message goes back to the
input.

Taps and the wheel do nothing on the welcome screen, on a terminal too small,
under a yes/no question, the help, Preferences, the room switcher, the history
list or the mute, pause or status menu ([a message's menu](#the-message-menu)
takes them); on a room still loading, or with no room, taps on the messages
and the wheel do nothing, while taps on the sidebar and the input work. `mouse
= false` in [Settings](CONFIGURATION.md#settings) starts with it off.

### Notices without a room

Notices without a room (such as a server's welcome or announcement) go to the
server log, never into a room (one that answers a command goes under that
command's line). The current server's latest one shows in the status bar for a
minute, `~server: <text>`, with `F3 log` as the hint; opening
that server's panel clears it, and one that comes while that panel is open
stays out of the status bar. A welcome shows there only on the first
connection in a run that the server answers; later ones replace it in the log.

### Other keys

`Ctrl+C` quits (except while your editor runs, from the Preferences or [from
the input](#writing-in-your-editor): there it goes to the editor; and at a
yes/no question that any key but `y` answers no, which are those of `y`, `d`,
`/invite`, `/remove`, `/leave`, `/upload`, a failed upload's [`Try
again`](#trying-again) and an [attached file](#attaching-a-file-drop-or-paste),
the one before several attached files are sent, and the one before a message, a
reaction, an edit, a deletion or a new thread joins a room: there it answers
no; and for half a second after the question of `Try again` or of an attached
file closed by itself, when it does nothing), `Ctrl+T` reconnects at once
instead of waiting, `Ctrl+L` redraws.

`/reconnect` in the input does what `Ctrl+T` does; when no server is waiting
to reconnect it says so and keeps the line.

## Rooms

### The room list

The sidebar lists each server's joined rooms, alphabetically, with threads
indented under their room (`↳`) and `🔒` on private rooms. The first nine rows
are numbered. A room shows `…` until apron-tui has caught it up. The current
room is highlighted; under 60 columns the header names it. On a server without
room listings, rooms appear as their messages arrive, named by their id.

### Moving between rooms

`Ctrl+N` and `Ctrl+P` (or `Alt+↓` and `Alt+↑`) go to the next and previous
room. `n` on a message or in the sidebar cursor, or `Alt+A` anywhere, goes to
the next unread room (a muted one only when it holds a mention of you);
`1`–`9` in selection mode (or `Alt+1`–`Alt+9`, where the terminal sends it) go
to that row. `Ctrl+O` or `Ctrl+K` (with no text after the cursor) opens the
switcher: type part of a room's
name, move with `↑`/`↓` (or `Ctrl+P`/`Ctrl+N`), and `Enter` goes there. With
nothing typed it starts on the room you were in before, so `Ctrl+O` `Enter`
flips between two rooms. A room you read without joining is not one of them:
from it, `Ctrl+O` `Enter` goes back to the room you were in before you opened
it, and not to it again.

On each connected server with rooms, the rooms you have not joined are listed
under the joined ones after a dim `not joined` heading, with their member
count when the server lists a room's members: `Enter` on one opens it to read,
and joins nothing ([Reading without joining](#reading-without-joining)). `Esc`
or `Ctrl+O` closes it.

The threads you have not joined of the room you are in (from a thread, of
its room) are listed first under `not joined`, as `#General › Deploy`, or as
`#Deploy` when you are not in the room; `Enter` opens one to read in the same
way. Until the server answers, the list says `asking for threads…`, or
shows the last answer for that room if apron-tui still has it. When the server
gives no list, it says `threads not available: <why>`. Past 500, `and N more
threads` shows while nothing is typed. The list may leave threads out: a
server may name only the most recently active ones, and private threads are
listed only if the server shows them to you. Threads of other rooms are not
listed.

### Reading without joining

`Enter` in the switcher on a room or thread you have not joined shows it
without joining it: you appear in no member list, and nothing else changes for
anyone. It opens at its newest message, in the mode you were in, and the draft
of the room you left stays there. Earlier messages load as in any room.

`Enter` in the `o` view on an [Apron link](#apron-links) or a `#room_id` to a
room or thread you have not joined opens it the same way, in selection mode,
on a server that is connected and has rooms. For one that is not yet
[known](#rooms-named-in-text), apron-tui first asks the server about it.

While it is open:

- The line `not joined: new messages don't show · /join` is above the input
  (`not joined · /join` in a narrow window; none under 8 rows). New messages
  don't arrive by themselves: `/refresh` reads the room again, and says `nothing
  new` when no newer message came (an older one may have changed), unless a link
  to one of its messages was followed during that read or its message is still
  looked for.
- The sidebar has a dim, italic row for it, without a number: under its room
  for a thread of a room you are in, else after the server's rooms.
  `Ctrl+N`/`Ctrl+P` and the sidebar cursor reach it; the number keys skip it.
- **Posting joins.** A message (a `//` line too), a reply and a reaction join
  the room first and then go, after a `y/N` question in the status bar; the
  empty input says `posting joins`. `r` and `+` work as usual and join
  nothing: the question comes at your `Enter`, or at the pick, also for taking
  a reaction back. So do [editing](#editing) a message of yours (`e`),
  [deleting](#deleting) one (`d`) and [starting a
  thread](#a-thread-from-a-message-t) (`t`). See [Posting in a room you have
  not joined](#posting-in-a-room-you-have-not-joined).
- `/join` joins it without posting. Commands that would change the room or its
  messages are refused with `! not joined, nothing sent · /join first`, and
  what you typed stays in the input: `/thread`, `/rename`, `/topic`,
  `/invite`, `/remove`, `/leave`, `/mute`, `/unmute`, `/read` and a server's
  command. Two cases say something else:
  when the server confirmed your join but has not listed the room yet,
  `! #ops is not listed yet, nothing sent`; when you are signed out or the
  session has ended, that you are not signed in or not connected.
- `/upload` works there too: its question asks to join the room and send the
  file, or, while a join is already on its way, only to send it ([Sending a
  file](#sending-a-file-upload)).
  So does `Enter` with an [attached file](#attaching-a-file-drop-or-paste).
- Reading, copying (`y`, `c`, `Copy link to message`), the `v` and `o` views,
  [image previews](#image-previews) (`p`), `/join <name>`, `/create`,
  `/create-private`, `/nick`, `/status`, `/read all`, `/help` and apron-tui's
  own commands (`/set return`, `/mouse`) work as usual.
- Nothing is marked read, no typing is sent, and nothing is counted or rings.
- A post, a reaction, an edit, a deletion or a command of yours still unsent
  for the room shows there. On a selected one the status bar names `Enter`,
  `d`, and `e` on a post or an edit; a retry joins first. A move or a command
  left from when you were in the room has no retry, and neither has a row
  waiting behind it. `/refresh` reads the room again on any row, and on none.

It goes away when you open another room; open it again and what was loaded is
there, with what is newer read. It stays through a reconnect, is not the room
apron-tui starts in next time, and closes when you sign out or sign in as
another account. When it can't be read, the status bar says
`can't read #ops: <why> · /refresh tries again` (or that the server asks to
wait, or that the server can't show rooms you haven't joined), and what was
loaded stays. It leaves out `/refresh tries again` while an edit or a thread's
title is open: typed there, `/refresh` would become the message's new text or
the title, so finish that or press `Esc` first. With other text in the input,
`/refresh` would be added to it: press `Esc` until the badge says `MESSAGES`
(a reply is cancelled on the way), then type `/refresh` there, and the text
stays, except what you typed in the line for one command (badge `COMMANDS`).

#### Posting in a room you have not joined

The members see you join, so apron-tui asks first, such as `posting joins
#ops, and its members see it: join and send? y/N` (`join #ops and send? y/N`
in a narrow window; `reacting` or `removing it` for a reaction). `y` joins and
sends. Any other key, `Enter`, `Esc` and `Ctrl+C` too, sends nothing: the bar
says `nothing sent` (`not deleted` for a deletion) and your draft stays. Keys
in the first half second do nothing, `Ctrl+C` aside, and a paste is left out.

Editing, deleting and starting a thread ask the same way, at these places:

- `e` opens the edit, and `Enter` on a changed text asks `saving joins #ops,
  and its members see it: join and save? y/N` (`join #ops and save? y/N`).
  After a no you are still editing.
- `d` asks one question in place of `Delete this message?`: `deleting joins
  #ops, and its members see it: join and delete? y/N` (`join #ops and delete?
  y/N`).
- `t` opens the thread title, and `Enter` asks `creating it joins #ops, and
  its members see it: join and create? y/N` (`join #ops and create? y/N`).
  From a thread you have not joined, the new thread goes under its room with
  no join where you are in that room; where you are not, `t` says `can't start
  a thread here: you have not joined its room`.

While you edit or type the title, its bar takes the place of the line `not
joined: …`. The edit or title stays with the room when you switch away.

An edit or a deletion goes once the room has its newest messages, as a reaction
does (below). A join that fails leaves an edit as a failed row, `could not join
#ops: <why>`, with `Enter retry · d discard · e edit again`; one left from when
you were in the room offers it too, which joins without a question. A deletion
is dropped, and a [box](#when-the-server-refuses) says `not deleted`. With
another room in view the bar says `not saved: could not join #ops: <why>` for
the edit. A thread whose join fails is not made: a box says `not created: #ops
› Plan`, with `could not join #ops: <why>`.

`y` sends nothing and says why when, meanwhile, you lost the connection,
signed out or became another user, the room is no longer open, or the message
you react to was deleted. For an edit of a message deleted meanwhile it says
`can't edit a deleted message`, and for a deletion `already deleted`; a new
thread is still made, without the link to the message. A lost connection alone
does not stop it once you are connected again, or when you are in the room by
then.

There is no question while something you already agreed to waits
to go, or a `/join` of the room waits, nor once the server has confirmed your
join. `d` then asks only `Delete this message? y/N`; if the join was refused
before your `y`, the question that joins follows. After a refused join the
next one asks again, and so does each one after it while the failed message
stays there. `/join` and a retry never ask.

While the join runs, your message's row says `joining #ops…`, and `d` drops
the message (the join that was sent stands). Once you are in, the line above
the input goes; in another room by then, the status bar says `joined #ops`.

A reaction sends all your reactions to the message, so it first waits for the
room's newest messages, which bring what you changed in another client. A
server that confirms the join but never lists the room holds it up for at
most 30 seconds. What you send in the room after it waits behind it.

- If the server refuses the join, or has no rooms by then, nothing is sent. The
  message stays as a failed row, `could not join #ops: <why>`, with `Enter
  retry` (which joins again), `d discard` and `e edit`. Messages you sent after
  it wait behind it. A reaction or a deletion goes, and a
  [box](#when-the-server-refuses) says so; one that may have been done already
  keeps its failed row instead. With another room in view, the status bar says
  `not sent: could not join #ops: <why>` for the message, and its row is there
  when you open the room again.
- A join waits out a server's `retry_after` as a post does (`rate limited —
  sending again in 12s`) and fails at the third, or after 30 seconds with no
  answer (`no reply in 30 s`).
- While you are not connected, a message, a reply, a reaction and `d` are
  refused with `! not connected, nothing sent`, as is `Enter` on an edit or a
  thread's title, and what you typed stays. (A title typed in a thread whose
  room you are in joins nothing, so that thread is made once you are connected
  again.) Two cases say something else: once the session has ended, `! Example
  Chat is not signed in: nothing sent`; on a server that has no rooms, `Example
  Chat has no rooms`. A message sent before the connection dropped joins after
  the reconnect. If you sign in as another account, it fails as any unsent post
  does, and joins nothing until you choose `Send as @you` in its
  [menu](#the-message-menu).

The people such a message can mention, and that its `@` list shows, are those
apron-tui knows to be there: who wrote a loaded message, who joined in what is
loaded, and, in a public thread, the people of its room when apron-tui knows
which room that is.

### The sidebar cursor

In selection mode, `←` (or `h`) puts a `▶` in the sidebar, on the current
room. `↑`/`↓` (or `k`/`j`) move it without switching, so the rooms you pass
are not opened or marked read; `g`/`G` go to the first and last room. `Enter`
(or a number) opens that room in selection mode, on the first message you have
not read (with nothing unread, on the bottom row, which can be a post of yours
not sent yet), so `j`/`k` go on moving through messages; `→` (or `l`) goes
back to the messages without switching; `Esc` (or `i`) goes back to typing.
`Shift+↑`/`Shift+↓` and `PgUp`/`PgDn` scroll the messages as in selection
mode, the `▶` staying on its room. `/` opens the line for one command
([A command with a draft in the
input](#a-command-with-a-draft-in-the-input)). `c` copies a link to
the room under the `▶`, or to the server on its heading
([Copying a link](#copying-a-link)).

When rooms are cut off, the sidebar says how many: `↑ 3 more`, `↓ 5 more`.
Under 60 columns, with no sidebar, `←` opens the switcher, and its `Enter`
also opens the room in selection mode.

### Where you were

Apron-tui starts in the room you were in when it last quit, and loads that
room first. If that was a room you were
[reading without joining](#reading-without-joining), it starts in the joined
room you were in before it. If you have left the room, it starts in the first
room of the sidebar. A second apron-tui on the same server works, but saves
neither the room nor what you have read, and says so.

### Joining a room: `/join`

`/join ops` (or `/join #ops`, or a room's ID) joins a room of the current
server by its name, case ignored. `/join` with no name joins the room you are
[reading without joining](#reading-without-joining); in a room you are in it
says `already in #ops`, and with no room in view `/join takes a room name`.

It looks among the rooms you are in first: for one of them it moves the view
there and says `already in #ops` (when the room came only after `looking for`,
below, and you typed or moved since, the view stays). Then it takes the ID of a
[known room or thread](#rooms-named-in-text) you are not in, also when another
room has that ID as its title. Then it looks in the last list of rooms you have
not joined, by ID and then by title; when none of these has the name, it asks
the server for that list once, with `looking for #ops…` in the status bar while
it waits (the line stays in the input).

Once the connection is up but not yet live (connected and waiting for the
server, signing in or syncing), only a room you are in, or the one you are
reading without joining, is taken at once. Any other name, also one of a known
room or in the last list, waits with `looking for #ops…` and is looked up once
it is live, as above; `Enter` again waits the same way until you are in such a
room. If the connection drops before that, the name is looked up in the same
order in what was kept, and only one none of these has ends as a wait for the
list does (below). A sign-in as another account ends it as it ends that wait, a
sign-out or a closed session says `<server> is not signed in: nothing sent`,
and a server that drops rooms meanwhile says `<server> has no rooms` and sends
nothing. While the connection is still dialing or waiting to reconnect, the
list can't be asked for: a name none of these has is joined as a room ID, as
typed, if it has no spaces, and otherwise says `could not look up #my room on
<server>: not connected`.

Two rooms of one name say `#general matches 2 rooms: use the room_id` and send
nothing. A found room waits in the outbox as a `/leave` does: the bar says
`joining #ops…` and counts it in `1 unsent`. The room appears in the sidebar
when the server says so, and opens, with no text; under an overlay (help, the
switcher, the sidebar cursor, Preferences, …), a menu or a question it opens
once that closes. So does the move of a line that waited with `looking for` and
found you in the room: the bar says `already in #ops` at once, and the view
moves once nothing is open over it. A long paste that asks is kept, and any
answer puts it in the input, which counts as typing: the view then stays.

If you type or move to another room before it opens, it doesn't: if you did so
before the server answered, the bar says `joined #ops` for 10 seconds or until
the next key; after that, it says nothing, as when the connection ends after
the server answered, unless the room was in the sidebar at that moment and is
still there after the reconnect: then it opens. Scrolling, selection mode,
help, and the switcher or sidebar cursor closed without moving to another room
don't count as moving.

An error always shows, in a [box](#when-the-server-refuses) titled `not
joined: #ops`; when the outbox gives the join up for a reason of its own, the
status bar says `/join #ops failed: <why>; it is in the input history`. A name
with no spaces that no room has is joined as a room ID, as typed, and the
server says whether it has one (a box titled `not joined: #opps`); the list of
rooms you have not joined may be cut short without saying so, so a room it
lacks, a thread you have not joined among them, is joined by its ID. `/join`
does not look for a thread by its title: open one from the switcher (`Ctrl+K`,
in its room) and `/join` there, or use its ID.

If you signed in as another account while it waited for the list, nothing is
queued, a valid ID included, and the bar says `could not look up #ops on
<server>: you are signed in as another account now`. A name with spaces that
no room has says `no room #no such on <server>; Ctrl+O lists the others`;
when the list could not be had, `could not look up #no such on <server>:
<why>`, with no hint. A server
whose session ended before any sign-in says `<server> is not signed in:
nothing sent`.

On a server without rooms the whole line goes to the server as a command, or,
if the server takes no commands either, the bar says `<server> has no rooms`;
a server that drops rooms while the list is asked for says `<server> has no
rooms` too, and sends nothing. `//join` sends a message.

### Making a room: `/create`, `/create-private`

`/create vault` (or `/create #vault`) makes a room titled `vault` on the
current server, and `/create-private vault` a private one; both make a
top-level room, also when a thread is in view. The title is the rest of the
line; a leading `#` is dropped. A title with nothing in it says `/create
<title>` (`/create-private <title>` for that one), and nothing is sent.

It waits in the outbox as a `/join` does: the bar says `creating #vault…` and
counts it in `1 unsent`. The new room opens when the server says it exists and
it is in the sidebar, with no text, under the same rules as `/join` (typing or
moving to another room first stops it; the bar then says `created #vault`).

An error shows in a [box](#when-the-server-refuses) titled `not created:
#vault`; for a server that cannot make rooms it says `<server> cannot create
rooms: nothing created`, for one that has no private rooms `<server> has no
private rooms: nothing created`. If the server
makes a `/create-private` room public, the room is not opened, and the bar
warns `#vault was created public on <server>; not opened: open it and /leave`
(`/leave` leaves the room in view). On a server without rooms the line goes to
the server as a command, or the bar says `<server> has no rooms`. `//create`
sends a message.

### Starting a thread: `/thread`

`/thread Deploy` makes a thread titled `Deploy` under the room in view and
opens it, nested under its room in the sidebar. From a thread, the new thread
goes under that thread's room, beside it; if you have not joined that room,
the new thread is listed as a room of its own, and the bar shows the room's ID
for its name. A leading `#` stays (`/thread #412 fails`).

A thread is private when the room or thread in view is, or any room above it
that you have joined. With no title, or one that shows nothing in a thread's
name (only `🔒` or `🔕`, or only invisible characters), it says `/thread
<title>`, with no room in view `no room to start a thread in`, and nothing is
sent.

It waits in the outbox behind the room's unsent messages, and the bar says
`creating #general › Deploy…`, counted in `1 unsent`. While it waits for
another write, a rate limit or a lost connection, it has a row, `↳ new thread:
Deploy`, with what it waits for, at the bottom of the room it is made under. If
that room is neither joined nor [open to read](#reading-without-joining), the
row is in the thread you typed it in, or once you have left that one too, in
the first of the server's rooms you have joined. A thread that joins a room
open to read first has its row in that room alone, and while the room is closed
and not joined only the count shows it. Only the count shows it too when you
started it in a thread open to read that is closed now and you have left the
room it is made under. `d` on the row discards the thread, and the bar says
`discarded`, with `; it may still be created` or `; it may have been created`
where the server may have it: look for the thread before you make it again.

It opens and reports errors as `/create` does, in a box titled `not created:
#general › Deploy`; for a server that cannot make threads it says `<server>
cannot create threads: nothing created`, or `<server> cannot create a private
thread here: nothing created`.
If the server makes a private thread public, it is not opened, and the bar
warns as for `/create-private`. On a server without rooms the line goes to the
server as a command, or the bar says `<server> has no rooms`. `//thread` sends
a message.

### A thread from a message: `t`

In selection mode, `t` on a message, yours or another's, puts a thread title
in the input, filled from the message's first line (without its markdown
marks, cut at a word within 64 columns; empty for a message with no text). The
badge says `THREAD` and a dim bar says `↳ new thread in #general (Esc
cancels)`. `Enter` makes the thread as `/thread <title>` does, `Esc` cancels,
and either way what you had typed, and its reply, come back. The title stays
with its room when you switch away.

The title is one line of plain text: `/leave` there is a title, not a command,
but typing `:` still opens the emoji list, where `Enter` chooses. A paste or a
line recalled from the input history has its line breaks made spaces (with no
question about a code block), and a recalled `/thread Deploy` comes in as
`Deploy`. `Shift+Enter` and `Alt+Enter` do nothing, and `Ctrl+J` does nothing
or, where the terminal can't tell it from `Enter`, makes the thread.

The new thread opens replying to the message: the badge says `REPLY → <name>`
and the bar above the input shows its first line, so your first post quotes it,
which is the thread's link to it. Nothing is posted by itself. `Esc` drops the
link and keeps your text, `r` on another message replaces it, and a post or a
`/command` the server runs carries it and ends it. A command apron-tui runs
itself (`/topic`, `/invite` and the others) leaves it there; `/leave` ends it
with the thread. A thread that did not open by itself (you typed or switched
rooms first) has the link when you open it, until you quit. There is no link if
the message was deleted before `Enter`, or if you had opened the thread yourself
and had text, a reply, an edit or a title in it before the server confirmed it.
A private room's thread gets the link only once the server shows it as private,
and none if the connection is lost before that. If the server refuses a post
with the link, `e` on the failed row brings the text and the link back.

A private room's thread has only you in it, as with `/thread`. `t` says why when
it can't: `can't start a thread from a deleted message`,
`not sent yet: no thread can start from it` and others. In a room [open to
read](#posting-in-a-room-you-have-not-joined), `Enter` asks before it joins.

### Name and topic: `/rename`, `/topic`

`/rename vault` (or `/rename #vault`) sets the title of the room or thread in
view, and `/topic pager rota` its topic (the room's description); `/topic`
with no text clears the topic. Only that field is sent. `/rename` with no
title says `/rename <title>` and sends nothing; it never clears a title.

The change waits in the outbox behind the room's unsent messages, as a
`/leave` does (`renaming #ops…`, `setting the topic of #ops…`, `clearing the
topic of #ops…`, counted in `1 unsent`), and then the bar says `renamed #ops
to #incidents`, `set the topic of #ops to pager rota` or `cleared the topic of
#ops (was: pager rota)`. A name or topic the room has already says `#ops
already has that name; nothing sent` (`already has that topic`, `already has
no topic`), unless an earlier change of the same field is still waiting, or
the server is not connected or has not listed its rooms yet: then the line is
queued, and the client checks again when its turn comes.

An error shows in a [box](#when-the-server-refuses) titled `not renamed: #ops`
(`topic not changed: #ops`); for a server that cannot do it, the box says
`<server> cannot rename rooms` (`cannot change topics`). For a server older than
protocol 10, or one that names no protocol version, the status bar says
`<server> is too old to rename rooms: nothing sent` (`to change topics`). On a
server without rooms the line goes to the server as a command, or the bar says
`<server> has no rooms`. `//rename` and `//topic` send messages.

### People: `/invite`, `/remove`

`/invite @Carol` adds the person to the room or thread in view, and `/remove
@Carol` removes them (one leading `@` is dropped).

The person is found by user ID first, then by the name the client shows for
them, case ignored, among the members of the rooms it holds on that server, so
`@Bob Smith` finds a person called Bob Smith. When the name fits two or more
people, the bar says `@Bob matches 2 people: use the user_id (u_17, u_42)` and
nothing is sent; when it fits no one, a valid user ID is sent as typed. A
person who joined within the last second, or past the first 50 000 people, may
not be found by name yet. The bar names the person as messages do (`Carol`, or
`Carol (@u_17)` when another person has the same name, or has it as their ID,
or the name starts with `~`, `@`, `#` or a [quote's
mark](#the-quote-under-a-link-to-a-message), or looks like [a name with its
ID](#who-is-in-a-room-members)). A long name is cut short,
so that the ID after it still shows; the ID itself takes at most 20 cells.

A person found by a name that is not their user ID is asked about first, in
the status bar, since a user ID you typed may be someone else's name: `/invite
@Carol` asks `add Carol (@u_17) to #ops? y/N` (a narrow bar: `add @u_17?
y/N`), `/remove` asks `remove Carol (@u_17) from #ops? y/N`. User IDs that
differ only by upper and lower case are different people, so `/invite @carol`
that finds a Carol with the ID `CAROL` asks too. `y` sends it; any other key
says `nothing sent` and keeps the line, except that keys in the question's
first half second are ignored (`Ctrl+C` is not), and so is `Ctrl+J` where it
is not your Return key.

Such a person is then always followed by their ID (`adding Carol (@u_17) to
#ops…`, and `added Carol (@u_17) to #ops` after). A `[≈]` after that ID
(`[~=]` with `--ascii`) means that it is easy to take for what you typed:

- It looks the same but is not: `/invite @alice` that finds someone named
  alice with the ID `aIice` (a capital I) asks `add alice (@aIice [≈]) to
  #ops? y/N`. An ID that looks the same for its first 5 cells or more, with
  such a look-alike among them, and differs after that is marked too. A blank
  more or less counts as a look-alike; a difference of upper and lower case
  alone, in the letters A to Z, does not.
- It holds characters that are not shown.
- It holds a `…` of its own (with `--ascii` also a `...`), so it reads like a
  shortened ID.
- It is longer than 64 cells: what comes after them is not compared.

An ID longer than 20 cells is cut at its end; when that would hide where it
differs from what you typed, the bar shows its start and the part around that
place instead, as in `@3f2a9…2-aa10ffee1235`, with the end cut too when more
follows, as in `@3f2a9…c55-8d02-aa10…`. That place is the first difference
that is more than a look-alike or upper and lower case; where the whole IDs
look alike, it is the first of any kind. A long ID may differ in more places
than the one shown. On a narrow terminal the question cuts the ID shorter, so
that the mark and `y/N` always show.

While the `@` popup is open in `/remove`, `Enter` first puts the chosen
member's user ID in the line, and the next `Enter` removes them without
asking. An ID you typed in full is removed on the first `Enter`; one that
cannot be typed safely or written as `@id` is not put in the line, and the bar
says why. `Esc` closes the popup, and the line runs as typed. The line waits
in the outbox behind the room's unsent messages (`/invite @u_17` says `adding
Carol to #ops…`, `/remove @u_17` says `removing Carol from #ops…`, counted in
`1 unsent`), and then the bar says `added Carol to #ops` or `removed Carol
from #ops`.

An error shows in a [box](#when-the-server-refuses) titled `not added: @Carol`
(`not removed: @Carol`), with `to #ops` under it; for a server that cannot do
it, the box says `<server> cannot add people to rooms`. For a server older than
protocol 7, or one that names no protocol version, the status bar says `<server>
is too old to add people to rooms: nothing sent` (a line typed before the server
said its version waits, and then says `could not add Carol to #ops: <server> is
too old to add people to rooms`).

`/invite` and `/remove` with no argument say `/invite @user` (`/remove
@user`); a name no one has that is no valid ID (one with a space, say) says
`no one here is called @Bob Smith`; `/remove` of yourself, by ID or name, says
`/leave leaves the room` once the server has said who you are (before that the
line waits and is sent). The client does not check the room's members: the
server answers. On a server without rooms the line goes to the server as a
command (a server's own `/kick` may do the same), or the bar says `<server>
has no rooms`. `//invite` and `//remove` send messages.

### Who is in a room: `/members`

`/members` lists the people of the room or thread in view, also one you are
reading without having joined it. It runs in apron-tui and is never sent. The
bar's badge says `MEMBERS`. On a terminal under 60 columns the list takes the
screen above the status bar, and so it does where there are too few rows for a
box; elsewhere it is a box over the panes, as tall as there is space for.

The first row names the room and says how many are in it (`#ops · 12
people`, `1 person`, or `200 of 3214` where only a part of the list is held;
no number while the list is not here yet, or when it shows those who wrote,
below), and `↓ more`, `↑ more` or `↑↓ more` where rows are out of view.

People are in three groups, `Here now` (online, idle, do not disturb, and
yourself when you are `invisible`), `Other` and `Offline`, each with its
number; a group with no one is left out, and there are no headings where no
one's status is known. A last row counts those not in the list (`3014 more are
not in this list`), and a room with no one says `nobody is in this room`.

A person's row has a mark, the name, and at the right `you` for yourself, the
roles and the status (under `Wrote here`, below, no mark and no status). `you`
is bold, a role never is: a role can have any text, also `you`.

| Mark | With `--ascii` | Status |
|---|---|---|
| `●` | `+` | `online` |
| `◐` | `~` | `idle` |
| `■` | `!` | `dnd` |
| `○` | `-` | `offline`, or when they were last seen; your `invisible` |
| `·` | `.` | `no status`, one the client does not know (`unknown: away`), or none |

Someone offline shows `seen 14:20` for a time today, `seen Dec 28` for
another day of this year and `seen Dec 28 2025` before that, in your time
zone. The ID follows the name, as `(@alice)`, where there is room for it. It is
needed, and always shown, where another person has the same name or an ID that
looks alike, where the ID starts with `~` (the server's own), and where the name
could pass for something else: one that starts with `~`, `@` or `#` or as a
quote does, is `apron-tui`, or looks like a name with its ID, as `alice
(@alice)` and `alice [≈]` do (an `@` after no letter or digit, or the mark).
Messages add the ID to such a name too. `[≈]` (`[~=]`) marks an ID that is easy
to take for another. Someone with no name to show is listed by `@id`.

Where a row is too narrow for all of it, a needed ID stays longest: the roles
(and `you`) go first, then the status word (the mark stays), then the name is
cut, then the ID. A row whose ID is not needed loses the ID first, then shows
the first role and how many more (`admin +2`), then cuts the name, then loses
the roles (and `you`), and last the status word.

A cursor is on one person while the list holds any: `▶` (`>` with `--ascii`)
and the row in reverse video. It starts on the first, and until you move it,
it stays on whoever is first, with the list at its top. Once moved, it stays
with its person when the list changes, on the same row of the screen where
there is room: when others join, leave or change status, and when you resize.
If that person is gone it goes to the one now in their place in the list, or,
where the list was asked for again or had no one in between, back to the first.
Someone whose account got a new user ID counts as gone (yourself excepted).

| Key | Does |
|---|---|
| `j`/`k`, `↓`/`↑`, `Shift+↓`/`Shift+↑` | the next person, the one before; past the last or first, scroll by a row |
| `Space`/`b`, `PgDn`/`PgUp` | a page on, or back; past the last or first person, as `G` and `g` |
| `g`/`G` | the first person and the top of the list, the last and its end |
| `Enter` | [a menu](#a-persons-menu) on the cursor's person |
| `c` | copy their ID, as `@alice` |
| `r` | ask again, after a failed ask |
| `Esc`, `q` | close |

Where the rows above the first person (such as a long reason) or below the
last are more than fit, the cursor can be out of view. A key that goes its way
then scrolls toward it, and the first `Enter` or `c` only brings its person
into view: press it again to copy, or, for `Enter`, to open the menu, a second
later: an `Enter` within a second of the last one does nothing and starts that
second again. `c` has no such wait. With no one in the list the keys scroll it.

apron-tui keeps the [mouse](#mouse) while the list is open:

- a tap on a person's row moves the cursor to them, and the list does not
  scroll; a tap on the person the cursor is on opens [their
  menu](#a-persons-menu);
- the wheel, or a swipe, scrolls the list two rows at a time; the cursor stays
  on its person while they are in view, else goes to the nearest one in view,
  or, with none in view, to the first person (above them) or the last (below);
- a tap on `× close` (`x close` with `--ascii`), at the right of the first
  row, closes the list, for a phone with no `Esc`. On a narrow terminal the
  room's name is cut for it, and then `more`, the arrows and the count.

To select and copy text from the list, run `/mouse` before you open it; the
list then takes no tap and no wheel, and has no `× close`. Some terminals then
send the wheel as arrow keys, which move the cursor.

`Ctrl+O` and `Ctrl+K` open the room switcher in its place, `Ctrl+C`, `Ctrl+L`
and `Ctrl+T` do what they do elsewhere, and every other key does nothing. The
list closes by itself when another room comes into view or none is, when the
server is signed out, and when its session ends. Opening it marks nothing read
and sends no typing notice.

While the people of a room are not here yet, the list says `asking for the
people here…`, or, until the server is live (also while it signs in or lists its
rooms), `not connected: asks once it is`. Where the server sends no list of
people, or asking for one failed, the list shows instead those who wrote in the
room (`Wrote here · 4`), under a line that says why:

- `This server sent no list of people.`
- `No list: ` and then the server's refusal in its own words; `the server asks
  to wait 45s`, counting down, and then `the server asked to wait`; `no
  answer`; `the server's answer can't be read`; `the server doesn't list this
  room`; `the server left out the people`; or `the connection was lost twice`.

After a failure `r` asks again, except during a wait (`· r tries again` says
when). Nothing is asked again by itself.

`/members` with a word after it says `/members takes nothing after it`; with
no room in view, `no room here`; and on a server that is not signed in, that
nothing was sent. The line stays in each case.

#### A person's menu

`Enter` on a person, or a tap on the one the cursor is on, opens a menu by
their row, titled with their name (and the ID where it is needed). The bar's
badge says `MENU`.

| Row | Letter | What it does |
|---|---|---|
| `Mention in your message` | | closes the list and writes `@<id> ` into the input, where the cursor is |
| `Copy @<id>` | `c` (`y`) | copies the ID to your clipboard, as [`y`](#copying-a-message-y) does a message's text; says `copied @<id>`; the list stays open |

`j`/`k`, the arrows or `Ctrl+N`/`Ctrl+P` move the choice, `Enter` takes the
chosen row, `1` and `2` take a row by its number, and `Esc` or `q` closes the
menu and leaves the list. The wheel moves the choice, a tap on a row takes it,
and a tap outside the menu or on `× close` closes the menu alone. Other keys do
nothing, but `Ctrl+O`, `Ctrl+K`, `Ctrl+C`, `Ctrl+L` and `Ctrl+T`, as in the
list.

The mention is there for someone who can be mentioned from the room in view:
not for yourself and not for a system identity (an ID that starts with `~`),
and, where the list is not the room's own (a room you have not joined, or those
who `Wrote here`), only for someone apron-tui knows is in the room. The text
goes in with a space before and after it as needed, one `Ctrl+Z` takes it out,
and a reply you are writing stays.

Someone you pick here is mentioned by the message, also when apron-tui's own
record of the room does not have them yet, and their `@<id>` is drawn as a
mention in the input. That holds for as long as it is in that text, through an
edit, your editor, a change of room or `Ctrl+Z`; the text of an unsent message
that `e` brings back, or a line from the input history, mentions those
apron-tui knows to be in the room, as an `@<id>` you type does.

Where the mention is in the menu it can still be refused, and the bar says
why: for an ID that can't be typed safely (which is not copied either), for one
that can't be written as a mention, such as one with a space in it, and where
the text would be too long. An ID over 100 KiB is not copied.

The menu closes, and nothing is said, when its person leaves the list, the
list is asked for again or closes by itself, or you become another user; keys
and taps meant for it do nothing for half a second after that. Where the list
closes by itself with no menu open, `Enter` does nothing in the room for half a
second, so that it sends no draft.

Two presses of `Enter` open the menu and write the mention. An `Enter` that is
held down or repeated does nothing, until it rests for a second or you press
another key, after the one that ran `/members`, that only brought a person into
view, that took a row of the menu, or that answered a question over the list.

To remove someone from the room, type [`/remove`](#people-invite-remove).

### Leaving a room: `/leave`

`/leave` leaves the room or thread in view on its server (a thread leaves only
itself). It waits in the outbox behind the room's unsent messages: the status
bar says `leaving #ops…` and counts it in `1 unsent`.

A private room, or a thread of one, asks first in the status bar: `leave 🔒
ada, bob? you can only come back if a member adds you y/N`; `y` leaves, any
other key sends nothing. If you signed in as another account while it asked,
`y` sends nothing too and the bar says `nothing sent: you are signed in as
another account now`. If the session signed out or closed while it asked, `y`
sends nothing and the bar says `<server> is not signed in: nothing sent`.

The room goes from the sidebar when the server says so, and the bar says `left
#ops` for 10 seconds or until the next key. A refused leave shows in a
[box](#when-the-server-refuses) titled `not left: #ops`.
Anything after `/leave` says `/leave takes nothing after it`.

On a server without rooms the whole line goes to the server as a command, or,
if the server takes no commands either, the bar says `<server> has no rooms`.
Before apron-tui has heard from the server (offline, connecting) the leave
waits in the outbox; if the server then has no rooms, the bar says `could not
leave #ops: this server has no rooms to join or leave`. `//leave` sends a
message.

## Reading

### Unread messages

A room with messages you have not read shows `●` (ASCII `o`) at the end of its
sidebar row and its name in bold; mentions of you show as a count instead,
`(2)`, or `(2+)` when there may be more than apron-tui has seen. `…` means the
room is still catching up. Without a sidebar, the header says `3 unread
elsewhere` (from 8 rows: the compact layout of 4 to 7 rows has no header).

An unread room opens with a red `new messages` rule in the upper part of the
pane, above the first message you have not read; a room you had open earlier
gets it when its new messages arrive, unless you move through the messages or
send a post first. When apron-tui may have missed messages there (for example
after a reconnect whose recovery failed), or when all it counts is an older
message edited to mention you, it waits only for the room's first messages to
arrive: if none of the unread ones are among them, the room opens at the
bottom. A room you go to by an [Apron link](#apron-links) that names a message
shows that message instead, once it is loaded; the unread ones stay unread
until the newest message is on screen, as below, and then all of them count
as read.

A room counts as read once its newest message has been on screen while you
were using the terminal: some of the message itself, not only its author's
line and the line it quotes. But when messages you have not read are not
loaded (a row of messages not loaded lies between where you read to and the
newest), it stays unread, and the status bar says `unread messages above are
not loaded · /read marks this room read` until you load them or mark it read.

apron-tui keeps its own read marks and saves where you read to in each room:
messages that came while apron-tui was closed count as unread, in rooms with
history (a thread counts them once you open it), except those before a message
of yours posted from another client, which count as read. A room it has no
saved mark for, and no position from the server, counts what it holds at
start as read. Past 4 MiB, what is saved for user ids other than the one
signed in goes first; then, if that is not enough, your rooms with the longest
ids lose their saved read position and checkpoint.

What you read on another client, such as the web client, is read here too,
when the server keeps read positions: the count and the mark clear, and a
room you are reading keeps its `new messages` rule where it is. That counts
also while apron-tui was closed or offline. On a new device, the messages
after the server's position are unread in a room whose position comes before
its messages have loaded; one that comes later only marks more as read. A
joined thread you have not opened shows neither a count nor a mark for them
there: it counts them once you open it. A message that was edited to mention
you stays unread until you see it here. A thread's `◦` clears when its newest
change is a message you read elsewhere; an edit, a reaction, or a join or leave
after that message keeps it.

apron-tui sends the server how far you have read in each room, so that your
other devices show it read. The server decides who else gets it: some send it
to everyone in the room. While your status is invisible, nothing is sent.
There is no setting to turn it off.

Messages that arrive while it runs are unread. On a server with rooms, an edit
of an older message, or older messages moved into a thread, does not make a
room unread (on one without, an edit of an older message counts). After a
restart a room opens with the `new messages` rule where you left off, and
shows the mark for what came since. A room you are added to while it runs is
unread in full, or from the server's position when it has one for you.

A joined thread you have not opened shows a faint `◦` (ASCII `~`) at the end
of its row, its name not bold, once something new has come in it since you
last saw it (any new record in it: a message from someone else, a reaction, a
join or leave, an edit, or messages moved into it), also while apron-tui was
closed. Your own messages and reactions don't set it. Opening the thread,
marking it read, or reading its newest message on another client (above)
clears it. It shows only when the row has no other mark, in the switcher too,
rings no bell, and is not counted in `unread elsewhere`. It needs a server
with history and rooms.

When someone edits a message you have read so that it mentions you, the room
shows the mention again and opens at that message, which stays unread until
some of it, not only its author's line and the line it quotes, has been on
screen.

To mark rooms read yourself, type `/read` for the room in view, or `/read all`
for every room of its server (threads, muted and direct rooms too); the status
bar says `marked read`, `marked read: 3 rooms on <server>`, or `nothing
unread`. If the room's history started over just as you marked it, the account
changed just as you marked one room or all, or apron-tui connected again as a
new session (you signed in again, or the connection had ended for good) just
as you marked a room, nothing is marked and it says `not marked: the room
changed; mark it again` (for `/read all`: `not marked: the rooms changed; mark
them again`); a room whose history started over and is not yet loaded again
says `nothing unread`. If the session is too busy to take the ask, it says
`not marked: too busy; mark it again` (for `/read all`: `not marked: too busy;
mark them again`), and the line is in the input history for Up; an earlier
mark still waiting then says its own answer in its place when it comes.

In selection mode, `Mark read past them` in the menu of a row of messages not
loaded (a `not loaded: …` row between two parts of a room, the `earlier
messages` row at its top, or a `history unavailable` row that can't be tried
again; `Enter` on the row opens it) marks the room read too, so that it does not
stay unread until every page is loaded, and answers as `/read` does. On a
`history unavailable` row that ends in `Enter to retry`, `Enter` tries again at
once and opens no menu: use `/read` there. Either works while you are away from
the terminal, and is remembered across restarts. The lines and the mark stay in
apron-tui: what the server is told is how far you have read, as above.

### Away and idle

After the terminal loses focus, or after 5 minutes without a key or the mouse,
nothing is marked read, so a phone app left in the background does not read
your rooms. The status bar says `away · not marking read · any key` (or `idle
· ...`); any key, a tap or the wheel, or coming back to the window, ends it,
also where a tap or the wheel does nothing else.

After `idle_after` without a key or the mouse, apron-tui also tells the server
that you are idle, so others may see you idle and the server may notify your
other devices; what ends it on screen ends it there too. You are reported idle
also while your status is invisible, but not while your editor or a sign-in
inside apron-tui is open. A connection made while the
terminal is out of focus is reported idle at once. There is no setting to turn
it off.

A room that became current without a key (at start, or when the room you were
in went away) is not marked read until you press one or use the mouse. The
same goes for the current room when you come back from a sign-in inside
apron-tui, also one that failed or that you cancelled.

### Earlier messages and gaps

At the top of a room, `··· earlier messages · scroll up to load ···`: moving
the selection onto it (`k`, `g`) loads a page of older messages. `Enter` on
it opens [its menu](#the-message-menu), with `Load them` first. After a long
time away, apron-tui loads only the newest pages of a room, and a row `··· not
loaded: 14:02 – 16:40 · messages above may be out of date · Enter to load ···`
marks what it skipped: moving onto it, or `Load them` in its menu (`Enter`,
then `Enter`), loads a page of it, under the row when you came from below,
over it when you came from above (at the memory limit, described below, over
it from either side).

Both rows say while a page loads, and when it could not load, why; `Load them`
tries again (or the row says `try again in 12s` while the server asks to wait).
Once the server stops keeping history, both rows say `not available` and load
nothing, a `history unavailable` row no longer offers `Enter to retry`, and
after a reconnect each room says `reconnected; messages sent meanwhile are not
available`.

When a room holds as many messages as apron-tui keeps, or apron-tui trimmed it
while you read it to stay within its memory budget, its top row says `earlier
messages · memory limit reached` and loads nothing while that lasts (`not
available` instead, once its history is unavailable); a `not loaded: …` row
still loads, from above.

Left scrolled far back in a busy room on a server that keeps history,
apron-tui keeps what you are reading and the newest messages, and drops those
between as a `not loaded: …` row that loads again when you scroll down to it;
otherwise (for example, no history on the server, or a room whose history
failed) the older messages go, and the view moves to the oldest message kept.

### The message menu

In selection mode, `Enter` on a message or a notice, or a second tap on it,
opens a box at the message with what you can do with it, so `Enter` twice does
the first of them:

| Row | Key | When it is there |
|---|---|---|
| `Unfold` or `Fold` | | on a [long message](#long-messages) |
| `View picture` | `v` | where [`v` shows the picture](#the-picture-over-the-whole-screen) |
| `Show picture in the room`, `Close picture in the room`, `Try the picture again` | `p` | on a [picture](#image-previews), unless this terminal can't show one (no colors, or ASCII mode) |
| `Open link` | `o` | when it has a link |
| `Reply` | `r` | on a message |
| `React…` | `+` | on a message, where the server has reactions; not when it has more of them than apron-tui keeps |
| `Start a thread` | `t` | on a message, where the server has rooms |
| `Copy text` | `c` | when it has text |
| `Edit`, `Delete` | `e`, `d` | on your own message |
| `Read as plain text` | `v` where there is no `View picture` | on a message, a notice or a deleted message |
| `Copy link to message` | | on a message |
| `Move to another room…` | | on a message, when there is another room |
| `Read the room again` | | in a room you have not joined |

A [running upload's](#cancelling-an-upload) progress row has a menu too, titled
`your upload`, with `Copy text` (`c`) and `Cancel upload` (`d`), and so does a
[failed upload's](#sending-a-file-upload) red row, with
[`Try again`](#trying-again), `Copy text` (`c`) and `Discard` (`d`).

A deleted message has only `Read as plain text`, `Copy link to message` and, in
a room you have not joined, `Read the room again`. `Edit`, `Delete` and `Move
to another room…` need a server that allows editing, and the last is not there
in a room you have not joined.

A row does what its key does, and a row without a key does what it names.
Where `v` shows a picture, the menu has `View picture` (`v`), which fetches the
picture as `v` does, and, after `Delete`, `Read as plain text`, which fetches
nothing. Both keep their words and what they do while the menu is open:
`View picture`, where `v` would by then show the text, opens nothing and says
`no preview in this message` or `no preview: this terminal can't show one`,
and on a screen too small for the room it closes the menu and no more. A row
that can't work just now (not connected, an edit open) stays, and choosing it
says why. Move with `↑`/`↓`, `j`/`k` or `Ctrl+P`/`Ctrl+N`, and `Enter` chooses;
a row's letter chooses it at once (`y` is `c`, and capitals count as small
letters, so `R` is `Reply`), as does `1` to `9` for the first nine rows. Tap a
row to choose it, swipe to move, and `Esc`, `q` or a tap outside closes it.
After `Enter` chose a row, another `Enter` within a second does nothing, so that
one held down goes no further. It is the same in the messages after an `Enter`
that brought you there: from the room list or the switcher, from a question, or
from the reactions; and after one that closed a mute or status menu over the
messages, where the terminal became too narrow for the room list while it was
open. Another key, a paste, a click or the wheel ends that second.

A room you are waiting for after `/join` or `/add-server` shows once the menu is
closed, unless you chose `Reply`, `Edit` or `Start a thread`. The menu closes by
itself when its message goes, another room comes into view, or you are signed
out or signed in as another. For half a second after that, the keys the menu
takes (letters, digits, `+`, `Enter`, `Esc` and the keys that move) and a tap on
the messages do nothing; the wheel scrolls. Any other key ends that, so what you
type in the switcher or after `/` is not lost.

The status bar on a message says `Enter actions`.

The other rows have a menu too:

| Row | What it holds |
|---|---|
| A gap, the earlier-messages row | `Load them`, `Mark read past them` |
| `history unavailable` while it is being tried again | `Try again`, `Mark read past them` |
| `history unavailable` once the server keeps no history | `Mark read past them` |
| An unsent message | a retry where one is possible, `Edit`, `Copy text`, `Start a thread`, `Copy link to message`, `Move to another room…`, `Discard` |
| Another unsent row (an edit, a deletion, a move, a reaction, a command, a new thread) | those of the above that fit it |
| A message just sent | `Copy text`, `Copy link to message` |
| A command's line | `Copy text` |
| A [running upload's](#cancelling-an-upload) progress row | `Copy text`, `Cancel upload` |
| A [failed upload's](#sending-a-file-upload) red row | `Try again`, `Copy text`, `Discard` |

In a room you have not joined there is no `Mark read past them` and no move,
and every row but an unsent one and an upload's has `Read the room again`
last. The retry row says what it will do: `Try again`, `Send as @you` for a
message made as another user than you are now (`Try all again as @you` where
another one waiting in the room is), and `Try the one above again` on a message
that waits for the one above it (`Try the one it waits for again` where the row
names something else). What can never be done is left out; what can't
be done just now stays, and choosing it says why. `Discard` is never the first
row. The menu's title says what the row is (`your message`, `these messages`,
`made as @id`, `your new thread`).
On a gap the menu stays while its messages load, and closes when the gap is
gone. While the chosen row sends as another account or marks read, an `Enter`
within a second of the one that opened the menu does nothing, so a held key
never does either; any other key or the wheel ends that second.

#### `Enter` on a failed row

On a failed unsent message that can be sent again, on a `history unavailable`
row and on the notice of the same failure, `Enter` tries again at once, and the
status bar says `Enter retry` (`Enter retry in 5s` while the server asks to
wait). It opens the menu instead where a retry would send something as another
account: the choice is then yours to make. On a `history unavailable` row it
opens the menu too while that is being tried again, and once the server keeps no
history. After it tried again, another `Enter`, or a tap on that row, within a
second does nothing, unless the first could not ask: apron-tui was too busy or,
in a room open to read, the server asks to wait or can't show rooms you haven't
joined. It does nothing either on a failed row that the selection came to by
itself less than a second ago. If the account you are signed in as changed and
the screen did not show all of that yet, a retry sends nothing where one of the
messages was made as another account than the one signed in now, or the screen
showed it as another's: it says `not sent: you are signed in as another account
now`. A retry of messages that are all yours, and shown as yours, still goes.

### Long messages

A message or server notice over 30 lines, as drawn at the pane's width, is
folded: it shows its first 10 lines and a dim row `… 42 more lines · Enter`
(ASCII `... 42 more lines - Enter`). The [quotes of linked
messages](#the-quote-under-a-link-to-a-message) don't count towards the 30
lines, and show under that row too. The rows of a [picture](#image-previews)
you opened don't count either. The rows of a card do, a [shared
file](#shared-files)'s or [another](#other-cards), and they, an `[append]` label
and `(edited)` past those lines show once it is unfolded. In selection mode,
`Unfold` is the first row of its
[menu](#the-message-menu): press `Enter` twice, or tap it twice (header, text
or marker row) and tap `Unfold` (a tap on its reply quote, its reactions row
or a card's [`p` hint](#image-previews) keeps its own action). `Fold` is there
once it is unfolded.

Unfolding keeps its header where it is; folding again puts the view back if
you haven't moved since, and otherwise keeps the header where it is, or puts
it at the top if it had scrolled off. Pressing `p` for its
[pictures](#image-previews) counts as a move, and so does a picture that
arrives. It stays unfolded until you fold it or quit apron-tui, and `Read as
plain text` in its menu shows its text whole either way (so does `v` on a
message without a picture).

### Shared files

A file shared in a message is drawn after the text as a card, in the order of
the message's embeds:

```text
▏ ▤ demo.mp4 · video/mp4  o: link
▏   The sidebar switching rooms
▏ ▤ before.png  uploading…
```

The first row is the file's name (the title it was shared under, else the one
the server gives it, else `file`), its media type when the server says that it
is a video or an audio file (the word `video` or `audio` when it doesn't name
the type), and `o: link`: select the message and press
[`o`](#the-links-of-a-message-o) for the file's address. A file that is still
uploading says `uploading…` instead. In ASCII mode the first row is
`[file] demo.mp4 - video/mp4  o: link`, and `uploading...`.

A second, dim row is the file's description, unless it only repeats the name.
It is one row, cut with `…`. The message's
[text](#viewing-a-message-as-text) shows more of it, up to 1024 cells: `Read as
plain text` in the message's [menu](#the-message-menu), or `v` where the message
has no picture to show (where it has one, `v` shows that instead, and may fetch
it).

A name over 64 cells is cut with `…`. In a narrow window the media type goes
first, then the name is cut further; `o: link` and `uploading…` stay while at
least 4 cells are left for the name. On a card that also names `p`, `o: link`
goes before the name is cut.

apron-tui fetches nothing for a card until you ask for its picture, with `p`,
`v` or a row of the message menu ([image previews](#image-previews)), unless
`auto_pictures` is `"download"` or `"show"`
([Pictures that download by themselves](#pictures-that-download-by-themselves),
[Pictures that open by themselves](#pictures-that-open-by-themselves)).
What it fetches then is the picture that
the server names as the preview, which may be the shared file itself; a file
without a preview is never fetched. In the one-line places (a link's quote, the
status bar, the server's log, a command's answer and `tail`) a file is named by
its kind and title, as `[upload: cat.png]`.

### Other cards

A web page, a poll, an image and whatever else a message carries that is no
file is drawn as a card too, among the file cards, in the order of the
message's embeds:

```text
▏ ▤ Deploys, last 24 h  status.chat.example  o: link
▏   Twelve deploys, one rolled back
▏ ▤ Lunch on Friday?  poll  vote.example  o: link
▏ ▤ make test  terminal  o: link
▏   Terminal output. Open it to watch.
```

The first row has, each after two blanks:

- the title: the one it was sent with, else the one the server gives it, else
  the name of its kind;
- the name of its kind, such as `iframe` or `poll`, or `embed` where it has none
  or one that is no plain word (ASCII letters, digits, `-` and `_`), so that it
  can't pass for the host. It is left out where the title already says it, and
  where the server gives the card a title or a description; a `terminal` and an
  `actions` card keep it then;
- the host of its address, read from the address itself and never from the
  title (a name in other letters shows as `xn--…`, and a user name before the
  host is not shown). A `terminal`, an `actions` card, and an address that
  is no `http` or `https` one or whose host can't be read show none; `o` shows
  the address;
- `o: link`, where it has an address: select the message and press
  [`o`](#the-links-of-a-message-o).

A title or a kind's name over 64 cells is cut with `…`. A card that does not
fit loses the kind's name first, then the title is cut to no fewer than 4
cells, then `o: link` goes, then the host loses its port, and then it is cut at
its start, `…` and its end, since the end says whose it is; where even that has
no room, the title stands alone. In ASCII mode the card starts with `[card]`. A
second, dim row is the description the server gives, else the site's name,
unless it only repeats the title.

`v` and `Read as plain text` wrap the card, without `o: link`, and show the
second row up to 1024 cells. Where the first row does not fit there, the kind's
name and the host are on a row of their own under the title, indented twice as
far as the description, so that a description can't pass for the host. Nothing
is fetched for such a card, and an `actions` card has no buttons: apron-tui
sends none of its commands. A program's output is a card only for now. The kind
`append`, a text still being written, is shown as `[append: title]`. In the
one-line places (a link's quote, the status bar, the server's log, a command's
answer and `tail`) each embed is its kind and title, as `[iframe: Deploys]`,
and `y` copies no card.

### Image previews

A shared picture of which the server offers a preview says so on its card:

```text
▏ ▤ before.png  p: preview · o: link
```

Select the message, or a server notice, and press `p`: the pictures of its
files are drawn under their cards, at most 40 columns wide and 12 rows high,
in their own shape and never enlarged. `p` on the message again closes them.
With `auto_pictures` at `"off"`, the default, nothing is fetched before you
ask: `p`, and `Show picture in the room` or `Try the picture again` in the
menu, fetch the pictures on screen, and `v` or `View picture` the one
[over the whole screen](#the-picture-over-the-whole-screen).
`p` fetches them one at a time for each server: one you scroll to later is
fetched then. The server chooses what the preview is: some make a small picture,
and others, aprond among them, name the shared file itself, which is then
fetched whole, up to 20 MiB.

apron-tui fetches a preview from the chat server's own address, and from the
other addresses that the server lists for its files (`ext:media`), as the
public demo does. Each of those must use `https`. A loopback address
(`localhost`, `127.0.0.1`) counts only when you reach the chat server at one
too, and may then use `http`. An address on your local network, even your
computer's own, can be contacted over `https`. No sign-in or cookie is sent,
and a redirect is not followed. Asking for a picture, by a key or a menu row,
may therefore contact an address the server lists, one on your own network
included, and whoever runs it then sees your IP address; `Read as plain text`
contacts nobody. A card whose picture is anywhere else has no `p: preview`;
`o` opens the file in the browser.

From a server on another machine that you reach by `ws://`, without
encryption, no picture is fetched at all: `p` is there on its cards, and says
`no preview: the connection is not secure`.

The card's hint says what `p` does: `p: preview`, `p: close` while a picture
of the message is drawn or loading, or `p: try again` when none is and one
failed. With `auto_pictures = "show"` it is `p: close` as soon as rows are kept
free for a picture, also while they are blank, and it can be `p: preview` or
`p: try again` beside an open picture
([Pictures that open by themselves](#pictures-that-open-by-themselves)). The
[message menu](#the-message-menu) has a row for `p`. In a narrow window the
media type goes first, then `o: link`, then the reason `large` or
`your network` ([below](#pictures-that-download-by-themselves)), then the name
is cut, and the hint goes where fewer than 4 cells would be left for the name.

While a picture is on its way, a dim `loading the preview…` stands in its
place. When it can't be shown, a line says why, such as
`no preview: not a picture I can read`; `p` tries again, and scrolling never
does.

A picture that arrives comes into view with its whole message. Where that is
taller than the pane, its header goes to the top, or, with the newest
messages in view, those stay and its header moves up. If you have scrolled,
selected another message or folded it since you pressed `p`, the message
stays where it is, and the picture may be below the pane.

One `p` opens the first ten files of a message that have a preview; a card
past them keeps only `o: link`. On a folded message `p` unfolds it and opens
the pictures, unless a card still shown says `p: close`: then it closes them.
A card whose description is under the fold counts as hidden. Folding hides the
pictures under the fold and unfolding shows them again. On a message that has
nothing to preview, `p` says `no preview in this message`.

A picture stays open while you visit another room and through a reconnect,
except in a room open to read: its pictures close when you go to another room.
A picture also closes with `p`, and when its file or message goes, the server
gives the preview another address, you leave its room, you sign out, another
account signs in, or you turn ASCII mode on. When the server stops listing the
address a picture came from, a picture already there stays until you close it,
and its card says `p: close`; one still loading or failed closes. If such a
picture was dropped to save memory (below), it closes when it would be fetched
again. A guest whom the server gave no token is another account on each
connection, so a reconnect closes that server's pictures. One still loading
closes when its connection to the server ends for good. A tap on a picture's
rows selects the message as a tap on its card does.

A tap on the card's hint selects the message and does what `p` does for it,
also the first time, and is never `Enter`. Only the hint's own words count: a
tap elsewhere on the card selects, and a second acts as `Enter`. So a second
tap in the same place closes the pictures only if it lands on `p: close`: that
is shorter than `p: preview`, and the card may have moved. If something moves
or changes under your finger, so that the cell no longer holds the same words
of the same message, lifting it does nothing.

apron-tui keeps at most 64 MiB of pictures. Past that it drops those longest
out of view, and fetches one again when you come back to it, with
`loading the preview…` in its place meanwhile.

Which terminals show what:

- rex, kitty and Ghostty, with 256 colors or more: sharp pictures, drawn with
  kitty graphics. Where the terminal doesn't say that it draws them, as when a
  program between it and apron-tui doesn't pass the question on, pictures are
  Sixel or half-blocks, as below;
- iTerm2, WezTerm and mintty: their inline images;
- another terminal that reports Sixel support: Sixel;
- every other terminal with colors: half-block characters (`▀`), two colors to
  a cell, so a coarse picture;
- with ASCII mode, `NO_COLOR` or a terminal without colors, none: cards name
  no `p`, and `p` says `no preview: this terminal can't show one`.

In screen, pictures are always half-blocks. In tmux on the computer where
apron-tui runs, they are too, unless `~/.tmux.conf` has `set -g
allow-passthrough on` (tmux before 3.3 needs no line), or `all`, which
[banners](#banners-in-tmux) need and which serves pictures too. With it, rex,
kitty and Ghostty get kitty graphics, and any other terminal Sixel, if both it
and tmux support that. The option lets every program in a tmux pane send to
your terminal directly, as it could without tmux. apron-tui looks once, at the
first `p` or `v`, or with `auto_pictures = "download"` when the first picture
loads by itself, or with `"show"` when the first rows are kept for one, which
may be before you press anything for it: start it again after a change, or
after attaching tmux from another terminal.

### Pictures that download by themselves

`auto_pictures = "download"` in
[`config.toml`](CONFIGURATION.md#settings) fetches the pictures on screen with
no key, so that `p` draws one at once. It is `"off"` by default. It has a
cost: whoever runs a picture's address then sees your IP address and about
when you read, and anyone who can post in a room you joined can make this
computer fetch and decode a file.

- Pictures at the chat server's own address (scheme, host and port) load by
  themselves, and so do those at the other addresses that the server lists
  for its files, but for one on your own network, which is not contacted: its
  card says `p: preview · your network`, and `p` or `v` fetches it, up to
  20 MiB.
- Your own network is: private addresses (`10.0.0.0/8`, `172.16.0.0/12`,
  `192.168.0.0/16`, `fc00::/7`), link-local ones (`169.254.0.0/16`,
  `fe80::/10`), `100.64.0.0/10`, this computer itself (loopback and
  `localhost` names, `0.0.0.0`, `::`), multicast, and every address in a
  subnet of one of this computer's network interfaces. An IPv4 address
  written as an IPv6 one, `::ffff:192.168.1.1` or in `64:ff9b::/96`, counts
  as the IPv4 one.
- To tell, apron-tui looks the name up, so your DNS resolver learns it even
  where nothing is then contacted. If any of the name's addresses is on your
  own network, none is contacted; else only the addresses looked up are. A
  `localhost` name and an address written as numbers are not looked up.
- Only in a room you joined, the first ten files of a message that have a
  preview, those on screen, one at a time for each server, the topmost first.
  A card under a fold is not on screen.
- One starts only while the room counts as being read: not while the terminal
  has lost focus or you are idle; not under the help, the switcher, the
  Preferences, the input history, the server panel, the member list or the `v`
  view; not while an editor is open on your text; and not before your next key
  in a room that became current without one (at the start, or when the room you
  were in went), or after your editor or a sign-in returned. Nor while the
  server's connection is down. One that has started finishes.
- Yours come first: `p` or `v` on another picture cancels the one that loads
  by itself, which loads again later. `p` on the one that loads makes it
  yours.
- One that loads by itself is at most 5 MiB, and once 200 MiB have come for
  all of them, on all servers, no other starts until you quit. The status bar
  then says, once, `200 MiB of pictures loaded: p loads the next`, and those
  loaded stay.
- On screen nothing changes while one loads or once it is there. A card says
  `p: preview · large` for one too large to load by itself (`p` then fetches
  it, up to 20 MiB, or says `no preview: too large`). One that fails by itself
  shows no line: the hint is `p: try again`, and `p` says why if it fails
  again. It is not tried again by itself (but see below). `p` on one that is
  loading, and turns out to be on your own network, fetches it all the same,
  and once closed without its picture its card says `your network`.
- `p` on a picture that is loaded draws it with no request, and closing it
  keeps it. Closing one that has not come yet keeps it from loading again
  until you ask for it or quit (but see below).
- What failed, was too large, was on your own network or was closed is
  forgotten, and may load by itself again (whether it is on your own network
  is then checked again), after a sign-out, when another account signs in,
  when you leave the room, when you turn the setting off and on, when its
  message leaves memory and comes back, when the server gives the picture
  another address or stops offering it for a while, and when pictures can't be
  shown for a while (ASCII mode on, then off). A guest whom the server gave no
  token is another account on each connection: there every reconnect forgets
  it, and a picture you closed may be fetched with no key.
- They share the 64 MiB of all pictures; one on screen is never dropped, and
  a dropped one may load again when it is back on screen. A closed one that
  was held back as `large`, or found to be on your own network, does not: its
  card says so again, and it waits for `p`.

`e` or `r` in the Preferences turns it on or off at once. Turned off, the
fetch that runs by itself is cancelled, what was loaded is freed and what you
closed is forgotten; pictures you opened stay.
Where pictures can't be shown (no colors, ASCII mode), or from a `ws://`
server on another machine, nothing loads.

### Pictures that open by themselves

`auto_pictures = "show"` fetches the pictures that `"download"` does, under the
same rules and limits and at the same cost, and draws them in the room with no
key. What is above about `"download"` holds but where this says otherwise.

- The first ten pictures of each message and server notice in a room you
  joined open. Not one in a room open to read, one under a fold (a folded
  message stays folded; its hidden pictures open when you unfold it), one
  held back or failed, one you closed, or one whose download was cut off when
  your session at the server ended: that one waits for `p`.
- Where the server states a picture's width and height, its rows are there as
  soon as its message is, so that scrolling to it moves nothing; with no size
  stated, one row is kept until the picture comes. A picture of another size
  than stated gets its own box, and the messages move once more. It is fetched
  only once a row of its card or its box is on screen. `p` keeps the rows
  free in the same way.
- The first row says `loading the preview…` while the picture is on its way or
  waits for its turn, and is blank while none may start (before your first
  key, while the room does not count as read, or with the connection down).
- A picture that opens by itself never moves your selection or the view to its
  message.
- One too large or on your own network gives its rows back, and its card says
  `p: preview · large` or `· your network`. One that fails does so too, with
  the hint `p: try again` and no line.
- Once 200 MiB have come, the rows still kept free go, but for the picture
  being fetched, and no more are kept. Pictures already shown stay, but one
  dropped to save memory closes.
- With a terminal of under 8 rows, `"show"` acts as `"download"`: the pictures
  opened by themselves have no rows and `p` opens them; with 8 rows again they
  are back. Pictures you opened stay.
- `p` closes the pictures of a message. Where one is open and another was held
  back or failed by itself, the first `p` opens the rest (the hint is
  `p: preview`, or `p: try again`) and the next closes all. One you closed, or
  whose download was cut off by the end of the session, does not count as the
  rest.
- A picture you closed, with `p`, a tap or the menu, stays closed until you
  open it or quit, also when you leave the room and come back, reconnect, or
  the server gives its file another address (a file without an id of its own
  is told by its address, so it then opens). The last 1,000 are remembered, in
  memory only. A sign-out, another account (a guest the server gave no token
  is one at each reconnect) and `"off"` forget them.
- `e` or `r` in the Preferences applies a change at once: to `"download"` the
  pictures opened by themselves close and `p` draws those in memory at once; to
  `"off"` they are closed and freed.

### The picture over the whole screen

`v` on a selected message or notice with a picture, or `View picture` in its
[menu](#the-message-menu), shows the first one over everything above the
status bar, whole and never enlarged, without `p` first: also when no preview
is open in the room, was closed again, failed, or the card is folded away.
Nothing opens, closes or unfolds in the room, and nothing is asked first.

The picture is fetched when you ask, so `v` may contact an address that the
server lists for its files, and whoever runs it then sees your IP address
([image previews](#image-previews) has the rules). `Read as plain text` in the
menu fetches nothing.

One picture is left out: one whose address the server no longer lists, when
the room keeps it only made smaller; `v` then shows the next one. `v` shows
the [text](#viewing-a-message-as-text) and fetches nothing when no file has a
preview, its address is not listed, the terminal can't show pictures (no
colors, or ASCII mode), the screen is too small, or the server is on another
machine by `ws://`; a tap on the reactions always shows the text. In the view
`p` switches between the picture and the text (`p` in the text shows the
picture even if none is open in the room, and opens none there), `Tab` and
`Shift+Tab` go round the message's pictures (the first ten, and open ones past
them), and `Esc`, `q` or `v` closes the view, leaving the room's pictures as
they were.

The first line says who, when, the file's name and, with several pictures,
which one of them (`1 of 3`), and at the right its size: `whole picture` where
the whole is made smaller to fit, `full width` (below), else `actual size`. In a
narrow window the size goes first, then `coarse: no graphics in this terminal`
(which shows where only half-blocks are drawn) is cut to `coarse`, then the
time, then the author, and the name is cut.

The picture is fetched at its own size, under the same rules as a
preview, unless the room keeps it at that size (no larger than 800 by 480
pixels). One such copy is kept, at most 96 MiB, only while it is shown; it is
let go when you close the view, go to the text or go to another picture. It
takes its turn after a preview of the room that is being fetched, and the room
fetches no other while the view shows a picture. While it is on its way the
view says `loading the preview…`; when it fails, `no preview: ` and why, and
`Enter` tries again.

On a picture that is on screen, `Enter` goes on to the full width of the
screen, then to actual size (one of its pixels to one of the screen), then back
to the whole. A size that would look about the same as the one before or after
it is left out, and a picture is never enlarged: one that fits at its actual
size has no `Enter`. Where the picture is then larger than the screen:

- `j`/`k` or `Down`/`Up` move two rows, `l`/`h` or `Right`/`Left` four columns;
- `Space`/`b` or `PgDn`/`PgUp` move a screenful less two rows;
- `g` goes to the top and `G` to the bottom;
- the mouse wheel, or a swipe on a trackpad, moves as the keys do.

The first line says at the right how far you are, such as
`actual size · 40% down, 0% across`, or in a narrow window `40%↓ 0%→`. While
there is something to move over, the mouse is apron-tui's, so your terminal
can't select then. With the mouse off before
you opened it, apron-tui does not take the wheel; a terminal that sends arrow
keys for the wheel then still moves the picture. On the whole picture, on one
that fits and in the text, the mouse stays with your terminal. Clicks and taps
do nothing on a picture. On a narrow screen, such as a phone's, the status bar
leaves out the guest mark, the server's name and then `live`, as far as it takes
to name the keys that move and `Enter`; it keeps them where the connection is
not simply live, such as while reconnecting, and where those keys would not fit
even so: under 41 columns the bar of a picture at full width that moves shows at
most `q close`. The unsent count, `dnd`, a pause and a notice always stay, so
the keys may not be named beside them. When you close the view from a picture
that moves, what is left of a swipe is dropped, so that it does not move the
selection in the room.

A resize keeps the size and the place as far as the screen allows, and so does
`p` to the text and back. `Tab`, opening the view again, and another picture
start whole.

The view goes back to the text, saying nothing, when:

- the message is deleted, or is no longer loaded;
- the file is removed from the message, or its address changes;
- the message's room is no longer the one you are in;
- you sign out, the connection ends for good, or it is signed in anew or as
  another account;
- pictures can no longer be shown.

It also does when the server stops listing the address of a picture that is
still loading or has failed; one already on screen stays.

### Rooms named in text

Where a message or notice writes `#<room_id>` for a room or thread in your
sidebar, on the same server, it is drawn in cyan as `#` and the room's title,
in place of the ID: `#Operations`. So is a room or thread you are not in once
the server has named it (below). The title is cut at 24 columns, the `#` not
counted, and wraps like other text. Without color it is underlined, in ASCII
mode too. A lock or a muted mark at its start is not shown.

The ID is drawn as written instead, when the room has no title, when the title
is the same as the ID, when it starts with `~` or has a `#` or `@` anywhere
(`C# help`; a `♯` counts as a `#`), or when another room of that server's
sidebar has a title or ID that looks the same. So are two rooms of the sidebar,
or two you are not in, whose titles look the same once cut. Punctuation at the
end of a title doesn't tell it apart: beside a room `General`, one titled
`General.` is drawn by its ID, and `Help!` and `Help?` both are; a letter drawn
like such a mark counts as one. Of a room in the sidebar and one you are not
in, only the one you are not in is drawn by its ID, except for a sidebar room
whose title reads as the other's ID (below). Only titles and IDs are compared,
not the name a private room without a title gets from its people.

A room you are not in is known once a list of rooms or threads not joined has
named it, or the server has answered for its ID. apron-tui asks for the rooms
at `Ctrl+K`, and at a `/join` with a name it does not find; it asks for threads
only at `Ctrl+K`, and only for those of the room in view (from a thread, of its
room).

An ID that no list has named is asked about on its own, with no key press, when
a message or notice on screen writes it (the folded rest of a message too).
Asking never joins. It is not asked about from code, a web address, the quote
above a reply, what you are typing, a command's row, one of apron-tui's own
notices, or a message of yours that is not sent yet or that the server has not
sent back. Nothing is asked on a server without rooms, or one that refused the
list of your rooms. Each connection asks about an ID once (again only when you
become another account on it), 4 at a time, the topmost first, and 64 in all;
of one message's text only the first 8 different IDs, counting those already
known and those in your sidebar; and no ID longer than 256 bytes. The ID is as
written until the answer, and stays so when the server does not know the room,
you cannot see it, or no answer comes in 30 seconds, with nothing said. It asks
no more until the next connection when the server says to slow down, refuses
such a question as unsupported or denied, or answers about another room; and no
more until you sign in again or restart apron-tui when two connections in a row
end on a message too large to read that may have been such an answer, with no
such question answered in between.

`Enter` on [a link to a room not known](#apron-links) asks about its ID again,
whatever was asked before and also when apron-tui asks no more by itself, but
not while a [wait the server asked for](#apron-links) runs. It is not one of
the 64, and the ID can be up to 4,096 bytes long. When the server answers it by
saying to slow down, refuses it as unsupported or denied, or answers about
another room, apron-tui asks no more by itself either until the next
connection.

What the lists and these answers name is remembered: the last list of rooms,
the last list of a room's threads, and up to 500 rooms of earlier lists and
answers, until you quit apron-tui, sign out or sign in as another account, your
session closes or a new one takes its place, or the server stops having rooms.
A list that no longer names a room does not take its title away, so a room
deleted or made private since may show its last title until then. When a thread
you know and have not joined is renamed while you are connected, the server
tells the members of its room, unless the thread is private, and the new title
shows at once; a title taken away leaves the ID alone. The other renames show
once a new list names the room: one made while you were disconnected, and one
of a room you are not in, of a thread in such a room, or of a private thread.
`Ctrl+K` and `/join` with a title go by the last list, so they have the old
title until the next one. A room you joined and left again is as written until
a list names it again, or it is asked about, if it was not yet on this
connection. The title of a room not joined is also left out when it looks the
same as a title or ID of a room in your sidebar, or of another one known. A
room in your sidebar whose title looks the same as the ID of a known room you
have not joined is drawn by its own ID as long as that room is known.

A room that is not known, and any other `#word`, is drawn as written. So is a
`#` right after a letter from A to Z or a digit (`tag#ops`), an ID with more of
an ID after it (`#ops.x`), an ID with a mention, a role or an unmentioned
look-alike `@id` in it (`#ops.@bob`), and an ID that holds anything but letters
from A to Z, digits and `_ . + @ : -`, or that starts or ends with one of these
signs other than `_`. So are the tokens in code, web addresses, the quote above
a reply and the `v` view.

`y` copies the ID as the message writes it, never the title. The `v` view,
code, a reply's quote, the reply bar and the text an edit loads show the ID
too. The title of a room in your sidebar follows when the room is renamed.
[`o`](#the-links-of-a-message-o) lists each `#room_id` drawn this way.

### Viewing a message as text

`v` on a selected message, notice or deleted message with no picture to show,
or `Read as plain text` in its [menu](#the-message-menu), shows it alone and
whole
(a folded message too), as the pane draws it but with no gutter or frame, from
the first column, so that your terminal's own selection copies the text and
nothing else. An Apron link has its address there, not its
[short label](#apron-links), and a room its `#<room_id>`, not its
[title](#rooms-named-in-text). The first line is the author with the day and
time (`Bob  Today 14:02`). Where `v` shows [the
picture](#the-picture-over-the-whole-screen) first, `p` there shows this text.

A card, a [shared file](#shared-files)'s or [another](#other-cards), is
wrapped there instead of cut to a row, without `o: link`, since `o` does
nothing in this view, and without a `p` hint, which the status bar has
instead; `uploading…` stays. A name over 64 cells and a description over 1024
are still cut.

Characters that apron-tui removes from a message's text to keep your terminal
safe show as placeholders in reverse video, `⟨U+202E⟩` and `⟨ESC⟩` (ASCII
`<U+202E>`), so a message that hides something can be told; names, the reply
quote, the cards and an `[append]` label show without them.

Under the message is who reacted, `🎉 bob, sam · 👀 carol`. It follows edits,
deletes, reactions and renames while open, and keeps the last copy if the
message is dropped meanwhile. `j`/`k`, `Space`/`b`, `g` and `G` scroll it;
`p` shows the message's
[pictures](#the-picture-over-the-whole-screen) where it has any. `Esc`, `q` or
`v` closes it. `v` does nothing on an unsent message or on a row
about the room (a gap, earlier messages, a failure).

### Copying a message: `y`

In selection mode, `y` or `c` puts the selected message's or notice's text on
your clipboard, as the pane draws it: without the author, the time, the reply
quote, the cards, an `[append]` label, `(edited)` or the reactions. A folded
message is copied whole. Only the text's own line breaks count: a line the
pane wraps is one line. An Apron link that the pane draws as a [short
label](#apron-links) is copied as its address, and a room drawn by its
[title](#rooms-named-in-text) as `#<room_id>`.

The marks drawn around code are left out (the ` ``` ` lines of a code block
and the backticks of inline code), and so is the `␛` drawn where an escape
sequence was removed. Inside a web address both stay, so that an address the
pane shows broken up is not copied as a whole one. The other marks are copied
as drawn: bullets and numbers, `#`, a quote's `│`, `~~`, `<url>`, `[suspicious
link]` and `[image: …]`. A table is one line per row, the cells separated by
the pane's `│` with no padding. A mention is `@<user_id>` alone, and tabs are
spaces. A message that the pane shows as written, not as markdown (one sent as
plain text, one over 8 KiB, or one with a very large table), is copied as
written, with its marks and ` ``` ` lines.

On a message of yours that is not sent yet, or was just sent and is not back
from the server (and on a command's line, or an edit that is being saved), `y`
copies the text as you typed it, markdown marks included. `v` does not open on
these rows, nor on a delete's or a move's row at the bottom of the room, so
what `y` says there does not name it: only `copied`, or `too large to copy`.

More than one line asks first in the status bar, `copy 3 lines? y/N`, because
text pasted into a shell runs line by line. The question ignores keys for its
first half second, so that a quick `yy` doesn't answer it (`Ctrl+C` says no at
once); then `y` copies the text as it was when you first pressed `y`, and any
other key says `not copied`. Text over 100 KiB is not copied (`too large to
copy; press v`, or `too large to copy; Enter, then Read as plain text` where
`v` would show the picture). A
deleted message can't be copied, and a row with no text says `no text to copy`.
On a gap, earlier-messages or failure row `y` does nothing.

apron-tui copies through the terminal (OSC 52) and can't tell whether it
arrived, so it says `copied — if nothing was copied, press v` (in a narrow
window, `copied — no paste? press v`). If nothing was copied, press `v` and
select the text there with your terminal. Where `v` would show the
[picture](#the-picture-over-the-whole-screen), it says `copied — if nothing
was copied, press Enter, then Read as plain text` (narrow: `copied — no paste?
try Enter`). It says only `copied` when `v` would not open on the message any
more: it is gone or deleted, or you left its room, by the time you answer the
question. In tmux, set `set -g set-clipboard on` in
`~/.tmux.conf`. To copy one web address from a message, use
[`o`](#the-links-of-a-message-o).

### Terminal links

A web address drawn in a message (also in a thread, a server's notice, a
command's answer and your unsent messages), or listed in the [`o`
view](#the-links-of-a-message-o), is a terminal link (OSC 8) to the whole
address, also where it wraps over rows: rex and other terminals that know
such links open it with a `⌘`-click or a tap. Nothing looks different; a
terminal may underline one under the pointer. In `text <url>` only the address
is a link.

Only an `http` or `https` address that `Enter` in the `o` view may open in a
browser is one, whether or not this machine has a browser. An address is no
link in the cases below. `o` still lists one in a message's own text, except on
an unsent message, where `o` does nothing:

- while any of it is scrolled out of the pane or the `o` view, folded away, or
  covered by a popup (so one too tall for the view never is);
- when it is drawn right beside another one, with nothing between them or only
  punctuation such as `-`, `.` or `:`, as the two read as one address. A
  bracket (other than `<`) or a quote right before the second one leaves it its
  link; a space between them leaves both theirs;
- when other text stands against it that could read as part of it, as in
  `<https://good.example>.evil.example` or `good.example/?u=` right before
  `<https://evil.example>`:
  - right before it, an ASCII letter or digit or one of
    `/ ? # = & @ % - . _ ~ +` (a `<` between them changes nothing). So a
    struck-out address, drawn as `~~https://good.example~~`, has none;
  - right after it, an ASCII letter or digit or one of `/ ? # = & @ %`, also
    past punctuation such as a dot.

  A final `.` or `-`, brackets, quotes, a colon before it, a space, a new line
  or other non-ASCII text beside it change nothing;
- when it is longer than 2,048 bytes, or when the screen is already full of
  long links, as a table of several very long addresses side by side can make
  it: from the top down, an address that no longer fits is text only, and a
  shorter one below it may still be a link;
- when it is a `[suspicious link]`, another kind of address (`file:`,
  `mailto:`), or anything on `link.apron.chat`;
- in the `v` view, code, a reply's quote, the status bar, the server panel,
  `tail` or sign-in.

For the text beside an address, a character that takes no room on screen (a
zero-width space) counts as nothing, one with a mark on it (an accent) as the
character alone, and a full-width form (`＝`, `．`) or one of the dots `。`, `｡`
and `․` as the ASCII character it looks like.

`terminal_links = false` in [config.toml](CONFIGURATION.md#settings) writes
none.

### Copying a link

`Copy link to message` in a message's [menu](#the-message-menu) puts an [Apron
link](#apron-links) on your clipboard: a link to the selected message, in the
room or thread in view, and the bar says `copied a link to this message`. In
the [sidebar cursor](#the-sidebar-cursor) `c` links to the room or thread
under the `▶` (`copied a link to #ops`), and on a server's heading to the
server itself. apron-tui does not follow a link to a server alone: it says
`that link names no room`.

On your own row that is about a message that has an ID (just sent, an edit, a
delete, a move, a reaction), the menu's row links to that message, in its own
room: also when that room has left your sidebar, and when the message has moved
since. If apron-tui was not told of the move, the link names the room it was in
before. On an unsent message it says `not sent yet: no link`. A command's line,
a notice and the rows about the room have no such row in their menu. A failed
row that `Enter` [tries again](#enter-on-a-failed-row) at once opens no menu:
where it is an edit, a delete, a move or a reaction, copy the link from the
message itself, in the room the message is in now (you may have to load it
first). `Copy link to message` works in every connection state, and sends the
server nothing.

A link looks like
`https://link.apron.chat/#server=wss://chat.example/ws&room=general&message=…`.
It holds the server's address and never a token. If the address has a query
(`?…`), which may hold a secret, the link leaves it out and the bar says
`copied a link to #ops, without the address's ?…`: whoever needs the query
must get it from you another way.

apron-tui copies through the terminal (OSC 52) and can't tell whether it
arrived, and the link is not shown: paste it to check. In tmux, set
`set -g set-clipboard on`. A link over 100 KiB is not copied.

### The links of a message: `o`

`o` on a selected message or notice lists its links, each as a line with its
host (such as `github.com`) and then the whole address from the first column,
with nothing in front of it, so that a drag selects exactly the address. A web
address there that is a [terminal link](#terminal-links) opens with a `⌘`-click
or a tap too. The host line of the selected link is in reverse video.

It lists the web addresses in the message's text, also those in code, and each
[`#room_id` drawn as a room](#rooms-named-in-text) (not one in code or in the
quote above a reply), each once and in the order they are drawn, then the
address of each [card](#shared-files), a shared file's or [another
embed](#other-cards)'s, with its title, if it was given one, on the host line.
A link that isn't a web address says `not a web link`, except an [Apron
link](#apron-links), and one with a user name in it
(`https://chat.example@evil.example/`) is marked `[suspicious link]`. In an
address that isn't a web address, what your terminal can't draw as sent (flags,
joined emoji, some Hindi or Thai letters) may show as `%F0%9F…`: it is copied
that way too. Email addresses, the quoted message's links, files still
uploading, the address of a text still being written (`[append]`), a `www.`
address used as another link's text and an address on the line that opens a
code block are not listed. With nothing to list, the bar says `no links in this
message`.

A `#room_id` is listed with the [Apron link](#apron-links) to the room as its
address, the form `c` copies, without the server address's `?…`. Its host line
is the title, then `not joined` for a room you are not in, then the ID, dim:
`#Operations · not joined · #r_82`. The title is cut at 24 columns, more in a
narrow window so that `not joined` stays, and the ID is left out where it does
not fit whole; the address below holds it. A room drawn by its ID has the ID
first and its title, if it has one, dim at the end: `#r_82 · not joined ·
#~ops`. The line names no server and no thread's room. `Enter` on it
does what it does on that Apron link, on the message's own server: it goes to a
room you are in, opens one you are not in [to
read](#reading-without-joining), asking the server first about one that is not
[known](#rooms-named-in-text), and else [says why](#apron-links) it did not,
most often with the address copied. It never joins. A link in the text with the
same address to the same room is one entry with it.

`o` does nothing on your unsent or just-sent messages, on a command's line, or
on rows about the room. The list stays as it was when you opened it.

| Key | What it does |
|---|---|
| `j`/`k`, the arrows | The next or previous link |
| `g`/`G` | The first or last link |
| `Space`/`b`, `PgDn`/`PgUp` | Scroll a page |
| `Enter` | Copy the address, and open it with [`$BROWSER`](#the-browser-variable) or in a browser if one is here; on an [Apron link](#apron-links) or a `#room_id`, go to its room if you are in it, or open it to read |
| `y`, `c` | Copy the address |
| `Esc`, `q`, `o` | Close |

The line above the status bar says what `Enter` does on the selected link:
`Enter goes to the room` (also when that room is already [open to
read](#apron-links)), `Enter opens it to read`, `Enter opens it in a browser`
or `Enter copies it`. If it then can't, as while a server asks to wait, the
status bar says why once you press it. While the bar asks a question the line
is blank: `Enter` answers the question.

Without `$BROWSER` (below), `Enter` starts a browser only when one is on the
machine apron-tui runs on: on a Mac outside SSH, or with a display (`DISPLAY`
or `WAYLAND_DISPLAY`). On a headless server, such as a Raspberry Pi over SSH,
it only copies. Both `$BROWSER` and the local browser only ever get `http` and
`https` addresses; a `[suspicious link]`, any other kind of address and
anything on `link.apron.chat` (which may hold a sign-in token) never reach
them. Holding `Enter` opens one page: a second `Enter` on the same link within
a second does nothing.

An address that holds characters a shell acts on, such as `$`, `(`, `&` or a
quote, has a line under it saying so: paste it into a browser, not a shell.
For an address that apron-tui never opens (a `[suspicious link]`, one that
isn't a web address, anything on `link.apron.chat`), the line only says not to
paste it into a shell.

The bar says `copied — if nothing was copied, select it here` (in a narrow
window, `copied — no paste? select it`), `copied, and opened in a browser`, or
`copied; could not start a browser`. apron-tui can't tell whether the copy
arrived: if nothing did, select the address with your terminal; the mouse is
yours while the list is open. Nor can it tell whether a browser it started
showed the page: if none opens, paste the address into a browser yourself. An
address over 100 KiB is not copied. In tmux, set `set -g set-clipboard on`.

#### The `BROWSER` variable

When `BROWSER` is set (to more than spaces) in the environment apron-tui
starts in, `Enter` runs it instead of a local browser, also on a headless
server; it never starts the local one too, and not in its place when it fails.
It is one command, with arguments if you like, split at spaces, and the address
is added last: `BROWSER='rex open'`. No shell reads it, so `~`, `$HOME`,
`NAME=value` and `&` are taken as written. Quotes and `%s` are not supported,
and a colon-separated list is read as one program's name, which can't be
started. A terminal browser such as `w3m` or `lynx` does not work: the program
gets no terminal.

rex (1.0.0 and later) sets `BROWSER=rex-open` in new terminals on a Linux
server, so a link you open on a Raspberry Pi comes up on the device you are
looking from. It leaves a `BROWSER` that is already set as it is, and sets none
with `REX_BROWSER=off` in the server's environment. rex does not set it on a
Mac: if you view an apron-tui that runs on a Mac from another device, set
`BROWSER='rex open'` there, or `Enter` opens the page on the Mac.

The bar says `copied, and started $BROWSER`, `copied; could not start
$BROWSER`, or, for a value with quotes or `%s`, `copied; $BROWSER can't hold
quotes or %s` (in a narrow window `copied; $BROWSER: no quotes or %s`). If the
program ends within 15 seconds with a failure, the bar says `$BROWSER failed
(exit 3): the page may not have opened` (in a narrow window `$BROWSER failed
(exit 3)`; without the number when a signal ended it), also when you have
closed the list. It does not say so during a sign-in, whose result it shows
instead, or beside a question in the bar that leaves no room for it. Quitting
apron-tui does not end the program.

Signing in does not run `BROWSER`: it starts the system's opener or nothing.
On Linux that opener, `xdg-open`, may read `BROWSER` itself where it finds no
desktop environment.

### Apron links

An Apron link points into an Apron chat server: to a room, a message in one, a
person or the server itself, or it is an invite. It is written
`https://link.apron.chat/#server=…&room=…` or `apron:?room=…`.

In a message, a link to a room or thread you have joined, on any server in your
list, or to a message there, is drawn as a short label instead of its address:

| The label | For |
|---|---|
| `↗ #ops`, `↗ 🔒 Ada, Bob` | a room, named as in the sidebar |
| `↗ #ops › Friday's deploy` | a thread, after its room |
| `↗ Message in #ops` | a message, whether or not it is loaded |
| `↗ #ops on North Club` | a room on another server than the message's |

In ASCII mode `link:` stands for the arrow. Each name is cut at 24 cells. Where
two rooms or threads would look alike, the ID follows in parentheses, `↗
#deploys (deploys-2)`; where two servers have one name, the host follows, `on
Example Chat (chat.example)`, and its path too when the hosts are the same, `on
Example Chat (chat.example/two)`. The host also follows a server's title that
contains the host of another server in your list, also spelled with its own
letters (`bücher.example` for `xn--bcher-kva.example`), or that has an opening
parenthesis, so that a server can't pass for another by its title: `on
chat.example (evil.example)`. Names that differ only after the cut are not told
apart: `o` shows the address. A link's own text stays before the label, `text
<↗ #ops>`. The label is also in the quote above a reply and in the bar while
you write one. It is only drawing: `o` lists the address, and `y` and `v` show
it, as do code, `tail` and the text of an edit.

A link keeps its address when it does not lead to a room you have joined, even
where `Enter` in the `o` list would open that room to read:

- a room you are not in, or a server not in your list or signed out;
- a link with a token, one that can't be read, or one whose host is not written
  as it is shown.

It also keeps it:

- as a bare `apron:?…` in running text;
- right after an escape sequence that apron-tui removed from the text (it shows
  as `␛`), where the address is plain text;
- when it leads to one of two rooms, or to a room on one of two servers, that
  still look alike;
- in the quote and the reply bar of a message over 1024 bytes, of which only
  the front is read: a link cut there could name another room. The message
  itself has its labels;
- in the row of a command that waits, in the title that `t` takes from a
  message, in a server's description and welcome text, and in apron-tui's own
  notes.

A label follows a rename, a join or a leave at once.

In the `o` list, `Enter` follows an Apron link that names a room you are in,
or one you are not in. Its host line there
says `Apron link`, then `not joined` for a [known room](#rooms-named-in-text)
you are not in, then where it leads, such as `#ops, a message` (with ` in
<server>` when that is not the message's own server; in a narrow window the
room's name is cut before the server's), `other.example/ws, not one of your
servers`, `invite or sign-in link`, `names no room` or `can't be read`. A room
you are not in is named by its ID, here, where a message draws it [by its
ID](#rooms-named-in-text), unless its title is the same as the ID but for
upper and lower case: `#r_82`, `🔒 r_82` for a private room, `#ops › t9` for a
thread. While a room is [open to read](#reading-without-joining), the line
keeps the name its sidebar row has, title included. (An address on
`link.apron.chat` written any other way, say with `http` or a port, shows its
host as a web address does, but is only copied, never opened in a browser.)

The server a link names is the one in your list with exactly that address.
When there is none, and the link's address has no query (a copied link leaves it
out), it is one whose address is the same but for a query: of several, the
server the message is on, else the first that has the room in your sidebar, else
the first.

`Enter` goes there when it leads to a room you are in, on any server in your
list: the list closes and the room is in view with a message selected, and
nothing is copied (`y` still copies). The hint then says `Enter go`. A link to
the room you are looking at only closes the list, and the bar says `already in
#ops`, unless the link names a message. A link that names a message selects it
once it is loaded; older messages are not fetched to find it, and the bar says
`that message is not loaded`. Your next key, a paste, a click or the wheel stops
that wait, except `Enter` on a `history unavailable` row or its notice, in a
room open to read (below), and an `Enter`, `Esc` or tap meant for a [refusal's
box](#when-the-server-refuses). After an `Enter` that went to a room or opened
one, each further `Enter` within a second of the one before does nothing, so
holding the key is safe; any other key, a paste, a click or the wheel ends that
at once.

`Enter` on a link to a room or thread you have not joined, on a server that is
connected and has rooms, closes the list and opens it [to
read](#reading-without-joining), with a message selected, without joining it
or copying anything. The hint says `Enter read`. A link that
names a message selects it once it is loaded; older messages are not fetched to
find it, and when a read ends without it the bar says `that message is not
loaded`. If the read fails, the bar says why instead, and `Enter` on the
`history unavailable` row tries again and still looks for the message;
`/refresh` reads the room again without looking for it. From a
room open to read, a link to another such room opens that one in its place;
`Ctrl+K` `Enter` goes back to the room you were in before the first of them. A
link to the room already open reads it again, as `/refresh` does, but a message
that is loaded is only selected, and for a `message` that is no message ID the
bar only says `that message is not loaded`. A title changed while the list was
open shows in the room, not in the list.

When the room is not [known](#rooms-named-in-text), `Enter` first asks the
link's server about that one ID: the list stays, the bar says `asking about
#r_82…`, and the room opens to read at the answer. Nothing is joined or copied.
Any other key, a paste, a click or the wheel cancels, and nothing opens later
(an `Enter` on the same link changes nothing); `Enter` then asks again. When
the room can't be opened the list stays and the bar says why, with nothing
copied (`y` copies the address). When what ends the question, such as a lost
connection, also ends a `/join` that was still looking for its room, the bar
says only what became of the `/join`. An `Enter` within a second of the one
before does nothing, so wait a second before you try again:

| The bar says, after `can't open #r_82: ` | What to do |
|---|---|
| the server's own words, such as `Unknown room "r_82"` | The ID may be wrong, or the room is not yours to see |
| `the server doesn't list it` | The same |
| `no answer · Enter tries again`, `the server's answer can't be read · Enter tries again`, `too busy · Enter tries again` | Press `Enter` again |
| `you are in it, but it is not listed yet` | Wait, or look with `Ctrl+K` |
| `its ID is too long` | Nothing: an ID over 4,096 bytes is not asked about |
| `the connection was lost`, `<server> is not signed in` | Reconnect or sign in, then open the link again |
| `you are signed in as another account now` | Press `Enter` again once the server's rooms are loaded: it asks as this account |
| `<server> has no rooms` | Nothing: that server has no rooms to go to |

A server that asks apron-tui to slow down gets `the server asks to wait 30s`
in the bar; until that time is over `Enter` on a link to any room not known on
that server says the time left and asks nothing.

On every other Apron link `Enter` copies the address and says why it did not
go:

| The bar says, after `copied; ` | What to do |
|---|---|
| `an invite or sign-in link is not followed here` | A link with a token is only ever copied |
| `not one of your servers: /add-server …` | Add the server with that command; where its address ends in `?…`, type what the link's `server` has there |
| `<server> is not signed in`, `is still loading its rooms`, `is not connected` | Sign in or wait |
| `<server> has no rooms` | Nothing: that server has no rooms to go to |
| `that link names no room`, `that link can't be read` | Nothing |

A room is known once a list of rooms or threads not joined has named it, or
the server has answered for its ID, when a message writes it as `#room_id` or
you press `Enter` on a link to it. Once it is known, `Enter` opens it to read
with no question.

In a narrow window the bar says only `not followed: an invite or sign-in
link` or `not one of your servers` for the first two, and cuts with `…` what
still has no room.

A link never joins a room, connects to a server or signs you in.

#### The quote under a link to a message

Under a message or server notice that links to a message apron-tui holds,
two dim rows quote it:

```text
↗ #ops · Bob · Sat Dec 19 13:31
  error rate was 2.4% at 14:20, back to normal by 15:00
```

The first row names the room (a thread after its room), the author and when the
message was sent: the time alone for one of today, the date too for another day,
the year for another year. The second is its first line that has text, with `…`
when there is more (`…` alone when the message starts with over a thousand blank
characters); a message without text shows its files and other embeds, such as
`[upload: error-rates.png]` or `[image: cat.png]`, and one with neither has the
first row alone. In ASCII mode `^` stands for the arrow.

In a narrow window the first row drops the thread's room, then cuts the room's
name, the author's name and the author's ID, in that order, the ID to its first
character and `…`. An ID after the room's name stays whole. Where either name
has an ID, the time may be cut too.

The quote stands in the column of the gutter `▏`, where no message's text can
write, so text that looks like a quote stays behind the gutter. A name that
starts with `↗` or `↪`, or with `^` or `>` and a space, or that is only `^` or
`>`, would make its header read as a quote, so its ID always follows it. In a
narrow window such a header loses the end of the name, then the time, before the
ID.

In the first row alone, an ID also follows an author's name or a room's or
thread's title that holds the dot between the row's parts (` · `, in ASCII mode
` - `): `Lars · 23:10 (@mallory)` is one name, not Lars and a time. One also
follows an author's name of more than 24 cells, which the row cuts. Another dot,
such as `•`, adds no ID, nor does a shorter name that a narrow window cuts.

The first three messages a text links to are quoted, one linked twice once. A
quote follows an edit of its message and goes when the message is deleted.
There is none:

- where the link has no label (see above), or its `message` is no message ID;
- for a message apron-tui does not hold: nothing is asked of the server and no
  history is loaded for a quote, so it may appear once you have been in that
  room;
- for a deleted message, one that was moved to another room, one older than
  the loaded part of a thread just opened, or one in a room still loading;
- under your own rows that are not yet messages, a command's row and
  apron-tui's own notes;
- inside a quote or a reply's quote, in `v`, `y`, `o` and `tail`.

A quote's addresses are no links, `o` lists those of the message itself, and a
click or tap on a quote does what one on the message's text does. Signing out,
or another account, drops the quotes.

## Writing

### Typing and sending

Type in the input at the bottom and `Enter` sends to the room in view.
`Ctrl+J` (or `Shift+Enter` and `Alt+Enter`, where the terminal sends them)
starts a new line (not in a thread's title: see [A thread from a
message](#a-thread-from-a-message-t)); the input grows with its text up to a
third of the screen, and then the rule above it says how many lines are out of
view (`↑ 5 more`); on a screen of 4 to 7 rows, which has no rule, the input
shows one line, and the status bar says how many are out of view at its right,
where the key hint goes ([Layouts by width](#layouts-by-width) says what keeps
its place there). `←`/`→` move in the text, `↑`/`↓` move between the rows on
screen, and `Backspace` (or `Ctrl+H`) deletes ([Deleting and
undo](#deleting-and-undo) has the other deletions); at the start of the text it
takes off the last [attached file](#attaching-a-file-drop-or-paste).

A long line breaks between words, where the same text would break in a message
(after a hyphen too), except around tabs and a few rare characters, most of
them invisible; a word wider than a row is split. Spaces at a break stay at the
end of their row, and those that do not fit are not shown. `↑` and `↓` keep the
column over shorter rows while you press only them; any other key, a paste, a
click or the wheel, or a new terminal width starts from the cursor's column
again. In a draft that holds text, `↑` stays on the first row, and `↓` on the
last. In an empty input `↓` does nothing, and `↑` goes to the messages, or
edits your newest one with `up_edits_last` in
[Settings](CONFIGURATION.md#settings).

Further moves and deletions, for the input only:

| Key | What it does |
|---|---|
| `Ctrl+A`, `Ctrl+E` | Start, end of the line you typed, however many rows it takes |
| `Home`, `End` | Start, end of the row on screen. Where the line goes on in the next row, `End` stops at the last character shown on the row, not after it (after it, if the row has room and an invisible character ends it) |
| `Alt+←`, `Ctrl+←`, `Alt+B` | A word left |
| `Alt+→`, `Ctrl+→`, `Alt+F` | A word right |
| `Ctrl+W` | Deletes the spaces and line breaks before the cursor, then back to the next one. At the start of a line it joins the line above and takes its last word |
| `Alt+Backspace` | Deletes back to where a word left would go |
| `Delete` | Deletes the character after the cursor; at the end of a line, the line break |

A word is a run of letters and digits: punctuation, `_` and emoji are between
words. Not every terminal sends `Home`, `End`, the `Ctrl` arrows or a key with
`Alt` (`Alt+←`, `Alt+→`, `Alt+B`, `Alt+F`, `Alt+Backspace`):
[KEYS.md](KEYS.md#keys-that-something-else-takes) says what takes them, and
which key does the same, if one does. `←` and `→` always work, a character at
a time, and `Ctrl+W` deletes a word. In screen, `Ctrl+A` is screen's own key:
press `Ctrl+A` then `a`. With a completion list open, a key that moves closes
it, but for `↑` and `↓`, which move its choice; `Ctrl+W`, `Alt+Backspace` and
`Delete` leave it to follow the text.

### Deleting and undo

| Key | What it does |
|---|---|
| `Ctrl+K` | Deletes from the cursor to the end of the line you typed. At the end of a line with more lines under it, nothing |
| `Ctrl+U` | Deletes from the start of the line you typed to the cursor. At a line's start, nothing |
| `Ctrl+Y` | Puts back what was deleted |
| `Ctrl+Z` | Undoes the last change of the text |

With no text after the cursor, `Ctrl+K` opens the room switcher instead, as
`Ctrl+O` does. After it deleted, the status bar says `deleted to the end ·
Ctrl+Y puts it back` (`Ctrl+Y puts it back` in a narrow window), and a
`Ctrl+K` within a second does nothing, so that the key held down opens no
switcher.

To clear a draft of several lines, go to its end and press `Ctrl+U`, then
`Backspace` to join the line above, and so on; `Ctrl+Z` brings the text back,
and `Ctrl+Y` the last deletion.

`Ctrl+Y` inserts what `Ctrl+K`, `Ctrl+U`, `Ctrl+W` or `Alt+Backspace` deleted
last (not `Backspace` or `Delete`). Deletions one after another, with the
cursor and text left as they are between them, are put back as one. It can be
pressed again and again, one for every text, and in any room, until apron-tui
quits. It inserts as a paste does, without a paste's question: a title takes
one line. It also holds a text from [your
editor](#writing-in-your-editor) that could not go back in.

`Ctrl+Z` takes back one step: a word typed with the spaces after it, a run of
`Backspace` or of `Delete`, or one paste, deletion, list choice, text back
from your editor or message taken from [the input
history](#commands-and-completion). Each draft, edit,
title and command line has its own steps (the last 200), which stay with it
while you are in another room and go when it is sent, run or cancelled. It
never brings back what was sent, dropped or cancelled, and it stops where the
text was replaced or joined by something else: `e` on an unsent message or a
failed save, a refused command put back, a line that a sign-in or `/join`
took out, two drafts joined. There is no redo.

Outside the input `Ctrl+U`, `Ctrl+Y` and `Ctrl+Z` do nothing, and `Ctrl+K`
opens the room switcher, as `Ctrl+O` does. `Alt` with one of these four
keys, where `Alt` is `Esc` and then the key and the `Esc` stays in the input,
does nothing.

Right after you [attach files](#attaching-a-file-drop-or-paste), while the
text is as it was, `Ctrl+Z` takes off those of the last paste and puts the
paste in the text; the next `Ctrl+Z` takes that back. While a paste is still
looked at or waits, it ends the newest one instead. After any change of the
text, once you have been in another room, after `Backspace` took a file off,
and in a command, it leaves the files alone.

Each room keeps its own draft, with its attached files, while apron-tui runs.

### Writing in your editor

`Ctrl+X` then `Ctrl+E` opens the text of the input in your editor
(`$VISUAL`, else `$EDITOR`, else `vi`); `Ctrl+G` does the same, where it
arrives ([KEYS.md](KEYS.md#keys-that-something-else-takes)). It works on a
draft, a reply, an edit, a thread's title and the command line, an empty one
too. After `Ctrl+X` the status bar says `Ctrl+X · then Ctrl+E for your editor`
(`Ctrl+E: editor` in a narrow window). The wait ends after 10 seconds, or at
any other key, a paste, a click or the wheel, each of which does what it always
does. A second `Ctrl+X` starts the wait again, and `Esc` only ends it; so does
the `Esc` of an `Alt` key without a use, whose key alone then does its work.

Save and quit, and what you saved is in the input, the cursor at its end.
Nothing is sent: press `Enter` for that (within a second of the editor's
end it does nothing, so that an `Enter` meant for the editor sends nothing).
`Ctrl+Z` takes the change back. The text is cleaned as a paste is (a tab is a
space, but in an edit), one line break at its end is dropped, a title becomes
one line, and no question is asked, however many lines. Quit without saving,
and nothing changes. An editor that exits with an error still gives back a
changed text, and the bar says so (macOS's `vi` does after a mistyped command).

An editor that opens a window must wait for you: `VISUAL="code -w"`.

The text goes back only where it came from. If that is not in the input any
more (you moved to another room, it was sent or cancelled, the room went), or
a yes/no question is open, what is there stays, and `Ctrl+Y` puts your text
in; the bar says so, after the question's answer, and after the words of an
upload that failed or was cancelled. An emptied file then changes nothing, and
`Ctrl+Y` keeps what it held.

A text over the input's limit, or a file that can't be read, stays in its
file, and apron-tui prints the path when you quit. It does the same with a
changed text where you quit, or a `SIGTERM` ends apron-tui, before the text is
in the input or the bar has said where it is. Where `draft.md` is gone and
other files are in its folder, the folder stays, and its path is printed.

While the editor is open, the text is on disk: in `draft.md`, readable only by
you, in a new folder of its own under the system's folder for temporary files
(`$TMPDIR`). The folder goes when the text has been taken. It stays until you
quit where the editor ended well with the file unchanged (it may still be
open in a window). If you save there later, the text does not come back into
the input: the file is kept, and apron-tui prints its path when you quit. If
apron-tui is killed or its terminal closes, each folder still there, while the
editor is open or later, stays for the system to clear, and no path is
printed.

### Unsent messages

Until the server has your message, it is a dim row at the bottom of its room,
with what it waits for where a message has its time: `sending…`, `queued
(offline)` while the connection is down (it is sent when apron-tui is
connected again), `rate limited — sending again in 45s`, `waiting for the
message above`, `no reply yet`. If the server refuses it, the row turns red
and says why (`failed: …`), and the text stays. A refused move, deletion or
reaction has no row: a [box](#when-the-server-refuses) says so. With `queued —
it may have been posted already`, an earlier try got no answer, so the server
may have it: look at the room before you send its text again.

What waits behind another write says what it waits for: `waiting for your
unsent message`, `waiting for the move to #ops`, `… an edit`, `… a deletion`,
`… a reaction`, `… your command`, `… a new thread`, `… your /leave` (or
`/rename`, `/topic`, `/invite`, `/remove`), or `… an unsent message` for one
made as another user than you are now. `waiting for the message above` is only
for the row right under that message. A move, an edit, a deletion or a
reaction says what it is first, such as `deleting: waiting for …`, and with no
reply `moving to #ops: no reply yet`, `saving: no reply yet` or `deleting: no
reply yet`.

A [new thread](#starting-a-thread-thread) that has to wait has a row too, `↳
new thread: <title>`; that section says in which room. `d` discards it, and its
[menu](#the-message-menu) has `Copy text` and `Discard` alone; `e` does nothing
on it. The row goes once the thread is made, refused or given up, for example
when you sign in as another user, or when no answer came in time:
[Commands](#commands), at the ones that are dropped or fail, says when that is
and what the status bar says then. `↑`, below, passes over the row where
another unsent row failed or has no reply. With `up_edits_last` it passes over
it to a message it can edit; where there is none, it selects the newest row,
which may be the thread's.

`↑` in an empty input selects the newest of them (with `up_edits_last` in
[Settings](CONFIGURATION.md#settings), it puts that one's text back into the
input instead, unless one failed or has no reply: the status bar then says
`↑ retry or discard`); on the selected row, `Enter` [tries a failed one
again](#enter-on-a-failed-row) or opens its [menu](#the-message-menu), `d`
discards it, and `e` puts its text back into the input to change and send
again. The status bar says what `Enter` does there (`y`
[copies its text](#copying-a-message-y) too).

For a message with [attached files](#attaching-a-file-drop-or-paste), `e`
puts the text back and attaches the files again, opening each anew from its
path (one that is no picture asks again, as when you pasted it); a path that is
no longer found is said. With several files, those that can be sent attach and
the path of each other one goes in the text, after your text (`b.png: not
found, its path is in the text`, or `b.png and 2 more: …`), and a no to a
question puts only the paths of the files it names there. It is refused while
the input has a file already (`the input has a file already: send it or take it
off first`), and where the text with every path would not fit the input.
Where the server takes no files now, its address is not secure, or the
message's room is gone, the path goes in as text, after the message's own, and
the bar says why. But when the message has no text and the input holds a
command, `e` is refused there (`the input has a command: send it or clear it
first`) and the message stays.

After the server's session closed for good, `Enter` here and on a
`history unavailable` row sends nothing and the status bar says `<server> is
not signed in: nothing sent`.

The status bar counts them (`3 unsent · 1 failed`) and says `no reply` while
one has waited for the server for a few seconds; `failed` counts a [file that
could not be written](#sending-a-file-upload) too. A message the server took but
did not send back shows as `sent · it shows here when the room reloads`.

`Ctrl+C` with unsent messages asks in the status bar `quit and drop 2 unsent?
y/N`; a second `Ctrl+C` quits too, and the unsent messages are lost. It asks
too while a file is being written ([Sending a file](#sending-a-file-upload)).

### Pasting

A paste goes into the input and is never sent by itself: look it over and
press `Enter` (a paste that is only the paths of files
[attaches the files](#attaching-a-file-drop-or-paste)). A paste of more than 20
lines asks (except in a thread's title: see
[A thread from a message](#a-thread-from-a-message-t)) in the status bar `paste
21 lines as a code block? y/N`: `y` puts it in between two ` ``` ` lines, so it
shows line for line, in a fixed-width font (messages are Markdown, which would
turn `#` into headings, `*` into emphasis and drop indentation; tabs become
spaces either way); `n`, `Esc` or `Enter` put it in as it is.

Most terminals mark a paste (bracketed paste); where one does not, for example
a multiplexer whose outer terminal does not, apron-tui finds the paste by the
line breaks that arrive together with more text. One case it cannot tell from
typing: there, a paste of a single line that ends in a line break is sent, as
in a shell, unless it opened the command list (a strict start of a command's
name, such as `/se`): the line break then chooses a row, which runs some
commands at once (see [Completing a command](#completing-a-command-)) and
otherwise sends nothing.

### Attaching a file: drop or paste

Drop a file on the rex window, or paste its path, and the file goes with the
message you are writing. A picture shows at once, on a row right above the
input, under a reply's bar:

```text
▤ shot.png (2.1 MB)  ⌫ takes it off
› look at this
```

Type the text if you like, and press `Enter`: one message is posted with the
text as its caption (with its line breaks, mentions and the reply you have
waiting) and the file. No text is fine too. It does not ask first, except in a
[room you have not joined](#reading-without-joining): `join #ops and send
shot.png (2.1 MB)? y/N`. The message, its card, its progress and its failures
are as for [`/upload`](#sending-a-file-upload).

A PNG, JPEG, GIF or WebP attaches at once when its name ends so and its first
bytes say it is a picture, and so does a [HEIC photo](#heic-photos) that could
be made a JPEG. Any other file asks first, `attach report.pdf
(2.1 MB)? y/N` (for a symlink `attach shot.png (→ /home/ada/a.png, 2.1 MB)?
y/N`): `y` attaches it, any other key puts its path in the text (keys in the
first half second do nothing, but `Ctrl+C` is a no at once; `Ctrl+J` does
nothing where the terminal tells it from `Enter`).

The path must be the whole paste: one line of at most 8 KiB starting with `~/`,
or with `/` and with another `/` before its first space, quoted, escaped or as
it is. So `/photo.png` and `/My\ Files/shot.png` stay text, as `/read` does. It
is read on the machine apron-tui runs on; rex copies a dropped file there.
Paths on lines of their own, a relative path and a path with other text go in
as text, and so does the path of a file that isn't found or is a folder. A file
that may not be sent (one of apron-tui's own, one over the server's limits)
goes in as text too, and the status bar says why.

A paste is plain text, with nothing opened, while you edit a message, write a
thread's title or a command (a draft that starts with `/`, so that `/upload `
takes a dropped path; a line that looks like a path, as below, is ordinary text
here, and a path added to it stands apart from it, at the end of the text where
the cursor is at the line's start or inside its first word), where there is no
room to send to, and on a server that takes no files, has not said yet that it
does, or is reached by an address that is not secure. In `MESSAGES` and `ROOMS`
the bar says `not attached: go back to the input first`.

A message takes up to 10 files: paste several paths on one line, as rex types
them when you drop several files, or paste again to add more. They are opened
one after another (`looking at 3 files…`, `converting 3 files…` with a HEIC
photo among them), and a paste made meanwhile waits its turn. Each path must
start as one path does. Where one does not, or one of the files is not found, a
line that itself starts as a path, without a quote, is tried as one path, as it
stands, spaces and all; any other such line is text (`see /tmp/a.png
/tmp/b.png`). A paste that would pass 10 goes in as text, with nothing opened
(`at most 10 files in a message: the paths are in the text`); with files
already attached, looked at or waiting it stands apart from your text, at its
end where the cursor is at the start. Where one file of a paste can't be sent,
none of them attaches and the paste goes in as text; the bar names the first
(`b.png: not found, nothing attached`), but says nothing where every path is
not found or a folder. The files of a paste that are no pictures are asked
about in one question, `attach report.pdf, notes.txt (2.3 MB)? y/N`, with their
size together, and as many names as fit (`attach id_ed25519, notes.txt and 3
more (2.3 MB)? y/N`). HEIC photos that can't be converted have a question of
their own after it (`can't convert IMG_1.HEIC, IMG_2.HEIC: heif-convert is not
installed; attach them as they are? y/N`). Nothing attaches until every
question has a `y`; a no puts the whole paste in the text.

Up to the last three files have a row each, with the hint on the last one. With
more, a line over them counts the rest: `▤ 7 more files, 21.4 MB in all`. A
short window has fewer rows, down to one: `▤ c.png (2.1 MB) and 2 more, 6.3 MB
in all`. `Enter` sends the text with all the files in one message, in order.
Where every file has a row it does not ask; where some don't, it asks `send 5
files (12.3 MB) to #general? y/N` (in a room you have not joined, `join #ops
and send 3 files (6.3 MB)? y/N`, for several files in any case). One file over
the server's limits, or changed in size, stops the message, and all stays.

The files belong to the room's draft, as a reply does, and are there when you
come back. `Backspace` or `Ctrl+H` at the start of the text takes the last one
off (`shot.png taken off`); while a paste is looked at or waits it ends the
newest one. The row shows `Backspace` as `⌫`; on a Mac keyboard it is the
`delete` key, above `return`. A key held down to delete the text stops before
the files: `press ⌫ again to take the file off`. `Ctrl+Z` right after attaching
[puts the paste in their place](#deleting-and-undo). If you sign in as
another account, they are taken off (`3 files taken off: …`, which counts those
of a paste still looked at or waiting too). A guest without a token is a new
user on each connection, so there they go when the connection is lost and comes
back. Quitting does not ask about them.

A path left in the text is not sent as a command: a line whose first word
starts with `/` and has another `/` in it (`\ ` does not end the word) stays in
the input, also in the [line for one
command](#a-command-with-a-draft-in-the-input), and the bar says `that looks
like a path: nothing sent; another / in front sends it as a message` (`a path:
nothing sent` in a narrow window, and in that line, which sends no messages).
Delete it, or type a `/` before it to send it as a message. `/photo.png` and
`/My Files/a.png`, with no other `/` before the first space, are commands.

While the file is opened the bar says `looking at shot.png…` (for a [HEIC
photo](#heic-photos) `converting IMG_1.HEIC…`). You can type on,
but `Enter` sends nothing until the files are attached: press it again then.
Leaving the room while they are being opened ends it: `shot.png was not
attached`, or `3 files were not attached`.
A file whose size has changed since is not sent (`shot.png changed since it
was attached: nothing sent`): take it off and drop it again. A HEIC photo that
was made a JPEG goes as it was when you attached it, and a later change of the
photo is not noticed: to send the changed one, take it off and drop it again.

### HEIC photos

A HEIC photo, as a phone takes them, goes as a JPEG: attached by dropping or
pasting its path, sent with `/upload`, or tried again. The JPEG is the right way
up and holds no location, date, camera or other details. It is named as the
photo, `IMG_1.jpg`, and the row above the input and the questions say what it
was made from and how large the JPEG is:

```text
▤ IMG_1.jpg (from HEIC, 2.4 MB)  ⌫ takes it off
send IMG_1.jpg (from HEIC, 2.4 MB) to #general? y/N
```

A file is converted when its name ends in `.heic` or `.heif` and its contents
say it is a HEIC photo. Of a file with several pictures one is sent. Every other
file is sent as it is, so a JPEG keeps its location and its other details.

apron-tui has no HEIC decoder of its own: it runs a tool of the machine it is
on. On macOS that is `sips`, which the system has. On Linux, and in WSL, it is
`heif-dec`, or else `heif-convert`, found in your `PATH`. They come from your
system's packages, and on some systems their HEIC support is a package of its
own.

While it runs the bar says `converting IMG_1.HEIC…`, or, when the connection is
lost meanwhile, [the connection's state](#the-status-bar). Beside a photo you
dropped or pasted you can type on; leaving the room or taking it off stops the
conversion. For `/upload`, a change of its line stops it too: what ends those is
told under [`/upload`](#sending-a-file-upload) and [Trying
again](#trying-again). One photo is converted at a time, and another waits for
its turn.

Where a photo can't be converted, a question says why and offers the file as it
is. **Sent as it is, the photo keeps its location and all its details.**

```text
can't convert IMG_1.HEIC: heif-convert is not installed; attach it as it is? y/N
can't convert IMG_1.HEIC: it took too long; send it as it is to #general? y/N
```

In a room you have not joined, `/upload` asks `…; join #ops and send it as it
is? y/N`. A narrow bar leaves out the names, then the reason, but still says
that the photo goes as it is and that `y` joins: `join and send HEIC as it is?
y/N`. For one that may already be sent see [Trying again](#trying-again).

`y` attaches or sends the photo itself. Any other key does what a no does for
any file: the path goes into the text, or `/upload` keeps its line. The reasons:

| The question says | What happened |
|---|---|
| `heif-convert is not installed` | On Linux, neither tool is in your `PATH`. |
| `heif-convert has no HEIC support` (or `heif-dec`) | The tool is there but can't decode HEIC. |
| `sips is missing` | On macOS, `/usr/bin/sips` is not there. |
| `it took too long` | The conversion passed 30 seconds. |
| `it is too large` | The photo is over 100 MiB, or its JPEG over 256 MiB. |
| `sips could not read it` (or `heif-dec`, `heif-convert`) | The tool failed, or what it wrote is no whole JPEG. |
| `no private copy could be made` | The temporary folder or the copy in it could not be written. |

Where the server takes no HEIC file, or none that large, nothing is asked: the
bar says `can't convert IMG_1.HEIC: <why>; the server doesn't take it as it
is`. A JPEG over the server's limits is refused as any file is, and is not made
smaller.

The tool works on a copy in a folder of the system's temporary folder that only
you can read, which is removed when it ends. The folder, `apron-tui-heic-…`,
with the photo in it, can stay, and the tool finishes by itself, if apron-tui
crashes or the terminal closes while a photo is converted, or if a second
signal ends apron-tui while it is still stopping a conversion (a second at
most).

### Replies

In selection mode, `r` on a message makes what you type a reply to it: the
badge says `REPLY → <name>`, and a dim bar above the input says `↪ reply to
<name>: “first line…” (Esc cancels)`. `Enter` sends it, with the quoted line
under it; a `/command` the server runs carries the reply too, and one apron-tui
runs itself ends it (but not [a new thread's link](#a-thread-from-a-message-t)),
except `/refresh`, which leaves the reply open.
`Esc` cancels the reply and keeps the text; a second `Esc` enters selection
mode. The reply stays with the room's draft when you switch rooms and back. `r`
on a deleted message says `can't reply to a deleted message`.

### Editing

In selection mode, `e` on your own message puts its text into the input to
change it, where the server allows editing: the badge says `EDIT` and a dim
bar above the input says `✎ editing your message (Esc cancels)`.

What you had typed, and its reply, are set aside and come back after `Enter`
or `Esc`; the edit stays with the room's draft when you switch rooms and back.
`Enter` saves the new text (unchanged, it saves nothing; empty, it says
`empty — d on the message deletes it`), and `Esc` cancels. To delete the message
instead, press `Esc` until the badge says `MESSAGES` (the first one cancels the
edit; a reply that came back is cancelled too), move to the message, and press
`d`. While you edit, a line that starts with `/` is text, not a command.

Until the server has the new text, a dim `saving…` row is under the message
(`saving: waiting for …` while something ahead holds it), which keeps its old
text; if the message changed meanwhile, the row says
`failed: changed meanwhile — e edit again · d discard`. A refused edit keeps
its row and text, and holds back nothing sent after it. On a selected save row
`d` discards it, and `e` edits again where the row offers `e edit again`. A
save counts as unsent.

`e` says why when it can't edit: `can't edit someone else's message`, `still
streaming; edit when it ends`, `this server doesn't allow editing` and others.
In a room [open to read](#posting-in-a-room-you-have-not-joined), saving asks
before it joins.

### Deleting

In selection mode, `d` on your own message asks `Delete this message? y/N` in
the status bar, where the server allows editing; `y` deletes it, and any other
key says `not deleted`. A dim `deleting…` row is under the message until the
server has made it a deleted message (`deleting: waiting for …` while
something ahead holds it); `d` on that row discards the delete
before it is written. A delete cannot be undone once the server has it.

`d` says why when it can't ask: `can't delete someone else's message`,
`already deleted`, `still saving your edit`, `this server doesn't allow
deleting` and others. On a message that is not sent yet it asks nothing: it
discards the message at once. Held down, it discards one, unless your keyboard
waits a second or more before it repeats: for the next, wait a second, or move
the selection. Just after a question closed, `d` discards nothing for a second,
wherever you move. In a room [open to
read](#posting-in-a-room-you-have-not-joined), the question is the one that
joins, unless your join is already on its way or confirmed.

A delete that did not run leaves no row: a [box](#when-the-server-refuses)
says `not deleted` and why. One that may have run (no answer before its time
ran out, an answer apron-tui did not understand, another account) keeps a
failed row, with `Enter retry · d discard`, or `Enter actions · d discard`
where a retry can't help: the server no longer allows deleting, the message is
no longer loaded, or the delete was made as another user than you are now.
While such a delete waits in a room, no failed or held (`waiting for …`) row
of that room can be retried: that would send the delete
again as you. Discard it first. A delete whose message the room no longer shows
has its row at the room's bottom, with the message's text dim; it can't be sent
again, and its hint is `Enter actions · d discard`.

### Moving a message

`Move to another room…` in a message's [menu](#the-message-menu) opens the
room switcher as a picker, `Move to`, where the server allows editing. It lists
the rooms and threads you are in on that server, but the message's own room;
typing filters, `Enter` moves the message there, `Esc` closes it. Nothing asks
first, also when it leaves a private room.

You may try any message: the server decides who may move what, and a
[box](#when-the-server-refuses) says when it refuses. A dim `moving to #ops…`
row is under the message until it has moved; `d` on it discards the move before
it is written (while something ahead holds it, the row says `moving to #ops:
waiting for …`). You stay in the room: the message goes, and the bar says `moved
to #ops`, or `not moved: the server kept the message in #design` when the server
answered and left it there (seen only while you stay in the room: once you
leave, it says `moved to #ops`).

The row says why when it can't open the picker: `not sent — d discards it`,
`still moving this message` and others. A message that can't be moved at all has
no such row: a deleted one, one on a server that doesn't allow moving, or one
with no other room to move to. A move that did not run leaves no row: the box
says `not moved to #ops` and why. One that may have run keeps a failed row,
with `Enter retry · d discard`, or `Enter actions · d discard` where a retry
can't help. Such a move made as another user than you are now keeps its room's
failed and held rows from being retried, as such a delete does: discard it
first.

### Reactions

In selection mode, `+` on a message opens the reaction picker, a box above the
input titled `react to <name>`, where the server allows reactions. It shows
five emojis, 👍 ❤️ 😂 🎉 👀 at first: `1` to `5` adds that one to your reactions
on the message, or removes it when it is already there (marked `[👍]`), and
closes the picker; `Esc` closes it. In a room you have not joined a pick asks
first ([Posting in a room you have not
joined](#posting-in-a-room-you-have-not-joined)).

Type `:` to search for an emoji by its shortcode, such as `:100` for 💯; one
with a skin tone is listed only when the message has it. The search lists at
most 8 matches: the emoji with exactly that name, then the message's own
reactions (a custom one such as `:partyparrot:` too, so you can join in), then
other emojis. A reaction that is some other text is in quotes, so that `"💯
:100:"` can't pass for 💯. A bare `:` lists the message's own reactions alone,
or says `type an emoji's name` when it has none.

While you search, `↑`/`↓` (also `Shift+Tab`/`Tab` and `Ctrl+P`/`Ctrl+N`) move
the `▶`, and `Enter` picks (so does `Ctrl+J`, in a terminal that can't tell
the two apart). `Backspace` or `Ctrl+H` deletes, and on a bare `:` goes back
to `1` to `5`. Any other character you type, digits too, joins the search, as
does the first line of a paste; a paste that starts with `:` also opens it.
You can only pick what it lists, not send other text as a reaction. `Ctrl+C`
and `Ctrl+L` work as anywhere; other keys, and taps, do nothing while the
picker is open.

The emoji you pick moves to the front of the five, on every server, until you
quit; one without a shortcode does not, and the list is never saved.

A short screen shows fewer matches, then drops the line of five; on a shorter
one `:` says `no room to search here`. On one too short for any box the status
bar's `REACT` says that the picker is open, and `1` to `5` and `Esc` still
work. If the screen shrinks too far while you search, the box goes but the
search stays: digits still join it, `Enter` picks nothing until there is room
again, and `Backspace` past the `:` brings `1` to `5` back.

A dim `adding 👍…` or `removing 👍…` row is under the message until the server
has it, and only then does the message's row of reactions change; `d` on that
row discards the reaction before it is written (while something ahead holds it,
the row says `adding 👍: waiting for …`). A reaction counts as unsent.

`+` says why when it can't open the picker: `can't react to a deleted
message`, `not connected yet`, `this server doesn't allow reactions`, `can't
react: this message has more reactions than the client keeps`, or `can't
react: later history isn't loaded` (`can't react: history not loaded` on a
narrow screen): your reactions on the message may have changed in history that
is not loaded, as for an old message above a gap row, and sending would undo
the change. Loading the history (the gap or earlier messages row) lifts it,
except that the earlier messages row loads nothing at the [memory
limit](#earlier-messages-and-gaps), and that a message moved here from another
room can stay refused with all of this room loaded, for good if the other
room's later history can't be loaded.

A reaction that did not run leaves no row: a [box](#when-the-server-refuses)
says `👍 not added` or `👍 not removed` and why. One that may have run keeps a
failed row, with `Enter retry · d discard`, or `Enter actions · d discard`
where a retry can't help. Until you discard it, or a retry sends it, what you
sent after it in the room says that it waits for a reaction and is not
sent. One made as another user than you are now keeps its room's failed and
held rows from being retried, as such a delete does: discard it first. A
reaction whose message the room no longer shows has its row at the room's
bottom; it can't be sent again, and its hint is `Enter actions · d discard`.

### When the server refuses

A move, deletion or reaction that did not run, and a join, leave, new room or
thread, `/invite`, `/remove`, `/nick`, `/rename` or `/topic` the server
refuses, is said in a box right above the input's rule:

```text
┌─ not moved to #ops ──────────── Enter ok ─┐
│ Bob in #general: “all quiet on #ops”      │
│ Example Chat: Only the author may edit,   │
│ move, or delete this message              │
└───────────────────────────────────────────┘
```

The top says what did not happen, the dim row which message or command, and the
rows below why. Nothing is held back by it, and it is not counted as unsent.
`Enter`, `Esc` or a tap on it closes it, and does nothing else: your draft stays
and is not sent. Other keys work as usual, so you can go on typing with the box
open, but for two that count as one of those: `Ctrl+J` where the terminal can't
tell it from `Enter`, and, while you type, `Alt` with a key that has no use
there, which is an `Esc` and then the key. An open completion list has the keys
first. For the box's first half second `Enter`, `Esc` and a tap do nothing, so
that a key meant for something else can't close a box unread, and for a second
after an `Enter` that closed one, another `Enter` does nothing. Several boxes
show one at a time, the oldest first, with `1 of 2`, in whatever room you are. A
box waits while a menu, an overlay or a question is open, and on a very short
screen the status bar says the title and `Enter ok` instead; only the keys close
it there, not a tap. A box is not kept when you quit.

## Commands and completion

### Commands

A line that starts with `/` is a command (not while you edit a message: see
[Editing](#editing)). The commands that run in apron-tui are `/add-server
<address>` ([Adding a server](#adding-a-server)), `/read` and `/read all`
([Unread messages](#unread-messages)), `/reconnect` (as `Ctrl+T`: [Other
keys](#other-keys)), `/refresh` (reads a room you have not joined again:
[Reading without joining](#reading-without-joining); in any other room it says
`only in a room not joined`), `/mouse` ([Mouse](#mouse)), `/prefs`
(the [Preferences](#preferences-f2), as `F2`), `/keys` (the help, as `?` or
`F1`), `/log` (opens the [server panel](#server-panel-f3), as `F3`), `/quit`
(as `Ctrl+C`, with its question when messages are unsent or a file is being
written), `/notify test` ([Trying it](#trying-it-notify-test)), `/nick` ([Your
name](#your-name-nick)), `/status`, `/mute` and
`/unmute` ([Notifications and status](#notifications-and-status); on a server
whose server frame lists no `status` but that takes commands, these three go to
the server as commands instead, and a mute or status it sends back is not shown
or applied), `/join`, `/leave`, `/create`, `/create-private`, `/thread`,
`/rename`, `/topic`, `/invite` and `/remove` ([Rooms](#rooms)), `/members`
([Who is in a room](#who-is-in-a-room-members)), `/upload`
([Sending a file](#sending-a-file-upload)), and `/set return lf` (and `/set
return cr`), for a terminal where Return makes a new line instead of sending
(some phone keyboards send `Ctrl+J`'s byte for Return; the status bar then says
`Return made a new line? /set return lf`). It lasts until apron-tui quits;
`return_key` in [Settings](CONFIGURATION.md#settings) keeps it.

Any other line that starts with `/` goes to the server as a command, with its
line breaks, in the room in view: `/help`, say, which asks the server for its
commands (and adds a line that names `/keys`). But a line with another `/` in
its first word, as `/tmp/shot.png`, [looks like a
path](#attaching-a-file-drop-or-paste) and is not sent, so a server's command
with a `/` in its name can't be run from the input.

A command waits in the room's queue behind what you sent before it, with a row
like a message's: `Enter` retries a failed one or opens its menu (as for a
[message](#unsent-messages)), `d` discards it, `e` puts it back in the
input. When the server has run it, the row becomes a dim line `› /help`; the
server's answer comes as a notice under it, and an error from the server goes on
that line (`› /nosuch — Unknown command /nosuch; try /help` from aprond). When
you are still in that room and the input is empty, the error also puts the
command back in the input (while you type a thread's title, or a command in the
[line for one command](#a-command-with-a-draft-in-the-input), it looks at the
text set aside instead, and puts the command there); otherwise it is in the
input history (`Ctrl+R`), unless you typed it before the sign-in finished.

A command sent from a [room open to read](#reading-without-joining)
has no row while that room is closed and not joined, so that it does not read
as typed in another room; the status bar still counts it. If it fails, or has
no reply 30 seconds after it was sent while you are still connected, its row
shows in the first of the server's rooms you have joined, until it ends or its
own room is open again or joined. Offline, one that has done neither shows
only in the count. If you have joined none of that server's rooms, the row
shows only if it is the first server's command and you have no room joined or
open on any server. Opening its own room again shows it. When the server has
run the command and its room is still closed, no dim line is left: the status
bar says `› /help`, with the error if there was one.

A command with no room in view has no row: the status bar says `› /help`
while it waits.

With no answer 30 seconds after it was sent, once the server has been heard
from since it was sent, it is dropped, as are `/join`, `/leave`, `/create`,
`/create-private`, `/thread`, `/rename`, `/topic`, `/invite` and `/remove`,
which have no row either (but a [new thread](#starting-a-thread-thread) that
had to wait, whose row goes with it): the bar says `/join #ops: dropped, no
reply in 30 s; the server may still do it; it is in the input history`, and a
command with no room gets `(no room) › /help — dropped, no reply in 30 s` in
the server log.
Being heard from says only that the connection was alive after the command was
sent: one that goes silent just after still drops it. If nothing was heard
since, it waits, and is sent again after the reconnect when that comes within
60 seconds of sending; later it fails (`/join #ops failed: …; it is in the
input history`). A dropped `/join` or `/create` doesn't open its room.

When `/create`, `/create-private`, `/thread`, `/invite` or `/remove` was sent
and no usable answer came (the reconnect came too late to send it again, the
server's answer was not understood, the reconnect signed in another user, or
your user ID had changed), the bar says first that it may have been done:
`/create #vault failed: it may have been created already: no answer before the
connection dropped; it is in the input history`. Look before you type it again:
a second `/create` makes a second room. `/rename` and `/topic` say `it may have
changed already` in the same way, except when the reconnect came too late: they
then say `may not have been sent`, because apron-tui looked at the room and did
not find exactly that name or topic. It can't look at a room you are no longer
in, and a server may store a name in another form, so there the change may have
been made all the same. The words come first because the status bar cuts a long
line at its end; a long name can still push them off it. If you sign in as
another user yourself, what was waiting is dropped instead, and a notice in the
pane says how many.

A server with no commands says `this server has no commands (// sends it as a
message)` for a line it would send, and nothing is sent; the commands above
that run in apron-tui still run there (`/status`, `/mute` and `/unmute` say
the server has no status or no mutes when its server frame lists no `status`
either).

Start a line with `//` to send a message that starts with `/`.

After a sign-out or a closed session, a message, a command and `/nick` send
nothing and keep the line: the bar says `<server> is not signed in: nothing
sent` (`/read` says `not connected`), and a bare `/help` opens the local help.
[`/notify test`](#trying-it-notify-test) runs there too.

### Sending a file: `/upload`

`/upload <path> [caption]` sends a file of the machine apron-tui runs on to the
room in view. It is never sent as a command, on any server, so the path stays
on your machine. In the `/` list, `Enter` on it puts `/upload ` in the input;
with `/upload` typed in full, `Enter` runs the line, which says that it needs a
file.

```text
/upload ~/shot.png
/upload 'my shot.png' the graph from **today**
/upload ~/My\ Pictures/shot.png
```

The path is the first word after the command, read as a shell reads it:
`'…'` keeps everything as it is, `"…"` keeps everything but `\"` and `\\`, and
outside quotes `\` takes the next character. Quotes may start and end inside
the word. A relative path starts from the directory apron-tui started in, and
`~/` is your home directory. The rest of the line is the caption: a message's
text, with markdown, mentions and the reply you have waiting. The `@`, `#` and
`:` lists open in the caption, never in the path. On the [line for one
command](#a-command-with-a-draft-in-the-input) no reply goes with it. A path
that rex pastes when you drop a file on the window works when rex has copied
the file to this machine. (Dropped into a message, not after `/upload `, it
[attaches the file](#attaching-a-file-drop-or-paste) instead.)

`Tab` in the path lists the files and folders whose names start with what is
typed (case ignored; names that start with `.` only when you typed the dot), in
the same kind of list as the commands'. Nothing is listed before a `Tab`, and
completing a path sends nothing to the server; the file you then send goes with
its name, but not its folder. A `Tab` that finds one name puts it in at once: a
folder with a `/`, and then what is in it is listed; a file with a space after
it, ready for the caption. Otherwise `Tab`, `Shift+Tab`, `↑`/`↓` and
`Ctrl+P`/`Ctrl+N` move the `▶`, `Enter` chooses, and `Esc` closes the list and
keeps your text. `Enter` runs the line when the `▶` is on a file you typed in
full, exactly as it is on the disk (its case too), with no quote open and the
cursor at the path's end; otherwise it puts the name in. Typing narrows the
list, and typing a `/`, or deleting one, lists that folder; moving the cursor
closes it. `~` alone and `..` become `~/` and `../` at a `Tab`.

The top edge names the folder, and a long name is cut in the middle so that its
end shows. A chosen name is written so that the line reads it back: with `\`
before a space or a quote, or inside the quote you opened, which stays open
after a folder and is closed after a file. A name that holds characters the
input can't keep, or shows nothing, is marked `[≈]` (`[~=]` with `--ascii`) and
is not put in. A folder on a slow or dead disk shows `reading <folder>…`;
`Enter` still runs the line and `Esc` ends the wait. Where there is nothing to
list, the status bar says why, for example `no such folder: ~/Pics` or `nothing
in ~/Pictures starts with "sh"`. At most 20,000 names of a folder are read, and
200 listed. Where names were left unread the count in the list's edge ends in
`+` (`1–3 of 3+`), and a single match is listed, not put in.

The file is opened and checked first; the bar says `looking at shot.png…`
meanwhile, and changing the line or the room ends that. A [HEIC
photo](#heic-photos) goes as a JPEG, made meanwhile. Then the status bar
asks, every time:

```text
send shot.png (2.1 MB) to #general? y/N
```

`y` sends; any other key says `nothing sent` and keeps the line (keys in the
first half second do nothing, but `Ctrl+C` is a no at once; `Ctrl+J` does
nothing where the terminal tells it from `Enter`). When the file opened is not
at the path typed (a symlink), the question names the real file too: `send
shot.png (→ /home/ada/pics/a.png, 2.1 MB) to #general? y/N`. In a [room you
have not joined](#reading-without-joining) it asks `join #ops and send shot.png
(2.1 MB)? y/N`, or, while a join is already on its way, only `send shot.png
(2.1 MB) to #ops? y/N`. A narrow bar cuts the names, not the size; one too
narrow for 4 cells of each name (about 30 columns) cuts the question at its
end. The question waits while a menu, a list, the help or another question is
open, or the keys are on the messages or the sidebar.

After a `y` the line goes to the [input history](#writing) and the message
waits in the outbox like any other, drawn as the caption over `▤ shot.png
(2.1 MB)`; `e` on an unsent one puts your `/upload` line back, and `d`
discards it. The message is posted first and the file written after it, so its
card says `uploading…` for a while.

Nothing is sent, and the line stays, when:

- you are signed out (`<server> is not signed in: nothing sent`) or not
  connected (`not connected, nothing sent`);
- the server takes no files (`this server doesn't take files`), or it is
  reached by `ws://` from another machine (`can't send a file: the connection
  to <server> is not secure`);
- the file can't be opened or is not a regular file (a directory, `/dev/null`),
  or is one of apron-tui's own config or state files;
- apron-tui can't tell whether the file is one of its own, which stops every
  file: `can't send any file: too many files in <folder> (limit 10,000)` or
  `can't send any file: can't read <path>: <reason>`, the reason in the
  system's words, such as `permission denied` (what to do is below);
- the server doesn't take its type (`shot.png: the server doesn't take this
  type of file (image/png)`) or its size (`shot.png is too large for the
  server: at most 2.0 MB`);
- the line can't be read: `/upload needs a file, for example /upload
  ~/shot.png`, `/upload: a quote is not closed` or `/upload: nothing follows
  the \`.

For too many files: files and folders are counted over the config and state
folders together. Look in both, as the one not named can hold more, and move
out what isn't apron-tui's. A symlink there to a folder counts everything in
that folder, so then remove the symlink, not what it points to.

For `can't read`: a folder there can't be listed or entered, or something in it
can't be looked at; a file that only can't be opened stops nothing. Make a
folder both readable and enterable (`chmod u+rx <folder>`). If it already is,
or `chmod` fails, the cause is a folder above it, or what a symlink points to,
or the thing named is itself broken, as a mount whose server is gone: unmount
it or move it out. A narrow bar says `too many in <folder>` or `can't read
<path>`.

At the `y` the connection, what the server takes and its limits are looked at
again, and `nothing sent: …` says if the account or the room changed meanwhile.
The file is not: what goes is the file opened at `Enter`, also when another one
has its path by then. A server that stops taking the file before the message is
written fails its row (`failed: this server doesn't take files now`, with `it
may have been posted already` when it may have been).

While the file is being written, a faint row says how much of it is sent:

```text
  ↑ shot.png  1.2 of 2.1 MB
```

It comes once the write has run for a second, so a quick upload never shows
it, and its numbers change about once a second. With everything sent and no
answer yet it reads `↑ shot.png  2.1 MB, waiting for the server…`. It stands
under the message, after its card and reactions, or, where the room has not
loaded the message, at the bottom of the room among your unsent messages. It
is shown only in the room, or thread, the message was sent to; on a server
without rooms, in its first room. A narrow pane cuts the name, not the numbers,
and beside a long name the wait is shortened to `2.1 MB, waiting…`. In ASCII
mode it reads `^ shot.png  1.2 of 2.1 MB`. It goes when the write ends; after a
failure a red row takes its place (below).

The progress row is selected like any other, and moves the pane as the red row
below does: with a tap, or with `Esc` or `↑` from the input. It can be selected
once it shows, and its numbers go on changing under the `▶`. When the selected
row goes, or another takes its place, the selection stays nearby, a menu of the
row closes, and a `d` that would act at once does nothing for a second.

If writing the file fails, a red row takes the place of the progress row and
says why:

```text
  shot.png was not sent: the server says 413: This upload is limited to
  1048576 bytes
```

It reads `shot.png may not have been sent: no answer from the server` when
none came. It wraps to the pane, a name over 64 cells and a server's reason
over 200 are cut, and it stands where the progress row stood: under the
message, or, where the room has not loaded the message, at the bottom of the
room, one row a failed upload. It stays until you discard it, [try
again](#trying-again) or the server [shows the file after
all](#after-a-failed-or-cancelled-upload), over a dropped connection and
signing in again as the same user; a sign-in as another user takes it, and
quitting does, without asking. If the room it was sent to is gone, it is in the
first room of that server, and names it: `shot.png was not sent to #ops: …`.
With no room joined on that server, or signed out of it, it shows only while no
other server's room is in view.

The red row is selected like any other: with a tap, or with `Esc` or `↑` from
the input, which land on it where it is the newest row. In a room opened at its
unread messages they go to the first of those instead, but not while an unsent
message is at the bottom of the room. With `up_edits_last`, `↑` edits your
newest message instead, but not where that one can't be edited or the input says
`↑ retry or discard`. The selected row has the `▶`. `d` discards it without
asking and says `discarded`, connected or not; it does nothing for a second
after the selection came to the row by itself, as after another row's `d`, or
after a question closed. `Alt+d` in the input selects it and discards nothing.
`Enter`, or a second tap, opens its menu, titled `your upload`, with [`Try
again`](#trying-again), `Copy text` and `Discard`, and `c` or `y` copies its
words. No other key acts on it: the message, if there is one, stays as it is.
It counts in `1 failed` in the status
bar, on every server, for as long as it is there; it is not one of the [unsent
messages](#unsent-messages), so `↑` never says `retry or discard` for it.

The status bar says the failure only when you cannot see the red row's first
line (another room, scrolled away, or a menu, a list, the help or a completion
over the messages), when signing out stopped the upload, or when the upload's
end closed the quit question. Several that you cannot see are said together, as
`2 uploads failed; the last: …`. A narrow bar cuts the file's name, and the
room's, so that you see what happened. To send the file again see [Trying
again](#trying-again). What happens to the message is told [below][after].

[after]: #after-a-failed-or-cancelled-upload

Quitting while a file is being written asks `quit and stop 1 upload? y/N`, or
`quit, drop 2 unsent and stop 1 upload? y/N` with unsent messages. It closes by
itself when nothing is left to lose.

#### Trying again

`Try again` is the first row of a red row's menu, whatever the failure was. It
opens the file anew from the path you typed, with the same checks as
`/upload`, and takes the file as it is now, so you can make it smaller or
write it again first. The bar says `looking at shot.png…` meanwhile. A [HEIC
photo](#heic-photos) is converted anew, and the bar says `converting
IMG_1.HEIC…`. Where the user ID you have now is not the one the file was sent
as, the row reads `Try again as @guest2`, and an `Enter` held from opening the
menu does not choose it.

Then it asks what `/upload` asks, or, after no answer, and after signing out
stopped a write that had taken the whole file:

```text
shot.png may already be sent; send it again? y/N
```

A symlink's target is named after the file, and a room you have not joined
reads `shot.png may already be sent; join #ops and send it again? y/N`. A
narrow bar says `shot.png may be sent; send again? y/N`.

A [HEIC photo](#heic-photos) that can't be converted this time says that too,
since a `y` sends the photo itself, with its location:

```text
can't convert IMG_1.HEIC: <why>; it may already be sent; send it again as it is? y/N
```

With a join it ends `join #ops and send it again as it is? y/N`. A narrow bar
leaves out the names, then the reason: `may be sent; send HEIC as it is? y/N`,
or `may be sent; join, send HEIC as it is? y/N`.

At the `y` the red row goes and the file is posted as a new message, **without
the caption**, with the reply of the first one if it had one. The bar says
`sending shot.png again`. What you have typed, a pending reply and the input
history stay as they are. `e` on the new message while it is unsent puts
`/upload` and the path, without the caption, into the input. If it fails too,
it gets a red row of its own with `Try again`. Any other key than `y` says
`nothing sent` and keeps the red row. As for `/upload`, the connection, your
user ID, the room and whether the server takes the file are looked at again at
the `y`. If the file can't go then, the bar says why, nothing is sent and the
red row stays.

The file goes only to the room, or thread, the message was sent to: where that
is gone, the bar says `#general is no longer open: nothing sent`. It is also
refused, with `/upload`'s words, while you are not connected or signed out, or
the server takes no files. Looking at the file ends, saying nothing, when you
leave the room or go back to the input; the question waits for the help, a list
or another question to close. There is one such look at a time: an `/upload`, or
a `Try again` on another row, ends the one before; one that is refused ends
nothing, and one on the same row goes on with the look it has, unless your user
ID has changed since. The look at a file you [drop or
paste](#attaching-a-file-drop-or-paste) goes on beside it.

If the first file turns out to have arrived after all, before the `y`, the
question closes by itself, nothing is sent, and the bar says `shot.png was
sent after all`; for half a second after that the keys and taps a closed menu
ignores do nothing, `Ctrl+C` too. After the `y` the bar says `the first
shot.png was sent after all`, and nothing is cancelled or deleted: delete the
one you don't want. A first message deleted meanwhile does not stop the try.

#### Cancelling an upload

`d` on the progress row cancels the upload at once, without asking, connected
or not, and in a room you have not joined too. It does nothing for a second
after the selection came to the row by itself, or after a question closed, and
`Alt+d` in the input only selects it. The row then reads
`↑ shot.png  cancelling…` until the write has ended, and a second `d` in that
time does nothing. A first `d` on a write that has already ended says
`too late to cancel: the upload has ended`. The status bar on the row says
`Enter actions · d cancel`, or less of it in a narrow bar.

`Enter`, or a second tap, opens its menu, titled `your upload`, with
`Copy text` and `Cancel upload`, and `c` or `y` copies the row's words. Every
other key does what it does on a red row, never anything to the message above.
In the menu, `Cancel upload` says `not cancelled: choose it again` within that
second, and `already cancelling` on a row that reads `cancelling…`.

Then the row goes, with no red row and nothing in `failed`, and the status bar
says how it went:

- `shot.png cancelled`;
- `shot.png cancelled, but the server may have it already`, where the whole
  file was on its way and no answer had come;
- `shot.png was sent before the cancel`.

A bar too narrow for the last two says `shot.png cancelled; may be sent` and
`shot.png sent before the cancel`, a long name cut first. While a question is
open the words wait for its answer. Of several uploads cancelled together only
the last is named, and where a failure is said at the same time, only that is.
If another user signs in while the row still reads `cancelling…`, nothing is
said of it; the words of an upload that had already ended are still said.

A message with a caption stays, and `d` on it deletes it. Where the write was
really stopped, the server takes the file's card away: soon where the upload
had begun, but where it had not yet reached the server only once that gives up
waiting for the file, which can take some minutes. Until then the room sees
the card still waiting for its file; deleting the message takes it away at
once. Otherwise the file stays in the message (`was sent before the cancel`),
or may stay (`the server may have it already`), until the message is deleted.
A message without a caption may be deleted by itself ([below][after]).
Cancel is offered only on the progress row: not on the message, and not in the
first second, before the row shows.

#### After a failed or cancelled upload

The server has the last word on a file. Where its message turns out to hold the
file after all, the red row goes by itself and the status bar says `shot.png
was sent after all`, in whatever room you are. While a question is open the
words wait for its answer. Of several such files only the last is named, and
where a failure is said at the same time, only that is. A row you have already
discarded, and a cancelled upload, say nothing later: the file's card in the
message shows it.

A message without a caption is left with no text and no file, and apron-tui
deletes it for you, without asking: once the server has taken the file's card
away, or at once where the file was never on its way. Replies, reactions and a
thread do not keep it. You see the same `deleting…` row as after `d`, and `d`
on that row drops the deletion for good. The status bar doesn't count it as
`unsent`, nor say `no reply` for it. The red row stays, under the deleted
message.

It is not deleted:

- with a caption, or with text or another file or card added to it since;
- where the server doesn't allow deleting;
- once you have saved an edit of it, or asked to delete it yourself;
- while you are editing it: it waits until you leave the edit with `Esc`;
- if you quit, or sign in as another user, before the deletion is sent.

It waits while you are disconnected, while the server gives you another user ID
than the one you sent the file with, while the room is not joined or could not
be loaded, and while changes made in the room after the message was emptied may
be missing here. Where the server keeps no history, a message emptied before a
dropped connection stays, unless the server shows it again; so does one emptied
before the server stopped keeping history while you were connected.

Once its `deleting…` row shows, the deletion still waits for a dropped
connection to come back and for the room to load, but no longer for the rest:
where the room can't be loaded, or another of those comes up before it is sent,
or before it is sent again after a drop, the row goes and the message stays for
good. So it does if the deletion itself fails, or was sent and the connection
comes back only after 60 seconds without an answer. Nothing is said of any of
these.

### A command with a draft in the input

In the messages or in the sidebar cursor, `/` opens a line for one command:
the input holds `/`, the list of commands is above it, and a bar says
`command in #general (Esc cancels)` (`command for <server> (Esc cancels)`
with no room). What you had typed, its cursor and its reply are set aside, and
come back when the line ends. The badge says `COMMANDS`. From the input,
press `Esc`, then `/` (`Alt+/` is the same). While you reply, that `Esc` would
cancel the reply, and the `/` would go into the draft: go to the messages with
`Shift+↑` or the wheel instead, then press `/`, and the reply is kept. An open
list (of commands, rooms, people or emoji) takes the first `Esc` too: press it
once more.

Type the command and its words there and press `Enter`. Most commands that
take no words run as soon as you choose them in the list ([Completing a
command](#completing-a-command-) names them). The command acts on the room you
are viewing, which the bar names, also when the sidebar cursor is on another
one. It is sent without your reply: a command that answers a message is typed
in the input after `r`, not here. The line never sends a message: `Enter` on
text that is not one command says `a command starts with one /`.

`Esc` ends the line (with a list of people, rooms, emoji or the files of an
`/upload` path open, the first `Esc` closes only that list), and so does
deleting all its text (`Backspace`, `Ctrl+U`, `Ctrl+W`, `Ctrl+K`,
`Alt+Backspace` or `Delete`; a `Ctrl+W`, `Alt+Backspace`, `Delete` or `Ctrl+K`
held down then does nothing more). The other keys that edit the input edit the
line too; `Ctrl+Z` never empties it.
When it ends you are back where you were, in the messages or the sidebar
cursor. Three cases differ: after a `/join` of a room you are in already you
are in the input, in that room; with the sidebar gone, or while a room that the
command makes or joins is still to open, you are in the messages. If the view
goes to another room meanwhile, the line is dropped and your draft stays with
its room; when the view moved by itself and you had typed more than `/`, the
bar says `your command in #general ended, not run` (not for a `/join` or
`/add-server` that you ran and that still waits, nor while the command's own
question is open: they go on). Scrolling or a tap goes to the messages and
keeps the line: `/`, `i` or `Esc` returns to it, and `r`, `e` and `t` say
`finish or Esc the command first`. While you edit a message or type a thread's
title, `/` does not open it.

### Your name: `/nick`

`/nick <name>` sets your name on the server in view. It waits in the outbox
with no row of its own: the status bar says `› /nick Ada` and counts it in `1
unsent` until the server answers (for at most 30 seconds after it is sent,
below), and `Ctrl+C` asks about it as about a message.

The server's answer changes your name everywhere (`<server>: your name is
Ada.`; an answer without your name says nothing), or a
[box](#when-the-server-refuses) titled `name not changed` says why not.

When the outbox gives it up (for example no answer before the connection
dropped, or a sign-in as another user), the bar says `/nick Ada failed: <why>;
it is in the input history`. With no answer 30 seconds after it was sent, once
the server has been heard from since, it is dropped: the bar says `/nick Ada:
dropped, no reply in 30 s; the server may still do it; it is in the input
history`, it no longer counts, and a later `/nick` no longer waits behind it.

Typing the name you already have sends nothing, unless it is over 4,092 bytes
long: such a name is always sent. While an earlier `/nick` still waits, it waits
behind it, so the last name you typed wins. `/nick` alone says `/nick <name>`.

### Completing a command: `/`

Typing `/` as the first character of the draft (or pressing `/` in the
messages or the sidebar cursor, above) opens a small list right above
the input of apron-tui's own commands, each with its help text (some of them
go to the server instead when it takes them, as above); typing narrows it to
the names that start with what you typed (`/rea` lists `/read` and
`/read all`), and a space keeps it open only while the text still starts a
listed name (`/set ` lists `/set return`; `/nick ` closes it).

`↑`/`↓`, `Ctrl+P`/`Ctrl+N` and `Tab`/`Shift+Tab` move the `▶` and wrap at the
ends (`Ctrl+N` and `Ctrl+P` switch no room while the list is open), and
`Esc` closes it and keeps your text (in the line for one command, above, it
ends the line).

`Enter` runs these commands, which take no words, at once: `/keys`, `/help`,
`/prefs`, `/log`, `/mouse`, `/reconnect`, `/refresh`, `/unmute`, `/read`, `/read
all`, `/members` and `/notify test`. For half a second after that, `Enter` does
nothing, so that a second press does no harm; after `/members`, for a full
second in its list, and each `Enter` in that time starts it again. With text
after the cursor nothing is run. On any other command, `/leave` and `/quit`
too, `Enter` puts the chosen name in the draft, followed by a space, and sends
nothing; the list stays closed after the choice, so the next `Enter` sends what
you chose. The bar says `Enter run` or `Enter choose` accordingly. With the
whole name typed (`/quit`), `Enter` sends the line as it does with no list.
Once closed with `Esc`, it stays closed while you go on typing that word; `Tab`
opens it again on a word it completes; elsewhere it does nothing, but in the
path of an [`/upload`](#sending-a-file-upload).

In any of these lists, a choice that doesn't fit in what is left of the input
(it holds 256 Ki characters) is not put in: the list stays open, and the bar
says `the input is full; not inserted`.

No list opens for `//`, a draft with a line break, a paste (which closes an
open one), or when no name starts with what you typed: `Enter` then sends the
line as before. A paste the terminal does not mark (see [Pasting](#pasting))
arrives as typed keys, so it can open the list, and a line break at its end
then chooses a row instead of sending.

`←`, `→`, `Ctrl+J`, `Shift+↑`/`Shift+↓` and `PgUp`/`PgDn` close it and do what
they do in the input, as do the keys that move by a word, a line or a row
(`Ctrl+A`, `Ctrl+E`, `Home`, `End` and the word keys). A list closed this way
stays closed for that word until you press `Tab`, as after `Esc`. The keys that
move by a word, a line or a row open no list either, nor do `↑`, `↓` and a tap
on the draft: a word they reach from outside it waits until you type or press
`Tab`. But a tap that comes back to the input from the messages or the room
list shows a list that `i` would show again, if the cursor is still in its
word. Going to another room and back opens the list of commands again, whether
a key moved in the word or not; a `#`, `@` or `:` word then waits until you
type or press `Tab`. `Ctrl+W`, `Alt+Backspace` and `Delete` leave the list to
follow the text; where the terminal cannot tell `Ctrl+J` from a Return that
sends `\n`, `Ctrl+J` is `Enter` while the list is open; `Ctrl+O`, `F1`,
`Ctrl+/`, `F2` and `F3` close it and open their overlay, as does `Ctrl+K` with
no text after the cursor (with text there it deletes, and the list follows);
`Ctrl+U` closes it, and `Ctrl+Y` and `Ctrl+Z` close it when they change the
text; `Ctrl+X`, `Ctrl+L` and `Ctrl+T` leave it open, and it closes when [your
editor](#writing-in-your-editor) opens; `Alt` with a key it has no use for is
`Esc`, then the key ([tmux](#tmux) names the keys that then do nothing).
Taps and the mouse wheel do nothing while it is open.

When the server offers its commands (the `ext:command_list` extension), they
are listed after apron-tui's own, each as `/name hint` with its description:
the server is asked at the first `/` you type or open with `Tab` on each
connection, and again at the next `/` after the list is dropped (below),
except when it is dropped because the server stopped offering its commands:
then nothing is asked until the server offers them again, and a dim `asking
<server>…` row shows under the list until it answers, unless a list kept from
an earlier connection is shown (shown alone, as for `/emb`, `Enter` sends the
line as typed). In a short terminal, a list with room for one row leaves the
`asking` row out while a command matches.

A server command whose first word is one apron-tui always runs itself (`/keys`,
`/prefs`, `/log`, `/quit`, `/mouse`, `/reconnect`, `/refresh`, `/read`,
`/add-server`, `/nick`, `/members`, `/upload`, `/notify`) or `/set return` is
not listed; `/help`, `/status`, `/mute`, `/unmute`, `/join`, `/create`,
`/create-private`, `/thread`, `/leave`, `/rename`, `/topic`, `/invite` and
`/remove` show once, as apron-tui's; other forms, such as `/set` and
`/help topics`, are listed. A name with characters that cannot be typed safely
is marked `[≈]` (`[~=]` with `--ascii`) and `Enter` on it inserts nothing.

`Enter` on the start of a listed name (`/emb`) puts the whole name in the
draft and sends nothing; the name in full sends it, unless it also starts one
of apron-tui's own names: `/set` puts `/set return ` in the draft, and `Esc`,
then `Enter` sends the server's `/set`.

The list is kept across a reconnect with the same user id, and asked again at
the first `/`; it is dropped when the user id changes (also for the same
account, and on each connection of a guest without a token), on sign-out, and
when the server stops offering its commands. If the server does not answer
within 30 s, or answers badly, the server's log (`F3`) has a line, and until
the next connection only apron-tui's commands are listed, or the list kept
from an earlier connection.

### Completing a room: `#`

Typing `#` at the start of a word (the start of the draft, or after anything
but an ASCII letter or digit, or another `#`: `(#ops` and `see #ops` open it,
`tag#ops` does not; a paste never opens it, nor does the path of an
[`/upload`](#sending-a-file-upload)) opens the same kind of list,
titled `rooms`, above the input at the `#`: the joined rooms and threads of
the server in view, in the sidebar's order, each as `#room_id` and its name.

A room matches when its ID or its name starts with what you typed after the
`#`, ignoring case (`#des` finds `design-reviews`); `#` alone lists them all,
and a server with many rooms lists the first 200 (`1–8 of 200+`).

The keys are those of the command list: `Enter` puts `#room_id` and a space in
place of the text from the `#` to the cursor (the text after the cursor stays)
and sends nothing, `Esc` closes it for that word, `Tab` opens it again, and a
`#room_id` typed in full, as the server writes it, sends with `Enter` (the `▶`
starts on that room, when it is among the rooms listed; typed in another case,
`Enter` puts the server's form).

Moving the cursor onto a `#` word, recalling a message from the input history,
or moving to another room whose draft ends in one does not open the list;
typing in the word or `Tab` does.

A room whose ID cannot be typed safely, or cannot be written as `#id`, is
marked `[≈]` (`[~=]` with `--ascii`); `Enter` on it, also with its ID typed in
full, inserts nothing, sends nothing, and the status bar says why.

An ID may hold a `:` (`#ops-:eu`): while the word lists a room, it is the `#`
word, so `#ops-:e` lists that room. A `:` inside a `#` word lists emoji only
when no room matches the `#` word, and emoji show from two characters (as
elsewhere), unless the list was already shown on that word. The two are one
word: `Esc` closes both, and the list follows when rooms join or leave.

### Completing a person: `@`

Typing `@` at the start of a word (the start of the draft, or after anything
but an ASCII letter or digit: `(@bo` and `é@bo` open it, `foo@bo`, `@&ops` and
an `@` inside a URL do not; a paste never opens it) opens a list titled
`people`, above the input at the `@`: the members of the room in view, except
you, each as `@user_id` and, dim, their name (left out when it is the ID, case
ignored, or shows nothing). In a public thread its parent's members are listed
too. In a room you have not joined it opens only in a message, an edit or the
caption of an `/upload`, with the people [a message there can
mention](#posting-in-a-room-you-have-not-joined).

A person matches when their ID or their name starts with what you typed after
the `@`, ignoring case (`@bo` finds `bob`, `bobby` and, by her name, `u_42`
"Bo Peep", but `@pe` does not find her); the ID typed in full comes first,
then IDs that start with it, then names, and at most 200 are listed.

The list opens in a message, in a line sent to the server as a command (`/kick
@bo`), in `/remove` and in the caption of an `/upload`, not in `/invite` or in
another command apron-tui runs itself (`/topic`, `/nick`, ...). `Enter` puts
`@user_id` and a space in place of the word and sends nothing; the token is
then drawn in cyan as a mention, and a `@user_id` typed in full, your own too,
sends with `Enter`. The keys, `Esc`, `Tab`, a paste, a cursor move and a
recalled draft are those of the `#` list. In a message or an edit, an
`@user_id` inside an escape that is drawn as `␛` (such as one written
`&#27;]0;…`) stays plain and pings no one. One like that with no end takes the
rest of its line, up to the next escape, so an `@user_id` there is inside it
too. A line sent as a command keeps every `@user_id`.

An ID that looks like another person's (`alice` and `aIice`) is marked `[≈]`
(`[~=]` with `--ascii`) and says `looks like @…`; each inserts its own ID. One
that cannot be typed safely or written as `@id` is marked too, and `Enter` on
it inserts nothing and says why in the status bar.

### Completing an emoji: `:`

Typing `:` at the start of the draft or after anything but an ASCII letter or
digit (`(:ta` and `::ta` open it, `10:30` and `https:` do not, nor does one in
the path of an [`/upload`](#sending-a-file-upload)) and then two
characters of `a-z`, `0-9`, `_`, `+` or `-` opens a list titled `emoji`, above
the input at the `:`, of the emoji whose names match (`:ta` lists `:tada:` and
`:taco:`); `Tab` opens it after one character.

Each row is the emoji and its `:name:`: the name equal to what you typed
first, then the names that start with it, then those that contain it, each in
byte order (`+`, `-`, digits and `_` before letters: `flag_*` before `flags`),
all of them (`1–8 of 40`). Once open it stays open down to one character, and
closes at a bare `:`. `Enter` puts the emoji and a space in place of the text
from the `:` to the cursor and sends nothing, also when you typed the whole
name (`:tada` and `Enter` give `🎉 `); the other keys are those of the `#`
list. Typing the whole `:tada:` yourself stays text. The names are gemoji's;
each alias is a row (`:+1:` and `:thumbsup:`).

## Notifications and status

### Unread in Rex's panels

In a terminal that keeps program status records (Rex), while a mention, a
reply to you, or a message in a private room is unread (as the web client's
"Notify me about"; `notify_about` changes it), apron-tui keeps one record in
the terminal saying how many, such as `2 mentions · 1 reply`, so Rex shows it
on the tab and in its watch panel while you are in another tab. It holds only
counts, never a room name or message text, and goes once you have read them,
and when apron-tui exits.

Pausing notifications, or `dnd`, here or in another client (such as the web
client) takes it away, and a muted room counts only mentions. Terminals that
do not answer apron-tui's question at start (tmux, and so far every terminal
but Rex) get nothing; the marks in the sidebar stay. This is on by default.

### Unread in the window title

With `title_unread = true` in `config.toml`, the terminal's window title says
how many unread messages are for you, such as `apron-tui (3)`: mentions,
replies to you, and messages in private rooms (and in the rooms you joined,
when `notify_about` has `joined`), each once, on all your servers together.
`notify_about` chooses what counts, and a muted room, a pause and `dnd` act as
on the record above. The number stays while you look at apron-tui until you
read the messages; at zero the title is `apron-tui`. It rises at most once a
second and falls at once. It is off by default, holds only the number, and
works with `notify = []` and in any terminal that shows titles. In tmux, the
terminal around it shows the number only with `set -g set-titles on` in
`~/.tmux.conf`, inside tmux's own title.

A number may show for a moment and then go: at a start or a sign-in, before
the server's mutes and pauses have come, and for messages that arrive at
almost the same time in the room on screen, before they are drawn.

### The bell

If you turn it on (`notify = ["status", "bell"]` in `config.toml`), apron-tui
rings the terminal's bell for the same messages, unless that room is on screen
while you use the terminal. It rings for the room on screen too:

- while you are away or idle;
- while the help, the Preferences, the server panel, the member list, the room
  switcher, the input history or a message viewed as text (`v`) is open;
- when that room became current without a key, or you came back from a sign-in
  inside apron-tui (also one that failed or that you cancelled), until you
  press a key, use the mouse or come back to the window.

What arrived while you were disconnected, and the messages of a room you are
added to, ring once. It rings at most once a room in 10 seconds, and once a
second overall. Pausing notifications, `dnd`, and mutes silence it as they do
the record.

### Banners

A banner is your desktop's notification: it says who wrote, where and why,
while you are away from apron-tui. It is off by default. Turn it on in
`config.toml` (`e` in the Preferences, or any editor):

```toml
notify = ["status", "desktop"]
```

A banner has a title, `apron-tui · #ops`, with ` · <server>` after it when
apron-tui lists more than one server, and one line: `Ada mentioned you`,
`Ada replied to you`, `Private message from Ada` or `New message from Ada`.
It never holds the text of a message. Someone is named as in the message pane:
by their name, or as `Ada (@mallory)` when another user has the same name, or
when it starts with `~`, `@` or `#` or could pass for something of apron-tui's.
Someone whose name shows nothing is `@user_id`, the server itself is `~server`
or `~room`, and a message that names no sender is from `someone`. `;`, `<` and
`&` are left out of all names, so `R&D` shows as `RD`, and counts as the same
name as `RD`. A `[≈]` (`[~=]` with `--ascii`) after a person's or a room's ID
says that the ID is not quite what it seems: it looks like another person's, or
it holds characters that are not shown.

What arrived while you were disconnected is one banner for each room, which
says how many instead of who, such as `2 mentions, 5 private messages while
disconnected`. The first messages of a room that you join or are added to say
the same without the end, `3 private messages`, also when you were added while
disconnected. Only what `notify_about` has is counted, each message once: as a
mention, else, with `private`, as a private message in a private room or a
thread of one, else, with `joined`, as a message. With mentions left out of
`notify_about`, a mention counts as the kind its room gives; in a muted room
only mentions count. A reply to you has no count of its own here: it counts as
any other message of its room, so in a room that is not private only with
`joined`.

It comes for what [rings the bell](#the-bell), by `notify_about`, pauses,
`dnd` and mutes, whether or not `notify` has `"bell"`, and only while you are
away: the terminal lost focus, or you have not used a key or the mouse for
`idle_after`. While you use apron-tui there is none, also not for a room that
is not on screen. A terminal that reports no focus counts as in use until
`idle_after` has passed. None is sent while your editor or a sign-in has the
terminal, and none for those messages afterwards, unless the terminal then
loses focus again before apron-tui handles them.

Each message that counts sends a banner of its own, also right after another
in the same room. Your system's notification settings can group or silence
them. Against a flood, at most five banners go in any 10 seconds, over all
rooms and servers together; what comes past that is dropped, and no banner
follows for it. The sidebar still counts it, and so does the mark on the tab
in a terminal that shows one, if `notify` has `"status"`.

`"desktop"` works in Rex, Ghostty, WezTerm and foot (OSC 777), iTerm2
(OSC 9) and Kitty (OSC 99). apron-tui knows the terminal by its environment
(`TERM_PROGRAM` and the like), and else, as over SSH, asks it for its name
once. For a terminal it does not know, `"osc777"` or `"osc9"` in `notify`
sends that sequence anyway. The Preferences' `banner` row says what is in
use, or why it is off. A terminal may show no banner for the pane in front,
and your system's notification settings decide whether you see one at all. In
tmux a banner needs [settings of tmux](#banners-in-tmux).

### Trying it: `/notify test`

`/notify test` sends what `notify` has turned on, a banner and the bell, 5
seconds after `Enter`, so that you can switch to another app or tab first. The
status bar counts down (`test in 5 s: switch to another app`), and no key stops
it; another `/notify test` starts the 5 seconds again. The banner says
`apron-tui` and `This is a test`. It is sent while you use apron-tui too, and
whatever is paused, muted or on `dnd`, and it takes nothing from the limits of
the bell and the banners above. While the `/` list is open on its row, `Enter`
starts it after `/notify` alone too; with the list closed, `/notify` alone or
with other words only says `/notify test`.

The bar then says what was sent, such as `test sent: banner (OSC 777) and
bell`, or why nothing was, for example that your editor or a sign-in had the
terminal when the test was due. It stays until your first key, paste, click or
turn of the wheel that the bar shows it to, so you can come back to it later.
Closing a refusal's box, by `Enter`, `Esc` or a tap on it, leaves it, and so
does a click or the wheel that brings you back to the window, or comes within a
second of that.

The bar says at once, with no countdown, that there is nothing to test where
`notify` has neither a banner nor the bell, or has `"desktop"` without the bell
in a terminal that apron-tui does not know. The record of what is unread has no
test. `sent` means that apron-tui wrote it to the terminal: whether the
terminal, your system and any tmux between show it, only you can see.

### Banners in tmux

In tmux apron-tui wraps the banner so that tmux hands it to the terminal
around it. The wrapping needs no setting in apron-tui, but where apron-tui does
not know the terminal around tmux, `notify` has to name the sequence (below).
tmux itself needs, in `~/.tmux.conf`:

```
set -g allow-passthrough all
set -g focus-events on
```

- `allow-passthrough all` is tmux 3.4 or newer, and serves
  [pictures](#image-previews) too. With `on`, tmux passes a banner only while
  apron-tui's tmux window is the one that shows. tmux 3.3 has only `on`, and
  before 3.3 nothing needs setting: with either, count on a banner only while
  that window shows. `all` also lets programs in panes that don't show write
  to your terminal.
- `focus-events on` lets apron-tui see that the terminal lost focus. Without
  it, you count as away only after `idle_after`.

tmux hides the terminal around it, so `"desktop"` may not know it: apron-tui
then has only the variables that were set where tmux was started, which in a
tmux attached from another terminal may name the wrong one. `"osc777"` or
`"osc9"` in `notify` names the sequence. The bell is not wrapped.

Rex, Ghostty, WezTerm or iTerm2 started from a shell in tmux is not taken for
tmux. Another terminal started that way, such as Kitty or foot, is, and shows
no banner unless you start apron-tui there with `env -u TMUX apron-tui`.

### On a phone

Nothing that apron-tui writes to a terminal reaches a phone through Rex, which
shows no notifications there. A phone is told by the server instead: sign in to
the server's web client on the phone and allow notifications (on an iPhone,
after adding it to the Home Screen). The server must offer push. It may push
once every client that is connected is idle, which apron-tui says of you after
`idle_after` without a key or the mouse, not when the terminal loses focus, so
a phone can hear of a message that much later. `/notify test` does not reach a
phone.

### Pausing and muting

These are the server's settings, not `config.toml`'s, so they follow you to
the web client and your other devices. `p` in the Preferences pauses
notifications on every connected server that supports it, for 1 hour, 8 hours,
until 9:00, or until you resume (`Resume all` while one is paused); a server
that connects later is not paused. While a pause is on, the status bar says
`paused until 15:30` (or `paused (1 of 2)` when only some servers are).

In the sidebar cursor (`Left` in selection mode, 60 columns or wider), `m`
mutes the room under the cursor for 1, 2 or 8 hours or until you unmute it, or
unmutes it; a muted room shows `🔕` (ASCII `[m]`) and is dim, and only mentions
ring or send a banner there. Muting a room mutes its threads; `m` on such a
thread offers to unmute the room.

Nothing changes on the screen until the server confirms it, and if it refuses
(too many requests, too many muted rooms) the status bar says so and that
nothing changed. apron-tui keeps at most 5 000 muted rooms per server (and 1
MiB of their ids): past that, a room the server mutes, even with `m`, stays
unmuted on the screen and still rings, with no word in the status bar.

`/mute` and `/unmute` in the input do the same for the room or thread in view,
which is how it works under 60 columns, where there is no sidebar: `/mute`
mutes it until you unmute, `/mute 90` for 90 seconds, `/mute 30m` for 30
minutes, `/mute 2h` or `/mute 1h30m`. In a thread muted with its room,
`/unmute` unmutes the room. A server whose server frame lists no `status` gets
them as commands if it takes commands; if it takes none either, they say
`<server> has no mutes.` A mute or a status that a server which lists no
`status` sends back is not shown or applied: the room is not marked muted, and
it rings as before.

### Your status: `/status`

Online, Do not disturb, Invisible or None. It is kept by each server with your
account, others see it, and it can differ from one server to the next, so you
set it on the server's heading in the sidebar: in the sidebar cursor, `k` from
a server's first room goes onto its heading, and `s` there offers what that
server takes, each with what others see (Do not disturb: they see `dnd`, and
nothing rings for you; Invisible: they see you offline, and notifications ring
as usual; None: no status).

The heading shows it after the host (nothing for Online), and the status bar
says `dnd` while Do not disturb is on. Nothing changes on the screen until the
server answers; a server that keeps another value is shown as it is, and the
status bar says so.

`/status online`, `/status dnd`, `/status invisible` or `/status none` in the
input does the same for the server in view, which is how it works under 60
columns, where there is no sidebar; a value the server does not take says so
and sends nothing. As for `/mute`, a server whose server frame lists no
`status` gets it as a command if it takes commands (what it sends back is not
shown or applied either), and otherwise it says `<server> has no status.`

## Panels

### Preferences: `F2`

`F2` (or `,` in selection mode and the sidebar cursor) shows every setting of
`config.toml` with the value in effect, where it comes from (`config.toml`,
`default`, the locale, `NO_COLOR`, or `/set` or `/mouse` until
quit), what it does and the values it takes; whether the record in Rex's
panels is on, and which banner is sent; and, for each server, what it holds:
your status, notifications paused, muted rooms.

In it, `e` opens `config.toml` in your editor (`$VISUAL`, else `$EDITOR`, else
`vi`) and applies it when the editor exits (a `Ctrl+C` there goes to the
editor, and apron-tui stays); when there is no `config.toml`, it first creates
one with every setting commented out (as [`apron-tui config
init`](COMMANDS.md#apron-tui-config) does); a `config.toml` that is not a
regular file (a named pipe, a device, a socket, a directory, or a link to one)
starts no editor, and the notice says why; `r` reads the file again and
applies it, after you edit it somewhere else. The settings that changed are
marked with ✓. While the marks show, `r` on the same file keeps them and says
when it was applied, such as `Already applied at 16:13: auto_pictures.`
Opening the Preferences again, or another `e`, clears them.

A file that does not load changes nothing, and it says why. An editor that
exits with an error (`:cq` in vim) applies nothing.

For an editor that opens a window, use its wait flag: `VISUAL="code -w"`. Keys
it does not know are named, in case of a typo. When the file has changed since
it was read, it says so. `servers.toml`, the locale and `NO_COLOR` still need
a restart. `Esc` or `q` closes it.

### Server panel: `F3`

`F3` (not over the help, the
Preferences, the switcher, the input history, the member list, a y/N question or
a menu) shows
one server (`/log` in the input opens it too, on the current room's server;
`Esc` goes back to typing; `/log` with anything after it is refused, and is
never sent to the server, while `/server` goes to the server as before): its
address (without the query), title, description when the server sends one with
text to show (its markdown drawn as in a message; an HTML tag shows as its
text), protocol and state, and since when it is live, the account you are signed
in with (`token · @you`, `guest · @you`, or `guest · @you · new each connection`
for a guest the server gave no token; `signed out`, or `not yet` until you are
signed in; never a token), the server's capabilities, and the server's state
directory (`servers/<key>/`: its account and saved state; its logs are in
`logs/<key>/`); then its log, newest last, each line with its local time:
connecting, the server's answer, whom you are signed in as, the room list, live,
and after a reconnect how long it took; why a connection ended, in the same
words as `--debug`'s `debug.log` (`the server closed the connection (1012
service restart …)` for a restart, `connection lost (reset)` for a drop) and
when the next try comes; a sign-out or disconnect and why; a change of account,
and a guest's new identity on a new connection; the capabilities the server
added or removed; warnings; a room whose history could not be recovered; the
server's notices without a room; its errors, `server error: <message>`; and each
command sent to the server once it ends, with its room and how it ended
(`#general › /kick @bob — Only moderators can kick`), and under it the first 3
lines of the server's private answer that came while it waited (the
answer still shows in its room). After `d` or `e` on a command the server
can still answer on this connection, private answers in its room go under
no command's line until a later command there has ended with the server's
result or error (`rate limited` ends none), the connection ends or you
sign in again: apron-tui can't tell a late answer from the next one's. The
same goes for commands with no room, after one is dropped with no reply.

The log keeps a server's last 500 lines while apron-tui runs, in memory only.
It opens on the server of the sidebar cursor's row, else the current room's,
else the first server. `Tab` and `Shift+Tab` go to the next or previous
server; `j`/`k`, `Space`/`b`, `g` and `G` scroll it; `Esc` or `q` closes it.

## Terminals and multiplexers

### Color and ASCII

`NO_COLOR` (any value) draws without color: the mode badge is in reverse
video. A locale that is not UTF-8 (`LANG=C`, or none set) draws ASCII instead
of line and other symbols. `config.toml` changes this and more: see
[Settings](CONFIGURATION.md#settings). Both apply to the sign-in screen too
(`login`, and signing in from the UI), which shows the server's welcome
formatted.

### tmux

In tmux, a lone `Esc` arrives only after tmux's `escape-time`
(`set -sg escape-time 10` in `~/.tmux.conf` shortens it); `Up` in an empty
input enters selection mode without the wait, unless `up_edits_last` is set.
The other way round, `Esc` then a key typed quickly can arrive as `Alt` and
that key: in the input, apron-tui takes an `Alt` key it has no use for as
`Esc`, then the key (`Alt+D` then drops no unsent message). `Alt+←`, `Alt+→`,
`Alt+B`, `Alt+F` and `Alt+Backspace` edit the input instead (see [Typing and
sending](#typing-and-sending)), so `Esc` then one of those keys typed quickly
moves or deletes a word. Where the `Esc` stays in the input (it closed a list,
or cancelled a reply, an edit or a thread's title), `Delete`, `Home`, `End`,
`Ctrl+A`, `Ctrl+E`, `Ctrl+W`, `Ctrl+K`, `Ctrl+U`, `Ctrl+Y`, `Ctrl+Z`, `Ctrl+X`,
`Ctrl+G`, `Ctrl+←` and `Ctrl+→` do nothing after it: `Esc` then `Delete` typed
quickly cancels the reply and deletes no text. `Esc` then `↑` can arrive as
`Alt+↑`, the previous room; your draft stays in the room you left. For
[`y`](#copying-a-message-y), [`o`](#the-links-of-a-message-o) and the sign-in
link to reach your clipboard,
tmux needs `set -g set-clipboard on`. For sharp pictures it needs
`set -g allow-passthrough on`: see [Image previews](#image-previews). For
banners it needs `allow-passthrough all`, which serves pictures too, and
`focus-events on`: see [Banners in tmux](#banners-in-tmux).

### zellij

In zellij, until you lock it, its default keys take `Ctrl+T`, `Ctrl+N`,
`Ctrl+P`, `Ctrl+H`, `Ctrl+O`, `Alt+Up` and `Alt+Down` for zellij itself, so
they don't reach apron-tui. Each has another way: `/reconnect` in the input
for `Ctrl+T`; `Ctrl+K` for `Ctrl+O` (in the input only with no text after the
cursor: with text there it deletes, so press `Esc` first, to the messages);
`Ctrl+K`, `n`, or `1`–`9` in selection mode or the
sidebar cursor, to change rooms;
`↑`/`↓` in the switcher, the history list and the command list; `Ctrl+R` for
the input history; `Backspace` for `Ctrl+H`, except in a terminal that sends
`^H` for Backspace. It takes `Alt+←`, `Alt+→` and `Alt+F` too: `Ctrl+←` and
`Ctrl+→` move by a word instead, or `Alt+B` to the left. zellij also takes
`Alt` with `h`, `j`, `k`, `l` and a few other letters, so `Esc` then one of
them typed quickly can move zellij's focus instead (`Up` in an empty input
enters selection mode without `Esc`, unless `up_edits_last` is set), and in
`apron-tui keys --record` it takes `Ctrl+B`.
To pass every key but `Ctrl+G` to apron-tui, press `Ctrl+G` to lock zellij
(again to unlock it); zellij's "Unlock first" key preset starts locked.
apron-tui's own keys cannot be changed yet.
