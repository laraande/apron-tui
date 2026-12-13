# Nits: m2/reconnect-states

- 1 fixed [min-width-gate-drops-narrower-item]: a short reason narrower than minReason was dropped (slice-build run C3)
- 2 fixed [tick-timed-from-previous-tick]: the countdown could skip a number (slice-build run C4)
- 3 fixed [regression-test-comment-names-case]: the hostile test's comment claimed more than it checked (slice-build run C5)
- 4 fixed [user-doc-simpler-than-rule]: a README sentence missed B2's exception (slice-build run C6)
- 5 fixed [edited-markdown-lines-left-unwrapped]: a DESIGN line of the fixer's at 86 columns (slice-build run R1)
- 6 fixed [exception-not-named-with-rule]: README and DESIGN said every signed out server says why; one with no stored account says none
- 7 fixed [user-doc-simpler-than-rule]: README and DESIGN said the bar reads `reconnecting` once the wait is over; it reads `connecting` while it dials
- 8 fixed [fix-covers-some-sibling-forms]: the retry_after message became the short reason on a close, not when the server stopped answering
- 9 fixed [doc-generalizes-over-list-some]: DESIGN 8.7 said `/reconnect` makes every server connect; only the waiting ones do
- 10 dropped [feature-docs-land-in-later-commit]: the signed-out reason's and Brief's docs land in later commits; the branch was pushed, so its history stays
- 11 fixed [code-implementing-notes-interim-answer]: N61's widening had no `TestN61_` test and no `// N61:` in the code
- 12 fixed [user-doc-keeps-claim-change]: DESIGN 5.1 stated the narrower-reason rule for the reconnect states only; it now says the rule covers every reason in the slot
- 13 dropped [server-words-give-way-to-close-code]: an id-less error other than a retry_after with wait left, then a close, shows the close code (within B4 as agreed)
- 14 dropped [error-names-one-cause-of-several]: `the server signed you out` also for an `auth` denied with an empty message, never signed in
