---
name: pr-ready
description: Take an apron-tui branch from "code written" to an open, ready PR. It runs the hand check, the CI checks and conformance, and the reviews its kind of PR calls for (code, security and spec for product code; one code review for tooling; for docs and records only one pass for private data and security claims), with the heavy work in background agents so the main context stays small. Use when a PR's code (or a docs-only change) is committed and it is time for the checks and reviews: for a slice or fix the brief-to-pr workflow built, in a fresh session after the handoff that follows the run ("After a workflow run"); for other code, in a fresh session after the build session's handoff; or when the user types /pr-ready. Not for a mockup draft PR that will get its code later; a standalone mockup PR uses it.
---

# pr-ready: checks, reviews, and the PR

The rules behind each step are in CLAUDE.md ("Git workflow", "Testing
standard"), except two this skill holds: how deep each kind of PR is
reviewed (the "Review table") and what is done with the findings (step
3). This skill is the order to run them in. Keep the main thread
for decisions, and for fixes only on a branch no workflow built (after
a run, fixes go to agents too: "After a workflow run"); send long
output to agents and take back only result lines and findings.

## 0. Before anything

- You are in the branch's own worktree, never the main checkout. Each
  shell command may start back in the session's first directory, so begin
  every command with `cd <worktree> &&` (or use `git -C <worktree>`), and
  name the worktree path in every agent's brief. Print the `cd` line the
  user needs for anything they run by hand.
- Claim the worktree, from the main checkout: `python3 -I -B
  .claude/scripts/worktree.py claim <worktree>`. It locks it for this
  session, so that other sessions see it is taken (docs/PROCESS.md,
  "Who holds a worktree"). If it refuses, another session may be
  working there: stop, and tell the user what it printed.
- Name the rex tab, unless it already has this branch's name
  (docs/PROCESS.md, "Session names"): `rex window rename
  <kind>-<slug>`, or with the PR's number once there is one,
  `<kind>-<slug>-pr<n>`. The kind:
  `slice` for an `m<N>/` branch (`slice-<row-id>-<slug>`), `docs` for
  `docs/` and `design/`, `fix` for any other branch that changes
  `internal/` or `cmd/`, `tools` for the rest. Whenever this skill
  opens the PR (the draft below, or step 5), rename it again with the
  number, if it has none yet.
- `git fetch origin`. Local `main` must equal `origin/main`, since
  `make conform` uses it. If it is behind, update it
  only if the main checkout is on `main`, has a clean tree, and no other
  session is working there (`git -C <main checkout> pull --ff-only`);
  otherwise ask the user.
- Check the commit layout (CLAUDE.md, "Git workflow") and fix it now if
  needed.
- If the branch changes how something behaves (a command, a flag, a
  key, a message, a script's output, a rule, a skill's step), grep the
  guides for the old behavior's wording and its names, and fix each
  claim that is no longer true (docs/review/STANDARDS.md, Docs). The
  guides: README.md, CLAUDE.md and the other top-level `*.md`,
  `docs/*.md`, the entries in `docs/backlog/` and `docs/tooling/`,
  `docs/review/STANDARDS.md`, `handcheck/README.md`,
  `tools/README.md`, `.claude/skills/`, `.claude/agents/`, the
  workflow's prompts (`.claude/workflows/`), and scripts' usage text
  and docstrings (`.claude/scripts/guide_dupes.py` lists a rule's
  copies across them, docstrings aside). Never the records
  (HISTORY.md's entries among them, not the rules at its top):
  `docs/review/` nits and pattern files, merged briefs,
  `docs/journal/`, `docs/reviews/`, the dated reviews in `docs/health/`,
  `docs/chain/` (the ledger and the archived chain design), merged
  mockups. Each fix is a fixup aimed as
  step 3 says (`git commit --fixup=<sha>`, folded in step 4); on a
  pushed branch, a plain commit (step 3). CLAUDE.md
  changes only with the user's OK on its old and new text. A branch
  a builder agent built (slice-brief, fix-brief) also brings the stale
  guide claims its builder listed and could not fix; fix them here
  (in a fix round: "After a workflow run").
- Pick the PR's row in the review table below. A PR (or a file) that
  matches more than one row takes, in each column, the strictest value of
  the rows it matches.
- For an increment or slice (or any PR that changes a NOTES.md answer):
  update the NOTES.md Tracker and the docs/PLAN.md row now, as their own
  commits, so the reviews in step 2 cover them.
- A slice PR: check that its PLAN row's PR cell holds the draft PR's
  number (the claim, slice-brief's "Claim it" step; the builder writes
  it from the number the planner gives it). If it
  doesn't, add it now, before the checks, never
  as a commit after the reviews: on a branch with a draft PR, as a
  fixup of the commit that set the row to `in review` (a plain commit
  if that commit is pushed); with no draft PR yet, open one first
  (`git push -u origin <branch>`, then `gh pr create --draft --fill
  --title '<type>(<scope>): <description> (<row-id>)'`, the slice
  PR's title: the last commit is the Tracker's or the PLAN row's),
  which pushes every commit, so the number and the review fixes are
  plain commits from then on (step 3).
- A slice PR: check too that the "Design coverage" line in
  docs/PLAN.md of each item its row's criteria cell closes names the
  slice and this PR, as the lines around it do (e.g. `M4.2a2 the
  message and its write, done, #763`), and that an intro there such as
  "All open" still holds. If not, fix it now, in the same way as the
  row's number. `maintain.py plan` lists a line left open only once the
  PR has merged.

## Review table

How deep the reviews go depends on the kind of PR. Each review is one
pass; "After the fixes" is all that looks again. The private-data
pass of the docs and mockup rows is no review: one agent reads the
diff for private data and wrong security claims only (step 2.5).

| Kind of PR | Hand check | Code review | Security | Spec review | After the fixes |
|---|---|---|---|---|---|
| Product: increment or slice | yes (step 1) | `high` | yes | yes | when a fix changed non-test code: a re-check of the fixes and a second code review of the final diff (step 4) |
| Product: other code (`internal/`, `cmd/`, tests only, `handcheck/*.hc` only, any `go.mod`/`go.sum` change other than the `go` line, a `protocol` submodule update) | `internal/` or `cmd/`: yes (step 1); `.hc` only: `make handcheck`; otherwise no | `high` | yes | if it touches reconnects, history or snapshots, or `proto`, `client`, `store`, `addr`, `auth`, `signin`, `persist`, `sanitize`; always for a `protocol` update | as for an increment or slice |
| Tooling (`.claude/**`, `tools/`, `.github/`, Makefile, the `handcheck/` runner and `handcheck.conf`, and the process docs that are not docs-only: `CLAUDE.md` except its Go version line, CONTRIBUTING.md, MAINTAINING.md, `docs/PROCESS.md`; README.md, the front page, and the user guide (docs/GUIDE.md, docs/COMMANDS.md, docs/CONFIGURATION.md) are no tooling but, changed alone, take this row's review depth) | try the change once (run the hook, follow the changed steps; for `handcheck.conf`, `make handcheck` on the existing scenarios) and say what ran; a `.github/workflows` change also needs actionlint or a CI run, which `make check` skips | `high`; `medium` when only `*.md` files change | no pass of its own; a tooling change to CLAUDE.md's Security rules, `.claude/settings.json`, `.claude/hooks/`, `.claude/agents/`, `.github/`, or anything that handles tokens, runs a PR's code or publishes gets its code review with the Security rules and a check for private data added | no | `make check` (`mark-ready.sh`, step 4); no re-check, no second review |
| Docs and records (docs-only: `.github/scripts/docs-only.sh` prints `true`, such as backlog entries, plan status; the checks take the fast path below) | no | no | no; the private-data pass (step 2.5) | no | the docs checks (the fast path below) |
| Docs that change a NOTES.md answer (docs-only otherwise) | no | no | no; the private-data pass (step 2.5) | yes | the docs checks (the fast path below) |
| Standalone mockup (`docs/mockups/*.html`) | the browser check (step 5, on a draft PR) | `medium` | no; the private-data pass (step 2.5): its HTML goes to Pages | no | `mark-ready.sh`; the browser check again if a fix changes the script |
| Go version bump (only the `go` line in `go.mod`, and CLAUDE.md's version line) | no | `medium` | no | no | `make check` |

The checks (step 2.1) run for every kind. **Docs fast path:** when
`.github/scripts/docs-only.sh origin/main HEAD` prints `true` (every
changed file a `*.md` that `.github/scripts/docs-coupled.txt` does not
list, or lists with the command of the tests that read it, such as
docs/PLAN.md; the files it marks `full`, such as CLAUDE.md, `.claude/`,
CONTRIBUTING.md and README.md, are not docs-only), the checks are
`go test -count=1 ./internal/archtest` (uncached: a cached pass can
miss a new file), the commands on the lines after `true` (what CI's
`docs` job runs), `python3 -I -B
.claude/hooks/md_line_length.py origin/main`, `python3 -I -B
.claude/hooks/commit_trailers.py origin/main`, `python3 -I -B
.claude/scripts/notes_numbers.py check` and `python3 -I -B
.claude/hooks/history_weeks.py origin/main` (none of the four in CI), as
`mark-ready.sh` runs them; skip `make check` and the coverage (`make
conform` finds no sign-in change and runs nothing). A docs PR that
touches a `full` file gets the full checks.

## After a workflow run

A slice or a fix is built by the `brief-to-pr` workflow
(`.claude/workflows/brief-to-pr.js`; docs/PROCESS.md, "The workflow"),
which the planner starts from slice-brief or fix-brief, step 5. The
run does this skill's step 1 for a `.hc` scenario, steps 2 and 3,
step 4's re-check and second code review (what they find it leaves
unfixed, in `left`), and, when a fix of the reviews' findings committed
after the checks and `left` is empty, a final check (`make check`, and
`rebase.py --dry-run yes`, or `fold.py rehearse` for a claim it
refuses, for the fold and `go test` on each commit), in agents. It
pushes nothing, rebases nothing and opens no PR. When it returns `built`,
the session that started it hands off at once, whatever its context (below),
and a fresh session does the rest,
without stopping and without asking whether to go on: the pr-ready
tail run in the session that built ran at 250k tokens and more
(2026-12-20).

After the run, the main thread makes no fix itself, except a brief
change (item 8; the builder never changes the brief) and the rearranging
of commits the fold asks for. Every other fix goes to one `builder`
agent at a time (a fix round), with model `opus`, or `sonnet` when every
finding it gets would change only tests or docs (as the run picks its
fixer's), and briefed as that fixer is: the worktree, the brief, the
findings verbatim, step 3 to follow (it reads "3. Fixes" in this file),
what the run's `fixes` already handled and how many of the 5 nits they
used, and, in place of builder.md's "The end", to return only what is
listed below. The run's fixer was the PR's one fix round of the reviews'
findings: what a review finds after it (the run's `left`, a review run
again or for the first time, the checklist pass read by hand, item 3,
the stale guide claims, step 0, item 2) is triaged straight into the PR
as step 4 says, and only what step 4 names gets a round. A red still
gets the round it needs: the hand check (item 5), an answer that changes
something (item 8), a red `mark-ready.sh`, conform or coverage run, or a
commit that fails `go test` at the fold and that rearranging commits
does not mend (item 6), a `red` run whose cause is in the branch, a
failed CI check (step 5), or the fixes of what the last re-check found (item
4). After the run
there is one re-check at most, step 4's last (item 4): what it finds is
settled as step 4 says, and the fixes get one round, with
`mark-ready.sh` and no re-check. The agent returns `head`,
`nontest_changed`, each finding as fixed (with its commits), deferred or
dropped (each with its why), and its questions; the main thread takes
back only that, and starts that one re-check in another agent as item 4
says. The fold (`rebase.py`, `fix_lane.py move`), `mark-ready.sh`, the
description and the PR stay in the main thread.

When the run returns `built`, its session writes the returned object to
`$(git -C <worktree> rev-parse --absolute-git-dir)/pr-ready-run.json`
and hands off (`handoff`) at once. A `red`, `stopped` or `args` run
is handled first in the session that started it (below): a run is
resumed with `resumeFromRunId` only in its own session. The file is
outside the
tree, the file stays out of `git status`, of a `git add -A` and of
`make worktree-done`'s check for leftover files, and it goes with the
worktree. The next session reads that file in place of the run's
return, deletes it, and goes on from where it says. In that session,
before each fix round and before the fold, look at the main context:
past about 150k tokens, hand off again, first writing to the same file
the run's object with what this session did since (each round's
return, the triage, the user's answers, your own answers to the routine
questions, each with the other option and why, and where to go on: an
item of `built`, or a step, such as step 5's CI watch on PR #n, which
the next session starts again).

What the run returned says where to start:

- **`status` `built`.** In this order:
  1. Read the branch's changed paths once for a protected one
     (slice-brief, step 5, the hook's bullet), before any change of
     your own. One found: stop and tell the user.
  2. Step 0. The NOTES.md Tracker and the PLAN row are the builder's
     (the brief's `notes` and `plan` items), so the run's reviews read
     them; add neither now unless the checklist pass found one
     missing. The guide claims include the run's `build.stale_claims`;
     a claim fixed now (in a fix round) is a change made after the
     reviews (step 4).
  3. The reviews, from the run's `reviews`. The first reviews read
     the commit the checks ran on: compare each one's `head` with
     `checks.head`, and its `shortstat` with `git -C <worktree> diff
     --no-renames --shortstat main...<that head>`; the re-check and
     the second code review read a later commit, the `head` of the
     fix before each (`fixes`). One that differs read another
     checkout (step 2's last paragraph) and is run again. So is each
     name in `not_run`: a review as step 2 says, the re-check and the
     second code review as step 4 says (a re-check run again here is
     the run's own, its findings triaged with `left` below; it does
     not use up item 4's), and the checklist pass by
     reading each item `check_brief.py --json` prints against the
     branch yourself (its evidence found or missing, the by-hand
     items listed), and the hand check after the fixes by `make
     handcheck` (step 1) when a `.hc` file changed since
     `checks.head`. The run's `handcheck`, when there is one, is that
     hand check, run on its `head`: the last fix's. A `final check`
     in `not_run` (the run skipped it because `left` holds findings,
     its agent did not return, or the fold was refused or ran out of
     time, which `final_check` then shows) is covered by item 6's fold
     and `mark-ready.sh`, after the fixes. When the run skipped it, or
     the refusal was a dirty tree, first see what `git status` lists,
     before any fix round: a file a fixer forgot to commit is
     committed, anything else goes to the user.
     Findings are triaged and fixed as step 3 says.
     A code review whose findings say the skill came back with no
     report twice is a tooling hit for `docs/TOOLING.md`, under its
     rules.
     The run's `left` (the re-check's and the second code review's
     findings) is triaged now, with any finding above, as step 4
     says: the run's fixer was the one round of the reviews'
     findings. Match each against the run's `fixes` first: a finding
     their fixer already fixed, deferred or dropped is not triaged
     again, and fixed nits count against the 5.
     The spec review runs now, when the run had none, if the branch's
     changed paths match the review table's Spec column or any commit
     of the run changed NOTES.md (the first run's fixer reworded an
     answer). A missing draft description is no gap: the run's
     reviews read the diff only, and step 5's last read covers the
     description.
     Then sort `questions` (item 8) and settle the routine ones now, so
     that the re-check, the hand check and the fold cover what they
     change. A routine one that a later round returns is settled then.
  4. The one re-check after the run (step 4's last), in one agent, of
     every non-test change no review of the run looked at: the entry of
     `fixes` named `fix final check` when its `nontest_changed` is true,
     and each fix round since (item 3's, the routine answers' among
     them) whose `nontest_changed` is true. Its findings are settled as
     step 4 says, and what is fixed then gets no re-check. When nothing
     needs it here, the first later non-test change (such as item 5's or
     item 6's round, an answer in item 8, or a CI fix in step 5) gets
     it; once it has run, a non-test change gets `mark-ready.sh` and a
     line in Reviews only.
  5. The hand check the run could not do (step 1), which for a
     workflow-built branch comes after the reviews: a change with no
     `.hc` scenario is tried against a local aprond, and each id in
     `by_hand` is done now if the session can do it; what still needs
     the user's eyes becomes a `- [ ]` box in the description. A
     `skipped: handcheck/<file>` step in the run's `checks` is a
     scenario nothing played: play it (`make handcheck
     HC=handcheck/<file>`) once its item is built, here or after an
     answer (item 8); while the item stays undone, name the scenario
     under Deferred with the item's question.
  6. Step 4 from the setup of `make try` (UI changes; the main thread
     writes and commits it, since it is no fix), then "Fold and rebase":
     `rebase.py`, a fix's `fix_lane.py move`, `mark-ready.sh`, then the
     agent for `make conform` and the coverage. The run's
     checks are not the record: `mark-ready.sh` is. The push
     `rebase.py --pushed-brief yes` prints for a slice's claim
     runs without asking only when docs/PROCESS.md ("Rebasing a branch")
     calls the rebase clean, as step 4 says.
  7. Step 5. Reviews is written from the run's `reviews` and `fixes`
     (which row, each finding and what was done, the nit counts),
     Deferred from the fixes' `deferred` and from the `questions` that
     wait for the user. The files changed that the brief expected to
     stay unchanged (step 5's What this PR does) are in the `summary` of
     `build` and of each fix: they are no question.
  8. **The user's questions decide how the PR opens.** Sort `questions`
     by docs/PROCESS.md, "Who decides". A routine one you answer, before
     item 4: the run's interim answer, unless you have a better one,
     which is a fix round. A part the brief's Stop and ask left undone
     is built in one too. Each goes under Decided for you, and its NOTES
     or BACKLOG record is brought in line with the answer (an entry for
     a part that is now built goes). A routine answer that changes the
     brief is a brief change made before the fold: slice-brief's replay
     onto the brief's commits ("To change the brief later"), before the
     round that builds it. With none left: ready (`gh pr create`; a
     slice's draft claim, `gh pr edit` and `gh pr ready`, after step 5's
     push and wait). With any that is the user's: a draft (`gh pr create
     --draft` with the title and the body file; a slice's claim stays a
     draft, `gh pr edit` only), and the questions go to the user at
     once, each with its interim answer and where it is recorded
     (AskUserQuestion). An answer that changes something is a new commit
     (with item 4's re-check only if it changes non-test code and that
     re-check has not run yet), then `mark-ready.sh` again and a line in
     Reviews. A user's answer that changes the brief changes it in a
     commit of its own at the branch's tip, checked with `check_brief.py
     --staged`, before the commit that builds it: the branch is pushed,
     so slice-brief's replay of the later commits is not used, and a
     fix's test, already moved, changes with the code. When every
     question is answered, the push and the wait of step 5, then `gh pr
     ready`. Then the watch, as step 5 says, and `handoff` after the
     merge.
- **`status` `red`** (the checks, or the final check after the
  review fixes, were red after one fix round; or the hand check after
  the fixes was red) or
  **`stopped`** (an agent did not return, or the builder could build
  nothing): the branch is as the agents left it, with nothing pushed.
  Tell the user the `stage` and the `reason`. If the cause is in the
  branch, fix it (a fix round) and go on by hand from that step of
  this skill; if an agent died, start the run again with the Workflow tool's
  `resumeFromRunId`, which reuses what finished. A `red` at stage
  `final check` comes after the reviews and their fixes: fix the red
  (a fix round, under step 3; a layout or fold problem the fixer left is the
  rearranging of commits step 4's `rebase.py` asks for), then go on
  as for `built` from item 1, running yourself the hand check after
  the fixes that the run skipped (item 3's `make handcheck`, when a
  `.hc` file changed since `checks.head`). A `red` at stage
  `handcheck` comes after them too: fix the red (a fix round), run
  `make handcheck` again, then go on as for `built` from item 1,
  `left` and `not_run` included. A stop whose cause
  is the workflow's own tooling goes to `docs/TOOLING.md` as any
  tooling problem does (handoff, step 4), and the slice PR's Reviews
  names it.
- **`status` `args`**: no agent ran; `reason` names the argument.
  Correct it and start again.

## 1. Hand check (code PRs)

Every rex pane of this step goes in the branch's own window,
`hc-<slug>` (its name: handcheck/README.md, "What a run starts
from"; a run prints it at the end): `make handcheck`, run in the
branch's worktree, uses it on its own, and a by-hand check makes it
(`rex window new <label> --focus=false`, so it doesn't take the rex
app's focus) when it is not there yet. Never use another session's
window, `handcheck` included. At the end of the step, once its panes
are read, close it with `make handcheck-close` in the worktree: it
closes every pane in it, which stops its aprond, and removes its run
folder with the server log (`rex window close` alone leaves the
programs running).

- UI change: the PR's `handcheck/*.hc` scenario must exist and pass with
  `make handcheck` (aprond at the commit in `handcheck/handcheck.conf`).
  Run it in an agent (model `sonnet`) that returns the pass count and
  any failing check with its screen, not the whole log. Then check by
  hand anything the scenario can't drive, and say what you saw. Skip the run
  only when the prompt names a passing report of this PR's scenario and
  the commit it ran on, that commit is `HEAD`, and the tree is clean;
  name the report in the PR.
- Other code: run the change against a local aprond from
  `../apron-server-go`, at the commit in `handcheck/handcheck.conf` (v11),
  or at `3312b89`, its last v10 commit, for v10 behavior; in a rex pane if
  you have rex. Exercise what the change adds and note what was found.

## 2. Checks and reviews, in parallel

First draft the PR description (step 5) in the scratchpad: the code
and security reviews read it. Then launch the ones the review table
calls for in one message, in the background (docs and records: the
checks and the private-data pass, 5 below). Brief each agent with the
review target (`main...HEAD` in this worktree, with its path), what the
change is for, and how the code is used (who calls it, what it prints or
draws), not only what is out of scope; and the code and security
reviews with the draft description's path.

1. **Checks** (general-purpose agent, model `sonnet`): `make check`, then on
   a Mac `GOOS=linux go vet ./...`, `make conform`, and
   `go test -cover ./...` (on the docs fast path, its commands
   instead), each to its end whatever the one before did. The agent
   is launched in the background with the others, but inside it every
   command runs in the foreground, one after the other: no
   `run_in_background`, no `&`, the longest Bash timeout (10
   minutes). A command the harness moves to the background on its
   own (a call that runs past about 3 minutes) is waited for until it
   exits, never run again, and nothing runs beside it; nothing of the
   agent's is still running when it returns, and it returns once
   (step 4's `mark-ready.sh` runs the tests in the same worktree, and
   a second report would come on the same HEAD). Return: pass/fail
   per step, the first failure's output trimmed to what matters, each
   conform mode's result line (`13 pass, 0 fail, …`), every line
   `go test -cover` printed, verbatim and in its order (no table made
   from them), and the HEAD it ran on (step 4 compares it).
2. **Code review** (general-purpose agent): first run `git -C <worktree>
   rev-parse HEAD` and `git -C <worktree> diff --no-renames --shortstat
   main...HEAD`, and keep both lines. Then invoke the `code-review`
   skill at the table's level, with `--include-nits
   --include-pre-existing` (without them the skill leaves out the nits
   and the bugs that become fix PRs), and with
   the worktree's absolute path as its target: "review `main...HEAD`
   in <worktree>, running every git command as `git -C <worktree>
   ...`, and print both lines before the findings". The skill takes
   its target from its arguments, not from the agent's brief: given
   none, it reads the agent's working directory, often the main
   checkout, whose diff is empty. The skill may run its review in
   another agent: the agent waits for its result, and never answers
   "no findings" because nothing came back yet. A line missing from
   the result is not an empty one: the agent looks for it in the
   skill's earlier output, and never runs the review again for it
   (except for a result with no report, below). When the skill runs
   its review forked, the fork ends with its findings list, prints
   the two lines only some of the time, and can't be asked for them
   again, so a line the skill did print is compared with the agent's,
   and a missing one is checked through the findings.
   An empty shortstat output is an empty line, not a missing one.
   Before the rules below, a finished result with no report (both
   lines still missing after that, and no findings) gets the skill
   invoked once more with the same arguments, as part of the same
   pass; a second result with no report goes on to them. If either
   line is still missing, the line the skill did print (if any)
   matches the agent's, at least one finding names a file and line
   in the worktree's `main...HEAD` diff (what ties the review to this
   branch), and each of the others names a file and a line that exist
   in the worktree at HEAD or lie in that diff (a stale comment
   elsewhere is a valid finding, and so is one on a line the branch
   deleted), the agent gives its own two lines in place of the
   skill's, keeps the findings, and says so: its lines then count as
   the skill's. Otherwise the lines count as differing. If a line is
   empty or differs
   from the agent's, the agent reviews `main...HEAD` in the worktree
   itself, at the table's level, with the claims list below and
   docs/review/STANDARDS.md, says so, and does not invoke the skill
   again (beyond the one more try of a result with no report). The
   findings start with where they came from: the skill's first try,
   its second, or the agent's own review, and for its own, why.
   Return the findings verbatim. Then, apart from the skill (a
   path in the skill's arguments becomes its review target), the agent
   reads the draft description as an outsider and flags any internal
   label or unexplained term above "How it was tested", returned after
   the findings. Tell the skill, for docs, prompts and skills, to
   check each list and each general claim against the real set it
   covers: a list in a rule or doc (kinds, prefixes, paths, commands)
   against what the repo uses (grep for each), or worded as examples
   ("e.g."); a kind added to one rule against every other rule that
   lists kinds (grep for the kinds it names); each "each", "every",
   "all", "only" or "never" claim against every item it covers; a
   command or template in a skill or prompt naming each case it serves
   (a branch-name template names every branch kind it is used for, not
   only one); a user-guide sentence about a behavior holding in every
   case, or naming the exception. And that each allow-list entry or
   exception the PR adds is named where its rule is stated (the
   docstring, the table that lists the others). This list's home
   is here; tools-session step 4b restates it for the session that
   writes the change. Pass it to the skill with no path or
   branch name in it but the worktree's in its target: the skill takes
   any path as its review target. For a tooling PR that changes
   CLAUDE.md's Security rules, `.claude/settings.json`,
   `.claude/hooks/`, `.claude/agents/`, `.github/`, or anything that
   handles tokens, runs a PR's code or publishes (the review table),
   tell the skill to review against the Security rules in CLAUDE.md
   too, and to check the diff for private data (the list in 5,
   below): that PR has no security review of its own.
3. **Security review**, when the table calls for it
   (`security-reviewer` agent; not the built-in
   `security-review` skill, which reads the diff from the main
   checkout): review `main...HEAD` in the worktree, with its path,
   against the Security rules in CLAUDE.md, and the draft description
   for anything private (docs/PROCESS.md, "Nothing private"). Return
   its report, with the HEAD and the `--shortstat` line it reviewed.
4. **Spec review** (`spec-architect` agent), when the table calls for it:
   review the branch against `protocol/PROTOCOL.md` and the NOTES.md
   Tracker. Return must-fix and should-fix findings with § refs.
5. **Private-data pass**, for the docs rows and the standalone mockup
   (the table's Security column): one agent (general-purpose, model
   `sonnet`) reads `main...HEAD` in the worktree, with its path, only
   for (1) private data: tokens, credentials, private server
   addresses, hostnames, machine names, session ids, claude.ai URLs,
   email addresses; and (2) security claims that are wrong against
   CLAUDE.md's Security rules. It returns its findings or "none",
   with the HEAD it read. It is not a code review: no nits, no style.
   A finding is fixed before the PR opens.

Tell each review (2–4) to read `docs/review/STANDARDS.md` first and
cite the rule a finding breaks, and to give, before its findings, the HEAD it
reviewed (`git -C <worktree> rev-parse HEAD`) and the line `git -C
<worktree> diff --no-renames --shortstat main...HEAD` printed; for the
code review, the skill's own (tell it to print both), not the agent's,
unless the agent reviewed the worktree itself or, a line of the
skill's missing, kept its findings under the exception in 2, above.
Before
you take its findings, compare both with your own: a review whose line
is empty or differs read another checkout (the built-in skills fill
their diff from the agent's working directory, often the main
checkout), so run it again, never count it as "no findings".

While they run, fill in what the draft still lacks.

## 3. Fixes

One review pass per branch and one fix round of its findings: after
the fixes, only what the review table's last column names looks
again, and what it finds is triaged into the PR, with a round only
for what step 4 names. Triage each finding
by its kind (bug,
gap, records, test, nit) and impact, not by the reviewer's label.
This step is the rules' one home; docs/PROCESS.md, "Triage", says why
they are what they are, and other guides point here:

- Fix: a bug a user can meet in lines the branch changed (one in
  lines it didn't change, even one only the branch's new code
  reaches: the next bullet; a "nit" that is really one of the kinds
  in this list is fixed as one, such as a wait that never ends, or a
  silent no-op after a side effect); anything that
  reaches the wrong account, server or data; security; a spec rule;
  the user guide; a guide claim the branch made false (STANDARDS.md,
  Docs). Each as a
  fixup commit (`git commit --fixup=<sha>`) aimed at the newest commit
  that last changed any of its lines: for each hunk, the first commit
  `git log -L<start>,<end>:<file> <base>..HEAD` lists (a `fixup! X`
  counts as X), with `<start>` and `<end>` the hunk's lines as
  numbered at HEAD, one line wider on each side (so an insertion has a
  range, and a change next to a later commit's counts), and `<base>`
  the run's `base` or `git merge-base origin/main HEAD`; if no hunk
  lists a commit, the commit that changed the behavior. A fixup aimed
  earlier than a later commit that changed its lines conflicts at the
  fold. Split a fix into one fixup per such commit only where each
  part passes `go test` on the commit it folds into (a docs hunk apart
  from its code). Two exceptions: on a fix branch, a change to the
  reproducing test goes to the fix commit (in a batch, that bug's),
  never the brief commit; a
  slice's PLAN change goes to the commit that set its row to `in
  review`, unless a later commit changed that line. Each fix
  testing each unchanged case it newly reaches (STANDARDS.md, Tests),
  and each bug fix starting with a failing test. On a branch already pushed (a draft
  PR's, or a claim's), a fix to a pushed commit is a plain commit with
  a Conventional Commits subject instead: a `--fixup` of a pushed
  commit can't be folded and would reach `main` as `fixup! ...`.
- In a product PR, a found bug in lines the branch didn't change is
  deferred by default as the "Everything else" bullet below says (a Bugs
  entry for a later fix session, a §9.10 row, or under "Servers without
  `rooms`"), whether `main` can already reach it or only the branch's
  new code does (a gap on `main` the new code exposes, as the store gaps
  the reaction write met in #535). Only when the slice's or fix's main
  path meets it (what its brief sets out to do fails, not an edge of it;
  a PR with no brief always defers) is there a choice: fix here, or
  defer. A workflow's fixer defers it with its entry and returns it in
  `questions`. The planner has it fixed here when the fix is small
  (here: within one function, with no new state, wait or limit), else
  asks the user, as the questions bullet below says. One fixed here is
  fixed as the Fix bullet says, with no brief commit, and its entry
  goes. A bug in lines the branch changed is the branch's, whatever its
  brief's scope. A deferred one is instead fixed when its fix is a
  one-line change: that one is a commit of its own (a fixup has no
  commit to aim at), with its failing test first, named in Reviews.
  Apart from the main-path choice, don't offer to fold it into this PR,
  and add no brief commit for it; if the user asks for the fold anyway,
  say once what it costs (docs/PROCESS.md, "Triage"), and a fold they
  still want changes the brief as fix-brief says. A tooling PR's found
  bug: the tooling bullet below.
- Nits (the last re-check's apart: step 4): fix at most 5, about 15
  minutes, in a batch, no failing-first
  test each; **drop** the rest. Only a finding the reviewer called
  minor (nit, minor, low, style, cosmetic, trivial) is dropped, never
  a known gap (DESIGN §9.10); one
  rated higher that you judge a nit is fixed or deferred, with its why.
  A nit is fixed in the PR or dropped, and nothing more is recorded:
  no nits file under `docs/review/nits/`, no new pattern file, no
  pattern decision (those files are an archive since 2026-12-14).
  The Reviews `Nits:` line (step 5) counts the fixed and the dropped.
  `docs/review/STANDARDS.md` stays, and the reviews still cite it.
- Everything else in a product PR is **deferred**, with a one-line
  why. A known gap (below) still gets its §9.10 row, and a bug only
  a server without `rooms` meets its entry there. Of the other low
  bugs, two are not filed, and Reviews gives the why instead, as for
  a finding not fixed: one that ordinary use with a server that
  follows the spec can't reach (a narrow race, a count far past real
  use, input typed on purpose to break it); and, in a fix PR, each
  one past the first, or on lines the PR didn't change (the BACKLOG
  Bugs intro). Each other deferred
  bug becomes a BACKLOG entry, a new file, in this PR's docs commit:
  under Bugs, a small fix/ PR candidate (its Kind line and fields: the
  BACKLOG intro); a finding docs/DESIGN.md §9.10 makes a known gap,
  whatever its label, gets a row there instead, in that commit; and
  one that only a server without `rooms` meets goes under BACKLOG's
  "Servers without `rooms`" (support kept for later; its intro says
  which bugs stay under Bugs).
- In a tooling PR, an edge case the review finds is fixed in this PR
  or dropped, with a one-line why in Reviews. It becomes a
  `docs/TOOLING.md` entry only if a real run or PR ran into it (that
  file's rules).
- A question the brief doesn't settle: take the simplest interim answer,
  record it (NOTES entry and Tracker row, a new entry's number from
  `python3 -I -B .claude/scripts/notes_numbers.py next`; or a BACKLOG
  item with its Kind line and fields), and settle it once, before the PR
  opens: a routine one is the planner's, listed under Decided for you;
  one that docs/PROCESS.md, "Who decides", gives to the user is asked,
  after a workflow run with the PR a draft until it is answered ("After
  a workflow run", item 8). An agent never decides one: it returns it.
- A finding not fixed and not deferred (not a bug): write down why.
- A finding on the draft description: fix it in the draft. It is not
  a commit or a nit, and the re-check doesn't look at it
  (step 5's last read does).

## 4. Re-check and fold

- A product PR (the review table) in which a fix changed non-test code:
  a re-check of the fixup commits only (general-purpose agent), since
  fixes can add bugs, then a second code review of the final diff
  (`main...HEAD`, as step 2.2, one pass). A PR gets one fix round of its
  reviews' findings, and it came before these two: what they find is
  triaged straight into the PR, with no further round for what step 3's
  Fix list doesn't name. A finding a user can meet in lines the branch
  changed (one in lines it didn't change is deferred, or asked about, as
  step 3 says), or any other kind that list fixes (security, the wrong
  account, server or data, a spec rule, the user guide, a guide claim
  the branch made false), is fixed (all of them in one round, as more
  fixups; plain commits on a pushed branch, as in step 3); anything else
  is dropped with its why in Reviews, or deferred as step 3 says (a
  BACKLOG entry). That round reruns the checks and gets a re-check only
  if it changes non-test code. That re-check is the last (after a
  workflow run, the only one: "After a workflow run", item 4), and you
  settle its findings, asking only as below. Fixed, in one round: each
  finding, low ones and nits included (these don't count against step
  3's 5), that is confirmed (a test shows it, or you traced it in the
  code), small, and either in lines the branch changed or of a kind that
  step 3's Fix list names. Small means that the fix is a guide's text,
  or stays in functions the branch already changed, adds no state, wait
  or limit, and changes nothing a brief decided. The user is asked, in
  one question for all of them (AskUserQuestion; fix, defer or drop,
  with your pick), about each finding that step 3's Fix list names and
  this round doesn't fix, because its fix is not small or it is not
  confirmed, and each one in another case of docs/PROCESS.md, "Who
  decides". The rest is deferred or dropped by step 3's rules.
  What is fixed gets no review, only `mark-ready.sh` and a line in
  Reviews: there is no third review. A product PR whose fixes changed
  only tests or docs gets neither.
- Tooling, mockup and Go-bump PRs get no re-check and no second
  review: `mark-ready.sh` (below) runs `make check` on the fixes.
- A change made after the reviews (any kind of PR) gets no review of
  its own: it reruns `make check` (`mark-ready.sh`), and in a product
  PR the re-check above if it changes non-test code and that last
  re-check has not run yet.
- HISTORY.md, for a product PR and for a change in README.md or the
  user guide (docs/GUIDE.md, docs/COMMANDS.md, docs/CONFIGURATION.md)
  to how a command, flag or file is used: read the rules in the comment
  at the top of HISTORY.md and decide from the branch's diff whether the
  change goes in. Don't edit the file: the nightly job adds the entry
  after the merge. The PR description proposes it, in a paragraph of its
  own after the line on whether the app changes: `HISTORY.md:`, then the
  entry as those rules word it, starting with its kind
  (`HISTORY.md: **Fixed:** ...`), on one unwrapped line, without a link.
  A PR with two separate changes proposes two, a paragraph each. Write
  it for this PR's change alone, even when the week has an entry for the
  same feature: the job joins them. When nothing goes in, the line is
  `HISTORY.md: no entry` and why (tests only, a bug that never reached
  main).
- A PR that changes what the UI shows: settle the setup that `make try
  PR=<n>` starts from (handcheck/README.md, "Trying a pull request
  yourself"), and play the rows of the description's try block (step 5)
  from there. `make handcheck HC=handcheck/try.hc` leaves the app at the
  setup's end, in the branch's `hc-<slug>` window: press each row's keys
  there (`rex send`, `send-key` and `capture` with `-b <the app's block>`:
  without it they act on your own pane), copy what the screen shows into
  the table, then `make handcheck-close`. (A row that uses the files
  `make try` makes is played in the try tab, step 5.)
  When the change doesn't show within five rows,
  write a setup that gets there, `handcheck/try-<slug>.hc`, play the rows
  from it in the same way, and commit it as a fixup of the UI change's
  commit (a plain commit when that one is pushed), so that the command
  works for anyone who reads the open PR. When no setup can show it (it
  needs someone else to act while you watch), step 5 says what the
  description has instead.
- Fold and rebase with `.claude/scripts/rebase.py` (docs/PROCESS.md,
  "Rebasing a branch"): it folds the fixups, rebases onto `origin/main`,
  checks each file's changes and runs `go test` on every commit (only
  the tests of docs on a docs-only one before the last), and
  moves the branch only when all of that passes. Resolve a conflict with
  the commands it prints as `by_hand` (the same section, its item on a
  conflict), and look at each `changed` file; ask the user when a
  resolution isn't plain. It refuses a branch already pushed (a draft
  PR's, or a tooling or docs branch pushed as its claim), except a
  slice claimed as a draft PR, pushed without `-u`, whose origin holds
  only the claim (PLAN, BACKLOG and brief edits): that one takes
  `--pushed-brief yes` and its printed push, run without asking when
  the rebase is clean and on the user's go otherwise (docs/PROCESS.md,
  "Rebasing a branch", says what clean means). Any other pushed
  branch: fold only its unpushed commits (`git rebase --autosquash
  origin/<branch>` after a `git fetch origin`; a slice's claim has no
  `@{u}`), for a slice once `fold.py rehearse` from the same base (its
  usage text; `--deadline 3600`), which tests each commit, gives
  verdict `ok`, and merge main in only if it conflicts (no CI runs on
  a PR that does; one that is only behind waits for its turn:
  CONTRIBUTING.md, "Pull requests and CI"). It conflicts when `git
  merge-tree --write-tree HEAD origin/main` says so; `git log --format=%s
  origin/main..HEAD` then shows no `fixup!` or `amend!` subject. The checks
  agent of step 2.1 does not run again: `mark-ready.sh` (below) repeats all
  its checks but `make conform` and `go test -cover ./...`. For a UI change
  whose fixes changed code, run the hand check (step 1) again, before the PR
  opens.
- A fix-lane branch (its brief, `docs/briefs/fix-<slug>.md`, says
  `Kind: fix`): its brief commit still holds the red reproducing test,
  so that commit fails `go test` (`rebase.py` expects it, and checks
  the test is still red there). After `rebase.py` and before
  `mark-ready.sh`, move the test into the fix's commit: `python3 -I
  -B .claude/scripts/fix_lane.py move --worktree <worktree> --base
  <onto> --brief-commit <brief_commit> --brief
  docs/briefs/fix-<slug>.md`, with the `onto` and `brief_commit` of
  `rebase.py`'s JSON. Every commit then passes `go test`, and HEAD's
  tree does not change. It prints "nothing to move" when the test has
  moved already. In a batch (one brief, one fix commit per bug:
  fix-brief, step 4) the same command moves each bug's tests into the
  commit that removes its BACKLOG entry, and `rebase.py` has tested
  the commits as they are after that move. A `fail` that says `bug
  <n>: no commit ...` or `bugs <n> and <m>: commit ...` means a fix
  commit doesn't remove its own entry, and only its own. One that says
  BACKLOG `has no entry` after a rebase means main closed or renamed
  it: correct the title in the brief, or take the bug out of the brief
  and drop its commit (docs/PROCESS.md, "Rebasing a branch", has how a
  brief changes); ask the user when it isn't plain.
- On the result, with a clean tree, run `.claude/hooks/mark-ready.sh`
  in the worktree. It runs `make check` and, on a Mac, `GOOS=linux go
  vet ./...` (on a docs-only branch, the docs fast path instead), on
  both paths the check that added `.md` lines fit in 80 columns and
  the check that no commit message of the branch carries a session
  link or a Claude co-author line (`commit_trailers.py`: a
  `Claude-Session` trailer, a claude.ai session link or a
  `Co-Authored-By` line naming Claude, which the user's instructions
  forbid), and the check that no NOTES.md number the branch adds is
  taken on main or in a ready PR, or stands on two entries
  (`notes_numbers.py check`), and
  records the commit. A number it refuses is renamed, to the one
  `notes_numbers.py next` prints, wherever the branch added it (entry,
  Tracker row, tests, comments, docs; in a brief, a brief change:
  docs/PROCESS.md, "Rebasing a branch"); a clash it names with a draft
  PR needs nothing yet (step 5 checks again before `gh pr ready`). A
  commit `commit_trailers.py` names is reworded
  before the push, with an `amend!` commit that needs no editor (`git
  commit --allow-empty -m 'amend! <subject>' -m '<new message>'`),
  folded by `rebase.py` on an unpushed branch, or by `git rebase
  --autosquash origin/<branch>` on a pushed one (as "Fold and rebase" says); a
  commit already pushed: ask the user. A red `make check` ends with
  the path of its kept log, then the failed tests' lines or a line
  saying it found none: quote the path and those lines when you report
  it.
  Once it passes, one agent (model `sonnet`) runs the two it doesn't,
  `make conform` and `go test -cover ./...`, under step 2.1's rules,
  whose sentences its brief copies word for word (it never sees this
  skill): each command in the foreground with the longest timeout, one
  moved to the background waited for and never run again, nothing
  still running when it returns. It returns each conform mode's
  result line and every line `go test -cover` printed, verbatim: the
  PR gives those from this run, after the fixes, not from step 2.1's.
  It runs after the hook, not beside it, so two test runs don't compete
  in one worktree. It doesn't run when HEAD is still the commit step
  2.1 checked (nothing fixed, folded or rebased): the PR gives step
  2.1's results. Nor on the docs fast path, where `make conform` runs
  nothing and coverage is skipped (the review table). The PR waits for the
  agent to come back green, as it waits for the hook: the hook's record
  doesn't cover these two. A failure in either is fixed
  as in step 3 (a fixup, folded again; on a pushed branch, a plain
  commit) and gets a line in Reviews (and, in a product PR, the
  re-check above if it changes non-test code and that last re-check
  has not run yet); for a UI change whose
  fix changed code,
  the hand check (step 1) runs again; then `mark-ready.sh` and the
  agent run again on the new HEAD. The hook refuses `gh pr create` and
  `gh pr ready` for a commit without that record; run them as
  `cd <worktree> && gh pr ...` so it checks the right worktree.

## 5. The PR

- Description, in order:
  - written for a reviewer who has none of the project's history: the
    parts before "How it was tested" use no internal labels
    (T-numbers, pattern slugs, "nit", "sighting", "sweep", ledger ids,
    increment codes without their name); those go in the detail below;
  - **Why**: what was wrong or missing, in a few plain sentences;
  - **What this PR does**: one bullet per change, each saying what
    it's for; for a branch built from a brief, also each changed file
    that the brief's Code section expected to stay unchanged, with its
    why, which the user is told too when the PR opens (the builder
    lists them at its end; compare the branch's changed paths with the
    Code section, since a list can miss one);
  - **Decided for you**: each choice the planner made that a user would
    notice (docs/PROCESS.md, "Who decides"), a line each: what was
    chosen, the other option, and why, in plain words. They come from
    the brief's decisions, table cells and F items marked `(planner,
    <date>)`, the run's questions the planner answered, and the last
    re-check's findings left unfixed. A choice no user would notice is
    left out. "None" when there are none; a PR with no brief in which
    the planner decided no such choice leaves the part out;
  - **Not done here**: anything the PR queues for later, deferred
    findings included, in plain words, a line each (leave it out when
    there's none); each deferred finding still gets its full entry
    under Deferred;
  - one line on whether the app changes (and what you'll notice), or
    "Nothing changes in the app"; then, for a PR step 4's HISTORY.md
    item covers (a product PR, a README or user guide change to how
    something is used), its `HISTORY.md:` line or lines;
  - **How it was tested**: first a one-line plain summary ("All checks
    pass"), then the detail: each conform mode's result line
    (`13 pass, 0 fail, …`), the coverage lines as the agent returned
    them, the hand check;
  - what to try by hand: for a PR that changes what the UI shows, first
    the try block ("The try block", below), then its
    `handcheck/*.hc` scenario, with one `check` per thing to
    verify, run with `make handcheck PR=<n>`, and what to look at in the
    report; `- [ ]` boxes for what still needs eyes (a layout on the
    phone) and for what a scenario can't drive (`tail`, `login`);
  - NOTES.md changes;
  - §12 criteria and finding IDs closed;
  - **Reviews**: first a one-line plain summary ("Reviews found three
    wording problems, all fixed"), then which row of the review table
    the PR took and the detail, one part per review that ran. Product:
    the code, security (and spec) review findings and what was done
    about each, then, when a fix changed non-test code, the re-check
    and the second code review. Tooling: the one code review's findings and
    what was done about each (fixed, or dropped with its why), and
    whether the Security rules and the private-data check were added to
    it. Docs and records: the one line "No review: docs and records",
    and one line for the private-data pass ("Private-data pass:
    none", or what it found and what was done). Any other row (docs
    that change a NOTES.md answer, a mockup, a Go version bump): the
    reviews that ran, the same way, with the private-data pass's line
    where the row has one. Then, when a review ran,
    one line `Nits: 3 fixed, 2 dropped`, or `Nits: none`;
  - **Deferred**: each finding deferred (a product PR's; a tooling
    PR's findings are fixed or dropped): its id, kind, a line on its impact,
    why it waits, and where it went (the BACKLOG line, or "a known gap
    in DESIGN 9.10" and the row's first words); and each question that
    waits for the user, with its interim answer and its record (one the
    planner settled is under Decided for you). "None" when there are
    none.
- Each item above is a `## ` heading, named as written (`## Why`, `##
  What this PR does`, ..., `## Deferred`), except the line on whether
  the app changes and the `HISTORY.md:` lines, plain paragraphs after
  What this PR does, with a blank line between them. `/maintain` reads
  `## Deferred`, and the user reads `## Decided for you` before the
  merge.
- **The try block**, the same in the description and in the message that
  says the PR is ready, has four parts and nothing else
  (except when no setup can show the change: the last point below):

  ````markdown
  You can send several files in one message.

  ```sh
  make try PR=816
  ```

  | Press | You should see |
  |---|---|
  | Drop both files of the folder `make try` printed on the tab | `attach notes.txt (32 B)? y/N` at the bottom |
  | **`y`** | **a row each for `picture.png` and `notes.txt`, above the input** |
  | `look at these`, `Enter` | one message with your text and both files |

  To close it: `make try-close PR=816`
  ````

  - The first line says what changed, as the user sees it.
  - The table has at most 5 rows, one step in each (a key, a typed line
    with its `Enter`, a drop), starting from the screen `make try` leaves.
    The row that shows the change is in bold.
  - `You should see` says what to look for, with any text in it exactly as
    on the screen, copied from a run's screen (step 4's, or the try
    tab's), never from memory or the code.
  - `make try` refuses a PR that adds or changes more than one
    `handcheck/try-*.hc`: then both the command and a line below the block
    name the one to use (`make try PR=<n> HC=handcheck/try-<slug>.hc`,
    run in the PR's worktree).
  - Build, commit and server details, caveats and what the tab can't show
    stay out: they go below the block. So do two lines some blocks need:
    for a PR with a setup of its own, that after the merge the command is
    `make try PR=<n> HC=handcheck/try-<slug>.hc`, run in an up-to-date
    `main` (without `HC=` it would start from `try.hc`); and, in the ready
    message, when a row uses the files, the `Files to send:` path that
    `make try` printed.
  - When no setup can show the change (step 4), the block is the first
    line, which says that too, then `make handcheck PR=<n>` and what to
    look at in its report. It has no `make try`, table or close line, and
    no tab is opened: never steps that prove nothing.
- No session URLs, no claude.ai artifact links, no § in prose.
- Write the description to a file in the scratchpad, never in the
  worktree.
- Before the description goes up (`gh pr create`, or `gh pr edit
  --body-file` for a PR opened as a draft), a last read of the
  finished description (general-purpose agent, model `sonnet`): as an
  outsider, any internal label or unexplained term above "How it was
  tested" (written or changed after step 2, or never reviewed: a docs
  or records PR's); and, anywhere, tokens,
  credentials, private server addresses, hostnames, session ids or
  claude.ai URLs. Fix what it finds in the file. Each later edit of
  the body (preview links, a Reviews line after a records commit or a
  CI fix) gets the same read of the lines it adds.
- Push with `git push -u origin <branch>`, in a command of its own
  (the PR gate runs before any part of a command, so a push in the
  same command has not run yet when it looks), then `gh pr create`
  (or, for a PR opened earlier as a draft, a mockup's or a claim's,
  `gh pr edit --title '<type>(<scope>): <description>' --body-file`
  and `gh pr ready`: a draft's title may be a commit's subject or, on
  one opened with `--fill` alone, the branch name). Before
  `gh pr ready`, wait until `gh pr view --json headRefOid` gives
  HEAD: GitHub can show the old head for a few seconds after the
  push, and the gate checks the head GitHub shows (`until [ "$(gh pr
  view <n> --json headRefOid -q .headRefOid)" = "$(git rev-parse
  HEAD)" ]; do sleep 5; done`); then run `python3 -I -B
  .claude/scripts/notes_numbers.py check` again: a draft may have
  waited since `mark-ready.sh` while another PR took its number (a
  refusal is a rename, as step 4 says). For a mockup
  or Pages PR, add the direct preview links with `gh pr edit`.
- Standalone mockup: open it with `gh pr create --draft`, since its Pages
  preview exists only once the PR does. Add the preview links, then do
  the browser check: open the preview in Chrome, check the console for
  errors, try a key, and click a link inside a framed page. A fix found
  there is a new commit, then
  `mark-ready.sh` again, a line in Reviews, and only then the push and
  the wait of step 5, and `gh pr ready`.
- Give the user the summary at once, with the Decided for you lines in it,
  then watch CI in the background with `gh event listen`. An event is only a
  wake-up, never a result: on each wake, and once when the watch starts, read
  the PR and its checks and decide from that read alone; a failed read means
  wait. `gh pr checks <n> --watch` is not used: started right after `gh pr
  create`, it exits with "no checks reported" before GitHub registers them;
  here, no checks yet means wait. Each workflow (CI, CodeQL, Pages) sends its
  own event, so CI is done only when no check is pending and the two required
  ones (`ci-ok`, `codeql-ok`) have reported. The loop first waits, at most 2
  minutes, until GitHub shows the commit last pushed (`@{u}`), since right
  after a push it still shows the old one's checks for a moment; a later
  commit is another session's update, and counts too. A check that registers
  only after both have finished is not waited for. The loop also ends when the
  PR has a conflict (no CI runs then) or is no longer open. The listener exits
  after one event, so the loop listens again; events before it attaches are
  lost, so `--timeout 10m` reads again at least every 10 minutes (a result can
  come that late). If `gh event listen` is missing or fails (an older gh), the
  loop says so and polls every 5 minutes. The reads in the loop send stderr to
  `/dev/null`: gh prints a 7-line hint there on every `gh pr view` of an open
  PR, and a failed read already means wait. The read of the URL before the
  loop keeps its stderr, the only clue when the PR can't be read at all. Each
  block stands alone (a new Bash call has a new shell): run it in the worktree
  with `<n>` replaced by the PR number.

  ```sh
  git fetch -q origin; n=<n>; ev=com.github.pull_request; head=$(git rev-parse '@{u}')
  until url=$(gh pr view $n --json url -q .url); do sleep 60; done
  i=0; until [ "$(gh pr view $n --json headRefOid -q .headRefOid 2>/dev/null)" = "$head" ] || [ $i -ge 24 ]; do i=$((i+1)); sleep 5; done
  q='length>0 and all(.[];.bucket!="pending") and any(.[];.name=="ci-ok") and any(.[];.name=="codeql-ok")'
  while :; do
    s=$(gh pr view $n --json state,mergeable -q '.state+" "+.mergeable' 2>/dev/null)
    case $s in
      MERGED*|CLOSED*|"OPEN CONFLICTING"*) break ;;
      "OPEN "*) [ "$(gh pr checks $n --json name,bucket -q "$q" 2>/dev/null)" = true ] && break ;;
    esac
    gh event listen --resource "$url" --event $ev.check_suite.status.changed.v1,$ev.state.changed.v1,$ev.head.changed.v1,$ev.merge_conflict.v1 --timeout 10m >/dev/null; r=$?
    [ $r -eq 0 ] || [ $r -eq 8 ] || { echo "gh event listen failed ($r): polling"; sleep 300; }
  done; echo "$s"; gh pr checks $n
  ```

  The first line printed is the PR's state and whether it can merge.
  `OPEN` with a failed check: fix it without being asked (tests, lint,
  vulncheck, CodeQL; after a workflow run, in a fix round: "After a
  workflow run"): a new commit (a failing test first for a
  bug), `make check` again (in a product PR, a re-check of it if it
  changes non-test code and step 4's last re-check has not run yet),
  the Reviews section updated, push, watch
  again; then say what failed and what was done. A job stopped at its
  `timeout-minutes` whose own steps had passed was a hung runner: no
  commit, `gh run rerun <run id>` and watch again. Never dismiss a CodeQL
  alert without asking: dismissing is visible on GitHub. `CONFLICTING`,
  `MERGED` or `CLOSED`: as for the merge watch, below.
- When CI is green and the PR changes what the UI shows, open a tab for
  the user to try it in, unasked, when this session runs in rex and the
  try block has a `make try`: `make try PR=<n>` in the worktree
  (handcheck/README.md, "Trying a pull request yourself"). Play the
  block's rows in it, and correct the block in the description where the
  screen differs. Then run `make try PR=<n>` again, so that the user gets
  the tab as the block expects. When the rows can't start from its screen
  (a PR pushed without step 4's setup), add that setup now, as a change
  made after the reviews (step 4), and watch CI again. If `make try`
  itself fails, say so and go on: it never holds the PR up.
- When CI is green, tell the user the PR is ready (one that changes what the
  UI shows: with the try block of its description, and the tab's name when one
  is open): they accept it by turning on auto-merge, or merge it. Then watch
  for the merge in the background (also when the CI watch ended on a
  conflict). Only the PR that merges next is brought up to date with main
  (CONTRIBUTING.md, "Pull requests and CI", has the rule); `next_pr.py` says
  which that is and what this session does (its docstring lists the words).
  The loop updates the next PR when it is behind, whichever session's it is,
  and listens to it while it waits, so that its merge wakes the loop. Nothing
  tells the loop that the user accepted a PR, so it reads again every 2
  minutes. The script runs from the main checkout, which this skill is read
  from too:

  ```sh
  n=<n>; skip=; ev=com.github.pull_request; bad=0
  dir="$(git rev-parse --path-format=absolute --git-common-dir)/../.claude/scripts"
  until url=$(gh pr view $n --json url -q .url); do sleep 60; done
  while :; do
    s=$(gh pr view $n --json state -q .state 2>/dev/null)
    case $s in MERGED|CLOSED) w=; break ;; esac
    w=$(python3 -I -B "$dir/next_pr.py" $n); r=$?
    [ $r -ne 2 ] || { w="next_pr.py did not run"; break; }
    m=${w#* }
    case $w in
      red*|fix*) break ;;
      unknown*) sleep 20; continue ;;
      "update $skip") ;;
      update*) if gh pr update-branch $m >/dev/null; then bad=0; sleep 30
        else bad=$((bad+1)); [ $bad -lt 3 ] || break; sleep 60; fi; continue ;;
    esac
    bad=0; case $m in [0-9]*) ;; *) m=$n ;; esac
    gh event listen --resource "${url%/*}/$m" --event $ev.state.changed.v1,$ev.check_suite.status.changed.v1,$ev.merge_conflict.v1 --timeout 2m >/dev/null 2>&1; r=$?
    [ $r -eq 0 ] || [ $r -eq 8 ] || { echo "gh event listen failed ($r): polling"; sleep 300; }
  done; echo "$s $w"
  ```

  What the last line says:
  - `MERGED`: run the `handoff` skill. `CLOSED`: stop and tell the user.
    In both, first close the try tab, if there is one: `make try-close
    PR=<n>`.
  - `fix`: this PR conflicts and it is its turn. `git pull --ff-only`,
    `git fetch origin`, then merge `origin/main` in, without asking when
    git merges it cleanly. Resolve a plain conflict; ask the user when
    the resolution isn't plain. Then push, tell the user the PR waits for CI
    again, and watch CI, as above.
  - `red`: a check failed after an update. Look at main's own CI first
    (`gh run list --branch main`): when main fails the same way, tell the
    user and wait for main's fix, then merge that in. When main is green,
    it is the clash the update is for (or a flaky test, or a job a hung runner
    held to its time limit: rerun it once):
    fix it in this PR, as above.
  - `update m`: GitHub refused to update #m three times. Tell the user at
    once: #m holds up the queue until its auto-merge is turned off or its
    branch is updated by hand. Then start the loop again with `skip=m`,
    which watches on without trying #m.
  - `next_pr.py did not run`: the main checkout has no such script yet:
    pull it (handoff, step 1, says when), and start the loop again.

  An update adds a merge commit on GitHub: before a new commit in the
  worktree, `git pull --ff-only`. Never merge the PR, and never turn on
  auto-merge: the user does.
