# A change is judged against the last value read, not against what is in effect (a restart notice for a setting set back)

- Prevented by: a test that sets a value and then back, and checks the notice against what is in effect
- Status: open
