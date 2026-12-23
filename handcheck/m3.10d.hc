# M3.10d (PR #612): rooms you are not in, named in text and in the `o`
# view, against aprond. You rename aprond's first room, `#General` (ID
# `general`), to Operations and leave it; Ctrl+K in #design then lists
# it. A message there, `see #general and #nope`, shows `#general
# (Operations)` and nothing after `#nope`. `o` on it shows `#Operations`
# with `not joined`, and Enter says `/join general` and stays in the view.
# After `/join general`, Enter in `o` goes there.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: what you had there is replaced by a link.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "a room you left, listed by Ctrl+K, shows its title after its ID"
  start
  see   "#General"
  key   ctrl+k
  type  "general"
  key   enter
  type  "/rename Operations"
  key   enter
  see   "renamed #General to #Operations"
  type  "/leave"
  key   enter
  see   "left #Operations"
  key   ctrl+k
  type  "design"
  key   enter
  see   "start of design"
  key   ctrl+k
  see   "not joined"
  see   "#Operations"
  key   esc
  type  "see #general and #nope"
  key   enter
  see   "see #general (Operations) and #nope"
  see-not "#nope ("

check "o lists the room as not joined, and Enter says how to join"
  key   esc
  key   o
  see   "#general · #Operations in Hand check, not joined"
  see   "Enter copy"
  key   enter
  see   "you are not in #Operations: /join general"
  see   "VIEW"

check "joined, Enter on it goes there"
  key   q
  key   esc
  type  "/join general"
  key   enter
  see-not "not joined"
  see   "#Operations"
  key   ctrl+k
  type  "design"
  key   enter
  see   "see #general (Operations)"
  key   esc
  key   o
  see   "Enter go"
  key   enter
  see   "SELECT"
  see-not "VIEW"
  see-not "see #general"
