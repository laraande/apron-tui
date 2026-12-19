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
its acceptance run passed, and the rule of its trial on the first three
M3 slices moved to `docs/PLAN.md`.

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

### pr-ready's checks agent runs on in the background

What hurt: pr-ready step 2.1's checks agent returned, then kept test
runs going in the branch's worktree while `mark-ready.sh` ran there,
and sent a second report on the same HEAD whose coverage numbers
differ from its first (which listed one package twice and left others
out); it had to be stopped by hand.
Evidence: pr-ready of #447, 2026-12-19; hits: 1.
Fix sketch: step 2.1's brief says to run every step in the foreground
and start no background task, and to return the coverage lines as
`go test -cover` printed them.
Size: S.

### `make conform` fails when another worktree runs it at once

What hurt: pr-ready's conform run failed in both modes with "address
already in use" on 127.0.0.1:38765, the driver's fixed port, while
another worktree ran it (most likely; the port was free afterwards);
the rerun passed.
Evidence: pr-ready of #452, 2026-12-19; hits: 1.
Fix sketch: `make conform` picks free ports and passes them with the
driver's `--listen HOST:PORT` (docs/CONFORMANCE.md), or retries once
on a bind error.
Size: S.

### The code-review skill returns findings without its HEAD and shortstat lines

