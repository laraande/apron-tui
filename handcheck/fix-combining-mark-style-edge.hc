# fix-combining-mark-style-edge: a combining mark right after bold or
# italic text joins the letter before it, with no dotted circle.
#
# The runner posts plain text, so the message is typed in the client, which
# sends markdown. The two marks below are U+0301 (acute), written as the
# character itself: the scenario language has no \u escape.

me    email me@hc.test
user  bob  guest Bob
room  design by bob with me say "welcome to #design"

check "the mark joins the styled letter"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "**e**́ and *a*́"
  key   enter
  see   "é and á"
  see-not "◌"
  see   "é" in bold
