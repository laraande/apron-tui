# Nits: feat/crash-reports

- 1 fixed [exception-not-named-with-rule]: README, DESIGN and the reload comment said r applies every setting; crash_reports is read at the start only
- 2 fixed [doc-generalizes-over-list-some]: README said a report is sent "when apron-tui crashes" and holds apron-tui's code only; fatal errors, the keys command and a few goroutines aren't covered, and the stack includes libraries
- 3 fixed [build-default-version-read-as-dev]: builds without -X main.version, as README describes, all reported to the development environment as apron-tui@dev
- 4 fixed [test-runs-code-reading-developer-config]: tests that call run() read the developer's own config.toml, so crash_reports = true there would start a real Sentry client
- 5 dropped [list-names-rule-reads-complete]: the branch prefix feat/ isn't in CLAUDE.md's list; the PR says so
- 6 fixed [golden-subject-pushed-off-frame]: the phonemuted Preferences golden lost the server section it is for, pushed off its 60 rows by the Privacy section
- 7 fixed [comment-states-library-behavior-unread]: reported.go said Bubble Tea's recovery keeps no stack; it prints it
- 8 fixed [exception-not-named-with-rule]: the keys command's programs run without the reporting wrapper; README and BACKLOG now name them
- 9 fixed [opt-in-hook-changes-behavior-off]: Recover recovered and panicked again with reporting off, so every user's crash output changed
- 10 fixed [case-fix-newly-reaches-test]: a starter file with only crash_reports set said "no setting changed", then that it changes at a restart; no test reached the created-file case
- 11 fixed [compared-with-last-read-not-in-effect]: the restart notice compared crash_reports with the last file read, not with what is in effect, so setting it back still said a restart applies it
- 12 dropped [status-row-lacks-failed-state]: the Preferences row has no "could not start" state for a telemetry.Start error; the DSN is a built-in constant, and the error is printed at the start
- 13 fixed [user-doc-keeps-claim-change]: README's list of crashes not reported left out tea.Sequence commands and named all of apron-tui keys, whose start main covers
- 14 fixed [reflowed-paragraph-left-over-long]: the reload.go doc comment edited for crash_reports was left at 118 columns
