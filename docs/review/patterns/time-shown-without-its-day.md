# A time shown as a bare `15:04:05` can be days old and reads as today's (a log live since Monday, read on Wednesday)

- Prevented by: one stamp helper that adds the day when it is not today; a test that moves the clock a day
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
