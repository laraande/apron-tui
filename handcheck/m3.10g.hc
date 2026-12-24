# M3.10g (PR #629): a room's title before its ID, against aprond. You
# rename aprond's first room, `#General` (ID `general`), to Operations. A
# message in #design that names `#general` then shows `#Operations` and
# not the ID. Once you have left the room, `o` on the message shows
# `#Operations · not joined · #general`, and the line of an Apron link to
# it says `not joined` right after `Apron link`.
#
# By hand, with `NO_COLOR` set for the client: `#Operations` in the
# message is underlined.
#
# It presses no Enter in `o` and copies nothing.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "a renamed room you are in is named by its title"
  start
  see   "#General"
  key   ctrl+k
  type  "general"
  key   enter
  type  "/rename Operations"
  key   enter
  see   "renamed #General to #Operations"
  key   ctrl+k
  type  "design"
  key   enter
  see   "start of design"
  type  "ask in #general first https://link.apron.chat/#room=general"
  key   enter
  see   "ask in #Operations first"
  see-not "ask in #general"

check "o on it names no server and shows the ID last"
  key   esc
  key   o
  see   "#Operations · #general"
  see-not "not joined"
  see-not "in Hand check"

check "once left, o says not joined before the ID"
  key   q
  key   esc
  key   ctrl+k
  type  "Operations"
  key   enter
  type  "/leave"
  key   enter
  see   "left #Operations"
  key   ctrl+k
  type  "design"
  key   enter
  see   "ask in #Operations first"
  key   esc
  key   o
  see   "#Operations · not joined · #general"
  see   "Apron link · not joined · #Operations"
