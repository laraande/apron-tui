# fix-image-label-mention: a mention right before a link whose label is an
# image with the link's URL as its alt. The image is drawn
# `[image: alt] <url>`, so the label is not the URL, the URL follows, and
# `@bob` stands apart from it: cyan. The image's URL is relative, to keep
# the message on one row.

me    email me@hc.test
user  bob guest Bob id bob
room  design by me with bob say "welcome to #design"

check "a mention before a link with an image label is cyan"
  start
  key   ctrl+k
  type  "design"
  key   enter
  see   "welcome to #design"
  type  "@bob[![https://a.example](i.png)](https://a.example)"
  key   enter
  see   "@bob[image: https://a.example] <i.png>"
  see   "<https://a.example>"
  see   "@bob" in cyan
