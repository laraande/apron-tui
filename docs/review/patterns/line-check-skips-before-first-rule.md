# A line-by-line check skips a construct (a code fence) before it applies its first-line rule, so an entry that opens with one passes

- Prevented by: a test rule: each construct the parser skips gets a case where it comes first in an entry
- Status: open
