# M2.3f: add a server. `/add-server <address>` in the input runs login's
# sign-in on the plain terminal, under the line "Signing in to <address>
# · Ctrl+C cancels", and the UI comes back at once with how it ended, in
# the status bar; after a failure, a no, a cancel or a warning the line
# stays in the input. A ws:// address of another machine asks first
# (N79). The help lists the command.
#
# The scenario language cannot type the hand-check server's address (its
# port is new on every run), so signing in to a second server for real,
# and /add-server to a listed signed-out server, are checked by hand (the
# PR's checkboxes). Here, 192.0.2.1 (TEST-NET-1, never answers) holds the
# sign-in at its dial long enough to cancel it, and port 1 on this
# machine refuses at once.

me    email me@hc.test

check "no address says how to write one, and the line stays"
  start
  see   "#General"
  type  "/add-server"
  key   enter
  see   "/add-server needs an address, for example /add-server chat.example"
  see   "› /add-server"

check "a new address runs the sign-in on the plain terminal, under its header"
  key   ctrl+u
  type  "/add-server 192.0.2.1"
  key   enter
  see   "Signing in to wss://192.0.2.1/ · Ctrl+C cancels"
  see-not "INSERT"

check "Ctrl+C cancels the sign-in only: the UI comes back, the line kept"
  key   ctrl+c
  see   "› /add-server 192.0.2.1" above "sign-in cancelled"
  see   "INSERT"
  see   "#General"

check "a refused address says why in the status bar, and keeps the line"
  key   ctrl+u
  type  "/add-server ws://localhost:1/ws"
  key   enter
  see   "› /add-server ws://localhost:1/ws" above "connection refused"

check "an Apron link is refused, not taken for a host named apron"
  key   ctrl+u
  type  "/add-server apron:?server=wss://192.0.2.1/ws"
  key   enter
  see   "not an address: an address starts with wss://"
  see   "› /add-server apron:?server=wss://192.0.2.1/ws"
  see-not "Signing in to"

check "an insecure address asks first in the status bar"
  key   ctrl+u
  type  "/add-server ws://192.0.2.1/ws"
  key   enter
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"

check "no says why in the status bar, and keeps the line"
  # The question ignores keys for its first 500 ms (#145): see-not waits a
  # second before the answer.
  see-not "not connected: insecure"
  key   n
  see   "not connected: insecure connection"
  see-not "in this run"
  see   "› /add-server ws://192.0.2.1/ws"
  see-not "sign in? y/N"

check "a no is not remembered: the line run again asks again"
  key   enter
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"
  see-not "Signing in to"
  key   n
  see   "not connected: insecure connection"

check "the help lists /add-server"
  key   f1
  see   "HELP"
  type  "/add-s"
  see   "filter: add-s"
  see   "Sign in to the server at <address>"
  key   esc esc
  see   "INSERT"
