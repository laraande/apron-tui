# feat/crash-reports: the Preferences show crash_reports under Privacy,
# false and "default" while config.toml does not set it (opt-in). Each
# check is a checkbox of the PR's "Try it by hand". The runner's config
# folder is empty, and the scenario language can neither write a file
# nor choose the editor, so crash_reports = true from config.toml is
# checked by hand (the PR's checkbox). aprond has a #General room of its
# own, current at the start.

me    email me@hc.test

check "Preferences: crash_reports under Privacy, false, the default"
  start
  see   "#General"
  key   f2
  see   "PREFS" in bold
  see   "No config.toml: every setting is its default."
  key   j j j j j j j j j j j j j j j j
  see   "Privacy" in bold
  see   "Privacy" above "crash_reports  false"
  row   "crash_reports  false" has "default"
  see   "send a report to its developer"
