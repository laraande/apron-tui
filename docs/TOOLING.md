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

The tooling milestone is M2.5 in `docs/PLAN.md`: its rows b to d are
the first three Now entries below, in that order (row a's pull
request removed its entry, as every working PR does).

The entries moved in on 2026-12-14 came from the backlog and the ledger,
and are kept without a recorded hit where none was written down. Rule 1
applies to every new entry.

A Now entry is 3 to 5 lines under its `###` title: what hurt; the
evidence (the run or PR that hit it) and the hit count; a fix sketch; a
size (S, M or L). A Parked entry is one line: the title, why it is
parked, and what un-parks it.

This file replaces the proposals ledger, the nit patterns and the chore
entries of BACKLOG.md as the one queue for tooling work; the ledger
(docs/chain/proposals.md) stays as a frozen archive. The full text of the
entries moved here is in the history of docs/BACKLOG.md, before the change
that created this file (`git log -S'<title>' -- docs/BACKLOG.md`).

## Now

### Remove the chain-only machinery (M2.5b)

What hurt: about 12,000 lines of scripts, prompts, skills and tests
that nothing runs are still tested by `make hooktest`, wired as a hook
(`approve-gate`), and listed as skills and an agent in every session.
Evidence: the 2026-12-14 chain review (figures in pull request #305's
description); hits: not recorded as a count in the review.
Fix sketch: delete `.claude/workflows/slice-build.js`, the scripts only
a run used (`audit_run.py`, `check_validation.py`, `result_check.py`,
`gates.py`, `approve.py`, `status.py`, `run_data.py`), the
`approve-gate` hook and `make approve`, the `validator` agent, the
`chain-retro` and `chain-sweep` skills, and their tests. First move the
two helpers `maintain.py`, `nits.py` and `proposals.py` import from
`runlog.py` (`clean`, `parse_time`), and free the tests of scripts in
use from what goes: `test_check_brief.py` imports `check_validation`
and reads `validator.md`, `test_runlog.py` reads `slice-build.js`, and
`docs-coupled.txt` runs `test_check_validation.py` for `docs/PLAN.md`.
Check what `tools/roi` and `make roi` read from the chain's run data
(`-runs`, a required flag).
Size: L.

### Close the gaps the chain left (M2.5c)

What hurt: with the chain parked, no hook checks a builder's diff for
protected paths (the planner does, by hand); `/maintain`'s script lists
nit patterns and chain proposals nobody decides and does not read the
tooling backlog; and nothing sets a merged slice's PLAN row to `done`
(the plan page showed merged slices as `in review`).
Evidence: pull request #305 (the planner's diff check and the skill's
"list 4: archived" stand in); M2.4c, d, e1 to e3 and f (#225 to #293),
set to `done` by hand in a plan PR on 2026-12-14; hits: 6 slices for the
PLAN rows; #244 also left its Design coverage lines at `open`.
Fix sketch: the protected-path check as a hook that is always on for
builder agents, with `docs/PROCESS.md` added to the protected paths; `maintain.py` reads both backlogs and drops its nit and
proposal list; `make nits` goes, and with it `nits.py`'s refusal of
`adopted` on a pattern a ledger row names (or that is fixed); the next
slice's start sets every merged row to `done` in the PLAN row edit
before the brief (CLAUDE.md's "in that slice's PR" line changes too,
with the user's OK on its text), and a check finds a merged row left
`in review`.
Size: M.

### The thin workflow (M2.5d)

What hurt: the slice-build chain stopped runs and cost reruns for tooling
reasons (a preflight relay, an approval, an audit flag, see the retros); it
is parked (2026-12-14, chain review). Until its replacement
exists a slice or fix is built by one Sonnet builder agent the planner
starts in the slice's worktree.
Evidence: the 2026-12-14 chain review (figures in pull request #305's
description); hits: not recorded as a count in the review.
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
a single run; the tooling milestone ends when that run passes. Trial:
the first three M3 slices; keep it if at least 2 of 3 finish without a
tooling stop.
Size: L.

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

### slice-brief lines from the sweeps

What hurt: briefs left open what a run then found as a stop or a review
finding; 4 of the last 6 builder questions were an existing test outside
the slice that pins behavior a brief decision changes (the 2026-12-14
chain review; figures in pull request #305's description).
Evidence: 15 ledger rows accepted in the 2026-12-13 and 2026-12-14 sweeps
(R65 R75 R100 R125 R126 R138 R139 R142 R154 R163 R166 R168 R169 R170
R173); hits: 15 rows.
Fix sketch: add the rows' checks to `.claude/skills/slice-brief/SKILL.md`,
in groups (earlier slices' tests, every state, by-hand items and texts,
bounds and evidence). The standing rule for the builder (an existing test
outside the slice that pins behavior the brief's decision changes is
updated and listed at the end) is already in slice-brief step 5 and
fix-brief; what is left of R65 is the brief's own grep for such tests.
Size: M.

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
- **The hand check can publish a host's domain split at its dot.**
  Found while fixing the cut and split shapes (2026-12-13), not seen in a
  real report; un-parks when a report shows a name split that way.
- **A hand-check step that cuts the connection.** Reconnect states are
  checked behind an `ncat` proxy by hand; un-parks on a reconnect slice.

### Gate and hook parsing bugs

Un-park for all: a real PR or run is refused, or let through, by the case.

- **The gates misread a `)` that closes no group inside `$(...)`.**
- **The gates read a heredoc in `$(...)` as zsh ends it, not bash.**
  Hits: 1 (pull request #305's `gh pr create --body "$(cat <<'EOF' ...)"`
  was refused as unparsable on 2026-12-14; `--body-file` went through).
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

- **Move the scripts in use out of `.claude/chain/`** (M2.5e,
  optional). No hit: the folder's name misleads, and nothing breaks;
  un-parks by the user's decision after M2.5d.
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
