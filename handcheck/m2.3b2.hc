# M2.3b2 (PR #118): unsent messages as rows. aprond lets each user post
# one new message a minute here, so the second post is answered with
# retry_after: its row says it is rate limited and counts down, and the
# post after it waits behind it. On them: the status bar's count, the
# keys of the selected row, x, e, and Ctrl+C's question. A failed row
# (red), a post with no reply, the sent row of a post that does not show,
# and an identity change are checked by hand (the PR's checkboxes): the
# scenario language cannot make aprond refuse a post, hold its answer, or
# drop the connection.
# aprond has a #General room of its own, current at the start.

server --messages-per-minute 1
me    email me@hc.test

check "the first post goes; the second is rate limited, its row counting down in yellow"
  start
  see   "#General"
  type  "first post"
  key   enter
  see   "first post" above "─"
  type  "second post"
  key   enter
  see   "rate limited — sending again in" above "┆ second post"
  see   "rate limited — sending again in" in yellow
  see   "1 unsent"

check "a third post waits behind it, and the count says 2 unsent"
  type  "third post"
  key   enter
  see   "waiting for the message above" above "┆ third post"
  see   "2 unsent"

check "Ctrl+C asks first, in yellow in the status bar, the count said once; n keeps both"
  key   ctrl+c
  see   "INSERT  quit and drop 2 unsent? y/N"
  see   "quit and drop 2 unsent? y/N" in yellow
  see   "─" above "quit and drop 2 unsent? y/N"
  see   "y yes · n no"
  see-not "2 unsent ·"
  key   n
  see-not "quit and drop"
  see   "2 unsent"

check "Up selects the newest unsent post, and the status bar lists its keys"
  key   up
  see   "SELECT"
  see   "R retry the one above · x discard · e edit"

check "the rate-limited row offers x and e, not R"
  key   k
  see   "x discard · e edit"
  see-not "R retry the one above"

check "x discards the post behind it at once, and says so"
  key   j
  key   x
  see   "discarded"
  see-not "third post"
  see   "1 unsent"

check "e puts the rate-limited text back into the input, and it leaves the outbox"
  key   e
  see   "INSERT"
  see   "› second post"
  see-not "unsent"
  see-not "rate limited"
