# `internal/ui`'s race tests pass CI's time limit

With `-race`, CI runs them in one go and `-timeout=20m` stops them: main is red
since #811 (16 hits on 2027-01-01, #815 to #837); they took 6 to 8 minutes on
2026-12-27. In 4 runs the runner was killed (exit 143), cause unknown. Fix: a
job for each part, as in `racetest.py`, `-timeout=30m` until then; look at
`TestDraftEditorQuitKeepsText` (20 s of 89 without `-race`). Size: M.
