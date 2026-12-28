# `check_brief.py` finds a misplaced `(in part)` only after the build

The mark must come directly after the entry's quoted title; one placed
elsewhere passes `--draft` and `--staged`, and only `--closed` in the run's
checks refuses it. Hit once (#544, 2026-12-21: red at the checks, a second
run). Parked: Now is full; un-parks on a second hit.
