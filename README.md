# apron-tui

A terminal client for the [Apron](https://github.com/shazow/apron) chat
protocol, written in Go. It is built to run inside a terminal multiplexer
(such as rex) on a headless machine, viewed from a phone or another computer.

**Status: early.** The full-screen chat UI is being built: it opens and
connects, but shows no rooms or messages yet. What works today:

| Command | What it does |
|---|---|
| `apron-tui` | Opens the chat UI (an early shell; see below). |
| `apron-tui login` | Signs in to a server with a passkey and stores the account. |
| `apron-tui tail` | Signs in and prints the live messages of a server, one line each. |
| `apron-tui logout` | Removes the stored account and local state of a server. |
| `apron-tui check` | Shows a server's protocol version and capabilities, without signing in. |
| `apron-tui config init` | Creates a `config.toml` that lists every setting, commented out. |

Coming next: rooms, messages, and sending, in the UI.
The plan is in [docs/PLAN.md](docs/PLAN.md); what each step means is in
[docs/DESIGN.md](docs/DESIGN.md) §12.

## Build

Go (the version in `go.mod`) and the spec submodule:

```sh
git submodule update --init
go build -o apron-tui ./cmd/apron-tui   # or: make
./apron-tui --help
```

For a Raspberry Pi (64-bit), `make pi`, which writes `./apron-tui-linux-arm64`
(`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o apron-tui-linux-arm64
./cmd/apron-tui`), so it doesn't overwrite this machine's `./apron-tui`.

It runs on Linux and macOS. On Windows, run the Linux build in WSL; there is
no native Windows build.

## Server addresses

An address is a WebSocket URL such as `wss://chat.example/ws`. A bare host name
means `wss://<host>/`, so a server whose chat endpoint has a path needs it:
`chat.example/ws`. `ws://` (no encryption) works only for a server on this
machine (`localhost`, `127.0.0.1`, `::1`). Anything else, a server on your LAN
included, should use `wss://`. A `ws://` address of another machine is an
insecure connection: the token and every message cross the network in
clear text. `login`, `tail`, and `check` ask first, every time (the UI
asks in its status bar, see below):

```text
ws:// to another machine is not encrypted: your token and every message cross the network in clear text.
Insecure connection to ws://192.168.1.10:8080/. Do you wish to continue? [y/N]
```

Type `y` (or `yes`) and Enter to connect; Enter alone, or anything else, is
no. What you typed before the question is not taken as the answer. The
answer is never saved. Without a terminal to ask on (stdin and stderr), the
answer is no. `--insecure` answers yes ahead of time, for development.

An address may carry a secret in its query (`wss://chat.example/ws?key=…`).
`login`, `tail`, `logout` and `check` print an address without its query,
and so do the UI's own lines. A command printed for you to copy shows `?…`
in its place, and the first one in a run is followed by `(the address's
query is hidden: type it in place of ?…)`. In the UI the note shows in
each sign-in's pane, and in the status bar beside the command. What is
stored and what is dialed keep the whole address.

## `apron-tui` (the UI)

```text
apron-tui
```

With no command, apron-tui opens the full-screen UI. It connects to every
server in `servers.toml` that has a stored account (from `login` or
`tail --save`), and lists each server in the sidebar; a server without an
account shows `signed out`. A server it cannot connect shows `not
connected`, with why in the status bar, such as an account file from a
newer apron-tui. With no server at all, it opens a welcome screen that
explains addresses.

**Signing in from the UI:** type an address on the welcome screen and press
`Enter`, or press `Enter` on a signed-out server: on its name in the
sidebar (`←` from the messages, then `↑`/`↓` to it), or in the empty input
when there is no room yet. The UI steps aside and the sign-in runs on the
plain terminal, as `apron-tui login` does, under the line `Signing in to
<address> · Ctrl+C cancels`. When it ends, the UI comes back at once: the
status bar says who signed in, and the server connects; or it says why
not (on the welcome screen, under the address, which is kept for you to
fix), or `sign-in cancelled`. `Ctrl+C`, `Ctrl+D` or `Esc` cancel the
sign-in only, never the UI; your drafts and unsent messages stay as they
were, and a failed message of that server stays failed until you sign in
and press `R` on it. A notice worth keeping, such as a token that is the
only way back into the account, is also left in the messages. The sign-in
does not use `$APRON_TOKEN`.

**Adding a server from the UI:** type `/add-server <address>` in the
input and press `Enter`, such as `/add-server chat.example` (a host name
becomes `wss://chat.example/`, as on the welcome screen). It runs the same
sign-in; on success the server goes last in the sidebar and connects, the
view moves to its first room when its room list arrives (unless you have
moved first, typed or sent something in the room you are in, or that list
has no room; with help or another overlay open, once you close it), and
the line leaves the input. A failure, a cancel or a no says
why in the status bar, and the line stays in the input for you to fix. An
address already listed is that server's: a signed-out server, or one
shown as `not connected: <reason>` (such as an account file of a newer
version), signs in again; one you said no to as insecure is asked about
again; and any other says `<server> is already listed` and shows its first
room, a titled server named by its title and host (`Home Lab
(home.example) is already listed`). The line is never sent to a server,
also once commands come.

**Insecure servers in the UI:** before it signs in to, or connects, a
`ws://` address of another machine, the UI asks in the status bar:
`insecure connection to ws://192.168.1.10:8080/: connect? y/N`. It asks
about each such server at the start, one at a time, every run; a no
leaves the server `not connected` until the next run, or until you ask
again with `/add-server` and its address.

So far the UI lists your rooms, shows their messages, and sends yours,
your replies and your reactions. What it has:

- **Typing and sending:** type in the input at the bottom and `Enter`
  sends to the room in view. `Ctrl+J` (or `Shift+Enter` and `Alt+Enter`,
  where the terminal sends them) starts a new line; the input grows with
  its text up to a third of the screen, and then the rule above it says
  how many lines are out of view (`↑ 5 more`); on a screen of 4 to 7
  rows, which has no rule, the input shows one line, and the status bar
  says how many are out of view at its right, where the key hint goes
  (**Layouts by width** says what keeps its place there). `←`/`→` move
  in the text,
  `↑`/`↓` move between its lines, `Backspace` (or `Ctrl+H`) deletes, and
  `Ctrl+U` deletes the line the cursor is on. Each room keeps its own
  draft while apron-tui runs.
- **Unsent messages:** until the server has your message, it is a dim
  row at the bottom of its room, with what it waits for where a message
  has its time: `sending…`, `queued (offline)` while the connection is
  down (it is sent when apron-tui is connected again), `rate limited —
  sending again in 45s`, `waiting for the message above`, `no reply yet`.
  If the server refuses it, the row turns red and says why
  (`failed: …`), and the text stays. `↑` in an empty input selects the
  newest of them (with `up_edits_last` in [Settings](#settings), it
  puts that one's text back into the input instead, unless one failed
  or has no reply: the status bar then says `↑ retry or discard`); on
  the selected row, `R` retries, `x` discards it, and `e` puts its text
  back into the input to change and send again; the status bar lists
  what the row offers. After the server's session closed for good, `R`
  here and on a `history unavailable` row sends nothing and the status
  bar says `<server> is not signed in: nothing sent`. The status bar
  counts them (`3 unsent · 1 failed`) and says `no reply` while one has
  waited for the server for a few seconds. A message the server took
  but did not send back shows as `sent · it shows here when the room
  reloads`. `Ctrl+C` with unsent messages asks in the status bar
  `quit and drop 2 unsent? y/N`; a second
  `Ctrl+C` quits too, and the unsent messages are lost.
- **A line that starts with `/`** is a command (not while you edit a
  message: see Editing). The commands that run
  in apron-tui are `/add-server <address>` (above), `/read` and
  `/read all` (under "Unread messages", below), `/reconnect` (as
  `Ctrl+T`, under "Other keys"), `/mouse` (as `Ctrl+Y`, under "Mouse"),
  `/keys` (the help, as `?` or `F1`), `/quit` (as `Ctrl+C`, with its
  question when messages are unsent), `/nick` (below), `/status`,
  `/mute` and `/unmute` (below; on a server whose server frame lists no
  `status` but that takes commands, these three go to the server as
  commands instead), `/join`, `/leave`, `/create`, `/create-private`,
  `/thread`, `/rename`, `/topic`, `/invite` and `/remove` (below), and
  `/set return lf`
  (and `/set return cr`), for a
  terminal where Return makes a new line instead of sending (some phone
  keyboards send `Ctrl+J`'s byte for Return; the status bar then says
  `Return made a new line? /set return lf`). It lasts until apron-tui
  quits; `return_key` in [Settings](#settings) keeps it. Any other line
  that starts with `/` goes to the server as a command, with its line
  breaks, in the room in view: `/help`, say, which asks the server for
  its commands (and adds a line that names `/keys`). A command that
  names someone, such as `/kick @bob`, needs mentions, which come in a
  later version: until then the server answers with its usage. A
  command waits in the room's queue behind what you sent before it,
  with a row like a message's: `R` retries it (as for a message, above),
  `x` discards it, `e` puts it back in the input. When the server has
  run it, the row becomes a dim line `› /help`; the server's answer
  comes as a notice under it, and an error from the server goes on that
  line (`› /nosuch — Unknown command /nosuch; try /help` from aprond).
  When you are still in that room and the input is empty, the error also puts
  the command back in the input; otherwise it is in the input history
  (`Alt+Up`), unless you typed it before the sign-in finished. A
  command with no room in view has no row: the status bar says
  `› /help` while it waits. With no answer 30 seconds after it was
  sent, once the server has been heard from since it was sent, it is
  dropped, as are
  `/join`, `/leave`, `/create`, `/create-private`, `/thread`, `/rename`,
  `/topic`, `/invite` and `/remove` (below), which have no row either: the bar
  says `/join #ops: dropped, no reply in 30 s; the server may still do
  it; it is in the input history`, and a command with no room gets
  `(no room) › /help — dropped, no reply in 30 s` in the server log.
  Being heard from says only that the connection was alive after the
  command was sent: one that goes silent just after still drops it. If
  nothing was heard since, it waits, and is sent again after the
  reconnect when that comes within 60 seconds of sending; later it
  fails (`/join #ops failed: …; it is in the input history`). A
  dropped `/join` or
  `/create` doesn't open its room. A server with no commands says
  `this server has no commands (// sends it as a message)` for a line
  it would send, and
  nothing is sent; the commands above that run in apron-tui still run
  there (`/status`, `/mute` and `/unmute` say the server has no status
  or no mutes when its server frame lists no `status` either).
  Start a line with `//` to send a message that starts with `/`.
  After a sign-out or a closed session, a message, a command and
  `/nick` send nothing and keep the line: the bar says `<server> is not
  signed in: nothing sent` (`/read` says `not connected`), and a bare
  `/help` opens the local help.
  `/upload` and `/notify` come in a later version.
- **Completing a command:** typing `/` as the first character of the
  draft opens a small list right above the input of apron-tui's own
  commands, each with its help text (some of them go to the server
  instead when it takes them, as above); typing narrows it to the
  names that start with what you typed (`/re` lists `/reconnect`,
  `/read` and `/read all`), and a space keeps it open only while the
  text still starts a listed name (`/set ` lists `/set return`; `/nick `
  closes it). `↑`/`↓`, `Ctrl+P`/`Ctrl+N` and `Tab`/`Shift+Tab` move the
  `▶` and wrap at the ends (`Ctrl+N` and `Ctrl+P` switch no room while
  the list is open), `Enter` puts the chosen name in the draft, followed
  by a space, and sends nothing, and `Esc` closes it and keeps your
  text. After a choice the list stays closed, so the next `Enter` sends
  what you chose (`/read`, not `/read all`). With the whole name typed
  (`/quit`), `Enter` sends the line as it does with no list. Once closed
  with `Esc`, it stays closed while you go on typing that word; `Tab`
  opens it again on a word it completes, and does nothing elsewhere. No
  list opens for `//`, a draft with a line break, a paste (which closes
  an open one), or when no name starts with what you typed: `Enter` then
  sends the line as before. A paste the terminal does not mark (see
  Pasting) arrives as typed keys, so it can open the list, and a line
  break at its end then chooses a row instead of sending. `←`, `→`,
  `Ctrl+U`, `Ctrl+J`, `Shift+↑`/`Shift+↓` and `PgUp`/`PgDn` close it and
  do what they do in the input; where the terminal cannot tell `Ctrl+J`
  from a Return that sends `\n`, `Ctrl+J` is `Enter` while the list is
  open; `Ctrl+K`, `F1`, `F2` and `F3` close it and open their overlay;
  `Ctrl+L`, `Ctrl+T` and `Ctrl+Y` leave it open; `Alt` with a key it has
  no use for is `Esc`, then the key. Taps and the mouse wheel do nothing
  while it is open. When the server offers its commands (the
  `ext:command_list` extension), they are listed after apron-tui's own,
  each as `/name hint` with its description: the server is asked at
  the first `/` you type or open with `Tab` on each connection, and
  again at the next `/` after the list is dropped (below), except when
  it is dropped because the server stopped offering its commands: then
  nothing is asked until the server offers them again, and a dim
  `asking <server>…` row shows under the list until it answers, unless a
  list kept from an earlier connection is shown (shown alone, as for
  `/emb`, `Enter` sends the line as typed). A server command whose
  first word is one apron-tui always runs itself
  (`/keys`, `/quit`, `/mouse`, `/reconnect`, `/read`, `/add-server`,
  `/nick`), `/upload`, `/notify` or `/set return` is not listed;
  `/help`, `/status`, `/mute`, `/unmute`, `/join`, `/create`,
  `/create-private`, `/thread`, `/leave`, `/rename`, `/topic`,
  `/invite` and `/remove` show once, as apron-tui's;
  other forms, such as `/set` and `/help topics`, are listed. A
  name with characters that cannot be typed safely is marked `[≈]`
  (`[~=]` with `--ascii`) and `Enter` on it inserts nothing. `Enter` on
  the start of a listed name (`/emb`) puts the whole name in the draft
  and sends nothing; the name in full sends it, unless it also starts
  one of apron-tui's own names: `/set` puts `/set return ` in the draft,
  and `Esc`, then `Enter` sends the server's `/set`. The list is kept
  across a reconnect with the same user id, and asked again at the
  first `/`; it is dropped when the user id changes (also for the same
  account, and on each connection of a guest without a token), on
  sign-out, and when the server stops offering its commands.
  If the server does not answer within 30 s, or answers badly, the
  server's log (`F3`) has a line, and until the next connection only
  apron-tui's commands are listed, or the list kept from an earlier
  connection.
- **Completing a room, `#`:** typing `#` at the start of a word (the
  start of the draft, or after anything but an ASCII letter or digit, or
  another `#`: `(#ops` and `see #ops` open it, `tag#ops` does not; a
  paste never opens it) opens the same kind of list, titled `rooms`,
  above the input at the `#`: the joined rooms and threads of the server
  in view, in the sidebar's order, each as `#room_id` and its name. A
  room matches when its ID or its name starts with what you typed after
  the `#`, ignoring case (`#des` finds `design-reviews`); `#` alone
  lists them all, and a server with many rooms lists the first 200 (`1–8
  of 200+`). The keys are those of the command list: `Enter` puts
  `#room_id` and a space in place of the text from the `#` to the cursor
  (the text after the cursor stays) and sends nothing, `Esc` closes it
  for that word, `Tab` opens it again, and a `#room_id` typed in full,
  as the server writes it, sends with `Enter` (the `▶` starts on that
  room, when it is among the rooms listed; typed in another case,
  `Enter` puts the server's form). Moving the cursor onto a `#` word,
  recalling a message from the input history, or moving to another
  room whose draft ends in one does not open the list; typing in the
  word or `Tab` does. A room whose ID cannot be typed safely, or
  cannot be written as `#id`, is marked `[≈]` (`[~=]` with `--ascii`);
  `Enter` on it, also with its ID typed in full, inserts nothing, sends
  nothing, and the status bar says why. An ID may hold a `:`
  (`#ops-:eu`): while the word lists a room, it is the `#` word, so
  `#ops-:e` lists that room. A `:` inside a `#` word lists emoji only
  when no room matches the `#` word, and emoji show from two
  characters (as elsewhere), unless the list was already shown on that
  word. The two are one word: `Esc` closes both, and the list follows
  when rooms join or leave.
- **Completing a person, `@`:** typing `@` at the start of a word (the
  start of the draft, or after anything but an ASCII letter or digit:
  `(@bo` and `é@bo` open it, `foo@bo`, `@&ops` and an `@` inside a URL
  do not; a paste never opens it) opens a list titled `people`, above
  the input at the `@`: the members of the room in view, except you,
  each as `@user_id` and, dim, their name (left out when it is the ID,
  case ignored, or shows nothing). In a public thread its parent's
  members are listed too. A person matches when their ID or their name
  starts with what you typed after the `@`, ignoring case (`@bo` finds
  `bob`, `bobby` and, by her name, `u_42` "Bo Peep", but `@pe` does not
  find her); the ID typed in full comes first, then IDs that start with
  it, then names, and at most 200 are listed. The list opens in a
  message, in a line sent to the server as a command (`/kick @bo`) and
  in `/remove`, not in `/invite` or in a command apron-tui runs itself
  (`/topic`, `/nick`, ...). `Enter` puts `@user_id` and a space in place
  of the word and sends nothing; the token is then drawn in cyan as a
  mention, and a `@user_id` typed in full, your own too, sends with
  `Enter`. The keys, `Esc`, `Tab`, a paste, a cursor move and a recalled
  draft are those of the `#` list. An ID that looks like another
  person's (`alice` and `aIice`) is marked `[≈]` (`[~=]` with `--ascii`)
  and says `looks like @…`; each inserts its own ID. One that cannot be
  typed safely or written as `@id` is marked too, and `Enter` on it
  inserts nothing and says why in the status bar.
- **Completing an emoji, `:`:** typing `:` at the start of the draft
  or after anything but an ASCII letter or digit (`(:ta` and `::ta`
  open it, `10:30` and `https:` do not) and then two
  characters of `a-z`, `0-9`, `_`, `+` or `-` opens a list titled
  `emoji`, above the input at the `:`, of the emoji whose names match
  (`:ta` lists `:tada:` and `:taco:`); `Tab` opens it after one
  character. Each row is the emoji and its `:name:`: the name equal to
  what you typed first, then the names that start with it, then those
  that contain it, each in byte order (`+`, `-`, digits and `_` before
  letters: `flag_*` before `flags`), all of them (`1–8 of 40`).
  Once open it stays open down to one character, and closes at a bare
  `:`. `Enter` puts the emoji and a space in place of the text from the
  `:` to the cursor and sends nothing, also when you typed the whole
  name (`:tada` and `Enter` give `🎉 `); the other keys are those of the
  `#` list. Typing the whole `:tada:` yourself stays text. The names
  are gemoji's; each alias is a row (`:+1:` and `:thumbsup:`).
- **Your name, `/nick <name>`:** sets your name on the server in view.
  It waits in the outbox with no row of its own: the status bar says
  `› /nick Ada` and counts it in `1 unsent` until the server answers
  (for at most 30 seconds after it is sent, below), and `Ctrl+C` asks
  about it as about a message. The server's answer
  changes your name everywhere (`<server>: your name is Ada.`; an
  answer without your name says nothing), or its error
  says why not (`› /nick Ada — <message>`). When the outbox gives it up
  (for example rate limited three times in a row, no answer before the
  connection dropped, or a sign-in as another user), the bar says
  `/nick Ada failed: <why>; it is in the input history`. With no answer
  30 seconds after it was sent, once the server has been heard from
  since, it is dropped: the bar says `/nick Ada: dropped, no reply in 30 s;
  the server may still do it; it is in the input history`, it no longer
  counts, and a later `/nick` no longer waits behind it. Typing the
  name you already have sends nothing; while an earlier `/nick` still
  waits, it waits behind it, so the last name you typed wins. `/nick`
  alone says `/nick <name>`.
- **Joining a room, `/join`:** `/join ops` (or `/join #ops`, or a
  room's ID) joins a room of the current server by its name, case
  ignored. It looks among the rooms you are in first: for one of them
  it moves the view there and says `already in #ops` (when the room
  came only after `looking for`, below, and you typed or moved since,
  the view stays). Then it looks in
  the last list of rooms you have not joined; when the name is in
  neither, it asks the server for that list once, with `looking for
  #ops…` in the status bar while it waits (the line stays in the input).
  Once the connection is up but not yet live (connected and waiting
  for the server, signing in or syncing), the line waits with `looking
  for #ops…` and looks once it is live. Before that, a dropped
  connection or a sign-in as another account ends it as it ends a wait
  for the list (below), a sign-out or a closed session says
  `<server> is not signed in: nothing sent`, and a server that drops
  rooms meanwhile says `<server> has no rooms` and sends nothing.
  While the connection is still dialing or waiting to reconnect, the
  list can't be asked for: a name neither has is joined as a room ID,
  as typed, if it has no spaces, and otherwise says `could not look up
  #my room on <server>: not connected`.
  Two rooms of one name say `#general matches 2 rooms: use the room_id`
  and send nothing. A found room waits in the outbox as a `/leave`
  does: the bar says `joining #ops…` and counts it in `1 unsent`. The
  room appears in the sidebar when the server says so, and opens, with
  no text; under an overlay (help, the switcher, the sidebar cursor,
  Preferences, …), a menu or a question it opens once that closes.
  If you type or move to another room before it opens, it doesn't: if
  you did so before the server answered, the bar says `joined #ops` for
  10 seconds or until the next key; after that, it says nothing, as
  when the connection ends after the server answered, unless the room
  was in the sidebar at that moment and is still there after the
  reconnect: then it opens.
  Scrolling, selection mode, help, and the switcher or sidebar cursor
  closed without moving to another room don't count as moving. An
  error always shows: `could not join #ops: <why>`, or, when the
  outbox gives it up, `/join #ops failed: <why>; it is in the input
  history`. A name with no
  spaces that no room has is joined as a room ID, as typed, and the
  server says whether it has one (`could not join #opps: <why>`); the
  list of rooms you have not joined may be cut short without saying so,
  so a room it lacks, a thread you have not joined among them, is
  joined by its ID. If you signed in as another account while it waited
  for the list, nothing is queued, a valid ID included, and the bar
  says `could not look up #ops on <server>: you are signed in as
  another account now`. A name with spaces that no room has says `no
  room #no such on <server>; Ctrl+K lists rooms to join`; when the
  list could not be had, `could not look up #no such on <server>:
  <why>`, with no hint. `/join` alone says `/join
  takes a room name`. A server whose session ended before any sign-in
  says `<server> is not signed in: nothing sent`. On a server without
  rooms the whole line goes to
  the server as a command, or, if the server takes no commands either,
  the bar says `<server> has no rooms`; a server that drops rooms while
  the list is asked for says `<server> has no rooms` too, and sends
  nothing. `//join` sends a message.
- **Making a room, `/create` and `/create-private`:** `/create vault`
  (or `/create #vault`) makes a room titled `vault` on the current
  server, and `/create-private vault` a private one; both make a
  top-level room, also when a thread is in view. The title is the rest of
  the line; a leading `#` is dropped. A title with nothing in it says
  `/create <title>` (`/create-private <title>` for that one), and
  nothing is sent. It waits in the outbox as a
  `/join` does: the bar says `creating #vault…` and counts it in `1
  unsent`. The new room opens when the server says it exists and it is in
  the sidebar, with no text, under the same rules as `/join` (typing or
  moving to another room first stops it; the bar then says `created
  #vault`). An error shows as `could not create #vault: <why>`; a server
  that cannot make rooms says `<server> cannot create rooms: nothing
  created`, one that has no private rooms `<server> has no private
  rooms: nothing created`. If the server makes a `/create-private` room
  public, the room is not opened, and the bar warns `#vault was created
  public on <server>; not opened: open it and /leave`
  (`/leave` leaves the room in view). On a server without rooms the line
  goes to the server as a command, or the bar says `<server> has no
  rooms`. `//create` sends a message.
- **Starting a thread, `/thread`:** `/thread Deploy` makes a thread
  titled `Deploy` under the room in view and opens it, nested under its
  room in the sidebar. From a thread, the new thread goes under that
  thread's room, beside it; if you have not joined that room, the new
  thread is listed as a room of its own, and the bar shows the room's ID
  for its name. A leading `#` stays (`/thread #412 fails`).
  A thread is private when the room or thread in view is, or any room
  above it that you have joined. With no title, or one that shows
  nothing in a thread's name (only `🔒` or `🔕`, or only invisible
  characters), it says `/thread <title>`, with no room in view `no room
  to start a thread in`, and nothing is sent. It waits in the outbox
  behind the room's unsent messages, and the bar says `creating #general ›
  Deploy…`, counted in `1 unsent`; it opens and reports errors as
  `/create` does (`could not create #general › Deploy: <why>`; a server
  that cannot make threads says `<server> cannot create threads: nothing
  created`, or `<server> cannot create a private thread here: nothing
  created`). If the server makes a private thread public, it is not
  opened, and the bar warns as for `/create-private`. On a server
  without rooms the line goes to the server as a command, or the bar
  says `<server> has no rooms`. `//thread` sends a message.
- **Renaming a room and setting its topic, `/rename` and `/topic`:**
  `/rename vault` (or `/rename #vault`) sets the title of the room or
  thread in view, and `/topic pager rota` its topic (the room's
  description); `/topic` with no text clears the topic. Only that field
  is sent. `/rename` with no title says `/rename <title>` and sends
  nothing; it never clears a title. The change waits in the outbox
  behind the room's unsent messages, as a `/leave` does (`renaming
  #ops…`, `setting the topic of #ops…`, `clearing the topic of #ops…`,
  counted in `1 unsent`), and then the bar says `renamed #ops to
  #incidents`, `set the topic of #ops to pager rota` or `cleared the
  topic of #ops (was: pager rota)`. A name or topic the room has already
  says `#ops already has that name; nothing sent` (`already has that
  topic`, `already has no topic`), unless an earlier change of the same
  field is still waiting, or the server is not connected or has not
  listed its rooms yet: then the line is queued, and the client checks
  again when its turn comes. An error
  shows as `could not rename #ops: <why>`; a server that cannot do it
  says `<server> cannot rename rooms: nothing changed` (`cannot change
  topics`), and one older than protocol 10, or one that names no
  protocol version, `<server> is too old to rename rooms: nothing sent`
  (`to change topics`). On a server without rooms the line goes to the
  server as a command, or the bar says `<server> has no rooms`.
  `//rename` and `//topic` send messages.
- **Adding and removing people, `/invite` and `/remove`:** `/invite
  @Carol` adds the person to the room or thread in view, and `/remove
  @Carol` removes them (one leading `@` is dropped). The person is found
  by user ID first, then by the name the client shows for them, case
  ignored, among the members of the rooms it holds on that server, so
  `@Bob Smith` finds a person called Bob Smith. When the name fits two
  or more people, the bar says `@Bob matches 2 people: use the user_id
  (u_17, u_42)` and nothing is sent; when it fits no one, a valid user
  ID is sent as typed. A person who joined within the last second, or
  past the first 50 000 people, may not be found by name yet. The bar
  names the person as messages do (`Carol`, or `Carol (@u_17)` when
  another person has the same name or the name starts with `~`, `@` or
  `#`). A person found by a name that is not their user ID is asked
  about first, in the status bar, since a user ID you typed may be
  someone else's name: `/invite @Carol` asks `add Carol (@u_17) to
  #ops? y/N` (a narrow bar: `add @u_17? y/N`), `/remove` asks `remove
  Carol (@u_17) from #ops? y/N`. User IDs that differ only by upper
  and lower case are different people, so `/invite @carol` that finds a
  Carol with the ID `CAROL` asks too. `y` sends it; any other key says
  `nothing sent` and keeps the line, except that keys in the question's
  first half second are ignored (`Ctrl+C` is not), and so is `Ctrl+J`
  where it is not your Return key. Such a person is then always followed
  by their ID (`adding Carol (@u_17) to #ops…`, and `added Carol
  (@u_17) to #ops` after). A `[≈]` after that ID (`[~=]` with `--ascii`)
  means that it is easy to take for what you typed:
  - It looks the same but is not: `/invite @alice` that finds someone
    named alice with the ID `aIice` (a capital I) asks `add alice (@aIice
    [≈]) to #ops? y/N`. An ID that looks the same for its first 5 cells
    or more, with such a look-alike among them, and differs after that is
    marked too. A blank more or less counts as a look-alike; a difference
    of upper and lower case alone, in the letters A to Z, does not.
  - It holds characters that are not shown.
  - It holds a `…` of its own (with `--ascii` also a `...`), so it reads
    like a shortened ID.
  - It is longer than 64 cells: what comes after them is not compared.

  An ID longer than 20 cells is cut at its end; when that would hide where
  it differs from what you typed, the bar shows its start and the part
  around that place instead, as in `@3f2a9…2-aa10ffee1235`, with the end
  cut too when more follows, as in `@3f2a9…c55-8d02-aa10…`. That place is
  the first difference that is more than a look-alike or upper and lower
  case; where the whole IDs look alike, it is the first of any kind. A
  long ID may differ in more places than the one shown. On a narrow
  terminal the question cuts the ID shorter, so that the mark and `y/N`
  always show.

  While the `@` popup is open in `/remove`, `Enter` first puts the
  chosen member's user ID in the line, and the next `Enter` removes them
  without asking. An ID you typed in full is removed on the first
  `Enter`; one that cannot be typed safely or written as `@id` is not
  put in the line, and the bar says why. `Esc` closes the popup, and the
  line runs as typed. The line waits in the outbox behind the room's
  unsent messages (`/invite @u_17` says `adding Carol to #ops…`,
  `/remove @u_17` says `removing Carol from #ops…`, counted in `1
  unsent`), and then the bar says `added Carol to #ops` or `removed
  Carol from #ops`. An error shows as `could not add Carol to #ops:
  <why>`; a server that cannot do it says `<server> cannot add people to
  rooms: nothing changed`, and one older than protocol 7, or one that
  names no protocol version, `<server> is too old to add people to
  rooms: nothing sent` (a line typed before the server said its version
  waits, and then says `could not add Carol to #ops: <server> is too old
  to add people to rooms`). `/invite` and `/remove` with no argument say
  `/invite @user` (`/remove @user`); a name no one has that is no valid
  ID (one with a space, say) says `no one here is called @Bob Smith`;
  `/remove` of yourself, by ID or name, says `/leave leaves the room`
  once the server has said who you are (before that the line waits and
  is sent). The client does not check the room's members: the server
  answers. On a server without rooms the line goes to the server as a
  command (a server's own `/kick` may do the same), or the bar says
  `<server> has no rooms`. `//invite` and `//remove` send messages.
- **Leaving a room, `/leave`:** leaves the room or thread in view on
  its server (a thread leaves only itself). It waits in the outbox
  behind the room's unsent messages: the status bar says
  `leaving #ops…` and counts it in `1 unsent`. A private room, or a
  thread of one, asks first in the status bar:
  `leave 🔒 ada, bob? you can only come back if a member adds you y/N`;
  `y` leaves, any other key sends nothing. If you signed in as another
  account while it asked, `y` sends nothing too and the bar says
  `nothing sent: you are signed in as another account now`. If the
  session signed out or closed while it asked, `y` sends nothing and
  the bar says `<server> is not signed in: nothing sent`. The room
  goes from the sidebar when the server says so, and the bar says
  `left #ops` (or `could not leave #ops: <why>`) for 10 seconds or
  until the next key. Anything after `/leave` says `/leave takes
  nothing after it`.
  On a server without rooms the whole line goes to the server as a
  command, or, if the server takes no commands either, the bar says
  `<server> has no rooms`. Before apron-tui has heard from the server
  (offline, connecting) the leave waits in the outbox; if the server
  then has no rooms, the bar says `could not leave #ops: this server
  has no rooms to join or leave`. `//leave` sends a message.
- **Pasting:** a paste goes into the input and is never sent by itself:
  look it over and press `Enter`. A paste of more than 20 lines asks in
  the status bar `paste 21 lines as a code block? y/N`: `y` puts it in between two ` ``` ` lines,
  so it shows line for line, in a fixed-width font (messages are
  Markdown, which would turn `#` into headings, `*` into emphasis and
  drop indentation; tabs become spaces either way); `n`, `Esc` or
  `Enter` put it in as it is. Most terminals mark a paste (bracketed paste); where one does
  not, for example a multiplexer whose outer terminal does not,
  apron-tui finds the paste by the line breaks that arrive together with
  more text. One case it cannot tell from typing: there, a paste of a
  single line that ends in a line break is sent, as in a shell, unless
  it opened the command list (a strict start of a command's name, such
  as `/se`): the line break then chooses a row and sends nothing.

- **Rooms:** the sidebar lists each server's joined rooms, alphabetically,
  with threads indented under their room (`↳`) and `🔒` on private rooms.
  The first nine rows are numbered. A room shows `…` until apron-tui has
  caught it up. The current room is highlighted; under 60 columns the
  header names it. On a server without room listings, rooms appear as
  their messages arrive, named by their id.
- **Moving between rooms:** `Ctrl+N` and `Ctrl+P` go to the next and
  previous room; `1`–`9` in selection mode (or `Alt+1`–`Alt+9`, where the
  terminal sends it) go to that row. `Ctrl+K` opens the switcher: type part
  of a room's name, move with `↑`/`↓` (or `Ctrl+P`/`Ctrl+N`), and `Enter`
  goes there. With nothing typed it starts on the room you were in before,
  so `Ctrl+K` `Enter` flips between two rooms. On each connected server
  with rooms, the rooms you have not joined are listed under the joined
  ones after a dim `not joined` heading, with their member count when the
  server sends one: `Enter` on one joins it and opens it, unless you type
  or move to another room first (a join the server never takes says
  `join #ops failed: <why>`). `Esc` or `Ctrl+K` closes it.
- **The sidebar cursor:** in selection mode, `←` (or `h`) puts a `▶` in
  the sidebar, on the current room. `↑`/`↓` (or `k`/`j`) move it without
  switching, so the rooms you pass are not opened or marked read; `g`/`G`
  go to the first and last room. `Enter` (or a number) opens that room in
  selection mode, on the first message you have not read (with nothing
  unread, on the bottom row, which can be a post of yours not sent yet),
  so `j`/`k` go on moving through messages; `→` (or `l`) goes back to the
  messages without switching; `Esc` (or `i`) goes back to typing.
  `Shift+↑`/`Shift+↓` and `PgUp`/`PgDn` scroll the messages as in
  selection mode, the `▶` staying on its room. When
  rooms are cut off, the sidebar says how many: `↑ 3 more`, `↓ 5 more`.
  Under 60 columns, with no sidebar, `←` opens the switcher, and its
  `Enter` also opens the room in selection mode.
- **Unread messages:** a room with messages you have not read shows `●`
  (ASCII `o`) at the end of its sidebar row and its name in bold; mentions
  of you show as a count instead, `(2)`, or `(2+)` when there may be more
  than apron-tui has seen. `…` means the room is still catching up.
  Without a sidebar, the header says `3 unread elsewhere` (from 8 rows:
  the compact layout of 4 to 7 rows has no header). An unread room
  opens with a red `new messages` rule in the upper part of the pane, above
  the first message you have not read; a room you had open earlier gets
  it when its new messages arrive, unless you move through the messages
  or send a post first. When apron-tui may have missed messages there
  (for example after a reconnect whose recovery failed), or when all it
  counts is an older message edited to mention you, it waits only for
  the room's first messages to arrive: if none of the unread ones are
  among them, the room opens at the bottom.
  A room counts as read once its newest message has been on screen while
  you were using the terminal, unless messages you have not read are not
  loaded (a row of messages not loaded lies between where you read to
  and the newest): then it
  stays unread, and the status bar says `unread messages above are not
  loaded · /read marks this room read` until you load them or mark it
  read.
  apron-tui keeps its own read marks and saves where you read to in each
  room: messages that came while apron-tui was closed count as unread, in
  rooms with history (a thread counts them once you open it), except
  those before a message of yours posted from another client, which
  count as read. A room it has no saved mark for counts what it holds at
  start as read. Past 4 MiB, the rooms with the longest ids lose their
  saved read position and checkpoint.
  Messages that arrive while it runs are unread. On a server with rooms,
  an edit of an older message, or older messages moved into a thread,
  does not make a room unread (on one without, an edit of an older
  message counts). After a restart a room opens with the `new messages`
  rule where you left off, and shows the mark for what came since. A room
  you are added to while it runs is unread in full.
  A joined thread you have not opened shows a faint `◦` (ASCII `~`) at
  the end of its row, its name not bold, once something new has come in
  it since you last saw it (any new record in it: a message from someone
  else, a reaction, a join or leave, an edit, or messages moved into
  it), also while apron-tui was closed. Your own
  messages and reactions don't set it. Opening the thread, or marking it
  read, clears it. It shows only when the row has no other mark, in the
  switcher too, rings no bell, and is not counted in `unread elsewhere`.
  It needs a server with history and rooms.
  When someone edits a message you have read so that it mentions you,
  the room shows the mention again and opens at that message, which
  stays unread until it has been on screen.
  To mark rooms read yourself, type `/read` for the room in view, or
  `/read all` for every room of its server (threads, muted and direct
  rooms too); the status bar says `marked read`, `marked read: 3 rooms
  on <server>`, or `nothing unread`. If the room's history started over
  just as you marked it, the account changed just as you marked one room
  or all, or apron-tui connected again as a new session (you signed in
  again, or the connection had ended for good) just as you marked a
  room, nothing is marked and it says `not marked: the room changed;
  mark it again` (for `/read all`: `not marked: the rooms changed; mark
  them again`); a room whose history started over and is not yet loaded
  again says `nothing unread`. If the session is too busy to take the
  ask, it says `not marked: too busy; mark it again` (for `/read all`:
  `not marked: too busy; mark them again`), and the line is in the input
  history for Up; an earlier mark still waiting then says its own answer
  in its place when it comes. In selection mode, `m` on a row of
  messages not loaded (a `not loaded: …` row between two parts of a
  room, the `earlier messages` row at its top, or a `history
  unavailable` row) marks the room read too, so that it does not stay
  unread until every page is loaded, and answers as `/read` does. Either
  works while you are away from the terminal, and is remembered across
  restarts. They are never sent to the server.
- **Unread in Rex's panels:** in a terminal that keeps program status
  records (Rex), while a mention, a reply to you, or a message in a
  private room is unread (as the web client's "Notify me about";
  `notify_about` changes it), apron-tui keeps one record in the terminal
  saying how many, such as `2 mentions · 1 reply`, so Rex shows it on the
  tab and in its watch panel while you are in another tab. It holds only
  counts, never a room name or message text, and goes once you have read
  them, and when apron-tui exits. Pausing notifications, or `dnd`, here
  or in another client (such as the web client) takes it away, and a
  muted room counts only mentions. Terminals that do not answer apron-tui's
  question at start (tmux, and so far every terminal but Rex) get nothing; the marks
  in the sidebar stay. This is on by default.
- **The bell**, if you turn it on (`notify = ["status", "bell"]` in
  `config.toml`): apron-tui rings the terminal's bell for the same
  messages, unless that room is on screen while you use the terminal
  (while you are away or idle, it rings for the room on screen too). What
  arrived while you were disconnected, and the messages of a room you are
  added to, ring once. It rings at most once a room in 10 seconds, and
  once a second overall. Pausing notifications, `dnd`, and mutes silence
  it as they do the record.
- **Away and idle:** after the terminal loses focus, or after 5 minutes
  without a key or the mouse, nothing is marked read, so a phone app left
  in the background does not read your rooms. The status bar says `away ·
  not marking read · any key` (or `idle · ...`); any key, a tap or the
  wheel, or coming back to the window, ends it, also where a tap or the
  wheel does nothing else. A room that became current without a key (at
  start, or when the room you were in went away) is not marked read until
  you press one or use the mouse.
- **Where you were:** apron-tui starts in the room you were in when it
  last quit, and loads that room first. If you have left that room, it
  starts in the first room of the sidebar. A second apron-tui on the same
  server works, but saves neither, and says so.

- **Layouts by width:** from 90 columns a sidebar of 24 columns; from 60 a
  narrow one of 14; below 60 no sidebar and a one-line header instead;
  from 8 rows the room header and a rule above the input; at 4 to 7 rows
  (a phone in landscape with the keyboard up) a compact layout of the
  pane, a one-line input and the status bar, with the count of a long
  draft's rows out of view (`↑ 2 more`) at the status bar's right, where
  the key hint goes (a question, a notice, the away hint, a warning, a
  menu, the completion list of `/`, `#`, `@` and `:`, and the overlays
  keep their own keys there). Where the count and the server's name do
  not both fit, the count takes the name's place, never the place of
  the reason or `Ctrl+T now` shown while the server is not connected:
  the count shows beside those when it fits and gives way to them when
  it does not.
  Under 60 columns nothing there names the room: the switcher (`←`)
  does. Below 30 columns or 4 rows, only `apron-tui: terminal too
  small`.
- **The status bar** (the last row): the mode badge, the connection state
  of the server (`live`, `reconnecting`, `signed out`, ...), its name, and
  a key hint. What does not fit on a narrow screen is dropped from the
  right. While the connection is down it says when the next try is and
  why, `reconnecting in 12s · Example Chat · connection refused · Ctrl+T
  now`; once the wait is over (at once for a planned restart) it reads
  `connecting` while it tries again. A signed out or disconnected server
  says why too, except one you have no account for yet. For a minute
  after a connection that was live comes back, it says
  `reconnected 14:02 (1012 service restart)`, with why it dropped. An
  error the server sends that answers nothing you asked is its reason,
  `server error: <message>`, until the next connection starts.
- **Notices without a room** (such as a server's welcome or
  announcement) go to the server log, never into a room (one that
  answers a command goes under that command's line). The current
  server's latest one shows in the status bar for a minute,
  `~server: <text>`, with `F3 log` (or `S log`) as the hint; opening
  that server's panel clears it, and one that comes while that panel is
  open stays out of the status bar. A welcome shows there only on the
  first connection in a run that the server answers; later ones replace
  it in the log.
- **Modes:** `INSERT` (typing in the input), `SELECT` (selection mode,
  for moving through messages once they are there), `ROOMS` (the sidebar
  cursor), `SWITCH` (the room switcher), and the overlays `HELP`,
  `PREFS`, `SERVER` (the server panel) and `VIEW` (a message as text).
  `EDIT` (editing your message: see Editing) and `REACT` (the reaction
  picker: see Reactions). `Esc` switches between them (while you reply,
  the first `Esc` cancels the reply: see Replies; while you edit, it
  cancels the edit: see Editing), and so
  does `Up` in an empty input (unless `up_edits_last` in
  [Settings](#settings) makes it edit your newest message); `i` returns
  to the input. `Esc` never deletes what you typed.
- **Replies:** in selection mode, `r` on a message makes what you type a
  reply to it: the badge says `REPLY → <name>`, and a dim bar above the
  input says `↪ reply to <name>: “first line…” (Esc cancels)`. `Enter`
  sends it, with the quoted line under it; a `/command` the server runs
  carries the reply too, and one apron-tui runs itself ends it. `Esc`
  cancels the reply and keeps the text; a second `Esc` enters selection
  mode. The reply stays with the room's draft when you switch rooms and
  back. `r` on a deleted message says `can't reply to a deleted
  message`.
- **Editing:** in selection mode, `e` on your own message puts its text
  into the input to change it, where the server allows editing: the
  badge says `EDIT` and a dim bar above the input says `✎ editing your
  message (Esc cancels)`. What you had typed, and its reply, are set
  aside and come back after `Enter` or `Esc`; the edit stays with the
  room's draft when you switch rooms and back. `Enter` saves the new
  text (unchanged, it saves nothing; empty, it says `empty — press d to
  delete`), and `Esc` cancels. While you edit, a line that starts with
  `/` is text, not a command. Until the server has the new text, a dim
  `saving…` row is under the message, which keeps its old text; if the
  message changed meanwhile, the row says `failed: changed meanwhile —
  e edit again · x discard`. On a selected save row `x` discards it,
  and `e` edits again where the row offers `e edit again`. A save counts
  as unsent. `e` says why when it
  can't edit: `can't edit someone else's message`, `still streaming;
  edit when it ends`, `this server doesn't allow editing` and others.
- **Deleting:** in selection mode, `d` on your own message asks `Delete
  this message? y/N` in the status bar, where the server allows editing;
  `y` deletes it, and any other key says `not deleted`. A dim
  `deleting…` row is under the message until the server has made it a
  deleted message; `x` on that row discards the delete before it is
  written. A delete cannot be undone once the server has it. `d` says why
  when it can't ask: `can't delete someone else's message`, `already
  deleted`, `not sent — x discards it` (on a message that is not sent yet),
  `still saving your edit`, `this server doesn't allow deleting` and
  others. A failed delete's row says why, with `R retry · x discard`, or
  `x discard` only where `R` can't help: the server no longer allows
  deleting, the message is no longer loaded, or the delete was made as
  another user than you are now. While such a delete waits in a room,
  no failed or held (`waiting for the message above`) row of that room
  offers `R`: it would send that delete again as you. Discard it first.
  A delete whose message the room no longer shows has its row at the
  room's bottom, with the message's text dim and `x discard` its only
  key.
- **Moving:** in selection mode, `M` on a message opens the room
  switcher as a picker, `Move to`, where the server allows editing. It
  lists the rooms and threads you are in on that server, but the
  message's own room; typing filters, `Enter` moves the message there,
  `Esc` closes it. Nothing asks first, also when it leaves a private room.
  You may try any message: the server decides who may move what, and says
  `denied` on the row. A dim `moving to #ops…` row is under the message
  until it has moved; `x` on it discards the move before it is written.
  You stay in the room: the message goes, and the bar says `moved to
  #ops`, or `not moved: the server kept the message in #design` when the
  server answered and left it there (seen only while you stay in the room:
  once you leave, it says `moved to #ops`). `M` says why when it can't
  open the picker: `can't move a deleted message`, `not sent — x discards
  it`, `still moving this message`, `this server doesn't allow moving`,
  `no other room to move to` and others. A failed move's row says why,
  with `R retry · x discard`, or `x discard` only where `R` can't help. A
  failed move made as another user than you are now takes `R` from its
  room's failed and held rows, as such a delete does: discard it first.
- **Reactions:** in selection mode, `+` on a message opens the reaction
  picker, a box above the input titled `react to <name>`, where the server
  allows reactions. It shows five emojis, 👍 ❤️ 😂 🎉 👀 at first: `1` to `5`
  adds that one to your reactions on the message, or removes it when it is
  already there (marked `[👍]`), and closes the picker; `Esc` closes it. Type
  `:` to search for an emoji by its shortcode, such as `:100` for 💯; one
  with a skin tone is listed only when the message has it. The search lists
  at most 8 matches: the emoji with exactly that name, then the message's
  own reactions (a custom one such as `:partyparrot:` too, so you can join
  in), then other emojis. A reaction that is some other text is in quotes,
  so that `"💯 :100:"` can't pass for 💯. A bare `:` lists the message's own
  reactions alone, or says `type an emoji's name` when it has none. While
  you search, `↑`/`↓` (also `Shift+Tab`/`Tab` and `Ctrl+P`/`Ctrl+N`) move
  the `▶`, and `Enter` picks (so does `Ctrl+J`, in a terminal that can't
  tell the two apart). `Backspace` or `Ctrl+H` deletes, and on a bare `:`
  goes back to `1` to `5`. Any other character you type, digits too, joins
  the search, as does the first line of a paste; a paste that starts with
  `:` also opens it. You can only pick what it lists, not send other text as
  a reaction. `Ctrl+C` and `Ctrl+L` work as anywhere; other keys, and taps,
  do nothing while the picker is open. The emoji you pick moves to the front
  of the five, on every server, until you quit; one without a shortcode does
  not, and the list is never saved. A short screen shows fewer matches, then
  drops the line of five; on a shorter one `:` says `no room to search
  here`. On one too short for any box the status bar's `REACT` says that the
  picker is open, and `1` to `5` and `Esc` still work. If the screen shrinks
  too far while you search, the box goes but the search stays: digits still
  join it, `Enter` picks nothing until there is room again, and `Backspace`
  past the `:` brings `1` to `5` back. A dim `adding 👍…` or `removing 👍…`
  row is under the message until the server has it, and only then does the
  message's row of reactions change; `x` on that row discards the reaction
  before it is written. A reaction counts as unsent. `+` says why when it
  can't open the picker: `can't react to a deleted message`, `not connected
  yet`, `this server doesn't allow reactions`, `can't react: this message
  has more reactions than the client keeps`, or `can't react: later history
  isn't loaded` (`can't react: history not loaded` on a narrow screen): your
  reactions on the message may have changed in history that is not loaded,
  as for an old message above a gap row, and sending would undo the change.
  Loading the history (the gap or earlier messages row) lifts it, except
  that the earlier messages row loads nothing at the memory limit (below),
  and that a message moved here from another room can stay refused with
  all of this room loaded, for good if the other room's later history can't
  be loaded. A failed reaction's row says why, with `R retry · x discard`,
  or `x discard` only where `R` can't help. Until you discard it, or `R`
  sends it, what you sent after it in the room shows `waiting for the
  message above` and is not sent. One made as another user than you are now
  takes `R` from its room's failed and held rows, as such a delete does:
  discard it first. A reaction whose message the room no longer shows has
  its row at the room's bottom, with `x discard` its only key.
- **Long messages:** a message or server notice over 30 lines, as drawn
  at the pane's width, is folded: it shows its first 10 lines and a dim
  row `… 42 more lines · Enter` (ASCII `... 42 more lines - Enter`);
  embed labels and `(edited)` past those lines show once it is
  unfolded. In selection mode, `Enter` on it, or a second tap on its
  header, text or marker row, unfolds it (a tap on its reply quote or
  reactions row keeps its own action), and the status bar says
  `Enter unfold` or `Enter fold`.
  Unfolding keeps its header where it is; folding again puts the view
  back if you haven't moved since, and otherwise keeps the header where
  it is, or puts it at the top if it had scrolled off. It stays unfolded
  until you fold it or quit apron-tui, and `v` shows it whole either
  way.
- **Earlier messages and gaps:** at the top of a room, `··· earlier
  messages · scroll up to load ···`: moving the selection onto it (`k`,
  `g`) loads a page of older messages, and `Enter` on it does too. After
  a long time away, apron-tui loads only the newest pages of a room, and
  a row `··· not loaded: 14:02 – 16:40 · messages above may be out of
  date · Enter to load ···` marks what it skipped: moving onto it, or
  `Enter`, loads a page of it, under the row when you came from below,
  over it when you came from above (at the memory limit, described below,
  over it from either side). Both rows say while a page loads, and
  when it could not load, why; `Enter` tries again (or the row says
  `try again in 12s` while the server asks to wait). Once the server
  stops keeping history, both rows say `not available` and load
  nothing, a `history unavailable` row no longer offers `R retry`, and
  after a reconnect each room says `reconnected; messages sent meanwhile
  are not available`. When a room holds as many messages as apron-tui
  keeps, or apron-tui trimmed it while you read it to stay within its
  memory budget, its top row says `earlier messages · memory limit
  reached` and loads nothing while that lasts (`not available` instead,
  once its history is unavailable); a `not loaded: …` row still loads,
  from above. Left scrolled far back in a busy room
  on a server that keeps history, apron-tui keeps what you are reading
  and the newest messages, and drops those between as a `not loaded: …`
  row that loads again when you scroll down to it; otherwise (for
  example, no history on the server, or a room whose history failed) the
  older messages go, and the view moves to the oldest message kept.
- **Help:** `?` in selection mode (or `F1`, where the terminal sends it)
  lists the keys that work now, grouped by where they work. `/` and a word
  filters the list; `Esc` clears the filter, and `Esc` or `q` closes the
  help. Keys that some terminals do not send are dimmed. A note under
  "Anywhere" names the keys there that need `Esc` first when a menu,
  the switcher, the input history or another overlay is open. The list
  grows as apron-tui does: a key shows in it once it works. In selection
  mode the status bar says `? help`.
- **Preferences:** `F2` (or `,` in selection mode and the sidebar
  cursor) shows every setting of `config.toml` with the value in effect,
  where it comes from (`config.toml`, `default`, the locale,
  `NO_COLOR`, or `/set`, `Ctrl+Y` or `/mouse` until quit), what it does
  and the values it takes; whether the record in Rex's panels is on;
  and, for each server, what it holds: your status, notifications
  paused, muted rooms. In it, `e` opens
  `config.toml` in your editor (`$VISUAL`, else `$EDITOR`, else `vi`) and
  applies it when the editor exits (a `Ctrl+C` there goes to the
  editor, and apron-tui stays); when there is no `config.toml`, it
  first creates one with every setting commented out (as
  [`apron-tui config init`](#apron-tui-config) does); a `config.toml` that
  is not a regular file (a named pipe, a device, a socket, a directory, or
  a link to one) starts no editor, and the notice says why; `r` reads the
  file again and applies it, after you edit it somewhere else. The
  settings that changed are marked with ✓. A file that does not load
  changes nothing, and it says why. An editor that exits with an error
  (`:cq` in vim) applies nothing.
  For an editor that opens a window, use its wait flag:
  `VISUAL="code -w"`. Keys it does not know are named, in case of a typo.
  When the file has changed since it was read, it says so. `servers.toml`,
  the locale and `NO_COLOR` still need a restart. `Esc` or `q` closes it.
- **Server panel:** `F3` (or `S` in selection mode and the sidebar
  cursor; not over the help, the Preferences, the switcher, the input
  history, a y/N question or a menu) shows one server: its address
  (without the query), title, description when the server sends one
  with text to show (its markdown drawn as in a message; an HTML tag
  shows as its text), protocol and state, and
  since when it is live, the account you are signed in with
  (`token · @you`, `guest · @you`, or
  `guest · @you · new each connection` for a guest the server gave no
  token; `signed out`, or `not yet` until you are signed in; never a
  token), the server's capabilities, and the server's state directory
  (`servers/<key>/`: its account and saved state; its logs are in
  `logs/<key>/`); then its log, newest last, each line with its local time:
  connecting, the server's answer, whom you are signed in as, the room
  list, live, and after a reconnect how long it took;
  why a connection ended, in the same words as `--debug`'s `debug.log`
  (`the server closed the connection (1012 service restart …)` for a
  restart, `connection lost (reset)` for a drop) and when the next try
  comes; a sign-out or disconnect and why; a change of account, and a
  guest's new identity on a new connection; the capabilities the server
  added or removed; warnings;
  a room whose history could not be recovered; the server's notices
  without a room; its errors, `server error: <message>`; and each command
  sent to the server once it ends, with its room and how it ended
  (`#general › /kick @bob — Only moderators can kick`), and under it the
  first 3 lines of the server's private answer that came while it waited
  (the answer still shows in its room). The log keeps a
  server's last 500 lines while apron-tui runs, in memory only. It opens
  on the server of the sidebar cursor's row, else the current room's,
  else the first server.
  `Tab` and `Shift+Tab` go to the next or previous server; `j`/`k`,
  `Space`/`b`, `g` and `G` scroll it; `Esc` or `q` closes it.
- **Viewing a message as text:** `v` on a selected message, notice or
  deleted message shows it alone and whole (a folded message too), as
  the pane draws it but with no gutter or frame, from the first column,
  so that your terminal's own selection copies the text and nothing
  else. The first line is the author with the day and time
  (`Bob  Today 14:02`). Characters that
  apron-tui removes from a message's text to keep your terminal safe
  show as placeholders in reverse video, `⟨U+202E⟩` and `⟨ESC⟩` (ASCII
  `<U+202E>`), so a message that hides something can be told; names, the
  reply quote and the file and embed labels show without them. Under the
  message is who reacted, `🎉 bob, sam · 👀 carol`. It follows edits,
  deletes, reactions and renames while open, and keeps the last copy if
  the message is dropped meanwhile. `j`/`k`, `Space`/`b`, `g` and `G`
  scroll it; `Esc`, `q` or `v` closes it. `v` does nothing on an unsent
  message or on a row about the room (a gap, earlier messages, a
  failure).
- **Pausing notifications and muting rooms:** these are the server's
  settings, not `config.toml`'s, so they follow you to the web client and
  your other devices. `p` in the Preferences pauses notifications on every
  connected server that supports it, for 1 hour, 8 hours, until 9:00, or
  until you resume (`Resume all` while one is paused); a server that
  connects later is not paused. While a pause is on, the status bar says
  `paused until 15:30` (or `paused (1 of 2)` when only some servers are).
  In the sidebar cursor (`Left` in selection mode, 60 columns or wider),
  `m` mutes the room under the cursor for 1, 2 or 8 hours or until you
  unmute it, or unmutes it; a muted room shows `🔕` (ASCII `[m]`) and is
  dim, and only mentions ring there. Muting a room mutes its threads;
  `m` on such a thread offers to unmute the room. Nothing changes on the
  screen until the server confirms it, and if it refuses (too many
  requests, too many muted rooms) the status bar says so and that nothing
  changed. apron-tui keeps at most 5 000 muted rooms per server (and 1 MiB
  of their ids): past that, a room the server mutes, even with `m`, stays
  unmuted on the screen and still rings, with no word in the status bar.
  `/mute` and `/unmute` in the input do the same for the room or
  thread in view, which is how it works under 60 columns, where there is
  no sidebar: `/mute` mutes it until you unmute, `/mute 90` for 90
  seconds, `/mute 30m` for 30 minutes, `/mute 2h` or `/mute 1h30m`. In a
  thread muted with its room, `/unmute` unmutes the room. A server whose
  server frame lists no `status` gets them as commands if it takes
  commands; if it takes none either, they say `<server> has no mutes.`
- **Your status:** Online, Do not disturb, Invisible or None. It is kept
  by each server with your account, others see it, and it can differ
  from one server to the next, so you set it on the server's heading in
  the sidebar: in the sidebar cursor, `k` from a server's first room goes
  onto its heading, and `s` there offers what that server takes, each
  with what others see (Do not disturb: they see `dnd`, and nothing
  rings for you; Invisible: they see you offline, and notifications ring
  as usual; None: no status). The heading shows it after the host
  (nothing for Online), and the status bar says `dnd` while Do not
  disturb is on. Nothing changes on the screen until the server answers;
  a server that keeps another value is shown as it is, and the status
  bar says so. `/status online`, `/status dnd`, `/status invisible` or
  `/status none` in the input does the same for the server in view, which
  is how it works under 60 columns, where there is no sidebar; a value the
  server does not take says so and sends nothing. As for `/mute`, a
  server whose server frame lists no `status` gets it as a command if it
  takes commands, and otherwise it says `<server> has no status.`
- **Mouse:** the wheel, or a swipe on the phone, scrolls the messages:
  each step up or down is `k` or `j` in selection mode, wherever the
  pointer is on the main screen; from the input the first step selects
  the newest message, as `Shift+Up` does. A tap on a room in the
  sidebar switches to it; a
  tap on a server's name puts the sidebar cursor there, and a second tap
  signs in to a signed-out server (with no room listed on any server, a
  tap on its name does nothing: `Enter` in the empty input signs in to
  the first signed-out server). A tap on a message or an unsent message
  selects it, and a second tap acts as `Enter`. A tap on a gap
  row or the earlier-messages row selects it and asks for its messages,
  and a second tap asks again, as `Enter` does, while the row can load
  (not the earlier-messages row at the memory limit, nor once a row says
  `not available`). A tap on
  a failure row (`history unavailable`) selects it, for `R` where it
  offers `R retry`. A tap on a message's
  reactions shows who reacted (the `v` view), a tap on a reply's `↪`
  quote goes to the quoted message, and a tap on `↓ N newer messages`
  goes to the newest. A tap on the input goes back to it. A tap never
  opens a link. apron-tui takes the mouse, so the terminal's own text
  selection does not work while it does. `Ctrl+Y` (or `/mouse` in the
  input) gives the mouse back to the terminal, to select and copy text,
  until you press it again or quit; the status bar says `mouse off ·
  Ctrl+Y turns it back on`, then `mouse on`, and its hint ends with
  `Ctrl+Y select text`, or `mouse off · Ctrl+Y` while it is off (where
  the bar is wide enough). The view (`v`) and the server panel give the
  mouse to the terminal while they are open, and `Ctrl+Y` does nothing
  there or while a yes/no question is open. Taps and the wheel do
  nothing on the welcome screen, on a terminal too small, under a yes/no
  question, the help, Preferences, the room switcher, the history list or
  a menu; on a room still loading, or with no room, taps on the messages
  and the wheel do nothing, while taps on the sidebar and the input
  work. `mouse = false` in [Settings](#settings) starts with it off.
- **Other keys:** `Ctrl+C` quits (except while the Preferences' editor
  runs: there it goes to the editor; and under `/leave`'s question about a
  private room: there it answers no), `Ctrl+T` reconnects at once instead
  of waiting, `Ctrl+L` redraws. `/reconnect` in the input does what
  `Ctrl+T` does; when no server is waiting to reconnect it says so and
  keeps the line.

`NO_COLOR` (any value) draws without color: the mode badge is in reverse
video. A locale that is not UTF-8 (`LANG=C`, or none set) draws ASCII
instead of line and other symbols. `config.toml` changes this and more:
see [Settings](#settings). Both apply to the sign-in screen too (`login`,
and signing in from the UI), which shows the server's welcome formatted.

In tmux, a lone `Esc` arrives only after tmux's `escape-time` (`set -sg
escape-time 10` in `~/.tmux.conf` shortens it); `Up` in an empty input
enters selection mode without the wait, unless `up_edits_last` is set.
The other way round, `Esc` then a key typed quickly can arrive as `Alt`
and that key: in the input, apron-tui takes an `Alt` key it has no use
for as `Esc`, then the key.

In zellij, until you lock it, its default keys take `Ctrl+T`, `Ctrl+N`,
`Ctrl+P`, `Ctrl+H`, `Alt+Up` and `Alt+Down` for zellij itself, so they
don't reach apron-tui. Each has another way: `/reconnect` in the input for
`Ctrl+T`; `Ctrl+K`, `1`–`9` in selection mode or the sidebar cursor to
change rooms; `↑`/`↓` in the switcher, the history list and the command
list; `Ctrl+R` for the input history; `Backspace` for `Ctrl+H`, except in
a terminal that sends `^H` for Backspace. zellij also takes `Alt` with
`h`, `j`, `k`, `l` and a few other letters, so `Esc` then one of them
typed quickly can move zellij's focus instead (`Up` in an empty input
enters selection mode without `Esc`, unless `up_edits_last` is set), and
in `apron-tui keys --record` it takes `Ctrl+B`. To pass every key but
`Ctrl+G` to apron-tui, press `Ctrl+G` to lock zellij (again to unlock it);
zellij's "Unlock first" key preset starts locked. apron-tui's own keys
cannot be changed yet.

## `apron-tui login`

```text
apron-tui login [flags] [<address>]
```

Signs in, stores the account, and adds the server to `servers.toml` (the
lines it prints show the address without its query, see
[Server addresses](#server-addresses)). After
that, `apron-tui tail <address>` signs in on its own. `login` signs in with a
passkey (or with the server's own sign-in page, for a server that offers
`external` sign-in), as a guest, or with a token:

- With `--guest`, `--token-stdin`, or `--token`, it signs in that way.
- Otherwise, when the server offers more than one of them and stdin is a
  terminal, it asks:

  ```text
  Sign in with: [p] passkey  [e] sign-in page  [g] guest  [t] token
  Enter = passkey >
  ```

  Only what the server offers is listed. Without a terminal `login` takes
  the passkey, or else the server's sign-in page, or a guest, in that
  order; a token then needs `--token-stdin`, `--token`, or `$APRON_TOKEN`.
- A token is asked for without showing it (`Token (not shown) >`), and may
  be pasted. Without a terminal, `--token-stdin` reads it from the first
  line of stdin. `$APRON_TOKEN` is used when no flag is given (and not with
  `--register`).
- A guest without a token is stored as a guest: each later run signs in as
  a **new** guest, because a guest has no way back into its account. When
  the server gives a guest a token, `login` says that the token is the only
  way back, and how to add a passkey (after a token sign-in, it says that it
  may be).

### With a passkey

The passkey ceremony runs in a browser, which is usually not on the machine
that runs apron-tui. So `login` prints a link, and you finish in three steps:

1. Open the link in a browser on any device: the phone, or the Mac. If your
   terminal passes OSC 52, the link is already on your clipboard.
2. Sign in there. The browser then goes to `http://127.0.0.1:<port>/callback`
   and shows an error like "This site can't be reached". **That is
   expected**: the browser is not on the machine that waits for it.
3. Copy the whole address from the browser's address bar and paste it into
   `login`. On an iPhone the bar shows only `127.0.0.1`: tap the bar once to
   see the whole address, then Select All and Copy (or use Share, then Copy).

`login` accepts the whole address, the address without `http://`, or only the
part from `?code=` on. Line breaks and spaces that the terminal or the phone
put into the paste do not matter. If you paste the wrong thing, it says what
is wrong and waits for another paste. After 10 minutes, or after a paste from
an older attempt, Enter starts a new attempt with a new link. Ctrl+C, Ctrl+D,
or Esc cancels.

When the browser is on the same machine (a desktop with a display, or a Mac
outside SSH), `login` starts it, and the redirect reaches `login` by itself.
Over SSH you can make that happen too, with a port forward:

```sh
ssh -L 41234:127.0.0.1:41234 pi        # on the machine with the browser
./apron-tui login --callback-port 41234 chat.example/ws   # on the Pi
```

Logging in as another user than the one stored for the server asks before it
replaces that account (`--replace` replaces without asking, and is needed
without a terminal; `login` says so before it prints the link). An account
file that cannot be read (invalid, too large, or unsafe: mode, owner, a
symlink, or not a regular file, such as a named pipe) is treated the
same way: `--replace`, or a yes to the question, writes over it (a
directory in its place is refused either way). Without either,
`apron-tui logout <server>` removes it. A file written by a newer
apron-tui is never written over, and `login --register`, which adds a passkey
to the stored account, refuses a file that cannot be read even with
`--replace`: `apron-tui logout <server>` removes it.

`--register` makes a new account with a passkey, on a server that offers
passkeys. With an account stored, it adds a passkey to that account instead:
`login` signs in with the stored token first, then registers the passkey on
that connection, so a guest or token account gets a way back. Some servers
(apron-go) add a passkey to an account that has one only after a sign-in
with one of its passkeys: `login` then prints two links, first to sign in
with a passkey you have, then to make the new one. It knows to do this
when it signed in to the account with a passkey before; otherwise the
server says so after the first link, and your browser may keep an unused
passkey from that attempt, which you can delete.

| Flag | Effect |
|---|---|
| `--callback-port <port>` | Listen for the redirect on this port of 127.0.0.1 (default: any free port). If the port is taken, `login` stops. |
| `--no-browser` | Never start a browser. |
| `--guest` | Sign in as a new guest. |
| `--token-stdin` | Sign in with a token: asked for without showing it, or read from stdin without a terminal. |
| `--token <token>` | Sign in with this token. Other processes can see it (`ps`): prefer `--token-stdin`. |
| `--register` | Make a new account with a passkey, or add a passkey to the stored account. |
| `--replace` | Replace a stored account of another user without asking. |
| `--name <name>` | The display name to ask for when a new account is made (passkey or guest). |
| `--debug` | Log every frame to the server's `debug.log` (login prints where), with tokens, codes, and the sign-in state redacted. |
| `--insecure` | As for `tail`. |

Exit status: 0 when the account is stored; 1 when the sign-in is cancelled or
fails, nothing could be stored, or you answer no to an insecure connection;
2 for a usage error, or an insecure connection without a terminal to ask on.

## `apron-tui tail`

```text
apron-tui tail [flags] [<address>] ['#room']
```

Prints each new, edited, moved, or deleted message as one line, until Ctrl-C:

```text
14:02 #general <ada> text of the message [upload: report.pdf]
14:03 #general <ada> new text (edited)
14:04 #general <bob> (deleted)
14:05 #general * a notice from the server
14:06 #general <bot> build log [append: make] (updated)
```

A notice has `*` instead of a name. `(updated)` marks a later version of a
message that has an upload, append, or terminal embed. Status lines (the
server, who you are signed in as, `live`, errors) go to stderr, so stdout holds
only these lines; for scripts, `--json` is easier to parse. They show the
address without its query ([Server addresses](#server-addresses)).

### Signing in

By default `tail` signs in with the account stored for the server. To store
one, run `apron-tui login` (above). Or sign in once with a token and `--save`:

```sh
./apron-tui tail --token-stdin --save chat.example/ws
```

It prompts `Token (not shown) >` (as `login` does); paste the token and press
Return. A paste that wraps is one token, and `Ctrl+C` cancels (`tail:
cancelled`, exit 1). Where the token comes from depends on the server. On the
public demo (`server.apron.chat`) and on apron-go, sign in with your passkey
in the web client and send `/invite-device <name>` in a room, with any name
for this device, such as `/invite-device pi`. Keep the token secret: it signs
in as you.

After that, `./apron-tui tail chat.example/ws` signs in on its own.

For one run, without storing anything:

| Flag | Signs in with |
|---|---|
| `--token-stdin` | a token read from stdin: a prompt on a terminal, or `< token.txt` (the file holds a secret: keep it mode 0600, and delete it after `--save`) |
| `--token <t>` | a token on the command line: other processes can see it, and it lands in your shell history. Prefer `--token-stdin`. |
| `$APRON_TOKEN` | a token from the environment, when none of `--token`, `--token-stdin`, and `--guest` is given. It is then used instead of the stored account, and `tail` says so. An `export APRON_TOKEN=…` typed at the prompt lands in your shell history too. |
| `--guest` | a new guest identity, on a server that allows guests |

Add `--save` to any of them to store the account for later runs and add the
server to `servers.toml`. `--save` does not replace an account of another
user stored for that server unless you add `--replace`; a stored guest without
a token (one that can never sign in again) is replaced without it. `--save`
also stops, before it connects, at an account file that cannot be read (not a
valid account file, not mode 0600, another owner's, a link, not a regular
file such as a named pipe, or too large);
`--replace` writes over it. A directory in its place is refused either way,
and a file written by a newer apron-tui is never written over.

### Other flags

| Flag | Effect |
|---|---|
| `'#room'` or `--room <room>` | Print only one room, by id or title. Quote `'#room'`: an unquoted `#` starts a shell comment. A title no joined room has prints once you join it, on a server with a room list; if you later leave the room matched by its title (or a reconnect signs you in as a new guest), tail matches the title again. On a server without a room list, or one that refuses to send it, name the room by its id. An empty name is refused. |
| `--name <name>` | The display name to ask for. |
| `--json` | One JSON object per change, for scripts. |
| `--resume[=name]` | Start each room where the last `--resume` run stopped, and save where this one is as it goes. See below. |
| `--debug` | Log every frame to the server's `debug.log` (tail prints where), with tokens redacted, and how each connection ended (close code, error, time since the last frame). Message text is included. |
| `--insecure` | For development: connect `ws://` to a server not on this machine without asking (see [Server addresses](#server-addresses)). Nothing is encrypted: the token and every message cross the network in clear text. It never turns off certificate checks for `wss://`. |

When the connection drops, `tail` reconnects by itself and says so on
stderr (`tail: reconnecting in 4s at 14:31:35: connection lost (reset)`),
waiting longer after each failure, up to a minute. After a server restart
it reconnects within two seconds. Once live again, it prints what was sent
while it was disconnected (in threads too), oldest first, then the new messages; a message
edited several times meanwhile prints once, as it is now. If the server
cannot send what was missed, `tail` says so on stderr and tries again at
the next reconnect; not yet on a server that refuses to send its room list,
where what was missed does not print and nothing says so (a known bug,
[docs/BACKLOG.md](docs/BACKLOG.md)). If the server asks it to wait, the new
messages keep printing and the missed ones follow when the wait is over.
A server without history cannot send it: `tail` says
that those messages are lost. Before the first sign-in, an address that can
never work (a bad certificate, not an Apron server) ends it instead.

`tail` starts at the present: it prints messages sent after it started, not
the room's history.

With `--resume`, `tail` saves where it is in each room, and the next run with
`--resume` starts there: what was sent in between prints first, oldest first,
then the new messages. No message is skipped across a stop, a crash, or a
power cut; the last few that printed before it (up to two seconds' worth) may
print again. A room it has no position for yet prints from now, and says so.
Two exceptions. On an account with more joined rooms than the room limit
(5,000), the rooms that have a saved position keep their rows ahead of the
others, run after run, so they resume as any room does. A room past the limit
with no position prints new messages live only, not what was sent in between,
and saves nothing; name it with `'#room'` to resume it from then on. A room
that has a position and still gets no row (a thread whose parent you left, a
position saved by a `'#room'` run past the limit, a lowered limit) waits: it
prints nothing and keeps its position, `tail` says how many wait, and
`'#room'` prints all it missed, once. Only a message moved into a waiting
room from another room can print twice. And the positions file stays within
4 MiB. When rooms with very
long ids would take it past that, the rooms with the longest ids lose their
positions, and `tail` warns once with their count; on the next run they print
from now, so what was sent to them in between is skipped. A file already over
4 MiB is replaced, and every room prints from now; `tail` leaves it as it is
when a newer apron-tui wrote it, or while another `tail` with the same
`--resume` name runs. An entry of a user id that is too long to fit goes once
its rooms have gone, after the rooms with longer ids, yours included; a save
that cannot fit at all is not written, and `tail` warns that it could not save
the positions.

- `--resume=name` keeps a separate set of positions, for example one per
  machine or per script (letters, digits, `_` and `-`, up to 32). Write it
  with `=`: in `--resume name`, `name` is read as the server address.
- With `'#room'`, only that room's position is saved; the other rooms keep
  theirs for a run that prints them (unless the 4 MiB limit above drops
  them).
- It works with the stored account and with `--token`, `--token-stdin`, or
  `$APRON_TOKEN` (the file holds positions, never the token). With
  `--guest` it needs `--save`: an unsaved guest is someone new each run.
  A server that gives guests no token makes every run a new guest even
  with `--save`; `tail` says so and saves nothing.
- Two `tail --resume` with the same name on the same server: the second
  one saves nothing, and says so. It starts from the saved positions,
  unless the file was written by a newer apron-tui or is ignored (it is
  not a positions file of this server, or is over 4 MiB): then it prints
  from now. A file that cannot be read ends it.

Exit status: 0 after Ctrl-C; 1 when the server signs you out, sign-in fails,
the address can never work, a config or state file is refused, or you answer
no to an insecure connection; 2 when the command cannot start: a usage
error, an address that is refused (an insecure connection without a terminal to ask on included), no account stored for the server, or a
`'#room'` title that several joined rooms have. tail also exits 2 later, when
a title it has not matched yet (at the start, or after the matched room left
the room list) first comes in a room list that has several rooms with it
(after a join, a rename, a reconnect or a new listing); while one room has
the title, another room with it changes nothing.

### Examples

```sh
# The public demo, as a guest
./apron-tui tail --guest server.apron.chat

# One room of your server, with the stored account
./apron-tui tail chat.example/ws '#general'

# Without an address: the one server in servers.toml
./apron-tui tail

# Pick up where the last --resume run stopped
./apron-tui tail --resume chat.example/ws
```

## `apron-tui logout`

```text
apron-tui logout [--yes] [<address>]
```

Removes the stored account (and its token), the local state of the server,
and its entry in `servers.toml`. It is local only: the server is not told, and
the token stays valid there. To end it, use what the server offers. On apron-go
a device token does not expire; sending `/invite-device <name>` again, with
the same name, replaces it. That does not remove a passkey or session that
someone added while signed in with the old token. When only local state was
stored (as `tail --token-stdin --resume` leaves it), it says that no account
or token was stored, unless it went past another process's sign-in (below),
which may have saved a token: then it names the token. When it removes the
token but cannot remove the rest of the state, it prints the token lines,
then the error, and keeps the server in `servers.toml`; run it again once
the error is fixed. Its lines show the address without its query
([Server addresses](#server-addresses)).

While another apron-tui process is signing in to that server, `logout` asks
first (`y` or `yes`, then Return; `Ctrl+C` cancels). Unless stdin and stderr are
both terminals it does not ask: it exits 1 and removes nothing. `--yes` goes on
without asking.

Exit status: 0 when something was removed, or for `--help`; 1 when
nothing is stored for the server, when another process is signing in
and logout does not go on, when servers.toml could not be changed, or
on another error; 2 for a usage error (a bad flag or address, an extra
argument, or no address when servers.toml lists none or several).

## `apron-tui check`

```text
apron-tui check [--insecure] [<address> ...]
```

Connects to each server without signing in, prints what the server says
about itself when you connect, and disconnects. It sends no token and
stores nothing, so it works for a server you have no account on:

```text
$ apron-tui check chat.example/ws
wss://chat.example/ws
  title         Example Chat
  protocol      Apron v11
  software      apron-go/11
  sign-in       webauthn, token
  sign-up       guest
  capabilities  edit, history, reactions, rooms
```

- `protocol` is the version of the Apron protocol that the server speaks.
  apron-tui speaks v10 and v11; for another version the line says so, and
  the other commands still try.
- `software` is what the server says it runs, when it says.
- `sign-in` and `sign-up` are the ways to sign in and to make an account,
  in the server's order of preference.
  `sign-up` is left out when it would show the same as `sign-in`;
  when `sign-in` shows nothing, a sign-up list the server sent that
  shows nothing too says `(none)`.
- `capabilities` are the features the server offers (spec section 4), in
  alphabetical order so that two servers are easy to compare.

A long `sign-in`, `sign-up` or `capabilities` list goes on over several
lines, the label on the first only. An item with a comma, a `"` or a
backslash in it, or one named `(none)`, is shown in quotes, its `"`
and backslashes escaped, so it cannot pass for two, nor two items for
one, nor a list of one for an empty list. Look-alike characters (such
as curly quotes) are not caught.

Without an address, every server in `servers.toml` is checked, with a
blank line between them; two spellings of one address are checked once,
and an entry that is not a valid address is reported and skipped. An address is printed without its query
(`?...`), which may carry a secret. An entry that is not a valid address
is printed as the UI shows it: without a user name or password (`…@` in
their place), or as `(address hidden)`. A server that cannot be reached, or
that is not an Apron server, is reported on stderr, and the next one is
checked. The exit code is 0 when every server answered; 1 when one could
not be reached, or you said no to an insecure address; and 2 for a usage
error, or an insecure address with no terminal to ask on (see
[Server addresses](#server-addresses)).

## `apron-tui keys`

```text
apron-tui keys [--record <file> [--name <terminal>] [--skip <ids>]]
```

Shows what your terminal sends, so you can check a terminal, rex on the
phone, or a multiplexer before you rely on a key binding. It takes the whole
screen and lists each event as it arrives:

- keys, with their modifiers (`key alt+x`, `key shift+enter`, `key f1`);
  letters typed together show as one `text "..."` line;
- pastes, with their length, line breaks, and the start of the first line
  (bracketed paste only: without it a paste arrives as typed text);
- mouse clicks, drags, and wheel events (a swipe on the phone may arrive as
  wheel events), with repeats counted on one line;
- focus in and out, when you switch to another app or window and back;
- the keyboard enhancements the terminal granted.

Each line starts with the time since the previous event (`+21ms`). The summary
counts how often text and its Return came in one write, as a phone keyboard
sends a composed word. The header
shows which bytes Return sent: `CR (\r)`, `LF (\n)`, or `CR LF`.
Without bracketed paste, each line break of a paste counts there too. When
only `LF` arrived, the summary says so: if that was Return, this terminal
needs `return_key = "lf"`, a setting of the coming UI.

`Ctrl+Y` turns mouse capture off and on (with it off, you can select text in
the terminal). `Ctrl+C` ends it and prints a summary of what arrived and what
did not. It needs a terminal on stdin and stdout and touches no server or
file.

### Recording a terminal

`--record <file>` asks for about 40 keys, one at a time, and saves what the
terminal sent for each to `<file>`, which must not exist yet. The recordings
in `internal/ui/testdata/terminals/` are tested in CI and listed in
[docs/TERMINALS.md](docs/TERMINALS.md), which also says how to add one.

- The terminal's name comes from `$TERM_PROGRAM` and `$TERM_PROGRAM_VERSION`,
  and the screen shows it; `--name` sets it when those are not set
  (LXTerminal) or name the outer terminal of a multiplexer.
- `--skip paste,wheel,click` leaves out steps that cannot be done.
- A key that does nothing for 15 seconds is saved as missing. Ctrl+C quits
  without saving, except at the step that asks for it.
- Ctrl+B undoes the latest input (the current step, or else the one
  before). At the end, a review lists the steps that did not arrive as
  expected: Enter records the marked ones again, `s` saves as it is.
- A paste is saved as x's, never its text.

## `apron-tui config`

```text
apron-tui config init
```

Creates `config.toml` in the config directory (`~/.config/apron-tui`, or
`$XDG_CONFIG_HOME/apron-tui`) with every setting commented out, each with
its default and what it does, so that it sets nothing until you change one:
remove the `# ` before it and edit the value. Its header names the
apron-tui that wrote it; a later version may know more
settings, and `F2` in it lists them all. The file is created with mode
0600, the directory with 0700 when it is missing.

A `config.toml` that is there is never changed. `config init` exits with
status 0 when it created the file, 1 when it wrote nothing (it says why: a
file is there, a link to a missing file, or a directory other users can
write), and 2 for a usage error. In the UI, `e` in the Preferences creates the same file when
there is none.

## Settings

`config.toml` holds these settings. Each is optional: one that is not set
has its default. `F2` in the UI shows each with the value in effect and
where it comes from, `e` there edits the file and `r` applies it without a
restart. [`apron-tui config init`](#apron-tui-config) writes a file that
lists them all, commented out.

```toml
notify = ["status", "bell"]
idle_after = "15m"
```

- `notify`: how you are told about what is for you. `"status"` is the
  record in a terminal that keeps them (Rex), `"bell"` the
  terminal's bell. The default is `["status"]`; `["status", "bell"]` gives
  both, and `[]` neither. `"osc9"` and `"osc777"` (desktop notifications)
  are accepted but do not work yet: the UI says so once.
- `notify_about`: what counts and rings, as the web client's "Notify me
  about": one or more of `"mentions"`, `"replies"` (to you), `"private"`
  (every message in private rooms), and `"joined"` (every message in rooms
  you joined). The default is `["mentions", "replies", "private"]`. On a
  server that lists its rooms, a joined room past the 5,000 rooms
  apron-tui lists (an account with more) has no row in the sidebar: it
  rings only for mentions and replies, never for being private or joined,
  and no summary rings for what it missed. A room the server did not list
  (one apron-tui learned from a message) is not that case.
- `away_after`: how long after the terminal loses focus the status bar
  says `away`. The default is `"10s"`.
- `idle_after`: how long without a key or the mouse the terminal stays
  in use; after that, the room on screen is no longer marked read. The
  default is `"5m"`.
- `return_key`: what Return does. `"cr"`, the default: Return sends and
  `Ctrl+J` makes a new line. `"lf"` is for a terminal that sends `Ctrl+J`'s
  byte for Return, as some phone keyboards do: there `Ctrl+J` sends too.
  When Return makes a new line instead of sending, the status bar says so,
  and `/set return lf` changes it until apron-tui quits.
- `input_history_mib`: how much the input history keeps of what you
  sent (`Ctrl+R` searches it), in MiB across all rooms: a whole number
  from 0 to 64. The default is `5`; `0` keeps none. It is in memory only
  and lost on quit; past the limit the oldest entries go.
- `up_edits_last`: `false`, the default: `Up` in an empty input selects
  as before (the newest row, or the first unread message in a room opened
  at its unread line), and `e` edits a message of yours. `true`: `Up`
  there edits your newest message in the room (or thread) instead, as `e`
  does, or your newest unsent message; with none, where `e` would refuse,
  or while the status bar says `↑ retry or discard`, it selects as before.
  `r` in the Preferences applies a change.
- `ascii`: `true` draws ASCII glyphs, `false` line and other symbols,
  whatever the locale. Unset, the locale decides: ASCII when it is not
  UTF-8.
- `mouse`: `true`, the default: taps and the wheel go to apron-tui.
  `false`: the terminal's own text selection works, and apron-tui starts
  with the mouse off. `Ctrl+Y` or `/mouse` changes it until apron-tui
  quits; `r` in the Preferences applies a `mouse` that changed in the
  file, in place of that.

The times are such as `"30s"` or `"10m"`, at most `"24h"`. A setting this
version does not know is ignored, and named in the Preferences, in case of
a typo. `NO_COLOR` in the environment, not a setting, turns colour off.

## Files

| Path | What |
|---|---|
| `~/.config/apron-tui/servers.toml` | The server list. `login` and `tail --save` add to it and `logout` removes from it; you may edit it (comments are not kept when the program rewrites it). |
| `~/.config/apron-tui/config.toml` | The [settings](#settings). The program never rewrites it: `apron-tui config init`, or `e` in the Preferences when there is none, creates it with every setting commented out (mode 0600). Settings it does not know are ignored (and named in the Preferences). `F2` in the UI shows what is in effect; `e` there edits it and `r` applies it without a restart. |
| `~/.local/state/apron-tui/servers/<key>/account.json` | The stored account and token, mode 0600. |
| `~/.local/state/apron-tui/servers/<key>/state.json` | The room you were in, where you read to in each room, and each room's checkpoint (the thread marks use it; a room still opens at its newest messages), mode 0600, no token. One apron-tui per server writes it (`state.lock`). Past 4 MiB the rooms with the longest ids lose their saved read position and checkpoint. `logout` removes it with the rest of the server's state. |
| `~/.local/state/apron-tui/servers/<key>/tail-<name>.json` | Only with `tail --resume[=name]`: where each room stopped, mode 0600, no token. `logout` removes it with the rest of the server's state. |
| `~/.local/state/apron-tui/logs/<key>/reads.log` | Always written by the UI: one line per decision about a room's read position and its "new messages" divider (where a room's position started and why, what an unopened thread counted, each read, what was saved, where the divider went), so an unexpected divider can be traced back across runs. JSON lines, mode 0600, rotated at 1 MiB to `reads.log.1`. Room ids, message ids and reasons only, with each room's title on its `listed` line: no message text or tokens, and no user names beyond what a room's title holds (a title can be a person's name). It stays after `logout`; delete `logs/<key>/` to remove it. To follow one room: `grep '"room":"<room_id>"' reads.log`; the `run` field tells apart the runs. `logout` does not remove it. |
| `~/.local/state/apron-tui/logs/<key>/debug.log` | Only with `--debug`: one log per server (`<key>` is a hash of the address; the first line of each file names the server, and `tail` and `login` print the path). Every line has a `run` field to tell apart two commands on the same server. `logout` does not remove it. A `debug.log` directly in `~/.local/state/apron-tui/` is from an older version and can be deleted. |

`$XDG_CONFIG_HOME` and `$XDG_STATE_HOME` move these. The program refuses
config files that other users can write, and state files with any mode but
0600.

After a downgrade, an older apron-tui refuses a file that a newer one wrote,
and says to update; it does not change or delete the file. Only `logout`,
when you run it, still removes a newer `account.json`, token included.

## Development

How to contribute (finding work, branches, pull requests, CI) is in
[CONTRIBUTING.md](CONTRIBUTING.md), and the maintainer's side in
[MAINTAINING.md](MAINTAINING.md). The rules for the code, for people and
agents, are in [CLAUDE.md](CLAUDE.md); the design
in [docs/DESIGN.md](docs/DESIGN.md), the plan and its status in
[docs/PLAN.md](docs/PLAN.md), open spec questions in
[NOTES.md](NOTES.md), and what comes after the milestones in
[docs/BACKLOG.md](docs/BACKLOG.md). The protocol spec is the `protocol/`
submodule.

```sh
go test -race ./...
make check        # most of CI's checks (make help lists the targets)
```

`make check` runs gofmt, `go mod tidy`, `go vet`, `go test -race`, the
architecture tests again without the test cache (`go test -count=1
./internal/archtest`: they scan files the cache doesn't track),
golangci-lint, govulncheck and the hook tests, and checks that the `.md`
lines the branch adds since `origin/main` (committed, or edits to
tracked files) fit in 80 columns; CI doesn't. Tables, code blocks,
headings, lines with a URL, HISTORY.md's entries and a few files are
exempt (docs/review/STANDARDS.md, Docs). It needs an `origin/main` ref, read
without a fetch: `git fetch origin main` first. Only CI runs
actionlint, `GOOS=darwin go vet`, the cross-builds and CodeQL.

To check a pull request by hand, run `make handcheck PR=<number>` inside
rex: it builds and runs the pull request's code (so only for pull requests
you would run anyway), plays its scenarios against a fresh local server,
and writes a report ([handcheck/README.md](handcheck/README.md)).

The spec's sign-in conformance tests check how `apron-tui login` and `tail`
sign in, including against hostile servers. Run them for any change to
sign-in (they need [uv](https://docs.astral.sh/uv/)):

```sh
go test -count=1 -v -tags conformance -run TestConformance ./cmd/apron-conform-adapter
make conform      # the same, only when the branch changes sign-in code
```

[docs/CONFORMANCE.md](docs/CONFORMANCE.md) explains what they check, when to
run them, the expected result, and what to do when one fails.

Dependabot proposes updates weekly
([.github/dependabot.yml](.github/dependabot.yml)): one pull request for
the Go modules, one for golangci-lint and one for the GitHub Actions, plus one per security fix as
soon as an advisory is published. A version update waits 7 days after its
release (Dependabot's default is 3), which gives a hijacked release time
to be retracted or get an advisory; security fixes don't wait.
Dependabot's pull requests run the same CI as any other and are merged by
hand once it is green. Actions are pinned by commit
SHA with a `# vX.Y.Z` comment, which Dependabot updates along with the SHA.
It does not bump uv's version or `UV_EXCLUDE_NEWER` in
`.github/workflows/conformance.yml`; those are bumped by hand. Modules
required at a pseudo-version (`v0.0.0-…`) may get no updates, so check
them by hand too.
A new Go release gets its own pull request; a Dependabot pull request that
raises the `go` line in `go.mod` (a module needs a newer Go) waits until Go
is bumped, then Dependabot rebases it.

`make lint` runs [golangci-lint](https://golangci-lint.run) with the
linters named in [.golangci.yml](.golangci.yml) (staticcheck among them);
`make check` and CI run it. Its version is pinned in `lint/go.mod`, a
module of its own so that its dependencies stay out of apron-tui's (and
out of govulncheck's scan), and Dependabot bumps it there. Its `go` line
follows `go.mod`'s: a Go bump changes both, and `make lint` checks it. A finding is
fixed, or its linter turned off in the config with the reason; a
`//nolint` names the linter and says why.

Green CI shows an update works, not that it is honest, and a test-only
module runs too, on every machine that runs `go test` or a hand check.
Before merging a Dependabot pull request, check that `go.mod` and `go.sum`
change only the modules its description lists, read the release notes,
and skim the upstream diff between the two tags (GitHub's compare view)
for new network calls, `os/exec`, `unsafe`, file access or `init()` side
effects. Read it closely for modules that see server bytes, the terminal
or the token (for example `coder/websocket`, `golang.org/x/net`,
`golang.org/x/text`, `golang.org/x/term`, the charmbracelet libraries),
for major versions, for new modules, and for every Action.

govulncheck runs in CI on every pull request that isn't docs-only, every push to `main` and
nightly, and fails the run on a known vulnerability that the code
reaches. The same job also uploads its findings to the repository's
Security → Code scanning page (category `govulncheck`), so a
vulnerability published since the last push shows there after the
nightly run, without opening the Actions log, and a pull request's code
scanning check shows the alerts it adds (a pull request from a fork has
a read-only token and cannot upload, so its findings are only in the job
log). GitHub turns the nightly run off after 60 days without activity;
re-enable the workflow in the Actions tab then. govulncheck also covers
the Go standard library of the `go.mod` version, which Dependabot does
not watch.
Code scanning lists everything govulncheck finds, at three levels: error
(the code calls the vulnerable function), warning (it imports the package)
and note (only a required module has it). An alert on `main` closes at the
next run on `main` that no longer finds it.

## License

MIT: see [LICENSE](LICENSE). The Apron protocol in `protocol/` has its own
license files. The emoji names of the `:` completion are gemoji's table,
v4.1.0 (MIT), kept in `internal/ui/gemoji/` with its notice in
`internal/ui/gemoji/LICENSE`.
