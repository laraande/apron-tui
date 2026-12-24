# M3.10b (PR #601): links to copy, /log, and room titles in text, against
# aprond. aprond's first room, `#General` (ID `general`), is renamed to
# Operations, so that its title differs from its ID. A message that says
# `see #general and #nope` shows `#Operations` in place of the ID (since
# M3.10g) and `#nope` as written; `L` on it says `copied a link to this message`; in the sidebar
# cursor it says `copied a link to #Operations`, and on the heading the
# server's name; `/log` opens the server panel.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: what you had there is replaced by a link. Paste
# it in a browser afterwards to see that the address arrives whole.

me    email me@hc.test

check "a #room_id in a message shows the room's title"
  start
  see   "#General"
  type  "/rename Operations"
  key   enter
  see   "renamed #General to #Operations"
  type  "see #general and #nope"
  key   enter
  see   "see #Operations and #nope"
  see-not "see #general"

check "L on the message copies a link to it"
  key   esc
  key   shift+l
  see   "copied a link to this message"

check "L in the sidebar cursor copies a link to the room"
  key   h
  key   shift+l
  see   "copied a link to #Operations"

check "L on the server's heading copies a link to the server"
  key   k
  key   shift+l
  see   "copied a link to Hand check"

check "/log opens the server panel"
  key   esc
  type  "/log"
  key   enter
  see   "SERVER"
  key   esc
  see   "INSERT"
