# A check warns about a reading it couldn't parse while another reading of the same input parsed it (the audit's "did not parse" for a `$'\''` command its `ansi_c_quotes` reading read)

- Prevented by: warn once, after every reading, only when none parsed
- Status: open
