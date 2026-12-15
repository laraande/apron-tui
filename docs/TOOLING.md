# Tooling backlog

The queue for work on the tools around apron-tui: skills, hooks, the
slice-build workflow and chain, the hand-check runner, CI, the Makefile,
`tools/` and the process docs. What a person using apron-tui would notice
goes in `docs/BACKLOG.md`.

The placement test: would someone using apron-tui notice the change? Yes
is product (BACKLOG.md); no is tooling (here).

The four rules:

1. An entry needs a hit: a real run or PR ran into it. A repeat raises the
   hit count; it is not a new entry.
2. "Now" holds at most 5 entries.
3. A parked entry that no run or PR hits again by the next milestone
   boundary is dropped there.
4. At most one tooling PR per merged slice.

This file replaces the proposals ledger, the nit patterns and the chore
entries of BACKLOG.md as the one queue for tooling work; the ledger
(docs/chain/proposals.md) stays as a frozen archive. The full text of the
entries moved here is in the history of docs/BACKLOG.md, before the change
that created this file (`git log -S'<title>' -- docs/BACKLOG.md`).

## Now

### The thin workflow

What hurt: the slice-build chain stopped runs and cost reruns for tooling
reasons (a preflight relay, an approval, an audit flag, see the retros); it
is parked (2026-12-14, chain review). Until its replacement
exists a slice or fix is built by one Sonnet builder agent the planner
starts in the slice's worktree.
Evidence: the 2026-12-14 chain review (docs/chain/); hits: not recorded as
a count in the review.
Fix sketch: a small workflow from a brief to an open PR. Three rules:
(1) a run never ends for a question: it finishes what does not depend on
the answer and lists the open questions at the end; (2) it never checks an
agent by parsing its text or commands: a step passes when `make check`,
the tests or the hand check pass, and the checklist (validator) pass stays
an agent whose misses become findings; (3) a change to the workflow needs
a run that failed because of it. Removed from the chain: the preflight
relay, the approval hash, the command audit, the script that parses the
validator's quotes, the fixer-evidence and re-check-deferral script rules,
the fold script and the per-run retro.
Acceptance: one real backlog bug goes from its fix brief to an open PR in
a single run. Trial: the next three slices; keep it if at least 2 of 3
finish without a tooling stop.
Size: L.

### slice-brief lines from the sweeps

What hurt: briefs left open what a run then found as a stop or a review
finding; 4 of the last 6 builder questions were an existing test outside
the slice that pins behavior a brief decision changes.
Evidence: 15 ledger rows accepted in the 2026-12-13 and 2026-12-14 sweeps
(R65 R75 R100 R125 R126 R138 R139 R142 R154 R163 R166 R168 R169 R170
R173); hits: 15 rows.
Fix sketch: add the rows' checks to `.claude/skills/slice-brief/SKILL.md`,
in groups (earlier slices' tests, every state, by-hand items and texts,
bounds and evidence), and a standing rule: an existing test outside the
slice that pins behavior the brief's decision changes is updated by the
builder and listed at the end. Until R65 is applied each brief applies it
by hand.
Size: M.

### slice-brief asks where each new behavior does nothing

What hurt: M2.4g needed three runs because the brief left the scope of its
exceptions open (whether a pane with no room stops taps on the whole
screen or on the pane only, B7; a heading tap with no room; a checklist
item that contradicted decision B5 at 100 columns).
Evidence: M2.4g, 2026-12-14; hits: 3 findings, each a brief change and a
new run.
Fix sketch: step 2 of slice-brief gets a bullet (for each new input or
behavior: where does it do nothing, the whole screen or one part?), and
step 4 reads each checklist item that names a width or a mode against the
decisions at that width.
Size: S.

### Nothing sets a merged slice's PLAN row to done

What hurt: slice-brief and the validator say a row "becomes done after the
merge, in a later PR", and no skill does it; the plan page showed merged
slices as `in review`.
Evidence: M2.4c, d, e1 to e3 and f (#225 to #293), set by hand in a plan
PR on 2026-12-14; hits: 6 slices; #244 also left its Design coverage lines
at `open`.
Fix sketch: the next slice's start sets every merged row to `done` in the
PLAN row edit before the brief (CLAUDE.md's "in that slice's PR" line
changes too, with the user's OK on its text); a check (a test or
`/maintain`) finds a merged row left `in review`.
Size: S.

### The hand check can publish a host's domain split at its dot

What hurt: `tools/handcheck` refuses `HOST` plus the private domain, whole
or in a leading part, but not a full name split at its dot with something
between the halves (a pane border, a sidebar column, an indent).
Evidence: found while fixing the cut and split shapes (2026-12-13); hits:
not recorded, not seen in a real report.
Fix sketch: refuse the machine's private domain (fullHost's) where it
stands alone after such a split, with a test for each shape; a hand PR in
`tools/handcheck/scrub.go`.
Size: S.

