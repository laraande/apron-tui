# rebase.py stops after its reset when main moved the submodule

What hurt: once main has a newer `protocol` commit, `rebase.py` passes every
check and moves the branch, then its last step (`git submodule update` in the
branch's worktree) fetches from GitHub over SSH, not from the repository's own
copy as `fix_lane.submodules` does. With the key agent silent it exits 2 with
no JSON, `protocol` left behind, and looks like a refusal. Evidence: #717
(after #712). Hits: 1. Fix sketch: `fix_lane.submodules` there too, and print
the JSON whatever that step does. Size: S.
