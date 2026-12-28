# LXTerminal compatibility

- **Kind:** chore
- **What:** LXTerminal, the Raspberry Pi OS desktop terminal, one of the
  terminals apron-tui means to support (DESIGN, TERMINALS.md). Its hand
  checks are deferred indefinitely (user, 2026-12-15): those owed from
  M2.2 (slices a, b and d, #40, #47, #60, and the width-table stand-ins
  of #56) and M2.3 (slices a, c, b2, d and e, #116, #117, #118, #129,
  #142), and the per-slice LXTerminal checks PLAN planned for later
  slices.
- **Today:** LXTerminal has no recording in
  `internal/ui/testdata/terminals/`, so CI checks no key against it, and
  it has never been checked by hand. The Pi checks that are not
  LXTerminal's (the timing of view builds, `login --guest` with stdin
  `/dev/null`) wait for M7 (PLAN, Next).
- **Proposal:** record LXTerminal with `apron-tui keys --record` (with the
  steps of "Record the terminals again for `i`, `h`, `l`, `,`, `p`, `s`,
  `S` and `M`" above), measure its widths with the script in TERMINALS.md,
  then hand-check the whole UI in it and file what differs as Bugs.
- **Why later:** the user deferred it on 2026-12-15, with no date.
- **Done when:** an LXTerminal recording is replayed in CI and
  the whole-UI hand check is done, with what differs filed as Bugs.
