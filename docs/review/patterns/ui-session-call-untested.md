# A UI action's call into the session (which client method it makes) has no test; only the asks it records are tested

- T-number: T13
- Prevented by: a brief line: each new UI-to-session call is tested through a fake session
- Status: open
- Seen before the move: #172
