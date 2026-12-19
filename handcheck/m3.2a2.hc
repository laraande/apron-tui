# M3.2a2: /create and /create-private, against aprond. Both make a
# top-level room on the server in view, and the new room opens once it is
# a row of the sidebar, with no text; a private room shows its lock.
# aprond never answers `unsupported` and always sends `private: true`
# for a private room, so those texts are pinned by tests, not here. Each
# check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test

check "/create alone gives its synopsis and sends nothing"
  start
  see   "#General"
  type  "/create"
  key   enter
  see   "/create <title>" in yellow
  key   ctrl+u

check "/create vault makes the room and opens it"
  type  "/create vault"
  key   enter
  see   "#vault"
  see-not "creating #vault"
  see-not "created #vault"

check "/create-private secrets makes a private room and opens it with its lock"
  type  "/create-private secrets"
  key   enter
  see   "🔒 secrets"
  see-not "was created public"
