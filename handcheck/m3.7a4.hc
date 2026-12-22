# M3.7a4 (PR #566): a thread made with `t` opens replying to the message it
# started from, against aprond. You made #design and bob posted in it. The
# first post in the thread is the link: a reply to a message of #design. The
# other states are checked by the tests. Each check is a checkbox of the
# PR's "Try it by hand".

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob
post  bob design "ship it today"

check "t on bob's message and Enter: the thread opens with REPLY → Bob and the bar"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "ship it today"
  key   esc
  type  "G"
  type  "t"
  see   "THREAD"
  key   enter
  see   "↳ ship it today" in reverse
  see   "REPLY → Bob"
  see   "↪ reply to Bob: “ship it today” (Esc cancels)"

check "/topic in the new thread leaves the bar, and the post after it quotes bob's message"
  type  "/topic our plan"
  key   enter
  see   "our plan"
  see   "↪ reply to Bob: “ship it today” (Esc cancels)"
  see   "REPLY → Bob"
  type  "agreed"
  key   enter
  see   "↪ Bob: ship it today" above "agreed"
  see-not "reply to Bob"

# The first post is deleted, so its quote goes and any quote left would be
# the second post's.
check "the next post has no quote"
  type  "and this"
  key   enter
  see   "and this"
  key   esc
  type  "k"
  type  "d"
  see   "Delete this message?"
  type  "y"
  see   "message deleted" above "and this"
  see-not "↪ Bob"
