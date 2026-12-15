# A run argument naming remote state is checked for form only, not against the remote (a `pr` number that isn't the branch's draft PR)

- Prevented by: a preflight line: an argument that names a remote object (a PR, a branch) is looked up and matched to the run's branch
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
