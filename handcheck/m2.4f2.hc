# M2.4f2: the view overlay. `v` on a selected message shows it alone,
# from column 0, with the characters the sanitizer removed as
# placeholders in reverse video. Each check is a checkbox of the PR's
# "Try it by hand". The runner has no reaction step, so who reacted is
# pinned by tests (TestViewGolden/reactions, TestViewWhoReacted).
# aprond has a #General room of its own; the sidebar lists rooms
# alphabetically: #General, #lounge.

me    email me@hc.test
user  sam guest Sam
room  lounge by sam with me say "the first message"
post  sam lounge "before\rafter"

check "v on a message with a lone carriage return shows before⟨U+000D⟩after, the placeholder in reverse"
  start
  key   ctrl+k
  type  "lounge"
  key   enter
  see   "the first message"
  key   esc
  key   v
  see   "VIEW" in bold
  see   "q close"
  see   "before⟨U+000D⟩after"
  see   "⟨U+000D⟩" in reverse
  see   "Sam  Today" above "before⟨U+000D⟩after"
  see-not "the first message"   # the pane is covered

check "Esc closes it"
  key   esc
  see   "MESSAGES"
  see   "the first message"
  see-not "⟨U+000D⟩"
