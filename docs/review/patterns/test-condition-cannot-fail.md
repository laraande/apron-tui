# A test's condition holds whether or not the behavior is there (`end && row != 0` with `end` setting row 0; a log too short to scroll)

- Prevented by: check a test fails with its guard removed before committing it
- Status: open
