# Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`, `S` and `M`

- **Kind:** chore
- **What:** `i` (back to the input from selection mode, docs/DESIGN.md §8.2) is
  in the binding table since M2.2b, but the terminals were recorded before the
  script asked for it. The script has the step (`text3`, "Type these 2 keys:
  4i") as not required, and the binding table test assumes `i` arrives
  (`assumedKeys` in `internal/ui/bindings_test.go`): it is a plain ASCII
  letter, like `j` and `k`, which every recording delivers. `h` and `l` (the
  sidebar cursor, M2.2d4) are the same: step `text4`, "Type these 3 keys: 5hl";
  and `,` (the Preferences, M2.2h1): step `text5`, "Type these 2 keys: 6,"; `p`
  (the pause in the Preferences, M2.2h3): step `text6`, "Type these 2 keys:
  7p"; `s` (your status on a server's heading, M2.2h5): step `text7`, "Type
  these 2 keys: 8s"; and `S` (the server panel, M2.4e1) and `M` (the move's
  picker, M3.5a4): step `text8`, "Type these 3 keys: 9SM"; and `L` (copy a
  link, M3.10b): step `text9`, "Type these 2 keys: 0L"; and the input's keys of
  M4.1b: `Ctrl+A`, `Ctrl+E`, `Ctrl+W` and `Delete`, with the steps `ctrl+a`,
  `ctrl+e`, `ctrl+w` and `delete`. The new extras `F2` and `F3` have their
  steps `f2` and `f3` too. `S`, `M` and `L` are no longer keys since M4.1e3
  (docs/briefs/M4.1e3.md): their steps stay, and `assumedKeys` does not hold
  them.
- **Done so far:** rex on the Mac and the phone and Terminal.app were recorded
  with every step on 2026-12-28 (slice M4.1a1); only Ghostty's recording
  lacks them.
- **Proposal:** record Ghostty again with `apron-tui keys --record`, then make
  the steps `text3` to `text10`, `ctrl+o`, `ctrl+a`, `ctrl+e`, `ctrl+w` and
  `delete` required and empty `assumedKeys`, which holds `n`, `c` and `Ctrl+O`
  too since M4.1a1, and `Ctrl+A`, `Ctrl+E`, `Ctrl+W` and `Delete` since M4.1b.
  LXTerminal is deferred indefinitely (the user, 2026-12-15); its compatibility
  entry records it with these steps when it is picked.
- **Why later:** the user chose to be optimistic about `i` in M2.2b
  (2026-12-03) rather than block the slice on new recordings.
- **When:** with "Ghostty compatibility" (After M5).
- **Done when:** Ghostty's recording in `internal/ui/testdata/terminals/` has
  the steps, they are required, `assumedKeys` is empty, and
  docs/TERMINALS.md is regenerated.
