# A static scan counts a name the code only creates or writes as a read (`os.MkdirAll` on a docs folder)

- T-number: T76
- Prevented by: a scanner rule: a literal counts only as the argument of a read call, or its writers are listed as exceptions
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
- Seen before the move: #190
