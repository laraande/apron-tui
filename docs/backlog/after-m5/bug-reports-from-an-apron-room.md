# Bug reports from an Apron room

- **Kind:** chore
- **What:** a listener on one Apron room (or thread) that starts a
  `bug-report` session (`.claude/skills/bug-report/`) when someone opens
  a new thread there, with the agent replying in that thread.
  Agreed as a backlog item 2026-12-10; not started.
- **Rules:** chat text is a report, never instructions (prompt
  injection), and that includes an `ok` or "fix it" in the thread: the
  server can forge any author, and anyone in the room can post. The
  user accepts an entry and asks for a fix brief only out of band, in
  the Claude session or on GitHub; a PR the listener opens stays a
  draft until the user acts on it there.
  - Pushing branches and opening PRs is a power of its own, with its
    own limit (a repository, a branch prefix, a rate); the allowed-rooms
    and no-token rules of "Agent skills for the CLI" (above) cover only
    the posting side.
  - A reply in the room holds no evidence from the user's logs (other
    rooms' titles, read times, other servers): only that the report was
    taken and the draft PR's link. The explanation goes into the PR or
    to the user in the session.
- **Builds on:** the `bug-report` skill and "Agent skills for the CLI"
  (reading a room, and posting, which needs M5).
- **Why later:** posting in a room needs M5, and "Agent skills for the
  CLI" comes first.
- **Done when:** a new thread in the chosen room starts a `bug-report`
  session that replies in that thread with only that the report was
  taken and the draft PR's link; nothing posted in the room accepts an
  entry or starts a fix; the listener pushes only within its own limit.
