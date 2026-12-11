# Nit patterns

| # | Pattern | Could be prevented by | PRs | Count | Status |
|---|---|---|---|---|---|
| T1 | A comment cites the wrong § for a spec rule | an archtest that checks a cited § exists, or a builder-prompt line to check each § cite against PROTOCOL.md | #162 | 1 | open |
| T2 | A log field in a form you can't read on its own (a bit mask) | a brief or builder-prompt line: log fields by name, never as a number to decode | #162 | 1 | open |
