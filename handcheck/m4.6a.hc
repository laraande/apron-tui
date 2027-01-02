# M4.6a (PR #842): an embed that is no file is drawn as a card, against
# aprond. You made #design; bob posts a web page and a poll. Each card has
# its title, what it is, the host of its address and `o: link`; no label
# `[iframe: …]` is drawn. `o` lists the address. In a narrow window the
# kind's name goes first, and the host stays. aprond drops the description a
# sender gives, so the tests cover it.
#
# It NEVER PRESSES ENTER in the view: that would open a page in a browser
# on the Mac that runs it.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
embed bob   design iframe "Build 12 of the main branch" url https://ci.example.org/builds/12
embed bob   design poll "Lunch on Friday?" url https://vote.example.org/p/7

check "a web page and a poll are cards with kind, host and o: link"
  start
  see   "▤ Build 12 of the main branch  iframe  ci.example.org  o: link"
  see   "▤ Lunch on Friday?  poll  vote.example.org  o: link"
  see-not "[iframe:"
  see-not "[poll:"

check "o lists the address"
  key   esc
  key   o
  see   "VIEW"
  see   "https://vote.example.org/p/7"

check "q closes the view"
  key   q
  see   "MESSAGES"

check "at 44 columns the kind's name goes, and the host stays"
  size  44x30
  see   "ci.example.org"
  see   "vote.example.org"
  see-not "  iframe  ci"
  see-not "  poll  vote"