What hurt: the first code review's skill returned 10 findings but
neither line; its review ran forked, so the agent couldn't ask again,
and one finding (a stale comment in `internal/client/view.go`) was
outside the `main...HEAD` diff, so under pr-ready step 2, item 2 the
lines counted as differing and the agent reviewed the whole branch
itself. All 10 findings held; the second code review got both lines.
Evidence: brief-to-pr run wf_b48b1d97-58b (#453, 2026-12-19); hits: 1.
Fix sketch: the agent takes its own two lines and checks the skill's
findings against them instead of needing the skill's; a finding counts
against the lines only when its file and line don't exist in the
worktree at HEAD. pr-ready step 2.2 and the workflow prompt together.
Size: M.

## Parked

Each line: title; why parked; what un-parks it.

### The chain (parked 2026-12-14; it comes back by the user's decision)

Its code was removed in #307 (git's history has it): an entry below
that names a removed script or the workflow applies only if the chain
is restored.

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
- **The run audit misreads some `$(` forms the shells run.** Audit only;
  un-parks with the chain.

### The hand-check runner

- **An independent hand-check runner.** No hit;
  un-parks when a PR's report is lost or trusted wrongly.
- **Use a PR's own runner whenever it changes the runner.** `RUNNER=pr`
  exists, but is suggested only when a scenario fails on a command the
  runner lacks; a change to an existing command still runs on the old
  runner. No hit; un-parks when a runner change passes with the old
  runner.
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
- **A hand-check step that reaches a signed-out server's sign-in.** One
  hit (run wf_a5d283b7-1f4, 2026-12-15), checked by hand; un-parks on a
  second sign-in screen change.
- **`see A above B` can pass on lines a check doesn't mean.** It compares
  A's first line with B's last, so a header higher up satisfied a check
  of the pending row's name and the scenario passed without the fix (run
  wf_c9482ddc-6a3, #426, caught by the reviews; hits: 1). Parked: the
  check was rewritten to match its own line; un-parks on a second
  scenario that passes without its fix.

### Gate and hook parsing bugs

Un-park for all: a real PR or run is refused, or let through, by the case.

- **The gates misread a `)` that closes no group inside `$(...)`.**
- **The gates read a heredoc in `$(...)` as zsh ends it, not bash.**
  Hits: 1 (pull request #305's `gh pr create --body "$(cat <<'EOF' ...)"`
  was refused as unparsable on 2026-12-14; `--body-file` went through).
- **The PR gate refuses a line-start comment that holds a quote.**
- **The gates take a `#` in a `[[ =~ ]]` group for a comment.**
- **The PR gate refuses a double quote that spans lines.**
- **The push gate takes a `#` in a quoted `${...}` for a comment.**
- **The gates miss zsh's `=cmd` and brace expansion.**
- **The push gate reads `\$` in a `"..."` script as written.**
- **The push gate refuses a `$'\0'` beside a read-only git command.**

### Other

- **A brief's `hc` item the run can't meet stops brief-to-pr.**
  `check_brief.py` asks for an `hc` item when the Code section names
  `internal/render`, and the run's checks run the scenario it names,
  even when the brief's Stop and ask lets the builder leave it out. Hit
  once (#316, 2026-12-15: red at the checks, no review ran; a brief
  change dropped the item). Un-parks on a second hit.
- **A fix branch has no claim until pr-ready.** The red test keeps it
  unpushed, so nothing on GitHub shows the fix is taken and PLAN can
  only guess its PR number. Hit once (fix-signin-welcome-markdown,
  2026-12-15: PLAN said #316 before the PR existed). Sketch: a draft PR
  of the brief alone, the red test kept local until pr-ready. Un-parks
  on a second hit or a fix that two sessions take.
- **protect-paths.py misses Bash writes before a builder's first edit**,
  so every workflow fixer agent's (the hook's header). One hit (run
  wf_a5d283b7-1f4), caught by the planner's read; un-parks on a second.
- **Two open branches take the same NOTES number.** Each takes "the next
  free" number from its own base, so nothing sees the other until the
  second merge conflicts. Hit once (2026-12-18: #408 and #407 both took
  N154; #407 renumbered its entry, test and brief after it was ready).
  Sketch: a check of the open PRs' NOTES numbers before the PR opens.
  Un-parks on a second hit.
- **A merge queue, in an organization.** Needs a GitHub organization;
  un-parks on a red `main` that two PRs broke together.
- **Trim the per-call context floor (the user decides).** Waits for the
  user; un-parks when a session's cost is raised again. Hit 2026-12-15
  (#340: fix-session to merge in one session, main median 230k; the
  workflow's result and the pr-ready text read whole), and 2026-12-17
  (pr-ready of #380: main median 189k, two fix rounds and a by-hand
  check in the main thread).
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
- **A binary built in `cmd/apron-tui` is not ignored.** `.gitignore`
  covers `/apron-tui` at the root only; a build session's
  `go build` there was committed (17 MB, two commits) and removed in
  pr-ready of #328 (hits: 1). Parked: Now is full; un-parks on a second
  hit, with the binary that `go build` writes in a command's folder
  ignored.
- **check_brief.py passes a backticked test that is not red.** A fix
  brief's Reproducing test named a passing test in backticks; the
  check said nothing, and `rebase.py` then refused the branch as
  `not_red` in pr-ready of #387, and again in pr-ready of #415 (the
  brief named a passing companion test; a brief commit fixed it;
  hits: 2). Parked: Now is full; un-parks when Now has room, with
  check_brief warning that every backticked name there must fail.
- **A hand-check `post` step can't send markdown.** It posts plain
  text, so a scenario that checks rendered markdown sees the asterisks;
  run wf_073e4024-075 (#418) failed its first hand check on it, and
  its fixer typed the message in the composer instead (hits: 1).
  Parked: Now is full; un-parks on a second hit, with a markdown
  option for `post`.
- **A builder's BACKLOG removal took the next section's heading.**
  Removing the last Bugs entry, the builder of #415's widened brief
  also deleted `## Before the first release` and its intro; archtest
  caught it, and a commit restored it (hits: 1). Parked: Now is full;
  un-parks on a second hit, with the builder prompt naming the
  section ends.
- **A fix_lane.py test fails when its temp folder holds "red".**
  `test_fix_lane.py` checks that "red" is not in `git worktree list`,
  so a random temp name such as `tmp…wred` fails `make check` (once in
  pr-ready of #405, passed on the rerun; hits: 1). Parked: Now is full;
  un-parks on a second hit, with the check matching the scratch path.
