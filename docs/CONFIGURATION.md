# Configuration

The settings in `config.toml`, and where apron-tui keeps its files.

## Settings

`config.toml` holds these settings. Each is optional: one that is not set has
its default. `F2` in the UI shows each with the value in effect and where it
comes from. `e` there edits the file and applies it when the editor exits
without an error; `r` applies the file as it is now, such as after an edit
made somewhere else. Neither needs a restart. [`apron-tui config
init`](COMMANDS.md#apron-tui-config) writes a file that lists them all,
commented out.

```toml
notify = ["status", "bell"]
idle_after = "15m"
```

- `notify`: how you are told about what is for you, any of five words.
  `"status"` is the record in a terminal that keeps them (Rex), `"bell"` the
  terminal's bell, `"desktop"` a [banner](GUIDE.md#banners) of the desktop
  while you are away. `"osc777"` and `"osc9"` send the banner with that
  sequence in any terminal; without them `"desktop"` picks the terminal's
  own. A banner is sent once, however many of the three are listed, and
  `"osc777"` goes before `"osc9"`.
  [`/notify test`](GUIDE.md#trying-it-notify-test) sends the banner and the
  bell to try them. The default is `["status"]`;
  `["status", "bell"]` gives both, and `[]` none.
- `notify_about`: what counts and rings, as the web client's "Notify me
  about": one or more of `"mentions"`, `"replies"` (to you), `"private"`
  (every message in private rooms), and `"joined"` (every message in rooms
  you joined). The default is `["mentions", "replies", "private"]`. On a
  server that lists its rooms, a joined room past the 5,000 rooms
  apron-tui lists (an account with more) has no row in the sidebar: it
  rings only for mentions and replies, never for being private or joined,
  and no summary rings for what it missed. A room the server did not list
  (one apron-tui learned from a message) is not that case.
- `title_unread`: `false`, the default: the terminal's title is always
  `apron-tui`. `true`: it says how many unread messages are for you, on all
  your servers together, such as `apron-tui (3)`; at zero it is
  `apron-tui`. It counts what `notify_about` says; a muted room counts only
  mentions, and a paused server or one on `dnd` nothing
  ([Unread in the window title](GUIDE.md#unread-in-the-window-title)). It
  needs neither `notify` nor a terminal that keeps records. `e` or `r`
  in the Preferences applies a change at once.
- `away_after`: how long after the terminal loses focus the status bar
  says `away`. The default is `"10s"`.
- `idle_after`: how long without a key or the mouse the terminal stays
  in use; after that, the room on screen is no longer marked read, and
  others may see you idle. The default is `"5m"`.
- `return_key`: what Return does. `"cr"`, the default: Return sends and
  `Ctrl+J` makes a new line (not in a thread's title: [A thread from a
  message](GUIDE.md#a-thread-from-a-message-t)). `"lf"` is for a terminal
  that sends `Ctrl+J`'s byte for Return, as some phone keyboards do: there
  `Ctrl+J` sends too. When Return makes a new line instead of sending, the
  status bar says so, and `/set return lf` changes it until apron-tui quits.
- `input_history_mib`: how much the input history keeps of what you
  sent (`Ctrl+R` searches it), in MiB across all rooms: a whole number
  from 0 to 64. The default is `5`; `0` keeps none. It is in memory only
  and lost on quit; past the limit the oldest entries go.
- `up_edits_last`: `false`, the default: `Up` in an empty input selects as
  before (the newest row, or the first unread message in a room opened at its
  unread line; the unsent message that failed or has no reply where the newest
  row is a [new thread that waits](GUIDE.md#unsent-messages)), and `e` edits a
  message of yours. `true`: `Up` there edits your newest message in the room
  (or thread) instead, as `e` does, or your newest unsent message; with none,
  where `e` would refuse, or while the status bar says `↑ retry or discard`, it
  selects as before. `e` or `r` in the Preferences applies a change.
- `ascii`: `true` draws ASCII glyphs, `false` line and other symbols,
  whatever the locale. Unset, the locale decides: ASCII when it is not
  UTF-8.
- `mouse`: `true`, the default: taps and the wheel go to apron-tui.
  `false`: the terminal's own text selection works, and apron-tui starts
  with the mouse off. `/mouse` changes it until apron-tui
  quits; `e` or `r` in the Preferences applies a `mouse` that changed in
  the file, in place of that.
- `terminal_links`: `true`, the default: a web address in a message, or in
  the list `o` opens, is written as a terminal link (OSC 8), so that a
  `⌘`-click or a tap in the terminal opens it ([Terminal
  links](GUIDE.md#terminal-links)). `false`: it is text only. It does not
  depend on `mouse`, colour or `ascii`, and no terminal is detected: one that
  does not know terminal links should ignore them. `e` or `r` in the
  Preferences applies a change at once.
- `auto_pictures`: `"off"`, the default: a picture is fetched only when you
  ask. `"download"`: the pictures on screen in rooms you joined are fetched by
  themselves, so that `p` shows them at once. Those at the other addresses the
  server lists for its files load too, but for one on your own network (such as
  a private or loopback address; the guide below has the whole list): that one
  is not contacted by itself, its card says `your network`, and `p` fetches it.
  To tell, apron-tui looks the other address's name up, unless it is written
  as numbers or is a `localhost` name. The chat server's own address is never
  held back for being on your own network.
  Whoever runs a picture's address then sees your IP address and about when you
  read, and anyone who can post in such a room can make this computer fetch and
  decode a file. One picture that loads by itself is at most 5 MiB, and none
  starts once 200 MiB have come for all of them, until you quit; one you ask
  for may be 20 MiB, as with `"off"`.
  More:
  [Pictures that download by
  themselves](GUIDE.md#pictures-that-download-by-themselves).
  `"show"`: they are also drawn in the room by themselves, with the same
  limits and cost. Their rows are kept free from the start where the server
  states the size, `p` closes them, and one you closed stays closed until you
  open it or quit, with a few exceptions that the guide lists. `p` on a message
  with a picture open and another held back or failed opens that one first, and
  the next `p` closes all. More: [Pictures that open by
  themselves](GUIDE.md#pictures-that-open-by-themselves).
  `e` or `r` in the Preferences applies a change at once; `"off"` frees what
  was loaded.

The times are such as `"30s"` or `"10m"`, at most `"24h"`. A setting this
version does not know is ignored, and named in the Preferences, in case of
a typo. `NO_COLOR` in the environment, not a setting, turns colour off, and
`BROWSER` there names a program that `Enter` runs on a link ([the `BROWSER`
variable](GUIDE.md#the-browser-variable)).

## Files

| Path | What |
|---|---|
| `~/.config/apron-tui/servers.toml` | The server list. `login` and `tail --save` add to it and `logout` removes from it; you may edit it (comments are not kept when the program rewrites it). |
| `~/.config/apron-tui/config.toml` | The [settings](#settings). The program never rewrites it: `apron-tui config init`, or `e` in the Preferences when there is none, creates it with every setting commented out (mode 0600). Settings it does not know are ignored (and named in the Preferences). `F2` in the UI shows what is in effect; `e` there edits it and applies it when the editor exits without an error, and `r` applies it as it is now, such as after an edit made somewhere else; neither needs a restart. |
| `~/.local/state/apron-tui/servers/<key>/account.json` | The stored account and token, mode 0600. |
| `~/.local/state/apron-tui/servers/<key>/state.json` | The room you were in, where you read to in each room, and each room's checkpoint (the thread marks use it; a room still opens at its newest messages), mode 0600, no token. One apron-tui per server writes it (`state.lock`). Past 4 MiB, what is saved for user ids other than the one signed in goes first; then, if that is not enough, your rooms with the longest ids lose their saved read position and checkpoint. `logout` removes it with the rest of the server's state. |
| `~/.local/state/apron-tui/servers/<key>/tail-<name>.json` | Only with `tail --resume[=name]`: where each room stopped, mode 0600, no token. `logout` removes it with the rest of the server's state. |
| `~/.local/state/apron-tui/logs/<key>/reads.log` | Always written by the UI: one line per decision about a room's read position and its "new messages" divider (where a room's position started and why, what an unopened thread counted, each read, each new read position the server sent for you (`cursor-received`; one sent again that changes nothing has no line), each read position sent to the server (`cursor-sent`, with why) or held back or dropped (`cursor-not-sent`, with the reason; one that only waits for its turn, at most one per room and 20 in all per second, or for its room to load, and one forgotten with its room have no line), what was saved, where the divider went), so an unexpected divider can be traced back across runs. JSON lines, mode 0600, rotated at 1 MiB to `reads.log.1`. The version (as `apron-tui --version` prints it) on each run's `start` line, room ids, message ids and reasons only, with each room's title on its `listed` line: no message text or tokens, and no user names beyond what a room's title holds (a title can be a person's name). It stays after `logout`; delete `logs/<key>/` to remove it. To follow one room: `grep '"room":"<room_id>"' reads.log`; the `run` field tells apart the runs. `logout` does not remove it. |
| `~/.local/state/apron-tui/logs/<key>/debug.log` | Only with `--debug`: one log per server (`<key>` is a hash of the address; the first line of each file names the server, and `tail` and `login` print the path). Every line has a `run` field to tell apart two commands on the same server. `logout` does not remove it. A `debug.log` directly in `~/.local/state/apron-tui/` is from an older version and can be deleted. |
| `$TMPDIR/apron-tui-draft-<random>/draft.md` | The text of the input while [your editor](GUIDE.md#writing-in-your-editor) has it (the system's folder for temporary files where `$TMPDIR` is not set): the folder has mode 0700, the file 0600. The folder goes when the text has been taken, or when apron-tui ends. It stays, and apron-tui prints the file's path as it ends, where the text is over the input's limit or can't be read, was saved after the editor returned, or was not yet in the input, or named in the status bar, when you quit or a `SIGTERM` came; the folder's path where `draft.md` is gone and other files are in it. A folder still there, while the editor is open or later, stays with nothing printed if apron-tui is killed or its terminal closes. |
| `$TMPDIR/apron-tui-heic-<random>/` | While a [HEIC photo](GUIDE.md#heic-photos) is converted: a copy of the photo, its location included, and the JPEG made of it. The folder has mode 0700, the copy 0600. It goes when the conversion ends or is stopped. It can stay if apron-tui crashes, its terminal closes, or a second signal ends it while it is still stopping a conversion; you can delete it then. |

[`apron-tui servers`](COMMANDS.md#apron-tui-servers) prints, for each server,
where its `servers/<key>/` and `logs/<key>/` directories are, when they are
there.

`$XDG_CONFIG_HOME` and `$XDG_STATE_HOME` move these. The program refuses
config files that other users can write, and state files with any mode but
0600.

After a downgrade, an older apron-tui refuses a file that a newer one wrote,
and says to update; it does not change or delete the file. Only `logout`,
when you run it, still removes a newer `account.json`, token included.
