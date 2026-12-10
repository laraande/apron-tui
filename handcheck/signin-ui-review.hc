# The sign-in from inside the UI, after the M2.3d2 review: the insecure
# question ignores keys for its first 500 ms, and a no to it says why
# without claiming anything about the rest of the run, because the next
# Enter asks again.
#
# 192.0.2.1 (TEST-NET-1, never answers) is a ws:// address of another
# machine, so Enter asks first. No `me`: the first run, the welcome screen.

check "a key typed as the question opens does not answer it"
  start
  see   "No servers yet"
  type  "ws://192.0.2.1/ws"
  key   enter
  key   n
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"
  see-not "not connected"

check "after 500 ms, no answers it and says why, without 'in this run'"
  key   n
  # The reason wraps in the pane: "...(ws:// to another" / "machine)".
  see   "not connected: insecure connection (ws:// to another"
  see-not "in this run"
  see-not "sign in? y/N"
  see   "Address › ws://192.0.2.1/ws"

check "the next Enter asks again"
  key   enter
  see   "insecure connection to ws://192.0.2.1/ws: sign in? y/N"
  see-not "Signing in to"
  key   n
  see   "not connected: insecure connection (ws:// to another"
