# Keys

The keys of apron-tui, what each does, and why it is that key. Agreed on
2026-12-28 after a review of all the keys together.

Every key on this page is built: a row marked **now** works today. For what
works in your copy, press `?` in selection mode, or `F1`; [GUIDE.md](GUIDE.md)
describes it in detail.

- [The five to remember](#the-five-to-remember)
- [How the keys were chosen](#how-the-keys-were-chosen)
- [Writing](#writing)
- [On a message](#on-a-message)
- [Rooms](#rooms)
- [Lists, views and questions](#lists-views-and-questions)
- [The app](#the-app)
- [What changes in M4.1](#what-changes-in-m41)
- [Choices that were close](#choices-that-were-close)
- [What other apps do](#what-other-apps-do)
- [Keys that something else takes](#keys-that-something-else-takes)
- [Sources](#sources)

## The five to remember

| Key | What it does |
|---|---|
| `Esc` | From writing to the messages, and back |
| `Enter` | Sends what you wrote; on a message, everything you can do with it |
| `Ctrl+O` | Go to a room |
| `/` | The commands, for everything done now and then |
| `?` | All the keys (`Ctrl+/` while writing; `F1` in Terminal.app) |

The rest are shortcuts. The menus show them beside each action, so they can
be learned by use.

## How the keys were chosen

The people we choose for know **chat apps first and shells second**. So a
key for a room or a message follows chat apps, and a key that edits text
follows the shell, since a terminal cannot receive the `Cmd` keys that chat
apps use for editing.

1. **`Enter` on a message opens a menu of all its actions**, each with its
   letter, if it has one. People recognize an action in a list more easily
   than they recall a letter, and the menu teaches the letters.
2. **No action needs a capital letter**, except `G` for the newest message.
   A phone keyboard capitalizes by itself, and `r` and `R` doing different
   things is a trap.
3. **A letter means one thing** on messages and in the room list. The
   Preferences and the views have a few letters of their own, always named
   on the screen.
4. **A rare action is a slash command**, not a `Ctrl` key. There are few
   good `Ctrl` keys.
5. **A well-known key keeps its meaning.** `Ctrl+Z` is undo and `Ctrl+Y`
   puts text back.
6. **Every action has a key or command that every terminal sends.** Keys with
   `Alt` or `Shift`, `Ctrl` with an arrow, `Ctrl+/`, `F1`–`F12`, `Home`, `End`,
   `PgUp` and `PgDn` are extras (docs/DESIGN.md §8.3). Two actions have only
   extras: moving by a word, and to the start or end of the row on screen.
   Without those keys, `←` and `→` get there a character at a time. Trying
   again, moving a message and copying a link to a message have no key or
   command of their own: `Enter` or the menu tries again, and the menu does the
   other two.
7. **Deleting a message asks first**, since it cannot be undone. Dropping an
   unsent one does not ask: nobody else has seen it. Nor does discarding a
   failed upload's red row: that deletes no message. Nor does cancelling a
   running upload: the file can be sent again. A message that a failed or
   cancelled upload left with no text and no file is deleted without asking:
   no text and no file is lost with it, only what others added to it, such as
   reactions.

## Writing

The status bar says `WRITE` here.

| Action | Key | Built | Why |
|---|---|---|---|
| Send | `Enter` | now | Every chat app |
| New line | `Ctrl+J`; `Shift+Enter`, `Alt+Enter` | now | Chat apps use `Shift+Enter`, which not every terminal sends |
| Cancel a reply, an edit or a thread's title | `Esc` | now | The first `Esc` only cancels |
| Go to the messages | `Esc`; `↑` in an empty input | now | `↑` needs no wait in tmux, which holds `Esc` for a moment |
| Edit your last message | `↑` until it is selected, then `e` | now | In most chat apps `↑` edits it at once: `up_edits_last = true` does that |
| Start, end of the line | `Ctrl+A`, `Ctrl+E` | now | Every shell |
| Start, end of the row on screen | `Home`, `End` | now | A long line takes several rows |
| A word left, right | `Alt+←`, `Alt+→`, `Ctrl+←`, `Ctrl+→`, `Alt+B`, `Alt+F` | now | The Mac's and the shell's keys |
| Delete the word before | `Ctrl+W`; `Alt+Backspace` | now | Every shell |
| Delete the character after | `Delete` | now | Its usual meaning |
| Delete to the end of the line | `Ctrl+K`, with text after the cursor | now | Every shell. With no text after the cursor it opens the room switcher: see [below](#choices-that-were-close). At the end of a line with more lines under it, it does nothing |
| Delete to the start of the line | `Ctrl+U` | now | Most shells; pairs with `Ctrl+K`. |
| Put back what was deleted | `Ctrl+Y` | now | Bash, Claude Code, WeeChat and irssi. |
| Undo | `Ctrl+Z` | now | `Cmd+Z` everywhere else |
| Write in your editor | `Ctrl+X` then `Ctrl+E`; `Ctrl+G` | now | Both as in Claude Code, the first also in bash. zellij, and Chrome on a Mac, take `Ctrl+G` |
| Search what you sent | `Ctrl+R` | now | Every shell |
| Complete a name, command or path | `Tab` (a path: in `/upload`) | now | Every shell |
| Commands | `/` in an empty input | now | Chat apps and Claude Code. Most commands that take no words run with one `Enter`; `/leave` and `/quit` need a second |

## On a message

`Esc` or `↑` gets here, and the status bar says `MESSAGES`. A letter works
directly or in the menu that `Enter` opens.

| Action | Key | Built | Why |
|---|---|---|---|
| **Everything you can do** | `Enter` | now | One key instead of ten letters. The likeliest action comes first, so `Enter` twice does it. On a failed row it tries again at once; on a failed upload's red row it opens the menu, as on a running upload's |
| Older, newer | `↑`, `↓`; `k`, `j` | now | The arrows for everyone, the letters from vim |
| Oldest, newest | `g`, `G` | now | From vim; the one capital, and harmless |
| A page down, up | `Space`, `b`; `PgDn`, `PgUp` | now | As in `less`. `PgUp`, `PgDn`, `Shift+↑` and `Shift+↓` also scroll from the input |
| Back to writing | `Esc`, `i` | now | `Esc` as in Discord and Telegram |
| Back to writing | `↓` on the newest message | now | Undoes the `↑` that got you here |
| Reply | `r` | now | Discord. (`R` reacts in Slack, so one of them had to lose) |
| React | `+` | now | Discord |
| Start a thread | `t` | now | Slack |
| Edit yours | `e` | now | Slack and Discord |
| Delete yours, drop an unsent one or a failed upload's row, or cancel an upload | `d` | now | One key to get rid of a message. Deleting asks first |
| Copy the text | `c`; `y` | now | `c` for copy; `y` is vim's and stays |
| Open a link | `o` | now | "Open"; also in the menu |
| See the picture large | `v` | now | "View"; also in the menu. It downloads the picture |
| Read as plain text | `v` on a message without a picture; on one with a picture, in the menu, or `p` in the picture view | now | Also in the menu. It downloads nothing |
| Show the picture in the room | `p` | now | "Picture"; also in the menu |
| Copy a link to the message | in the menu | now | Rare |
| Move to another room | in the menu | now | Rare |
| Try again, on a failed row | `Enter` | now | The likeliest thing to want there. The menu where it would send as another account |
| Read the room again, when it is open to read | `/refresh`; in the menu | now | New messages do not arrive by themselves there |
| Load a gap | `Enter`, then `Enter` | now | The menu, as on a message, with "Load them" first |
| Mark read past a gap | `/read`; in the menu | now | Rare |

## Rooms

| Action | Key | Built | Why |
|---|---|---|---|
| **Go to a room by name** | `Ctrl+O` | now | Works whatever you have typed. A view and the reactions need `Esc` first |
| The same | `Ctrl+K`, unless there is text after the cursor | now | Slack, Discord, Element and gomuks |
| Next, previous room | `Ctrl+N`, `Ctrl+P` | now | WeeChat and irssi |
| Next, previous room | `Alt+↓`, `Alt+↑` | now | Five of the six chat apps. `Ctrl+R` finds what you sent |
| Next unread room | `n` on a message or in the room list; `Alt+A` | now | A common action that had no key. `Alt+A` as in WeeChat, irssi and gomuks |
| Room by number | `1`–`9` on a message or in the room list; `Alt+1`–`Alt+9` | now | As the sidebar numbers them |
| Into the room list | `←` or `h` on a message | now | The list is on the left. In a narrow window without it, this opens the switcher |
| First, last in the room list | `g`, `G` | now | As in the messages |
| Out of the room list | `→` or `l`; `Esc` or `i` to write | now | |
| Go to the selected room | `Enter` | now | |
| Mute the selected room | `m`; `/mute` | now | The only meaning of `m` |
| Who is in the room | `/members` | now | Rare |
| Copy a link to the selected room or server | `c` | now | `c` copies, as on a message |
| Your status, on a server's name | `s`; `/status` | now | |

## Lists, views and questions

| Where | Keys | Built |
|---|---|---|
| Anywhere with a list | `↑` `↓` move, `Enter` chooses (in the member list it opens a menu), `Esc` closes | now |
| Switcher, sent messages, completion | also `Ctrl+P`, `Ctrl+N` to move, and type to filter | now |
| Help | `/` filters, `q` closes | now |
| Menus | also `1`–`9` | now |
| Reactions | `1`–`5` pick, `:` searches | now |
| Links | `Enter` copies the link, and opens it where a browser can be reached; `y` or `c` copies; `q` or `o` closes | now |
| Text view | `Space`, `b`, `g`, `G` scroll, `p` the picture, `q` or `v` closes | now |
| Picture view | the arrows move over it, `Tab` the next file, `Shift+Tab` the one before, `Enter` the next size, `p` the text, `q` or `v` closes | now |
| Preferences | `e` edits the file, `r` reloads it, `p` pauses notifications, `q` closes | now |
| Member list | `j` `k` (`Shift+↑` `Shift+↓`), `Space` `b` (`PgDn` `PgUp`), `g` `G` move the cursor; `r` asks again after a failed ask, `q` closes; `Enter` opens a menu on the person, `c` copies their ID | now |
| A person's menu, in the member list | `j` `k`, `Ctrl+N` `Ctrl+P` also move; `c` or `y` copies the ID; `q` closes | now |
| Server panel | `Tab` the next server, `Shift+Tab` the one before, `q` closes | now |
| Long lists and views | also `j`, `k`, `Space`, `b`, `g`, `G`, `PgUp`, `PgDn`, where there is something to scroll (the member list: above) | now |
| A yes or no question | `y` yes, `n` or `Esc` no | now |
| The box of a refusal | `Enter` or `Esc` closes it, and does nothing else | now |

## The app

| Action | Key | Built | Why |
|---|---|---|---|
| Help | `?` outside the input; `F1`; `/keys` | now | `?` as in lazygit and k9s |
| Help while writing | `Ctrl+/` | now | `Cmd+/` in four of the six chat apps |
| Commands, keeping your draft | `/` on a message or in the room list | now | So a rare command is reachable with a draft in the input |
| Preferences | `,` outside the input; `F2` | now | `Cmd+,` in Slack, Element and Signal |
| Preferences | `/prefs` | now | Works while writing in every terminal |
| Server panel and log | `F3`, `/log` | now | Rare |
| Mouse on or off | `/mouse` | now | Rare |
| Reconnect now | `/reconnect`; `Ctrl+T` | now | Rare. `Ctrl+T` does something only while a server is disconnected, when the status bar names it |
| Redraw | `Ctrl+L` | now | Every shell |
| Quit | `Ctrl+C`; `/quit` | now | Asks first when something is unsent |

## What changes in M4.1

All of M4.1's key changes land before the first release, so nobody has to learn
a key twice.

`Ctrl+U` was also to open a member list in an empty input. That was never
built, and is dropped: the list is `/members`.

## Choices that were close

**`Ctrl+K`: rooms or delete?** Three of the six chat apps open the room
switcher with it, and every shell deletes to the end of the line. While you
write, the cursor is almost always at the end, where there is nothing to
delete. So there it opens the switcher and loses nothing, and it deletes
only when text follows the cursor. `Ctrl+Y` and `Ctrl+Z` bring that back.

**`Ctrl+O` for rooms.** No chat app we looked at uses it for this, but it
is the one key that works whatever is in the input. zellij takes it: there,
use `Ctrl+K`, with no text after the cursor or outside the input.

**`Alt+↑` and `Alt+↓` for rooms.** The risk is tmux, where `Esc` and a
quick `↑` can arrive as `Alt+↑` and change the room. Your draft stays in
the room you left.

**`Ctrl+Y` for putting text back, not the mouse.** On the writing mockup
it stayed the mouse, since undo covers a deletion. But every shell-like
input we looked at uses it to put text back, and it also moves text, which
undo cannot.

**`Ctrl+/` is help, not a second undo.** `Ctrl+/` and `Ctrl+_` are the same
key in terminals without the newer keyboard protocol. The shell's undo is
`Ctrl+_`; ours is `Ctrl+Z`.

**`↑` selects, though most chat apps edit.** Reading and replying are more
common than editing, and `↑` is the sure way to the messages where `Esc` is
slow. `up_edits_last` is there for the chat habit.

**`Enter` on a gap opens the menu**, though loading at once would save a key
press. "Mark read past them" is then in the same place, and nobody has to
know `/read`.

**The menu opens at the message**, not at the bottom of the screen, so it is
clear which message it is about. The bottom is nearer the thumb on a phone.

**No command palette yet.** The message menu and `/` do its work.

Where this page and the writing mockup (`docs/mockups/m4.1-input.html`)
differ, this page is newer.

## What other apps do

Read on 2026-12-28 from official pages and source code. `Cmd` is `Ctrl` on
Windows and Linux, unless noted. An empty cell means we found nothing, not
that the app has nothing.

| Action | Slack | Discord | Teams | Telegram | Element | Signal |
|---|---|---|---|---|---|---|
| Go to a room | `Cmd+K` | `Cmd+K` | `Cmd+E` (search) | | `Cmd+K` | |
| Next, previous room | `Alt+↑↓` | `Alt+↑↓` | | `Alt+↑↓` | `Alt+↑↓` | `Alt+↑↓` |
| Next, previous unread | `Alt+Shift+↑↓` | `Alt+Shift+↑↓` | | | `Alt+Shift+↑↓` | `Alt+Shift+↑↓` |
| Edit your last | `↑` | `↑` (1) | `Alt+Shift+E` | `↑` | `↑` | `↑` |
| Reply | | `R` | `Shift+Cmd+R` | `Cmd+↑↓` | | `Cmd+Shift+R` |
| React | `R` | `+` | `Alt+Cmd+R` | | | `Cmd+Shift+E` |
| Thread | `T` | | | | | |
| Delete | `Delete` | `Backspace` | | `Delete` | | `Cmd+Shift+D` |
| Message actions | | | `Enter` | | | |
| Shortcut list | `Cmd+/` | `Cmd+/` | `Cmd+.` | | `Cmd+/` | `Cmd+/` |

(1) From a help page we could only see in search results.

| Action | WeeChat | irssi | gomuks | iamb |
|---|---|---|---|---|
| Go to a room | | | `Ctrl+K` | `:join` |
| Next, previous room | `Ctrl+N`, `Ctrl+P` | `Ctrl+N`, `Ctrl+P` | `Ctrl+↑↓`, `Alt+↑↓` | `gt`, `gT` |
| Next unread | `Alt+A` | `Alt+A` | `Alt+A` | `:unreads` |
| New line | `Alt+Enter` | | `Alt+Enter` | `Shift+Enter` |
| Reply | | | `/reply` | `:reply` |
| Put back deleted text | `Ctrl+Y` | `Ctrl+Y` | | |

How well-liked terminal apps teach their keys:

- **lazygit** names the panel's keys in the bottom row. `?` lists them all,
  and `Enter` in that list runs one.
- **k9s** keeps the current view's keys at the top; `?` is help.
- **Helix** shows what can follow, once you press the first key of a pair.
- **Claude Code** has `?` for its shortcuts and `/` for a filtered list of
  commands.

What the guidance says:

- Apple: "don't repurpose standard keyboard shortcuts for custom actions".
- Microsoft: "Don't make a shortcut key the only way to perform a task."
- Nielsen Norman Group: show the current mode in at least two ways; make
  "elements, actions, and options visible"; ask before what cannot be
  undone, but not for routine actions.
- WCAG 2.1.4 allows single-letter shortcuts that are active only while the
  thing they act on has the focus. That is our reading of selection mode:
  its letters never act while you write.
- lazygit's author: "Don't require the user to memorise keybindings".

## Keys that something else takes

| What | Takes | Use instead |
|---|---|---|
| zellij, unless locked | `Ctrl+` `G` `P` `T` `N` `H` `S` `O` `B` `Q`; `Alt` with an arrow, and with several letters, `F` among them | `Ctrl+←`, `Ctrl+→` and `Alt+B` for a word; `Ctrl+K` for rooms (with no text after the cursor, or outside the input), `Ctrl+X` `Ctrl+E` for the editor, `n` and `1`–`9` on a message |
| Chrome on a Mac, in every app | `Ctrl+G`, for Gemini | `Ctrl+X` `Ctrl+E`; or turn it off in Chrome: Settings, Gemini in Chrome, "Show Gemini in Mac menu bar and turn on keyboard shortcut on Mac" |
| screen | `Ctrl+A` | `Home`, or `Ctrl+A` then `a` |
| tmux | `Ctrl+B`; holds `Esc` for a moment | `↑` in an empty input |
| macOS, in every app | `Ctrl+←` and `Ctrl+→`, to change spaces | `Alt+←` and `Alt+→`; or turn it off: System Settings, Keyboard, Keyboard Shortcuts, Mission Control |
| Terminal.app | `Alt`, until "Use Option as Meta key" is on; `Home`, `End`, `PgUp` and `PgDn`; `Ctrl+/` | the key in the same table without them, if it has one, such as `Ctrl+W` for `Alt+Backspace`; `Ctrl+←` and `Ctrl+→` for a word, once macOS leaves them; else `←` and `→`; `F1` for the help |

What each terminal was seen to send is in [TERMINALS.md](TERMINALS.md).
On 2026-12-28 every key that `apron-tui keys --record` asks for, the new ones
of M4.1 included, arrived in rex on the phone. In rex on the Mac and in
Terminal.app all of the new ones did but these:

- `Ctrl+←` and `Ctrl+→` on the Mac, in both: macOS takes them. `Alt+←` and
  `Alt+→` arrive, as do `Alt+B` and `Alt+F`.
- `Ctrl+/` in Terminal.app, which does not send it: `F1` and `/keys` open the
  help while writing.

`Ctrl+G` arrived in all three. In a check before that it had not, on a Mac
where Chrome's shortcut for Gemini took it.

**Not yet seen to arrive:** the new keys in Ghostty (BACKLOG "Ghostty
compatibility").

## Sources

Chat apps:
[Slack](https://slack.com/help/articles/201374536-Slack-keyboard-shortcuts),
[Discord](https://discord.com/blog/how-to-navigate-discord-using-only-your-keyboard),
[Teams](https://support.microsoft.com/en-us/accessibility/teams/keyboard-shortcuts-for-microsoft-teams),
[Telegram Desktop's source](https://github.com/telegramdesktop/tdesktop),
[Element's source](https://github.com/element-hq/element-web),
[Signal Desktop's source](https://github.com/signalapp/Signal-Desktop).

Terminal apps:
[WeeChat](https://github.com/weechat/weechat/blob/main/doc/en/includes/key_bindings.en.adoc),
[irssi](https://github.com/irssi/irssi/blob/master/src/fe-text/gui-readline.c),
[gomuks 0.3.1](https://github.com/gomuks/gomuks/tree/v0.3.1),
[iamb](https://github.com/ulyssa/iamb),
[Claude Code](https://code.claude.com/docs/en/interactive-mode),
[lazygit](https://github.com/jesseduffield/lazygit/blob/master/docs/keybindings/Keybindings_en.md),
[k9s](https://k9scli.io/topics/commands/),
[Helix](https://github.com/helix-editor/helix/blob/master/book/src/keymap.md),
[bash](https://www.gnu.org/software/bash/manual/bash.html),
[zellij](https://github.com/zellij-org/zellij/tree/main/zellij-utils/assets/keybinds),
[Gemini in Chrome](https://support.google.com/chrome/answer/16988996).

Guidance:
[Apple, Keyboards](https://developer.apple.com/design/human-interface-guidelines/keyboards),
[Microsoft, Keyboard](https://learn.microsoft.com/en-us/windows/win32/uxguide/inter-keyboard),
Nielsen Norman Group on [modes](https://www.nngroup.com/articles/modes/),
[heuristics](https://www.nngroup.com/articles/ten-usability-heuristics/) and
[confirmation](https://www.nngroup.com/articles/confirmation-dialog/),
[WCAG 2.1.4](https://www.w3.org/WAI/WCAG22/Understanding/character-key-shortcuts.html),
[lazygit's vision](https://github.com/jesseduffield/lazygit/blob/master/VISION.md).
