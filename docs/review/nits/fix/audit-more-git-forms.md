# Nits: fix/audit-more-git-forms

- 1 fixed [exception-not-named-with-rule]: the audit's docstring didn't name the `--open…` and `--ex…` prefix forms docs/CHAIN.md names
- 2 fixed [case-fix-newly-reaches-test]: the new rebase `-x` forms were tested only in a scratch worktree, not where every rebase is flagged
- 3 deferred [audit-git-option-forms]: rebase's `--empty`, `--trailer` and abbreviated `--onto` values read as a branch (a false flag); added to the `--whitespace fix` Bugs entry
- 4 dropped [audit-git-option-forms]: `-eOops` (a grep pattern) and `rebase -- -xcmd` read as running a program (a false flag, the safe direction)
- 5 dropped [audit-git-option-forms]: `grep -C3O` and the like (a count option with `O` in its value) now read as running a program; git refuses them (a false flag, the safe direction)
