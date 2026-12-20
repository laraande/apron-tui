# fix-charref-escape-markdown: an escape sequence spelled with character
# references is drawn as a raw one: one ESC symbol, nothing inside it
# styled. A reference can be typed in the client, unlike a raw ESC.

me    email me@hc.test
user  bob guest Bob id bob
room  design by bob with me say "welcome to #design"

check "a reference escape hides what it holds: no mention, no italics"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "x &#27;]0;*@bob*&#7; y"
  key   enter
  see   "x ␛ y"
  see-not "@bob"
  type  "**strong** here"
  key   enter
  see   "strong here"
  see   "strong" in bold

check "in the v view: the sequence as placeholders"
  key   esc
  key   up
  key   v
  see   "VIEW" in bold
  see   "⟨ESC⟩]0;*@bob*⟨U+0007⟩"
  key   q
