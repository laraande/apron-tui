# fix-links-enter-clue: in the `o` list the line above the status bar says
# what Enter does on the selected link, against aprond. You leave #General;
# a message in #design links to it, to #Ops, where you are, and to an
# invite. The line changes with `j`, and Enter does what it says. Look at
# the report for the line's place: dim, right above the bar.
#
# This WRITES TO THE CLIPBOARD of the terminal it runs in (OSC 52), where
# the terminal passes it: what you had there is replaced. No link here is
# one that opens a browser.

me    email me@hc.test
user  bob   guest Bob
room  Ops by bob with me say "hi from ops"
room  design by me with bob say "start of design"

check "you leave a room, and post links to it, to Ops and an invite"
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
  key   ctrl+k
  type  "design"
  key   enter
  see   "start of design"
  type  "see #Op"
  key   enter
  type  "https://link.apron.chat/#room=general&token=x https://link.apron.chat/#room=general"
  key   enter
  see   "see #Ops"

check "on a room you are in the line says Enter goes there"
  key   esc
  key   o
  see   "VIEW"
  see   "Enter goes to the room"
  see-not "Enter copies it"

check "on an invite it says Enter copies it, and Enter does"
  key   j
  see   "invite or sign-in link"
  see   "Enter copies it"
  see-not "Enter goes to the room"
  key   enter
  see   "copied; "
  see   "VIEW"

check "on a room you left it says Enter opens it to read, and Enter does"
  key   j
  see   "Enter opens it to read"
  key   enter
  see   "not joined: new messages don't show"
  see   "hi from general"
  see-not "VIEW"
