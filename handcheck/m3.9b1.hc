# M3.9b1: who is typing. While others type in the room in view, the status
# bar says who, last on the left, beside the key hint; a message ends its
# author's, and a stop ends it. The server drops a typing silently, so each
# see-not of it follows a see that showed it. 104 columns: the names fit
# beside the hint's `Esc messages` (M4.1a1).

me    email me@hc.test
user  ada guest Ada
user  bob guest Bob
room  ops by ada with bob me say "welcome to #ops"
size  104x30

check "one typist shows as is typing, a second makes two, the key hint stays"
  start
  key    ctrl+k
  type   "ops"
  key    enter
  see    "welcome to #ops"
  typing ada ops 30
  see    "Ada is typing…"
  see    "Esc messages · Ctrl+O rooms"
  typing bob ops 30
  see    "Ada and Bob are typing…"
  see    "Esc messages · Ctrl+O rooms"

check "a message ends its author's typing"
  post    ada ops "here it is"
  see     "here it is"
  see     "Bob is typing…"
  see-not "are typing"
  see-not "Ada is typing"

check "a stop ends it, and the key hint stays"
  see     "Bob is typing…"
  typing  bob ops 0
  see-not "typing…"
  see     "Esc messages · Ctrl+O rooms"
