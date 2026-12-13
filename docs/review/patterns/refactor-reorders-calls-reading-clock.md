# A refactor reorders two calls that each read the clock or other changing state, so on an edge they disagree in a new way (`away()` asked by the hints before the held hint)

- Prevented by: a refactor-review line: list the calls a split moves across another, and keep the order of those that read the clock or shared state
- Status: open
