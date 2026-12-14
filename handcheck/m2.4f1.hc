# M2.4f1: authors from the kept user object. Two guests with the same
# display name post in a room; the pane tells them apart as
# `Sam (@guest_…)`. Each check is a checkbox of the PR's "Try it by hand".
# The runner has no step that renames a user, so the rename (an earlier
# message drawn under the new name) is pinned by tests, not here.
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #General, #lounge.

me    email me@hc.test
user  sam1 guest Sam
user  sam2 guest Sam
room  lounge by sam1 with me sam2 say "one Sam posts first"
post  sam2 lounge "the other Sam posts next"

check "Two guests named Sam posting in a room show as Sam (@…) each"
  start
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "the other Sam posts next"
  see   "Sam (@" above "one Sam posts first"
  see   "one Sam posts first" above "Sam (@"   # the other Sam's header, below the first message
  see-not "Sam  "               # a header with the name alone (no text row ends in Sam)
