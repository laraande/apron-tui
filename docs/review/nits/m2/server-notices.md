# Nits: m2/server-notices

- 1 fixed [user-doc-simpler-than-rule]: README said opening the server panel clears the notice; only that server's panel does (slice-build run 4, C3)
- 2 fixed [empty-server-field-replaces-state]: a notice with no text and no embeds still took the status bar's slot, fixed with its test (slice-build run 4, C5)
- 3 fixed [user-doc-keeps-claim-change]: NOTES N22 still opened with the old rule, the notice in the room in view (slice-build run 4, C6)
- 4 fixed [doc-comment-updated-behavior-change]: serverLog.dropped's comment described it as used, though only tests read it now (slice-build run 4, C7)
- 5 fixed [regression-test-comment-names-case]: the new-identity step of TestN89_WelcomeBarFirstConnection fed the reconnect step's events (slice-build run 4, C8)
- 6 fixed [two-parts-compute-same-path]: noteServer copied current()'s rule for the current server (slice-build run 4, C10)
- 7 fixed [relative-pointer-names-wrong-place]: DESIGN 8.5's error row pointed to where a room-less notice used to go, and N93's heading said "before the notice log" (slice-build run 4, P5)
- 8 fixed [code-branch-no-test-fails-without]: the server-frame case that marks a connection answered had no test failing without it (re-check F2)
- 9 fixed [doc-comment-updated-behavior-change]: the comments of TestN133 and TestN134 still described the interim answers the user replaced (re-check F3)
- 10 fixed [exception-not-named-with-rule]: N133 did not say a notice counts as seen also with the panel scrolled away from the log's end (re-check F4)
