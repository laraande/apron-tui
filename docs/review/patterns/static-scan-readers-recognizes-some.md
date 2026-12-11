# A static scan for readers recognizes only some of the forms the code uses to name a path (a `filepath.Join` of separate names)

- T-number: T75
- Prevented by: a test rule: a scanner's tests seed each form the repo uses, found by grep
- Status: open
- Seen before the move: #190
