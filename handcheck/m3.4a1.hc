# M3.4a1 (PR #482): replies, against aprond. bob posts in #design;
# #ops is a second room; you select his message, press r, type, and send.
# The quote of a reply, the bar and the badge are checked here; the colors (the bar dim
# italic, the badge blue), a reply to a message deleted meanwhile, and a
# refused reply are checked by hand and by the tests: the scenario
# language cannot make bob delete a message or aprond refuse a post.
# The scenario makes #design (bob's first message is the one you reply to);
# aprond's own #General sorts after it.

me    email me@hc.test
user  bob   guest Bob
room  ops by bob with me say "welcome to #ops"
room  design by bob with me say "can we ship today?"

check "r on Bob's message: the badge says REPLY → Bob, the bar sits above the input, and the hint lists Enter and Esc"
  start
  see   "can we ship today?"
  key   esc
  see   "Enter actions"
  see   "r reply"
  key   r
  see   "REPLY → Bob"
  see   "↪ reply to Bob: “can we ship today?” (Esc cancels)"
  see   "Enter send · Esc cancel"

check "Enter posts it with the quote under your name, and the input is plain WRITE"
  type  "yes, ship it"
  key   enter
  see   "↪ Bob: can we ship today?" above "yes, ship it"
  see   "WRITE"
  see-not "(Esc cancels)"

check "r then Esc drops the reply and keeps the text; a second Esc enters selection mode"
  key   esc
  key   k
  key   r
  type  "not sure"
  see   "REPLY → Bob"
  key   esc
  see-not "reply to Bob"
  see   "not sure"
  see   "WRITE"
  key   esc
  see   "MESSAGES"

check "a reply stays with its room's draft across a switch and back"
  key   k
  key   r
  type  " we could"
  see   "↪ reply to Bob"
  key   ctrl+n
  see-not "reply to Bob"
  see   "WRITE"
  key   ctrl+p
  see   "↪ reply to Bob"
  see   "not sure we could"
  see   "REPLY → Bob"
