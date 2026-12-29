# M3.6a3 (PR #549): `:` in the reaction picker searches emojis by name,
# against aprond (whose pinned commit lists `reactions`). You made #design
# with bob, who posted in it. `:100` lists 💯 and picks no recent emoji,
# Enter adds it, the recent list then has it first and marked, a search with
# no match says so, and Esc closes. The message's own reactions, the move
# keys, a paste and short screens are checked by the tests.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "pager handover at eleven"
post  bob design "ship it? the checks are green"

check "+ then :100 searches: 💯 is listed, and the hint is the search's"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "ship it? the checks are green"
  key   esc
  type  "+"
  see   ": search"
  type  ":100"
  see   ":100:"
  see   "Enter pick · ↑↓ move · Esc close"
  see-not "[💯 1]"

check "Enter adds 💯: the reactions row shows it when aprond's record arrives"
  key   enter
  see-not "react to"
  see   "[💯 1]"

check "+ shows 💯 first on the recent line, marked"
  type  "+"
  see   "1 [💯]"

check "a search with no match says so, and Esc closes"
  type  ":zzzz"
  see   "no match"
  key   esc
  see-not "react to"
  see   "MESSAGES"
