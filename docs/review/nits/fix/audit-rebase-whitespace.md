# Nits: fix/audit-rebase-whitespace

- 1 fixed [regression-test-comment-names-case]: the rebase values test's comment named `--strategy-` but built `--strategy-o`
- 2 fixed [case-fix-newly-reaches-test]: `-S`, `-qS` and `-r` before a branch had no test after `-C` joined the next-word options
- 3 fixed [list-names-rule-reads-complete]: `rebase_args`' docstring named `-C` but not `-s` and `-X` as options whose value is skipped
- 4 fixed [regression-test-comment-names-case]: the comment said `-r` in a cluster, but no `-qr` case was built
