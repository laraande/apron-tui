# Run as Rex blocks

- **Kind:** feature
- **What:** inside Rex, apron-tui's parts (the room sidebar, the messages,
  an open thread) can each be a Rex block instead of being drawn inside one
  terminal pane, so Rex does the splitting, resizing, zooming and focus, on
  the Mac and the phone. Asked for by the user on 2026-12-23, after Rex's
  video on non-terminal blocks
  (<https://www.youtube.com/watch?v=0alUVbKHQbw>).
- **Today:** Rex 1.1.0-preview.1 (Server & CLI, 2026-12-18) added block
  plugins: an external process declared in `init.lua` with `rex.plugin`;
  preview.2 added blocks written in Lua. Both are experimental and not
  documented yet. From Rex's changelog; not tried here.
- **Proposal:** start with a trial of one block, an open thread beside the
  main pane, as an external process. It answers whether a block can be
  written in Go, how blocks share one connection and one saved state, and
  what the phone shows; the rest is decided from that. Everywhere else, and
  on an older Rex, the UI stays as it is now. Server text is still sanitized
  before it reaches a block.
- **Why later:** Rex's block API is in preview, with no docs yet, and its
  blocks draw only terminal UIs so far.
- **Done when:** the trial's findings are written down and the user has
  picked which parts become blocks; those parts work as blocks in Rex on the
  Mac and the phone, and the UI is unchanged outside Rex.
