# M3.7a3 (PR #568): the switcher lists the threads not joined of the room
# in view, against aprond. You make a thread in #General with /thread and
# leave it; Ctrl+K in #General lists it under `not joined`, and Enter joins
# and opens it. The runner can't make a thread as another user, so the
# count is `0 members`. Its other states are checked by the tests. Each
# check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test

check "a thread you made and left is listed under not joined, and Enter opens it"
  start
  key   ctrl+k
  type  "general"
  key   enter
  see   "INSERT"
  type  "/thread Deploy"
  key   enter
  see   "↳ Deploy" in reverse
  type  "/leave"
  key   enter
  see-not "↳ Deploy"
  key   ctrl+k
  type  "general"
  key   enter
  see   "INSERT"
  key   ctrl+k
  see   "not joined"
  see   "#General › Deploy"
  see   "0 members"
  key   esc
  key   ctrl+k
  type  "deploy"
  see   "#General › Deploy"
  key   enter
  see   "↳ Deploy" in reverse
