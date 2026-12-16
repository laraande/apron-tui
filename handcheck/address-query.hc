# fix-address-secret-query-labels: the sign-in the UI runs for
# /add-server shows the address without its query, which may carry a
# secret, in its header and in the pane's scrollback.
#
# The scenario language cannot type the hand-check server's address (its
# port is new on every run), so a guest sign-in to it with a query is
# checked by hand (the PR's checkboxes). Here, 192.0.2.1 (TEST-NET-1,
# never answers) holds the sign-in at its dial long enough to look at the
# header.

me    email me@hc.test

check "the sign-in's header names the address without its query"
  start
  see   "#General"
  type  "/add-server 192.0.2.1/?key=s3cret"
  key   enter
  see   "Signing in to wss://192.0.2.1/ · Ctrl+C cancels"
  see-not "s3cret"

check "Ctrl+C cancels it, and the pane shows no query"
  key   ctrl+c
  see   "sign-in cancelled"
  see-not "Signing in to wss://192.0.2.1/?"
