# Say in the app that a server lists more rooms than apron-tui keeps

- **Kind:** feature
- **What:** joined rooms past the room limit (5,000) get no sidebar row
  and no history recovery (docs/DESIGN.md §4.6). Today only a log line
  says so; the user sees a room list that stops short, with no word why.
- **Proposal:** a notice in the app, `this server lists more rooms than
  apron-tui keeps`, shown once per sign-in when the first joined room is
  refused, as the log line is (`sidebar.warnJoined`,
  internal/client/roomlist.go).
- **Why later:** the user chose a log line only for the fix that capped
  the rows (2026-12-19); the notice needs a place in the UI, which no
  one asked for yet.
- **Done when:** a session whose server lists more joined rooms than
  the limit shows the notice once, with a UI test and a hand-check
  scenario.
