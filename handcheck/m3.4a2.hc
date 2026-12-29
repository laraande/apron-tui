# M3.4a2 (PR #488; M4.1e2 moved it into the message menu): folding long
# messages, against aprond. bob posts a
# 40-line message in #design; you select it, unfold it and fold it again.
# Unfolding keeps the header on its screen row (B6), so the message runs
# down past the pane's bottom: the scenario looks only at its first lines.
# The dim style of the marker, the tint on a selected marker row, and the
# view put back after a fold are checked by hand and by the tests: the
# scenario reads text only.

me    email me@hc.test
user  bob   guest Bob
room  design by bob with me say "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\nline 11\nline 12\nline 13\nline 14\nline 15\nline 16\nline 17\nline 18\nline 19\nline 20\nline 21\nline 22\nline 23\nline 24\nline 25\nline 26\nline 27\nline 28\nline 29\nline 30\nline 31\nline 32\nline 33\nline 34\nline 35\nline 36\nline 37\nline 38\nline 39\nline 40"

check "a 40-line message shows its first 10 lines and the marker"
  start
  see   "line 10"
  see-not "line 11"
  see   "… 30 more lines · Enter"

check "in selection mode Enter opens the message's menu, whose first row unfolds it"
  key   esc
  see   "Enter actions"
  key   enter
  see   "▶ Unfold"
  key   enter
  see   "line 11"
  see-not "more lines"

check "Enter twice again folds it, and the marker is back"
  # The k in between: a second Enter right after the one that chose does
  # nothing.
  key   k j
  key   enter
  see   "▶ Fold"
  key   enter
  see-not "line 11"
  see   "… 30 more lines · Enter"
