# A missing HEIC decoder in newer libheif, tried on a real machine

- **Kind:** chore
- **What:** `heif-dec has no HEIC support` is said where the tool prints
  `Unsupported codec` (libheif 1.17 and earlier), and also `No decoding plugin
  installed for this compression format` (since 1.18) or `Support for this
  compression format has not been built in` (since 1.19). The last two are
  taken from libheif's source, `libheif/error.cc`, and have not been seen from
  a real tool.
- **Why later:** it needs a Linux machine with libheif 1.18 or later and no
  HEVC decoder.
- **Done when:** a HEIC photo pasted on such a machine asks with `heif-dec has
  no HEIC support`.
