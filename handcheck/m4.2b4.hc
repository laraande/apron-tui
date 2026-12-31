# M4.2b4: a HEIC photo goes as a JPEG. A pasted one attaches at once and
# shows "from HEIC"; Enter sends it and its card names a .jpg. One that the
# tool can't read asks with the reason, and n leaves its path.
#
# The files are made and removed from vi, the draft's editor (as in
# m4.2b1.hc: run it from a shell that sets neither $VISUAL nor $EDITOR),
# under /tmp, since the run's own folders are refused. The photo is made of a
# PNG of one pixel with sips, so this scenario runs on a Mac; the broken one
# is a HEIC's first bytes and then text. A typed line break with text after
# it is a paste (the burst rule).

me email me@hc.test

check "the files are made"
  start
  see   "#General"
  key   ctrl+g
  see-not "#General"
  type  ":!echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > /tmp/hc-m42b4.png && sips -s format heic /tmp/hc-m42b4.png --out /tmp/hc-m42b4.heic && printf '\\0\\0\\0\\030ftypheic\\0\\0\\0\\0broken' > /tmp/hc-m42b4-bad.heic && echo ma''de\r"
  see   "made"
  type  "\r"
  type  ":q!\r"
  see   "#General"
  # A Return within a second of the editor's end does nothing, and these
  # steps are quicker than that: start apron-tui anew.
  quit

check "a pasted HEIC shows from what it was made, and Enter sends a JPEG"
  start
  see   "#General"
  type  "\n/tmp/hc-m42b4.heic"
  see   "hc-m42b4.jpg (from HEIC, "
  see   "⌫ takes it off"
  type  "hc photo"
  key   enter
  see-not "⌫ takes it off"
  see   "hc photo" above "hc-m42b4.jpg"

check "a broken one asks with its reason, and n leaves its path"
  type  "\n/tmp/hc-m42b4-bad.heic"
  see   "can't convert hc-m42b4-bad.heic: sips could not read it"
  see   "y/N"
  # The question ignores keys for its first half second.
  see-not "was not attached"
  key   n
  see-not "y/N"
  see   "/tmp/hc-m42b4-bad.heic"

check "the files are removed"
  key   ctrl+g
  see-not "#General"
  type  ":!rm -f /tmp/hc-m42b4.png /tmp/hc-m42b4.heic /tmp/hc-m42b4-bad.heic && echo go''ne\r"
  see   "gone"
  type  "\r"
  type  ":q!\r"
  see   "#General"
