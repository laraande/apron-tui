---
name: handoff
description: End an apron-tui work session cleanly and give the user the prompt for the next one. Use after a PR merges, when the user asks whether to clear or what the next prompt should be, when the main context is past about 150k tokens, or when the user types /handoff.
---

# handoff: close this session, brief the next

1. **Finish what a merge leaves.** If the branch's PR has merged:
   - remove the worktree and the local branch (`git worktree remove`; use
     `--force` only after checking the tree is clean, since the submodule
     makes git refuse). Never delete a branch whose PR is still open.
   - Move the main checkout's `main` forward (`git -C <main checkout>
     pull --ff-only`) only if it is on `main` (`branch --show-current`),
     its tree is clean, and no other session is working there; otherwise
     leave it and say so.
2. **Update memory.** Update the memory file for this line of work (create
   one if there is none) with what was decided and what is next, with
   absolute dates. Don't record what docs/PLAN.md, NOTES.md or git
   already hold. Keep its MEMORY.md line short.
3. **Record the session's usage.** If the `session-usage` skill is
   available, run it on this session and add one line to the memory file
   `session-usage-trend.md` (create it if needed): the date, the work,
   the main session's median and maximum context per call, total tokens,
   and the number of subagents. Say in one line how the median compares
   with the previous sessions (the aim is well under 200k).
4. **Write the next prompt.** One message the user can paste after
   clearing. It names:
   - the task, with its PLAN row or BACKLOG item;
   - the branch and worktree to use (new ones start from an up-to-date
     `origin/main`);
   - what to read first (files and § numbers);
   - decisions already made, and the ones still open;
   - the first step (for a sliced increment: propose or confirm the slice
     list before any code).
5. **Say it.** Tell the user, in a few lines: what was finished, the
   prompt in a code block, and "clear now" (`/clear`).
