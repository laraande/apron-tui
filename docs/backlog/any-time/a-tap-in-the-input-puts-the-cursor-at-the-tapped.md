# A tap in the input puts the cursor at the tapped column

- **Kind:** enhancement
- **What:** a tap on a draft's text moves the input's cursor to the
  tapped column and row. Today a tap on the input only goes back to it
  (slice M2.4g), and the cursor stays where it was.
- **Why later:** out of scope for M2.4g (2026-12-14). A draft's wrapped
  rows, wide characters and the rows out of view make the column a
  mapping of its own.
- **When:** slice M4.1c (docs/PLAN.md) does it, with the input's new rows.
- **Proposal:** map the cell through the rows the input draws
  (`inputLines`), never a second wrap; a tap past a row's end puts the
  cursor at its end.
- **Done when:** a tap on any visible row of a draft, wrapped or with
  wide characters, puts the cursor at the tapped place, pinned by tests.
