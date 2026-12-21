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

### Briefs of stateful work leave cases undecided

- What hurt: 11 of 15 brief gaps were in stateful code (sign-in keys
  and signals, lock waits, redials, in-flight posts); each became a
  user question in the middle of the PR, and #486's 6 fix-round
  regressions sat in the same cases. The simple fixes had none. A
  slice brief does the same with rules that depend on order.
- Evidence: #486 (8 gaps), #487 (3); analysis of 2026-12-20; #535
  (2026-12-21), whose B7 (the kept reaction set) left the orders of
  a write, its reply and a newer record undecided and changed twice
  in review. Hits: 3.
- Fix sketch: fix-brief and slice-brief ask, for a stateful path, a
  table of states (waits, prompts, in-flight work) against inputs
  (key, signal, end of input, a multi-byte read, error), and for a
  rule that depends on order, a table of the orders the events can
  arrive in, each cell decided; an Opus read of the draft brief looks
  only for undecided cells before it is agreed.
- Size: M.

### A HISTORY.md entry without a PR number fails the line check

- What hurt: pr-ready step 4 says to leave out a HISTORY.md entry's
  PR link when the PR has no number yet, but each entry is one long
  line, and `md_line_length.py` lets a long line pass only when it
  holds a URL. So `mark-ready.sh` refuses the entry, and a fix PR had
  to be opened as a draft first to get its number.
- Evidence: #509 (2026-12-20); #521 (2026-12-20), which put a
  guessed PR number in the entry before `gh pr create` instead of a
  draft first; #539 (2026-12-21), a draft first again. Hits: 3.
- Fix sketch: pr-ready step 4 opens the draft PR before the HISTORY
  commit when the branch has no PR yet, or `md_line_length.py`
  exempts HISTORY.md's `- **Kind:**` entry lines.
- Size: S.

### Two open branches take the same NOTES number

- What hurt: each branch takes "the next free" NOTES number from its
  own base, so nothing sees the clash until the later one rebases or
  merges; it then renames its entry, test and code comments after the
  reviews, and the rebase conflicts on NOTES.md.
- Evidence: #407 and #408 both took N154 (2026-12-18); #508's N170 was
  taken on main by #488 and #494 while it was built, renamed N173 at
  the fold (2026-12-20); #504's N173 was taken on main by #508 while it
  was built, renamed N174 in a rebase by hand, as rebase.py stops on
  the NOTES.md conflict, which then needed a force push of the claim
  (2026-12-20); #535's N177 was taken on main by #539 while it was in
  pr-ready, renamed N178 in a rebase by hand that rebase.py refused,
  and force-pushed (2026-12-21). Hits: 4.
- Fix sketch: a check of open PRs' and main's NOTES numbers when a
  brief or branch takes one, and again before the PR opens
  (mark-ready); or a branch writes a placeholder (`Nnew1`, ...) in the
  entry, tests and comments, and takes the real number at the fold.
- Size: S.

### PROCESS.md's rerere step records a resolution rebase.py can't use

- What hurt: docs/PROCESS.md says to resolve a conflict once with
  `git -c rerere.enabled=true rebase ...` and let rebase.py replay it;
  an interactive autosquash onto main meets different conflicts than
  rebase.py, which folds first and then rebases the folded commits, so
  the recorded resolution was not replayed and the step ran twice.
- Evidence: #508 (2026-12-20), a NOTES.md conflict; #521
  (2026-12-20), an internal/ui/signin.go conflict, where the first try
  met the autosquash's conflict, and the recorded resolution also had
  to be gofmt'd before `git add`, or rerere replays the unformatted
  file; fix-short-screen-compact-layout (2026-12-20), a BACKLOG.md
  conflict, where the fix sketch's two commands worked first time;
  #519 (2026-12-20), README.md, signin.go and BACKLOG.md conflicts
  plus a semantic one (main had removed a helper the branch called),
  whose fix was an edit outside the conflicted hunks that rerere can't
  record: rebase.py could not replay it at all, so the planner kept a
  hand rebase, ran `go test` on each commit by hand and force-pushed
  the claim on the user's go. Hits: 4.
- Fix sketch: PROCESS.md (or rebase.py on a conflict) gives the exact
  two commands: `git rebase --autosquash <old_base>`, then `git -c
  rerere.enabled=true rebase --onto <onto> <old_base>`, resolve, reset.
