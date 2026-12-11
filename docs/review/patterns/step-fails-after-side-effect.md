# A step that fails after its side effect reports the state as before it (a fold that rewrote the branch, then failed, said "as it was")

- T-number: T24
- Prevented by: a script rule: mark the side effect when it happens (a marker line), and report from the marker, not the exit code
- Status: open
- Seen before the move: #175
