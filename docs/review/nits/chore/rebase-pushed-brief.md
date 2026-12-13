# Nits: chore/rebase-pushed-brief

- 1 dropped [exception-not-named-with-rule]: a slice claimed by a draft mockup PR is refused as holding a built commit, a case no doc names
- 2 fixed [step-fails-after-side-effect]: the docs said nothing on undoing the rebase when the user declines its push
- 3 fixed [refusal-way-past-caller-may-not-take]: the upstream refusal pointed at --pushed-brief yes, which refuses an upstream too
- 4 fixed [error-names-one-cause-of-several]: the docstrings gave one reason for a null push, of several
- 5 fixed [error-names-one-cause-of-several]: CHAIN.md named the unapplied runs as the only null push, not origin holding none of the branch's commits
