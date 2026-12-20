# Fix: a Return on the welcome screen is a \r for the /set return lf hint.
# The runner's terminal grants keyboard enhancements and cannot sign in, so
# the hint itself is checked by hand; here the welcome screen's Returns do
# what they did. No `me`: the first run, the welcome screen. Port 1 on this
# machine refuses at once.

check "Return under an empty field stays on the welcome screen"
  start
  see   "No servers yet"
  key   enter
  see   "No servers yet"
  see-not "/set return lf"

check "Return under a refused address says so and keeps the address"
  type  "ws://localhost:1/ws"
  key   enter
  see   "Address › ws://localhost:1/ws" above "connection refused"
  see   "No servers yet"
  see-not "/set return lf"
