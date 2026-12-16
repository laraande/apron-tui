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

### tools-session's draft PR gets its branch name as title

What hurt: a tools session for an M2.5 row makes two commits before the
draft opens (the PLAN row, then the fix), and `gh pr create --draft
--fill` titles a PR of more than one commit from the branch name
(`chore/remove chain machinery`), not a Conventional Commits title.
Evidence: pull request #307, 2026-12-14 (set by hand with `gh pr
edit --title`); #308, 2026-12-14 (the same two commits: opened with
`--title` and `--body-file` in place of `--fill`); hits: 2.
Fix sketch: step 4e of tools-session (and slice-brief's claim, if it
has the same shape) passes the fix commit's subject as `--title`, or
uses `--fill-first` where the first commit is the one to name.
Size: S.

### The PR gate refuses `gh pr ready` right after a push

What hurt: on a branch pushed as a draft PR, pr-ready ends with a push
of the fixes and then `gh pr edit` and `gh pr ready`. The PR gate
(`pr-gate.py`) reads the PR's head from GitHub before the command
runs, so it refuses the pair in one command with the push (the push
has not run yet), and still a few seconds after the push, while GitHub
shows the old head. Its message says the marked commit and HEAD are
the same and to finish pr-ready, not that GitHub is behind.
Evidence: pull request #308, 2026-12-15 (refused twice; passed after a
loop that waited for `gh pr view --json headRefOid` to give HEAD);
pull request #318, 2026-12-15 (refused once in one command with the
push, once a few seconds after a push of its own; passed on a retry);
pull request #326, 2026-12-15 (`git push` and `gh pr create` in one
command: refused, passed once the push ran on its own); pull request
#328, 2026-12-15 (`git push`, `gh pr edit` and `gh pr ready` in one
command: refused, passed once the push ran on its own); hits: 4.
Fix sketch: pr-ready step 5 says to push in a command of its own and
wait for the PR's head to be HEAD before `gh pr ready`; or the gate's
message names the case when the marked commit is HEAD and only
GitHub's head differs.
Size: S.

### check_brief.py passes a brief line that `make check` refuses

What hurt: a fix brief passed `check_brief.py --draft` and `--staged`
with a 92-column line, and the brief-to-pr run then stopped red at its
checks on `md_line_length.py`. The builder may not change a brief, so
no review ran, and the planner re-wrapped the line in a brief-change
commit and finished pr-ready by hand.
Evidence: pull request #326, 2026-12-15
(fix-tail-save-unreadable); hits: 1.
Fix sketch: `check_brief.py` runs the same 80-column check on the
brief (fenced code exempt), or fix-brief and slice-brief step 5 run
`md_line_length.py` before the brief commit.
Size: S.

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
- **A binary built in `cmd/apron-tui` is not ignored.** `.gitignore`
  covers `/apron-tui` at the root only; a build session's
  `go build` there was committed (17 MB, two commits) and removed in
  pr-ready of #328 (hits: 1). Parked: Now is full; un-parks on a second
  hit, with the binary that `go build` writes in a command's folder
  ignored.
