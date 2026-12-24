# Pre-d2 (the second refactor PR of M2.4 slice d): a status or mute
# error says the server's wait as the outbox and the paging rows do
# (`try again in 5s`, `in 2m 00s`, `at 14:52`), and the server's message
# is cut at 200 characters. aprond allows 20 status requests at once,
# refilled one a second, and answers more with a retry_after of 1 (it
# rounds up to whole seconds). Each step below mutes three rooms, one
# request each: a second press on a room whose mute waits for its answer
# would say `asking…`, send nothing, and send the keys after it astray.
# The longer waits (`in 2m 00s`, `at 14:52`) and the cut are pinned by
# unit tests: aprond does not send them.
# aprond has a #General room of its own, current at the start; the
# sidebar lists #General, then #ops and #random.

me    email me@hc.test
user  bob guest Bob
room  ops by bob with me say "welcome to #ops"
room  random by bob with me say "welcome to #random"

check "a mute, once the server sends it back"
  start
  see   "#random"
  key   esc left
  see   "ROOMS" in bold
  key   m 4
  see   "#General muted until you unmute."

check "quick mutes past the server's limit: its wait in the new words"
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  key   m 2 j m 2 j m 2 k k
  # No key after the last mute: any key clears the notice, and the server's
  # answer can arrive before that key is pressed.
  key   m 2 j m 2 j m 2
  see   "Too many status changes; slow down; try again in 1s. Nothing changed."
  see-not "1 s. Nothing changed."
