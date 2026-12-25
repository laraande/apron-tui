# M3.10k1: in a room open to read, a post, a reply or a reaction joins it
# first, against aprond. Three public rooms bob made and you are not in.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"
room  Dev by bob say "hi from dev"
room  Lab by bob say "hi from lab"

check "the empty input of a room open to read says posting joins"
  start
  see   "#General"
  key   ctrl+k
  see   "not joined"
  type  "ops"
  key   enter
  see   "hi from ops"
  see   "not joined: new messages don't show"
  see   "posting joins"

check "a message joins the room and shows once, and the line goes"
  type  "hello ops"
  key   enter
  see   "hello ops"
  see-not "new messages don't show"
  see-not "posting joins"
  see-not "not joined, nothing sent"
  see-not "could not join"
  # Once: no unsent row and no sent row beside the message.
  see-not "1 unsent"
  see-not "it shows here when the room reloads"

check "a reply joins another room"
  key   ctrl+k
  type  "dev"
  key   enter
  see   "hi from dev"
  see   "posting joins"
  key   esc
  key   r
  see   "reply to"
  type  "answer to bob"
  key   enter
  see   "answer to bob"
  see-not "could not join"
  see-not "1 unsent"
  see-not "new messages don't show"
  see-not "posting joins"

check "a reaction joins a third room"
  key   ctrl+k
  type  "lab"
  key   enter
  see   "hi from lab"
  see   "new messages don't show"
  key   esc
  key   +
  key   1
  # The reactions row, once aprond's record came; not the row `adding 👍…`.
  see   "[👍 1]"
  see-not "1 unsent"
  see-not "new messages don't show"
  see-not "reaction not sent"
