# M3.10e (PR #618): a `#room_id` no list has named, asked about on its
# own, against aprond. You rename aprond's first room, `#General` (ID
# `general`), to Operations and leave it, which puts #design in view,
# and open no list of rooms after that. A message there, `see #general and #nope`, then shows
# `#general (Operations)` with no key pressed after sending it, and
# nothing after `#nope`.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "a room you left, with no list asked since, is asked about"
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
  # The view is on the first row now, #design. Ctrl+K would ask for the
  # list of rooms not joined, which names #general.
  see   "start of design"
  type  "see #general and #nope"
  key   enter
  see   "see #general (Operations) and #nope"
  see-not "#nope ("

check "the room asked about is listed by o, not joined"
  key   esc
  key   o
  see   "#general · #Operations in Hand check, not joined"
