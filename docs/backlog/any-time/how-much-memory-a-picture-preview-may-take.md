# How much memory a picture preview may take (the user decides)

- **Kind:** enhancement
- **What:** a review of slice M3.12b found that 25 million pixels do not
  bound the memory of a decode: a progressive JPEG of a few hundred KB took
  up to about 600 MB. Interim: a decode that would allocate over 320 MiB is
  refused as `too large` (`preview.MaxMemory`; docs/DESIGN.md §4.6). That
  also refuses some honest pictures of under 25 million pixels
  (`TestLargestPictures`):
  - a progressive JPEG with half its color (4:2:2) over about 22.2 million,
    with full color (4:4:4) over about 17.6 million, a CMYK one over about
    13.9 million (18.5 million with two of its four parts at half size);
  - a 16-bit PNG over about 20.9 million, or 13.9 million interlaced; for a
    file of 20 MiB, 18.8 and 12.5 million. An 8-bit one only when it is
    very wide: one row over about 13.9 million, two over 20.9 million, and
    interlaced under a dozen rows; at 25 million pixels and with a file of
    over 16 MiB, also three rows, and interlaced over about 26,000 pixels
    wide (50,000 by 500 is refused, 25,000 by 1,000 is not);
  - a lossless WebP over about 17.1 million, and a lossy one with
    transparency over about 12.5 million, both less by the file's own size
    (at 20 MiB, 14.0 and 10.2 million): the tables such a file may hold are
    counted at their most, 218 MB, without reading them.

  The limit is for the decode alone: a hostile PNG can also make Go's heap
  grow by about as much as the rest of the program holds (§4.6), the
  pictures kept (64 MiB at most, but for those in view) among it.
- **Options for WebP:** read a lossless picture's tables before its decode,
  to count what it really has; that parser is code of our own over a
  sender's bytes.
- **Proposal:** keep 320 MiB, unless the benchmark on the Pi
  (`BenchmarkDecode`, `internal/preview`) says that it is too much there.
  The Pi run is M7's (the user, 2026-12-26); nothing before it waits.
- **Done when:** the user has agreed to the number, or it is changed with
  its row in §4.6.
