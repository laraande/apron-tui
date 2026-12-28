# `tail` shows recorded names, not the kept ones

- **Kind:** enhancement
- **What:** `apron-tui tail` shows each author from the message's
  recorded `from` (`cmd/apron-tui/tail.go`), while the UI now shows the
  name from the user object the client keeps for every user (spec
  3.3.1: show each field from the kept object, the recorded one as the
  fallback). A renamed user's old and new messages show under different
  names in `tail`.
- **Why later:** found in the code review of M2.4f1 (2026-12-14, finding
  C6); the slice covered the message pane only, and `tail` needs the
  kept names passed from the session.
- **Done when:** `tail` prints each author from the kept user object,
  with the recorded `from` as the fallback, and a test covers a rename.
