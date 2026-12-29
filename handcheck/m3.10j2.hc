# M3.10j2: Enter on a link to a room not known asks its server about it,
# against aprond. You leave #General (ID `general`) and open no list of
# rooms after that, so nothing has named it; an Apron link to it opens it
# to read with its messages. Nothing is joined and nothing is copied.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"

check "you leave a room, and no list is asked after"
  start
  see   "#General"
  key   ctrl+k
  type  "general"
  key   enter
  type  "hi from general"
  key   enter
  see   "hi from general"
  type  "/leave"
  key   enter
  see   "left #General"
  see   "start of design"

check "Enter on a link to #General asks about it and opens it to read"
  type  "old room https://link.apron.chat/#room=general"
  key   enter
  see   "old room https://link.apron.chat/#room=general"
  key   esc
  key   o
  see   "Apron link · #general"
  see   "Enter read"
  key   enter
  see   "not joined: new messages don't show"
  see   "hi from general"
  see   "MESSAGES"
  see-not "VIEW"
  see-not "copied"
