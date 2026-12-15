# A leak check refuses a part of a private value that says nothing private on its own (`HOST.home` for a domain that starts with `home.`)

- Prevented by: a test that runs each entry of the check's allow-list (the generic names) through the new check
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
