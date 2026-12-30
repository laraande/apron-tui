---
name: handoff
description: End an apron-tui work session cleanly and give the user the prompt for the next one. Use after a PR merges, when a tooling code session has committed its code and tried it (pr-ready then runs in a fresh session; a docs-only branch runs it first, in this session; a slice or fix the brief-to-pr workflow built: as soon as the run returns `built`, with pr-ready in the next session), when the user asks whether to clear or what the next prompt should be, when the main context is past about 150k tokens, or when the user types /handoff.
---

# handoff: close this session, brief the next

A tooling code session ends once its code is committed and tried:
`pr-ready` (checks, reviews, fixes, the PR) runs in a fresh
session, started by this skill's prompt. A slice or a fix is the
same: the `brief-to-pr` workflow builds, reviews and fixes in its
agents, and the session that started it hands off as soon as the run
returns `built`, once it has saved the run's result to a file (pr-ready,
"After a workflow run"); the next session goes on with pr-ready's
"After a workflow run", and hands off after the merge, or earlier
when its main context is past about 150k tokens (pr-ready looks before
each fix round and before the fold). The M2.3 slices that built
and ran `pr-ready` in one session (b1, a, c, and b2's code) ran a
median main context of 178k to 257k per call (`session-usage-trend`
in memory); the reviews' fixes on top of the build cost the most. Step 1
doesn't apply then, but for its unlock: the branch, its worktree and any
draft PR stay.

A docs-only branch (`.github/scripts/docs-only.sh origin/main HEAD`
prints `true`) whose PR pr-ready has not readied yet (no PR, or still a
draft) is the exception: run `pr-ready` in this session before handing
off, unless the main context is already past about 150k tokens. A
handoff that pr-ready started (after a merge) never runs it again.
Its checks are the docs fast path and it gets no review, only the
one pass for private data and security claims (pr-ready's docs and
records row), so a fresh session costs more than it saves.

1. **Finish what a merge leaves.** First, whatever the PR's state,
   unlock the worktree, from the main checkout (`python3 -I -B
   .claude/scripts/worktree.py release <worktree>`): `make worktree`, or
   `worktree.py claim` in a session that went on with it, locked it for
   its session, which ends here. If it refuses, tell the user what it
   printed. When that says another session holds the worktree, or that
   the holder is not known, leave the lock and the worktree alone; when
   it is no linked worktree, it was removed already. Unlocked,
   `worktree-done` and `worktree-prune` still keep a worktree whose PR
   hasn't merged or that holds unpushed or uncommitted work.
   If the branch's PR has merged:
   - remove the worktree and the local branch from the main checkout:
     `make -C <main checkout> worktree-done BRANCH=<branch>`. It
     checks GitHub for the merge, that nothing is unpushed or left in
     the tree or its submodules, and lists the ignored files it deletes
     (`.claude/scripts/worktree.py`).
     If it refuses, it names why: fix that or say so, and never remove
     the worktree by hand.
   - If it printed a `git -C <main checkout> pull --ff-only` line, run
     it only if no other session is working in the main checkout;
     otherwise leave `main` and say so. If it printed why there is no
     pull line, say that.
   If it hasn't merged and the branch is pushed (a tooling or docs
   item's claim, CONTRIBUTING.md "Saying you're on it"):
   - push the session's new commits (`git push`), so its draft PR shows
     the work so far; open the draft (`gh pr create --draft --fill
     --title '<type>(<scope>): <description>'`, the subject of the
     branch's fix commit, not of a later `docs(backlog)` note, which
     `/maintain` would list as a backlog PR; with more than one commit,
     `--fill` alone titles it with the branch name) if
     there is none yet and the branch has a commit. A fix or slice
     branch a builder built is never pushed here: a fix stays unpushed until
     pr-ready, and a slice's built commits too (its claim is the brief
     commit, pushed without `-u`: CONTRIBUTING.md).
   - If the work is dropped, close the draft PR with a comment saying
     why (`gh pr close <n> --comment "<why>"`), and leave deleting the
     remote branch to a person (the push hook refuses it).
2. **Update memory.** Update the memory file for this line of work (create
   one if there is none) with what was decided and learned, and any
   check the user still owes, with absolute dates. Never write there
   what is next, in progress or being built: every parallel session
   loads the memory and takes it for its own work. That goes in the
   next prompt (step 4) and in docs/PLAN.md or a backlog. Don't record
   what docs/PLAN.md, NOTES.md or git already hold. Keep its MEMORY.md
   line short.
   `finished-work.md` in the same folder is a second index, which isn't
   loaded at the start of a session (if there is none, create it, with a
   line in MEMORY.md that points to it). Look there too before you create
   a memory file. Move a line from MEMORY.md to it, brought up to date,
   once that work is finished: its last PR has merged, or it was dropped,
   and no check is owed. That goes for this session's work, and for any
   work whose last owed check the user reported done in this session. The
   topic file stays where it is. These lines stay in MEMORY.md: work with
   slices or PRs still to come, a general working rule, an open decision.
   When finished work is taken up again, move its line back.
