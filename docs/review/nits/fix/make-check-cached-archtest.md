# Nits: fix/make-check-cached-archtest

- 1 dropped [exception-not-named-with-rule]: CLAUDE.md's docs-only line keeps the cached archtest command (kept: it describes CI)
- 2 fixed [user-doc-keeps-claim-change]: mark-ready's docs-only message called its uncached run CI's
- 3 fixed [recipe-comment-echoed-by-make]: the archtest comment inside the check recipe
- 4 fixed [target-repeats-earlier-step]: make check runs archtest in the race run and again uncached (the comment now says so)
- 5 fixed [user-doc-keeps-claim-change]: README and make help list what make check runs without the archtest step
- 6 fixed [negative-assertion-narrowed-with-literal]: the full-branch mark-ready test refused only the -count=1 archtest call
- 7 dropped [user-doc-keeps-claim-change]: CLAUDE.md's make check line leaves out the archtest step (kept: CLAUDE.md stays, and it lists CI's checks)
- 8 dropped [doc-generalizes-over-list-some]: make help lists the uncached archtest step under "what CI runs" (CI's empty cache has the same effect)
