# A match meant for a whole token or a path's start is not anchored, so it takes the empty string or a substring (an empty code span linked to the repo root, a brief's path inside a URL linked)

- Prevented by: an anchored regexp (`^…$` with MatchString) for a whole-token test, a start boundary for one in text, and a test case with an empty token and one inside a longer path
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
