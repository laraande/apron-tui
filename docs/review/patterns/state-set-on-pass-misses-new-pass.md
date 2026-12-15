# State set on a result's "pass" value misses a new way to pass (a `missing` validation with only expected-to-fail items), so a later step reads it as never passed

- Prevented by: when a change adds a way to pass, grep for each place that tests the pass value and decide for each
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
