# A check run once per reading repeats the same input for each reading (approve-gate checking each inner `$(...)` text once per reading, up to 16 times at depth 4)

- Prevented by: dedupe the inputs before the loop (`dict.fromkeys`), as the sibling check does
- Status: open
