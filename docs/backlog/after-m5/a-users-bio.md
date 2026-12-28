# A user's bio

- **Kind:** feature
- **What:** `ext:bio` adds a short text about a user, at most 250
  characters. apron-tui neither shows nor sets it.
- **Proposal:** show it with the user in the member list, as plain text
  through `sanitize`, cut to its limit; set yours with a command such as
  `/bio <text>`. A server that lists `ext` keeps it.
- **When:** after the member list (M4), which is where it is shown. Found
  in the review of the spec's extensions (2026-12-28).
- **Done when:** a bio set in the web client is shown here, and one set
  here is shown there; a long one, one with control characters and one
  with line breaks are drawn safely.
