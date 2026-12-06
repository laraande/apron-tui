# fix/help-filter-line: while a help filter is typed, its line reads
# "filter: <text>", as when it is kept, never a bare "/<text>" that looks
# like a slash command. Each check is a checkbox of the PR's "Try it by
# hand". aprond has a #General room of its own, current at the start.

me    email me@hc.test

check "typing a help filter: the line says filter:, not a bare /config"
  start
  see   "#General"
  key   f1
  see   "HELP" in bold
  type  "/config"
  see   "filter: config"
  see-not "/config"
  see   "Enter keep · Esc clear"

check "Enter keeps it: the same words, and what / and Esc do"
  key   enter
  see   "filter: config · / change · Esc clear"
