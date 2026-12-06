# PR #90 (M2.2h2): reload and edit config.toml from the Preferences. Each
# check is a checkbox of the PR's "Try it by hand". The runner's config
# folder is empty, and the scenario language can neither write a file nor
# choose the editor, so editing config.toml (with e, or in another pane
# and then r) is checked by hand (the PR's checkboxes).
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"

check "the footer offers e and r; the file has no config.toml yet"
  start
  see   "#ops"
  key   f2
  see   "PREFS" in bold
  see   "No config.toml: every setting is its default."
  see   "To change: e creates it in"
  see   "e edit · r reload"

check "r with no file: read again, nothing has changed"
  key   r
  see   "Read again at"
  see   "nothing has changed."
  see   "No config.toml at"

check "r and e are keys of the Preferences only: r while typing is an r"
  key   esc
  type  "re"
  see   "re"
  see-not "Read again"

check "help lists e and r under Preferences (F2)"
  key   esc
  type  "?"
  see   "HELP" in bold
  type  "/config"
  see   "Edit config.toml, then apply it"
  see   "Read config.toml again, apply it"
