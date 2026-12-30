# M3.10b (PR #601): links to copy, /log, and room titles in text, against
# aprond. aprond's first room, `#General` (ID `general`), is renamed to
# Operations, so that its title differs from its ID. A message that says
# `see #general and #nope` shows `#Operations` in place of the ID (since
# M3.10g) and `#nope` as written; the menu's `Copy link to message` on it
# says `copied a link to this message` (M4.1e3); `c` in the sidebar
# cursor says `copied a link to #Operations`, and on the heading the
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

check "the menu's Copy link to message copies a link to it"
  key   esc
  key   enter
  see   "MENU"
  key   down down down down down down down down down down down down
  see   "▶ Copy link to message"
  key   enter
  see   "copied a link to this message"

check "c in the sidebar cursor copies a link to the room"
  key   h
  type  "c"
  see   "copied a link to #Operations"

check "c on the server's heading copies a link to the server"
  key   k
  type  "c"
  see   "copied a link to Hand check"

check "/log opens the server panel"
  key   esc
  type  "/log"
  key   enter
  see   "SERVER"
  key   esc
  see   "WRITE"
