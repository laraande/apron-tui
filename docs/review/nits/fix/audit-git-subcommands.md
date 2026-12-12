# Nits: fix/audit-git-subcommands

- 1 fixed [audit-git-option-forms]: `git submodule -q foreach git status` was a false flag for a review
- 2 fixed [audit-git-option-forms]: `git difftool -tx` and `-Sfix` were taken as `-x`
- 3 fixed [audit-git-option-forms]: `--ext` for `--extcmd`, which difftool refuses, matched and pinned by a test
- 4 fixed [audit-git-option-forms]: a test pinned `submodule foreach -q --`, a spelling git rejects
