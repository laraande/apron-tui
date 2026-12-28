# A blank row between the messages of a group

- **Kind:** enhancement
- **What:** a group (one author, each message within 5 minutes of the
  first) has a blank row between groups and none between its messages
  (the M2.2d mockup, docs/DESIGN.md §8.1). Two plain messages in a row
  then read as one paragraph: a paragraph break inside a message is a
  blank row that keeps the gutter, and between messages there is no row
  at all. A reply's `↪` quote and a reactions row mark some boundaries;
  for plain messages only selection mode's `▶` shows where each starts.
  The web client leaves a small gap between the messages of a group
  (seen 2026-12-09).
- **Proposal:** a blank row between the messages of a group, as between
  groups but with no header, so a group reads as the web client's. The
  row has no gutter, while a paragraph break keeps it, so two messages
  never look like one message with two paragraphs. It costs a row per
  message, so consider a compact setting that keeps today's layout for
  the phone; decide it with the mockup. The user chose this over a
  different gutter mark on each message's first line, or its time at
  the end of that line (2026-12-09). The change is in the pane's layout:
  `layoutItems` adds the row and `itemRows` counts it, since
  `layoutStart` and `layoutAround` (selection mode's scrolling) size
  their windows from `itemRows`.
- **Why later:** a UX improvement found in use, after the M2.2d mockup
  chose no gap; the M2.3 slices it waited for are done (#149), so it
  waits for the user to pick when. Mockup first, as a new file
  (the M2.2d mockup is merged and stays as it is).
- **Done when:** the messages of a group are a blank row apart, without
  the gutter, in the pane and selection goldens (phone width included),
  with one golden holding a two-paragraph message beside two messages of
  one group; a test checks that `itemRows` matches the rows `layoutItems`
  adds for each item, inside a group too (and with the compact setting
  on and off, if chosen); DESIGN §8.1 says so; and the setting, if
  chosen, is in `config.toml`, docs/CONFIGURATION.md, the
  Preferences overlay and the
  starter `config.toml` (DESIGN §8.14).
