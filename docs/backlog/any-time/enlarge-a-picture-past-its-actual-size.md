# Enlarge a picture past its actual size

- **Kind:** enhancement
- **What:** the `v` view never draws a picture larger than one of its pixels
  to one of the screen (slice M3.12e2, #710, its brief's B1). On a Retina
  screen that is half as wide and half as high as a browser shows it, since
  a browser draws one of its pixels over two by two of the screen's.
  So a picture of 768 by 1024 pixels is a small one in a large window, and
  the text of a small screenshot, or of one that the web client made smaller
  before it sent it (to 2048 pixels on the longer side), can be too small
  to read, with no `Enter` to go on.
- **Proposal:** one more size after actual size, where the picture is
  narrower than the window: as wide as the window, smoothed, moved over
  like the others where it is then too high. Decide with it: a most it is
  enlarged (the web client's viewer goes to four times the size it opens
  at), what the first line calls it, and whether a picture still opens
  whole at its actual size. The pieces and their memory limit (DESIGN 8.10,
  4.6) hold as they are, since they count cells of the screen.
- **Why later:** asked for by the user on 2026-12-28 while trying M3.12e2,
  as a later enhancement; that slice's agreed decision is that a picture is
  never enlarged, so this starts with a new one.
- **Done when:** a screenshot narrower than the window can be brought to the
  window's width with `Enter` and moved over; goldens at 44 and 100 columns
  show it; a picture as wide as the window has no such size; the guide and
  DESIGN 8.10 say it.
