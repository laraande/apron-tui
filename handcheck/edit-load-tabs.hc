# fix-edit-load-keeps-tabs: `e` loads your message with its tabs. You post
# a message that starts with a tab from another client (`post me`), then
# open it with `e`: the input draws the tab as spaces to the next stop of
# 4 columns, and the save writes what the message held. The escape sequence case
# (`hidden characters removed`) is checked by the tests: the scenario
# language has no escape for ESC. That the saved
# text still holds the tab itself (and no ␛) is read by hand:
#   apron-tui tail --server <address> design
# (the pane draws a tab as spaces too, so the scenario cannot tell).

me    email me@hc.test
room  design by me say "ready"
post  me design "\treturn x"

check "e loads the tab: the input draws it as four columns, and says nothing"
  start
  see   "return x"
  key   esc
  key   e
  see   "EDIT"
  # Only the input's row starts with the prompt: the pane's indent can't match.
  see   "›     return x"
  see-not "hidden characters removed"

check "a changed save shows the new text, no ␛ (the tab: tail, by hand)"
  type  "!"
  key   enter
  see   "return x!"
  see-not "␛"
