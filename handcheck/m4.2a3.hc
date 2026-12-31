# M4.2a3 (PR #784): d on a running upload's row cancels it. A local upload is
# over in well under a second, so no row is ever left to cancel; the cancel
# itself is checked by hand with a large sparse file (mkfile -n 16g). Here:
# the help's words, and that after a quick upload d finds the message.

me email me@hc.test

check "after a quick upload no row is left, and d asks about the message"
  start
  see   "#General"
  type  "/upload /etc/shells the shells"
  key   enter
  see   "to #General? y/N"
  # An early y is ignored; this waits a second.
  see-not "uploading"
  key   y
  see   "the shells" above "▤ shells"
  see-not "↑ shells"
  key   esc
  see   "MESSAGES"
  key   d
  see   "Delete this message? y/N"
  key   n
  see   "not deleted"

check "the help says that d cancels an upload"
  type  "?"
  see   "HELP" in bold
  type  "/cancel"
  see   "Discard unsent or cancel upload"
