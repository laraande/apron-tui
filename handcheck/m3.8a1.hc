# PR #570 (M3.8a1): what you read in another client is read here.
# `read me` is your account on a second connection, as the web client is.

me    email me@hc.test
user  bob guest Bob
room  alpha   by bob with me say "welcome to #alpha"
room  design  by bob with me say "welcome to #design"
room  ops     by bob with me say "welcome to #ops"

check "a room read in another client loses its mark, another keeps its own"
  start
  see   "welcome to #alpha"     # the room in view: the others count
  post  bob design "design one"
  post  bob design "design two" mention me
  post  bob ops "ops one"
  row   "#design" has "(1)"
  row   "#ops" has "●"
  read  me design
  row   "#design" lacks "(1)"
  row   "#design" lacks "●"
  row   "#ops" has "●"

check "a room read only in part stays unread"
  post  bob design "design three"
  post  bob design "design four"
  row   "#design" has "●"
  read  me design to "design three"
  row   "#design" has "●"
  read  me design
  row   "#design" lacks "●"

check "what was read elsewhere while apron-tui was closed is read"
  read  me ops
  row   "#ops" lacks "●"
  quit
  post  bob design "design while closed"
  post  bob ops "ops while closed"
  read  me ops
  start
  row   "#design" has "●"      # not read elsewhere: still unread
  row   "#ops" lacks "●"