## Parked

Each line: title; why parked; what un-parks it.

### The chain (parked 2026-12-14; it comes back by the user's decision)

- **A planner, builder and validator chain for each slice (the user
  decides).** Stage 3 of the parked chain; un-parks if the user revives it.
- **An animated timeline of a slice-build run.** Shows chain runs; un-parks
  with the chain.
- **Fixes and BACKLOG items through slice-build.** The thin workflow
  takes over fix runs; un-parks if its trial shows a gap.
- **slice-build: less repeated work inside a run** (R18, R21, R97).
  Chain-only; un-parks with the chain.
- **slice-build: run a scenario check a fixer adds before the reviews.**
  Chain gate order; un-parks with the chain.
- **One way to push a branch's claim.** Hit once by the chain preflight
  (2026-12-14); un-parks on a claim push that fails in a real run.
- **The chain's review checks guide claims a branch makes false
  indirectly.** Chain prompts; un-parks with the chain or a review miss.
- **slice-build runners: stdout from a file, past the preflight** (R102).
  The relay is removed; un-parks with the chain.
- **slice-build prompts: builder, fixer and review lines from the
  sweeps.** Chain prompts (12 ledger rows); un-parks with the chain.
- **audit_run: fewer false flags.** The command audit is removed; un-parks
  with the chain.
- **pr-ready makes its fixes in a fix agent.** The thin workflow takes
  over that step; un-parks if its trial leaves fixes in the main thread.
- **pr-ready's own triage takes the workflow's labeling rules.** Rewrite
  with the new review depths; un-parks on a review finding mislabeled.
- **rebase.py reads another branch's ref as the branch on origin.** Chain
  script; un-parks on a wrong rebase in a real PR.
- **The run audit keeps a scratch worktree the add never made.** Audit
  only; un-parks with the chain.
- **A resumed slice-build run sends an expected-to-fail item to a fixer.**
  Chain resume; un-parks with the chain.
- **A take killed mid-rename leaves the approval in a file nothing
  reads.** The approval is removed; un-parks with the chain.
- **The run audit misreads some `$(` forms the shells run.** Audit only;
  un-parks with the chain.

### The hand-check runner

- **Hand-check reports on Pages, and an independent runner.** No hit;
  un-parks when a PR's report is lost or trusted wrongly.
- **Run a pull request's own runner when it changes the runner.** No hit;
  un-parks when a runner change passes with the old runner.
- **Hand-check runners on the Mac, Linux and the Pi, isolated.** No hit;
  un-parks when a check differs on the Pi or the Mac.
- **Log lines beside each frame of a hand-check recording.** No hit;
  un-parks when a check fails with no way to see why.
- **Export a hand-check recording as asciicast.** No hit; un-parks when a
  recording must be played outside the report.
- **Approved screen baselines for hand checks.** No hit; un-parks on a
  screen change that no check noticed.
- **A `shell` step in hand-check scenarios.** No hit; un-parks when a
  scenario needs a command the steps cannot run.
- **`edit` and `thread` steps in hand-check scenarios.** No hit; un-parks
  when a slice needs to check an edit or a thread by hand.
- **A hand-check step that cuts the connection.** Reconnect states are
  checked behind an `ncat` proxy by hand; un-parks on a reconnect slice.

### Gate and hook parsing bugs

Un-park for all: a real PR or run is refused, or let through, by the case.

- **The gates misread a `)` that closes no group inside `$(...)`.**
- **The gates read a heredoc in `$(...)` as zsh ends it, not bash.**
- **The PR gate refuses a line-start comment that holds a quote.**
- **approve-gate misses a split word in a script piped into a shell.**
- **The gates take a `#` in a `[[ =~ ]]` group for a comment.**
- **The PR gate refuses a double quote that spans lines.**
- **The push and approve gates take a `#` in a quoted `${...}` for a
  comment.**
- **The gates miss zsh's `=cmd` and brace expansion.**
- **The push and approve gates read `\$` in a `"..."` script as written.**
- **The push gate refuses a `$'\0'` beside a read-only git command.**

### Other

- **A merge queue, in an organization.** Needs a GitHub organization;
  un-parks on a red `main` that two PRs broke together.
- **Trim the per-call context floor (the user decides).** Waits for the
  user; un-parks when a session's cost is raised again.
- **Docs that tests read, generated or checked as docs.** No hit; un-parks
  when an edit to a coupled doc breaks a test in CI.
- **`make check` closer to CI's checks.** Found by the 2026-12-11 docs
  review; un-parks when a branch passes `make check` and fails CI.
- **`apron-tui` hard-coded in `tools/`.** Matters with a second repository;
  un-parks when a tool is used for one.
- **Check that agent instructions carry the right amount of detail.** No
  hit; un-parks at a milestone boundary review of the skills.
- **Archive finished memories regularly.** No hit; un-parks when the
  memory index loads too much.
