# A fix_lane.py test fails when its temp folder holds "red"

`test_fix_lane.py` checks that "red" is not in `git worktree list`, so a
random temp name such as `tmp…wred` fails `make check` (once in pr-ready of
#405, passed on the rerun; hits: 1). Parked: Now is full; un-parks on a second
hit, with the check matching the scratch path.
