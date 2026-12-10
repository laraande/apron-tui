# M2.3d2: the sign-in from inside the UI. Enter on the welcome screen
# runs login's sign-in on the plain terminal, under the line "Signing in
# to <address> · Ctrl+C cancels", and the UI comes back at once with how
# it ended: the reason under the field, the address kept for editing, or
# "sign-in cancelled". A ws:// address of another machine asks first, in
# the status bar (N79).
#
# The scenario language cannot type the hand-check server's address (its
# port is new on every run), so signing in for real, and Enter on a
# signed-out server, are checked by hand (the PR's checkboxes). Here,
# 192.0.2.1 (TEST-NET-1, never answers) holds the sign-in at its dial
# long enough to cancel it, and port 1 on this machine refuses at once.
# No `me`: the first run, the welcome screen.

check "an insecure address says so, and Enter asks first in the status bar"
  start
  see   "No servers yet"
  type  "ws://192.0.2.1/ws"
  see   "not encrypted"
  key   enter
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"

check "no leaves the address in the field and says why"
  # The question ignores keys for its first 500 ms (B8): see-not waits a
  # second before the answer.
  see-not "not connected: insecure"
  key   n
  see   "not connected: insecure connection"
  see   "Address › ws://192.0.2.1/ws"
  see-not "sign in? y/N"

check "yes runs the sign-in on the plain terminal, under its header"
  key   enter
  see   "sign in? y/N"
  see-not "Signing in to"
  key   y
  see   "Signing in to ws://192.0.2.1/ws · Ctrl+C cancels"
  see-not "No servers yet"

check "Ctrl+C cancels the sign-in only: the UI comes back, the address kept"
  key   ctrl+c
  see   "Address › ws://192.0.2.1/ws" above "sign-in cancelled"
  see   "No servers yet"

check "a refused address says why under the field, and keeps it"
  key   backspace backspace backspace backspace backspace backspace backspace backspace backspace
  key   backspace backspace backspace backspace backspace backspace backspace backspace backspace
  see   "for example chat.example"
  type  "ws://localhost:1/ws"
  see   "connects to ws://localhost:1/ws"
  key   enter
  see   "Address › ws://localhost:1/ws" above "connection refused"
  see   "No servers yet"
