# fix-markdown-escape-hidden-text: ordinary markdown typed in the client
# draws as before, in the pane and in the `v` view. An escape sequence
# cannot be typed here (the runner posts plain text with no escape, the
# input cannot take one), so the unit tests (internal/render) pin the
# escape cases; this scenario only checks that nothing else changed.

me    email me@hc.test
user  bob guest Bob id bob
room  design by bob with me say "welcome to #design"
post  bob design "hi @bob, see this" mention bob

check "a mention, and markdown typed in the client: bold, a code span (its ticks drawn), a link, a bare URL"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  see   "@bob" in cyan
  type  "bare https://example.com/bare"
  key   enter
  see   "bare https://example.com/bare"
  type  "**strong** and `code` and [docs](https://example.com/d)"
  key   enter
  see   "strong and `code` and docs <https://example.com/d>"
  see   "strong" in bold
  see   "code" in yellow

check "the same in the v view"
  key   esc
  key   v
  see   "VIEW" in bold
  see   "strong and `code` and docs <https://example.com/d>"
  see-not "⟨ESC⟩"
  key   q

# The view overlay styles no mention (docs/DESIGN.md 4.3), so the
# mention shows as its text there.
check "bob's mention in the v view, as text: two messages up from the last"
  key   up
  key   up
  key   v
  see   "VIEW" in bold
  see   "hi @bob, see this"
  key   q
