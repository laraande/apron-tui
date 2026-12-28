# A session that resumes a worktree leaves no claim another session can see

Only `worktree.py add` locks a worktree, and handoff unlocks it, so pr-ready
in a fresh session works in an unlocked one; its tab name is the only sign.
Hit once (2026-12-21: a handoff prompt named M3.6a1's pr-ready while another
session ran it). Sketch: a resuming skill locks the worktree with its session
id; handoff and the session skills skip a worktree locked by a live session;
stale locks reported. Parked: Now is full; un-parks on a second hit.
