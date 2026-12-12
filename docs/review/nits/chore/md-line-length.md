# Nits: chore/md-line-length

- 1 fixed [git-output-parsed-text-handles]: no test fed md_line_length.py a binary .md change
- 2 dropped [script-subprocess-failure-raises-traceback]: a broken symlink or non-UTF-8 path ends in a traceback and exit 1, not exit 2
- 3 fixed [doc-names-wrong-keeper-of-data]: the docstring said docs/review/nits/ is written by `make nits`
- 4 fixed [local-copy-remote-state-taken]: the docstring didn't say origin/main is read without a fetch
- 5 fixed [summary-line-contradicts-detail-below]: `make help` listed the line length among "what CI runs"
- 6 fixed [user-doc-simpler-than-rule]: README's line-length sentence named no exemptions and not the need for origin/main
- 7 dropped [markdown-check-reads-plain-form-only]: a fence inside a blockquote, a tab, and a lone `---` first line are misread
- 8 fixed [user-doc-keeps-claim-change]: the commit message said the pattern's status records the adoption after the fixup put R60 back
- 9 fixed [user-doc-simpler-than-rule]: the docstring said a renamed file counts only its edits, true only when git pairs the rename
- 10 fixed [git-output-parsed-text-handles]: lines were numbered with splitlines, not at \n as git numbers its hunks
- 11 dropped [local-copy-remote-state-taken]: the planned isolated box's clone may have a stale or missing origin/main for make check
