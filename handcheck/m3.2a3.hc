# M3.2a3: /rename and /topic, against aprond. Both change the room in
# view and send only their field; the bar says what happened. aprond
# never answers `unsupported` and stores the title and description as
# sent, so the `unsupported` texts are pinned by tests, not here. Each
# check is a checkbox of the PR's "Try it by hand".

me    email me@hc.test

check "/rename vault renames the room in view"
  start
  see   "#General"
  type  "/rename vault"
  key   enter
  see   "#vault"
  see   "renamed #General to #vault"

check "/rename vault again says the room has that name"
  type  "/rename vault"
  key   enter
  see   "#vault already has that name; nothing sent"

check "/topic pager rota sets the topic"
  type  "/topic pager rota"
  key   enter
  see   "set the topic of #vault to pager rota"

check "/topic clears it and says what it was"
  type  "/topic"
  key   enter
  see   "cleared the topic of #vault (was: pager rota)"

check "/topic again says there is no topic"
  type  "/topic"
  key   enter
  see   "#vault already has no topic; nothing sent"

check "/rename alone shows its synopsis and sends nothing"
  type  "/rename"
  key   enter
  see   "/rename <title>" in yellow
  key   ctrl+u
