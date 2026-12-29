# M3.10l (PR #680): a web address in a message is a terminal link, against
# aprond. You made #design; bob posted a message with an address longer
# than its row. The pane shows it whole over its rows, `o` lists it whole,
# and the Preferences show `terminal_links` `true`. That the address is a
# link (OSC 8) is checked by the tests: a screen doesn't show it. The click
# and the tap are by hand, in rex on the Mac and on iOS: a ⌘-click or a
# tap on any row of the address opens all of it. Nothing here opens a page.

me    email me@hc.test
user  bob   guest Bob
room  design by me with bob say "start of design"
post  bob design "see https://example.org/start-of-address/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/end-of-address"

check "a long address is shown whole over its rows"
  start
  see   "start-of-address"
  see   "start-of-address" above "end-of-address"

check "o lists the same address"
  key   esc
  key   o
  see   "VIEW"
  see   "example.org"
  see   "start-of-address" above "end-of-address"
  key   q
  see   "MESSAGES"

check "the Preferences show terminal_links true"
  key   f2
  key   pagedown
  key   pagedown
  see   "terminal_links"
  see   "terminal_links true"
