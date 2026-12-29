# PR #88 (M2.2h1): the read-only Preferences overlay. Each check is a
# checkbox of the PR's "Try it by hand"; "on the server: nothing set"
# was renamed when the overlay's server part got that heading. The
# runner's config folder is empty, so every setting is its default; a
# config.toml edited while apron-tui runs, and mutes set in the web
# client, are checked by hand (the PR's checkboxes): the scenario
# language has no step for either.
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "F2 opens Preferences: no config.toml, every setting its default"
  start
  see   "#ops"
  key   f2
  see   "PREFS" in bold
  see   "No config.toml: every setting is its default."
  see   "To change: e creates it"
  see   "notify         [\"status\"]"
  see   "notify_about   mentions, replies, private"

check "the status record is on in Rex"
  see   "status record  on"

check "on the server: nothing set"
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "on the server"
  see   "notifications  on"
  see   "muted rooms    none"

check "Esc closes it; , in selection mode opens it, q closes it"
  key   esc
  see-not "Preferences"
  key   esc
  type  ","
  see   "Preferences"
  type  "q"
  see-not "Preferences"
  see   "MESSAGES"

check ", while typing is a comma"
  key   esc
  type  "a,b"
  see   "a,b"
  see-not "Preferences"
