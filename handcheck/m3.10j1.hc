# M3.10j1: Enter on a link to a known room you are not in opens it to read,
# against aprond. You leave #General and Ops; a link to #General, in a room
# you are in, opens it with its messages and the line above the input, and
# a link in it opens Ops in its place. Nothing is joined and nothing is
# copied. Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test
user  bob   guest Bob
room  Ops by bob with me say "hi from ops"
room  design by me with bob say "start of design"

check "you leave two rooms, one of them named in the other"
  start
  see   "#General"
  key   ctrl+k
  type  "general"
  key   enter
  type  "see #Op"
  key   enter
  key   enter
  see   "see #Ops"
  type  "/leave"
  key   enter
  see   "left #General"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "hi from ops"
  type  "/leave"
  key   enter
  see   "left #Ops"
  key   ctrl+k
  type  "design"
  key   enter
  see   "start of design"
  key   ctrl+k
  see   "not joined"
  key   esc

check "Enter on a link to #General opens it to read"
  type  "old room https://link.apron.chat/#room=general"
  key   enter
  see   "old room https://link.apron.chat/#room=general"
  key   esc
  key   o
  see   "Apron link · not joined · #General"
  see   "Enter read"
  key   enter
  see   "not joined: new messages don't show"
  see   "see #Ops"
  see   "MESSAGES"
  see-not "copied"

check "a link there opens a second room in its place"
  key   o
  see   "#Ops · not joined"
  see   "Enter read"
  key   enter
  see   "hi from ops"
  see   "not joined: new messages don't show"
  see-not "see #Ops"
  see-not "copied"
