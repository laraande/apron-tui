# A script's entry point has no test; only the function it calls is tested (`main()` and its `git archive` snapshot)

- Prevented by: a tools-session line: a new script gets one test that runs `main()` against a temporary repository
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
