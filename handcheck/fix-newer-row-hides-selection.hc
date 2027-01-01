# fix-newer-row-hides-selection: in a screen of 6 rows, with a newer message
# below, j onto a message of one line after a long one shows it with its ▶
# above the newer row, which was drawn over it before.

size 80x6
me    email me@hc.test
user  bob email bob@hc.test
user  alice email alice@hc.test
room  short by bob with me alice say "alpha-1\nalpha-2\nalpha-3\nalpha-4\nalpha-5\nalpha-6\nalpha-7"
post  alice short "beta-only"
post  bob short "gamma-1\ngamma-2"
post  alice short "delta-1\ndelta-2\ndelta-3\ndelta-4\ndelta-5\ndelta-6\ndelta-7"
read  me short

start
see   "General"
key   ctrl+k
type  "short"
key   enter
see   "delta-7"
key   esc g
see   "alpha-1"
post  bob short "a newer one"

check "g shows the long message, and the newer message is counted"
see   "alpha-1"
see   "newer message"
# Two more seconds, so that no update is on its way when j is pressed: one
# would put the view right by itself, and hide the fault.
see-not "beta-only"
see-not "beta-only"

check "j shows the one-line message with its ▶ above the newer row"
key   j
see   "▶ beta-only" above "newer message"
