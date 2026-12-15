# An id is trimmed where it is stored but compared untrimmed elsewhere (a builder's `expected_to_fail` item), so one item reads as two

- Prevented by: normalize an id once, into a local, where it enters, and use only that
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
