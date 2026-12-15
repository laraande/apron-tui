# A view builds the same rows twice per draw (once to measure, once to draw), on a path View runs on every message

- Prevented by: build once and pass the rows down; a work-bound test that counts the builds per draw
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
