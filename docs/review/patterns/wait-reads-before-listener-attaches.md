# A wait reads the state before its event listener attaches, so an event in between is lost until the next read (gh's help says to read after the attach line)

- Prevented by: a skill-writing line: a wait built on `gh event listen` reads after the attach line, or says how late its timeout lets a result come
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
