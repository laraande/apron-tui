# How work gets built and merged

The one description of how a change goes from a plan row or a backlog
entry to a merged pull request, with agents. The rules have homes of
their own, and this page points to them instead of restating them:

- `CLAUDE.md`: the rules for the code, the tests, the commits and the
  pull requests ("Git workflow", "Testing standard", "Security rules").
- The skills under `.claude/skills/`: the steps, in order; and
  pr-ready's "Review table" and step 3: how deep each kind of PR is
  reviewed and what is done with the findings.
- The agents under `.claude/agents/`: each agent's own rules and limits
  (the `builder`'s among them).
- CONTRIBUTING.md and MAINTAINING.md: claims, the two backlogs, who
  decides what.
- The intro of `docs/BACKLOG.md`: where an entry goes, its Kind and its
  fields, and which bugs are filed; the header of `docs/TOOLING.md`: the
  same for tooling entries.
- `docs/review/STANDARDS.md`: what code and reviews follow.

History: until 2026-12-14 a workflow named slice-build ran these steps
as a chain of agents. Its design is archived, as it stood that day, in
`docs/chain/CHAIN-2026-12-14.md` and
`docs/chain/CHAIN-ISOLATION-2026-12-14.md`. Nothing below needs it.

## From a row or an entry to a merged PR

The **planner** is an interactive session with the user: it writes
the brief, starts the workflow that builds and reviews the branch, and
answers for the branch; the session that runs `pr-ready` is the
branch's planner from then on. For a slice or a fix, the session
that started the workflow hands off when it returns `built`, and a
fresh session runs `pr-ready`; a tooling session hands off too, and
a fresh session runs `pr-ready`. The maintainer merges.

| Step | A slice | A fix in `internal/` or `cmd/` | Tooling or docs |
|---|---|---|---|
| Where it starts | its row in `docs/PLAN.md` | a Bugs entry in `docs/BACKLOG.md` | a Now entry in `docs/TOOLING.md`, or a docs change |
| Skill | `slice-brief` | `fix-session`, then `fix-brief` | `tools-session` |
| Brief | `docs/briefs/<row-id>.md` | `docs/briefs/fix-<slug>.md`, with its red test | none: the entry holds what was decided |
| Claim | the brief commit pushed without `-u`, as a draft PR | the worktree and the brief; nothing is pushed | the branch pushed at the start, then a draft PR |
| Built by | the `brief-to-pr` workflow | the same workflow | the session itself |
| Then | `handoff` as soon as the run returns `built`, then `pr-ready`, "After a workflow run", in the next session | the same | `handoff`; a docs-only branch runs `pr-ready` first |

### The brief

The brief holds what the builder needs that the repository does not say,
and its checklist says what done means. The planner settles every choice
a user would notice before any code: it decides the routine ones and
asks the user the rest ("Who decides", below). For a stateful path
(slice-brief, "Stateful work"), the brief holds tables of its states and
event orders, and one Opus agent reads the draft for undecided cases.
The planner checks the brief with `check_brief.py`, and commits it as
the branch's first commit (after a PLAN row edit, if any). The steps and
the format are in the `slice-brief` and `fix-brief` skills. A brief is
kept after the merge and never edited then.

### Who decides

A routine choice does not wait for the user (agreed 2026-12-27: over the
eleven days before, about nine in ten answers were the recommendation).
The planner takes its own recommendation, marks it `(planner, <date>)`
where it is recorded, and goes on; the PR lists it under `## Decided for
you` (pr-ready, step 5). This holds for a brief and a change to one, the
questions a run returns, and what the last re-check finds. The planner
asks the user, before it acts on the choice, in these cases only:

- **No clear pick.** Two outcomes a user could fairly want, and nothing
  that settles it: the spec, DESIGN, NOTES, an agreed mockup, what the
  app does in a like case, or what the web client does.
- **Against an earlier decision.** The pick contradicts one the user
  made or agreed: in DESIGN, a mockup, a PLAN row, a merged brief, or
  their own words.
- **Security or data.** The pick loosens a Security rule of CLAUDE.md,
  changes how sign-in or tokens work, or could lose a user's data or
  send it to the wrong account, server or room.
- **Scope.** The pick splits a slice, moves or drops a criterion, builds
  something its PLAN row or Bugs entry does not say, or leaves out
  something it does say.
- **A fix that is not small, or not sure.** A finding of the last
  re-check that is always fixed (security, a spec rule, a guide claim:
  pr-ready, step 3) but whose fix is not small, or that is not
  confirmed; and a bug on the work's main path, in lines the branch
  didn't change, whose fix is not small (pr-ready, steps 3 and 4).

When it is unsure whether a choice is one of these, it is: ask. One
question asked holds back only what depends on it; the routine choices
beside it are still the planner's.

What was the user's alone stays so: accepting a backlog entry, which
work is next, a slice list, a mockup, the wording of CLAUDE.md, a post
outside this repository, dismissing a CodeQL alert, a rebase or conflict
that isn't plain, the merge, and whatever else a guide says to ask the
user about.

A decision the user reverses before the merge is a change like an answer
to a question (pr-ready, "After a workflow run", item 8); after it, a PR
of its own. Either way the line under `## Decided for you` gets
`(reversed <date>)`, with `gh pr edit`. The rule was on trial in
M3.12e2 and M3.12c3 (#710, #725): none of the 13 choices was reversed, so
it stays (the user, 2026-12-28).

### The workflow

A slice or a fix goes from its brief to an open PR in one run: the
planner starts the `brief-to-pr` workflow
(`.claude/workflows/brief-to-pr.js`, with the Workflow tool:
slice-brief, step 5). When it returns `built`, that session saves
the result and hands off, and the next session does what is left
(pr-ready, "After a workflow run"), handing off again if its context
passes about 150k tokens. Three rules:

1. **A run never ends for a question.** The agents do what does not
   depend on the answer. For what does, a part the brief's Stop and ask
   names is left undone, and anything else gets the simplest interim
   answer, recorded (NOTES.md or `docs/BACKLOG.md`). The run returns the
   questions. The planner answers the routine ones itself ("Who
   decides", above) and puts the others to the user at the end, with the
   PR up as a draft until they are answered.
2. **It never checks an agent by parsing its text or its commands.**
   The script reads only the fields an agent returns. A step passes
   when `make check`, the tests or the hand check pass, and the check
   that counts is outside the run: `mark-ready.sh`, which the planner
   runs on the result and the PR gate reads. The checklist pass is an
   agent, and an item it finds no evidence for is a finding like a
   review's.
3. **A change to the workflow needs a run that failed because of
   it.** Nothing is added for a case no run met.

What a run does, in order:

| Phase | Agents | What passes it on |
|---|---|---|
| Build | one `builder` (`sonnet`); a fix's is asked for a test per F that fails without its fix, and for the DESIGN, NOTES, user guide and BACKLOG changes it makes | it built something; its questions are kept |
| Checks | one agent (`sonnet`): `make check`, on a Mac `GOOS=linux go vet ./...`, `make conform`, for a fix `check_brief.py --closed` (the BACKLOG entries its Symptom names are gone), the coverage, and `make handcheck` when the branch changes a `.hc` scenario or the checklist's `hc` item names one (not one that only an item left undone names, when what it checks is what the brief's Stop and ask lets the builder leave out: a `skipped` step says so) | every command exited 0; red gets one fix round by a `builder`, and red again ends the run |
| Review | at once: the checklist pass (`sonnet`, read-only), the code review, the security review (`security-reviewer`), and the spec review (`spec-architect`) for a slice, or for a fix when the planner's `spec` says pr-ready's review table calls for it or a path the checks list as changed is in its Spec column; each review says whether a finding would change code (not only tests or docs) | nothing: findings go to the fixer; a review that did not return is named in the result |
| Fix | one `builder`, only when something was found: triage and fixes as pr-ready, step 3, says; `opus`, or `sonnet` when no finding would change code (a missing checklist item counts as code) | its fixes, deferred findings and questions are kept |
| Re-check | only when a fix changed non-test code: a re-check of the fixes, a second code review; no fix round: what they find goes back in `left`, for the planner to triage into the PR (one fix round per PR, pr-ready step 4) | there is no third review |
| Final check | one agent (`sonnet`), only when a fix of the reviews' findings committed after the checks and `left` is empty (with findings left, pr-ready may fix some and then runs the same checks, so it is only named in `not_run`): `rebase.py --dry-run yes` onto the branch's own base (the fold and the tests on each commit, as "Rebasing a branch" says, moving no branch; a slice's adds `--pushed-brief yes`, which fetches origin; for a claim it refuses because origin holds a merge or a mockup, `fold.py rehearse` from origin's head of the branch), then `make check` | both passed; red gets one fix round by a `builder`, and red again ends the run; a refusal, or `fold.py` out of time, gets no fix round and ends nothing: like an agent that did not return, it is named in the result (`not_run`) |
| Hand check | one agent (`sonnet`), only when a fix of the reviews' findings committed after the checks: `make handcheck` again when a `.hc` scenario changed since the checks ran | it passed, or no scenario changed; red ends the run; an agent that did not return is named in the result |

A run started outside rex plays its scenarios in a rex session that the
agent playing them makes and ends afterwards. If that agent dies first, the
session stays, named `hc-session-<worktree folder>`: `rex session kill` ends
it.

A run starts at most 15 agents; 5, or 6 with a spec review, when the
checks are green and nothing is found. It never pushes, rebases,
amends or opens a PR: a
workflow script starts agents and reads what they return, and runs no
command itself, so in the parked chain every script's output came back
through an agent that retyped it. The fold and rebase (`rebase.py`),
`mark-ready.sh`, the description, the push and the PR are the
planner's, in the session after the run's handoff.

The run returns one object: `status` (`built`; `red`, the checks or
the final check after their fix round, or the hand check after the
fixes; `stopped`, an
agent that did not return or a builder that could build nothing;
`args`), the `stage` and `reason` of a stop,
`spec_paths` (a fix's changed paths that called for the spec review),
and what each phase returned (`build`, `checks`, `checklist`,
`by_hand`, `reviews`, `not_run`, `fixes`, `left`, `final_check`,
`handcheck`, `questions`). pr-ready,
"After a workflow run", says what the planner does with each.

When the workflow itself can't run, the planner builds by hand with
one `builder` agent (slice-brief, step 5), and `pr-ready` runs whole.
Such a stop goes to `docs/TOOLING.md` as any tooling problem does, and
the slice PR's Reviews names it. (The workflow's trial over the first
three M3 slices passed: `docs/PLAN.md`, M2.5.)

### The builder agent and its limits

The workflow starts each agent that writes code (the build, the fix
of red checks, the fix of the reviews' findings, the fix of a red
final check) as a `builder` agent
(`.claude/agents/builder.md`, model `sonnet` unless the workflow names
another) in the branch's worktree, with the brief's path. What it is
told is in its definition and the script's prompts. Its definition is
the home of its rules: its limits, its steps with a question, and what
it ends with. What the run does with a question is in "The workflow",
rule 1, and the fix lane's own limits in "Fixes", below. The prompts
restate some of the rules for the agent, and `test_brief_to_pr.py`
fails when a prompt's copy of the trailer rule, the question rule or
the data rule drifts from the definition. Why the limits are what
they are:

- It never pushes, rebases or amends: only the planner rebases, with
  `rebase.py` ("Rebasing a branch", below), which folds a fixup of a
  pushed commit only in a slice's claim, and only when it changes
  docs alone.
- Its commits carry no `Co-Authored-By` line or other attribution,
  no `Claude-Session` line and no claude.ai session link, whatever an
  attribution note says: the user's instructions forbid them.
  `mark-ready.sh` refuses a branch whose commits carry a Claude
  co-author line or a session link (`commit_trailers.py`), and the
  push gate a push or `gh pr create` that brings one ("Hooks",
  below).
- A question never ends its work ("The workflow", rule 1). At the end
  the planner answers each question or puts it to the user ("Who
  decides", above), and records the answer (a brief change, if it is a
  decision).

The checklist pass reads the branch against the checklist, not the
builder's account of it. The protected paths are held by a hook that
acts on every `builder` agent (`protect-paths.py`: "Hooks", below),
which is why the builder is
started as that agent and never as a general-purpose one, and why its
definition takes the Agent tool away: an agent the builder started
would be no `builder` to the hook. When the run returns, the planner
reads the branch's changed paths once for a protected one (slice-brief,
step 5): the hook does not see every write made through Bash.

### Hand check

A change to `internal/` or `cmd/` is tried by hand against a local
aprond: before the reviews when pr-ready runs whole, and after the
workflow's reviews for a branch it built (pr-ready, "After a workflow
run"). A change to what the UI shows adds a
`handcheck/*.hc` scenario, run with `make handcheck`. The rule is in
CLAUDE.md, "Testing standard"; the steps are in pr-ready, step 1, and
`handcheck/README.md`.

### pr-ready

The `pr-ready` skill takes a committed branch to an open, ready PR: the
hand check, the checks (`make check`, conformance, coverage), the
reviews its kind of PR calls for, the fixes, the fold and rebase, the
description, and the watch on CI and the merge. For a slice or a fix
the workflow has done the checks, the reviews and the fixes in its
agents, and the skill's "After a workflow run" starts from its result,
in a fresh session after the handoff that follows the run (a fix
after the run goes to an agent too, and before each fix round and
before the fold the session hands off again if its main context is
past about 150k tokens);
a tooling or docs branch runs the skill from the top. How deep the
reviews go, by kind of PR, is in its "Review table".

### The merge

The maintainer merges; no session does (CLAUDE.md, "Git workflow";
MAINTAINING.md, "Merging"). After the merge the session ends with the
`handoff` skill, which removes the worktree and writes the next
session's prompt.

### Tooling work

Tooling work is queued in `docs/TOOLING.md`, under the rules in its
header, and worked with the `tools-session` skill as a hand PR:
failing tests, the fix, the area's check, the entry removed. A tooling
problem a real run or PR ran into becomes an entry there, where
`handoff`, step 4, puts it.

## Branches: fixes and rebases

### Fixes

A bug found later in `internal/` or `cmd/`, outside any slice, goes
through the fix lane. What differs from a slice:

- **The brief** is `docs/briefs/fix-<slug>.md`, written with the
  `fix-brief` skill: `Kind: fix`; Symptom, Reproducing test, Intended
  behavior (F1..), Code, Checklist, Out of scope, Stop and ask. It has
  no PLAN row and no mockup; `check_brief.py` checks it by its file
  name.
- **The red-test rule.** The reproducing test is committed red with
  the brief, in the brief's commit, which holds the brief and
  `*_test.go` and `testdata/` files and nothing else. So the bug is
  proved before anything is built. The planner sees each named test
  fail before the commit (fix-brief, step 2), and `check_brief.py
  --staged` runs them on what is staged and refuses one that is not
  red (step 5); a later change to the brief or its tests it does not
  run, so there the planner's look is the only one before `rebase.py`.
  The builder's first commit is the fix that makes the
  test pass. The builder never makes a fixup of the brief commit and
  never weakens the test: a change to the test is a fixup of the fix
  commit.
- **A batch** is one brief for 2 to 5 small bugs of one area, with one
  fix commit per bug (#600: 5.3M tokens a bug, against 15.5M and 24.5M
  for two single fixes of that day). The brief commit holds every
  bug's red tests, each bug's in files of its own, under a heading that
  gives its BACKLOG title (fix-brief, step 4); each fix commit removes
  its own bug's BACKLOG entry, which tells `rebase.py` and
  `fix_lane.py` whose commit it is. `fix-session`, step 1, has the
  limits, and picks the bugs.
- **The branch stays unpushed** until `pr-ready` opens its PR. Its
  claim is its worktree and its brief.
- **The test moves before the PR opens.** In pr-ready, step 4,
  `rebase.py` checks that each test the brief names still fails at the
  rebased brief commit. Then `fix_lane.py move` rewrites the commits up
  to the brief's without the test and keeps every later commit's tree:
  the test lands in the fix's commit (in a batch, each bug's tests in
  that bug's), every commit passes `go test`, and HEAD's tree does not
  change.
- **Reviews** are those of a product PR (pr-ready, "Review table").

### Rebasing a branch

- **Only the planner rebases** a slice or fix branch, and only with
  `rebase.py`: once in pr-ready (step 4), before the PR opens, and
  before a build only when the builder can't go on against its base
  (a check red on the base that main has fixed). An agent never
  rebases or amends; the workflow's final check runs `rebase.py
  --dry-run yes`, or `fold.py rehearse` for a claim it refuses, and
  neither moves a branch ("The workflow"). Once a branch is
  pushed (a draft PR's claim, or the PR), `main` is merged in only
  when it is its turn (CONTRIBUTING.md, "Pull requests and CI").
  `rebase.py` refuses a pushed branch, except a slice's claim (below).
- **The planner rebases with `rebase.py`**, never by hand, except to
  record how a conflict is resolved (below):

  ```sh
  mkdir -p -m 700 ~/.local/state/apron-tui-tools &&
  S=$(mktemp -d ~/.local/state/apron-tui-tools/rebase-XXXXXX) &&
  python3 -I -B .claude/scripts/rebase.py --worktree <worktree> --scratch "$S/wt"
  ```

  It works in a scratch worktree, with git rerere on. It fetches
  `origin/main`, folds the fixups onto the branch's old base, rebases
  the folded commits onto `origin/main`, and runs `go test ./...` on
  each rebased commit (on a docs-only one before the last, only the
  tests CI's docs job runs, when the commit before it passed or is the
  one the branch lands on, which is taken as green and not tested, so
  a red `main` may first show at a later commit). It also
  checks that each file's changes are unchanged: the lines the branch
  adds and removes, without their positions, the same after the rebase
  as after the fold. It moves the branch only when all of that passes.
  It stops on a conflict rerere can't resolve, on a red commit, and on a
  file whose changes differ (`changed`). `--dry-run yes` moves nothing.
  `--accept-changed yes` moves the branch despite a changed file, once
  the planner has looked at the file. The JSON it prints has `old_head`:
  `git reset --keep <old_head>`, then `git submodule update --init` (the
  reset leaves the submodules where they are), undoes it.
  The worktree's submodules follow the branch, from the repository's own
  copy where it holds the commit. If that fails, the branch has moved all
  the same: `submodules` in the JSON says `failed` and why, and stderr has
  the command to run before anything is tested or committed in the
  worktree, which shows `protocol` as changed until then: a `git commit
  -a` would take main's submodule move back.
- **A slice claimed as a draft PR** (pushed without `-u` after its
  brief commit) takes `--pushed-brief yes` at that rebase: its rebase
  rewrites commits origin holds, and it may conflict with
  `origin/main` in one of them (a PLAN row edit against a plan PR),
    which merging main in can't resolve. The rebase onto `origin/main`
  rewrites the claim's pushed commits every time, conflict or not, so
  the flag is needed whenever origin holds them. `rebase.py` asks
  origin fresh and goes on only when origin holds nothing but the
  branch's leading pre-build commits (each changes `docs/PLAN.md`,
  `docs/BACKLOG.md` or its entries, `tools/pages-index/techtree.json`
  or slice briefs and nothing else; no merge, no fixup, nothing HEAD lacks). It
  refuses a fix branch, and a rebase that drops one of those commits
  or folds other files into one. Once the branch has moved, its
  JSON's `push` is the `git push --force-with-lease=...` that puts the
  rebased counterparts of origin's commits there; the built commits
  stay local. The planner runs it without asking when the rebase is
  clean: the JSON's `verdict` is `ok`, its `changed` and `rerere`
  lists are empty, and `git range-diff <old_base>..<remote_head>
  <onto>..<sha>`, with `<sha>` the commit the push names, shows every
  commit `=` (no local fixup was folded into a commit origin holds,
  which `changed` does not show). That is the user's standing go of
  2026-12-20: the push is offered only for a claim origin holds alone,
  and its lease is on the head rebase.py fetched. Otherwise (a file
  accepted with `--accept-changed yes`, a conflict resolution rerere
  replayed, a claim commit the fold changed) it asks the user first;
  if the user declines, the rebase is undone (`old_head`, above)
  before anything else is committed. A push the lease rejects
  (origin's claim moved after rebase.py fetched it) is undone the
  same way, told to the user, and the rebase run again.
- **A fix branch** whose brief commit still holds the reproducing
  test: that commit is red on purpose, so `rebase.py` runs the brief's
  tests there instead of the whole of `go test`, and each must still
  fail (`not_red` otherwise: main fixed it, or changed what the test
  needs). It prints the rebased brief commit as `brief_commit`, which
  `fix_lane.py move` takes: the last of the unbroken run of commits
  that change the brief, which ends at the first commit that changes
  no brief. So a brief corrected after the fix, in a commit of its
  own, is not it; such a correction that changes the reproducing test
  is refused, and is replayed onto the brief commits instead. In a
  batch it runs `go test` on each fix commit without the red tests of
  the bugs fixed after it, as `fix_lane.py move` will leave them.
- **A conflict** is resolved by hand once, by the planner, with the
  commands `rebase.py` prints as `by_hand` when it stops on one (not on
  a dry run):
  - Run the two `rebase` commands in order: the fold onto the old base,
    then the folded commits onto main. A single autosquash onto main
    can meet different conflicts, whose resolutions `rebase.py` can't
    replay.
  - At each stop, resolve the file, run `gofmt -w` on a Go file (rerere
    replays the file as it was added), `git add` it, and run
    `continue`. After both, run `set_back`.
  - To give up at a stop, run `abort`, then `set_back`.
  - The next `rebase.py` replays the resolutions and lists the files as
    `rerere`. It stops for the planner to check and accept a file whose
    changes differ (`changed`). A resolution that keeps both sides'
    lines does not differ, and the branch moves: read the files in
    `rerere` after an `ok` too.
  - A wrong resolution (not gofmt'd, or a red `go test`) is replayed
    in the `by_hand` rebases too. Run them again and, at its stop, run
    `forget` with the file's path added, then resolve it again.
  - rerere can't record an edit to a file that did not conflict (a call
    elsewhere to a helper main removed), nor some conflicts, such as a
    file one side deleted. The next run then stops with `conflict`
    again, or with `fail` when a test catches the missing edit, and
    otherwise says nothing. The planner asks the user how to go on.
- **A backlog entry is a file of its own** (`docs/BACKLOG.md`'s intro),
  so branches that add, change or close different entries merge with no
  conflict, here and on GitHub. A conflict in one entry is two changes
  to it, or one side's change to an entry the other closed: resolve it
  by what each side did, never by keeping a closed entry because the
  merge offers it.
- **A brief changed at a rebase** (a decision reworded, a NOTES number
  moved) is a brief change like any other (slice-brief's procedure): it
  is agreed as "Who decides" (above) says, and `check_brief.py --staged`
  runs on it before its commit. The header format stays closed: such a
  note goes in the brief's Scope (a fix's Symptom), never a header line.
- **The `mark` field** of `rebase.py`'s JSON is `none` on every branch
  built this way: it reports a ref (`refs/chain/reviewed/<branch>`)
  that only the archived workflow wrote.

## Triage: review findings and questions

pr-ready, step 3, holds the rules (what is fixed, deferred or dropped,
the nit budget, a tooling PR's edge cases, questions), and its "Review
table" says what looks again after the fixes. This section says why
they are what they are.

- **Kind and impact, not the reviewer's label.** Two reviewers can
  label the same finding differently (important to one, a nit to the
  other), and a "nit" can describe a hang. What the
  finding does to a user decides, not the word next to it.
- **Nits cost more to record than to fix.** Until 2026-12-14 every nit
  was filed under a pattern so repeats could become rules; those files
  are an archive (`docs/review/nits/`, `docs/review/patterns/`) and
  the rules they produced are in `docs/review/STANDARDS.md`. A small
  budget of fixes, and nothing written down, keeps a PR moving.
- **A deferred bug someone can meet is an entry, not a note.** A
  Bugs entry in `docs/BACKLOG.md` is a fix-lane candidate, so it can
  be worked in parallel with the next slice instead of waiting in a
  PR thread. One
  only a server without `rooms` meets goes under "Servers without
  `rooms`" instead, support kept for later (that section's intro).
- **A found bug is its own fix.** Until 2026-12-20 a bug found in an
  open PR, one already on `main`, was folded in;
  each fold added a brief commit and one to three review rounds, and
  pushed the main thread's context past 180k. Its own Bugs entry and
  fix session cost less, unless the fix is one line.
- **One fix round per PR.** On 2026-12-20 a fix PR cost 23M to 70M
  tokens, most of it in fix rounds, code reviews and re-checks, and each
  round's fixes drew another re-check. So the round after the reviews is
  the only one: what a later review finds is fixed only if a user can
  meet it in lines the branch changed or it is a kind that is always
  fixed (security, a spec rule, a guide claim: pr-ready, step 4), a
  round whose findings touch only tests or docs runs on Sonnet, and the
  session that started a run hands off before pr-ready, whose tail had
  run at 250k tokens and more. On 2026-12-21 pr-ready of #535 still ran
  three more rounds after its run, each re-check's findings leading to
  the next, on gaps already on `main` that the new code only exposed. So
  after a run there is one re-check, whose small confirmed findings get
  one last round (until 2026-12-27 the user was asked about each, and
  mostly chose to fix them), and a bug in lines the branch didn't change
  is deferred unless the work's main path meets it (pr-ready, steps 3
  and 4).
- **A bug no one can meet is not filed.** On 2026-12-20, 30 of the
  32 open Bugs entries came from reviews, and in that day the reviews
  of fixes filed 7 new ones while 17 were fixed. A fix cost more than
  a slice (about 45M tokens against 34M). So a low finding that
  ordinary use with a server that follows the spec can't reach is
  noted in the PR, not filed, and a fix PR files at most one low bug,
  for its own lines (BACKLOG, the Bugs intro). Until M3 ended,
  `fix-session` held back low bugs that no one had met, except in a batch
  ("Fixes", above); the hold is dropped (the user, 2026-12-28).
- **A hostile server's cost may be a known gap.** docs/DESIGN.md
  §9.10 lists the costs that wait for the milestone that closes them;
  filing each as a bug would bury the real ones.
- **A tooling edge case needs a hit.** The tooling backlog takes only
  what a real run or PR ran into (its rule 1), so an edge case nothing
  met is fixed in its PR or dropped.
- **Questions don't hold the work.** An interim answer, recorded, lets
  the work go on; the planner decides the routine ones ("Who decides",
  above), and the user is asked the others once, with the PR up as a
  draft when a workflow run asked.

## Hooks

Three hooks act in every session, and a fourth on builder agents only
(`.claude/settings.json`); a fifth only names the session ("Session
names", below):

- **`push-gate.py`** (every tool) refuses a push to `main` (and
  `--all`, `--mirror`), deleting a remote branch (`--delete`,
  `--prune`, `:branch`, the API's `DELETE` on a ref), `gh pr merge`
  (including `--auto`), the merge and auto-merge API and GraphQL calls,
  API writes that move `main` and GraphQL ref updates, `gh repo edit
  --enable-auto-merge`, MCP tools whose name holds `merge` or that
  delete a branch, and MCP writes to `main`. It also refuses a session
  link or a Claude co-author line (`commit_trailers.py`) in a commit
  message: a `git commit` whose message holds one, a `git push` whose
  new commits (on no remote yet) carry one, and a `gh pr create`,
  draft or not, whose branch has one since `origin/main`. Force-pushes
  to other branches are allowed: a slice claim's rebase and a draft
  mockup PR's fold need one.
- **`pr-gate.py`** (Bash) refuses `gh pr create` (except `--draft`)
  and `gh pr ready` (both except a request for gh's usage, `-h` or
  `--help`; the docstring says which forms count) until
  `.claude/hooks/mark-ready.sh` has passed on HEAD, a create whose
  commit isn't pushed, and every API call that marks a PR ready.
  `gh pr ready` checks the PR's head as GitHub shows it: when HEAD is
  marked and that head is an older commit of the branch, the refusal
  says whether the push has not run yet (it was in the same command)
  or GitHub still shows the old head.
- **`lane-guard.py`** (Edit, Write, NotebookEdit, Bash) keeps a
  session in one worktree: the first one it edits, commits or pushes in
  is its own, and it asks you before a call that does so in another.
  One you allow is not asked about again in that session, and one the
  session made with `make worktree` is not asked about. In a headless
  run (`claude -p`), where nobody can answer, the call is refused. The
  main checkout on `main`, a detached worktree and other repositories
  are left alone. It doesn't see two sessions in the same worktree
  (that is what a claim is for: "Who holds a worktree"), a file changed
  through Bash, nor a commit or push in a command it can't follow (its
  docstring lists them).

- **`protect-paths.py`** acts only on a call made by a `builder`
  agent (the hook input's `agent_type`). It refuses an Edit, Write or
  NotebookEdit of a protected path ("Protected paths", below) or of a
  file inside a submodule, and any edit it can't judge because git
  fails. After each of the builder's Edit, Write, NotebookEdit and
  Bash calls (a failed one too), and when the builder stops, it reads
  what a checkout's branch changes (committed since its merge-base
  with `origin/main`, staged, unstaged and untracked) and tells the
  builder each protected path among it, to undo: that is how a write
  through Bash is found, whatever the command was. A builder that stops
  with one changed is sent back once. The checkout read is the one an
  edited file is in; after Bash and at the stop, it is each checkout
  this builder has edited a file in, each worktree whose absolute path
  one of its Bash commands named (the hook notes both under
  `.git/protect-paths/`, since its own working directory is the
  planner's, not the builder's worktree) and the working directory's,
  but none that is on `main`. The builder is told to leave a change it
  did not make.

The two gates also refuse a command they can't parse when it names what
they guard: the push gate a Bash command it can't split, or whose
heredoc it can't find, that names git or gh; the PR gate one that
mentions `gh pr create` or `gh pr ready`, a draft's too. A PR body in
a heredoc inside `$(...)` is the usual case: pass it with
`--body-file`. Each hook's docstring is the home of what it refuses.

When the push gate itself fails (input it can't read, an internal
error, no `python3`), it refuses a Bash command that mentions push or
merge as a word, or an MCP tool that may merge, push or delete a
branch, and lets every other call through, so a broken gate doesn't
stop all work.

What no hook checks:

- **A protected path changed by anyone but a builder agent.** The
  push gate reads no branch's diff, and `protect-paths.py` passes
  every other session and agent (a tooling PR changes protected paths
  by design). Of a builder's writes it misses one made through Bash in
  a checkout the builder has edited no file in and no command has named
  by its absolute path, when that checkout is not the hook's working
  directory. The planner reads the branch's changed paths when the run
  returns (slice-brief, step 5), and the reviews read the whole diff.
- **What a command goes on to do.** A hook sees only the command a
  tool runs, not what a script, a test or a Makefile target it starts
  does. GitHub's ruleset on `main` (the required checks `ci-ok` and
  `codeql-ok`, on a branch up to date with `main`) is the boundary.

## Session names

Each session's rex tab and its Claude Code session (the name
`/resume` lists) carry one name, which says what kind of work the
session does:

| Session | Name | Example |
|---|---|---|
| a slice (slice-brief, its run, pr-ready) | `slice-<row-id>-<slug>` | `slice-m31d5-switcher` |
| a product fix (fix-session, fix-brief), or any other branch that changes `internal/` or `cmd/` (a refactor, a product chore) | `fix-<slug>` | `fix-missing-after-position` |
| tooling (tools-session), and any other branch | `tools-<slug>` | `tools-session-names` |
| docs only (bug-report, a `docs/` or `design/` branch) | `docs-<slug>` | `docs-backlog-divider` |
| ended (handoff): idle, free for new work | `idle-<kind>`, or `idle` | `idle-tools` |

`<row-id>` is the PLAN row's id in lower case without dots (`M3.1d5`
gives `m31d5`), and `<slug>` the branch's slug. Once the branch has a
PR, `-pr<n>` goes on the end (`tools-session-names-pr413`). A name is
lower-case letters, digits and single hyphens, at most 64 characters:
any other character in a slug (a dot in `go-1.27.5`) becomes a
hyphen, and a slug too long is cut to fit, `-pr<n>` included.
In an idle name, `<kind>` is the kind of the name the tab had
(`slice`, `fix`, `tools` or `docs`); a tab whose name was of no kind
becomes plain `idle`.

The skill that starts the session names the tab: `rex window rename
<name>` (with no window named, rex takes the one holding the pane).
The skill that opens the PR (slice-brief's or tools-session's draft,
or pr-ready) renames the tab with the number, and pr-ready, step 0,
names a fresh session's tab. The `handoff` skill gives the tab its
idle name as the session ends; the next session's start skill
replaces it, and a handoff prompt that starts with none of these
skills begins with the rename. A skill run inside a session that
works on another branch (bug-report in a slice session) leaves the
tab's name alone. The rex session is left alone: it holds many tabs.

`.claude/hooks/session_title.py` (SessionStart and UserPromptSubmit)
copies the tab's name to the Claude Code session, on the next prompt
after a rename, since Claude can't rename its own session. When the
prompt itself says what the work is, the hook names a free tab and the
session at once, and the skill's own rename then only corrects the name.
It reads a `rex window rename <name>` line, the row after
`/slice-brief`, the item after `/tools-session`, `/fix-session` or
`/fix-brief`, the one branch the prompt names, or the open PR it starts
with (after `/pr-ready`, names); two candidates, or a question, name
nothing (the hook's docstring has the rules). A tab is free when its
name is an idle one or one rex generated (`Window 6f04a05b`); so `make
worktree` names a free tab after its branch (a slice's apart, whose row
id it doesn't know), for work that began as a plain question. A branch
with no commits yet goes by its type: `fix/` and `feat/` are product
fixes, but tooling in a tab named `idle-tools`. The hook also puts a
slice's row id in this format (`slice-M3.12c3-tap` becomes
`slice-m312c3-tap`), on the tab too. It copies only a name in this
format (an idle name too), so rex's own tab names are never copied, and
it never replaces a title out of this format, so a name given with
`/rename` is kept; outside rex it does nothing.

### Who holds a worktree

A worktree's lock (`git worktree lock`) names the Claude Code session
that works in it. `make worktree` locks a new one. A session that goes
on in one that exists claims it first: pr-ready, step 0, does, and so do
the other skills that can start in one (slice-brief, fix-brief,
tools-session, fix-session). `handoff` releases it as the session ends.
From the main checkout:

```sh
python3 -I -B .claude/scripts/worktree.py locks               # who holds each
python3 -I -B .claude/scripts/worktree.py claim <worktree>    # take it
python3 -I -B .claude/scripts/worktree.py release <worktree>  # let it go
```

`claim` and `release` refuse a worktree that another running session
holds, and one whose holder they can't judge. A session that ended
without `handoff` leaves its lock: `claim` takes it over, `locks` names
it with the command that clears it, and `/maintain` lists the worktree
if it is on a branch. Once its PR has merged, `make worktree-prune`
offers such a worktree like an unlocked one, after the same checks, and
its question names the session that is gone. Only sessions on this
machine, under the same Claude Code config folder, are seen: any other
reads as gone, so its lock can be taken over, and its worktree offered.
While no session runs at all, nothing can be told, and every such lock
keeps its worktree; the line `worktree-prune` prints then says so. The
script's docstring says how it tells whether one still runs.

## Safety

### Protected paths

`CLAUDE.md` and `CLAUDE.local.md` anywhere, `.claude/`, `.mcp.json`,
the `Makefile` and a `GNUmakefile` (which make reads first), `tools/`,
`handcheck/handcheck.conf`, `.github/`, `go.mod`, `go.sum`, `go.work`,
`go.work.sum`, `vendor/` (Go builds these without `go.sum`'s check),
`docs/chain/`, `docs/review/`, CONTRIBUTING.md, MAINTAINING.md and
`docs/PROCESS.md` (the review standards, how they change and the rules
of a build: no builder edits what it is reviewed against or built
under), and the `protocol` submodule pointer (`make conform`
runs its Python), in any case (`.Claude/` lands in `.claude/` on a
Mac). The list's home is `is_protected` in
`.claude/hooks/push-gate.py`.

No slice or fix branch changes one: a brief never names one as a file
to change (`check_brief.py` refuses it), the builder is told never to,
and `protect-paths.py` refuses a builder agent's change to one
("Hooks", above). A slice's own `handcheck/*.hc`
scenario is not protected. A tooling PR changes them by design, and
gets pr-ready's Tooling row.

### Nothing private

Briefs, checklists, commit messages and PR text carry no tokens,
credentials, private server addresses, machine names (hostnames),
session ids or claude.ai URLs (MAINTAINING.md, "Decisions only the
maintainer makes"). `check_brief.py` scans a brief, best-effort. The
security review, or for docs the private-data pass, checks the diff
(pr-ready, step 2), and pr-ready's last read (step 5) checks the PR
body and each later edit of it.

## Nit patterns

`docs/review/nits/` and `docs/review/patterns/` are an archive: no nits
file, no pattern file and no retro of a build is written, and no
pattern waits for a decision. `make nits` and the count it printed
are gone (`docs/PLAN.md`, M2.5c);
`nits.py find T<n>` finds a pattern by the number merged PRs cite. The
rules the patterns produced are in `docs/review/STANDARDS.md`, which
reviews follow. The ledger `docs/chain/proposals.md` is an archive too;
`proposals.py check` keeps its format checked in the tests, and
`nits.py check` the review files' (a pattern decided after it became
a ledger row keeps that row).

## CI and the merge watch

pr-ready, step 5, holds the commands. After the PR opens it watches CI
in the background with `gh event listen`, and after CI is green it
watches for the merge the same way. An event is only a wake-up: on each
wake the loop reads the PR and its checks and decides from that read
alone, and a failed read means wait. CI is done when no check is
pending and the two required ones (`ci-ok`, `codeql-ok`) have reported
on the commit last pushed, or on a later one from another session's
update. A failed check is fixed without being asked,
with a new commit. The merge watch brings only the next PR to merge up to
date with `main`, its own or another session's (`next_pr.py`;
CONTRIBUTING.md, "Pull requests and CI"). The watch reads a PR only as
fields (state, mergeable, mergeStateStatus, checks, auto-merge), never a
body, comment, review or CI log, which anyone can write to.

## The scripts under `.claude/scripts/`

All in use, with the modules they import (`printsafe.py`,
`worktree.py`).
They were under .claude/chain/ until `docs/PLAN.md`, M2.5e; the
records (`docs/chain/`, `docs/review/`, the journal, merged briefs)
and the done M2.5 rows in `docs/PLAN.md` still cite that path.

| Script | Used by |
|---|---|
| `rebase.py` | the planner; pr-ready, step 4 ("Rebasing a branch"); `--dry-run yes`: the workflow's final check |
| `fold.py` | `rehearse`: the workflow's final check and pr-ready, step 4, for a slice's claim `rebase.py` refuses; its helpers: `rebase.py` |
| `fix_lane.py` | `rebase.py`; pr-ready, step 4 ("Fixes"); `move`: fix-brief, during pr-ready step 4; imported by `fold.py`, `worktree.py` and `check_brief.py --staged` |
| `worktree.py` | `make worktree`, `worktree-done`, `worktree-prune`; `scratch` by hand (CLAUDE.md, Testing standard); `claim`, `release` and `locks`: the session skills, pr-ready and handoff ("Who holds a worktree"); imported by `maintain.py` and `rebase.py` |
| `entries.py` | reads a backlog with its entries: the `tools-session`, `fix-session`, `bug-report` and `maintain` skills; imported by `fix_lane.py`, `rebase.py`, `maintain.py` and `check_brief.py` |
| `next_pr.py` | the merge watch (pr-ready, step 5): which PR merges next; imported by `maintain.py` |
| `maintain.py` | the `maintain` skill (`report`); `plan`: a slice's start (slice-brief, step 4), and the `tools-session` skill for a tooling milestone's row |
| `notes_numbers.py` | `check`: `mark-ready.sh`, and pr-ready, step 5, before `gh pr ready`; `next`: whoever adds a NOTES.md entry (e.g. the builder; pr-ready, step 3) or names a new one in a brief |
| `nits.py`, `proposals.py` | the archives' checks in `make hooktest`; `nits.py find` |
| `hooktest.py` | `make hooktest`; `--since origin/main`: `make check`, which skips the hook tests when no changed file can affect them; imported by `racetest.py` |
| `racetest.py` | `make check`, or by hand (CLAUDE.md, Commands; CONTRIBUTING.md, Development): every Go test with `-race`, `internal/ui`'s in parts side by side; CI's test job, except on a pull request: the parts it names |
| `guide_dupes.py` | pr-ready, step 0; by hand: lists the sentences two or more guides repeat or reword, to find a rule's copies before a guide change (STANDARDS.md, Docs: a guide points to a rule's home) |

The workflow that builds a slice or a fix is not here: it is
`.claude/workflows/brief-to-pr.js` ("The workflow"), with its tests
beside it, run by `make hooktest`.

The slice-build workflow, the scripts only its runs used, its
`validator` agent, its approval hook and the `chain-retro` and
`chain-sweep` skills were removed (`docs/PLAN.md`, M2.5b); git's
history has them, and `docs/chain/` their design. Four commands are
left without a caller: `fix_lane.py red` (it read an input only the
workflow prepared), `fold.py pushed` (the workflow ran it), and
`proposals.py status` and `proposals.py open` (the two skills ran them).
`make roi` still counts the workflow's runs from the retros in the
maintainer's local state, which no script writes any more.
