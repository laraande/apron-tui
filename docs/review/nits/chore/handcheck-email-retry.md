# Nits: chore/handcheck-email-retry

- 1 fixed [parser-reads-narrower-than-spec]: retry_after was read as whole seconds only, so 3000.5 was waited out at 30 s
- 2 fixed [user-doc-simpler-than-rule]: the README said "asks again, up to 3 times" for 3 tries in all
- 3 fixed [user-doc-keeps-claim-change]: the README's `me email` row didn't say it waits and retries too
- 4 fixed [backlog-entry-not-at-section-end]: the `post me` BACKLOG entry was in the middle of "Any time"
- 5 fixed [doc-states-steps-wrong-order]: the BACKLOG entry said doMe closes its actor after storing the token
- 6 fixed [regression-test-comment-names-case]: a test comment promised "say why", but the error didn't say why the runner stopped
- 7 dropped [tool-prints-server-text-raw]: the wait line prints aprond's message unstripped to the operator's terminal (a local, pinned server; the FAIL line does the same)
- 8 dropped [user-doc-simpler-than-rule]: the README's "30 s when it gives none" also covers zero, negative and non-number values
- 9 dropped [parser-reads-narrower-than-spec]: a positive retry_after too small to parse (1e-400) waits 30 s, not 1 s