- Size: S.

### A brief's `hc` item the run can't meet stops brief-to-pr

- What hurt: the run's checks run each scenario a brief's `hc` items
  name, even one that can't pass or that Stop and ask lets the builder
  leave out, so the run ends red after the build with no review done,
  and a brief change and a second run follow.
- Evidence: #316 (2026-12-15), an item the builder could leave out;
  #544 (2026-12-21), whose C8 named two scenarios that already failed
  on main (`m3.1c1.hc`, `m2.2h5.hc`). Hits: 2.
- Fix sketch: fix-brief and slice-brief run each existing scenario a
  brief names at its base before the brief is agreed, and leave out one
  that fails there; the run's checks skip an item Stop and ask covers.
- Size: S.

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
- **pr-ready's own triage takes the workflow's labeling rules.** Rewrite
  with the new review depths; un-parks on a review finding mislabeled.
- **The run audit keeps a scratch worktree the add never made.** Audit
  only; un-parks with the chain.
- **A resumed slice-build run sends an expected-to-fail item to a fixer.**
  Chain resume; un-parks with the chain.
- **The run audit misreads some `$(` forms the shells run.** Audit only;
  un-parks with the chain.

### The hand-check runner

- **Hand-check windows are fixed one case at a time.** When a window
  opens, goes stale and closes was patched in 5 PRs in two days (#464,
  #466, #478, #502, #507; hits: 5). Parked 2026-12-21 to make room in
  Now; un-parks on the next stale window, with one design in
  handcheck/README.md (which run owns which window, its states, what
  closes it in each) that the runner and `maintain` follow.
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
- **A `wait` step in hand-check scenarios.** A check that nothing
  happens 31 s after an answer (fix-stalled-command-no-row, C11) can't
  be written: `see-not` looks a second later (hits: 1; checked by
  hand). Un-parks on a second scenario that needs a wait.
- **A hand-check scenario that sets its pane's size.** Every scenario
  runs at the run's `-size` (100x30), and a run at another size can't
  be published, so the compact layout of 4 to 7 rows
  (fix-short-screen-compact-layout, C8) was checked by hand (hits: 1).
  Un-parks on a second screen change that only a small pane shows.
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
- **`key M` doesn't send an uppercase letter.** The `key` step goes
  through rex's send-key, which doesn't deliver `M`, so M3.5a4's
  picker never opened and the run took a fix round to find why (run
  wf_8c2cbee1-d96, #526; hits: 1). Parked: the scenario uses `type "M"`;
  un-parks on a second scenario that hits it, or the README's `key`
  row could say to `type` uppercase letters.
- **Two hand-check scenarios are out of date on `main`.** `m3.1c1.hc`
  and `m2.2h5.hc` no longer pass against the screens of the base of
  fix/one-box-overlays (2026-12-21), so its brief's C8 left them out
  (hits: 1). Parked: Now is full; un-parks when a PR changes the `/`
  popup or the status menu, which then updates its scenario.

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

- **brief-to-pr runs main's workflow against the branch's older
  scripts.** The workflow is read from the main checkout, which another
  session may have pulled; its steps call the worktree's scripts, which
  stay at the branch's base. Hit once (#513, 2026-12-20: #506 added
  `check_brief.py --closed` during the run, the worktree's copy had no
  such option, the checks went red and no review ran; the reviews ran by
  hand after a rebase). Un-parks on a second hit.
- **`check_brief.py` finds a misplaced `(in part)` only after the
  build.** The mark must come directly after the entry's quoted title;
  one placed elsewhere passes `--draft` and `--staged`, and only
  `--closed` in the run's checks refuses it. Hit once (#544,
  2026-12-21: red at the checks, a second run). Parked: Now is full;
  un-parks on a second hit.
- **`check_brief.py` asks a test-only fix for an `hc` item.** Its rule
  fires on `internal/ui` anywhere in the Code section, also for a
  `_test.go` file whose fix changes nothing on screen. Hit once
  (fix-pastetap-race-flake, 2026-12-20: the brief named the test file
  without its folder to pass). Un-parks on a second hit.
