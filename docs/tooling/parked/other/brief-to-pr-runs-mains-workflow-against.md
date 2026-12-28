# brief-to-pr runs main's workflow against the branch's older scripts

The workflow is read from the main checkout, which another session may have
pulled; its steps call the worktree's scripts, which stay at the branch's
base. Hit once (#513, 2026-12-20: #506 added `check_brief.py --closed` during
the run, the worktree's copy had no such option, the checks went red and no
review ran; the reviews ran by hand after a rebase). Un-parks on a second hit.
