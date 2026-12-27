# fix: a long word in a wrapped text is broken over lines, not cut with
# a `…`. No aprond path refuses a post with a long word, so this shows the
# shared wrapWords through the Preferences value column; the outbox row
# itself is TestOutboxLongErrorWordReadable. Where the name breaks
# depends on the box's width: the two `see` lines hold at the runner's
# default -size 100x30 only.
# aprond has a #General room of its own, current at the start.

me    email me@hc.test
user  bob guest Bob
room  averyveryveryveryveryveryveryverylongroomnamewithoutanyspaces by bob with me say "hi"

check "Preferences show a long muted room name whole, broken over lines"
  start
  see   "#General"
  key   esc left
  see   "ROOMS" in bold
  key   m 4
  see   "🔕"
  key   f2
  see   "PREFS" in bold
  # To the end of the list: more presses than it needs today, since it
  # grows with each setting, and one past the end does nothing.
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  key   j j j j j j j j j j j j j j j j j j j j j j j j j j j j j j
  see   "muted rooms"
  see   "#averyveryveryveryveryveryveryverylongroomnamewithoutan"
  see   "yspaces"
  see-not "…"