- **A fix branch has no claim until pr-ready.** The red test keeps it
  unpushed, so nothing on GitHub shows the fix is taken and PLAN can
  only guess its PR number. Hit once (fix-signin-welcome-markdown,
  2026-12-15: PLAN said #316 before the PR existed). Sketch: a draft PR
  of the brief alone, the red test kept local until pr-ready. Un-parks
  on a second hit or a fix that two sessions take.
- **protect-paths.py misses Bash writes before a builder's first edit**,
  so every workflow fixer agent's (the hook's header). Two hits (run
  wf_a5d283b7-1f4; run wf_8774372c-877, 2026-12-20: the checks' fixer
  wrote the Makefile and conformance.yml), each caught by the planner's
  read; un-parks when Now has room.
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
- **rebase.py reads another branch's ref as the branch on origin.** No
  hit; un-parks on a wrong rebase in a real PR.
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
- **A handoff prompt that resumes a skill doesn't lead with it.**
  handoff's step 4 shows the short `/skill args` form only for
  `/tools-session` and `/fix-session`; a session after the build, or
  in the middle of pr-ready, gets the long form, which says "go on
  with pr-ready" in prose. Hit once (the handoff of
  fix/charref-escape-markdown, 2026-12-20: the user asked why it no
  longer led with a skill call). Parked: Now is full; un-parks on a
  second hit, with step 4 starting such a prompt with the skill's
  slash command.
- **A docs-only tooling draft is left with no owner.** handoff's
  step 1 pushes a session's TOOLING notes and opens a draft PR, but
  skips their pr-ready past about 150k tokens, and the next prompt
  names one task, so nothing comes back to the draft. Hit once
  (2026-12-21: #503, #518 and #525 sat as drafts until the user asked
  why; one session readied them). Parked: Now is full; un-parks on a
  second hit, with handoff running a docs-only branch's pr-ready
  whatever the context (the docs fast path is cheap) or the next
  prompt naming open drafts.
- **A forked code-review skill names lines that don't exist.** In a
  brief-to-pr run the skill returned findings without its HEAD and
  shortstat lines, two of them on lines past the end of their files
  (a 28-line `.hc` file's line 160), so the reviewer redid the review
  by hand. Hit once (2026-12-21: the fix-edit-load-keeps-tabs run).
  Parked: Now is full; un-parks on a second hit.
- **A session that resumes a worktree leaves no claim another session
  can see.** Only `worktree.py add` locks a worktree, and handoff
  unlocks it, so pr-ready in a fresh session works in an unlocked one;
  its tab name is the only sign, and a name out of format
  (`slice-M3.6a1-...`, not `slice-m36a1-...`; pr-ready step 0 doesn't
  spell the row id out) is not copied to the session by
  `session_title.py`, which left it listed as `idle-slice`. Hit once
  (2026-12-21: a handoff prompt named M3.6a1's pr-ready while another
  session ran it). Sketch: a resuming skill locks the worktree with its
  session id; handoff and the session skills skip a worktree locked by
  a live session; stale locks reported; the hook warns on a malformed
  name of ours. Parked: Now is full; un-parks on a second hit.
- **A brief's Stop and ask holds back bookkeeping.** Of the #535 run's
  4 questions, 2 came only from its limits: two outbox files the brief
  said stay unchanged, and "no NOTES entry other than N171 and N178",
  which kept the builder from updating N37's Tests list (hits: 1).
  Sketch: slice-brief lets the builder update the Tests list and
  Tracker row of an entry it touches, and add a new entry with an
  interim answer that pr-ready asks about once, in a batch; a file the
  brief keeps unchanged becomes a line in the run's notes, not a
  question. Parked: Now is full; un-parks on a second hit.
- **A brief can name a path that is not on `main` yet.** #535's PLAN
  row named #534's mockup before #534 merged, and the run went red at
  its final check (hits: 1). Sketch: `check_brief.py` checks that each
  repo path the brief and its PLAN row name exists at the base.
  Parked: Now is full; un-parks on a second hit.
- **brief-to-pr's token count leaves out cache reads.** Its
  `totalTokens` said 1.1M for the #535 run, whose 12 agent transcripts
  hold 25.8M; the session-usage notes and the cost comparisons copied
  the run's figure (hits: 1). Sketch: the run reports the transcripts'
  totals, or handoff measures them. Parked: Now is full; un-parks on
  the next cost review that uses a run's figure.
