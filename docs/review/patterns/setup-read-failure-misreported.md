# A failed one-time read at a script's start is carried through the run and reported later as a different cause (an empty PR URL reported as "an older gh")

- Prevented by: a script rule: a read the rest of the run depends on is retried or checked right where it is made
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
