# fix-stalled-command-no-row: a /nick and a /join that aprond answers end
# as before: the name shown, the room opened, nothing left unsent and no
# `dropped` in the bar just after the answer. The stall itself (no answer
# for 30 s on a live connection) needs a server that never answers, which
# aprond can't give, so it is pinned by internal/ui/stalled_test.go. The
# runner has no wait step: the see-not lines look at the bar once, a
# second after the answer; the 31 s wait is a by-hand item of the PR.

me    email me@hc.test
user  bob guest Bob
room  Ops by bob say "hi from ops"

check "an answered /nick shows the name, with nothing unsent or dropped after it"
  start
  see   "#General"
  type  "/nick Ada"
  key   enter
  see   "your name is Ada"
  see-not "dropped, no reply in 30 s"
  see-not "unsent"

check "an answered /join opens the room, with nothing unsent or dropped after it"
  type  "/join Ops"
  key   enter
  see   "hi from ops"
  see-not "dropped, no reply in 30 s"
  see-not "unsent"
