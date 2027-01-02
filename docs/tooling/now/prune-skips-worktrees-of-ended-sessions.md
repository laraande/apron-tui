# Prune skips a worktree whose session ended without unlocking it

A session that opens a side PR after `handoff`, or never runs it, leaves its
merged worktree locked, and `make worktree-prune` skips every locked one (5
hits, found 2027-01-01: #397, #403, #538, #595, #703). Fix: offer one whose
lock is of a session that is gone, after the same checks, still asking. Size: S.