3. **Record the session's usage.** If the `session-usage` skill is
   available, run it on this session, with its id (`python3
   ~/.claude/skills/session-usage/session_usage.py
   "$CLAUDE_CODE_SESSION_ID"`: with no id the script takes the latest
   session of the current directory, which can be another one), and add
   one line to the memory file `session-usage-trend.md` (create it if
   needed): the date, the work, the main session's median and maximum
   context per call, total tokens (the `Totals:` line), and the number
   of subagents (`Subagent transcripts:`). Both include the agents of
   workflow runs. If the session ran a workflow, add the number of
   runs, and the tokens and subagents without their agents (the end of
   the `Workflow runs:` line, whose first figures are the runs' own
   share). If the script prints no such line though a run started
   agents, write that they are not counted. Say in one line how the
   median compares with the previous sessions (the aim is well under
   200k).
4. **Write the next prompt.** One message the user can paste after
   clearing. It names one task: the current work's next step, or else
   the top of the queue this session works from, never another's: for a
   slice session, the next slice of its lane in docs/PLAN.md ("Two
   lanes": the lane that lists the slice it worked on; with no lanes
   there, the next row of its table) that no branch or draft PR has
   claimed, the prompt naming the lane; for a
   tools session, the `docs/TOOLING.md` Now entry `tools-session` ranks
   first; for a fix session, the Bugs entry `fix-session` ranks first.
   Any other session has no queue. With no queue, or an empty one, say
   so and let the user choose. Before the prompt names a worktree that
   exists, look at who holds it (`python3 -I -B
   .claude/scripts/worktree.py locks`): one held by a running session is
   that session's work, so name the next task instead. A long-form
   prompt ends with this line: "Work only on this, in this worktree;
   tell me about anything else you find." Side work found this session is
   queued, never put in the prompt ("after this, separately: ..."):
   - a product bug: the `bug-report` skill drafts its BACKLOG entry for
     the user to accept, in its own `docs(backlog)` PR (a bug a product
     review found is filed as pr-ready step 3 says); another product
     follow-up: a BACKLOG entry of its Kind, the same way;
   - a tooling problem (skills, hooks, the workflow, the hand-check
     runner, CI, the Makefile, `tools/`, process docs) that this
     session actually ran into: `docs/TOOLING.md`, under the rules in
     its header. If an entry (Now or Parked) already covers it, raise
     that entry's hit count and name this run or PR in its evidence;
     if none does, add one: under Now, in the entry format its header
     gives, while Now holds fewer than 5, else a short one under Parked (a new
     file: the header has the form). A problem nothing ran into gets no entry.
     All of a session's tooling entries go in at most one docs PR
     (`docs(tooling): ...`, pr-ready's docs row), or on this branch if it is a
     tooling or docs branch whose PR hasn't merged.
   No retro and no nits file is written (docs/PROCESS.md, "Nit
   patterns").
   Say in step 6 where each went. In a tools session (the `session-scope-tools`
   memory) whose
   next item is another TOOLING entry, the prompt is
   `/tools-session <item>` (or a bare `/tools-session` to choose), plus
   only what the entry doesn't hold: decisions made this session; the
   `tools-session` skill does the rest. In any session whose next
   item is a Bugs entry of `docs/BACKLOG.md`, the prompt is
   `/fix-session <entry>` (or a bare `/fix-session`), plus only what
   the entry doesn't hold. A session after the build
   (pr-ready next) uses the long form below. Otherwise it names:
   - the task, with its PLAN row, BACKLOG item or TOOLING entry;
   - the branch and worktree to use: new ones start from an up-to-date
     `origin/main`, with no upstream (`make worktree BRANCH=<branch>`,
     which makes `../apron-tui-<topic>`), since a slice's claim is
     pushed without `-u` (slice-brief);
   - what to read first (files and § numbers);
   - decisions already made, and the ones still open;
   - the first step (for a sliced increment: propose or confirm the slice
     list before any code; for a session after the build: run `pr-ready`
     on the branch, naming the hand check's report and the commit it
     ran on, `git rev-parse HEAD`, since the report names aprond's
     commit, not the branch's; for a handoff right after a
     `brief-to-pr` run, or in the middle of pr-ready's "After a
     workflow run": go on from where the saved
     file says (an item, or a step such as step 5's CI watch, started
     again), with that file's path, `pr-ready-run.json` in the
     worktree's git directory).
5. **Name the tab idle**, so the user sees at a glance which tabs are
   free (docs/PROCESS.md, "Session names"). Inside rex (`REX_BLOCK`
   set), read the tab's name: `rex window inspect --json
   --autostart=false --timeout 3s`, its `label`. If it starts with
   `slice-`, `fix-`, `tools-` or `docs-`, or is already `idle-` and
   one of those kinds, run `rex window rename idle-<kind>` with that
   kind (`idle-tools`); for any other label, `rex window rename
   idle`. Only these fixed names go on the command line, never the
   label read. Outside rex, or when the read fails or gives no
   label, skip this step. The hook copies the name to the session's
   title on the next prompt. When the next prompt names its work in
   a form that hook reads (docs/PROCESS.md, "Session names": such as the
   item after `/tools-session`, or the only branch the prompt names), the
   hook names the tab from it at once; other branches named in the prompt
   stop it. Otherwise the next session renames the tab when
   it starts with a skill that names it (tools-session, fix-session,
   slice-brief, bug-report, pr-ready); a long-form prompt whose
   first step runs none of them begins with naming the tab
   (`rex window rename <name>`, the name docs/PROCESS.md gives), and,
   when it goes on in a worktree that exists, with claiming it
   (`python3 -I -B .claude/scripts/worktree.py claim <worktree>`; if it
   refuses, stop and tell the user what it printed).
6. **Say it.** Tell the user, in a few lines: what was finished, the
   prompt in a code block, and "clear now" (`/clear`).
