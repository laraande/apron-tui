# Nits: m2/server-panel

- 1 fixed [exception-not-named-with-rule]: an exception not named where its rule is stated (slice-build run C4)
- 2 fixed [user-doc-simpler-than-rule]: a user-guide sentence simpler than the rule (slice-build run C5)
- 3 fixed [sanitizer-picked-for-wrong-kind]: a user_id through Ident, not Name (slice-build run C6)
- 4 fixed [view-builds-same-rows-twice]: the panel's rows built twice per draw (slice-build run C8)
- 5 fixed [hint-row-cut-drops-exit-key]: the keys row cut lost the close key (slice-build run C9)
- 6 fixed [same-decision-two-sources]: the sidebar left out the current server's error, the status bar the panel's
- 7 fixed [time-shown-without-its-day]: the log had no day row before an earlier day's first entry, and live since no date
- 8 fixed [check-text-matches-elsewhere-on-screen]: the hand check's `rooms listed:` above `live` matched the status bar
- 9 fixed [test-condition-cannot-fail]: the one-server Tab check held with Tab jumping to the end
- 10 fixed [user-doc-keeps-claim-change]: README's list of modes had no SERVER
- 11 fixed [exception-not-named-with-rule]: README said F3 opens the panel without where it does not
- 12 fixed [user-doc-simpler-than-rule]: README listed signing in among the log's lines; only its result is logged
- 13 fixed [doc-generalizes-over-list-some]: DESIGN said one entry per event; three events log two
- 14 fixed [message-states-wrong-measure]: last live showed when the connection went live, not when it ended
- 15 deferred [key-shadows-on-autocapitalize]: S beside s on the sidebar, to try on the phone (a PR checkbox)
- 16 fixed [exception-not-named-with-rule]: DESIGN's Preferences rule did not list F3 among the keys that do nothing
- 17 fixed [user-doc-keeps-claim-change]: N78 said the whole address shows only in the switcher and the sign-in screen
- 18 fixed [help-text-cut-at-phone-width]: the help's `Server panel and log` cut at phone width
