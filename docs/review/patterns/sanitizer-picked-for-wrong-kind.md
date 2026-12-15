# A server string goes through the sanitizer meant for another kind of text (a user_id through `Ident`, the title function, where `Name` cuts and marks it as a name)

- Prevented by: a typed wrapper per kind of server string, so the wrong sanitizer does not compile
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
