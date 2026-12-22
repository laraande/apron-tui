# fix-markdown-hides-nothing: in a code span of two lines, a control
# string with no terminator ends at its line end, so the second line is
# drawn after the ESC symbol. The reference can be typed in the client,
# unlike a raw ESC. The é tells kept text from removed: the v view draws a
# letter outside ASCII as a placeholder inside a removed sequence.

me    email me@hc.test
user  bob guest Bob id bob
room  design by bob with me say "welcome to #design"

check "a code span of two lines, the first ending in an open string: the second line shows"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "see `a &#27;]0;t"
  key   ctrl+j
  type  "second liné` end"
  key   enter
  see   "see `a ␛ second liné` end"

check "in the v view: the string as placeholders, then the second line, its é a letter"
  key   esc
  key   v
  see   "VIEW" in bold
  see   "⟨ESC⟩]0;t second liné"
  key   q
