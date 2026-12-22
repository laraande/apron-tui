# M3.7a1: /thread, against aprond. It makes a thread of the room in view,
# or of its room when a thread is in view, and the thread opens once it is
# a row of the sidebar, with no text. aprond never answers `unsupported`
# and sends `private: true` for a private thread, so those texts are
# pinned by tests, not here. By hand, not here: when a second account posts
# in a thread you left, its row shows ● (no count, no bell, gone once
# opened), or ◦ for a post that came while apron-tui was closed.
# Each check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test

check "/thread alone gives its synopsis and sends nothing"
  start
  see   "#General"
  type  "/thread"
  key   enter
  see   "/thread <title>" in yellow
  key   ctrl+u

check "/thread Deploy in #General makes the thread and opens it, nested"
  type  "/thread Deploy"
  key   enter
  see   "↳ Deploy" in reverse      # the row of the room in view
  see-not "creating #General"
  see-not "created #General"

check "/thread Second from the thread is nested under #General too"
  type  "/thread Second"
  key   enter
  see   "↳ Second" in reverse
  see   "#General" above "↳ Deploy"
  see   "#General" above "↳ Second"

check "In a room of /create-private the thread opens with its lock"
  type  "/create-private secrets"
  key   enter
  see   "🔒 secrets"
  see-not "creating"
  type  "/thread Hush"
  key   enter
  see   "↳ 🔒 Hush" in reverse
  see-not "was created public"
