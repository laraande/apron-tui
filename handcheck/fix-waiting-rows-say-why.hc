# fix-waiting-rows-say-why: what waits behind another write says so and names
# it, and a new thread that waits has a row. aprond lets each user post one
# new message a minute here, so the second post is rate limited: a reaction
# to the first message and a new thread wait behind it. A move, an edit and
# a deletion with no reply need aprond to hold an answer, which the scenario
# language can't make it do: the UI tests pin them.

server --messages-per-minute 1
me    email me@hc.test

check "a reaction to an older message says it waits for the unsent one"
  start
  see   "#General"
  type  "first post"
  key   enter
  see   "first post" above "─"
  type  "second post"
  key   enter
  see   "rate limited — sending again in" above "┆ second post"
  key   up
  key   k
  key   +
  key   1
  see   "waiting for your unsent message"
  key   esc
  see   "WRITE"

check "a new thread has a row right under it, naming what it waits for"
  type  "/thread pager rota"
  key   enter
  see   "waiting for the message above" above "┆ ↳ new thread: pager rota"
  see   "3 unsent"

check "d on the thread's row takes it away, and says so"
  key   up
  see   "Enter actions · d discard"
  key   d
  see   "discarded"
  see-not "new thread: pager rota"
  see   "2 unsent"
