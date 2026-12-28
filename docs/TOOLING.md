# Tooling backlog

The queue for work on the tools around apron-tui: skills, hooks, the
build workflow, the hand-check runner, CI, the Makefile, `tools/` and
the process docs (`docs/PROCESS.md` says how work is built today).
What a person using apron-tui would notice goes in `docs/BACKLOG.md`.

The placement test: would someone using apron-tui notice the change? Yes
is product (BACKLOG.md); no is tooling (here). Work in `internal/` or
`cmd/`, code or tests, is product even when a user would not notice it.

The four rules:

1. An entry needs a hit: a real run or PR ran into it. A repeat raises the
   hit count; it is not a new entry.
2. "Now" holds at most 5 entries.
3. A parked entry that no run or PR hits again by the next milestone
   boundary is dropped there. A milestone boundary is a milestone's last
   increment merged (M2, M3, ...), not an increment's last slice. The
   first boundary that drops entries is the end of M3, not of M2.
4. At most one tooling PR that works an entry per merged product PR (a
   slice, an increment or a product fix); it applies from M3 on. The
   tooling milestone's rows are planned work and don't count, before M3
   or beside it; nor do entry-only docs PRs, Go version bumps and
   Dependabot PRs.

The tooling milestone is M2.5 in `docs/PLAN.md`. The pull requests of
its rows a, b, c and e removed their entries, as a working PR does when
nothing of its entry is left; row d's entry went in row e's PR, after
its acceptance run passed; its trial on the first three M3 slices
passed (`docs/PLAN.md`, M2.5).

The entries moved in on 2026-12-14 came from the backlog and the ledger,
and are kept without a recorded hit where none was written down. Rule 1
applies to every new entry.

Each entry is a file of its own in the folder that its section's
"Entries" line names: a name of lower-case words joined by `-`, `#
<title>` on the first line, a blank line, then its text. To close an
entry, delete its file; to park one or take it up, move the file. The
folder's empty `.gitkeep` stays (`docs/BACKLOG.md`'s intro says why).
`python3 -I -B .claude/scripts/entries.py tooling` prints this file with
every entry in its place (`--rev origin/main`: as main has it, after a
`git fetch origin`), and `TestEntryFiles` (`internal/archtest`) checks
the form and rule 2's limit.

A Now entry is 3 to 5 lines: what hurt; the evidence (the run or PR that
hit it) and the hit count; a fix sketch; a size (S, M or L). A Parked
entry says in a line or a few why it is parked and what un-parks it.

This file replaces the proposals ledger, the nit patterns and the chore
entries of BACKLOG.md as the one queue for tooling work; the ledger
(docs/chain/proposals.md) stays as a frozen archive. The full text of the
entries moved here is in the history of docs/BACKLOG.md, before the change
that created this file (`git log -S'<title>' -- docs/BACKLOG.md`).

## Now

Entries: [tooling/now/](tooling/now/)

## Parked

### The chain (parked 2026-12-14; it comes back by the user's decision)

Its code was removed in #307 (git's history has it): an entry below
that names a removed script or the workflow applies only if the chain
is restored.

Entries: [tooling/parked/chain/](tooling/parked/chain/)

### The hand-check runner

Entries: [tooling/parked/handcheck/](tooling/parked/handcheck/)

### Gate and hook parsing bugs

Un-park for all: a real PR or run is refused, or let through, by the case.

Entries: [tooling/parked/gates/](tooling/parked/gates/)

### Other

Entries: [tooling/parked/other/](tooling/parked/other/)
