# fix-short-screen-compact-layout: at 4 to 7 rows the screen is compact
# (no room header, no rule); at full height nothing changed. The runner
# draws every scenario at 100x30, so this checks only that the rule and
# the sidebar are still there; the short screen itself is checked by hand.

me    email me@hc.test

check "at full height the sidebar and the rule are drawn as before"
  start
  see   "#General"
  see   "┴"
