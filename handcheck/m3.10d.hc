# M3.10d (PR #612): rooms you are not in, named in text and in the `o`
# view, against aprond. You rename aprond's first room, `#General` (ID
# `general`), to Operations and leave it; Ctrl+K in #design then lists
# it. A message there, `see #general and #nope`, shows `#Operations` in
# place of the ID (since M3.10g) and `#nope` as written. `o` on it shows
# `#Operations` with `not joined`, and Enter opens it to read (since
# M3.10j1). After `/join`, Enter in `o` goes there.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "a room you left, listed by Ctrl+K, is shown by its title"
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
  see   "see #Operations and #nope"
  see-not "see #general"

check "o lists the room as not joined, and Enter opens it to read"
  key   esc
  key   o
  see   "#Operations · not joined · #general"
  see   "Enter read"
  key   enter
  see   "not joined: new messages don't show"
  see-not "copied"
  see   "MESSAGES"

check "joined, Enter on it goes there"
  key   i
  type  "/join"
  key   enter
  see-not "new messages don't show"
  see   "#Operations"
  key   ctrl+k
  type  "design"
  key   enter
  see   "see #Operations and"
  key   esc
  key   o
  see   "Enter go ·"
  key   enter
  see   "MESSAGES"
  see-not "VIEW"
  see-not "see #Operations and"
