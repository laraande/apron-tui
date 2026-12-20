# fix-insecure-signin-wording: after a yes to the status bar's question,
# the UI's sign-in says the risk in a plain line and names no --insecure,
# a flag the user never typed. 192.0.2.1 (TEST-NET-1) never answers, so
# the sign-in stays on screen until Ctrl+C.
# No `me`: the first run, the welcome screen.

check "the sign-in after a yes prints the plain risk line, no flag"
  start
  see   "No servers yet"
  type  "ws://192.0.2.1/ws"
  key   enter
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"
  # The question ignores keys for its first 500 ms (B8).
  see-not "Signing in to"
  key   y
  see   "Signing in to ws://192.0.2.1/ws · Ctrl+C cancels"
  see   "login: insecure connection to ws://192.0.2.1/ws: the token and"
  see-not "--insecure"

check "Ctrl+C brings the UI back"
  key   ctrl+c
  see   "sign-in cancelled"
  see   "No servers yet"
