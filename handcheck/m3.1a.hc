# M3.1a: the session saves each room's checkpoint beside its read cursor
# (state.json), and the UI never resumes from it: after a quit, with
# messages posted while it was closed, a room opens at its newest page,
# with the divider above what came meanwhile. (The changed mark of a
# thread, ◦, is checked by hand in slice j: apron-tui cannot make a
# thread before.)

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "welcome to #ops"

check "after a quit, a room opens at its newest messages, not resumed"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  quit
  post  bob design "first while you were away"
  post  bob design "second while you were away"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "second while you were away"
  see   "new messages" above "first while you were away"
  see   "welcome to #design" above "new messages"
  see   "first while you were away" above "second while you were away"
