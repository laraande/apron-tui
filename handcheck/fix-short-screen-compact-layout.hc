# fix-short-screen-compact-layout: at 4 to 7 rows the screen is compact
# (no room header, no rule); at full height, the runner's 100x30, nothing
# changed.

me    email me@hc.test

check "at full height the sidebar and the rule are drawn as before"
  start
  see   "#General"
  see   "┴"

check "at 6 rows, beside the sidebar, the rule is gone"
  size  100x6
  see   "│"
  see-not "┴"

check "at 6 rows the messages, the input and the status bar show"
  size  57x6
  key   esc i
  see   "INSERT" in bold
  type  "hi from a short screen"
  key   enter
  see   "▏ hi from a short screen" above "› "
  see   "› " above "INSERT  live"

check "a long draft's rows out of view are counted on the status bar"
  type  "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty"
  see   "INSERT  live"
  row   "INSERT  live" has "↑"
  row   "INSERT  live" has "more"

check "back at full height the rule is drawn again"
  size  100x30
  see   "┴"
