# A record calls a commit a PR ("the last such PR was `f9be1a24`", a commit merged through #209)

- Prevented by: give the PR number with `git log --merges --ancestry-path <sha>..main` before calling a change a PR
- Status: open
