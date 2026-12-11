# An escape pattern doesn't check whether its escape character is itself escaped (`\\n` read as `\n`)

- T-number: T41
- Prevented by: a test rule: each escape pattern is tested with its escape character escaped
- Status: open
- Seen before the move: #178
