# M3.10k2: in a room open to read, an edit, a deletion or a new thread
# joins it first, against aprond. You leave three rooms of bob's, having
# posted in two of them (in Lab the thread starts from bob's message). The
# question ignores keys for its first 500 ms: the see-not
# before each answer waits a second.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob guest Bob
room  Ops by bob with me say "hi from ops"
room  Dev by bob with me say "hi from dev"
room  Lab by bob with me say "hi from lab"
post  me Ops "ops words"
post  me Dev "dev words"

check "leaving the three rooms leaves them open to read"
  start
  see   "#General"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "ops words"
  type  "/leave"
  key   enter
  see   "left #Ops"
  key   ctrl+k
  type  "dev"
  key   enter
  see   "dev words"
  type  "/leave"
  key   enter
  see   "left #Dev"
  key   ctrl+k
  type  "lab"
  key   enter
  see   "hi from lab"
  type  "/leave"
  key   enter
  see   "left #Lab"

check "e edits your message, Enter asks, and n keeps the text"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "ops words"
  see   "new messages don't show"
  key   esc
  key   e
  see   "editing your message"
  type  " fixed"
  key   enter
  see   "join and save? y/N"
  see-not "not joined, nothing sent"
  key   n
  see   "nothing sent"
  see   "ops words fixed"
  see   "editing your message"

check "Enter and y join the room and save the edit"
  key   enter
  see   "join and save? y/N"
  see-not "could not join"
  key   y
  see   "ops words fixed"
  see-not "editing your message"
  see-not "new messages don't show"
  see-not "not saved"
  see-not "1 unsent"

check "d asks one question, and y joins and deletes"
  key   ctrl+k
  type  "dev"
  key   enter
  see   "dev words"
  see   "new messages don't show"
  key   esc
  key   d
  see   "join and delete? y/N"
  see-not "Delete this message?"
  key   y
  see   "message deleted"
  see-not "new messages don't show"
  see-not "not deleted"
  see-not "1 unsent"

check "t, Enter and y join, make the thread and open it"
  key   ctrl+k
  type  "lab"
  key   enter
  see   "hi from lab"
  see   "new messages don't show"
  # MESSAGES since d, and another room keeps the mode: no esc.
  see   "MESSAGES"
  key   t
  see   "new thread in #Lab"
  key   enter
  see   "join and create? y/N"
  see-not "can't start a thread"
  key   y
  see   "↳ hi from lab" in reverse
  see-not "could not create"
  see-not "new messages don't show"
