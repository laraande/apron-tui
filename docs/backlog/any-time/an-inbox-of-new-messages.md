# An inbox of new messages

- **Kind:** feature
- **What:** a view that lists every room with messages you have not read,
  on all your servers, each with its last new messages. A tap, or `Enter`,
  opens the room, where you reply and react as ever; one step goes back to
  the inbox, which no longer lists what you have read. It is for the phone
  first: under 60 columns there is no sidebar, the header says only
  `3 unread elsewhere`, and at 4 to 7 rows nothing says it (the user,
  2026-12-29).
- **Proposal:** agreed as the start for a mockup (the user, 2026-12-29):

  ```text
   Inbox · 3 rooms
  ▶#ops · Work                    (2)  14:02
     Ada: @you can you check the deploy?
     Bo: it failed again
   @Carol · Friends                 ●  13:47
     Carol: lunch tomorrow?
   #general · Work                  ●  13:30
     Dee: new build is up
     + 11 more
   Friends: reconnecting, may be out of date
   INBOX  tap a room to open
  ```

  - Selection only: no input, so nothing calls for the keyboard. It opens
    only when asked for; a setting to start in it can come later.
  - One list for all servers, not a heading per server: rooms with a
    mention of you first, then direct messages, then the newest. While it
    is open its rows keep their places, and a room with new messages joins
    at the bottom, so that nothing moves under a finger.
  - A room shows its last two new messages, and `+ 11 more`. A muted room
    is listed only when it holds a mention of you, as for `n`.
  - With more than one server, each room names its server, and a narrow
    screen cuts the room's name before the server's goes. Two servers with
    the same title are told apart.
  - Looking at the inbox marks nothing read. A room opens at its
    `new messages` rule and is read by today's rules; one left before its
    newest message was on screen stays listed.
  - The way back is a tap on `‹ Inbox (2)` in the header, in place of
    `3 unread elsewhere`, with a place in the status bar where there is no
    header; also a key and `/inbox`.
  - A server that is not connected keeps its rooms in the list, and a line
    says that they may be out of date; a signed-out one has a line too.
    `nothing new` never shows alone when a server could not be asked.
- **Agreed on the mockup** (docs/mockups/inbox.html; the user, 2026-12-29),
  whose page still calls them proposed, and lists the smaller choices:
  - The key is `u`, on a message and in the room list; in the inbox it
    closes it.
  - A single list, with no heading per server.
  - A room whose new messages are not loaded says so in one line, and the
    inbox asks the server for nothing. Opening the room loads them.
  - At 4 to 7 rows the way back is at the left of the status bar, before
    the mode, in a room and in the switcher.
- **Later:** a filter at the top, for direct messages (`All · Direct`) and
  perhaps for one server. Marking everything read from the inbox is not in
  the first version.
- **Why later:** M4.1 is being built.
- **Done when:** the inbox lists the unread rooms of every server, a tap
  and `Enter` open one, the way back shows the list without what was read,
  a server that is not connected is named, tests at 100, 72 and 44 columns
  and at 6 rows pin it, and docs/GUIDE.md, docs/KEYS.md and the help list
  it.
