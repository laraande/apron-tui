# Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`, `S` and `M`

- **Kind:** chore
- **What:** `i` (back to the input from selection mode, docs/DESIGN.md
  §8.2) is in the binding table since M2.2b, but the terminals were
  recorded before the script asked for it. The script has the step
  (`text3`, "Type these 2 keys: 4i") as not required, and the binding
  table test assumes `i` arrives (`assumedKeys` in
  `internal/ui/bindings_test.go`): it is a plain ASCII letter, like `j`
  and `k`, which every recording delivers. `h` and `l` (the sidebar
  cursor, M2.2d4) are the same: step `text4`, "Type these 3 keys: 5hl";
  and `,` (the Preferences, M2.2h1): step `text5`, "Type these 2 keys:
  6,"; `p` (the pause in the Preferences, M2.2h3): step `text6`,
  "Type these 2 keys: 7p"; `s` (your status on a server's heading,
  M2.2h5): step `text7`, "Type these 2 keys: 8s"; and `S` (the server
  panel, M2.4e1) and `M` (the move's picker, M3.5a4): step `text8`,
  "Type these 3 keys: 9SM"; and `L` (copy a link, M3.10b): step `text9`,
  "Type these 2 keys: 0L". The new extras
  `F2` and `F3` have their steps `f2` and `f3` too.
- **Proposal:** record rex (macOS app), Ghostty and Terminal.app again with
  `apron-tui keys --record`, then make the step required and remove `i`
  from `assumedKeys`. While at it, check every binding of the table
  against the new recordings. Ghostty's recording waits for "Ghostty
  compatibility" (After M5); the others can be recorded before it.
  LXTerminal is deferred indefinitely (the user, 2026-12-15); its
  compatibility entry records it with these steps when it is picked.
- **Why later:** the user chose to be optimistic about `i` in M2.2b
  (2026-12-03) rather than block the slice on new recordings.
- **When:** with M4.1a, which checks the new keys in rex and
  Terminal.app; Ghostty waits for its own entry.
- **Done when:** the recordings in `internal/ui/testdata/terminals/` have
  the steps, they are required, `assumedKeys` is empty, and
  docs/TERMINALS.md is regenerated.
