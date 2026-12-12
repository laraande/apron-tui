# Nits: chore/result-check

- 1 fixed [case-fix-newly-reaches-test]: the push gate's merged-main branch, R4 names in other cases and --mainline from the command line had no test
- 2 fixed [case-fix-newly-reaches-test]: the push gate's refusal when the result check can't run had no test
- 3 fixed [script-entry-point-untested]: test_cli's bad revision stopped at argparse (no --base), never reaching the CheckError path
- 4 fixed [script-subprocess-failure-raises-traceback]: a git failure inside the brief pin raised a traceback, and its git calls kept an exported GIT_DIR
- 5 fixed [list-names-rule-reads-complete]: the path rule's bidi list left out U+061C, which internal/sanitize treats as bidi
- 6 fixed [git-output-parsed-text-handles]: a bare followTags line, which git config prints with no value, was not read as true
