# A repo tool prints a server's message to the operator's terminal without stripping controls (the hand-check runner's wait line)

- Prevented by: a small control-stripping helper in tools/ (it can't import internal/sanitize), used for every server string a tool prints
- Status: open
