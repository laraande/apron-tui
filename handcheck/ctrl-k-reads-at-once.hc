# fix-ctrl-k-reads-at-once: a switch from the input to a room visited
# earlier places the "new messages" divider when the new messages come,
# instead of reading them at once. The input keeps the keys. More are
# posted than the pane holds, so on main the pane follows the bottom and
# "ops new 40" shows (and all of them count as read).
# aprond has a #General room of its own; #design is the room shown at
# the start.

me    email me@hc.test
user  bob guest Bob
room  design by bob with me say "welcome to #design"
room  ops    by bob with me say "ops one"

check "Ctrl+K to #ops, visited earlier, shows the divider above the new messages"
  start
  see   "welcome to #design"
  key   ctrl+k                  # visit #ops, then back to #design
  type  "ops"
  key   enter
  see   "ops one"
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  post  bob ops "ops new 01"       # posted while in #design, more than the pane holds
  post  bob ops "ops new 02"
  post  bob ops "ops new 03"
  post  bob ops "ops new 04"
  post  bob ops "ops new 05"
  post  bob ops "ops new 06"
  post  bob ops "ops new 07"
  post  bob ops "ops new 08"
  post  bob ops "ops new 09"
  post  bob ops "ops new 10"
  post  bob ops "ops new 11"
  post  bob ops "ops new 12"
  post  bob ops "ops new 13"
  post  bob ops "ops new 14"
  post  bob ops "ops new 15"
  post  bob ops "ops new 16"
  post  bob ops "ops new 17"
  post  bob ops "ops new 18"
  post  bob ops "ops new 19"
  post  bob ops "ops new 20"
  post  bob ops "ops new 21"
  post  bob ops "ops new 22"
  post  bob ops "ops new 23"
  post  bob ops "ops new 24"
  post  bob ops "ops new 25"
  post  bob ops "ops new 26"
  post  bob ops "ops new 27"
  post  bob ops "ops new 28"
  post  bob ops "ops new 29"
  post  bob ops "ops new 30"
  post  bob ops "ops new 31"
  post  bob ops "ops new 32"
  post  bob ops "ops new 33"
  post  bob ops "ops new 34"
  post  bob ops "ops new 35"
  post  bob ops "ops new 36"
  post  bob ops "ops new 37"
  post  bob ops "ops new 38"
  post  bob ops "ops new 39"
  post  bob ops "ops new 40"
  key   ctrl+k
  type  "ops"
  key   enter
  see   "ops new 01"
  see   "new messages" above "ops new 01"
  see-not "ops new 40"            # the pane stays at the divider: not all read at once
  see   "INSERT"
