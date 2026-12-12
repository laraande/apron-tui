# A doc names a function without its receiver or file where two share the name (`readToken`)

- T-number: T60
- Prevented by: a review-writing line: grep `func <name>` for each name a doc gives, and add the receiver or file when there are two
- Status: open
- Seen before the move: #185
