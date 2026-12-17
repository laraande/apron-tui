# M3.1c2 (PR #373): `#` rooms in the completion popup, against aprond at
# the runner's 100 columns. Typing `#` at the start of a word lists the
# joined rooms of the server in view, above the input; typing narrows it
# by the start of the room's ID or its name, the arrow keys move the ▶,
# Esc closes it for that word, and Enter puts `#<room_id> ` in the draft.
#
# aprond names its own room `general` (title `General`) and numbers the
# rooms it makes (`room_set` gives the room_id `7`, say), so the scenario
# finds `design` by its title with `#des` and inserts `#general `. The
# sidebar and the open room show `design` and `General` too, so the
# checks look for them in the popup: `#general` with its name beside it,
# and `design` on a line under the popup's `rooms` title.
#
# Not here (the scenario cannot make a room ID that cannot be typed
# safely, since aprond only makes valid ones): the `[≈]` rows and their
# notices are in the unit tests and goldens.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"

check "typing # opens the list of rooms above the input, with its hint"
  start
  see   "welcome to #design"
  type  "#"
  see   "Enter choose"
  see   "─ rooms ─" above "#general"
  see   "─ rooms ─" above "design"
  see   "INSERT"
  see   "↑↓ move · Enter choose · Esc close"

check "typing narrows it to the rooms whose ID or name starts with the text"
  type  "des"
  see   "─ rooms ─" above "design"
  see-not "#general"

check "Esc closes it for the word and keeps the text, a new # opens it again"
  key   esc
  see-not "Enter choose"
  see   "› #des"
  type  "i"
  see-not "Enter choose"
  type  " #"
  see   "Enter choose"
  see   "#general"
  key   ctrl+u

check "Down moves the ▶ and Enter puts #general and a space in the draft"
  type  "#"
  see   "▶"
  key   down
  key   up
  type  "gen"
  see   "▶ #general"
  key   enter
  see   "› #general"
  see-not "Enter choose"
  key   ctrl+u

check "a # inside a word opens nothing"
  type  "tag#ge"
  see-not "Enter choose"
  key   ctrl+u
