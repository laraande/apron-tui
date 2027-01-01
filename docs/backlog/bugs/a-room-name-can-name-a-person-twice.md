# A room named after its people can name one person twice

- **Kind:** bug
- **What goes wrong:** a private room without a title is named after the
  `user_id`s its member list and memberships give, not after accounts. Someone
  who changed their `user_id` and is listed under both is named twice, and one
  who changed it and then left is still named, under the old one. Since M4.4a1
  the `+N more` after the names makes the sum right (the names, you and the
  number are the total), so it is the names alone that are wrong.
- **Where seen:** the code and spec reviews of M4.4a1, 2026-12-31; on `main`
  before it too. Not seen in use.
- **Severity:** low: it needs a changed `user_id` in such a room, and goes with
  the next listing.
- **Fix:** build `People.Others` in `roomOf` (`internal/client/names.go`) from
  the accounts that `store.Accounts` gives, and `More` from the total less
  those and you (`Others` leaves you out, the total counts you). M4.4a1 left
  it, since its brief asks before anything but `+N more` changes on screen.
  Route: `fix-brief`.
