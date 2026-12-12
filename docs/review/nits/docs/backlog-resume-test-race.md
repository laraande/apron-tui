# Nits: docs/backlog-resume-test-race

- 1 fixed [bug-write-up-names-cause]: the entry named `moved` as the only place the report is lost; `emit` can drop it too
- 2 fixed [fix-wording-allows-reading-not-fix]: "wait for the file" read as waiting for it to exist, which some tests write first
- 3 fixed [list-names-rule-reads-complete]: "the other tests that stop on a printed message" left out a test that stops on `tail: live` and one in `identity_test.go`
