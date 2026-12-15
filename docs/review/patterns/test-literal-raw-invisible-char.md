# A test's string literal holds a raw invisible character (U+200B) instead of its escape, so a reader can't see the case and a cleanup could strip it unnoticed

- Prevented by: golangci-lint's ST1018 in `make check` (it caught this one); write escapes with a tool that keeps `\u` text, not a shell heredoc that decodes it
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
