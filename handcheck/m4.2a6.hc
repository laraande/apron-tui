# M4.2a6 (PR #770): a row says how much of a file is sent, after a second. A
# local upload is over in well under a second, so no row is ever left; the row
# itself is checked by hand with a large sparse file (mkfile -n 8g).

me email me@hc.test

check "the card comes, and no row is left"
  start
  see   "#General"
  type  "/upload /etc/shells the shells"
  key   enter
  see   "to #General? y/N"
  # An early y is ignored; this waits a second.
  see-not "uploading"
  key   y
  see   "the shells" above "▤ shells"
  see-not "uploading"
  see-not "↑ shells"
